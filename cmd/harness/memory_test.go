package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/memwatch"
)

// The check runner signals the end of the processes before it kills them at a stop, and once the check has
// exited by itself (#816, TD-2).
func TestTheCheckRunnerSignalsTheEndOfTheProcesses(t *testing.T) {
	for name, tt := range map[string]struct {
		end         string
		stop, alive bool
	}{
		"a stop":            {"exec sleep 60", true, true},
		"an exit by itself": {"exit 0", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			sb, _ := testSandbox(t)
			pidFile := filepath.Join(t.TempDir(), "pid")
			if err := syscall.Mkfifo(pidFile, 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			pid := make(chan int, 1)
			go func() {
				raw, _ := os.ReadFile(pidFile) // waits for the check to write it
				n, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
				pid <- n
				if tt.stop {
					cancel()
				}
			}()
			var alive []bool
			ctx = memwatch.OnProcessesEnd(ctx, func() {
				n := <-pid
				pid <- n
				alive = append(alive, n > 0 && syscall.Kill(n, 0) == nil)
			})
			if _, err := newCheckRunner(sb)(ctx, t.TempDir(), "echo $$ > "+pidFile+"; "+tt.end); (err != nil) != tt.stop {
				t.Errorf("check: %v", err)
			}
			if len(alive) == 0 || alive[0] != tt.alive {
				t.Errorf("the process was alive at each signal: %v; want %t at the first", alive, tt.alive)
			}
		})
	}
}
