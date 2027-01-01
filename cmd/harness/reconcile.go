package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// engines builds the dispatcher of the steps of sync-issue and of the reconcile that start or watch agent
// runs. There is none when the agents did not load (agentsErr): their config holds the budgets.
type engines struct {
	client    forge.Forge
	agents    agent.Config
	agentsErr error
	cat       workflow.Catalog
	proj      project.Config
	getenv    func(string) string
	log       *slog.Logger
}

func (e engines) engine(bot string) *dispatch.Service {
	if e.agentsErr != nil {
		return nil
	}
	return &dispatch.Service{
		T: e.client, Merges: e.client, Agents: e.agents, Bot: bot, Log: e.log, Repo: e.client.Repo(),
		AllowedUsers: allowedUsers(e.getenv), LabelJobs: startsLabelJobs(e.client.Kind()),
		States:     &dispatch.StateRunner{Catalog: e.cat, Project: e.proj},
		KillSwitch: killSwitch(e.getenv),
	}
}

// forSyncIssue is the queue pass of sync-issue, nil when it must not run (queueService). The event of the
// sync also starts an agents job, which starts an agent that is due, so NoAgentsJob stays unset.
func (e engines) forSyncIssue(bot string, ensure func(ctx context.Context, name string) error) *dispatch.Service {
	return queueService(e.engine(bot), e.getenv("HARNESS_PAUSED"), ensure, e.log)
}

// syncIssue is the first step of sync-issue: the sync of the issue, then the refresh of the tickets it blocks,
// whose label needs/you and block change when it closes. The refresh comes before every step that can fail;
// its own failures are only logged.
func (e engines) syncIssue(ctx context.Context, svc *boardsync.Service, next dispatch.NextActions, bot string, issue int64, actor string) (boardsync.Result, error) {
	res, err := svc.SyncIssue(ctx, issue, actor, true)
	if err != nil {
		return res, err
	}
	e.syncBlockedBy(ctx, next, bot, issue)
	return res, nil
}

// syncBlockedBy is the step of syncIssue that refreshes the tickets a closed issue blocks, with next as the
// writer of the issue's own sync. The job of the close starts no agent on those tickets, so an agent that is
// due there counts as started only where the platform starts a job for a label change (EC-10 of #744).
func (e engines) syncBlockedBy(ctx context.Context, next dispatch.NextActions, bot string, closed int64) {
	if e.agentsErr == nil {
		next.Facts = turnFacts(e.client, e.cat, e.proj, e.agents, bot, startsLabelJobs(e.client.Kind()), e.getenv, e.log)
	}
	next.SyncBlockedBy(ctx, e.client, closed)
}

// forReconcile is the engine of the reconcile and its queue pass, each nil when it must not run. No agents
// job comes with a reconcile, and both must know it (TD-4 of #715).
func (e engines) forReconcile(bot string, ensure func(ctx context.Context, name string) error) (engine, queue *dispatch.Service) {
	engine = e.engine(bot)
	if engine != nil {
		engine.NoAgentsJob = true
		engine.Reruns = e.client // no other job may ask for a rerun (NFR-2 of #822)
	}
	return engine, queueService(engine, e.getenv("HARNESS_PAUSED"), ensure, e.log)
}

// reconciler is `harness reconcile`.
type reconciler struct {
	engines
	svc       *boardsync.Service
	next      *dispatch.NextActions
	partsDone dispatch.PartsDone
	// copy opens the working copy of the passes that merge.
	copy        dispatch.OpenCopy
	closedSince time.Duration
	// staleAfter is the age past which a run is failed.
	staleAfter time.Duration
	stdout     io.Writer
}

// run runs every pass of the reconcile, the label needs/you and the alerts last.
func (r reconciler) run(ctx context.Context) error {
	bot, err := r.client.Login(ctx)
	if err != nil {
		return err
	}
	r.svc.Bot, r.next.Bot = bot, bot // the harness's own pull requests get the next-actions block
	r.svc.Autonomy = levelReader(r.client, r.cat, r.proj, bot, r.getenv, r.log)
	r.next.Autonomy = r.svc.Autonomy
	if r.agentsErr == nil {
		r.svc.Approval = approvalReader(r.client, r.cat, r.proj, r.agents, bot, r.getenv, r.log)
		r.next.Approval = r.svc.Approval
		r.next.Facts = turnFacts(r.client, r.cat, r.proj, r.agents, bot, startsLabelJobs(r.client.Kind()), r.getenv, r.log)
	}
	engine, queue := r.forReconcile(bot, r.svc.EnsureAgentLabel)
	failed := 0
	if err := reconcileQueued(ctx, queue, r.stdout, func() error {
		synced, f, err := r.svc.Reconcile(ctx, time.Now().Add(-r.closedSince))
		if err != nil {
			return err
		}
		failed = f
		_, err = fmt.Fprintf(r.stdout, "reconciled %d issue(s), %d failed\n", synced, failed)
		return err
	}); err != nil {
		return err
	}
	// Before the sweep, so a failed sweep holds back no wake. A ticket that cannot be woken does not
	// keep the others, nor the rest of the reconcile, from running.
	var partErrs []error
	// Removes the mock-ups of closed tickets, also those whose close event was missed.
	if cleaner, ok, err := mockCleaner(r.client, r.log, r.getenv); err != nil {
		partErrs = append(partErrs, err)
	} else if ok {
		if err := cleaner.Sweep(ctx); err != nil {
			partErrs = append(partErrs, fmt.Errorf("mock-ups: %w", err))
		}
	}
	woke, err := dispatch.WakeDeferred(ctx, r.client, bot, time.Now(), r.log)
	if err != nil {
		partErrs = append(partErrs, fmt.Errorf("deferred runs: %w", err))
	}
	if _, err := fmt.Fprintf(r.stdout, "woke %d deferred run(s)\n", woke); err != nil {
		return err
	}
	// A ticket that cannot be swept does not keep the others from it; its error is returned at the end.
	swept, err := dispatch.Sweep{T: r.client, Bot: bot, Catalog: r.cat, Next: r.next, Log: r.log}.Run(ctx, time.Now(), r.staleAfter)
	if err != nil {
		partErrs = append(partErrs, fmt.Errorf("sweep: %w", err))
	}
	if err := printSweep(r.stdout, swept); err != nil {
		return err
	}
	// Shows each part's state on the split messages of its parent; a failure is only logged.
	dispatch.SplitBadges{T: r.client, Catalog: r.cat, Bot: bot, Log: r.log}.Reconcile(ctx, time.Now().Add(-r.closedSince))
	// One working copy for the passes below, cloned only when one of them asks for it (#571).
	sharedCopy, closeCopy := dispatch.ShareCopy(r.copy)
	defer closeCopy()
	r.partsDone.Copy = sharedCopy
	if err := reconcileParts(ctx, r.partsDone, engine, r.getenv("HARNESS_PAUSED"), r.log); err != nil {
		partErrs = append(partErrs, err)
	}
	// Under `auto`, a CI that was cancelled, or whose logs show that it lost its runner (#823), is rerun, once
	// for each head (#822). Then a CI that failed for another reason on a head the
	// engine pushed, or on one that only merges the base on top of it, starts a fix round (#557, #658). The
	// working copy is cloned for the second kind only.
	if engine == nil {
		r.log.Warn("CI reruns and fix rounds skipped: the agents are not loaded, so no budget can be read", "error", r.agentsErr)
	} else {
		rerun, err := engine.StartCIReruns(ctx)
		if err != nil {
			partErrs = append(partErrs, fmt.Errorf("CI reruns: %w", err))
		}
		if _, err := fmt.Fprintf(r.stdout, "reran %d CI run(s)\n", rerun); err != nil {
			return err
		}
		started, err := engine.StartCIFixes(ctx, sharedCopy)
		if err != nil {
			partErrs = append(partErrs, fmt.Errorf("CI fix rounds: %w", err))
		}
		if _, err := fmt.Fprintf(r.stdout, "started %d CI fix round(s)\n", started); err != nil {
			return err
		}
		// Under `auto`, a ticket's pull request into the trunk that conflicts with it is handed over
		// to an agents job, or its held run is told once per tip (#571).
		if err := engine.TrunkConflicts(ctx, sharedCopy); err != nil {
			partErrs = append(partErrs, fmt.Errorf("conflicts with the trunk: %w", err))
		}
	}
	// Once no step can change a ticket any more; a failure is only logged.
	held := reconcileNeedsYou(ctx, r.client, *r.next, engine, sharedCopy)
	// Last, from the holds the blocks now name: one alert for each that lasts (#824).
	if engine != nil {
		if err := engine.AlertHeld(ctx, held); err != nil {
			partErrs = append(partErrs, fmt.Errorf("alerts: %w", err))
		}
	}
	if err := errors.Join(partErrs...); err != nil {
		return err
	}
	if failed > 0 {
		return fmt.Errorf("%d issue(s) failed to sync", failed)
	}
	return nil
}
