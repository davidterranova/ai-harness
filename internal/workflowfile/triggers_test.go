package workflowfile

import (
	"reflect"
	"testing"
)

// The three answers and their causes, for a push to a pull request from ai/1-x. internal/dispatch tests
// the same rule with a doubt counted as a yes.
func TestStartsForPull(t *testing.T) {
	doubt := func(event, filter string, unknownBase bool, patterns ...string) []Doubt {
		return []Doubt{{Event: event, Filter: filter, Patterns: patterns, UnknownBase: unknownBase}}
	}
	tests := []struct {
		name, content, base string
		want                Answer
		doubts              []Doubt
	}{
		{"every pull request", "on: pull_request", "main", Yes, nil},
		{"another event", "on: workflow_dispatch", "main", No, nil},
		{"tags", "on:\n  push:\n    tags: ['v*']\n", "main", No, nil},
		{"path filters do not count", "on:\n  pull_request:\n    paths: ['docs/**']\n", "main", Yes, nil},
		{"the base is selected", "on:\n  pull_request:\n    branches: [main]\n", "main", Yes, nil},
		{"the base is not selected", "on:\n  pull_request:\n    branches: [main]\n", "trunk", No, nil},
		{"the base is ignored", "on:\n  pull_request:\n    branches-ignore: [main]\n", "main", No, nil},

		{"a pattern not evaluated", "on:\n  push:\n    branches: ['release/[0-9]+.x']\n", "main", Maybe, doubt("push", "branches", false, "release/[0-9]+.x")},
		{"an ignored pattern not evaluated", "on:\n  push:\n    branches-ignore: ['[ab]i/**']\n", "main", Maybe, doubt("push", "branches-ignore", false, "[ab]i/**")},
		{"only exclusions of another branch", "on:\n  push:\n    branches: ['!main']\n", "main", Maybe, doubt("push", "branches", false, "!main")},
		{"only exclusions, of this branch", "on:\n  push:\n    branches: ['!ai/**']\n", "main", No, nil},
		{"a later pattern settles it", "on:\n  push:\n    branches: ['[a]i/**', 'ai/**']\n", "main", Yes, nil},
		{"a later exclusion settles it", "on:\n  push:\n    branches: ['[a]i/**', '!ai/**']\n", "main", No, nil},
		{"a type not evaluated", "on:\n  pull_request:\n    types: ['sync?']\n", "main", Maybe, doubt("pull_request", "types", false, "sync?")},
		{"a certain no wins over a doubt", "on:\n  pull_request:\n    types: ['sync?']\n    branches: [trunk]\n", "main", No, nil},
		{"a certain event wins over a doubt", "on:\n  push:\n    branches: ['rel?']\n  pull_request:\n", "main", Yes, nil},
		{"two doubts", "on:\n  pull_request_target:\n    branches: ['mai?']\n  push:\n    branches: ['rel?']\n", "main", Maybe,
			append(doubt("push", "branches", false, "rel?"), doubt("pull_request_target", "branches", false, "mai?")...)},

		{"unknown base, no filter", "on: pull_request", "", Yes, nil},
		{"unknown base, a filter", "on:\n  pull_request:\n    branches: [main]\n", "", Maybe, doubt("pull_request", "branches", true, "main")},
		{"unknown base, an ignored branch", "on:\n  pull_request:\n    branches-ignore: [main]\n", "", Maybe, doubt("pull_request", "branches-ignore", true, "main")},
		{"unknown base, every branch", "on:\n  pull_request:\n    branches: ['**']\n", "", Yes, nil},
		{"unknown base, every branch ignored", "on:\n  pull_request:\n    branches-ignore: ['**']\n", "", No, nil},
		{"unknown base, another type", "on:\n  pull_request:\n    types: [closed]\n    branches: [main]\n", "", No, nil},
		{"unknown base, a push to the head", "on:\n  push:\n    branches: ['ai/**']\n", "", Yes, nil},
		{"unknown base, a push elsewhere", "on:\n  push:\n    branches: [main]\n", "", No, nil},

		{"a name that cannot be read", "name: {a: b}\non: push", "main", Yes, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := StartsForPull(tt.content, "ai/1-x", tt.base)
			if err != nil {
				t.Fatal(err)
			}
			if want := (Start{Answer: tt.want, Doubts: tt.doubts}); !reflect.DeepEqual(got, want) {
				t.Errorf("StartsForPull = %+v, want %+v", got, want)
			}
		})
	}
	for name, content := range map[string]string{"broken YAML": "on: [push", "no on key": "jobs: {}", "a filter that is a map": "on:\n  push:\n    branches: {a: b}\n"} {
		t.Run("error: "+name, func(t *testing.T) {
			if got, err := StartsForPull(content, "ai/1-x", "main"); err == nil {
				t.Errorf("StartsForPull = %+v, want an error", got)
			}
		})
	}
}
