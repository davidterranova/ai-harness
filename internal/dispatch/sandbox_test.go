package dispatch

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
)

// #448 AC-16, AC-17, AC-18, FR-15, NFR-2, NFR-6: a run whose sandbox cannot start fails before any
// turn: the ticket gets ai/failed and a comment with the cause and the fix, no check runs, and the log
// line has the issue, the agent and the error, and no credential.
func TestARunWhoseSandboxCannotStartFails(t *testing.T) {
	tests := []struct {
		name string
		err  *sandbox.Error
		want []string
	}{
		{"no bwrap", &sandbox.Error{Cause: "bwrap is not installed on the runner", Fix: "Install the bubblewrap package in the runner image, or add its install to runners.agent.setup in .ai-harness/project.yaml."},
			[]string{"bwrap is not installed", "bubblewrap", "runners.agent.setup"}},
		{"user namespaces denied", &sandbox.Error{Cause: "the runner denies user namespaces", Fix: "Allow unprivileged user namespaces on the runner: set kernel.apparmor_restrict_unprivileged_userns=0."},
			[]string{"denies user namespaces", "kernel.apparmor_restrict_unprivileged_userns"}},
		{"not linux", &sandbox.Error{Cause: "agents need a Linux runner, and this one runs darwin", Fix: "Set runners.agent.runs_on to a Linux runner."},
			[]string{"agents need a Linux runner"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			startErr := &agent.StartError{Reason: "the sandbox cannot start", Err: tt.err}
			ranChecks := false
			checks := func(context.Context, string, string) (string, error) {
				ranChecks = true
				return "", startErr
			}
			mem, svc := workSetup(t, agent.FailingRunner{Err: startErr}, &fakeWork{changed: [][]string{{"x.go"}}}, checks)
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if ranChecks {
				t.Error("a check ran though the sandbox cannot start")
			}
			if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") || is.HasLabel("ai/working") {
				t.Errorf("labels = %v", is.Labels)
			}
			c := lastComment(mem, 4)
			for _, w := range append([]string{"the sandbox cannot start", "**Fix:**", "comment `/ai retry`"}, tt.want...) {
				if !strings.Contains(c, w) {
					t.Errorf("comment misses %q:\n%s", w, c)
				}
			}
			wantNot(t, c, "command line", "Comment `/ai retry` to run it again.", "sk-ant-")
			line := logs.String()
			for _, w := range []string{"issue=4", "agent=", "error="} {
				if !strings.Contains(line, w) {
					t.Errorf("log misses %q:\n%s", w, line)
				}
			}
		})
	}
}
