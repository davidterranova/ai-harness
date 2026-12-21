package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/preflight"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
)

// runDoctor is `harness doctor [--base <branch>]` (#474): the preflight of the agent runs, on the
// checkout in the current directory, with the harness configuration and the project.yaml the engine
// loads. It makes no Claude call and needs no credential. It prints one line per check and the
// duration, and fails when a check failed.
func runDoctor(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opt options
	fs.StringVar(&opt.harnessDir, "harness", defaultHarnessDir(getenv), "harness directory: workflows/, agents/, prompts/, claude.yaml")
	fs.StringVar(&opt.projectFile, "project", ".ai-harness/project.yaml", "project config file")
	base := fs.String("base", "", "the run's base branch, as the run's pull request targets it; without it the base check is skipped")
	if err := fs.Parse(args); err != nil {
		return err
	}
	agents, err := agent.Load(os.DirFS(opt.harnessDir))
	if err != nil {
		return fmt.Errorf("agents: %w", err)
	}
	// A missing project.yaml skips the checks check (EC-12); an invalid one fails as validate does.
	var proj project.Config
	if _, statErr := os.Stat(opt.projectFile); statErr == nil {
		if _, proj, err = loadConfig(opt); err != nil {
			return err
		}
		if agents, err = forRepo(agents, proj, opt.projectFile); err != nil {
			return err
		}
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	sb, stop := startSandbox(ctx, proj.Sandbox.AllowDomains, sandbox.HostSystem(), 0, log)
	defer stop()
	var exe string
	if sb != nil {
		exe = sb.Exe
	}
	subagents, err := doctorSubagents(agents, proj.DelegationOff, exe)
	if err != nil {
		return err
	}
	rep := runPreflight(ctx, sb, agent.Request{Dir: dir, Base: *base}, proj.Checks, subagents)
	return printDoctor(stdout, rep)
}

// doctorSubagents are the subagents of every agent of the configuration whose plan delegates, each
// named with its agent (A-9), as a call whose harness executable is exe offers them.
func doctorSubagents(agents agent.Config, projectOff bool, exe string) ([]agent.Subagent, error) {
	var out []agent.Subagent
	for _, name := range agents.Names() {
		a, err := agents.Agent(name)
		if err != nil {
			return nil, err
		}
		for _, s := range agents.Plan(a, projectOff).Subagents(a.Allow, a.Deny, exe) {
			s.Name = fmt.Sprintf("%s (of %s)", s.Name, a.Name)
			out = append(out, s)
		}
	}
	return out, nil
}

// printDoctor prints a line per check, the excerpt of a failed check's output, and the duration. It
// returns an error when a check failed.
func printDoctor(w io.Writer, rep preflight.Report) error {
	var b strings.Builder
	for _, r := range rep.Results {
		switch {
		case r.Status == preflight.Passed && r.Reason != "":
			fmt.Fprintf(&b, "%s: passed (%s)\n", r.Check, r.Reason)
		case r.Status == preflight.Passed:
			fmt.Fprintf(&b, "%s: passed\n", r.Check)
		default:
			fmt.Fprintf(&b, "%s: %s: %s\n", r.Check, r.Status, r.Reason)
		}
		if r.Status == preflight.Failed {
			if ex := preflight.Excerpt(r.Output); ex != "" {
				b.WriteString("    " + strings.ReplaceAll(ex, "\n", "\n    ") + "\n")
			}
		}
	}
	fmt.Fprintf(&b, "duration: %s\n", rep.Duration.Round(time.Millisecond))
	if _, err := io.WriteString(w, b.String()); err != nil {
		return err
	}
	if f := rep.Failed(); f != nil {
		return errors.New("doctor: the check " + f.Check + " failed")
	}
	return nil
}
