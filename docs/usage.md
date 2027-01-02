# Using the harness

This is the guide to working with the ai-harness day to day: how a ticket moves, what you type, what the agents do, how to see what happened, and the commands an operator runs. Adding a new repository is covered in [onboarding.md](onboarding.md). The reasoning behind the design is in the [plan](plans/gitea-harness.md).

## The idea in one minute

- **A ticket is a Gitea issue** in the repository it changes. Each repository has its own kanban board (Projects tab).
- **Commands move tickets; the board follows.** A ticket's `status/*` label says where it is. You move it by commenting a command (`/ai start`, `/ai design`, `/ai refine`, `/ai reproduce`, `/ai approve`, `/ai back`; see [Comment commands](usage/commands.md#comment-commands)), and the card follows within about a minute. The harness keeps the label and the card in step. The board is only a view: on a platform the harness has no boards for, the labels and their history carry each ticket's state the same way, without the card.
- **States can start agents.** Entering Refinement starts the **refiner**, which turns a new ticket into a formal one. Entering Architecture (`feature@6`, optional) starts the **architect**, which designs the feature. Entering In Progress starts the **implementer**, which opens a pull request. Entering In Review starts the **reviewer**, which reviews that pull request.
- **You talk to the harness in comments**: `/ai ask …`, `/ai fix …`, `/ai approve`, the move commands, `/ai stop` and `/ai resume`, and plain replies when an agent asks you something. **It talks back the same way**: one comment per run, edited in place from "⏳ working" to a report.
- **You decide.** Agents never merge or approve, and never touch CI workflow files. Only maintainers push to and merge into the default branch: the engine never does. Under `autonomy: auto`, the engine merges a ready part of a split ticket into its parent branch ([The merge of parts](usage/involvement-level.md#the-merge-of-parts)).
- **Everything runs on the repository's own Actions runners**, which install the pinned harness release, with the bot account `ai-bot` and your Claude credential.

## Table of contents

- **[Working on a ticket](usage/tickets.md)**: create, refine, approve and start a ticket, the refinement template, answer its agents, attach files, and see what to do next.
  - [Day to day](usage/tickets.md#day-to-day)
    - [Create a ticket](usage/tickets.md#create-a-ticket)
    - [The UX critique](usage/tickets.md#the-ux-critique)
    - [Refine and approve a ticket](usage/tickets.md#refine-and-approve-a-ticket)
      - [The layout of descriptions and reports](usage/tickets.md#the-layout-of-descriptions-and-reports)
      - [The challenger](usage/tickets.md#the-challenger)
    - [Start the work](usage/tickets.md#start-the-work)
    - [Answer a question](usage/tickets.md#answer-a-question)
    - [Attachments](usage/tickets.md#attachments)
    - [The mock-up store](usage/tickets.md#the-mock-up-store)
    - [Next possible actions](usage/tickets.md#next-possible-actions)
      - [What holds a ticket in review](usage/tickets.md#what-holds-a-ticket-in-review)
- **[The `/ai` commands](usage/commands.md)**: every `/ai` command, where it works, what it does and its flags.
  - [Comment commands](usage/commands.md#comment-commands)
    - [Approve and start](usage/commands.md#approve-and-start)
- **[How a feature ticket moves](usage/feature-workflow.md)**: the states of a feature ticket, the design verdict, Backlog, the UX state and the model by ticket size.
  - [The feature workflow](usage/feature-workflow.md#the-feature-workflow)
    - [Diagrams](usage/feature-workflow.md#diagrams)
    - [The design verdict (`feature@9`)](usage/feature-workflow.md#the-design-verdict-feature9)
    - [Backlog (`feature@10`)](usage/feature-workflow.md#backlog-feature10)
    - [Engine-made design move (`feature@11`)](usage/feature-workflow.md#engine-made-design-move-feature11)
    - [The UX state (`feature@12`)](usage/feature-workflow.md#the-ux-state-feature12)
    - [Model by ticket size](usage/feature-workflow.md#model-by-ticket-size)
- **[Designed and split tickets](usage/split-tickets.md)**: the architect's design, the parts of a split ticket, their dependencies, the parent branch and fix parts.
  - [Architecture and Split (`feature@6`)](usage/split-tickets.md#architecture-and-split-feature6)
  - [A split with a parent branch (`feature@7`)](usage/split-tickets.md#a-split-with-a-parent-branch-feature7)
- **[Bugs, labels and workflow versions](usage/other-workflows.md)**: the bug workflow, what each label means, and which workflow version a ticket follows.
  - [The bug workflow](usage/other-workflows.md#the-bug-workflow)
  - [Labels](usage/other-workflows.md#labels)
    - [The label needs/you](usage/other-workflows.md#the-label-needsyou)
  - [Workflow versions](usage/other-workflows.md#workflow-versions)
    - [The version of new tickets](usage/other-workflows.md#the-version-of-new-tickets)
- **[What the agents decide on their own](usage/involvement-level.md)**: whether agents ask or decide, and the moves and merges the engine makes under `autonomy: auto`.
  - [Ask or decide](usage/involvement-level.md#ask-or-decide)
  - [Involvement level](usage/involvement-level.md#involvement-level)
    - [The merge of parts](usage/involvement-level.md#the-merge-of-parts)
    - [The start of the next agent](usage/involvement-level.md#the-start-of-the-next-agent)
- **[Reviewing and merging a pull request](usage/review.md)**: the reviewer's rounds, questions on a line, conflicts, CI changes to apply, and failed or cancelled CI.
  - [The review](usage/review.md#the-review)
  - [Ask on a line of a pull request](usage/review.md#ask-on-a-line-of-a-pull-request)
  - [Review and merge](usage/review.md#review-and-merge)
    - [When CI failed](usage/review.md#when-ci-failed)
    - [When CI was cancelled](usage/review.md#when-ci-was-cancelled)
- **[Budgets, limits and cost](usage/limits-and-cost.md)**: every limit and its default, the ticket budget, the usage and turn limits, the digest and the statistics.
  - [Limits](usage/limits-and-cost.md#limits)
  - [Ticket budget](usage/limits-and-cost.md#ticket-budget)
    - [A budget by size](usage/limits-and-cost.md#a-budget-by-size)
  - [The usage limit](usage/limits-and-cost.md#the-usage-limit)
  - [The turn limit and retries](usage/limits-and-cost.md#the-turn-limit-and-retries)
    - [The second run of a failed check](usage/limits-and-cost.md#the-second-run-of-a-failed-check)
    - [The time kept for the checks](usage/limits-and-cost.md#the-time-kept-for-the-checks)
    - [A stalled call](usage/limits-and-cost.md#a-stalled-call)
    - [The job's memory](usage/limits-and-cost.md#the-jobs-memory)
    - [The unfinished work of a stopped run](usage/limits-and-cost.md#the-unfinished-work-of-a-stopped-run)
      - [The automatic continuation](usage/limits-and-cost.md#the-automatic-continuation)
    - [The partial merge of a stopped `/ai resolve-conflicts`](usage/limits-and-cost.md#the-partial-merge-of-a-stopped-ai-resolve-conflicts)
  - [What it costs](usage/limits-and-cost.md#what-it-costs)
    - [Learning from other repositories](usage/limits-and-cost.md#learning-from-other-repositories)
    - [The memory of a run](usage/limits-and-cost.md#the-memory-of-a-run)
    - [Statistics](usage/limits-and-cost.md#statistics)
    - [Known causes of problem lines](usage/limits-and-cost.md#known-causes-of-problem-lines)
- **[Following and fixing a run](usage/troubleshooting.md)**: the run log, stopping and retrying, and what to do about each failure message.
  - [When something goes wrong](usage/troubleshooting.md#when-something-goes-wrong)
  - [A run that seems too long](usage/troubleshooting.md#a-run-that-seems-too-long)
  - [The run log](usage/troubleshooting.md#the-run-log)
  - [Stop or retry](usage/troubleshooting.md#stop-or-retry)
  - [A run that waits for a runner](usage/troubleshooting.md#a-run-that-waits-for-a-runner)
- **[Security](usage/security.md)**: what agents can never do, the sandbox and its preflight, and the Claude credential.
  - [Guardrails](usage/security.md#guardrails)
  - [The sandbox](usage/security.md#the-sandbox)
    - [The preflight](usage/security.md#the-preflight)
    - [General Bash](usage/security.md#general-bash)
  - [Claude credential](usage/security.md#claude-credential)
- **[Configuring a repository](usage/configuration.md)**: models and run settings, guidelines per agent, delegation to a subagent, the runners, the time limit of a command, and the CI workflows whose end starts a reconcile.
  - [Claude settings per repository](usage/configuration.md#claude-settings-per-repository)
  - [Repository guidelines per agent](usage/configuration.md#repository-guidelines-per-agent)
  - [Delegation](usage/configuration.md#delegation)
    - [The scout](usage/configuration.md#the-scout)
  - [Runners](usage/configuration.md#runners)
    - [The time limit of the agents job](usage/configuration.md#the-time-limit-of-the-agents-job)
    - [The decision before an agent job](usage/configuration.md#the-decision-before-an-agent-job)
  - [The time limit of a command](usage/configuration.md#the-time-limit-of-a-command)
  - [CI workflows](usage/configuration.md#ci-workflows)
- **[For operators and maintainers](usage/operators.md)**: the `harness` commands, the Makefile targets and the opt-in test suites.
  - [Operator commands](usage/operators.md#operator-commands)
    - [Setup improvements](usage/operators.md#setup-improvements)
    - [Timeouts reaching Gitea from macOS](usage/operators.md#timeouts-reaching-gitea-from-macos)
    - [Makefile targets (this repository)](usage/operators.md#makefile-targets-this-repository)
  - [Opt-in test suites](usage/operators.md#opt-in-test-suites)

## Where things live

| Path | What |
|---|---|
| `harness/workflows/<name>/v<N>.yaml` | Workflow versions: states, columns, transitions, the agent each state starts |
| `harness/agents/<name>.yaml`, `harness/prompts/<name>.md` | Agents: model, limits, tool rules, what the engine does with their work, and their instructions |
| `harness/claude.yaml` | How agents reach Claude (the default credential mode, model aliases, defaults) |
| `.ai-harness/project.yaml` (each repository) | Enabled workflows and versions, the checks, the Claude credential (`claude.auth`), the runners (`runners`), delegation (`delegation`), model aliases and run defaults (`claude.models`, `claude.defaults`), per-repository agent settings (`agents.<name>`) |
| `.ai-harness/guidelines/<agent>.md` (each repository, optional) | The repository's guidelines for one agent ([Repository guidelines per agent](usage/configuration.md#repository-guidelines-per-agent)) |
| `.gitea/workflows/harness.yaml`, `agents.yaml` (each repository) | The triggers; each job installs the release the repository pins (`HARNESS_VERSION`) on the runner `runners` names |
| `.gitea/workflows/harness-upgrade.yaml` (each repository) | Every half hour, looks for a newer release and proposes the newest one in a pull request (under `upgrades: auto` with `upgrades_min_age`, the newest one old enough); under `upgrades: auto`, merges it |
| `.gitea/workflows/digest.yaml` (ai-harness) | The weekly digest, Mondays 07:00 UTC |
| `image/Dockerfile` | The runner image (`:<tag>` base, `:<tag>-go` with the Go toolchain) |
