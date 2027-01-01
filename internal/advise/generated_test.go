package advise

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflowfile"
)

const (
	// separate are runners that are not shared.
	separate = "runners: {agent: {runs_on: agent}, sync: {runs_on: light}}\n"
	// afterAll is a release after every one that the templates and the table name.
	afterAll = "v9999.0.0"
)

var onGitea = Input{Platform: forge.KindGitea, DefaultBranch: "main"}

func memory() forge.Platform { return forge.NewMemory(workflow.ExclusiveScopes) }

// rendered is what a release generates for a repository with these lines of project.yaml after the
// workflows, with that project.yaml.
func rendered(t *testing.T, p forge.Platform, release, lines string) fstest.MapFS {
	t.Helper()
	cat, err := workflow.NewCatalog(workflow.Workflow{Name: "feature", Version: 1, Board: "Feature", ClosedState: "done",
		States: []workflow.State{{ID: "todo", Label: "status/todo", Column: "Todo"}, {ID: "done", Label: "status/done", Column: "Done"}}})
	if err != nil {
		t.Fatal(err)
	}
	proj, err := project.Decode([]byte(workflows + lines))
	if err != nil {
		t.Fatal(err)
	}
	if proj, err = proj.Resolve(cat); err != nil {
		t.Fatal(err)
	}
	files, err := onboard.Render(p, cat, proj, onboard.Options{Bot: "ai-bot", Workflows: []string{"feature"}, Version: release, SumsSHA256: strings.Repeat("0123456789abcdef", 4)}, "main")
	if err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{}
	for name, content := range files {
		fsys[name] = &fstest.MapFile{Data: []byte(content)}
	}
	// An upgrade keeps the repository's own file, where rendering writes a first one.
	fsys[ProjectFile] = &fstest.MapFile{Data: []byte(workflows + lines)}
	return fsys
}

// edit replaces a text of a file, which must have it.
func edit(t *testing.T, fsys fstest.MapFS, file, old, replacement string) {
	t.Helper()
	f, ok := fsys[file]
	if !ok || !strings.Contains(string(f.Data), old) {
		t.Fatalf("%s lacks %q", file, old)
	}
	fsys[file] = &fstest.MapFile{Data: []byte(strings.Replace(string(f.Data), old, replacement, 1))}
}

// tableDifferences compares what a release renders with a table of what it writes, both ways. It names each
// event, type or job that only one of them has. The templates of today may write for the release what came
// after it: that is no difference when the table dates it so, at the latest to the release that follows
// version.Version, which is the one these templates will be in.
func tableDifferences(t *testing.T, table []writtenFile, fsys fstest.MapFS, dir string, release string) []string {
	t.Helper()
	installed, ok := version.Parse(release)
	if !ok {
		t.Fatalf("%s is not a release", release)
	}
	next, _ := version.Parse(version.Version)
	next.Patch++
	var want, later, got []string
	add := func(item string, file, own since) {
		switch {
		case file.in(installed) && own.in(installed):
			want = append(want, item)
		case file.in(next) && own.in(next):
			later = append(later, item)
		}
	}
	for _, f := range table {
		for _, e := range f.events {
			add(fmt.Sprintf("%s: event %s", f.name, e.name), f.after, e.after)
			for _, activity := range e.types {
				add(fmt.Sprintf("%s: event %s: type %s", f.name, e.name, activity), f.after, e.after)
			}
		}
		for _, j := range f.jobs {
			add(fmt.Sprintf("%s: job %s", f.name, j.id), f.after, j.after)
		}
	}
	for p, file := range fsys {
		name, ok := strings.CutPrefix(p, dir)
		if !ok {
			continue
		}
		name = strings.TrimSuffix(name, generatedExt)
		events, err := workflowfile.Events(string(file.Data))
		if err != nil {
			t.Fatal(err)
		}
		for id, e := range events {
			if id == workflowfile.EventWorkflowRun {
				continue
			}
			got = append(got, fmt.Sprintf("%s: event %s", name, id))
			for _, activity := range e.Types {
				got = append(got, fmt.Sprintf("%s: event %s: type %s", name, id, activity))
			}
		}
		jobs, err := workflowfile.Jobs(string(file.Data))
		if err != nil {
			t.Fatal(err)
		}
		for id := range jobs {
			got = append(got, fmt.Sprintf("%s: job %s", name, id))
		}
	}
	var out []string
	for _, w := range want {
		if !slices.Contains(got, w) {
			out = append(out, "only in the table: "+w)
		}
	}
	for _, g := range got {
		if !slices.Contains(want, g) && !slices.Contains(later, g) {
			out = append(out, "only in the templates: "+g)
		}
	}
	slices.Sort(out)
	return out
}

// TestTheTableIsWhatTheTemplatesWrite: an event, a type or a job added to a template of internal/onboard,
// or removed from one, needs the same change in the table `written` (AC-29, NFR-7). The two are compared
// both ways, for the current release, for older ones, and for one after all the others, where every row
// counts.
func TestTheTableIsWhatTheTemplatesWrite(t *testing.T) {
	for _, p := range []forge.Platform{memory(), hostedLike{}} {
		dir := p.CIDir() + "/workflows/"
		for _, release := range []string{"v0.15.2", "v0.21.0", version.Version, afterAll} {
			t.Run(p.Kind()+" "+release, func(t *testing.T) {
				for _, d := range tableDifferences(t, written, rendered(t, p, release, separate), dir, release) {
					t.Errorf("%s (the table is `written`, in generated.go)", d)
				}
			})
		}
	}
}

// TestTableDifferences: an event or a type that the templates gain is named until the table has its row,
// dated to the current release, the last one that does not write it. A later date would hide it from every
// release up to that one, so it is named too.
func TestTableDifferences(t *testing.T) {
	const event, activity = "only in the templates: agents: event milestone", "only in the templates: agents: event milestone: type created"
	current, _ := version.Parse(version.Version)
	current.Patch++
	tooLate := since(current.String())
	row := func(after since) []writtenEvent {
		return []writtenEvent{{name: "milestone", types: []string{"created"}, after: after}}
	}
	tests := []struct {
		name, release string
		rows          []writtenEvent // added to those of agents.yaml
		want          []string
	}{
		{"no row", version.Version, nil, []string{event, activity}},
		{"no row, an older release", "v0.21.0", nil, []string{event, activity}},
		{"a row for the next release", version.Version, row(version.Version), nil},
		{"a row for the next release, an older one", "v0.21.0", row(version.Version), nil},
		{"a row for the next release, which counts then", afterAll, row(version.Version), nil},
		{"a row dated too late", version.Version, row(tooLate), []string{event, activity}},
		{"a row without the type", version.Version, []writtenEvent{{name: "milestone", after: version.Version}}, []string{activity}},
		{"a row that the templates lack", version.Version, append(row(""), writtenEvent{name: "gone"}), []string{"only in the table: agents: event gone"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := rendered(t, memory(), tt.release, separate)
			edit(t, fsys, giteaDir+"agents.yaml", "on:\n", "on:\n  milestone:\n    types: [created]\n")
			table := slices.Clone(written)
			for i, f := range table {
				if f.name == agentsFile {
					table[i].events = slices.Concat(f.events, tt.rows)
				}
			}
			if got := tableDifferences(t, table, fsys, giteaDir, tt.release); !slices.Equal(got, tt.want) {
				t.Errorf("differences = %q, want %q", got, tt.want)
			}
		})
	}
}

// generatedCase is a rendered setup, changed, and what a check says of it.
type generatedCase struct {
	name, release, project string // release: the current one when empty
	change                 func(*testing.T, fstest.MapFS)
	unreadable             []string
	want                   Status
	mentions               []string // in found, or in the reason
	omits                  []string
}

func (tt generatedCase) run(t *testing.T, id ID) {
	t.Helper()
	release := tt.release
	if release == "" {
		release = version.Version
	}
	fsys := rendered(t, memory(), release, separate+tt.project)
	if tt.change != nil {
		tt.change(t, fsys)
	}
	in := onGitea
	in.Unreadable = tt.unreadable
	r, err := Run(fsys, in)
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

// replacing is a change of one generated file.
func replacing(name, old, replacement string) func(*testing.T, fstest.MapFS) {
	return func(t *testing.T, fsys fstest.MapFS) { edit(t, fsys, giteaDir+name, old, replacement) }
}

// removing takes generated files away.
func removing(names ...string) func(*testing.T, fstest.MapFS) {
	return func(_ *testing.T, fsys fstest.MapFS) {
		for _, n := range names {
			delete(fsys, giteaDir+n)
		}
	}
}

func TestHarnessEventMissing(t *testing.T) {
	const reviewComment = "  pull_request_review_comment:\n    types: [created]\n"
	both := func(t *testing.T, fsys fstest.MapFS) {
		replacing("agents.yaml", reviewComment, "")(t, fsys)
		replacing("harness.yaml", "  pull_request:\n    types: [closed]\n", "  pull_request:\n")(t, fsys)
	}
	tests := []generatedCase{
		{name: "nothing missing", want: StatusNone},
		{name: "AC-19 an event, and a type that is no default", change: both, want: StatusImprovements,
			mentions: []string{".gitea/workflows/agents.yaml does not listen to the event pull_request_review_comment", ".gitea/workflows/harness.yaml does not listen to the type closed of pull_request"}},
		{name: "several types", change: replacing("agents.yaml", "types: [opened, reopened, closed, labeled, unlabeled]", "types: [opened, closed, labeled]"), want: StatusImprovements,
			mentions: []string{"the types reopened, unlabeled of issues"}, omits: []string{"harness.yaml"}},
		{name: "more than is written", change: replacing("agents.yaml", "types: [submitted]", "types: [submitted, edited]"), want: StatusNone},
		{name: "every type of an event without types", change: replacing("agents.yaml", "  issue_comment:\n    types: [created]\n", "  issue_comment:\n"), want: StatusNone},
		{name: "the filters are not compared", change: replacing("harness.yaml", "*/15 * * * *", "0 0 * * *"), want: StatusNone},
		{name: "FR-13 the workflow_run trigger is not its concern", project: "ci_workflows: [ci]\n", change: replacing("harness.yaml", "  workflow_run:", "  x_run:"), want: StatusNone},

		{name: "AC-20 no upgrade workflow", release: "v0.16.0", change: removing("harness-upgrade.yaml"), want: StatusImprovements, mentions: []string{"the file .gitea/workflows/harness-upgrade.yaml is missing"}},
		{name: "AC-20 a release without that workflow", release: "v0.15.2", want: StatusNone},
		{name: "AC-44 no agents.yaml", release: "v0.25.0", change: removing("agents.yaml"), want: StatusImprovements, mentions: []string{"the file .gitea/workflows/agents.yaml is missing"}},
		{name: "the other extension counts", change: func(_ *testing.T, fsys fstest.MapFS) {
			fsys[giteaDir+"agents.yml"] = fsys[giteaDir+"agents.yaml"]
			delete(fsys, giteaDir+"agents.yaml")
		}, want: StatusNone},

		{name: "AC-34 absent and declared", change: removing("harness-upgrade.yaml"), unreadable: []string{".gitea/workflows/harness-upgrade.yaml"}, want: StatusIncomplete, mentions: []string{".gitea/workflows/harness-upgrade.yaml was declared"}},
		{name: "declared, and the release does not write it", release: "v0.15.2", unreadable: []string{".gitea/workflows/harness-upgrade.yaml"}, want: StatusNone},
		{name: "a declared subdirectory holds no generated file", unreadable: []string{".gitea/workflows/sub"}, want: StatusNone},
		{name: "EC-8 triggers that cannot be read", change: replacing("harness.yaml", "on:\n", "on: 3\nx:\n"), want: StatusIncomplete, mentions: []string{"the triggers of .gitea/workflows/harness.yaml could not be read"}},
		{name: "TD-5 a finding beside an unreadable file", change: replacing("agents.yaml", reviewComment, ""), unreadable: []string{".gitea/workflows/harness.yaml"}, want: StatusImprovements,
			mentions: []string{"pull_request_review_comment", "Not compared: .gitea/workflows/harness.yaml was declared"}},
		{name: "a type not evaluated", change: replacing("agents.yaml", "types: [submitted]", "types: ['submit?ed']"), want: StatusIncomplete,
			mentions: []string{"agents.yaml", "submitted of pull_request_review", "(submit?ed) cannot be evaluated"}},
		{name: "AC-24 a refused project.yaml", change: func(t *testing.T, fsys fstest.MapFS) {
			both(t, fsys)
			settingAfter(separate, separate+"nope: 1\n")(t, fsys)
		}, want: StatusImprovements},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { tt.run(t, HarnessEventMissing) })
	}
}

// TestHarnessEventMissingAction: a key that the installed release refuses puts the upgrade first (TD-6).
func TestHarnessEventMissingAction(t *testing.T) {
	for lines, want := range map[string]string{"": "", "ci_workflows: [ci]\n": "v0.25.0"} {
		fsys := rendered(t, memory(), "v0.24.0", separate)
		removing("agents.yaml")(t, fsys)
		edit(t, fsys, ProjectFile, workflows, workflows+lines)
		i := improvementOf(t, fsys, onGitea, HarnessEventMissing)
		if i.MinRelease != want || strings.HasPrefix(i.Action, "First upgrade") != (want != "") || !strings.Contains(i.Action, "`harness upgrade`") {
			t.Errorf("with %q: min_release = %q, action = %q; want %q", lines, i.MinRelease, i.Action, want)
		}
	}
}

// TestInstalledReleaseDoubts: without a release to compare with, both checks are undone with the reason,
// and the others are done (EC-9, EC-10, AC-23, AC-44).
func TestInstalledReleaseDoubts(t *testing.T) {
	own, _ := version.Parse(version.Version)
	own.Minor++
	newer := own.String()
	everywhere := func(release string) func(*testing.T, fstest.MapFS) {
		return func(t *testing.T, fsys fstest.MapFS) {
			for _, name := range []string{"agents.yaml", "harness.yaml", "harness-upgrade.yaml"} {
				f := fsys[giteaDir+name]
				fsys[giteaDir+name] = &fstest.MapFile{Data: []byte(strings.ReplaceAll(string(f.Data), "HARNESS_VERSION: "+version.Version, "HARNESS_VERSION: "+release))}
			}
		}
	}
	tests := []struct {
		name     string
		change   func(*testing.T, fstest.MapFS)
		declared []string
		mentions []string
	}{
		{"no generated file", removing("agents.yaml", "harness.yaml", "harness-upgrade.yaml"), nil, []string{"is not known", "HARNESS_VERSION"}},
		{"none that can be read", removing("agents.yaml", "harness.yaml", "harness-upgrade.yaml"), []string{".gitea/workflows/agents.yaml"}, []string{"is not known", ".gitea/workflows/agents.yaml was declared"}},
		{"AC-44 different releases", replacing("harness.yaml", "HARNESS_VERSION: "+version.Version, "HARNESS_VERSION: v0.25.0"), nil, []string{"different ones: v0.25.0, " + version.Version}},
		{"no release", everywhere("${{ vars.V }}"), nil, []string{"${{ vars.V }} is not a release"}},
		{"too old", everywhere("v0.14.1"), nil, []string{"v0.14.1 is older than v0.15.0"}},
		{"newer than the command", everywhere(newer), nil, []string{newer + " is newer than this command", "use the harness binary of " + newer + " or a later one"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := rendered(t, memory(), version.Version, "runners: {agent: {runs_on: a}, sync: {runs_on: a}}\n")
			tt.change(t, fsys)
			in := onGitea
			in.Unreadable = tt.declared
			r, err := Run(fsys, in)
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := judged(t, r, RunnersShared); got != StatusImprovements {
				t.Errorf("%s = %s, want it done", RunnersShared, got)
			}
			for _, id := range []ID{GeneratedFilesOutdated, HarnessEventMissing} {
				got, reason := judged(t, r, id)
				if got != StatusIncomplete {
					t.Errorf("%s = %s, want it undone", id, got)
				}
				for _, m := range tt.mentions {
					if !strings.Contains(reason, m) {
						t.Errorf("%s: %q does not mention %q", id, reason, m)
					}
				}
			}
		})
	}
}

// TestDeclaredSetups: what is undone when whole parts of the setup were not read (AC-4, AC-6, AC-33,
// AC-35, EC-17).
func TestDeclaredSetups(t *testing.T) {
	const dir = ".gitea/workflows"
	shared := "runners: {agent: {runs_on: a}, sync: {runs_on: a}}\n"
	tests := []struct {
		name, project string
		change        func(*testing.T, fstest.MapFS)
		unreadable    []string
		status        Status
		improvements  []ID
		unchecked     map[ID]string // with what each reason names
	}{
		{"AC-4 the workflow directory", separate + "ci_workflows: [ci]\n", nil, []string{dir}, StatusIncomplete, nil,
			map[ID]string{CIWorkflowsUnknown: dir, GeneratedFilesOutdated: dir, HarnessEventMissing: dir}},
		{"AC-6 with shared runners", shared + "ci_workflows: [ci]\n", nil, []string{dir}, StatusImprovements, []ID{RunnersShared},
			map[ID]string{CIWorkflowsUnknown: dir, GeneratedFilesOutdated: dir, HarnessEventMissing: dir}},
		{"AC-33 project.yaml", separate, replacing("agents.yaml", "  pull_request_review_comment:\n    types: [created]\n", ""), []string{ProjectFile}, StatusImprovements, []ID{HarnessEventMissing},
			map[ID]string{RunnersShared: ProjectFile, CIWorkflowsUnset: ProjectFile, CIWorkflowsUnknown: ProjectFile, GeneratedFilesOutdated: ProjectFile}},
		{"AC-24 project.yaml with an unknown key", separate, func(t *testing.T, fsys fstest.MapFS) {
			replacing("agents.yaml", "  pull_request_review_comment:\n    types: [created]\n", "")(t, fsys)
			settingAfter(separate, separate+"nope: 1\n")(t, fsys)
		}, nil, StatusImprovements, []ID{HarnessEventMissing},
			map[ID]string{RunnersShared: "nope", CIWorkflowsUnset: "nope", CIWorkflowsUnknown: "nope", GeneratedFilesOutdated: "nope"}},
		{"AC-35 both", separate, nil, []string{ProjectFile, dir}, StatusIncomplete, nil,
			map[ID]string{RunnersShared: ProjectFile, CIWorkflowsUnset: ProjectFile, CIWorkflowsUnknown: ProjectFile, GeneratedFilesOutdated: ProjectFile, HarnessEventMissing: dir}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := rendered(t, memory(), version.Version, tt.project)
			fsys[giteaDir+"ci.yaml"] = &fstest.MapFile{Data: []byte("name: ci\n" + onPull)}
			if tt.change != nil {
				tt.change(t, fsys)
			}
			in := onGitea
			in.Unreadable = tt.unreadable
			r, err := Run(fsys, in)
			if err != nil {
				t.Fatal(err)
			}
			var improvements []ID
			for _, i := range r.Improvements {
				improvements = append(improvements, i.ID)
			}
			unchecked := map[ID]string{}
			for _, u := range r.Unchecked {
				unchecked[u.ID] = u.Reason
				if !strings.Contains(u.Reason, tt.unchecked[u.ID]) {
					t.Errorf("%s: %q does not name %q", u.ID, u.Reason, tt.unchecked[u.ID])
				}
			}
			if r.Status != tt.status || !slices.Equal(improvements, tt.improvements) || !slices.Equal(slices.Sorted(maps.Keys(unchecked)), slices.Sorted(maps.Keys(tt.unchecked))) {
				t.Errorf("result = %+v, want %s, improvements %v, unchecked %v", r, tt.status, tt.improvements, tt.unchecked)
			}
		})
	}
}
