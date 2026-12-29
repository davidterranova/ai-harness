package upgrade

import (
	"context"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

const (
	agentsFile   = ".gitea/workflows/agents.yaml"
	plainRunners = "\nrunners:\n  agent:   # the job that runs agents\n    runs_on: agent\n    container: \"golang:1.27-trixie\"   # the toolchain\n    setup:\n      - \"true\"\n"
)

// withHandOptions is a repository whose agents.yaml got options by hand, as `harness upgrade` used to
// ask for.
func withHandOptions(t *testing.T, tag, projectFile string) *fakeAdmin {
	t.Helper()
	f := onboarded(t, tag)
	f.files[ProjectFile] = projectFile
	proj, err := project.Decode([]byte(projectFile))
	if err != nil {
		t.Fatal(err)
	}
	if proj, err = proj.Resolve(catalog(t)); err != nil {
		t.Fatal(err)
	}
	files, err := onboard.Render(f, catalog(t), proj, onboard.Options{Bot: "ai-bot", Version: tag, SumsSHA256: testSums}, "main")
	if err != nil {
		t.Fatal(err)
	}
	const image = "    container: \"golang:1.27-trixie\"\n"
	if !strings.Contains(files[agentsFile], image) {
		t.Fatalf("no plain container:\n%s", files[agentsFile])
	}
	f.files[agentsFile] = strings.Replace(files[agentsFile], image, "    container:\n      image: \"golang:1.27-trixie\"\n      # Added by hand\n      options: --privileged\n", 1)
	return f
}

// The scheduled job's upgrade keeps the options of a repository that added them by hand, and so does the
// one after it.
func TestUpgradeKeepsTheContainerOptions(t *testing.T) {
	ctx := context.Background()
	f := withHandOptions(t, "v0.16.0", customProject+plainRunners)
	rep, err := Run(ctx, f, catalog(t), proposal("v0.17.0"))
	if err != nil {
		t.Fatal(err)
	}
	files := f.commits["harness/upgrade-v0.17.0"]
	container := "    container: \"golang:1.27-trixie\"   # the toolchain\n"
	want := strings.Replace(customProject+plainRunners, container, container+"    options: \"--privileged\"   # the docker options of the container\n", 1)
	if files[ProjectFile] != want {
		t.Errorf("project.yaml:\n%s\nwant only the options added:\n%s", files[ProjectFile], want)
	}
	if !strings.Contains(files[agentsFile], "      options: \"--privileged\"\n") {
		t.Errorf("agents.yaml lost the options:\n%s", files[agentsFile])
	}
	if !strings.Contains(f.Pulls[0].Body, "## Container options kept") || statusOf(rep, "container options") != "done" {
		t.Errorf("the pull request does not say so: %s", f.Pulls[0].Body)
	}

	for p, c := range files { // merged
		f.files[p] = c
	}
	if _, err := Run(ctx, f, catalog(t), proposal("v0.18.0")); err != nil {
		t.Fatal(err)
	}
	next := f.commits["harness/upgrade-v0.18.0"]
	if _, ok := next[ProjectFile]; ok || !strings.Contains(next[agentsFile], "options: \"--privileged\"") {
		t.Errorf("the next upgrade must keep them without touching project.yaml: %v", next)
	}
}

func TestUpgradeNeverDropsTheContainerOptions(t *testing.T) {
	for name, tc := range map[string]struct{ from, target, project, want string }{
		"a target that refuses the key": {"v0.15.2", "v0.16.0", customProject + plainRunners, "after v0.16.0"},
		"a file it cannot edit":         {"v0.16.0", "v0.17.0", customProject + "\nrunners: {agent: {container: \"golang:1.27-trixie\"}}\n", "write runners.agent as a block"},
	} {
		t.Run(name, func(t *testing.T) {
			f := withHandOptions(t, tc.from, tc.project)
			if _, err := Run(context.Background(), f, catalog(t), opts(tc.target)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if len(f.commits) != 0 {
				t.Error("nothing may be committed")
			}
		})
	}
}

// What the templates give a GitHub-hosted runner is not a hand edit.
func TestRenderedOptionsAreNotCarried(t *testing.T) {
	proj := project.Config{Runners: project.Runners{Agent: project.Runner{Container: "golang:1.27"}}}
	rendered, err := onboard.ContainerOptions("github", proj.AgentRunner())
	if err != nil || rendered == "" {
		t.Fatalf("%q, %v", rendered, err)
	}
	if got, err := handOptions("github", Detection{AgentOptions: rendered}, proj); err != nil || got != "" {
		t.Errorf("carried %q, %v", got, err)
	}
	if got, _ := handOptions("github", Detection{AgentOptions: rendered + " --cpus 2"}, proj); got != rendered+" --cpus 2" {
		t.Errorf("carried %q, want the whole hand edit", got)
	}
}
