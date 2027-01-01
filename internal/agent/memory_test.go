package agent

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/memwatch"
)

// The runner signals the end of the processes before it kills them at a stop, and once the CLI has exited
// by itself (#816, TD-2).
func TestTheRunnerSignalsTheEndOfTheProcesses(t *testing.T) {
	for name, tt := range map[string]struct {
		end   string // what the CLI does after it wrote its pid
		stop  bool   // the context ends once it has
		alive bool   // at the first signal
	}{
		"a stop":            {"exec sleep 60", true, true},
		"an exit by itself": {`echo '{"type":"result","result":"done","num_turns":1}'`, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			tmp := t.TempDir()
			pidFile, bin := filepath.Join(tmp, "pid"), filepath.Join(tmp, "claude")
			if err := syscall.Mkfifo(pidFile, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(bin, []byte("#!/bin/sh\ncat >/dev/null\necho $$ > "+pidFile+"\n"+tt.end+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			pid := make(chan int, 1)
			go func() {
				raw, _ := os.ReadFile(pidFile) // waits for the CLI to write it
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
			cli := &ClaudeCLI{Bin: bin, WaitDelay: time.Second}
			_, err := cli.Run(ctx, Request{Agent: Agent{Name: "x", Model: "m", Timeout: time.Minute}, Task: "t", Dir: t.TempDir()})
			if (err != nil) != tt.stop {
				t.Errorf("Run: %v", err)
			}
			if len(alive) == 0 || alive[0] != tt.alive {
				t.Errorf("the process was alive at each signal: %v; want %t at the first", alive, tt.alive)
			}
		})
	}
}
