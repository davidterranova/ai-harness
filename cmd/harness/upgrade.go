package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/upgrade"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// runUpgrade brings an onboarded repository to a newer release with one pull request. Like onboard,
// it uses the operator's FORGE_TOKEN.
func runUpgrade(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harnessDir := fs.String("harness", defaultHarnessDir(getenv), "harness directory (for the workflow catalog)")
	imageTag := fs.String("image-tag", Version, "the release to upgrade to")
	toolchain := fs.String("toolchain", "", "runner image variant: go or base (default: the one the repository uses)")
	bot := fs.String("bot", "ai-bot", "the harness bot account")
	latest := fs.Bool("latest-workflows", false, "raise each enabled workflow to its latest version")
	registryDir := fs.String("registry", "projects", "where the registry file of the repository is")
	dryRun := fs.Bool("dry-run", false, "report what would change without changing anything")
	all := fs.Bool("all", false, "upgrade every repository of the registry instead of <owner>/<repository>")
	if err := fs.Parse(args); err != nil {
		return err
	}
	const usage = "usage: harness upgrade [flags] <owner>/<repository>\n       harness upgrade [flags] --all"
	switch {
	case *all && fs.NArg() > 0:
		return errors.New("--all takes no repository\n" + usage)
	case *all && *toolchain != "":
		return errors.New("--toolchain cannot be used with --all: each repository keeps its own variant")
	case !*all && (fs.NArg() != 1 || !strings.Contains(fs.Arg(0), "/")):
		return errors.New(usage)
	}

	cat, err := workflow.LoadCatalog(os.DirFS(filepath.Join(*harnessDir, "workflows")))
	if err != nil {
		return err
	}
	cfg, err := forgeConfig(getenv)
	if err != nil {
		return err
	}
	opt := upgrade.Options{
		Bot: *bot, ImageTag: *imageTag, Toolchain: *toolchain, LatestWorkflows: *latest, DryRun: *dryRun,
		EngineVersion: Version,
	}
	one := func(ctx context.Context, repo string) (upgrade.Report, error) {
		client, err := openAdmin(cfg.ForRepo(repo))
		if err != nil {
			return upgrade.Report{}, err
		}
		return upgradeRepo(ctx, client, cat, opt, *registryDir)
	}
	if *all {
		entries, err := upgrade.ReadRegistry(os.DirFS(*registryDir))
		if err != nil {
			return err
		}
		return upgradeAll(ctx, entries, one, stdout)
	}
	rep, err := one(ctx, fs.Arg(0))
	if err != nil && !rep.Opened {
		return err
	}
	printUpgrade(stdout, rep)
	return err
}

// upgradeRepo upgrades one repository and records the pull request in its registry file. When
// only the registry write fails, the report of the opened pull request comes back with the error.
func upgradeRepo(ctx context.Context, client forge.Admin, cat workflow.Catalog, opt upgrade.Options, registryDir string) (upgrade.Report, error) {
	rep, err := upgrade.Run(ctx, client, cat, opt)
	if err != nil {
		return rep, err
	}
	if opt.ImageTag != Version {
		rep.Steps = append(rep.Steps, upgradeStep("templates", "ok", "rendered with the templates of %s, not of %s: run the binary of the target release", Version, opt.ImageTag))
	}
	if rep.Opened && !opt.DryRun {
		step, err := writeRegistry(registryDir, rep)
		if err != nil {
			return rep, err
		}
		rep.Steps = append(rep.Steps, step)
	}
	return rep, nil
}

// upgradeAll runs one for each registry entry, in order, and goes on after a failure. It prints
// each report and then a summary; it fails when at least one repository did.
func upgradeAll(ctx context.Context, entries []upgrade.Entry, one func(context.Context, string) (upgrade.Report, error), stdout io.Writer) error {
	if len(entries) == 0 {
		_, _ = fmt.Fprintln(stdout, "no registered repository")
		return nil
	}
	type result struct{ name, outcome string }
	var results []result
	failed := 0
	for _, e := range entries {
		if e.Err != nil {
			failed++
			results = append(results, result{e.File, fmt.Sprintf("failed: %s: %v", e.File, e.Err)})
			continue
		}
		rep, err := one(ctx, e.Repo)
		if err == nil || rep.Opened {
			printUpgrade(stdout, rep)
			_, _ = fmt.Fprintln(stdout)
		}
		if err != nil {
			failed++
			results = append(results, result{e.Repo, "failed: " + err.Error()})
			continue
		}
		results = append(results, result{e.Repo, rep.Outcome()})
	}
	_, _ = fmt.Fprintln(stdout, "Summary")
	for _, r := range results {
		_, _ = fmt.Fprintf(stdout, "  %-30s %s\n", r.name, r.outcome)
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d repositories failed", failed, len(entries))
	}
	return nil
}

func upgradeStep(name, status, format string, args ...any) onboard.Step {
	return onboard.Step{Name: name, Status: status, Detail: fmt.Sprintf(format, args...)}
}

// writeRegistry records the upgrade in the repository's registry file, or writes a new file.
func writeRegistry(dir string, rep upgrade.Report) (onboard.Step, error) {
	path := filepath.Join(dir, strings.ReplaceAll(rep.Repo.FullName, "/", "__")+".yaml")
	raw, err := os.ReadFile(path)
	var content, detail string
	switch {
	case err == nil:
		content = upgrade.UpdateRegistry(string(raw), rep.Image, rep.Enabled, rep.PullURL)
		detail = fmt.Sprintf("updated %s; commit it to ai-harness", path)
	case errors.Is(err, os.ErrNotExist):
		content = upgrade.NewRegistry(rep.Repo.FullName, rep.Image, rep.Enabled, rep.PullURL)
		detail = fmt.Sprintf("there was none: wrote a new %s; commit it to ai-harness", path)
	default:
		return onboard.Step{}, fmt.Errorf("read the registry file: %w", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return onboard.Step{}, fmt.Errorf("write the registry file: %w", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return onboard.Step{}, fmt.Errorf("write the registry file: %w", err)
	}
	return upgradeStep("registry", "done", "%s", detail), nil
}

func printUpgrade(w io.Writer, rep upgrade.Report) {
	_, _ = fmt.Fprintf(w, "Upgrading %s (default branch %s)\n\n", rep.Repo.FullName, rep.Repo.DefaultBranch)
	for _, s := range rep.Steps {
		_, _ = fmt.Fprintf(w, "  %-10s %-36s %s\n", "["+s.Status+"]", s.Name, s.Detail)
	}
	if rep.Opened {
		_, _ = fmt.Fprintf(w, "\nNext: review and merge %s.\n", rep.PullURL)
	}
}
