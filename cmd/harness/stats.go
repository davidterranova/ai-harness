package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/digest"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
)

// statsFlags are the options of `harness stats`, checked before the forge is read.
type statsFlags struct {
	since      time.Time
	by, format string
	bot        string
	harnessDir string
}

// parseStatsFlags reads the flags of `harness stats`. An invalid value, or a --since in the future,
// is an error that names the flag.
func parseStatsFlags(args []string, stderr io.Writer, getenv func(string) string, now time.Time) (statsFlags, error) {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(stderr)
	since := fs.String("since", "", "start of the period, YYYY-MM-DD or RFC 3339, in UTC; 7 days ago when empty")
	by := fs.String("by", "", "print one table only: "+strings.Join(stats.Tables, ", ")+"; every table when empty")
	format := fs.String("format", "md", "output format: "+strings.Join(stats.Formats, ", "))
	bot := fs.String("bot", "", "login of the harness account whose comments report runs; the token's owner when empty")
	harnessDir := fs.String("harness", defaultHarnessDir(getenv), "harness directory: claude.yaml gives the default ticket budget")
	if err := fs.Parse(args); err != nil {
		return statsFlags{}, err
	}
	if fs.NArg() > 0 {
		return statsFlags{}, fmt.Errorf("stats: unexpected argument %q", fs.Arg(0))
	}
	f := statsFlags{since: now.AddDate(0, 0, -7), by: *by, format: *format, bot: *bot, harnessDir: *harnessDir}
	if *since != "" {
		t, err := parseSince(*since)
		if err != nil {
			return statsFlags{}, err
		}
		if t.After(now) {
			return statsFlags{}, fmt.Errorf("--since: %s is in the future", *since)
		}
		f.since = t
	}
	if err := stats.CheckBy(f.by); err != nil {
		return statsFlags{}, err
	}
	if err := stats.CheckFormat(f.format); err != nil {
		return statsFlags{}, err
	}
	return f, nil
}

// parseSince reads a date (the start of that day, UTC) or an RFC 3339 time.
func parseSince(v string) (time.Time, error) {
	if t, err := time.Parse(time.DateOnly, v); err == nil {
		return t, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, fmt.Errorf("--since: %q is neither YYYY-MM-DD nor an RFC 3339 time", v)
	}
	return t.UTC(), nil
}

// runStats prints the statistics of FORGE_REPO's agent runs, read with the bot's token.
func runStats(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	now := time.Now().UTC()
	f, err := parseStatsFlags(args, stderr, getenv, now)
	if err != nil {
		return err
	}
	cfg, err := forgeConfig(getenv)
	if err != nil {
		return err
	}
	client, err := openForge(cfg)
	if err != nil {
		return err
	}
	bot, err := botLogin(ctx, client, f.bot)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	budgets, err := budgetResolver(ctx, client, bot, f.harnessDir, getenv, log)
	if err != nil {
		return err
	}
	sig := signals{budgets}
	tickets, challenges, err := digest.CollectStats(ctx, client, bot, budgets, sig, f.since, log)
	if err != nil {
		return err
	}
	report := stats.Aggregate(tickets, f.since, now)
	report.Outcomes.NameReviewer(sig)
	report.Challenges = challenges
	return stats.Write(stdout, cfg.URL, cfg.Repo, report, f.by, f.format)
}

// botLogin is the login given, else the token's owner.
func botLogin(ctx context.Context, client forge.Access, given string) (string, error) {
	if given != "" {
		return given, nil
	}
	return client.Login(ctx)
}

// budgetResolver resolves ticket budgets as the budget check does: a verified `--budget`, else the
// repository's project.yaml on its default branch, else the harness default in claude.yaml.
func budgetResolver(ctx context.Context, client forge.Forge, bot, harnessDir string, getenv func(string) string, log *slog.Logger) (*dispatch.Service, error) {
	agents, err := agent.Load(os.DirFS(harnessDir))
	if err != nil {
		return nil, fmt.Errorf("agents: %w", err)
	}
	proj := stats.ReadProject(ctx, client, log)
	return &dispatch.Service{
		T: client, Agents: agents, Bot: bot, Log: log, Repo: client.Repo(),
		AllowedUsers: allowedUsers(getenv),
		States:       &dispatch.StateRunner{Project: proj},
	}, nil
}

// allowedUsers are the users HARNESS_ALLOWED_USERS lets command agents, besides the owner.
func allowedUsers(getenv func(string) string) []string {
	return strings.FieldsFunc(getenv("HARNESS_ALLOWED_USERS"), func(r rune) bool { return r == ',' || r == ' ' })
}
