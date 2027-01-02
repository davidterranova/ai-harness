package main

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/digest"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

type retroScript struct {
	text  string
	err   error
	tasks []string
}

func (r *retroScript) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	r.tasks = append(r.tasks, req.Task)
	return agent.Result{Text: r.text, Turns: 2, CostUSD: 0.4}, r.err
}

// commentFails fails every comment of the in-memory forge.
type commentFails struct{ *forge.Memory }

func (commentFails) Comment(context.Context, int64, string) (forge.Comment, error) {
	return forge.Comment{}, errors.New("502 bad gateway")
}

// TestRetroStep holds the order of the retro's skips and its failures: none changes the digest or the
// result of `harness digest` (FR-4, FR-11, FR-12, FR-13, EC-10, EC-11, EC-12, NFR-3).
func TestRetroStep(t *testing.T) {
	busy := digest.Repo{Name: "o/r", Problems: []digest.Problem{{Texts: []string{"no shell"}, Runs: []digest.ProblemRun{{Place: stats.Place{Number: 3, Comment: 1}}}}}}
	tests := []struct {
		name        string
		repo        digest.Repo
		off         bool   // --no-retro
		closed      string // the title of a closed issue, #5, updated now; "" means none
		paused      bool
		dryRun      bool
		failComment bool
		plan        string // "" means the file is missing
		runErr      error
		calls       int
		comment     string // the digest comment holds it; "" means no comment
		stdout      []string
		opened      int
	}{
		{name: "no retro", repo: busy, off: true},
		{name: "no retro, paused", repo: busy, off: true, paused: true},
		{name: "paused", repo: busy, paused: true, comment: "paused"},
		{name: "closed duplicate", repo: busy, closed: "ask for  the Shell", plan: "## Overview\n", calls: 1, comment: "recently closed issue #5"},
		{name: "closed issue of another title", repo: busy, closed: "Cache the catalog", plan: "## Overview\n", calls: 1, comment: "proposed #", opened: 1},
		{name: "collection error", repo: digest.Repo{Name: "o/r", Err: errors.New("boom")}, comment: "inputs could not be read, so it did not run: boom"},
		{name: "quiet week", repo: digest.Repo{Name: "o/r"}, comment: "quiet"},
		{name: "one issue", repo: busy, plan: "## Overview\n| 18 |\n", calls: 1, comment: "proposed #", opened: 1},
		{name: "plan without an Overview", repo: busy, plan: "# Plan\n", calls: 1, comment: "proposed #", opened: 1},
		{name: "failed run", repo: busy, runErr: errors.New("claude: not logged in"), calls: 1, comment: "not logged in"},
		{name: "comment fails", repo: busy, failComment: true, calls: 1, opened: 1},
		{name: "dry run", repo: busy, dryRun: true, calls: 1, stdout: []string{"Action: open", "ISSUE: Ask for the shell", "## Comment on the digest"}},
		{name: "dry run of a failure", repo: busy, dryRun: true, runErr: errors.New("no credential"), calls: 1, stdout: []string{"Action: failed", "Failure:", "no credential"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(7, true, "harness/ignore")
			if tt.closed != "" {
				mem.AddIssue(5, false)
				mem.SetTitle(5, tt.closed)
			}
			var f dispatch.Forge = mem
			if tt.failComment {
				f = commentFails{mem}
			}
			runner := &retroScript{text: "ISSUE: Ask for the shell\nbody\n", err: tt.runErr}
			var logs bytes.Buffer
			log := slog.New(slog.NewTextHandler(&logs, nil))
			var stdout bytes.Buffer
			number := int64(7)
			if tt.dryRun {
				number = 0
			}
			st := retroStep{
				svc: &dispatch.Service{T: f, Bot: "ai-bot", Log: log, Repo: "o/r", RunURL: "https://git/run/1"},
				src: mem, repo: tt.repo, body: "the digest", digest: number, to: time.Now(), serverURL: "https://git",
				off: tt.off, paused: tt.paused, dryRun: tt.dryRun, stdout: &stdout,
				plan: func() ([]byte, error) {
					if tt.plan == "" {
						return nil, fs.ErrNotExist
					}
					return []byte(tt.plan), nil
				},
				load: func() (agent.Config, func() agent.Runner, error) {
					cfg, err := agent.Load(fstest.MapFS{
						"claude.yaml":       {Data: []byte("auth: { mode: oauth_token }\nmodels: { default: claude-sonnet-5-5 }\ndefaults: { model: default, max_turns: 40, timeout: 20m }\n")},
						"agents/retro.yaml": {Data: []byte("name: retro\nprompt: p.md\ntools: { allow: [Read] }\n")},
						"p.md":              {Data: []byte("prompt")},
					})
					return cfg, func() agent.Runner { return runner }, err
				},
			}
			if err := st.run(ctx); err != nil {
				t.Fatalf("run = %v, want nil", err)
			}
			if len(runner.tasks) != tt.calls {
				t.Fatalf("%d calls, want %d", len(runner.tasks), tt.calls)
			}
			if tt.name == "plan without an Overview" && !strings.Contains(runner.tasks[0], "The Overview section of docs/plans/harness-improvements.md was not found.") {
				t.Errorf("task misses the note:\n%s", runner.tasks[0])
			}
			is, _ := mem.GetIssue(ctx, 7)
			if is.Body != "" {
				t.Errorf("the digest's body changed: %q", is.Body)
			}
			open, _ := mem.ListIssues(ctx, forge.ListFilter{Open: true})
			if len(open)-1 != tt.opened {
				t.Errorf("%d issues opened, want %d", len(open)-1, tt.opened)
			}
			comments := mem.Comments[7]
			switch {
			case tt.comment == "" && len(comments) != 0:
				t.Errorf("comments %q, want none", comments)
			case tt.comment != "" && (len(comments) != 1 || !strings.Contains(comments[0], tt.comment)):
				t.Errorf("comments %q, want one with %q", comments, tt.comment)
			}
			if tt.off && (logs.Len() != 0 || stdout.Len() != 0) {
				t.Errorf("--no-retro wrote: log %q, stdout %q", logs.String(), stdout.String())
			}
			if tt.failComment && !strings.Contains(logs.String(), "502 bad gateway") {
				t.Errorf("the comment's failure is not logged: %s", logs.String())
			}
			for _, want := range tt.stdout {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("stdout misses %q:\n%s", want, stdout.String())
				}
			}
		})
	}
}
