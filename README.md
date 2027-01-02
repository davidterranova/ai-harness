# AI Harness

**Documentation:** [harness.kitesize.fr](https://harness.kitesize.fr/)

AI agents that work tickets on Gitea. Each repository keeps its issues and its kanban boards. A ticket's labels say what state it is in, and changing a label or writing a `/ai …` comment sets an agent to work on it. The agents run on Gitea Actions runners and work through branches and pull requests. A human always merges a ticket's work into the default branch; the one pull request the bot can merge there is its own harness upgrade, in a repository that [opts in](docs/onboarding.md#let-the-bot-merge).

**Where it lives:** the repository's home is [homelab/ai-harness](https://git.cbx95.kitesize.fr/homelab/ai-harness) on Gitea, with its issues, pull requests, CI and releases. [github.com/davidterranova/ai-harness](https://github.com/davidterranova/ai-harness) is a one-way, read-only mirror of its branches and tags: a change made there is overwritten at the next sync.

Workflows, agents and Claude access are defined in YAML in this repository. Other repositories are onboarded with one command and one pull request.

**Status:** Inc 8 is in progress: new feature tickets are refined first (`feature@5`, [plan](docs/plans/refinement.md)). Inc 7 of the plan is done: a bug workflow that reproduces a bug with a failing test before fixing it, `feature@4`, `/ai migrate`, and workflow versions that stay while tickets use them. Status labels drive the kanban board, `/ai ask` answers questions, the implementer opens a pull request for a ticket in In Progress, the reviewer reviews it in In Review, and `harness onboard` brings in other repositories (`homelab/cqrs` is the second).

**Start here:** [docs/usage.md](docs/usage.md), which covers how to work with the harness and every command. To add a repository, see [docs/onboarding.md](docs/onboarding.md). What each release requires of an onboarded repository is in [docs/releases.md](docs/releases.md).

- Conventions for contributors and agents: [CLAUDE.md](CLAUDE.md)
- The plan, with its decisions, contract and increments: [docs/plans/gitea-harness.md](docs/plans/gitea-harness.md)
- The earlier design specs (Draft v2) and pilot records are kept under the git tags `archive/specs-draft-v2` and `archive/ft-001-inc-02`. They are a source of ideas, not requirements.

## Using the board (Inc 1)

- **Open an issue** with the **Feature** template (or none). The harness gives it `workflow/feature@<version>` and `status/todo`, and puts its card in **Todo** on the **Feature** board.
- **Change state by changing the status label**: `status/in-progress`, `status/in-review`, `status/done`. The card follows within about a minute. Status labels are exclusive, so setting one removes the previous one.
- **Closing an issue** (or merging a PR that says `Closes #n`) moves it to **Done**.
- Cards dragged by hand go back to their label's column at the next reconcile (every 15 minutes). A status that isn't part of the ticket's workflow is reverted, and a comment explains why.

## Asking the agent (Inc 2)

Comment `/ai ask <question>` on any issue or pull request. The `assistant` agent reads the repository (read-only) and answers in place of a "⏳ on it" reply, usually within a minute or two. The answer ends with a footer showing the model, turns, tokens, an estimated cost and a link to the run. Only collaborators with write access can use `/ai`. If a run fails, the reply says why, links the run, and the issue gets `ai/failed`.

Agents, prompts and Claude settings live in `harness/agents/`, `harness/prompts/` and `harness/claude.yaml`. Jobs run in the image built from `image/Dockerfile` (`git.cbx95.kitesize.fr/ai-bot/harness-runner`).

## Implementing a ticket (Inc 3)

When you move a ticket to **In Progress** (label `status/in-progress`), the `implementer` agent:

1. works on the branch `ai/<number>-<title>`;
2. edits the code, and the engine runs the checks in `.ai-harness/project.yaml`, running a failed one a second time and giving the agent one retry if it fails again;
3. commits as `ai-bot`, pushes, opens a pull request that closes the ticket, and moves the ticket to **In Review** with a report comment.

If it needs a decision, it asks in a comment and the ticket gets `ai/needs-input`: reply in a comment and it resumes. To run it again, move the ticket back to Todo and then to In Progress. Agents never touch `.gitea/`, and only you can push to or merge into `main`.

## Review and rework (Inc 4)

When the implementer moves a ticket to **In Review**, the `reviewer` agent reviews the pull request (read-only: it reads, builds and tests the branch), and the engine posts its review on the pull request:

- **No blocking issue:** a comment review. The ticket stays in review for you to approve and merge.
- **Changes requested:** the ticket goes back to **In Progress**, and the implementer addresses the review on the same branch. Only a review that requests changes counts as a round, and an approval or a fix round you open starts the count again. Round 3 posts its review and stops for you (`ai/needs-input`); see [The review](docs/usage/review.md#the-review).

You can send a ticket in review back yourself, with `/ai fix <what to change>` on the ticket or its pull request, or by submitting a review that requests changes. Merging the pull request moves the ticket to **Done**. The bot never approves a ticket's pull request, and never merges one into the default branch; under `autonomy: auto`, it merges the ready parts of a split ticket into their parent branch ([The merge of parts](docs/usage/involvement-level.md#the-merge-of-parts)).

## Running it safely (Inc 6)

`/ai stop` pauses a ticket, even mid-run, and `/ai retry` runs its agent again after a failure. Setting the Actions variable `HARNESS_PAUSED=true` on a repository or the organisation stops every agent. Agents stop on a ticket once their estimated cost there reaches its budget ($5 by default); `/ai retry --budget <usd>` gives that ticket a higher one and runs the agent again (see below). Runs killed with their job are marked failed by the next reconcile, and every run writes a live transcript to its job log, behind the **Run log** link of the bot's comment: the agent's thinking (the summary Claude returns), its messages, its tool calls and when each ends. Anyone who can read the repository's job logs can read it, so on a public repository, anyone ([The run log](docs/usage/troubleshooting.md#the-run-log)). On Mondays, the `digest` workflow posts an issue here with this repository's tickets, runs, failures and cost. See [docs/usage/limits-and-cost.md](docs/usage/limits-and-cost.md#limits).

## Choosing the model and effort

Every run uses one model and one effort level, and its "⏳" comment and report footer show which. To change them for a single run, put `--model` and `--effort` before the rest of a command that starts an agent (`ask`, `fix`, `retry`, `approve` and the move commands):

```text
/ai retry --model strong
/ai fix --model xstrong --effort high handle the empty schema name
```

`--model` takes an alias of [`harness/claude.yaml`](harness/claude.yaml) or a full `claude-*` model id:

| Alias | Model | Used by |
|---|---|---|
| `fast` | Claude Haiku 5.5 | no agent by default |
| `default` | Claude Sonnet 5.6 | the `assistant` and the `reproducer`, and the `implementer` on undesigned small tickets ([model by ticket size](docs/usage/feature-workflow.md#model-by-ticket-size)) |
| `strong` | Claude Opus 5.6 | the `architect`, the `challenger`, the `implementer`, the `refiner`, the `retro` and the `reviewer` |
| `xstrong` | Claude Fable 5.2 | no agent by default; use it on one run of a hard ticket |

`--effort` takes `low`, `medium`, `high`, `xhigh` or `max`. On `xstrong`, start at `high`.

The flags apply to the next run of that agent only. After it, the usual settings apply again. These are, from the weakest to the strongest:

1. `defaults` in `harness/claude.yaml` (model, effort);
2. the agent's definition, `harness/agents/<name>.yaml` (`model`, `effort`);
3. the repository's `.ai-harness/project.yaml`, which can set an agent's model (`agents: { implementer: { model: strong } }`) but not its effort;
4. the workflow state that starts the agent (`on_enter: { model: ... }`);
5. `--model` and `--effort` on a command.

A stronger model or a higher effort costs more (Fable 5.2 costs twice Opus's price per token), and counts against the ticket's budget. See [docs/usage/commands.md](docs/usage/commands.md#comment-commands).

### Going over a ticket's budget

When agents reach a ticket's budget, the next agent doesn't start and the ticket gets `ai/failed` with a "💸 Ticket budget reached" comment. To let them go on, give the ticket a new cap with `--budget`, on the same commands:

```text
/ai retry --budget 15
/ai retry --model xstrong --effort high --budget 25
```

- The value is the ticket's new total in dollars (`15`, `7.50` or `$15`), not an amount to add. Make it more than what agents have spent on the ticket, which the "budget reached" comment shows.
- Unlike `--model` and `--effort`, it lasts: it is the ticket's budget from then on, until another `--budget` changes it. Other tickets keep theirs.
- A command can give a ticket at most $50. Above that the bot replies and does nothing. A repository can set its own ceiling with `limits.max_ticket_budget_usd` in `.ai-harness/project.yaml` (0 means no ceiling).
- The engine only accepts a new budget that a person allowed to command agents asked for. A record that doesn't match a real command, in an agent's report for example, is ignored.
- `/ai ask` doesn't take `--budget`, since answers never stop at the budget.

To raise the budget of every ticket of a repository instead, set `limits.ticket_budget_usd` in its `.ai-harness/project.yaml`. See [docs/usage/limits-and-cost.md](docs/usage/limits-and-cost.md#ticket-budget).

## Bugs and workflow versions (Inc 7)

Open a bug with the **Bug** template: it lands in Triage on the Bugs board. Moved to Reproduce, the `reproducer` agent proves it with a failing test; you confirm, and in Fix the implementer makes that test pass and opens the pull request. New features follow `feature@5`: they start in Refinement, where the `refiner` agent rewrites them with their requirements, edge cases and acceptance criteria, and `/ai approve` moves them to Todo or splits them (Inc 8); the implementer asks its questions first. `feature@6`, enabled in ai-harness, adds an optional Architecture step, where the `architect` agent designs the feature, and a Split state that keeps a split ticket open until its parts are done ([plan](docs/plans/architecture.md)). Tickets keep the version they were pinned to, and `/ai migrate <workflow>@<version>` moves one when you want. `harness workflows` lists which versions open tickets use. See [docs/usage/other-workflows.md](docs/usage/other-workflows.md#the-bug-workflow).

## Refining a ticket locally (Inc 8)

`skills/refine-ticket` is a Claude Code skill that refines a ticket with you, live, using the same rules and template as the harness `refiner` agent: requirements, edge cases and how to handle each, acceptance criteria, out of scope, assumptions, and a proposed split when the ticket is too big. Point it at a Gitea issue or paste a ticket. With your confirmation it writes the refined ticket into the issue in the format the engine reads, so `/ai approve` on the ticket then creates the proposed parts. Install it with `make install-skill`, which copies it into `~/.claude/skills/refine-ticket` (`SKILLS_DIR` to choose another folder); run it again after `make skill`. `SKILL.md` is generated from `harness/prompts/refiner.md` and `skills/refine-ticket/steps.md`: run `make skill` after changing either (a test fails when it is stale).

Run the engine locally with `FORGE_URL`, `FORGE_TOKEN` and `FORGE_REPO=owner/name` set (the `GITEA_*` names still work):

```
go run ./cmd/harness validate             # check harness/workflows and .ai-harness/project.yaml
go run ./cmd/harness reconcile            # labels, boards, then every open and recently closed issue
go run ./cmd/harness sync-issue --issue 12
go run ./cmd/harness dispatch --issue 12   # also needs CLAUDE_CODE_OAUTH_TOKEN
```

`make test-claude-it` checks the agent definitions against the real `claude` CLI, using your Claude login. Most of its tests need the agents' sandbox (Linux with `bwrap`) and are skipped without it; on a Mac, `make in-image RUN=test-claude-it` runs them all in the runner image, under Docker or Colima. See [docs/usage/operators.md](docs/usage/operators.md#makefile-targets-this-repository).

## Licence

[MIT](LICENSE).
