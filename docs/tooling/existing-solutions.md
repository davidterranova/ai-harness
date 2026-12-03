# Existing Solutions for the Harness

| | |
|---|---|
| **Status** | Draft v2, 2026-12-03: owner answers to `UQ-01` to `UQ-03` recorded (§1, §8.1). Answers `HI-12` ([feedback-and-suggestions.md](../../feedback-and-suggestions.md), Part C) |
| **Question** | Which existing tools can host the harness (board, workflow engine, agent orchestration, isolation, artifact storage, human inbox, observability), and how much must be built? |
| **Method** | Web research on 2026-12-03 in five parallel strands: self-hosted boards, forge-native boards with SaaS reference points, workflow engines and Slack approvals, Claude Code and Agent SDK primitives with observability, and community agent orchestrators with AI-dev platforms. Versions, licences and dates come from release pages and repository APIs. Features come from vendor documentation and READMEs. Pages were read through an extraction step, so check the page before quoting it |
| **Evidence standard** | [research-workflow.md §4.3 and §4.4](../workflows/research-workflow.md#43-evidence-standard). Every finding cites evidence items from §9 and states a confidence. No experiment was run, so there is no grade A evidence. Most evidence is grade B from one vendor per claim, which caps those findings at `medium` (`RW-UNC-001`). A finding that rests on "the documentation does not mention it" is at most `medium` and is flagged as an absence finding |
| **Constraints** | Self-hosted where it matters; low and easy maintenance for a solo maintainer; Claude Code or the Claude Agent SDK is the only agent runtime; configure before building, but say where glue costs more than a small service |
| **Inputs** | [board-core.md](../workflows/board-core.md) §2, §3, §6 to §11; [feature-workflow.md §6.3, §6.4](../workflows/feature-workflow.md#63-tooling-and-existing-solutions); [research-workflow.md §9.3, §9.4](../workflows/research-workflow.md#93-tooling-and-existing-solutions); `HI-01` to `HI-12` |
| **Output** | Input to the PRD: what is configured and what is built |

## Contents

1. [Summary and recommendation](#1-summary-and-recommendation)
2. [Findings](#2-findings)
3. [Capability-by-candidate matrix](#3-capability-by-candidate-matrix)
4. [Candidates by family](#4-candidates-by-family)
5. [Candidate stacks](#5-candidate-stacks)
6. [Recommended stack](#6-recommended-stack)
7. [What this means for the PRD](#7-what-this-means-for-the-prd)
8. [Open questions and unknowns](#8-open-questions-and-unknowns)
9. [Evidence log](#9-evidence-log)

---

## 1. Summary and recommendation

> **Decision (owner, 2026-12-03): Stack A, with a one-way push mirror to GitHub.** The owner's answers settle the unknowns that could have changed the recommendation (§8.1):
>
> - **`UQ-01`**: most repositories are on GitHub today, but paid GitHub features are excluded. Variant A′ is therefore out: on the free plan it lacks protection of private repositories and secret push protection, which must be enforced by permission (`HI-02`). Gitea becomes the working forge; each repository is migrated into it and **push-mirrored one way** to GitHub, so GitHub stays a read-only copy. Two-way sync is rejected: two writable copies diverge.
> - **`UQ-02`**: the harness has one user, its owner, for personal use, and building it is itself a goal (learning by building). The session runner supports both credentials, a subscription login and an API key, chosen in configuration. Before running unattended sessions on a subscription login, the owner confirms in Anthropic's terms that this use is allowed. Cost is metered from the session results in both cases.
> - **`UQ-03`**: the owner does not know Kandev. Stack C is not pursued: adopting a fast-moving experimental product contradicts the learning goal. Reading its workflow and Office-mode design for ideas (half a day, optional) replaces the 2- to 3-day evaluation.
>
> The confidence of the evidence is unchanged (`low`, mostly grade B). The pilot provides the first grade A evidence. The [PRD](../prd.md) builds on this decision.

**Answer.** No existing tool, or plausible combination of tools, provides the core of the harness. That core is a state machine that reads workflows as data, enforces transitions, gates and single-holder claims, derives labels and the item's column from increment state, and keeps a typed append-only journal and a human inbox. Every board checked leaves these to the user, or puts them in a paid tier, or covers only part of them (`FN-01`, `FN-02`). Every workflow engine models task pipelines, not a board with claims, and none has a cross-workflow approval inbox (`FN-04`, `FN-05`). The agent kanban projects that come closest are experimental or unmaintained (`FN-10`, `FN-11`).

What *is* available and worth configuring:

- the runtime primitives of Claude Code and the Agent SDK: sessions per role, worktrees, hooks, managed settings, sandbox and cost per session (`FN-07`, `FN-16`);
- server-side protection of the trunk by a forge (`FN-08`, `FN-12`);
- a board UI and API that humans already know;
- Slack as the notification and response channel (`FN-18`).

**Recommendation: Stack A.** The stack has four parts:

- **Gitea** for repositories, branch protection, issues, the project board and Actions.
- **A small harness service written by us.** It holds the state machine (workflows as YAML), the item store and journal, the scheduler, the session runner and the Slack inbox, on SQLite or Postgres.
- **Claude Code**, run headless with managed settings, hooks and the sandbox, one worktree per claim.
- **Slack** in Socket Mode.

The board is a projection that the harness writes; it is not the source of truth. Confidence of the recommendation: `low` (`RW-UNC-004`). Some findings it rests on are absence findings or single-source, and two unknowns could change it (§8, `UQ-01` and `UQ-02`).

**Top three reasons.**

1. **We build the core in every stack anyway.** Transitions, claims, derived labels, column derivation and the inbox have to be built (`FN-01`, `FN-02`, `FN-04`). Adding a workflow engine or a second board would add glue and upgrades without removing any of that work (§5).
2. **Gitea is the smallest self-hosted footprint that still gives the protections that must not be prompts.** It is one Go binary on SQLite or Postgres. Force-push blocking, push allowlists and protected files are free. It has a REST projects API and an official MCP server (`FN-12`). GitLab Free needs 8 to 16 GB of RAM and puts scoped labels and push rules in paid tiers (`FN-14`). Forgejo has no projects API (`FN-13`).
3. **Claude Code already provides the runtime pieces.** Headless sessions with per-role agents and settings, worktrees, hooks that deny even in bypass mode, a sandbox, and per-session cost in the result (`FN-07`, `FN-16`, `FN-20`). The harness service only launches sessions and records results; it does not reimplement them.

**Where gluing would cost more than building.** Each of these was assessed in §4 and §5:

- **A workflow engine for gates.** Temporal, n8n, Windmill or Kestra would add a server, upgrades and licence limits. The harness waits are rows with deadlines checked by a periodic job, which needs no durable execution (`FN-06`).
- **Plane CE in front of Gitea.** Two systems to sync, about 10 extra containers, and the features that would help (types, workflows, automations, Slack) are paid (`FN-15`).
- **Bending Kandev** to the gated workflows. Office mode is experimental, the code moves fast, and a fork must stay AGPL (`FN-10`).

---

## 2. Findings

Each finding cites evidence IDs from §9. "Absence" marks a finding that rests on documentation not mentioning a feature.

| ID | Finding | Evidence | Confidence |
|---|---|---|---|
| `FN-01` | Enforcing allowed column transitions is not available in the free edition of any board checked except OpenProject Community, which has workflows per role and type that the pricing page does not list as Enterprise. Plane puts transition rules in Business and approvals in Enterprise Grid. GitHub, Gitea, Forgejo and GitLab Free document no transition enforcement on boards. Jira Cloud can restrict who may run a transition. The rest (Taiga, Vikunja, Kanboard, Planka, WeKan) document none | E11, E53, E54, F13, F15, G10, L5, A1, E18, E25, E32, E64 | `medium` (absence for most) |
| `FN-02` | No board derives a parent item's column from its sub-items as `FW-GEN-005` requires. Closest: Linear auto-closes a parent when all sub-issues are done (Done only); Jira needs an automation rule per transition; GitHub shows a "Sub-issue progress" count; Kanboard propagates only from parent to children. The harness must compute the column | N1, A5, F16, E35, E12 | `medium` (absence for most) |
| `FN-03` | Sub-items with their own status exist natively in GitHub (100 per parent, 8 levels), Plane (parent field), Taiga (stories and tasks with statuses), Kanboard (subtask status) and Vikunja (subtask relations). Gitea and Forgejo have only dependency links. GitLab Free has tasks without status (status is Premium) | F1, E7, E18, E35, E29, G11, J10, L4, L5 | `medium` |
| `FN-04` | No workflow engine checked has a cross-workflow "pending approvals" inbox. Temporal's UI can send a signal; Prefect has a resume form per run; Kestra resumes from a Gantt tab per execution. Only Kestra's schedule trigger has working-day helpers. The human inbox (`BC-INB-001`) and the working-day response windows must be built | W8, W28, W31, W34 | `medium` (absence) |
| `FN-05` | Engines that describe flows as data (n8n JSON, Windmill OpenFlow JSON, Kestra YAML) model pipelines of steps, not a board with claims and derived labels. Each restricts something the harness needs: n8n's licence (internal use only), paid Git versioning, and public HTTPS for Slack approvals; Windmill's approval permissions are Enterprise and the Community Edition has quotas; Kestra has no RBAC or API tokens in OSS | W11, W12, W15, W17, W22, W24, W25, W31, W33 | `medium` |
| `FN-06` | (Assessment, not evidence.) Harness waits last days, but nothing runs while they last: an agent session ends with a Handoff, and the next step starts on a human response or a deadline. A table of open Requests with deadlines, checked by a periodic job, covers reminders, `stale` and observation windows. Durable execution (Temporal, DBOS, Restate) solves the problem of a long-running process surviving restarts, which the harness does not have | `BC-INB-001`, `FW-HUM-005`, `FW-RES-002`; W9, W46 for what engines offer | `low` |
| `FN-07` | Claude Code and the Agent SDK provide the session primitives the harness needs: per-session agent definitions, system prompt, allowed and disallowed tools, permission mode, cwd and settings sources; resume and fork; hooks whose deny wins even in `bypassPermissions`; structured output; in-process MCP tools; `--worktree` and subagent `isolation: worktree`; managed settings that users and projects cannot override | C4, C6, C7, C8, C10, C11, C12, C14 | `medium` |
| `FN-08` | Claude Code permission rules on Bash are not a security boundary: `Bash(git push *)` does not stop `git -C . push`, `sh -c` or an absolute path. Read deny rules do not stop scripts that open files themselves. The sandbox does not cover the Read, Edit and WebFetch tools, hooks or MCP servers. Trunk protection and force-push blocking must therefore be enforced server-side by the forge, with Claude Code settings as a second layer | C12, C13 | `medium` |
| `FN-09` | `claude-code-action` (GitHub Actions) states that Claude does not merge or force-push, but enforces this in the system prompt only. Its official GitHub App requests broad permissions. It has no official Gitea or Forgejo support (community forks only) | C16, C35, C32 | `medium` |
| `FN-10` | Kandev is the closest existing "agent kanban". It is a Go binary with SQLite, a kanban board, multi-step workflows with an agent per step exported as YAML, review gates, and worktree, Docker or Kubernetes executors; it runs Claude Code through ACP. Roles, an approvals inbox, routines, budgets and cost tracking exist only in Office mode, which is "experimental", "disabled by default in production" and "not yet a stable production contract". Licence AGPL-3.0. Its README does not say whether step transitions can be restricted | K17, K18, K41 | `medium` |
| `FN-11` | Several projects in the "agent kanban" and AI-dev families are unsuitable as foundations because of their status: Vibe Kanban (company shut down 2026-04-10, community maintained), Automaker (not maintained), Aperant (2.x in maintenance, PRs paused), SWE-agent (superseded), Devika (experimental, successor named), Plandex Cloud (wound down), Sweep (pivoted to a JetBrains assistant), Huly (repository frozen, hosted service shut down), Focalboard (not maintained) | K1, K2, K15, K16, K30, K31, K32, K33, E57, E38 | `medium` |
| `FN-12` | Gitea: MIT; v28.4.0 (2026-11-15); one Go binary on SQLite, Postgres or MySQL. Free branch protection covers push allowlists, force push off or allowlisted, required approvals, status checks, protected file patterns, and turning off admin force-merge. Exclusive scoped labels. A REST projects API with column and card moves in 28.4. An official MCP server (MIT, v1.13.0) with project, label, dependency and Actions tools. Gaps: no sub-issues, no transition enforcement, no project-board webhook event, no native push-time secret scanning. Project workflows (event → move column or label) need Gitea 29, not yet released | G1, G3, G4, G6, G7, G8, G9, G10, G11, G12 | `medium` |
| `FN-13` | Forgejo (GPLv3+, v17.0.2, LTS v15) has kanban projects but no project endpoints in its REST API, and its branch-protection API shows no explicit force-push fields | J1, J2, J3, J10, J11 | `medium` |
| `FN-14` | GitLab Self-Managed Free needs 8 vCPU and 16 GB RAM (8 GB minimum), and its upgrades follow mandatory stops. Scoped labels, work item status, epics and push rules are Premium; secret push protection is Ultimate. Its MCP server is available on Free | L1, L2, L3, L4, L5, L7, L8, L10, L11 | `medium` |
| `FN-15` | Plane Community Edition (AGPL-3.0, v1.5.1) has the best agent API among self-hosted boards: REST with a published rate limit (60 requests/min), signed webhooks carrying `previous_attributes`, an activities API, parent work items and an official MIT MCP server that works with self-hosted instances. In Community: no work item types, custom properties, workflows, automations, Slack or page history (paid). Footprint: Postgres, Redis, MinIO and about 10 containers, 4 GB RAM minimum | E1, E2, E3, E4, E5, E6, E9, E10, E11, E12 | `medium` |
| `FN-16` | The cost of each session is reported in the result (`total_cost_usd`, per-model `costUSD`, turns, duration) of both the SDK and `claude -p --output-format json`. It is a client-side estimate, not billing data, and a resumed session reports its whole spend, so summing results double-counts. OpenTelemetry metrics (`claude_code.cost.usage`, `token.usage`) carry `session.id`; custom attributes such as an item ID and role can be added per session through `OTEL_RESOURCE_ATTRIBUTES` | C5, C10, C20, C21 | `medium` |
| `FN-17` | Replaying an evaluation set: Promptfoo (MIT) has an `anthropic:claude-agent-sdk` provider with a working-directory copy, permission mode, budget, and cost and token output. Langfuse (MIT core) has datasets and experiments in self-hosted OSS, but needs Postgres, ClickHouse, Redis and S3 | C30, C25, C26, C27, C28 | `low` (part secondary) |
| `FN-18` | Slack Socket Mode delivers interactive button clicks over a WebSocket without a public URL. Official Bolt exists for JS, Python and Java; Go has the community `slack-go/slack` with a `socketmode` package (BSD-2, v0.36.0). No maintained, generic, self-hosted approval bot was found. n8n's Slack approvals require n8n to be reachable over public HTTPS | W67, W68, W69, W70, W71, W15 | `medium` |
| `FN-19` | Terms: products built on the Agent SDK should use API keys. Subscription (OAuth) login is intended for "ordinary use", and Pro/Max limits "assume ordinary, individual usage of Claude Code and the Agent SDK". Whether a personal harness running many unattended sessions counts as ordinary use is not stated | C1, C22 | `medium` (the applicability is unknown, `UQ-02`) |
| `FN-20` | The Agent SDK exists for TypeScript (v0.3.335) and Python (v0.2.189). A harness in Go drives the CLI instead: `claude -p` takes the agent definitions, settings, MCP config, allowed tools and permission mode, returns cost in JSON, runs project and managed hooks (not in `--bare` mode), and ends a turn cleanly on SIGINT | C2, C3, C10, C11 | `medium` |
| `FN-21` | GitHub.com has the richest native board model for this design: issue types, sub-issues, a Status field with up to 50 options, and `sub_issues` webhooks. But project item webhooks (`projects_v2_item`) are organisation-only, and protected branches on private repositories and repository-level secret push protection need paid plans or add-ons | F1, F3, F6, F7, F11, F13 | `medium` |
| `FN-22` | Pre-emption at a safe point (`BC-SCH-003`) is partly supported: a PreToolUse hook can return `defer`, ending the turn with `tool_deferred` so it can be resumed, and `interrupt()` or SIGINT end a turn cleanly. There is no primitive for "after the current edit and a Handoff"; that sequencing is the harness's | C6, C9, C10 | `medium` |

---

## 3. Capability-by-candidate matrix

**Capabilities** (from the task):

1. Board: type field, columns, labels, sub-items with their own status, column derived from them, automation and webhooks, an API fit for agents.
2. Workflow engine: allowed transitions and gates, workflows as data.
3. Agent orchestration: sessions per role and phase, claims, scheduling with pre-emption, scheduled jobs.
4. Isolation: a working copy per claim, protections enforced by permission.
5. Artifact storage: versioned artifacts, typed append-only journal.
6. Human inbox: one queue, digest, verbatim responses, Slack.
7. Observability: cost per session and item, rework rounds, human minutes, eval replay.

**Cell values.**

- **Yes**: native and free in the self-hosted or free edition.
- **Paid**: exists in a paid tier only.
- **Partial**: covers part of the capability; the part is stated.
- **No**: not found.
- **n/a**: outside what the tool does.

Every cell rests on the findings of §2 and the evidence of §9.

### 3.1 Boards and forges

| Candidate | 1 Board | 2 Engine | 3 Orchestration | 4 Isolation | 5 Artifacts | 6 Inbox | 7 Observability |
|---|---|---|---|---|---|---|---|
| **Gitea** 28.4 | Partial: scoped labels, projects API, MCP; type as label; no sub-issues; no board webhook | No (column automation in 29) | Partial: Actions runner, cron | **Yes**: branch protection, force-push off, protected files (server-side) | Partial: issues, comments, wiki | Partial: Slack webhook type | No |
| **Forgejo** 17 | Partial: no projects API | No | Partial: Actions | Partial: force-push fields not exposed in API | Partial | Partial | No |
| **GitLab** Free 19.6 | Partial: label boards; scoped labels, status and epics Premium | No | Yes: CI | Yes: protected branches; push rules Premium; secret push protection Ultimate | Partial | Yes: Slack app | No |
| **GitHub.com** (org) | Yes: types, sub-issues, Status field, webhooks (org); roll-up needs code | No | Yes: Actions, claude-code-action | Paid for private repos | Partial | Yes: Slack app | No |
| **Plane CE** 1.5 | Partial: parent items, states, signed webhooks, MCP; types and properties Paid | Paid (Business) | No | n/a | Partial: activities; page history Paid | Paid | No |
| **OpenProject** CE 18 | Yes: types, statuses, relations; MCP Paid | Partial: transitions per role and type (Community, inferred) | No | n/a | Partial: journals, wiki | No (community plugin) | No |
| **Taiga** 6.10 | Partial: types, statuses, tasks; tokens awkward | No | No | n/a | Partial: history with diffs | Partial: contrib plugin | No |
| **Vikunja** 2.8 | Partial: kanban, labels, subtasks, built-in MCP; no custom fields | No | No | n/a | Partial: comments; audit log Pro | No | No |
| **Kanboard** 1.2.58 | Partial: subtask status, 25 automatic actions; maintenance mode | No | No | n/a | Partial | Partial: plugin | No |
| **Planka** 2.3 | Partial: custom fields, webhooks; fair-use licence | No | No | n/a | Partial | Partial: Apprise | No |
| **WeKan** 13.40 | Partial: custom fields, rules, webhooks | No | No | n/a | Partial | No | No |
| **Kan** | Partial: labels, MCP; no releases | No | No | n/a | No | No | No |
| Focalboard, Huly | Unmaintained or frozen (`FN-11`) | | | | | | |
| *Linear* (SaaS) | Yes: sub-issues, agent API, MCP; Free capped at 250 issues | Partial: parent auto-close | Partial: cloud coding agent | n/a (vendor sandbox) | Partial | Yes | No |
| *Jira Cloud* (SaaS) | Yes | Partial: restrict transitions, automation | Partial: Claude agent (cloud) | n/a | Partial | Yes | No |

### 3.2 Workflow engines and libraries

| Candidate | 1 Board | 2 Engine | 3 Orchestration | 4 Isolation | 5 Artifacts | 6 Inbox | 7 Observability |
|---|---|---|---|---|---|---|---|
| **Temporal** 1.32 | n/a | Partial: durable waits with timeout, signals; flows are code | Yes: schedules | n/a | Partial: event history | No: no approvals view | Partial: workflow history |
| **n8n** 3.4 | n/a | Partial: JSON flows; licence internal use | Yes: cron | n/a | No | Partial: Slack send-and-wait; public HTTPS | Partial |
| **Windmill** 1.896 | n/a | Partial: OpenFlow JSON, approval steps; permissions Paid | Yes | n/a | No | Partial: Slack approvals | Partial |
| **Kestra** 2.1 | n/a | Partial: YAML, Pause with timeout | Yes: cron with working-day helpers | n/a | No | Partial: resume per execution | Partial |
| **Prefect** 3.9 | n/a | Partial: suspend with typed input; Python only | Yes | n/a | No | Partial: resume form | Partial |
| Restate, Hatchet, DBOS, Inngest, Trigger.dev | n/a | Partial: durable waits with timeout; code only; licences vary (BSL, MIT, SSPL, Apache) | Yes except Restate (no native cron) | n/a | No | No | Partial |
| **State-machine libraries** (`qmuntal/stateless`, `looplab/fsm`, XState, python-statemachine, transitions) | n/a | Partial: guards, external state; loading from YAML is ours to write except `transitions` | No | n/a | No | No | No |

### 3.3 Agent runtime, orchestrators and observability

| Candidate | 1 Board | 2 Engine | 3 Orchestration | 4 Isolation | 5 Artifacts | 6 Inbox | 7 Observability |
|---|---|---|---|---|---|---|---|
| **Claude Code CLI** 2.1 (headless) and **Agent SDK** (TS, Python) | n/a | n/a | Partial: sessions per role, resume, interrupt, hook `defer`; no claims or scheduling | Yes: worktrees, managed settings, hooks, sandbox; Bash rules not a boundary | Partial: in-process MCP tools to build on | n/a | Yes: cost per session (estimate), OTel with custom attributes |
| **claude-code-action** v1 | n/a | n/a | Partial: issue and PR triggers, schedule | Partial: no-merge is prompt-only | n/a | n/a | Partial |
| **Kandev** 0.106 | Yes: kanban, workflow steps | Partial: YAML workflows, review gates; transition restriction unknown | Yes: agent per step, executors; roles and routines experimental | Yes: worktree, Docker, Kubernetes | Partial: task MCP | Partial: Office inbox (experimental) | Partial: Office costs (experimental) |
| **Multica** 0.14 | Yes: board, In Review column | No | Yes: daemon spawns CLIs, squads, autopilots | Partial: per-run dir, usually worktree | No | Partial: inbox | Yes: usage per agent and issue |
| **Agent Orchestrator** 0.15 | Partial: automatic lanes | No | Yes: orchestrator, workers, reviewer | Yes: worktree | No | Partial: "Needs you" lane | No |
| agtx, Kanban Code, Cline Kanban | Partial: local boards | Partial: agent per phase (agtx) | Partial | Yes: worktree | No | No | Partial: cost (Kanban Code) |
| Claude Squad, CCManager, Nimbalyst, Sculptor, Conductor | No (or session board) | No | Partial: parallel sessions | Yes: worktree | No | No | No |
| Backlog.md, Task Master, CCPM | Partial: tasks in git, MCP | No | No | No | Partial: Markdown in git | No | No |
| Ruflo (claude-flow) | No | No | Partial: swarms, hooks | No | Partial: memory | No | Partial |
| **OpenHands** 1.48 | No | No | Partial: Agent Canvas, runs Claude Code via ACP | Yes: container per conversation | No | No | Partial |
| **Promptfoo** 0.127 | n/a | n/a | n/a | Partial: working-dir copy | n/a | n/a | Yes: eval replay with cost |
| **Langfuse** 4.92 | n/a | n/a | n/a | n/a | n/a | n/a | Yes: traces, datasets, experiments; heavy footprint |
| **Arize Phoenix** 22.1 | n/a | n/a | n/a | n/a | n/a | n/a | Yes: SDK integration; ELv2 licence |
| **ccusage** 20.1 | n/a | n/a | n/a | n/a | n/a | n/a | Partial: cost reports from local CLI data |

**Reading the matrix.** Capabilities 2, 3 (claims and scheduling), 5 and 6 have no "Yes" in any self-hostable free edition outside the experimental parts of Kandev. Capability 4 is split: Claude Code covers the working copy, and the forge covers the server-side protections. Capability 1 is covered in part by every board, and no board covers derivation.

---

## 4. Candidates by family

### 4.1 Self-hosted boards

| Candidate | Licence | Latest release | Footprint | Assessment |
|---|---|---|---|---|
| Plane CE | AGPL-3.0; Commercial edition closed | v1.5.1, 2026-11-25 | Postgres, Redis, MinIO, about 10 containers, 4 to 8 GB RAM | Best API, webhooks and MCP; the useful automation is paid (`FN-15`) [E1–E13] |
| OpenProject CE | GPL-3.0; Enterprise add-ons | v18.0.1, 2026-12-03 | All-in-one container, or Compose with 7 services; Postgres 18; migrations even in patch releases | The only free transition rules per role and type (inferred, `FN-01`); MCP is Enterprise [E47–E56] |
| Vikunja | AGPL-3.0; Pro is waitlist-only | v2.8.0, 2026-11-05 | One container on SQLite | Lightest board with MCP; no custom fields or transition rules [E22–E29] |
| Taiga | MPL-2.0 | 6.10.2, 2026-07-02 | About 8 services including RabbitMQ | History with field diffs; awkward token auth; Slack plugin with an uncertain future [E14–E21] |
| Kanboard | MIT | v1.2.58, 2026-11-21 | One PHP container, SQLite | Maintenance mode; synchronous webhooks with a 1 s limit [E30–E36] |
| Planka | Fair-use (not OSI); Pro commercial | v2.3.1, 2026-11-05 | Two containers | Custom fields; webhook events not documented [E41–E46] |
| WeKan | MIT | v13.40, 2026-12-02 | Meteor with MongoDB or FerretDB, 4 GB RAM | Rules and webhooks; frequent releases; API auth not verified [E62–E64] |
| Kan | AGPL-3.0 | No releases published | Postgres | Has an MCP server but few features [E65, E66] |
| Focalboard, Mattermost Boards | Other | Not maintained / maintenance mode | — | Excluded (`FN-11`) [E37–E40] |
| Huly | EPL-2.0 | v0.7.426, frozen | CockroachDB, Redpanda, Elasticsearch, MinIO | Excluded (`FN-11`) [E57–E61] |

### 4.2 Forge-native boards

- **Gitea** is the best self-hosted base (`FN-12`). Release cadence: 28.0 on 2026-09-30, then a minor release about every two weeks [G1, G2]. Planning implications:
  - **Increments** become linked issues or PRs, using the dependencies API.
  - **The item type** becomes an exclusive scoped label (`type/feature`), or an issue-form field.
  - **The item's column** is computed by the harness and written through the projects API.
  - **Manual card moves** emit no webhook (no board event exists), so the harness must reconcile them on a schedule.
- **Forgejo**: excluded for now because agents cannot read or write project boards through the API (`FN-13`).
- **GitLab Free**: excluded on footprint, upgrade burden and the features reserved to paid tiers (`FN-14`).
- **GitHub.com in an organisation**: the best native model if self-hosting the forge is not required (`FN-21`). It still does not enforce transitions or derive the parent's column (`FN-01`, `FN-02`). Branch protection for private repositories is on paid plans. The plans page and the rulesets page disagree on the details (`UQ-05`).

### 4.3 SaaS reference points

- **Linear** shows the closest model to "assign an issue to an agent". Agents are delegates while a human stays assignee; agent session webhooks must be acknowledged within 10 s; agents are scoped to teams; there is an MCP server [N1–N5]. Its cloud coding agent runs Claude Code in Linear's sandbox [K36]. Not self-hosted; the Free plan is capped at 250 issues [N3].
- **Jira Cloud** can restrict a transition to groups [A1] and roll a parent up through an automation rule [A5]. The Claude Agent for Jira runs in Anthropic's Managed Agents and opens draft PRs [K37]. Not self-hosted.
- Both are useful as design references for the agent-delegation pattern, not as candidates.

### 4.4 Workflow engines

- **Temporal** has the strongest semantics: `AwaitWithTimeout`, signals and schedules [W6, W9]. The costs are:
  - a server plus Postgres;
  - manual schema migrations on upgrade, and Helm chart versions tied to image versions [W4];
  - flows written as code, with no DSL;
  - no approvals view [W8].
  It solves durability, which the harness does not need (`FN-06`).
- **n8n, Windmill and Kestra** describe flows as data, but each has a blocking restriction (`FN-05`). Kestra is the cleanest "adopt" option if an engine is ever wanted: Apache-2.0, YAML, a Pause task with timeout, working-day schedule helpers [W30–W34]. It is a JVM server, and RBAC and API tokens are paid [W33].
- **Restate, Hatchet, DBOS, Inngest and Trigger.dev** are code-first durable execution [W35–W55].
  - **DBOS Go** is a library on Postgres or SQLite with durable `Recv` waits of days and cron schedules [W46]. It is the fallback if waits turn out to need durability (§6.2). Its management console, Conductor, is proprietary [W47].
- **State-machine libraries** are small, permissively licensed and maintained [W56–W66]:
  - **`qmuntal/stateless`** (Go, BSD-2) supports external state storage.
  - **`looplab/fsm`** (Go, Apache-2.0) has plain event structs that are easy to load from YAML.
  - **Python `transitions`** loads from JSON or YAML, but releases slowly.
  None reads a workflow file natively in Go, so the loader is ours.

### 4.5 Claude Code and the Agent SDK

The runtime primitives and their gaps are mapped in §7.2. Points that shape the design:

- **Hard guarantees come from the forge and the OS, not from Bash rules** (`FN-08`). Each claim runs with four layers:
  - a forge account whose token cannot push to protected lines;
  - the sandbox, with `denyRead` and credential masking;
  - managed settings with `allowManagedHooksOnly` and `disableBypassPermissionsMode`;
  - PreToolUse hooks set to `onFailure: block` [C6, C11, C12, C13].
- **No dedicated primitive blocks skipped git hooks** (`--no-verify`). Hooks are protected from writes by the sandbox [C13]. A server-side check (CI status required by branch protection) is the enforceable equivalent [G3].
- **Worktrees created by `-p` runs are not cleaned up automatically** [C14]. The harness owns worktree creation and removal per claim; that is also what `ART-CLOSURE` requires.
- **Agent teams cannot be the orchestration layer.** They are experimental and do not spawn in `-p` or SDK sessions [C19].
- **Authentication** is an open question that affects cost and terms (`FN-19`, `UQ-02`).

### 4.6 Community orchestrators and AI-dev platforms

- **Kandev** (`FN-10`) is the only candidate worth evaluating as an adoption target. It should be evaluated as a product, not forked: AGPL-3.0, 106 releases, and the relevant features are experimental [K17, K18, K41].
- **Multica** is the runner-up for "agents as assignees". It needs Postgres and Docker, uses a source-available licence that forbids hosting or embedding it commercially, and has no diff view [K19–K21].
- Ideas worth reusing, not code:
  - Kandev's executor abstraction (local, Docker, Kubernetes, SSH) and its task MCP [K17];
  - Kanban Code's card moves inferred from Claude hooks and PR status [K24];
  - agtx's agent-per-phase configuration and phase completion detected from artifact files [K23];
  - the ACP adapter `claude-agent-acp`, which Kandev and OpenHands both use to drive Claude Code [K17, K27].
- **OpenHands** runs Claude Code through ACP in a container per conversation, but has no board [K26, K27].
- **Hosted agent offerings** (GitHub Copilot or Agent HQ, Linear, Jira) fail the self-hosting constraint [K34–K37].

### 4.7 Observability and evaluation

- **Cost per session**: from the session result, stored by the harness (`FN-16`).
- **Cost per item**: the sum over the item's sessions, without double-counting resumed sessions [C5].
- **Rework rounds, stop conditions, time per column and waivers**: counted by the harness from its own journal. No tool provides them, because they are defined by our workflows.
- **Human minutes**: no tool measures time a human spends on a request. The harness can record open-to-answer latency; true minutes need a self-report or an estimate (`UQ-07`).
- **OTel**: an optional second channel. Tagging each session with `item.id`, `role`, `phase` and `harness.version` sends standard metrics to any collector [C20, C21].
- **Langfuse**: deferred because of its footprint [C25].
- **Evaluation replay** (`BC-VER-004`): Promptfoo's Agent SDK provider can run reference items as test cases with cost output [C30]. A replay can also be a harness mode that runs a reference item end to end on a scratch copy and compares the metrics of `BC-VER-003`. Which one to use is a PRD decision (`UQ-08`).

---

## 5. Candidate stacks

Effort is an estimate in working days for one person to reach a **pilot**. A pilot means one class S feature and one bug, run end to end through the harness on one real project, with Slack gates and metrics recorded (the automated counterpart of `HI-11`). The estimates are judgment, not evidence, and are `low` confidence.

### 5.1 Stack A: Gitea + harness service (recommended)

| Aspect | Content |
|---|---|
| **Components** | Gitea (one binary or container, SQLite or Postgres) with an Actions runner; the harness service (one binary, the same database or SQLite); Claude Code CLI on the host or in a devcontainer; Slack app in Socket Mode |
| **Configured** | Gitea: <ul><li>trunk protection: push disabled for agent accounts, force push off, admin force-merge off, required status checks, protected files</li><li>one bot account per role</li><li>scoped labels `type/*`, `status/*` and the label set of `FW-LBL-001`</li><li>one project with the eight columns</li><li>CI with a secret scanner as a required check</li></ul> Claude Code: <ul><li>managed settings: deny rules, `allowManagedHooksOnly`, bypass disabled</li><li>the sandbox with `denyRead` on secret paths and credential masking</li><li>agent definitions per role from the generated role cards</li><li>`OTEL_RESOURCE_ATTRIBUTES` per session</li></ul> Slack: <ul><li>the channel for the inbox and alerts</li></ul> |
| **Built** | <ul><li>Workflow format (YAML) and its loader on `looplab/fsm` or `qmuntal/stateless`</li><li>Item store (`ART-ITEM`) and append-only journal (five entry types) in the database</li><li>Artifact store with versions and section ownership</li><li>Harness MCP server, the only write path for agents: claim, journal entries, artifact writes, Questions, Requests</li><li>Label and column derivation, and projection to Gitea labels and board</li><li>Reconciler that reverts manual board edits and records them</li><li>Scheduler: ordering, Question routing, pre-emption signal</li><li>Session runner: worktree per claim, `claude -p` with role card, settings and budget; cost capture; clean-up</li><li>Periodic jobs: reminders, `stale`, digest, observation windows, retro</li><li>Slack inbox with buttons for gate outcomes and a link to the full Request, responses stored verbatim</li><li>Working-day calendar</li><li>Metrics tables</li></ul> |
| **Maintenance** | Gitea minor upgrades about every two weeks: replace the binary, migrations run on start [G1, G2]. Claude Code CLI updates. One service of our own. No message queue, no JVM, no object store |
| **Risks** | <ul><li>Gitea has no sub-issues and no board webhook, so the board stays a projection, and human edits on it are reverted rather than honoured</li><li>Claude Code CLI flags and hook semantics change often: v2.1.335 on 2026-12-03 [C33], and the default permission mode of `-p` changed in v2.1.302 [C10]</li><li>The harness service is a growing codebase owned by one person</li><li>Secret scanning depends on a CI scanner not assessed here</li></ul> |
| **Effort to pilot** | About 32 to 35 days (estimate): <ul><li>Gitea and settings: 2</li><li>workflow format, loader and state machine: 5</li><li>store, journal, artifacts and MCP tools: 7</li><li>session runner and isolation: 5</li><li>projection and reconciler: 3</li><li>inbox, Slack, reminders and digest: 5</li><li>metrics: 2</li><li>margin for unknowns: 3 to 6</li></ul> |

### 5.2 Stack B: Plane CE as the board, Gitea for code, harness service

| Aspect | Content |
|---|---|
| **Components** | Everything in Stack A, plus Plane CE: Postgres, Redis, MinIO and about 10 containers, 4 to 8 GB RAM [E3] |
| **Configured** | Stack A's configuration, plus Plane: <ul><li>states for the eight columns</li><li>labels</li><li>parent work items for increments</li><li>webhooks to the harness (signed, with previous values)</li><li>the official MCP server, read-only for agents</li></ul> |
| **Built** | Everything in Stack A, plus: <ul><li>two-way sync between Plane items and the harness store</li><li>linking Plane items to Gitea PRs</li><li>reverting illegal state changes made in Plane (no transition rules in Community)</li><li>deriving types from labels (types are paid)</li><li>Slack still goes through the harness (Plane's Slack is paid)</li></ul> |
| **Maintenance** | Two products to upgrade, one of them a multi-container stack with a migrator, with MinIO and Redis to back up |
| **Risks** | <ul><li>The features that would reduce building (types, workflows, automations, Slack) are in the closed Commercial edition [E4, E5]</li><li>Sync and reconciliation bugs between two sources of state</li><li>An API rate limit of 60 requests/min per key, which the sync must stay under [E6]</li></ul> |
| **Gain over A** | <ul><li>A better board for humans: parent and child view, activity, pages</li><li>Webhooks on human edits, so they can be accepted or rejected immediately rather than at the next reconcile</li></ul> |
| **Effort to pilot** | About 39 to 45 days (estimate): Stack A plus 7 to 10 for Plane setup, sync and reconciliation |

### 5.3 Stack C: adopt Kandev, add the harness rules around it

| Aspect | Content |
|---|---|
| **Components** | Kandev (one binary, SQLite) [K17]; Gitea or GitHub for repositories and protection; Claude Code via ACP |
| **Configured** | <ul><li>Kandev workflows (YAML) with an agent per step and review gates</li><li>worktree or Docker executors</li><li>possibly Office mode for roles, inbox, routines and cost</li><li>forge protection as in Stack A</li></ul> |
| **Built** | Unknown until evaluated. Likely: <ul><li>transition and gate enforcement if Kandev's steps cannot be restricted (`UQ-03`)</li><li>the typed journal and artifact ownership</li><li>label derivation</li><li>the Slack inbox with verbatim responses</li><li>ordering across item types with pre-emption</li><li>observation windows</li><li>metrics beyond cost</li></ul> These would be written as plugins against Kandev's MCP or API, or as a fork |
| **Maintenance** | Tracking a fast-moving AGPL project (106 releases); possibly a fork |
| **Risks** | <ul><li>Office mode is experimental and "not yet a stable production contract" [K41]</li><li>The workflow model may not hold the gate and loop-back rules of the specifications</li><li>A fork must stay AGPL and would diverge quickly</li></ul> |
| **Effort to pilot** | 2 to 3 days to evaluate. Then between about 15 days (if Kandev's model fits) and more than Stack A (if it does not). This is the widest range of the three |

### 5.4 Variant A′: GitHub.com instead of Gitea

Same as Stack A, with GitHub.com in an organisation replacing Gitea, for when self-hosting the forge is not required (`UQ-01`).

- **Gains**: native sub-issues and issue types, `sub_issues` and `projects_v2_item` webhooks, the official GitHub MCP server, the Slack app (`FN-21`).
- **Costs**: a paid plan for protection of private repositories, and a paid add-on for repository-level secret push protection [F6, F7].
- **`claude-code-action`** stays optional: its no-merge guarantee is prompt-only (`FN-09`), so trunk protection still comes from rulesets.
- **Effort**: about 3 days less than Stack A (no forge to host, richer board model).

---

## 6. Recommended stack

### 6.1 Stack A, and why

1. **The core is built in every stack.** `FN-01`, `FN-02` and `FN-04` hold for every candidate. What differs between the stacks is how much extra glue and upkeep comes on top of that core: Stack A has the least.
2. **Low maintenance follows from few moving parts.** Stack A runs two binaries and one database, with no queue, JVM or object store (`FN-12`, §5.1). Plane adds about 10 containers (`FN-15`), GitLab 8 to 16 GB of RAM and upgrade stops (`FN-14`), Temporal a server with manual schema migrations (W4).
3. **Enforcement by permission is available where it must be.** It sits on the forge (`FN-12`), and Claude Code adds a second layer (`FN-07`, `FN-08`). The harness MCP server, as the only write path for agents, enforces claims, ownership and transitions by construction rather than by hooks.
4. **The session runner is thin.** Headless Claude Code takes agent definitions, settings and budgets, and returns cost (`FN-16`, `FN-20`). The harness launches sessions; it does not implement an agent loop.
5. **Kandev stays an option, not a dependency.** If its evaluation goes well, Stack C can be adopted without the work on Stack A being lost: the forge and Claude Code configuration carry over (§6.2).

**Language of the harness service.** It can be Go, the owner's language, driving `claude -p` (`FN-20`). It can be TypeScript using the Agent SDK in-process: typed messages, `canUseTool`, `interrupt()` and in-process MCP tools [C4, C9]. Both work. Go keeps the codebase in one language and the hooks as small Go binaries. TypeScript gets SDK features first. This is a PRD decision (`UQ-06`).

### 6.2 Conditions for switching

| If… | Then… |
|---|---|
| The Kandev evaluation (2 to 3 days, before PRD sign-off) shows that step transitions can be restricted, review gates hold a recorded human approval, and Office mode is marked stable | Re-assess Stack C against Stack A on the pilot effort |
| The projects already live on GitHub and self-hosting the forge is not required (`UQ-01`) | Use variant A′ |
| Humans find the Gitea board unusable for following items (no parent and child view), measured on the pilot | Put Plane CE in front (Stack B), or build a read-only item view in the harness, whichever the pilot shows is cheaper |
| Gitea 29 ships project workflows and a board webhook event | Use them to react to human moves immediately instead of reconciling; no change of stack |
| Waits must survive a harness crash mid-sequence (for example a release with several steps that must not repeat) and simple idempotent jobs are not enough | Add DBOS Go as a library on the same database (W46) rather than a workflow server |
| The custom workflows the brainstorming asks for (release notes and others) turn out to be pipelines of automated steps rather than board workflows | Run those pipelines in Gitea Actions; evaluate Kestra only if they outgrow it |
| Langfuse-level tracing becomes necessary (debugging agent behaviour across many sessions) | Add Langfuse or Phoenix with the OTel attributes already in place (`FN-16`) |

---

## 7. What this means for the PRD

### 7.1 `HI-*` requirements: bought or built

**Bought** means configured from an existing tool; **built** means our code. "Mixed" names both parts.

| ID | Requirement | Bought (configured) | Built (our code) |
|---|---|---|---|
| `HI-01` | Generated role cards per role and phase | Claude Code agent definitions and `--agents` / `--append-system-prompt` to load them [C4, C10] | The card generator (a script over the specifications or the workflow data) |
| `HI-02` | What a program can check, the harness enforces | Mixed. **Bought:** trunk protection, force-push blocking, protected files and required checks (Gitea) [G3]; managed settings, deny rules, hooks with `onFailure: block`, sandbox (Claude Code) [C6, C11, C12, C13]; secret scanner in CI (not assessed) | **Built:** the state machine for transitions and gates; claims; artifact ownership per section, enforced in the harness MCP tools; label and column derivation and the `FW-LBL-003` invariants; the reconciler; the PreToolUse hook binaries |
| `HI-03` | Workflows as data, one engine | Nothing (`FN-04`, `FN-05`). A state-machine library as the core [W56–W59] | The declarative format, its validator and its interpreter. Feature, bug and research become three files |
| `HI-04` | XS and S lanes, single-author mode | Nothing beyond `HI-03` | Expressed in the workflow files and the class rules of the interpreter |
| `HI-05` | Human inbox, batching, digest, minutes | Slack in Socket Mode for delivery and buttons [W67, W69] | Queue ordering, batching (`BC-INB-002`), Requests with verbatim responses, reminders, `stale`, digest, working-day calendar, the immediate alert of `BC-INB-005` |
| `HI-06` | Harness version per item, migration at a gate | Git tags on the harness repository | Recording the version in `ART-ITEM` and the migration rule at gates |
| `HI-07` | Metrics from the first item; evaluation set replayed | Session cost from the CLI or SDK result [C5, C10]; OTel attributes [C20, C21]; optionally Promptfoo for replay [C30] | Metrics tables (rework rounds, stop conditions, human touchpoints, time per column, cost per item); the reference-item replay and comparison |
| `HI-08` | Lessons on the board, retro job | Gitea API to open the rule-change pull request [G11] | Lesson entries in the journal store; the retro job that groups patterns and opens the PR |
| `HI-09`, `HI-10`, `HI-11`, `HI-13` | Documentation and process | n/a | n/a |
| `HI-12` | This research | n/a | This document |

**Net:** under Stack A, the PRD specifies one service plus configuration. Roughly:

- **bought**: the parts that must be enforced by permission (forge, Claude Code settings) and the delivery channel (Slack);
- **built**: everything that is specific to our workflows (state machine, journal, inbox logic, scheduling, metrics).

### 7.2 Deferred needs of the workflows, mapped to Stack A

| Need (source) | Covered by | Bought or built |
|---|---|---|
| Artifact versions, statuses, history, index; ownership per section (feature §6.3, `FW-ART-001` to `-006`) | Harness artifact store, written only through harness MCP tools | Built |
| Increments with their own status; column derived; type as a card field (feature §6.3, `FW-GEN-005`, `BC-TYP-001`) | Harness store; projected to Gitea as linked issues or PRs, a `type/*` scoped label and the board column | Built (projection on Gitea API) |
| Append-only journal with five entry types (feature §6.3) | Harness store; mirrored as issue comments for humans if wanted | Built |
| Inbox channel, digest, immediate alerts, verbatim responses, working-day calendar (feature §6.3, research §9.3) | Slack Socket Mode plus the harness inbox | Mixed |
| Trunk, integration, change and scratch lines; protection of trunk and scratch lines (feature §6.3, research §9.3) | Gitea branch protection with name patterns; a required check that rejects scratch revisions in integration lines | Mixed |
| Shared verification environment; QA and security environments (feature §6.3) | Gitea Actions runner; environments from the Project Context | Bought plus Project Context |
| Claims with one holder (feature §6.3, `FW-RES-007`) | Harness MCP `claim` tool on a unique key | Built |
| Spend meter per item and session; suspendable working-time clock (research §9.3, `RW-TBX-007`) | Session cost from results; the clock is harness logic | Mixed |
| Search over items for duplicates and earlier answers (research §9.3) | Gitea issue search and the MCP server [G6]; `docs/research/` in the repository | Bought |
| Links between items of different types (research §9.3) | Harness `links` field; Gitea dependencies for display | Mixed |
| Raw experiment results retrievable after a prototype is removed (research §9.3, `RW-EVD-007`) | Harness artifact store, or Gitea release attachments or wiki | Mixed (`UQ-09`) |
| Bug evidence source and occurrence counting after release (research §9.3) | Project Context (the project's error tracker) | Not part of the harness |
| Scheduled jobs: observation windows, retro, reminders (`BC-ENF-003`) | Harness periodic jobs | Built |
| Stop signal at timebox expiry; pre-emption at a safe point (`RW-TBX-005`, `BC-SCH-003`) | Budget limit per session (`--max-budget-usd`) [C10]; a PreToolUse hook that defers or denies with a "write your Handoff" message when the harness has flagged the claim [C6] | Mixed |

---

## 8. Open questions and unknowns

### 8.1 Unknowns that could change the recommendation

| ID | Unknown | Why it matters | How to settle it |
|---|---|---|---|
| `UQ-01` | Where the target projects' repositories live today (GitHub, elsewhere) and whether self-hosting the forge is required | Decides between Stack A and variant A′; migrating repositories to Gitea is a cost not counted in §5 | **Settled 2026-12-03**: repositories are on GitHub; no paid features. Gitea is the working forge with a one-way push mirror to GitHub. Migration adds about 1 day per project to the pilot |
| `UQ-02` | Whether unattended harness sessions may run on a Claude subscription or need an API key (`FN-19`) | Changes cost per item and therefore `P-COST-CEILING`; the terms are not explicit for a personal harness | **Partly settled 2026-12-03**: one user, personal use. The runner supports both credentials; the owner confirms in the terms which one unattended sessions use before the pilot |
| `UQ-03` | Whether Kandev workflow steps can restrict transitions and record a human approval as a gate; Office mode's maturity in practice | Decides whether Stack C is a real alternative | **Closed 2026-12-03**: Stack C not pursued (learning goal; experimental product). Optional half-day design read for ideas |
| `UQ-04` | Gitea 29 release date and the final shape of project workflows and any board webhook | Removes the reconciler's polling for human board moves | Watch the Gitea blog; not blocking |

### 8.2 Other unknowns

| ID | Unknown | Status |
|---|---|---|
| `UQ-05` | GitHub: whether rulesets apply to private repositories on the Free plan (the plans page and the rulesets page differ); GHES licence cost; whether label writes can be restricted below triage access | Not verified; matters only for variant A′ |
| `UQ-06` | Harness service language: Go driving `claude -p`, or TypeScript with the Agent SDK | PRD decision; both are feasible (`FN-20`) |
| `UQ-07` | How to measure human minutes per Request (`BC-VER-003`): open-to-answer latency is measurable, actual minutes are not | PRD decision; proposal: record latency and a one-click size estimate with each response |
| `UQ-08` | Replay tool for the evaluation set: Promptfoo, or a harness replay mode | Decide after the first reference items exist (`HI-07`) |
| `UQ-09` | Where large raw experiment results are stored (`RW-EVD-007`) | PRD decision |
| `UQ-10` | Secret scanning on Gitea: which scanner, run as a pre-receive hook or as a required CI check | Not researched here |
| `UQ-11` | Python Agent SDK `interrupt()` behaviour while a tool runs; a native primitive to block `--no-verify` | Not found |
| `UQ-12` | Plane CE: whether webhooks and the API have plan restrictions; parent roll-up. OpenProject: whether workflows are in Community (inferred). Vikunja: whether its MCP server is free | Not verified; matters only for Stack B or a change of board |
| `UQ-13` | Langfuse minimum resources and whether its Claude Agent SDK integration records cost; Phoenix self-host footprint | Not verified; observability is deferred to the OTel path |
| `UQ-14` | Multica and Kandev cost-tracking details; Conductor version and licence | Not verified |

### 8.3 What was not investigated

- **Running any candidate.** No experiment was performed: all evidence is documentation (grade B or C). The pilot of §5 is the first grade A evidence.
- **Hosted CI providers, container orchestration, and secret managers** (Vault, SOPS). Secrets reach sessions only through the sandbox credential settings and the Project Context.
- **Other agent runtimes.** Out of scope by constraint.

### 8.4 Conditions that would change the recommendation

- `UQ-01` answered "the projects stay on GitHub": variant A′.
- `UQ-03` answered favourably: Stack C becomes a candidate.
- The pilot shows that the Gitea board is not good enough for humans: Stack B, or a harness view.
- A board releases free transition rules, parent-column derivation and an approvals inbox in its self-hosted edition: re-run this comparison.

---

## 9. Evidence log

All evidence accessed on 2026-12-03 (`RW-EVD-002`). Type `primary-source` is grade B; `secondary-source` is grade C. The obtaining role is the research session that produced this document. Keys are grouped by family:

| Keys | Family |
|---|---|
| E | Self-hosted boards |
| F | GitHub |
| G | Gitea |
| J | Forgejo |
| L | GitLab |
| N | Linear |
| A | Jira |
| W | Workflow engines and Slack |
| C | Claude Code and observability |
| K | Orchestrators and platforms |

Evidence obtained but not cited by a finding or a section is marked "context".

### 9.1 Self-hosted boards

| ID | Reference | What it supports | Grade |
|---|---|---|---|
| E1 | https://api.github.com/repos/makeplane/plane | Plane AGPL-3.0, last push | B |
| E2 | https://api.github.com/repos/makeplane/plane/releases/latest | Plane v1.5.1, 2026-11-25 | B |
| E3 | https://developers.plane.so/self-hosting/methods/docker-compose | Plane components, RAM, install | B |
| E4 | https://developers.plane.so/self-hosting/editions-and-versions | Community = Free tier, AGPL; Commercial closed | B |
| E5 | https://plane.so/pricing | Plane features per plan | B |
| E6 | https://developers.plane.so/api-reference/introduction | Plane API auth, 60/min, pagination | B |
| E7 | https://developers.plane.so/api-reference/issue/add-issue | Work item fields: parent, state, labels, type | B |
| E8 | https://developers.plane.so/llms.txt | Plane API resource index | B |
| E9 | https://developers.plane.so/dev-tools/intro-webhooks | Plane webhook events, HMAC, previous_attributes | B |
| E10 | https://github.com/makeplane/plane-mcp-server | Plane MCP server, MIT, self-hosted URL | B |
| E11 | https://docs.plane.so/workflows-and-approvals/workflows | Plane workflows Business, approvals Enterprise Grid | B |
| E12 | https://docs.plane.so/automations/custom-automations | Plane automations Business; nothing on parent and child | B |
| E13 | https://plane.so/changelog/release-v4-0-4-workflow-validation-improvements | Plane Commercial v4.0.4 (context) | B |
| E14 | https://api.github.com/repos/taigaio/taiga-back | Taiga MPL-2.0, last push | B |
| E15 | https://raw.githubusercontent.com/taigaio/taiga-back/main/CHANGELOG.md | Taiga 6.10.2, 2026-07-02 | B |
| E16 | https://api.github.com/repos/taigaio/taiga-back/commits?per_page=5 | Taiga recent commits | B |
| E17 | https://github.com/taigaio/taiga-docker | Taiga services, migration | B |
| E18 | https://docs.taiga.io/api.html | Taiga API, auth, attributes, history | B |
| E19 | https://docs.taiga.io/webhooks.html | Taiga webhook events, SHA1, diff | B |
| E20 | https://docs.taiga.io/integrations-slack.html | Taiga Slack setup | B |
| E21 | https://github.com/taigaio/taiga-contrib-slack | Taiga Slack plugin, future notice | B |
| E22 | https://api.github.com/repos/go-vikunja/vikunja | Vikunja AGPL-3.0, last push | B |
| E23 | https://api.github.com/repos/go-vikunja/vikunja/releases/latest | Vikunja v2.8.0, 2026-11-05 | B |
| E24 | https://vikunja.io/docs/full-docker-example/ | Vikunja footprint | B |
| E25 | https://vikunja.io/docs/webhooks/ | Vikunja webhooks, HMAC | B |
| E26 | https://vikunja.io/changelog/vikunja-2.4.0-pro-and-a-new-api/ | Vikunja Pro, v2 API | B |
| E27 | https://vikunja.io/changelog/vikunja-2.7.0-was-released/ | Vikunja built-in MCP | B |
| E28 | https://vikunja.io/changelog | Vikunja cadence; no custom fields | B |
| E29 | https://vikunja.io/features | Vikunja kanban, labels, subtasks | B |
| E30 | https://github.com/kanboard/kanboard | Kanboard MIT, maintenance mode, Docker | B |
| E31 | https://api.github.com/repos/kanboard/kanboard/releases/latest | Kanboard v1.2.58, 2026-11-21 | B |
| E32 | https://docs.kanboard.org/v1/user/automatic_actions/ | Kanboard automatic actions | B |
| E33 | https://docs.kanboard.org/v1/api/ | Kanboard JSON-RPC, auth | B |
| E34 | https://docs.kanboard.org/v1/dev/webhooks | Kanboard 18 events, token, 1 s | B |
| E35 | https://docs.kanboard.org/v1/user/subtasks/ | Kanboard subtask statuses | B |
| E36 | https://github.com/kanboard/plugin-slack | Kanboard Slack plugin | B |
| E37 | https://api.github.com/repos/mattermost-community/focalboard | Focalboard last push | B |
| E38 | https://github.com/mattermost-community/focalboard | Focalboard "not maintained" | B |
| E39 | https://api.github.com/repos/mattermost/mattermost-plugin-boards | Boards plugin activity | B |
| E40 | https://docs.mattermost.com/administration-guide/configure/install-boards.html | Boards maintenance mode | B |
| E41 | https://github.com/plankanban/planka | Planka licences, editions | B |
| E42 | https://api.github.com/repos/plankanban/planka | Planka licence "Other", last push | B |
| E43 | https://api.github.com/repos/plankanban/planka/releases/latest | Planka v2.3.1, 2026-11-05 | B |
| E44 | https://github.com/plankanban/planka/releases/tag/v2.0.0 | Planka custom fields, API keys, webhooks | B |
| E45 | https://raw.githubusercontent.com/plankanban/planka/master/docker-compose.yml | Planka two containers | B |
| E46 | https://hwelch-fle.github.io/plankapy/v2/models/webhook | Planka webhook model (third party) | C |
| E47 | https://api.github.com/repos/opf/openproject | OpenProject GPL-3.0, last push | B |
| E48 | https://api.github.com/repos/opf/openproject/releases/latest | OpenProject v18.0.1, 2026-12-03 | B |
| E49 | https://www.openproject.org/docs/installation-and-operations/installation/docker/ | OpenProject footprint, Postgres 18, migrations | B |
| E50 | https://www.openproject.org/docs/system-admin-guide/integrations/mcp-server/ | OpenProject MCP tools | B |
| E51 | https://www.openproject.org/blog/openproject-17-2-0-released/ | OpenProject MCP is Enterprise Professional+ | B |
| E52 | https://www.openproject.org/docs/system-admin-guide/api-and-webhooks/ | OpenProject webhooks, secret | B |
| E53 | https://www.openproject.org/blog/status-and-workflows/ | OpenProject transitions per role and type | B |
| E54 | https://www.openproject.org/pricing/ | OpenProject Enterprise add-ons | B |
| E55 | https://www.openproject.org/docs/api/endpoints/activities/ | OpenProject journals | B |
| E56 | https://www.openproject.org/docs/api/ | OpenProject APIv3, API key | B |
| E57 | https://github.com/hcengineering/platform | Huly frozen, EPL-2.0 | B |
| E58 | https://api.github.com/repos/hcengineering/platform/commits?per_page=5 | Huly last commits | B |
| E59 | https://github.com/hcengineering/huly-selfhost | Huly footprint | B |
| E60 | https://github.com/hcengineering/huly-examples | Huly API client | B |
| E61 | https://api.github.com/repos/hcengineering/platform/releases/latest | Huly v0.7.426 | B |
| E62 | https://api.github.com/repos/wekan/wekan | WeKan MIT, last push | B |
| E63 | https://api.github.com/repos/wekan/wekan/releases/latest | WeKan v13.40, 2026-12-02 | B |
| E64 | https://github.com/wekan/wekan | WeKan stack, features | B |
| E65 | https://github.com/kanbn/kan | Kan features, MCP | B |
| E66 | https://api.github.com/repos/kanbn/kan | Kan AGPL-3.0, last push | B |

### 9.2 Forges and SaaS

| ID | Reference | What it supports | Grade |
|---|---|---|---|
| F1 | https://docs.github.com/en/issues/tracking-your-work-with-issues/using-issues/adding-sub-issues | GitHub sub-issue limits | B |
| F2 | https://docs.github.com/en/issues/planning-and-tracking-with-projects/automating-your-project/using-the-built-in-automations | GitHub built-in project workflows | B |
| F3 | https://docs.github.com/en/issues/tracking-your-work-with-issues/configuring-issues/managing-issue-types-in-an-organization | GitHub issue types | B |
| F4 | https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/about-rulesets | GitHub ruleset plans, bypass, push rulesets | B |
| F5 | https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-rulesets/available-rules-for-rulesets | GitHub ruleset rules | B |
| F6 | https://docs.github.com/en/get-started/learning-about-github/githubs-plans | GitHub plan features | B |
| F7 | https://docs.github.com/en/code-security/secret-scanning/introduction/about-push-protection | GitHub push protection | B |
| F8 | https://github.com/github/github-mcp-server | GitHub MCP server | B |
| F9 | https://docs.github.com/en/graphql/overview/rate-limits-and-query-limits-for-the-graphql-api | GitHub API limits (context) | B |
| F10 | https://blog.github.com/changelog/2025-10-14-github-enterprise-server-3-18-is-now-generally-available/ | GHES 3.18 sub-issues and types (context) | B |
| F11 | https://docs.github.com/en/webhooks/webhook-events-and-payloads | `sub_issues`; `projects_v2_item` organisation-only | B |
| F12 | https://docs.github.com/en/integrations/how-tos/slack/use-github-in-slack | GitHub Slack app (context) | B |
| F13 | https://docs.github.com/en/issues/planning-and-tracking-with-projects/understanding-fields/about-single-select-fields | Single select up to 50 options | B |
| F14 | https://docs.github.com/en/issues/planning-and-tracking-with-projects/learning-about-projects/about-projects | Project fields and automation | B |
| F15 | https://docs.github.com/en/issues/tracking-your-work-with-issues/learning-about-issues/about-issue-statuses | Issue statuses, preview, fixed set | B |
| F16 | https://docs.github.com/en/enterprise-cloud@latest/issues/planning-and-tracking-with-projects/understanding-fields/about-parent-issue-and-sub-issue-progress-fields | Parent and sub-issue progress fields | B |
| G1 | https://github.com/go-gitea/gitea/releases | Gitea v28.4.0, 2026-11-15 | B |
| G2 | https://blog.gitea.com | Gitea cadence; runner 6.0.0 | B |
| G3 | https://docs.gitea.com/usage/access-control/protected-branches | Gitea branch protection | B |
| G4 | https://docs.gitea.com/usage/issues-prs/labels | Gitea scoped labels | B |
| G5 | https://docs.gitea.com/usage/issues-prs/issue-pull-request-templates | Gitea issue forms (context) | B |
| G6 | https://gitea.com/gitea/gitea-mcp | Gitea MCP server, MIT, v1.13.0 | B |
| G7 | https://docs.gitea.com/usage/webhooks | Gitea webhook events, Slack type, no board event | B |
| G8 | https://github.com/go-gitea/gitea | Gitea MIT, Go | B |
| G9 | https://docs.gitea.com/installation/database-prep | Gitea databases | B |
| G10 | https://man.archlinux.org/man/gt-project-workflow.1.en.txt | Gitea project workflows need Gitea 29 (official `gt` CLI manual) | B |
| G11 | https://raw.githubusercontent.com/go-gitea/gitea/v28.4.0/templates/swagger/v1-swagger.generated.json | Gitea 28.4 API: projects, moves, force-push fields; no workflows | B |
| G12 | https://gitea.com/swagger.v1.json | Gitea 29.0.0+dev API: workflows, dependencies | B |
| J1 | https://codeberg.org/forgejo/forgejo/releases | Forgejo v17.0.2, v15.0.12 | B |
| J2 | https://forgejo.org/docs/latest/admin/release-schedule/ | Forgejo LTS schedule | B |
| J3 | https://forgejo.org/2024-08-gpl/ | Forgejo licence change to GPL | B |
| J4 | https://forgejo.org/2026-10-release-v17-0/ | Forgejo v17 notes (context) | B |
| J5 | https://forgejo.org/docs/latest/user/project/ | Forgejo projects (context) | B |
| J6 | https://forgejo.org/docs/v17.0/user/repository/protection/ | Forgejo protection (context) | B |
| J7 | https://forgejo.org/docs/v17.0/user/labels/ | Forgejo labels (context) | B |
| J8 | https://forgejo.org/docs/v17.0/user/webhooks/ | Forgejo webhooks (context) | B |
| J9 | https://forgejo.org/docs/latest/admin/installation/binary/ | Forgejo footprint (context) | B |
| J10 | https://codeberg.org/swagger.v1.json | Forgejo API: no project endpoints; protection fields | B |
| J11 | https://codeberg.org/dma-dan/forj/issues/7 | No projects API (user report) | C |
| L1 | https://docs.gitlab.com/user/project/labels/ | GitLab scoped labels Premium | B |
| L2 | https://docs.gitlab.com/install/requirements/ | GitLab CPU and RAM | B |
| L3 | https://docs.gitlab.com/user/project/repository/push_rules/ | GitLab push rules Premium | B |
| L4 | https://docs.gitlab.com/user/tasks/ | GitLab tasks | B |
| L5 | https://docs.gitlab.com/user/work_items/status/ | GitLab custom status Premium | B |
| L6 | https://docs.gitlab.com/user/project/issue_board/ | GitLab board tiers (context) | B |
| L7 | https://docs.gitlab.com/user/group/epics/ | GitLab epics Premium | B |
| L8 | https://docs.gitlab.com/update/upgrade_paths/ | GitLab upgrade stops | B |
| L9 | https://docs.gitlab.com/user/project/repository/branches/protected/ | GitLab protected branches (context) | B |
| L10 | https://docs.gitlab.com/user/application_security/secret_detection/secret_push_protection/ | GitLab secret push protection Ultimate | B |
| L11 | https://docs.gitlab.com/user/gitlab_duo/model_context_protocol/mcp_server/ | GitLab MCP server | B |
| L12 | https://docs.gitlab.com/user/project/integrations/gitlab_slack_application/ | GitLab Slack app (context) | B |
| L13 | https://forum.gitlab.com/t/gitlab-19-6-released/136237 | GitLab 19.6 date (search result only) | C |
| N1 | https://linear.app/docs/parent-and-sub-issues | Linear parent auto-close | B |
| N2 | https://linear.app/developers/agents | Linear agent API | B |
| N3 | https://linear.app/pricing | Linear plans | B |
| N4 | https://linear.app/docs/mcp.md | Linear MCP | B |
| N5 | https://linear.app/docs/agents-in-linear.md | Linear agent permissions | B |
| A1 | https://support.atlassian.com/jira-cloud-administration/docs/restrict-workflows-based-on-user-groups/ | Jira transition restriction | B |
| A2 | https://support.atlassian.com/jira-software-cloud/docs/how-is-my-usage-calculated/ | Jira automation allowance (context) | B |
| A3 | https://support.atlassian.com/jira-cloud-administration/docs/explore-jira-cloud-plans/ | Jira plans (context) | B |
| A4 | https://support.atlassian.com/atlassian-rovo-mcp-server/docs/getting-started-with-the-atlassian-remote-mcp-server/ | Jira Rovo MCP (context) | B |
| A5 | https://support.atlassian.com/automation/kb/automation-rule-or-update-the-parent-status-to-done-only-when-all-subtasks/ | Jira parent roll-up by automation | B |

### 9.3 Workflow engines, libraries and Slack

Versions and licences from `https://api.github.com/repos/<repo>/releases/latest` and `/repos/<repo>`.

| ID | Reference | What it supports | Grade |
|---|---|---|---|
| W1 | temporalio/temporal (GitHub API) | Temporal v1.32.2, 2026-11-02, MIT | B |
| W2 | temporalio/cli (GitHub API) | Temporal CLI v1.10.1 (context) | B |
| W3 | temporalio/sdk-go (GitHub API); https://docs.temporal.io/develop/go/message-passing | Go SDK v1.52.0; signals and updates | B |
| W4 | https://docs.temporal.io/self-hosted-guide/deployment | Temporal components, schema and Helm burden | B |
| W5 | https://docs.temporal.io/temporal-service/persistence | Temporal databases (context) | B |
| W6 | https://docs.temporal.io/schedule | Temporal schedules | B |
| W7 | https://docs.temporal.io/cli/server | Dev server not for production (context) | B |
| W8 | https://docs.temporal.io/web-ui | Temporal UI sends signals; no approvals view | B |
| W9 | https://pkg.go.dev/go.temporal.io/sdk/workflow | `AwaitWithTimeout` | B |
| W10 | n8n-io/n8n (GitHub API) | n8n@3.4.3, 2026-12-03 | B |
| W11 | https://raw.githubusercontent.com/n8n-io/n8n/master/LICENSE.md | n8n Sustainable Use terms | B |
| W12 | https://docs.n8n.io/hosting/community-edition-features/ | n8n paid-only features | B |
| W13 | https://docs.n8n.io/hosting/scaling/queue-mode/ | n8n queue mode (context) | B |
| W14 | https://docs.n8n.io/hosting/configuration/supported-databases-settings/ | n8n databases (context) | B |
| W15 | https://docs.n8n.io/integrations/builtin/app-nodes/n8n-nodes-base.slack/approvals | n8n Slack approvals need public HTTPS | B |
| W16 | https://docs.n8n.io/advanced-ai/human-in-the-loop-tools/ | n8n AI tool approvals (context) | B |
| W17 | https://docs.n8n.io/workflows/export-import/ | n8n workflows as JSON | B |
| W18 | https://docs.n8n.io/hosting/ | n8n install options (context) | B |
| W19 | Search summary of community.n8n.io threads | n8n "Limit Wait Time" behaviour (unconfirmed, context) | C |
| W20 | windmill-labs/windmill (GitHub API) | Windmill v1.896.0, 2026-12-02 | B |
| W21 | https://raw.githubusercontent.com/windmill-labs/windmill/main/LICENSE | Windmill AGPL and proprietary CE parts | B |
| W22 | https://www.windmill.dev/docs/flows/flow_approval | Windmill approval steps, timeout, Enterprise limits | B |
| W23 | https://www.windmill.dev/docs/advanced/self_host | Windmill components, upgrades | B |
| W24 | https://www.windmill.dev/pricing | Windmill CE limits | B |
| W25 | https://www.windmill.dev/docs/openflow | Windmill OpenFlow JSON | B |
| W26 | https://www.windmill.dev/docs/core_concepts/scheduling | Windmill cron (context) | B |
| W27 | PrefectHQ/prefect (GitHub API) | Prefect 3.9.6, Apache-2.0 | B |
| W28 | https://docs.prefect.io/v3/advanced/interactive | Prefect pause, suspend, resume form | B |
| W29 | https://docs.prefect.io/v3/advanced/self-hosted | Prefect self-host components (context) | B |
| W30 | kestra-io/kestra (GitHub API) | Kestra v2.1.0, Apache-2.0 | B |
| W31 | https://kestra.io/docs/workflow-components/tasks/flowable-tasks | Kestra Pause task | B |
| W32 | https://kestra.io/docs/installation/docker-compose | Kestra Postgres, single JVM | B |
| W33 | https://kestra.io/docs/oss-vs-paid | Kestra Enterprise-only features; YAML | B |
| W34 | https://kestra.io/docs/workflow-components/triggers/schedule-trigger | Kestra cron with working-day helpers | B |
| W35 | restatedev/restate (GitHub API) | Restate v1.8.1 | B |
| W36 | https://raw.githubusercontent.com/restatedev/restate/main/LICENSE | Restate BSL 1.1 | B |
| W37 | https://docs.restate.dev/develop/go/awakeables | Restate Go awakeables (context) | B |
| W38 | https://docs.restate.dev/server/overview | Restate single binary (context) | B |
| W39 | Search summary of docs.restate.dev cron guide | Restate no native cron | C |
| W40 | hatchet-dev/hatchet (GitHub API) | Hatchet v0.120.24, MIT | B |
| W41 | hatchet-dev/hatchet README | Hatchet SDKs, cron (context) | B |
| W42 | https://docs.hatchet.run/self-hosting | Hatchet Lite, Postgres (context) | B |
| W43 | https://docs.hatchet.run/v1/directed-acyclic-graphs | Hatchet Or(Sleep, UserEvent) (context) | B |
| W44 | https://docs.hatchet.run/v1/durable-event-waits | Hatchet durable waits (context) | B |
| W45 | dbos-inc/dbos-transact-golang and -ts (GitHub API) | DBOS Go v1.10.0, TS v5.7, MIT | B |
| W46 | dbos-inc/dbos-transact-golang README | DBOS `Recv` with timeout, schedules, SQLite or Postgres | B |
| W47 | Search summary of dbos.dev pricing and Conductor licence | DBOS Conductor proprietary | C |
| W48 | inngest/inngest (GitHub API) | Inngest v1.53.0 | B |
| W49 | https://raw.githubusercontent.com/inngest/inngest/main/LICENSE.md | Inngest SSPL with delayed Apache | B |
| W50 | https://www.inngest.com/docs/self-hosting | Inngest single binary (context) | B |
| W51 | https://www.inngest.com/docs/features/inngest-functions/steps-workflows/wait-for-event | Inngest `waitForEvent` timeout (context) | B |
| W52 | triggerdotdev/trigger.dev (GitHub API) | Trigger.dev v4.9.1, Apache-2.0 | B |
| W53 | triggerdotdev/trigger.dev README | Trigger.dev cron, waitpoints (context) | B |
| W54 | https://trigger.dev/docs/wait-for-token | Trigger.dev waitpoint tokens (context) | B |
| W55 | https://trigger.dev/docs/self-hosting/overview | Trigger.dev self-host components and limits | B |
| W56 | qmuntal/stateless (GitHub API) | stateless v1.8.0, BSD-2 | B |
| W57 | qmuntal/stateless README | Guards, external storage | B |
| W58 | looplab/fsm (GitHub API) | looplab/fsm v1.0.4, Apache-2.0 | B |
| W59 | https://pkg.go.dev/github.com/looplab/fsm | looplab/fsm events, callbacks, `SetState` | B |
| W60 | statelyai/xstate (GitHub API) | xstate@5.33.4, MIT | B |
| W61 | https://stately.ai/docs/persistence | XState persisted snapshots | B |
| W62 | https://stately.ai/docs/guards | XState named guards | B |
| W63 | fgmacedo/python-statemachine (GitHub API) | python-statemachine v3.2.2, MIT | B |
| W64 | https://python-statemachine.readthedocs.io/en/latest/ | python-statemachine guards, dict definitions | B |
| W65 | pytransitions/transitions (GitHub API) | transitions 0.9.3, 2025-07-02 | B |
| W66 | https://github.com/pytransitions/transitions | transitions JSON or YAML configs | B |
| W67 | https://docs.slack.dev/apis/events-api/using-socket-mode/ | Slack Socket Mode interactivity without a public URL | B |
| W68 | https://docs.slack.dev/tools/ | Slack Bolt languages | B |
| W69 | https://pkg.go.dev/github.com/slack-go/slack/socketmode | Go Socket Mode interaction handlers; slack-go v0.36.0, BSD-2 | B |
| W70 | slackapi/bolt-js and bolt-python (GitHub API) | Bolt versions | B |
| W71 | Search results: agentgate, premisedata/slack-approval, cased/rails-approvals | No maintained generic approval bot | C |

### 9.4 Claude Code, Agent SDK and observability

| ID | Reference | What it supports | Grade |
|---|---|---|---|
| C1 | https://code.claude.com/docs/en/agent-sdk/overview | SDK terms, API keys for products, branding | B |
| C2 | https://api.github.com/repos/anthropics/claude-agent-sdk-typescript/releases; https://registry.npmjs.org/@anthropic-ai/claude-agent-sdk | TS SDK v0.3.335, 2026-12-03 | B |
| C3 | https://pypi.org/project/claude-agent-sdk/ | Python SDK v0.2.189, 2026-11-25, MIT | B |
| C4 | https://code.claude.com/docs/en/agent-sdk/typescript | Options, agent definitions, result fields, `tool()`, `createSdkMcpServer()` | B |
| C5 | https://code.claude.com/docs/en/agent-sdk/cost-tracking | Cost semantics: estimates, subagents, resume | B |
| C6 | https://code.claude.com/docs/en/agent-sdk/hooks | Hook decisions, `defer`, `onFailure` | B |
| C7 | https://code.claude.com/docs/en/agent-sdk/permissions | Permission evaluation order, `canUseTool` | B |
| C8 | https://code.claude.com/docs/en/agent-sdk/sessions | Resume, fork, storage | B |
| C9 | https://code.claude.com/docs/en/agent-sdk/streaming-vs-single-mode | `interrupt()` | B |
| C10 | https://code.claude.com/docs/en/headless | `-p` flags, JSON cost, `--max-budget-usd`, bare mode, default permission mode since v2.1.302, SIGINT | B |
| C11 | https://code.claude.com/docs/en/hooks | Hook events, exit code 2, `allowManagedHooksOnly` | B |
| C12 | https://code.claude.com/docs/en/permissions | Rule syntax, limits of Bash rules, Read deny, managed settings | B |
| C13 | https://code.claude.com/docs/en/sandboxing | Sandbox mechanics and what it does not cover | B |
| C14 | https://code.claude.com/docs/en/worktrees | `--worktree`, isolation, hooks, clean-up | B |
| C15 | https://code.claude.com/docs/en/devcontainer | Reference container, exfiltration warning (context) | B |
| C16 | https://code.claude.com/docs/en/github-actions | Action triggers, permissions, auth | B |
| C17 | https://api.github.com/repos/anthropics/claude-code-action/releases | Action v1.0.293, MIT (context) | B |
| C18 | https://code.claude.com/docs/en/github-enterprise-server | GHES support (context) | B |
| C19 | https://code.claude.com/docs/en/agent-teams | Agent teams experimental; not in `-p` or SDK | B |
| C20 | https://code.claude.com/docs/en/monitoring-usage | OTel metrics, events, attributes | B |
| C21 | https://code.claude.com/docs/en/agent-sdk/observability | SDK OTel, per-call attributes | B |
| C22 | https://code.claude.com/docs/en/legal-and-compliance | OAuth vs API key terms | B |
| C23 | https://platform.claude.com/docs/en/api/rate-limits | API rate-limit tiers (context) | B |
| C24 | https://langfuse.com/integrations/frameworks/claude-agent-sdk | Langfuse SDK integration (context) | C |
| C25 | https://langfuse.com/self-hosting | Langfuse self-host components | C |
| C26 | https://github.com/langfuse/langfuse (LICENSE and releases) | Langfuse MIT core, v4.92.0 | B |
| C27 | https://langfuse.com/pricing-self-host | Langfuse OSS features | C |
| C28 | https://langfuse.com/docs/evaluation/experiments/datasets | Langfuse datasets and experiments | C |
| C29 | https://github.com/Arize-ai/phoenix (LICENSE and releases) | Phoenix ELv2, v22.1.0 | B |
| C30 | https://www.promptfoo.dev/docs/providers/claude-agent-sdk/ | Promptfoo Agent SDK provider; v0.127.0, MIT | C (provider page) / B (repo) |
| C31 | https://github.com/ryoppippi/ccusage | ccusage reports; v20.1.2, MIT (context) | B |
| C32 | Search results: markwylde/claude-code-gitea-action, Sunwood-ai-labs/claude-code-action-forgejo | Community forks only for Gitea and Forgejo | C |
| C33 | https://api.github.com/repos/anthropics/claude-code/releases | Claude Code CLI v2.1.335, 2026-12-03 | B |
| C34 | https://code.claude.com/docs/llms.txt | Cloud sessions and self-hosted environments exist (index only, context) | C |
| C35 | https://github.com/anthropics/claude-code-action/blob/main/docs/faq.md | No merge or force-push, enforced in the system prompt | B |

### 9.5 Community orchestrators and AI-dev platforms

Stars, licence, last push and latest release from `https://api.github.com/repos/<owner>/<repo>` and `/releases/latest` (K40).

| ID | Reference | What it supports | Grade |
|---|---|---|---|
| K1 | https://github.com/BloopAI/vibe-kanban | Vibe Kanban features; "sunsetting" banner | B |
| K2 | https://vibekanban.com/blog/shutdown | Shutdown 2026-04-10; community maintained | B |
| K3 | https://github.com/smtg-ai/claude-squad | Claude Squad | B |
| K4 | https://github.com/ruvnet/ruflo | Ruflo (formerly claude-flow) | B |
| K5 | https://github.com/automazeio/ccpm | CCPM | B |
| K6 | https://github.com/eyaltoledano/claude-task-master | Task Master; MIT with Commons Clause | B |
| K7 | https://github.com/MrLesk/Backlog.md | Backlog.md | B |
| K8 | https://github.com/stravu/crystal | Crystal is now Nimbalyst | B |
| K9 | https://github.com/nimbalyst/nimbalyst | Nimbalyst | B |
| K10 | https://www.conductor.build/llms-full.txt | Conductor (first 100k characters read) | B |
| K11 | https://github.com/imbue-ai/sculptor | Sculptor | B |
| K12 | https://github.com/kbwo/ccmanager | CCManager | B |
| K13 | https://github.com/OrchestratorInc/agent-orchestrator | Agent Orchestrator | B |
| K14 | https://github.com/yohey-w/multi-agent-shogun | multi-agent-shogun (context) | B |
| K15 | https://github.com/AutoMaker-Org/automaker | Automaker; not maintained | B |
| K16 | https://github.com/AndyMik90/Aperant | Aperant (formerly Auto-Claude); maintenance mode | B |
| K17 | https://github.com/kdlbs/kandev | Kandev features | B |
| K18 | https://raw.githubusercontent.com/kdlbs/kandev/main/apps/backend/internal/office/AGENTS.md | Kandev Office mode structure | B |
| K19 | https://github.com/multica-ai/multica | Multica features | B |
| K20 | https://github.com/multica-ai/multica/blob/main/LICENSE | Multica licence terms | B |
| K21 | https://raw.githubusercontent.com/multica-ai/multica/main/apps/docs/content/docs/compare/worktree-managers.mdx | Multica isolation model | B |
| K22 | https://github.com/cline/kanban | Cline Kanban | B |
| K23 | https://github.com/fynnfluegge/agtx | agtx | B |
| K24 | https://github.com/langwatch/kanban-code | Kanban Code | B |
| K25 | https://github.com/saltbo/agent-kanban | Agent Kanban (context) | B |
| K26 | https://github.com/OpenHands/OpenHands | OpenHands Agent Canvas, sandboxing, MIT | B |
| K27 | https://docs.openhands.dev/openhands/usage/agent-canvas/acp-agents | OpenHands runs Claude Code via ACP | B |
| K30 | https://github.com/SWE-agent/SWE-agent | SWE-agent superseded | B |
| K31 | https://github.com/stitionai/devika | Devika status | B |
| K32 | https://github.com/plandex-ai/plandex | Plandex Cloud wound down | B |
| K33 | https://github.com/sweepai/sweep | Sweep pivot | B |
| K34 | https://docs.github.com/en/copilot/concepts/agents/coding-agent/about-coding-agent | Copilot cloud agent | B |
| K35 | https://blog.github.com/news-insights/company-news/pick-your-agent-use-claude-and-codex-on-agent-hq/ | Claude in Agent HQ | B |
| K36 | https://linear.app/docs/linear-cloud-coding-agent | Linear coding agent runs Claude Code | B |
| K37 | https://jirareleases.atlassian.com/announcements/now-available-claude-agent-for-jira | Claude Agent for Jira | B |
| K38 | https://plane.so/blog/agents-are-now-live-in-plane | Plane Agents (context) | B |
| K40 | https://api.github.com/repos/{owner}/{repo} and /releases/latest | Stars, licence, last push, latest release of every repository above | B |
| K41 | https://github.com/kdlbs/kandev (second read, by the synthesising session) | Kandev AGPL-3.0; YAML workflow export; review gates; Office "experimental… disabled by default in production… not yet a stable production contract"; transition restriction and cost outside Office not stated | B |
