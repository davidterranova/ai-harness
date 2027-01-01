package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/advise"
)

// adviseSetup writes a setup whose jobs share self-hosted runners, in a directory that is no git checkout.
func adviseSetup(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, filepath.FromSlash(advise.ProjectFile))
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	const text = "workflows:\n  default: feature\n  enabled: {feature: latest}\nrunners:\n  agent: {runs_on: self-hosted}\n  sync: {runs_on: self-hosted}\n"
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// advised runs `harness advise`. The command fails the test when it reads the environment (NFR-2).
func advised(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errOut bytes.Buffer
	err = run(context.Background(), append([]string{"advise"}, args...), &out, &errOut, func(name string) string {
		t.Errorf("advise reads the variable %s", name)
		return ""
	})
	return out.String(), errOut.String(), err
}

// TestAdviseContract holds the names callers rely on (AC-28, NFR-5). Change no literal here: a renamed
// identifier, field, status or flag breaks the callers.
func TestAdviseContract(t *testing.T) {
	for _, tt := range []struct{ got, want string }{
		{string(advise.RunnersShared), "runners-shared"},
		{string(advise.CIWorkflowsUnset), "ci-workflows-unset"},
		{string(advise.CIWorkflowsUnknown), "ci-workflows-unknown"},
		{string(advise.GeneratedFilesOutdated), "generated-files-outdated"},
		{string(advise.HarnessEventMissing), "harness-event-missing"},
		{string(advise.StatusImprovements), "improvements"},
		{string(advise.StatusIncomplete), "incomplete"},
		{string(advise.StatusNone), "none"},
		{strings.Join(advise.Formats, " "), "text json"},
	} {
		if tt.got != tt.want {
			t.Errorf("%q is renamed to %q", tt.want, tt.got)
		}
	}

	raw, err := json.Marshal(advise.Result{
		Improvements: []advise.Improvement{{MinRelease: "v1.0.0"}},
		Unchecked:    []advise.Unchecked{{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]json.RawMessage
	var improvements, unchecked []map[string]any
	for _, part := range []struct {
		raw  func() []byte
		into any
	}{
		{func() []byte { return raw }, &result},
		{func() []byte { return result["improvements"] }, &improvements},
		{func() []byte { return result["unchecked"] }, &unchecked},
	} {
		if err := json.Unmarshal(part.raw(), part.into); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	checkNames(t, "fields of the result", slices.Collect(maps.Keys(result)), "improvements", "status", "unchecked")
	checkNames(t, "fields of an improvement", slices.Collect(maps.Keys(improvements[0])), "action", "docs_url", "found", "id", "min_release", "why")
	checkNames(t, "fields of an undone check", slices.Collect(maps.Keys(unchecked[0])), "id", "reason")

	var flags []string
	fs, _ := adviseFlags(io.Discard)
	fs.VisitAll(func(f *flag.Flag) { flags = append(flags, f.Name) })
	checkNames(t, "flags", flags, "default-branch", "dir", "format", "platform", "private", "unreadable")
}

func checkNames(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

// TestAdviseRefusesASetupItCannotRead: exit 1, nothing on stdout, and the cause (AC-7, EC-1, EC-2).
func TestAdviseRefusesASetupItCannotRead(t *testing.T) {
	empty := t.TempDir()
	file := filepath.Join(empty, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(empty, "missing")
	tests := []struct {
		name, dir string
		want      []string
	}{
		{"no directory", missing, []string{missing, "no such file or directory"}},
		{"not a directory", file, []string{file, "not a directory"}},
		{"not onboarded", empty, []string{empty, advise.ProjectFile, "not onboarded", "--unreadable"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, _, err := advised(t, "--format", "json", "--dir", tt.dir)
			if err == nil || stdout != "" {
				t.Fatalf("err = %v, stdout = %q; want an error and no output", err, stdout)
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not mention %q", err, w)
				}
			}
		})
	}
}

// TestAdviseRefusesAnInvalidCall: exit 1, nothing on stdout, and the faulty flag or argument (AC-8, EC-3).
func TestAdviseRefusesAnInvalidCall(t *testing.T) {
	dir := adviseSetup(t)
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown format", []string{"--format", "xml"}, "-format"},
		{"empty format", []string{"--format", ""}, "-format"},
		{"unknown platform", []string{"--platform", "gitlab"}, "-platform"},
		{"empty platform", []string{"--platform", ""}, "-platform"},
		{"empty default branch", []string{"--default-branch", ""}, "-default-branch"},
		{"empty unreadable", []string{"--unreadable", ""}, "-unreadable"},
		{"absolute unreadable", []string{"--unreadable", "/etc/passwd"}, "-unreadable"},
		{"unreadable outside", []string{"--unreadable", "a/../../b"}, "-unreadable"},
		{"second unreadable outside", []string{"--unreadable", "a", "--unreadable", ".."}, "-unreadable"},
		{"extra argument", []string{"--private", "owner/repo"}, "owner/repo"},
		{"unknown flag", []string{"--repo", "x"}, "-repo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, _, err := advised(t, append([]string{"--dir", dir}, tt.args...)...)
			if err == nil || stdout != "" {
				t.Fatalf("err = %v, stdout = %q; want an error and no output", err, stdout)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not name %q", err, tt.want)
			}
		})
	}
}

// TestAdviseReadsTheCurrentDirectory: without --dir, the result is that of the current directory (AC-32).
func TestAdviseReadsTheCurrentDirectory(t *testing.T) {
	dir := adviseSetup(t)
	t.Chdir(t.TempDir())
	elsewhere, _, err := advised(t, "--dir", dir, "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	here, _, err := advised(t, "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	if here != elsewhere || !strings.Contains(here, `"id": "runners-shared"`) {
		t.Errorf("without --dir:\n%s\nwith --dir:\n%s", here, elsewhere)
	}
}

// TestAdvisePrintsTheResult: text is the default, every flag is accepted, a declared path reaches the
// checks, whatever its spelling, and the exit code is 0 in each case (FR-2, FR-6, FR-17, FR-18).
func TestAdvisePrintsTheResult(t *testing.T) {
	dir := adviseSetup(t)
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"default", nil, "Status: improvements"},
		{"text", []string{"--format", "text"}, "Status: improvements"},
		{"json", []string{"--format", "json"}, `"status": "improvements"`},
		{"every fact", []string{"--platform", "github", "--default-branch", "main", "--private", "--unreadable", "docs"}, "Status: improvements"},
		{"declared twice", []string{"--unreadable", "docs", "--unreadable", "./.ai-harness/"}, "Status: incomplete"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stdout, stderr, err := advised(t, append([]string{"--dir", dir}, tt.args...)...)
			if err != nil || stderr != "" {
				t.Fatalf("err = %v, stderr = %q", err, stderr)
			}
			if !strings.Contains(stdout, tt.want) {
				t.Errorf("stdout lacks %q:\n%s", tt.want, stdout)
			}
		})
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Errorf("the directory holds %v, %v; want the setup alone (NFR-8)", entries, err)
	}
}
