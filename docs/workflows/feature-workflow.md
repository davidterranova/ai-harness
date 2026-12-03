# Feature Workflow Specification

| | |
|---|---|
| **Status** | Draft v1, 2026-12-02 |
| **Source of intent** | [brainstorming.md](../../brainstorming.md), section "Feature workflow high level description" |
| **Compatible with** | `feature-development.mdc` (plan, feature branch, iterations, one final merge). Departures are listed in §5.3 |
| **Scope** | The feature workflow only. Agent definitions, research and bug workflows, tooling and the PRD are out of scope (§6) |

## 0. Conventions

**Requirement keywords.** MUST, MUST NOT, SHOULD, SHOULD NOT and MAY are used in the RFC 2119 sense.

**Identifiers.** Identifiers are stable: they are never renumbered or reused. A removed requirement is marked *withdrawn* and keeps its ID.

| Kind | Form | Example |
|---|---|---|
| Column or sub-phase | `FW-<COLUMN>` or `FW-<COLUMN>-<SUBPHASE>` | `FW-REF-PRODUCT` |
| Exit criterion of a phase | `<phase ID>-0NN` | `FW-REF-PRODUCT-003` |
| Constraint of a phase | `<phase ID>-1NN` | `FW-REF-PRODUCT-101` |
| Cross-cutting requirement | `FW-<AREA>-NNN`, areas `GEN`, `ART`, `QST`, `TRC`, `CPX`, `RES`, `LBL`, `HUM`, `EXT` | `FW-TRC-004` |
| Artifact | `ART-<NAME>` | `ART-RFC` |
| Human gate, human decision point | `G-<NAME>`, `D-<NAME>` | `G-PLAN`, `D-WAIVER` |
| Backward transition, abandonment | `LB-NN`, `AB-NN` | `LB-12` |
| Project parameter | `P-<NAME>` | `P-REWORK-LIMIT` |
| Extension hook | `EXT-<NAME>` | `EXT-RELEASE` |
| Assumption, open question | `A-NN`, `OQ-NN` | `A-07` |

**Class markers.** `(M, L)` after a section or criterion means it applies to complexity classes M and L only. No marker means it applies to every class (§4.4).

---

## 1. Overview

### 1.1 Purpose

The feature workflow takes a feature from an idea to a released change. It defines the columns a work item crosses on the board, the sub-phases inside each column, the artifacts each phase produces and consumes, the points where a human decides, and the rules that let specialised agents and humans hand work to each other without losing context.

It is the reference the rest of the harness builds on: agent definitions, the bug and research workflows, tool selection and the PRD cite its phase, artifact and requirement IDs.

### 1.2 Principles

Each principle is derived from the brainstorming (quoted) or from `feature-development.mdc`.

| # | Principle | Source |
|---|---|---|
| PR-1 | **Human in the loop.** A human decides what enters the pipeline, what is built, how it is built and what is released. Agents never take these decisions and silence is never consent. | "so I can track progress and intervene"; "collaborative between AI and humans"; "awaiting human validation for release"; "Merges are the user's decision" |
| PR-2 | **Questions over guesses.** A role that lacks context or a decision asks, and records the answer. | "Each agents should ask questions when they are missing context or decisions" |
| PR-3 | **Agents unblock each other.** Answering another role's question comes before starting new work. Some questions go to agents, others to humans. | "responsible to ease work for other agents and provide context / answers so they can progress" |
| PR-4 | **The board tells the truth.** Column plus labels describe what is happening on an item at any time. | "a set of labels to describe what is going on on the tickets in addition to the placement within the right column" |
| PR-5 | **Specialised roles, one accountable role per phase.** | "a set of specialized agents with a specific role" |
| PR-6 | **Success criteria define done.** Functional and non-functional criteria are fixed before implementation, and each is traced to the work and the evidence that satisfy it. | "Success criteria definition"; "Tick an acceptance criterion only with its evidence" |
| PR-7 | **Options before commitment.** A technical direction is chosen among compared options with explicit trade-offs and risks. | "Technical refinement with RFC, options and tradeoffs"; Architect principles |
| PR-8 | **Incremental delivery, nothing half-built released.** Work is split into increments that each meet the full bar; the feature reaches the trunk once, when every criterion is met. | "Work increments break down, critical path establishment"; `feature-development.mdc` §3, §5 |
| PR-9 | **Independent validation from several perspectives.** | "validation of the increments from different perspective to ensure overall quality" |
| PR-10 | **Ceremony scales with complexity.** | "automatically adjusted depending on the general complexity of the initiative" |
| PR-11 | **Generic and extensible.** The workflow assumes no language, framework or tool, and projects can plug in their own steps. | "Generic to any project"; "support custom project workflows such as release note" |
| PR-12 | **Artifacts carry the work, conversations do not.** Anything needed to continue an item lives in its artifacts and state. | Needed for "specialized agents … that interact between themselves" on a shared board; `feature-development.mdc` §4 "the plan … [is] the source of truth" |

### 1.3 Roles

Roles are named here only as owners of, or participants in, a phase. Their definitions are out of scope (§6.1).

| Role | Name(s) in the brainstorming | Accountable for |
|---|---|---|
| Human owner | "humans" | The gates and decisions of one item. Exactly one named human per item |
| Product manager | product reviewer, product manager | What is built and why: `ART-PRODUCT`, `ART-CRITERIA` |
| Designer | designer | User-facing behaviour: `ART-DESIGN` |
| Architect | architect | How it is built and in which increments: `ART-RFC`, `ART-PLAN` |
| Code writer | code writer | Increments: `ART-CHANGE`, `ART-TEST` |
| Code reviewer | reviewer, code reviewer | Code review verdict |
| Security analyst | security analyst, security reviewer | Security review verdict |
| QA | quality assurance (QA) | QA verdict, criterion evidence, `ART-ACCEPT` |
| Doc writer | doc writer | Documentation content inside increments and release material |
| Harness | (the environment itself) | Mechanical duties only: derive item state, reject invalid transitions, set `stale`, send reminders |

### 1.4 State diagrams

**Item level.** Columns, sub-phases and every backward transition. `LB-NN` and `AB-01` refer to the register in §1.5.

```mermaid
stateDiagram-v2
    direction TB

    state "TODO (FW-TODO)" as TODO
    state "Input (FW-INPUT)" as INPUT

    state "In Refinement (FW-REF)" as REF {
        state "Product refinement (FW-REF-PRODUCT)" as PRODUCT
        state "Design refinement (FW-REF-DESIGN)" as DESIGN
        state "Success criteria (FW-REF-CRITERIA)" as CRITERIA
        state "G-SCOPE human gate, class M and L" as GSCOPE
        state "Technical refinement, RFC (FW-REF-TECH)" as TECH
        state "Increment breakdown (FW-REF-PLAN)" as PLAN
        state "G-PLAN human gate" as GPLAN

        [*] --> PRODUCT
        PRODUCT --> DESIGN: user-facing
        PRODUCT --> CRITERIA
        DESIGN --> CRITERIA
        DESIGN --> PRODUCT: LB-03 scenario gap
        CRITERIA --> PRODUCT: LB-04 scenario not verifiable
        CRITERIA --> DESIGN: LB-05 flow or state gap
        CRITERIA --> GSCOPE: class M or L
        CRITERIA --> TECH: class S or G-SCOPE waived
        GSCOPE --> TECH: approved by human
        GSCOPE --> PRODUCT: LB-06 changes requested
        GSCOPE --> DESIGN: LB-06 changes requested
        GSCOPE --> CRITERIA: LB-06 changes requested
        TECH --> CRITERIA: LB-07 criterion infeasible
        TECH --> PLAN
        PLAN --> TECH: LB-08 contract incomplete
        PLAN --> GPLAN
        GPLAN --> TECH: LB-09 changes requested
        GPLAN --> PLAN: LB-09 changes requested
        GPLAN --> PRODUCT: LB-09 scope change requested
        GPLAN --> [*]: approved by human
    }

    state "In Progress (FW-PROG), per increment" as PROG {
        state "Implementation (FW-PROG-IMPL)" as IMPL
        state "Testing (FW-PROG-TEST)" as TEST

        [*] --> IMPL: increment claimed
        IMPL --> TEST
        TEST --> IMPL: LB-11 check fails
        TEST --> [*]: full bar met
    }

    state "In Review (FW-REV)" as REV {
        state fork_rev <<fork>>
        state join_rev <<join>>
        state "Code review (FW-REV-CODE)" as CODE
        state "Security review (FW-REV-SEC)" as SEC
        state "Quality assurance (FW-REV-QA)" as QA
        state "G-INTEGRATE gate, per increment" as GINT
        state "Feature acceptance (FW-REV-ACCEPT)" as ACCEPT

        [*] --> fork_rev
        fork_rev --> CODE
        fork_rev --> SEC
        fork_rev --> QA
        CODE --> join_rev
        SEC --> join_rev
        QA --> join_rev
        join_rev --> GINT: three verdicts pass
        GINT --> ACCEPT: every increment integrated
        ACCEPT --> [*]: every criterion met or waived
    }

    state "Ready for Release (FW-RFR)" as RFR
    state "In Release (FW-REL)" as REL
    state "Done (FW-DONE)" as DONE

    [*] --> TODO: item created
    TODO --> INPUT: G-INTAKE promoted by human
    INPUT --> TODO: LB-01 brief incomplete or withdrawn
    INPUT --> REF: picked up by Product manager
    REF --> TODO: LB-02 not ready, parked
    REF --> PROG: G-PLAN approved by human
    PROG --> REV: increment handed to review
    PROG --> REF: LB-10 option or scope invalidated
    REV --> PROG: LB-12 rework, LB-13 acceptance failed
    REV --> REF: LB-14 scope wrong
    REV --> RFR: acceptance passed
    RFR --> REL: G-RELEASE approved by human
    RFR --> PROG: LB-15 changes requested
    RFR --> REF: LB-16 scope change requested
    REL --> REV: LB-17 release candidate broken by trunk
    REL --> RFR: LB-18 approval revoked
    REL --> PROG: LB-19 rolled back
    REL --> DONE: released and cleaned up

    TODO --> DONE: AB-01 abandoned by human
    INPUT --> DONE: AB-01 abandoned by human
    REF --> DONE: AB-01 abandoned by human
    PROG --> DONE: AB-01 abandoned by human
    REV --> DONE: AB-01 abandoned by human
    RFR --> DONE: AB-01 abandoned by human
    DONE --> [*]
```

**Increment level.** From `G-PLAN` on, each increment has its own status. The item's column is derived from its increments (`FW-GEN-005`).

```mermaid
stateDiagram-v2
    direction LR

    state "planned" as planned
    state "in-progress (FW-PROG-IMPL, FW-PROG-TEST)" as inprogress
    state "in-review (FW-REV-CODE, FW-REV-SEC, FW-REV-QA)" as inreview
    state "integrated" as integrated
    state "cancelled" as cancelled

    [*] --> planned: G-PLAN approved or plan amendment
    planned --> inprogress: dependencies integrated and increment claimed
    inprogress --> inreview: FW-PROG-TEST exit criteria met
    inreview --> inprogress: LB-12 changes requested
    inreview --> integrated: three verdicts pass and G-INTEGRATE satisfied
    planned --> cancelled: plan amendment
    inprogress --> cancelled: plan amendment
    inreview --> cancelled: plan amendment
    integrated --> inprogress: reopened by an amendment
    integrated --> [*]
    cancelled --> [*]
```

### 1.5 Backward transition register

Every backward or exceptional transition, defined once. Phase specifications (§3) reference these IDs in their *Failure & loop-back* field. Every backward transition carries what `FW-GEN-006` requires, plus what is listed here.

| ID | From | To | Trigger | Decided by | Carries back |
|---|---|---|---|---|---|
| `LB-01` | Input | TODO | `ART-BRIEF` fails the intake check at pick-up, or the human owner withdraws the item | Product manager (check) or human owner (withdrawal) | Decision listing each missing or deficient `ART-BRIEF` section. Label `parked` |
| `LB-02` | In Refinement, any sub-phase | TODO | The item is not ready: (a) the human owner parks it (`D-PARK`); (b) it depends on another item that is not in Done and no sub-phase can progress; (c) a blocking Question addressed to a human is still unanswered after `P-REMINDERS` reminders | (a) human owner; (b), (c) owner of the blocked sub-phase | Every artifact at its current version, open Questions, a Handoff naming what is missing. Label `parked` |
| `LB-03` | `FW-REF-DESIGN` | `FW-REF-PRODUCT` | A flow needs a scenario that `ART-PRODUCT` lacks or states contradictorily | Designer raises, Product manager reopens | Question naming the flow and the missing or contradictory scenario |
| `LB-04` | `FW-REF-CRITERIA` | `FW-REF-PRODUCT` | A scenario cannot be expressed as a verifiable criterion, or a scope decision is missing | Product manager (QA MAY raise) | Question naming the scenario and why it is not verifiable |
| `LB-05` | `FW-REF-CRITERIA` | `FW-REF-DESIGN` | A criterion needs a flow or state that `ART-DESIGN` does not define | Product manager raises, Designer reopens | Question naming the criterion and the missing flow or state |
| `LB-06` | `G-SCOPE` | `FW-REF-PRODUCT`, `FW-REF-DESIGN` or `FW-REF-CRITERIA` | The human owner answers `request-changes` | Human owner | Gate Decision whose comments each name an artifact and section |
| `LB-07` | `FW-REF-TECH` | `FW-REF-CRITERIA` | A `must` criterion cannot be met by any option, or two criteria contradict each other | Architect proposes; after `G-SCOPE` the human owner decides (`D-AMEND-SCOPE`) | Proposed amendment naming the criterion IDs, the evidence of infeasibility and at least one alternative wording |
| `LB-08` | `FW-REF-PLAN` | `FW-REF-TECH` | The shared contract lacks an element that at least two increments depend on, or the recommended option cannot be split into increments that each fit `P-INCREMENT-SIZE` and satisfy `FW-REF-PLAN-102` | Architect | Handoff naming the missing contract elements, or the increments that cannot be split |
| `LB-09` | `G-PLAN` | `FW-REF-TECH`, `FW-REF-PLAN` or `FW-REF-PRODUCT` | The human owner answers `request-changes`: another option or a contract change (to `FW-REF-TECH`), a different breakdown (to `FW-REF-PLAN`), a scope change (to `FW-REF-PRODUCT`) | Human owner | Gate Decision whose comments each name an artifact and section |
| `LB-10` | In Progress | In Refinement | The approved option, contract or scope cannot be implemented and the human owner decides to refine again (`D-AMEND-OPTION` or `D-AMEND-SCOPE`) | Human owner, on a proposal by the Architect or Product manager | Decision naming the target sub-phase, the invalidated artifact sections and the increments paused or invalidated |
| `LB-11` | `FW-PROG-TEST` | `FW-PROG-IMPL` | A check fails or a changed behaviour has no test | Code writer | Nothing beyond the failing result; stays within the same claim |
| `LB-12` | In Review (increment) | `FW-PROG-IMPL` | At least one `ART-REVIEW` verdict is `changes-requested` or `not-reviewable`, or `G-INTEGRATE` is answered `request-changes` | Reviewing role or human owner | Every `ART-REVIEW` of the round. Label `rework` |
| `LB-13` | `FW-REV-ACCEPT` | In Progress | A criterion is `not-met` on the integrated whole, or the check suite fails on the release candidate and the fix needs a change | QA, with a plan amendment by the Architect | The failed `ART-ACCEPT`, and the plan amendment adding or reopening increments |
| `LB-14` | In Review | In Refinement | Review or acceptance shows that a criterion or the scope is wrong and the human owner decides to refine again (`D-AMEND-SCOPE`) | Human owner, on a proposal by QA or the Product manager | Decision naming the target sub-phase and the criterion IDs, plus the findings that revealed the problem |
| `LB-15` | Ready for Release | In Progress | `G-RELEASE` is answered `request-changes` and no baselined scope artifact has to change | Human owner | Gate Decision listing the required changes; plan amendment by the Architect |
| `LB-16` | Ready for Release | In Refinement | `G-RELEASE` is answered `request-changes` and a baselined scope artifact has to change | Human owner | Gate Decision naming the target sub-phase and the artifact sections to change |
| `LB-17` | In Release | In Review (`FW-REV-ACCEPT`) | Before trunk integration, bringing the release candidate up to date with the trunk needs a conflict resolution or makes the check suite fail | Code writer | Handoff with the conflicting revisions or failing checks. The release approval is void |
| `LB-18` | In Release | Ready for Release | The human owner revokes the release approval before trunk integration | Human owner | Decision with the reason |
| `LB-19` | In Release | In Progress | Post-release verification fails and the human owner decides to roll back and fix inside this item | Human owner | Decision, the failed verification results, and a plan amendment adding or reopening increments |
| `AB-01` | Any column before In Release | Done | The human owner abandons the item (`D-ABANDON`) | Human owner | `ART-CLOSURE` with resolution `abandoned`. Label `abandoned` |

### 1.6 Terms

**Board and state**

- **Work item (item).** One unit of work tracked on the board. This document covers items of type *feature*.
- **Column.** One of the eight board positions: TODO, Input, In Refinement, In Progress, In Review, Ready for Release, In Release, Done.
- **Sub-phase.** A step inside a column with its own owner, artifacts and exit criteria.
- **Phase.** A column or a sub-phase.
- **Label.** A marker on an item or increment that describes its condition in addition to its column. The full set is in §4.6.
- **Item state.** The item's column, active sub-phases, labels, complexity class, claims, open gate and artifact index, as held in `ART-ITEM`.
- **Claim.** The record that one role instance is working on a sub-phase or increment. At most one claim exists per sub-phase or increment.

**Work**

- **Increment.** A part of a feature that is small enough to be reviewed in one pass (within `P-INCREMENT-SIZE`), is implemented on its own change line and meets the full bar before it is integrated. It corresponds to an *iteration* (work package) in `feature-development.mdc`.
- **Increment status.** One of `planned`, `in-progress`, `in-review`, `integrated`, `cancelled`.
- **Enabling increment.** An increment that satisfies no criterion by itself but that other increments depend on.
- **Done-when.** An objectively checkable condition that an increment must satisfy, listed in `ART-PLAN`.
- **Full bar.** Everything an increment must satisfy before review: its done-when entries, the project's check suite, the standing checks and its documentation updates.
- **Check suite.** The project's build, static checks (lint, format, types) and automated tests, as defined by the Project Context.
- **Standing check.** A check the Project Context applies to every increment (for example: every translation is complete).

**Lines and revisions** (logical terms; a version-control mapping is given for orientation only)

- **Trunk.** The line of the project from which releases are made (`main`/`master`).
- **Integration line.** The line where a feature's integrated increments accumulate, isolated from the trunk until release (the feature branch). A class S item has none: its single change line plays this role.
- **Change line.** The line holding one increment's work in progress (the iteration branch).
- **Revision.** An identified, immutable state of a line.
- **Release candidate (RC).** The revision of the integration line that `ART-ACCEPT` was produced for and that `G-RELEASE` approves.
- **Shared verification environment.** A place, defined by the Project Context, where the check suite runs independently of the role that wrote the change (for example CI). A project may have none.

**Definition and control**

- **Artifact.** A defined record that a phase produces and other phases consume (§2).
- **Baseline.** The version of an artifact approved at a human gate. A baselined artifact changes only through an amendment.
- **Amendment.** A controlled change to a baselined artifact. Three classes exist: scope, contract and plan (`FW-GEN-007`).
- **Scenario.** A situation in which a user type obtains an outcome, listed in `ART-PRODUCT` with an ID `SCN-nn`.
- **Success criterion (criterion).** A functional (`SC-F-nn`) or non-functional (`SC-N-nn`) condition the feature must satisfy, with a verification method and a pass condition. It corresponds to an *acceptance criterion* in `feature-development.mdc`.
- **Verification method.** One of: `automated-test` (an automated test in the project's suite), `command` (a named command or script with a stated expected output), `inspection` (a named artifact or output examined against a stated checklist), `demonstration` (a scripted walkthrough on a running build with captured evidence), `measurement` (a quantity measured by a stated procedure in a stated environment against a threshold), `real-target-check` (a check on the real target named in the criterion: real hardware, a real instance, real data).
- **Evidence.** The record that a verification was performed: method, result, location of the proof, revision, date and role.
- **Human gate (gate).** A transition that happens only on a recorded human approval (§4.7.1).
- **Human decision point.** A decision reserved to a human that is not a column transition (§4.7.2).
- **Waiver.** A human Decision to accept that a criterion, a done-when entry or a finding is not satisfied.
- **Question, Decision, Handoff.** The three entry types of `ART-JOURNAL`.
- **Provisional assumption.** The answer a role assumes while a non-blocking Question is open. It must be confirmed at the next human gate.
- **Response window.** The time a human is given to respond: `P-QUESTION-WINDOW` or `P-GATE-WINDOW`.
- **Park.** Return an item to TODO with its artifacts preserved. Possible only before `G-PLAN` is approved.
- **Pause.** Stop work on an item in place, by a human Decision, after `G-PLAN` is approved. The item keeps its column and gets the label `blocked`.
- **Abandon.** Close an item without releasing it (`AB-01`).

**Classification**

- **Complexity class.** `S`, `M` or `L`, determined by the objective triggers in §4.4.
- **User-facing.** A change is user-facing when it alters what an end user sees, hears or does in an interface: graphical, command-line, conversational, a notification or a generated document.
- **Security-sensitive surface.** Any of: (a) authentication; (b) authorisation or access control; (c) handling of sessions, credentials or secrets; (d) cryptography; (e) personal or regulated data; (f) payments or financial transactions; (g) parsing, deserialising or storing untrusted input, including file upload; (h) building commands, queries or code from input; (i) network exposure: a new endpoint, port or outbound call; (j) adding or upgrading a third-party dependency; (k) infrastructure, permission or security-relevant configuration changes; (l) logging or exporting data that may contain (c) or (e).
- **Security-sensitive.** An item or increment is security-sensitive when it touches at least one security-sensitive surface.

**External inputs** (not produced by this workflow)

- **Project Context.** What the project already has and imposes: its code, documentation, architecture records, rules and conventions, check suite, standing checks, release procedure, design patterns, priority scale and the values of the project parameters (§4.9). It is established when the harness is set up on a project (§6.4).
- **Human input.** Ideas, answers and decisions given by a human. It enters the workflow only through `ART-BRIEF` and `ART-JOURNAL`.

---

## 2. Artifact catalogue

### 2.1 Common rules

- **FW-ART-001** Every artifact MUST carry: its catalogue name, the item ID, a version, a status, the authoring role and the date of the version.
- **FW-ART-002** An artifact status MUST be one of: `draft` (being produced), `ready` (the exit criteria of its producing phase are met), `approved` (baselined at a human gate), `superseded` (replaced by a later version).
- **FW-ART-003** Every earlier version of an artifact MUST remain retrievable.
- **FW-ART-004** An artifact MUST be created and amended only by the role named as its owner in this catalogue. Any other role proposes a change through a Question or a review finding.
- **FW-ART-005** A baselined artifact MUST change only through an amendment (`FW-GEN-007`). An amendment creates a new version and references the Decision that approved it.
- **FW-ART-006** Every existing artifact of an item MUST be listed in the artifact index of `ART-ITEM` with its location, current version and status.
- **FW-ART-007** Artifacts are logical. A project MAY store several of them in one document (for example the feature plan of `feature-development.mdc`, which holds `ART-CRITERIA`, the contract of `ART-RFC`, `ART-PLAN` and the Decisions of `ART-JOURNAL`), provided each catalogue section can be located by name.
- **FW-ART-008** A section is *complete* when it satisfies the condition given for it below. A section that does not apply MUST say "none" or "not applicable" with a one-line reason; an empty section is incomplete.
- **FW-ART-009** The "Produced by" and "Consumed by" entries below name sub-phases where a column has some. A column (`FW-REF`, `FW-PROG`, `FW-REV`) consumes and produces what its sub-phases do.

### 2.2 Summary

| Artifact | Purpose in one line | Produced by | Owner | Terminal? |
|---|---|---|---|---|
| `ART-ITEM` Item Record | The item's state | `FW-TODO` | Human owner, then each phase owner for its fields | Yes, at Done |
| `ART-BRIEF` Feature Brief | The human's intent | `FW-TODO` | Human owner | No |
| `ART-JOURNAL` Item Journal | Questions, Decisions, Handoffs | `FW-TODO` | Every role, append-only | Yes, at Done |
| `ART-PRODUCT` Product Spec | What is built, for whom, within which scope | `FW-REF-PRODUCT` | Product manager | No |
| `ART-DESIGN` Design Spec | User-facing flows and states | `FW-REF-DESIGN` | Designer | No |
| `ART-CRITERIA` Success Criteria | The definition of done | `FW-REF-CRITERIA` | Product manager | No |
| `ART-RFC` RFC | Options, chosen approach, shared contract | `FW-REF-TECH` | Architect | No |
| `ART-PLAN` Increment Plan | Increments, dependencies, status | `FW-REF-PLAN` | Architect | No |
| `ART-TRACE` Traceability Matrix | Criterion to increments, tests and evidence | `FW-REF-PLAN` | Architect, Code writer and QA, each for its columns | No |
| `ART-CHANGE` Change Set | One increment's change and its description | `FW-PROG-IMPL` | Code writer | No |
| `ART-TEST` Test Report | Proof that the full bar passes on a revision | `FW-PROG-TEST` | Code writer | No |
| `ART-REVIEW` Review Report | Findings and verdict of one review | `FW-REV-CODE`, `FW-REV-SEC`, `FW-REV-QA` | The reviewing role | No |
| `ART-ACCEPT` Acceptance Report | Proof that the whole feature is releasable | `FW-REV-ACCEPT` | QA | No |
| `ART-CLOSURE` Closure Record | Release result, clean-up, follow-ups | `FW-REL`, or `AB-01` | Code writer, or the owner of the phase where the item was abandoned | Yes, at Done |

### 2.3 `ART-ITEM`: Item Record

**Purpose.** The single source of truth for the item's state: what a card on the board shows.

| Field | Complete when |
|---|---|
| `id` | Unique on the board and immutable |
| `title` | One line naming the feature |
| `type` | `feature` |
| `human owner` | One named human |
| `priority` | A value of the project's priority scale that orders the item against every other item in Input |
| `column` | One of the eight columns |
| `active sub-phases` | The sub-phases currently running, identical to the `phase:*` labels |
| `labels` | The labels currently set (§4.6) |
| `complexity class` | `S`, `M` or `L`, with `provisional` or `confirmed`, and the triggers of §4.4 evaluated true |
| `claims` | For each active sub-phase and each `in-progress` or `in-review` increment: the role and instance holding it |
| `artifact index` | For every existing artifact: location, current version, status |
| `open gate` | The gate or decision point awaiting a human, the date requested and the artifact versions submitted; or "none" |
| `increments` | Each increment's ID and status, identical to the status table of `ART-PLAN`; or "none" before `FW-REF-PLAN` |
| `links` | Related items: depends on, follow-up of, duplicate of; or "none" |
| `resolution` | In Done only: `released` or `abandoned`, with the date |

**Produced by** `FW-TODO`. **Consumed by** every phase. **Amendment.** Updated continuously: by the human owner (`title`, `priority`, `human owner`), by the owner of each phase for the fields its phase changes, and by the harness for derived fields (`column` under `FW-GEN-005`, `stale`). Each change of `column`, `active sub-phases` or increment status has a matching `ART-JOURNAL` entry (`FW-RES-006`). Immutable once in Done.

### 2.4 `ART-BRIEF`: Feature Brief

**Purpose.** The human's statement of intent. It is the root every later artifact traces back to.

| Section | Complete when |
|---|---|
| Intent | At least one sentence stating what is wanted. Required at creation |
| Problem | Names at least one affected user type or stakeholder, and the problem or opportunity |
| Desired outcome | States at least one outcome that an observer could see once the feature exists |
| Known constraints | Lists deadlines, compatibility, policy, budget or technology constraints; or "none known" |
| Dependencies | Lists the IDs of items this one depends on; or "none" |
| Out of scope (optional) | Lists what the human already excludes |
| References (optional) | Links, examples, related material |

The brief is **intake-complete** when Intent, Problem, Desired outcome, Known constraints and Dependencies are complete.

**Produced by** `FW-TODO`. **Consumed by** `FW-INPUT`, `FW-REF-PRODUCT`, `FW-REF-DESIGN`, `FW-REF-CRITERIA`, `FW-REF-TECH`. **Amendment.** Only by the human owner. An item created by an agent has a brief drafted by that agent, which the human owner completes or endorses before `G-INTAKE`. A change made after the item left TODO is recorded as a Decision, and the Product manager checks whether it requires a scope amendment.

### 2.5 `ART-JOURNAL`: Item Journal

**Purpose.** The append-only record of everything that must outlive a working session: what was asked, what was decided, and where each role left the work.

| Entry type | Required fields | Complete when |
|---|---|---|
| **Question** | `id` (`Q-nn`); asking role; addressee (a role or the human owner); phase; date; question; context (artifact and section references); options; recommended answer; `blocking` (yes or no); provisional assumption; status (`open`, `answered`, `withdrawn`, `rerouted`); answer, answered by, answer date | The question can be answered without reading anything other than the entry and the artifacts it references; at least two options are given, or "open question" is stated; a recommended answer is given; a provisional assumption is given when `blocking` is no |
| **Decision** | `id` (`D-nn`); date; decided by (a named human or a role); kind (`gate`, `amendment`, `waiver`, `deviation`, `class-change`, `dispute`, `park`, `pause`, `abandon`, `routing`, `other`); statement; rationale; artifacts and versions affected; related Question or finding IDs. For kind `gate`: the gate ID, the outcome and the exact artifact versions it covers | Every field is filled; a human Decision names the human and how the response was received |
| **Handoff** | Phase or increment; role and instance; date; reason (`exit`, `interruption`, `loop-back`); transition (from, to, and the `LB` ID when backward; or "none" for an interruption); work done; work remaining; location and revision of work in progress; known issues; next action. For reason `exit`: every exit criterion ID of the phase with its result and where to check it | Another instance of the role can state the next action from the entry and the artifacts alone |

**Produced by** `FW-TODO` (created); every phase appends. **Consumed by** every phase. **Amendment.** Append-only. The only fields ever updated are a Question's status and answer fields. A correction is a new entry referencing the one it corrects. Immutable once in Done.

### 2.6 `ART-PRODUCT`: Product Spec

**Purpose.** State what is to be built, for whom and within which boundaries, precisely enough that success criteria can be derived without guessing intent.

| Section | Complete when |
|---|---|
| Problem statement | Each affected user type is named with its current situation and the shortfall, consistently with `ART-BRIEF` |
| Goals and non-goals | Each goal references the part of `ART-BRIEF` (Desired outcome or Intent) it serves; non-goals has at least one entry or "none identified" |
| Scenarios | Each has an ID `SCN-nn`, a user type, a precondition, a trigger, an expected outcome and a `user-facing` flag; error and alternative scenarios are listed or "none" |
| Scope | An in-scope list in which each entry names the goal it serves, and an out-of-scope list with at least one entry or "none identified" |
| Dependencies and constraints | Other items, external systems, dates and constraints taken from `ART-BRIEF`; or "none" |
| Risks (M, L) | Each product risk with its consequence and a mitigation; or "none identified" |
| Assumptions | Each provisional assumption with its Question ID; or "none" |
| Classification | `user-facing` yes or no with the reason; provisional complexity class with the §4.4 triggers evaluated |

**Produced by** `FW-REF-PRODUCT`. **Consumed by** `FW-REF-DESIGN`, `FW-REF-CRITERIA`, `FW-REF-TECH`, `FW-REF-PLAN`, `FW-PROG-IMPL`, `FW-REV-QA`, `FW-REV-ACCEPT`. **Amendment.** Baselined at `G-SCOPE` (M, L) or `G-PLAN` (S). After baseline, amended only by the Product manager through a scope amendment (`D-AMEND-SCOPE`).

### 2.7 `ART-DESIGN`: Design Spec

**Purpose.** Define every user-facing flow, state and piece of content the feature adds or changes, so that implementation and QA do not have to invent user-facing behaviour. It exists only for user-facing items.

| Section | Complete when |
|---|---|
| Flows | Each has an ID `FLW-nn`, references at least one `SCN` ID and lists its steps |
| States | For each flow, each of these states is specified or marked "not applicable" with a reason: default, empty, in progress, success, error, unavailable or not permitted |
| Representations | Each specified state has a visual (mock-up, wireframe) or a structured textual description, and its expected behaviour |
| Content | The user-visible text of each state, or a reference to where it is defined |
| Patterns | Each new or changed interface element is marked "existing pattern" with a reference, or "new pattern" with a justification |
| Accessibility and internationalisation | Requirements are stated, or "project default applies" with a reference, or "not applicable" with a reason |
| Variants | The sizes, platforms, themes and languages each flow must support; or "project default applies" with a reference |

For class S, only the states that change in existing flows are required.

**Produced by** `FW-REF-DESIGN`. **Consumed by** `FW-REF-CRITERIA`, `FW-REF-TECH`, `FW-REF-PLAN`, `FW-PROG-IMPL`, `FW-REV-CODE`, `FW-REV-QA`, `FW-REV-ACCEPT`. **Amendment.** Baselined at `G-SCOPE` (M, L) or `G-PLAN` (S). After baseline, amended only by the Designer through a scope amendment (`D-AMEND-SCOPE`).

### 2.8 `ART-CRITERIA`: Success Criteria

**Purpose.** The complete and only definition of "done" for the feature: functional and non-functional criteria, each objectively verifiable.

| Section | Complete when |
|---|---|
| Functional criteria | Every in-scope scenario of `ART-PRODUCT` is referenced by at least one criterion `SC-F-nn` |
| Non-functional criteria | Each of these categories has at least one criterion `SC-N-nn` or "not applicable" with a reason: performance; reliability; security and privacy; accessibility; internationalisation; compatibility; observability; operability (deployment, configuration, rollback); data integrity and migration; maintainability |
| Classification | `security-sensitive` yes or no, with the security-sensitive surfaces (§1.6) matched |

Each criterion has these fields:

| Field | Complete when |
|---|---|
| `id` | `SC-F-nn` or `SC-N-nn`, unique in the item, never reused |
| Statement | Describes an observable behaviour or a measurable property. Words without a threshold ("fast", "intuitive", "robust") are not allowed |
| Source | At least one `SCN` ID, `FLW` ID, non-functional category or `ART-BRIEF` constraint |
| Priority | `must` or `should` |
| Verification method | One method from §1.6 |
| Pass condition | The observable result that counts as met. For `measurement`: a threshold with its unit and the environment |
| Verifiability | `confirmed` by QA, with the date |
| Status | `active`, `withdrawn` or `waived` (with the Decision ID) |

**Produced by** `FW-REF-CRITERIA`. **Consumed by** `FW-REF-TECH`, `FW-REF-PLAN`, `FW-PROG-IMPL`, `FW-PROG-TEST`, `FW-REV-CODE`, `FW-REV-SEC`, `FW-REV-QA`, `FW-REV-ACCEPT`, `FW-RFR`. **Amendment.** Baselined at `G-SCOPE` (M, L) or `G-PLAN` (S). After baseline, amended only by the Product manager through a scope amendment (`D-AMEND-SCOPE`). A criterion is never deleted: it becomes `withdrawn`.

### 2.9 `ART-RFC`: RFC

**Purpose.** Compare technical options, record the chosen approach and its trade-offs, and define the contract that increments build against so they can proceed in parallel.

| Section | Complete when |
|---|---|
| Context and constraints | Describes the current state of each part of the system the feature touches, and lists the constraints coming from `ART-BRIEF`, `ART-CRITERIA` and the Project Context |
| Options | At least two options (M, L) or at least one (S). Each has: a summary; for every `must` criterion, "met", "partially met" or "not met" with a reason; risks; relative effort; reversibility; effect on existing contracts |
| Recommendation | Names one option and gives a rationale that cites criterion IDs |
| Decision | The chosen option, the human who chose it, the date and the Decision ID. Filled at `G-PLAN` |
| Shared contract | Every interface, entity, data format, code and layout convention that more than one increment or any external consumer depends on, each defined precisely enough to implement both sides; or "none: single increment" |
| Criteria coverage | A table giving, for every `active` criterion, how the recommended option satisfies it |
| Impact analysis | For each of: data and migration; security and privacy; performance; operations and deployment; compatibility: the impact and how it is handled, or "none". When the item is security-sensitive, the security entry references the Security analyst's threat review |
| Test strategy | Which verification approach applies to which kind of criterion, and how an increment is verified before release (test build, mock, preview) |
| Rollout and rollback (M, L) | The release steps beyond trunk integration, the post-release verification checks and the rollback procedure; or "standard project release" with a reference |
| Deviations | Each deviation from a Project Context rule, with its justification; or "none" |

**Produced by** `FW-REF-TECH`. **Consumed by** `FW-REF-PLAN`, `FW-PROG-IMPL`, `FW-PROG-TEST`, `FW-REV-CODE`, `FW-REV-SEC`, `FW-REV-QA`, `FW-REV-ACCEPT`, `FW-REL`. **Amendment.** Baselined at `G-PLAN`. After baseline, amended only by the Architect through a contract amendment (`FW-GEN-007`); changing the chosen option requires `D-AMEND-OPTION`.

### 2.10 `ART-PLAN`: Increment Plan

**Purpose.** Split the feature into increments, order them, and track their status. Completing every increment satisfies every criterion.

| Section | Complete when |
|---|---|
| Increments | Each has: an ID `INC-nn`; a title; a scope (list of deliverables); dependencies (`INC` IDs or "none"); criteria covered (`SC` IDs) or the tag `enabling` with the increments it enables; done-when entries, each with a verification method; documentation to update or "none"; the labels `user-facing` and `security-sensitive` where they apply; the areas of the system expected to change; an estimated size in the unit of `P-INCREMENT-SIZE` |
| Dependency graph and critical path | The dependency graph has no cycle; the critical path is given as an ordered list of `INC` IDs; increments that can run in parallel are grouped |
| Status table | One row per increment: status, claim, change line identifier, `ART-CHANGE` reference, review round, date of last change |
| Integration rules | Integration policy (`human` or `delegated`; `human` unless a human sets `delegated`); the integration line identifier (filled when `FW-PROG` starts); how increments keep up with the integration line and the trunk; the pre-release verification method taken from `ART-RFC` |
| Amendment history | Each plan amendment with its Decision ID; or "none" |

For class S the plan has one increment; the dependency graph and critical path are "single increment".

**Produced by** `FW-REF-PLAN`. **Consumed by** `FW-PROG-IMPL`, `FW-PROG-TEST`, `FW-REV-CODE`, `FW-REV-SEC`, `FW-REV-QA`, `FW-REV-ACCEPT`, `FW-REL`. **Amendment.** Baselined at `G-PLAN`. The status table is living: the Code writer updates the rows of the increments it holds, and the role that integrates an increment sets `integrated`. Every other section is amended only by the Architect through a plan amendment (`FW-GEN-007`).

### 2.11 `ART-TRACE`: Traceability Matrix

**Purpose.** Link each criterion to the increments that deliver it, the tests that check it and the evidence that it is met. It is the acceptance checklist of the feature.

One row per criterion, including `withdrawn` and `waived` ones:

| Column | Complete when | Written by |
|---|---|---|
| Criterion | An `SC` ID present in `ART-CRITERIA` | Architect |
| Increments | At least one `INC` ID | Architect |
| Verified at | The `INC` ID at whose review the criterion can be verified, or `acceptance` when it needs the integrated whole | Architect |
| Tests | The identifiers of the automated tests covering the criterion; or "not applicable" when the verification method is not `automated-test` | Code writer |
| Evidence | Method, location of the proof, revision, date and role | QA |
| Status | `pending`, `met`, `not-met`, `waived` (with the Decision ID) or `withdrawn` | QA |

**Produced by** `FW-REF-PLAN` (first three columns). **Consumed by** `FW-PROG-TEST`, `FW-REV-QA`, `FW-REV-ACCEPT`, `FW-RFR`. **Amendment.** Living. `FW-PROG-TEST` fills Tests; `FW-REV-QA` and `FW-REV-ACCEPT` fill Evidence and Status. Rows are added or changed by the Architect when a scope or plan amendment is approved. Only QA sets `met` (`FW-TRC-005`).

### 2.12 `ART-CHANGE`: Change Set

**Purpose.** One increment's proposed change to the integration line, with the description a reviewer needs.

| Section | Complete when |
|---|---|
| Content | The code, tests, documentation and configuration changes exist on the change line, identified by the change line and its head revision |
| Change Description | States: the `INC` ID; what changed and why; the criteria and done-when entries addressed; the list of behaviours added or changed; the reference to `ART-TEST`; incidental changes with a reason, or "none"; deviations with their Decision IDs, or "none"; documentation updated, or "no change needed" with a reason; for a user-facing increment, before and after visuals or their description; scope entries not done with a reason, or "none" |
| Rework responses | From the second review round: for every finding of the previous round, `fixed` with the revision, or `disputed` with a reason |

**Produced by** `FW-PROG-IMPL`; `FW-PROG-TEST` adds tests to it. **Consumed by** `FW-PROG-TEST`, `FW-REV-CODE`, `FW-REV-SEC`, `FW-REV-QA`, `FW-REV-ACCEPT`. **Amendment.** Versioned by revision. Only the Code writer changes it, and only until it is integrated; it is immutable afterwards.

### 2.13 `ART-TEST`: Test Report

**Purpose.** Show that the increment's behaviour is covered by tests and that the full bar passes on a stated revision.

| Section | Complete when |
|---|---|
| Header | The `INC` ID, the change line and the head revision the report applies to |
| Tests added or changed | Each test identifier with the criterion, done-when entry or behaviour it covers |
| Check results | For each check of the check suite, each standing check and each `EXT-INCREMENT-BAR` step: the command or job, the environment (local or shared verification environment), the result, and the counts of passed, failed and skipped tests |
| Skipped, disabled or removed tests | Each with a reason and a Decision ID; or "none" |
| Behaviours not automatically testable | Each with the alternative verification; or "none" |
| Done-when status | Each done-when entry of the increment: "met" with a reference to its proof, or "not met" with a reason |

**Produced by** `FW-PROG-TEST`. **Consumed by** `FW-REV-CODE`, `FW-REV-SEC`, `FW-REV-QA`, `FW-REV-ACCEPT`. **Amendment.** Bound to one revision. A new head revision submitted to review gets a new report; earlier reports are kept.

### 2.14 `ART-REVIEW`: Review Report

**Purpose.** The findings and verdict of one review of one revision, from one perspective. One artifact type serves the three review sub-phases.

| Section | Complete when |
|---|---|
| Header | Kind (`code`, `security` or `qa`); the `INC` ID, or `feature` for the cumulative security review of `FW-REV-ACCEPT`; the revision reviewed; the round number; the reviewing role and instance; the date |
| Scope reviewed | "Full change set", or "delta since revision X" |
| Findings | Each has: an ID (`F-CODE-nn`, `F-SEC-nn`, `F-QA-nn`); a severity; a location; a description; the required action; the related criterion ID if any; a status (`open`, `resolved`, `withdrawn`, `follow-up` with the item ID, `risk-accepted` with the Decision ID). Or "no finding" |
| Kind section, `code` | For each of: scope conformance; conformance to the `ART-RFC` contract; conformance to Project Context rules; test adequacy (each behaviour added or changed has a test that fails when the behaviour is removed); documentation; design conformance (user-facing increments): "yes" or "no" with a reference to the proof |
| Kind section, `security` | The triage: each security-sensitive surface (§1.6) marked touched or not touched. For a full review: the threats considered against the security entry of `ART-RFC`; each new or upgraded third-party dependency with its assessment, or "none"; the result of each security criterion verified at this increment |
| Kind section, `qa` | The build and environment verified; for each done-when entry and each criterion verified at this increment: `met`, `not-met` or `deferred-to-acceptance`, with the evidence; for a user-facing increment, the result of each state of each affected flow; the regression scenarios run with their results |
| Verdict | `pass`, `changes-requested` or `not-reviewable` (the entry criteria were not actually met) |

**Severity scale.** `blocker`: the increment cannot be integrated as it stands (it breaks the build or existing behaviour, opens a security hole, or violates a `must` criterion). `major`: it must be fixed before integration (a defect, a contract deviation without a Decision, a changed behaviour without a test, a done-when entry not met). `minor`: it should be fixed and may be deferred as a follow-up with the reviewer's agreement. `note`: no action is required.

**Produced by** `FW-REV-CODE`, `FW-REV-SEC`, `FW-REV-QA`, and `FW-REV-ACCEPT` (cumulative security review). **Consumed by** `FW-PROG-IMPL` (rework), `FW-REV-CODE`, `FW-REV-SEC` and `FW-REV-QA` (later rounds of the same increment), `FW-REV` (integration), `FW-REV-ACCEPT`. **Amendment.** A report is immutable once issued, except the status of its findings, which only the reviewing role updates. A new round produces a new report.

### 2.15 `ART-ACCEPT`: Acceptance Report

**Purpose.** Show that the integrated whole meets every criterion and can be released. It is what the human owner reads at `G-RELEASE`.

| Section | Complete when |
|---|---|
| Release candidate | The integration line, the RC revision and the trunk revision it contains |
| Check results | The result of the check suite on the RC revision, with the environment |
| Criteria | The `ART-TRACE` version used; the count of criteria by status; every criterion with its status and a pointer to its evidence |
| Waivers | Each waiver with its Decision ID, and each waiver proposed for a `should` criterion that is not met; or "none" |
| Scope conformance | For each in-scope scenario of `ART-PRODUCT`: delivered "yes" or "no", confirmed by the Product manager; each "no" has a Decision ID |
| Increments | The final status of each increment; each `cancelled` one has a Decision ID |
| Deviations | Each deviation from `ART-RFC` or from Project Context rules with its Decision ID; or "none" |
| Open findings | Each finding with status `follow-up` and its item ID; or "none" |
| Security summary | The verdict of the cumulative security review, or "triage only: no security-sensitive surface touched" |
| Change summary | The user-visible changes, the operational changes and the migration steps; each list has entries or "none" |
| Extension results | The result of each `EXT-PRE-RELEASE` step; or "none registered" |
| Recommendation | `release` or `do-not-release`, with the reasons |

**Produced by** `FW-REV-ACCEPT`. **Consumed by** `FW-RFR`, `FW-REL`. **Amendment.** Bound to one RC revision and immutable once submitted to `G-RELEASE`. A new RC revision gets a new report.

### 2.16 `ART-CLOSURE`: Closure Record

**Purpose.** Record how the item ended: what was released or why it was abandoned, what was cleaned up, and what remains to do elsewhere.

| Section | Complete when |
|---|---|
| Resolution | `released` or `abandoned`, the date and the Decision ID |
| Release (resolution `released` only) | The RC revision; the trunk revision after integration; who executed the trunk integration; each `EXT-RELEASE` step with its result; each post-release verification check of `ART-RFC` with its result; whether a rollback occurred |
| Clean-up checklist | Each of these is "done", "not applicable", or "kept" with a Decision ID: change lines removed; integration line removed; shared or remote lines removed (needs a human confirmation); temporary environments and resources removed; temporary flags and configuration removed; claims released; labels cleared as `FW-LBL-004` requires |
| Follow-ups | The ID of the item created for each `follow-up` finding, each known limitation and each `should` criterion not met; or "none" |
| Outcome summary | Three to five lines: what was delivered compared with `ART-BRIEF`; for `abandoned`, the reason and what can be reused |

**Produced by** `FW-REL` (resolution `released`), or by the owner of the phase the item was in when abandoned (`AB-01`). **Consumed by** `FW-DONE`; its Follow-ups section is the origin of new items in `FW-TODO`. **Amendment.** None after Done. Terminal.

---

## 3. Phase specifications

Every column and sub-phase uses the same fourteen-field template. Three rules apply to every phase and are not repeated in each table:

- Questions are raised, routed and answered as §4.2 requires. The *Questions & escalation* field only lists what is specific to the phase.
- A phase starts with a claim recorded in `ART-ITEM` and ends with a Handoff in `ART-JOURNAL` (`FW-RES-002`).
- Every backward transition carries what `FW-GEN-006` and the register in §1.5 require.

**Sub-phases compared with the brainstorming.**

- One sub-phase is added: `FW-REV-ACCEPT` (feature acceptance). Reason: the three reviews validate one increment at a time. Nothing in the brainstorming list checks that the *integrated whole* meets every criterion, is up to date with the trunk and passes the check suite, which `feature-development.mdc` §5 requires before the final merge. For class S it merges into `FW-REV-QA`.
- No sub-phase is merged. Implementation and testing interleave in practice, but they produce different artifacts (`ART-CHANGE`, `ART-TEST`) and only the exit of `FW-PROG-TEST` opens review, so they stay separate.
- Documentation is not a sub-phase. It is part of each increment's full bar (`FW-PROG-IMPL-006`), as in `feature-development.mdc` §3.
- Product refinement is placed before design refinement, although the brainstorming lists design first: flows are derived from scenarios.

### 3.1 TODO

| Field | Content |
|---|---|
| **ID** | `FW-TODO` |
| **Goal** | Hold ideas and items that are not ready without consuming pipeline capacity, and guarantee that no item enters the pipeline unless a human decides it. |
| **Owner / participants** | Owner: human owner. Participants: any role MAY create an item (a follow-up, discovered work). The Product manager helps complete `ART-BRIEF` only when the human owner asks. |
| **Entry criteria** | Either (a) a new `ART-ITEM` exists with an `id`, a `title` and an `ART-BRIEF` whose Intent section is complete; or (b) the item arrives through `LB-01` or `LB-02` with the entry that explains why. |
| **Inputs** | Human input (the idea, the priority). Follow-ups listed in another item's `ART-CLOSURE`. For (b): the item's existing artifacts. |
| **Activities** | Capture the idea. Complete `ART-BRIEF` until it is intake-complete. Assign the human owner and the priority. Resolve the reasons recorded by `LB-01` or `LB-02`. Promote the item (`G-INTAKE`) or abandon it (`AB-01`). |
| **Outputs** | `ART-ITEM` (created), `ART-BRIEF` (created, amended), `ART-JOURNAL` (created). |
| **Exit criteria** | `FW-TODO-001` `ART-BRIEF` is intake-complete (§2.4).<br>`FW-TODO-002` `ART-ITEM` has a human owner and a priority.<br>`FW-TODO-003` Every dependency listed in `ART-BRIEF` is the ID of an existing item, or the section says "none".<br>`FW-TODO-004` For an item that arrived through `LB-01` or `LB-02`: each missing element named by that entry has a later `ART-JOURNAL` entry resolving or dismissing it.<br>`FW-TODO-005` A `G-INTAKE` Decision with outcome `promote`, made by the human owner, is recorded. |
| **Constraints** | `FW-TODO-101` No role other than the human owner promotes an item.<br>`FW-TODO-102` No artifact other than `ART-ITEM`, `ART-BRIEF` and `ART-JOURNAL` is created in this column.<br>`FW-TODO-103` An item created by an agent MUST name, in `ART-ITEM` links, the item or finding it originates from.<br>`FW-TODO-104` An item MAY stay in TODO without limit of time. |
| **Human gate** | Yes: `G-INTAKE`. The human owner approves that the item enters the pipeline now, with its priority. No response: the item stays in TODO; no reminder is sent and `stale` is not set. |
| **Questions & escalation** | To a human: clarification Questions about `ART-BRIEF`, and only when the human owner asked for help completing it. To agents: none. Nothing else happens while a Question is open. |
| **Failure & loop-back** | No backward transition: this is the first column. An item the human owner no longer wants is abandoned (`AB-01`). |
| **Parallelism** | Any number of items. No other phase depends on an item in TODO. |
| **Labels** | Receives `parked` (set by `LB-01` and `LB-02`). On promotion, clears `parked` and `stale`. `AB-01` sets `abandoned`. |

### 3.2 Input

| Field | Content |
|---|---|
| **ID** | `FW-INPUT` |
| **Goal** | Hold the items a human committed to the pipeline, in priority order, and guarantee that the next item picked up is the highest-priority one with an intake-complete brief. |
| **Owner / participants** | Owner: Product manager (pick-up and intake check). Participant: human owner (orders priorities, may withdraw the item). |
| **Entry criteria** | `FW-TODO-001` to `FW-TODO-005` are met. |
| **Inputs** | `ART-ITEM`, `ART-BRIEF`. |
| **Activities** | Keep the items ordered by priority. Mark `blocked` an item with a dependency that is not in Done. At pick-up: run the intake check, claim `FW-REF-PRODUCT`, move the item to In Refinement. |
| **Outputs** | `ART-ITEM` (claim, column, labels), `ART-JOURNAL` (Handoff). |
| **Exit criteria** | `FW-INPUT-001` The intake check passes: `FW-TODO-001`, `FW-TODO-002` and `FW-TODO-003` hold at pick-up time.<br>`FW-INPUT-002` No other item in Input without the label `blocked` has a higher priority, or a human Decision designates this item.<br>`FW-INPUT-003` The Product manager's claim on `FW-REF-PRODUCT` is recorded in `ART-ITEM`. |
| **Constraints** | `FW-INPUT-101` No artifact other than `ART-ITEM` and `ART-JOURNAL` is created or changed in this column.<br>`FW-INPUT-102` No role other than the human owner changes a priority.<br>`FW-INPUT-103` An item with a dependency that is not in Done MUST NOT be picked up unless a human Decision allows it. |
| **Human gate** | None. The human owner MAY reorder, withdraw (`LB-01`) or abandon (`AB-01`) the item at any time. |
| **Questions & escalation** | None. A deficient brief is not questioned here: it goes back through `LB-01` with the list of what is missing. |
| **Failure & loop-back** | `LB-01` to TODO. |
| **Parallelism** | Any number of items wait. The pick-up rate depends on refinement capacity, which the harness defines (§6.4). In Refinement depends on this phase. |
| **Labels** | Sets `blocked` when a dependency is not in Done; clears it when every dependency is in Done. `LB-01` sets `parked`. |

### 3.3 In Refinement

| Field | Content |
|---|---|
| **ID** | `FW-REF` |
| **Goal** | Turn an intake-complete brief into an approved definition of what will be built (`ART-PRODUCT`, `ART-DESIGN`, `ART-CRITERIA`) and how (`ART-RFC`, `ART-PLAN`), such that implementation starts with no open blocking question. |
| **Owner / participants** | Owner: the Product manager until `G-SCOPE` is approved (for class S, until `FW-REF-CRITERIA` exits), then the Architect until `G-PLAN` is approved. Participants: Designer, QA, Security analyst, Code writer, Doc writer, human owner. |
| **Entry criteria** | `FW-INPUT-001` to `FW-INPUT-003` are met; or the item arrives through `LB-10`, `LB-14` or `LB-16` with a Decision naming the target sub-phase. |
| **Inputs** | `ART-ITEM`, `ART-BRIEF`, `ART-JOURNAL`, Project Context, human input. On re-entry: every existing artifact. |
| **Activities** | Run the five sub-phases (§3.3.1 to §3.3.5). Submit `G-SCOPE` (M, L). Run the `EXT-REFINEMENT` steps, then submit `G-PLAN`. On each approval, set the approved artifact versions to `approved`. On re-entry: restart at the sub-phase named by the Decision, then re-check the exit criteria of every later sub-phase against the changed inputs. |
| **Outputs** | `ART-PRODUCT`, `ART-DESIGN`, `ART-CRITERIA`, `ART-RFC`, `ART-PLAN`, `ART-TRACE`, all `approved`; `ART-ITEM` (complexity class `confirmed`). |
| **Exit criteria** | `FW-REF-001` Each of the five sub-phases has a Handoff of reason `exit`, or a Decision recording that it is skipped under `FW-CPX-004`.<br>`FW-REF-002` (M, L) A `G-SCOPE` Decision `approve` covers the current versions of `ART-PRODUCT`, `ART-CRITERIA` and, when it exists, `ART-DESIGN`; or a human Decision waives `G-SCOPE` (`FW-CPX-005`).<br>`FW-REF-003` No Question of the item is both `open` and `blocking`.<br>`FW-REF-004` A `G-PLAN` Decision `approve` by the human owner names the versions of `ART-PRODUCT`, `ART-DESIGN` (when it exists), `ART-CRITERIA`, `ART-RFC`, `ART-PLAN` and `ART-TRACE`, the chosen option, the integration policy and the complexity class.<br>`FW-REF-005` Each artifact named in that Decision has status `approved` at the named version, and the Decision section of `ART-RFC` is filled.<br>`FW-REF-006` Every provisional assumption of the item is confirmed or rejected in the `G-PLAN` Decision.<br>`FW-REF-007` Every blocking `EXT-REFINEMENT` step succeeded before `G-PLAN` was requested. |
| **Constraints** | `FW-REF-101` No `ART-CHANGE` is created in this column.<br>`FW-REF-102` A sub-phase MAY start on `draft` inputs, and MUST NOT exit before its inputs have the status its exit criteria require (`FW-GEN-004`).<br>`FW-REF-103` After a re-entry, `G-PLAN` MUST be passed again; `G-SCOPE` MUST be passed again when `ART-PRODUCT`, `ART-DESIGN` or `ART-CRITERIA` changed and the class is M or L. |
| **Human gate** | Two gates.<br>`G-SCOPE` (M, L), submitted by the Product manager once `FW-REF-PRODUCT`, `FW-REF-DESIGN` and `FW-REF-CRITERIA` have exited. The human owner approves the stated versions of `ART-PRODUCT`, `ART-DESIGN` and `ART-CRITERIA`, the classifications (`user-facing`, `security-sensitive`, provisional class) and the provisional assumptions listed.<br>`G-PLAN`, submitted by the Architect once `FW-REF-TECH` and `FW-REF-PLAN` have exited. The human owner approves what `FW-REF-004` lists, chooses the option of `ART-RFC`, sets the integration policy, and confirms or rejects each provisional assumption.<br>No response, either gate: the item waits with `needs:human-approval`; `stale` is set after `P-GATE-WINDOW`; nothing is approved by default. While `G-SCOPE` is pending, `FW-REF-TECH` MAY run and MUST NOT exit. |
| **Questions & escalation** | See each sub-phase. A scope change wanted by any role after `G-SCOPE` is a scope amendment and goes to the human owner (`D-AMEND-SCOPE`). |
| **Failure & loop-back** | `LB-02` to TODO. `AB-01` to Done. Inside the column: `LB-03` to `LB-09`. |
| **Parallelism** | `FW-REF-DESIGN` and `FW-REF-CRITERIA` run concurrently once the scenarios exist. `FW-REF-TECH` MAY start once `ART-PRODUCT` is `ready`. `FW-REF-PLAN` starts once `ART-RFC` is `ready`. In Progress depends on this column. |
| **Labels** | Sets `phase:product`, `phase:design`, `phase:criteria`, `phase:tech`, `phase:plan` (through the sub-phases), `complexity:*`, `user-facing`, `security-sensitive`, `needs:human-approval` (gates). Clears every `phase:*` label and `needs:human-approval` when `G-PLAN` is approved. |

#### 3.3.1 Product refinement

| Field | Content |
|---|---|
| **ID** | `FW-REF-PRODUCT` |
| **Goal** | Produce an `ART-PRODUCT` that states the problem, the users, the scenarios and the scope boundaries precisely enough that criteria can be derived without guessing the human's intent. |
| **Owner / participants** | Owner: Product manager. Participants: human owner (answers), Designer and Architect (consulted on user-facing and feasibility concerns). |
| **Entry criteria** | The item is in In Refinement; `ART-BRIEF` is intake-complete; the Product manager holds the claim. On re-entry (`LB-03`, `LB-04`, `LB-06`, `LB-09`, `LB-10`, `LB-14`, `LB-16`): the entry naming what to change exists. |
| **Inputs** | `ART-BRIEF`, `ART-JOURNAL`, Project Context, human input. On re-entry: the current `ART-PRODUCT`. |
| **Activities** | Restate the problem per user type. Derive goals, non-goals and scenarios. Set the scope boundaries. List dependencies, constraints and risks. Classify the item as user-facing or not. Estimate the provisional complexity class. Search the board for overlapping open items. Raise Questions. |
| **Outputs** | `ART-PRODUCT` (`ready`); `ART-ITEM` (provisional class, labels, links). |
| **Exit criteria** | `FW-REF-PRODUCT-001` Every section of `ART-PRODUCT` required for the item's class is complete (§2.6).<br>`FW-REF-PRODUCT-002` Every in-scope entry serves at least one goal, and every goal references `ART-BRIEF`.<br>`FW-REF-PRODUCT-003` The `user-facing` classification and the provisional complexity class, with the §4.4 triggers evaluated, are recorded in `ART-PRODUCT` and `ART-ITEM`.<br>`FW-REF-PRODUCT-004` No Question whose answer belongs in `ART-PRODUCT` is both `open` and `blocking`.<br>`FW-REF-PRODUCT-005` Every open non-blocking Question about `ART-PRODUCT` has its provisional assumption listed in the Assumptions section.<br>`FW-REF-PRODUCT-006` The Handoff states the overlapping open items found, each also recorded in `ART-ITEM` links, or "none found".<br>`FW-REF-PRODUCT-007` `ART-PRODUCT` has status `ready`. |
| **Constraints** | `FW-REF-PRODUCT-101` `ART-PRODUCT` MUST NOT prescribe a technical solution; it names a technology only when `ART-BRIEF` imposes it.<br>`FW-REF-PRODUCT-102` The in-scope list MUST NOT contain an entry that no goal traceable to `ART-BRIEF` needs, unless a human Decision adds it.<br>`FW-REF-PRODUCT-103` The Product manager MUST NOT edit `ART-BRIEF`. |
| **Human gate** | None in this sub-phase. Its output is approved at `G-SCOPE` (M, L) or `G-PLAN` (S). |
| **Questions & escalation** | To the human owner: intent, priorities between goals, scope boundaries. To the Architect: feasibility. To the Designer: user-facing concerns. While waiting: work continues on the sections the answer does not affect. |
| **Failure & loop-back** | `LB-02` to TODO when the brief cannot be made specific (the conditions are in the register). It carries the draft `ART-PRODUCT` and the open Questions. |
| **Parallelism** | `FW-REF-DESIGN` and `FW-REF-CRITERIA` MAY start as soon as the Scenarios section is complete. Every other refinement sub-phase depends on this one. |
| **Labels** | Sets `phase:product`, `complexity:*`, `user-facing`. Clears `phase:product` on exit. |

#### 3.3.2 Design refinement

| Field | Content |
|---|---|
| **ID** | `FW-REF-DESIGN` |
| **Goal** | Produce an `ART-DESIGN` that defines every user-facing flow, state and content the feature adds or changes, so that neither implementation nor QA has to invent user-facing behaviour. |
| **Owner / participants** | Owner: Designer. Participants: Product manager (scenarios), Architect (feasibility), human owner (answers). |
| **Entry criteria** | `ART-PRODUCT` classifies the item as user-facing and its Scenarios section is complete; the Designer holds the claim. When the item is not user-facing, the sub-phase is skipped and the Product manager records the Decision (`FW-CPX-004`). On re-entry (`LB-05`, `LB-06`): the entry naming what to change exists. |
| **Inputs** | `ART-PRODUCT`, `ART-BRIEF`, Project Context (existing design patterns), human input. |
| **Activities** | Map each user-facing scenario to flows. Specify the states of each flow and represent them. Write or reference the content. Mark each element as an existing or a new pattern. State the accessibility, internationalisation and variant requirements. Ask the Architect to confirm feasibility. |
| **Outputs** | `ART-DESIGN` (`ready`). |
| **Exit criteria** | `FW-REF-DESIGN-001` Every section of `ART-DESIGN` required for the item's class is complete (§2.7).<br>`FW-REF-DESIGN-002` Every scenario flagged user-facing in `ART-PRODUCT` is referenced by at least one flow, and every flow references at least one scenario.<br>`FW-REF-DESIGN-003` A Question from the Designer to the Architect about the feasibility of the current `ART-DESIGN` version is `answered`, and every objection in the answer is resolved in that version.<br>`FW-REF-DESIGN-004` No Question whose answer belongs in `ART-DESIGN` is both `open` and `blocking`.<br>`FW-REF-DESIGN-005` `ART-PRODUCT` is `ready` and `ART-DESIGN` names the `ART-PRODUCT` version it is based on.<br>`FW-REF-DESIGN-006` `ART-DESIGN` has status `ready`. |
| **Constraints** | `FW-REF-DESIGN-101` `ART-DESIGN` MUST NOT introduce a scenario, goal or scope entry that `ART-PRODUCT` lacks; the Designer uses `LB-03`.<br>`FW-REF-DESIGN-102` `ART-DESIGN` MUST NOT prescribe an implementation technology.<br>`FW-REF-DESIGN-103` Where a pattern of the Project Context covers the need, it MUST be used; a new pattern needs a written justification. |
| **Human gate** | None in this sub-phase. Its output is approved at `G-SCOPE` (M, L) or `G-PLAN` (S). |
| **Questions & escalation** | To the Product manager: scenario meaning and priority. To the Architect: feasibility and cost of a flow. To the human owner: a choice between designs that the scenarios do not settle. While waiting: work continues on the other flows. |
| **Failure & loop-back** | `LB-03` to `FW-REF-PRODUCT`. |
| **Parallelism** | Runs concurrently with `FW-REF-CRITERIA`. `FW-REF-CRITERIA` cannot exit before this sub-phase is `ready` or skipped (`FW-REF-CRITERIA-006`). |
| **Labels** | Sets `phase:design`. Clears it on exit. |

#### 3.3.3 Success criteria definition

| Field | Content |
|---|---|
| **ID** | `FW-REF-CRITERIA` |
| **Goal** | Produce an `ART-CRITERIA` in which every functional and non-functional criterion is objectively verifiable by a named method. These criteria become the only definition of done for the feature. |
| **Owner / participants** | Owner: Product manager. Participants: QA (confirms that each criterion is verifiable), Architect (feasibility of non-functional thresholds), Designer, Security analyst (security and privacy criteria), human owner (answers). |
| **Entry criteria** | The Scenarios section of `ART-PRODUCT` is complete; the Product manager holds the claim. On re-entry (`LB-06`, `LB-07`): the entry naming what to change exists. |
| **Inputs** | `ART-PRODUCT`, `ART-DESIGN` (when it exists), `ART-BRIEF`, Project Context (existing non-functional baselines), human input. |
| **Activities** | Derive functional criteria from each in-scope scenario. Go through each non-functional category. Give each criterion a verification method, a pass condition and a priority. Have QA confirm verifiability. Classify the item as security-sensitive or not, and have the Security analyst confirm the security and privacy criteria when it is. |
| **Outputs** | `ART-CRITERIA` (`ready`); `ART-ITEM` (label `security-sensitive`). |
| **Exit criteria** | `FW-REF-CRITERIA-001` Every section of `ART-CRITERIA` and every field of every criterion is complete (§2.8).<br>`FW-REF-CRITERIA-002` Every in-scope scenario is referenced by at least one functional criterion, and every criterion has at least one source.<br>`FW-REF-CRITERIA-003` Every non-functional category has at least one criterion or "not applicable" with a reason.<br>`FW-REF-CRITERIA-004` QA has set Verifiability to `confirmed` on every `active` criterion.<br>`FW-REF-CRITERIA-005` The `security-sensitive` classification is recorded with the surfaces matched; when it is "yes", a Question to the Security analyst about the security and privacy criteria is `answered` and every objection is resolved.<br>`FW-REF-CRITERIA-006` `ART-PRODUCT` is `ready`, and `ART-DESIGN` is `ready` or skipped by a Decision.<br>`FW-REF-CRITERIA-007` No Question whose answer belongs in `ART-CRITERIA` is both `open` and `blocking`.<br>`FW-REF-CRITERIA-008` At least one criterion has priority `must`.<br>`FW-REF-CRITERIA-009` `ART-CRITERIA` has status `ready`. |
| **Constraints** | `FW-REF-CRITERIA-101` A criterion MUST NOT prescribe an implementation.<br>`FW-REF-CRITERIA-102` A pass condition MUST NOT depend on a person's opinion: a `demonstration` or `inspection` criterion states the expected observation or the checklist.<br>`FW-REF-CRITERIA-103` A criterion without a source in `ART-PRODUCT`, `ART-DESIGN`, a non-functional category or `ART-BRIEF` MUST NOT be added; a new need goes through `LB-04`. |
| **Human gate** | None in this sub-phase. `G-SCOPE` follows it for classes M and L (§3.3). |
| **Questions & escalation** | To QA: how a criterion can be verified. To the Architect: whether a threshold is reachable. To the human owner: thresholds and priorities that the brief does not settle (for example a response-time target). While waiting: work continues on the other criteria. |
| **Failure & loop-back** | `LB-04` to `FW-REF-PRODUCT`. `LB-05` to `FW-REF-DESIGN`. After `G-SCOPE`: `LB-06` brings the item back here. |
| **Parallelism** | Runs concurrently with `FW-REF-DESIGN`. `FW-REF-TECH` MAY start on a `draft` of `ART-CRITERIA` and cannot exit before it is approved or, for class S, `ready` (`FW-REF-TECH-002`). |
| **Labels** | Sets `phase:criteria`, `security-sensitive`. Clears `phase:criteria` on exit. `G-SCOPE` sets and clears `needs:human-approval`. |

#### 3.3.4 Technical refinement (RFC)

| Field | Content |
|---|---|
| **ID** | `FW-REF-TECH` |
| **Goal** | Produce an `ART-RFC` that compares options with their trade-offs and risks, recommends one that meets every `must` criterion, and defines the shared contract that increments build against. |
| **Owner / participants** | Owner: Architect. Participants: Security analyst (threat review, mandatory when the item is security-sensitive), Code writer (implementation feasibility), QA (test strategy), Designer and Product manager (answers), human owner (answers; chooses the option at `G-PLAN`). |
| **Entry criteria** | `ART-PRODUCT` is `ready`; `ART-CRITERIA` exists at least as `draft`; the Architect holds the claim. On re-entry (`LB-08`, `LB-09`, `LB-10`): the entry naming what to change exists. |
| **Inputs** | `ART-PRODUCT`, `ART-DESIGN` (when it exists), `ART-CRITERIA`, `ART-BRIEF` (constraints), Project Context (architecture, rules, existing contracts), human input. |
| **Activities** | Analyse the parts of the system the feature touches. Build the options and assess each against every `must` criterion. Recommend one. Define the shared contract. Analyse the impacts. Outline the test strategy, and the rollout and rollback (M, L). List the deviations from Project Context rules. Obtain the threat review when the item is security-sensitive. Code MAY be written to evaluate an option; it is throwaway. |
| **Outputs** | `ART-RFC` (`ready`). |
| **Exit criteria** | `FW-REF-TECH-001` Every section of `ART-RFC` required for the item's class is complete (§2.9), except Decision.<br>`FW-REF-TECH-002` `ART-CRITERIA`, `ART-PRODUCT` and `ART-DESIGN` (when it exists) are `approved` (M, L) or `ready` (S), and `ART-RFC` names the versions it is based on.<br>`FW-REF-TECH-003` The Criteria coverage section lists every `active` criterion, and the recommended option is "met" for every `must` criterion.<br>`FW-REF-TECH-004` When the item is security-sensitive: a Question to the Security analyst requesting a threat review of the current `ART-RFC` version is `answered`, and every objection in the answer is resolved in that version.<br>`FW-REF-TECH-005` No Question whose answer belongs in `ART-RFC` is both `open` and `blocking`.<br>`FW-REF-TECH-006` `ART-RFC` has status `ready`. |
| **Constraints** | `FW-REF-TECH-101` The Architect MUST NOT change `ART-PRODUCT`, `ART-DESIGN` or `ART-CRITERIA`; a criterion that cannot be met goes through `LB-07`.<br>`FW-REF-TECH-102` Code written to evaluate an option MUST NOT be placed on an integration line or a change line of the item.<br>`FW-REF-TECH-103` An option that needs a tool, service or dependency absent from the Project Context MUST state it in its risks.<br>`FW-REF-TECH-104` The recommended option MUST meet every `must` criterion. |
| **Human gate** | None in this sub-phase. The option is chosen and `ART-RFC` approved at `G-PLAN`. |
| **Questions & escalation** | To the Product manager: the meaning or priority of a criterion. To the Designer: the cost of a flow. To the Security analyst: threats. To the human owner: a constraint the Project Context does not settle, and an early choice between options when the Architect judges that the breakdown differs per option (asked as a blocking Question before `FW-REF-PLAN` starts). While waiting: work continues on the other options and sections. |
| **Failure & loop-back** | `LB-07` to `FW-REF-CRITERIA`. `LB-09` brings the item back here from `G-PLAN`. `LB-02` to TODO. |
| **Parallelism** | MAY start while `FW-REF-DESIGN` and `FW-REF-CRITERIA` run. `FW-REF-PLAN` depends on it. |
| **Labels** | Sets `phase:tech`. Clears it on exit. |

#### 3.3.5 Increment breakdown and critical path

| Field | Content |
|---|---|
| **ID** | `FW-REF-PLAN` |
| **Goal** | Produce an `ART-PLAN` that splits the feature into independently reviewable increments with their dependencies and critical path, and an `ART-TRACE` showing that completing every increment satisfies every criterion. |
| **Owner / participants** | Owner: Architect. Participants: Code writer (sizing), QA (where each criterion can be verified), Product manager (ordering by value), Doc writer (documentation each increment updates). |
| **Entry criteria** | `ART-RFC` is `ready`; the Architect holds the claim. On re-entry (`LB-09`): the entry naming what to change exists. |
| **Inputs** | `ART-RFC` (recommended option, shared contract, test strategy), `ART-CRITERIA`, `ART-PRODUCT`, `ART-DESIGN` (when it exists), Project Context. |
| **Activities** | Split the recommended option into increments. Give each its scope, dependencies, criteria covered, done-when entries, documentation and estimated size. Assign each element of the shared contract to one increment. Build the dependency graph, the critical path and the parallel groups. Fill the first three columns of `ART-TRACE`. Write the integration rules. Re-evaluate the complexity class. |
| **Outputs** | `ART-PLAN` (`ready`), `ART-TRACE` (`ready`), `ART-ITEM` (class re-evaluated, increments). |
| **Exit criteria** | `FW-REF-PLAN-001` Every section of `ART-PLAN` is complete (§2.10).<br>`FW-REF-PLAN-002` Every increment has an estimated size within `P-INCREMENT-SIZE`, or a written justification for exceeding it.<br>`FW-REF-PLAN-003` The dependency graph has no cycle, and every dependency is the ID of an increment of the plan.<br>`FW-REF-PLAN-004` `ART-TRACE` has one row per criterion of `ART-CRITERIA`, with Increments and Verified at filled for every `active` criterion.<br>`FW-REF-PLAN-005` Every increment appears in at least one row of `ART-TRACE` or is tagged `enabling`.<br>`FW-REF-PLAN-006` Every element of the Shared contract of `ART-RFC` is named in the scope of exactly one increment.<br>`FW-REF-PLAN-007` The complexity class is re-evaluated with the §4.4 triggers and the actual number of increments, and recorded in `ART-ITEM`.<br>`FW-REF-PLAN-008` No Question whose answer belongs in `ART-PLAN` is both `open` and `blocking`.<br>`FW-REF-PLAN-009` `ART-PLAN` and `ART-TRACE` have status `ready`. |
| **Constraints** | `FW-REF-PLAN-101` No increment contains scope that is absent from `ART-PRODUCT`, `ART-CRITERIA` and `ART-RFC`.<br>`FW-REF-PLAN-102` Each increment MUST be integrable alone: with only its dependencies integrated, the integration line passes the check suite.<br>`FW-REF-PLAN-103` The integration policy is `human` unless a human Decision sets `delegated`. |
| **Human gate** | None in this sub-phase. `G-PLAN` follows it (§3.3). |
| **Questions & escalation** | To the Code writer: size and order. To QA: the earliest increment at which a criterion can be verified. To the Product manager: which increments carry the most value. To the human owner: none specific. While waiting: work continues on the other increments. |
| **Failure & loop-back** | `LB-08` to `FW-REF-TECH`. `LB-09` brings the item back here from `G-PLAN`. |
| **Parallelism** | Nothing runs concurrently on the item. In Progress depends on it through `G-PLAN`. |
| **Labels** | Sets `phase:plan`; updates `complexity:*`; sets `user-facing` and `security-sensitive` on the increments concerned. Clears `phase:plan` on exit. `G-PLAN` sets and clears `needs:human-approval`. |

### 3.4 In Progress

| Field | Content |
|---|---|
| **ID** | `FW-PROG` |
| **Goal** | Implement and test every increment of the approved plan to the full bar, each on its own change line, with nothing reaching the trunk. |
| **Owner / participants** | Owner: Code writer (increments). Participants: Architect (plan and contract amendments), Doc writer, Designer, Product manager, QA (answers), human owner (decision points). |
| **Entry criteria** | `FW-REF-001` to `FW-REF-006` are met; or the item arrives through `LB-13`, `LB-15` or `LB-19` with a plan amendment naming the increments added or reopened. An increment arrives through `LB-12` with its `ART-REVIEW` reports. |
| **Inputs** | `ART-PLAN`, `ART-RFC`, `ART-CRITERIA`, `ART-DESIGN` (when it exists), `ART-PRODUCT`, `ART-TRACE`, `ART-JOURNAL`, Project Context. |
| **Activities** | (M, L) Create the integration line from the trunk and record it in `ART-PLAN`. For each increment whose dependencies are `integrated`: run `FW-PROG-IMPL` then `FW-PROG-TEST`. Keep the integration line up to date with the trunk, and the open change lines up to date with the integration line. Process plan and contract amendments. |
| **Outputs** | Per increment: `ART-CHANGE`, `ART-TEST`. `ART-PLAN` (status table, amendments), `ART-TRACE` (Tests column). |
| **Exit criteria** | `FW-PROG-001` (M, L) The integration line exists, was created from the trunk revision current at that time, and its identifier is recorded in `ART-PLAN`. When the project stores artifacts in the repository, the approved refinement artifacts are its first revision.<br>`FW-PROG-002` No increment has status `planned` or `in-progress`.<br>`FW-PROG-003` Every plan or contract amendment proposed in this column has a Decision approving or rejecting it. |
| **Constraints** | `FW-PROG-101` Nothing is integrated into the trunk in this column.<br>`FW-PROG-102` An increment MUST NOT start before each of its dependencies is `integrated`.<br>`FW-PROG-103` At most one claim exists per increment.<br>`FW-PROG-104` Work found outside an increment's scope MUST become a proposed plan amendment (a new increment or done-when entry), and MUST NOT be added silently.<br>`FW-PROG-105` Bringing the integration line up to date with the trunk MUST be conflict-free and leave the check suite passing; otherwise the resolution is made as an increment added by a plan amendment.<br>`FW-PROG-106` Baselined artifacts change only through an amendment (`FW-GEN-007`). |
| **Human gate** | None to work in this column. Decision points that can arise: `D-AMEND-SCOPE`, `D-AMEND-OPTION`, `D-WAIVER`, `D-PAUSE`. No response: the increments that need the decision wait, the others continue. |
| **Questions & escalation** | See the sub-phases. |
| **Failure & loop-back** | `LB-10` to In Refinement: the Decision names the increments paused (label `blocked`) and those invalidated. `AB-01` to Done. |
| **Parallelism** | Increments with no dependency between them run concurrently, each on its own change line. Increments of the same item can be in In Review at the same time. The item's column is derived (`FW-GEN-005`). |
| **Labels** | Sets `phase:impl`, `phase:test` (through the sub-phases), `blocked` (paused increments). Receives `rework` from `LB-12`. |

#### 3.4.1 Implementation

| Field | Content |
|---|---|
| **ID** | `FW-PROG-IMPL` |
| **Goal** | Produce an `ART-CHANGE` that implements exactly the increment's scope and conforms to the contract of `ART-RFC`, to `ART-DESIGN` and to the Project Context rules. |
| **Owner / participants** | Owner: Code writer. Participants: Doc writer (documentation of the increment), Architect (contract questions, deviations), Designer (user-facing questions), Product manager (behaviour questions). |
| **Entry criteria** | The increment is `planned`, each of its dependencies is `integrated`, it has no claim and no `blocked` label. Or the increment arrives through `LB-12` with label `rework`, or through `LB-11`. |
| **Inputs** | The increment's entry in `ART-PLAN`; `ART-RFC`; `ART-DESIGN` (when it exists); `ART-CRITERIA`; `ART-PRODUCT`; Project Context. On rework: every `ART-REVIEW` of the previous round. |
| **Activities** | Claim the increment in the status table of `ART-PLAN`. Create the change line from the head of the integration line. Implement the scope. Update the documentation listed for the increment. Keep the change line up to date with the integration line. Record deviations. Propose plan amendments for discovered work. On rework: respond to every finding. Write the Change Description. |
| **Outputs** | `ART-CHANGE`; `ART-PLAN` (status row `in-progress`, change line). |
| **Exit criteria** | `FW-PROG-IMPL-001` The status row of the increment shows `in-progress`, the claim and the change line identifier, and this update is the first revision of the change line.<br>`FW-PROG-IMPL-002` The head revision of the change line contains the head revision of the integration line.<br>`FW-PROG-IMPL-003` Every scope entry of the increment is implemented, or listed as not done in the Change Description with a reason and a proposed plan amendment.<br>`FW-PROG-IMPL-004` Every changed part of the system is attributable to a scope entry of the increment, or listed under incidental changes with a reason.<br>`FW-PROG-IMPL-005` The build and the static checks of the check suite pass on the head revision.<br>`FW-PROG-IMPL-006` Each document listed for the increment in `ART-PLAN` is updated in the same change set, or marked "no change needed" with a reason.<br>`FW-PROG-IMPL-007` Every deviation from the `ART-RFC` contract or from a Project Context rule has a Decision by the Architect, or the Change Description says "none".<br>`FW-PROG-IMPL-008` On rework: every finding of the previous round has a response, `fixed` with the revision or `disputed` with a reason.<br>`FW-PROG-IMPL-009` The Change Description is complete (§2.12). |
| **Constraints** | `FW-PROG-IMPL-101` The change line MUST target the integration line, never the trunk. For class S, the change line is the release candidate and reaches the trunk only through `FW-REL`.<br>`FW-PROG-IMPL-102` The Code writer MUST NOT change the shared contract; it proposes a contract amendment to the Architect.<br>`FW-PROG-IMPL-103` The Code writer MUST NOT change a baselined artifact.<br>`FW-PROG-IMPL-104` No secret or credential is added to the change set. |
| **Human gate** | None. |
| **Questions & escalation** | To the Product manager: expected behaviour that `ART-PRODUCT` and `ART-CRITERIA` do not settle. To the Architect: the contract and deviations. To the Designer: a state or content that `ART-DESIGN` does not define. To the human owner: only through the owning role, when that role cannot answer from the artifacts (`FW-QST-003`). While waiting: work continues on the scope entries the answer does not affect; if none remains, the Code writer writes a Handoff of reason `interruption` and keeps the claim. |
| **Failure & loop-back** | The increment cannot be implemented as planned: the Code writer proposes a plan or contract amendment to the Architect; the increment gets `blocked` until the Decision. When the chosen option or the scope is invalidated: `LB-10`. |
| **Parallelism** | Runs concurrently for increments with no dependency between them. Interleaves with `FW-PROG-TEST` of the same increment: tests MAY be written before or with the code. |
| **Labels** | Sets `phase:impl`. Clears it when `FW-PROG-TEST` exits. Sets `blocked` while an amendment the increment needs is undecided. |

#### 3.4.2 Testing

| Field | Content |
|---|---|
| **ID** | `FW-PROG-TEST` |
| **Goal** | Produce an `ART-TEST` showing, on one stated revision, that the increment's new and changed behaviour is covered by tests and that the full bar passes. |
| **Owner / participants** | Owner: Code writer. Participants: QA (consulted on test design and on what will be verified in review). |
| **Entry criteria** | An `ART-CHANGE` exists for the increment and the Code writer holds the claim. |
| **Inputs** | `ART-CHANGE`; the increment's done-when entries in `ART-PLAN`; `ART-CRITERIA`; `ART-TRACE`; `ART-RFC` (test strategy); Project Context (check suite, standing checks). |
| **Activities** | Write or adjust automated tests for every behaviour added or changed. Run the check suite, the standing checks and the `EXT-INCREMENT-BAR` steps, locally and then in the shared verification environment. Fill the Tests column of `ART-TRACE`. Check each done-when entry. Write `ART-TEST`. Hand the increment to review. |
| **Outputs** | `ART-TEST`; `ART-CHANGE` (tests); `ART-TRACE` (Tests column); `ART-PLAN` (status row `in-review`). |
| **Exit criteria** | `FW-PROG-TEST-001` Every criterion mapped to this increment whose verification method is `automated-test` has at least one test identifier in `ART-TRACE`, or the plan assigns that test to a later increment.<br>`FW-PROG-TEST-002` Every behaviour listed as added or changed in the Change Description has at least one test in `ART-TEST`, or an entry under "Behaviours not automatically testable" with the alternative verification.<br>`FW-PROG-TEST-003` The check suite, every standing check and every blocking `EXT-INCREMENT-BAR` step pass on the head revision of the change line, locally and, where the project has one, in the shared verification environment; `ART-TEST` records the revision, the commands or jobs and the results.<br>`FW-PROG-TEST-004` No test present on the integration line is skipped, disabled or removed, unless it is listed in `ART-TEST` with a reason and a Decision by the Architect.<br>`FW-PROG-TEST-005` Every done-when entry of the increment is "met" with a reference to its proof, or "not met" with a human waiver (`D-WAIVER`).<br>`FW-PROG-TEST-006` `ART-TEST` is complete (§2.13) and names the head revision of the change line.<br>`FW-PROG-TEST-007` `FW-PROG-IMPL-001` to `FW-PROG-IMPL-009` hold on that revision.<br>`FW-PROG-TEST-008` The status row of the increment shows `in-review`. |
| **Constraints** | `FW-PROG-TEST-101` An increment MUST NOT be handed to review while any check fails.<br>`FW-PROG-TEST-102` The Code writer MUST NOT set a criterion to `met` in `ART-TRACE` (`FW-TRC-005`).<br>`FW-PROG-TEST-103` A check MUST NOT be made to pass by weakening it (a lowered threshold, a removed assertion, an exclusion) without a Decision by the Architect. |
| **Human gate** | None. `D-WAIVER` when a done-when entry cannot be met. |
| **Questions & escalation** | To QA: how to cover a behaviour, and what counts as proof for a done-when entry. To the Product manager: a criterion whose pass condition is ambiguous. To the Architect: a test that the contract makes impossible. While waiting: the other tests are written and run. |
| **Failure & loop-back** | `LB-11` to `FW-PROG-IMPL`. A check that cannot pass because the plan or the contract is wrong follows *Failure & loop-back* of `FW-PROG-IMPL`. |
| **Parallelism** | Interleaves with `FW-PROG-IMPL` of the same increment; runs concurrently across independent increments. In Review depends on it. |
| **Labels** | Sets `phase:test`. On exit clears `phase:impl`, `phase:test` and `rework`. |

### 3.5 In Review

| Field | Content |
|---|---|
| **ID** | `FW-REV` |
| **Goal** | Guarantee that no increment is integrated without independent `pass` verdicts from the code, security and QA perspectives on the same revision, and that no feature becomes a release candidate before the integrated whole is accepted. |
| **Owner / participants** | Owner: the Code reviewer, the Security analyst and QA, each for its sub-phase; QA for `FW-REV-ACCEPT` and the column exit. Participants: Code writer (integrates increments, answers), Architect, Product manager, Designer, Doc writer, human owner (`G-INTEGRATE`). |
| **Entry criteria** | For an increment: `FW-PROG-TEST-001` to `FW-PROG-TEST-008` are met. For the item re-entering through `LB-17`: the Handoff naming the conflict or the failing checks exists. |
| **Inputs** | `ART-CHANGE`, `ART-TEST`, `ART-PLAN`, `ART-RFC`, `ART-CRITERIA`, `ART-DESIGN` (when it exists), `ART-PRODUCT`, `ART-TRACE`, Project Context, earlier `ART-REVIEW` reports. |
| **Activities** | Per increment: run `FW-REV-CODE`, `FW-REV-SEC` and `FW-REV-QA` concurrently on the same head revision, and any `EXT-REVIEW` step. When the three verdicts are `pass`: satisfy `G-INTEGRATE`, integrate the increment into the integration line (Code writer), run the check suite on the result, set the increment to `integrated`. When every increment is `integrated` or `cancelled`: run `FW-REV-ACCEPT`. |
| **Outputs** | Per increment and round: three `ART-REVIEW` reports. `ART-PLAN` (status `integrated`), `ART-TRACE` (Evidence, Status), `ART-ACCEPT`. |
| **Exit criteria** | Per increment:<br>`FW-REV-001` Three `ART-REVIEW` reports of kinds `code`, `security` and `qa`, each with verdict `pass`, exist for the same revision of the change line, and every blocking `EXT-REVIEW` step passed on it.<br>`FW-REV-002` That revision contains the head of the integration line. If bringing it up to date after the verdicts added revisions, that update was conflict-free and the check suite passed on the result; otherwise the reviews were repeated on the delta.<br>`FW-REV-003` (M, L) `G-INTEGRATE` is satisfied: the integration policy is `delegated`, or a human Decision `approve` names this increment and revision.<br>`FW-REV-004` (M, L) The increment is integrated, the check suite passes on the resulting revision of the integration line, and the status row shows `integrated` with that revision.<br>For the item:<br>`FW-REV-005` `FW-REV-ACCEPT-001` to `FW-REV-ACCEPT-008` are met.<br>For class S, `FW-REV-003` and `FW-REV-004` do not apply: the single increment stays `in-review` until the trunk integration of `FW-REL`. |
| **Constraints** | `FW-REV-101` The three reviews of a round MUST review the same head revision; a verdict applies only to the revision its report names.<br>`FW-REV-102` A reviewing instance MUST NOT have authored any part of the change set it reviews (`FW-GEN-008`).<br>`FW-REV-103` A reviewing role MUST NOT modify `ART-CHANGE`.<br>`FW-REV-104` An increment goes back through `LB-12` only once every review of the round has issued its report, except on a `not-reviewable` verdict, which sends it back at once.<br>`FW-REV-105` After rework, each review MUST issue a verdict on the new head revision; it MAY limit its work to the delta since the revision of its last report and MUST say so in Scope reviewed.<br>`FW-REV-106` After `P-REWORK-LIMIT` rounds without three `pass` verdicts, the increment MUST NOT start another round before a human Decision (`D-DISPUTE`). |
| **Human gate** | `G-INTEGRATE` (M, L), per increment, only when the integration policy is `human`. The human owner approves integrating the named revision of the increment into the integration line, on the three `pass` reports. No response: the increment waits with `needs:human-approval`; `stale` after `P-GATE-WINDOW`; the increments that depend on it stay `planned`; the others continue. |
| **Questions & escalation** | A disagreement between the Code writer and a reviewer on a finding: one exchange in `ART-JOURNAL`; then the Architect arbitrates technical findings, and the Product manager findings about expected behaviour; then the human owner (`D-DISPUTE`). |
| **Failure & loop-back** | `LB-12` to `FW-PROG-IMPL` (increment). `LB-13` to In Progress (item). `LB-14` to In Refinement. `AB-01` to Done. |
| **Parallelism** | The three review sub-phases run concurrently on an increment. Several increments can be in review at once. `FW-REV-ACCEPT` runs once per release candidate, after every increment is `integrated` or `cancelled`. |
| **Labels** | Sets `phase:review-code`, `phase:review-security`, `phase:review-qa`, `phase:acceptance` (through the sub-phases), `needs:human-approval` (`G-INTEGRATE`), `rework` (on `LB-12`). Clears each `phase:*` label when its report is issued, and `needs:human-approval` on the Decision. |

#### 3.5.1 Code review

| Field | Content |
|---|---|
| **ID** | `FW-REV-CODE` |
| **Goal** | Establish independently that the change set is correct, stays within the increment's scope, conforms to the contract of `ART-RFC` and to the Project Context rules, and is tested and documented as the full bar requires. |
| **Owner / participants** | Owner: Code reviewer. Participants: Code writer (answers, fixes), Architect (arbitrates contract and architecture findings), Designer (design conformance questions). |
| **Entry criteria** | The increment is `in-review`; `ART-TEST` names the head revision and reports every check passed; the Code reviewer holds the claim and did not author the change set. |
| **Inputs** | `ART-CHANGE`, `ART-TEST`, the increment's entry in `ART-PLAN`, `ART-RFC`, `ART-CRITERIA`, `ART-DESIGN` (when it exists), Project Context, earlier `ART-REVIEW` reports of the increment. |
| **Activities** | Read the change set. Check correctness, scope, contract, rules, test adequacy, documentation and, for a user-facing increment, design conformance. Record findings with severity. Fill the `code` section. Issue the verdict. |
| **Outputs** | `ART-REVIEW` of kind `code`. |
| **Exit criteria** | `FW-REV-CODE-001` An `ART-REVIEW` of kind `code` exists for the head revision with every section complete (§2.14).<br>`FW-REV-CODE-002` The verdict is `pass` only if: no finding of severity `blocker` or `major`, of this or an earlier round, has status `open`; every `minor` finding is `resolved`, `withdrawn` or `follow-up` with an item ID; every line of the `code` section is "yes".<br>`FW-REV-CODE-003` Every finding states a location and a required action. |
| **Constraints** | `FW-REV-CODE-101` In the first round the verdict MUST rest on the full change set, not on the Change Description alone.<br>`FW-REV-CODE-102` A defect that exists on the integration line independently of the increment MUST be recorded as a new item in TODO and MUST NOT block the increment, unless the increment makes it worse.<br>`FW-REV-CODE-103` The Code reviewer MUST NOT ask for scope that the increment's entry in `ART-PLAN` does not contain; it proposes a plan amendment. |
| **Human gate** | None. |
| **Questions & escalation** | To the Code writer: the intent of a change. To the Architect: whether a construct conforms to the contract or a deviation is acceptable. Disputes follow `FW-REV`. While waiting: the review of the other parts continues; the verdict is not issued. |
| **Failure & loop-back** | `LB-12` to `FW-PROG-IMPL` on `changes-requested` or `not-reviewable`. |
| **Parallelism** | Concurrent with `FW-REV-SEC` and `FW-REV-QA`. Integration depends on its verdict. |
| **Labels** | Sets `phase:review-code`; clears it when the report is issued. Sets `rework` on `changes-requested` or `not-reviewable`. |

#### 3.5.2 Security review

| Field | Content |
|---|---|
| **ID** | `FW-REV-SEC` |
| **Goal** | Establish independently that the increment introduces no security or privacy risk that a human has not accepted. |
| **Owner / participants** | Owner: Security analyst. Participants: Code writer (answers, fixes), Architect (security impact of the design), human owner (risk acceptance). |
| **Entry criteria** | The increment is `in-review`; `ART-TEST` names the head revision and reports every check passed; the Security analyst holds the claim and did not author the change set. |
| **Inputs** | `ART-CHANGE`, `ART-TEST`, the increment's entry in `ART-PLAN`, `ART-RFC` (impact analysis, threat review), `ART-CRITERIA` (security and privacy criteria), Project Context (security rules, designated test environments), earlier `ART-REVIEW` reports. |
| **Activities** | Triage: mark each security-sensitive surface as touched or not by the change set. When at least one is touched, or the increment is labelled `security-sensitive`: full review (threats against the security entry of `ART-RFC`, handling of input, access control, secrets, data exposure, new or upgraded dependencies, configuration) and verification of the security criteria verified at this increment. Record findings. Issue the verdict. |
| **Outputs** | `ART-REVIEW` of kind `security`. `ART-ITEM` and `ART-PLAN` (label `security-sensitive`, when the triage adds it). |
| **Exit criteria** | `FW-REV-SEC-001` An `ART-REVIEW` of kind `security` exists for the head revision, with every section complete and the triage covering every surface (a) to (l) of §1.6.<br>`FW-REV-SEC-002` A full review is recorded when the triage marks at least one surface touched or the increment is labelled `security-sensitive`; otherwise the report says "triage only".<br>`FW-REV-SEC-003` The verdict is `pass` only if no finding of severity `blocker` or `major`, of this or an earlier round, has status `open`; a finding has status `risk-accepted` only with a human Decision (`D-WAIVER`).<br>`FW-REV-SEC-004` Every security criterion whose Verified at is this increment has a result in the report.<br>`FW-REV-SEC-005` When the triage marks a surface touched on an increment not labelled `security-sensitive`, the label is set on the increment and the item, and the complexity class is re-evaluated (`FW-CPX-003`). |
| **Constraints** | `FW-REV-SEC-101` Active security testing MUST run only in environments the Project Context designates for it.<br>`FW-REV-SEC-102` No role other than a human accepts a security risk.<br>`FW-REV-SEC-103` The triage MUST be done on every increment of every class; it is never skipped. |
| **Human gate** | None. `D-WAIVER` when a security finding is to be accepted as a risk. No response: the finding stays `open` and the verdict cannot be `pass`. |
| **Questions & escalation** | To the Code writer: how data and input flow through a change. To the Architect: the intended trust boundaries. To the human owner: risk acceptance only. While waiting: the review of the other parts continues; the verdict is not issued. |
| **Failure & loop-back** | `LB-12` to `FW-PROG-IMPL` on `changes-requested` or `not-reviewable`. A finding that the approved option itself is unsafe: the Security analyst proposes a contract amendment to the Architect; when the option is invalidated, `LB-10`. |
| **Parallelism** | Concurrent with `FW-REV-CODE` and `FW-REV-QA`. Integration depends on its verdict. |
| **Labels** | Sets `phase:review-security`; clears it when the report is issued. Sets `security-sensitive` (`FW-REV-SEC-005`) and `rework`. |

#### 3.5.3 Quality assurance

| Field | Content |
|---|---|
| **ID** | `FW-REV-QA` |
| **Goal** | Establish independently, by running the increment, that its done-when entries and the criteria verified at it are met, and that neighbouring behaviour is not regressed. |
| **Owner / participants** | Owner: QA. Participants: Code writer (answers, fixes), Product manager (expected behaviour), Designer (expected states). |
| **Entry criteria** | The increment is `in-review`; `ART-TEST` names the head revision and reports every check passed; a build of the head revision runs in an environment the Project Context designates for verification, by the pre-release verification method of `ART-RFC`; QA holds the claim and did not author the change set. |
| **Inputs** | `ART-CHANGE`, `ART-TEST`, the increment's entry in `ART-PLAN`, `ART-TRACE`, `ART-CRITERIA`, `ART-DESIGN` (when it exists), `ART-PRODUCT` (scenarios), `ART-RFC` (test strategy), earlier `ART-REVIEW` reports. |
| **Activities** | Execute the verification method of each done-when entry and of each criterion verified at this increment. For a user-facing increment: check each state of each affected flow, in each variant `ART-DESIGN` lists, and capture evidence. Run the scenarios adjacent to the change as regression checks. Record evidence and status in `ART-TRACE`. Record findings. Issue the verdict. |
| **Outputs** | `ART-REVIEW` of kind `qa`; `ART-TRACE` (Evidence, Status). For class S: `ART-ACCEPT` (see `FW-REV-ACCEPT`). |
| **Exit criteria** | `FW-REV-QA-001` An `ART-REVIEW` of kind `qa` exists for the head revision with every section complete (§2.14).<br>`FW-REV-QA-002` Every done-when entry of the increment and every criterion whose Verified at is this increment has a result with evidence obtained on a build of the head revision.<br>`FW-REV-QA-003` The verdict is `pass` only if: each of those results is `met`, or `deferred-to-acceptance` for a criterion that `ART-TRACE` maps to several increments; and no finding of severity `blocker` or `major`, of this or an earlier round, has status `open`.<br>`FW-REV-QA-004` For a user-facing increment: every state of every affected flow of `ART-DESIGN`, in every listed variant, has a result with captured evidence.<br>`FW-REV-QA-005` `ART-TRACE` Evidence and Status are updated for every criterion verified at this increment. |
| **Constraints** | `FW-REV-QA-101` Evidence MUST come from running or observing the build; reading the code or `ART-TEST` is not evidence.<br>`FW-REV-QA-102` QA MUST NOT relax or reinterpret a pass condition; an ambiguous criterion is a Question to the Product manager, and changing it is a scope amendment.<br>`FW-REV-QA-103` A defect that exists independently of the increment MUST be recorded as a new item in TODO and MUST NOT block the increment, unless the increment makes it worse. |
| **Human gate** | None. `D-AMEND-SCOPE` when a criterion turns out to be wrong; `D-WAIVER` when a criterion or done-when entry is to be accepted as not met. |
| **Questions & escalation** | To the Product manager: expected behaviour and the meaning of a pass condition. To the Designer: the expected appearance or content of a state. To the Code writer: how to put the build in a given state. While waiting: the other verifications continue; the verdict is not issued. |
| **Failure & loop-back** | `LB-12` to `FW-PROG-IMPL` on `changes-requested` or `not-reviewable` (including a build that does not run). `LB-14` to In Refinement when a criterion is wrong and the human owner decides so. |
| **Parallelism** | Concurrent with `FW-REV-CODE` and `FW-REV-SEC`. Integration depends on its verdict. |
| **Labels** | Sets `phase:review-qa`; clears it when the report is issued. Sets `rework`. |

#### 3.5.4 Feature acceptance

| Field | Content |
|---|---|
| **ID** | `FW-REV-ACCEPT` |
| **Goal** | Produce an `ART-ACCEPT` showing that one identified release candidate, up to date with the trunk, meets every criterion or carries a human waiver for it. |
| **Owner / participants** | Owner: QA. Participants: Code writer (brings the integration line up to date with the trunk), Security analyst (cumulative review when the item is security-sensitive), Product manager (scope conformance), Architect (deviations), Doc writer (change summary, documentation completeness). |
| **Entry criteria** | Every increment is `integrated` or `cancelled`; no plan amendment is undecided; QA holds the claim. For class S: the single increment has the three `pass` verdicts of `FW-REV-001`. |
| **Inputs** | `ART-TRACE`, `ART-CRITERIA`, `ART-PLAN`, `ART-PRODUCT`, `ART-DESIGN` (when it exists), `ART-RFC`, every `ART-CHANGE`, `ART-TEST` and `ART-REVIEW` of the item, `ART-JOURNAL` (waivers, deviations), Project Context. |
| **Activities** | Bring the integration line up to date with the trunk and run the check suite on the result. Verify every criterion whose Verified at is `acceptance`. Re-verify the evidence that `FW-TRC-007` invalidates. When the item is security-sensitive: cumulative security review of the integration line against the trunk. Confirm scope conformance. Compile waivers, deviations, follow-ups and the change summary. Run the `EXT-PRE-RELEASE` steps. Write `ART-ACCEPT`. Submit `G-RELEASE`. |
| **Outputs** | `ART-ACCEPT`; `ART-TRACE` (final); an `ART-REVIEW` of kind `security` for `feature` when the item is security-sensitive. |
| **Exit criteria** | `FW-REV-ACCEPT-001` The RC revision contains the head of the trunk as of the date of `ART-ACCEPT`.<br>`FW-REV-ACCEPT-002` The check suite passes on the RC revision in the shared verification environment, or locally when the project has none.<br>`FW-REV-ACCEPT-003` Every row of `ART-TRACE` for a `must` criterion has status `met`, `withdrawn`, or `waived` by a `D-WAIVER` Decision recorded before this exit. Every row for a `should` criterion has one of those statuses, or is `not-met` and listed in `ART-ACCEPT` as a waiver proposed to the human owner at `G-RELEASE`. No row is `pending`.<br>`FW-REV-ACCEPT-004` Every `met` row has evidence that is valid for the RC revision (`FW-TRC-007`).<br>`FW-REV-ACCEPT-005` Every increment is `integrated` or `cancelled`, and no finding of any `ART-REVIEW` of the item has status `open`.<br>`FW-REV-ACCEPT-006` When the item is security-sensitive: an `ART-REVIEW` of kind `security` for `feature` has verdict `pass` on the RC revision.<br>`FW-REV-ACCEPT-007` Every blocking `EXT-PRE-RELEASE` step has succeeded.<br>`FW-REV-ACCEPT-008` `ART-ACCEPT` is complete (§2.15), its recommendation is `release`, and the `G-RELEASE` request is issued. |
| **Constraints** | `FW-REV-ACCEPT-101` QA MUST NOT set a criterion to `met` without evidence valid for the RC revision.<br>`FW-REV-ACCEPT-102` Any change to the integration line after the RC revision voids `ART-ACCEPT`; a new one is produced for the new revision.<br>`FW-REV-ACCEPT-103` A criterion that fails MUST NOT be reworded to pass; changing it is a scope amendment (`D-AMEND-SCOPE`). |
| **Human gate** | None in this sub-phase. `D-WAIVER` for a `must` criterion. Its output is submitted to `G-RELEASE` (§3.6). |
| **Questions & escalation** | To the Product manager: whether a scenario counts as delivered. To the Architect: whether a deviation is covered by a Decision. To the human owner: waivers only. While waiting: the other verifications continue; `ART-ACCEPT` is not issued. |
| **Failure & loop-back** | `LB-13` to In Progress. `LB-14` to In Refinement. The item re-enters here through `LB-17`. |
| **Parallelism** | Nothing else runs on the item. For class S, it is performed by QA in the same pass as `FW-REV-QA`; its exit criteria still apply, reading "integration line" as "change line". |
| **Labels** | Sets `phase:acceptance`; clears it on exit. On exit sets `needs:human-approval` (`G-RELEASE`). Sets `waiver` when a waiver is recorded. |

### 3.6 Ready for Release

| Field | Content |
|---|---|
| **ID** | `FW-RFR` |
| **Goal** | Obtain an informed human decision to release one identified release candidate. |
| **Owner / participants** | Owner: human owner. Participants: QA (answers about `ART-ACCEPT`), Product manager and Architect (answers about scope and design). |
| **Entry criteria** | `FW-REV-ACCEPT-001` to `FW-REV-ACCEPT-008` are met. The item re-enters through `LB-18` with the Decision revoking the approval. |
| **Inputs** | `ART-ACCEPT`, `ART-TRACE`, `ART-CRITERIA`, `ART-JOURNAL` (waivers, Decisions). |
| **Activities** | Wait for the human owner. Answer the human owner's questions in `ART-JOURNAL`. Record the Decision. On `approve`, QA sets each proposed waiver to `waived` in `ART-TRACE` with the Decision ID. |
| **Outputs** | A `G-RELEASE` Decision in `ART-JOURNAL`; `ART-ITEM` (open gate, column); `ART-TRACE` (status `waived` for accepted proposals). |
| **Exit criteria** | `FW-RFR-001` A `G-RELEASE` Decision `approve`, made by the human owner, names the RC revision and the `ART-ACCEPT` version.<br>`FW-RFR-002` The RC revision named is the head of the integration line. |
| **Constraints** | `FW-RFR-101` The integration line MUST NOT change while the item is in this column.<br>`FW-RFR-102` Only the human owner approves; no delay, reminder count or rule approves in their place.<br>`FW-RFR-103` `ART-ACCEPT` is not edited in this column; information the human owner asks for is given in `ART-JOURNAL`. |
| **Human gate** | Yes: `G-RELEASE`. The human owner approves releasing the RC revision as `ART-ACCEPT` describes it, including each waiver, each `should` criterion not met, each follow-up and each deviation listed. Outcomes: `approve`; `request-changes` (`LB-15`, `LB-16`); `abandon` (`AB-01`); `pause` (`D-PAUSE`). No response: the item stays here with `needs:human-approval`; `stale` after `P-GATE-WINDOW`; nothing is released. |
| **Questions & escalation** | Questions come from the human owner to the roles; a role answers before any new work (`FW-QST-006`). Roles raise no Question here. |
| **Failure & loop-back** | `LB-15` to In Progress. `LB-16` to In Refinement. `AB-01` to Done. |
| **Parallelism** | Other items are unaffected. In Release depends on this phase. |
| **Labels** | Holds `needs:human-approval` from entry; clears it and `stale` on the Decision. Sets `waiver` when the approval accepts a proposed waiver. Sets `blocked` on `pause`. |

### 3.7 In Release

| Field | Content |
|---|---|
| **ID** | `FW-REL` |
| **Goal** | Bring the approved release candidate into the trunk, release it by the project's procedure, verify it, and leave nothing behind. |
| **Owner / participants** | Owner: Code writer. Participants: human owner (executes the trunk integration by default; confirmations), Doc writer (release material through `EXT-RELEASE`), QA (post-release verification). |
| **Entry criteria** | `FW-RFR-001` and `FW-RFR-002` are met. |
| **Inputs** | `ART-ACCEPT`, `ART-RFC` (rollout and rollback), `ART-PLAN`, `ART-JOURNAL` (`G-RELEASE` Decision), Project Context (release procedure). |
| **Activities** | 1. Check that the RC contains the head of the trunk; if not, bring it up to date: when that is conflict-free and the check suite passes, record the new revision and continue; otherwise `LB-17`.<br>2. Trunk integration, executed as `P-TRUNK-EXECUTOR` says (`D-TRUNK`).<br>3. The project's release procedure and the `EXT-RELEASE` steps.<br>4. The post-release verification checks of `ART-RFC` (QA).<br>5. Clean-up, with a human confirmation before removing a shared or remote line (`D-CLEANUP`).<br>6. Creation of the follow-up items in TODO.<br>7. `ART-CLOSURE`. |
| **Outputs** | `ART-CLOSURE`; `ART-PLAN` (class S: status `integrated`); `ART-ITEM`; new items in TODO (follow-ups). |
| **Exit criteria** | `FW-REL-001` The trunk contains the RC, and `ART-CLOSURE` records the resulting trunk revision.<br>`FW-REL-002` Every step of the project's release procedure and every `EXT-RELEASE` step has a recorded result: `done`, or `failed` with a human Decision accepting it.<br>`FW-REL-003` Every post-release verification check listed in `ART-RFC` has result `pass` with evidence, or `ART-RFC` lists none.<br>`FW-REL-004` Every entry of the clean-up checklist is "done", "not applicable" or "kept" with a Decision ID.<br>`FW-REL-005` An item exists in TODO for each `follow-up` finding, each known limitation of `ART-ACCEPT` and each `should` criterion not met.<br>`FW-REL-006` `ART-CLOSURE` is complete (§2.16) with resolution `released`. |
| **Constraints** | `FW-REL-101` Nothing is integrated into the trunk without the `G-RELEASE` Decision `approve` for that RC revision, or for its conflict-free update made in activity 1.<br>`FW-REL-102` The trunk integration is executed by a human, unless `P-TRUNK-EXECUTOR` is `harness-on-approval`.<br>`FW-REL-103` No role removes a shared or remote line without a human confirmation.<br>`FW-REL-104` No history of the trunk or of a shared line is rewritten or overwritten by force.<br>`FW-REL-105` After the trunk integration, the item cannot be abandoned or returned to Ready for Release. |
| **Human gate** | No new gate: `G-RELEASE` covers the release. Decision points: `D-TRUNK` (execute the trunk integration), `D-CLEANUP` (confirm removing shared lines), `D-ROLLBACK` (after a failed post-release verification). No response: the item waits with `needs:human-approval`; `stale` after `P-GATE-WINDOW`; nothing is integrated, removed or rolled back by default. |
| **Questions & escalation** | To the human owner: anything the release procedure leaves to a human (timing, announcement). To the Architect: a rollout step that fails. While waiting: the steps that do not depend on the answer continue. |
| **Failure & loop-back** | `LB-17` to `FW-REV-ACCEPT`. `LB-18` to Ready for Release. `LB-19` to In Progress. When post-release verification fails and the human owner keeps the release (`D-ROLLBACK`: no rollback), the defect becomes a new item (§6.2) and this item continues to Done. |
| **Parallelism** | Activities 3 to 6 MAY run concurrently after activity 2. Done depends on this phase. |
| **Labels** | Sets `phase:release`; clears it on exit. Sets `needs:human-approval` at each decision point and clears it on the Decision. |

### 3.8 Done

| Field | Content |
|---|---|
| **ID** | `FW-DONE` |
| **Goal** | Hold closed items with a complete and immutable record. |
| **Owner / participants** | Owner: human owner. Participants: none. |
| **Entry criteria** | Resolution `released`: `FW-REL-001` to `FW-REL-006` are met. Resolution `abandoned` (`AB-01`): a human Decision of kind `abandon` exists, and the owner of the phase the item was in has written an `ART-CLOSURE` with resolution `abandoned` whose clean-up checklist is complete. |
| **Inputs** | `ART-CLOSURE`, `ART-ITEM`, `ART-JOURNAL`. |
| **Activities** | Set the resolution and its date. Close or withdraw the open Questions. Release the claims. Clear the labels. Freeze the artifacts. |
| **Outputs** | `ART-ITEM` (final). Every artifact of the item becomes terminal. |
| **Exit criteria** | None: Done is terminal. The item is closed when:<br>`FW-DONE-001` `ART-ITEM` has a resolution and its date.<br>`FW-DONE-002` The labels are as `FW-LBL-004` requires.<br>`FW-DONE-003` No claim remains on the item or its increments.<br>`FW-DONE-004` No Question of the item has status `open`. |
| **Constraints** | `FW-DONE-101` An item never leaves Done. Further work is a new item whose `ART-ITEM` links name this one.<br>`FW-DONE-102` No artifact of the item changes after `FW-DONE-001` to `FW-DONE-004` are met. |
| **Human gate** | None. The decisions that lead here are `G-RELEASE` and `D-ABANDON`. |
| **Questions & escalation** | None. |
| **Failure & loop-back** | None. A defect or a change request after closure is a new item (§6.2). |
| **Parallelism** | Not applicable. |
| **Labels** | Clears every `phase:*`, `needs:*`, `blocked`, `rework`, `stale`, `parked` and `assumption:pending` label. Keeps `complexity:*`, `user-facing`, `security-sensitive`, `waiver`, `abandoned`. |

---

## 4. Cross-cutting requirements

### 4.1 Transitions and change control

- **FW-GEN-001** An item MUST be in exactly one column. The only allowed transitions are those of the diagrams in §1.4 and the register in §1.5; the harness MUST reject any other.
- **FW-GEN-002** A forward transition MUST NOT happen until every exit criterion of the phase being left is met, or is covered by a human waiver where §4.4 allows one. The Handoff of reason `exit` records the result of each exit criterion.
- **FW-GEN-003** The owner of the receiving phase MUST check its entry criteria before starting. When one is not met, it MUST send the item or increment back through the applicable backward transition, with a Handoff naming the criterion.
- **FW-GEN-004** A sub-phase MAY start when its input artifacts exist as `draft`. It MUST NOT exit until its inputs have the status its exit criteria require.
- **FW-GEN-005** From the approval of `G-PLAN` until `FW-REV-ACCEPT` exits, the item's column is derived from its increments: In Progress while at least one increment is `planned` or `in-progress`; In Review otherwise. An increment's status, sub-phase and labels are tracked independently of the item's.
- **FW-GEN-006** Every backward transition MUST be recorded by a Decision or a Handoff that states: the `LB` ID, the reason, the target sub-phase, and the artifact sections, criteria or findings to address. No artifact is discarded on a backward transition: rework produces new versions.
- **FW-GEN-007** A baselined artifact changes only through one of three amendments:
  - a **scope amendment** changes `ART-PRODUCT`, `ART-DESIGN` or `ART-CRITERIA`. It MUST be approved by the human owner (`D-AMEND-SCOPE`) before any work relies on it;
  - a **contract amendment** changes the Shared contract or another section of `ART-RFC` without changing the chosen option. It MUST be approved by the Architect and recorded as a Decision. Changing the chosen option MUST be approved by the human owner (`D-AMEND-OPTION`);
  - a **plan amendment** adds, splits, reorders, reopens or cancels increments, or changes done-when entries, without changing scope or contract. It MUST be approved by the Architect, recorded as a Decision and listed in the Amendment history of `ART-PLAN`. The human owner is informed and MAY overturn it.

  Each amendment MUST name the increments it invalidates. An invalidated `integrated` increment is reopened; an invalidated `in-progress` or `in-review` increment gets the label `blocked` until the amendment is decided.
- **FW-GEN-008** No role instance reviews, verifies or approves its own output. A verdict issued by the instance that authored the work under review is invalid.
- **FW-GEN-009** A loop MUST NOT repeat without limit. After `P-REWORK-LIMIT` rounds of the same backward transition on the same increment or sub-phase, the owner MUST stop and request a human Decision (`D-DISPUTE`).
- **FW-GEN-010** An item MAY be parked (`LB-01`, `LB-02`) only before `G-PLAN` is approved. After that, a human MAY pause it in place (`D-PAUSE`): it keeps its column, gets `blocked`, and its claims are released with a Handoff.
- **FW-GEN-011** Only a human abandons an item (`D-ABANDON`). The item keeps its column and gets the label `abandoned` until the owner of its current phase has written `ART-CLOSURE` with a complete clean-up checklist; it then moves to Done (`AB-01`).
- **FW-GEN-012** Every sub-phase has exactly one accountable role, named as its owner in §3.

### 4.2 Questions and escalation

- **FW-QST-001** A role MUST raise a Question instead of assuming when the missing information would change: (a) the content of an artifact that a human gate approves; (b) a behaviour an end user can observe; or (c) an action that cannot be undone. In any other case it MAY decide and MUST record the choice in the artifact it is producing.
- **FW-QST-002** A Question MUST satisfy the completeness condition of §2.5: self-contained, with options, a recommended answer and a `blocking` flag.
- **FW-QST-003** A Question goes to the role that owns the artifact the answer belongs in: `ART-PRODUCT` and `ART-CRITERIA` to the Product manager; `ART-DESIGN` to the Designer; `ART-RFC` and `ART-PLAN` to the Architect; `ART-CHANGE` and `ART-TEST` to the Code writer; evidence and verifiability to QA; security to the Security analyst; documentation to the Doc writer. It goes to the human owner (`D-QUESTION`) when: (a) the owning role cannot answer from the artifacts and the Project Context without inventing intent; (b) the answer would change a baselined artifact; (c) it is a choice of priority, preference, cost or risk acceptance; or (d) two roles still disagree after one exchange.
- **FW-QST-004** While a `blocking` Question is open, the asking role MUST set `needs:agent-answer` or `needs:human-answer`, MUST continue every part of its work that does not depend on the answer, and MUST write a Handoff of reason `interruption` when no such work remains.
- **FW-QST-005** While a non-blocking Question is open, the asking role proceeds on its provisional assumption, lists it in the artifact it affects and sets `assumption:pending`. Every provisional assumption MUST be listed in the next human gate request and confirmed or rejected in that gate's Decision. A rejected assumption sends the item back to the sub-phase that relied on it.
- **FW-QST-006** A role MUST process every open Question addressed to it, on any item, before it starts new work: it answers, or reroutes the Question to another role or to the human owner with a reason.
- **FW-QST-007** An answer MUST be recorded in the Question entry. When it changes an artifact, the artifact's owner makes the change and references the Question ID.
- **FW-QST-008** No agent answers a Question addressed to a human. Such a Question is closed only by a human answer, or withdrawn by the asking role with a reason.
- **FW-QST-009** A Question addressed to a human has the response window `P-QUESTION-WINDOW`. When it elapses, the harness sets `stale` and sends a reminder, once per elapsed window and at most `P-REMINDERS` times. Nothing is assumed on the human's behalf. In In Refinement only, a `blocking` Question still unanswered after the last reminder's window triggers `LB-02`.

### 4.3 Traceability

- **FW-TRC-001** Scenarios (`SCN-nn`), flows (`FLW-nn`), criteria (`SC-F-nn`, `SC-N-nn`), increments (`INC-nn`), Questions (`Q-nn`), Decisions (`D-nn`) and findings (`F-<KIND>-nn`) MUST have IDs that are unique within the item and never reused.
- **FW-TRC-002** The following chain MUST be navigable in both directions from the artifacts alone: `ART-BRIEF` → goal → scenario → criterion → increment → test → evidence → `G-RELEASE` Decision → trunk revision.
- **FW-TRC-003** Before `G-PLAN`, every `active` criterion MUST map to at least one increment in `ART-TRACE` (`FW-REF-PLAN-004`).
- **FW-TRC-004** Every Change Description MUST list the criterion IDs and done-when entries it addresses, and every automated test that covers a criterion MUST be identified in the Tests column of `ART-TRACE`.
- **FW-TRC-005** A criterion's status becomes `met` only when QA records evidence for it: the method, the location of the proof, the revision, the date and the role. No other role sets `met`.
- **FW-TRC-006** Every review finding MUST name the revision it was found on and, when it concerns a criterion, the criterion ID.
- **FW-TRC-007** Evidence is valid for the release candidate when one of these holds: (a) the verification method is `automated-test` and the test passed in the check suite run on the RC revision; (b) for any other method, no increment mapped to the same criterion was integrated after the revision the evidence was obtained on; (c) the verification was repeated on the RC revision. Evidence that is not valid MUST be obtained again in `FW-REV-ACCEPT`.
- **FW-TRC-008** When a scope amendment changes a criterion, its row in `ART-TRACE` returns to `pending` and its earlier evidence is no longer valid.
- **FW-TRC-009** Nothing is orphaned: every increment maps to a criterion or is tagged `enabling`; every criterion has a source; every waiver, deviation and amendment references its Decision.
- **FW-TRC-010** The `G-RELEASE` Decision MUST name the `ART-ACCEPT` version and the RC revision, and `ART-CLOSURE` MUST name the resulting trunk revision.

### 4.4 Complexity scaling

- **FW-CPX-001** Every item has one complexity class, determined by these triggers:

  | Class | Rule | Triggers |
  |---|---|---|
  | **L** | At least one L trigger is true | L1: `ART-PLAN` has more than `P-L-INCREMENTS` increments (before the plan exists: the Product manager's estimate).<br>L2: the change spans more than one separately deployable component.<br>L3: it changes, incompatibly, a contract consumed outside the item's own change (a public interface, a stored data schema, a protocol between components, a file format).<br>L4: it migrates existing persisted data.<br>L5: it cannot be undone by reverting its change sets.<br>L6: it touches a security-sensitive surface (a) to (f) of §1.6. |
  | **S** | No L trigger is true and every S condition is true | S1: one increment within `P-INCREMENT-SIZE`.<br>S2: one deployable component.<br>S3: no new or changed contract consumed outside the increment.<br>S4: not security-sensitive.<br>S5: no new user-facing flow; only states of existing flows change.<br>S6: it can be undone by reverting its change set. |
  | **M** | Otherwise | |

- **FW-CPX-002** The Product manager sets the provisional class in `FW-REF-PRODUCT`. The Architect re-evaluates it in `FW-REF-PLAN`. The human owner confirms it at `G-PLAN`; the gate request lists the class, the triggers evaluated true and every phase collapsed or skipped because of it.
- **FW-CPX-003** Any role that observes a trigger of a higher class MUST raise the class at once, citing the trigger in a Decision of kind `class-change`. Only the human owner lowers a class (`D-CLASS`).
- **FW-CPX-004** Phases apply per class as follows. A skipped phase MUST have a Decision by the role named in "Who decides".

  | Phase or gate | S | M | L | Who decides a skip |
  |---|---|---|---|---|
  | `FW-REF-PRODUCT` | Required; sections marked (M, L) omitted | Required | Required | Never skipped |
  | `FW-REF-DESIGN` | Skipped unless user-facing; then changed states only | Required when user-facing, skipped otherwise | Same as M | Product manager, from the `user-facing` classification; confirmed at the next gate |
  | `FW-REF-CRITERIA` | Required | Required | Required | Never skipped |
  | `G-SCOPE` | Merged into `G-PLAN` | Required | Required | Human owner (`FW-CPX-005`) |
  | `FW-REF-TECH` | Required; one option allowed; sections marked (M, L) omitted | Required; at least two options | Required; at least two options | Never skipped |
  | `FW-REF-PLAN` | Required; one increment | Required | Required | Never skipped |
  | `G-PLAN` | Required | Required | Required | Never skipped |
  | `FW-PROG-IMPL`, `FW-PROG-TEST` | Required | Required | Required | Never skipped |
  | Integration line | None: the change line is the release candidate | Required | Required | Fixed by the class |
  | `FW-REV-CODE`, `FW-REV-QA` | Required | Required | Required | Never skipped |
  | `FW-REV-SEC` | Triage always; full review when a surface is touched | Same as S | Same as S, plus the cumulative review in `FW-REV-ACCEPT` when security-sensitive | Security analyst, from the triage |
  | `G-INTEGRATE` | Not applicable | By the integration policy | By the integration policy | Human owner, at `G-PLAN` |
  | `FW-REV-ACCEPT` | Performed in the same pass as `FW-REV-QA` | Required | Required | Never skipped |
  | `G-RELEASE`, `FW-REL` | Required | Required | Required | Never skipped |

- **FW-CPX-005** For class S, the refinement artifacts MAY be stored as one document and are approved at one gate (`G-PLAN`). For class M, the human owner MAY waive `G-SCOPE` by a Decision, in which case `G-PLAN` also covers what `G-SCOPE` would have approved.
- **FW-CPX-006** No role, including a human, skips a phase marked "Never skipped" for one item; changing that requires changing this specification. A human waiver applies to a criterion, a done-when entry or a finding, never to a phase.
- **FW-CPX-007** When the class is raised after `G-PLAN`, the phases and sections the new class requires MUST be completed before the next human gate, and the next gate request MUST state the change.
- **FW-CPX-008** The class and its `provisional` or `confirmed` state MUST be readable in `ART-ITEM` and as a `complexity:*` label at all times. This is the input for adjusting each role's model and effort, which is defined elsewhere (§6.1).

### 4.5 Resumability

- **FW-RES-001** `ART-ITEM` MUST be current at all times: after any change of column, sub-phase, increment status, label, claim, gate or artifact version, it reflects the change before any other work proceeds.
- **FW-RES-002** A role MUST record its claim in `ART-ITEM` before it starts work on a sub-phase or increment, and MUST write a Handoff when it exits the phase, when it stops without exiting (`interruption`), and when it sends work back (`loop-back`).
- **FW-RES-003** Nothing needed to continue an item may exist only in a conversation or session. An answer, a decision or an agreement between roles MUST be recorded as a Question or Decision before any work relies on it.
- **FW-RES-004** At every Handoff, work in progress MUST be stored where any instance of the role can reach it, and the Handoff names its location and revision.
- **FW-RES-005** A role picking up an item MUST be able to determine its next action from four sources only: `ART-ITEM`; the latest Handoff of the phase and the open Questions in `ART-JOURNAL`; the artifacts at the versions the index gives; the Project Context. When it cannot, it MUST raise a Question to the role that wrote the last Handoff, and the gap is recorded as a defect of that Handoff.
- **FW-RES-006** Every change of column, sub-phase or increment status MUST have an `ART-JOURNAL` entry (a Handoff or a Decision) that states the transition, who made it and when.
- **FW-RES-007** A claim MUST be released by the Handoff that ends or interrupts the work. A claim with no `ART-JOURNAL` entry from its holder since the last entry of any other role on the same phase MAY be released by the human owner or the harness, with a Decision.
- **FW-RES-008** Human responses MUST be recorded verbatim in a Decision or a Question answer, with the human's name and how the response was received.

### 4.6 Labels

- **FW-LBL-001** The label set is the following. A project adds labels only in the `x:` namespace (`FW-EXT-006`).

  | Label | On | Meaning | Set by | Cleared by |
  |---|---|---|---|---|
  | `phase:product`, `phase:design`, `phase:criteria`, `phase:tech`, `phase:plan` | Item | The refinement sub-phase is active | Its owner, at the claim | Its owner, at exit or loop-back |
  | `phase:impl`, `phase:test` | Increment | The In Progress sub-phase is active | Code writer | Code writer, when `FW-PROG-TEST` exits |
  | `phase:review-code`, `phase:review-security`, `phase:review-qa` | Increment | The review is running | The reviewing role, at the claim | The reviewing role, when its report is issued |
  | `phase:acceptance` | Item | `FW-REV-ACCEPT` is running | QA | QA, at exit or loop-back |
  | `phase:release` | Item | `FW-REL` is running | Code writer | Code writer, at exit |
  | `needs:human-answer` | Item or increment | At least one `blocking` Question addressed to a human is open | The asking role | The asking role or the harness, when no such Question remains |
  | `needs:human-approval` | Item or increment | A human gate or decision point is open | The role that requests it | The same role or the harness, when the Decision is recorded |
  | `needs:agent-answer` | Item or increment | At least one `blocking` Question addressed to a role is open | The asking role | The asking role, when no such Question remains |
  | `assumption:pending` | Item | At least one provisional assumption is unconfirmed | The role that makes the assumption | The role that records the gate Decision confirming or rejecting the last one |
  | `blocked` | Item or increment | Work cannot progress for a reason other than an open Question or gate: a dependency, an undecided amendment, an unavailable environment, a human pause. The reason is in `ART-JOURNAL` | The owner of the phase, or the role recording a `D-PAUSE` | The role that set it, when the reason is gone; for a pause, only on a human Decision |
  | `rework` | Increment | Sent back by review with findings to address | The reviewing role issuing `changes-requested` or `not-reviewable`, or the role recording a `request-changes` at `G-INTEGRATE` | Code writer, when `FW-PROG-TEST` exits again |
  | `stale` | Item or increment | A `needs:human-answer` or `needs:human-approval` label is older than its response window | Harness | Harness, when the human responds |
  | `complexity:S`, `complexity:M`, `complexity:L` | Item | The complexity class (exactly one) | Product manager (provisional), Architect (re-evaluation), any role (raise) | Replaced, never cleared; lowered only on `D-CLASS` |
  | `user-facing` | Item or increment | The change is user-facing (§1.6) | Product manager (item), Architect (increments) | Product manager, with a Decision |
  | `security-sensitive` | Item or increment | A security-sensitive surface is touched (§1.6) | Product manager (item), Architect (increments), Security analyst (any time) | Security analyst only, with a Decision |
  | `waiver` | Item | At least one human waiver is in effect | The role recording the `D-WAIVER` Decision | Never |
  | `parked` | Item | Returned to TODO through `LB-01` or `LB-02`, artifacts preserved | The role executing the transition | The role recording `G-INTAKE` |
  | `abandoned` | Item | A human decided to abandon the item | The role recording `D-ABANDON` | Never |

- **FW-LBL-002** A label MUST be set and cleared only by the roles the table names. The human owner MAY set or clear any label; the change is recorded as a Decision.
- **FW-LBL-003** These invariants MUST hold at all times: an item has exactly one `complexity:*` label from `FW-REF-PRODUCT` on; `needs:human-approval` is set if and only if `ART-ITEM` names an open gate or decision point; `needs:human-answer` and `needs:agent-answer` are set if and only if a matching `blocking` Question is `open`; the `phase:*` labels equal the active sub-phases in `ART-ITEM`; `stale` is never set without a `needs:human-*` label.
- **FW-LBL-004** An item in Done carries no `phase:*`, `needs:*`, `blocked`, `rework`, `stale`, `parked` or `assumption:pending` label. It keeps `complexity:*`, `user-facing`, `security-sensitive`, `waiver` and `abandoned`.
- **FW-LBL-005** A label never replaces a record: each label that expresses a decision or a reason (`blocked`, `waiver`, `parked`, `abandoned`, `rework`) MUST have the `ART-JOURNAL` entry or `ART-REVIEW` report that explains it.

### 4.7 Human interaction

#### 4.7.1 Human gates

A gate is a transition that happens only on a recorded human approval. These five are the complete list.

| Gate | Transition | Classes | Requested by | What the human approves | Outcomes | No response |
|---|---|---|---|---|---|---|
| `G-INTAKE` | TODO → Input | All | Nobody: the human owner acts on their own initiative | That the item is worked on now, with its priority | `promote`; keep in TODO; `abandon` | The item stays in TODO. No reminder |
| `G-SCOPE` | `FW-REF-CRITERIA` → `FW-REF-TECH` exit | M, L (may be waived for M) | Product manager | The stated versions of `ART-PRODUCT`, `ART-DESIGN`, `ART-CRITERIA`; the classifications; the provisional assumptions listed | `approve`; `request-changes` (`LB-06`); `park` (`LB-02`); `abandon` | The item waits. `stale` after `P-GATE-WINDOW`. `FW-REF-TECH` MAY run and cannot exit |
| `G-PLAN` | In Refinement → In Progress | All | Architect | The stated versions of every refinement artifact; the option chosen in `ART-RFC`; the integration policy; the complexity class and the phases it collapses; each provisional assumption | `approve`; `request-changes` (`LB-09`); `park` (`LB-02`); `abandon` | The item waits. `stale` after `P-GATE-WINDOW`. Nothing is implemented |
| `G-INTEGRATE` | Increment `in-review` → `integrated` | M, L, when the integration policy is `human` | Code writer, once `FW-REV-001` and `FW-REV-002` are met | Integrating the named revision of one increment into the integration line | `approve`; `request-changes` (`LB-12`) | The increment waits. `stale` after `P-GATE-WINDOW`. Increments that depend on it stay `planned` |
| `G-RELEASE` | Ready for Release → In Release | All | QA, at the exit of `FW-REV-ACCEPT` | Releasing the named RC revision as the named `ART-ACCEPT` version describes it, including waivers, unmet `should` criteria, follow-ups and deviations | `approve`; `request-changes` (`LB-15`, `LB-16`); `pause`; `abandon` | The item waits. `stale` after `P-GATE-WINDOW`. Nothing is released |

#### 4.7.2 Human decision points

A decision point is a decision reserved to a human that is not a column transition. These twelve are the complete list.

| ID | When it arises | What the human decides | While waiting, and on no response |
|---|---|---|---|
| `D-QUESTION` | A Question is addressed to a human (`FW-QST-003`) | The answer | `FW-QST-004`, `FW-QST-005`, `FW-QST-009` |
| `D-AMEND-SCOPE` | A role proposes a scope amendment | Approve, reject, or send the item to In Refinement (`LB-10`, `LB-14`) | Increments the amendment names are `blocked`; the others continue. No default |
| `D-AMEND-OPTION` | The Architect proposes changing the chosen option | Approve, reject, or send the item to In Refinement (`LB-10`) | Same as `D-AMEND-SCOPE` |
| `D-WAIVER` | A criterion, a done-when entry or a finding cannot be satisfied, or a security risk is to be accepted | Waive (with a reason), or refuse | The criterion stays `not-met` and the finding `open`; the exit they block stays blocked |
| `D-CLASS` | A role or the human wants a lower complexity class, or `G-SCOPE` waived for class M | Lower the class, waive the gate, or refuse | The current class and gates apply |
| `D-DISPUTE` | Two roles still disagree after arbitration, or `P-REWORK-LIMIT` is reached | Which position holds, or what changes (a plan, contract or scope amendment) | The increment or sub-phase is `blocked` |
| `D-PARK` | The human wants an item out of the pipeline before `G-PLAN` | Park (`LB-01`, `LB-02`) | Not applicable: the human initiates it |
| `D-PAUSE` | The human wants work stopped after `G-PLAN` | Pause, and later resume | Not applicable: the human initiates it. A paused item stays `blocked` until the human resumes it |
| `D-ABANDON` | The human no longer wants the item | Abandon (`AB-01`) | Not applicable: the human initiates it |
| `D-TRUNK` | `FW-REL`, activity 2 | Execute the trunk integration (or let the harness do so when `P-TRUNK-EXECUTOR` allows) | Nothing reaches the trunk |
| `D-CLEANUP` | `FW-REL`, activity 5, or the clean-up of an abandoned item | Confirm removing each shared or remote line, or keep it | The line is kept and the checklist entry stays open |
| `D-ROLLBACK` | A post-release verification check fails | Roll back and fix in this item (`LB-19`), or keep the release and open a new item | Nothing is rolled back; the item stays in In Release |

#### 4.7.3 Requirements

- **FW-HUM-001** The gates of §4.7.1 and the decision points of §4.7.2 are the only places where the workflow requires a human. No other transition waits for one.
- **FW-HUM-002** No agent performs a gate or a decision point, and no agent records a human Decision that the human did not give.
- **FW-HUM-003** Every request to a human MUST be self-contained. It states: the gate or decision point ID; the item, and the increment when the request concerns one; exactly what is to be approved or decided; the artifacts to read with their versions and locations; the options with the consequence of each; the requesting role's recommendation; the provisional assumptions to confirm; what continues and what is blocked meanwhile; the response window.
- **FW-HUM-004** A human response to a gate is one of the outcomes listed for that gate. A `request-changes` response MUST name, for each comment, the artifact and the section it concerns; a response that does not is answered by a Question asking for it, and the gate stays open.
- **FW-HUM-005** Silence is never consent. No gate or decision point resolves by timeout. When a response window elapses, the harness sets `stale` and sends a reminder, once per elapsed window and at most `P-REMINDERS` times.
- **FW-HUM-006** An approval covers exactly the artifact versions and revisions it names. A later change to any of them needs an amendment or a new approval. The only exception is the conflict-free update of `FW-REL` activity 1.
- **FW-HUM-007** The human owner MAY delegate a gate or decision point to another named human. The delegation is recorded as a Decision before the delegate responds.
- **FW-HUM-008** A human MAY intervene at any time outside gates: answer a Question addressed to a role, comment on an artifact, reorder priorities, pause, park or abandon. Each intervention is recorded as a Decision or a Question answer, and the roles concerned treat it as input from then on.

### 4.8 Custom workflow extension points

A project adds its own steps (release notes, a changelog entry, a compliance check, a deployment) at these hooks only.

| Hook | Runs in | Typical use | Effect on the host phase |
|---|---|---|---|
| `EXT-REFINEMENT` | `FW-REF`, before `G-PLAN` is requested | A compliance or legal check of the specification, an estimate | A blocking step must succeed before `G-PLAN` is requested (`FW-REF-007`) |
| `EXT-INCREMENT-BAR` | `FW-PROG-TEST` | A changelog fragment, a licence check, a translation completeness check | A blocking step is part of the full bar (`FW-PROG-TEST-003`) |
| `EXT-REVIEW` | `FW-REV`, concurrently with the three reviews | An accessibility or performance review | A blocking step must pass on the same revision (`FW-REV-001`) |
| `EXT-PRE-RELEASE` | `FW-REV-ACCEPT` | Draft release notes, a migration guide | A blocking step must succeed before `ART-ACCEPT` is issued (`FW-REV-ACCEPT-007`) |
| `EXT-RELEASE` | `FW-REL`, after the trunk integration | Tagging, deployment, publishing release notes, an announcement | Its result is recorded in `ART-CLOSURE` (`FW-REL-002`) |

Standing checks (§1.6) are the other extension mechanism: the Project Context declares checks that every increment must pass, and they are evaluated in `FW-PROG-TEST-003`.

- **FW-EXT-001** An extension step MUST be declared with: an ID; its hook; the role or human that owns it; the complexity classes it applies to; its inputs; its outputs; its exit criteria; whether it is blocking; and what happens when it fails.
- **FW-EXT-002** Its inputs MUST be artifacts of the catalogue or the Project Context.
- **FW-EXT-003** Its outputs MUST be either a named artifact listed in the artifact index of `ART-ITEM`, or an amendment to a catalogue artifact made by that artifact's owner under `FW-ART-004` and `FW-GEN-007`.
- **FW-EXT-004** Its exit criteria MUST be objectively checkable, as the criteria of this specification are.
- **FW-EXT-005** An extension step MUST NOT: remove or weaken an exit criterion or a constraint of this specification; perform, bypass or pre-approve a human gate or decision point; change a baselined artifact outside `FW-GEN-007`; add a column or a transition; or change the meaning of a label of §4.6.
- **FW-EXT-006** An extension step MAY add labels in the `x:` namespace and MAY add its own human decision point, which follows `FW-HUM-003` to `FW-HUM-006`.
- **FW-EXT-007** An extension step follows the same rules as a phase for Questions (§4.2), claims and Handoffs (§4.5), and is recorded in the Handoff of its host phase.
- **FW-EXT-008** When a blocking extension step fails, the host phase does not exit, and the item or increment follows the backward transition the declaration names, which MUST be one of §1.5.

### 4.9 Project parameters

The values are set per project when the harness is set up (§6.4). The defaults are assumptions (§5.1, `A-14`).

| Parameter | Meaning | Default |
|---|---|---|
| `P-QUESTION-WINDOW` | Response window for a Question addressed to a human | 1 working day |
| `P-GATE-WINDOW` | Response window for a gate or decision point | 2 working days |
| `P-REMINDERS` | Maximum number of reminders for one request | 2 |
| `P-REWORK-LIMIT` | Rounds of the same backward transition before a human Decision is required | 3 |
| `P-INCREMENT-SIZE` | Largest increment reviewable in one pass | 400 changed lines, excluding generated files, vendored code and test fixtures |
| `P-L-INCREMENTS` | Number of increments above which an item is class L | 5 |
| `P-TRUNK-EXECUTOR` | Who executes the trunk integration: `human` or `harness-on-approval` | `human` |

---

## 5. Assumptions, open questions and departures

### 5.1 Assumptions

Each is a decision the brainstorming does not settle. Overturning one changes the requirements listed.

| ID | Assumption | Rationale | Affects |
|---|---|---|---|
| `A-01` | Increments, not the item, are what moves through In Progress and In Review; the item's column is derived from them | A feature with several increments has them at different stages at once; one card cannot be in two columns | `FW-GEN-005`, §3.4, §3.5 |
| `A-02` | A feature-acceptance sub-phase (`FW-REV-ACCEPT`) is added to In Review | Per-increment reviews do not prove the integrated whole; `feature-development.mdc` §5 requires that proof before the final merge | §3.5.4 |
| `A-03` | Refinement has two gates for classes M and L (`G-SCOPE`, then `G-PLAN`) and one for class S | Approving "what" before the technical work avoids a human reading an RFC built on a wrong scope; small items should not pay for two gates | §3.3, §4.7.1 |
| `A-04` | Only a human promotes an item from TODO to Input | The brainstorming calls Input "items dropped in the pipeline"; committing capacity is a human decision | `G-INTAKE` |
| `A-05` | Increment integration needs a human approval unless the human delegates it at `G-PLAN` | Same default as `feature-development.mdc` §5 | `G-INTEGRATE`, `FW-REF-PLAN-103` |
| `A-06` | The trunk integration is executed by a human by default; the release approval and the integration are two separate acts | "Merges are the user's decision" and "Never merge the PR" in the existing rules | `P-TRUNK-EXECUTOR`, `FW-REL-102` |
| `A-07` | When the trunk moves after `G-RELEASE`, a conflict-free update that leaves the check suite passing keeps the approval valid | Otherwise an active trunk would void approvals faster than a human can use them | `FW-REL` activity 1, `FW-HUM-006` |
| `A-08` | The three reviews run concurrently on the same revision and their findings are returned together | One rework round then addresses every perspective; sequential reviews multiply rounds | `FW-REV-101`, `FW-REV-104` |
| `A-09` | The security triage runs on every increment; the full review only when a surface is touched | Keeps a safety net on small changes without a full review each time | `FW-REV-SEC-002`, `FW-REV-SEC-103` |
| `A-10` | Only QA sets a criterion to `met` | Separates the role that builds from the role that certifies | `FW-TRC-005`, `FW-PROG-TEST-102` |
| `A-11` | Documentation is part of each increment's full bar, not a sub-phase; the Doc writer participates in implementation, acceptance and release | `feature-development.mdc` §3 lists docs in the iteration bar; a separate phase would let increments integrate undocumented | `FW-PROG-IMPL-006` |
| `A-12` | Abandoned items end in Done with resolution `abandoned`; no ninth column is added | The column set is given; a resolution field keeps "completed" and "abandoned" distinguishable | `AB-01`, `FW-DONE` |
| `A-13` | Parking is possible only before `G-PLAN`; afterwards an item is paused in place | A parked item with a live integration line in TODO would hide work in progress | `FW-GEN-010` |
| `A-14` | The parameter defaults of §4.9 | Conservative starting values; all are project-configurable | §4.9 |
| `A-15` | In In Refinement, a blocking Question to a human unanswered after the last reminder returns the item to TODO (`LB-02`c). Gates never time out | TODO is defined as "awaiting additional context"; an item nobody answers for is not ready. Reversible by re-promoting | `FW-QST-009`, `LB-02` |
| `A-16` | Complexity has three classes with the objective triggers of `FW-CPX-001`; any role raises the class, only a human lowers it | Three classes are enough to scale ceremony; asymmetric control prevents quietly reducing rigour | §4.4 |
| `A-17` | Phases marked "Never skipped" cannot be waived for one item, even by a human | Keeps a fixed minimum (criteria, plan approval, tests, three reviews, release approval) that later documents can rely on | `FW-CPX-006` |
| `A-18` | Each item has exactly one human owner, who may delegate | The brainstorming describes a single person tracking and intervening | `FW-HUM-007` |
| `A-19` | A class S item has no integration line: its single change line is the release candidate | Matches `feature-development.mdc`, which applies only to features "too big for one reviewable PR" | `FW-CPX-004`, `FW-PROG-IMPL-101` |
| `A-20` | A `should` criterion that is not met does not block acceptance; it is presented at `G-RELEASE` as a proposed waiver and becomes a follow-up item | Keeps the rule "every criterion is met or explicitly waived" while letting `must` and `should` differ | `FW-REV-ACCEPT-003` |
| `A-21` | A defect that exists independently of an increment becomes a new item and does not block the increment | Prevents review from turning into unbounded clean-up | `FW-REV-CODE-102`, `FW-REV-QA-103` |
| `A-22` | Role names: "Product manager" for the brainstorming's "product reviewer", "Security analyst" for "security reviewer", "Code reviewer" for "reviewer" | The brainstorming uses both names for each; one is needed | §1.3 |
| `A-23` | Product refinement precedes design refinement | Flows are derived from scenarios | §3.3 |
| `A-24` | A version-controlled project with a trunk is assumed; "integration line", "change line" and "revision" are the only version-control notions used | Needed to express "nothing half-built reaches the trunk" without naming a tool | §1.6 |
| `A-25` | Code written during technical refinement to evaluate an option is throwaway | Prototypes skip the implementation and review bar | `FW-REF-TECH-102` |

### 5.2 Open questions

Ranked by how much of the specification depends on the answer.

| ID | Question | Current choice | Depends on it |
|---|---|---|---|
| `OQ-01` | Should increments be first-class units on the board (their own status, labels and reviews), with the item's column derived? | Yes (`A-01`) | The whole of §3.4 and §3.5, `FW-GEN-005`, the board model of the tooling prompt |
| `OQ-02` | Where do the refinement gates sit: scope then plan (M, L), or a single gate at the end of refinement for every class? | Two for M and L, one for S (`A-03`) | §3.3, `G-SCOPE`, `FW-CPX-004`, the human load per item |
| `OQ-03` | Is `FW-REV-ACCEPT` wanted as a distinct sub-phase, or should its checks be entry criteria of Ready for Release performed by QA? | Distinct sub-phase (`A-02`) | §3.5.4, `ART-ACCEPT`, `LB-13`, `LB-17` |
| `OQ-04` | Should increment integration be delegated to agents by default, with the human opting in to per-increment approval? | Human by default (`A-05`) | `G-INTEGRATE`, the autonomy boundaries of the agent prompt, throughput on class L |
| `OQ-05` | May the harness execute the trunk integration on a recorded `G-RELEASE` approval? | No: human executes (`A-06`) | `FW-REL-102`, `D-TRUNK`, how far In Release can be automated |
| `OQ-06` | Are the complexity triggers and thresholds right (`P-L-INCREMENTS` = 5, `P-INCREMENT-SIZE` = 400 lines), and may a class S item be pre-approved at `G-INTAKE` so that it needs no `G-PLAN`? | Triggers as in `FW-CPX-001`; no pre-approval (`A-17`) | §4.4, the model and effort policy of the agent prompt |
| `OQ-07` | Should an unanswered blocking Question return an item from In Refinement to TODO, and are the response windows right? | Yes, after 2 reminders (`A-15`) | `FW-QST-009`, `LB-02` |
| `OQ-08` | Should the three reviews run concurrently, or code review first so that security and QA do not review code that is about to change? | Concurrent (`A-08`) | `FW-REV-101`, `FW-REV-104`, cost per increment |
| `OQ-09` | Is one human owner per item enough, or are distinct approvers needed (for example product for `G-SCOPE`, technical for `G-PLAN`, release for `G-RELEASE`)? | One owner who may delegate (`A-18`) | §4.7 |
| `OQ-10` | Should abandoned items sit in Done, or in a separate terminal state? | Done with a resolution (`A-12`) | `AB-01`, `FW-DONE` |
| `OQ-11` | Should the workflow impose work-in-progress limits per column? | Not specified; left to the harness | `FW-INPUT`, §6.4 |
| `OQ-12` | Should the Doc writer own a sub-phase of its own? | No (`A-11`) | `FW-PROG-IMPL-006`, the Doc writer's definition |

### 5.3 Departures from the sources

**From `brainstorming.md`**

1. One sub-phase is added: `FW-REV-ACCEPT` (`A-02`).
2. Product refinement is ordered before design refinement (`A-23`).
3. In Progress and In Review are tracked per increment, with the item's column derived (`A-01`). The brainstorming describes these columns in terms of increments but does not say how the item itself moves.
4. Done also holds abandoned items, distinguished by a resolution (`A-12`).
5. Role names are unified (`A-22`).

**From `feature-development.mdc`** (the workflow generalises the rule; these are the points where it differs)

1. "The plan" becomes several logical artifacts (`ART-CRITERIA`, `ART-RFC`, `ART-PLAN`, `ART-TRACE`, Decisions of `ART-JOURNAL`). `FW-ART-007` lets a project keep them in one plan document, so the rule's layout still conforms.
2. The iteration bar gains two independent reviews: every increment gets a security triage and a QA verdict in addition to code review (rule §3 lists a single "Review").
3. An acceptance criterion is ticked by QA, not by the pull request that implements it (`A-10`). The rule's condition "only with its evidence" is kept.
4. An iteration's status becomes `integrated` when it is integrated, rather than `done` being set by its own pull request, because integration may wait for `G-INTEGRATE`.
5. A `should` criterion that is not met can be released with the human's approval at `G-RELEASE` (`A-20`). The rule's "ticked, or explicitly waived by the user" is preserved: that approval is the waiver.
6. Internationalisation and mock-up checks are not built in. They enter as standing checks of the Project Context, as `ART-DESIGN` variants and as QA evidence (`FW-REV-QA-004`).
7. Nothing in the rule is contradicted on merges: integrating an iteration is the human's decision unless delegated (`A-05`), and the trunk integration stays the human's (`A-06`).

---

## 6. Deferred to other prompts

Needs found while specifying the workflow that are out of scope here. Each is stated as a requirement on the workflow, not designed.

### 6.1 Agent definitions

- Each role needs the capabilities its phases assume: the Product manager searches the board for overlapping items (`FW-REF-PRODUCT-006`); the Designer produces visual or structured representations of states; the Architect reads the system and writes throwaway evaluation code; the Code writer builds, runs the check suite and operates change lines; QA runs a build, drives its interfaces and captures evidence (`FW-REV-QA-101`); the Security analyst analyses dependencies and runs security tests in designated environments (`FW-REV-SEC-101`); the Doc writer edits documentation inside an increment's change line.
- Review independence (`FW-GEN-008`) needs distinct role instances for authoring and reviewing, and a way to identify an instance in a claim.
- Each role needs a context-loading rule implementing `FW-RES-005`, and a Handoff discipline implementing `FW-RES-002` to `FW-RES-004`.
- Each role needs the Question rules of §4.2 turned into behaviour: when to ask, how to route, the priority of answering (`FW-QST-006`).
- Each role needs stop conditions consistent with `FW-GEN-009` and `P-REWORK-LIMIT`.
- The model and effort of each role must be derived from the complexity class exposed by `FW-CPX-008`.
- The responsibility matrix must give exactly one accountable role per phase ID, matching the owners in §3.
- The Harness role's mechanical duties (§1.3) need an owner in the implementation: an orchestrating agent or plain automation.
- How corrections by humans and reviewers improve role definitions over time ("a way to describe agents role and improve them").

### 6.2 Research and bug workflows

- A defect found independently of an increment (`FW-REV-CODE-102`, `FW-REV-QA-103`) and a defect kept after a failed post-release verification (`D-ROLLBACK`) become new items: the bug workflow must define their type, intake and hand-off.
- A question that technical refinement cannot answer with throwaway evaluation code (`FW-REF-TECH-102`) may need a research item; the hand-off, and how the feature item waits (`blocked`, or `LB-02`b), must be defined.
- A research outcome that becomes one or more feature items must produce an intake-complete `ART-BRIEF` (§2.4).
- A bug whose fix is feature-sized must enter this workflow at `FW-TODO` or `FW-INPUT`; which one, and what it carries, is for that prompt.
- Follow-up items created by `FW-REL-005` need a type (feature, bug or research) chosen at creation.
- The boundary between a class S feature and a bug fix needs a rule.

### 6.3 Tooling and existing solutions

- Storage and versioning of artifacts: `FW-ART-001` to `FW-ART-006` need versions, statuses, retrievable history and an index.
- The board must represent increments with their own status and labels (`FW-GEN-005`) and derive the item's column.
- The label set of §4.6, including namespaces and the invariants of `FW-LBL-003`.
- An append-only journal with typed entries (`ART-JOURNAL`).
- A channel to send requests and reminders to humans and to record their responses verbatim (`FW-HUM-003`, `FW-HUM-005`, `FW-RES-008`), and a working-day calendar for the response windows.
- The mapping of trunk, integration line, change line, revision and change set to the version-control and review tooling, including protection of the trunk (`FW-REL-101`, `FW-REL-104`).
- A shared verification environment and environments designated for QA and security testing.
- Claims with at most one holder (`FW-PROG-103`, `FW-RES-007`).

### 6.4 PRD and harness implementation

- The setup script must establish the Project Context: check suite, standing checks, release procedure, design patterns, priority scale, and the parameters of §4.9.
- The harness must enforce `FW-GEN-001` (reject invalid transitions), `FW-GEN-005` (derive columns), `FW-LBL-003` (label invariants) and `FW-HUM-005` (stale labels, reminders).
- Scheduling: what triggers a role to pick up a phase, and how capacity is limited (pick-up rate in `FW-INPUT`; work-in-progress limits, `OQ-11`).
- Registration and execution of extension steps (§4.8) and of standing checks.
- Authorisation: which humans may act as human owner or delegate (`FW-HUM-007`).
- An audit view over `ART-JOURNAL` and metrics over the workflow (lead time per column, rework rounds, waivers).
- Multi-project operation: one board per project or a shared one.

