package github

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestCommitFilesWritesOneCommitOnANewBranch(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /contents/.ai-harness/project.yaml":      ok(`{"type":"file","encoding":"base64","sha":"s1","content":"` + b64("same\n") + `"}`),
		"GET /contents/.github/workflows/agents.yaml": reply(http.StatusNotFound, `{"message":"Not Found"}`),
		"GET /git/ref/heads/main":                     ok(`{"object":{"sha":"c0"}}`),
		"GET /git/commits/c0":                         ok(`{"tree":{"sha":"t0"}}`),
		"POST /git/trees":                             reply(http.StatusCreated, `{"sha":"t1"}`),
		"POST /git/commits":                           reply(http.StatusCreated, `{"sha":"c1"}`),
		"POST /git/refs":                              reply(http.StatusCreated, `{}`),
	})
	changed, err := c.CommitFiles(context.Background(), "main", "harness/onboarding", "chore: onboard", map[string]string{
		".ai-harness/project.yaml":      "same\n",
		".github/workflows/agents.yaml": "name: agents\n",
	})
	if err != nil || !changed {
		t.Fatalf("changed %t, err %v", changed, err)
	}
	want := []string{
		`POST /git/trees {"base_tree":"t0","tree":[{"content":"name: agents\n","mode":"100644","path":".github/workflows/agents.yaml","type":"blob"}]}`,
		`POST /git/commits {"message":"chore: onboard","parents":["c0"],"tree":"t1"}`,
		`POST /git/refs {"ref":"refs/heads/harness/onboarding","sha":"c1"}`,
	}
	if got := f.writes(); !slices.Equal(got, want) {
		t.Errorf("writes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCommitFilesWithNothingToChange(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /contents/a.txt": ok(`{"type":"file","content":"` + b64("x") + `"}`),
	})
	changed, err := c.CommitFiles(context.Background(), "main", "b", "m", map[string]string{"a.txt": "x"})
	if err != nil || changed || len(f.writes()) != 0 {
		t.Errorf("changed %t, err %v, writes %q: want nothing", changed, err, f.writes())
	}
}

func TestFileContent(t *testing.T) {
	c, _ := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /contents/.ai-harness/project.yaml": ok(`{"type":"file","sha":"s1","content":"` + b64("workflows:\n")[:8] + `\n` + b64("workflows:\n")[8:] + `"}`),
		"GET /contents/docs":                     ok(`[{"type":"file"}]`),
	})
	got, sha, err := c.FileContent(context.Background(), "main", ".ai-harness/project.yaml")
	if err != nil || got != "workflows:\n" || sha != "s1" {
		t.Errorf("content %q, sha %q, err %v (GitHub wraps base64 in lines)", got, sha, err)
	}
	if _, _, err := c.FileContent(context.Background(), "main", "missing.txt"); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("a missing file: %v", err)
	}
}

func TestDeleteBranch(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"DELETE /git/refs/heads/harness/upgrade-v1.0.0": reply(http.StatusNoContent, ""),
		"DELETE /git/refs/heads/gone":                   reply(http.StatusUnprocessableEntity, `{"message":"Reference does not exist"}`),
	})
	ctx := context.Background()
	if err := c.DeleteBranch(ctx, "harness/upgrade-v1.0.0"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteBranch(ctx, "gone"); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("a missing branch: %v, want ErrNotFound", err)
	}
	if f.requests[0] != "DELETE /git/refs/heads/harness/upgrade-v1.0.0" {
		t.Errorf("request = %q: the branch's slashes must stay", f.requests[0])
	}
}

func TestVariablesAndSecrets(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /actions/variables":                     ok(`{"variables":[{"name":"HARNESS_BOT_LOGIN","value":"ai-harness[bot]"}]}`),
		"GET /actions/organization-variables":        ok(`{"variables":[]}`),
		"POST /actions/variables":                    reply(http.StatusCreated, ``),
		"PATCH /actions/variables/HARNESS_BOT_LOGIN": reply(http.StatusNoContent, ``),
		"GET /actions/secrets":                       ok(`{"secrets":[{"name":"AI_BOT_APP_KEY"}]}`),
		"GET /actions/organization-secrets":          ok(`{"secrets":[{"name":"CLAUDE_CODE_OAUTH_TOKEN"}]}`),
	})
	ctx := context.Background()
	vars, err := c.Variables(ctx, false)
	if err != nil || vars["HARNESS_BOT_LOGIN"] != "ai-harness[bot]" {
		t.Errorf("variables = %v, %v", vars, err)
	}
	if err := c.SetVariable(ctx, "AI_BOT_APP_ID", "1234", false); err != nil {
		t.Fatal(err)
	}
	if err := c.SetVariable(ctx, "HARNESS_BOT_LOGIN", "x[bot]", true); err != nil {
		t.Fatal(err)
	}
	want := []string{`POST /actions/variables {"name":"AI_BOT_APP_ID","value":"1234"}`, `PATCH /actions/variables/HARNESS_BOT_LOGIN {"name":"HARNESS_BOT_LOGIN","value":"x[bot]"}`}
	if got := f.writes(); !slices.Equal(got, want) {
		t.Errorf("writes = %q, want %q", got, want)
	}
	repo, _ := c.SecretNames(ctx, false)
	org, _ := c.SecretNames(ctx, true)
	if !slices.Equal(repo, []string{"AI_BOT_APP_KEY"}) || !slices.Equal(org, []string{"CLAUDE_CODE_OAUTH_TOKEN"}) {
		t.Errorf("secrets: repository %v, organisation %v (the ones the repository can use)", repo, org)
	}
}

func TestBranchProtection(t *testing.T) {
	tests := []struct {
		name          string
		protected     string
		rules         string
		rulesetAnswer func(http.ResponseWriter, string)
		wantProtected bool
		wantErr       error
	}{
		{name: "classic protection", protected: "true", rules: `[]`, wantProtected: true},
		{name: "a ruleset applies", protected: "false", rules: `[{"type":"update"}]`, wantProtected: true},
		{name: "unprotected, a ruleset is added", protected: "false", rules: `[]`, rulesetAnswer: reply(http.StatusCreated, `{}`)},
		{
			name: "unprotected, the plan has no rulesets", protected: "false", rules: `[]`,
			rulesetAnswer: reply(http.StatusForbidden, `{"message":"Upgrade to GitHub Pro or make this repository public to enable this feature."}`),
			wantErr:       forge.ErrUnsupported,
		},
	}
	// GitHub refuses even to read a branch's rules on a plan without rulesets (seen live on a private
	// repository of a free personal account).
	t.Run("the plan refuses to read the rules", func(t *testing.T) {
		c, _ := newFake(t, map[string]func(http.ResponseWriter, string){
			"GET /branches/main":       ok(`{"protected":false}`),
			"GET /rules/branches/main": reply(http.StatusForbidden, `{"message":"Upgrade to GitHub Pro or make this repository public to enable this feature."}`),
		})
		if _, err := c.BranchProtected(context.Background(), "main"); !errors.Is(err, forge.ErrUnsupported) {
			t.Errorf("err = %v, want ErrUnsupported", err)
		}
	})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body string
			c, _ := newFake(t, map[string]func(http.ResponseWriter, string){
				"GET /branches/main":       ok(`{"protected":` + tt.protected + `}`),
				"GET /rules/branches/main": ok(tt.rules),
				"POST /rulesets": func(w http.ResponseWriter, b string) {
					body = b
					tt.rulesetAnswer(w, b)
				},
			})
			ctx := context.Background()
			protected, err := c.BranchProtected(ctx, "main")
			if err != nil || protected != tt.wantProtected {
				t.Fatalf("protected = %t, %v; want %t", protected, err, tt.wantProtected)
			}
			if protected {
				return
			}
			if err := c.ProtectBranch(ctx, "main", []string{"davidterranova"}); !errors.Is(err, tt.wantErr) {
				t.Fatalf("protect: %v, want %v", err, tt.wantErr)
			}
			var rs struct {
				Rules []struct {
					Type string `json:"type"`
				} `json:"rules"`
				Bypass []struct {
					ActorID   int    `json:"actor_id"`
					ActorType string `json:"actor_type"`
				} `json:"bypass_actors"`
				Conditions struct {
					RefName struct {
						Include []string `json:"include"`
					} `json:"ref_name"`
				} `json:"conditions"`
			}
			_ = json.Unmarshal([]byte(body), &rs)
			if len(rs.Rules) == 0 || rs.Rules[0].Type != "update" || len(rs.Bypass) != 1 || rs.Bypass[0].ActorType != "RepositoryRole" ||
				!slices.Equal(rs.Conditions.RefName.Include, []string{"refs/heads/main"}) {
				t.Errorf("ruleset = %s: want updates restricted to admins, on refs/heads/main", body)
			}
		})
	}
}

func TestCanPushWorkflows(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name        string
		permissions string // the installation's "permissions" member
		want        bool
	}{
		{"workflows write", `{"contents":"write","workflows":"write"}`, true},
		{"workflows read only", `{"contents":"write","workflows":"read"}`, false},
		{"no workflows permission", `{"contents":"write"}`, false},
		{"no permissions at all", `null`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, f, _ := newApp(t, true)
			f.permissions = tt.permissions
			got, err := c.CanPushWorkflows(ctx)
			if err != nil || got != tt.want {
				t.Errorf("CanPushWorkflows = %t, %v; want %t", got, err, tt.want)
			}
		})
	}

	t.Run("the App is not installed", func(t *testing.T) {
		c, _, _ := newApp(t, false)
		if _, err := c.CanPushWorkflows(ctx); !errors.Is(err, forge.ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	})
	t.Run("without the App's key", func(t *testing.T) {
		tokenOnly, _ := newFake(t, map[string]func(http.ResponseWriter, string){})
		if _, err := tokenOnly.CanPushWorkflows(ctx); !errors.Is(err, forge.ErrUnsupported) {
			t.Errorf("err = %v, want ErrUnsupported", err)
		}
	})
}

func TestTheAppsBotAccess(t *testing.T) {
	ctx := context.Background()
	for _, installed := range []bool{true, false} {
		c, _, _ := newApp(t, installed)
		got, err := c.CollaboratorPermission(ctx, "ai-harness[bot]")
		want := map[bool]string{true: forge.PermissionWrite, false: forge.PermissionNone}[installed]
		if err != nil || got != want {
			t.Errorf("installed %t: permission %q, %v; want %q", installed, got, err, want)
		}
	}
	c, _, _ := newApp(t, true)
	if _, err := c.CollaboratorPermission(ctx, "other[bot]"); err == nil || !strings.Contains(err.Error(), "ai-harness[bot]") {
		t.Errorf("another App's bot: %v, want it to name this App's bot", err)
	}
	err := c.AddCollaborator(ctx, "ai-harness[bot]", "write")
	if !errors.Is(err, forge.ErrUnsupported) || !strings.Contains(err.Error(), "https://github.com/apps/ai-harness/installations/new") {
		t.Errorf("adding the App's bot: %v, want ErrUnsupported with the install link", err)
	}
	tokenOnly, _ := newFake(t, map[string]func(http.ResponseWriter, string){})
	if _, err := tokenOnly.CollaboratorPermission(ctx, "ai-harness[bot]"); !errors.Is(err, forge.ErrUnsupported) {
		t.Errorf("checking the App without its key: %v, want ErrUnsupported", err)
	}
}
