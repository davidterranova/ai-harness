package main

import (
	"context"
	"log/slog"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// costRefresher refreshes the cost section of a ticket and of its parents outside a dispatch job, for
// a split ticket that a sync closes. It resolves budgets as the budget check does, and asks for the
// bot's login only when it runs: most syncs close no split ticket. A failure is logged.
func costRefresher(client forge.Forge, agents agent.Config, cat workflow.Catalog, proj project.Config, getenv func(string) string, log *slog.Logger) func(context.Context, int64) {
	return func(ctx context.Context, number int64) {
		bot, err := client.Login(ctx)
		if err != nil {
			log.Error("cannot refresh the cost section", "issue", number, "error", err)
			return
		}
		svc := &dispatch.Service{
			T: client, Agents: agents, Bot: bot, Log: log, Repo: client.Repo(),
			AllowedUsers: allowedUsers(getenv),
			States:       &dispatch.StateRunner{Catalog: cat, Project: proj},
		}
		svc.RefreshCost(ctx, number)
	}
}

// conflictHandoff hands a part whose merge with its parent branch conflicts over to an agents job,
// under `auto` (dispatch.Service.HandOffConflict, #569). It asks for the bot's login only when a part
// conflicts. A failure is logged.
func conflictHandoff(client forge.Forge, agents agent.Config, cat workflow.Catalog, proj project.Config, getenv func(string) string, log *slog.Logger) func(context.Context, int64) {
	return func(ctx context.Context, part int64) {
		bot, err := client.Login(ctx)
		if err != nil {
			log.Error("conflict not handed off", "issue", part, "error", err)
			return
		}
		svc := &dispatch.Service{
			T: client, Agents: agents, Bot: bot, Log: log, Repo: client.Repo(),
			AllowedUsers: allowedUsers(getenv), LabelJobs: startsLabelJobs(client.Kind()), NoAgentsJob: true,
			States: &dispatch.StateRunner{Catalog: cat, Project: proj},
		}
		svc.HandOffConflict(ctx, part)
	}
}

// levelReader reads a ticket's involvement level as the engine resolves it, for the next-actions
// block that board sync writes (FR-18 of #430). bot is the harness account, whose records count.
func levelReader(client forge.Forge, cat workflow.Catalog, proj project.Config, bot string, getenv func(string) string, log *slog.Logger) func(context.Context, int64) (nextactions.Autonomy, error) {
	svc := &dispatch.Service{
		T: client, Bot: bot, Log: log, Repo: client.Repo(),
		AllowedUsers: allowedUsers(getenv),
		States:       &dispatch.StateRunner{Catalog: cat, Project: proj},
	}
	return svc.TicketAutonomy
}

// approvalReader routes `/ai approve` as the engine does, for the next-actions block that board sync
// and the reconcile write (TD-1 of #603): both builders of a description's block then name the same
// target. agents tells which states refine or design; bot is the harness account, whose records count.
func approvalReader(client forge.Forge, cat workflow.Catalog, proj project.Config, agents agent.Config, bot string, getenv func(string) string, log *slog.Logger) func(context.Context, forge.Issue) (nextactions.Approval, error) {
	svc := &dispatch.Service{
		T: client, Agents: agents, Bot: bot, Log: log, Repo: client.Repo(),
		AllowedUsers: allowedUsers(getenv),
		States:       &dispatch.StateRunner{Catalog: cat, Project: proj},
	}
	return svc.ApprovalRoute
}

// turnFacts reads what the label needs/you needs beyond the ticket, with the checks the engine acts on
// (TD-1 of #715), for the jobs that run no agent. starts tells whether a job will start an agent that is
// due (dispatch.Service.TurnFacts).
func turnFacts(client forge.Forge, cat workflow.Catalog, proj project.Config, agents agent.Config, bot string, starts bool, getenv func(string) string, log *slog.Logger) nextactions.Facts {
	svc := &dispatch.Service{
		T: client, Agents: agents, Bot: bot, Log: log, Repo: client.Repo(),
		AllowedUsers: allowedUsers(getenv), LabelJobs: startsLabelJobs(client.Kind()),
		States:     &dispatch.StateRunner{Catalog: cat, Project: proj},
		KillSwitch: killSwitch(getenv),
	}
	return svc.TurnFacts(starts)
}

// killSwitch is what this job knows of HARNESS_PAUSED. Empty is not known: the agents job gets an empty value
// for a variable that is not set, and a job whose workflow does not pass it gets none.
func killSwitch(getenv func(string) string) dispatch.KillSwitch {
	switch paused := getenv("HARNESS_PAUSED"); {
	case strings.TrimSpace(paused) == "":
		return dispatch.KillSwitchUnknown
	case isTrue(paused):
		return dispatch.KillSwitchOn
	}
	return dispatch.KillSwitchOff
}

// reconcileNeedsYou comes once no step of the reconcile can change a ticket any more: it brings the label
// needs/you up to date on every ticket, and returns what holds each ticket in review. Only here is a conflict
// confirmed by a trial merge for the label, in the working copy of open. engine is the one that ran the steps
// before, whose trial merges are used again; it is nil when the agents are not loaded.
func reconcileNeedsYou(ctx context.Context, client dispatch.Forge, next dispatch.NextActions, engine *dispatch.Service, open dispatch.OpenCopy) map[int64]nextactions.Hold {
	if engine != nil {
		next.Facts = engine.ReconcileFacts(open)
	}
	return next.SettleAllNeedsYou(ctx, client)
}
