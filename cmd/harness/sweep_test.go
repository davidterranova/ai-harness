package main

import (
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
)

func TestPrintSweepCountsEachOutcome(t *testing.T) {
	var b strings.Builder
	if err := printSweep(&b, dispatch.SweepResult{Stale: 1, LostRerun: 2, LostFailed: 3, Continued: 4}); err != nil {
		t.Fatal(err)
	}
	want := "failed 1 run(s) that never reported\nre-ran 2 lost run(s)\nfailed 3 lost run(s)\nhanded over 4 stopped run(s)\n"
	if b.String() != want {
		t.Errorf("output = %q, want %q", b.String(), want)
	}
}
