package onboard

import (
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const (
	// timeoutVersion is a release whose engine knows runners.agent.timeout.
	timeoutVersion = "v0.22.0"

	defaultLimitLine   = "    timeout-minutes: 55\n"
	defaultCommandLine = `          harness dispatch --issue "${{ github.event.issue.number || github.event.pull_request.number }}"` + "\n"
)

// AC-1, AC-2 and AC-3 of #719: the limit is in timeout-minutes and --job-timeout of the dispatch job, and
// is all that the key changes in the file.
func TestRenderWritesTheAgentsJobTimeout(t *testing.T) {
	for _, p := range []forge.Platform{forge.NewMemory(workflow.ExclusiveScopes), githubLike{}} {
		render := func(t *testing.T, timeout time.Duration) string {
			t.Helper()
			runners := project.Runners{Agent: project.Runner{Timeout: timeout}}
			return renderVersion(t, p, runners, timeoutVersion)[p.CIDir()+"/workflows/agents.yaml"]
		}
		t.Run(p.Kind()+" not set", func(t *testing.T) {
			src := render(t, 0)
			for _, line := range []string{defaultLimitLine, defaultCommandLine} {
				if strings.Count(src, line) != 1 {
					t.Errorf("want the line %q once:\n%s", line, src)
				}
			}
		})
		for _, tc := range []struct {
			timeout time.Duration
			minutes string
		}{{90 * time.Minute, "90"}, {2 * time.Hour, "120"}, {55 * time.Minute, "55"}} {
			t.Run(p.Kind()+" "+tc.timeout.String(), func(t *testing.T) {
				src := render(t, tc.timeout)
				limitLine := "    timeout-minutes: " + tc.minutes + "\n"
				commandLine := strings.TrimSuffix(defaultCommandLine, "\n") + " --job-timeout " + tc.minutes + "m\n"
				for _, line := range []string{limitLine, commandLine} {
					if strings.Count(src, line) != 1 {
						t.Errorf("want the line %q once:\n%s", line, src)
					}
				}
				if jobs := parseJobs(t, src); jobs["plan"].Timeout != 10 {
					t.Errorf("plan has %d minutes, want 10", jobs["plan"].Timeout)
				}
				back := strings.Replace(src, limitLine, defaultLimitLine, 1)
				back = strings.Replace(back, commandLine, defaultCommandLine, 1)
				if back != render(t, 0) {
					t.Errorf("the key changes more than its two values:\n%s", src)
				}
			})
		}
	}
}

// AC-3 of #719: an empty key renders what no key renders.
func TestAnEmptyTimeoutRendersAsNone(t *testing.T) {
	render := func(runners string) string {
		t.Helper()
		proj, err := project.Decode([]byte("workflows: {default: feature, enabled: {feature: latest}}\n" + runners))
		if err != nil {
			t.Fatal(err)
		}
		if proj, err = proj.Resolve(catalog(t)); err != nil {
			t.Fatal(err)
		}
		o := rendering()
		o.Version = timeoutVersion
		files, err := Render(forge.NewMemory(workflow.ExclusiveScopes), catalog(t), proj, o, "main")
		if err != nil {
			t.Fatal(err)
		}
		return files[".gitea/workflows/agents.yaml"]
	}
	if render("runners: {agent: {timeout: \"\"}}\n") != render("") {
		t.Error("an empty key changes agents.yaml")
	}
}

// FR-8 of #719: a release whose engine refuses the key is not rendered with it.
func TestRenderRefusesTheTimeoutForAnOlderRelease(t *testing.T) {
	o := rendering()
	o.Version, o.Runners = LastWithoutTimeout, project.Runners{Agent: project.Runner{Timeout: 90 * time.Minute}}
	proj, err := projectConfig(catalog(t), o)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Render(forge.NewMemory(workflow.ExclusiveScopes), catalog(t), proj, o, "main")
	if err == nil || !strings.Contains(err.Error(), "runners.agent.timeout needs a release after "+LastWithoutTimeout) {
		t.Errorf("err = %v", err)
	}
}

// AC-14 of #719: a new project.yaml shows the key as a comment, with its default and the release it needs.
func TestTheGeneratedProjectShowsTheTimeout(t *testing.T) {
	for name, agent := range map[string]project.Runner{
		"no container": {},
		"a container":  {Container: "golang:1.27", Setup: []string{"make tools"}},
	} {
		t.Run(name, func(t *testing.T) {
			raw := renderVersion(t, forge.NewMemory(workflow.ExclusiveScopes), project.Runners{Agent: agent}, timeoutVersion)[projectFile]
			const comment = "    # timeout: 90m "
			_, line, found := strings.Cut(raw, comment)
			line, _, _ = strings.Cut(line, "\n")
			if !found || !strings.Contains(line, "55m by default") || !strings.Contains(line, "after "+LastWithoutTimeout) {
				t.Fatalf("no commented key with its default and release:\n%s", raw)
			}
			got, err := project.Decode([]byte(raw))
			if err != nil || got.Runners.Agent.Timeout != 0 || got.AgentJobTimeout() != project.DefaultAgentJobTimeout {
				t.Errorf("decoded limit = %s, %v", got.AgentJobTimeout(), err)
			}
			// Uncommented as it stands, the example is a valid key of the agent block.
			got, err = project.Decode([]byte(strings.Replace(raw, comment, "    timeout: 90m ", 1)))
			if err != nil || got.AgentJobTimeout() != 90*time.Minute {
				t.Errorf("uncommented limit = %s, %v", got.AgentJobTimeout(), err)
			}
		})
	}
}
