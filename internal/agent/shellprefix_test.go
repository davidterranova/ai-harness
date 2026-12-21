package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeHarness writes a harness stand-in: a shell script with body.
func fakeHarness(t *testing.T, body string) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "harness")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"+body), 0o700); err != nil {
		t.Fatal(err)
	}
	return exe
}

// #474 FR-3: the preflight's call files are a real call's, and its prefix runs as the CLI runs it: one
// program, the command its only argument, in the checkout, with the call's TMPDIR.
func TestWriteCallFilesRunsThePrefixAsTheCLIDoes(t *testing.T) {
	exe := fakeHarness(t, "for a in \"$@\"; do printf '%s\\n' \"$a\"; done\necho \"pwd=$(pwd)\"\necho \"tmp=$TMPDIR\"\n")
	dir := t.TempDir()
	files, err := WriteCallFiles(context.Background(), Request{Dir: dir, Base: "main"}, exe, &HookSandbox{Policy: "/run/p.json", HostTmp: "/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	defer files.Remove()
	b, err := os.ReadFile(files.h.settingsPath())
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal(b, &settings); err != nil {
		t.Fatal(err)
	}
	p := files.ShellPrefix([]string{"PATH=" + os.Getenv("PATH")})
	if p.Path != settings.Env["CLAUDE_CODE_SHELL_PREFIX"] {
		t.Errorf("prefix %q, the settings name %q", p.Path, settings.Env["CLAUDE_CODE_SHELL_PREFIX"])
	}
	command := `git rev-parse --verify "$HARNESS_BASE" && echo 'a b'`
	out, err := p.Run(context.Background(), command)
	if err != nil {
		t.Fatalf("Run: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if i := slices.Index(lines, "--"); i < 0 || i != len(lines)-4 || lines[i+1] != command {
		t.Errorf("the command is not the one argument after --:\n%s", out)
	}
	for _, w := range []string{"pwd=" + dir, "tmp=" + files.h.tmpDir()} {
		if !slices.Contains(lines, w) {
			t.Errorf("output misses %q:\n%s", w, out)
		}
	}
	cfg, err := ReadHookSandbox(filepath.Join(files.h.dir, SandboxPrefixConfig))
	if err != nil || cfg.Base != "main" {
		t.Errorf("sandbox configuration = %+v, %v; want the run's base", cfg, err)
	}
	files.Remove()
	if _, err := os.Stat(files.h.dir); err == nil {
		t.Error("Remove left the call's files")
	}
}

// #474 AC-1: a prefix written as a program with arguments, the form before PR #467, does not run.
func TestAPrefixWithArgumentsFails(t *testing.T) {
	exe := fakeHarness(t, "exit 0\n")
	p := ShellPrefix{Path: exe + " sandbox-exec --sandbox x --", Dir: t.TempDir()}
	if _, err := p.Run(context.Background(), "true"); err == nil {
		t.Fatal("a prefix with arguments ran")
	}
}

// #474: the prefix's status is the command's, and the output comes back with the error.
func TestShellPrefixRunReturnsTheStatusAndOutput(t *testing.T) {
	exe := fakeHarness(t, "echo 'fatal: not a git repository' >&2\nexit 128\n")
	out, err := ShellPrefix{Path: exe, Dir: t.TempDir()}.Run(context.Background(), "git status")
	if err == nil || !strings.Contains(err.Error(), "exit status 128") || !strings.Contains(out, "not a git repository") {
		t.Errorf("out %q, err %v", out, err)
	}
}

// #474 NFR-2: a prefix that hangs is killed, with its children, when the context ends.
func TestShellPrefixRunStopsWithItsContext(t *testing.T) {
	exe := fakeHarness(t, "sleep 60 &\nsleep 60\n")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := (ShellPrefix{Path: exe, Dir: t.TempDir()}).Run(ctx, "x"); err == nil {
		t.Fatal("a hung prefix passed")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Run returned after %s", d)
	}
}

// #474: the preflight needs a sandbox to write a prefix for.
func TestWriteCallFilesNeedsASandbox(t *testing.T) {
	if _, err := WriteCallFiles(context.Background(), Request{Dir: t.TempDir()}, "/opt/harness", nil); err == nil {
		t.Fatal("wrote call files without a sandbox")
	}
}

// #474 FR-8, AC-2: the subagents the plan offers are those of the --agents file, with their tools; a
// main agent whose tools all write gives the scout none.
func TestSubagentsAndResolves(t *testing.T) {
	on := Delegation{On: true, M2: "m2", MaxTurns: 3}
	tests := []struct {
		name     string
		d        Delegation
		allow    []string
		want     []string
		resolves bool
	}{
		{"off", Delegation{Off: ReasonCatalog}, []string{"Read"}, nil, false},
		{"tools", on, []string{"Read", "Edit", "Bash(go test:*)"}, []string{"Read", "Bash(go test:*)"}, true},
		{"only writing tools", on, []string{"Edit", "Write"}, nil, false},
	}
	const exe = "/opt/harness"
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			subs := tt.d.Subagents(tt.allow, nil, exe)
			if !tt.d.On {
				if subs != nil || tt.d.Definitions(tt.allow, nil, exe) != "" {
					t.Fatalf("subagents %v without delegation", subs)
				}
				return
			}
			if len(subs) != 1 || subs[0].Name != SubagentScout || !slices.Equal(subs[0].Tools, tt.want) || subs[0].Resolves() != tt.resolves {
				t.Fatalf("subagents = %+v", subs)
			}
			defs, _, _ := tt.d.subagentArgs(tt.allow, nil, scoutGuard(exe))
			if defs != tt.d.Definitions(tt.allow, nil, exe) {
				t.Error("Definitions differ from the --agents file")
			}
		})
	}
	// Without a harness executable the scout gets no Bash (#468), as the --agents file of such a call.
	if subs := on.Subagents([]string{"Bash"}, nil, ""); len(subs) != 1 || subs[0].Resolves() {
		t.Errorf("subagents without a guard = %+v, want a scout with no tool", subs)
	}
	for _, tools := range [][]string{{""}, {"(x)"}, {}} {
		if (Subagent{Tools: tools}).Resolves() {
			t.Errorf("%q resolves", tools)
		}
	}
}
