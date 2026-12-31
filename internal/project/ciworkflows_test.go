package project

import (
	"slices"
	"strings"
	"testing"
)

// AC-3, TD-2 of #794: what ci_workflows accepts, kept as written, and what it refuses, naming the entry.
func TestCIWorkflows(t *testing.T) {
	const base = "workflows: { default: feature, enabled: { feature: 1 } }\n"
	const pattern, engine = "filter pattern", "workflow of the harness"
	for name, tc := range map[string]struct {
		setting string
		want    []string
		wantErr []string // besides ci_workflows
	}{
		"missing":               {"", nil, nil},
		"null":                  {"ci_workflows:\n", nil, nil},
		"empty":                 {"ci_workflows: []\n", nil, nil},
		"one":                   {"ci_workflows: [ci]\n", []string{"ci"}, nil},
		"several, in order":     {"ci_workflows:\n  - lint\n  - ci\n", []string{"lint", "ci"}, nil},
		"space, quote, colon":   {`ci_workflows: ["Build: \"all\" it's"]` + "\n", []string{`Build: "all" it's`}, nil},
		"surrounding spaces":    {"ci_workflows: [' ci ']\n", []string{" ci "}, nil},
		"a quoted number":       {"ci_workflows: ['12']\n", []string{"12"}, nil},
		"another case":          {"ci_workflows: [ci, CI]\n", []string{"ci", "CI"}, nil},
		"an inner !":            {"ci_workflows: [go!]\n", []string{"go!"}, nil},
		"near an engine's":      {"ci_workflows: [harness-tests]\n", []string{"harness-tests"}, nil},
		"an alias":              {"checks: [&c ci]\nci_workflows: [*c]\n", []string{"ci"}, nil},
		"a word":                {"ci_workflows: ci\n", nil, []string{"must be a list", `"ci"`}},
		"a mapping":             {"ci_workflows: {a: b}\n", nil, []string{"must be a list", "a mapping"}},
		"a number":              {"ci_workflows: [ci, 12]\n", nil, []string{"ci_workflows[1]", "12", "quote it"}},
		"a boolean":             {"ci_workflows: [true]\n", nil, []string{"true", "quote it"}},
		"a list in the list":    {"ci_workflows: [[ci]]\n", nil, []string{"ci_workflows[0]", "a list"}},
		"a null entry":          {"ci_workflows: [ci, null]\n", nil, []string{"ci_workflows[1]", "empty"}},
		"an empty name":         {"ci_workflows: [ci, '']\n", nil, []string{"ci_workflows[1]", "empty"}},
		"a blank name":          {"ci_workflows: ['  ']\n", nil, []string{"ci_workflows[0]", "empty"}},
		"a line break":          {`ci_workflows: ["a\nb"]` + "\n", nil, []string{`"a\nb"`, "line break"}},
		"a line separator":      {`ci_workflows: ["a\Lb"]` + "\n", nil, []string{`"a\u2028b"`, "line break"}},
		"a control character":   {`ci_workflows: ["a\x01b"]` + "\n", nil, []string{`"a\x01b"`, "control character"}},
		"a duplicate":           {"ci_workflows: [ci, lint, ci]\n", nil, []string{"ci_workflows[2]", `"ci"`, "twice"}},
		"agents":                {"ci_workflows: [agents]\n", nil, []string{`"agents"`, engine}},
		"harness, spaces":       {"ci_workflows: [' Harness ']\n", nil, []string{`" Harness "`, engine}},
		"harness-upgrade":       {"ci_workflows: [HARNESS-upgrade]\n", nil, []string{`"HARNESS-upgrade"`, engine}},
		"*":                     {"ci_workflows: ['c*']\n", nil, []string{`"c*"`, pattern}},
		"?":                     {"ci_workflows: ['ci?']\n", nil, []string{`"ci?"`, pattern}},
		"+":                     {"ci_workflows: [c++]\n", nil, []string{`"c++"`, pattern}},
		"[":                     {"ci_workflows: ['ci [']\n", nil, []string{`"ci ["`, pattern}},
		"]":                     {"ci_workflows: ['ci ]']\n", nil, []string{`"ci ]"`, pattern}},
		"a backslash":           {`ci_workflows: ['\harness']` + "\n", nil, []string{`"\\harness"`, pattern}},
		"a leading !":           {"ci_workflows: ['!ci']\n", nil, []string{`"!ci"`, pattern}},
		"two errors, both told": {"ci_workflows: [agents, 'c*']\n", nil, []string{"ci_workflows[0]", "ci_workflows[1]"}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(base + tc.setting))
			if tc.wantErr == nil {
				if err != nil || !slices.Equal(cfg.CIWorkflows, tc.want) {
					t.Errorf("names = %q, %v, want %q", cfg.CIWorkflows, err, tc.want)
				}
				return
			}
			for _, want := range append(tc.wantErr, "ci_workflows") {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("err = %v, want it to hold %q", err, want)
				}
			}
		})
	}
}
