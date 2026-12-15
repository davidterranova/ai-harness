package upgrade

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// githubMemory is the in-memory forge laid out as a GitHub repository.
type githubMemory struct{ *forge.Memory }

func (githubMemory) CIDir() string { return ".github" }

// failingFiles fails the read of one path.
type failingFiles struct {
	Source
	path string
}

func (f failingFiles) FileContent(ctx context.Context, branch, path string) (string, string, error) {
	if path == f.path {
		return "", "", errors.New("boom")
	}
	return f.Source.FileContent(ctx, branch, path)
}

// repo lays the workflows of a repository on main; an empty one is left out.
func repo(kind, agents, harness string) Source {
	m := forge.NewMemory(nil)
	ci, src := ".gitea", Source(m)
	if kind == "github" {
		ci, src = ".github", githubMemory{m}
	}
	if agents != "" {
		m.SetFile("main", ci+"/workflows/agents.yaml", agents)
	}
	if harness != "" {
		m.SetFile("main", ci+"/workflows/harness.yaml", harness)
	}
	return src
}

func TestDetect(t *testing.T) {
	tests := []struct {
		name string
		w    v013
		want Detection
	}{
		{
			name: "gitea, go image",
			w:    v013{Kind: "gitea", Tag: "v0.13.0-go", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"},
			want: Detection{ImageMode: true, Version: "v0.13.0-go", Toolchain: ToolchainGo, AgentRunsOn: []string{"agent"}, SyncRunsOn: []string{"ubuntu-latest"}},
		},
		{
			name: "gitea, base image",
			w:    v013{Kind: "gitea", Tag: "v0.13.0", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"},
			want: Detection{ImageMode: true, Version: "v0.13.0", Toolchain: ToolchainBase, AgentRunsOn: []string{"agent"}, SyncRunsOn: []string{"ubuntu-latest"}},
		},
		{
			name: "github, go image",
			w:    v013{Kind: "github", Tag: "v0.13.0-go", AgentRunsOn: "harness-agent", SyncRunsOn: "harness-sync"},
			want: Detection{ImageMode: true, Version: "v0.13.0-go", Toolchain: ToolchainGo, AgentRunsOn: []string{"harness-agent"}, SyncRunsOn: []string{"harness-sync"}},
		},
		{
			name: "github, base image",
			w:    v013{Kind: "github", Tag: "v0.13.0", AgentRunsOn: "harness-agent", SyncRunsOn: "harness-sync"},
			want: Detection{ImageMode: true, Version: "v0.13.0", Toolchain: ToolchainBase, AgentRunsOn: []string{"harness-agent"}, SyncRunsOn: []string{"harness-sync"}},
		},
		{
			name: "runs-on edited to lists",
			w:    v013{Kind: "gitea", Tag: "v0.13.0-go", AgentRunsOn: "[self-hosted, linux]", SyncRunsOn: "[self-hosted]"},
			want: Detection{ImageMode: true, Version: "v0.13.0-go", Toolchain: ToolchainGo, AgentRunsOn: []string{"self-hosted", "linux"}, SyncRunsOn: []string{"self-hosted"}},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agents, harness := tc.w.workflows(t)
			d, err := Detect(context.Background(), repo(tc.w.Kind, agents, harness), "main")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(d, tc.want) {
				t.Errorf("detection = %+v, want %+v", d, tc.want)
			}
		})
	}
}

func TestDetectOfAnInstallModeRepositoryIsNotImageMode(t *testing.T) {
	const agents = "jobs:\n  dispatch:\n    runs-on: ubuntu-latest\n    env:\n      HARNESS_VERSION: v0.14.0\n"
	const harness = "jobs:\n  board-sync:\n    runs-on: ubuntu-latest\n    container: golang:1.27-trixie\n"
	for _, kind := range []string{"gitea", "github"} {
		t.Run(kind, func(t *testing.T) {
			d, err := Detect(context.Background(), repo(kind, agents, harness), "main")
			if err != nil {
				t.Fatal(err)
			}
			want := Detection{Version: "v0.14.0", Toolchain: ToolchainBase, AgentRunsOn: []string{"ubuntu-latest"}, SyncRunsOn: []string{"ubuntu-latest"}}
			if !reflect.DeepEqual(d, want) {
				t.Errorf("detection = %+v, want %+v", d, want)
			}
		})
	}
}

func TestDetectWithMissingFiles(t *testing.T) {
	w := v013{Kind: "gitea", Tag: "v0.13.0-go", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"}
	agents, harness := w.workflows(t)

	t.Run("neither file is not image mode", func(t *testing.T) {
		d, err := Detect(context.Background(), repo("gitea", "", ""), "main")
		if err != nil || !reflect.DeepEqual(d, Detection{Toolchain: ToolchainBase}) {
			t.Errorf("= %+v, %v; want nothing to migrate", d, err)
		}
	})
	t.Run("harness.yaml missing keeps the agent job", func(t *testing.T) {
		d, err := Detect(context.Background(), repo("gitea", agents, ""), "main")
		if err != nil {
			t.Fatal(err)
		}
		if !d.ImageMode || d.SyncRunsOn != nil || !reflect.DeepEqual(d.AgentRunsOn, []string{"agent"}) || d.Toolchain != ToolchainGo {
			t.Errorf("= %+v", d)
		}
	})
	t.Run("agents.yaml missing is a base repository", func(t *testing.T) {
		d, err := Detect(context.Background(), repo("gitea", "", harness), "main")
		if err != nil {
			t.Fatal(err)
		}
		if !d.ImageMode || d.Toolchain != ToolchainBase || d.AgentRunsOn != nil || !reflect.DeepEqual(d.SyncRunsOn, []string{"ubuntu-latest"}) || d.Version != "v0.13.0" {
			t.Errorf("= %+v", d)
		}
	})
}

func TestDetectErrors(t *testing.T) {
	w := v013{Kind: "gitea", Tag: "v0.13.0", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"}
	agents, harness := w.workflows(t)

	t.Run("an unparseable agents.yaml is named", func(t *testing.T) {
		_, err := Detect(context.Background(), repo("gitea", "jobs: [unclosed\n", harness), "main")
		if err == nil || !strings.Contains(err.Error(), ".gitea/workflows/agents.yaml") {
			t.Errorf("err = %v, want it to name .gitea/workflows/agents.yaml", err)
		}
	})
	t.Run("an unparseable harness.yaml is named, on github", func(t *testing.T) {
		_, err := Detect(context.Background(), repo("github", agents, "jobs: [unclosed\n"), "main")
		if err == nil || !strings.Contains(err.Error(), ".github/workflows/harness.yaml") {
			t.Errorf("err = %v, want it to name .github/workflows/harness.yaml", err)
		}
	})
	t.Run("a read failure is not mistaken for a missing file", func(t *testing.T) {
		src := failingFiles{Source: repo("gitea", agents, harness), path: ".gitea/workflows/agents.yaml"}
		_, err := Detect(context.Background(), src, "main")
		if err == nil || !strings.Contains(err.Error(), "read .gitea/workflows/agents.yaml") || !strings.Contains(err.Error(), "boom") {
			t.Errorf("err = %v", err)
		}
	})
}

func TestDetectionIsImageModeWhenEitherJobRunsInTheRunnerImage(t *testing.T) {
	image := jobFacts{Found: true, Image: RunnerImage + ":v0.12.0"}
	installed := jobFacts{Found: true, RunsOn: []string{"x"}}
	tests := []struct {
		name         string
		agents, sync jobFacts
		imageMode    bool
		version      string
		toolchain    string
	}{
		{"both installed", installed, installed, false, "", ToolchainBase},
		{"an installed agent job names its version", jobFacts{Found: true, Version: "v0.14.0"}, installed, false, "v0.14.0", ToolchainBase},
		{"only the agent job in the image", image, installed, true, "v0.12.0", ToolchainBase},
		{"only the sync job in the image", installed, image, true, "v0.12.0", ToolchainBase},
		{"another image is not the runner image", jobFacts{Found: true, Image: "golang:1.27-trixie"}, installed, false, "", ToolchainBase},
		{"the go tag of the agent job wins", jobFacts{Found: true, Image: RunnerImage + ":v0.12.0-go"}, image, true, "v0.12.0-go", ToolchainGo},
		{"a go tag on the sync job is not the go toolchain", installed, jobFacts{Found: true, Image: RunnerImage + ":v0.12.0-go"}, true, "v0.12.0-go", ToolchainBase},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := detection(tc.agents, tc.sync)
			if d.ImageMode != tc.imageMode || d.Version != tc.version || d.Toolchain != tc.toolchain {
				t.Errorf("= %+v, want image mode %v, version %q, toolchain %q", d, tc.imageMode, tc.version, tc.toolchain)
			}
		})
	}
}
