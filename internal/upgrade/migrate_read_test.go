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

// repo lays the files of a repository on main: its workflows (empty ones are left out) and a
// project.yaml with the given claude section.
func repo(t *testing.T, kind, agents, harness, claude string) Source {
	t.Helper()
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
	m.SetFile("main", ProjectFile, "workflows:\n  default: feature\n  enabled:\n    feature: 1\n"+claude)
	return src
}

func TestReadMigration(t *testing.T) {
	tests := []struct {
		name       string
		w          v013
		claude     string
		want       Detection
		wantMig    Migration // without Notes
		wantNoteIn string
	}{
		{
			name: "gitea, go image",
			w:    v013{Kind: "gitea", Tag: "v0.13.0-go", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"},
			want: Detection{ImageMode: true, Tag: "v0.13.0-go", Toolchain: ToolchainGo, AgentRunsOn: []string{"agent"}, SyncRunsOn: []string{"ubuntu-latest"}},
			wantMig: Migration{
				AgentRunsOn: []string{"agent"}, SyncRunsOn: []string{"ubuntu-latest"},
				AgentContainer: GoAgentContainer, AgentSetup: []string{goLintSetup}, ClaudeAuth: "oauth_token",
			},
			wantNoteIn: "golangci-lint " + GolangCILintVersion,
		},
		{
			name:    "gitea, base image",
			w:       v013{Kind: "gitea", Tag: "v0.13.0", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"},
			want:    Detection{ImageMode: true, Tag: "v0.13.0", Toolchain: ToolchainBase, AgentRunsOn: []string{"agent"}, SyncRunsOn: []string{"ubuntu-latest"}},
			wantMig: Migration{AgentRunsOn: []string{"agent"}, SyncRunsOn: []string{"ubuntu-latest"}, ClaudeAuth: "oauth_token"},
		},
		{
			name: "github, go image",
			w:    v013{Kind: "github", Tag: "v0.13.0-go", AgentRunsOn: "harness-agent", SyncRunsOn: "harness-sync"},
			want: Detection{ImageMode: true, Tag: "v0.13.0-go", Toolchain: ToolchainGo, AgentRunsOn: []string{"harness-agent"}, SyncRunsOn: []string{"harness-sync"}},
			wantMig: Migration{
				AgentRunsOn: []string{"harness-agent"}, SyncRunsOn: []string{"harness-sync"},
				AgentContainer: GoAgentContainer, AgentSetup: []string{goLintSetup}, ClaudeAuth: "oauth_token",
			},
		},
		{
			name:    "github, base image",
			w:       v013{Kind: "github", Tag: "v0.13.0", AgentRunsOn: "harness-agent", SyncRunsOn: "harness-sync"},
			want:    Detection{ImageMode: true, Tag: "v0.13.0", Toolchain: ToolchainBase, AgentRunsOn: []string{"harness-agent"}, SyncRunsOn: []string{"harness-sync"}},
			wantMig: Migration{AgentRunsOn: []string{"harness-agent"}, SyncRunsOn: []string{"harness-sync"}, ClaudeAuth: "oauth_token"},
		},
		{
			name:    "runs-on edited to lists",
			w:       v013{Kind: "gitea", Tag: "v0.13.0-go", AgentRunsOn: "[self-hosted, linux]", SyncRunsOn: "[self-hosted]"},
			want:    Detection{ImageMode: true, Tag: "v0.13.0-go", Toolchain: ToolchainGo, AgentRunsOn: []string{"self-hosted", "linux"}, SyncRunsOn: []string{"self-hosted"}},
			wantMig: Migration{AgentRunsOn: []string{"self-hosted", "linux"}, SyncRunsOn: []string{"self-hosted"}, AgentContainer: GoAgentContainer, AgentSetup: []string{goLintSetup}, ClaudeAuth: "oauth_token"},
		},
		{
			name:    "a claude.auth already set is kept",
			w:       v013{Kind: "gitea", Tag: "v0.13.0", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"},
			claude:  "claude:\n  auth: api_key\n",
			want:    Detection{ImageMode: true, Tag: "v0.13.0", Toolchain: ToolchainBase, AgentRunsOn: []string{"agent"}, SyncRunsOn: []string{"ubuntu-latest"}},
			wantMig: Migration{AgentRunsOn: []string{"agent"}, SyncRunsOn: []string{"ubuntu-latest"}, ClaudeAuth: "api_key"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agents, harness := tc.w.workflows(t)
			src := repo(t, tc.w.Kind, agents, harness, tc.claude)

			d, m, err := ReadMigration(context.Background(), src, "main")
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(d, tc.want) {
				t.Errorf("detection = %+v, want %+v", d, tc.want)
			}
			notes := strings.Join(m.Notes, "\n")
			m.Notes = nil
			if !reflect.DeepEqual(m, tc.wantMig) {
				t.Errorf("migration = %+v, want %+v", m, tc.wantMig)
			}
			if !strings.Contains(notes, tc.wantNoteIn) {
				t.Errorf("notes do not contain %q:\n%s", tc.wantNoteIn, notes)
			}
		})
	}
}

func TestReadMigrationOfAnInstallModeRepositoryIsEmpty(t *testing.T) {
	const agents = "jobs:\n  dispatch:\n    runs-on: ubuntu-latest\n    steps:\n      - run: harness dispatch\n"
	const harness = "jobs:\n  board-sync:\n    runs-on: ubuntu-latest\n    container: golang:1.27-trixie\n"
	for _, kind := range []string{"gitea", "github"} {
		t.Run(kind, func(t *testing.T) {
			d, m, err := ReadMigration(context.Background(), repo(t, kind, agents, harness, ""), "main")
			if err != nil {
				t.Fatal(err)
			}
			if d.ImageMode || !reflect.DeepEqual(m, Migration{}) {
				t.Errorf("= %+v, %+v; want no image mode and no migration", d, m)
			}
			if !reflect.DeepEqual(d.AgentRunsOn, []string{"ubuntu-latest"}) {
				t.Errorf("runs-on is still read: %v", d.AgentRunsOn)
			}
		})
	}
}

func TestReadMigrationWithMissingFiles(t *testing.T) {
	w := v013{Kind: "gitea", Tag: "v0.13.0-go", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"}
	agents, harness := w.workflows(t)

	t.Run("neither file is not image mode", func(t *testing.T) {
		d, m, err := ReadMigration(context.Background(), repo(t, "gitea", "", "", ""), "main")
		if err != nil || d.ImageMode || !reflect.DeepEqual(m, Migration{}) {
			t.Errorf("= %+v, %+v, %v; want nothing to migrate", d, m, err)
		}
	})
	t.Run("harness.yaml missing keeps the agent job and says so", func(t *testing.T) {
		d, m, err := ReadMigration(context.Background(), repo(t, "gitea", agents, "", ""), "main")
		if err != nil {
			t.Fatal(err)
		}
		if !d.ImageMode || d.SyncRunsOn != nil || !reflect.DeepEqual(m.AgentRunsOn, []string{"agent"}) || m.SyncRunsOn != nil {
			t.Errorf("= %+v, %+v", d, m)
		}
		if n := strings.Join(m.Notes, "\n"); !strings.Contains(n, "harness.yaml has no runs-on to keep") {
			t.Errorf("notes: %s", n)
		}
	})
	t.Run("agents.yaml missing is a base repository", func(t *testing.T) {
		d, m, err := ReadMigration(context.Background(), repo(t, "gitea", "", harness, ""), "main")
		if err != nil {
			t.Fatal(err)
		}
		if !d.ImageMode || d.Toolchain != ToolchainBase || m.AgentContainer != "" || m.AgentRunsOn != nil || !reflect.DeepEqual(m.SyncRunsOn, []string{"ubuntu-latest"}) {
			t.Errorf("= %+v, %+v", d, m)
		}
	})
}

func TestReadMigrationErrors(t *testing.T) {
	w := v013{Kind: "gitea", Tag: "v0.13.0", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"}
	agents, harness := w.workflows(t)

	t.Run("an unparseable agents.yaml is named", func(t *testing.T) {
		_, _, err := ReadMigration(context.Background(), repo(t, "gitea", "jobs: [unclosed\n", harness, ""), "main")
		if err == nil || !strings.Contains(err.Error(), ".gitea/workflows/agents.yaml") {
			t.Errorf("err = %v, want it to name .gitea/workflows/agents.yaml", err)
		}
	})
	t.Run("an unparseable harness.yaml is named, on github", func(t *testing.T) {
		_, _, err := ReadMigration(context.Background(), repo(t, "github", agents, "jobs: [unclosed\n", ""), "main")
		if err == nil || !strings.Contains(err.Error(), ".github/workflows/harness.yaml") {
			t.Errorf("err = %v, want it to name .github/workflows/harness.yaml", err)
		}
	})
	t.Run("a read failure is not mistaken for a missing file", func(t *testing.T) {
		src := failingFiles{Source: repo(t, "gitea", agents, harness, ""), path: ".gitea/workflows/agents.yaml"}
		_, _, err := ReadMigration(context.Background(), src, "main")
		if err == nil || !strings.Contains(err.Error(), "read .gitea/workflows/agents.yaml") || !strings.Contains(err.Error(), "boom") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("image mode without project.yaml is a repository not onboarded", func(t *testing.T) {
		m := forge.NewMemory(nil)
		m.SetFile("main", ".gitea/workflows/agents.yaml", agents)
		_, _, err := ReadMigration(context.Background(), m, "main")
		if err == nil || !strings.Contains(err.Error(), ProjectFile) || !strings.Contains(err.Error(), "not onboarded") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("an invalid project.yaml is named", func(t *testing.T) {
		m := forge.NewMemory(nil)
		m.SetFile("main", ".gitea/workflows/agents.yaml", agents)
		m.SetFile("main", ProjectFile, "bogus: 1\n")
		_, _, err := ReadMigration(context.Background(), m, "main")
		if err == nil || !strings.Contains(err.Error(), ProjectFile) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("an already migrated repository needs no project.yaml", func(t *testing.T) {
		m := forge.NewMemory(nil)
		m.SetFile("main", ".gitea/workflows/agents.yaml", "jobs:\n  dispatch:\n    runs-on: x\n")
		if _, _, err := ReadMigration(context.Background(), m, "main"); err != nil {
			t.Errorf("err = %v", err)
		}
	})
}

func TestDetectionIsImageModeWhenEitherJobRunsInTheRunnerImage(t *testing.T) {
	image := jobFacts{Found: true, Image: RunnerImage + ":v0.12.0"}
	installed := jobFacts{Found: true, RunsOn: []string{"x"}}
	tests := []struct {
		name          string
		agents, sync  jobFacts
		imageMode     bool
		tag, toolchan string
	}{
		{"both installed", installed, installed, false, "", ToolchainBase},
		{"only the agent job in the image", image, installed, true, "v0.12.0", ToolchainBase},
		{"only the sync job in the image", installed, image, true, "v0.12.0", ToolchainBase},
		{"another image is not the runner image", jobFacts{Found: true, Image: "golang:1.27-trixie"}, installed, false, "", ToolchainBase},
		{"the go tag of the agent job wins", jobFacts{Found: true, Image: RunnerImage + ":v0.12.0-go"}, image, true, "v0.12.0-go", ToolchainGo},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := detection(tc.agents, tc.sync)
			if d.ImageMode != tc.imageMode || d.Tag != tc.tag || d.Toolchain != tc.toolchan {
				t.Errorf("= %+v, want image mode %v, tag %q, toolchain %q", d, tc.imageMode, tc.tag, tc.toolchan)
			}
		})
	}
}
