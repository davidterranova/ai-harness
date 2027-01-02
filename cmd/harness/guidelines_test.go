package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/digest"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// put writes a file and its directories.
func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// TestGuidelinesAreCheckedBeforeAnyRun: `harness validate` and `harness dispatch` refuse the same
// guidelines directory with the same message, dispatch also in a repository without a project.yaml
// (A-6). dispatch runs with no platform variable, so a refusal comes before it opens the forge, and so
// before any agent (AC-7 to AC-10).
func TestGuidelinesAreCheckedBeforeAnyRun(t *testing.T) {
	tests := map[string]struct {
		setup func(t *testing.T, guidelines string)
		want  []string // the refused paths, under the guidelines directory; none when it is accepted
	}{
		"AC-7, AC-8: four wrong entries": {func(t *testing.T, g string) {
			put(t, filepath.Join(g, "nobody.md"), "x")
			put(t, filepath.Join(g, "sub", "implementer.md"), "x")
			put(t, filepath.Join(g, "refiner.md"), strings.Repeat("a", 8193))
			symlink(t, "nobody.md", filepath.Join(g, "reviewer.md"))
		}, []string{"/nobody.md", "/refiner.md", "/reviewer.md", "/sub"}},
		"AC-9: a file":          {func(t *testing.T, g string) { put(t, g, "x") }, []string{""}},
		"AC-9: a symbolic link": {func(t *testing.T, g string) { symlink(t, t.TempDir(), g) }, []string{""}},
		"AC-10: no directory":   {func(*testing.T, string) {}, nil},
		"AC-10: 8,192 bytes":    {func(t *testing.T, g string) { put(t, filepath.Join(g, "refiner.md"), strings.Repeat("a", 8192)) }, nil},
		"AC-10: empty directory": {func(t *testing.T, g string) {
			if err := os.MkdirAll(g, 0o755); err != nil {
				t.Fatal(err)
			}
		}, nil},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			file, guidelines := filepath.Join(dir, "project.yaml"), filepath.Join(dir, "guidelines")
			put(t, file, "workflows:\n  default: feature\n  enabled:\n    feature: 8\n")
			tc.setup(t, guidelines)
			exec := func(args ...string) error {
				return run(t.Context(), append(args, "--harness", "../../harness", "--project", file), io.Discard, io.Discard, func(string) string { return "" })
			}
			validate := exec("validate")
			dispatched := exec("dispatch", "--issue", "1")
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
			noProject := exec("dispatch", "--issue", "1")
			if dispatched == nil || noProject == nil {
				t.Fatal("dispatch succeeded without a platform")
			}
			if len(tc.want) == 0 {
				if validate != nil {
					t.Errorf("validate = %v, want success", validate)
				}
				for _, err := range []error{dispatched, noProject} {
					if strings.Contains(err.Error(), "guidelines") {
						t.Errorf("dispatch = %v, want no refusal of the guidelines", err)
					}
				}
				return
			}
			if validate == nil {
				t.Fatal("validate succeeded")
			}
			lines := strings.Split(validate.Error(), "\n")
			if len(lines) != len(tc.want) {
				t.Fatalf("validate = %v, want %d lines", validate, len(tc.want))
			}
			for i, p := range tc.want {
				if !strings.HasPrefix(lines[i], `"`+guidelines+p+`": `) {
					t.Errorf("line %d = %q, want it to name %s", i, lines[i], guidelines+p)
				}
			}
			if dispatched.Error() != validate.Error() || noProject.Error() != validate.Error() {
				t.Errorf("dispatch = %v\nwithout project.yaml = %v\nvalidate = %v", dispatched, noProject, validate)
			}
		})
	}
}

// promptRunner keeps the system prompts of its calls.
type promptRunner struct{ prompts []string }

func (r *promptRunner) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	r.prompts = append(r.prompts, req.Agent.SystemPrompt())
	return agent.Result{Text: "RETRO: none — nothing recurred", Turns: 1}, nil
}

// AC-17, AC-18: the retro gets retro.md of the current directory; a refused directory leaves the digest
// as it is, starts no agent, and is noted on the digest issue.
func TestTheRetroReadsTheGuidelinesOfTheCheckout(t *testing.T) {
	harnessDir, err := filepath.Abs("../../harness")
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]struct {
		file    string
		calls   int
		comment string
	}{
		"AC-17: retro.md": {"retro.md", 1, "repository guidelines"},
		"AC-18: refused":  {"nobody.md", 0, `The retro could not start: ".ai-harness/guidelines/nobody.md": `},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			put(t, filepath.Join(dir, ".ai-harness", "guidelines", tc.file), "OUR RULES")
			t.Chdir(dir)
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(7, true, "harness/ignore")
			runner := &promptRunner{}
			st := retroStep{
				svc:  &dispatch.Service{T: mem, Bot: "ai-bot", Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Repo: "o/r", Dir: dir, RunURL: "https://git/run/1"},
				src:  mem,
				repo: digest.Repo{Name: "o/r", Problems: []digest.Problem{{Texts: []string{"no shell"}, Runs: []digest.ProblemRun{{Place: stats.Place{Number: 3, Comment: 1}}}}}},
				body: "the digest", digest: 7, to: time.Now(), serverURL: "https://git", stdout: io.Discard,
				plan: func() ([]byte, error) { return []byte("## Overview\n"), nil },
				load: func() (agent.Config, func() agent.Runner, error) {
					agents, err := retroAgents(harnessDir, project.Config{})
					return agents, func() agent.Runner { return runner }, err
				},
			}
			if err := st.run(t.Context()); err != nil {
				t.Fatalf("run = %v, want nil", err)
			}
			if len(runner.prompts) != tc.calls {
				t.Fatalf("%d agent calls, want %d", len(runner.prompts), tc.calls)
			}
			for _, p := range runner.prompts {
				if !strings.HasSuffix(p, "\n\nOUR RULES") {
					t.Errorf("the retro's prompt does not end with the guidelines:\n%s", p)
				}
			}
			if c := mem.Comments[7]; len(c) != 1 || !strings.Contains(c[0], tc.comment) {
				t.Errorf("comments = %q, want one with %q", c, tc.comment)
			}
			if is, err := mem.GetIssue(t.Context(), 7); err != nil || !is.Open {
				t.Errorf("the digest issue = %+v, %v; want it open", is, err)
			}
		})
	}
}
