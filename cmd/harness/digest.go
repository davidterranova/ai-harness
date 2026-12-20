package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/digest"
)

// runDigest posts the weekly digest issue in FORGE_REPO, covering that repository, read with the
// bot's token.
func runDigest(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("digest", flag.ContinueOnError)
	fs.SetOutput(stderr)
	removed := removedFlags(fs, noRegistry, "registry")
	days := fs.Int("days", 7, "length of the period, in days, ending now")
	dryRun := fs.Bool("dry-run", false, "print the digest instead of posting it")
	botFlag := fs.String("bot", "", "login of the harness account whose comments report runs; the token's owner when empty")
	harnessDir := fs.String("harness", defaultHarnessDir(getenv), "harness directory: claude.yaml gives the default ticket budget")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := removed(); err != nil {
		return err
	}
	cfg, err := forgeConfig(getenv)
	if err != nil {
		return err
	}
	homeClient, err := openForge(cfg)
	if err != nil {
		return err
	}
	bot, err := botLogin(ctx, homeClient, *botFlag)
	if err != nil {
		return err
	}
	to := time.Now()
	from := to.AddDate(0, 0, -*days)
	log := slog.New(slog.NewTextHandler(stderr, nil))
	budgets, err := budgetResolver(ctx, homeClient, bot, *harnessDir, getenv, log)
	if err != nil {
		return err
	}
	collected := []digest.Repo{digest.Collect(ctx, cfg.Repo, homeClient, bot, budgets, signals{budgets}, from, to, log)}
	body := digest.Render(collected, from, to, cfg.URL)
	if runID := getenv("GITHUB_RUN_ID"); runID != "" {
		body += fmt.Sprintf("\n<sub>Posted by `harness digest` · [run](%s)</sub>\n", homeClient.RunURL(runID))
	}
	title := digest.Title(to)
	if *dryRun {
		_, err := fmt.Fprintf(stdout, "# %s\n\n%s", title, body)
		return err
	}
	is, err := digest.Publish(ctx, homeClient, title, body)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "posted #%d: %s\n", is.Number, title)
	return err
}
