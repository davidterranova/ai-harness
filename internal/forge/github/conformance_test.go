package github

import (
	"context"
	"encoding/base64"
	"net/http"
	"os"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge/forgetest"
)

// TestGitHubConformance runs the conformance suite against a real GitHub repository. It is opt-in
// and writes to that repository (issues, labels, sub-issues, dependencies, branches and a pull
// request, all named uniquely), so point it at a scratch repository. It acts with a token, or as a
// GitHub App installed on the repository (G14):
//
//	HARNESS_FORGE_IT=1 FORGE_IT_KIND=github FORGE_IT_URL=https://github.com FORGE_IT_REPO=owner/scratch \
//	  FORGE_IT_TOKEN=…                                   # or
//	  FORGE_IT_APP_ID=… FORGE_IT_APP_KEY_FILE=app.pem \
//	  go test ./internal/forge/github -run Conformance
func TestGitHubConformance(t *testing.T) {
	if os.Getenv("HARNESS_FORGE_IT") != "1" || os.Getenv("FORGE_IT_KIND") != forge.KindGitHub {
		t.Skip("set HARNESS_FORGE_IT=1, FORGE_IT_KIND=github, FORGE_IT_URL, FORGE_IT_REPO, and FORGE_IT_TOKEN or FORGE_IT_APP_ID with FORGE_IT_APP_KEY_FILE, to run against a scratch repository")
	}
	url, repo := os.Getenv("FORGE_IT_URL"), os.Getenv("FORGE_IT_REPO")
	cfg := forge.Config{URL: url, Token: os.Getenv("FORGE_IT_TOKEN"), Repo: repo, Exclusive: forgetest.Scopes}
	writer := ""
	if file := os.Getenv("FORGE_IT_APP_KEY_FILE"); file != "" {
		key, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		cfg.AppID, cfg.AppKey = os.Getenv("FORGE_IT_APP_ID"), string(key)
		t.Logf("acting as the GitHub App %q", cfg.AppID)
		writer, _, _ = strings.Cut(repo, "/") // the App's bot is no collaborator; the owner of a personal repository is
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	login, err := c.Login(ctx)
	if err != nil {
		t.Fatalf("who is the token's owner: %v", err)
	}
	t.Logf("running as %s on %s/%s", login, url, repo)

	forgetest.Run(t, func(*testing.T) forgetest.Fixture {
		return forgetest.Fixture{Forge: c, Admin: c, Login: login, Writer: writer, Branch: func(t *testing.T, name string) { branch(t, c, name) }}
	})
}

// branch creates a branch off the default one with one commit, through the Git refs and contents
// APIs: the adapter itself never creates branches (the engine pushes them with git).
func branch(t *testing.T, c *Client, name string) {
	t.Helper()
	ctx := context.Background()
	base, err := c.DefaultBranch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/git/ref/heads/%s", base), nil, &ref); err != nil {
		t.Fatalf("read %s: %v", base, err)
	}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/git/refs"), map[string]string{"ref": "refs/heads/" + name, "sha": ref.Object.SHA}, nil); err != nil {
		t.Fatalf("create branch %s: %v", name, err)
	}
	file := map[string]string{
		"message": "test: forge conformance branch " + name,
		"content": base64.StdEncoding.EncodeToString([]byte("Written by the forge conformance suite.\n")),
		"branch":  name,
	}
	if err := c.do(ctx, http.MethodPut, c.repoPath("/contents/forgetest/%s.txt", name), file, nil); err != nil {
		t.Fatalf("commit on %s: %v", name, err)
	}
}
