package eval

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func TestDecodeSet(t *testing.T) {
	const ok = "version: 1\ntickets:\n  - {id: 1, designed: true, runs: [{agent: reviewer, round: 1}, {agent: reviewer, round: 2}]}\n  - {id: 2, runs: [{agent: refiner, round: 1}], expect: x}\n"
	cases := []struct {
		name, raw, want string
	}{
		{"valid", ok, ""},
		{"duplicate ticket", "version: 1\ntickets:\n  - {id: 1, runs: [{agent: reviewer, round: 1}]}\n  - {id: 1, runs: [{agent: reviewer, round: 1}]}\n", "listed twice"},
		{"unknown key", "version: 1\ntickets:\n  - {id: 1, desgined: true, runs: [{agent: reviewer, round: 1}]}\n", "desgined"},
		{"bad version", "version: 2\ntickets:\n  - {id: 1, runs: [{agent: reviewer, round: 1}]}\n", "version 2"},
		{"no ticket", "version: 1\n", "no ticket"},
		{"id 0", "version: 1\ntickets:\n  - {id: 0, runs: [{agent: reviewer, round: 1}]}\n", "greater than 0"},
		{"no run", "version: 1\ntickets:\n  - {id: 1}\n", "no run"},
		{"unknown agent", "version: 1\ntickets:\n  - {id: 1, runs: [{agent: architect, round: 1}]}\n", "unknown agent"},
		{"round 0", "version: 1\ntickets:\n  - {id: 1, runs: [{agent: reviewer, round: 0}]}\n", "1 or more"},
		{"refiner round 2", "version: 1\ntickets:\n  - {id: 1, runs: [{agent: refiner, round: 2}]}\n", "first refinement"},
		{"implementer round 2", "version: 1\ntickets:\n  - {id: 1, runs: [{agent: implementer, round: 2}]}\n", "first implementer run"},
		{"duplicate run", "version: 1\ntickets:\n  - {id: 1, runs: [{agent: reviewer, round: 1}, {agent: reviewer, round: 1}]}\n", "reviewer round 1 is listed twice"},
		{"not yaml", "version: [", "parse"},
		{"sizes", "version: 1\ntickets:\n  - {id: 1, size: small, runs: [{agent: reviewer, round: 1}]}\n  - {id: 2, size: medium, runs: [{agent: reviewer, round: 1}]}\n  - {id: 3, size: large, designed: true, runs: [{agent: reviewer, round: 1}]}\n", ""},
		{"size tiny", "version: 1\ntickets:\n  - {id: 7, size: tiny, runs: [{agent: reviewer, round: 1}]}\n", `ticket #7: size "tiny" (want small, medium, large)`},
		{"size in capitals", "version: 1\ntickets:\n  - {id: 8, size: Small, runs: [{agent: reviewer, round: 1}]}\n", `ticket #8: size "Small"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := DecodeSet([]byte(c.raw))
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("err = %v", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}

func TestLoadSetWithoutAFile(t *testing.T) {
	if _, found, err := LoadSet(fstest.MapFS{}); found || err != nil {
		t.Fatalf("found %t, err %v: a harness without a set is valid", found, err)
	}
}

// AC-18: the repository's set holds 15 to 35 tickets, designed ones included (at most 25 until #599
// added the small tickets that measure the `small` cell). FR-1: it lists runs of
// every supported agent, designed tickets among them, so each eval can run on it.
func TestRepositorySet(t *testing.T) {
	s, found, err := LoadSet(os.DirFS("../../harness"))
	if err != nil || !found {
		t.Fatalf("found %t, err %v", found, err)
	}
	designed := 0
	runs, designedRuns := map[string]int{}, map[string]int{}
	for _, tk := range s.Tickets {
		if tk.Designed {
			designed++
		}
		if tk.Size == "" { // AC-31: every ticket has a size, so each run reaches a cell
			t.Errorf("ticket #%d has no size", tk.ID)
		}
		for _, r := range tk.Runs {
			runs[r.Agent]++
			if tk.Designed {
				designedRuns[r.Agent]++
			}
		}
	}
	if n := len(s.Tickets); n < 15 || n > 35 || designed == 0 || designed == n {
		t.Fatalf("%d tickets, %d designed: want 15 to 35, designed and undesigned ones", n, designed)
	}
	for _, a := range SupportedAgents() {
		if runs[a] == 0 || designedRuns[a] == 0 {
			t.Errorf("%s: %d runs, %d on designed tickets: want at least one of each", a, runs[a], designedRuns[a])
		}
	}
}
