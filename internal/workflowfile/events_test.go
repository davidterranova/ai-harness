package workflowfile

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// TestEventsListen: an event without types listens to those the platform starts by default (EC-16 of #800).
func TestEventsListen(t *testing.T) {
	tests := []struct {
		name, content, event, activity string
		want                           Answer
	}{
		{"one event", "on: pull_request", "pull_request", "opened", Yes},
		{"a default type", "on: [push, pull_request]", "pull_request", "reopened", Yes},
		{"not a default type", "on:\n  pull_request:\n", "pull_request", "closed", No},
		{"not a default type, for the target event", "on:\n  pull_request_target:\n    branches: [main]\n", "pull_request_target", "closed", No},
		{"another event listens to all its types", "on:\n  issues:\n", "issues", "labeled", Yes},
		{"an empty list is no list", "on:\n  pull_request: {types: []}\n", "pull_request", "closed", No},
		{"a listed type", "on:\n  pull_request: {types: [closed]}\n", "pull_request", "closed", Yes},
		{"a single type", "on:\n  issues: {types: closed}\n", "issues", "closed", Yes},
		{"a type that is not listed", "on:\n  issues: {types: [opened]}\n", "issues", "closed", No},
		{"a type not evaluated", "on:\n  issues: {types: ['close?']}\n", "issues", "closed", Maybe},
		{"an alias", "x: &t {types: [closed]}\non:\n  issues: *t\n", "issues", "opened", No},
		{"beside a schedule", "on:\n  schedule:\n    - cron: '* * * * *'\n  issues:\n", "issues", "closed", Yes},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events, err := Events(tt.content)
			if err != nil {
				t.Fatal(err)
			}
			e, ok := events[tt.event]
			if got := e.Listens(tt.activity); !ok || got.Answer != tt.want || (len(got.Doubts) > 0) != (tt.want == Maybe) {
				t.Errorf("%s listens to %s: %+v (present: %t), want %v", tt.event, tt.activity, got, ok, tt.want)
			}
		})
	}
}

func TestEventsWorkflows(t *testing.T) {
	for content, want := range map[string][]string{
		"on:\n  workflow_run:\n    workflows: [ci, 'B: all']\n": {"ci", "B: all"},
		"on:\n  workflow_run:\n    workflows: ci\n":             {"ci"},
		"on:\n  workflow_run:\n":                                nil,
	} {
		events, err := Events(content)
		e, ok := events[EventWorkflowRun]
		if err != nil || !ok || !slices.Equal(e.Workflows, want) {
			t.Errorf("Events(%q) = %+v, %v; want the workflows %q", content, events, err, want)
		}
	}
}

func TestEventsErrors(t *testing.T) {
	for _, content := range []string{"on: [push", "jobs: {}", "on:\n  issues: {types: {a: b}}\n", "on:\n  issues: 3\n"} {
		if got, err := Events(content); err == nil {
			t.Errorf("Events(%q) = %+v, want an error", content, got)
		}
	}
}

// TestWritten: a value that a reader refuses can still be shown.
func TestWritten(t *testing.T) {
	jobs, err := Jobs("x: &r [a, b]\njobs:\n  j:\n    runs-on:\n      group: g\n      labels: [x]  # why\n    container: [img]\n    timeout-minutes: ${{ vars.T }}\n  alias:\n    runs-on: *r\n")
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		KeyRunsOn:    "{group: g, labels: [x]}",
		KeyContainer: "[img]",
		KeyTimeout:   "${{ vars.T }}",
	} {
		if got := jobs["j"].Written(key); got != want {
			t.Errorf("Written(%s) = %q, want %q", key, got, want)
		}
	}
	if got := jobs["alias"].Written(KeyContainer); got != "" {
		t.Errorf("Written of a key that is not set = %q", got)
	}
	if got, err := jobs["alias"].RunsOn(); err != nil || !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("RunsOn of an alias = %q, %v", got, err)
	}
}

// TestWrittenAliases: the aliases inside a value are resolved, save one of a value that holds it, which has
// no end and stays an alias one level down, and those past the limit of the whole value.
func TestWrittenAliases(t *testing.T) {
	for runsOn, want := range map[string]string{
		"{group: &g big, labels: [*g]}": "{group: big, labels: [big]}",
		"&a [x, *a]":                    "[x, [x, '*a']]",
	} {
		jobs, err := Jobs("jobs:\n  j:\n    runs-on: " + runsOn + "\n")
		if err != nil {
			t.Fatal(err)
		}
		if got := jobs["j"].Written(KeyRunsOn); got != want {
			t.Errorf("Written of %s = %s, want %s", runsOn, got, want)
		}
	}

	// Nested aliases, ten per level, would grow the value tenfold with each level.
	var file strings.Builder
	file.WriteString("x0: &x0 [" + strings.Repeat("l,", 10) + "]\n")
	for level := 1; level <= 8; level++ {
		fmt.Fprintf(&file, "x%d: &x%d [%s]\n", level, level, strings.Repeat(fmt.Sprintf("*x%d,", level-1), 10))
	}
	file.WriteString("jobs:\n  j:\n    runs-on: *x8\n    container: [*x8]\n    timeout-minutes: {a: *x8, b: *x8}\n")
	jobs, err := Jobs(file.String())
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{KeyRunsOn, KeyContainer, KeyTimeout} {
		got := jobs["j"].Written(key)
		if len(got) > 2000 {
			t.Errorf("Written(%s) of nested aliases has %d bytes, want a short text", key, len(got))
		}
		if !strings.Contains(got, "[l, l,") || !strings.Contains(got, "'*x7'") {
			t.Errorf("Written(%s) of nested aliases = %s, want the first ones resolved and the rest as written", key, got)
		}
	}

	// The limit counts what aliases add, so a long value without them does not use it up.
	jobs, err = Jobs("x: &x big\njobs:\n  j:\n    runs-on: {labels: [" + strings.Repeat("l, ", 2*maxAliased) + "*x]}\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := jobs["j"].Written(KeyRunsOn); !strings.HasSuffix(got, "l, big]}") {
		t.Errorf("Written of a long value = %s, want its alias resolved", got)
	}
}
