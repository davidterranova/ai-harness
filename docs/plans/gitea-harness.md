# Plan: AI harness on Gitea

Status: accepted 2026-12-08. Decisions D1–D13 are accepted. Increments merge into `main` one by one (D12). Q2 is still open.

## Why

The earlier design specs (Draft v2: PRD, workflows, agent definitions, the FT-001 pilot) describe a complete harness: eight roles, eight columns, gates, artifacts and journals. They were removed from the working tree and are kept under the git tags `archive/specs-draft-v2` and `archive/ft-001-inc-02`. Building that all at once delays any real use and any feedback. This plan starts from the smallest harness that does useful work. That harness has four columns, two working agents and one repository: this one. It adds complexity only where real use shows a need. Those archived specs serve as a backlog of ideas, not as requirements.

## What we have today (checked 2026-12-08)

| Thing | State |
|---|---|
| Gitea | 28.4.0 on k3s (Helm chart `gitea-12.7.0`, upgraded 2026-12-08), `git.cbx95.kitesize.fr`. This repository is `davidterranova/ai-harness` (private). Actions, issues, projects and packages are enabled. No workflows yet. |
| Runners | 2 × `gitea-runner` (config in `local-k3s`, `infrastructure/gitea/`): `pi5` (arm64, `capacity: 2`) and `thinkcentre` (amd64, in a Kata VM, `capacity: 6` since 2026-12-21, `local-k3s` 2.4k; 3 had taken the host's RAM and the cluster down on 2026-12-10, before its RAM doubled and it got a kubelet memory guard). The `macbook` runner was removed on 2026-12-21 (2.4k). `timeout: 1h`. Job containers are privileged on `thinkcentre` (2.4j, for the sandbox), not on `pi5`. Since 2026-12-30 (`local-k3s` 2.4n), a third runner on `pi5`, `pi5-light`, keeps 4 slots for the label `harness-control` alone (D8), and `thinkcentre` declares that label too, as the fallback. `pi5` and `thinkcentre` declare `ubuntu-latest` and `ubuntu-24.04`; `arm64` is only on `pi5`, `amd64` and `agent` only on `thinkcentre`. A job log's first line names the runner that took it. The runner image is built natively on each architecture (one job on `arm64`, one on `amd64`) and joined into one multi-arch tag with `docker buildx imagetools create`, without QEMU (#12). In this repository, agent runs go to `agent` (the ThinkCentre; never the Pi), board sync and the decision before an agent run (`plan`) go to `harness-control`. The onboarding templates do the same (`amd64` for agents in v0.9.0), the first multi-arch release; `harness onboard` refuses an older `--image-tag`, since releases up to v0.8.1 are arm64-only. |
| Project board API | **Missing in 1.27**: `/repos/{owner}/{repo}/projects` returns 404, and the instance's own swagger lists no project routes. **Present in the 28.4.0 release** (swagger checked): list projects and columns, add an issue to a column (`POST …/projects/{id}/columns/{column_id}/issues/{issue_id}`), move an issue (`POST …/projects/{id}/issues/{issue_id}/move`). The Gitea MCP server's project tools use these routes. |
| Built-in board automation | "Project workflows" exist only in 29-dev (unreleased). Their events are item added/removed/closed/reopened, column changed, review and merge. There is **no "label added" event**. So labels → column must be done by the harness. |
| Gitea MCP | Connected (admin user). Useful for setup and checks from a workstation. Agents on runners use the REST API instead. |

## Decisions (accepted 2026-12-08)

| # | Decision | Why |
|---|---|---|
| D1 | **Each ticket is a Gitea issue in the repository it changes.** The harness itself (config, agent definitions, engine, runner image) lives in `ai-harness`. | Issues, branches and PRs sit together, and "Closes #n" works natively. `ai-harness` stays the single source of how agents behave. |
| D2 | **Labels are the source of truth for state. The harness moves board cards to match them.** Scoped, exclusive labels `status/todo`, `status/in-progress`, `status/in-review`, `status/done`. The `ai/*` agent-state labels form a second exclusive scope. | Gitea Actions fires `issues: labeled`, but moving a card on the board fires no event. Exclusive scoped labels make "one status at a time" a Gitea guarantee, the same way a column does. A `board-sync` job moves the card through the 28.4 project API whenever a status label changes, and a scheduled reconciler repairs any drift. To change state, you change the label. A card dragged by hand is moved back at the next reconcile. |
| D7 | **Upgrade Gitea 1.27 → 28.4** as the first step of Inc 0. | 28.4 is the first release with the project board API that D2 needs. Upgrade with a backup and through the Helm chart. |
| D8 | **Two runner pools, when contention shows.** Control jobs (board sync, dispatch checks) go to a light runner label `harness-control` with capacity of 4 or more. Agent runs go to either architecture (the runner image is multi-arch, see below). | Otherwise a board move waits behind a long agent run. Today there are 4 runner slots and one user, so at most one or two implementer runs at a time; board sync still finds a free slot. Add the pool when a board move waits on agents (file it as `harness/friction`). Added 2026-12-30: over 48 hours, 375 of 1,358 board syncs had waited more than a minute, up to 14 minutes, nearly always with both runners full. |
| D3 | **Thin trigger workflow per onboarded repo + engine in a container image.** Each onboarded repo has one short `.gitea/workflows/ai-harness.yaml` that runs `harness dispatch` inside `…/ai-harness/runner:<version>`. Amended 2026-12-15 (Inc 11, [O1](own-runtime.md)): onboarded repositories no longer run in the image. Their jobs install the pinned release (binary, catalog and Claude Code CLI) on their own runners, and the version is pinned by `HARNESS_VERSION` in the two workflow files. The image is kept for ai-harness itself (O7). | No cross-repo reusable-workflow tricks. The harness version is pinned per repo through the image tag, and an upgrade is one tag bump. |
| D4 | **Engine = small Go CLI (`harness`)** with commands `dispatch`, `validate`, `sync-labels`, `onboard`. | Typed config loading and validation, one static binary in the image, and the repository-pattern conventions already in use. |
| D5 | **A dedicated bot user (`ai-bot`)** with a personal access token and TOTP enrolled, because this instance enforces 2FA (spike F5). It has write access only to onboarded repos and is **never allowed to merge into the default branch** (branch protection on `main`). Amended 2026-12-29 ([U9](propose-upgrades.md)): the owner of a repository that sets `upgrades: auto` allows it to merge there. This gives up the protection against its token: whoever holds it can then merge any pull request of that repository. Amended 2026-12-29 (#688): under `autonomy: auto`, the engine merges a ready part of a split ticket into its parent branch, as the bot. | Comments and pushes are attributable. Unlike the per-job token, PRs opened with this token do trigger workflows, so the reviewer can run. Loop guards are needed (see Guardrails). |
| D6 | **A human always merges into the default branch.** That merge is the release gate for now. Amended 2026-12-29 ([U9](propose-upgrades.md)): under `upgrades: auto`, the bot merges its own upgrade pull request there, and no other. This gives up the review there: the new release reaches the repository, with its secrets, before any person of it has read the change. Amended 2026-12-29 (#688): under `autonomy: auto`, the engine merges a part's pull request into its parent branch once its conditions hold ([usage](../usage/involvement-level.md#the-merge-of-parts)); under `standard` and `guided`, a human merges the parts too. Amended 2026-12-30: in ai-harness, the `Release` workflow, started by a person, commits the release (version and gathered notes, nothing else) to `main` as `release-bot`, a user of its own; `ai-bot` still cannot write there. | The simplest gate that still keeps the human in control: the whole feature still reaches the default branch through one pull request that a human reviews and merges. |
| D12 | **Each increment merges into `main`** (decided 2026-12-08). There is no long-lived feature branch. An increment branches from `main` (or from the previous increment while that one is in review) and its PR targets `main`. | Gitea runs workflows triggered by issues from the default branch only, and every increment is usable on its own, so `ai-harness` uses the harness as soon as each increment merges. |
| D13 | **The engine never pushes an agent's change under `.gitea/` or `.github/` without a person's `/ai apply-ci <digest>`** (decided 2026-12-15). Agent runs keep reverting such changes and handing them over as a patch with its digest. `/ai apply-ci` applies the bot's own handoff, as the patch reads when the command is posted, after strict checks, through the one `gitops` method made for it (`Repo.ApplyCI`), which no agent run calls. Amended 2026-12-27 ([U6](propose-upgrades.md)): the `harness-upgrade` job of a repository may push the workflow files that a published release renders to an upgrade branch, for its owner to merge; an agent's change keeps this rule. | A branch's workflows run with the repository's secrets before anyone reviews them. A person with write access who reads the patch and asks for it by its digest is the review that rule exists for, and gets no power that write access does not already give. |
| D9 | **Each ticket names its workflow and version in an exclusive `workflow/` label**, for example `workflow/feature@2` or `workflow/bug@1`. When a ticket is opened, it gets one in this order: an issue template's label (`workflow/bug`), or a bare label a human sets, or the repo's default. The harness then **pins the version**: `workflow/bug` becomes `workflow/bug@1`. | The workflow becomes part of the ticket's visible state, just like its status (D2). Pinning lets a ticket finish on the version it started with while new tickets use a newer one. |
| D10 | **Workflow versions never change once published.** A change is a new file `workflows/<name>/v<N+1>.yaml`. ~~A version stays in the catalog as long as any open ticket in any onboarded repo is pinned to it.~~ Amended 2026-12-14 (Inc 10, [N3](no-registry.md)): removing a version is a release note, `harness workflows --base` keeps it while an open ticket in ai-harness uses it, and `harness upgrade` refuses to move a repository to a release that drops a version an open ticket there is pinned to. Amended 2026-12-27: a repository's new tickets follow the newest version of its release by default (`latest` in `workflows.enabled`); a number there is a pin that upgrades keep. | A running ticket never sees its rules change. `harness validate` blocks edits to a published version. The catalog ships in the pinned image, so a removal reaches a repository only when it upgrades, and is checked there, where its tickets are. |
| D11 | **Each repo has its own boards: one repository project per workflow (`board:` in the workflow file).** The harness never creates user- or organisation-level projects, so a board only ever holds its own repo's issues. Versions of a workflow share the board when they keep its columns. A version that changes the columns names a new board. Status labels in a repo are the union of every enabled workflow's statuses. The engine reverts a status that isn't in the ticket's workflow. | Issues, boards, labels and permissions all stay in the repo (D1), so onboarding or offboarding one repo never touches another. Gitea only lets a repository project contain that repo's issues, which enforces the separation. Cross-repo views are read-only: Gitea's own issue dashboard and the digest of Inc 6. |

## How it works (target after Inc 4)

The diagram shows the four states of a ticket, and what moves it from one to the next.

```mermaid
flowchart LR
  TD["Todo"] -->|"human sets status/in-progress"| IP["In Progress"]
  IP -->|"implementer opens PR"| IR["In Review"]
  IR -->|"human merges PR"| DN["Done"]
  IR -->|"human /ai fix … or requested changes"| IP
```

- **Humans talk to agents through labels and comments.** Setting a status label starts the agent tied to that state. A comment starting with `/ai` is a command (`/ai ask …`, `/ai fix …`, `/ai retry`, `/ai stop`). A plain reply on an issue labelled `ai/needs-input` resumes the waiting agent.
- **Agents talk back through comments and labels.** Each run posts one summary comment: what was done, a link to the PR and a link to the run. An agent that needs a decision asks in a comment, sets `ai/needs-input` and stops. It does not guess.
- **Agent-state labels:** `ai/working`, `ai/needs-input`, `ai/failed`, `ai/paused`.
- **Several workflows per repo (D9–D11).** The issue templates "Feature" and "Bug" set `workflow/feature` or `workflow/bug`. The harness pins the version and puts the card on that workflow's board. To move a ticket to another workflow or version, change its `workflow/` label or comment `/ai migrate bug@2`. The engine accepts the change only if the ticket's current status exists in the target workflow. Otherwise it reverts the label and explains why in a comment.
- **Runs happen on Gitea runners.** Each run is one Actions job, after a light one that decides whether work is due (#712). Gitea drops the older queued runs of a concurrency group (spike F1), and the `issues` events of one ticket share a group on purpose (#712): one run is in progress and the newest waits. A run of another event can still start meanwhile, so a run that is due waits while another holds `ai/working` on the ticket (#743). So `harness dispatch` uses the event only to know which ticket to look at. It then reads the ticket's current labels, comments and PRs, loads config, checks that the transition is allowed, runs Claude Code headless (`claude -p`) with the agent's prompt, tools and limits, then writes the result back through the API.

## Contract (shared by all increments)

### File layout

In `ai-harness`:

```
harness/
  claude.yaml                 # Claude access and defaults (one file)
  workflows/<name>/v<N>.yaml  # one file per workflow version, never edited after publication (D10)
  agents/<name>.yaml          # one file per agent
  prompts/<name>.md           # agent system prompts, referenced from agents/*.yaml
templates/onboarding/         # trigger workflow + .ai-harness/project.yaml templates
cmd/harness/, internal/       # Go engine
image/Dockerfile              # runner image: harness + claude CLI + git; arm64 and amd64
.gitea/workflows/             # build/test/release of the harness, plus its own trigger (dogfood)
```

In each onboarded repo:

```
.gitea/workflows/ai-harness.yaml   # trigger: issues, issue_comment, pull_request, pull_request_review
.gitea/ISSUE_TEMPLATE/<workflow>.md # one template per enabled workflow; its front matter sets workflow/<name>
.ai-harness/project.yaml           # project-level config (below)
```

Precedence: harness defaults (`ai-harness/harness/*`), then the overrides in the repo's `.ai-harness/project.yaml`. The image tag in the trigger workflow decides which harness version applies.

### `harness/claude.yaml`

```yaml
auth:
  mode: oauth_token            # or api_key
  secret: CLAUDE_CODE_OAUTH_TOKEN
models:                        # aliases agents refer to
  fast: claude-haiku-5-5
  default: claude-sonnet-5-5
  strong: claude-opus-5-5
defaults:
  model: default
  max_turns: 40
  timeout: 30m                 # must stay under the runner's 1h job timeout
  output_format: stream-json   # kept as a run artifact
mcp_servers: {}                # added later, per agent
```

### `harness/agents/<name>.yaml`

```yaml
name: implementer
description: Implements an issue on a branch and opens a PR
prompt: prompts/implementer.md
model: default
max_turns: 60
timeout: 45m
tools:
  allow: [Read, Grep, Glob, Edit, Write, "Bash(git:*)", "Bash(go test:*)"]
  deny:  ["Bash(git push --force:*)"]
can:                            # enforced by the engine, not the prompt
  comment: true
  push_branch: "ai/*"
  open_pr: true
  set_labels: [status/in-review, ai/needs-input]
```

### `harness/workflows/feature/v1.yaml`

```yaml
name: feature
version: 1
board: Feature
states:
  - { id: todo,        label: status/todo,        column: Todo }
  - { id: in-progress, label: status/in-progress, column: In Progress, on_enter: implementer }
  - { id: in-review,   label: status/in-review,   column: In Review,   on_enter: reviewer }
  - { id: done,        label: status/done,        column: Done }
transitions:
  - { from: todo,        to: in-progress, by: human }
  - { from: in-progress, to: in-review,   by: agent:implementer }
  - { from: in-review,   to: in-progress, by: [human, agent:reviewer] }
  - { from: in-review,   to: done,        by: event:pr_merged }
commands:
  ask:   { agent: assistant }
  fix:   { agent: implementer, allowed_in: [in-review] }
  retry: { rerun: on_enter }
  stop:  { set_labels: [ai/paused] }
```

A second workflow, `harness/workflows/bug/v1.yaml`, reuses statuses and agents and adds what a bug needs. A state can add a prompt to its agent's (appended after it) or override its model, so a workflow can vary its agents without a new agent definition:

```yaml
name: bug
version: 1
board: Bugs
states:
  - { id: todo,        label: status/todo,        column: Todo }
  - { id: reproducing, label: status/reproducing, column: Reproducing,
      on_enter: { agent: implementer, prompt: prompts/reproduce.md } }   # writes a failing test, then stops
  - { id: in-progress, label: status/in-progress, column: In Progress, on_enter: implementer }
  - { id: in-review,   label: status/in-review,   column: In Review,   on_enter: reviewer }
  - { id: done,        label: status/done,        column: Done }
transitions:
  - { from: todo,        to: reproducing, by: human }
  - { from: reproducing, to: in-progress, by: [human, agent:implementer] }
  - { from: in-progress, to: in-review,   by: agent:implementer }
  - { from: in-review,   to: in-progress, by: [human, agent:reviewer] }
  - { from: in-review,   to: done,        by: event:pr_merged }
```

### `.ai-harness/project.yaml` (in an onboarded repo)

```yaml
workflows:
  default: feature                   # used when a new ticket names no workflow
  enabled:                           # the version each new ticket is pinned to
    feature: 2
    bug: 1
  # Tickets already pinned to feature@1 continue on v1 (D10).
context: [CLAUDE.md, README.md]      # files every agent reads first
checks:                              # what "done" means for the implementer
  - go test ./...
  - golangci-lint run
agents:                              # per-project overrides
  implementer: { model: strong }
```

## Increments

Each increment ends with something usable. Every increment after Inc 0 is tracked as an issue in `ai-harness` on Gitea, so the board tracks its own construction.

### Inc 0: Prove the platform (spike, ~1 day)

First upgrade Gitea to 28.4 (D7). Then verify the assumptions this plan rests on before writing the engine. For each one, record yes or no with evidence in `docs/plans/gitea-harness-spike.md`.

| # | Assumption | How to verify |
|---|---|---|
| A1 | Claude Code runs headless on the arm64 runners with an OAuth token or API key held in a Gitea secret | A throwaway workflow that runs `claude -p "say hi"` in `runner-images:ubuntu-latest` |
| A2 | `issues: [labeled]`, `issue_comment: [created]`, `pull_request` and `pull_request_review` trigger workflows on 28.4, with the payload fields we need (label, sender, comment body) | A workflow that dumps `$GITHUB_EVENT_PATH` |
| A3 | Actions run with the bot PAT trigger workflows. Actions run with the per-job token do not. | Set a label both ways and watch the runs |
| A4 | After the upgrade to 28.4 (D7), the bot's token can add an issue to a column and move it between columns through the API, and the card shows up in the UI | Call the endpoints with the bot token on a test project |
| A4b | Exclusive scoped labels stay exclusive when set through the API: adding `status/in-review` removes `status/in-progress` | Set labels through the API and read them back |
| A4c | A label like `workflow/feature@2` is accepted and treated as part of the `workflow/` scope. An issue template's front matter applies its labels when the issue is created. | Create the label and an issue template, open an issue from the template |
| A4d | A repository project accepts only that repo's issues, and the bot can manage the projects of every onboarded repo with one token | Try to add another repo's issue to a repo project through the API |
| A5 | `concurrency:` is honoured, so one issue never has two agent runs at once | Two fast comments on the same issue |
| A6 | A job in repo X can pull a **private** image from `ai-harness`'s container registry | Moved to Inc 2, where the first image is built |

**Done when:** every assumption has a result and evidence, and any "no" has turned into an amendment of this plan. Results: [gitea-harness-spike.md](gitea-harness-spike.md).

### Inc 1: Labels drive the board (first value, no AI yet)

**Value:** the board always matches the status labels. A new issue lands in Todo, and changing its status label moves its card within seconds. This increment also builds the engine skeleton that every later increment uses.

Scope:
- `harness` Go CLI skeleton, the workflow catalog loader (`workflows/<name>/v<N>.yaml`) with `feature/v1.yaml`, and `harness validate` in CI. Validation includes the D10 rules: a published version can't be edited, and a version still in use can't be removed.
- `.ai-harness/project.yaml` `workflows:` block (default and enabled versions). Multi-workflow support is built now, while there is still only one workflow, because adding it later would mean relabelling every ticket.
- `harness sync-labels` creates the `status/*`, `ai/*` and `workflow/*` labels as exclusive scopes, from the union of enabled workflows. `harness sync-board` creates, in the repo itself, one repository project per `board:` with its columns. Both are idempotent and act on one repo at a time.
- The `board-sync` job on `issues: [opened, reopened, labeled, unlabeled, closed]`:
  - An issue opened without a workflow gets the repo default. A bare `workflow/<name>` label is pinned to `workflow/<name>@<enabled version>`.
  - An issue opened without a status gets the workflow's first state.
  - A status that isn't in the ticket's workflow is reverted, with a comment.
  - The issue is added to its workflow's board if it isn't on it yet, then moved to the column mapped from its status label.
  - Closing an issue sets its workflow's `closed_state` (`done` for `feature`), so a PR merged with `Closes #n` lands in Done. The harness never closes or reopens issues itself.
- A scheduled reconciler (every 15 minutes) runs the same logic on every open issue. It repairs missed events and cards dragged by hand.

**Done when:** creating an issue and stepping its label through the four statuses moves the card each time, within one minute; a card dragged by hand returns to its label's column within 15 minutes; running `sync-labels`, `sync-board` and the reconciler twice changes nothing the second time.

### Inc 2: Ask the agent

**Value:** comment `/ai ask <question>` on any `ai-harness` issue and get an answer grounded in the repository, as a comment, within minutes.

Scope:
- Bot user `ai-bot`, its PAT and the Claude secret, stored as user- or repo-level Actions secrets.
- Runner image v0 (`harness` + `claude` + `git`), built and pushed by a workflow in `ai-harness`. Kept small and pulled ahead of time on the runners (spike F7). Check A6 here: a job in `harness-sandbox` pulls it.
- `harness dispatch` skeleton: parse the event, ignore events whose sender is the bot, accept commands only from repo collaborators, load `claude.yaml` and `agents/assistant.yaml`, run Claude **read-only**, post the answer.
- The trigger workflow in `ai-harness` itself.
- As built:
  - The image is `git.cbx95.kitesize.fr/ai-bot/harness-runner`: under the bot's namespace, pushed with its `write:package` token, because the per-job token cannot push (the Inc 2 probe).
  - About 550 MB unpacked, of which 315 MB is the Claude Code binary.
  - Board sync also runs in the image now, so no job installs Go any more.
  - `/ai` commands are handled level-triggered as well: each run answers every unanswered command on the issue. Before running an agent, it posts a reply as a claim, so two parallel runs never answer the same command twice.

**Done when:** a question gets an answer comment; a comment from the bot or from a non-collaborator starts no run; a failing run posts a short error comment that links the run and sets `ai/failed`.

### Inc 3: Implementer (ticket → PR)

**Value:** setting `status/in-progress` on a ticket produces a PR that implements it.

Scope:
- Transitions of the ticket's pinned workflow version enforced by the engine. An illegal transition is undone and explained in a comment. Example: an agent trying `todo → done`.
- `implementer` agent: create branch `ai/<n>-<slug>`, implement, run the `checks`, push, open a PR containing `Closes #n`, post a summary comment, set `status/in-review`.
- Questions: the agent comments, sets `ai/needs-input` and stops. A reply from the owner resumes the agent with the issue thread as context.
- Branch protection on `main`: the bot may push only `ai/*` branches.
- As built:
  - The agent only edits files. The engine runs the project's `checks` (one retry with the failing output), reverts changes under `.gitea/` and `.github/` (a same-repo PR runs CI with secrets), commits as `ai-bot`, pushes, opens the PR with `Closes #n`, and moves the ticket on through the workflow's agent transition.
  - A run is due once per state entry: the timeline id of the latest time the status label was added. Each run claims its entry in a comment, so parallel runs never run twice.
  - The agent asks with a final `NEEDS_INPUT:` line. The engine posts the question and sets `ai/needs-input`; the next reply from an allowed user starts the next round.
  - Jobs that build Go use the image's `-go` variant (Go toolchain and golangci-lint).
  - `main` is protected: only the owner pushes and merges.

**Done when:** a small real `ai-harness` ticket reaches an open PR with green CI and no human edit to the code; one ticket goes through a question-and-answer round; the bot cannot push to `main` or merge.

### Inc 4: Review, rework, done (full loop)

**Value:** a ticket goes Todo → Done with an AI review in the loop.

Scope:
- `reviewer` agent, triggered when a PR is opened or updated (`pull_request: opened, synchronize`) and the linked issue is `status/in-review`. It posts a PR review, as comments or a change request, and never approves on behalf of the human.
- Rework: a human review requesting changes, or `/ai fix …` on the PR, reruns `implementer` on the same branch. The issue goes back to `in-progress`, then to `in-review`.
- Merge: `pull_request: closed` with `merged` sets `status/done`. Gitea closes the issue through `Closes #n`.
- A cap on review rounds: after N rounds (default 3) the item stops and asks the human.

- As built:
  - `feature@3` runs the `reviewer` on In Review. It is read-only (it reads, builds and tests the PR branch) and ends with a `VERDICT:` line.
  - The engine posts the verdict as a PR review: a COMMENT review when nothing blocks, a REQUEST_CHANGES review otherwise. The bot never approves. Gitea refuses REQUEST_CHANGES on one's own pull request (seen on homelab/cqrs#3), so on a pull request the bot opened, the "changes requested" verdict is a COMMENT review too; the ticket's status, not the review state, sends the work back.
  - On changes, the ticket goes back to In Progress, and the implementer resumes on the same branch with the PR's reviews and comments in its prompt.
  - After the review round cap (`limits.review_rounds` in `project.yaml`, else `DefaultReviewRounds`, 3) the ticket stays in review with `ai/needs-input`.
  - `/ai fix …` on the ticket or its PR, or a human review requesting changes submitted after the ticket entered review, sends it back to the latest earlier state that runs an agent.
  - Agents run isolated: project settings only, no MCP servers, no skills or slash commands (`--setting-sources project --strict-mcp-config --disable-slash-commands`).

**Done when:** one ticket goes through all four columns with at least one rework round; the board and labels agree at every step.

### Inc 5: Onboard an external repository

**Value:** a second repository uses the harness through a documented process of one command and one PR.

Scope:
- `.ai-harness/project.yaml` schema and its merge with harness defaults.
- `harness onboard <owner>/<repo> [--workflows feature,bug]`: give `ai-bot` write access, create labels and one repository project per enabled workflow in the target repo, check that the secrets are present, set branch protection, then open a PR in the target repo with the trigger workflow, a starter `project.yaml` and one issue template per enabled workflow. Write `projects/<owner>__<repo>.yaml` in `ai-harness` (removed in Inc 10).
- `docs/onboarding.md`: prerequisites, the command, what to review in the onboarding PR, how to upgrade (image tag) and how to offboard.
- Re-onboard `ai-harness` itself through the same command, so the project runs on the path every repo uses.

- As built:
  - Onboarding uses the operator's token. It adds `ai-bot` as a write collaborator, reports missing secrets (`[todo]`; it cannot mint tokens, see spike F5), sets `HARNESS_BOT_LOGIN` and `HARNESS_ALLOWED_USERS`, and protects the default branch if it has no rule. It then creates the labels and boards, and opens one pull request (`harness/onboarding`) with the two trigger workflows, `project.yaml` and the issue templates. Templates are embedded in the binary.
  - Onboarded repositories pin `harness-runner:<harness version>` (`v0.5.0` first), and the `-go` variant for agents in Go repositories.
  - `project.yaml` takes per-repository agent settings (model, extra tool rules); a workflow state's own override still wins.
  - `ai-harness` itself stays onboarded by hand: it builds the image and runs `:main`.
  - Second repository: `cqrs`, imported from GitHub into `homelab/cqrs`. Its checks use `-tags=unit`, and its golangci-lint config is v1, which lint v2 rejects, so lint is left out (a good first ticket).
  - Result: cqrs was onboarded with one command (homelab/cqrs#1). Its first ticket, homelab/cqrs#2 (migrate the lint config to v2 and add lint to the checks), went Todo → In Progress → In Review → Done through the implementer's homelab/cqrs#3, in about 4 minutes and ~$0.12. The reviewer then failed: Gitea refuses REQUEST_CHANGES from a pull request's own author, which `ai-bot` is. Fixed in #22, released as `v0.5.1`.
  - Onboarding a repository with `.github/workflows` disables them on Gitea, because `.gitea/workflows` takes precedence. Move them over (homelab/cqrs#4); `docs/onboarding.md` says so.

**Done when:** a second, small, real repo is onboarded by following `docs/onboarding.md` alone, and one ticket there reaches Done.

### Inc 6: Run it safely and see what it costs

**Value:** the harness can stay on day to day without supervision: failures, cost and stuck items are visible, and it can be stopped.

Scope:
- A run footer on each summary comment: model, turns, duration and cost or tokens, with the full `stream-json` transcript kept as an Actions artifact.
- Limits: per-agent timeout, per-ticket budget, `concurrency` per issue, and `ai/paused` / `/ai stop` as a kill switch per issue. A global kill switch through a repo variable.
- `/ai retry`, and `ai/failed` clears when a run succeeds.
- A weekly digest issue in `ai-harness`: tickets per column **for each onboarded repo**, runs, failures and cost. It is the read-only, cross-repo view (D11); tickets and boards stay in their repos.

**Done when:** a forced failure, timeout and budget overrun each end in a clear comment and label; the kill switch stops new runs within one event.

- As built:
  - Already there from earlier increments: the run footer, per-agent timeouts (`timeout` in `claude.yaml` and each agent), `ai/paused`, and `ai/failed` clearing on success. `agents.yaml`, the generated one and this repository's own, has a `concurrency` group per ticket for `issues` events only (#712): Gitea cancels the older queued runs of a group (spike F1), which is safe there, as a run reads the current state of the ticket and never cancels one in progress. Every other event has a group of its own, so no comment, review or closed pull request loses its run, and the comment claims still serialise the work.
  - `/ai stop` adds `ai/paused` to the ticket (from the ticket or its pull request). A run already going checks the label after the agent and after the checks, and discards its work. The `ai/*` labels are one exclusive scope, so the engine no longer touches the agent label of a paused ticket; before, an `/ai ask` unpaused it.
  - `/ai retry` posts an acknowledgement with a hidden retry marker on the ticket, and the state's agent is due once more after it. Failure comments point to it.
  - Kill switch: the `HARNESS_PAUSED` Actions variable, on a repository or the organisation, reaches the engine through `agents.yaml`. No agent starts, and commands other than `/ai stop` get a reply saying so.
  - Budget: before a state agent starts, the engine adds up the costs in the bot's run footers on the ticket, failed runs included. At or over the budget (`defaults.ticket_budget_usd`, $5; `limits.ticket_budget_usd` per repository, 0 for none) the agent does not start, and the ticket gets `ai/failed` with a comment.
  - A job killed by the runner cannot report. The 15-minute reconcile fails the runs still working after 70 minutes (the job stops at 55) and rewrites their placeholder.
  - Transcript: the engine reads `stream-json` and writes one line per tool call, message and tool error to the job log, which every comment links. Not an Actions artifact: the upload action needs Node, which the runner image does not have.
  - Digest: `harness digest`, weekly from `digest.yaml`, posts one issue in ai-harness covering the registry's repositories and ai-harness. It carries the new `harness/ignore` label, which board sync skips, and closes the previous digest. Its first dry run counted 18 runs in a week, 6 failed, about $1.09.
  - Released as `v0.6.0`. Onboarded repositories need the `HARNESS_PAUSED` line in `agents.yaml` (docs/onboarding.md, Upgrading).

### Inc 7: A second workflow and a version bump

**Value:** bugs follow their own path (reproduce first, then fix), and a workflow can change without disturbing tickets already in progress.

Scope:
- `bug/v1.yaml` and `prompts/reproduce.md`: the agent writes a failing test that proves the bug, commits it to the `ai/*` branch, then stops for the human to confirm. A "Bug" issue template, and the "Bugs" board.
- `feature/v2.yaml`, a real change taken from the friction log. For example, the implementer asks its questions before coding.
- `/ai migrate <name>@<version>`, plus a `harness workflows` report listing open tickets per workflow version in every onboarded repo. D10 removal checks use this report.

**Done when:** in one repo, a feature ticket and a bug ticket each reach Done on their own board; a ticket pinned to `feature@1` finishes on v1 after `feature: 2` is enabled, while a new ticket goes on v2; `/ai migrate` moves a ticket whose status exists in the target and refuses one whose status doesn't; removing `feature/v1.yaml` fails validation while a ticket is still pinned to it.

- As built:
  - The versions had moved on by then: the feature bump is `feature@4` over `feature@3`, and the pinned ticket is ai-harness#11 (`feature@3`, waiting for an answer).
  - `bug@1` on the Bugs board: Triage → Reproduce → Confirm → Fix → In Review → Done. Reproducing is a new kind of agent work, `can.reproduce`: the `reproducer` writes a test and names the command that runs it (`TEST:`). The engine runs it and requires it to fail (one more attempt if it passes), then commits and pushes it without a pull request. A human confirms; in Fix the implementer, with `prompts/fix.md` as a state prompt override, makes the test pass on the same branch.
  - `feature@4` is `feature@3` with `prompts/implementer-ask-first.md` on In Progress: questions before any change. On #11 the v3 implementer asked after 27 turns.
  - `validate` now loads every state's prompt and model override, so a typo fails CI instead of the run.
  - `/ai migrate <workflow>@<version>` changes the pinned label (one exclusive scope), keeping the status; it refuses when the status is not a state of the target, and lists the target's states.
  - Removal (D10): `validate --base` still fails on a changed version but reports a removed one. `harness workflows --base` fails while an open ticket in ai-harness or a registry repository is pinned to a removed version, or when a repository cannot be read; CI runs it with the bot's token. Live: removing `feature/v3.yaml` fails on #11, removing `feature/v1.yaml` passes.
  - Released as `v0.7.0`.
  - Live run on ai-harness, all of the done-when:
    - #11, pinned to `feature@3`, reached Done after `feature: 4` was enabled; the new tickets were pinned to `feature@4` (#32) and `bug@1` (#31).
    - `/ai migrate` on #33: refused to `bug@1` (Todo is not a bug state, and the reply listed bug@1's columns); moved to `feature@3`, staying in Todo.
    - Feature #32 (engine version in the run footers) reached Done on the Feature board: implementer, PR #34, reviewer, merge; about $0.23.
    - Bug #31 (the stale-run sweep ignored pull requests) reached Done on the Bugs board. The reproducer pushed a failing test ($0.13), which a human confirmed by running it on the branch. In Fix, the implementer made it pass and also fixed the gap the reproducer had worked around: the in-memory tracker listed pull requests as issues. Then PR #36, the reviewer, a merge; about $0.37 in all.
    - Removing `feature/v3.yaml` failed `harness workflows --base` while #11 was open; removing `feature/v1.yaml` passed.
  - The live run found an engine bug, fixed in #35. The reproducer wrote its `TEST:` command as Markdown code. The shell ran the backticks as a command substitution and then ran the test's output ("sh: 1: ---: not found"), and the engine took that error for a failing test. It now strips the backticks, and a command that did not run (exit 126 or 127, or killed) is not a reproduction.
  - #36 conflicted with #34 (an import each in the same test file), and a human merged `main` into the bug branch: agents cannot bring a branch up to date yet (friction #39).

### After Inc 7: add complexity where friction shows

Choose from what dogfooding reveals. File friction as issues labelled `harness/friction`.

#### First friction round (released as `v0.8.0`)

All of it went through the harness itself. A maintainer moved the tickets and confirmed the reproductions; agents implemented, reproduced and reviewed; a human merged.

| Ticket | Friction | Fix |
|---|---|---|
| #37 (bug) | An `/ai ask` answer cleared `ai/failed` and `ai/needs-input`: the `ai/*` labels are one exclusive scope. | The assistant restores the label it found (#42). |
| #38 | Moving a ticket to In Review by hand, with no pull request, failed the reviewer. | One notice instead, and the reviewer waits for `/ai retry` (#50). |
| #39 | Agents could not bring their branch up to date; conflicts needed a human. | A resumed branch first merges the default branch. A conflict goes to the implementer, and leftover markers fail the round (#45). |
| #40 | Engine commands run locally on macOS timed out reaching Gitea (Local Network privacy). | Documented, with a hint in the error (#52). |
| #43 (bug) | An agent started on a status move the workflow forbids (a human's Triage → Fix on #37 skipped Reproduce and Confirm), and a late board sync judged the bot's moves as the human's. | No agent starts on a forbidden human move, and a late sync leaves the bot's moves alone (#48). |
| #44 | Agents wasted turns on Bash commands their rules refuse (scripts, chained commands). | The prompts say how the tools work (#46). |
| #47 | The Fix column's label could not be found: `status/in-progress` is shared. | Shared status labels name every column they serve; no new label (#53). |
| #49 (bug) | A reply without a `COMMIT:` line became `feat: <ticket title>`, and #48 shipped that way. | The engine asks for the report again, then fails the run (#51). |
| #54 (bug) | After a failed check, the commit described only the check's fix (#52's "apply De Morgan's law"). | The first report is kept, with a line about the check. Code fences around reports are stripped (#55). |

What the round showed:

- The bug workflow earned its place. Three of the four bugs came with a test from the reproducer that a human confirmed by running it on the branch. #37, which skipped reproduction through the race #43 fixed, still got a test: its reviewer asked for one.
- The reviewer caught real gaps three times: a missing test (#37), a missing guard on the reproduce path (#39), and a prompt promising something the engine does not do (#44).
- Most of the friction was about what agents report and how they meet their limits, not about the code they write. Reports (#49, #54) and tool rules (#44) cost more turns and more confusion than the changes themselves.
- Still manual: confirming a reproduction (by design), and fixing a commit message once it is on a branch.

The candidates from the committed specs:

- A **Refinement** column before In Progress: a product/architect agent writes the spec and plan into the issue and the human approves with `/ai approve`, which is the first gate. Taken up as Inc 8.
- **More reviewers:** security analyst and QA, where QA runs the build in parallel with code review.
- **Complexity classes** (`size/S|M|L`) that choose model, effort and how many reviewers run.
- A **research workflow**: one more catalog entry (D9–D11), with no engine change.
- **Versioned agents** (`implementer@2`), if overriding prompts and models per state isn't enough.
- Agents asking **other agents** questions, not only the human.
- A central dispatcher (Gitea webhook → one service), if keeping a trigger workflow in every repo becomes a burden.
- MCP servers per agent (Gitea, Datadog, …), and a learning loop that turns lessons into PRs on `prompts/`.
- **Dragging a card changes state**, once Gitea 29 ships project workflows: an "item column changed" workflow sets the matching `status/*` label, so drag and label stay in step both ways. First check that a label set by a project workflow fires `issues: labeled` for Actions.

### Inc 8: Ticket refinement

**Value:** a ticket reaches the implementer with its functional and non-functional requirements, its edge cases and how to handle each, and acceptance criteria, all approved by a human before any code.

Scope, decisions, contract and iterations: [refinement.md](refinement.md). In short:
- `feature@5` starts with a Refinement column (`status/refinement`). The read-only `refiner` agent asks its questions in one batch, then rewrites the issue body in a formal template, keeping the original request collapsed at the bottom.
- `/ai fix` in Refinement reruns it with feedback. `/ai approve` moves the ticket to Todo; when the refiner proposed a split, it first creates the sub-tickets in Todo and closes the original as split.
- A local Claude Code skill, `refine-ticket`, shares the refiner's rules and template, for interactive refinement.
- `feature@6` adds an optional Architecture step, where the read-only `architect` agent designs the feature in rounds of options and agreed decisions, and a Split state that keeps a split ticket open until its parts are done: [architecture.md](architecture.md) (#76).

**Done when:** every acceptance criterion of [refinement.md](refinement.md) is ticked with its evidence, or waived by David.

### Inc 9: Repositories on other git platforms

**Value:** a repository whose code and pull requests stay on GitHub is onboarded and worked like a Gitea one.

Scope, decisions, contract and iterations: [forges.md](forges.md). In short:
- `internal/tracker` becomes `internal/forge`, a port for git platforms split into role interfaces, in platform-neutral terms (labels by name, boards keyed by issue number), with a `Platform` role for URLs and CI paths and one factory in `cmd/harness`. A conformance suite checks every adapter against the contract the domain relies on.
- Exclusive label scopes are declared by the domain and kept by each adapter: natively on Gitea, on every write by the GitHub adapter.
- Boards become optional: the last accepted status already comes from the label timeline (#98), so a repository without boards only loses the board view.
- A `Parts` role links a split ticket to its parts: Gitea keeps today's `split-from` marker, GitHub uses native sub-issues.
- Then a GitHub adapter, GitHub onboarding, and runners for GitHub jobs. Gitea repositories behave as before throughout.

**Done when:** every acceptance criterion of [forges.md](forges.md) is ticked with its evidence, or waived by David.

### Inc 10: Adopting the harness without the registry

**Value:** a team adopts the harness on its own repositories without anything changing in ai-harness: onboarding and upgrading touch the target repository only.

Scope, decisions, contract and iterations: [no-registry.md](no-registry.md). In short:
- `projects/` goes, and no command writes to ai-harness for a target: onboarding is one pull request, in the target.
- `harness upgrade --all` goes; `harness digest` and `harness workflows` cover the repository they run in.
- D10's guard moves to upgrade time: `harness upgrade` refuses a release whose catalog lacks a version an open ticket in the repository is pinned to.

**Done when:** every acceptance criterion of [no-registry.md](no-registry.md) is ticked with its evidence, or waived by David.

### Inc 11: Repositories bring their own runners and Claude

**Value:** an onboarded repository uses ai-harness only as the provider of harness capabilities. It runs them on its own runners, with its own Claude credential, and pulls new releases from the public ai-harness.

Scope, decisions, contract and iterations: [own-runtime.md](own-runtime.md). In short:
- Jobs install the pinned release (binary, catalog and Claude Code CLI) on the repository's runner. There is no image or registry credential.
- `.ai-harness/project.yaml` names the runners (`runners`) and the Claude credential (`claude.auth`: a subscription token or an API key).
- ai-harness becomes public, after an audit, so releases download without a token. `harness upgrade` moves image-mode repositories over.

**Done when:** every acceptance criterion of [own-runtime.md](own-runtime.md) is ticked with its evidence, or waived by David.

## Guardrails from day one

- Only the repository owner and the users in the `HARNESS_ALLOWED_USERS` Actions variable can command agents. Payloads have no `author_association` (spike F3), and a bot that isn't an admin cannot look up other users' permissions (spike F10). Only repo admins can change the variable.
- The agent process never gets the Gitea token; the engine does every write. The checkout doesn't store the token either. The only secret an agent can reach is the Claude token it runs with, and the read-only assistant is denied `Read` on `/proc` (checked against the real CLI). Events sent by the bot are ignored, unless a transition explicitly allows them (the reviewer on a PR the bot opened).
- The bot cannot push to `main` and cannot merge, except where the owner of a repository on `upgrades: auto` allows it to merge: the engine then merges its own upgrade pull request, and no other (D5, D6). Agents push only `ai/*` branches.
- The engine enforces what each agent may do (`can:`), whatever the prompt says.
- One run per issue at a time. Every run has a time limit, and every write the harness makes is a comment someone can see.
- Secrets reach jobs only as env vars and are never written to comments or artifacts. Note: an agent with `Bash` can read its own environment. That is acceptable for private repos with one user and must be revisited before onboarding a repo that has outside contributors.
- On GitHub (Inc 9), the runner mounts the Docker socket into every job container, with no switch to stop it. Since #444, agent Bash and the checks run in the engine's sandbox: the seccomp filter refuses every `socket(AF_UNIX)`, only the egress proxy's socket is bound in, and the network namespace holds loopback only, so an agent's commands can no longer reach the socket, nor `/proc` of the engine. The socket stays reachable from the job's own steps (the install, the checkout, `runners.agent.setup`) and from the engine, outside the sandbox: a risk only for code that runs there, which comes from the release and the default branch. Each GitHub job still runs in a Colima VM of its own platform (`local-k3s` `tasks/github-mac-runner.md`), so it never sees Gitea jobs or their tokens.

## Risks

| Risk | Mitigation |
|---|---|
| Runner capacity: 2 slots on Pis, 1h limit | Agent timeouts ≤ 45m, queueing accepted at first; adding a runner is a Helm value change |
| Gitea API gaps (projects, events) | Upgrade to 28.4 (D7); Inc 0 spike; labels remain the truth whatever the board API supports |
| Upgrading Gitea from 1.27 to 28.4 is a jump in major version | Back up the database and data volume first; read the 28.0 breaking changes; upgrade through the Helm chart with a rollback plan |
| Event loops caused by the bot PAT | Sender check in `dispatch` + `concurrency` per issue + a cap on review rounds |
| Prompt injection through issue or PR text | Collaborator-only triggers, tool allowlists, no merge rights (under `upgrades: auto` the bot has them, but agents never hold its token) |
| The implementer runs code it wrote (tests, builds) with the Claude token in its environment and network access | No Gitea token in the agent's environment; `.gitea/` and `.github/` changes never pushed (handed to a human as a patch in the pull request, 2026-12-13); a human reviews before merge. Still open: network egress limits for agent jobs, before onboarding repos with outside contributors |
| Claude auth or quota for unattended runs | Settled in Q1; the budget caps of Inc 6 |

## Open questions

- ~~Q1. Claude access on runners?~~ Subscription OAuth token (`claude setup-token`), stored as the secret `CLAUDE_CODE_OAUTH_TOKEN`, 2026-12-08. Cost is reported in tokens.
- ~~Q2. Which repository is onboarded second?~~ `cqrs` (Go), imported from GitHub into `homelab/cqrs`, 2026-12-08.
- ~~Q3. Go for the engine (D4)?~~ Accepted with the decisions, 2026-12-08.
- ~~Q4. What to do with the old specs?~~ Removed from the working tree and kept under the `archive/*` git tags, 2026-12-08.
- ~~Q5. Upgrade Gitea to 28.4?~~ Done, 2026-12-08: 28.4.0 is running and the project API answers.

## Status

| Inc | What | Depends on | Branch | Status | PR |
|---|---|---|---|---|---|
| 0 | Platform spike (after the Gitea upgrade) | — | `feat/gitea-harness-inc0-spike` | done | #2 |
| 1 | Labels drive the board | 0 | `feat/gitea-harness-inc1-board-sync` | done | #3 |
| 2 | Ask the agent | 1 | `feat/gitea-harness-inc2-ask`, `fix/dispatch-authorization`, `fix/dispatch-token-check` | done | #5, #6, #7 |
| 3 | Implementer | 2 | `feat/gitea-harness-inc3-implementer`, `fix/harness-jobs-arm64-and-reconcile-after-image` | done | #8, #9 |
| 4 | Review, rework, done | 3 | `feat/gitea-harness-inc4-review`, `fix/reconcile-skip-when-image-rebuilds` | done | #14, #15 |
| 5 | Onboard an external repo | 4 | `feat/gitea-harness-inc5-onboarding`, `fix/gitops-shallow-clone-branches`, `docs/onboarding-bot-token-command`, `chore/register-cqrs`, `fix/review-own-pull` | done | #18, #19, #20, #21, #22 |
| 6 | Run it safely, see cost | 4 | `feat/gitea-harness-inc6-ops`, `feat/reviewer-runs-checks`, `fix/image-concurrent-builds` | done | #26, #25, #28 |
| 7 | Second workflow and a version bump | 4 | `feat/gitea-harness-inc7-bug-workflow`, `fix/reproduce-test-command` | done | #30, #35 |
| 8 | Ticket refinement ([plan](refinement.md)) | 7 | `docs/refinement-plan`, then one branch per iteration | in progress | #63 |
| 9 | Repositories on other git platforms ([plan](forges.md)) | 4 | `docs/forges-plan`, then one branch per iteration | in progress | |
| 10 | Adopting the harness without the registry ([plan](no-registry.md)) | 5, 6 | `feat/no-registry`, then one branch per iteration | done | #157 |
| 11 | Repositories bring their own runners and Claude ([plan](own-runtime.md)) | 9, 10 | `feat/own-runtime`, then one branch per iteration | in progress | |

Inc 5, 6 and 7 can run in parallel once Inc 4 is merged.
