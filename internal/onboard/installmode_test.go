package onboard

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// job is a job of a generated workflow file, parsed.
type job struct {
	If        string            `yaml:"if"`
	Needs     any               `yaml:"needs"`
	RunsOn    any               `yaml:"runs-on"`
	Container any               `yaml:"container"`
	Timeout   int               `yaml:"timeout-minutes"`
	Outputs   map[string]string `yaml:"outputs"`
	Env       map[string]string `yaml:"env"`
	Steps     []step            `yaml:"steps"`
}

type step struct {
	Name    string            `yaml:"name"`
	ID      string            `yaml:"id"`
	If      string            `yaml:"if"`
	Timeout int               `yaml:"timeout-minutes"`
	Env     map[string]string `yaml:"env"`
	Run     string            `yaml:"run"`
}

func (j job) stepNames() []string {
	var names []string
	for _, s := range j.Steps {
		names = append(names, s.Name)
	}
	return names
}

// parseJobs returns the jobs of a workflow file by id.
func parseJobs(t *testing.T, content string) map[string]job {
	t.Helper()
	var f struct {
		Jobs map[string]job `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(content), &f); err != nil {
		t.Fatalf("not a workflow: %v\n%s", err, content)
	}
	return f.Jobs
}

// parseJob returns the job of a workflow file that has one.
func parseJob(t *testing.T, content string) job {
	t.Helper()
	jobs := parseJobs(t, content)
	if len(jobs) != 1 {
		t.Fatalf("not a workflow with one job:\n%s", content)
	}
	for _, j := range jobs {
		return j
	}
	return job{}
}

func renderWith(t *testing.T, p forge.Platform, runners project.Runners) map[string]string {
	t.Helper()
	return renderVersion(t, p, runners, rendering().Version)
}

func renderVersion(t *testing.T, p forge.Platform, runners project.Runners, version string) map[string]string {
	t.Helper()
	o := rendering()
	o.Version = version
	o.Runners = runners
	proj, err := projectConfig(catalog(t), o)
	if err != nil {
		t.Fatal(err)
	}
	files, err := Render(p, catalog(t), proj, o, "main")
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestRenderFollowsTheRunners(t *testing.T) {
	multi := "echo one\nif true; then\n  echo \"two\"\nfi"
	tests := []struct {
		name          string
		runners       project.Runners
		agentRunsOn   any
		agentCont     any
		syncRunsOn    any
		syncCont      any
		setup         string // the script of the setup step, "" for none
		wantAgentName []string
	}{
		{
			name: "defaults", agentRunsOn: "ubuntu-latest", syncRunsOn: "ubuntu-latest",
			wantAgentName: []string{"Install the harness", "Check out the repository", "Run the agents that are due", "Remove the checkout"},
		},
		{
			name:        "labels, containers and setup",
			runners:     project.Runners{Agent: project.Runner{RunsOn: []string{"self-hosted", "linux", "x64"}, Container: "golang:1.27-trixie", Setup: []string{"go install x@v1", multi}}, Sync: project.Runner{RunsOn: []string{"small"}, Container: "alpine:3"}},
			agentRunsOn: []any{"self-hosted", "linux", "x64"}, agentCont: "golang:1.27-trixie",
			syncRunsOn: "small", syncCont: "alpine:3",
			setup:         "go install x@v1\n" + multi + "\n",
			wantAgentName: []string{"Install the harness", "Set up the toolchain", "Check out the repository", "Run the agents that are due", "Remove the checkout"},
		},
		{
			name:        "a label that needs quoting",
			runners:     project.Runners{Agent: project.Runner{RunsOn: []string{"ubuntu-24.04-arm", "gpu: yes"}}},
			agentRunsOn: []any{"ubuntu-24.04-arm", "gpu: yes"}, syncRunsOn: "ubuntu-latest",
			wantAgentName: []string{"Install the harness", "Check out the repository", "Run the agents that are due", "Remove the checkout"},
		},
	}
	for _, p := range []struct {
		name string
		p    forge.Platform
		dir  string
	}{{"gitea", forge.NewMemory(workflow.ExclusiveScopes), ".gitea"}, {"github", githubLike{}, ".github"}} {
		for _, tc := range tests {
			t.Run(p.name+" "+tc.name, func(t *testing.T) {
				files := renderWith(t, p.p, tc.runners)
				agentFile, syncFile := files[p.dir+"/workflows/agents.yaml"], files[p.dir+"/workflows/harness.yaml"]
				agents, sync := parseJob(t, agentFile), parseJob(t, syncFile)

				if !equalAny(agents.RunsOn, tc.agentRunsOn) || !equalAny(agents.Container, tc.agentCont) {
					t.Errorf("agents runs on %v in %v, want %v in %v", agents.RunsOn, agents.Container, tc.agentRunsOn, tc.agentCont)
				}
				if !equalAny(sync.RunsOn, tc.syncRunsOn) || !equalAny(sync.Container, tc.syncCont) {
					t.Errorf("sync runs on %v in %v, want %v in %v", sync.RunsOn, sync.Container, tc.syncRunsOn, tc.syncCont)
				}
				wantSteps := tc.wantAgentName
				if p.name == "github" && tc.name == "defaults" {
					// A GitHub-hosted Ubuntu runner with no container installs the sandbox (TD-5).
					wantSteps = slices.Insert(slices.Clone(wantSteps), 1, "Install the sandbox")
				}
				if got := agents.stepNames(); !slices.Equal(got, wantSteps) {
					t.Errorf("agent steps = %v, want %v", got, wantSteps)
				}
				if got := sync.stepNames()[0]; got != "Install the harness" {
					t.Errorf("the first step of board sync is %q", got)
				}
				if tc.setup != "" && agents.Steps[1].Run != tc.setup {
					t.Errorf("the setup step runs %q, want %q", agents.Steps[1].Run, tc.setup)
				}
				// The pin and the version are in both jobs' env; the install step reads them.
				for name, j := range map[string]job{"agents": agents, "sync": sync} {
					if j.Env["HARNESS_VERSION"] != "v0.14.1" || j.Env["HARNESS_SHA256SUMS"] != testSums {
						t.Errorf("%s env = %v", name, j.Env)
					}
					if _, ok := j.Env["HARNESS_DOWNLOAD_TOKEN"]; ok {
						t.Errorf("%s: the download token is in the job's env, where `harness` and the agents would see it", name)
					}
				}
				// The runners come from project.yaml, which says the same.
				got, err := project.Decode([]byte(files[".ai-harness/project.yaml"]))
				if err != nil {
					t.Fatalf("project.yaml: %v\n%s", err, files[".ai-harness/project.yaml"])
				}
				want := project.Config{Runners: tc.runners}
				if !equalRunner(got.AgentRunner(), want.AgentRunner()) || !equalRunner(got.SyncRunner(), want.SyncRunner()) {
					t.Errorf("project.yaml has the runners %+v / %+v, want %+v / %+v", got.AgentRunner(), got.SyncRunner(), want.AgentRunner(), want.SyncRunner())
				}
				if err := got.Validate(catalog(t)); err != nil {
					t.Errorf("project.yaml does not validate: %v", err)
				}
				// AC2: no image, registry credential or fixed label.
				for name, content := range files {
					for _, bad := range []string{"harness-runner", "HARNESS_REGISTRY_TOKEN", "credentials:", "ai-bot/"} {
						if strings.Contains(content, bad) {
							t.Errorf("%s contains %q", name, bad)
						}
					}
				}
				if tc.name != "defaults" {
					for _, content := range []string{agentFile, syncFile} {
						if strings.Contains(content, "ubuntu-latest") && tc.name == "labels, containers and setup" {
							t.Errorf("a fixed runner label is left in a workflow:\n%s", content)
						}
					}
				}
			})
		}
	}
}

func equalAny(a, b any) bool {
	if a == nil || b == nil {
		return a == b
	}
	as, aok := a.([]any)
	bs, bok := b.([]any)
	if aok && bok {
		return slices.Equal(as, bs)
	}
	return !aok && !bok && a == b
}

func equalRunner(a, b project.Runner) bool {
	return slices.Equal(a.RunsOn, b.RunsOn) && a.Container == b.Container && slices.Equal(a.Setup, b.Setup)
}

// AC-26, FR-18, EC-17: on a GitHub-hosted Ubuntu runner, the agent job installs bubblewrap and changes
// no kernel setting; in a job container there, it runs the container with the three unconfined options
// of internal/sandbox/container-options (O-9). Elsewhere it adds neither.
func TestTheAgentJobGetsWhatTheSandboxNeeds(t *testing.T) {
	unconfined, err := sandbox.ContainerOptions(sandbox.Unconfined)
	if err != nil {
		t.Fatal(err)
	}
	gitea := forge.NewMemory(workflow.ExclusiveScopes)
	tests := []struct {
		name    string
		p       forge.Platform
		runner  project.Runner
		install bool
		options string // the container's options; "" for a plain image or no container
	}{
		{"github default runner", githubLike{}, project.Runner{}, true, ""},
		{"github ubuntu-24.04-arm", githubLike{}, project.Runner{RunsOn: []string{"ubuntu-24.04-arm"}}, true, ""},
		{"github default runner with a job container", githubLike{}, project.Runner{Container: "golang:1.27-trixie"}, false, unconfined},
		{"github self-hosted", githubLike{}, project.Runner{RunsOn: []string{"self-hosted", "linux"}}, false, ""},
		{"github self-hosted with a job container", githubLike{}, project.Runner{RunsOn: []string{"self-hosted"}, Container: "golang:1.27-trixie"}, false, ""},
		{"gitea ubuntu-latest", gitea, project.Runner{}, false, ""},
		{"gitea with its own options", gitea, project.Runner{Container: "golang:1.27-trixie", Options: "--privileged"}, false, "--privileged"},
		{"github with its own options", githubLike{}, project.Runner{Container: "golang:1.27-trixie", Options: "--privileged"}, false, "--privileged"},
		{"gitea ubuntu-latest with a job container", gitea, project.Runner{Container: "golang:1.27-trixie"}, false, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			files := renderVersion(t, tc.p, project.Runners{Agent: tc.runner}, "v0.17.0")
			raw := files[tc.p.CIDir()+"/workflows/agents.yaml"]
			agents := parseJob(t, raw)
			var install *step
			for i, s := range agents.Steps {
				if s.Name == "Install the sandbox" {
					install = &agents.Steps[i]
				}
			}
			if (install != nil) != tc.install {
				t.Fatalf("an Install the sandbox step: %t, want %t\n%s", install != nil, tc.install, raw)
			}
			if install != nil {
				if !strings.Contains(install.Run, "apt-get install -y -q bubblewrap") {
					t.Errorf("the step does not install bubblewrap:\n%s", install.Run)
				}
				if names := agents.stepNames(); names[1] != "Install the sandbox" {
					t.Errorf("the sandbox is installed after %v", names)
				}
			}
			// TD-5 as decided after S-2: no kernel setting changes, in any rendering.
			if strings.Contains(raw, "sysctl") {
				t.Errorf("agents.yaml changes a kernel setting:\n%s", raw)
			}
			switch c := agents.Container.(type) {
			case map[string]any:
				if tc.options == "" || c["image"] != tc.runner.Container || c["options"] != tc.options {
					t.Errorf("container = %v, want the image %q with the options %q", c, tc.runner.Container, tc.options)
				}
			case string:
				if tc.options != "" || c != tc.runner.Container {
					t.Errorf("container = %q, want %q with the options %q", c, tc.runner.Container, tc.options)
				}
			case nil:
				if tc.runner.Container != "" {
					t.Errorf("no container, want %q", tc.runner.Container)
				}
			default:
				t.Errorf("container = %#v", c)
			}
			if tc.options == "" && strings.Contains(raw, "--security-opt") {
				t.Errorf("container options where none are due:\n%s", raw)
			}
		})
	}
}

func TestTheInstallStepOwnsTheDownloadToken(t *testing.T) {
	files := renderWith(t, forge.NewMemory(workflow.ExclusiveScopes), project.Runners{})
	for name, claude := range map[string]bool{".gitea/workflows/agents.yaml": true, ".gitea/workflows/harness.yaml": false} {
		install := parseJob(t, files[name]).Steps[0]
		if install.Env["HARNESS_DOWNLOAD_TOKEN"] != "${{ secrets.HARNESS_DOWNLOAD_TOKEN }}" || len(install.Env) != 1 {
			t.Errorf("%s: the install step env = %v, want the download token only", name, install.Env)
		}
		// Every other mention of the token is the install step's own.
		if n := strings.Count(files[name], "secrets.HARNESS_DOWNLOAD_TOKEN"); n != 1 {
			t.Errorf("%s reads the token secret %d times, want once", name, n)
		}
		for _, want := range []string{
			`base="${HARNESS_DOWNLOAD_URL:-` + DefaultDownloadURL + `}"`,
			`-K - -o "$installer" "${base%/}/$HARNESS_VERSION/install.sh"`,
			`[ -n "${HARNESS_DOWNLOAD_TOKEN:-}" ]`,
		} {
			if !strings.Contains(install.Run, want) {
				t.Errorf("%s: the install step lacks %q:\n%s", name, want, install.Run)
			}
		}
		if strings.Contains(install.Run, "token $HARNESS") || strings.Contains(install.Run, "-H ") || strings.Contains(install.Run, "--header") {
			t.Errorf("%s: the token is on a command line:\n%s", name, install.Run)
		}
		// Only the agent job ever needs Claude, and the engine installs it there once an agent is due.
		if strings.Contains(install.Run, "--claude") {
			t.Errorf("%s: the install step installs Claude on every event:\n%s", name, install.Run)
		}
		if got := parseJob(t, files[name]).Env["HARNESS_INSTALL_CLAUDE"] == "true"; got != claude {
			t.Errorf("%s: HARNESS_INSTALL_CLAUDE is set: %t, want %t", name, got, claude)
		}
	}
}

// The workflows and release/install.sh must send a repository to the same place.
func TestTheDownloadURLIsTheOneOfInstallSh(t *testing.T) {
	script, err := os.ReadFile("../../release/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^base=\$\{HARNESS_DOWNLOAD_URL:-([^}]+)\}$`).FindSubmatch(script)
	if m == nil {
		t.Fatal("install.sh has no default for HARNESS_DOWNLOAD_URL")
	}
	if string(m[1]) != DefaultDownloadURL {
		t.Errorf("install.sh downloads from %s, the workflows from %s", m[1], DefaultDownloadURL)
	}
}

// AC2: the templates know no image, no registry credential and no runner label of ours.
func TestTemplatesHoldNoImageRegistryOrFixedRunner(t *testing.T) {
	entries, err := fs.ReadDir(templates, "templates")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		raw, err := fs.ReadFile(templates, "templates/"+e.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"harness-runner", "HARNESS_REGISTRY_TOKEN", "RunsOnAgent", "RunsOnSync", "RegistryUser", "ubuntu-latest", "harness-agent", "harness-sync"} {
			if strings.Contains(string(raw), bad) {
				t.Errorf("templates/%s contains %q", e.Name(), bad)
			}
		}
	}
}

func TestOnboardingPinsTheReleaseChecksum(t *testing.T) {
	ctx := context.Background()
	t.Run("a dry run reads it and reports", func(t *testing.T) {
		o := opts()
		o.DryRun = true
		rep, err := Run(ctx, newFake(true), catalog(t), o, "x")
		if err != nil {
			t.Fatal(err)
		}
		if got := statusOf(rep, "release checksum"); got != "dry-run" {
			t.Errorf("status = %s, want dry-run: %+v", got, rep.Steps)
		}
		if d := stepDetail(rep, "release checksum"); !strings.Contains(d, testSums) || !strings.Contains(d, "harness_v0.14.1_checksums.txt") {
			t.Errorf("detail = %q", d)
		}
		if asked := o.Sums.(*fakeSums).asked; !slices.Equal(asked, []string{"v0.14.1"}) {
			t.Errorf("asked for %v", asked)
		}
	})
	t.Run("the pull request holds it", func(t *testing.T) {
		f := newFake(true)
		if _, err := Run(ctx, f, catalog(t), opts(), "x"); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{".gitea/workflows/agents.yaml", ".gitea/workflows/harness.yaml"} {
			if !strings.Contains(f.commits[0][p], "HARNESS_SHA256SUMS: "+testSums+" ") {
				t.Errorf("%s does not pin the checksum", p)
			}
		}
	})
	t.Run("a release that cannot be fetched fails onboarding, naming the URL, and changes nothing", func(t *testing.T) {
		f := newFake(true)
		o := opts()
		o.Version = "v0.15.0"
		rep, err := Run(ctx, f, catalog(t), o, "x")
		if err == nil || !strings.Contains(err.Error(), "dl.test/v0.15.0/harness_v0.15.0_checksums.txt") || !strings.Contains(err.Error(), "404") {
			t.Fatalf("err = %v, want the URL and the 404", err)
		}
		if len(f.perms) != 0 || len(f.vars) != 0 || len(f.commits) != 0 || len(rep.Steps) > 2 {
			t.Errorf("a failed pin changed the repository: %+v %+v", f, rep.Steps)
		}
	})
	t.Run("an error of the host is wrapped", func(t *testing.T) {
		o := opts()
		boom := errors.New("connection refused")
		o.Sums = &fakeSums{err: boom}
		if _, err := Run(ctx, newFake(true), catalog(t), o, "x"); !errors.Is(err, boom) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("what is not a digest is refused", func(t *testing.T) {
		o := opts()
		o.Sums = &fakeSums{sums: map[string]string{"v0.14.1": "<html>sign in</html>"}}
		if _, err := Run(ctx, newFake(true), catalog(t), o, "x"); err == nil || !strings.Contains(err.Error(), "not a SHA-256") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("no finder is a programming error, not a silent unpinned workflow", func(t *testing.T) {
		o := opts()
		o.Sums = nil
		if _, err := Run(ctx, newFake(true), catalog(t), o, "x"); err == nil || !strings.Contains(err.Error(), "Options.Sums") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("a digest already known is not fetched again", func(t *testing.T) {
		o := rendering()
		o.Sums = &fakeSums{err: errors.New("must not be asked")}
		if _, err := Run(ctx, newFake(true), catalog(t), o, "x"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestOnboardingReportsTheDownloadTokenAsOptional(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name          string
		repo, org     []string
		wantInDetail  string
		wantPending   bool
		secretsNeeded []string
	}{
		{"absent", []string{"AI_BOT_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"}, nil, "not set (optional)", false, nil},
		{"at the repository", []string{"AI_BOT_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN", "HARNESS_DOWNLOAD_TOKEN"}, nil, "set at repository level", false, nil},
		{"at the organisation", []string{"AI_BOT_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"}, []string{"HARNESS_DOWNLOAD_TOKEN"}, "set at organisation level", false, nil},
		{"absent, and a required one missing", []string{"CLAUDE_CODE_OAUTH_TOKEN"}, nil, "not set (optional)", true, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(true)
			f.repoSecrets, f.orgSecrets = tc.repo, tc.org
			rep, err := Run(ctx, f, catalog(t), opts(), "x")
			if err != nil {
				t.Fatal(err)
			}
			var got Step
			for _, s := range rep.Steps {
				if s.Name == "secret HARNESS_DOWNLOAD_TOKEN" {
					got = s
				}
				if strings.Contains(s.Name, "REGISTRY") {
					t.Errorf("the registry secret is still checked: %+v", s)
				}
			}
			if got.Status != "ok" || !strings.Contains(got.Detail, tc.wantInDetail) {
				t.Errorf("download token step = %+v, want ok with %q", got, tc.wantInDetail)
			}
			if rep.Pending() != tc.wantPending {
				t.Errorf("pending = %t, want %t: %+v", rep.Pending(), tc.wantPending, rep.Steps)
			}
		})
	}
}

func TestDryRunWarnsThatAGoRepositoryNeedsGoOnTheRunner(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name      string
		goMod     bool
		container string
		dryRun    bool
		want      bool
	}{
		{"go.mod and no container", true, "", true, true},
		{"go.mod and a container", true, "golang:1.27", true, false},
		{"no go.mod", false, "", true, false},
		{"go.mod, applied", true, "", false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(true)
			if !tc.goMod {
				delete(f.files, "go.mod")
			}
			o := opts()
			o.DryRun = tc.dryRun
			o.Runners.Agent.Container = tc.container
			rep, err := Run(ctx, f, catalog(t), o, "x")
			if err != nil {
				t.Fatal(err)
			}
			got := statusOf(rep, "agent toolchain") != "missing"
			if got != tc.want {
				t.Fatalf("warned = %t, want %t: %+v", got, tc.want, rep.Steps)
			}
			if tc.want {
				for _, w := range []string{"runner must have Go", "--agent-container"} {
					if d := stepDetail(rep, "agent toolchain"); !strings.Contains(d, w) {
						t.Errorf("the note lacks %q: %s", w, d)
					}
				}
			}
		})
	}
}

func stepDetail(rep Report, name string) string {
	for _, s := range rep.Steps {
		if s.Name == name {
			return s.Detail
		}
	}
	return ""
}

func TestGoChecksAreTheDefaultOfAGoRepositoryOnly(t *testing.T) {
	ctx := context.Background()
	for _, goMod := range []bool{true, false} {
		f := newFake(true)
		if !goMod {
			delete(f.files, "go.mod")
		}
		o := opts()
		o.Checks = nil
		if _, err := Run(ctx, f, catalog(t), o, "x"); err != nil {
			t.Fatal(err)
		}
		proj, err := project.Decode([]byte(f.commits[0][".ai-harness/project.yaml"]))
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Equal(proj.Checks, GoChecks); got != goMod {
			t.Errorf("go.mod %t: checks = %v", goMod, proj.Checks)
		}
	}
}

func TestProjectYAMLOfAnOnboardingNamesTheRunnersNotAnImage(t *testing.T) {
	files := renderWith(t, forge.NewMemory(workflow.ExclusiveScopes), project.Runners{})
	raw := files[".ai-harness/project.yaml"]
	for _, want := range []string{"runners:\n  agent:", "runs_on: ubuntu-latest", "claude:\n  auth: oauth_token"} {
		if !strings.Contains(raw, want) {
			t.Errorf("project.yaml lacks %q:\n%s", want, raw)
		}
	}
	for _, bad := range []string{"runner image", "harness-runner"} {
		if strings.Contains(raw, bad) {
			t.Errorf("project.yaml mentions %q:\n%s", bad, raw)
		}
	}
}

func TestRenderRefusesWhatCannotBeInstalled(t *testing.T) {
	cat := catalog(t)
	o := rendering()
	proj, _ := projectConfig(cat, o)
	for name, mutate := range map[string]func(*Options){
		"a version that is not a release": func(o *Options) { o.Version = "main" },
		"no pinned checksum":              func(o *Options) { o.SumsSHA256 = "" },
		"a malformed checksum":            func(o *Options) { o.SumsSHA256 = "abc" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := o
			mutate(&bad)
			if _, err := Render(forge.NewMemory(workflow.ExclusiveScopes), cat, proj, bad, "main"); err == nil {
				t.Fatal("Render accepted it")
			}
		})
	}
}

func TestContainerOptionsRoundTripThroughProjectYAML(t *testing.T) {
	runners := project.Runners{Agent: project.Runner{Container: "golang:1.27-trixie", Options: "--privileged --shm-size=1g"}}
	files := renderVersion(t, forge.NewMemory(workflow.ExclusiveScopes), runners, "v0.17.0")
	got, err := project.Decode([]byte(files[".ai-harness/project.yaml"]))
	if err != nil || got.Runners.Agent.Options != runners.Agent.Options {
		t.Errorf("options = %q, %v", got.Runners.Agent.Options, err)
	}
	o := rendering()
	o.Version, o.Runners = LastWithoutOptions, runners
	proj, err := projectConfig(catalog(t), o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Render(forge.NewMemory(workflow.ExclusiveScopes), catalog(t), proj, o, "main"); err == nil || !strings.Contains(err.Error(), "needs a release after") {
		t.Errorf("an engine that refuses the key: err = %v", err)
	}
}
