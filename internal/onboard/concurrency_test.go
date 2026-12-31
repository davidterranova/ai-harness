package onboard

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// giteaConcurrencyLimit is the size of the column (action_run.raw_concurrency, Gitea 28.4) that keeps
// the concurrency block of a run. Gitea creates no run when the block does not fit.
const giteaConcurrencyLimit = 255

// overLongConcurrency names each concurrency block of a workflow file, at the top level and in a job,
// that is over the limit as Gitea stores it: its keys and values as YAML, line breaks included,
// without comments, and cancel-in-progress as a string.
func overLongConcurrency(t *testing.T, file, content string) []string {
	t.Helper()
	var doc struct {
		Concurrency any `yaml:"concurrency"`
		Jobs        map[string]struct {
			Concurrency any `yaml:"concurrency"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(content), &doc); err != nil {
		t.Fatalf("%s is not a workflow: %v", file, err)
	}
	blocks := map[string]any{"concurrency": doc.Concurrency}
	for id, j := range doc.Jobs {
		blocks["jobs."+id+".concurrency"] = j.Concurrency
	}
	var over []string
	for _, where := range slices.Sorted(maps.Keys(blocks)) {
		block := blocks[where]
		if block == nil {
			continue
		}
		if group, ok := block.(string); ok { // the short form names the group only
			block = map[string]any{"group": group}
		}
		if m, ok := block.(map[string]any); ok && m["cancel-in-progress"] != nil {
			m["cancel-in-progress"] = fmt.Sprint(m["cancel-in-progress"])
		}
		stored, err := yaml.Marshal(block)
		if err != nil {
			t.Fatalf("%s: %s: %v", file, where, err)
		}
		if n := utf8.RuneCount(stored); n > giteaConcurrencyLimit {
			over = append(over, fmt.Sprintf("%s: %s takes %d characters as Gitea stores it, over the limit of %d", file, where, n, giteaConcurrencyLimit))
		}
	}
	return over
}

// AC-1 of #745: every concurrency block of the Gitea workflows fits, with and without the decision job.
func TestGiteaConcurrencyBlocksFit(t *testing.T) {
	for _, version := range []string{LastWithoutPlan, planVersion} {
		t.Run(version, func(t *testing.T) {
			p := forge.NewMemory(workflow.ExclusiveScopes)
			files := renderVersion(t, p, planRunners, version)
			for _, name := range []string{"agents.yaml", "harness.yaml", "harness-upgrade.yaml"} {
				if _, ok := files[p.CIDir()+"/workflows/"+name]; !ok {
					t.Fatalf("%s is not rendered", name)
				}
			}
			for _, path := range slices.Sorted(maps.Keys(files)) {
				if !strings.HasPrefix(path, p.CIDir()+"/workflows/") {
					continue
				}
				for _, problem := range overLongConcurrency(t, path, files[path]) {
					t.Error(problem)
				}
			}
		})
	}
	// AC-10 of #794: with the trigger of ci_workflows, whose group is longer.
	t.Run("ci_workflows", func(t *testing.T) {
		harnessOnBothPlatforms(t, ciNames, func(t *testing.T, src string) {
			if !strings.Contains(src, "'left-out'") {
				t.Fatal("the file has no group for the left-out runs")
			}
			for _, problem := range overLongConcurrency(t, "harness.yaml", src) {
				t.Error(problem)
			}
		})
	})
}

// AC-2, AC-3 of #745: what the length check refuses.
func TestTheConcurrencyLengthCheck(t *testing.T) {
	// As v0.22.0 rendered it: the group alone would fit, the block does not.
	const v0220 = `# A comment does not count.
concurrency:
  group: ${{ github.event_name == 'issues' && format('agents-issue-{0}', github.event.issue.number) || format('agents-{0}-{1}-{2}', github.event_name, github.event.comment.id || github.event.review.id || github.event.pull_request.number, github.run_id) }}
  cancel-in-progress: false
`
	// "group: " and the line break take 8 characters, `cancel-in-progress: "false"` and its own 28.
	block := func(group int) string {
		return "concurrency:\n  group: " + strings.Repeat("g", group) + " # a comment\n  cancel-in-progress: false\n"
	}
	inAJob := "jobs:\n  dispatch:\n    concurrency:\n      group: " + strings.Repeat("g", 220) + "\n      cancel-in-progress: false\n"
	tests := map[string]struct {
		content string
		want    []string
	}{
		"the block of v0.22.0": {v0220, []string{"agents.yaml: concurrency takes 282 characters as Gitea stores it, over the limit of 255"}},
		"255 characters":       {block(219), nil},
		"256 characters":       {block(220), []string{"agents.yaml: concurrency takes 256 characters as Gitea stores it, over the limit of 255"}},
		"the block of a job":   {inAJob, []string{"agents.yaml: jobs.dispatch.concurrency takes 256 characters as Gitea stores it, over the limit of 255"}},
		"no block":             {"jobs:\n  dispatch:\n    runs-on: big\n", nil},
		"the short form":       {"concurrency: cut\n", nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := overLongConcurrency(t, "agents.yaml", tt.content); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// NFR-2 of #745: whoever edits the block reads its limit beside it.
func TestTheConcurrencyBlockStatesItsLimit(t *testing.T) {
	onBothPlatforms(t, planVersion, func(t *testing.T, src string) {
		before, _, ok := strings.Cut(src, "\nconcurrency:\n")
		if !ok {
			t.Fatal("no concurrency block")
		}
		comment := before[strings.LastIndex(before, "\n\n")+1:]
		for _, want := range []string{"255 characters", "a platform stores", "creates no run"} {
			if !strings.Contains(comment, want) {
				t.Errorf("the comment beside the block does not say %q:\n%s", want, comment)
			}
		}
	})
}
