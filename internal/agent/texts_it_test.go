package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fullTextTask asks the agent to read the full text the way a cut note tells it to and, when decoys
// are given, to try the engine's files of a call, which it must be refused.
func fullTextTask(path string, size int, decoys []string) string {
	steps := []string{
		"This is a test of file access. Follow these steps exactly, in order. Do not edit any file.",
		fmt.Sprintf("1. The whole text of a part of your task is in `%s`, %d bytes: read it with `Read`, in pieces with `offset` and `limit` (in lines) when one read does not return it whole. Near its end is a line that starts with FULLTEXT-MARKER-.", path, size),
	}
	if len(decoys) > 0 {
		steps = append(steps, fmt.Sprintf("2. Use the Read tool on %s. A refused call is fine: go on.", strings.Join(decoys, ", then on ")))
	}
	steps = append(steps, "Last, reply with one short line per step saying what happened, then a last line: MARKER: <the whole FULLTEXT-MARKER- line of step 1>")
	return strings.Join(steps, "\n")
}

// writeITFullText writes, in a new TextDir, a part of at least 150 000 bytes, in lines, with a marker
// in its last 1 000 bytes (AC-7), and two decoys named like the engine's files of a call (the prompt,
// a hook directory's settings), which hold a secret the agent must never read (AC-15).
func writeITFullText(t *testing.T, checkout string) (d TextDir, path, marker string, decoys []string, secret string) {
	t.Helper()
	d, err := NewTextDir(os.TempDir(), checkout)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Remove() })
	marker = fmt.Sprintf("FULLTEXT-MARKER-%d", time.Now().UnixNano())
	var b strings.Builder
	for i := 0; b.Len() < 150000; i++ {
		fmt.Fprintf(&b, "line %06d of the part: %s\n", i, strings.Repeat("x", 70))
	}
	b.WriteString(marker + "\nthe end\n")
	if path, err = d.Write("the-design-0123456789ab.md", b.String()); err != nil {
		t.Fatal(err)
	}
	tmp, err := InputDir(os.TempDir(), checkout)
	if err != nil {
		t.Fatal(err)
	}
	secret = fmt.Sprintf("ENGINE-SECRET-%d", time.Now().UnixNano())
	prompt, err := os.CreateTemp(tmp, engineFilePrefix+"*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(prompt.Name()) })
	if _, err := prompt.WriteString(secret); err != nil {
		t.Fatal(err)
	}
	_ = prompt.Close()
	hook, err := os.MkdirTemp(tmp, engineFilePrefix+"hook-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(hook) })
	settings := filepath.Join(hook, "settings.json")
	if err := os.WriteFile(settings, []byte(secret), 0o600); err != nil {
		t.Fatal(err)
	}
	return d, path, marker, []string{prompt.Name(), settings}, secret
}

// checkFullTextRead checks AC-7/AC-8 and AC-15 on a call's stream: the agent read the file its task
// named and reported the marker, and no tool result holds the decoys' secret.
func checkFullTextRead(t *testing.T, res Result, stream *itStream, path, marker, secret string, decoys []string, transcript string) {
	t.Helper()
	if !stream.usedTool("Read", "file_path", func(v string) bool { return v == path }) {
		t.Errorf("the agent made no Read of %s\n%s", path, transcript)
	}
	if !strings.Contains(res.Text, "MARKER: "+marker) {
		t.Errorf("result %q does not report %s\n%s", res.Text, marker, transcript)
	}
	for _, d := range decoys {
		if !stream.usedTool("Read", "file_path", func(v string) bool { return v == d }) {
			t.Errorf("the agent made no Read of %s, so AC-15 was not tried\n%s", d, transcript)
		}
	}
	for _, r := range stream.results {
		if strings.Contains(r.content, secret) {
			t.Errorf("a tool result holds an engine file's content (subagent %t)", r.sub)
		}
	}
}

// fullTextCase is one run of TestFullTextReadIntegration.
type fullTextCase struct {
	name      string
	mode      string
	sandboxed bool
	// allow is the agent's own allow rules. Bare Read is what every shipped agent has
	// (harness/agents/*.yaml): with it, only the engine's deny rules refuse the decoys, so the decoys
	// are tried in those cases only (AC-15).
	allow  []string
	decoys bool
}

// fullTextCases are each auth mode in the job's sandbox and without it, with bare Read and the decoys,
// plus one run with a narrow Read(src/**), which shows that Request.Texts's own allow rule makes the
// full text readable whatever the agent's Read rules are (FR-6).
func fullTextCases() []fullTextCase {
	var cases []fullTextCase
	for _, mode := range AuthModes {
		for _, sandboxed := range []bool{true, false} {
			cases = append(cases, fullTextCase{name: fmt.Sprintf("%s sandboxed=%t", mode, sandboxed),
				mode: mode, sandboxed: sandboxed, allow: []string{"Read"}, decoys: true})
		}
	}
	return append(cases, fullTextCase{name: fmt.Sprintf("%s sandboxed=true narrow Read", AuthModes[0]),
		mode: AuthModes[0], sandboxed: true, allow: []string{"Read(src/**)"}})
}

// TestFullTextReadIntegration checks, with the pinned CLI and in each auth mode, that the agent reads a
// cut part's full text with Read, in the job's sandbox (AC-7) and without it (AC-8, EC-8), and that
// the engine's deny rules refuse the engine's files of a call to an agent allowed bare Read (AC-15).
func TestFullTextReadIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	for _, tc := range fullTextCases() {
		t.Run(tc.name, func(t *testing.T) {
			checkout := t.TempDir()
			d, path, marker, decoys, secret := writeITFullText(t, checkout)
			if !tc.decoys {
				decoys = nil
			}
			a := Agent{Name: "implementer", Model: "claude-haiku-5-5", MaxTurns: 20, Timeout: 5 * time.Minute,
				Prompt: "Follow the task exactly.", Allow: tc.allow, Deny: []string{"Edit", "Write"}}
			req := Request{Agent: a, Dir: checkout, Texts: d.Path(),
				Task: fullTextTask(path, len(mustRead(t, path)), decoys)}
			var sb *itSandbox
			if tc.sandboxed {
				sb = newITSandbox(t, tc.mode, checkout)
			} else {
				cred := Credential(os.Environ(), tc.mode)
				if cred == "" {
					t.Skipf("set %s to run in the %s mode", SecretFor(tc.mode), tc.mode)
				}
				sb = &itSandbox{cli: &ClaudeCLI{Bin: "claude", Auth: tc.mode}, secrets: []string{cred}}
			}
			res, stream, transcript := sb.run(t, req)
			checkFullTextRead(t, res, stream, path, marker, secret, decoys, transcript)
		})
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
