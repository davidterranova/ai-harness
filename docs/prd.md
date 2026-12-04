# AI Harness: Product Requirements

| | |
|---|---|
| **Status** | Draft v3, 2026-12-03: the harness is its own pilot (first feature: M0); deployment through the `local-k3s` GitOps repository; store moved to the cluster's PostgreSQL; Gitea at `git.cbx95.kitesize.fr` (§2, §6, §7, §9) |
| **Owner** | The harness owner: sole user, sole maintainer |
| **Specifications** | [board-core.md](workflows/board-core.md), [feature-workflow.md](workflows/feature-workflow.md), [bug-workflow.md](workflows/bug-workflow.md), [research-workflow.md](workflows/research-workflow.md), [docs/agents/](agents/README.md), all Draft v2 |
| **Decisions** | [feedback-and-suggestions.md](../feedback-and-suggestions.md) (Decision Record); tooling: [existing-solutions.md](tooling/existing-solutions.md) §1 |
| **Purpose of this document** | Turn the specifications into something to build and to track: what the harness is made of, what each part must do, in which order it is built, and how we know it works |

## 0. How to read this document

The specifications say **what the harness must do** (rules, phases, artifacts, agent behaviour). This PRD says **how it is built**: components, the requirements on each component, milestones and success measures. It does not restate a rule: it cites it. A requirement here is `PRD-<AREA>-NN`; the specification IDs it implements are given in its "Implements" column.

Requirement keywords (MUST, SHOULD, MAY) are used in the RFC 2119 sense.

---

## 1. Context

### 1.1 Problem

The owner wants a generic environment in which specialised Claude agents and the owner move work items (features, bugs, research questions) across a kanban board, with the owner deciding at a small set of gates ([brainstorming.md](../brainstorming.md)). Four documents now specify that environment in about 60k words. Nothing runs yet, and the research shows that no existing tool provides the core: a board whose rules are enforced, claims, a typed journal, derived state and a human inbox ([existing-solutions.md](tooling/existing-solutions.md) `FN-01`, `FN-02`, `FN-04`).

### 1.2 Who it is for

One person: the owner, who is at the same time the human owner of every item, the harness maintainer and the only user. Two consequences shape the requirements:

- No multi-user features: no authentication beyond the owner's own accounts, no permissions between humans, no delegation workflow beyond what the specifications already allow (`FW-HUM-007`).
- **Building the harness is itself a goal**: the owner learns by building it. When buying and building cost about the same, build. When building would mean re-implementing a runtime that exists (Claude Code, a forge), buy.

### 1.3 Goals

| ID | Goal | Measured by |
|---|---|---|
| `G1` | Run one real class S feature and one real bug end to end through the harness on one real project, with every gate decided by the owner from Slack | Milestone M5 exit criteria (§7) |
| `G2` | Make the rules that a program can check impossible to break, not just discouraged | Zero agent writes outside the harness write path; zero trunk pushes by agents, verified by the forge audit log (§8) |
| `G3` | Keep the owner's attention for decisions | Human touchpoints and response latency per item (§8) |
| `G4` | Know what each item costs and where it loops | Cost per item and role, rework rounds, stop conditions, recorded from the first item (`BC-VER-003`) |
| `G5` | Stay maintainable by one person | Two binaries and one database to run; upgrade of the forge in under 15 minutes (§6) |

### 1.4 Non-goals for v1

- Several human users, teams or organisations.
- A board UI of our own. The Gitea board is a read-only projection; humans act through Slack and the forge.
- Hosting agents in the cloud, or any agent runtime other than Claude Code.
- A general-purpose workflow product. Custom project workflows (release notes and others) are pipelines in Gitea Actions until the declarative format of `HI-03` proves it needs more (existing-solutions §6.2).
- The full bug expedited path and the research workflow on real items. Both are specified and their workflow files are written in M6, but the pilot runs a feature and a non-expedited bug.

---

## 2. Decisions this PRD rests on

| ID | Decision | Reason | Source |
|---|---|---|---|
| `PRD-D-01` | **Stack A**: Gitea + a harness service we build + headless Claude Code + Slack (Socket Mode) | The core must be built in every stack; Stack A adds the least glue and upkeep | existing-solutions §1, §6.1 |
| `PRD-D-02` | **Gitea is the working forge; each project repository is push-mirrored one way to GitHub** | No paid GitHub features; protections must be enforced by the forge (`HI-02`); one writable copy avoids divergence | existing-solutions `UQ-01` |
| `PRD-D-03` | **The harness service is written in Go** and drives Claude Code as a CLI (`claude -p`, stream-JSON output); hooks are small Go binaries | The owner's language; one language for the service and the hooks; the CLI exposes what the runner needs (agents, settings, budget, cost) | existing-solutions `UQ-06`, `FN-20` |
| `PRD-D-04` | **The store is a database on the cluster's existing PostgreSQL** (`infrastructure/postgresql` in `local-k3s`); Gitea uses the same server with its own database. *Changed in Draft v3: was SQLite* | The server already runs and already has application-consistent dumps to the backup hub. SQLite would be tarred while live by the PVC backup, which is only crash-consistent | `local-k3s` backup design |
| `PRD-D-05` | **The harness MCP server is the only write path for agents** to items, the journal and artifacts | Claims, transitions and section ownership are then enforced by construction, not by prompts (`BC-ENF-001`) | existing-solutions §6.1 |
| `PRD-D-06` | **The board is a projection**: the harness writes Gitea labels, issues and board columns; a reconciler reverts manual edits and records them | Gitea has no sub-issues and no board webhook; the harness store is the source of truth | existing-solutions §5.1 |
| `PRD-D-07` | **Credentials for sessions are configurable**: a subscription login or an API key. The owner confirms in Anthropic's terms which one unattended sessions use before M5 | The terms are not explicit for a personal harness | existing-solutions `UQ-02` |
| `PRD-D-08` | **Workflows are data**: feature, bug and research are three YAML files read by one interpreter | `HI-03`; a custom workflow becomes a new file | `HI-03` |
| `PRD-D-09` | **Human minutes** are approximated by response latency plus a one-click size estimate (`<2 min`, `2–10 min`, `>10 min`) attached to each Slack response | Actual minutes are not measurable | existing-solutions `UQ-07` |
| `PRD-D-10` | **Secret scanning** runs twice: a required CI check on every push (candidate: gitleaks, to be confirmed in M1) and a PreToolUse hook in sessions that blocks commits containing a detected secret | `BC-INB-005`, `HI-02`; the forge-side scanner was not assessed | existing-solutions `UQ-10` |
| `PRD-D-11` | **The implementation lives in this repository**, next to the specifications, as a Go module | Specification changes and code changes are reviewed together; role cards are generated from files in the same tree (`HI-01`) | §5 |
| `PRD-D-12` | **The milestones of §7 are the features of the pilot**, run through the feature workflow in order, starting with `M0`. Until the harness can run them, they are run by hand, and each built part takes over its share as it lands (**progressive automation**, §7.3). From `M4`, the board tracks them | Every milestone is then both a deliverable and a test of the workflow; there is always real work to run through it | owner, 2026-12-03 |
| `PRD-D-13` | **The harness runs in a dedicated namespace (`ai-harness`) of the existing k3s cluster, deployed through the `local-k3s` GitOps repository** (Flux): manifests under `apps/ai-harness/` following its conventions (HelmRelease or Kustomize, SOPS-encrypted secrets, Traefik IngressRoute with TLS, stateful workloads pinned to `thinkcentre`). This repository builds the images; `local-k3s` references them by tag. Each agent session is a Kubernetes Job (one pod per claim) | Always on; one place to back up; same operations as every other app of the cluster. A deployment is a pull request on `local-k3s`, merged by the owner, which also makes deployment a human step (`PRD-D-15` c) | owner, 2026-12-03 |
| `PRD-D-14` | **The pilot project is the harness itself** (this repository), and its first feature is `M0`. *Owner decision, 2026-12-03; it replaces the Draft v2 recommendation of a separate pilot project.* The risks of self-reference are accepted and mitigated by `PRD-D-15` from `M1` on, by progressive automation (§7.3), and by classifying every stop and rework by cause so that harness defects are not counted as item difficulty (`PRD-STO-05`) | Real work is always available, the owner knows the domain, and building the harness with the harness is the learning goal. Self-reference risks: agents editing the rules they run under, a harness defect blocking its own fix, mixed measures (§9) | owner, 2026-12-03 |
| `PRD-D-15` | **Safeguards while the harness manages itself, in force from `M1`:** (a) the running harness is a released tag, never the revision being changed; (b) `workflows/`, `docs/agents/`, `docs/workflows/`, `cards/`, `cmd/hooks/` and `deploy/` are Gitea protected file patterns: agents propose changes, only the owner merges them; (c) deploying a new harness version is a human step, never triggered by an agent or by a merge; (d) break-glass: the owner can always change the harness repository directly, outside the harness | Keeps "agents never edit their own rules" true by permission (`HI-02`), and keeps a way out when the harness is broken | `BC-LRN-004`, `BC-ENF-001` |

---

## 3. Architecture

### 3.1 Overview

```mermaid
flowchart LR
    O["Owner"]

    subgraph HOST["k3s namespace ai-harness"]
        direction TB
        subgraph SVC["Harness service (Go, one binary)"]
            direction TB
            WF["Workflow interpreter<br/>(YAML + state machine)"]
            ST["Store<br/>items · journal · artifacts · metrics<br/>(PostgreSQL, shared)"]
            MCP["Harness MCP server<br/>(only agent write path)"]
            SCH["Scheduler<br/>ordering · routing · pre-emption · periodic jobs"]
            RUN["Session runner<br/>one Job per claim · claude -p"]
            PRJ["Projection + reconciler"]
            INB["Inbox<br/>Requests · reminders · digest"]
            CRD["Role card generator"]
        end
        CC["Session pods (one Job per claim)<br/>Claude Code · managed settings · hooks"]
        GT["Gitea<br/>repos · protection · board · Actions"]
    end

    SL["Slack<br/>(Socket Mode)"]
    GH["GitHub<br/>(read-only mirror)"]

    RUN -- "starts, with role card,<br/>settings, budget" --> CC
    CC -- "claim, journal, artifacts,<br/>Questions, Requests" --> MCP
    CC -- "push to change<br/>and scratch lines" --> GT
    MCP --> WF --> ST
    SCH --> RUN
    PRJ -- "labels, issues, columns" --> GT
    INB <--> SL
    SL <--> O
    O -- "trunk merge (D-TRUNK)<br/>or approval for the harness" --> GT
    GT -- "push mirror" --> GH
    CRD -- "cards from specs<br/>and workflow files" --> RUN
```

### 3.2 Components

| Component | Responsibility | Bought or built |
|---|---|---|
| **Gitea** | Repositories, branch protection (trunk and integration lines), bot accounts per role, required checks, Actions runner, board for display, push mirror to GitHub | Bought (configured) |
| **Workflow interpreter** | Loads and validates the three workflow files; holds the state machine of each item and increment; accepts or rejects every transition; evaluates gates and class rules | Built |
| **Store** | `ART-ITEM`, `ART-JOURNAL` (five entry types), versioned artifacts with section ownership, metrics tables | Built |
| **Harness MCP server** | The tools agents call: read item state, claim, release, append journal entries, write an artifact section, raise a Question or a Request, report attempts and stops | Built |
| **Scheduler** | Orders waiting work (`BC-SCH-001`), routes Questions (`BC-SCH-002`), signals pre-emption (`BC-SCH-003`), runs periodic jobs | Built |
| **Session runner** | Starts one Kubernetes Job per claim: a session pod that clones the project, checks out the claimed line, runs `claude -p` with the role card, managed settings and budget; captures the stream-JSON result and cost; deletes the Job | Built |
| **Claude Code** | The agent runtime: tools, subagents, hooks, sandbox, managed settings, cost reporting | Bought (configured) |
| **Hooks** | PreToolUse and other hook binaries: deny trunk pushes and force-pushes, block secrets, defer tool use when a claim is pre-empted | Built (small) |
| **Projection and reconciler** | Writes derived labels, issues and columns to Gitea; reverts manual changes and records them as journal entries | Built |
| **Inbox** | Turns Requests and human-addressed Questions into Slack messages, sorted and batched; records responses verbatim; reminders, `stale`, digest, immediate alerts | Built (Slack is bought) |
| **Role card generator** | Builds one card per role and phase from the specifications and workflow files, every cited ID replaced by its text | Built |
| **Setup command** | Installs the harness on a project: Gitea repository and protections, mirror, bot accounts, Project Context questions, parameters | Built |

---

## 4. Functional requirements

Each requirement cites what it implements. "Spec" IDs are in the specifications; `HI-*` are in the decision register.

### 4.1 Workflow interpreter (`WF`)

| ID | Requirement | Implements |
|---|---|---|
| `PRD-WF-01` | A workflow file declares, in YAML: columns, sub-phases with their accountable role, artifacts per phase with section owners, gates and decision points, allowed transitions including every backward transition (`LB-*`) and abandonment, labels with their derivation rule, class rules (XS, S, M, L), and the extension hooks it exposes | `HI-03`, `BC-TYP-003` |
| `PRD-WF-02` | The interpreter MUST validate a workflow file before loading it: every transition targets a declared phase, every phase has exactly one accountable role per period, every gate names its requester and outcomes, no list removes a board-core entry | `FW-GEN-012`, `BC-TYP-003` |
| `PRD-WF-03` | The interpreter MUST reject any transition the loaded workflow does not allow, and any forward transition whose exit criteria are not recorded as met in the exit Handoff | `FW-GEN-001`, `FW-GEN-002` |
| `PRD-WF-04` | A gate transition MUST happen only on a recorded human response to a Request; the interpreter never resolves a gate by timeout | `FW-HUM-002`, `FW-HUM-005` |
| `PRD-WF-05` | The interpreter derives the item's column from its increments between `G-PLAN` and the exit of acceptance | `FW-GEN-005` |
| `PRD-WF-06` | The interpreter applies the class rules: XS path (`G-PLAN` merged into `G-RELEASE`), single-author mode for XS and S, plan review for L, security scrutiny independent of class | `FW-CPX-001`, `FW-CPX-009`–`011`, `HI-04` |
| `PRD-WF-07` | Feature, bug and research are three workflow files in the repository (`workflows/feature.yaml`, `bug.yaml`, `research.yaml`) | `HI-03` |

### 4.2 Store (`STO`)

| ID | Requirement | Implements |
|---|---|---|
| `PRD-STO-01` | The store holds `ART-ITEM` with every field of board-core §3.2, including `type` (immutable), `harness version` and the optional per-item response window | `BC-TYP-001`, `BC-VER-001`, `BC-INB-003` |
| `PRD-STO-02` | The journal is append-only and typed: Question, Decision, Handoff, Request, Lesson. The only updates allowed are the status and answer fields of a Question or Request; the store MUST refuse any other update or deletion | board-core §3.3, `BC-LRN-002` |
| `PRD-STO-03` | Every artifact version is kept and retrievable; each artifact section records its owner, and a write by any other role is refused | `FW-ART-001`–`006`, `FW-ART-004` |
| `PRD-STO-04` | Artifacts are Markdown documents with named sections, stored by the harness (database rows or files under a harness data directory, decided in M2). Large raw experiment results are stored as attachments of the artifact | `RW-EVD-007`, existing-solutions `UQ-09` |
| `PRD-STO-05` | Metrics tables record, per session: role, phase, item, class, model tier, cost, duration, outcome (exit, interruption, stop condition with its reason), and rework round. Every stop and every rework round also carries a **cause**: `item` (the work itself), `harness` (a defect of the harness or its rules) or `environment` (cluster, network, tool) | `BC-VER-003`, `PRD-D-14` |
| `PRD-STO-06` | Until the store exists (`M2`), the artifacts and journal of pilot items live as Markdown files under `items/<item-id>/` in this repository, one file per artifact and one append-only `journal.md`; `M2` imports them into the store | `PRD-D-12`, §7.3 |

### 4.3 Harness MCP server (`MCP`)

| ID | Requirement | Implements |
|---|---|---|
| `PRD-MCP-01` | The MCP server is the only way an agent changes harness state. Agent sessions have no write access to the database or the harness data directory | `PRD-D-05`, `BC-ENF-003` |
| `PRD-MCP-02` | `claim` succeeds only when no claim exists on that sub-phase or increment and the caller's role is the one the workflow assigns; `release` requires a Handoff | `FW-RES-002`, `FW-RES-007` |
| `PRD-MCP-03` | `write_section` succeeds only for the section owner of the item type, and only on a non-baselined section or through a recorded amendment | `FW-ART-004`, `FW-ART-005`, `FW-GEN-007` |
| `PRD-MCP-04` | `ask` (Question) and `request` (Request) validate completeness before accepting the entry: a Question has options, a recommendation and a blocking flag; a Request has every field of `FW-HUM-003` | `FW-QST-002`, `FW-HUM-003` |
| `PRD-MCP-05` | `transition` is a request to the interpreter; the MCP server never moves an item itself | `PRD-WF-03` |
| `PRD-MCP-06` | `report_attempt` and `report_stop` record attempts and stop conditions; reaching `P-ATTEMPT-LIMIT` or `P-COST-CEILING` makes the server answer every further write with "stop and write your Handoff" | `BC-GEN-002`, `AG-COMMON-501`, `AG-COMMON-512` |
| `PRD-MCP-08` | Each session gets its own MCP token, bound to its role, instance and claim, and valid only while the claim lasts. Every tool call is checked against that identity, so a session cannot act as another role or on another claim | `FW-GEN-008`, `BC-ENF-003` |
| `PRD-MCP-07` | Read tools return the four sources an instance needs to resume (`FW-RES-005`): the item record, the latest Handoff and open Questions, artifacts at their indexed versions, and the Project Context location | `FW-RES-005` |

### 4.4 Session runner and isolation (`RUN`)

| ID | Requirement | Implements |
|---|---|---|
| `PRD-RUN-01` | Every claim runs in its own session pod with a fresh clone of the project, on the change line or scratch line the claim names; nothing is shared between session pods except Gitea and the harness MCP server | `FW-RES-004`, `BC-GEN-001` |
| `PRD-RUN-02` | The runner starts `claude -p` with: the generated role card for the role and phase, the model and effort from the tier table and the class column, the managed settings, the harness MCP server, and a budget (`--max-budget-usd`) derived from `P-COST-CEILING` | `AG-COMMON-801`–`806`, `HI-01` |
| `PRD-RUN-03` | The runner captures the stream-JSON result: cost, turns, outcome. It records them in the metrics tables and checks that the session ended with a Handoff; a session that ended without one is recorded as a defect and the claim is released by the harness with a Decision | `FW-RES-007`, `BC-VER-003` |
| `PRD-RUN-04` | Each role pushes to Gitea with its own bot account, which branch protection denies on the trunk, on integration lines (except through the integration step) and for force-push | `BC-ENF-003`, `AG-COMMON-405`–`408` |
| `PRD-RUN-05` | Managed settings deny editing hooks and settings, disable bypass mode, and enable the sandbox with no read access to secret paths | `BC-ENF-003`, existing-solutions §5.1 |
| `PRD-RUN-06` | Single-author mode: for XS and S items the runner MAY give one session every authoring sub-phase; reviews always run in sessions started for a different instance | `FW-CPX-009`, `FW-GEN-008`, `AG-COMMON-007` |
| `PRD-RUN-07` | Session Jobs, temporary branches and session data are removed when the claim ends, except scratch lines, which are kept until the item is in Done | `FW-REL`, clean-up checklist |
| `PRD-RUN-08` | The session image pins the Claude Code version and holds the project's toolchain; the Project Context names the image per project. The runner calls the CLI behind one interface, so a CLI change touches one package | §9 |

### 4.5 Enforcement hooks (`HK`)

| ID | Requirement | Implements |
|---|---|---|
| `PRD-HK-01` | A PreToolUse hook denies `git push` to the trunk, `--force` and `--no-verify`, and any command that disables hooks or checks | `AG-COMMON-405`–`408` |
| `PRD-HK-02` | A PreToolUse hook blocks a commit whose diff contains a detected secret; the session stops and the inbox raises the immediate alert, without the secret's value | `BC-INB-005`, `PRD-D-10` |
| `PRD-HK-03` | When the scheduler flags a claim as pre-empted, a PreToolUse hook answers the next tool call with "commit, write your Handoff of reason `interruption`, release the claim" | `BC-SCH-003`, `AG-COMMON-511` |
| `PRD-HK-04` | Hook binaries are installed by the setup command and covered by managed settings, so a session cannot change them | `BC-ENF-003` |

### 4.6 Scheduler and periodic jobs (`SCH`)

| ID | Requirement | Implements |
|---|---|---|
| `PRD-SCH-01` | The scheduler orders every waiting claim across item types: `expedited` first, then priority, then age; no reserved share | `BC-SCH-001` |
| `PRD-SCH-02` | Each Question is routed to exactly one instance of the addressed role; open Questions addressed to a role are served before new work for that role | `BC-SCH-002`, `FW-QST-006` |
| `PRD-SCH-03` | The scheduler limits concurrent sessions by a configurable maximum (default 1 until the pilot is done, then 2), so cost and the owner's review load stay bounded | `G3`, `G4` |
| `PRD-SCH-05` | A daily spend cap: when the day's recorded cost reaches it, the scheduler starts no new session, lets running ones finish at their budget, and alerts the owner. The owner can also pause all scheduling with one command (kill switch) | `G4`, §9 |
| `PRD-SCH-04` | Periodic jobs, idempotent and restart-safe: reminders and `stale` per response window and working-day calendar; the daily digest; observation windows of fixed bugs; the lessons retro; the reconciler | `FW-HUM-005`, `BC-INB-001`, `BW-VER-006`, `BC-LRN-003` |

### 4.7 Board projection (`BRD`)

| ID | Requirement | Implements |
|---|---|---|
| `PRD-BRD-01` | Each item is a Gitea issue on the project board; its column, its labels (derived) and a `type/*` scoped label are written by the harness only | `BC-ENF-002`, `BC-TYP-001` |
| `PRD-BRD-02` | Each increment is a linked issue or the pull request of its change line, with its own status label | `FW-GEN-005` |
| `PRD-BRD-03` | Journal entries are mirrored as issue comments for reading; the harness store stays the source of truth | `PRD-D-06` |
| `PRD-BRD-04` | The reconciler compares the board with the store at least every 5 minutes; it reverts any manual change and records it in the journal with what was reverted | `PRD-D-06` |

### 4.8 Human inbox (`INB`)

| ID | Requirement | Implements |
|---|---|---|
| `PRD-INB-01` | Every open Request and every Question addressed to the owner appears in one Slack channel, ordered as `BC-INB-001` requires, with the decision options as buttons and a link to the full Request | `BC-INB-001`, `FW-HUM-003` |
| `PRD-INB-02` | A response is recorded verbatim in the journal with the time it was received and the size estimate of `PRD-D-09`; a `request-changes` response opens a thread that asks for a comment per artifact and section | `FW-RES-008`, `FW-HUM-004` |
| `PRD-INB-03` | `D-TRUNK` and `D-CLEANUP` are folded into the `G-RELEASE` message when `BC-INB-002` allows | `BC-INB-002` |
| `PRD-INB-04` | An exposed secret is posted at once as a direct message, outside the queue | `BC-INB-005` |
| `PRD-INB-05` | A daily digest lists what is waiting, what each item is blocked on, what finished, and the day's cost | `BC-INB-001` |
| `PRD-INB-06` | The owner can also act from a terminal: a `harness` CLI lists the inbox and records responses, for when Slack is unavailable | `G5` |

### 4.9 Role cards (`CRD`)

| ID | Requirement | Implements |
|---|---|---|
| `PRD-CRD-01` | The generator produces one card per role and phase: entry criteria, steps, exit checklist, stop conditions, the rules of the role, with every cited specification ID replaced by its text | `HI-01`, agents README §5 |
| `PRD-CRD-02` | Cards are regenerated in CI on every change of a specification or workflow file, and a card is never edited by hand; CI fails when a cited ID does not resolve | `HI-01` |
| `PRD-CRD-03` | The card writes the model alias from the tier table into the Claude Code agent definition it produces | `AGQ-03`, agents README §4 |
| `PRD-CRD-04` | Each card records the harness version it was generated from | `BC-VER-001` |

### 4.10 Learning loop and evaluation (`LRN`)

| ID | Requirement | Implements |
|---|---|---|
| `PRD-LRN-01` | Lessons are journal entries; the retro job groups them by pattern weekly and, for a pattern seen on two items, opens a pull request on this repository (agent definitions) or on the project repository (project rules) | `BC-LRN-002`, `BC-LRN-003`, `HI-08` |
| `PRD-LRN-02` | A rule-change pull request cannot be merged without the replay result of the evaluation set attached; the owner approves it | `BC-LRN-004`, `BC-VER-004`, `HI-07` |
| `PRD-LRN-03` | The evaluation set starts with the two items of `M0`, `FT-001` and `BG-001` (as reference items with their recorded outcomes), then receives the two pilot items of `M5`, and grows by one item per type and class as they are completed | `HI-07`, `HI-11` |
| `PRD-LRN-04` | Each release of the harness is a git tag; an item in flight moves to a new version only at a gate, and the gate message states the change | `BC-VER-001`, `BC-VER-002`, `HI-06` |

### 4.11 Setup (`SET`)

| ID | Requirement | Implements |
|---|---|---|
| `PRD-SET-01` | `harness setup <project>` migrates the project repository from GitHub into Gitea (when it is there), configures the one-way push mirror back to GitHub, the branch protections, the bot accounts and the required checks | `PRD-D-02`, `BC-ENF-003` |
| `PRD-SET-02` | It asks the Project Context questions of `BC-LRN-005` and writes the answers to the project repository, where the owner reviews them as a pull request | `BC-LRN-001`, `BC-LRN-005` |
| `PRD-SET-03` | It is re-runnable: a second run reports differences and changes nothing without confirmation | `G5` |

---

## 5. Repository layout

The Go module lives in this repository (`PRD-D-11`). The layout follows the owner's repository-pattern rule for Go.

```text
.
├── docs/                    specifications, PRD, research (unchanged)
├── workflows/               feature.yaml, bug.yaml, research.yaml   (PRD-WF-07)
├── cmd/
│   ├── harness/             the service and the CLI (setup, inbox, cards)
│   └── hooks/               PreToolUse hook binaries
├── internal/
│   ├── workflow/            interpreter and validator
│   ├── store/               repositories over PostgreSQL
│   ├── mcp/                 harness MCP server
│   ├── scheduler/           ordering, routing, periodic jobs
│   ├── runner/              worktrees and claude -p sessions
│   ├── projection/          Gitea projection and reconciler
│   ├── inbox/               Slack and CLI inbox
│   └── cards/               role card generator
├── cards/                   generated role cards (CI output, never edited)
├── deploy/                  Gitea and Claude Code configuration (cluster manifests live in local-k3s, PRD-NF-09)
└── items/                   pilot items as Markdown until the store exists (PRD-STO-06)
```

---

## 6. Non-functional requirements

| ID | Requirement |
|---|---|
| `PRD-NF-01` | **Footprint.** The `ai-harness` namespace runs three Deployments (Gitea, the harness service, the Actions runner), each a single replica, plus short-lived session Jobs. Databases are on the shared PostgreSQL; no queue, object store or JVM of our own |
| `PRD-NF-02` | **Restart safety.** Every state change is a database transaction; periodic jobs are idempotent; a restart mid-session loses at most the running session, whose claim the harness releases with a Decision |
| `PRD-NF-03` | **Backups.** The cluster's backup system covers the harness: the harness and Gitea databases through the existing PostgreSQL dumps; the Gitea repository volume by adding it to the allowlist of the `pvc-tar` job in `local-k3s` (a new volume is **not** backed up until it is listed); both reach the MinIO hub and its cold mirrors. The GitHub mirror is a second copy of the repositories. A restore of the harness database and of one repository is tested in `M4` |
| `PRD-NF-04` | **Security.** Secrets never reach a session in clear: bot tokens are injected by the runner, the sandbox denies reading secret paths, and the secret checks of `PRD-D-10` run on every push |
| `PRD-NF-05` | **Upgrades.** Upgrading Gitea, Claude Code or the harness is one documented procedure each, under 15 minutes; the Claude Code version used by sessions is pinned and upgraded deliberately |
| `PRD-NF-06` | **Testability.** The interpreter, store and MCP tools have unit tests; the runner has an integration test with a stub `claude` binary; each workflow file has a test that walks every transition |
| `PRD-NF-08` | **Namespace isolation.** Session pods: no service-account token mounted, non-root, read-only root filesystem except the workspace, CPU and memory limits, and a NetworkPolicy whose egress allows only Gitea, the harness MCP server, the Anthropic API and the package registries the Project Context lists. The harness service has a Role limited to creating and deleting Jobs in its namespace. The Actions runner runs rootless if possible; if it needs a privileged Docker-in-Docker sidecar, it gets its own node selector and no access to the harness secrets |
| `PRD-NF-09` | **Deployment.** The namespace is declared in `local-k3s` under `apps/ai-harness/` and reconciled by Flux; this repository's `deploy/` holds only the Gitea and Claude Code configuration that is not a cluster manifest. Deploying a new harness version is a pull request on `local-k3s` merged by the owner (`PRD-D-15`) |
| `PRD-NF-10` | **Gitea exposure.** Gitea is served at `https://git.cbx95.kitesize.fr` through Traefik with TLS and the cluster's CrowdSec protection, like the other apps. Because the domain is reachable from the internet: registration disabled, sign-in required to view anything, two-factor authentication on the owner account, SSH not exposed (HTTPS only), bot tokens limited to the scopes their role needs. Session pods and the harness reach Gitea through its in-cluster service, never the public address |
| `PRD-NF-11` | **Node architecture.** The cluster mixes `thinkcentre` (amd64) and Raspberry Pi nodes (arm64). Stateful workloads are pinned to `thinkcentre`; the session image is built for amd64 and arm64, or session Jobs are pinned to amd64 nodes until it is |
| `PRD-NF-07` | **Cost visibility.** The cost of every session is recorded before its result is used; the digest shows daily and per-item cost |

---

## 7. Milestones

### 7.1 Plan

Estimates are working days for one person, from existing-solutions §5.1 plus the migration and paper prototype. They are `low` confidence; M5 replaces them with measurements.

| ID | Milestone | Scope | Exit criteria | Estimate |
|---|---|---|---|---|
| `M0` | **Paper prototype** (`HI-11`), and the **first feature of the pilot** | `M0` is itself the feature item `FT-001`: its brief is "validate Draft v2 on real work", and it runs through the feature workflow by hand, the owner playing the harness and launching each agent session with the current role files, artifacts under `items/FT-001/`. The first real defect found along the way becomes the bug item `BG-001`, also run by hand | Both items reach Done with every gate recorded in their journals; every friction point recorded; a Draft v3 change log for the specifications; both items kept as the first reference items | 2–3 |
| `M1` | **Forge and runtime foundations** | `ai-harness` namespace in `local-k3s` with NetworkPolicies; Gitea at `git.cbx95.kitesize.fr` (`PRD-NF-10`) on the shared PostgreSQL, and the Actions runner; the Gitea volume added to the `pvc-tar` allowlist; this repository migrated into Gitea with the push mirror to GitHub, and the protected paths of `PRD-D-15`; protections, bot accounts, required checks (including the secret scanner); the session image with pinned Claude Code, managed settings and sandbox; hook binaries `PRD-HK-01`, `PRD-HK-02` | A session pod started by hand cannot push to the trunk, force-push, commit a test secret, or reach a host outside its egress list; the mirror updates GitHub within one minute | 4 |
| `M2` | **Core: workflow, store, MCP** | YAML format and validator; `feature.yaml`, **XS path first, then the full feature workflow**; interpreter; store with journal and artifacts; MCP tools `PRD-MCP-01`–`08` | The feature workflow test walks every transition; an agent session driven by hand claims, writes a section, raises a Question and exits with a Handoff only through MCP | 12 |
| `M3` | **Runner and role cards** | Session Jobs, `claude -p` sessions, cost capture, budget, daily spend cap and kill switch; card generator from the current specifications; single-author mode. **Credentials decided (`PRD-Q-01`) before the first unattended session** | The harness runs a class XS item from Input to Ready for Release without manual session launches | 6 |
| `M4` | **Inbox, scheduler, projection** | Slack inbox and CLI; reminders, `stale`, digest; scheduler ordering and routing; Gitea projection and reconciler; backups | Every gate of the XS item is answered from Slack; a manual board edit is reverted and recorded; a restore from backup works. From here, the remaining milestones are tracked as items on the harness's own board (`PRD-D-12`) | 6 |
| `M5` | **Pilot** | `bug.yaml`; one class S feature and one bug of this project (taken from the board) run end to end with no manual session launch | `G1` met; the success measures of §8 recorded, with stops and rework classified by cause; the two items added to the evaluation set | 3–5 |
| `M6` | **Learning loop and completeness** | Retro job and rule-change PRs with replay; `research.yaml`; expedited path; observation windows; pre-emption hook `PRD-HK-03`; setup command `PRD-SET-01`–`03`, used to set up a second project | A lesson seen twice produces a rule-change PR with a replay result; a research item runs to `G-OUTCOME`; a second project is set up with one command | 8–10 |

Total to the pilot (M0–M5): about 33 to 36 days; to M6: about 41 to 46 days.

**Checkpoint rule.** At the end of each milestone, compare actual and estimated days. Above 1.5 times the estimate, stop and re-plan the remaining milestones (cut scope, or change approach) before starting the next one, and record the decision in §7.2.

### 7.2 Progress

Until M4 is done, progress is tracked in this table, updated in the same pull request as the work, and each milestone's item record is under `items/`. From M4 on, the board tracks them and this table points to it.

| Milestone | Status | Started | Done | Notes |
|---|---|---|---|---|
| `M0` Paper prototype (`FT-001`) | not started | | | First feature of the pilot |
| `M1` Forge and runtime foundations | not started | | | |
| `M2` Core: workflow, store, MCP | not started | | | |
| `M3` Runner and role cards | not started | | | |
| `M4` Inbox, scheduler, projection | not started | | | |
| `M5` Pilot | not started | | | |
| `M6` Learning loop and completeness | not started | | | |

`M0` and `M1` can run in parallel: the paper prototype needs no infrastructure.

### 7.3 Progressive automation

Because the harness is its own pilot (`PRD-D-14`), each milestone is a feature item run through the workflow, and each built part replaces a manual step as soon as it works:

| Step of running an item | `M0` | after `M1` | after `M2` | after `M3` | after `M4` |
|---|---|---|---|---|---|
| Item record, journal, artifacts | Markdown under `items/` | same | harness store (imported) | same | same |
| Transitions and gates checked | by the owner | by the owner | interpreter | interpreter | interpreter |
| Agent sessions launched | by the owner | by the owner, in session pods | by the owner, writing through MCP | session runner | session runner |
| Trunk and branch protection | convention | forge | forge | forge | forge |
| Requests and answers | in the journal file | same | MCP Requests | same | Slack inbox |
| Board | none | Gitea, by hand | same | same | projection |

The rule of `PRD-D-15` (a) applies from `M3`: the harness that runs an item is a released tag, never the revision the item is changing.

---

## 8. Success measures

Recorded for the two pilot items in M5, then for every item (`BC-VER-003`). The targets are first guesses, to be replaced by the observed values after 20 items (`AGQ-08`).

| Measure | Target for the pilot | Why |
|---|---|---|
| Items that reach Done with every gate recorded in the journal | 2 of 2 | `G1` |
| Agent writes to harness state outside the MCP server | 0 | `G2`, `PRD-MCP-01` |
| Agent pushes accepted on the trunk, force-pushes accepted | 0 (forge audit log) | `G2` |
| Human touchpoints per class S feature | 3 (`G-INTAKE`, `G-PLAN`, `G-RELEASE` with `D-TRUNK` and `D-CLEANUP` folded) | `G3`, `HI-05` |
| Human touchpoints per class S bug | 2 (`G-INTAKE`, `G-RELEASE`) | `G3`, `BW-CPX-006` |
| Median response latency of the owner to a gate | Recorded, no target | `G3`, `PRD-D-09` |
| Sessions that end without a Handoff | 0 | `FW-RES-002` |
| Rework rounds per increment | Recorded, no target | `G4` |
| Cost per item, per role | Recorded; sets `P-COST-CEILING` after 5 items per class | `G4`, `AGQ-03` |
| Time to upgrade Gitea and Claude Code | Under 15 minutes each | `G5` |

---

## 9. Risks and measures

Each measure names where it is applied. "Detect" says how we would notice the risk happening.

| Risk | Effect | Measures | Detect |
|---|---|---|---|
| **The specifications are wrong** in ways only real items reveal | Code built on wrong rules | Paper prototype first (`M0`); rules live in workflow files, not code (`PRD-D-08`), so a change is a file edit; `M2` builds the XS path before the full workflow | Draft v3 change log after `M0`; rework rounds in `M5` |
| **Scope grows faster than one person can build and maintain** | The learning project becomes a burden and stalls | Thin end-to-end slice first (XS path in `M2`, run end to end in `M3`); non-goals of §1.4; checkpoint rule of §7.1; every component tested (`PRD-NF-06`) | Actual versus estimated days per milestone (§7.2) |
| **Claude Code CLI changes** (flags, hook semantics, output format) | Sessions or hooks break after an upgrade | Version pinned in the session image (`PRD-RUN-08`); CLI behind one runner interface; contract tests with a stub CLI plus a smoke test with the real one before every upgrade (`PRD-NF-05`) | Smoke test fails on the candidate version |
| **Unattended sessions on a subscription login are not allowed** (`PRD-D-07`) | Cost per item rises to API pricing, or sessions are cut off | Decide before the first unattended session (`M3`), not at the pilot; credentials configurable; if in doubt, an API key with a spend limit set in the Anthropic Console | `PRD-Q-01` answered before `M3` |
| **Cost runaway** (a looping agent, too many sessions) | Unexpected spend | Budget per session (`PRD-RUN-02`); attempt limit and cost ceiling answered by the MCP server (`PRD-MCP-06`); one concurrent session until the pilot (`PRD-SCH-03`); daily spend cap and kill switch (`PRD-SCH-05`); cost in the daily digest | Digest; spend-cap alert |
| **An agent acts beyond its role**: pushes to the trunk, rewrites history, edits another role's artifact, impersonates another role | Broken trunk or corrupted records | Forge protections with one bot account per role (`PRD-RUN-04`); hooks (`PRD-HK-01`); MCP as the only write path with a token per session bound to role and claim (`PRD-MCP-01`, `PRD-MCP-08`); store refuses updates to the journal (`PRD-STO-02`) | Forge audit log; refused MCP calls recorded in metrics |
| **A session escapes its sandbox** or follows instructions found in content it reads (prompt injection from issues, web pages, dependencies) | Access to other systems in the cluster or exfiltration | Namespace isolation and egress NetworkPolicy, no service-account token, non-root (`PRD-NF-08`); no secret in the session environment except its own scoped bot token and MCP token; agents never follow instructions found in content (agents README) | NetworkPolicy denials logged; review of session transcripts on refused calls |
| **A secret is committed** and reaches the GitHub mirror | Public or wider exposure | Hook in sessions and required check on push (`PRD-D-10`); immediate alert (`PRD-INB-04`); in `M1`, check whether the push mirror can be limited to protected branches, otherwise mirror on a schedule after the checks pass; mirror repositories private | Secret-scan check result; alert |
| **Data loss**: node disk failure, corrupted database, deleted volume | Lost item history, lessons and metrics | Store and Gitea databases on the shared PostgreSQL with its consistent dumps; volumes through `pvc-tar`; MinIO hub and cold mirrors (`PRD-NF-03`); restore tested in `M4`; GitHub mirror as a second copy of the code | The cluster's backup health checks |
| **The harness manages itself** (owner decision, `PRD-D-14`) | Agents change the rules they run under; a harness defect blocks its own fix; measures mix harness defects with item difficulty | Safeguards of `PRD-D-15` from `M1` (protected paths, human deploy through `local-k3s`, break-glass) and released tag from `M3`; progressive automation, so a part runs items only once it works (§7.3); every stop and rework classified by cause (`PRD-STO-05`) | A merge by an agent on a protected path is refused by the forge; share of stops with cause `harness` |
| **Gitea is reachable from the internet** | Account takeover or exposure of the code | Hardening of `PRD-NF-10` (no registration, sign-in to view, 2FA, CrowdSec, HTTPS only, scoped bot tokens); in-cluster access for agents | Gitea and CrowdSec logs in the cluster's daily operations review |
| **A new volume is silently left out of backups** | Lost repositories after a disk failure | Gitea volume added to the `pvc-tar` allowlist in `M1`; the job already reports unlisted volumes; restore tested in `M4` | `UNLISTED PVC NOT BACKED UP` in the backup coverage report |
| **The Gitea board is not usable enough** for following items | The owner stops looking at the board | The inbox and digest carry every decision; Stack B or a read-only harness view stays an option (existing-solutions §6.2) | Owner feedback after `M5` |
| **Gate fatigue**: too many requests for one person | Decisions delayed or rubber-stamped | Batching and the XS lane (`PRD-INB-03`, `HI-04`); latency and touchpoints measured per class (§8); requests sorted by blocked work | Median response latency rising; touchpoints above the targets of §8 |
| **The CI runner needs privileges** (Docker-in-Docker) in the cluster | A privileged pod in the namespace | Rootless runner first; otherwise a dedicated node selector and no access to harness secrets (`PRD-NF-08`) | Checked in `M1` |

---

## 10. Open questions

| ID | Question | Needed by |
|---|---|---|
| `PRD-Q-01` | Which credential unattended sessions use, after the owner checks Anthropic's terms (`PRD-D-07`) | M3 |
| `PRD-Q-02` | ~~Which project is the pilot~~ Settled: this repository; first feature `M0` (`PRD-D-14`) | — |
| `PRD-Q-03` | ~~Where the harness runs~~ Settled: the `ai-harness` namespace of the k3s server (`PRD-D-13`) | — |
| `PRD-Q-04` | Artifact storage in the store: database rows, or Markdown files on a volume (which would then join the `pvc-tar` allowlist) (`PRD-STO-04`) | M2 |
| `PRD-Q-05` | Secret scanner: gitleaks or another, as a required check and as the hook's detector (`PRD-D-10`) | M1 |
| `PRD-Q-07` | ~~How the cluster is managed, where backups go~~ Settled: Flux GitOps in `local-k3s`; the existing backup system (`PRD-D-13`, `PRD-NF-03`) | — |
| `PRD-Q-08` | ~~How the owner reaches Gitea~~ Settled: `https://git.cbx95.kitesize.fr` through Traefik (`PRD-NF-10`) | — |
| `PRD-Q-06` | Replay tool for the evaluation set: Promptfoo or a harness replay mode (existing-solutions `UQ-08`) | M6 |

---

## 11. Traceability to the harness decisions

| Decision | Where in this PRD |
|---|---|
| `HI-01` role cards | `PRD-CRD-01`–`04`, `PRD-RUN-02` |
| `HI-02` enforcement by the program | `PRD-D-05`, `PRD-WF-03`, `PRD-MCP-*`, `PRD-RUN-04`, `PRD-RUN-05`, `PRD-HK-*`, `PRD-BRD-04` |
| `HI-03` workflows as data | `PRD-D-08`, `PRD-WF-01`, `PRD-WF-02`, `PRD-WF-07` |
| `HI-04` XS lane, single-author mode | `PRD-WF-06`, `PRD-RUN-06` |
| `HI-05` human inbox | `PRD-INB-01`–`06`, `PRD-D-09` |
| `HI-06` versioning | `PRD-LRN-04`, `PRD-CRD-04`, `PRD-STO-01` |
| `HI-07` metrics and evaluation set | `PRD-STO-05`, `PRD-RUN-03`, `PRD-LRN-02`, `PRD-LRN-03`, §8 |
| `HI-08` lessons on the board | `PRD-STO-02`, `PRD-LRN-01` |
| `HI-11` paper prototype | `M0` |
| `HI-12` tooling research | `PRD-D-01`, `PRD-D-02`, `PRD-D-03`, `PRD-D-13` |
