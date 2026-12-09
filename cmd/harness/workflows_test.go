package main

import (
	"context"
	"errors"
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
