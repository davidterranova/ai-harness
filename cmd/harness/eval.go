package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/eval"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// evalFlags are the options of `harness eval`.
type evalFlags struct {
	agent, model, effort string
	harnessDir, format   string
	bot                  string
	tickets              []int64
	dryRun               bool
	maxUSD               float64
}

// parseEvalFlags reads and checks the flags that need no configuration (EC-6): the agent, the effort,
// the format, the tickets and the ceiling. The model is checked once the agents are loaded.
func parseEvalFlags(args []string, stderr io.Writer, getenv func(string) string) (evalFlags, error) {
	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var f evalFlags
	fs.StringVar(&f.agent, "agent", "", "agent whose runs to replay (required): "+strings.Join(eval.SupportedAgents(), ", "))
	fs.StringVar(&f.model, "model", "", "candidate model: an alias of claude.yaml or a claude-* model id; the agent's when empty")
	fs.StringVar(&f.effort, "effort", "", "candidate effort: "+strings.Join(agent.Efforts, ", ")+"; the agent's when empty")
	fs.StringVar(&f.harnessDir, "harness", defaultHarnessDir(getenv), "harness directory of the candidate: prompts, agents, claude.yaml, workflows and eval/set.yaml")
	tickets := fs.String("tickets", "", "comma-separated ticket numbers of the set to replay; every ticket of the set when empty")
	fs.StringVar(&f.format, "format", eval.FormatMarkdown, "output format: md or json")
	fs.BoolVar(&f.dryRun, "dry-run", false, "list the runs and their estimated cost, check that each checkout can be prepared, and run no agent")
	fs.Float64Var(&f.maxUSD, "max-usd", 0, "stop before a run whose estimate would take the spend past this many dollars; no ceiling when 0")
	fs.StringVar(&f.bot, "bot", "", "login of the harness account whose reviews are replayed; the token's owner when empty")
	if err := fs.Parse(args); err != nil {
		return evalFlags{}, err
	}
	if fs.NArg() > 0 {
		return evalFlags{}, fmt.Errorf("eval: unexpected argument %q", fs.Arg(0))
	}
	if f.agent == "" {
		return evalFlags{}, errors.New("eval: --agent is required: " + strings.Join(eval.SupportedAgents(), ", "))
	}
	if _, ok := eval.ScorerFor(f.agent); !ok {
		return evalFlags{}, fmt.Errorf("eval: --agent %q is not supported (want %s)", f.agent, strings.Join(eval.SupportedAgents(), ", "))
	}
	if err := agent.CheckEffort(f.effort); err != nil {
		return evalFlags{}, fmt.Errorf("eval: --effort: %w", err)
	}
	if err := eval.CheckFormat(f.format); err != nil {
		return evalFlags{}, fmt.Errorf("eval: %w", err)
	}
	if f.maxUSD < 0 {
		return evalFlags{}, fmt.Errorf("eval: --max-usd %v must be greater than 0", f.maxUSD)
	}
	for _, s := range strings.FieldsFunc(*tickets, func(r rune) bool { return r == ',' || r == ' ' }) {
		n, err := strconv.ParseInt(strings.TrimPrefix(s, "#"), 10, 64)
		if err != nil || n <= 0 {
			return evalFlags{}, fmt.Errorf("eval: --tickets: %q is not a ticket number", s)
		}
		f.tickets = append(f.tickets, n)
	}
	return f, nil
}

// evalConfig is the candidate's configuration, read from --harness before the forge is opened.
type evalConfig struct {
	agents agent.Config
	cat    workflow.Catalog
	set    eval.Set
	model  string // resolved
}

// loadEvalConfig loads the agents, the catalog and the set of --harness, and resolves --model (EC-6).
func loadEvalConfig(f evalFlags) (evalConfig, error) {
	agents, err := agent.Load(os.DirFS(f.harnessDir))
	if err != nil {
		return evalConfig{}, fmt.Errorf("agents: %w", err)
	}
	c := evalConfig{agents: agents}
	if f.model != "" {
		if c.model, err = agents.ResolveModel(f.model); err != nil {
			return evalConfig{}, fmt.Errorf("eval: --model: %w", err)
		}
	}
	dir := filepath.Join(f.harnessDir, "workflows")
	if c.cat, err = workflow.LoadCatalog(os.DirFS(dir)); err != nil {
		return evalConfig{}, fmt.Errorf("workflow catalog %s: %w", dir, err)
	}
	set, found, err := eval.LoadSet(os.DirFS(f.harnessDir))
	if err != nil {
		return evalConfig{}, err
	}
	if !found {
		return evalConfig{}, fmt.Errorf("eval: %s has no %s", f.harnessDir, eval.SetPath)
	}
	c.set = set
	return c, nil
}

// evalRunner is the eval's runner: claudeRunner's, so its environment holds no forge token (NFR-1). It
// refuses when claudeRunner gives a FailingRunner (a credential rejected) and the eval would run an
// agent: every run would fail and count its estimate.
func evalRunner(claude agent.Claude, projectAuth string, env []string, getenv func(string) string, log *slog.Logger, dryRun bool, sb *jobSandbox) (agent.Runner, error) {
	runner := sandboxedRunner(claudeRunner(claude, projectAuth, env, getenv, log), sb)
	if fr, ok := runner.(agent.FailingRunner); ok && !dryRun {
		return nil, fmt.Errorf("eval: no run can start: %w", fr.Err)
	}
	return runner, nil
}

// runEval replays the runs of an agent with a candidate configuration and prints the report (#410).
// It exits 0 once the report is printed, whatever the runs' outcomes, and 1 on a refusal, an
// interruption or an error before any run (A-11).
func runEval(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	f, err := parseEvalFlags(args, stderr, getenv)
	if err != nil {
		return err
	}
	c, err := loadEvalConfig(f)
	if err != nil {
		return err
	}
	scorer, _ := eval.ScorerFor(f.agent)
	log := slog.New(slog.NewTextHandler(stderr, nil))
	cfg, err := forgeConfig(getenv)
	if err != nil {
		return err
	}
	client, err := openForge(cfg)
	if err != nil {
		return err
	}
	// FR-4: the forge is read through a read-only view; the client itself only gives the clone's
	// credentials and URL.
	view := eval.NewView(client, eval.FarFuture)
	bot, err := botLogin(ctx, view, f.bot)
	if err != nil {
		return err
	}
	// The baseline is the repository's project.yaml as its default branch holds it now (A-10).
	proj := stats.ReadProject(ctx, view, log)
	agents, err := c.agents.ForRepo(proj.Repo())
	if err != nil {
		return fmt.Errorf("project.yaml: %w", err)
	}
	// The eval's scoring runs in the same sandbox as a job's checks, settled from that project.yaml and
	// probed before any agent call (TD-9).
	sb, stopSandbox := startSandbox(ctx, proj, sandbox.HostSystem(), 0, log)
	defer stopSandbox()
	var memoryLimit int64
	sb.Memory, memoryLimit = jobMemory("/", log)
	runner, err := evalRunner(agents.Claude, proj.Claude.Auth, os.Environ(), getenv, log, f.dryRun, sb)
	if err != nil {
		return err
	}
	// Evaluate gives the service its read-only views: it never sees the client itself.
	svc := &dispatch.Service{
		Agents: agents, Bot: bot, Log: log, Repo: client.Repo(), MemoryLimit: memoryLimit,
		States: &dispatch.StateRunner{Catalog: c.cat, Project: proj, Checks: newCheckRunner(sb)},
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	rep, runErr := eval.Evaluate(ctx, eval.Options{
		Forge: client, Service: svc, Runner: runner, Scorer: scorer, Set: c.set, Tickets: f.tickets,
		Model: c.model, Effort: f.effort, Harness: f.harnessDir, DryRun: f.dryRun, MaxUSD: f.maxUSD,
		Checkout: eval.CheckoutSpec{URL: cloneURL(cfg), Creds: client.GitCredentials},
		Log:      log,
	})
	var refused *eval.RefusalError
	if errors.As(runErr, &refused) {
		return runErr
	}
	if err := rep.Write(stdout, f.format); err != nil {
		return errors.Join(runErr, err)
	}
	return runErr
}
