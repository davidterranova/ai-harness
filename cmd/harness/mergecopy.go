package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// cloneURL is the git URL of the job's repository.
func cloneURL(cfg forge.Config) string {
	return strings.TrimRight(cfg.URL, "/") + "/" + cfg.Repo + ".git"
}

// mergeCopy gets the working copy the board-sync job merges a parent branch in: a depth-1 clone of
// the repository in a temporary directory, which the returned function removes. The job's own
// directory holds no usable checkout, so no workflow file has to change (#256). The bot's credentials
// go in a one-off header, as `harness clone` does, and its login signs the merges.
func mergeCopy(url string, client forge.Forge, log *slog.Logger) dispatch.OpenCopy {
	return func(ctx context.Context) (dispatch.MergeCopy, func(), error) {
		bot, err := client.Login(ctx)
		if err != nil {
			return nil, nil, fmt.Errorf("login of the harness account: %w", err)
		}
		dir, err := os.MkdirTemp("", "harness-merge-")
		if err != nil {
			return nil, nil, fmt.Errorf("make the working copy's directory: %w", err)
		}
		remove := func() {
			if err := os.RemoveAll(dir); err != nil {
				log.Error("working copy not removed", "dir", dir, "error", err)
			}
		}
		if err := gitops.Clone(ctx, url, dir, 1, client.GitCredentials); err != nil {
			remove()
			return nil, nil, fmt.Errorf("clone the repository: %w", err)
		}
		repo := gitops.Repo{Dir: dir, ForgeURL: url, Credentials: client.GitCredentials, AuthorName: bot, AuthorEmail: client.CommitEmail(bot)}
		return repo, remove, nil
	}
}
