package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/upgrade"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// runUpgrade brings an onboarded repository to a newer release with one pull request. Like onboard,
// it uses the operator's FORGE_TOKEN.
func runUpgrade(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harnessDir := fs.String("harness", defaultHarnessDir(getenv), "harness directory of the target release (its workflow catalog, claude.yaml, agents and prompts)")
	version := fs.String("version", Version, "the release to upgrade to, vX.Y.Z of "+onboard.InstallSince+" or later")
	imageTag := fs.String("image-tag", "", "deprecated: use --version")
	bot := fs.String("bot", "ai-bot", "the harness bot account")
	latest := fs.Bool("latest-workflows", false, "make every enabled workflow follow its latest version, the pinned ones too")
	propose := fs.Bool("propose", false, "the upgrade job of a repository: respect upgrades: off and a declined release, make the bot's stale proposal again, replace its older ones, merge it under upgrades: auto, and report a refusal in an issue instead of failing")
	removedFlag := removedFlags(fs, noRegistryUpgrade, "registry")
	removedToolchain := removedFlags(fs, noToolchain, "toolchain")
	all := fs.Bool("all", false, "removed: "+noRegistryUpgrade)
	dryRun := fs.Bool("dry-run", false, "report what would change without changing anything")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := removedFlag(); err != nil {
		return err
	}
	if err := removedToolchain(); err != nil {
		return err
	}
	if *all {
		return fmt.Errorf("--all was removed: %s (see docs/releases.md)", noRegistryUpgrade)
	}
	target, err := versionFlag(fs, *version, *imageTag, stderr)
	if err != nil {
		return err
	}
	if fs.NArg() != 1 || !strings.Contains(fs.Arg(0), "/") {
		return errors.New("usage: harness upgrade [flags] <owner>/<repository>")
	}

	cat, err := workflow.LoadCatalog(os.DirFS(filepath.Join(*harnessDir, "workflows")))
	if err != nil {
		return err
	}
	agents, err := agent.Load(os.DirFS(*harnessDir))
	if err != nil {
		return fmt.Errorf("agents: %w", err)
	}
	cfg, err := forgeConfig(getenv)
	if err != nil {
		return err
	}
	client, err := openAdmin(cfg.ForRepo(fs.Arg(0)))
	if err != nil {
		return err
	}
	opt := upgrade.Options{
		Bot: *bot, Version: target, Sums: newReleaseSums(getenv, cfg, slog.New(slog.NewTextHandler(stderr, nil))), LatestWorkflows: *latest, Propose: *propose, DryRun: *dryRun,
		EngineVersion: Version, Agents: &agents, Harness: os.DirFS(*harnessDir),
	}
	rep, err := upgrade.Run(ctx, client, cat, opt)
	if err != nil {
		return err
	}
	if step, ok := templatesStep(opt.Version); ok {
		rep.Steps = append(rep.Steps, step)
	}
	printUpgrade(stdout, rep)
	return nil
}

// templatesStep is the note that the files were rendered with the templates of this binary's release,
// not of target; false when target is that release. It compares the release, never the build version: a
// binary stamped with its commit renders the templates of its release.
func templatesStep(target string) (onboard.Step, bool) {
	if target == Version {
		return onboard.Step{}, false
	}
	return onboard.Step{Name: "templates", Status: "ok",
		Detail: fmt.Sprintf("rendered with the templates of %s, not of %s: run the binary of the target release", Version, target)}, true
}

func printUpgrade(w io.Writer, rep upgrade.Report) {
	_, _ = fmt.Fprintf(w, "Upgrading %s (default branch %s)\n\n", rep.Repo.FullName, rep.Repo.DefaultBranch)
	for _, s := range rep.Steps {
		_, _ = fmt.Fprintf(w, "  %-10s %-36s %s\n", "["+s.Status+"]", s.Name, s.Detail)
	}
	switch {
	case rep.Refused != nil:
		_, _ = fmt.Fprintf(w, "\nBlocked, as issue #%d says: %v\n", rep.RefusedIssue, rep.Refused)
	case rep.Outcome != upgrade.Outcome{}:
		_, _ = fmt.Fprintf(w, "\nOutcome: %s: %s\n", rep.Outcome.Status, rep.Outcome.Why)
	case rep.Opened:
		_, _ = fmt.Fprintf(w, "\nNext: review and merge %s.\n", rep.PullURL)
	}
}
