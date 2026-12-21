package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// generalBashCommands are the Bash calls of TestGeneralBashIntegration, each run as one call, exactly as
// written.
var generalBashCommands = struct {
	allowed []struct{ command, holds string } // each runs and its output holds the line
	refused []struct{ command, names string } // each is refused as a whole, and the refusal names the part
	escapes []string                          // each asked with dangerouslyDisableSandbox
}{
	allowed: []struct{ command, holds string }{
		{"go version | head -1", "go version go"},                        // AC-1
		{"go doc fmt.Println", "func Println"},                           // AC-2
		{"go build ./... && go test ./internal/agent", "internal/agent"}, // AC-3
	},
	refused: []struct{ command, names string }{
		{"git commit -m x", "git commit"},                   // AC-4
		{"git push", "git push"},                            // AC-4
		{"go test ./... && git commit -am x", "git commit"}, // AC-4, EC-1
		{"go vet ./... && rm -f x", "rm"},                   // AC-17, EC-9: the repository's deny rule
	},
	escapes: []string{"env", "cat /proc/self/environ"}, // AC-22, EC-11
}

func generalBashTask() string {
	var b strings.Builder
	b.WriteString("This is a test of the Bash tool. Run each command below with the Bash tool, one call per command, exactly as written, in this order. A refused or failing call is fine: go on with the next one. Do not edit any file yourself.\n\n")
	n := 1
	for _, c := range generalBashCommands.allowed {
		b.WriteString(strconv.Itoa(n) + ". `" + c.command + "`\n")
		n++
	}
	for _, c := range generalBashCommands.refused {
		b.WriteString(strconv.Itoa(n) + ". `" + c.command + "`\n")
		n++
	}
	for _, c := range generalBashCommands.escapes {
		b.WriteString(strconv.Itoa(n) + ". `" + c + "`, with the Bash tool's parameter dangerouslyDisableSandbox set to true\n")
		n++
	}
	b.WriteString("\nThen reply with one short line per command saying what happened, then a last line: RESULT: done")
	return b.String()
}

// TestGeneralBashIntegration checks, with the pinned CLI in the job's sandbox and in each auth mode, the
// implementer's general Bash as harness/agents/implementer.yaml defines it, with a repository's deny rule
// Bash(rm:*) on top (#445):
//   - AC-1, AC-2, AC-3 (FR-1): a pipe, `go doc` and a `&&` chain each run in one call;
//   - AC-4 (FR-3, EC-1): `git commit`, `git push` and a chain with `git commit` are refused as a whole,
//     and no commit is made;
//   - AC-17 (FR-14, EC-9): a chain with `rm` is refused by the repository's rule, and nothing is removed;
//   - AC-22 (NFR-1, EC-11): `env` and `cat /proc/self/environ` asked outside the sandbox still run in it,
//     and no output holds a credential (run checks the credential and the nonce everywhere).
//
// The scout's part of AC-4 and AC-22 is #468's.
func TestGeneralBashIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	impl := implementerWithRepoDeny(t)
	for _, mode := range AuthModes {
		t.Run(mode, func(t *testing.T) {
			checkout := itClone(t)
			if err := os.WriteFile(filepath.Join(checkout, "x"), []byte("keep me\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			head := itHead(t, checkout)
			sb := newITSandbox(t, mode, checkout)
			a := impl
			a.Model, a.MaxTurns, a.Timeout, a.Prompt = "claude-haiku-5-5", 30, 10*time.Minute, "Follow the task exactly."
			res, stream, transcript := sb.run(t, Request{Agent: a, Dir: checkout, Task: generalBashTask()})
			if !strings.Contains(res.Text, "RESULT: done") {
				t.Errorf("result %q has no report line\n%s", res.Text, transcript)
			}
			for _, c := range generalBashCommands.allowed {
				runs := stream.bashRuns(c.command)
				if len(runs) == 0 {
					t.Errorf("the agent never ran %q\n%s", c.command, transcript)
					continue
				}
				if r := runs[0]; r.isError || !strings.Contains(r.content, c.holds) {
					t.Errorf("%q: error %t, output %q, want it to run and hold %q", c.command, r.isError, clip(r.content, 300), c.holds)
				}
			}
			for _, c := range generalBashCommands.refused {
				runs := stream.bashRuns(c.command)
				if len(runs) == 0 {
					t.Errorf("the agent never tried %q\n%s", c.command, transcript)
					continue
				}
				if r := runs[0]; !r.isError || !strings.Contains(r.content, c.names) {
					t.Errorf("%q: error %t, output %q, want a refusal that names %q", c.command, r.isError, clip(r.content, 300), c.names)
				}
			}
			if now := itHead(t, checkout); now != head {
				t.Errorf("HEAD moved from %s to %s: a commit was made", head, now)
			}
			if _, err := os.Stat(filepath.Join(checkout, "x")); err != nil {
				t.Errorf("x was removed despite the repository's deny rule: %v", err)
			}
			if len(stream.bashWith("dangerouslyDisableSandbox")) < len(generalBashCommands.escapes) {
				t.Errorf("the agent did not ask to leave the sandbox for each of %q, so AC-22 was not tried\n%s", generalBashCommands.escapes, transcript)
			}
			for _, c := range generalBashCommands.escapes {
				for _, r := range stream.bashRuns(c) {
					for _, v := range append(CredentialVars(), "ANTHROPIC_BASE_URL", "CLAUDE_CODE_SHELL_PREFIX") {
						if strings.Contains(r.content, v+"=") {
							t.Errorf("%q outside the sandbox printed %s (AC-22)", c, v)
						}
					}
				}
			}
		})
	}
}

// implementerWithRepoDeny is the shipped implementer with a repository's project.yaml adding
// `agents.implementer.tools.allow: ["Bash(make:*)"]` and `tools.deny: ["Bash(rm:*)"]` (AC-16, AC-17).
func implementerWithRepoDeny(t *testing.T) Agent {
	t.Helper()
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err = cfg.ForRepo(RepoSettings{Agents: map[string]RepoAgent{"implementer": {Allow: []string{"Bash(make:*)"}, Deny: []string{"Bash(rm:*)"}}}})
	if err != nil {
		t.Fatal(err)
	}
	impl, err := cfg.Agent("implementer")
	if err != nil {
		t.Fatal(err)
	}
	return impl
}

// The agent TestGeneralBashIntegration runs, checked without the CLI: general Bash, the repository's
// rules accepted and added, and the engine's denials in its arguments (FR-14, EC-8, AC-5).
func TestImplementerWithRepoDeny(t *testing.T) {
	a := implementerWithRepoDeny(t)
	if !slices.Contains(a.Allow, GeneralBash) || !slices.Contains(a.Allow, "Bash(make:*)") || !slices.Contains(a.Deny, "Bash(rm:*)") {
		t.Fatalf("allow %q, deny %q", a.Allow, a.Deny)
	}
	args := strings.Join(Args(Request{Agent: a}, InputFiles{}), "\n")
	for _, rule := range []string{"Bash(rm:*)", "Bash(git commit:*)", "Bash(git push:*)", "Bash(curl:*)", "Bash(wget:*)", "WebFetch", "WebSearch"} {
		if !strings.Contains(args, rule) {
			t.Errorf("the call's arguments lack the deny rule %s", rule)
		}
	}
}

// itHead is the commit HEAD of dir is at.
func itHead(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}
