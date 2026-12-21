package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/preflight"
)

// prefixHarness writes a harness stand-in for the shell prefix: `sandbox-exec … --dir <d> … -- <command>`
// runs the command with bash in d, and records that it ran. It never runs claude.
func prefixHarness(t *testing.T) (exe, ran string) {
	t.Helper()
	dir := t.TempDir()
	exe, ran = filepath.Join(dir, "harness"), filepath.Join(dir, "ran")
	script := "#!/bin/sh\necho x >> '" + ran + "'\nwhile [ \"$1\" != \"--\" ]; do [ \"$1\" = --dir ] && d=\"$2\"; shift; done; shift\ncd \"$d\" && exec bash -c \"$1\"\n"
	if err := os.WriteFile(exe, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return exe, ran
}

// gitCheckout is a new git repository with one commit.
func gitCheckout(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

// #474 FR-3 to FR-8, FR-10, AC-4, AC-5, AC-13: the preflight runs its commands through the call's shell
// prefix, in the checkout, and never starts claude.
func TestRunPreflightGoesThroughTheShellPrefix(t *testing.T) {
	t.Setenv("PATH", os.Getenv("PATH")) // the sandbox's PATH, as the prefix stand-in runs bash with it
	scout := []agent.Subagent{{Name: agent.SubagentScout, Tools: []string{"Read"}}}
	tests := []struct {
		name     string
		dir      func(t *testing.T) string
		checks   []string
		subs     []agent.Subagent
		statuses string
		failed   string
		reason   string
	}{
		{"healthy, nothing to check", gitCheckout, nil, nil,
			"sandbox=passed shell-prefix=passed git=passed base=skipped checks=skipped subagents=skipped", "", ""},
		{"checks and subagents", gitCheckout, []string{"GOFLAGS=-mod=mod sh -c true", "cd . && sh -c true", "./bin/lint run"}, scout,
			"sandbox=passed shell-prefix=passed git=passed base=skipped checks=passed subagents=passed", "", ""},
		{"a check's word is missing", gitCheckout, []string{"no-such-tool-474 test"}, nil,
			"sandbox=passed shell-prefix=passed git=passed base=skipped checks=failed subagents=skipped", preflight.CheckChecks, "`no-such-tool-474`"},
		{"no repository", func(t *testing.T) string { return t.TempDir() }, nil, nil,
			"sandbox=passed shell-prefix=passed git=failed base=skipped checks=skipped subagents=skipped", preflight.CheckGit, "git does not work"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sb, _ := testSandbox(t)
			exe, ran := prefixHarness(t)
			sb.Exe = exe
			rep := runPreflight(context.Background(), sb, agent.Request{Dir: tt.dir(t)}, tt.checks, tt.subs)
			var got []string
			for _, r := range rep.Results {
				got = append(got, r.Check+"="+string(r.Status))
			}
			if s := strings.Join(got, " "); s != tt.statuses {
				t.Fatalf("got %s\nwant %s\n%+v", s, tt.statuses, rep.Results)
			}
			if _, err := os.Stat(ran); err != nil {
				t.Error("no command ran through the shell prefix")
			}
			if tt.failed == "" {
				return
			}
			var pe *preflight.Error
			if !errors.As(rep.Err(), &pe) || pe.Check != tt.failed || !strings.Contains(pe.Reason, tt.reason) {
				t.Errorf("Err = %v", rep.Err())
			}
		})
	}
}

// #474 EC-5, AC-15, AC-16, NFR-3: when the sandbox cannot start, no command runs, and the error is the
// sandbox's own start error.
func TestRunPreflightWithoutASandboxRunsNothing(t *testing.T) {
	sb, _ := testSandbox(t)
	exe, ran := prefixHarness(t)
	sb.Exe = exe
	sb.Err = errors.New("bwrap is not installed")
	rep := runPreflight(context.Background(), sb, agent.Request{Dir: t.TempDir(), Base: "main"}, []string{"make"}, nil)
	if _, err := os.Stat(ran); err == nil {
		t.Error("a command ran though the sandbox cannot start")
	}
	var se *agent.StartError
	if !errors.As(rep.Err(), &se) || !errors.Is(rep.Err(), sb.Err) {
		t.Errorf("Err = %v, want the sandbox's start error", rep.Err())
	}
	var out bytes.Buffer
	err := printDoctor(&out, rep)
	if err == nil {
		t.Error("doctor passed")
	}
	for _, w := range []string{"sandbox: failed: ", "shell-prefix: skipped: the sandbox cannot start", "subagents: skipped", "duration: "} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("output misses %q:\n%s", w, out.String())
		}
	}
}

// #474 FR-1, FR-2, AC-13: the doctor prints a line per check and the duration, and passes when no check
// failed; a failed check prints its output's excerpt and fails.
func TestPrintDoctor(t *testing.T) {
	rep := preflight.Run(context.Background(), preflight.Input{Exec: func(context.Context, string) (string, error) { return "", nil }})
	var out bytes.Buffer
	if err := printDoctor(&out, rep); err != nil {
		t.Fatal(err)
	}
	want := []string{"sandbox: passed", "shell-prefix: passed", "git: passed", "base: skipped: the run has no base",
		"checks: skipped: the project has no checks", "subagents: skipped: the run does not delegate"}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != len(want)+1 || !strings.HasPrefix(lines[len(lines)-1], "duration: ") {
		t.Fatalf("output:\n%s", out.String())
	}
	for i, w := range want {
		if lines[i] != w {
			t.Errorf("line %d = %q, want %q", i, lines[i], w)
		}
	}

	rep = preflight.Run(context.Background(), preflight.Input{Exec: func(_ context.Context, c string) (string, error) {
		if strings.HasPrefix(c, "git") {
			return "fatal: not a git repository", errors.New("exit status 128")
		}
		return "", nil
	}})
	out.Reset()
	if err := printDoctor(&out, rep); err == nil || !strings.Contains(err.Error(), "git") {
		t.Errorf("err = %v", err)
	}
	if !strings.Contains(out.String(), "git: failed: git does not work in the checkout\n    fatal: not a git repository\n") {
		t.Errorf("output:\n%s", out.String())
	}
}

// #474 AC-13, EC-3, A-9: the doctor checks the scout of every agent of this repository's harness whose
// plan delegates, named with its agent; with delegation off in project.yaml it checks none, and the
// subagents check is skipped.
func TestDoctorSubagents(t *testing.T) {
	harness, err := filepath.Abs("../../harness")
	if err != nil {
		t.Fatal(err)
	}
	agents, err := agent.Load(os.DirFS(harness))
	if err != nil {
		t.Fatal(err)
	}
	var delegating []string
	for _, name := range agents.Names() {
		a, err := agents.Agent(name)
		if err != nil {
			t.Fatal(err)
		}
		if agents.Plan(a, false).On {
			delegating = append(delegating, agent.SubagentScout+" (of "+a.Name+")")
		}
	}
	if len(delegating) == 0 {
		t.Fatal("no agent of the harness delegates: the test checks nothing")
	}
	tests := []struct {
		name       string
		projectOff bool
		want       []string
		status     preflight.Status
	}{
		{"delegation off in project.yaml", true, nil, preflight.Skipped},
		{"delegation on", false, delegating, preflight.Passed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			subs, err := doctorSubagents(agents, tt.projectOff, "/opt/harness")
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, s := range subs {
				names = append(names, s.Name)
				if len(s.Tools) == 0 {
					t.Errorf("%s has no tool", s.Name)
				}
			}
			if strings.Join(names, ",") != strings.Join(tt.want, ",") {
				t.Errorf("subagents = %v, want %v", names, tt.want)
			}
			exec := func(context.Context, string) (string, error) { return "", nil }
			rep := preflight.Run(context.Background(), preflight.Input{Exec: exec, Subagents: subs})
			for _, r := range rep.Results {
				if r.Check == preflight.CheckSubagents && r.Status != tt.status {
					t.Errorf("subagents: %s (%s), want %s", r.Status, r.Reason, tt.status)
				}
			}
			if (rep.Err() == nil) != (tt.status != preflight.Failed) {
				t.Errorf("Err() = %v", rep.Err())
			}
		})
	}
}

// #474 EC-12, AC-16, AC-21: the doctor fails on an invalid project.yaml with its validation error; with
// none and no bwrap, it reports the sandbox as failed and the rest as skipped, and fails.
func TestRunDoctor(t *testing.T) {
	harness, err := filepath.Abs("../../harness")
	if err != nil {
		t.Fatal(err)
	}
	getenv := func(string) string { return "" }
	t.Run("invalid project.yaml", func(t *testing.T) {
		bad := filepath.Join(t.TempDir(), "project.yaml")
		if err := os.WriteFile(bad, []byte("checks: [\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := run(context.Background(), []string{"doctor", "--harness", harness, "--project", bad}, &out, &bytes.Buffer{}, getenv); err == nil {
			t.Fatal("doctor passed with an invalid project.yaml")
		}
		if out.Len() != 0 {
			t.Errorf("checks ran: %s", out.String())
		}
	})
	t.Run("no project.yaml and no bwrap", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		var out bytes.Buffer
		err := run(context.Background(), []string{"doctor", "--harness", harness, "--project", filepath.Join(t.TempDir(), "missing.yaml"), "--base", "main"}, &out, &bytes.Buffer{}, getenv)
		if err == nil {
			t.Fatalf("doctor passed without bwrap:\n%s", out.String())
		}
		for _, w := range []string{"sandbox: failed: ", "shell-prefix: skipped", "git: skipped", "base: skipped", "checks: skipped", "duration: "} {
			if !strings.Contains(out.String(), w) {
				t.Errorf("output misses %q:\n%s", w, out.String())
			}
		}
	})
}
