package makefile

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/handofftest"
)

// triggerProblems lists what keeps the workflow text from running on every pull request and every push to
// main.
func triggerProblems(text []byte) ([]string, error) {
	var wf struct {
		On map[string]map[string]any `yaml:"on"`
	}
	if err := yaml.Unmarshal(text, &wf); err != nil {
		return nil, fmt.Errorf("parse the triggers of ci.yaml: %w", err)
	}
	var probs []string
	if filters, ok := wf.On["pull_request"]; !ok {
		probs = append(probs, "the workflow does not run on pull requests")
	} else if len(filters) > 0 {
		probs = append(probs, fmt.Sprintf("the workflow leaves out some pull requests: %v", filters))
	}
	push, ok := wf.On["push"]
	if branches, _ := push["branches"].([]any); !ok || !slices.Contains(branches, any("main")) {
		probs = append(probs, "the workflow does not run on a push to main")
	}
	for _, filter := range []string{"paths", "paths-ignore"} {
		if _, ok := push[filter]; ok {
			probs = append(probs, "the workflow leaves out some pushes, by "+filter)
		}
	}
	return probs, nil
}

// siteJobProblems lists what keeps the site job from guarding the site (TD-9 of #757): it runs
// `make site-check` alone in a step, on amd64 only, always, never lets a failure pass, and reads no secret.
func siteJobProblems(job *ciJob) []string {
	var probs []string
	if labels := job.labels(); !slices.Equal(labels, []string{"amd64"}) {
		probs = append(probs, fmt.Sprintf("the site job runs on %q, want amd64 only", strings.Join(labels, ", ")))
	}
	if job.If != "" || job.Needs != nil {
		probs = append(probs, "the site job can be skipped, by its if or needs")
	}
	if job.ContinueOnError != nil {
		probs = append(probs, "the site job continues on error")
	}
	runs := false
	for _, s := range job.Steps {
		// Nothing else in the script, which could hide the failure of the command.
		runs = runs || strings.TrimSpace(s.Run) == "make site-check"
		if s.If != "" || s.ContinueOnError != nil || s.Shell != "" {
			probs = append(probs, fmt.Sprintf("the step %q of the site job can be skipped or hide a failure", s.Name+s.Uses))
		}
	}
	if !runs {
		probs = append(probs, "no step of the site job runs make site-check, and only it")
	}
	for _, s := range secretRefs(&job.node) {
		probs = append(probs, fmt.Sprintf("the site job reads a secret: %q", s))
	}
	return probs
}

// TestSiteJobProblems holds the checks of the site job on workflows of its own.
func TestSiteJobProblems(t *testing.T) {
	const on = "on:\n  pull_request:\n  push:\n    branches: [main]\n"
	const site = "jobs:\n  site:\n    runs-on: amd64\n"
	const steps = "    steps:\n      - uses: actions/checkout@v4\n      - name: Check\n        run: make site-check\n"
	tests := []struct {
		name string
		yaml string
		want []string // substrings of the problems; none when empty
	}{
		{"as it should be", on + site + steps, nil},
		{"no pull request", "on:\n  push:\n    branches: [main]\n" + site + steps, []string{"does not run on pull requests"}},
		{"some pull requests", "on:\n  pull_request:\n    paths: [docs/**]\n  push:\n    branches: [main]\n" + site + steps, []string{"leaves out some pull requests"}},
		{"no push", "on:\n  pull_request:\n" + site + steps, []string{"does not run on a push to main"}},
		{"another branch", "on:\n  pull_request:\n  push:\n    branches: [next]\n" + site + steps, []string{"does not run on a push to main"}},
		{"some pushes", on + "    paths: [docs/**]\n" + site + steps, []string{"leaves out some pushes, by paths"}},
		{"any runner", on + "jobs:\n  site:\n    runs-on: ubuntu-latest\n" + steps, []string{`runs on "ubuntu-latest"`}},
		{"a condition", on + site + "    if: github.event_name == 'push'\n" + steps, []string{"can be skipped"}},
		{"another job first", on + site + "    needs: test\n" + steps, []string{"can be skipped"}},
		{"a job that continues", on + site + "    continue-on-error: true\n" + steps, []string{"continues on error"}},
		{"a step that continues", on + site + steps + "        continue-on-error: true\n", []string{`"Check" of the site job can be skipped or hide`}},
		{"a step with a condition", on + site + steps + "        if: success()\n", []string{`"Check" of the site job can be skipped or hide`}},
		{"a step with a shell of its own", on + site + steps + "        shell: sh {0} || true\n", []string{`"Check" of the site job can be skipped or hide`}},
		{"a failure that passes", on + site + "    steps:\n      - run: make site-check || true\n", []string{"no step of the site job runs"}},
		{"another command", on + site + "    steps:\n      - run: make site-build\n", []string{"no step of the site job runs"}},
		{"a secret", on + site + steps + "        env:\n          TOKEN: ${{ secrets.AI_BOT_TOKEN }}\n", []string{"reads a secret"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job, err := jobNamed([]byte(tt.yaml), "site")
			if err != nil || job == nil {
				t.Fatalf("jobNamed: %v, %v", job, err)
			}
			probs, err := triggerProblems([]byte(tt.yaml))
			if err != nil {
				t.Fatal(err)
			}
			probs = append(probs, siteJobProblems(job)...)
			if len(probs) != len(tt.want) {
				t.Fatalf("problems %q, want %d matching %q", probs, len(tt.want), tt.want)
			}
			for i, w := range tt.want {
				if !strings.Contains(probs[i], w) {
					t.Errorf("problem %q, want %q", probs[i], w)
				}
			}
		})
	}
}

// AC-5 of #757: CI runs `make site-check` in a job of its own, on each pull request and each push to main.
// Without the job, the test waits for the CI handoff of #762 (handofftest).
func TestCISiteJobRunsSiteCheck(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "..", ".gitea", "workflows", "ci.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	job, err := jobNamed(text, "site")
	if err != nil {
		t.Fatal(err)
	}
	if job == nil {
		handofftest.Missing(t, 762, "ci.yaml has no site job")
	}
	probs, err := triggerProblems(text)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range append(probs, siteJobProblems(job)...) {
		t.Error(p)
	}
}
