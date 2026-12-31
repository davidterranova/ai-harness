package onboard

import (
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/handofftest"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const (
	// ciWorkflowsVersion is a release whose engine knows ci_workflows.
	ciWorkflowsVersion = "v0.25.0"

	// ciNames is AC-1's setting: a plain name, and one with a space, quotes and a colon.
	ciNames = `ci_workflows: [ci, "Build: \"all\" targets"]` + "\n"

	reconcileStep = "Reconcile labels, boards and tickets"
)

// harnessWorkflow is what the tests read of harness.yaml.
type harnessWorkflow struct {
	On          map[string]any `yaml:"on"`
	Concurrency map[string]any `yaml:"concurrency"`
	Jobs        map[string]job `yaml:"jobs"`
}

func parseHarness(t *testing.T, src string) harnessWorkflow {
	t.Helper()
	var w harnessWorkflow
	if err := yaml.Unmarshal([]byte(src), &w); err != nil {
		t.Fatalf("not a workflow: %v\n%s", err, src)
	}
	return w
}

// renderSetting renders the files of a repository whose project.yaml holds the setting.
func renderSetting(t *testing.T, p forge.Platform, setting, version string) (map[string]string, error) {
	t.Helper()
	proj, err := project.Decode([]byte("workflows: {default: feature, enabled: {feature: latest}}\n" + setting))
	if err != nil {
		t.Fatal(err)
	}
	if proj, err = proj.Resolve(catalog(t)); err != nil {
		t.Fatal(err)
	}
	o := rendering()
	o.Version = version
	return Render(p, catalog(t), proj, o, "main")
}

// harnessOnBothPlatforms runs the test on the harness.yaml rendered with the setting for each platform.
func harnessOnBothPlatforms(t *testing.T, setting string, test func(t *testing.T, src string)) {
	t.Helper()
	for _, p := range []forge.Platform{forge.NewMemory(workflow.ExclusiveScopes), githubLike{}} {
		t.Run(p.Kind(), func(t *testing.T) {
			files, err := renderSetting(t, p, setting, ciWorkflowsVersion)
			if err != nil {
				t.Fatal(err)
			}
			test(t, files[p.CIDir()+"/workflows/harness.yaml"])
		})
	}
}

// AC-1 of #794: the trigger holds exactly the names of the setting, and the other triggers stay.
func TestTheEndOfCIStartsTheHarness(t *testing.T) {
	harnessOnBothPlatforms(t, ciNames, func(t *testing.T, src string) {
		on := parseHarness(t, src).On
		want := map[string]any{"types": []any{"completed"}, "workflows": []any{"ci", `Build: "all" targets`}}
		if got := on["workflow_run"]; !reflect.DeepEqual(got, want) {
			t.Errorf("workflow_run = %v, want %v", got, want)
		}
		delete(on, "workflow_run")
		harnessOnBothPlatforms(t, "", func(t *testing.T, without string) {
			if today := parseHarness(t, without).On; !reflect.DeepEqual(on, today) {
				t.Errorf("the other triggers = %v, want %v", on, today)
			}
		})
	})
}

// AC-2 of #794: without a name, the file has today's triggers, group and job condition.
func TestNoCIWorkflowRendersNoTrigger(t *testing.T) {
	for name, setting := range map[string]string{"missing": "", "null": "ci_workflows:\n", "empty": "ci_workflows: []\n"} {
		t.Run(name, func(t *testing.T) {
			harnessOnBothPlatforms(t, setting, func(t *testing.T, src string) {
				w := parseHarness(t, src)
				want := map[string]any{
					"issues":            map[string]any{"types": []any{"opened", "reopened", "closed", "labeled", "unlabeled"}},
					"pull_request":      map[string]any{"types": []any{"closed"}},
					"push":              map[string]any{"branches": []any{"main"}, "paths": []any{".ai-harness/**"}},
					"schedule":          []any{map[string]any{"cron": "*/15 * * * *"}},
					"workflow_dispatch": nil,
				}
				if !reflect.DeepEqual(w.On, want) {
					t.Errorf("triggers = %v, want %v", w.On, want)
				}
				group := map[string]any{"group": "harness-${{ github.event.issue.number || github.event.pull_request.number || 'reconcile' }}"}
				if !reflect.DeepEqual(w.Concurrency, group) || w.Jobs["board-sync"].If != "" {
					t.Errorf("concurrency = %v, the job runs if %q", w.Concurrency, w.Jobs["board-sync"].If)
				}
				if strings.Contains(src, "workflow_run") || strings.Contains(src, "left-out") {
					t.Errorf("the file has a trace of the trigger:\n%s", src)
				}
				// The blocks around the conditions of the template keep their layout.
				for _, layout := range []string{"  workflow_dispatch:\n\nconcurrency:\n  group: ", "'reconcile' }}\n\njobs:\n  board-sync:\n    # Light"} {
					if !strings.Contains(src, layout) {
						t.Errorf("the file lacks %q:\n%s", layout, src)
					}
				}
			})
		})
	}
}

// AC-4 of #794: a release whose engine refuses the key is not rendered with it.
func TestRenderRefusesCIWorkflowsForAnOlderRelease(t *testing.T) {
	p := forge.NewMemory(workflow.ExclusiveScopes)
	_, err := renderSetting(t, p, ciNames, LastWithoutCIWorkflows)
	if want := "ci_workflows needs a release after " + LastWithoutCIWorkflows; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want %q", err, want)
	}
	if _, err := renderSetting(t, p, "ci_workflows: []\n", LastWithoutCIWorkflows); err != nil {
		t.Errorf("an empty list is refused: %v", err)
	}
}

// ciRun is the event of a CI run that ended; an empty branch is one the platform does not give.
func ciRun(event, branch, conclusion string) map[string]string {
	return map[string]string{
		"github.event_name":                      "workflow_run",
		"github.event.workflow_run.event":        event,
		"github.event.workflow_run.head_branch":  branch,
		"github.event.workflow_run.conclusion":   conclusion,
		"github.event.repository.default_branch": "main",
	}
}

// AC-6 to AC-9 of #794: for each event, the group of the run, whether its job runs, and which step does the
// work. A run is in the group harness-left-out exactly when its job is skipped (TD-1).
func TestWhichRunsReconcile(t *testing.T) {
	const reconcile, leftOut = "harness-reconcile", "harness-left-out"
	event := func(name string, ids ...string) map[string]string {
		vars := map[string]string{"github.event_name": name, "github.event.repository.default_branch": "main"}
		for i := 0; i < len(ids); i += 2 {
			vars["github.event."+ids[i]] = ids[i+1]
		}
		return vars
	}
	noDefault := ciRun("push", "main", "success")
	delete(noDefault, "github.event.repository.default_branch")
	tests := map[string]struct {
		vars  map[string]string
		group string
		step  string // the step that does the work, "" when the job is skipped
	}{
		"the schedule":                      {event("schedule"), reconcile, reconcileStep},
		"a manual run":                      {event("workflow_dispatch"), reconcile, reconcileStep},
		"a config change":                   {event("push"), reconcile, reconcileStep},
		"an issue":                          {event("issues", "issue.number", "7"), "harness-7", "Sync the ticket"},
		"a closed pull request":             {event("pull_request", "pull_request.number", "9"), "harness-9", "Close the part a pull request implemented"},
		"CI of a pull request passed":       {ciRun("pull_request", "", "success"), reconcile, reconcileStep},
		"CI of a pull request failed":       {ciRun("pull_request", "", "failure"), reconcile, reconcileStep},
		"CI of a pull request cancelled":    {ciRun("pull_request", "", "cancelled"), reconcile, reconcileStep},
		"CI of a pull request skipped":      {ciRun("pull_request", "", "skipped"), reconcile, reconcileStep},
		"CI of a push to a branch":          {ciRun("push", "ai/7-x", "success"), reconcile, reconcileStep},
		"CI of a push with no branch":       {ciRun("push", "", "success"), reconcile, reconcileStep},
		"CI of a push to the default one":   {ciRun("push", "main", "success"), leftOut, ""},
		"the same, failed":                  {ciRun("push", "main", "failure"), leftOut, ""},
		"CI of a fork's branch named main":  {ciRun("pull_request", "main", "success"), reconcile, reconcileStep},
		"scheduled CI on the default one":   {ciRun("schedule", "main", "success"), reconcile, reconcileStep},
		"the platform gives no default one": {noDefault, reconcile, reconcileStep},
	}
	harnessOnBothPlatforms(t, ciNames, func(t *testing.T, src string) {
		w := parseHarness(t, src)
		if _, ok := w.Concurrency["cancel-in-progress"]; ok {
			t.Error("a newer run may cancel a running reconcile")
		}
		group, ok := strings.CutPrefix(w.Concurrency["group"].(string), "harness-")
		if !ok || len(w.Jobs) != 1 {
			t.Fatalf("concurrency = %v, %d jobs", w.Concurrency, len(w.Jobs))
		}
		board := w.Jobs["board-sync"]
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				got := "harness-" + evaluate(t, group, tt.vars, false).(string)
				if got != tt.group {
					t.Errorf("group = %s, want %s", got, tt.group)
				}
				runs := truthy(evaluate(t, board.If, tt.vars, false))
				if runs != (tt.step != "") || runs == (got == leftOut) {
					t.Errorf("the job runs = %t in the group %s, want the step %q", runs, got, tt.step)
				}
				if !runs {
					return
				}
				var selected []string
				for _, s := range board.Steps {
					if s.If != "" && s.If != "always()" && truthy(evaluate(t, s.If, tt.vars, false)) {
						selected = append(selected, s.Name)
					}
				}
				if !slices.Equal(selected, []string{tt.step}) {
					t.Errorf("steps = %q, want %q", selected, tt.step)
				}
			})
		}
	})
}

// AC-11 of #794: the trigger changes nothing in the job but its condition: the same environment and steps, so
// the same checkout of the default branch only. No value of the event reaches a script or a variable.
func TestTheTriggerKeepsTheJobAsItIs(t *testing.T) {
	for _, p := range []forge.Platform{forge.NewMemory(workflow.ExclusiveScopes), githubLike{}} {
		t.Run(p.Kind(), func(t *testing.T) {
			read := func(setting string) job {
				files, err := renderSetting(t, p, setting, ciWorkflowsVersion)
				if err != nil {
					t.Fatal(err)
				}
				return parseHarness(t, files[p.CIDir()+"/workflows/harness.yaml"]).Jobs["board-sync"]
			}
			with, without := read(ciNames), read("")
			scripts := slices.Collect(maps.Values(with.Env))
			fetched := false
			for _, s := range with.Steps {
				scripts = append(append(scripts, s.Run), slices.Collect(maps.Values(s.Env))...)
				fetched = fetched || strings.Contains(s.Run, `harness clone --depth 1 "$checkout"`) // reads the default branch only
			}
			for _, s := range scripts {
				if strings.Contains(s, "workflow_run") {
					t.Errorf("a value of the event reaches %q", s)
				}
			}
			if !fetched {
				t.Error("no step clones the default branch")
			}
			with.If = without.If
			if !reflect.DeepEqual(with, without) {
				t.Errorf("the job = %+v\nwant %+v", with, without)
			}
		})
	}
}

// AC-14 of #794: this repository's own harness.yaml is written by hand, with its own CI workflows and the
// group and condition of the generated one. Its trigger waits for the CI handoff of #794 (handofftest).
func TestOwnHarnessWorkflowStartsWhenCIEnds(t *testing.T) {
	src, err := os.ReadFile("../../.gitea/workflows/harness.yaml")
	if err != nil {
		t.Fatal(err)
	}
	own := parseHarness(t, string(src))
	if _, ok := own.On["workflow_run"]; !ok {
		handofftest.Missing(t, 794, "harness.yaml has no workflow_run trigger")
	}
	if got, want := own.On["workflow_run"], (map[string]any{"types": []any{"completed"}, "workflows": []any{"ci", "image"}}); !reflect.DeepEqual(got, want) {
		t.Errorf("workflow_run = %v, want %v", got, want)
	}
	if got, want := own.On["schedule"], []any{map[string]any{"cron": "*/15 * * * *"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("schedule = %v, want %v", got, want)
	}
	harnessOnBothPlatforms(t, ciNames, func(t *testing.T, src string) {
		generated := parseHarness(t, src)
		if !reflect.DeepEqual(own.Concurrency, generated.Concurrency) {
			t.Errorf("concurrency = %v, want %v", own.Concurrency, generated.Concurrency)
		}
		if got, want := own.Jobs["board-sync"].If, generated.Jobs["board-sync"].If; got != want {
			t.Errorf("the job runs if %q, want %q", got, want)
		}
	})
}

// AC-15 of #794: a new project.yaml shows the key as a comment, with the last release that refuses it.
func TestTheGeneratedProjectShowsCIWorkflows(t *testing.T) {
	files, err := renderSetting(t, forge.NewMemory(workflow.ExclusiveScopes), "", ciWorkflowsVersion)
	if err != nil {
		t.Fatal(err)
	}
	raw := files[projectFile]
	const comment = "\n# ci_workflows: [ci]\n"
	before, _, found := strings.Cut(raw, comment)
	if !found || !strings.Contains(before[strings.LastIndex(before, "\n\n"):], "after "+LastWithoutCIWorkflows) {
		t.Fatalf("no commented key with the release it needs:\n%s", raw)
	}
	for content, want := range map[string][]string{raw: nil, strings.Replace(raw, comment, "\nci_workflows: [ci]\n", 1): {"ci"}} {
		if got, err := project.Decode([]byte(content)); err != nil || !slices.Equal(got.CIWorkflows, want) {
			t.Errorf("decoded names = %q, %v, want %q", got.CIWorkflows, err, want)
		}
	}
}
