package agent

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// #813 AC-1, FR-1, FR-5: at the silence limit, the CLI and the processes it started are gone, one in a
// session of its own included, and the error names the tool call.
func TestAStalledCallLeavesNoProcess(t *testing.T) {
	clock := newHandClock()
	pids := filepath.Join(t.TempDir(), "pids")
	cli := collectCLI(t, "echo $$ >>"+pids+"\n"+
		"sleep 600 & echo $! >>"+pids+"\n"+
		"sh -c 'setsid sleep 600 >/dev/null 2>&1 & echo $!' >>"+pids+"\n"+
		"echo '"+bashEvent+"'\nwait\n")
	cli.Now = clock.now
	cli.Transcript = &onLine{text: "→ Bash", do: func() { clock.pass(minSilenceLimit) }}
	_, err := cli.Run(context.Background(), collectRequest(t, time.Minute))
	var stalled *StalledError
	if !errors.As(err, &stalled) || !strings.Contains(err.Error(), "`Bash go test ./...`") {
		t.Fatalf("Run = %v, want a StalledError that names the tool call", err)
	}
	for _, pid := range readPids(t, pids, 3) {
		if !collected(pid) {
			t.Errorf("the process %d of the call is still there: %+v", pid, processes()[pid])
		}
	}
}
