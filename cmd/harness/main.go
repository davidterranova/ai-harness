// Command harness is the AI harness engine. Inc 1 commands:
//
//	harness validate [--base <git-rev>]   check the workflow catalog and the project config
//	harness sync-labels                   create the managed labels
//	harness sync-board                    create the boards and their columns
//	harness sync-issue --issue <n>        bring one issue in line and move its card
//	harness reconcile [--closed-since 24h] labels, boards and every recent issue
//
// Commands that talk to Gitea read GITEA_URL, GITEA_TOKEN and GITEA_REPO (owner/name).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker/gitea"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "harness:", err)
		os.Exit(1)
	}
}

type options struct {
	workflowsDir string
	projectFile  string
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	if len(args) == 0 {
		return errors.New("usage: harness <validate|sync-labels|sync-board|sync-issue|reconcile> [flags]")
	}
	cmd, rest := args[0], args[1:]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opt options
	fs.StringVar(&opt.workflowsDir, "workflows", "harness/workflows", "workflow catalog directory")
	fs.StringVar(&opt.projectFile, "project", ".ai-harness/project.yaml", "project config file")
	base := fs.String("base", "", "validate: git revision whose workflow files must be unchanged (D10)")
	issue := fs.Int64("issue", 0, "sync-issue: issue number")
	closedSince := fs.Duration("closed-since", 24*time.Hour, "reconcile: also sync issues closed within this duration")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))

	cat, proj, err := loadConfig(opt)
	if cmd == "validate" {
		if err != nil {
			return err
		}
		if *base != "" {
			if err := checkImmutable(ctx, *base, opt.workflowsDir); err != nil {
				return err
			}
		}
		_, err := fmt.Fprintf(stdout, "ok: %d workflow version(s), default %s\n", len(cat.All()), proj.DefaultWorkflow)
		return err
	}
	if err != nil {
		return err
	}

	client, err := gitea.New(getenv("GITEA_URL"), getenv("GITEA_TOKEN"), getenv("GITEA_REPO"))
	if err != nil {
		return err
	}
	svc := boardsync.New(client, cat, proj, log)

	switch cmd {
	case "sync-labels":
		return svc.SyncLabels(ctx)
	case "sync-board":
		return svc.SyncBoards(ctx)
	case "sync-issue":
		if *issue <= 0 {
			return errors.New("sync-issue: --issue is required")
		}
		res, err := svc.SyncIssue(ctx, *issue, true)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "#%d skipped=%t changes=[%s]\n", res.Number, res.Skipped, strings.Join(res.Changes, " "))
		return err
	case "reconcile":
		synced, failed, err := svc.Reconcile(ctx, time.Now().Add(-*closedSince))
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(stdout, "reconciled %d issue(s), %d failed\n", synced, failed); err != nil {
			return err
		}
		if failed > 0 {
			return fmt.Errorf("%d issue(s) failed to sync", failed)
		}
		return nil
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
}

func loadConfig(opt options) (workflow.Catalog, project.Config, error) {
	cat, err := workflow.LoadCatalog(os.DirFS(opt.workflowsDir))
	if err != nil {
		return workflow.Catalog{}, project.Config{}, fmt.Errorf("workflow catalog %s: %w", opt.workflowsDir, err)
	}
	raw, err := os.ReadFile(opt.projectFile)
	if err != nil {
		return workflow.Catalog{}, project.Config{}, err
	}
	proj, err := project.Decode(raw)
	if err != nil {
		return workflow.Catalog{}, project.Config{}, fmt.Errorf("%s: %w", opt.projectFile, err)
	}
	if err := proj.Validate(cat); err != nil {
		return workflow.Catalog{}, project.Config{}, fmt.Errorf("%s: %w", opt.projectFile, err)
	}
	return cat, proj, nil
}

// checkImmutable compares the workflow files of the base revision with the working tree.
func checkImmutable(ctx context.Context, base, dir string) error {
	out, err := exec.CommandContext(ctx, "git", "ls-tree", "-r", "--name-only", base, "--", dir).Output()
	if err != nil {
		return fmt.Errorf("git ls-tree %s: %w", base, err)
	}
	published, current := map[string][]byte{}, map[string][]byte{}
	for _, p := range strings.Fields(string(out)) {
		if !strings.HasSuffix(p, ".yaml") {
			continue
		}
		raw, err := exec.CommandContext(ctx, "git", "show", base+":"+p).Output()
		if err != nil {
			return fmt.Errorf("git show %s:%s: %w", base, p, err)
		}
		published[p] = raw
		if now, err := os.ReadFile(p); err == nil {
			current[p] = now
		}
	}
	return workflow.CheckImmutable(published, current)
}
