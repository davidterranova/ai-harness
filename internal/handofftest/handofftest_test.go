package handofftest

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// recorder is a testing.TB that records how Missing ends the test, instead of ending it.
type recorder struct {
	testing.TB
	failed, skipped string
}

func (r *recorder) Helper()                      {}
func (r *recorder) Fatalf(f string, args ...any) { r.failed = fmt.Sprintf(f, args...) }
func (r *recorder) Skipf(f string, args ...any)  { r.skipped = fmt.Sprintf(f, args...) }

// #753 AC-1, AC-2, AC-3, AC-13: Missing fails on a push to main only, whatever the environment of this
// test.
func TestMissing(t *testing.T) {
	tests := []struct {
		name, event, ref string
		fails            bool
	}{
		{"a push to main", "push", "refs/heads/main", true},
		{"a pull request", "pull_request", "refs/pull/7/head", false},
		{"no CI variables", "", "", false},
		{"a comment, with main as the ref", "issue_comment", "refs/heads/main", false},
		{"a manual run on main", "workflow_dispatch", "refs/heads/main", false},
		{"a push of another branch", "push", "refs/heads/feature/main", false},
		{"a push of a tag", "push", "refs/tags/main", false},
		{"a push with no ref", "push", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for k, v := range map[string]string{"GITHUB_EVENT_NAME": tt.event, "GITHUB_REF": tt.ref} {
				t.Setenv(k, v) // restores the variable after the test, also when it is unset below
				if v == "" {
					if err := os.Unsetenv(k); err != nil {
						t.Fatal(err)
					}
				}
			}
			r := &recorder{}
			Missing(r, 123, "ci.yaml has no such job")
			msg, other, want := r.skipped, r.failed, []string{"#123", "ci.yaml has no such job"}
			if tt.fails {
				msg, other = r.failed, r.skipped
				want = append(want, "Apply the change in a pull request", "remove this test")
			}
			if msg == "" || other != "" {
				t.Fatalf("failed with %q, skipped with %q; want a failure: %t", r.failed, r.skipped, tt.fails)
			}
			for _, w := range want {
				if !strings.Contains(msg, w) {
					t.Errorf("the message misses %q: %s", w, msg)
				}
			}
		})
	}
}

// #753 AC-4, EC-4: go test does not reuse a cached result that skipped for a push to main.
func TestPushToMainReusesNoCachedSkip(t *testing.T) {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		// A flag such as -count=1 would turn the cache off.
		return k == "GITHUB_EVENT_NAME" || k == "GITHUB_REF" || k == "GOFLAGS"
	})
	goTest := func(vars ...string) (string, error) {
		cmd := exec.Command("go", "test", "-v", "./testdata/waiting")
		cmd.Env = append(slices.Clone(env), vars...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	for range 2 { // the second run reads the result of the first from the cache
		out, err := goTest()
		if err != nil || !strings.Contains(out, "--- SKIP: TestWaiting") {
			t.Fatalf("without the CI variables: %v, want a skip:\n%s", err, out)
		}
	}
	if out, err := goTest(); err != nil || !strings.Contains(out, "(cached)") {
		t.Fatalf("the skip is not cached (%v), so this test proves nothing:\n%s", err, out)
	}
	out, err := goTest("GITHUB_EVENT_NAME=push", "GITHUB_REF=refs/heads/main")
	if err == nil || !strings.Contains(out, "--- FAIL: TestWaiting") || !strings.Contains(out, "#123") {
		t.Fatalf("on a push to main: %v, want a failure that names #123:\n%s", err, out)
	}
}
