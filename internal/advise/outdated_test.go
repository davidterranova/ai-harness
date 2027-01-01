package advise

import (
	"strings"
	"testing"
	"testing/fstest"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
)

// settingAfter changes project.yaml after the files were rendered, as a release that refuses a key cannot
// render it.
func settingAfter(old, replacement string) func(*testing.T, fstest.MapFS) {
	return func(t *testing.T, fsys fstest.MapFS) { edit(t, fsys, ProjectFile, old, replacement) }
}

func TestGeneratedFilesOutdated(t *testing.T) {
	const (
		ci      = "ci_workflows: [ci]\n"
		trigger = "  workflow_run:\n    workflows: [other]\n"
	)
	// The workflow names of the trigger that the template writes.
	names := "workflows:\n      - \"ci\"\n"
	ciFile := func(t *testing.T, fsys fstest.MapFS) {
		replacing("harness.yaml", "  workflow_dispatch:\n", "  workflow_dispatch:\n"+trigger)(t, fsys)
		fsys[giteaDir+"ci.yaml"] = &fstest.MapFile{Data: []byte("name: ci\n" + onPull)}
	}
	tests := []generatedCase{
		{name: "nothing differs", project: ci, want: StatusNone},
		{name: "AC-15 no trigger", release: "v0.25.0", change: settingAfter(separate, separate+ci), want: StatusImprovements,
			mentions: []string{".gitea/workflows/harness.yaml has no workflow_run trigger, but ci_workflows asks for one on ci"}},
		{name: "AC-16 the names of the trigger", project: ci, change: replacing("harness.yaml", names, "workflows: [old, ci]\n"), want: StatusImprovements,
			mentions: []string{"the workflow_run trigger of .gitea/workflows/harness.yaml names old, ci, but ci_workflows asks for ci"}},
		{name: "the order of the names does not matter", project: "ci_workflows: [ci, lint]\n", change: replacing("harness.yaml", "workflows:\n      - \"ci\"\n      - \"lint\"\n", "workflows: [lint, ci]\n"), want: StatusNone},
		{name: "a trigger on nothing", project: ci, change: replacing("harness.yaml", names, ""), want: StatusImprovements, mentions: []string{"names no workflow"}},

		{name: "AC-16 the labels of board-sync", change: replacing("harness.yaml", "runs-on: light", "runs-on: big"), want: StatusImprovements,
			mentions: []string{"runs-on of the job board-sync in .gitea/workflows/harness.yaml is big, but runners.sync asks for light"}, omits: []string{"agents.yaml"}},
		{name: "AC-16 the labels of plan", change: replacing("agents.yaml", "runs-on: light", "runs-on: [light, big]"), want: StatusImprovements,
			mentions: []string{"runs-on of the job plan in .gitea/workflows/agents.yaml is light, big, but runners.sync asks for light"}},
		{name: "AC-16 the labels of propose", change: replacing("harness-upgrade.yaml", "runs-on: light", "runs-on: big"), want: StatusImprovements,
			mentions: []string{"the job propose in .gitea/workflows/harness-upgrade.yaml is big"}},
		{name: "AC-16 the labels of dispatch", change: replacing("agents.yaml", "runs-on: agent", "runs-on: big"), want: StatusImprovements,
			mentions: []string{"runs-on of the job dispatch in .gitea/workflows/agents.yaml is big, but runners.agent asks for agent"}},
		{name: "AC-16 the container of board-sync", change: replacing("harness.yaml", "runs-on: light\n", "runs-on: light\n    container: img:1\n"), want: StatusImprovements,
			mentions: []string{"the container image of the job board-sync in .gitea/workflows/harness.yaml is img:1, but runners.sync asks for no container"}},
		{name: "AC-16 the container of plan", change: replacing("agents.yaml", "runs-on: light\n", "runs-on: light\n    container: img:1\n"), want: StatusImprovements,
			mentions: []string{"the container image of the job plan"}},
		{name: "AC-16 the container of propose", change: replacing("harness-upgrade.yaml", "runs-on: light\n", "runs-on: light\n    container: img:1\n"), want: StatusImprovements,
			mentions: []string{"the container image of the job propose"}},
		{name: "AC-16 the container of dispatch", change: settingAfter("agent: {runs_on: agent}", "agent: {runs_on: agent, container: 'golang:1.27'}"), want: StatusImprovements,
			mentions: []string{"the container image of the job dispatch in .gitea/workflows/agents.yaml is not set, but runners.agent asks for golang:1.27"}},
		{name: "AC-16 the time limit", change: replacing("agents.yaml", "timeout-minutes: 55", "timeout-minutes: 90"), want: StatusImprovements,
			mentions: []string{"the time limit of the job dispatch in .gitea/workflows/agents.yaml is 90 minutes, but runners.agent.timeout asks for 55 minutes, the default"}},
		{name: "AC-16 the time limit, set", change: settingAfter("agent: {runs_on: agent}", "agent: {runs_on: agent, timeout: 90m}"), want: StatusImprovements,
			mentions: []string{"is 55 minutes, but runners.agent.timeout asks for 90 minutes"}, omits: []string{"default"}},
		{name: "no time limit", change: replacing("agents.yaml", "    timeout-minutes: 55\n", ""), want: StatusImprovements, mentions: []string{"is not set, but runners.agent.timeout"}},
		{name: "the time limit of a release that has no key for it", release: "v0.21.0", change: replacing("agents.yaml", "timeout-minutes: 55", "timeout-minutes: 90"), want: StatusNone},
		{name: "the limits of the light jobs are not compared", change: replacing("harness.yaml", "timeout-minutes: 10", "timeout-minutes: 20"), want: StatusNone},

		{name: "the same values as YAML aliases", change: func(t *testing.T, fsys fstest.MapFS) {
			settingAfter("agent: {runs_on: agent}", "agent: {runs_on: agent, container: 'golang:1.27'}")(t, fsys)
			replacing("agents.yaml", "jobs:\n", "x-label: &l agent\nx-image: &img golang:1.27\njobs:\n")(t, fsys)
			replacing("agents.yaml", "runs-on: agent\n", "runs-on: [*l]\n    container: {image: *img}\n")(t, fsys)
		}, want: StatusNone},
		{name: "a group of runners", change: replacing("agents.yaml", "runs-on: agent", "runs-on: {group: big}"), want: StatusImprovements, mentions: []string{"is {group: big}, but runners.agent asks for agent"}},
		{name: "a job that is missing", change: replacing("agents.yaml", "  plan:\n", "  renamed:\n"), want: StatusImprovements, mentions: []string{".gitea/workflows/agents.yaml has no job plan, which " + version.Version + " writes"}},
		{name: "a control character is quoted", change: replacing("harness.yaml", "runs-on: light", `runs-on: "a\e[31m"`), want: StatusImprovements, mentions: []string{`"a\x1b[31m"`}, omits: []string{"\x1b"}},

		{name: "EC-15 a missing file is not compared", change: removing("agents.yaml"), want: StatusNone},
		{name: "a file that the release does not write", release: "v0.15.2", change: func(_ *testing.T, fsys fstest.MapFS) {
			fsys[giteaDir+"harness-upgrade.yaml"] = &fstest.MapFile{Data: []byte("on: push\njobs: {}\n")}
		}, want: StatusNone},
		{name: "EC-6 a declared file", unreadable: []string{".gitea/workflows/agents.yaml"}, want: StatusIncomplete, mentions: []string{".gitea/workflows/agents.yaml was declared"}},
		{name: "EC-6 a declared file, named once", unreadable: []string{".gitea/workflows/harness.yaml"}, want: StatusIncomplete, mentions: []string{".gitea/workflows/harness.yaml was declared"}, omits: []string{";"}},
		{name: "EC-8 a file that is not valid YAML", change: replacing("harness.yaml", "on:\n", "on: [\n"), want: StatusIncomplete, mentions: []string{".gitea/workflows/harness.yaml could not be read"}},
		{name: "EC-8 with a certain finding", change: replacing("harness.yaml", "runs-on: light", "runs-on: big"), unreadable: []string{".gitea/workflows/agents.yaml"}, want: StatusImprovements,
			mentions: []string{"is big", "Not compared: .gitea/workflows/agents.yaml was declared"}},

		{name: "EC-11 ci_workflows is refused", release: "v0.24.0", change: settingAfter(separate, separate+ci), want: StatusImprovements,
			mentions: []string{"sets ci_workflows, which the installed release v0.24.0 refuses"}, omits: []string{"trigger"}},
		{name: "EC-11 both keys are refused", release: "v0.21.0", change: func(t *testing.T, fsys fstest.MapFS) {
			settingAfter(separate, "runners: {agent: {runs_on: agent, timeout: 90m}, sync: {runs_on: light}}\n"+ci)(t, fsys)
		}, want: StatusImprovements, mentions: []string{"sets ci_workflows and runners.agent.timeout, which the installed release v0.21.0 refuses"}, omits: []string{"time limit"}},

		{name: "AC-18 a trigger left to ci-workflows-unset", change: ciFile, want: StatusNone},
		{name: "AC-18 a trigger without a CI workflow", change: replacing("harness.yaml", "  workflow_dispatch:\n", "  workflow_dispatch:\n"+trigger), want: StatusImprovements,
			mentions: []string{"the workflow_run trigger of .gitea/workflows/harness.yaml names other, but ci_workflows is not set"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.run(t, GeneratedFilesOutdated) })
	}

	t.Run("AC-18 only ci-workflows-unset, with the trigger", func(t *testing.T) {
		fsys := rendered(t, memory(), version.Version, separate)
		ciFile(t, fsys)
		r, err := Run(fsys, onGitea)
		if err != nil || len(r.Improvements) != 1 || len(r.Unchecked) != 0 || r.Improvements[0].ID != CIWorkflowsUnset {
			t.Fatalf("result = %+v, %v; want %s alone", r, err, CIWorkflowsUnset)
		}
		if found := r.Improvements[0].Found; !strings.Contains(found, "harness.yaml already has a workflow_run trigger, on other") {
			t.Errorf("found = %q, want it to mention the trigger", found)
		}
	})
}

// TestGeneratedFilesOutdatedAction: a wanted value of the file goes into project.yaml before the upgrade,
// and into both files in its pull request when a release must come first (A-21, EC-11, TD-6).
func TestGeneratedFilesOutdatedAction(t *testing.T) {
	const (
		first   = "First upgrade the harness to "
		keep    = "When the value in the file is the wanted one, first set it in .ai-harness/project.yaml ("
		keepNow = "set it in .ai-harness/project.yaml (runners.agent.runs_on; leave a key out for a value that is not set) and in the generated file, in the upgrade pull request, before merging it"
		timeout = "runners: {agent: {runs_on: agent, timeout: 90m}, sync: {runs_on: light}}\n"
	)
	tests := []struct {
		name, release string
		lines         string // of project.yaml, set once the files are rendered without them
		change        func(*testing.T, fstest.MapFS)
		minRelease    string
		start         string
		mentions      []string
		omits         []string
	}{
		{"AC-15 the trigger", "v0.25.0", separate + "ci_workflows: [ci]\n", nil, "", "Run `harness upgrade`", nil, []string{"wanted"}},
		{"AC-43 a label", "v0.26.0", separate, replacing("agents.yaml", "runs-on: agent", "runs-on: my-runner"), "", keep + "runners.agent.runs_on;", []string{"Then run `harness upgrade`, which overwrites"}, []string{"cannot hold"}},
		{"AC-22 ci_workflows", "v0.24.0", separate + "ci_workflows: [ci]\n", nil, "v0.25.0", first + "v0.25.0", nil, []string{"wanted"}},
		{"AC-22 a time limit", "v0.21.0", timeout, nil, "v0.22.0", first + "v0.22.0", nil, nil},
		{"EC-11 both", "v0.21.0", timeout + "ci_workflows: [ci]\n", nil, "v0.25.0", first + "v0.25.0", nil, nil},
		{"AC-46 a label, with a refused key", "v0.21.0", timeout, replacing("agents.yaml", "runs-on: agent", "runs-on: big"), "v0.22.0", first + "v0.22.0", []string{keepNow}, []string{"first set it"}},
		{"A-21 a trigger to keep, which needs the key", "v0.24.0", separate, replacing("harness.yaml", "  workflow_dispatch:\n", "  workflow_dispatch:\n  workflow_run: {workflows: [ci]}\n"), "v0.25.0", first + "v0.25.0", []string{"(ci_workflows;", "in the upgrade pull request"}, nil},
		{"a trigger that project.yaml cannot hold", "v0.24.0", separate, replacing("harness.yaml", "  workflow_dispatch:\n", "  workflow_dispatch:\n  workflow_run: {workflows: [Agents]}\n"), "", ".ai-harness/project.yaml cannot hold the value that the file has for ci_workflows", []string{"Run `harness upgrade`"}, []string{"wanted one"}},
		{"a group", "v0.26.0", separate, replacing("agents.yaml", "runs-on: agent", "runs-on: {group: g}"), "", ".ai-harness/project.yaml cannot hold the value that the file has for runners.agent.runs_on", []string{"Run `harness upgrade`"}, []string{"wanted one"}},
		{"an expression", "v0.26.0", separate, replacing("agents.yaml", "runs-on: agent", "runs-on: ${{ vars.R }}"), "", ".ai-harness/project.yaml cannot hold", nil, []string{"wanted one"}},
		{"a time limit that is too short", "v0.26.0", separate, replacing("agents.yaml", "timeout-minutes: 55", "timeout-minutes: 5"), "", ".ai-harness/project.yaml cannot hold the value that the file has for runners.agent.timeout", nil, nil},
		{"one of each", "v0.26.0", separate, func(t *testing.T, fsys fstest.MapFS) {
			replacing("agents.yaml", "runs-on: agent", "runs-on: {group: g}")(t, fsys)
			replacing("agents.yaml", "timeout-minutes: 55", "timeout-minutes: 90")(t, fsys)
		}, "", ".ai-harness/project.yaml cannot hold", []string{keep + "runners.agent.timeout;", "Then run"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := rendered(t, memory(), tt.release, separate)
			edit(t, fsys, ProjectFile, separate, tt.lines)
			if tt.change != nil {
				tt.change(t, fsys)
			}
			i := improvementOf(t, fsys, onGitea, GeneratedFilesOutdated)
			if i.MinRelease != tt.minRelease || !strings.HasPrefix(i.Action, tt.start) {
				t.Errorf("min_release = %q, action = %q; want %q, starting with %q", i.MinRelease, i.Action, tt.minRelease, tt.start)
			}
			for _, m := range tt.mentions {
				if !strings.Contains(i.Action, m) {
					t.Errorf("action %q does not mention %q", i.Action, m)
				}
			}
			for _, o := range tt.omits {
				if strings.Contains(i.Action, o) {
					t.Errorf("action %q mentions %q", i.Action, o)
				}
			}
		})
	}
}

// TestDefaultRunnersAgainstAHandEdit: without runners, the file is compared with the default (AC-43).
func TestDefaultRunnersAgainstAHandEdit(t *testing.T) {
	fsys := rendered(t, memory(), version.Version, "")
	// The plan job comes first, so the label of the agents job is the second one of the file.
	f := giteaDir + "agents.yaml"
	plan, agents, ok := strings.Cut(string(fsys[f].Data), "\n  dispatch:\n")
	if !ok {
		t.Fatal("no dispatch job")
	}
	fsys[f] = &fstest.MapFile{Data: []byte(plan + "\n  dispatch:\n" + strings.Replace(agents, "runs-on: ubuntu-latest", "runs-on: my-runner", 1))}
	i := improvementOf(t, fsys, onGitea, GeneratedFilesOutdated)
	if want := "runs-on of the job dispatch in .gitea/workflows/agents.yaml is my-runner, but runners.agent asks for ubuntu-latest, the default"; i.Found != want {
		t.Errorf("found = %q, want %q", i.Found, want)
	}
	if first, second, ok := strings.Cut(i.Action, "Then run `harness upgrade`"); !ok || !strings.Contains(first, "first set it in "+ProjectFile) || second == "" {
		t.Errorf("action = %q, want the value set before the upgrade", i.Action)
	}
}
