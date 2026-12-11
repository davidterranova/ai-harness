package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// runClone clones the job's repository (FORGE_URL/FORGE_REPO) into a directory with the bot's
// credentials, which it gets from the forge: a token, or a GitHub App's installation token minted
// from its key (G14). The credentials go in a one-off header, never in the checkout, where an agent
// could read them.
func runClone(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("clone", flag.ContinueOnError)
	fs.SetOutput(stderr)
	depth := fs.Int("depth", 0, "shallow clone with this many commits; 0 clones the whole history")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: harness clone [--depth N] <dir>")
	}
	cfg, err := forgeConfig(getenv)
	if err != nil {
		return err
	}
	client, err := openForge(cfg)
	if err != nil {
		return err
	}
	url := strings.TrimRight(cfg.URL, "/") + "/" + cfg.Repo + ".git"
	if err := gitops.Clone(ctx, url, fs.Arg(0), *depth, client.GitCredentials); err != nil {
		return fmt.Errorf("clone %s: %w", cfg.Repo, err)
	}
	_, err = fmt.Fprintf(stdout, "cloned %s into %s\n", cfg.Repo, fs.Arg(0))
	return err
}
