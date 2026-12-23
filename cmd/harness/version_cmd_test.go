package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
)

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestRunVersion(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantText   string
		wantJSON   bool
		wantErr    string
		wantStderr bool
	}{
		{name: "text", args: []string{"version"}, wantText: Version + "\n"},
		{name: "json", args: []string{"version", "--json"}, wantJSON: true},
		{name: "single dash", args: []string{"version", "-json"}, wantJSON: true},
		{name: "json true", args: []string{"version", "--json=true"}, wantJSON: true},
		{name: "json false", args: []string{"version", "--json=false"}, wantText: Version + "\n"},
		{name: "unknown flag", args: []string{"version", "--yaml"}, wantErr: "yaml", wantStderr: true},
		{name: "positional", args: []string{"version", "json"}, wantErr: `"json"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			err := run(context.Background(), tt.args, &stdout, &stderr, func(string) string { return "" })
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error()+stderr.String(), tt.wantErr) {
					t.Fatalf("err = %v, stderr = %q, want mention of %s", err, stderr.String(), tt.wantErr)
				}
				if stdout.Len() != 0 {
					t.Fatalf("stdout = %q, want empty", stdout.String())
				}
				if tt.wantStderr && stderr.Len() == 0 {
					t.Fatal("stderr is empty, want the flag error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantJSON {
				out := stdout.String()
				if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
					t.Fatalf("stdout = %q, want exactly one line", out)
				}
				var got map[string]any
				if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
					t.Fatalf("stdout is not JSON: %v", err)
				}
				if v, ok := got["version"].(string); !ok || v != Version {
					t.Fatalf("version = %v, want %q", got["version"], Version)
				}
				return
			}
			if stdout.String() != tt.wantText {
				t.Fatalf("stdout = %q, want %q", stdout.String(), tt.wantText)
			}
		})
	}
}

func TestRunVersionWriteError(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"version", "--json"}} {
		err := run(context.Background(), args, failWriter{}, &bytes.Buffer{}, func(string) string { return "" })
		if err == nil || !strings.Contains(err.Error(), "broken pipe") {
			t.Fatalf("%v: err = %v, want the write error", args, err)
		}
	}
}

// stampCommit sets the commit the linker would stamp, for the test, and restores it after.
func stampCommit(t *testing.T, c string) {
	t.Helper()
	old := version.Commit
	version.Commit = c
	t.Cleanup(func() { version.Commit = old })
}

// #559 AC-2, AC-3, AC-8: `harness version` prints the build version: the release followed by
// -dev.<commit> for a stamped binary, the release alone for one built without a commit.
func TestRunVersionPrintsTheBuildVersion(t *testing.T) {
	tests := []struct {
		name, commit, want string
	}{
		{"stamped", "abc123def456", version.Version + "-dev.abc123def456"},
		{"no commit", "", version.Version},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stampCommit(t, tt.commit)
			var text, js bytes.Buffer
			if err := run(context.Background(), []string{"version"}, &text, io.Discard, func(string) string { return "" }); err != nil {
				t.Fatal(err)
			}
			if text.String() != tt.want+"\n" {
				t.Errorf("version = %q, want %q", text.String(), tt.want+"\n")
			}
			if err := run(context.Background(), []string{"version", "--json"}, &js, io.Discard, func(string) string { return "" }); err != nil {
				t.Fatal(err)
			}
			if want := `{"version":"` + tt.want + `"}` + "\n"; js.String() != want {
				t.Errorf("version --json = %q, want %q", js.String(), want)
			}
		})
	}
}

// #559 AC-12, AC-13, EC-6: a stamped binary names its release, without the commit, wherever a command
// names a release to install, pin or render: the default --version of onboard and upgrade, and the
// template check of upgrade.
func TestAStampedBinaryTargetsItsRelease(t *testing.T) {
	stampCommit(t, "abc123def456")
	if Version != version.Version || version.Build() == Version {
		t.Fatalf("Version = %q, build %q: want the release apart from the build", Version, version.Build())
	}
	for _, cmd := range []func(context.Context, []string, io.Writer, io.Writer, func(string) string) error{runOnboard, runUpgrade} {
		var stderr bytes.Buffer
		_ = cmd(context.Background(), []string{"-h"}, io.Discard, &stderr, func(string) string { return "" })
		if !strings.Contains(stderr.String(), `(default "`+version.Version+`")`) || strings.Contains(stderr.String(), "-dev.") {
			t.Errorf("the default --version is not the release %s:\n%s", version.Version, stderr.String())
		}
	}
	if step, ok := templatesStep(version.Version); ok {
		t.Errorf("upgrade to the binary's release reports %+v", step)
	}
	if step, ok := templatesStep("v0.0.1"); !ok || !strings.Contains(step.Detail, "rendered with the templates of "+version.Version+", not of v0.0.1") {
		t.Errorf("upgrade to another release reports %+v, %t", step, ok)
	}
}
