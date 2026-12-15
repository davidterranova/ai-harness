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
func (f *fakeAdmin) FileContent(_ context.Context, branch, path string) (string, string, error) {
	if branch != "main" && !f.branches[branch] {
		return "", "", forge.ErrNotFound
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
func (f *fakeAdmin) CommitFiles(_ context.Context, _, branch, _ string, files map[string]string) (bool, error) {
	if f.branches[branch] {
		return false, errors.New("branch already exists")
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

// onboarded is a repository onboarded with the given image tag, whose project.yaml is customProject.
func onboarded(t *testing.T, tag, toolchain string) *fakeAdmin {
	t.Helper()
	return onboardedWithClaude(t, tag, toolchain, "")
}

// onboardedWithClaude is onboarded with a Claude credential mode: its agents.yaml passes that
// mode's secret and its project.yaml says claude.auth (nothing, for the empty mode).
func onboardedWithClaude(t *testing.T, tag, toolchain, auth string) *fakeAdmin {
	t.Helper()
	m := forge.NewMemory(workflow.ExclusiveScopes)
	proj := project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 3, "bug": 1}, Claude: project.ClaudeSettings{Auth: auth}}
	files, err := onboard.Render(m, catalog(t), proj, onboard.Options{Bot: "ai-bot", ImageTag: tag, Toolchain: toolchain}, "main")
	if err != nil {
		t.Fatal(err)
	}
	files[ProjectFile] = customProject
	if auth != "" {
		files[ProjectFile] += "\nclaude:\n  auth: " + auth + "\n"
	}
	return &fakeAdmin{Memory: m, t: t, files: files, branches: map[string]bool{}, commits: map[string]map[string]string{}}
}

func opts(tag string) Options { return Options{Bot: "ai-bot", ImageTag: tag} }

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
	f := onboarded(t, "v0.9.0", "go")
	f.files[".gitea/workflows/harness.yaml"] = "runs-on: arm64\nGITEA_URL: x\n" // hand edits and old names
	delete(f.files, ".gitea/ISSUE_TEMPLATE/bug.md")
	f.files[".gitea/ISSUE_TEMPLATE/old.md"] = "not enabled"

	rep, err := Run(context.Background(), f, catalog(t), opts("v0.10.0"))
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Opened || rep.PullURL == "" || len(f.Pulls) != 1 || f.Pulls[0].Head != "harness/upgrade-v0.10.0" || f.Pulls[0].Base != "main" {
		t.Fatalf("pulls %+v, report %+v", f.Pulls, rep)
	}
	files := f.commits["harness/upgrade-v0.10.0"]
	if !strings.Contains(files[".gitea/workflows/agents.yaml"], onboard.Image+":v0.10.0-go") || !strings.Contains(files[".gitea/workflows/harness.yaml"], onboard.Image+":v0.10.0\n") {
		t.Errorf("both workflows must pin v0.10.0, agents on the go variant: %v", files)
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
		onboard.Options{Bot: "ai-bot", ImageTag: "v0.10.0", Toolchain: "go"}, "main")
	if err != nil {
		t.Fatal(err)
	}
	for p, c := range files {
		if want[p] != c {
			t.Errorf("%s differs from what onboarding renders", p)
		}
	}
	body := f.Pulls[0].Body
	for _, s := range []string{"`v0.9.0-go`", "`v0.10.0-go`", "`.gitea/workflows/harness.yaml`", "Hand edits in the generated files are overwritten", "releases.md#v0100", "releases.md#v090"} {
		if !strings.Contains(body, s) {
			t.Errorf("body misses %q:\n%s", s, body)
		}
	}
	if strings.Contains(body, "→") {
		t.Error("no version was raised")
	}
	if len(f.deleted) != 1 || f.deleted[0] != "harness/upgrade-v0.10.0" || statusOf(rep, "branch harness/upgrade-v0.10.0") != "ok" {
		t.Errorf("only the upgrade branch may be deleted: %v", f.deleted)
	}
}

func TestToolchain(t *testing.T) {
	tests := []struct {
		name      string
		setup     func(f *fakeAdmin)
		toolchain string
		want      string
	}{
		{"kept", func(*fakeAdmin) {}, "", onboard.Image + ":v0.10.0-go"},
		{"overridden", func(*fakeAdmin) {}, "base", onboard.Image + ":v0.10.0\n"},
		{"no agents.yaml, go.mod", func(f *fakeAdmin) {
			delete(f.files, ".gitea/workflows/agents.yaml")
			f.files["go.mod"] = "module x\n"
		}, "", onboard.Image + ":v0.10.0-go"},
		{"no agents.yaml, no go.mod", func(f *fakeAdmin) { delete(f.files, ".gitea/workflows/agents.yaml") }, "", onboard.Image + ":v0.10.0\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := onboarded(t, "v0.9.0", "go")
			tt.setup(f)
			o := opts("v0.10.0")
			o.Toolchain = tt.toolchain
			if _, err := Run(context.Background(), f, catalog(t), o); err != nil {
				t.Fatal(err)
			}
			if got := f.commits["harness/upgrade-v0.10.0"][".gitea/workflows/agents.yaml"]; !strings.Contains(got, tt.want) {
				t.Errorf("agents.yaml does not contain %q:\n%s", tt.want, got)
			}
		})
	}
}

func TestLatestWorkflows(t *testing.T) {
	f := onboarded(t, "v0.9.0", "go")
	o := opts("v0.10.0")
	o.LatestWorkflows = true
	if _, err := Run(context.Background(), f, catalog(t), o); err != nil {
		t.Fatal(err)
	}
	files := f.commits["harness/upgrade-v0.10.0"]
	want := strings.Replace(customProject, "feature: 3", "feature: 4", 1)
	if files[ProjectFile] != want {
		t.Errorf("project.yaml:\n%s\nwant only the version changed:\n%s", files[ProjectFile], want)
	}
	wantTemplate, _ := onboard.Render(f, catalog(t), project.Config{DefaultWorkflow: "feature", Enabled: map[string]int{"feature": 4, "bug": 1}},
		onboard.Options{Bot: "ai-bot", ImageTag: "v0.10.0", Toolchain: "go"}, "main")
	if files[".gitea/ISSUE_TEMPLATE/feature.md"] != wantTemplate[".gitea/ISSUE_TEMPLATE/feature.md"] {
		t.Error("the feature issue template is not the one of v4")
	}
	if !strings.Contains(f.Pulls[0].Body, "feature: 3 → 4") {
		t.Errorf("body: %s", f.Pulls[0].Body)
	}
}

func TestLatestWorkflowsNothingToRaiseKeepsProject(t *testing.T) {
	f := onboarded(t, "v0.9.0", "go")
	f.files[ProjectFile] = strings.Replace(customProject, "feature: 3", "feature: 4", 1)
	o := opts("v0.10.0")
	o.LatestWorkflows = true
	if _, err := Run(context.Background(), f, catalog(t), o); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.commits["harness/upgrade-v0.10.0"][ProjectFile]; ok {
		t.Error("project.yaml must not change")
	}
}

func TestAlreadyUpToDate(t *testing.T) {
	f := onboarded(t, "v0.10.0", "go")
	rep, err := Run(context.Background(), f, catalog(t), opts("v0.10.0"))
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
	f := onboarded(t, "v0.9.0", "go")
	f.branches["harness/upgrade-v0.10.0"] = true
	pr, _ := f.Memory.CreatePullRequest(context.Background(), forge.PullRequest{Head: "harness/upgrade-v0.10.0", Base: "main"})
	rep, err := Run(context.Background(), f, catalog(t), opts("v0.10.0"))
	if err != nil {
		t.Fatal(err)
	}
	if rep.PullURL != pr.URL || rep.Opened || statusOf(rep, "upgrade pull request") != "ok" || len(f.Pulls) != 1 || len(f.deleted) != 0 || !f.branches["harness/upgrade-v0.10.0"] {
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
			f := onboarded(t, "v0.9.0", "go")
			f.branches["harness/upgrade-v0.10.0"] = tt.leftover
			f.commits["harness/upgrade-v0.10.0"] = map[string]string{"stale": "x"}
			f.deleteErr = tt.deleteErr
			rep, err := Run(context.Background(), f, catalog(t), opts("v0.10.0"))
			if err != nil {
				t.Fatal(err)
			}
			if tt.deleteErr != nil {
				f.branches["harness/upgrade-v0.10.0"] = false
			}
			if len(f.Pulls) != 1 || statusOf(rep, "branch harness/upgrade-v0.10.0") != tt.wantStatus {
				t.Fatalf("pulls %d, steps %+v", len(f.Pulls), rep.Steps)
			}
			if _, stale := f.commits["harness/upgrade-v0.10.0"]["stale"]; stale {
				t.Error("the stale commit must be gone")
			}
		})
	}
}

func TestDeleteFailureStops(t *testing.T) {
	f := onboarded(t, "v0.9.0", "go")
	f.deleteErr = errors.New("403 forbidden")
	rep, err := Run(context.Background(), f, catalog(t), opts("v0.10.0"))
	if err == nil || !strings.Contains(err.Error(), "403 forbidden") || rep.Opened || len(f.Pulls) != 0 {
		t.Fatalf("err %v, opened %t", err, rep.Opened)
	}
}

func TestPullRequestRefused(t *testing.T) {
	f := onboarded(t, "v0.9.0", "go")
	f.prErr = errors.New("403 no pull requests")
	rep, err := Run(context.Background(), f, catalog(t), opts("v0.10.0"))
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
			f := onboarded(t, "v0.9.0", "go")
			f.branches["harness/upgrade-v0.10.0"] = tt.leftover
			o := opts("v0.10.0")
			o.LatestWorkflows, o.DryRun = true, true
			rep, err := Run(context.Background(), f, catalog(t), o)
			if err != nil {
				t.Fatal(err)
			}
			if len(f.Pulls) != 0 || len(f.deleted) != 0 || len(f.commits) != 0 || rep.Opened {
				t.Fatal("a dry run writes nothing")
			}
			if statusOf(rep, "pinned versions") != "done" || statusOf(rep, "files") != "dry-run" ||
				!strings.Contains(detailOf(rep, "files"), ".gitea/workflows/harness.yaml") ||
				!strings.Contains(detailOf(rep, "workflow versions"), "feature: 3 → 4") ||
				!strings.Contains(detailOf(rep, "branch harness/upgrade-v0.10.0"), tt.want) {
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
		{"not onboarded", func(f *fakeAdmin) { delete(f.files, ProjectFile) }, "v0.10.0", "harness onboard"},
		{"retired version", func(f *fakeAdmin) {
			f.files[ProjectFile] = strings.Replace(customProject, "feature: 3", "feature: 1", 1)
		}, "v0.10.0", "feature@1 is not in the catalog"},
		{"does not parse", func(f *fakeAdmin) { f.files[ProjectFile] = "workflows: [" }, "v0.10.0", ProjectFile},
		{"before multi-arch", func(*fakeAdmin) {}, "v0.8.1", "arm64 only"},
		{"before the forge workflows", func(*fakeAdmin) {}, "v0.9.0", "predates the workflows"},
		{"downgrade", func(f *fakeAdmin) {
			f.files[".gitea/workflows/agents.yaml"] = "      image: " + onboard.Image + ":v0.11.0\n"
		}, "v0.10.0", "downgrade"},
		{"bad toolchain", func(*fakeAdmin) {}, "v0.10.0", "toolchain"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := onboarded(t, "v0.9.0", "go")
			f.files[".gitea/workflows/agents.yaml"] = "      image: " + onboard.Image + ":v0.9.0-go\n"
			tt.setup(f)
			o := opts(tt.tag)
			if tt.name == "bad toolchain" {
				o.Toolchain = "rust"
			}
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

func TestNonReleaseTagIsNotADowngrade(t *testing.T) {
	f := onboarded(t, "v0.10.0", "go")
	if _, err := Run(context.Background(), f, catalog(t), opts("main")); err != nil {
		t.Fatal(err)
	}
	if len(f.Pulls) != 1 {
		t.Fatal("no pull request")
	}
}

func TestRelease(t *testing.T) {
	tests := []struct {
		tag string
		ok  bool
		v   [3]int
	}{
		{"v0.10.0", true, [3]int{0, 10, 0}},
		{"v0.9.0-go", true, [3]int{0, 9, 0}},
		{"main", false, [3]int{}},
		{"dev-x", false, [3]int{}},
		{"v0.9.0-rc1", false, [3]int{}},
		{"", false, [3]int{}},
	}
	for _, tt := range tests {
		v, ok := release(tt.tag)
		if ok != tt.ok || (ok && v != tt.v) {
			t.Errorf("release(%q) = %v, %t", tt.tag, v, ok)
		}
	}
}

func TestRaiseVersionsRefusesWhatItCannotEdit(t *testing.T) {
	f := onboarded(t, "v0.9.0", "go")
	f.files[ProjectFile] = "workflows:\n  default: feature\n  enabled: {feature: 3}\nchecks: []\n"
	o := opts("v0.10.0")
	o.LatestWorkflows = true
	if _, err := Run(context.Background(), f, catalog(t), o); err == nil || !strings.Contains(err.Error(), "raise it by hand") {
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
			wantErr:    []string{"v0.10.0 drops", "homelab/cqrs#5 (workflow/bug@9)", "homelab/cqrs#7 (workflow/feature@2)", "/ai migrate"},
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
			engine:     "v0.11.0",
			wantDetail: []string{"catalog of engine v0.11.0, not of v0.10.0"},
		},
		{
			name:       "the engine of the target release adds no note",
			issues:     func(*forge.Memory) {},
			engine:     "v0.10.0",
			wantDetail: []string{"no open ticket is pinned"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := onboarded(t, "v0.9.0", "go")
			tt.issues(f.Memory)
			f.listErr = tt.listErr
			o := opts("v0.10.0")
			o.DryRun, o.EngineVersion = tt.dryRun, tt.engine
			rep, err := Run(context.Background(), f, catalog(t), o)
			detail := detailOf(rep, "pinned versions")
			for _, s := range tt.wantDetail {
				if !strings.Contains(detail, s) {
					t.Errorf("detail %q misses %q", detail, s)
				}
			}
			if tt.engine == "v0.10.0" && strings.Contains(detail, "catalog of engine") {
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
	f := onboarded(t, "v0.10.0", "go")
	f.AddIssue(1, true, "workflow/feature@2") // already stranded; this upgrade changes nothing
	if _, err := Run(context.Background(), f, catalog(t), opts("v0.10.0")); err != nil {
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
			f := onboardedWithClaude(t, "v0.9.0", "go", tc.auth)
			if _, err := Run(context.Background(), f, catalog(t), opts("v0.10.0")); err != nil {
				t.Fatal(err)
			}
			got := f.commits["harness/upgrade-v0.10.0"][".gitea/workflows/agents.yaml"]
			if !strings.Contains(got, tc.want) || strings.Contains(got, tc.not) {
				t.Errorf("agents.yaml must pass %q and not %s:\n%s", tc.want, tc.not, got)
			}
			if _, ok := f.commits["harness/upgrade-v0.10.0"][ProjectFile]; ok {
				t.Error("project.yaml is the repository's own and must not be written")
			}
		})
	}
}

func TestUpgradeOfAnAPIKeyRepositoryAtTheTargetVersionChangesNothing(t *testing.T) {
	f := onboardedWithClaude(t, "v0.10.0", "go", "api_key")
	rep, err := Run(context.Background(), f, catalog(t), opts("v0.10.0"))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.commits) != 0 || rep.Opened || !strings.Contains(rep.Steps[0].Detail, "already up to date") {
		t.Fatalf("an up-to-date api_key repository must stay as it is: commits %v, steps %+v", f.commits, rep.Steps)
	}
}

func TestUpgradeRefusesAnUnknownClaudeMode(t *testing.T) {
	f := onboarded(t, "v0.9.0", "go")
	f.files[ProjectFile] = customProject + "\nclaude:\n  auth: bedrock\n"
	if _, err := Run(context.Background(), f, catalog(t), opts("v0.10.0")); err == nil || !strings.Contains(err.Error(), "claude.auth") {
		t.Fatalf("Run = %v, want a refusal naming claude.auth", err)
	}
}
