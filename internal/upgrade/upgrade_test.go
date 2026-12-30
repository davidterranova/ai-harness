package upgrade

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const customProject = `# my own comment
workflows:
  default: feature
  enabled:   # versions
    feature: 3
    bug: 1

checks:
  - "make check"

agents:
  implementer:
    model: strong

limits:
  ticket_budget_usd: 7
`

// fakeAdmin is a repository: the files of its default branch, and the branches an upgrade makes.
// Anything an upgrade must not touch fails the test.
type fakeAdmin struct {
	*forge.Memory
	t         *testing.T
	files     map[string]string
	branches  map[string]bool
	commits   map[string]map[string]string // branch → files written
	deleted   []string
	deleteErr error
	prErr     error
	listErr   error
}

var _ forge.Admin = (*fakeAdmin)(nil)

func (f *fakeAdmin) RepoInfo(context.Context) (forge.RepoInfo, error) {
	return forge.RepoInfo{FullName: "homelab/cqrs", Owner: "homelab", DefaultBranch: "main"}, nil
}
func (f *fakeAdmin) FileContent(ctx context.Context, ref, path string) (string, string, error) {
	if ref != "main" && !f.branches[ref] {
		return f.Memory.FileContent(ctx, ref, path) // at a commit
	}
	if c, ok := f.files[path]; ok {
		return c, "sha", nil
	}
	return "", "", forge.ErrNotFound
}
func (f *fakeAdmin) ListIssues(ctx context.Context, lf forge.ListFilter) ([]forge.Issue, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.Memory.ListIssues(ctx, lf)
}
func (f *fakeAdmin) CommitFiles(ctx context.Context, base, branch, message string, files map[string]string) (bool, error) {
	if f.branches[branch] {
		return false, errors.New("branch already exists")
	}
	f.Files["main"] = f.files
	if err := f.CreateBranch(ctx, base, branch, message, files); err != nil {
		return false, err
	}
	f.branches[branch] = true
	f.commits[branch] = files
	return true, nil
}
func (f *fakeAdmin) DeleteBranch(_ context.Context, branch string) error {
	f.deleted = append(f.deleted, branch)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	if !f.branches[branch] {
		return forge.ErrNotFound
	}
	f.RemoveBranch(branch)
	delete(f.branches, branch)
	delete(f.commits, branch)
	return nil
}
func (f *fakeAdmin) CreatePullRequest(ctx context.Context, pr forge.PullRequest) (forge.PullRequest, error) {
	if f.prErr != nil {
		return forge.PullRequest{}, f.prErr
	}
	return f.Memory.CreatePullRequest(ctx, pr)
}

// The operations of onboarding, which an upgrade must never call.
func (f *fakeAdmin) CollaboratorPermission(context.Context, string) (string, error) {
	f.t.Fatal("upgrade read collaborators")
	return "", nil
}
func (f *fakeAdmin) AddCollaborator(context.Context, string, string) error {
	f.t.Fatal("upgrade added a collaborator")
	return nil
}
func (f *fakeAdmin) SecretNames(context.Context, bool) ([]string, error) {
	f.t.Fatal("upgrade read secrets")
	return nil, nil
}
func (f *fakeAdmin) Variables(context.Context, bool) (map[string]string, error) {
	f.t.Fatal("upgrade read variables")
	return nil, nil
}
func (f *fakeAdmin) SetVariable(context.Context, string, string, bool) error {
	f.t.Fatal("upgrade set a variable")
	return nil
}
func (f *fakeAdmin) BranchProtected(context.Context, string) (bool, error) {
	f.t.Fatal("upgrade read branch protection")
	return false, nil
}
func (f *fakeAdmin) ProtectBranch(context.Context, string, []string) error {
	f.t.Fatal("upgrade changed branch protection")
	return nil
}

func catalog(t *testing.T) workflow.Catalog {
	t.Helper()
	mk := func(name string, v int) workflow.Workflow {
		return workflow.Workflow{Name: name, Version: v, Board: "Feature " + strconv.Itoa(v), ClosedState: "done",
			States: []workflow.State{{ID: "todo", Label: "status/todo", Column: "Todo"}, {ID: "done", Label: "status/done", Column: "Done"}}}
	}
	cat, err := workflow.NewCatalog(mk("feature", 3), mk("feature", 4), mk("bug", 1))
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

const testSums = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// fakeSums is a release host with the checksum of every version asked for, except those in missing.
type fakeSums struct{ missing map[string]bool }

func (f fakeSums) SumsSHA256(_ context.Context, version string) (string, error) {
	if f.missing[version] {
		return "", errors.New("GET https://dl.test/" + version + "/checksums.txt: 404 Not Found")
	}
	return testSums, nil
}

// onboarded is a repository onboarded at the given release, whose project.yaml is customProject.
// It starts from install-mode workflows; the image-mode starting points are in migrate_run_test.go.
func onboarded(t *testing.T, tag string) *fakeAdmin {
	t.Helper()
	return onboardedWithClaude(t, tag, "")
}

// onboardedWithClaude is onboarded with a Claude credential mode: its agents.yaml passes that
// mode's secret and its project.yaml says claude.auth (nothing, for the empty mode).
func onboardedWithClaude(t *testing.T, tag, auth string) *fakeAdmin {
	t.Helper()
	m := forge.NewMemory(workflow.ExclusiveScopes)
	proj := project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 3, "bug": 1}, Claude: project.ClaudeSettings{Auth: auth}}
	files, err := onboard.Render(m, catalog(t), proj, onboard.Options{Bot: "ai-bot", Version: tag, SumsSHA256: testSums}, "main")
	if err != nil {
		t.Fatal(err)
	}
	files[ProjectFile] = customProject
	if auth != "" {
		files[ProjectFile] += "\nclaude:\n  auth: " + auth + "\n"
	}
	return &fakeAdmin{Memory: m, t: t, files: files, branches: map[string]bool{}, commits: map[string]map[string]string{}}
}

// imageModeAgents and installModeAgents are the smallest agents.yaml that says which release a
// repository runs, in the old (runner image) and the new (install) mode.
func imageModeAgents(tag string) string {
	return "jobs:\n  dispatch:\n    runs-on: agent\n    container:\n      image: " + RunnerImage + ":" + tag + "\n"
}

func installModeAgents(version string) string {
	return "jobs:\n  dispatch:\n    runs-on: agent\n    env:\n      HARNESS_VERSION: " + version + "\n"
}

func opts(tag string) Options { return Options{Bot: "ai-bot", Version: tag, Sums: fakeSums{}} }

func statusOf(rep Report, name string) string {
	for _, s := range rep.Steps {
		if s.Name == name {
			return s.Status
		}
	}
	return "missing"
}

func detailOf(rep Report, name string) string {
	for _, s := range rep.Steps {
		if s.Name == name {
			return s.Detail
		}
	}
	return ""
}

func TestUpgradeOpensOnePullRequest(t *testing.T) {
	f := onboarded(t, "v0.14.1")
	f.files[".gitea/workflows/harness.yaml"] = "runs-on: arm64\nGITEA_URL: x\n" // hand edits and old names
	delete(f.files, ".gitea/ISSUE_TEMPLATE/bug.md")
	f.files[".gitea/ISSUE_TEMPLATE/old.md"] = "not enabled"

	rep, err := Run(context.Background(), f, catalog(t), opts("v0.15.0"))
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Opened || rep.PullURL == "" || len(f.Pulls) != 1 || f.Pulls[0].Head != "harness/upgrade-v0.15.0" || f.Pulls[0].Base != "main" {
		t.Fatalf("pulls %+v, report %+v", f.Pulls, rep)
	}
	files := f.commits["harness/upgrade-v0.15.0"]
	for _, p := range []string{".gitea/workflows/agents.yaml", ".gitea/workflows/harness.yaml"} {
		if !strings.Contains(files[p], "HARNESS_VERSION: v0.15.0\n") || !strings.Contains(files[p], "HARNESS_SHA256SUMS: "+testSums) {
			t.Errorf("%s must install v0.15.0 pinned to its checksum:\n%s", p, files[p])
		}
	}
	if strings.Contains(files[".gitea/workflows/harness.yaml"], "GITEA_") || strings.Contains(files[".gitea/workflows/harness.yaml"], "arm64") {
		t.Error("the hand edits and the GITEA_* names must be replaced")
	}
	if _, ok := files[".gitea/ISSUE_TEMPLATE/bug.md"]; !ok {
		t.Error("the deleted issue template of an enabled workflow must be added again")
	}
	for p := range files {
		if p == ProjectFile || strings.HasSuffix(p, "old.md") {
			t.Errorf("%s must not be touched", p)
		}
	}
	// The same function as onboarding renders them.
	want, err := onboard.Render(f, catalog(t), project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 3, "bug": 1}},
		onboard.Options{Bot: "ai-bot", Version: "v0.15.0", SumsSHA256: testSums}, "main")
	if err != nil {
		t.Fatal(err)
	}
	for p, c := range files {
		if want[p] != c {
			t.Errorf("%s differs from what onboarding renders", p)
		}
	}
	body := f.Pulls[0].Body
	for _, s := range []string{"`v0.14.1`", "`v0.15.0`", "`.gitea/workflows/harness.yaml`", "Hand edits in the generated files are overwritten", "releases.md#v0150", "releases.md#v0141"} {
		if !strings.Contains(body, s) {
			t.Errorf("body misses %q:\n%s", s, body)
		}
	}
	if strings.Contains(body, "→") {
		t.Error("no version was raised")
	}
	if len(f.deleted) != 1 || f.deleted[0] != "harness/upgrade-v0.15.0" || statusOf(rep, "branch harness/upgrade-v0.15.0") != "ok" {
		t.Errorf("only the upgrade branch may be deleted: %v", f.deleted)
	}
}

// An upgrade renders the workflows from the repository's own runners, and the defaults where its
// project.yaml names none.
func TestUpgradeKeepsTheRunnersOfTheRepository(t *testing.T) {
	const setup = "runners:\n  agent:\n    runs_on: [self-hosted, linux]\n    container: golang:1.27\n    setup:\n      - go install x@v1\n  sync:\n    runs_on: small\n"
	tests := []struct {
		name    string
		project string
		agent   string // in agents.yaml
		sync    string // in harness.yaml
	}{
		{"none named", customProject, "runs-on: ubuntu-latest\n", "runs-on: ubuntu-latest\n"},
		{"named", customProject + "\n" + setup, "runs-on: [self-hosted, linux]\n    timeout-minutes: 55\n    container: \"golang:1.27\"\n", "runs-on: small\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := onboarded(t, "v0.14.1")
			f.files[ProjectFile] = tt.project
			if _, err := Run(context.Background(), f, catalog(t), opts("v0.15.0")); err != nil {
				t.Fatal(err)
			}
			files := f.commits["harness/upgrade-v0.15.0"]
			if got := files[".gitea/workflows/agents.yaml"]; !strings.Contains(got, tt.agent) {
				t.Errorf("agents.yaml lacks %q:\n%s", tt.agent, got)
			}
			if got := files[".gitea/workflows/harness.yaml"]; !strings.Contains(got, tt.sync) {
				t.Errorf("harness.yaml lacks %q:\n%s", tt.sync, got)
			}
			if strings.Contains(tt.project, "setup:") && !strings.Contains(files[".gitea/workflows/agents.yaml"], "          go install x@v1\n") {
				t.Error("the setup step is missing from agents.yaml")
			}
			if _, ok := files[ProjectFile]; ok {
				t.Error("project.yaml is the repository's own and must not be written")
			}
		})
	}
}

// A number written by a release up to onboard.LastNumbered moves to latest; one written later is a
// pin, which only --latest-workflows moves.
func TestWorkflowsFollowLatest(t *testing.T) {
	const flow = "workflows:\n  default: feature\n  enabled: {feature: 3, bug: 1} # ours\nchecks: []\n"
	pinned := strings.Replace(customProject, "feature: 3", "feature: 3  # keep", 1)
	bothLatest := strings.NewReplacer("feature: 3", "feature: latest", "bug: 1", "bug: latest").Replace
	tests := []struct {
		name          string
		current       string
		target        string
		project       string
		latest        bool
		want          string // "" when project.yaml is not written
		feature       int    // the version the issue template is rendered from
		body, notBody string
	}{
		{"numbers of an old release move", "v0.15.1", "v0.16.0", customProject, false, bothLatest(customProject), 4, "feature: 3 → latest (4 in this release)", ""},
		{"comments and flow style stay", "v0.14.1", "v0.15.2", flow, false, bothLatest(flow), 4, "bug: 1 → latest", ""},
		{"a retired number moves", "v0.14.1", "v0.16.0", strings.Replace(customProject, "feature: 3", "feature: 2", 1), false, bothLatest(customProject), 4, "feature: 2 → latest", ""},
		{"a later number is a pin", "v0.16.0", "v0.17.0", pinned, false, "", 3, "", "latest"},
		{"asked, a pin moves", "v0.16.0", "v0.17.0", pinned, true, bothLatest(pinned), 4, "feature: 3 → latest", ""},
		{"already latest", "v0.16.0", "v0.17.0", bothLatest(customProject), false, "", 4, "feature: latest (4 in this release)", "→"},
		{"a target that reads only numbers", "v0.14.1", "v0.15.1", customProject, false, "", 3, "", "latest"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := onboarded(t, tt.current)
			f.files[ProjectFile] = tt.project
			o := opts(tt.target)
			o.LatestWorkflows = tt.latest
			if _, err := Run(context.Background(), f, catalog(t), o); err != nil {
				t.Fatal(err)
			}
			files := f.commits["harness/upgrade-"+tt.target]
			if files[ProjectFile] != tt.want {
				t.Errorf("project.yaml:\n%s\nwant:\n%s", files[ProjectFile], tt.want)
			}
			rendered, err := onboard.Render(f, catalog(t), project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": tt.feature, "bug": 1}},
				onboard.Options{Bot: "ai-bot", Version: tt.target, SumsSHA256: testSums}, "main")
			if err != nil {
				t.Fatal(err)
			}
			const template = ".gitea/ISSUE_TEMPLATE/feature.md"
			if got, ok := files[template]; ok && got != rendered[template] || !ok && f.files[template] != rendered[template] {
				t.Errorf("the feature issue template is not the one of v%d", tt.feature)
			}
			body := f.Pulls[0].Body
			if !strings.Contains(body, tt.body) || tt.notBody != "" && strings.Contains(body, tt.notBody) {
				t.Errorf("body, want %q and not %q:\n%s", tt.body, tt.notBody, body)
			}
		})
	}
}

func TestLatestWorkflowsNeedsAReleaseThatReadsIt(t *testing.T) {
	f := onboarded(t, "v0.14.1")
	o := opts(onboard.LastNumbered)
	o.LatestWorkflows = true
	if _, err := Run(context.Background(), f, catalog(t), o); err == nil || !strings.Contains(err.Error(), "does not know latest") {
		t.Fatalf("err = %v", err)
	}
	if len(f.commits) != 0 {
		t.Error("nothing may be committed")
	}
}

func TestAlreadyUpToDate(t *testing.T) {
	f := onboarded(t, "v0.15.0")
	rep, err := Run(context.Background(), f, catalog(t), opts("v0.15.0"))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Pulls) != 0 || len(f.deleted) != 0 || len(f.commits) != 0 || rep.Opened {
		t.Fatalf("nothing may be written: pulls %v, deleted %v", f.Pulls, f.deleted)
	}
	if len(rep.Steps) != 1 || !strings.Contains(rep.Steps[0].Detail, "already up to date") {
		t.Errorf("steps = %+v", rep.Steps)
	}
}

func TestExistingPullRequest(t *testing.T) {
	f := onboarded(t, "v0.14.1")
	f.branches["harness/upgrade-v0.15.0"] = true
	pr, _ := f.Memory.CreatePullRequest(context.Background(), forge.PullRequest{Head: "harness/upgrade-v0.15.0", Base: "main"})
	rep, err := Run(context.Background(), f, catalog(t), opts("v0.15.0"))
	if err != nil {
		t.Fatal(err)
	}
	if rep.PullURL != pr.URL || rep.Opened || statusOf(rep, "upgrade pull request") != "ok" || len(f.Pulls) != 1 || len(f.deleted) != 0 || !f.branches["harness/upgrade-v0.15.0"] {
		t.Fatalf("report %+v, pulls %d, deleted %v", rep, len(f.Pulls), f.deleted)
	}
}

func TestLeftoverBranch(t *testing.T) {
	tests := []struct {
		name       string
		leftover   bool
		deleteErr  error
		wantStatus string
	}{
		{"left by a failed run", true, nil, "done"},
		{"gone between the check and the delete", false, forge.ErrNotFound, "ok"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := onboarded(t, "v0.14.1")
			f.branches["harness/upgrade-v0.15.0"] = tt.leftover
			f.commits["harness/upgrade-v0.15.0"] = map[string]string{"stale": "x"}
			f.deleteErr = tt.deleteErr
			rep, err := Run(context.Background(), f, catalog(t), opts("v0.15.0"))
			if err != nil {
				t.Fatal(err)
			}
			if tt.deleteErr != nil {
				f.branches["harness/upgrade-v0.15.0"] = false
			}
			if len(f.Pulls) != 1 || statusOf(rep, "branch harness/upgrade-v0.15.0") != tt.wantStatus {
				t.Fatalf("pulls %d, steps %+v", len(f.Pulls), rep.Steps)
			}
			if _, stale := f.commits["harness/upgrade-v0.15.0"]["stale"]; stale {
				t.Error("the stale commit must be gone")
			}
		})
	}
}

func TestDeleteFailureStops(t *testing.T) {
	f := onboarded(t, "v0.14.1")
	f.deleteErr = errors.New("403 forbidden")
	rep, err := Run(context.Background(), f, catalog(t), opts("v0.15.0"))
	if err == nil || !strings.Contains(err.Error(), "403 forbidden") || rep.Opened || len(f.Pulls) != 0 {
		t.Fatalf("err %v, opened %t", err, rep.Opened)
	}
}

func TestPullRequestRefused(t *testing.T) {
	f := onboarded(t, "v0.14.1")
	f.prErr = errors.New("403 no pull requests")
	rep, err := Run(context.Background(), f, catalog(t), opts("v0.15.0"))
	if err == nil || !strings.Contains(err.Error(), "403 no pull requests") || rep.Opened {
		t.Fatalf("err %v, opened %t", err, rep.Opened)
	}
}

func TestDryRun(t *testing.T) {
	tests := []struct {
		name     string
		leftover bool
		want     string
	}{
		{"no leftover", false, "would create it"},
		{"leftover", true, "would delete the leftover branch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := onboarded(t, "v0.14.1")
			f.branches["harness/upgrade-v0.16.0"] = tt.leftover
			o := opts("v0.16.0")
			o.DryRun = true
			rep, err := Run(context.Background(), f, catalog(t), o)
			if err != nil {
				t.Fatal(err)
			}
			if len(f.Pulls) != 0 || len(f.deleted) != 0 || len(f.commits) != 0 || rep.Opened {
				t.Fatal("a dry run writes nothing")
			}
			if statusOf(rep, "pinned versions") != "done" || statusOf(rep, "files") != "dry-run" ||
				!strings.Contains(detailOf(rep, "files"), ".gitea/workflows/harness.yaml") ||
				!strings.Contains(detailOf(rep, "workflow versions"), "feature: 3 → latest") ||
				!strings.Contains(detailOf(rep, "branch harness/upgrade-v0.16.0"), tt.want) {
				t.Errorf("steps = %+v", rep.Steps)
			}
		})
	}
}

func TestRefusals(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(f *fakeAdmin)
		tag     string
		wantErr string
	}{
		{"not onboarded", func(f *fakeAdmin) { delete(f.files, ProjectFile) }, "v0.15.0", "harness onboard"},
		{"retired version", func(f *fakeAdmin) {
			f.files[ProjectFile] = strings.Replace(customProject, "feature: 3", "feature: 1", 1)
		}, "v0.15.0", "feature@1 is not in the catalog"},
		{"does not parse", func(f *fakeAdmin) { f.files[ProjectFile] = "workflows: [" }, "v0.15.0", ProjectFile},
		{"before install mode", func(*fakeAdmin) {}, "v0.13.0", "is too old"},
		{"not a release", func(*fakeAdmin) {}, "main", "not a release"},
		{"the checksum cannot be read", func(*fakeAdmin) {}, "v0.17.0", "404"},
		{"downgrade", func(f *fakeAdmin) {
			f.files[".gitea/workflows/agents.yaml"] = imageModeAgents("v0.16.0")
		}, "v0.15.0", "downgrade"},
		{"downgrade of an install-mode repository", func(f *fakeAdmin) {
			f.files[".gitea/workflows/agents.yaml"] = installModeAgents("v0.16.0")
		}, "v0.15.0", "downgrade"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := onboarded(t, "v0.14.1")
			f.files[".gitea/workflows/agents.yaml"] = imageModeAgents("v0.13.0-go")
			tt.setup(f)
			o := opts(tt.tag)
			o.Sums = fakeSums{missing: map[string]bool{"v0.17.0": true}}
			_, err := Run(context.Background(), f, catalog(t), o)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if len(f.Pulls) != 0 || len(f.deleted) != 0 || len(f.commits) != 0 {
				t.Error("a refused upgrade changes nothing")
			}
		})
	}
}

func TestRelease(t *testing.T) {
	tests := []struct {
		tag string
		ok  bool
		v   [3]int
	}{
		{"v0.15.0", true, [3]int{0, 15, 0}},
		{"v0.14.1-go", true, [3]int{0, 14, 1}},
		{"main", false, [3]int{}},
		{"dev-x", false, [3]int{}},
		{"v0.14.1-rc1", false, [3]int{}},
		{"", false, [3]int{}},
	}
	for _, tt := range tests {
		v, ok := release(tt.tag)
		if ok != tt.ok || (ok && v != tt.v) {
			t.Errorf("release(%q) = %v, %t", tt.tag, v, ok)
		}
	}
}

func TestFollowLatestRefusesWhatItCannotEdit(t *testing.T) {
	f := onboarded(t, "v0.14.1")
	f.files[ProjectFile] = "limits:\n  review_rounds: &n 3\nworkflows:\n  default: feature\n  enabled: {feature: *n}\nchecks: []\n"
	if _, err := Run(context.Background(), f, catalog(t), opts("v0.16.0")); err == nil || !strings.Contains(err.Error(), "set it by hand") {
		t.Fatalf("err = %v", err)
	}
}

func TestPinnedVersions(t *testing.T) {
	tests := []struct {
		name       string
		issues     func(m *forge.Memory)
		listErr    error
		dryRun     bool
		engine     string
		wantErr    []string // all in the error; none means the upgrade proceeds
		wantDetail []string // all in the step's detail
	}{
		{
			name:       "no open ticket",
			issues:     func(*forge.Memory) {},
			wantDetail: []string{"no open ticket is pinned"},
		},
		{
			name: "every pinned version is kept",
			issues: func(m *forge.Memory) {
				m.AddIssue(1, true, "workflow/feature@3", "status/todo")
				m.AddIssue(2, true, "workflow/bug@1")
				m.AddIssue(3, true, "workflow/feature") // not pinned yet: reconcile pins it to a version the catalog has
			},
			wantDetail: []string{"bug@1, feature@3"},
		},
		{
			name: "closed tickets do not count",
			issues: func(m *forge.Memory) {
				m.AddIssue(1, false, "workflow/feature@1")
			},
			wantDetail: []string{"no open ticket is pinned"},
		},
		{
			name: "a dropped version stops the upgrade",
			issues: func(m *forge.Memory) {
				m.AddIssue(7, true, "workflow/feature@2", "status/in-progress")
				m.AddIssue(4, true, "workflow/feature@3")
				m.AddIssue(5, true, "workflow/bug@9")
			},
			wantErr:    []string{"v0.15.0 drops", "homelab/cqrs#5 (workflow/bug@9)", "homelab/cqrs#7 (workflow/feature@2)", "/ai migrate"},
			wantDetail: []string{"2 open ticket(s)", "homelab/cqrs#5 (workflow/bug@9), homelab/cqrs#7"},
		},
		{
			name:    "a dropped version stops a dry run too",
			dryRun:  true,
			issues:  func(m *forge.Memory) { m.AddIssue(7, true, "workflow/feature@2") },
			wantErr: []string{"homelab/cqrs#7 (workflow/feature@2)"},
		},
		{
			name:       "unreadable tickets stop the upgrade",
			issues:     func(*forge.Memory) {},
			listErr:    errors.New("boom"),
			wantErr:    []string{"read the open tickets of homelab/cqrs", "boom"},
			wantDetail: []string{"cannot read the open tickets"},
		},
		{
			name:       "another engine's catalog is named",
			issues:     func(*forge.Memory) {},
			engine:     "v0.16.0",
			wantDetail: []string{"catalog of engine v0.16.0, not of v0.15.0"},
		},
		{
			name:       "the engine of the target release adds no note",
			issues:     func(*forge.Memory) {},
			engine:     "v0.15.0",
			wantDetail: []string{"no open ticket is pinned"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := onboarded(t, "v0.14.1")
			tt.issues(f.Memory)
			f.listErr = tt.listErr
			o := opts("v0.15.0")
			o.DryRun, o.EngineVersion = tt.dryRun, tt.engine
			rep, err := Run(context.Background(), f, catalog(t), o)
			detail := detailOf(rep, "pinned versions")
			for _, s := range tt.wantDetail {
				if !strings.Contains(detail, s) {
					t.Errorf("detail %q misses %q", detail, s)
				}
			}
			if tt.engine == "v0.15.0" && strings.Contains(detail, "catalog of engine") {
				t.Errorf("detail %q names the engine although it is the target release", detail)
			}
			if len(tt.wantErr) == 0 {
				if err != nil {
					t.Fatal(err)
				}
				if statusOf(rep, "pinned versions") != "done" {
					t.Errorf("steps = %+v", rep.Steps)
				}
				return
			}
			if err == nil {
				t.Fatal("the upgrade must stop")
			}
			for _, s := range tt.wantErr {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("error %q misses %q", err, s)
				}
			}
			if statusOf(rep, "pinned versions") != "failed" {
				t.Errorf("steps = %+v", rep.Steps)
			}
			if len(f.Pulls) != 0 || len(f.deleted) != 0 || len(f.commits) != 0 || rep.Opened {
				t.Error("a refused upgrade changes nothing")
			}
		})
	}
}

func TestAlreadyUpToDateSkipsThePinnedCheck(t *testing.T) {
	f := onboarded(t, "v0.15.0")
	f.AddIssue(1, true, "workflow/feature@2") // already stranded; this upgrade changes nothing
	if _, err := Run(context.Background(), f, catalog(t), opts("v0.15.0")); err != nil {
		t.Fatal(err)
	}
}

// An upgrade re-renders agents.yaml from the repository's own project.yaml, so a repository that
// chose api_key keeps its secret, and one that said nothing stays on the subscription token.
func TestUpgradeKeepsTheClaudeCredentialOfTheRepository(t *testing.T) {
	tests := []struct {
		name, auth string
		want, not  string
	}{
		{"api_key", "api_key", "      ANTHROPIC_API_KEY: ${{ secrets.ANTHROPIC_API_KEY }}\n", "CLAUDE_CODE_OAUTH_TOKEN"},
		{"oauth_token", "oauth_token", "      CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n", "ANTHROPIC_API_KEY"},
		{"no claude setting", "", "      CLAUDE_CODE_OAUTH_TOKEN: ${{ secrets.CLAUDE_CODE_OAUTH_TOKEN }}\n", "ANTHROPIC_API_KEY"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := onboardedWithClaude(t, "v0.14.1", tc.auth)
			if _, err := Run(context.Background(), f, catalog(t), opts("v0.15.0")); err != nil {
				t.Fatal(err)
			}
			got := f.commits["harness/upgrade-v0.15.0"][".gitea/workflows/agents.yaml"]
			if !strings.Contains(got, tc.want) || strings.Contains(got, tc.not) {
				t.Errorf("agents.yaml must pass %q and not %s:\n%s", tc.want, tc.not, got)
			}
			if _, ok := f.commits["harness/upgrade-v0.15.0"][ProjectFile]; ok {
				t.Error("project.yaml is the repository's own and must not be written")
			}
		})
	}
}

func TestUpgradeOfAnAPIKeyRepositoryAtTheTargetVersionChangesNothing(t *testing.T) {
	f := onboardedWithClaude(t, "v0.15.0", "api_key")
	rep, err := Run(context.Background(), f, catalog(t), opts("v0.15.0"))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.commits) != 0 || rep.Opened || !strings.Contains(rep.Steps[0].Detail, "already up to date") {
		t.Fatalf("an up-to-date api_key repository must stay as it is: commits %v, steps %+v", f.commits, rep.Steps)
	}
}

func TestUpgradeRefusesAnUnknownClaudeMode(t *testing.T) {
	f := onboarded(t, "v0.14.1")
	f.files[ProjectFile] = customProject + "\nclaude:\n  auth: bedrock\n"
	if _, err := Run(context.Background(), f, catalog(t), opts("v0.15.0")); err == nil || !strings.Contains(err.Error(), "claude.auth") {
		t.Fatalf("Run = %v, want a refusal naming claude.auth", err)
	}
}

func proposal(tag string) Options {
	o := opts(tag)
	o.Propose = true
	return o
}

func openHeads(f *fakeAdmin) string {
	var heads []string
	for _, p := range f.Pulls {
		if p.Open {
			heads = append(heads, p.Head)
		}
	}
	return strings.Join(heads, " ")
}

// The scheduled job of a repository: one proposal at a time, a closed one is a refusal of that release,
// and the next release is proposed.
func TestProposeUpgrades(t *testing.T) {
	ctx := context.Background()
	f := onboarded(t, "v0.16.0")
	run := func(tag string) Report {
		t.Helper()
		rep, err := Run(ctx, f, catalog(t), proposal(tag))
		if err != nil {
			t.Fatal(err)
		}
		return rep
	}

	if rep := run("v0.17.0"); !rep.Opened || !strings.Contains(f.Pulls[0].Body, "close it to decline this release") {
		t.Fatalf("the first run opens the proposal and says how to answer: %+v", rep)
	}
	if rep := run("v0.17.0"); rep.Opened || len(f.Pulls) != 1 {
		t.Fatalf("a second run changes nothing: %+v", rep)
	}

	byHand, _ := f.CreatePullRequest(ctx, forge.PullRequest{Head: BranchPrefix + "v0.16.5", Base: "main"})
	for i := range f.Pulls {
		if f.Pulls[i].Number == byHand.Number {
			f.Pulls[i].Author = "alice"
		}
	}
	_, _ = f.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/12-x", Base: "main"})
	run("v0.18.0")
	if got := openHeads(f); got != "harness/upgrade-v0.16.5 ai/12-x harness/upgrade-v0.18.0" {
		t.Fatalf("open: %s; only the bot's older proposal is replaced", got)
	}
	notes, _ := f.ListComments(ctx, f.Pulls[0].Number)
	if len(notes) != 1 || !strings.Contains(notes[0].Body, "`v0.18.0`") {
		t.Errorf("the replaced proposal must name the new one: %+v", notes)
	}
	if !f.branches["harness/upgrade-v0.17.0"] {
		t.Error("the replaced proposal's branch must stay")
	}

	pr, _ := f.FindPullRequest(ctx, "harness/upgrade-v0.18.0")
	if err := f.ClosePullRequest(ctx, pr.Number); err != nil {
		t.Fatal(err)
	}
	if rep := run("v0.18.0"); rep.Opened || !strings.Contains(detailOf(rep, "upgrade"), "declines v0.18.0") {
		t.Errorf("a closed proposal is not opened again: %+v", rep.Steps)
	}
	if rep := run("v0.19.0"); !rep.Opened {
		t.Errorf("the next release is proposed: %+v", rep.Steps)
	}
	// By hand, the same command still opens a pull request for a declined release.
	if rep, err := Run(ctx, f, catalog(t), opts("v0.18.0")); err != nil || !rep.Opened {
		t.Errorf("by hand: %+v, %v", rep, err)
	}
}

func TestProposeUpgradesStops(t *testing.T) {
	t.Run("upgrades: off", func(t *testing.T) {
		f := onboarded(t, "v0.16.0")
		f.files[ProjectFile] += "\nupgrades: off\n"
		rep, err := Run(context.Background(), f, catalog(t), proposal("v0.17.0"))
		if err != nil || len(f.Pulls) != 0 || !strings.Contains(detailOf(rep, "upgrade"), "upgrades: off") {
			t.Fatalf("%+v, %v", rep, err)
		}
		if rep, err := Run(context.Background(), f, catalog(t), opts("v0.17.0")); err != nil || !rep.Opened {
			t.Errorf("an upgrade by hand still works: %+v, %v", rep, err)
		}
	})
}

// #755 EC-5, TD-6: the harness's own repository is the one at HarnessURL, whatever the case and a
// trailing slash.
func TestIsHarness(t *testing.T) {
	const server = "https://git.cbx95.kitesize.fr"
	tests := []struct {
		name, server, repo string
		want               bool
	}{
		{"the harness", server, "homelab/ai-harness", true},
		{"a trailing slash", server + "/", "homelab/ai-harness", true},
		{"another case", "https://GIT.cbx95.kitesize.fr", "Homelab/AI-harness", true},
		{"another host", "https://github.com", "homelab/ai-harness", false},
		{"another scheme", "http://git.cbx95.kitesize.fr", "homelab/ai-harness", false},
		{"another owner", server, "dev/ai-harness", false},
		{"another repository", server, "homelab/cqrs", false},
		{"nothing", "", "", false},
	}
	for _, tt := range tests {
		if got := IsHarness(tt.server, tt.repo); got != tt.want {
			t.Errorf("%s: IsHarness(%q, %q) = %t, want %t", tt.name, tt.server, tt.repo, got, tt.want)
		}
	}
}
