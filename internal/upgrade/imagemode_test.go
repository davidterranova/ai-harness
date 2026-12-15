package upgrade

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseJobOfTheWorkflowsV013Rendered(t *testing.T) {
	tests := []struct {
		name      string
		w         v013
		wantAgent jobFacts
		wantSync  jobFacts
	}{
		{
			name:      "gitea go image",
			w:         v013{Kind: "gitea", Tag: "v0.13.0-go", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"},
			wantAgent: jobFacts{Found: true, RunsOn: []string{"agent"}, Image: RunnerImage + ":v0.13.0-go"},
			wantSync:  jobFacts{Found: true, RunsOn: []string{"ubuntu-latest"}, Image: RunnerImage + ":v0.13.0"},
		},
		{
			name:      "github base image",
			w:         v013{Kind: "github", Tag: "v0.13.0", AgentRunsOn: "harness-agent", SyncRunsOn: "harness-sync"},
			wantAgent: jobFacts{Found: true, RunsOn: []string{"harness-agent"}, Image: RunnerImage + ":v0.13.0"},
			wantSync:  jobFacts{Found: true, RunsOn: []string{"harness-sync"}, Image: RunnerImage + ":v0.13.0"},
		},
		{
			name:      "runs-on edited to a flow list",
			w:         v013{Kind: "gitea", Tag: "v0.13.0-go", AgentRunsOn: "[self-hosted, linux, arm64]", SyncRunsOn: "[self-hosted]"},
			wantAgent: jobFacts{Found: true, RunsOn: []string{"self-hosted", "linux", "arm64"}, Image: RunnerImage + ":v0.13.0-go"},
			wantSync:  jobFacts{Found: true, RunsOn: []string{"self-hosted"}, Image: RunnerImage + ":v0.13.0"},
		},
		{
			name:      "runs-on edited to a quoted label",
			w:         v013{Kind: "gitea", Tag: "v0.13.0", AgentRunsOn: `"ubuntu-22.04"`, SyncRunsOn: `"ubuntu-22.04"`},
			wantAgent: jobFacts{Found: true, RunsOn: []string{"ubuntu-22.04"}, Image: RunnerImage + ":v0.13.0"},
			wantSync:  jobFacts{Found: true, RunsOn: []string{"ubuntu-22.04"}, Image: RunnerImage + ":v0.13.0"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agents, harness := tc.w.workflows(t)
			got, err := parseJob("agents.yaml", agents, agentJob)
			if err != nil || !reflect.DeepEqual(got, tc.wantAgent) {
				t.Errorf("agent job = %+v, %v; want %+v", got, err, tc.wantAgent)
			}
			got, err = parseJob("harness.yaml", harness, syncJob)
			if err != nil || !reflect.DeepEqual(got, tc.wantSync) {
				t.Errorf("sync job = %+v, %v; want %+v", got, err, tc.wantSync)
			}
		})
	}
}

func TestParseJobReadsABlockListAndABareContainer(t *testing.T) {
	raw := "jobs:\n  dispatch:\n    runs-on:\n      - self-hosted\n      - gpu\n    container: " + RunnerImage + ":v0.13.0\n"
	got, err := parseJob("agents.yaml", raw, agentJob)
	want := jobFacts{Found: true, RunsOn: []string{"self-hosted", "gpu"}, Image: RunnerImage + ":v0.13.0"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v; want %+v", got, err, want)
	}
}

func TestParseJobReadsTheVersionOfAnInstallModeJob(t *testing.T) {
	raw := "jobs:\n  dispatch:\n    runs-on: ubuntu-latest\n    env:\n      FORGE_KIND: gitea\n      HARNESS_VERSION: v0.14.1\n"
	got, err := parseJob("agents.yaml", raw, agentJob)
	if err != nil || got.Version != "v0.14.1" || got.Image != "" {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestParseJobWithoutTheJobOrAContainer(t *testing.T) {
	got, err := parseJob("agents.yaml", "jobs:\n  other:\n    runs-on: x\n", agentJob)
	if err != nil || got.Found {
		t.Errorf("a missing job = %+v, %v; want not found", got, err)
	}
	got, err = parseJob("agents.yaml", "jobs:\n  dispatch:\n    runs-on: x\n", agentJob)
	if err != nil || !got.Found || got.Image != "" {
		t.Errorf("no container = %+v, %v; want found with no image", got, err)
	}
}

func TestParseJobErrorsNameTheFile(t *testing.T) {
	tests := []struct {
		name, raw, want string
	}{
		{"not yaml", "jobs: [unclosed\n", "agents.yaml: cannot parse"},
		{"group form", "jobs:\n  dispatch:\n    runs-on:\n      group: big\n      labels: [x]\n", "agents.yaml: runs-on of job dispatch"},
		{"a label that is a list", "jobs:\n  dispatch:\n    runs-on: [[a], b]\n", "agents.yaml: runs-on of job dispatch"},
		{"container as a list", "jobs:\n  dispatch:\n    runs-on: x\n    container: [a]\n", "agents.yaml: container of job dispatch"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseJob("agents.yaml", tc.raw, agentJob)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestRunnerTag(t *testing.T) {
	tests := []struct {
		image, tag string
		ok         bool
	}{
		{RunnerImage + ":v0.13.0", "v0.13.0", true},
		{RunnerImage + ":v0.13.0-go", "v0.13.0-go", true},
		{RunnerImage + ":main", "main", true},
		{RunnerImage + ":v0.13.0@sha256:abc", "v0.13.0", true},
		{RunnerImage, "", false},
		{RunnerImage + ":", "", false},
		{"golang:1.27-trixie", "", false},
		{"", "", false},
	}
	for _, tc := range tests {
		tag, ok := runnerTag(tc.image)
		if tag != tc.tag || ok != tc.ok {
			t.Errorf("runnerTag(%q) = %q, %v; want %q, %v", tc.image, tag, ok, tc.tag, tc.ok)
		}
	}
}
