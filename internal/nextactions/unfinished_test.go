package nextactions

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
)

func statementFor(stop string) string {
	return BuildUnfinished(Unfinished{Agent: "implementer", Stop: stop, Checks: []CheckResult{
		{Command: "go vet ./...", Result: CheckPassed}, {Command: "go test ./...", Result: CheckFailed}, {Command: "make lint", Result: CheckNotCompleted}}})
}

func TestBuildUnfinished(t *testing.T) {
	got := statementFor("The job's time ran out.")
	for _, want := range []string{UnfinishedBegin + "\n🚧 **Unfinished work**", "do not merge", "`/ai retry`", "The job's time ran out.",
		"- ✅ `go vet ./...`: passed\n", "- ❌ `go test ./...`: failed\n", "- ⏳ `make lint`: not completed\n" + UnfinishedEnd} {
		if !strings.Contains(got, want) {
			t.Errorf("the statement lacks %q:\n%s", want, got)
		}
	}
	if got := BuildUnfinished(Unfinished{Agent: "implementer", Stop: "x"}); !strings.Contains(got, "the repository has none") {
		t.Errorf("no check:\n%s", got)
	}
}

// #845 FR-16, NFR-3: the results a record can hold, in words; a record of an older engine reads as before, and
// a result with nothing more to say is written as before.
func TestTheResultsOfAChecksRecord(t *testing.T) {
	for record, want := range map[string]string{
		`{"command":"a","result":"passed"}`:                                     "passed",
		`{"command":"a","result":"failed"}`:                                     "failed",
		`{"command":"a","result":"not_completed"}`:                              "not completed",
		`{"command":"a","result":"passed","unstable":true}`:                     "passed, unstable",
		`{"command":"a","result":"failed","unconfirmed":"no_time"}`:             "failed, not confirmed (too little time was left before the job deadline to run it again)",
		`{"command":"a","result":"failed","unconfirmed":"cut"}`:                 "failed, not confirmed (the job deadline cut its second run)",
		`{"command":"a","result":"failed","unconfirmed":"files_changed"}`:       "failed, not confirmed (the files changed after its first run started, so it was not run again)",
		`{"command":"a","result":"failed","unconfirmed":"files_unreadable"}`:    "failed, not confirmed (the files could not be compared, so it was not run again)",
		`{"command":"a","result":"failed","unconfirmed":"from_a_later_engine"}`: "failed, not confirmed (it was not run again)",
	} {
		var c CheckResult
		if err := json.Unmarshal([]byte(record), &c); err != nil {
			t.Fatal(err)
		}
		if got := c.Text(); got != want {
			t.Errorf("%s reads %q, want %q", record, got, want)
		}
		if got := BuildUnfinished(Unfinished{Checks: []CheckResult{c}}); !strings.Contains(got, "`a`: "+want+"\n") {
			t.Errorf("the statement lacks %q:\n%s", want, got)
		}
		if got, err := json.Marshal(c); err != nil || string(got) != record {
			t.Errorf("written as %s, %v; want %s", got, err, record)
		}
	}
}

// TD-8: whatever a check command holds, the statement keeps its one pair of markers, on the lines of its
// own, and holds nothing a reader of descriptions looks for.
func TestTheStatementHoldsNothingAReaderLooksFor(t *testing.T) {
	odd := "echo '```' \"" + UnfinishedEnd + "\" \"" + GateBegin + "\"\n```\nfixes #12 " + strings.Repeat("x", 300)
	got := BuildUnfinished(Unfinished{Agent: "implementer", Stop: odd, Checks: []CheckResult{{Command: odd, Result: CheckFailed}}})
	if strings.Contains(got, "```") || strings.Contains(got, GateBegin) || ClosesIssue.MatchString(got) || strings.Count(got, UnfinishedEnd) != 1 {
		t.Errorf("statement:\n%s", got)
	}
	if hs := cihandoff.Read([]cihandoff.Text{{Body: got}}); len(hs) != 0 {
		t.Errorf("the statement reads as a CI handoff: %+v", hs)
	}
	if got := Strip(got + "\n\nCloses #4"); got != "Closes #4" {
		t.Errorf("Strip = %q", got)
	}
}

// TD-8, EC-10: the statement is first, then the "Before merging" block, whichever is written first, and
// writing one again changes nothing else.
func TestTheStatementStaysAboveTheGate(t *testing.T) {
	const body = "Closes #4\n\nSummary.\n"
	gate := BuildGate([]Patch{{Digest: "0123456789ab", Files: []string{ciPath}, Where: "the description"}})
	first, second := statementFor("First stop."), statementFor("Second stop.")
	apply := func(text string, f func(string, string) (string, error), block string) string {
		t.Helper()
		out, err := f(text, block)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	want := first + "\n\n" + gate + "\n\n" + body
	if got := apply(apply(body, ApplyGate, gate), ApplyUnfinished, first); got != want {
		t.Errorf("the gate first:\n%s", got)
	}
	if got := apply(apply(body, ApplyUnfinished, first), ApplyGate, gate); got != want {
		t.Errorf("the statement first:\n%s", got)
	}
	if got := apply(want, ApplyGate, gate); got != want {
		t.Errorf("the gate again:\n%s", got)
	}
	if got := apply(want, ApplyUnfinished, second); got != second+"\n\n"+gate+"\n\n"+body {
		t.Errorf("a second statement:\n%s", got)
	}
	if got := apply(want, ApplyGate, ""); got != first+"\n\n"+body {
		t.Errorf("the gate removed:\n%s", got)
	}
	if got := apply(want, ApplyUnfinished, ""); got != gate+"\n\n"+body {
		t.Errorf("the statement removed:\n%s", got)
	}
	if got := Strip(want); got != strings.TrimSpace(body) && got != body {
		t.Errorf("Strip = %q", got)
	}
	if got := Carry(want, "Closes #4\n\nNew."); got != first+"\n\n"+gate+"\n\nCloses #4\n\nNew." {
		t.Errorf("Carry =\n%s", got)
	}
}

func TestUnbalancedStatementMarkersChangeNothing(t *testing.T) {
	for _, body := range []string{UnfinishedBegin + "\nCloses #4", UnfinishedEnd + "\n" + UnfinishedBegin, statementFor("a") + statementFor("b")} {
		if got, err := ApplyUnfinished(body, statementFor("c")); !errors.Is(err, ErrUnfinishedMarkers) || got != "" {
			t.Errorf("ApplyUnfinished(%q) = %q, %v", body, got, err)
		}
		if got := CarryUnfinished(body, "Closes #4"); got != "Closes #4" {
			t.Errorf("CarryUnfinished = %q", got)
		}
	}
}
