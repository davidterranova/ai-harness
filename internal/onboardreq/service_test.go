package onboardreq

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const (
	giteaSecret  = "gitea-operator-secret-value"
	githubSecret = "github-operator-secret-value"
	appKey       = "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEAsecretkeymaterial0123456789\nabcdefghijklmnopqrstuvwxyz0123456789ABCD\n-----END RSA PRIVATE KEY-----\n"
	runURL       = "https://git/o/r/actions/runs/77"
	registryFile = "projects/homelab__x.yaml"
	regBranch    = "onboard/homelab__x"
)

// target is the repository to onboard: the files of its default branch, and what onboarding changed.
type target struct {
	*forge.Memory
	infoErr   error
	files     map[string]string // on the default branch
	secrets   []string
	vars      map[string]string
	perms     map[string]string
	protected bool
	commits   []map[string]string
}

var _ forge.Admin = (*target)(nil)

func newTarget() *target {
	m := forge.NewMemory(workflow.ExclusiveScopes)
	m.Bot = "operator"
	return &target{Memory: m, files: map[string]string{"go.mod": "module x\n"}, secrets: []string{"AI_BOT_TOKEN"},
		vars: map[string]string{}, perms: map[string]string{}}
}

func (f *target) RepoInfo(context.Context) (forge.RepoInfo, error) {
	if f.infoErr != nil {
		return forge.RepoInfo{}, f.infoErr
	}
	return forge.RepoInfo{FullName: "homelab/x", Owner: "homelab", OwnerIsOrg: true, DefaultBranch: "main"}, nil
}
func (f *target) CollaboratorPermission(_ context.Context, u string) (string, error) {
	if p, ok := f.perms[u]; ok {
		return p, nil
	}
	return forge.PermissionNone, nil
}
func (f *target) AddCollaborator(_ context.Context, u, p string) error { f.perms[u] = p; return nil }
func (f *target) SecretNames(context.Context, bool) ([]string, error)  { return f.secrets, nil }
func (f *target) Variables(context.Context, bool) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range f.vars {
		out[k] = v
	}
	return out, nil
}
func (f *target) SetVariable(_ context.Context, n, v string, _ bool) error { f.vars[n] = v; return nil }
func (f *target) BranchProtected(context.Context, string) (bool, error)    { return f.protected, nil }
func (f *target) ProtectBranch(context.Context, string, []string) error {
	f.protected = true
	return nil
}
func (f *target) DeleteBranch(context.Context, string) error { return forge.ErrNotFound }
func (f *target) FileContent(_ context.Context, _, path string) (string, string, error) {
	if c, ok := f.files[path]; ok {
		return c, forge.BlobSHA(c), nil
	}
	return "", "", forge.ErrNotFound
}

// CommitFiles reports no change when the default branch already holds every file.
func (f *target) CommitFiles(_ context.Context, _, _, _ string, files map[string]string) (bool, error) {
	same := true
	for p, c := range files {
		if f.files[p] != c {
			same = false
		}
	}
	if same {
		return false, nil
	}
	f.commits = append(f.commits, files)
	return true, nil
}

// untouched reports whether nothing was written to the target.
func (f *target) untouched() bool {
	labels, _ := f.ListLabels(context.Background())
	return len(f.commits) == 0 && len(f.Pulls) == 0 && len(f.vars) == 0 && len(f.perms) == 0 && !f.protected && len(labels) == 0
}

// publisher stands for the git push of the bot: it writes the file on the branch of the forge.
type publisher struct {
	home  *forge.Memory
	calls []string // branch of each call
	err   error
}

func (p *publisher) Publish(_ context.Context, _, branch, _, path, content string) error {
	p.calls = append(p.calls, branch)
	if p.err != nil {
		return p.err
	}
	p.home.SetFile(branch, path, content)
	return nil
}

// targets are the platforms: each opens the same target, and lacks the credentials listed in missing.
type targets struct {
	e       *env
	missing map[string][]string
}

func (f *targets) Missing(platform string) []string { return f.missing[platform] }
func (f *targets) Open(platform, repo string) (forge.Admin, error) {
	f.e.opened = append(f.e.opened, platform+" "+repo)
	return f.e.target, nil
}
func (f *targets) AppID(platform string) string {
	if platform == "github" {
		return "42"
	}
	return ""
}
func (f *targets) Secrets() []string { return []string{giteaSecret, githubSecret, appKey} }

type env struct {
	t       *testing.T
	home    *forge.Memory // ai-harness
	pub     *publisher
	target  *target
	targets *targets
	opened  []string // "<platform> <repo>" of each target opened
	logs    *bytes.Buffer
	svc     *Service
}

// newEnv is ai-harness (o/r) with a request issue #5 for the Gitea repository homelab/x, and dev as
// an allowed user.
func newEnv(t *testing.T) *env {
	t.Helper()
	home := forge.NewMemory(workflow.ExclusiveScopes)
	home.AddIssue(5, true, "harness/ignore")
	e := &env{t: t, home: home, pub: &publisher{home: home}, target: newTarget(), logs: &bytes.Buffer{}}
	if err := home.EditIssueBody(context.Background(), 5, "### platform\ngitea\n### repository\nhomelab/x\n### workflows\nfeature\n"); err != nil {
		t.Fatal(err)
	}
	e.targets = &targets{e: e, missing: map[string][]string{}}
	e.svc = &Service{
		T: home, Publisher: e.pub, Bot: "ai-bot", Catalog: testCatalog(t), Targets: e.targets,
		BotFor:       func(context.Context, forge.Admin) (string, error) { return "ai-bot", nil },
		AllowedUsers: []string{"dev"},
		ImageTag:     "v0.11.0",
		RunURL:       runURL,
		Log:          slog.New(slog.NewTextHandler(e.logs, nil)),
	}
	return e
}

func (e *env) body(body string) {
	e.t.Helper()
	if err := e.home.EditIssueBody(context.Background(), 5, body); err != nil {
		e.t.Fatal(err)
	}
}

// say posts a comment as the author and handles it, and returns the last comment: the reply.
func (e *env) say(author, text string) (reply string, err error) {
	e.t.Helper()
	e.home.AddComment(5, author, text)
	id := int64(5000 + len(e.home.Comments[5]))
	before := len(e.home.Comments[5])
	err = e.svc.Handle(context.Background(), Event{Issue: 5, Comment: id})
	return e.lastSince(before), err
}

// open handles a newly opened request.
func (e *env) open(opener string) (reply string, err error) {
	before := len(e.home.Comments[5])
	err = e.svc.Handle(context.Background(), Event{Issue: 5, Opener: opener})
	return e.lastSince(before), err
}

// lastSince is the last comment, when one was posted after the first count comments.
func (e *env) lastSince(count int) string {
	c := e.home.Comments[5]
	if len(c) <= count {
		return ""
	}
	if len(c) != count+1 {
		e.t.Fatalf("%d replies, want at most one: %q", len(c)-count, c[count:])
	}
	return c[count]
}

func (e *env) openPulls() int {
	n := 0
	for _, pr := range e.home.Pulls {
		if pr.Open {
			n++
		}
	}
	return n
}

func contains(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(text, w) {
			t.Errorf("missing %q in:\n%s", w, text)
		}
	}
}

func notContains(t *testing.T, text string, nots ...string) {
	t.Helper()
	for _, n := range nots {
		if strings.Contains(text, n) {
			t.Errorf("unexpected %q in:\n%s", n, text)
		}
	}
}

func TestNewRequestGetsADryRunReport(t *testing.T) {
	e := newEnv(t)
	reply, err := e.open("dev")
	if err != nil {
		t.Fatal(err)
	}
	// The report lists each step, the todo ones with their detail; the target is untouched.
	contains(t, reply, "@dev", runURL, "### Dry run", "`[todo]` **secret CLAUDE_CODE_OAUTH_TOKEN**: missing:", "### Still to do", "Nothing changed")
	if !e.target.untouched() {
		t.Fatalf("a dry run changed the target: %+v", e.target)
	}
	if len(e.pub.calls) != 0 || e.openPulls() != 0 {
		t.Fatal("a dry run touched ai-harness")
	}
}

func TestDryRunCommand(t *testing.T) {
	e := newEnv(t)
	reply, err := e.say("dev", "/onboard dry-run")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "@dev", "`/onboard dry-run` on `homelab/x`", "### Dry run")
	notContains(t, reply, "### Apply")
	if !e.target.untouched() {
		t.Fatal("a dry run changed the target")
	}
}

func TestApplyReportsDryRunThenApplyAndOpensBothPullRequests(t *testing.T) {
	e := newEnv(t)
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "@dev", runURL, "### Dry run", "### Apply", "Onboarding pull request: https://git/pulls/900",
		"### Still to do", "CLAUDE_CODE_OAUTH_TOKEN", "### Registry", "Opened https://git/pulls/900")
	if strings.Index(reply, "### Dry run") > strings.Index(reply, "### Apply") {
		t.Error("the dry run must come first")
	}
	// The onboarding pull request opened although a secret is missing (FR-10).
	if len(e.target.Pulls) != 1 || e.target.Pulls[0].Head != "harness/onboarding" {
		t.Fatalf("target pulls = %+v", e.target.Pulls)
	}
	if e.target.perms["ai-bot"] != "write" || e.target.vars["HARNESS_BOT_LOGIN"] != "ai-bot" {
		t.Fatalf("not applied: perms %v vars %v", e.target.perms, e.target.vars)
	}
	// The registry pull request: made by the bot, from the branch, with the onboarding's content.
	if len(e.home.Pulls) != 1 {
		t.Fatalf("home pulls = %+v", e.home.Pulls)
	}
	pr := e.home.Pulls[0]
	if pr.Author != "ai-bot" || pr.Head != regBranch || pr.Base != "main" || !strings.Contains(pr.Body, "#5") {
		t.Fatalf("registry pull request = %+v", pr)
	}
	want := "# Onboarded by `harness onboard` (docs/onboarding.md). One file per onboarded repository.\n" +
		"repository: homelab/x\nonboarded: " + time.Now().UTC().Format("2006-01-02") + "\n" +
		"image: git.cbx95.kitesize.fr/ai-bot/harness-runner:v0.11.0-go\nworkflows:\n  feature: 3\n" +
		"maintainers: [operator]\nallowed_users: [operator]\nonboarding_pull_request: https://git/pulls/900\n"
	if got := e.home.Files[regBranch][registryFile]; got != want {
		t.Fatalf("registry file =\n%s\nwant\n%s", got, want)
	}
}

func TestTheTargetIsOpenedOnItsPlatform(t *testing.T) {
	for _, platform := range []string{"gitea", "github"} {
		t.Run(platform, func(t *testing.T) {
			e := newEnv(t)
			e.body("### platform\n" + platform + "\n### repository\nhomelab/x\n")
			if _, err := e.say("dev", "/onboard dry-run"); err != nil {
				t.Fatal(err)
			}
			if len(e.opened) != 1 || e.opened[0] != platform+" homelab/x" {
				t.Fatalf("opened %q", e.opened)
			}
		})
	}
}

func TestMissingCredentialsAreNamedAndNothingRuns(t *testing.T) {
	e := newEnv(t)
	e.targets.missing["github"] = []string{"ONBOARD_GITHUB_APP_KEY", "ONBOARD_GITHUB_APP_ID"}
	e.body("### platform\ngithub\n### repository\nhomelab/x\n")
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "`ONBOARD_GITHUB_APP_KEY`", "`ONBOARD_GITHUB_APP_ID`", "@dev", runURL)
	notContains(t, reply, "ONBOARD_GITEA_TOKEN", giteaSecret, githubSecret)
	if len(e.opened) != 0 || !e.target.untouched() || len(e.pub.calls) != 0 {
		t.Fatal("something reached the target")
	}
	// Another platform's credentials are not needed (the missing ones are per platform).
	e.body("### platform\ngitea\n### repository\nhomelab/x\n")
	if reply, err = e.say("dev", "/onboard dry-run"); err != nil || !strings.Contains(reply, "### Dry run") {
		t.Fatalf("reply %q, err %v", reply, err)
	}
}

func TestWhoMayCommand(t *testing.T) {
	tests := map[string]struct {
		author  string
		allowed bool
	}{
		"an allowed user":               {"dev", true},
		"an allowed user in other case": {"DEV", true},
		"the owner of ai-harness":       {"o", true},
		"someone else":                  {"visitor", false},
		"a user with write access only": {"writer", false},
		"the bot, which never commands": {"ai-bot", false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.home.Permissions["writer"] = forge.PermissionWrite
			reply, err := e.say(tc.author, "/onboard apply")
			if err != nil {
				t.Fatal(err)
			}
			if tc.author == "ai-bot" {
				if reply != "" {
					t.Fatalf("the bot got a reply: %s", reply)
				}
				if len(e.opened) != 0 {
					t.Fatal("the target was opened")
				}
				return
			}
			if tc.allowed {
				contains(t, reply, "### Apply")
				return
			}
			contains(t, reply, "@"+tc.author, "not allowed", runURL)
			// No operator credential is used for a user who is not allowed (AC-12).
			if len(e.opened) != 0 || !e.target.untouched() || len(e.pub.calls) != 0 {
				t.Fatal("a user who is not allowed reached the target")
			}
		})
	}
}

func TestANewRequestFromAUserWhoIsNotAllowed(t *testing.T) {
	e := newEnv(t)
	reply, err := e.open("visitor")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "@visitor", "not allowed")
	if len(e.opened) != 0 {
		t.Fatal("the target was opened")
	}
}

func TestAnAllowedUserCommandsARequestOfSomeoneElse(t *testing.T) {
	e := newEnv(t)
	// The opener is not allowed and got "not allowed" (EC-4); the command of an allowed user runs.
	if _, err := e.open("visitor"); err != nil {
		t.Fatal(err)
	}
	reply, err := e.say("dev", "/onboard dry-run")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "@dev", "### Dry run")
}

func TestInvalidRequestsListEveryProblemAndReachNothing(t *testing.T) {
	tests := map[string]struct {
		body  string
		wants []string
	}{
		"a missing repository and a bad toolchain": {"### platform\ngitea\n### repository\n\n### toolchain\nnode\n",
			[]string{"`repository` is missing", "`toolchain` \"node\""}},
		"an unknown option": {"### platform\ngitea\n### repository\nhomelab/x\n### bot\nmine\n",
			[]string{"`bot` is not an option of the template"}},
		"an old image tag": {"### platform\ngitea\n### repository\nhomelab/x\n### image-tag\nv0.9.0\n",
			[]string{"`image-tag`"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.body(tc.body)
			reply, err := e.say("dev", "/onboard apply")
			if err != nil {
				t.Fatal(err)
			}
			contains(t, reply, append(tc.wants, "@dev")...)
			if len(e.opened) != 0 || !e.target.untouched() {
				t.Fatal("an invalid request reached the target")
			}
		})
	}
}

func TestUnknownCommandListsTheTwoCommands(t *testing.T) {
	e := newEnv(t)
	reply, err := e.say("dev", "/onboard frobnicate")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "`/onboard dry-run`", "`/onboard apply`", "@dev", runURL)
	if len(e.opened) != 0 {
		t.Fatal("the target was opened")
	}
}

func TestEventsThatAreNotOnboardingStartNothing(t *testing.T) {
	tests := map[string]func(*env) (string, error){
		"a comment that is not a command": func(e *env) (string, error) { return e.say("dev", "looks good") },
		"an /ai command":                  func(e *env) (string, error) { return e.say("dev", "/ai ask what?") },
		"the bot's own report":            func(e *env) (string, error) { return e.say("ai-bot", "/onboard apply") },
		"an issue without harness/ignore": func(e *env) (string, error) {
			e.home.AddIssue(6, true)
			_ = e.home.EditIssueBody(context.Background(), 6, "### platform\ngitea\n### repository\nhomelab/x\n")
			e.home.AddComment(6, "dev", "/onboard apply")
			err := e.svc.Handle(context.Background(), Event{Issue: 6, Comment: 6001})
			if n := len(e.home.Comments[6]); n != 1 {
				return "", fmt.Errorf("%d comments on #6, want only the command", n)
			}
			return "", err
		},
		"a new harness/ignore issue that is not a request": func(e *env) (string, error) {
			e.body("## Week 12\n\n- 3 open tickets\n")
			return e.open("ai-bot")
		},
		"a new harness/ignore issue of a visitor that is not a request": func(e *env) (string, error) {
			e.body("just a note\n")
			return e.open("visitor")
		},
	}
	for name, run := range tests {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			reply, err := run(e)
			if err != nil || reply != "" {
				t.Fatalf("reply %q, err %v", reply, err)
			}
			if len(e.opened) != 0 || !e.target.untouched() {
				t.Fatal("the target was reached")
			}
		})
	}
}

func TestADigestIsNotARequest(t *testing.T) {
	e := newEnv(t)
	e.body("## Week of 2026-12-07\n\n### homelab/cqrs\n- 2 open\n")
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "not an onboarding request", "@dev")
	if len(e.opened) != 0 {
		t.Fatal("the target was opened")
	}
}

func TestAiHarnessItselfIsOnboardedByHand(t *testing.T) {
	e := newEnv(t)
	e.body("### platform\ngitea\n### repository\no/r\n")
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "docs/onboarding.md", "by hand")
	if len(e.opened) != 0 || !e.target.untouched() {
		t.Fatal("ai-harness itself was reached")
	}
}

func TestATargetThatFailsFailsTheJobAndTheReplyHoldsTheError(t *testing.T) {
	e := newEnv(t)
	e.target.infoErr = fmt.Errorf("repository homelab/x: %w", forge.ErrNotFound)
	reply, err := e.say("dev", "/onboard apply")
	if !errors.Is(err, forge.ErrNotFound) {
		t.Fatalf("Handle = %v, want the job to fail", err)
	}
	contains(t, reply, "### Failed", "homelab/x", "not found", "@dev", runURL)
	if len(e.pub.calls) != 0 || len(e.home.Pulls) != 0 {
		t.Fatal("a registry pull request was opened for a failed run")
	}
}

func TestAFailureAfterSomeStepsKeepsThem(t *testing.T) {
	e := newEnv(t)
	e.pub.err = errors.New("push refused")
	reply, err := e.say("dev", "/onboard apply")
	if err == nil || !strings.Contains(err.Error(), "push refused") {
		t.Fatalf("Handle = %v", err)
	}
	contains(t, reply, "### Dry run", "### Apply", "Onboarding pull request: https://git/pulls/900", "### Failed", "push refused")
	if len(e.home.Pulls) != 0 {
		t.Fatal("a registry pull request opened although the branch was not written")
	}
}

func TestSecretsNeverAppearInRepliesOrLogs(t *testing.T) {
	leak := func(e *env) {
		// The platform echoes what it received: the token and the key come back in the error.
		e.target.infoErr = fmt.Errorf("401 for token %s and key %s", giteaSecret, appKey)
	}
	tests := map[string]func(*env){
		"an error that carries the secrets":    leak,
		"a failed registry push":               func(e *env) { e.pub.err = fmt.Errorf("remote said: %s", githubSecret) },
		"a request that quotes a secret value": func(e *env) { e.body("### platform\ngitea\n### repository\n" + giteaSecret + "\n") },
		"a dry run":                            func(*env) {},
		"an apply":                             func(e *env) { e.target.vars["HARNESS_ALLOWED_USERS"] = githubSecret },
	}
	for name, setup := range tests {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			setup(e)
			command := "/onboard apply"
			if name == "a dry run" {
				command = "/onboard dry-run"
			}
			_, _ = e.say("dev", command)
			all := strings.Join(e.home.Comments[5], "\n") + e.logs.String()
			notContains(t, all, giteaSecret, githubSecret, "MIIEowIBAAKCAQEAsecretkeymaterial0123456789", "abcdefghijklmnopqrstuvwxyz0123456789ABCD")
			for _, files := range e.home.Files {
				for _, c := range files {
					notContains(t, c, giteaSecret, githubSecret)
				}
			}
			for _, pr := range e.home.Pulls {
				notContains(t, pr.Body, giteaSecret, githubSecret)
			}
		})
	}
}

func TestRerunAfterTheOnboardingPullRequestOpened(t *testing.T) {
	e := newEnv(t)
	if _, err := e.say("dev", "/onboard apply"); err != nil {
		t.Fatal(err)
	}
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	// No second onboarding pull request and no second registry pull request (NFR-5).
	contains(t, reply, "already open: https://git/pulls/900", "already holds this file")
	if len(e.target.Pulls) != 1 || e.openPulls() != 1 || len(e.pub.calls) != 1 {
		t.Fatalf("target pulls %d, open registry pulls %d, publishes %d", len(e.target.Pulls), e.openPulls(), len(e.pub.calls))
	}
}

func TestRerunWithAnEditedBodyUsesItAndUpdatesTheOpenRegistryBranch(t *testing.T) {
	e := newEnv(t)
	if _, err := e.say("dev", "/onboard apply"); err != nil {
		t.Fatal(err)
	}
	e.body("### platform\ngitea\n### repository\nhomelab/x\n### workflows\nfeature\n### allowed-users\nalice\n### maintainers\nalice\n")
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	// The dry run of the second apply shows the edited options (EC-17).
	contains(t, reply, `would set "alice"`, "Updated the branch `onboard/homelab__x` of https://git/pulls/900")
	if e.openPulls() != 1 || len(e.home.Pulls) != 1 || len(e.pub.calls) != 2 {
		t.Fatalf("home pulls %d (open %d), publishes %d", len(e.home.Pulls), e.openPulls(), len(e.pub.calls))
	}
	contains(t, e.home.Files[regBranch][registryFile], "allowed_users: [alice]")
}

func TestRerunAfterTheOnboardingPullRequestWasMerged(t *testing.T) {
	e := newEnv(t)
	if _, err := e.say("dev", "/onboard apply"); err != nil {
		t.Fatal(err)
	}
	// Merged: the files are on the default branch and the pull request is gone.
	e.target.files = e.target.commits[0]
	e.target.files["go.mod"] = "module x\n"
	e.target.Pulls = nil
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "the files are already on main")
	if len(e.target.Pulls) != 0 {
		t.Fatal("a new onboarding pull request was opened")
	}
}

func TestRegistryUpToDateOpensNoPullRequest(t *testing.T) {
	e := newEnv(t)
	if _, err := e.say("dev", "/onboard apply"); err != nil {
		t.Fatal(err)
	}
	// The registry pull request was merged: main holds the file.
	e.home.SetFile("main", registryFile, e.home.Files[regBranch][registryFile])
	e.home.Pulls[0].Open = false
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "is up to date")
	if e.openPulls() != 0 || len(e.pub.calls) != 1 || len(e.home.Pulls) != 1 {
		t.Fatalf("a registry pull request was opened: pulls %+v, publishes %d", e.home.Pulls, len(e.pub.calls))
	}
}

func TestExistingRegistryFileIsMergedNotReplaced(t *testing.T) {
	e := newEnv(t)
	e.home.SetFile("main", registryFile, "# my note\nrepository: homelab/x\nonboarded: 2026-01-05\nimage: old\nupgrade_pull_request: https://git/pulls/4\n")
	if _, err := e.say("dev", "/onboard apply"); err != nil {
		t.Fatal(err)
	}
	got := e.home.Files[regBranch][registryFile]
	if !strings.HasPrefix(got, "# my note\nrepository: homelab/x\nonboarded: 2026-01-05\nimage: git.cbx95.kitesize.fr/ai-bot/harness-runner:v0.11.0-go\nupgrade_pull_request: https://git/pulls/4\n") {
		t.Fatalf("registry file =\n%s", got)
	}
	contains(t, got, "workflows:\n  feature: 3\n", "maintainers: [operator]\n")
}

func TestClosedRegistryPullRequestWithItsBranchLeftBehind(t *testing.T) {
	e := newEnv(t)
	e.home.Pulls = append(e.home.Pulls, forge.PullRequest{Number: 800, Head: regBranch, Base: "main", Open: false})
	e.home.SetFile(regBranch, registryFile, "stale\n")
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "Opened https://git/pulls/901")
	if e.openPulls() != 1 || len(e.pub.calls) != 1 {
		t.Fatalf("open pulls %d, publishes %d", e.openPulls(), len(e.pub.calls))
	}
	if strings.Contains(e.home.Files[regBranch][registryFile], "stale") {
		t.Fatal("the branch was not made again")
	}
}

func TestOnboardingPullRequestOpenButNoRegistryPullRequest(t *testing.T) {
	e := newEnv(t)
	// An earlier run was interrupted after the onboarding pull request opened (EC-16).
	e.target.Pulls = append(e.target.Pulls, forge.PullRequest{Number: 3, Head: "harness/onboarding", Open: true, URL: "https://git/pulls/3"})
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "already open: https://git/pulls/3", "Opened https://git/pulls/900")
	contains(t, e.home.Files[regBranch][registryFile], "onboarding_pull_request: https://git/pulls/3\n")
	if len(e.target.Pulls) != 1 {
		t.Fatal("a second onboarding pull request was opened")
	}
}

// racing is ai-harness where another run opens the registry pull request between this run's lookup
// and its own attempt.
type racing struct {
	*forge.Memory
	finds int
}

func (r *racing) FindPullRequest(ctx context.Context, head string) (forge.PullRequest, error) {
	r.finds++
	if r.finds == 1 {
		return forge.PullRequest{}, forge.ErrNotFound
	}
	return r.Memory.FindPullRequest(ctx, head)
}

func (r *racing) CreatePullRequest(ctx context.Context, pr forge.PullRequest) (forge.PullRequest, error) {
	if _, err := r.Memory.CreatePullRequest(ctx, pr); err != nil { // the other run's
		return forge.PullRequest{}, err
	}
	return forge.PullRequest{}, errors.New("HTTP 409: a pull request already exists for this branch")
}

func TestARunThatLosesTheRaceReportsTheExistingPullRequest(t *testing.T) {
	e := newEnv(t)
	e.svc.T = &racing{Memory: e.home}
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "was opened by another run")
	if e.openPulls() != 1 {
		t.Fatalf("open registry pulls = %d", e.openPulls())
	}
}

func TestEachRunLogsItsFieldsAndOutcome(t *testing.T) {
	e := newEnv(t)
	if _, err := e.say("dev", "/onboard apply"); err != nil {
		t.Fatal(err)
	}
	contains(t, e.logs.String(), "issue=5", "repo=homelab/x", "platform=gitea", "command=apply", "author=dev", "outcome=applied")
}

func TestRedact(t *testing.T) {
	got := redact("a secret-token-value-123 b "+appKey, "secret-token-value-123", "", appKey)
	notContains(t, got, "secret-token-value-123", "secretkeymaterial")
	contains(t, got, "[redacted]", " b ")
}
