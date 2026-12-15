package upgrade

import (
	"context"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// githubAdmin is the fake repository laid out as a GitHub one.
type githubAdmin struct{ *fakeAdmin }

func (githubAdmin) Kind() string  { return forge.KindGitHub }
func (githubAdmin) CIDir() string { return ".github" }

// imageModeRepository is a repository as v0.13.0 left it: the workflows it rendered and
// customProject (plus extra) as project.yaml.
func imageModeRepository(t *testing.T, w v013, extra string) forge.Admin {
	t.Helper()
	f := &fakeAdmin{Memory: forge.NewMemory(workflow.ExclusiveScopes), t: t, files: map[string]string{},
		branches: map[string]bool{}, commits: map[string]map[string]string{}}
	var admin forge.Admin = f
	ci := ".gitea"
	if w.Kind == forge.KindGitHub {
		admin, ci = githubAdmin{f}, ".github"
	}
	f.files[ci+"/workflows/agents.yaml"], f.files[ci+"/workflows/harness.yaml"] = w.workflows(t)
	f.files[ProjectFile] = customProject + extra
	return admin
}

// repositoryOf is the fake behind an admin made by imageModeRepository.
func repositoryOf(a forge.Admin) *fakeAdmin {
	if g, ok := a.(githubAdmin); ok {
		return g.fakeAdmin
	}
	return a.(*fakeAdmin)
}

func ciDirOf(a forge.Admin) string { return a.CIDir() }

func TestRunMovesAnImageModeRepositoryToInstallMode(t *testing.T) {
	tests := []struct {
		name      string
		w         v013
		wantRuns  string // the runs-on line of the agent job
		wantSync  string
		wantGo    bool
		wantLabel []string
	}{
		{"gitea, base", v013{Kind: "gitea", Tag: "v0.13.0", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"}, "runs-on: agent\n", "runs-on: ubuntu-latest\n", false, []string{"agent"}},
		{"gitea, go", v013{Kind: "gitea", Tag: "v0.13.0-go", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"}, "runs-on: agent\n", "runs-on: ubuntu-latest\n", true, []string{"agent"}},
		{"github, base", v013{Kind: "github", Tag: "v0.13.0", AgentRunsOn: "harness-agent", SyncRunsOn: "harness-sync"}, "runs-on: harness-agent\n", "runs-on: harness-sync\n", false, []string{"harness-agent"}},
		{"github, go", v013{Kind: "github", Tag: "v0.13.0-go", AgentRunsOn: "harness-agent", SyncRunsOn: "harness-sync"}, "runs-on: harness-agent\n", "runs-on: harness-sync\n", true, []string{"harness-agent"}},
		{"hand-edited label lists are kept", v013{Kind: "gitea", Tag: "v0.13.0-go", AgentRunsOn: "[self-hosted, linux, arm64]", SyncRunsOn: "[self-hosted]"}, "runs-on: [self-hosted, linux, arm64]\n", "runs-on: self-hosted\n", true, []string{"self-hosted", "linux", "arm64"}},
	}
	for _, tc := range tests {
		for _, dry := range []bool{false, true} {
			name := tc.name
			if dry {
				name += ", dry run"
			}
			t.Run(name, func(t *testing.T) {
				admin := imageModeRepository(t, tc.w, "")
				f, ci := repositoryOf(admin), ciDirOf(admin)
				o := opts("v0.14.1")
				o.DryRun = dry

				rep, err := Run(context.Background(), admin, catalog(t), o)
				if err != nil {
					t.Fatal(err)
				}
				// The report says each moved setting, a dry run too.
				wantStatus := "done"
				if dry {
					wantStatus = "dry-run"
				}
				if got := statusOf(rep, "install mode"); got != wantStatus {
					t.Errorf("install mode step is %q, want %q: %+v", got, wantStatus, rep.Steps)
				}
				for _, n := range []string{"claude.auth: oauth_token", "runs-on " + strings.Join(tc.wantLabel, ", ") + " kept"} {
					if !stepHas(rep, "migration", n) {
						t.Errorf("no migration step says %q: %+v", n, rep.Steps)
					}
				}
				if tc.wantGo != stepHas(rep, "migration", "public image "+GoAgentContainer) {
					t.Errorf("the Go container note is wrong for go=%v", tc.wantGo)
				}

				if dry {
					if len(f.commits) != 0 || len(f.Pulls) != 0 || rep.Opened {
						t.Fatalf("a dry run changes nothing: %+v %+v", f.commits, f.Pulls)
					}
					if d := detailOf(rep, "files"); !strings.Contains(d, ProjectFile) || !strings.Contains(d, ci+"/workflows/agents.yaml") {
						t.Errorf("the dry run must list the files it would change: %q", d)
					}
					return
				}
				if !rep.Opened || len(f.Pulls) != 1 {
					t.Fatalf("pulls %+v, report %+v", f.Pulls, rep)
				}
				files := f.commits["harness/upgrade-v0.14.1"]
				agents, harness := files[ci+"/workflows/agents.yaml"], files[ci+"/workflows/harness.yaml"]
				for name, content := range map[string]string{"agents.yaml": agents, "harness.yaml": harness} {
					if strings.Contains(content, "harness-runner") || strings.Contains(content, "credentials:") {
						t.Errorf("%s still runs in the runner image:\n%s", name, content)
					}
					if !strings.Contains(content, "HARNESS_VERSION: v0.14.1\n") {
						t.Errorf("%s must install v0.14.1", name)
					}
				}
				if !strings.Contains(agents, tc.wantRuns) || !strings.Contains(harness, tc.wantSync) {
					t.Errorf("runner labels not kept:\n%s\n%s", agents, harness)
				}
				if got := strings.Contains(agents, "container: \""+GoAgentContainer+"\"\n"); got != tc.wantGo {
					t.Errorf("container %s in agents.yaml = %v, want %v:\n%s", GoAgentContainer, got, tc.wantGo, agents)
				}
				if got := strings.Contains(agents, goLintSetup); got != tc.wantGo {
					t.Errorf("golangci-lint setup in agents.yaml = %v, want %v:\n%s", got, tc.wantGo, agents)
				}
				if strings.Contains(harness, "container:") {
					t.Errorf("the board-sync job has no container:\n%s", harness)
				}

				written := files[ProjectFile]
				if !strings.HasPrefix(written, customProject) {
					t.Errorf("project.yaml must keep what it had, comments included, and only add:\n%s", written)
				}
				got, err := project.Decode([]byte(written))
				if err != nil {
					t.Fatal(err)
				}
				if got.Claude.Auth != "oauth_token" || got.AgentRunner().RunsOn[0] != tc.wantLabel[0] || len(got.AgentRunner().RunsOn) != len(tc.wantLabel) {
					t.Errorf("project.yaml says %+v", got)
				}
				if (got.Runners.Agent.Container == GoAgentContainer) != tc.wantGo || (len(got.Runners.Agent.Setup) == 1) != tc.wantGo {
					t.Errorf("project.yaml runners.agent = %+v", got.Runners.Agent)
				}

				// The pull request says plainly what moved.
				body := f.Pulls[0].Body
				if !strings.Contains(body, "Moved from the runner image to install mode") || !strings.Contains(body, "claude.auth: oauth_token") {
					t.Errorf("body does not say what moved:\n%s", body)
				}
				for _, s := range rep.Steps {
					if s.Name == "migration" && !strings.Contains(body, s.Detail) {
						t.Errorf("body lacks the note %q", s.Detail)
					}
				}

				// Once merged, the repository is up to date.
				for p, c := range files {
					f.files[p] = c
				}
				again, err := Run(context.Background(), admin, catalog(t), opts("v0.14.1"))
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(detailOf(again, "upgrade"), "already up to date") || stepHas(again, "install mode", "") {
					t.Errorf("a migrated repository is up to date, got %+v", again.Steps)
				}
			})
		}
	}
}

// stepHas reports whether a step of the report has the name and its detail contains the text.
func stepHas(rep Report, name, text string) bool {
	for _, s := range rep.Steps {
		if s.Name == name && strings.Contains(s.Detail, text) {
			return true
		}
	}
	return false
}

func TestRunKeepsTheRunnersAProjectAlreadyHas(t *testing.T) {
	w := v013{Kind: "gitea", Tag: "v0.13.0-go", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"}
	const runners = "\nrunners:  # chosen by hand\n  agent:\n    runs_on: [mine]\n"
	admin := imageModeRepository(t, w, runners)
	f := repositoryOf(admin)

	rep, err := Run(context.Background(), admin, catalog(t), opts("v0.14.1"))
	if err != nil {
		t.Fatal(err)
	}
	files := f.commits["harness/upgrade-v0.14.1"]
	agents := files[".gitea/workflows/agents.yaml"]
	if !strings.Contains(agents, "runs-on: mine\n") || strings.Contains(agents, "container:") || strings.Contains(agents, "golangci") {
		t.Errorf("the runners of project.yaml win over the old workflows:\n%s", agents)
	}
	written := files[ProjectFile]
	if strings.Count(written, "runners:") != 1 || !strings.HasPrefix(written, customProject+runners) {
		t.Errorf("project.yaml must keep its runners and add only claude.auth:\n%s", written)
	}
	if !stepHas(rep, "migration", "they win") || stepHas(rep, "migration", "kept") {
		t.Errorf("the report says the runners won: %+v", rep.Steps)
	}
}

func TestRunMovesAnImageModeRepositoryThatAlreadySetsClaudeAuth(t *testing.T) {
	w := v013{Kind: "gitea", Tag: "v0.13.0", AgentRunsOn: "agent", SyncRunsOn: "ubuntu-latest"}
	admin := imageModeRepository(t, w, "\nclaude:\n  auth: api_key\n")
	f := repositoryOf(admin)
	rep, err := Run(context.Background(), admin, catalog(t), opts("v0.14.1"))
	if err != nil {
		t.Fatal(err)
	}
	written := f.commits["harness/upgrade-v0.14.1"][ProjectFile]
	if strings.Count(written, "claude:") != 1 || !strings.Contains(written, "auth: api_key") || strings.Contains(written, "oauth_token") {
		t.Errorf("claude.auth is kept:\n%s", written)
	}
	if stepHas(rep, "migration", "claude.auth") {
		t.Errorf("nothing moved for claude.auth: %+v", rep.Steps)
	}
}

func TestRunWithAnUnparseableWorkflowNamesIt(t *testing.T) {
	w := v013{Kind: "github", Tag: "v0.13.0", AgentRunsOn: "harness-agent", SyncRunsOn: "harness-sync"}
	admin := imageModeRepository(t, w, "")
	f := repositoryOf(admin)
	f.files[".github/workflows/agents.yaml"] = "jobs: [unclosed\n"
	_, err := Run(context.Background(), admin, catalog(t), opts("v0.14.1"))
	if err == nil || !strings.Contains(err.Error(), ".github/workflows/agents.yaml") {
		t.Fatalf("err = %v", err)
	}
	if len(f.commits) != 0 || len(f.Pulls) != 0 {
		t.Error("a refused upgrade changes nothing")
	}
}

// A change of runners in project.yaml reaches the workflows by an upgrade at the same version:
// "up to date" means the rendered files match the repository's, not that the versions do.
func TestRunAtTheSameVersionRendersWhatProjectYamlNowSays(t *testing.T) {
	const runners = "\nrunners:\n  agent:\n    runs_on: [self-hosted, linux]\n  sync:\n    runs_on: ubuntu-24.04\n"
	for _, dry := range []bool{false, true} {
		name := "opens a pull request"
		if dry {
			name = "dry run reports it"
		}
		t.Run(name, func(t *testing.T) {
			f := onboarded(t, "v0.14.1")
			f.files[ProjectFile] += runners
			o := opts("v0.14.1")
			o.DryRun = dry

			rep, err := Run(context.Background(), f, catalog(t), o)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(detailOf(rep, "upgrade"), "already up to date") {
				t.Fatalf("the workflows no longer match project.yaml: %+v", rep.Steps)
			}
			if dry {
				d := detailOf(rep, "files")
				if !strings.Contains(d, ".gitea/workflows/agents.yaml") || !strings.Contains(d, ".gitea/workflows/harness.yaml") || strings.Contains(d, ProjectFile) {
					t.Errorf("the dry run lists the two workflows, not project.yaml: %q", d)
				}
				if len(f.commits) != 0 || len(f.Pulls) != 0 {
					t.Error("a dry run changes nothing")
				}
				return
			}
			files := f.commits["harness/upgrade-v0.14.1"]
			if !strings.Contains(files[".gitea/workflows/agents.yaml"], "runs-on: [self-hosted, linux]\n") ||
				!strings.Contains(files[".gitea/workflows/harness.yaml"], "runs-on: ubuntu-24.04\n") {
				t.Errorf("the new runs-on is missing:\n%s\n%s", files[".gitea/workflows/agents.yaml"], files[".gitea/workflows/harness.yaml"])
			}
			if _, ok := files[ProjectFile]; ok {
				t.Error("project.yaml is the repository's own: it is not written")
			}
			if len(f.Pulls) != 1 || strings.Contains(f.Pulls[0].Body, "Moved from the runner image") {
				t.Errorf("one pull request, with no migration section: %+v", f.Pulls)
			}
		})
	}
}
