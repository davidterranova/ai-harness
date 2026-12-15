package onboardreq

import (
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func testCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	mk := func(name string, v int) workflow.Workflow {
		return workflow.Workflow{Name: name, Version: v, Board: name, ClosedState: "done",
			States: []workflow.State{{ID: "todo", Label: "status/todo", Column: "Todo"}, {ID: "done", Label: "status/done", Column: "Done"}}}
	}
	cat, err := workflow.NewCatalog(mk("feature", 1), mk("feature", 3), mk("bug", 1))
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

const fullBody = `### platform
github

### repository
homelab/x

### workflows
feature, bug

### check
go vet ./...
make test

### maintainers
alice bob

### allowed-users
alice,carol

### version
v0.15.0

### claude-auth
API_KEY

### runs-on-agent
self-hosted, linux

### runs-on-sync
small

### agent-container
golang:1.27

### setup
go install x@v1
make deps
`

func TestParse(t *testing.T) {
	tests := map[string]struct {
		body         string
		want         Request
		isRequest    bool
		wantProblems []string // substrings, one per problem
	}{
		"every option": {
			body: fullBody, isRequest: true,
			want: Request{Platform: "github", Repo: "homelab/x", Workflows: []string{"feature", "bug"}, Checks: []string{"go vet ./...", "make test"},
				Maintainers: []string{"alice", "bob"}, AllowedUsers: []string{"alice", "carol"}, Version: "v0.15.0", ClaudeAuth: "api_key",
				Runners: project.Runners{
					Agent: project.Runner{RunsOn: []string{"self-hosted", "linux"}, Container: "golang:1.27", Setup: []string{"go install x@v1", "make deps"}},
					Sync:  project.Runner{RunsOn: []string{"small"}},
				}},
		},
		"only the required options take the defaults": {
			body: "### platform\ngitea\n### repository\nhomelab/x\n", isRequest: true,
			want: Request{Platform: "gitea", Repo: "homelab/x", Workflows: []string{"feature"}, Version: "v0.14.1"},
		},
		"comments and empty answers are ignored": {
			body: "<!-- fill in -->\n### platform\nGitea\n### repository\nhomelab/x\n### check\n_No response_\n### workflows\n<!-- default: feature -->\n", isRequest: true,
			want: Request{Platform: "gitea", Repo: "homelab/x", Workflows: []string{"feature"}, Version: "v0.14.1"},
		},
		"headings with spaces and capitals": {
			body: "### Platform\ngitea\n### Repository\nhomelab/x\n### Allowed Users\nalice\n", isRequest: true,
			want: Request{Platform: "gitea", Repo: "homelab/x", Workflows: []string{"feature"}, Version: "v0.14.1", AllowedUsers: []string{"alice"}},
		},
		"windows line ends": {
			body: "### platform\r\ngitea\r\n### repository\r\nhomelab/x\r\n### check\r\na\r\nb\r\n", isRequest: true,
			want: Request{Platform: "gitea", Repo: "homelab/x", Workflows: []string{"feature"}, Version: "v0.14.1", Checks: []string{"a", "b"}},
		},
		"the digest is not a request": {
			body: "## Week 12\n\n### homelab/cqrs\n\n- 3 open tickets\n", isRequest: false,
		},
		"an empty body is not a request": {body: "", isRequest: false},
		"platform and repository missing": {
			body: "### platform\n\n### repository\n\n### claude-auth\npassword\n", isRequest: true,
			wantProblems: []string{"`platform` is missing", "`repository` is missing", "`claude-auth`"},
		},
		"toolchain was removed": {
			body: "### platform\ngitea\n### repository\nhomelab/x\n### toolchain\ngo\n", isRequest: true,
			wantProblems: []string{"`toolchain` was removed"},
		},
		"the old name of version is accepted, with a note": {
			body: "### platform\ngitea\n### repository\nhomelab/x\n### image-tag\nv0.15.0\n", isRequest: true,
			want: Request{Platform: "gitea", Repo: "homelab/x", Workflows: []string{"feature"}, Version: "v0.15.0", Notes: []string{"`image-tag` is the old name of `version`"}},
		},
		"the old and the new name agree": {
			body: "### platform\ngitea\n### repository\nhomelab/x\n### image-tag\nv0.15.0\n### version\nv0.15.0\n", isRequest: true,
			want: Request{Platform: "gitea", Repo: "homelab/x", Workflows: []string{"feature"}, Version: "v0.15.0", Notes: []string{"`image-tag` is the old name"}},
		},
		"the old and the new name differ": {
			body: "### platform\ngitea\n### repository\nhomelab/x\n### image-tag\nv0.15.0\n### version\nv0.16.0\n", isRequest: true,
			wantProblems: []string{"`image-tag` (v0.15.0) and `version` (v0.16.0) differ"},
		},
		"runners that cannot be used": {
			body: "### platform\ngitea\n### repository\nhomelab/x\n### agent-container\ngolang 1.27 now\n", isRequest: true,
			wantProblems: []string{"runners.agent.container"},
		},
		"a platform that is not supported": {
			body: "### platform\ngitlab\n### repository\nhomelab/x\n", isRequest: true,
			wantProblems: []string{"`platform` \"gitlab\""},
		},
		"a repository without an owner": {
			body: "### platform\ngitea\n### repository\nx\n", isRequest: true,
			wantProblems: []string{"`repository` \"x\" is not in <owner>/<repo> form"},
		},
		"a workflow outside the catalog": {
			body: "### platform\ngitea\n### repository\nhomelab/x\n### workflows\nfeature nope\n", isRequest: true,
			wantProblems: []string{"\"nope\" is not in the catalog"},
		},
		"a version before install mode": {
			body: "### platform\ngitea\n### repository\nhomelab/x\n### version\nv0.13.0\n", isRequest: true,
			wantProblems: []string{"`version`: version"},
		},
		"a version that is not a release": {
			body: "### platform\ngitea\n### repository\nhomelab/x\n### version\nmain\n", isRequest: true,
			wantProblems: []string{"`version`: version \"main\" is not a release"},
		},
		"a version before install mode under its old name": {
			body: "### platform\ngitea\n### repository\nhomelab/x\n### image-tag\nv0.9.0\n", isRequest: true,
			wantProblems: []string{"`version`: version"},
		},
		"an option the template does not define": {
			body: "### platform\ngitea\n### repository\nhomelab/x\n### bot\nmybot\n", isRequest: true,
			wantProblems: []string{"`bot` is not an option"},
		},
	}
	cat := testCatalog(t)
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, problems, isRequest := Parse(tc.body, cat, "v0.14.1")
			if isRequest != tc.isRequest {
				t.Fatalf("isRequest = %t", isRequest)
			}
			if len(problems) != len(tc.wantProblems) {
				t.Fatalf("problems = %q, want %d", problems, len(tc.wantProblems))
			}
			for i, want := range tc.wantProblems {
				if !strings.Contains(problems[i], want) {
					t.Errorf("problem %d = %q, want it to contain %q", i, problems[i], want)
				}
			}
			if len(tc.wantProblems) == 0 && !requestEqual(got, tc.want) {
				t.Fatalf("Parse = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func requestEqual(a, b Request) bool {
	return a.Platform == b.Platform && a.Repo == b.Repo && a.Version == b.Version && a.ClaudeAuth == b.ClaudeAuth &&
		slices.Equal(a.Workflows, b.Workflows) && slices.Equal(a.Checks, b.Checks) &&
		slices.Equal(a.Maintainers, b.Maintainers) && slices.Equal(a.AllowedUsers, b.AllowedUsers) &&
		equalRunners(a.Runners, b.Runners) && notesMatch(a.Notes, b.Notes)
}

func equalRunners(a, b project.Runners) bool {
	same := func(x, y project.Runner) bool {
		return slices.Equal(x.RunsOn, y.RunsOn) && x.Container == y.Container && slices.Equal(x.Setup, y.Setup)
	}
	return same(a.Agent, b.Agent) && same(a.Sync, b.Sync)
}

// notesMatch says each wanted note is the start of the note at its place.
func notesMatch(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if !strings.HasPrefix(got[i], want[i]) {
			return false
		}
	}
	return true
}

func TestParseCommand(t *testing.T) {
	tests := []struct {
		body, sub string
		ok        bool
	}{
		{"/onboard apply", "apply", true},
		{"/onboard dry-run", "dry-run", true},
		{"  /onboard apply\nplease", "apply", true},
		{"/onboard", "", true},
		{"/onboard frobnicate now", "frobnicate", true},
		{"/onboardapply", "", false},
		{"/ai ask x", "", false},
		{"please /onboard apply", "", false},
		{"", "", false},
	}
	for _, tc := range tests {
		sub, ok := ParseCommand(tc.body)
		if sub != tc.sub || ok != tc.ok {
			t.Errorf("ParseCommand(%q) = %q, %t; want %q, %t", tc.body, sub, ok, tc.sub, tc.ok)
		}
	}
}
