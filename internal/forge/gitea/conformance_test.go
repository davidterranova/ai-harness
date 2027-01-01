package gitea

import (
	"context"
	"os"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge/forgetest"
)

// TestGiteaConformance runs the conformance suite against a real repository. It is opt-in, like the
// real-CLI tests: it writes to that repository (issues, labels, a board, branches and a pull
// request, all named uniquely), so point it at a scratch repository the token owner can admin.
//
//	HARNESS_FORGE_IT=1 FORGE_IT_URL=https://git.example.com FORGE_IT_TOKEN=… FORGE_IT_REPO=owner/scratch \
//	  go test ./internal/forge/gitea -run Conformance
func TestGiteaConformance(t *testing.T) {
	if os.Getenv("HARNESS_FORGE_IT") != "1" || (os.Getenv("FORGE_IT_KIND") != "" && os.Getenv("FORGE_IT_KIND") != forge.KindGitea) {
		t.Skip("set HARNESS_FORGE_IT=1, FORGE_IT_URL, FORGE_IT_TOKEN and FORGE_IT_REPO (FORGE_IT_KIND=gitea, the default) to run against a scratch repository")
	}
	url, repo := os.Getenv("FORGE_IT_URL"), os.Getenv("FORGE_IT_REPO")
	c, err := New(forge.Config{URL: url, Token: os.Getenv("FORGE_IT_TOKEN"), Repo: repo, Exclusive: forgetest.Scopes})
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
		return forgetest.Fixture{
			Forge:    c,
			Login:    login,
			Admin:    c,
			Merge:    c.MergePullRequest,
			Runs:     forgetest.LiveRuns(t),
			Rerun:    forgetest.LiveRerun(t),
			ForkPull: forgetest.LiveForkPull(t),
			Tag:      forgetest.LiveTag(t),
			LineComment: func(t *testing.T, pull int64, path string, line int, body string) {
				if _, err := c.createLineComment(ctx, pull, path, line, body); err != nil {
					t.Fatalf("comment on a line of #%d: %v", pull, err)
				}
			},
			Branch: func(t *testing.T, name string) {
				base, err := c.DefaultBranch(ctx)
				if err != nil {
					t.Fatal(err)
				}
				files := map[string]string{forgetest.BranchFile(name): forgetest.BranchFileContent}
				if _, err := c.CommitFiles(ctx, base, name, "test: forge conformance branch "+name, files); err != nil {
					t.Fatalf("create branch %s: %v", name, err)
				}
			},
		}
	})
}
