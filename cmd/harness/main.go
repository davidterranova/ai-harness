// Command harness is the AI harness engine. Inc 1 commands:
//
//	harness validate [--base <git-rev>]   check the workflow catalog, the project config and the eval set (eval/set.yaml)
//	harness sync-labels                   create the managed labels
//	harness sync-board                    create the boards and their columns
//	harness sync-issue --issue <n>        bring one issue in line and move its card
//	harness reconcile [--closed-since 24h] [--stale-after <duration>] labels, boards, every recent issue, deferred runs, stale runs (after 70m, or more with runners.agent.timeout)
//	harness dispatch --issue <n> [--job-timeout 55m]  answer /ai commands and run the agent a ticket's state needs (the rendered workflow passes runners.agent.timeout)
//	harness dispatch --plan --issue <n>   print due=true when a dispatch would do anything now, else due=false; writes nothing, runs no agent
//	harness onboard [flags] <owner/repo>  prepare a repository for the harness (operator's token)
//	harness onboard-request --issue <n> [--comment <id> | --opener <login>]  answer an onboarding request issue (the onboard workflow; operator's ONBOARD_* credentials)
//	harness upgrade [flags] <owner/repo>  bring an onboarded repository to a newer release with one pull request (operator's token)
//	harness new-release                   print the newest release when it is newer than this engine and the repository takes proposals (its upgrade job)
//	harness digest [--days 7] [--dry-run] post the weekly digest of this repository
//	harness stats [--since YYYY-MM-DD] [--by ticket|agent|model|workflow|week] [--format md|json|csv]  print spend against budget and run totals
//	harness workflows [--base <git-rev>]  this repository's open tickets per workflow version; fails if a removed one is in use
//	harness claude-version                print the Claude Code CLI version the catalog pins (claude.yaml)
//	harness version [--json]              print the engine version; --json prints {"version":"v0.8.1"}
//	harness clone [--depth N] <dir>       clone the job's repository with the bot's credentials, kept out of the checkout
//	harness doctor [--base <branch>]      the preflight of the agent runs (sandbox, shell prefix, git, base, checks, subagents); no Claude call
//	harness check-hook --config <file>    the Stop hook of an agent call: run the checks or the TEST: command (the engine passes it to the CLI)
//
// Commands that talk to the platform read FORGE_KIND (gitea, the default), FORGE_URL, FORGE_TOKEN
// and FORGE_REPO (owner/name); each FORGE_* falls back to its GITEA_* name. On GitHub, a GitHub App
// replaces FORGE_TOKEN: FORGE_APP_ID and FORGE_APP_KEY, the engine minting its tokens. The harness
// directory (workflows, agents, prompts, claude.yaml) is --harness, or $HARNESS_HOME, or ./harness.
// dispatch also reads GITHUB_RUN_ID to link the run log, and passes the environment, with the
// Claude token, to the claude CLI.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	// The reset time of the usage limit names a zone (FR-3), which must load where the runner has no
	// zone database.
	_ "time/tzdata"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/eval"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/mockstore"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr, os.Getenv); err != nil {
		if errors.Is(err, errScoutRefused) {
			// The reason is on stderr already; status 2 is the hook's block (#468).
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "harness:", err)
		os.Exit(1)
	}
}

type options struct {
	harnessDir  string
	projectFile string
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	if len(args) == 0 {
		return errors.New("usage: harness <validate|sync-labels|sync-board|sync-issue|sync-pull|reconcile|dispatch|onboard|onboard-request|upgrade|digest|stats|eval|workflows|doctor|check-hook|claude-version|version> [flags]")
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "version":
		return runVersion(rest, stdout, stderr)
	case "claude-version":
		return runClaudeVersion(rest, stdout, stderr, getenv)
	case "onboard":
		return runOnboard(ctx, rest, stdout, stderr, getenv)
	case "onboard-request":
		return runOnboardRequest(ctx, rest, stdout, stderr, getenv)
	case "upgrade":
		return runUpgrade(ctx, rest, stdout, stderr, getenv)
	case "new-release":
		return runNewRelease(ctx, rest, stdout, stderr, getenv)
	case "digest":
		return runDigest(ctx, rest, stdout, stderr, getenv)
	case "stats":
		return runStats(ctx, rest, stdout, stderr, getenv)
	case "workflows":
		return runWorkflows(ctx, rest, stdout, stderr, getenv)
	case "clone":
		return runClone(ctx, rest, stdout, stderr, getenv)
	case "eval":
		return runEval(ctx, rest, stdout, stderr, getenv)
	case "check-hook":
		return runCheckHook(ctx, rest, os.Stdin, stdout, stderr)
	case "sandbox-exec":
		return runSandboxExec(ctx, rest, stderr)
	case "doctor":
		return runDoctor(ctx, rest, stdout, stderr, getenv)
	case agent.ScoutGuardSubcommand:
		return runScoutGuard(os.Stdin, stderr)
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var opt options
	fs.StringVar(&opt.harnessDir, "harness", defaultHarnessDir(getenv), "harness directory: workflows/, agents/, prompts/, claude.yaml")
	fs.StringVar(&opt.projectFile, "project", ".ai-harness/project.yaml", "project config file")
	base := fs.String("base", "", "validate: git revision whose workflow files must be unchanged (D10)")
	issue := fs.Int64("issue", 0, "sync-issue, dispatch: issue number")
	pull := fs.Int64("pull", 0, "sync-pull: pull request number")
	sender := fs.String("sender", "", "sync-issue: login of the user whose change triggered the sync; changes by the harness account itself are not checked against the workflow's transitions")
	closedSince := fs.Duration("closed-since", 24*time.Hour, "reconcile: also sync issues closed within this duration")
	staleAfter := fs.Duration(staleAfterFlag, dispatch.StaleAfter(defaultJobTimeout), "reconcile: fail the runs still working after this long. When not passed, it depends on runners.agent.timeout of the project config (55 minutes when not set): that limit plus 15 minutes, and at least 70 minutes")
	jobTimeout := fs.Duration("job-timeout", defaultJobTimeout, "dispatch: the agents job's time limit (its timeout-minutes, which runners.agent.timeout of the project config sets when the workflow is rendered; dispatch itself does not read that key). No agent or check runs past this time minus a 5-minute reserve, counted from the start of the command")
	plan := fs.Bool("plan", false, "dispatch: only print whether work is due (due=true or due=false); nothing is written and no agent, sandbox or Claude credential is needed")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))

	if cmd == "dispatch" {
		return runDispatch(ctx, opt, *issue, *jobTimeout, *plan, time.Now(), stdout, log, getenv)
	}

	cat, proj, err := loadConfig(opt)
	if cmd == "validate" {
		if err != nil {
			return err
		}
		agents, err := agent.Load(os.DirFS(opt.harnessDir))
		if err != nil {
			return fmt.Errorf("agents: %w", err)
		}
		// The ceiling in force depends on harness/claude.yaml, which project.Decode does not know.
		if err := proj.CheckSizeBudgets(agents.Claude.TicketBudgetUSD, agents.Claude.MaxTicketBudgetUSD); err != nil {
			return fmt.Errorf("%s: %w", opt.projectFile, err)
		}
		for _, name := range slices.Sorted(maps.Keys(proj.Agents)) {
			if _, err := agents.Agent(name); err != nil {
				return fmt.Errorf("%s: agents: %w", opt.projectFile, err)
			}
		}
		if agents, err = forRepo(agents, proj, opt.projectFile); err != nil {
			return err
		}
		if agents, err = withGuidelines(agents, opt.projectFile); err != nil {
			return err
		}
		if err := checkAgentsExist(cat, agents); err != nil {
			return err
		}
		if _, err := agents.CLIVersion(); err != nil {
			return err
		}
		if _, _, err := eval.LoadSet(os.DirFS(opt.harnessDir)); err != nil {
			return err
		}
		if *base != "" {
			removed, err := checkImmutable(ctx, *base, filepath.Join(opt.harnessDir, "workflows"))
			if err != nil {
				return err
			}
			for _, p := range removed {
				if _, err := fmt.Fprintf(stdout, "removed %s: `harness workflows --base %s` checks that no open ticket is pinned to it\n", p, *base); err != nil {
					return err
				}
			}
		}
		_, err = fmt.Fprintf(stdout, "ok: %d workflow version(s), %d agent(s), default %s\n", len(cat.All()), len(agents.Names()), proj.DefaultWorkflow)
		return err
	}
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
	svc := boardsync.New(client, cat, proj, log)
	// The agents tell the next-actions block which states take `/ai approve` and `/ai fix`. Without
	// them the block is still written, without those two commands.
	agents, agentsErr := agent.Load(os.DirFS(opt.harnessDir))
	if agentsErr != nil {
		log.Warn("agents not loaded; the next-actions block omits /ai approve and /ai fix", "error", agentsErr)
	} else {
		svc.Plans = agents.Plans
	}
	next := newNextActions(cat, proj, svc.Plans, log)
	partsDone := dispatch.PartsDone{T: client, Catalog: cat, Next: next, Log: log}
	// A split ticket that a sync closes gets its cost section refreshed; the reconcile refreshes none.
	// The budgets come from the agents' config, so without it there is no refresh.
	var costs func(context.Context, int64)
	if agentsErr == nil {
		costs = costRefresher(client, agents, cat, proj, getenv, log)
		// Under `auto`, a part whose merge pass conflicts goes to an agents job (#569); the budget check
		// needs the agents' config.
		partsDone.Handoff = conflictHandoff(client, agents, cat, proj, getenv, log)
	}
	// newEngine is the dispatcher of the steps that start or watch agent runs from here, nil without the
	// agents' config.
	newEngine := func(bot string) *dispatch.Service {
		if agentsErr != nil {
			return nil
		}
		return &dispatch.Service{
			T: client, Merges: client, Agents: agents, Bot: bot, Log: log, Repo: client.Repo(),
			AllowedUsers: allowedUsers(getenv), LabelJobs: startsLabelJobs(client.Kind()),
			States: &dispatch.StateRunner{Catalog: cat, Project: proj},
		}
	}

	switch cmd {
	case "sync-labels":
		return svc.SyncLabels(ctx)
	case "sync-board":
		return svc.SyncBoards(ctx)
	case "sync-issue":
		if *issue <= 0 {
			return errors.New("sync-issue: --issue is required")
		}
		bot, err := client.Login(ctx)
		if err != nil {
			return err
		}
		// The sync reads the label history to tell a person's change from the bot's, so a late run
		// does not revert what the bot did since. The next-actions block of a pull request is written
		// into the harness's own pull requests only.
		svc.Bot, next.Bot = bot, bot
		svc.Autonomy = levelReader(client, cat, proj, bot, getenv, log)
		next.Autonomy = svc.Autonomy
		if agentsErr == nil {
			svc.Approval = approvalReader(client, cat, proj, agents, bot, getenv, log)
			next.Approval = svc.Approval
			// The event of this sync also starts an agents job, which starts an agent that is due.
			svc.Facts = turnFacts(client, cat, proj, agents, bot, true, getenv, log)
			next.Facts = svc.Facts
		}
		actor := ""
		if *sender != "" && !strings.EqualFold(*sender, bot) {
			actor = workflow.ActorHuman
		}
		res, err := svc.SyncIssue(ctx, *issue, actor, true)
		if err != nil {
			return err
		}
		// Labels the ticket ai/queued while its agent run waits for a runner; a failure is only logged. The
		// badge below shows it.
		if queue := queueService(newEngine(bot), getenv("HARNESS_PAUSED"), svc.EnsureAgentLabel, log); queue != nil {
			queue.QueueTicket(ctx, *issue)
		}
		// The split message of the parent shows this part's state; a failure is only logged.
		dispatch.SplitBadges{T: client, Catalog: cat, Bot: bot, Log: log}.AfterChange(ctx, *issue)
		// A closed part may be the last one of a split ticket.
		partsDone.Cost = costs
		if err := partsDone.AfterClose(ctx, *issue); err != nil {
			return err
		}
		// The mock-ups of a closed ticket are removed. A failure is only logged: the reconcile sweeps.
		if cleaner, ok, err := mockCleaner(client, log, getenv); err != nil {
			log.Warn("mock-ups not removed", "issue", *issue, "error", err)
		} else if ok {
			if err := cleaner.Ticket(ctx, *issue); err != nil {
				log.Warn("mock-ups not removed", "issue", *issue, "error", err)
			}
		}
		// A ticket closed by a merge may lack the CI changes its pull request handed over.
		if err := (dispatch.HandoffCheck{T: client, Bot: bot, Log: log}).AfterClose(ctx, *issue); err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "#%d skipped=%t changes=[%s]\n", res.Number, res.Skipped, strings.Join(res.Changes, " "))
		return err
	case "sync-pull":
		if *pull <= 0 {
			return errors.New("sync-pull: --pull is required")
		}
		// A part whose pull request merged into a branch other than the default one is not closed by
		// the platform. When it merged into its ticket's parent branch, the other parts get that
		// branch, merged in a clone of the repository of their own.
		partsDone.Copy = mergeCopy(cloneURL(cfg), client, log)
		partsDone.Cost = costs
		// The merge may close or move tickets, whose label needs/you follows; the event also starts an agents job.
		if agentsErr == nil {
			if bot, err := client.Login(ctx); err != nil {
				log.Warn("the label may stay as it is until the reconcile", "label", nextactions.LabelNeedsYou, "error", err)
			} else {
				next.Facts = turnFacts(client, cat, proj, agents, bot, true, getenv, log)
			}
		}
		if err := partsDone.AfterMerge(ctx, *pull); err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "pull request #%d checked\n", *pull)
		return err
	case "reconcile":
		bot, err := client.Login(ctx)
		if err != nil {
			return err
		}
		svc.Bot, next.Bot = bot, bot // the harness's own pull requests get the next-actions block
		svc.Autonomy = levelReader(client, cat, proj, bot, getenv, log)
		next.Autonomy = svc.Autonomy
		if agentsErr == nil {
			svc.Approval = approvalReader(client, cat, proj, agents, bot, getenv, log)
			next.Approval = svc.Approval
			next.Facts = turnFacts(client, cat, proj, agents, bot, startsLabelJobs(client.Kind()), getenv, log)
		}
		// The engine of the passes that need the agents; nil without their config, which holds the budgets.
		engine := newEngine(bot)
		if engine != nil {
			engine.NoAgentsJob = true
		}
		failed := 0
		queue := queueService(engine, getenv("HARNESS_PAUSED"), svc.EnsureAgentLabel, log)
		if err := reconcileQueued(ctx, queue, stdout, func() error {
			synced, f, err := svc.Reconcile(ctx, time.Now().Add(-*closedSince))
			if err != nil {
				return err
			}
			failed = f
			_, err = fmt.Fprintf(stdout, "reconciled %d issue(s), %d failed\n", synced, failed)
			return err
		}); err != nil {
			return err
		}
		// Before the sweep, so a failed sweep holds back no wake. A ticket that cannot be woken does not
		// keep the others, nor the rest of the reconcile, from running.
		var partErrs []error
		// Removes the mock-ups of closed tickets, also those whose close event was missed.
		if cleaner, ok, err := mockCleaner(client, log, getenv); err != nil {
			partErrs = append(partErrs, err)
		} else if ok {
			if err := cleaner.Sweep(ctx); err != nil {
				partErrs = append(partErrs, fmt.Errorf("mock-ups: %w", err))
			}
		}
		woke, err := dispatch.WakeDeferred(ctx, client, bot, time.Now(), log)
		if err != nil {
			partErrs = append(partErrs, fmt.Errorf("deferred runs: %w", err))
		}
		if _, err := fmt.Fprintf(stdout, "woke %d deferred run(s)\n", woke); err != nil {
			return err
		}
		// A ticket that cannot be swept does not keep the others from it; its error is returned at the end.
		swept, err := dispatch.Sweep{T: client, Bot: bot, Catalog: cat, Next: next, Log: log}.Run(ctx, time.Now(), staleLimit(fs, *staleAfter, proj))
		if err != nil {
			partErrs = append(partErrs, fmt.Errorf("sweep: %w", err))
		}
		if err := printSweep(stdout, swept); err != nil {
			return err
		}
		// Shows each part's state on the split messages of its parent; a failure is only logged.
		dispatch.SplitBadges{T: client, Catalog: cat, Bot: bot, Log: log}.Reconcile(ctx, time.Now().Add(-*closedSince))
		// One working copy for the passes below, cloned only when one of them asks for it (#571).
		sharedCopy, closeCopy := dispatch.ShareCopy(mergeCopy(cloneURL(cfg), client, log))
		defer closeCopy()
		partsDone.Copy = sharedCopy
		if err := reconcileParts(ctx, partsDone, engine, getenv("HARNESS_PAUSED"), log); err != nil {
			partErrs = append(partErrs, err)
		}
		// Under `auto`, a failed CI on a head the engine pushed, or on one that only merges the base on top
		// of it, starts a fix round (#557, #658). The working copy is cloned for the second kind only.
		if engine == nil {
			log.Warn("CI fix rounds skipped: the agents are not loaded, so no budget can be read", "error", agentsErr)
		} else {
			started, err := engine.StartCIFixes(ctx, sharedCopy)
			if err != nil {
				partErrs = append(partErrs, fmt.Errorf("CI fix rounds: %w", err))
			}
			if _, err := fmt.Fprintf(stdout, "started %d CI fix round(s)\n", started); err != nil {
				return err
			}
			// Under `auto`, a ticket's pull request into the trunk that conflicts with it is handed over
			// to an agents job, or its held run is told once per tip (#571).
			if err := engine.TrunkConflicts(ctx, sharedCopy); err != nil {
				partErrs = append(partErrs, fmt.Errorf("conflicts with the trunk: %w", err))
			}
		}
		// Last, once no step can change a ticket any more; a failure is only logged.
		reconcileNeedsYou(ctx, client, *next, engine, sharedCopy)
		if err := errors.Join(partErrs...); err != nil {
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

// newNextActions is the block builder of the stale-run sweep and of the end of split tickets. What it
// takes from the project must match what board sync and the dispatcher read there, or each rewrites
// the block of the other. The caller sets the bot and the readers once it knows the bot.
func newNextActions(cat workflow.Catalog, proj project.Config, plans func(agent string) bool, log *slog.Logger) *dispatch.NextActions {
	return &dispatch.NextActions{Catalog: cat, Enabled: proj.Enabled, Plans: plans, Log: log, OptIn: proj.OptInTests}
}

// runDispatch answers /ai commands. It needs the agents but no project config (which, when there is
// one, can choose the Claude credential), so it also works in a repository that is not onboarded yet.
// With plan, it only tells whether there is work (planDispatch).
func runDispatch(ctx context.Context, opt options, issue int64, jobTimeout time.Duration, plan bool, start time.Time, stdout io.Writer, log *slog.Logger, getenv func(string) string) error {
	if issue <= 0 {
		return errors.New("dispatch: --issue is required")
	}
	if plan {
		// A refused label change is logged as a failure by the step itself: every entry says why.
		log = log.With("mode", "plan")
	}
	deadline, err := jobDeadline(start, jobTimeout)
	if err != nil {
		return err
	}
	log.Info("job deadline", "deadline", deadline.Format(time.RFC3339), "job_timeout", jobTimeout.String())
	conf, err := loadDispatch(opt)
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
	d, err := newDispatcher(ctx, client, conf, log, getenv)
	if err != nil {
		return err
	}
	d.Deadline, d.JobTimeout = deadline, jobTimeout
	if plan {
		return planDispatch(ctx, d, issue, stdout)
	}
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	// The sandbox's policy is settled here, once, from the project.yaml loaded above (TD-8), and probed
	// before any agent call (TD-9).
	sb, stopSandbox := startSandbox(ctx, conf.proj.Sandbox.AllowDomains, sandbox.HostSystem(), issue, log)
	defer stopSandbox()
	d.Runner = sandboxedRunner(claudeRunner(conf.agents.Claude, conf.proj.Claude.Auth, os.Environ(), getenv, log), sb)
	d.Mocks = mockPublisher(client.Repo(), log, getenv)
	d.Dir = dir
	// Before the first agent call of each run base and subagent plan, at no Claude cost (#474).
	d.Preflight = newPreflight(sb, conf.proj.Checks)
	// Before each agent call that relies on full texts, inside the job's sandbox (#548).
	d.TextProbe = newTextProbe(sb)
	work := gitops.Repo{
		// Asked before each fetch and push: a GitHub App's token is renewed mid-run (G14).
		Dir: dir, Credentials: client.GitCredentials,
		// The auth header goes to the forge only, never to a host the checkout's .git/config names (TD-7).
		ForgeURL:   cfg.URL,
		AuthorName: d.Bot, AuthorEmail: client.CommitEmail(d.Bot),
	}
	// `/ai ask` on a pull request fetches its branch, onboarded or not.
	d.Work = work
	// Under `auto`, the engine works in a clone of its own to merge a ready part (#695).
	d.Copy = mergeCopy(cloneURL(cfg), client, log)
	if conf.onboarded {
		d.States = &dispatch.StateRunner{Catalog: conf.cat, Project: conf.proj, Checks: newCheckRunner(sb), Work: work}
	}
	return answerIssue(ctx, d, issue, stdout)
}

// answerIssue is the work of an agents job on an issue or pull request (runJob), and prints what it did.
func answerIssue(ctx context.Context, d jobRunner, issue int64, stdout io.Writer) error {
	n, ticket, ran, err := runJob(ctx, d, issue)
	if err != nil {
		return err
	}
	if ticket == 0 {
		_, err = fmt.Fprintf(stdout, "#%d: answered %d command(s); not linked to a ticket\n", issue, n)
		return err
	}
	_, err = fmt.Fprintf(stdout, "#%d: answered %d command(s); ticket #%d, state agent ran: %t\n", issue, n, ticket, ran)
	return err
}

// stepRunner is what runSteps needs of the dispatcher.
type stepRunner interface {
	issueRunner
	HandleIssue(ctx context.Context, number int64) (int, error)
}

// jobRunner is what runJob needs of the dispatcher.
type jobRunner interface {
	stepRunner
	SettleQueue(ctx context.Context, number int64)
	SettleTickets(ctx context.Context, ticket int64)
}

// dispatchConfig is the configuration of a dispatch, with or without --plan.
type dispatchConfig struct {
	agents agent.Config
	cat    workflow.Catalog
	proj   project.Config
	// onboarded tells whether the repository has a project.yaml: without one, cat and proj are empty.
	onboarded bool
}

// loadDispatch reads the agents, the project config and the repository's guidelines, before any run.
func loadDispatch(opt options) (dispatchConfig, error) {
	var c dispatchConfig
	var err error
	if c.agents, err = agent.Load(os.DirFS(opt.harnessDir)); err != nil {
		return c, fmt.Errorf("agents: %w", err)
	}
	// The project config is read first: its claude.auth decides which credential the agents get, and
	// a value it sets that is invalid, or a model it names that resolves to nothing, ends the job here,
	// before any run.
	if _, statErr := os.Stat(opt.projectFile); statErr == nil {
		if c.cat, c.proj, err = loadConfig(opt); err != nil {
			return c, err
		}
		if c.agents, err = forRepo(c.agents, c.proj, opt.projectFile); err != nil {
			return c, err
		}
		c.onboarded = true
	}
	// Read once, here: the checkout is still the default branch, and a run may switch it to a pull
	// request's branch, whose guidelines must not reach an agent.
	c.agents, err = withGuidelines(c.agents, opt.projectFile)
	return c, err
}

// newDispatcher is the part of the dispatcher that needs the platform and the configuration only: no
// sandbox, no Claude credential and no working copy, which runDispatch adds and --plan does without.
func newDispatcher(ctx context.Context, client forge.Forge, c dispatchConfig, log *slog.Logger, getenv func(string) string) (*dispatch.Service, error) {
	bot, err := client.Login(ctx)
	if err != nil {
		return nil, err
	}
	d := &dispatch.Service{
		// Under `auto`, the engine merges a ready part (#695).
		T: client, Merges: client, Agents: c.agents, Bot: bot, Log: log, Repo: client.Repo(),
		AllowedUsers: allowedUsers(getenv),
		Paused:       isTrue(getenv("HARNESS_PAUSED")),
		RunURL:       client.RunURL(getenv("GITHUB_RUN_ID")),
		RunID:        getenv("GITHUB_RUN_ID"),
		LabelJobs:    startsLabelJobs(client.Kind()),
	}
	if c.onboarded {
		d.States = &dispatch.StateRunner{Catalog: c.cat, Project: c.proj}
		d.EnsureVersionLabels = boardsync.New(client, c.cat, c.proj, log).EnsureVersionLabels
	}
	return d, nil
}

// planDispatch is `harness dispatch --plan` (#712): it runs the steps of the dispatch with every write
// refused, and prints one line, due=true when one was refused, else due=false. A step that failed on a
// read leaves the question open when nothing was refused: it prints nothing and returns the error, so
// the workflow cannot take it for "not due".
func planDispatch(ctx context.Context, d *dispatch.Service, issue int64, stdout io.Writer) error {
	plan, guarded := dispatch.NewPlan(d)
	_, _, _, err := runSteps(ctx, guarded, issue)
	due, step, operation := plan.Due()
	if err != nil {
		if !due {
			return fmt.Errorf("dispatch --plan: cannot tell whether work is due on #%d: %w", issue, err)
		}
		d.Log.Info("the steps ended early", "issue", issue, "error", err)
	}
	d.Log.Info("dispatch planned", "issue", issue, "due", due, "step", step, "operation", operation)
	_, err = fmt.Fprintf(stdout, "due=%t\n", due)
	return err
}

// runJob runs the steps of a dispatch. Whatever they gave, the job ends by settling ai/queued on the ticket
// (#711), then by bringing the label needs/you, which follows the ai/* label, up to date (#715). Neither is
// a step, so that --plan, which runs runSteps, never takes them for work: a label left behind is put right
// by the reconcile, and is not worth an agent runner.
func runJob(ctx context.Context, d jobRunner, issue int64) (answered int, ticket int64, ran bool, err error) {
	answered, ticket, ran, err = runSteps(ctx, d, issue)
	d.SettleQueue(ctx, issue)
	d.SettleTickets(ctx, ticket)
	return answered, ticket, ran, err
}

// runSteps runs every step of a dispatch: the commands of the issue, then runIssue. It returns the
// number of commands answered, then what runIssue returns. dispatchSteps, in internal/dispatch/plan_test.go,
// repeats the steps of runSteps, runIssue and runTicket for TestThePlanAgreesWithTheDispatch: change them
// together.
func runSteps(ctx context.Context, d stepRunner, issue int64) (answered int, ticket int64, ran bool, err error) {
	if answered, err = d.HandleIssue(ctx, issue); err != nil {
		return answered, 0, false, err
	}
	ticket, ran, err = runIssue(ctx, d, issue)
	return answered, ticket, ran, err
}

// issueRunner is what runIssue needs of the dispatcher.
type issueRunner interface {
	opener
	AfterClose(ctx context.Context, number int64) error
	AutoResolveAfterMerge(ctx context.Context, number int64) error
	Ticket(ctx context.Context, number int64) (int64, error)
}

// runIssue does what follows the commands of an issue or pull request. On a closed one, AfterClose
// closes a merged part and moves the waiting parts the close unblocks. Then the ticket's steps run
// (runTicket); state agents work on the ticket, which for a pull request is the ticket it implements.
// The agents of the parts moved so far run even when there is no ticket or a step failed. It returns
// the ticket, 0 when the issue is linked to none, and whether its state agent ran.
func runIssue(ctx context.Context, d issueRunner, issue int64) (int64, bool, error) {
	closedErr := d.AfterClose(ctx, issue)
	// Under `auto`, the parts with the same base as a merged pull request get their conflict resolved (#569).
	closedErr = errors.Join(closedErr, d.AutoResolveAfterMerge(ctx, issue))
	ticket, err := d.Ticket(ctx, issue)
	switch {
	case errors.Is(err, forge.ErrNotFound):
		return 0, false, errors.Join(closedErr, d.RunOpened(ctx))
	case err != nil:
		return 0, false, errors.Join(closedErr, err, d.RunOpened(ctx))
	}
	ran, err := runTicket(ctx, d, ticket)
	return ticket, ran, errors.Join(closedErr, err)
}

// claudeRunner runs agents with the Claude CLI. The agent never gets the platform token (the engine
// does every write, D5), nor the Claude credential of the mode the repository did not choose: that
// is the project's claude.auth, else the harness's default. A credential that is missing or of the
// wrong kind fails every run with the reason instead. With HARNESS_INSTALL_CLAUDE=true, which the
// generated workflows set, the first agent run installs the CLI the catalog pins; without it, the
// machine's own claude runs, as in the runner image or on a workstation.
func claudeRunner(claude agent.Claude, projectAuth string, env []string, getenv func(string) string, log *slog.Logger) agent.Runner {
	auth := claude.ResolveAuth(projectAuth)
	if err := agent.CheckToken(auth, getenv(agent.SecretFor(auth))); err != nil {
		// Answer every pending command with the reason, so it shows on the issue, not only in the log.
		log.Error("claude credential rejected before any run", "auth", auth, "error", err)
		return agent.FailingRunner{Err: err}
	}
	cli := &agent.ClaudeCLI{Env: envWithout(env, append(slices.Clone(forge.TokenVars), mockstore.SecretVars...)...), Auth: auth, Transcript: os.Stderr}
	// The Stop hook runs this very executable, by its absolute path, not a harness found on PATH (#423).
	if exe, err := os.Executable(); err != nil {
		log.Error("harness executable not found; calls with a stop hook fail to start", "error", err)
	} else {
		cli.HookExe = exe
	}
	if getenv("HARNESS_INSTALL_CLAUDE") != "true" {
		return cli
	}
	if claude.CLIVersion == "" {
		return agent.FailingRunner{Err: errors.New("HARNESS_INSTALL_CLAUDE is true, but claude.yaml pins no cli.version to install")}
	}
	cli.Installer = &agent.ClaudeInstaller{
		Version: claude.CLIVersion, URL: getenv("HARNESS_CLAUDE_INSTALLER_URL"), Home: getenv("HOME"),
		Env: cli.Env, RetryWait: 5 * time.Second, Log: log,
	}
	return cli
}

// defaultJobTimeout is the timeout-minutes of the agents job in the workflow of a repository that sets no
// runners.agent.timeout. A dispatch without --job-timeout uses it whatever project.yaml says: the
// platform stops the job at the limit of the workflow in place, which may not be rendered again yet.
const defaultJobTimeout = project.DefaultAgentJobTimeout

const staleAfterFlag = "stale-after"

// staleLimit is the age past which the reconcile fails a run: the value of --stale-after when it was on
// the command line, 0 included, else what the repository's agents job limit asks for.
func staleLimit(fs *flag.FlagSet, passed time.Duration, proj project.Config) time.Duration {
	limit := dispatch.StaleAfter(proj.AgentJobTimeout())
	fs.Visit(func(f *flag.Flag) {
		if f.Name == staleAfterFlag {
			limit = passed
		}
	})
	return limit
}

// jobDeadline is when no agent or check may run any more: the start of the command plus the job's
// time limit, less the reserve the engine needs after the last agent. A limit that leaves no time is
// refused, not read as "no limit".
func jobDeadline(start time.Time, jobTimeout time.Duration) (time.Time, error) {
	if jobTimeout <= dispatch.JobReserve {
		return time.Time{}, fmt.Errorf("dispatch: --job-timeout %s must be longer than the %s the engine keeps in reserve", jobTimeout, dispatch.JobReserve)
	}
	return start.Add(jobTimeout - dispatch.JobReserve), nil
}

// opener is what runTicket needs of the dispatcher: the steps a ticket goes through in one job.
type opener interface {
	Rework(ctx context.Context, ticket int64) (bool, error)
	AutoResolve(ctx context.Context, ticket int64) error
	RunState(ctx context.Context, ticket int64) (bool, error)
	MergeReady(ctx context.Context, ticket int64) error
	RunOpened(ctx context.Context) error
}

// runTicket reworks the ticket, runs its state agent, then starts the fix parts opened so far. A part
// opened above starts here, not on its label event, which GitHub does not raise, so RunOpened runs
// even when Rework or RunState failed (a part may be open already); both errors are returned. Between
// the two, under `auto`, the engine resolves the conflict of a part with its parent branch (#569), or
// of the ticket's pull request with the trunk (#571), so
// a due reviewer reads an up-to-date branch; its failure does not hold back the state run. Last of the
// ticket's steps, whatever the others gave, the engine merges the ticket's part when it is ready (#695);
// the parts that this merge unblocks start with the opened ones.
func runTicket(ctx context.Context, d opener, ticket int64) (bool, error) {
	var ran bool
	_, err := d.Rework(ctx, ticket)
	if err == nil {
		autoErr := d.AutoResolve(ctx, ticket)
		ran, err = d.RunState(ctx, ticket)
		err = errors.Join(autoErr, err)
	}
	if mergeErr := d.MergeReady(ctx, ticket); mergeErr != nil {
		err = errors.Join(err, mergeErr)
	}
	if openedErr := d.RunOpened(ctx); openedErr != nil {
		err = errors.Join(err, openedErr)
	}
	return ran, err
}

// checkTimeout bounds one project check.
const checkTimeout = dispatch.CheckTimeout

// checkAgentsExist makes sure every agent a workflow state starts is defined.
func checkAgentsExist(cat workflow.Catalog, agents agent.Config) error {
	var errs []error
	for _, w := range cat.All() {
		for _, name := range w.Agents() {
			a, err := agents.Agent(name)
			if err != nil {
				errs = append(errs, fmt.Errorf("workflow %s: %w", w.Ref(), err))
				continue
			}
			if !a.CanOpenPR && !a.CanReview && !a.CanReproduce && !a.CanRefine && !a.CanDesign && !a.CanUX {
				errs = append(errs, fmt.Errorf("workflow %s: agent %s runs on a state but has none of can.open_pr, can.review, can.reproduce, can.refine and can.design", w.Ref(), name))
			}
		}
		// A state's prompt and model overrides must resolve too, or the run fails when it starts.
		for _, st := range w.States {
			if h := st.OnEnter; h != nil && (h.Prompt != "" || h.Model != "") {
				if _, err := agents.WithOverrides(h.Agent, h.Prompt, h.Model); err != nil {
					errs = append(errs, fmt.Errorf("workflow %s, state %s: %w", w.Ref(), st.ID, err))
				}
			}
		}
	}
	return errors.Join(errs...)
}

func envWithout(env []string, names ...string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		drop := false
		for _, n := range names {
			if strings.HasPrefix(kv, n+"=") {
				drop = true
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return out
}

// forRepo applies the repository's project.yaml to the harness's agents (agent.Config.ForRepo); its
// errors name the file and the key.
func forRepo(agents agent.Config, proj project.Config, projectFile string) (agent.Config, error) {
	merged, err := agents.ForRepo(proj.Repo())
	if err != nil {
		return agent.Config{}, fmt.Errorf("%s: %w", projectFile, err)
	}
	return merged, nil
}

// withGuidelines sets the repository's guidelines on the agents (agent.Config.WithGuidelines), from the
// directory beside the project file, which need not exist. Its errors name each refused entry.
func withGuidelines(agents agent.Config, projectFile string) (agent.Config, error) {
	dir := filepath.Dir(projectFile)
	return agents.WithGuidelines(os.DirFS(dir), dir)
}

func loadConfig(opt options) (workflow.Catalog, project.Config, error) {
	dir := filepath.Join(opt.harnessDir, "workflows")
	cat, err := workflow.LoadCatalog(os.DirFS(dir))
	if err != nil {
		return workflow.Catalog{}, project.Config{}, fmt.Errorf("workflow catalog %s: %w", dir, err)
	}
	raw, err := os.ReadFile(opt.projectFile)
	if err != nil {
		return workflow.Catalog{}, project.Config{}, err
	}
	proj, err := project.Decode(raw)
	if err != nil {
		return workflow.Catalog{}, project.Config{}, fmt.Errorf("%s: %w", opt.projectFile, err)
	}
	if proj, err = proj.Resolve(cat); err != nil {
		return workflow.Catalog{}, project.Config{}, fmt.Errorf("%s: %w", opt.projectFile, err)
	}
	return cat, proj, nil
}

// checkImmutable compares the workflow files of the base revision with the working tree.
// checkImmutable compares the workflow files with the base revision: it fails on a changed file,
// and returns the removed ones.
func checkImmutable(ctx context.Context, base, dir string) ([]string, error) {
	out, err := exec.CommandContext(ctx, "git", "ls-tree", "-r", "--name-only", base, "--", dir).Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-tree %s: %w", base, err)
	}
	published, current := map[string][]byte{}, map[string][]byte{}
	for _, p := range strings.Fields(string(out)) {
		if !strings.HasSuffix(p, ".yaml") {
			continue
		}
		raw, err := exec.CommandContext(ctx, "git", "show", base+":"+p).Output()
		if err != nil {
			return nil, fmt.Errorf("git show %s:%s: %w", base, p, err)
		}
		published[p] = raw
		if now, err := os.ReadFile(p); err == nil {
			current[p] = now
		}
	}
	removed, err := workflow.CheckImmutable(published, current)
	return removed, errors.Join(err, checkNotRetired(ctx, base, dir, published))
}

// checkNotRetired fails when a workflow file is added that the base branch had at any time: a
// retired version number is never published again, since closed tickets still carry its label.
func checkNotRetired(ctx context.Context, base, dir string, published map[string][]byte) error {
	files, err := filepath.Glob(filepath.Join(dir, "*", "*.yaml"))
	if err != nil {
		return err
	}
	var errs []error
	for _, p := range files {
		if _, ok := published[p]; ok {
			continue
		}
		out, err := exec.CommandContext(ctx, "git", "log", "-1", "--format=%h", base, "--", p).Output()
		if err != nil {
			return fmt.Errorf("git log %s -- %s: %w", base, p, err)
		}
		if h := strings.TrimSpace(string(out)); h != "" {
			errs = append(errs, fmt.Errorf("%s: this version was published before (last in %s) and retired; closed tickets still carry its label, so give the new version a number never used", p, h))
		}
	}
	return errors.Join(errs...)
}

// printSweep writes what the sweep did: the runs the age rule failed, and the lost runs it re-ran or
// failed.
func printSweep(w io.Writer, r dispatch.SweepResult) error {
	_, err := fmt.Fprintf(w, "failed %d run(s) that never reported\nre-ran %d lost run(s)\nfailed %d lost run(s)\n", r.Stale, r.LostRerun, r.LostFailed)
	return err
}

// isTrue reads a boolean switch from an Actions variable: an unset variable is false.
func isTrue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}
