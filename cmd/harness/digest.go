package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/digest"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/knowncauses"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/memwatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/upgrade"
)

// runDigest posts the weekly digest issue in FORGE_REPO, covering that repository, read with the
// bot's token, then runs the retro on it unless --no-retro is given (#435).
func runDigest(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	start := time.Now()
	fs := flag.NewFlagSet("digest", flag.ContinueOnError)
	fs.SetOutput(stderr)
	removed := removedFlags(fs, noRegistry, "registry")
	days := fs.Int("days", 7, "length of the period, in days, ending now")
	dryRun := fs.Bool("dry-run", false, "print the digest, and the retro's report and action, instead of posting them")
	noRetro := fs.Bool("no-retro", false, "post the digest without running the retro agent")
	botFlag := fs.String("bot", "", "login of the harness account whose comments report runs; the token's owner when empty")
	harnessDir := fs.String("harness", defaultHarnessDir(getenv), "harness directory: claude.yaml gives the default ticket budget, "+knowncauses.File+" the known causes of the problem lines")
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
	log := slog.New(slog.NewTextHandler(stderr, nil))
	return digestJob{
		start: start, client: homeClient, bot: bot, repo: cfg.Repo, serverURL: cfg.URL, harnessDir: *harnessDir,
		days: *days, dryRun: *dryRun, noRetro: *noRetro,
		openSource: func(repo string) (stats.Source, error) { return openSource(cfg, repo) },
		runner: func(agents agent.Config, proj project.Config) agent.Runner {
			return claudeRunner(agents.Claude, proj.Claude.Auth, os.Environ(), getenv, log)
		},
		stdout: stdout, getenv: getenv, log: log,
	}.run(ctx)
}

// digestJob is one `harness digest`, once its flags are read and its forge is open.
type digestJob struct {
	start           time.Time // of the job, for its deadline
	client          forge.Forge
	bot             string
	repo, serverURL string
	harnessDir      string
	days            int
	dryRun, noRetro bool
	// openSource opens a repository of HARNESS_LEARN_REPOS, to read it only; runner runs the retro. Neither
	// is called with --no-retro.
	openSource func(repo string) (stats.Source, error)
	runner     func(agent.Config, project.Config) agent.Runner
	stdout     io.Writer
	getenv     func(string) string
	log        *slog.Logger
}

func (j digestJob) run(ctx context.Context) error {
	to := time.Now()
	from := to.AddDate(0, 0, -j.days)
	before := from.AddDate(0, 0, -j.days)
	// Everything the digest shows is read through one cache; publishing it and the retro use the client.
	cache := digest.NewCache(j.client)
	budgets, err := budgetResolver(ctx, j.client, j.bot, j.harnessDir, j.getenv, j.log)
	if err != nil {
		return err
	}
	budgets.T = cache
	causes := j.causes()
	repo := digest.Collect(ctx, j.repo, cache, j.bot, budgets, signals{budgets}, causes, before, from, to, j.log)
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	repo.Releases = digest.ReadReleases(ctx, os.DirFS(dir), j.client, j.log)
	body := digest.Render([]digest.Repo{repo}, digest.WaitingBefore(ctx, cache, before, from, j.log), from, to, j.serverURL)
	runID := j.getenv("GITHUB_RUN_ID")
	if runID != "" {
		body += fmt.Sprintf("\n<sub>Posted by `harness digest` · [run](%s)</sub>\n", j.client.RunURL(runID))
	}
	title := digest.Title(to)
	var number int64
	if j.dryRun {
		if _, err := fmt.Fprintf(j.stdout, "# %s\n\n%s", title, body); err != nil {
			return err
		}
	} else {
		is, err := digest.Publish(ctx, j.client, title, body)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(j.stdout, "posted #%d: %s\n", is.Number, title); err != nil {
			return err
		}
		number = is.Number
	}
	deadline, err := jobDeadline(j.start, defaultJobTimeout)
	if err != nil {
		return err
	}
	_, memoryLimit := jobMemory("/", j.log) // the retro has no Bash: there is no command to stop
	svc := &dispatch.Service{
		T: j.client, Bot: j.bot, Log: j.log, Repo: j.client.Repo(), Dir: dir,
		RunURL: j.client.RunURL(runID), RunID: runID,
		Deadline: deadline, JobTimeout: defaultJobTimeout, MemoryLimit: memoryLimit,
		Memory: memwatch.Files{Root: "/"},
	}
	learn, learns := digest.ParseLearnRepos(j.getenv(digest.LearnReposVar), j.repo)
	return retroStep{
		svc: svc, src: j.client, repo: repo, body: body, digest: number, to: to, serverURL: j.serverURL,
		off: j.noRetro, paused: isTrue(j.getenv("HARNESS_PAUSED")), dryRun: j.dryRun, stdout: j.stdout,
		plan: func() ([]byte, error) { return os.ReadFile(filepath.Join(dir, digest.PlanFile)) },
		load: func() (agent.Config, func() agent.Runner, error) {
			proj := stats.ReadProject(ctx, j.client, j.log)
			agents, err := retroAgents(j.harnessDir, proj)
			if err != nil {
				return agent.Config{}, nil, err
			}
			return agents, func() agent.Runner { return j.runner(agents, proj) }, nil
		},
		learns: learns, learn: learn,
		sources: digest.SourceReader{
			Open: j.openSource, Causes: causes, Fixes: cache, Bot: j.bot, ServerURL: j.serverURL, From: from, To: to, Now: time.Now, Log: j.log,
		},
	}.run(ctx)
}

// causes is what the digest of the job's repository groups the problem lines with. A list that cannot
// be read is logged and noted in the digest, and never fails the command: `harness validate` is what
// refuses it (#755, NFR-3).
func (j digestJob) causes() digest.KnownCauses {
	list, err := knowncauses.Load(os.DirFS(j.harnessDir))
	if err != nil {
		j.log.Warn("known causes not read: the problems are grouped by exact text", "error", err)
	}
	return digest.KnownCauses{List: list, Err: err, FixesURL: upgrade.HarnessURL, Own: upgrade.IsHarness(j.serverURL, j.repo)}
}

// retroAgents loads the retro's agents with the repository's settings, and its guidelines from the
// current directory, the checkout of the default branch.
func retroAgents(harnessDir string, proj project.Config) (agent.Config, error) {
	agents, err := agent.Load(os.DirFS(harnessDir))
	if err != nil {
		return agent.Config{}, fmt.Errorf("agents: %w", err)
	}
	if agents, err = agents.ForRepo(proj.Repo()); err != nil {
		return agent.Config{}, fmt.Errorf("project.yaml: %w", err)
	}
	return withGuidelines(agents, stats.ProjectFile)
}

// retroStep is the retro after the digest is posted, or printed in a dry run (#435). Its failures are
// noted on the digest issue and logged, never returned: only a failure to print the dry run's output
// is (FR-11, NFR-3).
type retroStep struct {
	svc       *dispatch.Service // the service without its agents and runner, which load gives
	src       digest.Source
	repo      digest.Repo
	body      string
	digest    int64 // the digest issue; 0 in a dry run
	to        time.Time
	serverURL string
	off       bool // --no-retro: no agent run and no note on the digest (FR-2)
	paused    bool
	dryRun    bool
	stdout    io.Writer
	// plan reads docs/plans/harness-improvements.md from the checkout; load gives the agents, and what
	// makes their runner, called only when the agent is to run.
	plan func() ([]byte, error)
	load func() (agent.Config, func() agent.Runner, error)
	// learns tells that the operator lists sources (#840): learn are the ones to read, and sources reads
	// them, until the end this step sets.
	learns  bool
	learn   []digest.LearnRepo
	sources digest.SourceReader
}

// learnMargin is the time kept between the last read of a source and the retro's own timeout, for what
// runAgent does before the call: the attachments of the digest's own evidence (2 minutes at most) and the
// deferred tickets (TD-2 of #840).
const learnMargin = 3 * time.Minute

// run checks, in the order of the ticket's flowchart, --no-retro, the pause, the collection and a quiet
// week, then runs the retro; each skip but --no-retro is noted instead (FR-2, FR-4, FR-13, EC-12). The
// sources are read before the quiet check, once nothing else can stop the retro (TD-3 of #840).
func (st retroStep) run(ctx context.Context) error {
	if st.off {
		return nil
	}
	res := st.retro(ctx)
	if !st.dryRun {
		return nil
	}
	return printRetro(st.stdout, res)
}

func (st retroStep) retro(ctx context.Context) dispatch.RetroResult {
	s := st.svc
	if st.paused {
		return s.RetroNote(ctx, st.digest, dispatch.RetroPausedNote, nil, st.dryRun)
	}
	if st.repo.Err != nil {
		return s.RetroNote(ctx, st.digest, dispatch.RetroInputsNote(st.repo.Err), nil, st.dryRun)
	}
	closed, err := digest.ClosedSince(ctx, st.src, st.to)
	if err != nil {
		s.Log.Error("retro inputs not read", "issue", st.digest, "agent", dispatch.RetroAgent, "error", err)
		return s.RetroNote(ctx, st.digest, dispatch.RetroInputsNote(err), nil, st.dryRun)
	}
	overview, note := st.overview()
	in := digest.RetroInput(st.repo, st.body, closed, overview, note, st.serverURL)
	if !st.learns && in.Quiet() {
		return s.RetroNote(ctx, st.digest, in.QuietNote(), nil, st.dryRun)
	}
	agents, runner, err := st.load()
	if err == nil && st.learns {
		in.Sources, err = st.readSources(ctx, agents)
	}
	if err != nil {
		s.Log.Error("retro not started", "issue", st.digest, "agent", dispatch.RetroAgent, "error", err)
		return s.RetroNote(ctx, st.digest, "The retro could not start: "+err.Error(), nil, st.dryRun)
	}
	if in.Quiet() {
		return s.RetroNote(ctx, st.digest, in.QuietNote(), in.Sources, st.dryRun)
	}
	s.Agents, s.Runner = agents, runner()
	return s.Retro(ctx, st.digest, in, st.dryRun)
}

// readSources reads the sources, and leaves the retro its whole timeout before the job deadline (NFR-1 of
// #840). Its error is a retro that is not defined: no source is read then.
func (st retroStep) readSources(ctx context.Context, agents agent.Config) (*dispatch.RetroSources, error) {
	a, err := agents.Agent(dispatch.RetroAgent)
	if err != nil {
		return nil, err
	}
	reader := st.sources
	reader.End = st.svc.Deadline.Add(-a.Timeout - learnMargin)
	return reader.Read(ctx, st.learn), nil
}

// overview is the plan's Overview section, or why the task has none (EC-11).
func (st retroStep) overview() (text, note string) {
	b, err := st.plan()
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", digest.PlanFile + " was not found in the checkout."
	case err != nil:
		return "", digest.PlanFile + " could not be read: " + err.Error()
	}
	text, ok := digest.PlanOverview(string(b))
	if !ok {
		return "", "The Overview section of " + digest.PlanFile + " was not found."
	}
	return text, ""
}

// printRetro writes a dry run's retro: the action, the report or the failure, and the comment the
// digest issue would get (FR-12).
func printRetro(w io.Writer, res dispatch.RetroResult) error {
	out := fmt.Sprintf("\n# Retro\n\nAction: %s\n", res.Action)
	if res.Title != "" {
		out += fmt.Sprintf("Title: %s\n", res.Title)
	}
	if res.Err != nil {
		out += fmt.Sprintf("Failure: %s\n", res.Err)
	}
	if res.Report != "" {
		out += "\n## Report\n\n" + res.Report + "\n"
	}
	if res.Body != "" && res.Action == dispatch.RetroOpen {
		out += "\n## Issue body\n\n" + res.Body + "\n"
	}
	out += "\n## Comment on the digest\n\n" + res.Comment + "\n"
	_, err := io.WriteString(w, out)
	return err
}
