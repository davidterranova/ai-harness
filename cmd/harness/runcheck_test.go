package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// #402 AC-4, NFR-1: the checks, which `harness eval` runs on an implementer's replay through the same
// runCheck, see none of the forge's token variables.
func TestRunCheckHasNoToken(t *testing.T) {
	for i, name := range forge.TokenVars {
		t.Setenv(name, fmt.Sprintf("secret-%d", i))
	}
	out, err := runCheck(context.Background(), t.TempDir(), "env")
	if err != nil {
		t.Fatal(err)
	}
	for i, name := range forge.TokenVars {
		if strings.Contains(out, name+"=") || strings.Contains(out, fmt.Sprintf("secret-%d", i)) {
			t.Errorf("the check's environment holds %s", name)
		}
	}
}

// A check that exits 0 passes, even when it leaves a process holding its
// output open for longer than the wait delay.
func TestRunCheckPassesWhenItLeavesABackgroundProcess(t *testing.T) {
	if testing.Short() {
		t.Skip("waits out the 10 second wait delay")
	}
	out, err := runCheck(context.Background(), t.TempDir(), "sleep 14 & echo passed; exit 0")
	if err != nil {
		t.Fatalf("err = %v, want nil for a command that exited 0 (out %q)", err, out)
	}
	if out != "passed\n" {
		t.Fatalf("out = %q, want %q", out, "passed\n")
	}
}
