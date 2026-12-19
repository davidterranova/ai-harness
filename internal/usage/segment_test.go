package usage

import (
	"strings"
	"testing"
)

func TestSegmentOf(t *testing.T) {
	tests := map[string]struct {
		id      string
		run     string
		segment bool
	}{
		"a run":                         {"77-c12", "77-c12", false},
		"a resumed segment":             {"77-c12-r1", "77-c12", true},
		"a later segment":               {"77-c12-r12", "77-c12", true},
		"a line thread's segment":       {"77-l5-r2", "77-l5", true},
		"a challenger's segment":        {"77-c12-challenger-r1", "77-c12-challenger", true},
		"a challenger":                  {"77-c12-challenger", "77-c12-challenger", false},
		"a line thread":                 {"77-l5", "77-l5", false},
		"-r inside the id":              {"77-r3-c12", "77-r3-c12", false},
		"only one suffix comes off":     {"77-c12-r1-r2", "77-c12-r1", true},
		"no segment 0":                  {"77-c12-r0", "77-c12-r0", false},
		"no leading zero":               {"77-c12-r01", "77-c12-r01", false},
		"a suffix without a run before": {"-r1", "-r1", false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			run, segment := SegmentOf(tc.id)
			if run != tc.run || segment != tc.segment {
				t.Errorf("SegmentOf(%q) = %q, %t; want %q, %t", tc.id, run, segment, tc.run, tc.segment)
			}
		})
	}
}

func segRecord(id, resume string, cost float64) string {
	return Format(Record{Version: Version, RunID: id, Agent: "implementer", Outcome: OK, Usage: Usage{CostUSD: cost}, Resume: resume})
}

func TestTheResumeFieldIsWrittenOnlyWhenSet(t *testing.T) {
	if base := segRecord("1-c1", "", 1); strings.Contains(base, `"resume"`) {
		t.Errorf("a base record holds a resume field: %s", base)
	}
	seg := segRecord("1-c1-r1", "turn_limit", 1)
	if !strings.Contains(seg, `"resume":"turn_limit"`) {
		t.Errorf("a segment's record misses its resume field: %s", seg)
	}
	if run, ok, err := Read(seg); !ok || err != nil || run.Record.Resume != "turn_limit" || !run.Segment() {
		t.Errorf("Read = %+v, %t, %v", run, ok, err)
	}
}

// Read reads the run a comment reports, and a resumed run's segments are not it.
func TestReadSkipsSegments(t *testing.T) {
	tests := map[string]struct {
		body string
		key  string
	}{
		"a run and its segment": {segRecord("1-c1", "", 1) + "\n" + segRecord("1-c1-r1", "turn_limit", 2), "run 1-c1"},
		"a refiner and a challenger": {segRecord("1-c1", "", 1) + "\n" + segRecord("1-c1-r1", "check_retry", 2) + "\n" +
			segRecord("1-c1-challenger", "", 3) + "\n" + segRecord("1-c1-challenger-r1", "turn_limit", 4), "run 1-c1-challenger"},
		"a record without a suffix": {segRecord("1-c1", "", 1), "run 1-c1"},
		"only segments":             {segRecord("1-c1-r1", "turn_limit", 2) + "\n" + segRecord("1-c1-r2", "check_retry", 2), "run 1-c1-r1"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			run, ok, err := Read(tc.body)
			if !ok || err != nil || run.Key != tc.key {
				t.Errorf("Read = %+v, %t, %v; want key %q", run, ok, err, tc.key)
			}
		})
	}
}

// Every record's cost counts once, and a resumed run counts once, whichever of its records comes
// first (FR-13, EC-8, AC-40).
func TestCounterGroupsSegmentsWithTheirRun(t *testing.T) {
	base, seg := segRecord("1-c1", "", 1), segRecord("1-c1-r1", "turn_limit", 2)
	tests := map[string]struct {
		comments []string
		cost     float64
		runs     int
	}{
		"a record without a suffix":             {[]string{base}, 1, 1},
		"a run and its segment in one comment":  {[]string{base + "\n" + seg}, 3, 1},
		"the same records in two comments":      {[]string{base + "\n" + seg, base + "\n" + seg}, 3, 1},
		"the segment first, in another comment": {[]string{seg, base + "\n" + seg}, 3, 1},
		"the segment before its base":           {[]string{seg + "\n" + base}, 3, 1},
		"a challenger's segments": {[]string{base + "\n" + seg + "\n" + segRecord("1-c1-challenger", "", 4) + "\n" +
			segRecord("1-c1-challenger-r1", "turn_limit", 8)}, 15, 2},
		"two runs, one resumed": {[]string{base + "\n" + seg, segRecord("2-c1", "", 5)}, 8, 2},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			c := Counter{Bot: "ai-bot"}
			var cost float64
			runs := 0
			for i, body := range tc.comments {
				for _, r := range c.Add(1, int64(i+1), "ai-bot", body) {
					cost += r.CostUSD
					if !r.Continues {
						runs++
					}
				}
			}
			if cost != tc.cost || runs != tc.runs {
				t.Errorf("cost %v, %d runs; want %v, %d", cost, runs, tc.cost, tc.runs)
			}
		})
	}
}
