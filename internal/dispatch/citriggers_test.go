package dispatch

import (
	"context"
	"errors"
	"path"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// FR-6, AC-10, EC-5 of #688: which workflow files start for a push to a pull request from ai/4-x into
// feature/1-y.
func TestStartsForPull(t *testing.T) {
	tests := map[string]struct {
		content string
		want    bool
	}{
		"a string":                        {"on: pull_request", true},
		"a quoted key":                    {`"on": push`, true},
		"another event":                   {"on: workflow_dispatch", false},
		"a list":                          {"on: [workflow_dispatch, push]", true},
		"a list of other events":          {"on: [issues, issue_comment]", false},
		"a map without filters":           {"on:\n  pull_request:\n", true},
		"pull_request_target":             {"on:\n  pull_request_target:\n", true},
		"other events with their configs": {"on:\n  schedule:\n    - cron: '0 0 * * *'\n  workflow_dispatch:\n    inputs: {}\n", false},
		"an anchor":                       {"x: &e\n  push:\n    branches: [main]\non: *e\n", false},

		"AC-10 path filters":         {"on:\n  pull_request:\n    paths: ['docs/**']\n", true},
		"AC-10 ignored paths":        {"on:\n  push:\n    paths-ignore: ['**']\n", true},
		"types with synchronize":     {"on:\n  pull_request:\n    types: [opened, synchronize]\n", true},
		"types without synchronize":  {"on:\n  pull_request:\n    types: [opened, closed]\n", false},
		"one type":                   {"on:\n  pull_request_target:\n    types: closed\n", false},
		"a type pattern":             {"on:\n  pull_request:\n    types: ['*']\n", true},
		"empty types":                {"on:\n  pull_request:\n    types: []\n", true},
		"the base matches":           {"on:\n  pull_request:\n    branches: ['feature/**']\n", true},
		"the base does not match":    {"on:\n  pull_request:\n    branches: [main]\n", false},
		"the head is not the base":   {"on:\n  pull_request:\n    branches: ['ai/**']\n", false},
		"the base is ignored":        {"on:\n  pull_request:\n    branches-ignore: ['feature/*']\n", false},
		"another base is ignored":    {"on:\n  pull_request:\n    branches-ignore: [main]\n", true},
		"push to the head":           {"on:\n  push:\n    branches: ['ai/*']\n", true},
		"push to another branch":     {"on:\n  push:\n    branches: main\n", false},
		"push, the head ignored":     {"on:\n  push:\n    branches-ignore: ['ai/**']\n", false},
		"push of tags only":          {"on:\n  push:\n    tags: ['v*']\n", false},
		"push, ignored tags only":    {"on:\n  push:\n    tags-ignore: ['v*']\n", false},
		"push of branches and tags":  {"on:\n  push:\n    branches: ['**']\n    tags: ['v*']\n", true},
		"one star stops at a slash":  {"on:\n  push:\n    branches: ['*']\n", false},
		"a dot is no wildcard":       {"on:\n  push:\n    branches: ['ai.4-x']\n", false},
		"a number as a branch":       {"on:\n  push:\n    branches: [1.0]\n", false},
		"excluded again":             {"on:\n  push:\n    branches: ['**', '!ai/**']\n", false},
		"included again":             {"on:\n  push:\n    branches: ['**', '!ai/**', 'ai/4-*']\n", true},
		"another branch excluded":    {"on:\n  push:\n    branches: ['**', '!main']\n", true},
		"only exclusions, no doubt":  {"on:\n  push:\n    branches: ['!ai/**']\n", false},
		"only exclusions of another": {"on:\n  push:\n    branches: ['!main']\n", true},
		"ignored, then not":          {"on:\n  push:\n    branches-ignore: ['**', '!ai/**']\n", true},

		"a doubtful pattern starts it":              {"on:\n  push:\n    branches: ['rel[0-9]+']\n", true},
		"a doubtful exclusion does not stop it":     {"on:\n  push:\n    branches: ['**', '!a?i/**']\n", true},
		"a doubtful ignored branch does not either": {"on:\n  push:\n    branches-ignore: ['[ab]i/**']\n", true},
		"nor a doubtful ignored exclusion":          {"on:\n  push:\n    branches-ignore: ['**', '![ab]i/**']\n", true},
		"two stars and a slash are a doubt":         {"on:\n  push:\n    branches: ['**/main']\n", true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := startsForPull(forge.WorkflowFile{Name: "ci.yaml", Content: tt.content}, "ai/4-x", "feature/1-y")
			if err != nil || got != tt.want {
				t.Errorf("startsForPull = %t, %v; want %t", got, err, tt.want)
			}
		})
	}
	for name, content := range map[string]string{
		"broken YAML":             "on: [push",
		"empty":                   "",
		"no on key":               "jobs: {}",
		"an empty on key":         "on:",
		"a number":                "on: 3",
		"a list in a list":        "on: [[push]]",
		"an event's config":       "on:\n  push: main\n",
		"a filter that is a map":  "on:\n  pull_request:\n    branches: {a: b}\n",
		"a file that is no map":   "- on: push",
		"an event given two ways": "on:\n  push:\n  push:\n    branches: [main]\n",
	} {
		t.Run("error: "+name, func(t *testing.T) {
			got, err := startsForPull(forge.WorkflowFile{Name: "ci.yaml", Content: content}, "ai/4-x", "feature/1-y")
			if err == nil || got || !strings.Contains(err.Error(), "ci.yaml") {
				t.Errorf("startsForPull = %t, %v; want an error that names the file", got, err)
			}
		})
	}
}

// workflowsForge fails the read of the workflow files.
type workflowsForge struct {
	*ciFixForge
	err   error
	reads int
}

func (f *workflowsForge) WorkflowFiles(ctx context.Context, branch string) ([]forge.WorkflowFile, error) {
	f.reads++
	if f.err != nil {
		return nil, f.err
	}
	return f.ciFixForge.WorkflowFiles(ctx, branch)
}

// installedWorkflows are the files onboarding writes, by path.
func installedWorkflows(t *testing.T) map[string]string {
	t.Helper()
	files, err := onboard.Render(forge.NewMemory(workflow.ExclusiveScopes), ciFixCatalog(t), project.Config{},
		onboard.Options{Bot: "ai-bot", Workflows: []string{"feature"}, Version: "v0.14.1", SumsSHA256: strings.Repeat("0123456789abcdef", 4)}, "main")
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// FR-5, FR-6, AC-2, AC-9, AC-10, AC-11 of #688: the CI of a pull request's head.
func TestHeadCI(t *testing.T) {
	const dir = ".gitea/workflows/"
	refused := errors.New("refused")
	tests := map[string]struct {
		files    map[string]string
		runs     []forge.Run
		runsErr  error
		filesErr error
		fork     bool
		want     ciResult
		wantErr  string
		reads    int
	}{
		"passed":                                   {runs: []forge.Run{{Workflow: "ci.yaml", Conclusion: forge.RunSuccess}}, want: ciPassed},
		"failed":                                   {runs: []forge.Run{{Workflow: "ci.yaml", Conclusion: forge.RunFailure}}, want: ciFailed},
		"AC-2 a run that did not start":            {runs: []forge.Run{{Workflow: "ci.yaml", Conclusion: "startup_failure"}}, want: ciNone},
		"AC-9 no workflow file":                    {want: ciAbsent, reads: 1},
		"AC-9 the installed ones only":             {files: installedWorkflows(t), want: ciAbsent, reads: 1},
		"AC-9 a run of the engine's alone":         {files: installedWorkflows(t), runs: []forge.Run{{Workflow: "agents.yaml", Conclusion: forge.RunSuccess}}, want: ciAbsent, reads: 1},
		"a run of harness.yaml alone":              {files: installedWorkflows(t), runs: []forge.Run{{Workflow: "harness.yaml", Conclusion: forge.RunSuccess}}, want: ciAbsent, reads: 1},
		"AC-9 the engine's file, whatever it says": {files: map[string]string{dir + "agents.yaml": "on: [push"}, want: ciAbsent, reads: 1},
		"AC-10 a workflow is expected":             {files: map[string]string{dir + "ci.yaml": "on: pull_request"}, want: ciNone, reads: 1},
		"AC-10 with path filters":                  {files: map[string]string{dir + "ci.yaml": "on:\n  pull_request:\n    paths: ['x/**']\n"}, want: ciNone, reads: 1},
		"a fork is never absent":                   {fork: true, want: ciNone},
		"AC-11 the runs":                           {runsErr: refused, wantErr: "refused"},
		"AC-11 the files":                          {filesErr: refused, wantErr: "refused", reads: 1},
		"AC-11 one file, after an expected one":    {files: map[string]string{dir + "a.yaml": "on: push", dir + "b.yaml": "on: [push"}, wantErr: "b.yaml", reads: 1},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mem, base, svc := ciFixSetup(t, project.AutonomyAuto)
			f := &workflowsForge{ciFixForge: base, err: tt.filesErr}
			base.commitRunsErr, svc.T = tt.runsErr, f
			pr := forge.PullRequest{Number: 9, Head: "ai/4-x", Base: "feature/1-y", Fork: tt.fork}
			mem.SetFile(pr.Head, "x.go", "package x")
			for p, content := range tt.files {
				mem.SetFile(pr.Head, p, content)
			}
			for i, r := range tt.runs {
				r.ID, r.Commit, r.Status = int64(i+1), shaA, forge.RunCompleted
				mem.SetRun(r)
			}
			got, err := svc.headCI(context.Background(), pr, shaA)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || got != ciNone {
					t.Errorf("headCI = %d, %v; want an error with %q", got, err, tt.wantErr)
				}
			} else if err != nil || got != tt.want {
				t.Errorf("headCI = %d, %v; want %d", got, err, tt.want)
			}
			if f.reads != tt.reads {
				t.Errorf("%d read(s) of the workflow files, want %d", f.reads, tt.reads)
			}
		})
	}
}

// AC-9 of #688: no installed workflow but the engine's own can start for a part's pull request, which is
// what makes the absent CI of such a repository safe to read.
func TestInstalledWorkflowsStartForNoPull(t *testing.T) {
	seen := 0
	for p, content := range installedWorkflows(t) {
		if path.Base(path.Dir(p)) != "workflows" {
			continue
		}
		seen++
		if starts, err := startsForPull(forge.WorkflowFile{Name: path.Base(p), Content: content}, "ai/4-x", "feature/1-y"); err != nil || starts {
			t.Errorf("%s: startsForPull = %t, %v; want false", p, starts, err)
		}
	}
	if seen < 2 {
		t.Fatalf("%d installed workflow file(s) checked", seen)
	}
}
