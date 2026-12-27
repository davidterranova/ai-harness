package upgrade

import (
	"context"
	"strings"
	"testing"
)

const runnersProject = customProject + `
runners:
  agent:   # the agents
    runs_on: agent
    container: "golang:1.27-trixie"   # the toolchain
    setup:
      - "apt-get install -y bubblewrap"
`

const plainContainer = "    container: \"golang:1.27-trixie\"\n"

// handPrivileged is a repository at tag whose owner added --privileged to agents.yaml by hand.
func handPrivileged(t *testing.T, tag, projectYAML string) *fakeAdmin {
	t.Helper()
	f := onboarded(t, tag)
	f.files[ProjectFile] = projectYAML
	f.files[".gitea/workflows/agents.yaml"] = "jobs:\n  dispatch:\n    runs-on: agent\n    container:\n      image: \"golang:1.27-trixie\"\n      options: --privileged\n    env:\n      HARNESS_VERSION: " + tag + "\n"
	return f
}

// The option added by hand becomes the setting, in the same pull request, and the next upgrade writes it
// from there.
func TestUpgradeKeepsAPrivilegedContainer(t *testing.T) {
	f := handPrivileged(t, "v0.16.0", runnersProject)
	rep, err := Run(context.Background(), f, catalog(t), opts("v0.16.1"))
	if err != nil {
		t.Fatal(err)
	}
	files := f.commits[BranchPrefix+"v0.16.1"]
	want := strings.Replace(runnersProject, "# the toolchain\n", "# the toolchain\n    privileged: true   # the sandbox does not start in the container without it\n", 1)
	if files[ProjectFile] != want {
		t.Errorf("project.yaml =\n%s\nwant\n%s", files[ProjectFile], want)
	}
	const options = "      options: \"--privileged\"\n"
	if a := files[".gitea/workflows/agents.yaml"]; !strings.Contains(a, options) || strings.Contains(a, plainContainer) {
		t.Errorf("agents.yaml lost the option:\n%s", a)
	}
	if !stepHas(rep, "privileged container", "runners.agent.privileged") {
		t.Errorf("steps = %+v", rep.Steps)
	}
	if pr := f.Pulls[0]; !strings.Contains(pr.Body, "## Privileged container kept") {
		t.Errorf("the pull request does not say it:\n%s", pr.Body)
	}

	for p, c := range files { // merged
		f.files[p] = c
	}
	if _, err := Run(context.Background(), f, catalog(t), opts("v0.16.2")); err != nil {
		t.Fatal(err)
	}
	next := f.commits[BranchPrefix+"v0.16.2"]
	if _, changed := next[ProjectFile]; changed {
		t.Error("the next upgrade changes project.yaml again")
	}
	if !strings.Contains(next[".gitea/workflows/agents.yaml"], options) {
		t.Error("the next upgrade lost the option")
	}
}

func TestUpgradeAddsNoPrivilegedContainer(t *testing.T) {
	for _, tc := range []struct{ name, project, options, target string }{
		{"the owner turned it off", strings.Replace(runnersProject, "    setup:", "    privileged: false\n    setup:", 1), "--privileged", "v0.16.1"},
		{"other options", runnersProject, "--memory 4g", "v0.16.1"},
		{"a target that refuses the key", runnersProject, "--privileged", "v0.16.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := handPrivileged(t, "v0.15.2", tc.project)
			f.files[".gitea/workflows/agents.yaml"] = strings.Replace(f.files[".gitea/workflows/agents.yaml"], "--privileged", tc.options, 1)
			if _, err := Run(context.Background(), f, catalog(t), opts(tc.target)); err != nil {
				t.Fatal(err)
			}
			files := f.commits[BranchPrefix+tc.target]
			if strings.Contains(files[ProjectFile], "privileged: true") || !strings.Contains(files[".gitea/workflows/agents.yaml"], plainContainer) {
				t.Errorf("project.yaml:\n%s\nagents.yaml:\n%s", files[ProjectFile], files[".gitea/workflows/agents.yaml"])
			}
		})
	}
}

// A file the upgrade cannot edit stops it, rather than dropping the option.
func TestUpgradeStopsWhenItCannotKeepPrivileged(t *testing.T) {
	flow := customProject + "\nrunners: { agent: { runs_on: agent, container: \"golang:1.27-trixie\" } }\n"
	f := handPrivileged(t, "v0.16.0", flow)
	_, err := Run(context.Background(), f, catalog(t), opts("v0.16.1"))
	if err == nil || !strings.Contains(err.Error(), "set runners.agent.privileged: true by hand") {
		t.Fatalf("err = %v", err)
	}
	if len(f.commits) != 0 || len(f.Pulls) != 0 {
		t.Error("something was written")
	}
}
