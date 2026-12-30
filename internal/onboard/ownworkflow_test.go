package onboard

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// This repository's own agents.yaml is written by hand: its two jobs start, and its runs queue, by the
// rules of the generated one, which the tests of planworkflow_test.go check.
func TestOwnAgentsWorkflowDecidesAsTheGeneratedOne(t *testing.T) {
	const file = ".gitea/workflows/agents.yaml"
	src, err := os.ReadFile("../../" + file)
	if err != nil {
		t.Fatal(err)
	}
	own := string(src)
	p := forge.NewMemory(workflow.ExclusiveScopes)
	generated := renderVersion(t, p, planRunners, planVersion)[p.CIDir()+"/workflows/agents.yaml"]

	concurrency := func(src string) any {
		var doc struct {
			Concurrency any `yaml:"concurrency"`
		}
		if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
			t.Fatal(err)
		}
		return doc.Concurrency
	}
	if got, want := concurrency(own), concurrency(generated); !reflect.DeepEqual(got, want) {
		t.Errorf("concurrency = %v, want %v", got, want)
	}

	jobs, want := parseJobs(t, own), parseJobs(t, generated)
	for _, id := range []string{"plan", "dispatch"} {
		if jobs[id].If != want[id].If {
			t.Errorf("%s starts if %q, want %q", id, jobs[id].If, want[id].If)
		}
	}
	plan, dispatch := jobs["plan"], jobs["dispatch"]
	if dispatch.Needs != "plan" || plan.Outputs["due"] != want["plan"].Outputs["due"] {
		t.Errorf("dispatch needs %v, plan outputs %v", dispatch.Needs, plan.Outputs)
	}
	if reflect.DeepEqual(plan.RunsOn, dispatch.RunsOn) {
		t.Errorf("the decision takes a slot of the agents' runner %v", plan.RunsOn)
	}

	total, decides := 0, false
	for _, s := range plan.Steps {
		if s.Timeout == 0 {
			t.Errorf("the step %q has no limit", s.Name)
		}
		total += s.Timeout
		decides = decides || s.ID == "decide" && strings.Contains(s.Run, "harness dispatch --plan ") && strings.Contains(s.Run, `>> "$GITHUB_OUTPUT"`)
	}
	if !decides {
		t.Error("no step decides")
	}
	if total >= plan.Timeout {
		t.Errorf("the steps may take %d minutes, the job %d", total, plan.Timeout)
	}
	for name := range plan.Env {
		if strings.HasPrefix(name, "CLAUDE_") || strings.HasPrefix(name, "HARNESS_MOCKS_") {
			t.Errorf("the decision gets %s", name)
		}
	}
	for _, name := range []string{"HARNESS_ALLOWED_USERS", "HARNESS_PAUSED"} {
		if plan.Env[name] == "" || plan.Env[name] != dispatch.Env[name] {
			t.Errorf("%s = %q, and %q in dispatch", name, plan.Env[name], dispatch.Env[name])
		}
	}
}
