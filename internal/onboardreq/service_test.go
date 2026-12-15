package onboardreq

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const (
	giteaSecret  = "gitea-operator-secret-value"
	githubSecret = "github-operator-secret-value"
	appKey       = "-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEAsecretkeymaterial0123456789\nabcdefghijklmnopqrstuvwxyz0123456789ABCD\n-----END RSA PRIVATE KEY-----\n"
	runURL       = "https://git/o/r/actions/runs/77"
)

// target is the repository to onboard: the files of its default branch, and what onboarding changed.
type target struct {
	*forge.Memory
	infoErr   error
	commitErr error             // fails the commit of the onboarding files, after the earlier steps applied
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
	if f.commitErr != nil {
		return false, f.commitErr
	}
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

// releaseSums is a release host that has every release.
type releaseSums struct{}

func (releaseSums) SumsSHA256(context.Context, string) (string, error) {
	return "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", nil
}

type env struct {
	t       *testing.T
	home    *forge.Memory // ai-harness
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
	e := &env{t: t, home: home, target: newTarget(), logs: &bytes.Buffer{}}
	if err := home.EditIssueBody(context.Background(), 5, "### platform\ngitea\n### repository\nhomelab/x\n### workflows\nfeature\n"); err != nil {
		t.Fatal(err)
	}
	e.targets = &targets{e: e, missing: map[string][]string{}}
	e.svc = &Service{
		T: home, Bot: "ai-bot", Catalog: testCatalog(t), Targets: e.targets,
		BotFor:       func(context.Context, forge.Admin) (string, error) { return "ai-bot", nil },
		AllowedUsers: []string{"dev"},
		Version:      "v0.14.1",
		Sums:         releaseSums{},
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

// harnessUntouched reports whether nothing but replies was written to ai-harness (Inc 10).
func (e *env) harnessUntouched() bool {
	return len(e.home.Pulls) == 0 && len(e.home.Files) == 0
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
	if !e.harnessUntouched() {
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

func TestApplyReportsDryRunThenApplyAndOpensOnePullRequest(t *testing.T) {
	e := newEnv(t)
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "@dev", runURL, "### Dry run", "### Apply", "Onboarding pull request: https://git/pulls/900",
		"### Still to do", "CLAUDE_CODE_OAUTH_TOKEN", "Merge https://git/pulls/900 to switch the harness on in `homelab/x`.")
	notContains(t, reply, "### Registry", "projects/")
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
	// ai-harness keeps no record of the repository: only the reply is written there (Inc 10, N1).
	if !e.harnessUntouched() {
		t.Fatalf("ai-harness was written to: pulls %+v, files %v", e.home.Pulls, e.home.Files)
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
	if len(e.opened) != 0 || !e.target.untouched() || !e.harnessUntouched() {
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
			if len(e.opened) != 0 || !e.target.untouched() || !e.harnessUntouched() {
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
		"a missing repository and a bad claude-auth": {"### platform\ngitea\n### repository\n\n### claude-auth\nnode\n",
			[]string{"`repository` is missing", "`claude-auth`"}},
		"an unknown option": {"### platform\ngitea\n### repository\nhomelab/x\n### bot\nmine\n",
			[]string{"`bot` is not an option of the template"}},
		"an old version": {"### platform\ngitea\n### repository\nhomelab/x\n### version\nv0.9.0\n",
			[]string{"`version`"}},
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
	if !e.harnessUntouched() {
		t.Fatal("a failed run wrote to ai-harness")
	}
}

func TestAFailureAfterSomeStepsKeepsThem(t *testing.T) {
	e := newEnv(t)
	e.target.commitErr = errors.New("push refused")
	reply, err := e.say("dev", "/onboard apply")
	if err == nil || !strings.Contains(err.Error(), "push refused") {
		t.Fatalf("Handle = %v", err)
	}
	contains(t, reply, "### Dry run", "### Failed", "push refused")
	notContains(t, reply, "Merge ")
	// The steps applied before the failure stay: a rerun continues from them.
	if e.target.perms["ai-bot"] != "write" || len(e.target.Pulls) != 0 {
		t.Fatalf("perms %v, pulls %+v", e.target.perms, e.target.Pulls)
	}
}

func TestSecretsNeverAppearInRepliesOrLogs(t *testing.T) {
	leak := func(e *env) {
		// The platform echoes what it received: the token and the key come back in the error.
		e.target.infoErr = fmt.Errorf("401 for token %s and key %s", giteaSecret, appKey)
	}
	tests := map[string]func(*env){
		"an error that carries the secrets":    leak,
		"a failed push to the target":          func(e *env) { e.target.commitErr = fmt.Errorf("remote said: %s", githubSecret) },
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
	// No second onboarding pull request (NFR-5).
	contains(t, reply, "already open: https://git/pulls/900")
	if len(e.target.Pulls) != 1 || !e.harnessUntouched() {
		t.Fatalf("target pulls %d, ai-harness pulls %d", len(e.target.Pulls), len(e.home.Pulls))
	}
}

func TestRerunWithAnEditedBodyUsesIt(t *testing.T) {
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
	contains(t, reply, `would set "alice"`)
	if e.target.vars["HARNESS_ALLOWED_USERS"] != "alice" {
		t.Fatalf("vars = %v", e.target.vars)
	}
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

func TestRerunAfterAnInterruptedApply(t *testing.T) {
	e := newEnv(t)
	// An earlier run was interrupted after the onboarding pull request opened (EC-16).
	e.target.Pulls = append(e.target.Pulls, forge.PullRequest{Number: 3, Head: "harness/onboarding", Open: true, URL: "https://git/pulls/3"})
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "already open: https://git/pulls/3", "Merge https://git/pulls/3 to switch the harness on")
	if len(e.target.Pulls) != 1 {
		t.Fatal("a second onboarding pull request was opened")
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

func TestTheOptionsOfTheRequestReachTheTarget(t *testing.T) {
	e := newEnv(t)
	e.body("### platform\ngitea\n### repository\nhomelab/x\n### version\nv0.15.0\n### claude-auth\napi_key\n" +
		"### runs-on-agent\nself-hosted, linux\n### runs-on-sync\nsmall\n### agent-container\ngolang:1.27\n### setup\ngo install x@v1\nmake deps\n")
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.target.commits) != 1 {
		t.Fatalf("commits = %d\n%s", len(e.target.commits), reply)
	}
	files := e.target.commits[0]
	contains(t, files[".gitea/workflows/agents.yaml"], "HARNESS_VERSION: v0.15.0\n", "runs-on: [self-hosted, linux]\n", `container: "golang:1.27"`,
		"ANTHROPIC_API_KEY: ${{ secrets.ANTHROPIC_API_KEY }}", "          go install x@v1\n          make deps\n", `HARNESS_INSTALL_CLAUDE: "true"`)
	contains(t, files[".gitea/workflows/harness.yaml"], "runs-on: small\n")
	contains(t, files[".ai-harness/project.yaml"], "auth: api_key", "runs_on: [self-hosted, linux]", `container: "golang:1.27"`, `- "make deps"`)
	contains(t, reply, "`[ok]` **release checksum**", "`[ok]` **secret HARNESS_DOWNLOAD_TOKEN**: not set (optional)")
	notContains(t, reply, "Note:")
}

func TestTheOldNameOfVersionIsAcceptedWithANote(t *testing.T) {
	e := newEnv(t)
	e.body("### platform\ngitea\n### repository\nhomelab/x\n### image-tag\nv0.15.0\n")
	reply, err := e.say("dev", "/onboard apply")
	if err != nil {
		t.Fatal(err)
	}
	contains(t, reply, "Note: `image-tag` is the old name of `version`", "### Apply")
	contains(t, e.target.commits[0][".gitea/workflows/agents.yaml"], "HARNESS_VERSION: v0.15.0\n")
}

func TestAReleaseThatCannotBeFetchedFailsTheRequestNamingIt(t *testing.T) {
	e := newEnv(t)
	e.svc.Sums = failingSums{}
	reply, err := e.say("dev", "/onboard dry-run")
	if err == nil {
		t.Fatal("the job must fail")
	}
	contains(t, reply, "### Failed", "https://dl.test/v0.14.1/harness_v0.14.1_checksums.txt")
	if !e.target.untouched() {
		t.Fatal("the target changed")
	}
}

type failingSums struct{}

func (failingSums) SumsSHA256(_ context.Context, v string) (string, error) {
	return "", fmt.Errorf("read https://dl.test/%s/harness_%s_checksums.txt: 404 Not Found", v, v)
}
