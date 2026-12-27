package onboard

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

type fakeForge struct {
	*forge.Memory
	info        forge.RepoInfo
	perms       map[string]string
	repoSecrets []string
	orgSecrets  []string
	vars        map[string]string
	protected   map[string][]string
	files       map[string]string // on the default branch
	commits     []map[string]string
}

var _ forge.Admin = (*fakeForge)(nil)

func newFake(org bool) *fakeForge {
	return &fakeForge{
		Memory:    forge.NewMemory(workflow.ExclusiveScopes),
		info:      forge.RepoInfo{FullName: "homelab/cqrs", Owner: "homelab", OwnerIsOrg: org, DefaultBranch: "main", Private: true},
		perms:     map[string]string{},
		vars:      map[string]string{},
		protected: map[string][]string{},
		files:     map[string]string{"go.mod": "module x\n"},
	}
}

func (f *fakeForge) RepoInfo(context.Context) (forge.RepoInfo, error) { return f.info, nil }
func (f *fakeForge) CollaboratorPermission(_ context.Context, u string) (string, error) {
	if p, ok := f.perms[u]; ok {
		return p, nil
	}
	return forge.PermissionNone, nil
}
func (f *fakeForge) AddCollaborator(_ context.Context, u, p string) error { f.perms[u] = p; return nil }
func (f *fakeForge) SecretNames(_ context.Context, org bool) ([]string, error) {
	if org {
		return f.orgSecrets, nil
	}
	return f.repoSecrets, nil
}
func (f *fakeForge) Variables(_ context.Context, org bool) (map[string]string, error) {
	if org {
		return map[string]string{}, nil
	}
	out := map[string]string{}
	for k, v := range f.vars {
		out[k] = v
	}
	return out, nil
}
func (f *fakeForge) SetVariable(_ context.Context, n, v string, _ bool) error {
	f.vars[n] = v
	return nil
}
func (f *fakeForge) BranchProtected(_ context.Context, b string) (bool, error) {
	_, ok := f.protected[b]
	return ok, nil
}
func (f *fakeForge) ProtectBranch(_ context.Context, b string, users []string) error {
	f.protected[b] = users
	return nil
}
func (f *fakeForge) FileContent(_ context.Context, _, path string) (string, string, error) {
	if c, ok := f.files[path]; ok {
		return c, "sha", nil
	}
	return "", "", forge.ErrNotFound
}
func (f *fakeForge) CommitFiles(_ context.Context, _, _, _ string, files map[string]string) (bool, error) {
	f.commits = append(f.commits, files)
	return true, nil
}

func (f *fakeForge) DeleteBranch(context.Context, string) error { return forge.ErrNotFound }

func catalog(t *testing.T) workflow.Catalog {
	t.Helper()
	mk := func(v int) workflow.Workflow {
		return workflow.Workflow{Name: "feature", Version: v, Board: "Feature", ClosedState: "done",
			States: []workflow.State{{ID: "todo", Label: "status/todo", Column: "Todo"}, {ID: "done", Label: "status/done", Column: "Done"}}}
	}
	cat, err := workflow.NewCatalog(mk(1), mk(3), mk(2))
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// testSums is the digest the fake release has.
const testSums = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// fakeSums is a release host: it serves the checksum digest of the versions it has.
type fakeSums struct {
	sums  map[string]string
	err   error
	asked []string
}

func (f *fakeSums) SumsSHA256(_ context.Context, version string) (string, error) {
	f.asked = append(f.asked, version)
	if f.err != nil {
		return "", f.err
	}
	if s, ok := f.sums[version]; ok {
		return s, nil
	}
	return "", fmt.Errorf("GET https://dl.test/%s/harness_%s_checksums.txt: 404 Not Found", version, version)
}

func opts() Options {
	return Options{Bot: "ai-bot", Workflows: []string{"feature"}, Version: "v0.14.1",
		Sums:   &fakeSums{sums: map[string]string{"v0.14.1": testSums}},
		Checks: []string{`test -z "$(gofmt -l .)"`, "go test -tags=unit ./..."}}
}

// rendering is opts() for a call of Render, which takes the checksum Run has already read.
func rendering() Options {
	o := opts()
	o.SumsSHA256 = testSums
	return o
}

func statusOf(rep Report, name string) string {
	for _, s := range rep.Steps {
		if s.Name == name {
			return s.Status
		}
	}
	return "missing"
}

func TestFirstOnboardingThenNothingToDo(t *testing.T) {
	ctx := context.Background()
	f := newFake(true)
	f.orgSecrets = []string{"CLAUDE_CODE_OAUTH_TOKEN"}
	rep, err := Run(ctx, f, catalog(t), opts(), "davidterranova")
	if err != nil {
		t.Fatal(err)
	}
	if f.perms["ai-bot"] != "write" || f.vars["HARNESS_BOT_LOGIN"] != "ai-bot" || f.vars["HARNESS_ALLOWED_USERS"] != "davidterranova" {
		t.Fatalf("perms %v, vars %v", f.perms, f.vars)
	}
	if users := f.protected["main"]; len(users) != 1 || users[0] != "davidterranova" {
		t.Fatalf("an organisation's repo is protected for the operator: %v", f.protected)
	}
	if statusOf(rep, "secret AI_BOT_TOKEN") != "todo" || statusOf(rep, "secret CLAUDE_CODE_OAUTH_TOKEN") != "ok" || !rep.Pending() {
		t.Fatalf("steps = %+v", rep.Steps)
	}
	if len(f.Pulls) != 1 || f.Pulls[0].Head != OnboardingBranch || rep.PullURL == "" {
		t.Fatalf("pulls = %+v", f.Pulls)
	}
	files := f.commits[0]
	for _, p := range []string{".gitea/workflows/harness.yaml", ".gitea/workflows/agents.yaml", ".ai-harness/project.yaml", ".gitea/ISSUE_TEMPLATE/feature.md"} {
		if files[p] == "" {
			t.Errorf("missing %s", p)
		}
	}
	for _, p := range []string{".gitea/workflows/agents.yaml", ".gitea/workflows/harness.yaml"} {
		if !strings.Contains(files[p], "HARNESS_VERSION: v0.14.1\n") || !strings.Contains(files[p], "HARNESS_SHA256SUMS: "+testSums+" ") || !strings.Contains(files[p], "runs-on: ubuntu-latest\n") {
			t.Errorf("%s installs v0.14.1 pinned to %s and runs on the default runner:\n%s", p, testSums, files[p])
		}
	}
	if !strings.Contains(files[".gitea/workflows/agents.yaml"], "pull_request_review_comment:\n    types: [created]\n") {
		t.Error("the agents workflow does not start on a created line comment")
	}
	labels, _ := f.ListLabels(ctx)
	boards, _ := f.ListBoards(ctx)
	if len(labels) == 0 || len(boards) != 1 || boards[0].Title != "Feature" {
		t.Fatalf("labels %d, boards %+v", len(labels), boards)
	}

	// The operator adds the missing secret and runs it again: everything is in place.
	f.orgSecrets = append(f.orgSecrets, "AI_BOT_TOKEN")
	rep, err = Run(ctx, f, catalog(t), opts(), "davidterranova")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range rep.Steps {
		if s.Status != "ok" && s.Name != "labels and boards" {
			t.Errorf("second run changed %s: %s %s", s.Name, s.Status, s.Detail)
		}
	}
	if rep.Pending() || len(f.Pulls) != 1 || len(f.commits) != 1 {
		t.Fatalf("pending %t, pulls %d, commits %d", rep.Pending(), len(f.Pulls), len(f.commits))
	}
}

func TestUserRepositoryIsProtectedForItsOwner(t *testing.T) {
	f := newFake(false)
	f.info.Owner, f.info.FullName = "alice", "alice/tool"
	if _, err := Run(context.Background(), f, catalog(t), opts(), "davidterranova"); err != nil {
		t.Fatal(err)
	}
	if users := f.protected["main"]; len(users) != 1 || users[0] != "alice" {
		t.Fatalf("protected for %v", users)
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	f := newFake(true)
	o := opts()
	o.DryRun = true
	rep, err := Run(context.Background(), f, catalog(t), o, "davidterranova")
	if err != nil {
		t.Fatal(err)
	}
	labels, _ := f.ListLabels(context.Background())
	if len(f.perms) != 0 || len(f.vars) != 0 || len(f.protected) != 0 || len(f.commits) != 0 || len(f.Pulls) != 0 || len(labels) != 0 {
		t.Fatalf("dry run changed something: %+v", f)
	}
	if statusOf(rep, "onboarding pull request") != "dry-run" {
		t.Fatalf("steps = %+v", rep.Steps)
	}
}

func TestRenderedFilesAreValid(t *testing.T) {
	cat := catalog(t)
	o := rendering()
	proj, err := projectConfig(cat, o)
	if err != nil {
		t.Fatal(err)
	}
	files, err := Render(forge.NewMemory(workflow.ExclusiveScopes), cat, proj, o, "trunk")
	if err != nil {
		t.Fatal(err)
	}
	for path, content := range files {
		if strings.HasSuffix(path, ".yaml") {
			var v map[string]any
			if err := yaml.Unmarshal([]byte(content), &v); err != nil {
				t.Errorf("%s is not valid YAML: %v\n%s", path, err, content)
			}
		}
	}
	got, err := project.Decode([]byte(files[".ai-harness/project.yaml"]))
	if err != nil || got.Enabled["feature"] != 3 || len(got.Checks) != 2 || got.Checks[0] != `test -z "$(gofmt -l .)"` {
		t.Fatalf("project.yaml decodes to %+v, %v", got, err)
	}
	h := files[".gitea/workflows/harness.yaml"]
	if !strings.Contains(h, "branches: [trunk]") || !strings.Contains(h, "${{ secrets.AI_BOT_TOKEN }}") {
		t.Fatalf("harness.yaml:\n%s", h)
	}
	if !strings.Contains(h, "  pull_request:\n    types: [closed]\n") || !strings.Contains(h, "harness sync-pull --pull") {
		t.Fatalf("harness.yaml must close the parts merged into a non-default branch:\n%s", h)
	}
	if tmpl := files[".gitea/ISSUE_TEMPLATE/feature.md"]; !strings.Contains(tmpl, "  - workflow/feature\n") || !strings.Contains(tmpl, "starts in Todo on the Feature board") {
		t.Fatalf("issue template:\n%s", tmpl)
	}
	if tmpl := files[".gitea/ISSUE_TEMPLATE/feature.md"]; !strings.Contains(tmpl, "## Done when") || strings.Contains(tmpl, "## What happens") {
		t.Fatalf("a feature template asks for a feature:\n%s", tmpl)
	}
}

func TestUnknownWorkflowIsRejected(t *testing.T) {
	o := opts()
	o.Workflows = []string{"bug"}
	if _, err := Run(context.Background(), newFake(true), catalog(t), o, "x"); err == nil || !strings.Contains(err.Error(), `"bug" is not in the catalog`) {
		t.Fatalf("err = %v", err)
	}
}

func TestVersionsBeforeInstallModeAreRefused(t *testing.T) {
	cases := map[string]string{ // version -> the words of the refusal, empty if accepted
		"v0.9.0": "is too old", "v0.13.0": "is too old", "v0.13.99": "is too old", "v0.14.0": "is too old",
		"v0.14.1": "", "v0.14.2": "", "v0.15.0": "", "v1.0.0": "", "v0.100.0": "",
		"main": "not a release", "dev-feat-x": "not a release", "v0.14.1-go": "not a release", "": "not a release", "v0.14": "not a release",
	}
	for version, want := range cases {
		t.Run(version, func(t *testing.T) {
			err := CheckVersion(version)
			if want == "" {
				if err != nil {
					t.Fatalf("CheckVersion(%q) = %v, want none", version, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("CheckVersion(%q) = %v, want an error containing %q", version, err, want)
			}
		})
	}
}

func TestRunRefusesAVersionBeforeInstallMode(t *testing.T) {
	o := opts()
	o.Version = "v0.13.0"
	_, err := Run(context.Background(), newFake(true), catalog(t), o, "x")
	if err == nil || !strings.Contains(err.Error(), "use "+InstallSince+" or later") {
		t.Fatalf("err = %v", err)
	}
}

func TestBugTemplateAsksForTheBug(t *testing.T) {
	bug := workflow.Workflow{Name: "bug", Version: 1, Board: "Bugs", ClosedState: "done",
		States: []workflow.State{{ID: "triage", Label: "status/triage", Column: "Triage"}, {ID: "done", Label: "status/done", Column: "Done"}}}
	feature := workflow.Workflow{Name: "feature", Version: 1, Board: "Feature", ClosedState: "done",
		States: []workflow.State{{ID: "todo", Label: "status/todo", Column: "Todo"}, {ID: "done", Label: "status/done", Column: "Done"}}}
	cat, err := workflow.NewCatalog(feature, bug)
	if err != nil {
		t.Fatal(err)
	}
	o := rendering()
	o.Workflows = []string{"feature", "bug"}
	proj, err := projectConfig(cat, o)
	if err != nil {
		t.Fatal(err)
	}
	files, err := Render(forge.NewMemory(workflow.ExclusiveScopes), cat, proj, o, "main")
	if err != nil {
		t.Fatal(err)
	}
	tmpl := files[".gitea/ISSUE_TEMPLATE/bug.md"]
	for _, want := range []string{"  - workflow/bug\n", "starts in Triage on the Bugs board", "## What happens", "## How to see it"} {
		if !strings.Contains(tmpl, want) {
			t.Errorf("bug template misses %q:\n%s", want, tmpl)
		}
	}
}

// githubLike is a platform whose CI lives in .github, as GitHub's does.
type githubLike struct{ forge.Platform }

func (githubLike) Kind() string  { return forge.KindGitHub }
func (githubLike) CIDir() string { return ".github" }

func TestRenderFollowsThePlatform(t *testing.T) {
	cat := catalog(t)
	o := rendering()
	proj, err := projectConfig(cat, o)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		platform forge.Platform
		dir      string
		want     []string // in both jobs
		wantNot  []string
	}{
		{
			name: "gitea", platform: forge.NewMemory(workflow.ExclusiveScopes), dir: ".gitea",
			want:    []string{"FORGE_KIND: gitea\n", "FORGE_TOKEN: ${{ secrets.AI_BOT_TOKEN }}"},
			wantNot: []string{"FORGE_APP"},
		},
		{
			name: "github", platform: githubLike{}, dir: ".github",
			want: []string{
				"FORGE_KIND: github\n", "FORGE_APP_ID: ${{ vars.AI_BOT_APP_ID }}", "FORGE_APP_KEY: ${{ secrets.AI_BOT_APP_KEY }}",
			},
			wantNot: []string{"FORGE_TOKEN", "AI_BOT_TOKEN"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files, err := Render(tt.platform, cat, proj, o, "main")
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{"/workflows/harness.yaml", "/workflows/agents.yaml", "/ISSUE_TEMPLATE/feature.md"} {
				if _, ok := files[tt.dir+p]; !ok {
					t.Errorf("no %s%s among %d files", tt.dir, p, len(files))
				}
			}
			for _, job := range []string{"/workflows/harness.yaml", "/workflows/agents.yaml"} {
				content := files[tt.dir+job]
				for _, w := range append([]string{"harness clone --depth "}, tt.want...) {
					if !strings.Contains(content, w) {
						t.Errorf("%s lacks %q:\n%s", job, w, content)
					}
				}
				for _, w := range append([]string{"GITEA_", "base64", "extraHeader"}, tt.wantNot...) {
					if strings.Contains(content, w) {
						t.Errorf("%s has %q:\n%s", job, w, content)
					}
				}
			}
			for _, job := range []string{"/workflows/harness.yaml", "/workflows/agents.yaml"} {
				if !strings.Contains(files[tt.dir+job], "runs-on: ubuntu-latest\n") {
					t.Errorf("%s does not run on the default runner on %s", job, tt.name)
				}
			}
		})
	}
}

func TestOnboardingWithoutBoards(t *testing.T) {
	ctx := context.Background()
	f := newFake(true)
	f.NoBoards = true
	f.orgSecrets = []string{"AI_BOT_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"}
	rep, err := Run(ctx, f, catalog(t), opts(), "davidterranova")
	if err != nil {
		t.Fatal(err)
	}
	var step Step
	for _, s := range rep.Steps {
		if s.Name == "labels and boards" {
			step = s
		}
	}
	if step.Status != "done" || !strings.Contains(step.Detail, "no boards on this platform") {
		t.Fatalf("labels and boards step = %+v", step)
	}
	if labels, _ := f.ListLabels(ctx); len(labels) == 0 {
		t.Error("no labels were created")
	}
	if boards, _ := f.ListBoards(ctx); len(boards) != 0 {
		t.Errorf("boards were created: %v", boards)
	}
}

// githubFake is a GitHub repository to onboarding: its bot is a GitHub App, installed or not, and its
// plan may offer no rulesets.
type githubFake struct {
	*fakeForge
	installed  bool
	noRulesets bool
	// noWorkflows is an installation without Workflows write; workflowErr a failed read of it.
	noWorkflows bool
	workflowErr error
}

func (g *githubFake) Kind() string  { return forge.KindGitHub }
func (g *githubFake) CIDir() string { return ".github" }
func (g *githubFake) CanPushWorkflows(context.Context) (bool, error) {
	switch {
	case !g.installed:
		return false, fmt.Errorf("the App's installation on homelab/cqrs: %w", forge.ErrNotFound)
	case g.workflowErr != nil:
		return false, g.workflowErr
	}
	return !g.noWorkflows, nil
}
func (g *githubFake) CollaboratorPermission(_ context.Context, u string) (string, error) {
	if g.installed {
		return forge.PermissionWrite, nil
	}
	return forge.PermissionNone, nil
}
func (g *githubFake) AddCollaborator(context.Context, string, string) error {
	return fmt.Errorf("%w: install the GitHub App on homelab/cqrs: https://github.com/apps/ai-harness/installations/new", forge.ErrUnsupported)
}
func (g *githubFake) BranchProtected(ctx context.Context, b string) (bool, error) {
	if g.noRulesets { // GitHub refuses even to read the rules on such a plan
		return false, fmt.Errorf("%w: GitHub offers rulesets on this repository only with a paid plan or if it is public", forge.ErrUnsupported)
	}
	return g.fakeForge.BranchProtected(ctx, b)
}
func (g *githubFake) ProtectBranch(ctx context.Context, b string, users []string) error {
	if g.noRulesets {
		return fmt.Errorf("%w: GitHub offers rulesets on this repository only with a paid plan or if it is public", forge.ErrUnsupported)
	}
	return g.fakeForge.ProtectBranch(ctx, b, users)
}

func TestOnboardingAGitHubRepository(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name        string
		installed   bool
		noRulesets  bool
		secrets     []string
		appID       string
		dryRun      bool
		wantStatus  map[string]string
		wantPending bool
	}{
		{
			name: "everything in place", installed: true, appID: "1234",
			secrets: []string{"AI_BOT_APP_KEY", "CLAUDE_CODE_OAUTH_TOKEN"},
			wantStatus: map[string]string{
				"bot access": "ok", "secret AI_BOT_APP_KEY": "ok", "secret HARNESS_DOWNLOAD_TOKEN": "ok",
				"variable AI_BOT_APP_ID": "done", "variable HARNESS_BOT_LOGIN": "done", "branch protection": "done",
			},
		},
		{
			name: "the App not installed, a secret missing", appID: "1234",
			secrets:     []string{"AI_BOT_APP_KEY", "CLAUDE_CODE_OAUTH_TOKEN"},
			wantStatus:  map[string]string{"bot access": "todo", "secret AI_BOT_APP_KEY": "ok", "variable AI_BOT_APP_ID": "done"},
			wantPending: true,
		},
		{
			name: "no App id", installed: true,
			secrets:     []string{"AI_BOT_APP_KEY", "CLAUDE_CODE_OAUTH_TOKEN"},
			wantStatus:  map[string]string{"variable AI_BOT_APP_ID": "todo"},
			wantPending: true,
		},
		{
			name: "no rulesets on the plan, in a dry run: reported, not pending", installed: true, noRulesets: true, appID: "1234", dryRun: true,
			secrets:    []string{"AI_BOT_APP_KEY", "CLAUDE_CODE_OAUTH_TOKEN"},
			wantStatus: map[string]string{"branch protection": "unavailable"},
		},
		{
			name: "no rulesets on the plan: reported, not pending", installed: true, noRulesets: true, appID: "1234",
			secrets:    []string{"AI_BOT_APP_KEY", "CLAUDE_CODE_OAUTH_TOKEN"},
			wantStatus: map[string]string{"branch protection": "unavailable"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &githubFake{fakeForge: newFake(false), installed: tt.installed, noRulesets: tt.noRulesets}
			f.repoSecrets = tt.secrets
			o := opts()
			o.Bot, o.AppID, o.DryRun = "ai-harness[bot]", tt.appID, tt.dryRun
			rep, err := Run(ctx, f, catalog(t), o, "davidterranova")
			if err != nil {
				t.Fatal(err)
			}
			for name, want := range tt.wantStatus {
				if got := statusOf(rep, name); got != want {
					t.Errorf("%s: %s, want %s (steps %+v)", name, got, want, rep.Steps)
				}
			}
			if rep.Pending() != tt.wantPending {
				t.Errorf("pending = %t, want %t", rep.Pending(), tt.wantPending)
			}
			if tt.dryRun {
				return
			}
			if tt.appID != "" && f.vars["AI_BOT_APP_ID"] != tt.appID {
				t.Errorf("AI_BOT_APP_ID = %q", f.vars["AI_BOT_APP_ID"])
			}
			if len(f.commits) != 1 {
				t.Fatalf("commits = %d, want the onboarding pull request", len(f.commits))
			}
			if _, ok := f.commits[0][".github/workflows/agents.yaml"]; !ok {
				t.Errorf("the pull request does not write .github/workflows: %v", keys(f.commits[0]))
			}
		})
	}
}

func TestOnboardingReportsTheWorkflowsPermission(t *testing.T) {
	ctx := context.Background()
	secrets := []string{"AI_BOT_APP_KEY", "CLAUDE_CODE_OAUTH_TOKEN"}
	tests := []struct {
		name        string
		installed   bool
		noWorkflows bool
		err         error
		want        string // status of the step; "missing" for no line
		wantDetail  string
		wantPending bool
	}{
		{name: "granted", installed: true, want: "ok"},
		{name: "missing or read only", installed: true, noWorkflows: true, want: "todo", wantDetail: "/ai apply-ci", wantPending: true},
		{name: "no App key", installed: true, err: fmt.Errorf("%w: needs the GitHub App", forge.ErrUnsupported), want: "unavailable", wantDetail: "not checked"},
		{name: "the read fails", installed: true, err: errors.New("GitHub answered 502"), want: "unavailable", wantDetail: "502"},
		{name: "the App is not installed", want: "missing", wantPending: true}, // pending from the bot access step
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &githubFake{fakeForge: newFake(false), installed: tt.installed, noWorkflows: tt.noWorkflows, workflowErr: tt.err}
			f.repoSecrets = secrets
			o := opts()
			o.Bot, o.AppID = "ai-harness[bot]", "1234"
			rep, err := Run(ctx, f, catalog(t), o, "davidterranova")
			if err != nil {
				t.Fatalf("onboarding failed because of the permission: %v", err)
			}
			if got := statusOf(rep, "workflows permission"); got != tt.want {
				t.Errorf("status = %s, want %s (steps %+v)", got, tt.want, rep.Steps)
			}
			for _, s := range rep.Steps {
				if s.Name == "workflows permission" && !strings.Contains(s.Detail, tt.wantDetail) {
					t.Errorf("detail = %q, want it to mention %q", s.Detail, tt.wantDetail)
				}
				if s.Name == "workflows permission" && tt.want == "todo" && !strings.Contains(s.Detail, "Workflows") {
					t.Errorf("detail = %q, want it to name the permission", s.Detail)
				}
			}
			if rep.Pending() != tt.wantPending {
				t.Errorf("pending = %t, want %t", rep.Pending(), tt.wantPending)
			}
		})
	}
}

func TestOnboardingAGiteaRepositoryReportsNoWorkflowsPermission(t *testing.T) {
	f := newFake(true)
	f.NoWorkflowPush = true // would be a to-do on GitHub
	f.orgSecrets = []string{"AI_BOT_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN"}
	rep, err := Run(context.Background(), f, catalog(t), opts(), "davidterranova")
	if err != nil {
		t.Fatal(err)
	}
	if got := statusOf(rep, "workflows permission"); got != "missing" {
		t.Errorf("a Gitea repository reports the Workflows permission: %s", got)
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// The onboarding writes latest, and numbers for a release whose engine reads nothing else.
func TestProjectFileFollowsTheLatestVersion(t *testing.T) {
	for version, want := range map[string]string{
		"v0.14.1": "    feature: 3\n", LastNumbered: "    feature: 3\n",
		"v0.15.2": "    feature: latest\n", "v0.16.0": "    feature: latest\n", "v1.0.0": "    feature: latest\n",
	} {
		o := rendering()
		o.Version = version
		proj, err := projectConfig(catalog(t), o)
		if err != nil {
			t.Fatal(err)
		}
		files, err := Render(forge.NewMemory(workflow.ExclusiveScopes), catalog(t), proj, o, "main")
		if err != nil {
			t.Fatal(err)
		}
		got := files[".ai-harness/project.yaml"]
		if !strings.Contains(got, want) || strings.Contains(got, "; latest") != strings.Contains(want, "latest") {
			t.Errorf("%s: project.yaml lacks %q, or names latest for a release that does not read it:\n%s", version, want, got)
		}
		cfg, err := project.Decode([]byte(got))
		if err == nil {
			cfg, err = cfg.Resolve(catalog(t))
		}
		if err != nil || cfg.Enabled["feature"] != 3 {
			t.Errorf("%s: the file resolves to %v, %v", version, cfg.Enabled, err)
		}
	}
}
