package advise

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflowfile"
)

const (
	giteaDir  = ".gitea/workflows/"
	githubDir = ".github/workflows/"
	onPull    = "on: pull_request\n"
)

// installing is a generated workflow that installs a release.
func installing(release string) string {
	return "name: harness\non: issues\njobs:\n  board-sync:\n    env: {HARNESS_VERSION: " + release + "}\n"
}

// ciSetup is a setup with separate runners, the given lines of project.yaml, and the files.
func ciSetup(project string, files map[string]string) fstest.MapFS {
	fsys := setupWith(workflows + "runners: {agent: {runs_on: agent}, sync: {runs_on: light}}\n" + project)
	for p, content := range files {
		fsys[p] = &fstest.MapFile{Data: []byte(content)}
	}
	return fsys
}

// ciCase is a setup and what one check says of it.
type ciCase struct {
	name, project string
	files         map[string]string
	in            Input
	want          Status
	mentions      []string // in found, or in the reason
	omits         []string
}

func (tt ciCase) run(t *testing.T, id ID) {
	t.Helper()
	r, err := Run(ciSetup(tt.project, tt.files), tt.in)
	if err != nil {
		t.Fatal(err)
	}
	got, said := judged(t, r, id)
	if got != tt.want {
		t.Fatalf("%s = %s, want %s: %+v", id, got, tt.want, r)
	}
	for _, m := range tt.mentions {
		if !strings.Contains(said, m) {
			t.Errorf("%q does not mention %q", said, m)
		}
	}
	for _, o := range tt.omits {
		if strings.Contains(said, o) {
			t.Errorf("%q mentions %q", said, o)
		}
	}
}

func TestCIWorkflowsUnset(t *testing.T) {
	gitea := Input{Platform: forge.KindGitea, DefaultBranch: "main"}
	github := Input{Platform: forge.KindGitHub, DefaultBranch: "main"}
	noBranch := Input{Platform: forge.KindGitea}
	const filtered = "name: rel\non:\n  push:\n    branches: ['release/[0-9]+.x']\n"
	unreadable := func(in Input, paths ...string) Input {
		in.Unreadable = paths
		return in
	}
	both := map[string]string{giteaDir + "a.yaml": "name: tea\n" + onPull, githubDir + "b.yaml": "name: hub\n" + onPull}
	tests := []ciCase{
		{"AC-11 two CI workflows", "", map[string]string{giteaDir + "a.yaml": "name: ci\n" + onPull, giteaDir + "b.yml": "name: lint\non: push\n"}, gitea, StatusImprovements, []string{"ci (.gitea/workflows/a.yaml)", "lint (.gitea/workflows/b.yml)"}, nil},
		{"AC-11 tags only", "", map[string]string{giteaDir + "a.yaml": "on:\n  push:\n    tags: ['v*']\n"}, gitea, StatusNone, nil, nil},
		{"an empty list is not set", "ci_workflows: []\n", map[string]string{giteaDir + "a.yaml": onPull}, gitea, StatusImprovements, nil, nil},
		{"set", "ci_workflows: [x]\n", map[string]string{giteaDir + "a.yaml": onPull}, gitea, StatusNone, nil, nil},
		{"EC-12 no workflow directory", "", nil, gitea, StatusNone, nil, nil},
		{"EC-12 the generated files only", "", map[string]string{giteaDir + "agents.yaml": onPull, giteaDir + "harness.yml": onPull, giteaDir + "harness-upgrade.yaml": onPull}, gitea, StatusNone, nil, nil},
		{"a generated name in a subdirectory is another file", "", map[string]string{giteaDir + "x/agents.yaml": onPull}, gitea, StatusImprovements, []string{"x/agents.yaml"}, nil},
		{"another base branch", "", map[string]string{giteaDir + "a.yaml": "on:\n  pull_request:\n    branches: [dev]\n"}, gitea, StatusNone, nil, nil},

		{"AC-36 the first directory on gitea", "", both, gitea, StatusImprovements, []string{"tea"}, []string{"hub"}},
		{"AC-36 the one directory on github", "", both, github, StatusImprovements, []string{"hub"}, []string{"tea"}},
		{"AC-36 the second directory on gitea", "", map[string]string{githubDir + "b.yaml": "name: hub\n" + onPull}, gitea, StatusImprovements, []string{"hub"}, nil},
		{"the first directory holds no workflow", "", map[string]string{giteaDir + "README.md": "", githubDir + "b.yaml": onPull}, gitea, StatusNone, nil, nil},
		{"AC-37 a subdirectory on gitea", "", map[string]string{giteaDir + "sub/ci.yaml": "name: deep\n" + onPull}, gitea, StatusImprovements, []string{"deep"}, nil},
		{"AC-37 a subdirectory on github", "", map[string]string{githubDir + "sub/ci.yaml": "name: deep\n" + onPull}, github, StatusNone, nil, nil},
		{"EC-20 no platform", "", both, Input{DefaultBranch: "main"}, StatusIncomplete, []string{"--platform"}, nil},

		{"AC-38 the directory declared", "", both, unreadable(gitea, ".gitea/workflows"), StatusIncomplete, []string{".gitea/workflows was declared"}, []string{"hub", ".github"}},
		{"EC-18 its parent declared", "", both, unreadable(gitea, ".gitea"), StatusIncomplete, []string{".gitea/workflows was declared"}, []string{".github"}},
		{"EC-18 a file of it declared, not on the disk", "", map[string]string{githubDir + "b.yaml": onPull}, unreadable(gitea, ".gitea/workflows/ci.yaml"), StatusIncomplete, []string{".gitea/workflows/ci.yaml was declared"}, []string{".github"}},
		{"AC-38 the other directory declared", "", both, unreadable(gitea, ".github/workflows"), StatusImprovements, []string{"tea"}, []string{"declared", "hub"}},
		{"a declared file with a certain finding", "", both, unreadable(gitea, ".gitea/workflows/z.yaml", ".gitea/workflows/z.yaml"), StatusImprovements, []string{"tea", "Not compared: .gitea/workflows/z.yaml was declared with --unreadable"}, []string{";"}},
		{"a declared subdirectory", "", map[string]string{giteaDir + "sub/ci.yaml": onPull}, unreadable(gitea, ".gitea/workflows/sub"), StatusIncomplete, []string{".gitea/workflows/sub was declared"}, []string{"ci.yaml"}},
		{"a declared subdirectory, not on the disk", "", nil, unreadable(gitea, ".gitea/workflows/sub"), StatusIncomplete, []string{".gitea/workflows/sub was declared"}, nil},
		{"EC-19 a declared subdirectory on github", "", nil, unreadable(github, ".github/workflows/sub", ".github/workflows/sub/ci.yaml"), StatusNone, nil, nil},
		{"EC-19 a declared file of another kind", "", map[string]string{giteaDir + "README.md": ""}, unreadable(gitea, ".gitea/workflows/README.md"), StatusNone, nil, nil},
		{"EC-19 a declared generated file", "", nil, unreadable(gitea, ".gitea/workflows/agents.yaml"), StatusNone, nil, nil},

		{"EC-8 broken YAML", "", map[string]string{giteaDir + "a.yaml": "on: [push"}, gitea, StatusIncomplete, []string{"the triggers of .gitea/workflows/a.yaml could not be read"}, nil},
		{"EC-8 with a certain finding", "", map[string]string{giteaDir + "a.yaml": "on: 3", giteaDir + "b.yaml": "name: ci\n" + onPull}, gitea, StatusImprovements, []string{"ci (", "Not compared: the triggers of .gitea/workflows/a.yaml"}, nil},
		{"TD-5 harness.yaml declared, whose trigger the upgrade overwrites", "", map[string]string{giteaDir + "a.yaml": "name: ci\n" + onPull}, unreadable(gitea, ".gitea/workflows/harness.yaml"), StatusImprovements, []string{"ci (", "Not compared: .gitea/workflows/harness.yaml was declared"}, []string{"already has"}},
		{"TD-5 harness.yaml with triggers that cannot be read", "", map[string]string{giteaDir + "a.yaml": "name: ci\n" + onPull, giteaDir + "harness.yaml": "on: 3\n"}, gitea, StatusImprovements, []string{"ci (", "Not compared: the triggers of .gitea/workflows/harness.yaml could not be read"}, []string{"already has"}},

		{"AC-40 a base branch that is not known", "", map[string]string{giteaDir + "a.yaml": "on:\n  pull_request:\n    branches: [main]\n"}, noBranch, StatusIncomplete, []string{"a.yaml", "pull_request.branches (main)", "--default-branch"}, nil},
		{"AC-40 without the filter", "", map[string]string{giteaDir + "a.yaml": onPull}, noBranch, StatusImprovements, nil, nil},
		{"AC-45 a filter not evaluated", "", map[string]string{giteaDir + "a.yaml": filtered}, gitea, StatusIncomplete, []string{".gitea/workflows/a.yaml", "push.branches (release/[0-9]+.x)"}, nil},
		{"AC-45 with a certain one", "", map[string]string{giteaDir + "a.yaml": filtered, giteaDir + "b.yaml": "name: ci\n" + onPull}, gitea, StatusImprovements, []string{"ci ("}, []string{"a.yaml", "rel"}},

		{"a doubt about project.yaml that changes nothing", "nope: 1\n", nil, gitea, StatusNone, nil, nil},
		{"a doubt about project.yaml", "nope: 1\n", map[string]string{giteaDir + "a.yaml": onPull}, gitea, StatusIncomplete, []string{"field nope not found"}, nil},
		{"a control character is quoted", "", map[string]string{giteaDir + "a\x1b.yaml": `name: "c\ei"` + "\n" + onPull}, gitea, StatusImprovements, []string{`"c\x1bi"`, `a\x1b.yaml"`}, []string{"\x1b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.run(t, CIWorkflowsUnset) })
	}
}

func TestCIWorkflowsUnknown(t *testing.T) {
	gitea := Input{Platform: forge.KindGitea, DefaultBranch: "main"}
	const two = "ci_workflows: [ci, lint]\n"
	ci := map[string]string{giteaDir + "a.yaml": "name: ci\n" + onPull}
	with := func(p, content string) map[string]string {
		files := maps.Clone(ci)
		files[p] = content
		return files
	}
	tests := []ciCase{
		{"AC-13 one unknown name", two, ci, gitea, StatusImprovements, []string{": lint"}, []string{"ci,", ", lint"}},
		{"no workflow file", two, nil, gitea, StatusImprovements, []string{"ci, lint"}, nil},
		{"every name is known, whatever its triggers", two, with(giteaDir+"b.yaml", "name: lint\non: 3\n"), gitea, StatusNone, nil, nil},
		{"names are compared as written", two, with(giteaDir+"b.yaml", "name: Lint\n"), gitea, StatusImprovements, []string{": lint"}, nil},
		{"not set", "", ci, gitea, StatusNone, nil, nil},
		{"AC-14 a file that is not valid YAML", two, with(giteaDir+"b.yaml", "name: [x"), gitea, StatusIncomplete, []string{".gitea/workflows/b.yaml"}, nil},
		{"a doubt that changes nothing", "ci_workflows: [ci]\n", with(giteaDir+"b.yaml", "name: [x"), gitea, StatusNone, nil, nil},
		{"a declared file", two, ci, Input{Platform: forge.KindGitea, Unreadable: []string{".gitea/workflows/b.yaml"}}, StatusIncomplete, []string{".gitea/workflows/b.yaml was declared"}, nil},
		{"EC-20 no platform", two, ci, Input{}, StatusIncomplete, []string{"--platform"}, nil},
		{"the default branch does not matter", two, ci, Input{Platform: forge.KindGitea}, StatusImprovements, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.run(t, CIWorkflowsUnknown) })
	}
}

// improvementOf is the improvement of a check, which the setup must have.
func improvementOf(t *testing.T, fsys fstest.MapFS, in Input, id ID) Improvement {
	t.Helper()
	r, err := Run(fsys, in)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range r.Improvements {
		if i.ID == id {
			return i
		}
	}
	t.Fatalf("%s is not reported: %+v", id, r)
	return Improvement{}
}

// TestCIWorkflowsUnsetAction: a name that cannot be listed comes before the setting (EC-13, AC-12).
func TestCIWorkflowsUnsetAction(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  string // the start of the action
	}{
		{"names that can be listed", map[string]string{"a.yaml": "name: ci\n", "b.yaml": "name: 'B: all'\n", "c.yaml": "name: ci\n"}, "Set `ci_workflows: [\"ci\", \"B: all\"]` in .ai-harness/project.yaml"},
		{"AC-12 no name", map[string]string{"a.yaml": ""}, "Add a `name:` to .gitea/workflows/a.yaml. Then list each new name in ci_workflows"},
		{"no name beside a listed one", map[string]string{"a.yaml": "", "b.yaml": "name: ci\n"}, "Add a `name:` to .gitea/workflows/a.yaml. Then set `ci_workflows: [\"ci\"]`"},
		{"a pattern", map[string]string{"a.yaml": "name: ci*\n"}, "Change the `name:` of .gitea/workflows/a.yaml, which ci_workflows refuses: \"ci*\" holds"},
		{"a name of the harness", map[string]string{"a.yaml": "name: Agents\n"}, "Change the `name:` of .gitea/workflows/a.yaml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{giteaDir + "harness.yaml": installing("v0.26.0")}
			for name, content := range tt.files {
				files[giteaDir+name] = content + onPull
			}
			i := improvementOf(t, ciSetup("", files), Input{Platform: forge.KindGitea, DefaultBranch: "main"}, CIWorkflowsUnset)
			if !strings.HasPrefix(i.Action, tt.want) || !strings.Contains(i.Action, "`harness upgrade`") || i.MinRelease != "" {
				t.Errorf("action = %q, min_release %q; want it to start with %q", i.Action, i.MinRelease, tt.want)
			}
		})
	}
}

// TestCIWorkflowsUnsetWhy covers AC-41.
func TestCIWorkflowsUnsetWhy(t *testing.T) {
	tests := []struct {
		name, platform, sync string
		private              bool
		retry, billed        bool
	}{
		{"github, private, hosted", forge.KindGitHub, "ubuntu-latest", true, true, true},
		{"github, public, hosted", forge.KindGitHub, "ubuntu-latest", false, true, false},
		{"github, private, self-hosted", forge.KindGitHub, "light", true, true, false},
		{"gitea, private", forge.KindGitea, "ubuntu-latest", true, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := withRunners("agent", tt.sync)
			fsys[githubDir+"ci.yaml"] = &fstest.MapFile{Data: []byte(onPull)}
			i := improvementOf(t, fsys, Input{Platform: tt.platform, DefaultBranch: "main", Private: tt.private}, CIWorkflowsUnset)
			if got := strings.Contains(i.Why, "/ai retry"); got != tt.retry {
				t.Errorf("mentions /ai retry: %t, want %t: %s", got, tt.retry, i.Why)
			}
			if got := strings.Contains(i.Why, "billed at least one minute"); got != tt.billed {
				t.Errorf("mentions the billed minute: %t, want %t: %s", got, tt.billed, i.Why)
			}
		})
	}
}

// TestUpgradeFirst: an improvement that needs a newer release than the installed one, or one that cannot be
// told, starts with the upgrade (FR-14, EC-9, AC-21, TD-6).
func TestUpgradeFirst(t *testing.T) {
	const names, timeout = "ci_workflows: [gone]\n", "    timeout: 90m\n"
	sharedRunners := "runners:\n  sync: {runs_on: a}\n  agent:\n    runs_on: a\n"
	release := func(v string) map[string]string { return map[string]string{"harness.yaml": installing(v)} }
	tests := []struct {
		name, project string
		generated     map[string]string
		id            ID
		want          string
	}{
		{"AC-21 older", "", release("v0.24.0"), CIWorkflowsUnset, "v0.25.0"},
		{"new enough", "", release("v0.25.0"), CIWorkflowsUnset, ""},
		{"EC-9 no generated file", "", nil, CIWorkflowsUnset, "v0.25.0"},
		{"EC-9 not a release", "", release("${{ vars.V }}"), CIWorkflowsUnset, "v0.25.0"},
		{"EC-9 a development build", "", release("v0.26.0-dev.0123456789ab"), CIWorkflowsUnset, "v0.25.0"},
		{"EC-9 the files disagree", "", map[string]string{"harness.yaml": installing("v0.26.0"), "agents.yaml": installing("v0.25.0")}, CIWorkflowsUnset, "v0.25.0"},
		{"the files agree", "", map[string]string{"harness.yaml": installing("v0.26.0"), "agents.yaml": installing("v0.26.0")}, CIWorkflowsUnset, ""},
		{"a file that cannot be read does not count", "", map[string]string{"harness.yaml": installing("v0.26.0"), "agents.yaml": "jobs: ["}, CIWorkflowsUnset, ""},
		{"a job of another file does not count", "", map[string]string{"harness.yaml": installing("v0.24.0"), "x.yaml": installing("v0.26.0")}, CIWorkflowsUnset, "v0.25.0"},
		{"a name to correct", names, release("v0.24.0"), CIWorkflowsUnknown, "v0.25.0"},
		{"a name to correct, new enough", names, release("v0.26.0"), CIWorkflowsUnknown, ""},
		{"runners, no key to refuse", sharedRunners, release("v0.16.0"), RunnersShared, ""},
		{"runners, a timeout", sharedRunners + timeout, release("v0.21.0"), RunnersShared, "v0.22.0"},
		{"runners, a timeout, new enough", sharedRunners + timeout, release("v0.22.0"), RunnersShared, ""},
		{"runners, both keys", sharedRunners + timeout + names, release("v0.22.0"), RunnersShared, "v0.25.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := setupWith(workflows + tt.project)
			fsys[giteaDir+"ci.yaml"] = &fstest.MapFile{Data: []byte("name: ci\n" + onPull)}
			for name, content := range tt.generated {
				fsys[giteaDir+name] = &fstest.MapFile{Data: []byte(content)}
			}
			i := improvementOf(t, fsys, Input{Platform: forge.KindGitea, DefaultBranch: "main"}, tt.id)
			if i.MinRelease != tt.want {
				t.Errorf("min_release = %q, want %q", i.MinRelease, tt.want)
			}
			if got := strings.HasPrefix(i.Action, "First upgrade the harness to "+tt.want+" or later"); got != (tt.want != "") {
				t.Errorf("starts with the upgrade: %t, want %t: %s", got, tt.want != "", i.Action)
			}
		})
	}
}

// TestOwnSetup: the setup of ai-harness itself is judged by no check, and the text says why (EC-5, TD-9).
func TestOwnSetup(t *testing.T) {
	running := func(tag string) string {
		return "on: issues\njobs:\n  x:\n    container:\n      image: " + workflowfile.RunnerImage + ":" + tag + "\n"
	}
	tests := []struct {
		name, project, file, content string
		in                           Input
		own                          bool
	}{
		{"main", "", "harness.yaml", running("main"), Input{Platform: forge.KindGitea}, true},
		{"main-go", "", "agents.yaml", running("main-go"), Input{Platform: forge.KindGitea}, true},
		{"a refused project.yaml", "nope: 1\n", "agents.yaml", running("main-go"), Input{Platform: forge.KindGitea}, true},
		{"a release", "", "agents.yaml", running("v0.13.0"), Input{Platform: forge.KindGitea}, false},
		{"another file", "", "image.yaml", running("main"), Input{Platform: forge.KindGitea}, false},
		{"no platform", "", "harness.yaml", running("main"), Input{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Run(ciSetup(tt.project, map[string]string{giteaDir + tt.file: tt.content, giteaDir + "ci.yaml": onPull}), tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if got := r.Status == StatusNone; got != tt.own {
				t.Errorf("result = %+v, want it to be the harness's own: %t", r, tt.own)
			}
			var text strings.Builder
			if err := r.Write(&text, FormatText); err != nil {
				t.Fatal(err)
			}
			if got := strings.Contains(text.String(), "written by hand"); got != tt.own {
				t.Errorf("says why: %t, want %t:\n%s", got, tt.own, text.String())
			}
		})
	}
}

// TestWorkflowLinks: a workflow file, or a directory of them, that is a link out of the setup is
// unreadable (TD-4, EC-17).
func TestWorkflowLinks(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "ci.yaml"), []byte("name: outside\n"+onPull), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct{ name, link, target string }{
		{"a file", giteaDir + "ci.yaml", filepath.Join(outside, "ci.yaml")},
		{"a file that leads nowhere", giteaDir + "ci.yaml", "nowhere"},
		{"the directory", ".gitea/workflows", outside},
		{"the directory leads nowhere", ".gitea/workflows", "nowhere"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(p, content string) {
				p = filepath.Join(dir, p)
				if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write(ProjectFile, workflows)
			write(githubDir+"b.yaml", "name: fallback\n"+onPull)
			link := filepath.Join(dir, tt.link)
			if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(tt.target, link); err != nil {
				t.Fatal(err)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			r, err := Run(root.FS(), Input{Platform: forge.KindGitea, DefaultBranch: "main"})
			if err != nil {
				t.Fatal(err)
			}
			if got, reason := judged(t, r, CIWorkflowsUnset); got != StatusIncomplete || !strings.Contains(reason, tt.link) {
				t.Errorf("%s = %s, %q; want it undone, naming %s", CIWorkflowsUnset, got, reason, tt.link)
			}
		})
	}
}

// TestLocalReadAgreesWithTheForge: the files on the disk are those the port gives for a branch (TD-3).
func TestLocalReadAgreesWithTheForge(t *testing.T) {
	for name, paths := range map[string][]string{
		"both directories":        {giteaDir + "b.yml", giteaDir + "a.yaml", giteaDir + "sub/c.yaml", giteaDir + "README.md", githubDir + "d.yaml"},
		"the second directory":    {".gitea/ISSUE_TEMPLATE/x.yaml", githubDir + "d.yaml", githubDir + "sub/e.yaml"},
		"a first one without any": {giteaDir + "README.md", githubDir + "d.yaml"},
		"none":                    {"main.go"},
	} {
		t.Run(name, func(t *testing.T) {
			mem, fsys := forge.NewMemory(workflow.ExclusiveScopes), fstest.MapFS{}
			for _, p := range paths {
				mem.SetFile("b", p, p)
				fsys[p] = &fstest.MapFile{Data: []byte(p)}
			}
			want, err := mem.WorkflowFiles(context.Background(), "b")
			if err != nil {
				t.Fatal(err)
			}
			set := readWorkflows(fsys, Input{Platform: mem.Kind()})
			var got []forge.WorkflowFile
			for _, f := range set.files {
				got = append(got, forge.WorkflowFile{Name: f.name, Content: string(f.content)})
			}
			if !slices.Equal(got, want) || len(set.doubts) > 0 {
				t.Errorf("read %+v, doubts %q; want %+v", got, set.doubts, want)
			}
		})
	}
}

// hostedLike is a platform with hosted runners, whose CI lives in its own directory.
type hostedLike struct{ forge.Platform }

func (hostedLike) Kind() string  { return forge.KindGitHub }
func (hostedLike) CIDir() string { return ".github" }

// TestRenderedSetups: on the files onboarding writes from the same project.yaml, no check finds anything
// but runners that are shared, the installed release is the one rendered, no generated file counts as CI,
// and a listed CI workflow is known (AC-3, AC-17, TD-12).
func TestRenderedSetups(t *testing.T) {
	const (
		containers = "runners: {agent: {runs_on: [self-hosted, big], container: 'golang:1.27', options: --init}, sync: {runs_on: [self-hosted, light], container: 'alpine:3'}}\n"
		hosted     = "runners: {agent: {runs_on: ubuntu-latest, container: 'golang:1.27'}, sync: {runs_on: light}}\n"
		timeout    = "runners: {agent: {runs_on: agent, timeout: 2h}, sync: {runs_on: light}}\n"
	)
	type setting struct{ release, lines string }
	var tests []setting
	for _, release := range []string{"v0.15.2", "v0.21.0", version.Version} {
		tests = append(tests, setting{release, separate}, setting{release, hosted})
	}
	tests = append(tests, setting{"v0.21.0", containers}, setting{version.Version, containers}, setting{version.Version, timeout}, setting{version.Version, separate + "ci_workflows: [ci]\n"})
	for _, p := range []forge.Platform{memory(), hostedLike{}} {
		for _, tt := range tests {
			t.Run(p.Kind()+" "+tt.release+" "+tt.lines, func(t *testing.T) {
				fsys := rendered(t, p, tt.release, tt.lines)
				if strings.Contains(tt.lines, "ci_workflows") {
					fsys[p.CIDir()+"/workflows/ci.yaml"] = &fstest.MapFile{Data: []byte("name: ci\n" + onPull)}
				}
				in := Input{Platform: p.Kind(), DefaultBranch: "main"}
				if r, err := Run(fsys, in); err != nil || r.Status != StatusNone || r.Note != "" {
					t.Errorf("result = %+v, %v; want nothing found", r, err)
				}
				want, _ := version.Parse(tt.release)
				if got, ok := readWorkflows(fsys, in).installed(); !ok || got != want {
					t.Errorf("installed = %+v, %t; want %+v", got, ok, want)
				}
			})
		}
	}
}
