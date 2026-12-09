package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
)

type fakeLister struct {
	issues []tracker.Issue
	err    error
}

func (f fakeLister) ListIssues(context.Context, tracker.ListFilter) ([]tracker.Issue, error) {
	return f.issues, f.err
}

func TestWorkflowVersionsInUseCannotBeRemoved(t *testing.T) {
	ctx := context.Background()
	repos := map[string]fakeLister{
		"homelab/ai-harness": {issues: []tracker.Issue{
			{Number: 11, Labels: []string{"workflow/feature@3", "status/in-progress"}},
			{Number: 29, Labels: []string{"harness/ignore"}},
		}},
		"homelab/cqrs": {issues: []tracker.Issue{{Number: 12, Labels: []string{"workflow/bug@1", "status/triage"}}}},
	}
	open := func(r string) (lister, error) { return repos[r], nil }
	pins, unread, err := collectPins(ctx, []string{"homelab/ai-harness", "homelab/cqrs", "homelab/cqrs"}, open)
	if err != nil || len(unread) != 0 {
		t.Fatal(err, unread)
	}
	report := renderPins(pins, unread)
	for _, want := range []string{"| bug@1 | 1: homelab/cqrs#12 |", "| feature@3 | 1: homelab/ai-harness#11 |"} {
		if !strings.Contains(report, want) {
			t.Errorf("report misses %q:\n%s", want, report)
		}
	}
	dir := "harness/workflows"
	if err := checkRemoved([]string{"harness/workflows/feature/v1.yaml"}, dir, pins, unread); err != nil {
		t.Fatalf("no ticket on feature@1: removing it is fine, got %v", err)
	}
	if err := checkRemoved([]string{"harness/workflows/feature/v3.yaml"}, dir, pins, unread); err == nil || !strings.Contains(err.Error(), "1 open ticket(s) are still pinned to feature@3") {
		t.Fatalf("feature@3 has #11: removing it must fail, got %v", err)
	}
	unread["homelab/gone"] = errors.New("404")
	if err := checkRemoved([]string{"harness/workflows/feature/v1.yaml"}, dir, pins, unread); err == nil || !strings.Contains(err.Error(), "cannot prove") {
		t.Fatalf("an unreadable repository must block a removal, got %v", err)
	}
}

func TestARetiredVersionIsNeverPublishedAgain(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "--quiet", "--initial-branch=main")
	write("harness/workflows/feature/v1.yaml", "v1\n")
	write("harness/workflows/feature/v2.yaml", "v2\n")
	git("add", ".")
	git("commit", "--quiet", "-m", "publish")
	git("rm", "--quiet", "harness/workflows/feature/v1.yaml")
	git("commit", "--quiet", "-m", "retire v1")
	t.Chdir(dir)

	write("harness/workflows/feature/v3.yaml", "v3\n")
	if _, err := checkImmutable(ctx, "main", "harness/workflows"); err != nil {
		t.Fatalf("a new number is fine, got %v", err)
	}
	write("harness/workflows/feature/v1.yaml", "a new v1\n")
	if _, err := checkImmutable(ctx, "main", "harness/workflows"); err == nil || !strings.Contains(err.Error(), "feature/v1.yaml: this version was published before") {
		t.Fatalf("re-adding retired v1 must fail, got %v", err)
	}
}
