package usage

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

var resetAt = time.Date(2026, 12, 24, 16, 0, 0, 0, time.UTC)

func deferredRecord(out Outcome) Record {
	r := fullRecord()
	r.Outcome, r.DeferredUntil = out, resetAt
	return r
}

// A deferred run's record reads as deferred and not failed, from Read and ReadAll alike; a record
// without deferred_until reads as before (AC-33, FR-16, FR-17).
func TestADeferredRecordReadsAsDeferred(t *testing.T) {
	tests := map[string]struct {
		rec              Record
		failed, deferred bool
	}{
		"failed with a reset time":    {deferredRecord(Failed), false, true},
		"ok with a reset time":        {deferredRecord(OK), false, true},
		"failed without a reset time": {fullRecord(), true, false},
		"ok without a reset time":     {func() Record { r := fullRecord(); r.Outcome = OK; return r }(), false, false},
		"a reset time in another zone": {func() Record {
			r := deferredRecord(Failed)
			r.DeferredUntil = resetAt.In(time.FixedZone("CET", 3600))
			return r
		}(), false, true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			body := "⏳ deferred\n\n<sub>implementer · … · ~$0.12 · v1.0.0 · [run](https://git/run/1)</sub>\n" + Format(tc.rec)
			run, ok, err := Read(body)
			if !ok || err != nil || run.Failed != tc.failed || run.Deferred != tc.deferred || run.CostUSD != tc.rec.CostUSD {
				t.Errorf("Read = %+v, %t, %v; want failed %t, deferred %t", run, ok, err, tc.failed, tc.deferred)
			}
			if run.Record != nil && !run.Record.DeferredUntil.Equal(tc.rec.DeferredUntil) {
				t.Errorf("deferred_until = %v, want %v", run.Record.DeferredUntil, tc.rec.DeferredUntil)
			}
			runs, err := ReadAll(body)
			if err != nil || len(runs) != 1 || runs[0].Failed != tc.failed || runs[0].Deferred != tc.deferred {
				t.Errorf("ReadAll = %+v, %v; want failed %t, deferred %t", runs, err, tc.failed, tc.deferred)
			}
		})
	}
}

func TestFormatWritesTheResetTimeOnlyWhenSet(t *testing.T) {
	if got := Format(fullRecord()); strings.Contains(got, "deferred_until") {
		t.Errorf("a record without a reset time names it: %s", got)
	}
	r := deferredRecord(Failed)
	r.DeferredUntil = time.Date(2026, 12, 24, 17, 0, 0, 900, time.FixedZone("CET", 3600))
	got := Format(r)
	if !strings.Contains(got, `"deferred_until":"2026-12-24T16:00:00Z"`) || !strings.Contains(got, `"outcome":"failed"`) {
		t.Errorf("Format = %s, want the reset time in UTC to the second and outcome failed", got)
	}
	if i, j := strings.Index(got, `"models"`), strings.Index(got, `"deferred_until"`); j < i {
		t.Errorf("deferred_until is not the last field: %s", got)
	}
}

// A comment whose record cannot be read is read from its footer: with the deferral marker it is
// deferred, not failed (FR-17). The marker alone, without a footer or a failure text, reports no run:
// a run the gate stopped writes neither.
func TestTheFooterOfADeferredCommentReadsAsDeferred(t *testing.T) {
	foot := "<sub>implementer · m · 1 turns · 1s · 1 in / 1 out tokens · ~$5.81 · v1.0.0 · [run](https://git/run/1)</sub>"
	marker := DeferredMarker + "until=2026-12-24T16:00:00Z agent=implementer kind=state -->"
	tests := map[string]struct {
		body             string
		ok               bool
		failed, deferred bool
	}{
		"a malformed record and the marker": {"⏳ waits\n" + foot + "\n<!-- ai-harness:usage {nope} -->\n" + marker, true, false, true},
		"a footer and the marker":           {"⏳ waits\n" + foot + "\n" + marker, true, false, true},
		"a failure text and the marker":     {"agent stopped: x\n" + foot + "\n" + marker, true, false, true},
		"a failure without the marker":      {"agent stopped: x\n" + foot, true, true, false},
		"the marker alone":                  {"⏳ waits\n" + marker, false, false, false},
		"another marker":                    {"⏳ waits\n" + foot + "\n<!-- ai-harness:deferred-resume deferral=9 -->", true, false, false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			run, ok, _ := Read(tc.body)
			if ok != tc.ok || (ok && (run.Failed != tc.failed || run.Deferred != tc.deferred)) {
				t.Errorf("Read = %+v, %t; want ok %t, failed %t, deferred %t", run, ok, tc.ok, tc.failed, tc.deferred)
			}
			if ok && run.CostUSD != 5.81 {
				t.Errorf("cost = %v, want 5.81", run.CostUSD)
			}
			runs, _ := ReadAll(tc.body)
			if len(runs) != map[bool]int{true: 1}[tc.ok] || (tc.ok && runs[0] != run) {
				t.Errorf("ReadAll = %+v, want as Read", runs)
			}
		})
	}
}

// baseRecord and baseParse are frozen copies of Record and parse as of the base of #344, before
// deferred_until: an engine of that version must read the new record without an error, and count the
// run as failed (AC-34, NFR-6). Do not update them.
type baseRecord struct {
	Version   int     `json:"v"`
	RunID     string  `json:"run_id"`
	Agent     string  `json:"agent"`
	Model     string  `json:"model"`
	Effort    string  `json:"effort,omitempty"`
	Turns     int     `json:"turns"`
	DurationS float64 `json:"duration_s"`
	Usage
	Outcome         Outcome   `json:"outcome"`
	End             time.Time `json:"end"`
	Ticket          int64     `json:"ticket,omitempty"`
	Workflow        string    `json:"workflow,omitempty"`
	WorkflowVersion int       `json:"workflow_version,omitempty"`
	Models          []Model   `json:"models"`
}

func baseParse(doc string) (baseRecord, error) {
	var rec baseRecord
	if err := json.Unmarshal([]byte(doc), &rec); err != nil {
		return baseRecord{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	switch {
	case rec.Version != Version:
		return baseRecord{}, fmt.Errorf("%w: unknown version %d", ErrMalformed, rec.Version)
	case rec.RunID == "":
		return baseRecord{}, fmt.Errorf("%w: no run id", ErrMalformed)
	case rec.Outcome != OK && rec.Outcome != Failed:
		return baseRecord{}, fmt.Errorf("%w: unknown outcome %q", ErrMalformed, rec.Outcome)
	case math.IsNaN(rec.CostUSD) || rec.CostUSD < 0:
		return baseRecord{}, fmt.Errorf("%w: cost %v", ErrMalformed, rec.CostUSD)
	}
	return rec, nil
}

func TestAnEngineOfTheBaseReadsADeferredRecord(t *testing.T) {
	want := deferredRecord(Failed)
	m := recordLine.FindStringSubmatch(Format(want))
	if m == nil {
		t.Fatalf("no record in %s", Format(want))
	}
	got, err := baseParse(m[1])
	if err != nil {
		t.Fatalf("the base's parse: %v", err)
	}
	if got.Outcome != Failed || got.RunID != want.RunID || got.CostUSD != want.CostUSD || !reflect.DeepEqual(got.Models, want.Models) {
		t.Errorf("the base read %+v, want the run failed with its cost", got)
	}
}
