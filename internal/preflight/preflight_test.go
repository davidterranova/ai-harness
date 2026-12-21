package preflight

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// fakeExec answers each command it gets with the output and error of the first entry its command
// contains, and records the commands.
type fakeExec struct {
	answers []answer
	calls   []string
}

type answer struct {
	contains, out string
	err           error
}

func (f *fakeExec) run(_ context.Context, command string) (string, error) {
	f.calls = append(f.calls, command)
	for _, a := range f.answers {
		if strings.Contains(command, a.contains) {
			return a.out, a.err
		}
	}
	return "", nil
}

func statuses(rep Report) string {
	var s []string
	for _, r := range rep.Results {
		s = append(s, r.Check+"="+string(r.Status))
	}
	return strings.Join(s, " ")
}

var scout = agent.Subagent{Name: agent.SubagentScout, Tools: []string{"Read", "Bash(go test:*)"}}

// FR-4 to FR-8, EC-1 to EC-3, AC-13: which checks run, pass and are skipped.
func TestRunReportsEachCheck(t *testing.T) {
	tests := []struct {
		name string
		in   Input
		want string
	}{
		{"all skipped that can be", Input{}, "sandbox=passed shell-prefix=passed git=passed base=skipped checks=skipped subagents=skipped"},
		{"all run", Input{Base: "main", Checks: []string{"go test ./..."}, Subagents: []agent.Subagent{scout}},
			"sandbox=passed shell-prefix=passed git=passed base=passed checks=passed subagents=passed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeExec{}
			tt.in.Exec = f.run
			rep := Run(context.Background(), tt.in)
			if got := statuses(rep); got != tt.want {
				t.Errorf("got %s\nwant %s", got, tt.want)
			}
			if rep.Err() != nil {
				t.Errorf("Err = %v", rep.Err())
			}
		})
	}
}

// FR-13, A-12, A-13, AC-1 to AC-5: the first failure stops the preflight, later checks are skipped,
// and the error names the check, quotes its output and says who can fix it.
func TestRunStopsAtTheFirstFailure(t *testing.T) {
	exit := errors.New("exit status 1")
	tests := []struct {
		name      string
		answers   []answer
		in        Input
		check     string
		reason    string
		excerpt   string
		owner     string
		skipAfter []string
	}{
		{"shell prefix", []answer{{"true", "sh: 1: /tmp/x/shell-prefix --flag: not found", errors.New("exit status 127")}}, Input{},
			CheckShellPrefix, "cannot run `true`", "not found", "harness maintainers", []string{CheckGit, CheckBase, CheckChecks, CheckSubagents}},
		{"git", []answer{{"git rev-parse --is-inside-work-tree", "fatal: detected dubious ownership in repository at '/w'", exit}}, Input{},
			CheckGit, "git does not work", "dubious ownership", "harness maintainers", []string{CheckBase}},
		{"base", []answer{{"HARNESS_BASE", "fatal: Needed a single revision", exit}}, Input{Base: "feature/x"},
			CheckBase, "origin/feature/x does not resolve", "Needed a single revision", "base branch", []string{CheckChecks}},
		{"checks", []answer{{"command -v", "not found: npm\n", exit}}, Input{Checks: []string{"go test ./...", "npm test"}},
			CheckChecks, "`npm test`: `npm` is not found", "not found: npm", "project.yaml", []string{CheckSubagents}},
		{"subagents", nil, Input{Subagents: []agent.Subagent{{Name: agent.SubagentScout}}},
			CheckSubagents, "harness-scout resolves to no tool", "", "harness maintainers", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeExec{answers: tt.answers}
			tt.in.Exec = f.run
			rep := Run(context.Background(), tt.in)
			var pe *Error
			if !errors.As(rep.Err(), &pe) || !errors.Is(rep.Err(), agent.ErrCannotStart) {
				t.Fatalf("Err = %v, want a *Error that matches ErrCannotStart", rep.Err())
			}
			if pe.Check != tt.check || !strings.Contains(pe.Reason, tt.reason) || !strings.Contains(pe.Excerpt, tt.excerpt) || !strings.Contains(pe.Owner, tt.owner) {
				t.Errorf("error = %+v", pe)
			}
			if strings.Contains(pe.Error(), "\n") {
				t.Errorf("Error() spans lines: %q", pe.Error())
			}
			for _, r := range rep.Results {
				for _, s := range tt.skipAfter {
					if r.Check == s && (r.Status != Skipped || !strings.Contains(r.Reason, tt.check)) {
						t.Errorf("%s after a failed %s = %+v", s, tt.check, r)
					}
				}
			}
		})
	}
}

// FR-9, EC-5, AC-15, AC-16, NFR-3: a sandbox that cannot start fails the sandbox check, runs no
// command, skips the rest and gives its own error unchanged.
func TestASandboxThatCannotStartRunsNothing(t *testing.T) {
	sbErr := &agent.StartError{Reason: "the sandbox cannot start", Err: errors.New("bwrap is not installed")}
	called := false
	rep := Run(context.Background(), Input{Sandbox: sbErr, Base: "main", Checks: []string{"make"}, Exec: func(context.Context, string) (string, error) {
		called = true
		return "", nil
	}})
	if called {
		t.Error("a command ran though the sandbox cannot start")
	}
	if rep.Err() != sbErr {
		t.Errorf("Err = %v, want the sandbox's error unchanged", rep.Err())
	}
	want := "sandbox=failed shell-prefix=skipped git=skipped base=skipped checks=skipped subagents=skipped"
	if got := statuses(rep); got != want {
		t.Errorf("got %s", got)
	}
	if rep.Results[1].Reason != "the sandbox cannot start" {
		t.Errorf("skip reason = %q", rep.Results[1].Reason)
	}
}

// NFR-2, EC-6, AC-8: a check still running at the limit fails, named, and the preflight ends.
func TestRunStopsAtItsLimit(t *testing.T) {
	hang := func(ctx context.Context, command string) (string, error) {
		if command == shellPrefixCommand {
			return "", nil
		}
		<-ctx.Done()
		return "", ctx.Err()
	}
	start := time.Now()
	rep := Run(context.Background(), Input{Exec: hang, Limit: 50 * time.Millisecond})
	var pe *Error
	if !errors.As(rep.Err(), &pe) || pe.Check != CheckGit || !strings.Contains(pe.Reason, "did not end within 50ms") {
		t.Fatalf("Err = %v", rep.Err())
	}
	if time.Since(start) > 5*time.Second {
		t.Errorf("the preflight ran %s past its limit", time.Since(start))
	}
}

// The job's deadline ending during the preflight is not reported as the preflight's own limit.
func TestRunTellsTheJobsDeadlineFromItsLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rep := Run(ctx, Input{Exec: func(ctx context.Context, _ string) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}})
	var pe *Error
	if !errors.As(rep.Err(), &pe) || pe.Check != CheckShellPrefix || !strings.Contains(pe.Reason, "the job's time ran out") || strings.Contains(pe.Reason, "did not end within") {
		t.Fatalf("Err = %v", rep.Err())
	}
}

// NFR-2: an Exec that ignores its context does not hold the preflight past its limit.
func TestRunDoesNotWaitForAnExecThatIgnoresItsContext(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	rep := Run(context.Background(), Input{Exec: func(context.Context, string) (string, error) {
		<-release
		return "", nil
	}, Limit: 20 * time.Millisecond})
	if f := rep.Failed(); f == nil || f.Check != CheckShellPrefix {
		t.Fatalf("failed = %+v", f)
	}
}

// FR-7, EC-4, EC-14, A-15, AC-14, AC-25: the first word of a check command.
func TestFirstWord(t *testing.T) {
	tests := []struct {
		command, word string
		skipped       bool
	}{
		{"go test ./...", "go", false},
		{"GOFLAGS=-mod=mod go test ./...", "go", false},
		{"A=1 B_2=x make check", "make", false},
		{"cd sub && make test", "cd", false},
		{"cd sub&&make", "cd", false},
		{"test -f x", "test", false},
		{"make;echo", "make", false},
		{"./bin/lint run", "", true},
		{"(cd web && make test)", "", true},
		{"{ make; }", "", true},
		{"${GO:-go} test", "", true},
		{"$GO test", "", true},
		{`A="x y" go test`, "", true},
		{`'go' test`, "", true},
		{"A=1", "", true},
		{"&& x", "", true},
		{"1A=x go", "1A=x", false},
	}
	for _, tt := range tests {
		w, why := FirstWord(tt.command)
		if w != tt.word || (why != "") != tt.skipped {
			t.Errorf("FirstWord(%q) = %q, %q; want %q, skipped %t", tt.command, w, why, tt.word, tt.skipped)
		}
	}
}

// AC-14, AC-25, EC-14: commands whose first word cannot be checked are reported, not failed; the
// others are looked up in one call, each word once.
func TestChecksLooksUpEachWordOnce(t *testing.T) {
	f := &fakeExec{}
	rep := Run(context.Background(), Input{Exec: f.run, Checks: []string{"make tools", "./bin/lint run", "(cd web && make test)", "GOFLAGS=-mod=mod go test ./...", "cd sub && make test"}})
	r := rep.Results[4]
	if r.Status != Passed || !strings.Contains(r.Reason, "`./bin/lint run`") || !strings.Contains(r.Reason, "`(cd web && make test)`") || strings.Contains(r.Reason, "make tools") {
		t.Fatalf("checks = %+v", r)
	}
	var lookups []string
	for _, c := range f.calls {
		if strings.Contains(c, "command -v") {
			lookups = append(lookups, c)
		}
	}
	if len(lookups) != 1 {
		t.Fatalf("lookups = %q", lookups)
	}
	for _, w := range []string{"'make'", "'go'", "'cd'"} {
		if strings.Count(lookups[0], "command -v "+w) != 1 {
			t.Errorf("lookup of %s not once in %q", w, lookups[0])
		}
	}
	if len(f.calls) > 4 {
		t.Errorf("%d prefix calls, want at most 4 (NFR-1)", len(f.calls))
	}
}

// A-15, EC-4, AC-4, AC-14: in a real bash, the lookup finds commands, builtins and keywords, and names
// each word it does not find.
func TestResolveCommandInBash(t *testing.T) {
	bash := func(ctx context.Context, command string) (string, error) {
		out, err := exec.CommandContext(ctx, "bash", "-c", command).CombinedOutput()
		return string(out), err
	}
	rep := Run(context.Background(), Input{Exec: bash, Checks: []string{"cd sub && sh x", "test -f x", "if true; then :; fi", "A=1 sh -c true"}})
	if r := rep.Results[4]; r.Status != Passed {
		t.Fatalf("checks = %+v", r)
	}
	rep = Run(context.Background(), Input{Exec: bash, Checks: []string{"sh -c true", "no-such-tool-474 run"}})
	var pe *Error
	if !errors.As(rep.Err(), &pe) || pe.Check != CheckChecks || pe.Reason != "`no-such-tool-474 run`: `no-such-tool-474` is not found in the sandbox" {
		t.Fatalf("Err = %v", rep.Err())
	}
}

// EC-14: a project whose every check is unchecked skips the check.
func TestChecksSkippedWhenNoWordCanBeChecked(t *testing.T) {
	f := &fakeExec{}
	rep := Run(context.Background(), Input{Exec: f.run, Checks: []string{"./x"}})
	if r := rep.Results[4]; r.Status != Skipped || !strings.Contains(r.Reason, "`./x`") {
		t.Errorf("checks = %+v", r)
	}
}

// AC-19, A-12: the excerpt holds the last lines only.
func TestExcerptKeepsTheLastLines(t *testing.T) {
	var lines []string
	for i := range 50 {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	got := Excerpt(strings.Join(lines, "\n") + "\n\n")
	if n := strings.Count(got, "\n") + 1; n != ExcerptLines {
		t.Errorf("%d lines, want %d", n, ExcerptLines)
	}
	if !strings.HasPrefix(got, "line 30\n") || !strings.HasSuffix(got, "line 49") {
		t.Errorf("excerpt = %q", got)
	}
}
