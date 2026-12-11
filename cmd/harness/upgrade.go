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
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 || !strings.Contains(fs.Arg(0), "/") {
		return errors.New("usage: harness upgrade [flags] <owner>/<repository>")
	}
	repo := fs.Arg(0)

	cat, err := workflow.LoadCatalog(os.DirFS(filepath.Join(*harnessDir, "workflows")))
	if err != nil {
		return err
	}
	cfg, err := forgeConfig(getenv)
	if err != nil {
		return err
	}
	client, err := openAdmin(cfg.ForRepo(repo))
	if err != nil {
		return err
	}
	rep, err := upgrade.Run(ctx, client, cat, upgrade.Options{
		Bot: *bot, ImageTag: *imageTag, Toolchain: *toolchain, LatestWorkflows: *latest, DryRun: *dryRun,
	})
	if err != nil {
		return err
	}
	if *imageTag != Version {
		rep.Steps = append(rep.Steps, upgradeStep("templates", "ok", "rendered with the templates of %s, not of %s: run the binary of the target release", Version, *imageTag))
	}
	if rep.Opened && !*dryRun {
		step, err := writeRegistry(*registryDir, rep)
		if err != nil {
			printUpgrade(stdout, rep)
			return err
		}
		rep.Steps = append(rep.Steps, step)
	}
	printUpgrade(stdout, rep)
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
