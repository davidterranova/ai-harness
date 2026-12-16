package main

import (
	"context"
	"testing"
)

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
