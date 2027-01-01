package agent

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestCommandLimitIntegration checks, with the pinned CLI in the job's sandbox, that a command stopped at
// the command time limit gives the agent its output and the reason, and that the call goes on (#812, FR-2
// to FR-4). The agent asks for a CLI timeout longer than the CLI's default of 2 minutes, which passes the
// maximum the engine sets.
func TestCommandLimitIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	checkout := itClone(t)
	a := itAgent(t, checkout, "implementer")
	a.Model, a.MaxTurns, a.Timeout, a.Prompt = "claude-haiku-5-5", 10, 5*time.Minute, "Follow the task exactly."
	r := newITRunner(t, a, checkout, itOptions{})
	r.cli.HookSandbox.CommandTimeout = 15 * time.Second
	const hangs, next = "echo printed-first; sleep 600", "echo ran-after"
	res, stream, transcript := r.run(t, Request{Agent: a, Dir: checkout, Task: "This is a test of the Bash tool. Run these two commands, each once, in this order, one call per command, exactly as written. " +
		"The first one fails: go on with the second.\n\n1. `" + hangs + "`, in the foreground, with the Bash tool's parameter timeout set to 660000\n2. `" + next + "`\n\nThen reply with the line: RESULT: done"})
	if !strings.Contains(res.Text, "RESULT: done") {
		t.Errorf("result %q has no report line\n%s", res.Text, transcript)
	}
	stopped := stream.bashRuns(hangs)
	if len(stopped) == 0 {
		t.Fatalf("the agent never ran %q\n%s", hangs, transcript)
	}
	if s := stopped[0]; !s.isError || !strings.Contains(s.content, "printed-first") || !strings.Contains(s.content, "it ran for 15s") || !strings.Contains(s.content, "run the checks separately") {
		t.Errorf("%q: error %t, output %q; want a failure with its line, the limit and the advice", hangs, s.isError, s.content)
	}
	if after := stream.bashRuns(next); len(after) == 0 || after[0].isError || !strings.Contains(after[0].content, "ran-after") {
		t.Errorf("%q = %+v, want it to run\n%s", next, after, transcript)
	}
}
