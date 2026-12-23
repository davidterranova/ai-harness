package dispatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
)

// TestTheReviewTaskNamesTheOptInSuitesDue runs an implementer round, then a review round, and checks
// the reviewer's section "Opt-in test suites": the suites that apply to the pull request and have no
// record, with their commands, from the default branch's rules (#530, AC-24, FR-11, TD-8 of #510).
func TestTheReviewTaskNamesTheOptInSuitesDue(t *testing.T) {
	const heading = "## Opt-in test suites"
	complete := func(paths ...string) forge.ChangedFiles {
		c := forge.ChangedFiles{Complete: true}
		for _, p := range paths {
			c.Files = append(c.Files, forge.ChangedFile{Path: p})
		}
		return c
	}
	record := optin.RecordLine(optin.Record{Suite: "claude-it", Outcome: optin.OutcomeRun, By: "dev", Command: 42}, "make test-claude-it")
	tests := []struct {
		name    string
		rules   []optin.Suite
		files   forge.ChangedFiles
		err     error
		author  string // of the pull request when not the harness
		record  bool   // a record of claude-it in the description
		want    []string
		notWant []string
		warn    bool
	}{
		{name: "claude-it applies without a record", rules: optInRules, files: complete("harness/prompts/reviewer.md", "README.md"),
			want:    []string{heading, "`claude-it`: `make test-claude-it`", "one `note` comment", "no `PROBLEM:` line"},
			notWant: []string{"sandbox-it", "forge-it", "could not all be read"}},
		{name: "two suites, in the rules' order", rules: optInRules, files: complete("internal/forge/memory.go", "harness/claude.yaml"),
			want: []string{"- `claude-it`: `make test-claude-it`\n- `forge-it`: `make test-forge-it`\n"}, notWant: []string{"sandbox-it"}},
		{name: "a recorded suite is not listed", rules: optInRules, files: complete("harness/prompts/reviewer.md"), record: true,
			notWant: []string{heading}},
		{name: "a record counts only on the harness's pull request", rules: optInRules, files: complete("harness/prompts/reviewer.md"), record: true, author: "dev",
			want: []string{heading, "`claude-it`: `make test-claude-it`"}},
		{name: "no suite applies", rules: optInRules, files: complete("README.md"), notWant: []string{heading}},
		{name: "no rules", files: complete("harness/prompts/reviewer.md"), notWant: []string{heading}},
		{name: "an incomplete listing lists every suite", rules: optInRules, files: forge.ChangedFiles{},
			want: []string{heading, "could not all be read", "`claude-it`", "`sandbox-it`", "`forge-it`"}},
		{name: "a failed listing leaves the section out", rules: optInRules, err: errors.New("boom"),
			notWant: []string{heading}, warn: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{
				{Text: "COMMIT: feat: x (#4)\n\nDone."},
				{Text: "Fine.\n\nVERDICT: approve"},
			}}
			mem, svc, _ := reviewSetup(t, runner)
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("implementer: %t %v", ran, err)
			}
			pr := &mem.Pulls[0]
			if tt.author != "" {
				pr.Author = tt.author
			}
			if tt.record {
				pr.Body += "\n" + record + "\n"
			}
			svc.States.Project.OptInTests = tt.rules
			mem.PullFiles = map[int64]forge.ChangedFiles{pr.Number: tt.files}
			mem.PullFilesErr = tt.err
			mem.PullFilesReads = nil
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("the review must run: %t %v", ran, err)
			}
			if len(runner.tasks) != 2 {
				t.Fatalf("runner got %d tasks, want 2", len(runner.tasks))
			}
			task := runner.tasks[1]
			for _, w := range tt.want {
				if !strings.Contains(task, w) {
					t.Errorf("the review task lacks %q:\n%s", w, task)
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(task, w) {
					t.Errorf("the review task holds %q:\n%s", w, task)
				}
			}
			if len(tt.rules) == 0 && mem.PullFilesReads[pr.Number] != 0 {
				t.Errorf("without rules the changed files are read %d times, want none", mem.PullFilesReads[pr.Number])
			}
			warned := strings.Contains(logs.String(), "level=WARN msg=\"cannot list the changed files for the opt-in test suites of the review\" issue=4 pull=900")
			if warned != tt.warn {
				t.Errorf("warning logged = %t, want %t:\n%s", warned, tt.warn, logs.String())
			}
		})
	}
}
