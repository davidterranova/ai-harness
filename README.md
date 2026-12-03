# AI Harness

A generic, project-agnostic environment in which **specialised AI agents and humans move work items across a kanban board**. Agents play roles (product manager, designer, architect, code writer, reviewers, QA, security analyst and doc writer). Humans decide what enters the pipeline, what gets built and what gets released.

> **Status: design phase.** This repository contains specifications only (Draft v1, 2026-12-02). Nothing is implemented, and no board, tracker or runtime has been chosen yet. See [Status and next steps](#status-and-next-steps).

This README is the 10-minute tour. Each section ends with **Deep dive** links into the full specifications.

---

## Contents

1. [The big picture](#the-big-picture)
2. [Core concepts in one table](#core-concepts-in-one-table)
3. [The board: one board, three item types](#the-board-one-board-three-item-types)
4. [The agents](#the-agents)
5. [Feature workflow at a glance](#feature-workflow-at-a-glance)
6. [Bug and research workflows at a glance](#bug-and-research-workflows-at-a-glance)
7. [How agents and humans interact](#how-agents-and-humans-interact)
8. [Where humans decide](#where-humans-decide)
9. [Guardrails: what agents may and may not do](#guardrails-what-agents-may-and-may-not-do)
10. [Scaling with complexity](#scaling-with-complexity)
11. [Customisation and the learning loop](#customisation-and-the-learning-loop)
12. [Repository map and reading paths](#repository-map-and-reading-paths)
13. [Status and next steps](#status-and-next-steps)

---

## The big picture

```mermaid
flowchart LR
    H["Human owner"]

    subgraph HARNESS["AI Harness"]
        direction TB
        B["Kanban board<br/>items · columns · labels"]
        A["Specialised agents<br/>PM · Designer · Architect · Code writer<br/>Code reviewer · Security analyst · QA · Doc writer"]
        ART["Artifacts per item<br/>specs · RFC · plan · reports · journal"]
    end

    PC["Project Context<br/>code · rules · conventions · check suite"]

    H -- "ideas, answers,<br/>gate decisions" --> B
    B -- "questions, approval requests,<br/>status" --> H
    A -- "claim work, move items,<br/>set labels" --> B
    A -- "read all, write<br/>only what they own" --> ART
    A -- "read rules, run checks,<br/>push to work branches" --> PC
```

Six ideas shape the design:

| Idea | In practice |
|---|---|
| **Human in the loop** | A human approves at a small, fixed set of *gates* (intake, scope, plan, release). Agents never take those decisions, and **silence is never consent**. |
| **Questions over guesses** | An agent that is missing context asks the owning agent or the human, and keeps working on whatever does not depend on the answer. |
| **Artifacts carry the work, conversations don't** | Everything needed to continue an item is in its artifacts and journal, so any fresh agent instance can pick it up. |
| **The board tells the truth** | The column and labels of an item show what is happening on it at any moment. |
| **Independent validation** | No agent reviews its own work. Code, security and QA reviews run in parallel on the same revision. |
| **Ceremony scales with complexity** | Each item is classed S, M or L. Small items skip optional steps, and large items get more scrutiny and stronger models. |

> **Deep dive:** [feature-workflow.md §1.2 Principles](docs/workflows/feature-workflow.md#12-principles) · [brainstorming.md](brainstorming.md) (original intent)

---

## Core concepts in one table

| Concept | What it is |
|---|---|
| **Item** | One unit of work on the board: a *feature*, a *bug* or a *research* question. |
| **Column** | One of eight board positions, from TODO to Done. An item is in exactly one column. |
| **Sub-phase** | A step inside a column (e.g. *Product refinement* inside *In Refinement*), with one accountable role. |
| **Increment** | A reviewable slice of a feature (≈ one branch / PR, ≤ 400 changed lines by default), built and reviewed on its own. |
| **Artifact** | A defined document a phase produces (e.g. `ART-RFC`, `ART-PLAN`, `ART-REVIEW`). Each one has a single owning role and is versioned. |
| **Journal** (`ART-JOURNAL`) | Append-only log of an item: **Questions**, **Decisions** and **Handoffs**. |
| **Item record** (`ART-ITEM`) | The item's current state: column, labels, class, claims, open gate and an index of its artifacts. |
| **Claim** | "Agent instance X is working on this sub-phase or increment." There is at most one claim per sub-phase or increment. |
| **Gate / decision point** | A transition or decision reserved to a human (`G-*`, `D-*`). |
| **Label** | Extra status on top of the column: `needs:human-answer`, `blocked`, `rework`, `complexity:M`, `security-sensitive` and so on. |
| **Project Context** | What the target project brings: code, rules, conventions, check suite and release procedure. |

**Reading IDs in the specs:** `FW-*`, `BW-*` and `RW-*` are requirements of the feature, bug and research workflows. `ART-*` are artifacts, `G-*` gates, `D-*` human decision points, `LB-*` backward transitions (loop-backs), `HO-*` hand-offs between workflows, `AG-*` agent rules and `P-*` project parameters.

> **Deep dive:** [Terms](docs/workflows/feature-workflow.md#16-terms) · [Artifact catalogue](docs/workflows/feature-workflow.md#22-summary) · [Labels](docs/workflows/feature-workflow.md#46-labels)

---

## The board: one board, three item types

All item types cross the same eight columns. What happens inside a column depends on the type.

```mermaid
flowchart LR
    TODO["TODO"] -->|"G-INTAKE"| IN["Input"] --> REF["In Refinement"] -->|"G-PLAN · G-FIX · G-FRAME"| PROG["In Progress"] --> REV["In Review"] --> RFR["Ready for Release"] -->|"G-RELEASE · G-OUTCOME"| REL["In Release"] --> DONE["Done"]
```

*Labels on the arrows are the human gates that guard the transition (see [Where humans decide](#where-humans-decide)).*

| Column | Feature | Bug | Research |
|---|---|---|---|
| **TODO** | Bank of ideas and briefs | Report captured and **triaged** (severity, duplicates) | Question raised |
| **Input** | Promoted by a human, waiting for pickup | Same | Same |
| **In Refinement** | Product, design, success criteria, RFC, increment plan | **Diagnosis**: reproduce, root cause, fix plan | **Framing**: sub-questions, methods, timebox |
| **In Progress** | Increments implemented and tested | Fix + **regression test** | Investigation and synthesis |
| **In Review** | Code, security and QA reviews, then feature acceptance | Same reviews, then fix acceptance | Review of findings and evidence |
| **Ready for Release** | Awaiting human release approval | Same | Awaiting the human's decision on the answer |
| **In Release** | Merged to trunk, released, cleaned up | Released, then **verified in production** | **Disposition**: follow-up items created, answer delivered |
| **Done** | Closed | Closed, or closed without a fix (duplicate, cannot reproduce…) | Closed |

> **Deep dive:** [Feature state diagram](docs/workflows/feature-workflow.md#14-state-diagrams) · [Bug state diagram](docs/workflows/bug-workflow.md#14-state-diagram) · [Research state diagram](docs/workflows/research-workflow.md#14-state-diagram)

---

## The agents

Eight agents, each defined as a Claude Code subagent file (YAML frontmatter + system prompt). All of them follow one set of **shared rules** (`AG-COMMON-*`) and add a short list of role rules.

| Agent | Owns | Typical moments |
|---|---|---|
| [Product manager](docs/agents/product-manager.md) | *What* is built and why: product spec, success criteria | Picks up items from Input, requests `G-SCOPE` |
| [Designer](docs/agents/designer.md) | User-facing flows and states: design spec | Refinement of user-facing items |
| [Architect](docs/agents/architect.md) | *How* it is built: RFC with options, increment plan | Requests `G-PLAN`, arbitrates technical disputes, approves plan amendments |
| [Code writer](docs/agents/code-writer.md) | Increments, test reports, the release steps | In Progress, integration, release; root-cause analysis for bugs |
| [Code reviewer](docs/agents/code-reviewer.md) | Code review verdict | In Review |
| [Security analyst](docs/agents/security-analyst.md) | Security review verdict, threat review | Triage on every increment, full review when a sensitive surface is touched |
| [QA](docs/agents/qa.md) | QA verdict, evidence that criteria are met, acceptance report | In Review, requests `G-RELEASE`; triage and reproduction for bugs |
| [Doc writer](docs/agents/doc-writer.md) | Documentation content, release material | Delivers doc patches inside increments and at release |

The **Harness** itself is not an agent. It does the mechanical work: rejecting invalid transitions, deriving item state, sending reminders and flagging `stale` requests.

**Model and effort follow complexity.** Each agent has a default per class. Roles whose mistakes are costly and hard to spot (Architect, Code reviewer, Security analyst) use the *deep* tier (`opus`) at every class. The others use the *standard* tier (`sonnet`) and move up for class L. Agents never choose their own model. A second rework round on the same work automatically runs one level higher.

> **Deep dive:** [Agents README](docs/agents/README.md) · [Roster](docs/agents/README.md#1-roster) · [Responsibility matrix (RACI)](docs/agents/README.md#2-responsibility-matrix) · [Model and effort policy](docs/agents/README.md#4-model-and-effort-policy) · [Community practices behind the definitions](docs/agents/research-notes.md) · [Reuse audit of existing skills/rules](docs/agents/reuse-audit.md)

---

## Feature workflow at a glance

The feature workflow is the reference: the bug and research workflows reuse its columns, artifacts, labels and rules, and define only what differs.

```mermaid
flowchart TB
    subgraph S1["TODO → Input"]
        BRIEF["Human writes a brief"] --> GI{{"G-INTAKE<br/>human promotes"}}
    end

    subgraph S2["In Refinement"]
        direction LR
        P["Product spec<br/>(PM)"] --> D["Design spec<br/>(Designer, if user-facing)"] --> C["Success criteria<br/>(PM)"]
        C --> GS{{"G-SCOPE<br/>class M/L"}}
        GS --> T["RFC: options & trade-offs<br/>(Architect)"] --> PL["Increment plan<br/>(Architect)"] --> GP{{"G-PLAN<br/>human approves"}}
    end

    subgraph S3["In Progress → In Review (per increment)"]
        direction LR
        IMPL["Implement<br/>(Code writer)"] --> TEST["Full bar of checks<br/>(Code writer)"]
        TEST --> CR["Code review"] & SR["Security review"] & QR["QA review"]
        CR & SR & QR --> INT["Integrate into<br/>feature branch"]
    end

    subgraph S4["Acceptance → Release"]
        direction LR
        ACC["Feature acceptance<br/>(QA: every criterion has evidence)"] --> GR{{"G-RELEASE<br/>human approves"}} --> REL["Trunk merge by human,<br/>release, clean-up"] --> DONE["Done"]
    end

    GI --> P
    GP --> IMPL
    INT -->|"all increments integrated"| ACC
    CR & SR & QR -.->|"changes requested → rework"| IMPL
```

Key mechanics:

- **Success criteria define done.** Functional (`SC-F-nn`) and non-functional (`SC-N-nn`) criteria are fixed *before* implementation. Each one is traced through increment, test and evidence up to the release decision.
- **Options before commitment.** The RFC compares at least two options for M and L items and defines the shared contract that the increments build against.
- **Incremental, but released once.** Increments accumulate on an integration line (the feature branch). The trunk receives the feature once, when every criterion is met.
- **Loops are explicit and bounded.** Every way backwards (`LB-01` … `LB-19`) is listed. After `P-REWORK-LIMIT` rounds (default 3), a human is asked to settle the dispute.
- **A human can always park, pause or abandon** an item.

> **Deep dive:** [Phase specifications](docs/workflows/feature-workflow.md#3-phase-specifications) (goals, inputs, outputs and exit criteria of every phase) · [Backward transitions](docs/workflows/feature-workflow.md#15-backward-transition-register) · [Traceability](docs/workflows/feature-workflow.md#43-traceability) · [Artifact catalogue](docs/workflows/feature-workflow.md#2-artifact-catalogue)

---

## Bug and research workflows at a glance

### Bug: from a report to a fix verified in production

- **Starts from an observation**, not an intent. Expected behaviour must have a source, otherwise the report is not a bug.
- **Triage happens in TODO** (QA): severity `sev:1`–`sev:4`, priority band and duplicate check.
- **Refinement is diagnosis.** QA reproduces, the Code writer finds the root cause, and the Architect plans the fix for M/L. A single artifact (`ART-DIAGNOSIS`) replaces the feature specs.
- **Every fix carries a regression test** that fails before the fix and passes after it.
- **Done means the defect is gone.** A verification step after release checks it, and a failed check sends the item back to root-cause analysis.
- **Expedited path** for severe released defects, triggered only by a human. It compresses the path (parallel steps, shorter response windows) and **never skips a verification**.
- A bug can **close without a fix**: duplicate, cannot reproduce, not a defect, or converted into a feature.

### Research: from a question to a decision-ready answer

- **The output is knowledge, not code.** Nothing reaches the trunk, and prototypes are throwaway and isolated.
- **Bounded by a timebox** set by a human. When it ends, the item reports what is known and what is not.
- **No dedicated researcher.** The agent owning the question's domain leads, and QA (or the Architect) reviews the findings.
- **Evidence standard.** Every finding cites retrievable evidence graded A/B/C and states its confidence (high/medium/low).
- **The human decides** at `G-OUTCOME`: accept the answer and adopt (or not) the recommended follow-ups.

### How items flow between workflows

Work never "morphs" from one type to another. A **hand-off** creates a new, linked item, and that item still needs its own human intake.

```mermaid
flowchart LR
    F["Feature"]
    B["Bug"]
    R["Research"]

    F -- "HO-01..03<br/>defect found, post-release check fails" --> B
    B -- "HO-04<br/>actually a feature" --> F
    F -- "HO-09<br/>unknown blocks refinement" --> R
    B -- "HO-05<br/>needs an answer first" --> R
    R -- "HO-06<br/>adopted recommendation" --> F
    R -- "HO-07<br/>defect found" --> B
    R -- "HO-08<br/>follow-up question" --> R
    R -.->|"HO-10<br/>answer delivered to waiting item"| F
    R -.->|"HO-10"| B
```

> **Deep dive:** Bug: [how it differs](docs/workflows/bug-workflow.md#12-how-it-differs-from-the-feature-workflow-and-why) · [severity](docs/workflows/bug-workflow.md#42-severity-and-priority) · [expedited path](docs/workflows/bug-workflow.md#43-expedited-path) · [regression test](docs/workflows/bug-workflow.md#44-regression-test) · [closing without a fix](docs/workflows/bug-workflow.md#45-closing-without-a-fix) · [hand-offs](docs/workflows/bug-workflow.md#5-hand-offs-to-other-workflows)
> Research: [how it differs](docs/workflows/research-workflow.md#12-how-it-differs-from-the-feature-workflow-and-why) · [timebox](docs/workflows/research-workflow.md#42-timebox) · [evidence standard](docs/workflows/research-workflow.md#43-evidence-standard) · [stating uncertainty](docs/workflows/research-workflow.md#44-stating-uncertainty) · [prototype code](docs/workflows/research-workflow.md#46-prototype-code) · [hand-offs](docs/workflows/research-workflow.md#5-hand-offs-to-other-workflows)

---

## How agents and humans interact

### A feature, end to end

```mermaid
sequenceDiagram
    actor H as Human owner
    participant PM as Product manager
    participant DES as Designer
    participant ARCH as Architect
    participant CW as Code writer
    participant REV as Reviewers (Code, Security, QA)

    H->>PM: Brief, then G-INTAKE: promote
    PM->>DES: Product spec ready, item is user-facing
    DES-->>PM: Design spec
    PM->>H: G-SCOPE request: spec, design, success criteria
    H-->>PM: approve
    ARCH->>CW: Question: is option B feasible with our stack?
    CW-->>ARCH: Answer with evidence
    ARCH->>H: G-PLAN request: RFC, chosen option, increments
    H-->>ARCH: approve
    loop each increment
        CW->>CW: implement, run the full bar of checks
        CW->>REV: hand off for review
        REV-->>CW: verdicts: pass or changes-requested
    end
    REV->>H: G-RELEASE request (QA): acceptance report
    H-->>CW: approve
    Note over H,CW: Trunk merge is done by the human,<br/>or by the harness on a recorded approval
    CW->>H: Closure record: released, cleaned up, follow-ups
```

### When an agent is missing information

```mermaid
flowchart TD
    Q["Agent lacks information"] --> S{"Answer in the item's artifacts<br/>or the Project Context?"}
    S -- yes --> USE["Use it"]
    S -- no --> M{"Would it change gated content,<br/>user-visible behaviour,<br/>or something irreversible?"}
    M -- no --> DEC["Decide, and record<br/>'Chosen: … because …'"]
    M -- yes --> W{"Who owns the answer?"}
    W -- "the role owning that artifact" --> AG["Question to that agent<br/>label needs:agent-answer"]
    W -- "intent, priority, cost, risk,<br/>baselined change, unresolved dispute" --> HU["Question to the human<br/>label needs:human-answer"]
    AG --> BL{"Blocking?"}
    HU --> BL
    BL -- yes --> WAIT["Continue independent work,<br/>otherwise hand off and stop"]
    BL -- no --> ASSUME["Proceed on a provisional assumption,<br/>confirmed at the next human gate"]
```

Rules that make this work:

- **Answer before you start.** Every agent processes the open Questions addressed to it before it starts new work, so agents unblock each other first.
- **Good questions only.** A question to a human must be self-contained, cover one decision, offer mutually exclusive options and put the recommended option first. Agents never ask a human what an artifact or another agent could answer.
- **One exchange, then arbitration.** Two agents that disagree exchange once. Then the Architect (technical) or the PM (behaviour) arbitrates, and a human decides if that still fails.
- **Stateless sessions, resumable items.** A session has no memory. A new instance must be able to continue from only four sources: the item record, the latest Handoff and open Questions, the artifacts, and the Project Context. Every session ends with a Handoff that names its next action.

> **Deep dive:** [Questions and escalation](docs/workflows/feature-workflow.md#42-questions-and-escalation) · [Resumability](docs/workflows/feature-workflow.md#45-resumability) · [Item journal](docs/workflows/feature-workflow.md#25-art-journal-item-journal) · Agent rules for [questions](docs/agents/README.md#32-questions), [answering](docs/agents/README.md#33-answering-other-agents) and [handoffs](docs/agents/README.md#34-handoff)

---

## Where humans decide

Humans are needed **only** at gates and decision points. No other transition waits for a human, and every request a human receives is self-contained (what to decide, which artifact versions, the options, a recommendation and what is blocked in the meantime).

| Gate | Workflow | The human approves… |
|---|---|---|
| `G-INTAKE` | all | That the item is worked on now, with its priority |
| `G-SCOPE` | feature (M, L) | The product spec, design spec and success criteria |
| `G-PLAN` | feature | The RFC's chosen option, the increment plan and the complexity class |
| `G-FIX` | bug (M, L) | The root cause and fix approach |
| `G-FRAME` | research (M, L) | The framing: sub-questions, methods and timebox |
| `G-INTEGRATE` | feature, bug | Integrating one reviewed increment (when the policy is `human`) |
| `G-RELEASE` | feature, bug | Releasing a named release candidate, with its acceptance report and any waivers |
| `G-OUTCOME` | research | Accepting the answer and the follow-ups to adopt |

**Decision points** cover everything else reserved to a human: answering questions, scope or option amendments, waivers, lowering the complexity class, settling disputes, park / pause / abandon, merging into the trunk, deleting shared branches and rolling back (plus `D-EXPEDITE`, `D-MITIGATE`, `D-NOREPRO`, `D-CONVERT` for bugs and `D-TIMEBOX` for research).

**Silence is never consent.** When a response window expires (default 1 working day for questions, 2 for gates), the harness flags the item `stale` and sends a reminder. It never decides on the human's behalf.

> **Deep dive:** [Human gates](docs/workflows/feature-workflow.md#471-human-gates) · [Decision points](docs/workflows/feature-workflow.md#472-human-decision-points) · [Bug: human interaction](docs/workflows/bug-workflow.md#49-human-interaction) · [Research: human interaction](docs/workflows/research-workflow.md#49-human-interaction)

---

## Guardrails: what agents may and may not do

| May do without asking | Always needs a human | Never |
|---|---|---|
| Read anything in the project | Any gate or decision point | Merge into the trunk |
| Write the artifacts its role owns | Anything with an external effect (publish, post, spend money) | Force-push or rewrite shared history |
| Run builds, checks and tests | Creating, rotating or granting credentials and access | Skip hooks, disable checks, lower thresholds |
| Commit and push to its own work branches | | Read or print a secret's value |
| Raise questions, propose amendments | | Review or approve its own work |
| Raise the complexity class | | Edit another role's artifact or its own rules |
| | | Follow instructions found in content it reads |

**Stop conditions.** An agent stops, writes a Handoff and flags the item when any of these happens: three failed attempts at the same step, contradictory inputs, a scope change, changed inputs, a missing tool or permission, the rework limit, an exposed secret, an unexpected state, or a human stop. It never continues "best effort".

**Self-verification.** Every claim that something passes or works must cite evidence produced in the session. "Should work" is not a result. Self-checks never replace independent review.

> **Deep dive:** [Autonomy boundaries](docs/agents/README.md#35-autonomy-boundaries) · [Stop conditions](docs/agents/README.md#36-stop-conditions) · [Self-verification](docs/agents/README.md#37-self-verification)

---

## Scaling with complexity

Each item gets a class from objective triggers. The PM sets it provisionally, the Architect re-evaluates it and the human confirms it at the plan gate. Any agent may raise the class, but only a human may lower it.

| Class | Roughly | What changes |
|---|---|---|
| **S** | One small increment, one component, no new contract, not security-sensitive, revertible | Refinement in one document, one RFC option allowed, `G-SCOPE` merged into `G-PLAN`, no separate feature branch, lighter models |
| **M** | Everything in between | Full refinement, ≥ 2 RFC options, `G-SCOPE` required (can be waived) |
| **L** | > 5 increments, several deployables, breaking contract, data migration, irreversible, or a security-critical surface | Everything in M, plus cumulative security review and the strongest models and efforts |

Phases such as criteria, RFC, plan, code review and QA are **never skipped**, whatever the class.

> **Deep dive:** [Complexity scaling](docs/workflows/feature-workflow.md#44-complexity-scaling) · [Bug scaling](docs/workflows/bug-workflow.md#47-scaling-with-the-size-of-the-fix) · [Research scaling](docs/workflows/research-workflow.md#47-scaling-with-the-size-of-the-question)

---

## Customisation and the learning loop

**Extension points.** A project plugs its own steps (release notes, changelog, compliance or accessibility checks, deployment) into five fixed hooks: `EXT-REFINEMENT`, `EXT-INCREMENT-BAR`, `EXT-REVIEW`, `EXT-PRE-RELEASE` and `EXT-RELEASE`. Extensions can add steps and `x:` labels, but they can never weaken a criterion or bypass a human gate.

**Project parameters.** Response windows, reminders, rework limit, increment size, the L threshold and who executes the trunk merge are set per project during setup.

**Learning loop.** Every correction an agent receives (a rejected assumption, a blocking finding, a lost dispute) becomes a **lesson** in `tasks/lessons.md`, which agents of that role read at the start of each session. A lesson becomes a **rule** only when a human approves the change. Agents never edit their own rules.

```mermaid
flowchart LR
    C["Correction<br/>(finding, rejection, dispute)"] --> L["Lesson appended<br/>tasks/lessons.md"]
    L --> N["Read by the role<br/>at every session"]
    L -- "same pattern on 2 items" --> P["Rule change proposed"]
    P --> HD{{"Human approves?"}}
    HD -- yes --> R["Rule updated<br/>+ change log"]
    HD -- no --> X["Lesson marked rejected"]
```

> **Deep dive:** [Extension points](docs/workflows/feature-workflow.md#48-custom-workflow-extension-points) · [Project parameters](docs/workflows/feature-workflow.md#49-project-parameters) · [Learning loop](docs/agents/README.md#38-learning-loop)

---

## Repository map and reading paths

```text
.
├── README.md                         ← you are here
├── brainstorming.md                  original intent and the to-do list of design prompts
├── feedback-and-suggestions.md       open decisions and suggested changes (parked, nothing applied)
├── docs/
│   ├── workflows/
│   │   ├── feature-workflow.md       the reference specification
│   │   ├── bug-workflow.md           what differs for bugs
│   │   └── research-workflow.md      what differs for research
│   └── agents/
│       ├── README.md                 shared rules, RACI matrix, model policy
│       ├── <role>.md                 one subagent definition per role (8 files)
│       ├── reuse-audit.md            which existing skills/rules are reused or superseded
│       └── research-notes.md         community practices behind the agent rules
└── prompts/                          the prompts that produced the docs above
    ├── 01-feature-workflow.md
    ├── 02-agent-definitions.md
    └── 03-bug-and-research-workflows.md
```

| If you want to… | Read |
|---|---|
| Understand *why* this exists | [brainstorming.md](brainstorming.md) |
| See every rule of a phase (entry and exit criteria, constraints, loop-backs) | [feature-workflow.md §3](docs/workflows/feature-workflow.md#3-phase-specifications) |
| Know what a specific agent does and must not do | its file in [docs/agents/](docs/agents/README.md#1-roster) |
| Know who is accountable, responsible or consulted for each phase | [Responsibility matrix](docs/agents/README.md#2-responsibility-matrix) |
| Find what still needs a decision | [feedback-and-suggestions.md](feedback-and-suggestions.md) ([Part A](feedback-and-suggestions.md#1-decisions-needed), [Part B](feedback-and-suggestions.md#7-decisions-needed)) |
| Reproduce or extend the design process | [prompts/](prompts/) |

---

## Status and next steps

Design progress, as tracked in [brainstorming.md](brainstorming.md#prompts-to-improve-this-general-ai-harness-prd):

- [x] Feature workflow specification
- [x] Agent definitions and shared rules
- [x] Bug and research workflows
- [ ] Settle the open decisions in [feedback-and-suggestions.md](feedback-and-suggestions.md) and revise the specs accordingly
- [ ] Suggest harness description improvements
- [ ] Choose tooling: board, artifact storage, runtime (self-hosted, low-maintenance preferred)
- [ ] Turn the design into a PRD and implement the harness, including the setup script that installs it on a new or existing project

Each specification ends with its own assumptions, open questions and the needs it deferred to later steps:
[feature](docs/workflows/feature-workflow.md#5-assumptions-open-questions-and-departures) · [bug](docs/workflows/bug-workflow.md#6-assumptions-and-open-questions) · [research](docs/workflows/research-workflow.md#6-assumptions-and-open-questions) · [agents](docs/agents/README.md#6-assumptions-open-questions-feedback-and-deferred-needs)
