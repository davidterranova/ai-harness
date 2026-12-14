package onboardreq

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// GitPublisher publishes a file on a branch of ai-harness with the engine's git, as the bot.
type GitPublisher struct {
	// URL is the clone URL of ai-harness.
	URL string
	// Credentials are the bot's; they authenticate through a one-off header, never stored.
	Credentials             gitops.Credentials
	AuthorName, AuthorEmail string
}

// Publish makes the branch again from base with one commit that writes the file, and force-pushes
// it: an open pull request keeps its number and shows the new content, and a branch a closed pull
// request left behind is replaced.
func (p GitPublisher) Publish(ctx context.Context, base, branch, message, path, content string) error {
	dir, err := os.MkdirTemp("", "onboard-registry-")
	if err != nil {
		return fmt.Errorf("work directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	checkout := filepath.Join(dir, "repo")
	if err := gitops.Clone(ctx, p.URL, checkout, 1, p.Credentials); err != nil {
		return fmt.Errorf("clone ai-harness: %w", err)
	}
	r := gitops.Repo{Dir: checkout, Credentials: p.Credentials, AuthorName: p.AuthorName, AuthorEmail: p.AuthorEmail}
	if err := r.ResetBranch(ctx, branch, base); err != nil {
		return fmt.Errorf("make %s from %s: %w", branch, base, err)
	}
	full := filepath.Join(checkout, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if _, err := r.Commit(ctx, message); err != nil {
		return fmt.Errorf("commit %s: %w", path, err)
	}
	if err := r.ForcePush(ctx, branch); err != nil {
		return fmt.Errorf("push %s: %w", branch, err)
	}
	return nil
}
