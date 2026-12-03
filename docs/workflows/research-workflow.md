# Research Workflow Specification

| | |
|---|---|
| **Status** | Draft v1, 2026-12-02 |
| **Source of intent** | [brainstorming.md](../../brainstorming.md), "A set of different kind of tickets" and the general ideas |
| **Reference specification** | [feature-workflow.md](feature-workflow.md). This document reuses its columns, artifacts, labels, gates and requirements by name and ID, and defines only what differs for research |
| **Sibling specification** | [bug-workflow.md](bug-workflow.md). §7 to §9 of this file (feedback and deferred needs) cover both |
| **Agent definitions** | [docs/agents/README.md](../agents/README.md). Roles are referred to by the names of its roster. Its files cover the feature phases only; the feedback on them is in §8 |
| **Scope** | The research workflow only. Agent definitions, tooling and the PRD are out of scope |

## 0. Conventions

The conventions of [feature-workflow.md](feature-workflow.md) §0 apply: the requirement keywords, the stability of identifiers and the class markers `(S)`, `(M, L)`. A reference such as `FW-QST-003` or "§4.2 of the feature workflow" points to that document; `BW-…` and `HO-01` to `HO-05` point to [bug-workflow.md](bug-workflow.md). A bare "§n" points to this document.

New identifiers are unique across the three workflows.

| Kind | Form in this document | Example |
|---|---|---|
| Column (no column has a sub-phase) | `RW-<COLUMN>` | `RW-PROG` |
| Exit criterion, constraint of a phase | `<phase ID>-0NN`, `<phase ID>-1NN` | `RW-PROG-003` |
| Cross-cutting requirement | `RW-<AREA>-NNN`, areas `GEN`, `TBX`, `EVD`, `UNC`, `REC`, `PRT`, `CPX`, `LBL`, `HUM` | `RW-TBX-003` |
| Artifact | `ART-RBRIEF`, `ART-RPLAN`, `ART-FINDINGS` | |
| Human gate, human decision point | `G-FRAME`, `G-OUTCOME`; `D-TIMEBOX` | |
| Backward transition | `LB-60` to `LB-63` | `LB-62` |
| Hand-off between workflows | `HO-06` to `HO-10` | `HO-06` |
| Extension hook | `EXT-DISPOSITION` | |
| Project parameter | `P-QUICK-TIMEBOX`, `P-L-TIMEBOX`, `P-TIMEBOX-CHECKPOINT`, `P-SYNTHESIS-RESERVE` | |
| Items inside the artifacts | Sub-question `SQ-nn`, evidence item `EV-nn`, finding `FND-nn`, review finding `F-RES-nn` | |
| Assumption, open question | `A-60` to `A-75`, `OQ-60` to `OQ-66` | |

---

## 1. Overview

### 1.1 Purpose

The research workflow takes a question to a decision-ready answer: an answer in the form the asker needs, backed by evidence a reviewer can retrieve, with its uncertainty stated and a recommendation a human can accept or decline. It defines how the question is framed and timeboxed, how the investigation is run, how findings are reviewed, how the human decides, and what happens to the follow-up work and to any prototype.

Research items sit on the same board as feature and bug items, cross the same eight columns and obey the same rules for Questions, Handoffs, labels and human decisions.

### 1.2 How it differs from the feature workflow, and why

| # | Difference | Why |
|---|---|---|
| 1 | The output is knowledge, not a change. A research item produces no `ART-CHANGE` and changes nothing on the trunk | The value of research is the decision it enables; a change that follows from it is a feature or bug item with its own gates |
| 2 | The work is bounded by a timebox fixed by a human, not by a definition of done | A question can absorb any amount of effort. When the timebox ends, the item reports what is known and what is not |
| 3 | No role is dedicated to research: the lead role is the role that owns the domain of the question (`RW-GEN-003`) | The answer belongs in that role's artifacts, and the brainstorming lists no researcher |
| 4 | Each column holds one phase. In Refinement is framing, In Progress is investigation and synthesis, In Review is one review of the findings | One role does the work and one reviews it; the split into sub-phases that a feature needs has no counterpart |
| 5 | Review checks evidence and reasoning against an objective standard (§4.3, §4.4), not code, security and behaviour | There is no build to run; what can be verified is whether each claim follows from retrievable evidence |
| 6 | Ready for Release holds the item until the human accepts the answer and decides on the recommendation (`G-OUTCOME`). In Release is disposition: creating the adopted follow-up items, delivering the answer to waiting items, disposing of prototypes | Nothing is released; the equivalent irreversible step is acting on the recommendation |
| 7 | Prototype code is throwaway and isolated, and never reaches the trunk through this workflow (§4.6) | It skips the implementation and review bar of `FW-PROG` and `FW-REV` |
| 8 | Quick research (class S) has two human gates: the framing gate `G-FRAME` is waived | A narrow question should cost less than the smallest feature |

Reused: the eight columns, `ART-ITEM`, `ART-JOURNAL`, `ART-CLOSURE`, the labels, the gate `G-INTAKE`, the backward transitions `LB-01` and `LB-02`, the abandonment `AB-01`, and the cross-cutting requirements listed in `RW-GEN-001`.

### 1.3 Roles

The roles are those of §1.3 of the feature workflow, which are the eight agents of [docs/agents/README.md](../agents/README.md) §1, plus the human owner and the harness.

| Role | Accountable for |
|---|---|
| Human owner | The question (`ART-RBRIEF`), the timebox, `G-INTAKE`, `G-FRAME`, `G-OUTCOME`, the decision points |
| Lead role | Framing (`ART-RPLAN`), the investigation, `ART-FINDINGS`, the disposition. It is the role that `RW-GEN-003` derives from the Domain of the brief |
| Reviewer | The findings review. QA, or the Architect when QA is the lead role |
| Code writer | Builds a prototype when the lead role asks, in the prototype's registered location |
| Security analyst | Answers on a recommendation that touches a security-sensitive surface; lead role for the security domain |
| Other roles | Answer Questions in their domain (`FW-QST-003`) |
| Harness | The mechanical duties of the feature workflow, plus the timebox clock and the label `timebox:expired` |

### 1.4 State diagram

Columns, backward transitions and hand-offs. `LB-01`, `LB-02` and `AB-01` are defined in §1.5 of the feature workflow and apply through the reading rule (`RW-GEN-002`). `HO-05` is defined in the bug workflow. The other IDs are defined in §1.5 and §5.

```mermaid
stateDiagram-v2
    direction TB

    state "Feature workflow item" as FWI
    state "Bug workflow item" as BWI
    state "New research item" as RWN

    state "TODO (RW-TODO)" as TODO
    state "Input (RW-INPUT)" as INPUT

    state "In Refinement (RW-REF), framing" as REF {
        state "Framing" as FRAME
        state "G-FRAME human gate, class M and L" as GFRAME
        [*] --> FRAME
        FRAME --> GFRAME: class M or L
        FRAME --> [*]: class S, G-FRAME waived
        GFRAME --> FRAME: LB-60 changes requested
        GFRAME --> [*]: approved by human
    }

    state "In Progress (RW-PROG), investigation and synthesis" as PROG
    state "In Review (RW-REV), findings review" as REV
    state "Ready for Release (RW-RFR), awaiting the decision" as RFR
    state "In Release (RW-REL), disposition" as REL
    state "Done (RW-DONE)" as DONE

    [*] --> TODO: question raised
    FWI --> TODO: HO-09 research item created
    BWI --> TODO: HO-05 research item created
    TODO --> INPUT: G-INTAKE promoted by human
    INPUT --> TODO: LB-01 brief incomplete or withdrawn
    INPUT --> REF: picked up by the lead role
    REF --> TODO: LB-02 not ready, parked
    REF --> PROG: framing complete, G-FRAME approved when required
    PROG --> REF: LB-61 question cannot be answered as framed, or class raised from S
    PROG --> REV: findings ready
    PROG --> BWI: HO-07 defect found, bug item created
    REV --> PROG: LB-62 changes requested
    REV --> BWI: HO-07 defect found, bug item created
    REV --> RFR: review passed
    RFR --> PROG: LB-63 changes requested or timebox extended
    RFR --> REL: G-OUTCOME accepted by human
    REL --> FWI: HO-06 feature items created, HO-10 answer delivered
    REL --> BWI: HO-10 answer delivered
    REL --> RWN: HO-08 follow-up research item created
    REL --> DONE: disposition complete

    TODO --> DONE: AB-01 abandoned by human
    INPUT --> DONE: AB-01 abandoned by human
    REF --> DONE: AB-01 abandoned by human
    PROG --> DONE: AB-01 abandoned by human
    REV --> DONE: AB-01 abandoned by human
    RFR --> DONE: AB-01 abandoned by human
    DONE --> [*]
```

### 1.5 Transition register

Transitions that the feature workflow does not define. Each carries what `FW-GEN-006` requires, plus what is listed here.

| ID | From | To | Trigger | Decided by | Carries back |
|---|---|---|---|---|---|
| `LB-60` | `G-FRAME` | `RW-REF` | The human owner answers `request-changes` | Human owner | Gate Decision whose comments each name a section of `ART-RPLAN` |
| `LB-61` | In Progress | In Refinement | (a) The evidence shows that the Question or a `must` sub-question rests on a false premise, or that no method allowed by the plan can answer it, and the human owner decides to reframe (`D-AMEND-SCOPE`); (b) the class of a class S item is raised (`RW-CPX-003`), so that `G-FRAME` now applies | (a) Human owner, on a proposal by the lead role; (b) the role that raises the class | (a) Decision naming the sub-questions to change, with the evidence items that show the problem; (b) the Decision of kind `class-change` with the trigger. In both cases the evidence already logged is kept, and the timebox clock is suspended until `RW-REF` exits again |
| `LB-62` | In Review | In Progress | The review verdict is `changes-requested` or `not-reviewable` | Reviewer | The review log entry with its findings. Label `rework`. No new timebox: `RW-TBX-006` limits what the rework may do |
| `LB-63` | Ready for Release | In Progress | `G-OUTCOME` is answered `request-changes`, or `extend` with a `D-TIMEBOX` Decision | Human owner | Gate Decision naming the sections of `ART-FINDINGS` to change or the sub-questions to pursue; for `extend`, the new timebox |

`AB-01` applies to a research item in any column before In Release; the owner of the phase it was in writes `ART-CLOSURE` and disposes of the prototypes as `RW-PRT-005` requires.

### 1.6 Terms

The terms of §1.6 of the feature workflow apply. These are added.

- **Question.** With a capital, in this document: the single question a research item answers, stated in `ART-RBRIEF`. A Question of `ART-JOURNAL` is called a "journal Question" where the two could be confused.
- **Decision to inform.** The decision that the answer makes possible, and who takes it.
- **Waiting item.** An item of any workflow that cannot progress before the answer exists. It is named in `ART-RBRIEF`.
- **Sub-question.** A part of the Question that can be answered and checked separately (`SQ-nn`), with a priority `must` or `should`.
- **Answer criterion.** For one sub-question: the form the answer takes, the lowest evidence grade it may rest on and the confidence it must reach.
- **Method.** One of `reading` (documents, publications, code), `analysis` (of the project's own system or data), `comparison` (of named options against named criteria), `prototype` (building something to observe how it behaves), `benchmark` (measuring a quantity by a stated procedure), `consultation` (asking a human or a role).
- **Timebox.** The limit on the work of In Progress, fixed by a human (§4.2).
- **Evidence item.** One retrievable piece of support, recorded in the evidence log (`EV-nn`), with a grade A, B or C (`RW-EVD-002`).
- **Finding.** A statement that the evidence supports (`FND-nn`), with its confidence.
- **Confidence.** `high`, `medium` or `low`, derived from the evidence by `RW-UNC-001`.
- **Recommendation.** What the lead role proposes the human should do with the answer.
- **Prototype.** Any code, configuration, data set or environment created inside a research item to obtain evidence, a benchmark harness included.
- **Disposition.** What happens after the human's decision: follow-up items are created, the answer is delivered to waiting items, prototypes are removed or archived.
- **Lead role, reviewer.** As §1.3 defines them.

---

## 2. Artifacts

### 2.1 Reused from the feature workflow

The common rules `FW-ART-001` to `FW-ART-009` apply to every artifact of a research item.

| Artifact | Use on a research item | Specialisation |
|---|---|---|
| `ART-ITEM` | Unchanged | `type` is `research`. `resolution` is `concluded` (the human accepted the answer at `G-OUTCOME`, whatever its status) or `abandoned`. `increments` is "none" |
| `ART-JOURNAL` | Unchanged | A `D-TIMEBOX` Decision and a checkpoint entry (`RW-TBX-004`) use kind `other` |
| `ART-CLOSURE` | Unchanged | `Resolution` takes the values of `ART-ITEM`. The Release section is not applicable. The clean-up checklist adds one line per prototype of the Prototype register. Follow-ups lists the items created through `HO-06`, `HO-07` and `HO-08`. The Outcome summary compares the answer with the Question |

No other feature artifact is used. `ART-RBRIEF` takes the place of `ART-BRIEF`.

### 2.2 Reading rule

- **RW-GEN-002** When this document applies a phase, an exit criterion, a constraint, a transition or a cross-cutting requirement of the feature workflow to a research item, each reference in it is read as follows.

  | The feature workflow says | Read, for a research item |
  |---|---|
  | feature | research item |
  | `ART-BRIEF`, intake-complete | `ART-RBRIEF`, intake-complete as §2.3 defines it |
  | Product manager, as the role that picks up from Input and sets the provisional class | The lead role |
  | `G-PLAN` | `G-FRAME`; for class S, the exit of `RW-REF` |
  | Scope amendment (`D-AMEND-SCOPE`) | A change to the Question or the Useful answer of `ART-RBRIEF`, or to a sub-question or an answer criterion of `ART-RPLAN` after its baseline |
  | Increment, as the bearer of the label `rework` | The item |
  | In Release, as the limit of `AB-01` | `RW-REL` |

### 2.3 `ART-RBRIEF`: Research Brief

**Purpose.** The human's statement of what must be found out and why. It is the root every later artifact of the item traces back to.

| Section | Complete when |
|---|---|
| Question | One sentence stating what is to be found out. Required at creation |
| Decision to inform | Names the decision the answer makes possible and who takes it, and lists the IDs of the waiting items or "none" |
| Domain | One of `product`, `design`, `technical`, `security`, `quality`, `documentation` |
| Useful answer | States the form a useful answer takes: a yes or no with its reason, a choice among named options, a measured value with its unit, a list, or a description. When options or decision criteria are already known, it lists them |
| Timebox | A duration in working time and, optionally, an effort budget in the unit the Project Context defines; or "to be proposed" |
| Known constraints | A deadline, methods or resources that are excluded (for example "no prototype", "no paid service"), a budget; or "none known" |
| Known material (optional) | Earlier work, links, artifacts of other items |
| Out of scope (optional) | What the human already excludes |

The brief is **intake-complete** when Question, Decision to inform, Domain, Useful answer, Timebox and Known constraints are complete.

**Owner.** Human owner. **Produced by** `RW-TODO`. **Consumed by** `RW-INPUT`, `RW-REF`, `RW-PROG`, `RW-REV`, `RW-RFR`, `RW-REL`. **Amendment.** Only by the human owner. An item created by an agent has a brief drafted by that agent, which the human owner completes or endorses before `G-INTAKE`. A change made after the item left TODO is recorded as a Decision; a change to the Question or the Useful answer is a scope amendment (`RW-GEN-002`).

### 2.4 `ART-RPLAN`: Research Plan

**Purpose.** Turn the Question into sub-questions that can be answered and checked, and state how and within which limits they will be investigated.

| Section | Complete when |
|---|---|
| Sub-questions | Each has an ID `SQ-nn`, a statement, a priority (`must` or `should`) and a rank. Each traces to the Question, and each element of the Useful answer is covered by at least one sub-question |
| Answer criteria | For each sub-question: the form of its answer, the lowest evidence grade it may rest on, and the confidence required (`medium` unless stated otherwise) |
| Options and comparison criteria | When the Useful answer is a choice: the options, including the current state or "do nothing", and the criteria they are compared on, each with its source (the brief or the Project Context) and a priority `must` or `should`. Otherwise "not comparative" |
| Method | For each sub-question: the methods, the planned sources or experiments, and the environment they run in |
| Prototype plan | For each planned prototype: its purpose, its location (`RW-PRT-002`), the resources and the data it uses; or "none" |
| Timebox | The limits; the share allocated to each sub-question, in rank order; the checkpoint (M, L); the synthesis reserve |
| Stop conditions | The conditions under which the investigation stops before the timebox ends: every answer criterion is met, or a named finding would make the remaining sub-questions pointless |
| Earlier answers | The research items in Done and the Project Context documents that already answer part of the Question, or "none found" with what was searched |
| Classification | The complexity class with the triggers of `RW-CPX-001` evaluated; whether personal or regulated data, a production system or a paid resource is needed |
| Assumptions | Each provisional assumption with its journal Question ID; or "none" |

For class S the plan MAY consist of one sub-question that restates the Question, and MAY be stored in the same document as the brief (`FW-ART-007`).

**Owner.** Lead role. **Produced by** `RW-REF`. **Consumed by** `RW-PROG`, `RW-REV`, `RW-RFR`. **Amendment.** Baselined at `G-FRAME` (M, L) or `G-OUTCOME` (S). After baseline: a change to a sub-question or an answer criterion is a scope amendment (`D-AMEND-SCOPE`); a change to the Timebox is a `D-TIMEBOX` Decision; a change of method within the approved resources is decided by the lead role and recorded as a Decision.

### 2.5 `ART-FINDINGS`: Findings Report

**Purpose.** The answer, the evidence it rests on, how sure it is, and what the lead role recommends. It is what the reviewer checks and what the human owner reads at `G-OUTCOME`.

| Section | Complete when |
|---|---|
| Header | The `ART-RBRIEF` and `ART-RPLAN` versions; the timebox, the working time used and each extension with its Decision ID; whether the timebox expired |
| Answer | Answers the Question in the form the Useful answer asks for. Every statement cites at least one finding ID. States the overall status: `answered` (every `must` sub-question is `answered`), `unanswered` (none is), or `partially-answered` |
| Sub-question results | For each sub-question: its status (`answered`, `partially-answered`, `unanswered`, as `RW-UNC-002` defines them), its answer, the findings it rests on and, when it is not `answered`, the reason |
| Findings | Each has an ID `FND-nn`, a statement, the evidence items it cites, its confidence with the rule of `RW-UNC-001` matched, the contradicting evidence items with how each is resolved or "unresolved", and its limits of validity (the conditions under which it was established) |
| Evidence log | Each item has the fields of `RW-EVD-002`, and is cited by at least one finding or marked "not used" with a reason |
| Options comparison | When the plan is comparative: one row per option, one column per comparison criterion, each cell citing a finding or "not assessed". Otherwise "not comparative" |
| Recommendation | The content `RW-REC-001` requires |
| Uncertainty | The four lists of `RW-UNC-003`, each with entries or "none" |
| Proposed follow-up items | For each: the type (`BW-GEN-004`), a title, the location of a draft brief that is intake-complete for that type, and what it depends on; or "none". Bug items already created through `HO-07` are listed with their IDs |
| Prototype register | For each prototype: its purpose, location and revision, the resources it created, the evidence items it produced and its disposition (filled in `RW-REL`); or "none" |
| Review log (written by the reviewer) | One entry per review round: the reviewer role and instance, the version reviewed, the result of each check of `RW-REV-001`, the findings `F-RES-nn` with a severity of the scale of §2.14 of the feature workflow and a status, any dissent (`RW-REV-103`), and the verdict (`pass`, `changes-requested`, `not-reviewable`) |

**Owner.** Lead role; the reviewer for the Review log. **Produced by** `RW-PROG`. **Consumed by** `RW-REV`, `RW-RFR`, `RW-REL`; the waiting items and the follow-up items reference it. **Amendment.** A version submitted to `G-OUTCOME` is immutable; rework produces a new version. The Review log and the disposition column of the Prototype register are living until Done. Terminal at Done, and retrievable by later items (`RW-GEN-005`).

---

## 3. Phase specifications

Every phase uses the fourteen-field template of §3 of the feature workflow, and the three rules stated at the head of that section apply. Where a field says that criteria or constraints of the feature workflow "apply", they are read through `RW-GEN-002`.

**Phases compared with the list in the brief for this specification.**

- *Framing the question*, *what a useful answer looks like* and *the timebox* are one phase, `RW-REF`: they are decided together and approved at one gate.
- *The investigation method*, *the findings with their evidence* and *the recommendation* are one phase, `RW-PROG`. Investigation and synthesis are merged because one role does both, the timebox covers both, and evidence is logged as it is obtained, so no hand-over exists between them.
- One phase is added: `RW-REV`, an independent review of the findings. Without it the human would be the first reader to check whether the claims follow from the evidence.
- One phase is added: `RW-REL`, disposition. Creating the follow-up items, answering the waiting items and disposing of prototypes need an owner and exit criteria, or the answer is accepted and nothing happens.

### 3.1 TODO

| Field | Content |
|---|---|
| **ID** | `RW-TODO` |
| **Goal** | Hold questions that are not ready to be investigated without consuming pipeline capacity, and guarantee that no question enters the pipeline unless a human decides it. |
| **Owner / participants** | Owner: human owner. Participants: any role MAY create a research item (`HO-05`, `HO-08`, `HO-09`, or a question met during other work). |
| **Entry criteria** | One of: (a) a new `ART-ITEM` exists with an `id`, a `title`, type `research`, and an `ART-RBRIEF` whose Question is complete; (b) the item is created through `HO-05`, `HO-08` or `HO-09` with the draft that hand-off requires; (c) the item arrives through `LB-01` or `LB-02` with the entry that explains why. |
| **Inputs** | Human input (the question, the priority, the timebox). For (b): the journal Question or the findings of the source item. For (c): the item's existing artifacts. |
| **Activities** | Capture the Question. Complete `ART-RBRIEF` until it is intake-complete. Assign the human owner and the priority. Resolve the reasons recorded by `LB-01` or `LB-02`. Promote the item (`G-INTAKE`) or abandon it (`AB-01`). |
| **Outputs** | `ART-ITEM`, `ART-RBRIEF`, `ART-JOURNAL` (all created here). |
| **Exit criteria** | `RW-TODO-001` `ART-RBRIEF` is intake-complete (§2.3).<br>`RW-TODO-002` `FW-TODO-002` and `FW-TODO-004` hold: the item has a human owner and a priority, and each reason of an earlier `LB-01` or `LB-02` is resolved or dismissed.<br>`RW-TODO-003` Every waiting item listed in the brief is the ID of an existing item, or the section says "none".<br>`RW-TODO-004` A `G-INTAKE` Decision `promote` by the human owner is recorded. |
| **Constraints** | `RW-TODO-101` `FW-TODO-101`, `FW-TODO-103` and `FW-TODO-104` apply.<br>`RW-TODO-102` No artifact other than `ART-ITEM`, `ART-RBRIEF` and `ART-JOURNAL` is created in this column, and no investigation starts. |
| **Human gate** | Yes: `G-INTAKE`, as in the feature workflow. For a class S item it also fixes the timebox stated in the brief (`RW-TBX-002`). |
| **Questions & escalation** | To the human owner: clarification of the brief, and only when the human owner asked for help completing it. To agents: none. |
| **Failure & loop-back** | No backward transition: this is the first column. `AB-01` to Done. |
| **Parallelism** | Any number of items. No other phase depends on an item in TODO; a waiting item stays `blocked` or parked by its own workflow's rules. |
| **Labels** | Receives `parked`. On promotion clears `parked` and `stale`. `AB-01` sets `abandoned`. |

### 3.2 Input

| Field | Content |
|---|---|
| **ID** | `RW-INPUT` |
| **Goal** | Hold the questions a human committed to the pipeline, in priority order, until the lead role picks them up. |
| **Owner / participants** | Owner: the lead role that `RW-GEN-003` derives from the Domain (pick-up and intake check). Participant: human owner (orders priorities, may withdraw the item). |
| **Entry criteria** | `RW-TODO-001` to `RW-TODO-004` are met. |
| **Inputs** | `ART-ITEM`, `ART-RBRIEF`. |
| **Activities** | Those of `FW-INPUT`. At pick-up: run the intake check, claim `RW-REF`, move the item to In Refinement. |
| **Outputs** | `ART-ITEM` (claim, column, labels), `ART-JOURNAL` (Handoff). |
| **Exit criteria** | `RW-INPUT-001` The intake check passes: `RW-TODO-001` to `RW-TODO-003` hold at pick-up time.<br>`RW-INPUT-002` No other research item in Input with the same Domain and without the label `blocked` has a higher priority, or a human Decision designates this item.<br>`RW-INPUT-003` The lead role's claim on `RW-REF` is recorded in `ART-ITEM`. |
| **Constraints** | `RW-INPUT-101` `FW-INPUT-101`, `FW-INPUT-102` and `FW-INPUT-103` apply. |
| **Human gate** | None. The human owner MAY reorder, withdraw (`LB-01`) or abandon (`AB-01`) the item at any time. |
| **Questions & escalation** | None. A deficient brief goes back through `LB-01` with the list of what is missing. A Domain that does not fit the Question is rerouted by a Decision of kind `routing` naming the right Domain, and the human owner is informed. |
| **Failure & loop-back** | `LB-01` to TODO. `AB-01` to Done. |
| **Parallelism** | Any number of items wait. In Refinement depends on this phase. |
| **Labels** | As `FW-INPUT`: sets and clears `blocked` for a dependency that is not in Done; `LB-01` sets `parked`. |

### 3.3 In Refinement (framing)

| Field | Content |
|---|---|
| **ID** | `RW-REF` |
| **Goal** | Produce an `ART-RPLAN` that splits the Question into checkable sub-questions, states the answer criterion of each, and fixes the method and the timebox, such that the investigation starts with no open blocking question. |
| **Owner / participants** | Owner: lead role. Participants: human owner (answers; `G-FRAME`), QA (confirms that each answer criterion can be checked), the owners of the waiting items (what they need), the Code writer (feasibility of a prototype). |
| **Entry criteria** | `RW-INPUT-001` to `RW-INPUT-003` are met; or the item arrives through `LB-60` or `LB-61` with the Decision naming what to change or the trigger that raised the class. |
| **Inputs** | `ART-RBRIEF`, `ART-JOURNAL`, Project Context, the research items in Done, human input. On re-entry: the current `ART-RPLAN` and the evidence already logged. |
| **Activities** | Search the items in Done and the Project Context for earlier answers. Split the Question into sub-questions with priorities and ranks. Write the answer criteria. List the options and comparison criteria when the answer is a choice. Choose the methods. Plan the prototypes and their locations. Allocate the timebox and propose one when the brief says "to be proposed". Write the stop conditions. Evaluate the complexity class. (M, L) Submit `G-FRAME`. |
| **Outputs** | `ART-RPLAN` (`approved` when `G-FRAME` applies, `ready` otherwise); `ART-ITEM` (class, labels). |
| **Exit criteria** | `RW-REF-001` Every section of `ART-RPLAN` is complete (§2.4).<br>`RW-REF-002` Every sub-question traces to the Question, and every element of the Useful answer of the brief is covered by at least one `must` sub-question.<br>`RW-REF-003` Every sub-question has an answer criterion and at least one method.<br>`RW-REF-004` (M, L) A journal Question to QA asking whether each answer criterion can be checked is `answered` and every objection is resolved.<br>`RW-REF-005` The shares allocated to the sub-questions and the synthesis reserve add up to no more than the timebox.<br>`RW-REF-006` The Earlier answers section lists what was found, or "none found" with what was searched.<br>`RW-REF-007` The Classification section is complete and the `complexity:*` label matches it.<br>`RW-REF-008` No journal Question of the item is both `open` and `blocking`.<br>`RW-REF-009` (M, L) A `G-FRAME` Decision `approve` by the human owner names the versions of `ART-RBRIEF` and `ART-RPLAN`, the timebox, the complexity class and the resources allowed for prototypes; `ART-RPLAN` has status `approved`. (S) The three conditions of class S in `RW-CPX-001` are recorded true and `ART-RPLAN` has status `ready`. |
| **Constraints** | `RW-REF-101` No experiment is run and no prototype is created in this phase. Reading needed to frame the Question is allowed and is logged as evidence.<br>`RW-REF-102` The lead role does not change `ART-RBRIEF`; a Question that should be reworded is a journal Question to the human owner.<br>`RW-REF-103` A comparative plan MUST include the current state or "do nothing" among its options.<br>`RW-REF-104` The plan MUST NOT include a method or a resource that the Known constraints of the brief exclude. |
| **Human gate** | `G-FRAME` (M, L), submitted by the lead role. The human owner approves the sub-questions and their priorities, the answer criteria, the methods, the prototype plan with its resources, the timebox and the complexity class, and confirms or rejects each provisional assumption. No response: the item waits with `needs:human-approval`; `stale` after `P-GATE-WINDOW`; nothing is investigated. For class S the gate is waived by rule (`RW-CPX-002`). |
| **Questions & escalation** | To the human owner: the meaning of the Question, which sub-questions matter most, the timebox. To QA: whether an answer criterion can be checked. To the owner of a waiting item: what it needs and by when. While waiting: framing continues on the other sub-questions. |
| **Failure & loop-back** | `LB-60` from `G-FRAME`. `LB-02` to TODO. `AB-01` to Done. An earlier answer that already meets every answer criterion does not end the item: the plan uses `reading` of that answer as its method and the item continues, with the timebox the human set. |
| **Parallelism** | Nothing else runs on the item. In Progress depends on this phase. |
| **Labels** | Sets `phase:framing`, `complexity:*`, `needs:human-approval` (`G-FRAME`), `assumption:pending`. Clears `phase:framing` and `needs:human-approval` on exit. |

### 3.4 In Progress (investigation and synthesis)

| Field | Content |
|---|---|
| **ID** | `RW-PROG` |
| **Goal** | Obtain, within the timebox, the evidence the plan calls for, and produce an `ART-FINDINGS` that answers the Question in the form asked, states its uncertainty and makes a recommendation. |
| **Owner / participants** | Owner: lead role. Participants: Code writer (builds prototypes on request), the other roles (answers in their domain), human owner (answers; `D-TIMEBOX`). |
| **Entry criteria** | `RW-REF-001` to `RW-REF-009` are met; or the item arrives through `LB-62` with the review log entry, or through `LB-63` with the Gate Decision. The lead role holds the claim. |
| **Inputs** | `ART-RPLAN`, `ART-RBRIEF`, `ART-JOURNAL`, Project Context (the environments designated for experiments), the sources and systems the plan names. On re-entry: the current `ART-FINDINGS`. |
| **Activities** | Investigate the sub-questions in rank order by the planned methods. Log each evidence item when it is obtained. Build each prototype in its registered location. Record the checkpoint (M, L). Raise journal Questions. Stop when a stop condition is met or the synthesis reserve is reached. Then write the findings with their confidence, the options comparison, the answer, the recommendation, the uncertainty lists and the proposed follow-up items with their draft briefs. |
| **Outputs** | `ART-FINDINGS` (`ready`); prototypes, in their registered locations; bug items created through `HO-07`. |
| **Exit criteria** | `RW-PROG-001` Every sub-question has a status and, when it is not `answered`, a reason.<br>`RW-PROG-002` Every finding cites at least one evidence item admissible under `RW-EVD-003` and has a confidence that matches `RW-UNC-001`.<br>`RW-PROG-003` Every evidence item has the fields of `RW-EVD-002` and is cited by a finding or marked "not used" with a reason.<br>`RW-PROG-004` The Answer has the form the Useful answer asks for, states the overall status, and every statement in it cites a finding ID.<br>`RW-PROG-005` The Recommendation and Uncertainty sections are complete (`RW-REC-001`, `RW-UNC-003`).<br>`RW-PROG-006` The Prototype register lists every prototype created, with its location and revision, or "none".<br>`RW-PROG-007` No evidence item is dated after the expiry of the timebox in force.<br>`RW-PROG-008` (M, L) A checkpoint entry exists when the working time used passed `P-TIMEBOX-CHECKPOINT` of the timebox.<br>`RW-PROG-009` Every proposed follow-up item has a draft brief that is intake-complete for its type, or the section says "none".<br>`RW-PROG-010` No journal Question whose answer belongs in `ART-FINDINGS` is both `open` and `blocking`, and `ART-FINDINGS` has status `ready`. |
| **Constraints** | `RW-PROG-101` No `ART-CHANGE` is created, and nothing is placed on the trunk, on an integration line or on a change line of any item (`RW-PRT-003`).<br>`RW-PROG-102` The lead role investigates only the sub-questions of the plan. A new question becomes a proposed follow-up item; a defect becomes a bug item at once (`HO-07`).<br>`RW-PROG-103` Experiments run only in environments the Project Context designates for them, and use only the resources and data that `G-FRAME` approved, or for class S those the brief does not exclude.<br>`RW-PROG-104` Evidence that contradicts a finding MUST be logged and cited by that finding.<br>`RW-PROG-105` The lead role does not act on its own recommendation. |
| **Human gate** | None to work in this column. Decision points: `D-TIMEBOX`, `D-AMEND-SCOPE`, `D-PAUSE`. No response to `D-TIMEBOX`: the timebox in force stands. |
| **Questions & escalation** | To the role that owns a domain: facts about the project's system, design or product. To the human owner: access to a source or a resource, and anything `FW-QST-003` routes to a human. An answer used as support is logged as an evidence item of type `testimony`. While waiting: the other sub-questions continue; when none remains, the lead role writes a Handoff of reason `interruption` and the clock is suspended (`RW-TBX-007`). |
| **Failure & loop-back** | A method that fails (a source is unavailable, a prototype cannot be built): the lead role changes the method by a Decision, or requests `D-TIMEBOX`. `LB-61` to In Refinement, on a reframing or when the class is raised from S. Timebox expiry is not a failure: the item proceeds under `RW-TBX-005`. `AB-01` to Done. |
| **Parallelism** | Sub-questions with no dependency between them MAY be investigated concurrently. In Review depends on this phase. |
| **Labels** | Sets `phase:investigation`; clears it on exit and clears `rework`. The harness sets `timebox:expired`. Sets `blocked` when a resource the plan needs is unavailable. |

### 3.5 In Review (findings review)

| Field | Content |
|---|---|
| **ID** | `RW-REV` |
| **Goal** | Establish independently that every claim of the answer and of the recommendation follows from evidence that can be retrieved, and that the stated confidence is the one the evidence supports. |
| **Owner / participants** | Owner: the reviewer (QA; the Architect when QA is the lead role). Participants: lead role (answers, rework), Security analyst (when the recommendation touches a security-sensitive surface), the owners of the waiting items (whether the answer has the form they need). |
| **Entry criteria** | `RW-PROG-001` to `RW-PROG-010` are met; the reviewer holds the claim and did not author any part of `ART-FINDINGS`. |
| **Inputs** | `ART-FINDINGS`, `ART-RPLAN`, `ART-RBRIEF`, the evidence the log points to, the prototypes, earlier review log entries. |
| **Activities** | Run the checks of `RW-REV-001`. Retrieve the evidence. Run again at least one experiment per experimental finding that supports the recommendation. Recompute each confidence. Record review findings with a severity. Obtain the Security analyst's answer when required. Record the verdict in the Review log. On `pass`, request `G-OUTCOME`. |
| **Outputs** | `ART-FINDINGS` (Review log entry); the `G-OUTCOME` request. |
| **Exit criteria** | `RW-REV-001` A Review log entry exists for the current version of `ART-FINDINGS` with a result, "yes", "no" or "not applicable" with a reason, for each check: (a) every evidence item cited by a finding that supports the Answer or the Recommendation was retrieved, or run again; (b) for each such finding that rests on an experiment, at least one experiment was run again and gave a result within the spread the finding states, or "not run again" with the reason; (c) every confidence matches `RW-UNC-001`; (d) every statement of the Answer and of the Recommendation cites a finding that supports it; (e) every evidence item is cited or marked "not used", and every contradicting item is cited by the finding it contradicts; (f) when the plan is comparative, every option is assessed on every `must` comparison criterion; (g) the Answer has the form the Useful answer asks for; (h) every sub-question status matches `RW-UNC-002`; (i) every proposed follow-up item has an intake-complete draft; (j) the Prototype register matches the prototypes that exist.<br>`RW-REV-002` The verdict is `pass` only if every check is "yes" or "not applicable", and no review finding of severity `blocker` or `major`, of this or an earlier round, has status `open`.<br>`RW-REV-003` When the Recommendation touches a security-sensitive surface (§1.6 of the feature workflow): a journal Question to the Security analyst about it is `answered` and every objection is resolved or listed in the Uncertainty section.<br>`RW-REV-004` A `G-OUTCOME` request is issued, with the content `RW-HUM-003` requires. |
| **Constraints** | `RW-REV-101` The reviewer does not edit any section of `ART-FINDINGS` other than the Review log, and does not add evidence; it records a review finding.<br>`RW-REV-102` The verdict rests on the checks of `RW-REV-001` only. A sub-question that is `unanswered`, or a confidence that is `low`, is not a reason for `changes-requested` when it is stated as such.<br>`RW-REV-103` A reviewer who disagrees with a recommendation that passes the checks records a dissent in the Review log; it is presented at `G-OUTCOME` and does not block the verdict. |
| **Human gate** | None. `D-WAIVER` when a review finding is to be accepted as it stands. `D-DISPUTE` after `P-REWORK-LIMIT` rounds (`FW-GEN-009`). |
| **Questions & escalation** | To the lead role: how an evidence item supports a finding. A disagreement on a review finding: one exchange in `ART-JOURNAL`, then the human owner (`D-DISPUTE`). While waiting: the other checks continue; the verdict is not issued. |
| **Failure & loop-back** | `LB-62` to In Progress on `changes-requested` or `not-reviewable`. A defect observed during the review: `HO-07`. `AB-01` to Done. |
| **Parallelism** | Nothing else runs on the item. Ready for Release depends on this phase. |
| **Labels** | Sets `phase:findings-review`; clears it when the verdict is recorded. Sets `rework` on `changes-requested` or `not-reviewable`. On `pass` sets `needs:human-approval` (`G-OUTCOME`). |

### 3.6 Ready for Release (awaiting the decision)

| Field | Content |
|---|---|
| **ID** | `RW-RFR` |
| **Goal** | Obtain an informed human decision on the answer and on the recommendation. |
| **Owner / participants** | Owner: human owner. Participants: lead role and reviewer (answers about `ART-FINDINGS`). |
| **Entry criteria** | `RW-REV-001` to `RW-REV-004` are met. |
| **Inputs** | `ART-FINDINGS`, `ART-RBRIEF`, `ART-RPLAN`, `ART-JOURNAL`. |
| **Activities** | Wait for the human owner. Answer the human owner's questions in `ART-JOURNAL`. Record the Decision. |
| **Outputs** | A `G-OUTCOME` Decision in `ART-JOURNAL`; `ART-ITEM` (open gate, column); `ART-RPLAN` (`approved`, class S). |
| **Exit criteria** | `RW-RFR-001` A `G-OUTCOME` Decision `accept` by the human owner names the `ART-FINDINGS` version, states `adopted` or `not-adopted` for the Recommendation, and states `adopt` or `decline` for each proposed follow-up item.<br>`RW-RFR-002` (S) The same Decision names the `ART-RPLAN` version and the complexity class, and confirms or rejects each provisional assumption. |
| **Constraints** | `RW-RFR-101` `ART-FINDINGS` is not edited in this column, except its Review log; information the human owner asks for is given in `ART-JOURNAL`.<br>`RW-RFR-102` Only the human owner decides; no delay, reminder count or rule accepts in their place (`FW-HUM-005`).<br>`RW-RFR-103` No role acts on the Recommendation, creates a proposed follow-up item or delivers the answer to a waiting item before the Decision (`RW-REC-004`). |
| **Human gate** | Yes: `G-OUTCOME` (§4.9). No response: the item stays here with `needs:human-approval`; `stale` after `P-GATE-WINDOW`; the waiting items stay as they are. |
| **Questions & escalation** | Questions come from the human owner to the roles; a role answers before any new work (`FW-QST-006`). Roles raise no journal Question here. |
| **Failure & loop-back** | `LB-63` to In Progress. `AB-01` to Done. A rejected provisional assumption sends the item back through `LB-63`. |
| **Parallelism** | Other items are unaffected. In Release depends on this phase. |
| **Labels** | Holds `needs:human-approval` from entry; clears it and `stale` on the Decision. |

### 3.7 In Release (disposition)

| Field | Content |
|---|---|
| **ID** | `RW-REL` |
| **Goal** | Carry out the human's decision: create the adopted follow-up items, deliver the answer to the waiting items, dispose of every prototype, and leave nothing behind. |
| **Owner / participants** | Owner: lead role. Participants: human owner (`D-CLEANUP`), Code writer (removes prototypes it built), Doc writer (through `EXT-DISPOSITION`). |
| **Entry criteria** | `RW-RFR-001` and `RW-RFR-002` are met. |
| **Inputs** | `ART-FINDINGS`, the `G-OUTCOME` Decision, `ART-RBRIEF` (waiting items), Project Context. |
| **Activities** | 1. Create an item in TODO for each proposal answered `adopt` (`HO-06`, `HO-08`).<br>2. Deliver the answer to each waiting item (`HO-10`).<br>3. Dispose of each prototype (`RW-PRT-005`), with a human confirmation where `D-CLEANUP` requires one.<br>4. Run the `EXT-DISPOSITION` steps.<br>5. Write `ART-CLOSURE`. |
| **Outputs** | `ART-CLOSURE`; `ART-FINDINGS` (disposition column of the Prototype register); new items in TODO; an entry in the `ART-JOURNAL` of each waiting item. |
| **Exit criteria** | `RW-REL-001` An item exists in TODO for each proposal answered `adopt`, with the draft and the links its hand-off requires.<br>`RW-REL-002` The `ART-JOURNAL` of each waiting item holds the entry `HO-10` requires, or the brief lists none.<br>`RW-REL-003` Every prototype of the register has disposition `removed`, or `archived` with a Decision ID, and the resources it created are released.<br>`RW-REL-004` No revision of a prototype is contained in the trunk or in an integration line or change line of any item.<br>`RW-REL-005` Every `EXT-DISPOSITION` step has a recorded result: `done`, or `failed` with a human Decision accepting it.<br>`RW-REL-006` `ART-CLOSURE` is complete (§2.16 of the feature workflow) with resolution `concluded`. |
| **Constraints** | `RW-REL-101` No item is created for a proposal answered `decline`.<br>`RW-REL-102` The lead role does not promote the items it creates (`FW-TODO-101`).<br>`RW-REL-103` No shared or remote line is removed without a human confirmation (`FW-REL-103`).<br>`RW-REL-104` Once the item is in this column it cannot be abandoned or returned to Ready for Release. |
| **Human gate** | No new gate: `G-OUTCOME` covers the disposition. Decision point: `D-CLEANUP`. No response: the prototype is kept and its checklist entry stays open. |
| **Questions & escalation** | To the owner of a waiting item: where the answer belongs in its artifacts. To the human owner: the confirmations of `D-CLEANUP`. While waiting: the other activities continue. |
| **Failure & loop-back** | None backward. A draft brief found incomplete when its item is created is completed in place by the lead role. |
| **Parallelism** | Activities 1 to 4 MAY run concurrently. Done depends on this phase. |
| **Labels** | Sets `phase:disposition`; clears it on exit. Sets `needs:human-approval` at `D-CLEANUP`. The harness clears `timebox:expired` on entry. |

### 3.8 Done

| Field | Content |
|---|---|
| **ID** | `RW-DONE` |
| **Goal** | Hold closed research items with a complete and immutable record that later items can find and cite. |
| **Owner / participants** | Owner: human owner. Participants: none. |
| **Entry criteria** | Resolution `concluded`: `RW-REL-001` to `RW-REL-006` are met. Resolution `abandoned` (`AB-01`): a human Decision of kind `abandon` exists, and the owner of the phase the item was in has written an `ART-CLOSURE` with resolution `abandoned` whose clean-up checklist is complete, prototypes included, and has recorded in the `ART-JOURNAL` of each waiting item that no answer will come. |
| **Inputs** | `ART-CLOSURE`, `ART-ITEM`, `ART-JOURNAL`. |
| **Activities** | Those of `FW-DONE`. |
| **Outputs** | `ART-ITEM` (final). Every artifact of the item becomes terminal. |
| **Exit criteria** | None: Done is terminal. The item is closed when `FW-DONE-001`, `FW-DONE-003` and `FW-DONE-004` hold and:<br>`RW-DONE-001` The labels are as `RW-LBL-003` requires. |
| **Constraints** | `RW-DONE-101` `FW-DONE-101` and `FW-DONE-102` apply. A question that needs more work is a new item (`HO-08`). |
| **Human gate** | None. |
| **Questions & escalation** | None. |
| **Failure & loop-back** | None. |
| **Parallelism** | Not applicable. |
| **Labels** | Clears and keeps what `RW-LBL-003` states. |

---

## 4. Cross-cutting requirements

Only what differs from or adds to §4 of the feature workflow.

### 4.1 General

- **RW-GEN-001** These requirements of the feature workflow apply to research items through the reading rule (`RW-GEN-002`): `FW-GEN-001` to `FW-GEN-004`, `FW-GEN-006` and `FW-GEN-008` to `FW-GEN-012`, with the allowed transitions being those of §1.4 and §1.5; §4.2 (`FW-QST-001` to `FW-QST-009`); `FW-TRC-001` and `FW-TRC-009`; `FW-CPX-003`, `FW-CPX-006` and `FW-CPX-008`; §4.5 (`FW-RES-001` to `FW-RES-008`); §4.6 (`FW-LBL-001` to `FW-LBL-005`); §4.7.3 (`FW-HUM-002` to `FW-HUM-008`); `FW-EXT-001` to `FW-EXT-008`, for the hook `EXT-DISPOSITION`; and the parameters `P-QUESTION-WINDOW`, `P-GATE-WINDOW`, `P-REMINDERS` and `P-REWORK-LIMIT`. `FW-GEN-005`, the rest of §4.3 and §4.4, and the hooks of §4.8 do not apply: a research item has no increment, no criterion and no release. `FW-HUM-001` reads: the gates and decision points of §4.9 are the only places where this workflow requires a human.
- `RW-GEN-002` is the reading rule, stated in §2.2.
- **RW-GEN-003** *Lead role.* The lead role of a research item is fixed by the Domain of its brief: `product`, the Product manager; `design`, the Designer; `technical`, the Architect; `security`, the Security analyst; `quality`, QA; `documentation`, the Doc writer. The reviewer is QA, or the Architect when QA is the lead role. The lead role is accountable for `RW-REF`, `RW-PROG` and `RW-REL`; a Question that spans several domains has one Domain, and the other roles contribute through journal Questions.
- **RW-GEN-004** *Traceability.* This chain MUST be navigable in both directions from the artifacts alone: Question → sub-question → evidence item → finding → Answer and Recommendation → `G-OUTCOME` Decision → follow-up items and entries in the waiting items.
- **RW-GEN-005** The `ART-FINDINGS` of an item in Done MUST remain retrievable by the roles framing later items (`RW-REF-006`). A later item cites it as an evidence item of grade B, with its date; it does not copy its conclusions without that citation.
- **RW-GEN-006** A research item changes no code, configuration or dependency manifest on the trunk. The only content it adds to a project's repository is its own artifacts, where the project stores artifacts there.

### 4.2 Timebox

- **RW-TBX-001** Every research item in In Progress has exactly one timebox in force: a duration in working time and, optionally, an effort budget in the unit the Project Context defines. It expires when the first limit is reached. The clock starts when the item enters In Progress.
- **RW-TBX-002** Only a human fixes or changes a timebox: in `ART-RBRIEF` at `G-INTAKE` for class S, at `G-FRAME` for classes M and L, and afterwards through `D-TIMEBOX`. The lead role proposes and never extends.
- **RW-TBX-003** The timebox covers the whole of In Progress, synthesis included. The lead role MUST stop gathering evidence and start writing `ART-FINDINGS` no later than the moment when `P-SYNTHESIS-RESERVE` of the timebox remains.
- **RW-TBX-004** (M, L) When the working time used reaches `P-TIMEBOX-CHECKPOINT` of the timebox, the lead role records a checkpoint entry in `ART-JOURNAL`: the status of each sub-question and a forecast, `on-track` or `at-risk`. A forecast `at-risk` MUST come with a `D-TIMEBOX` request that offers: extend to a stated limit; narrow, by dropping named sub-questions (a scope amendment); or continue to the end of the timebox as it is.
- **RW-TBX-005** *Expiry.* When the timebox expires, the harness sets `timebox:expired`. The lead role MUST NOT gather further evidence, and completes `ART-FINDINGS` from the evidence already logged: each sub-question it could not finish is `partially-answered` or `unanswered` with the reason "timebox". The item then goes to review as any other. Expiry is a normal outcome and is not a failure of the lead role.
- **RW-TBX-006** After expiry, rework requested by the reviewer (`LB-62`) or by the human (`LB-63`, `request-changes`) is limited to analysis and presentation of the evidence already logged. New evidence needs a `D-TIMEBOX` Decision that extends the timebox.
- **RW-TBX-007** The clock is suspended while the item carries `needs:human-answer` or `needs:human-approval` and the lead role's latest `ART-JOURNAL` entry is a Handoff of reason `interruption`, and while the item is outside In Progress.
- **RW-TBX-008** When every answer criterion is met before the timebox ends, the lead role stops and writes `ART-FINDINGS`. The remaining time MUST NOT be spent on questions outside the plan.
- **RW-TBX-009** Each extension is a `D-TIMEBOX` Decision that states the new limit. `ART-FINDINGS` lists every extension, and the `G-OUTCOME` request states the original timebox, the extensions and the time used.

### 4.3 Evidence standard

- **RW-EVD-001** Every finding MUST cite at least one evidence item. A statement with no evidence item is a hypothesis: it MAY appear in the Uncertainty section and MUST NOT appear in the Findings, the Answer or the rationale of the Recommendation.
- **RW-EVD-002** An evidence item has: an ID `EV-nn`; a type and the grade that follows from it; what it is; a reference precise enough to retrieve it (a location with its version or access date, a file with its revision, a journal Question ID); the date it was obtained; the role that obtained it; and, for an experiment or an observation, the procedure, the environment, the inputs, the number of runs and the location of the raw results.

  | Grade | Types |
  |---|---|
  | A | An `experiment` (a prototype run, a benchmark, a test) run at least twice with its results recorded; an `observation` of the project's own system or data at a named revision or date |
  | B | A `primary-source`: the documentation, specification, source code or published data of the thing the claim is about, at a stated version; the `ART-FINDINGS` of an item in Done; an experiment run once |
  | C | A `secondary-source`: an article, a comparison or an answer written by a third party; a `testimony`: the recorded answer of a human or of a role |

- **RW-EVD-003** An evidence item is admissible only when the reviewer can retrieve it from its reference, or run it again from its procedure. What the investigating role recalls without a retrievable source is not evidence, whatever its confidence in it.
- **RW-EVD-004** A finding that states a quantity MUST give the value, the unit, the conditions (environment, input size, version), the number of runs and the spread between the lowest and the highest result.
- **RW-EVD-005** Every evidence item obtained MUST be logged, including the ones that contradict the direction the investigation is taking. Each is cited by a finding or marked "not used" with a reason.
- **RW-EVD-006** In a comparison, every option is assessed on the same criteria, and each cell cites a finding or says "not assessed".
- **RW-EVD-007** The raw results of an experiment MUST remain retrievable after the prototype that produced them is removed.

### 4.4 Stating uncertainty

- **RW-UNC-001** Every finding has a confidence, derived as follows. A contradicting evidence item is *resolved* when the finding states, citing evidence, why it does not apply.

  | Confidence | Rule |
  |---|---|
  | `high` | At least two evidence items of grade A or B that were obtained independently of each other (different experiments, or sources with different authors), and no unresolved contradicting item |
  | `medium` | One evidence item of grade A or B, or at least two grade C items from different sources that agree; and no unresolved contradicting item of grade A or B |
  | `low` | Any other finding with at least one admissible evidence item |

- **RW-UNC-002** A sub-question is `answered` when its findings give an answer in the form of its answer criterion, rest on evidence of at least the grade it names and reach the confidence it requires; `partially-answered` when at least one finding addresses it and the criterion is not met; `unanswered` otherwise.
- **RW-UNC-003** The Uncertainty section has four lists: the assumptions the answer depends on; what was not investigated, each entry with its reason (out of scope, timebox, resource unavailable); the known unknowns; and the conditions that would change the Recommendation.
- **RW-UNC-004** The confidence of the Recommendation is the lowest confidence among the findings its rationale cites.
- **RW-UNC-005** The Answer and the Recommendation express uncertainty only through the confidence labels, the sub-question statuses and the Uncertainty section. An unquantified qualifier ("probably", "should be fine", "seems") MUST NOT replace them.
- **RW-UNC-006** "No recommendation: the evidence does not support one" is a valid Recommendation, and `unanswered` is a valid overall status. Neither prevents the item from reaching Done.

### 4.5 Approval of a recommendation

- **RW-REC-001** The Recommendation names exactly one of: an option among those compared; "no change"; or "no recommendation" (`RW-UNC-006`). It gives a rationale in which every statement cites a finding, its confidence (`RW-UNC-004`), the consequences of following it (the work it implies as proposed follow-up items, the risks, whether it can be undone) and the consequences of not following it.
- **RW-REC-002** Only the human owner approves, at `G-OUTCOME`. Accepting the answer and adopting the Recommendation are two separate statements of the same Decision: the human MAY accept the answer and not adopt the Recommendation.
- **RW-REC-003** The Decision covers exactly the `ART-FINDINGS` version it names (`FW-HUM-006`), and states `adopt` or `decline` for each proposed follow-up item.
- **RW-REC-004** Before the Decision, no role acts on the Recommendation, creates a proposed follow-up item or records the answer in a waiting item. A bug item created through `HO-07` is not a proposed follow-up item and does not wait.
- **RW-REC-005** Adopting a proposed follow-up item creates it in TODO and commits nothing more: it enters its pipeline only through its own `G-INTAKE`, which the human MAY give in the same response.
- **RW-REC-006** A role that later relies on the answer cites the `ART-FINDINGS` version and the finding IDs, and carries over their confidence and limits of validity.

### 4.6 Prototype code

- **RW-PRT-001** A prototype is throwaway: it exists to produce evidence and is removed when the item closes, unless a human keeps it as a reference (`RW-PRT-005`).
- **RW-PRT-002** Every prototype MUST be recorded in the Prototype plan before it is built and in the Prototype register once it exists, with its location. That location MUST be isolated from the trunk and from every integration line and change line.
- **RW-PRT-003** No prototype revision is integrated into the trunk, an integration line or a change line, by this item or by any other. A research item creates no `ART-CHANGE`.
- **RW-PRT-004** A prototype MUST NOT run in an environment that serves real users, and MUST NOT use production credentials, personal data or regulated data unless the item is class L and the `G-FRAME` Decision allows it by name. A dependency a prototype needs is not added to the project's own dependency manifests.
- **RW-PRT-005** *Disposal.* In `RW-REL`, or when the item is abandoned, each prototype is `removed`, together with the environments and resources it created, or `archived`: kept read-only, outside the trunk, marked as not for production, on a `D-CLEANUP` Decision of the human owner. Removing a shared or remote line needs that human's confirmation (`FW-REL-103`); without a response the prototype is kept and the item does not reach Done.
- **RW-PRT-006** *Path to production.* What a prototype demonstrated reaches production only through a feature or bug item created by a hand-off. That item MAY cite an archived prototype in the References of its brief. Its change sets are written on its own change lines and meet the full bar and the three reviews; code taken from a prototype is treated as newly written.
- **RW-PRT-007** A prototype is not reviewed as code. The review checks what it proved: its procedure, its results and whether they can be obtained again (`RW-REV-001` (b)).

### 4.7 Scaling with the size of the question

- **RW-CPX-001** A research item has one complexity class and carries the matching `complexity:*` label of the feature workflow, so that the model and effort policy reads all three item types the same way (`FW-CPX-008`). The triggers are specific to research.

  | Class | Rule | Triggers |
  |---|---|---|
  | **L** | At least one L trigger is true | L1: the timebox exceeds `P-L-TIMEBOX`. L2: a prototype needs a resource with a cost, a licence or an access that the Project Context does not already grant. L3: the evidence needs personal or regulated data, or a production system |
  | **S** | No L trigger is true and every S condition is true | S1: `ART-RBRIEF` states a timebox of at most `P-QUICK-TIMEBOX`, fixed by the human at `G-INTAKE`. S2: `ART-RPLAN` plans no prototype. S3: the plan uses no method or resource the Known constraints exclude |
  | **M** | Otherwise | |

- **RW-CPX-002** Phases apply per class as follows.

  | Phase or gate | S | M | L | Who decides a skip |
  |---|---|---|---|---|
  | `G-INTAKE` | Required; fixes the timebox | Required | Required | Never skipped |
  | `RW-REF` | Required; one sub-question allowed; `RW-REF-004` omitted | Required | Required | Never skipped |
  | `G-FRAME` | Waived by rule | Required | Required | Fixed by the class |
  | Checkpoint (`RW-TBX-004`) | None | Required | Required | Fixed by the class |
  | `RW-PROG` | Required | Required | Required | Never skipped |
  | `RW-REV` | Required | Required | Required | Never skipped |
  | `G-OUTCOME`, `RW-REL` | Required | Required | Required | Never skipped |

- **RW-CPX-003** The lead role sets the class in `RW-REF`. The human owner confirms it at `G-FRAME`, or at `G-OUTCOME` for class S. A role that observes a trigger of a higher class raises it at once (`FW-CPX-003`); a class S item raised to M or L returns to `RW-REF` through `LB-61` (b), and `G-FRAME` is passed before any further evidence is gathered.
- **RW-CPX-004** *Smallest path.* A class S research item crosses three phases between `G-INTAKE` and the decision (framing, investigation, review), two human gates (`G-INTAKE`, `G-OUTCOME`) and three artifacts of its own (`ART-RBRIEF`, `ART-RPLAN`, `ART-FINDINGS`), of which the first two MAY be one document. The smallest feature path crosses four refinement sub-phases, three gates and six artifacts before any change is written.

### 4.8 Labels

- **RW-LBL-001** Every label of `FW-LBL-001` that can apply keeps its meaning on a research item: `needs:*`, `assumption:pending`, `blocked`, `rework` (on the item), `stale`, `complexity:*`, `security-sensitive` (set by the lead role or the Security analyst when the Question or the Recommendation touches a security-sensitive surface), `waiver`, `parked`, `abandoned`. These are added.

  | Label | On | Meaning | Set by | Cleared by |
  |---|---|---|---|---|
  | `phase:framing`, `phase:investigation`, `phase:findings-review`, `phase:disposition` | Item | The phase is active | Its owner, at the claim | Its owner, at exit or loop-back |
  | `timebox:expired` | Item | The timebox in force has expired and no Decision has extended it | Harness | Harness, when a `D-TIMEBOX` Decision extends the timebox, or when the item enters In Release or Done |

- **RW-LBL-002** These invariants hold in addition to `FW-LBL-003`: an item has exactly one `complexity:*` label from the exit of `RW-REF` on; `timebox:expired` is set if and only if the timebox in force has expired and the item is in In Progress, In Review or Ready for Release.
- **RW-LBL-003** A research item in Done carries the labels `FW-LBL-004` allows and none of the labels added above.

### 4.9 Human interaction

- **RW-HUM-001** The gates of a research item are `G-INTAKE`, `G-FRAME` and `G-OUTCOME`. Its decision points are `D-QUESTION`, `D-AMEND-SCOPE`, `D-WAIVER`, `D-CLASS`, `D-DISPUTE`, `D-PARK`, `D-PAUSE`, `D-ABANDON` and `D-CLEANUP` of the feature workflow, read through `RW-GEN-002`, plus `D-TIMEBOX`.

  | Gate | Transition | Classes | Requested by | What the human approves | Outcomes | No response |
  |---|---|---|---|---|---|---|
  | `G-FRAME` | In Refinement → In Progress | M, L | Lead role | The stated versions of `ART-RBRIEF` and `ART-RPLAN`: the sub-questions and their priorities, the answer criteria, the methods, the prototype plan and its resources, the timebox, the complexity class, each provisional assumption | `approve`; `request-changes` (`LB-60`); `park` (`LB-02`); `abandon` | The item waits. `stale` after `P-GATE-WINDOW`. Nothing is investigated |
  | `G-OUTCOME` | Ready for Release → In Release | All | Reviewer, on a `pass` verdict | The named version of `ART-FINDINGS` as the answer to the Question; whether the Recommendation is adopted; which proposed follow-up items are created | `accept`, with `adopted` or `not-adopted` and `adopt` or `decline` per proposal; `request-changes` (`LB-63`); `extend`, with a `D-TIMEBOX` Decision (`LB-63`); `abandon` | The item waits. `stale` after `P-GATE-WINDOW`. Nothing is created and no waiting item is answered |

  | ID | When it arises | What the human decides | While waiting, and on no response |
  |---|---|---|---|
  | `D-TIMEBOX` | The lead role forecasts `at-risk` (`RW-TBX-004`), needs new evidence after expiry (`RW-TBX-006`), or the human answers `extend` at `G-OUTCOME` | Extend to a stated limit, narrow by dropping named sub-questions, or keep the timebox as it is | The timebox in force stands; the work continues to its expiry |

- **RW-HUM-002** `G-INTAKE` applies to research items as the feature workflow defines it. For a class S item it is also the human's approval of the timebox stated in the brief.
- **RW-HUM-003** A `G-OUTCOME` request contains, in addition to what `FW-HUM-003` requires: the Question; the Answer with its overall status; the status of each sub-question; the Recommendation with its confidence; the count of findings by confidence; the proposed follow-up items; the original timebox, the extensions and the time used, and whether the timebox expired; the reviewer's verdict and any dissent; the waiting items; and, for class S, the `ART-RPLAN` version, the class and the provisional assumptions to confirm.

### 4.10 Extension point and project parameters

One hook is added to those of §4.8 of the feature workflow. `FW-EXT-001` to `FW-EXT-008` apply to it.

| Hook | Runs in | Typical use | Effect on the host phase |
|---|---|---|---|
| `EXT-DISPOSITION` | `RW-REL`, after the `G-OUTCOME` Decision | Publishing the findings in the project's knowledge base, writing an architecture decision record, notifying the people the decision concerns | Its result is recorded in `ART-CLOSURE` (`RW-REL-005`) |

The parameters `P-QUESTION-WINDOW`, `P-GATE-WINDOW`, `P-REMINDERS` and `P-REWORK-LIMIT` of the feature workflow apply. These are added; the defaults are assumptions (`A-74`).

| Parameter | Meaning | Default |
|---|---|---|
| `P-QUICK-TIMEBOX` | Largest timebox of a class S research item | 1 working day |
| `P-L-TIMEBOX` | Timebox above which a research item is class L | 5 working days |
| `P-TIMEBOX-CHECKPOINT` | Share of the timebox at which the checkpoint entry is due | 50% |
| `P-SYNTHESIS-RESERVE` | Share of the timebox reserved for writing `ART-FINDINGS` | 20% |

---

## 5. Hand-offs to other workflows

The three rules stated at the head of §5 of the bug workflow apply to every hand-off below: the creating role links the new item to its source and records a Handoff; the new item takes the source item's human owner; and creating an item commits nothing before its own `G-INTAKE`. `HO-05` (a bug that cannot be fixed without research) is defined in [bug-workflow.md](bug-workflow.md) §5; its research item starts in `RW-TODO` and returns its answer through `HO-10`.

| ID | From → to | Trigger | Decided by | Created by | Carried to the new item | The new item starts in | The source item |
|---|---|---|---|---|---|---|---|
| `HO-06` | Research → Feature | `G-OUTCOME` is answered `accept` with `adopt` for a proposed follow-up item of type `feature` | Human owner (`G-OUTCOME`); then `G-INTAKE` | Lead role, in `RW-REL` | A draft `ART-BRIEF` that is intake-complete (§2.4 of the feature workflow): Intent and Desired outcome citing the finding IDs they rest on; Problem; Known constraints, including the confidence and the limits of validity of those findings; Dependencies; References to the `ART-FINDINGS` version and to any archived prototype, as reference material only (`RW-PRT-006`) | `FW-TODO` | Continues to Done. One research item MAY create several feature items |
| `HO-07` | Research → Bug | During `RW-PROG` or `RW-REV`, a role observes a behaviour that satisfies the defect test (`BW-GEN-002`) | The observing role (creation); the human owner (`G-INTAKE` or `D-EXPEDITE`) | The observing role, at once, without waiting for `G-OUTCOME` | A draft `ART-BUG`: Summary, Observed behaviour, Expected behaviour with its source, Where observed, Steps, and as Evidence the evidence items concerned, copied with their references; as origin, the research item | `BW-TODO`, awaiting `BW-TODO-TRIAGE` | Continues. `ART-FINDINGS` lists the bug item |
| `HO-08` | Research → Research | `G-OUTCOME` is answered `accept` with `adopt` for a proposed follow-up item of type `research`: a sub-question left `unanswered`, or a new question met during the investigation | Human owner (`G-OUTCOME`); then `G-INTAKE` | Lead role, in `RW-REL` | A draft `ART-RBRIEF` that is intake-complete, with this item's `ART-FINDINGS` version as Known material and its waiting items carried over when the new Question is what they still wait for | `RW-TODO` | Continues to Done |
| `HO-09` | Feature → Research | The owner of a refinement sub-phase of a feature cannot complete it because of a question that no role can answer from the artifacts and the Project Context, and that one bounded evaluation with the throwaway code `FW-REF-TECH-102` allows did not settle. It raises a blocking Question to the human owner stating what is unknown, what was tried and what a research item would have to answer, and the human owner answers that a research item is to be opened | Human owner (the answer to that Question; then `G-INTAKE` of the research item) | The sub-phase owner, on that answer | A draft `ART-RBRIEF`: the Question, taken from the journal Question with its context and options; as Decision to inform, the artifact section the answer belongs in, with the feature as waiting item; the Domain; the Useful answer; a proposed Timebox; the feature's deadline as a Known constraint; the feature's artifacts as Known material | `RW-TODO` | Waits by the feature workflow's own rules: the sub-phases that do not depend on the answer continue, the others are `blocked`, and when none can progress the item is parked through `LB-02` (b) |
| `HO-10` | Research → the waiting items, of any workflow | `G-OUTCOME` is answered `accept` on a research item whose brief lists waiting items | Human owner (`G-OUTCOME`) | Nothing is created. The lead role, in `RW-REL`, records in each waiting item's `ART-JOURNAL` the answer to the originating journal Question (`FW-QST-007`) | The answer in the form asked, the `ART-FINDINGS` version, the finding IDs with their confidence and limits of validity, the overall status and, when it is not `answered`, what remains unknown | Not applicable | Continues to Done. In each waiting item, the owner of the blocked phase clears `blocked` and resumes; a parked feature is promoted again by its human owner through `G-INTAKE`; when the answer is not `answered`, that owner raises a journal Question to its human owner on how to proceed |

A research item never moves into another workflow itself, and never becomes an implementation: whatever must be built is a new feature or bug item.

---

## 6. Assumptions and open questions

### 6.1 Settled with the human owner

Decided on 2026-12-02, before this specification was written. They are not assumptions.

| Decision | Affects |
|---|---|
| A research item crosses all eight columns, re-read: In Refinement is framing, In Progress is investigation, In Review is the findings review, Ready for Release awaits the human decision, In Release is disposition | §1.4, §3 |
| The gates are `G-INTAKE`, `G-FRAME` and `G-OUTCOME`. `G-FRAME` is waived for quick research: a timebox of one working day or less and no prototype | §4.7, §4.9 |

### 6.2 Assumptions

| ID | Assumption | Rationale | Affects |
|---|---|---|---|
| `A-60` | No researcher role exists: the lead role is derived from the Domain named in the brief | The brainstorming lists no such role, and the answer belongs in the artifacts of the role that owns the domain (`FW-QST-003`) | `RW-GEN-003` |
| `A-61` | The reviewer is QA, or the Architect when QA leads. The review checks evidence and reasoning, not whether the reviewer agrees | QA already owns evidence and verifiability; an objective checklist does not need a domain expert | `RW-REV`, `RW-REV-102` |
| `A-62` | Investigation and synthesis are one phase, and each column holds one phase | One role does both under one timebox; fewer phases keep a narrow question cheap | §3.4 |
| `A-63` | A timebox is a duration in working time, optionally with an effort budget, and its clock is suspended while the lead role can only wait for a human | A duration is the one limit every project can measure; waiting for a human should not consume the budget | `RW-TBX-001`, `RW-TBX-007` |
| `A-64` | The timebox covers synthesis, with a reserve of 20% | Otherwise an expired timebox would leave evidence and no report | `RW-TBX-003` |
| `A-65` | When the timebox expires the item reports what is known and goes to review; only a human extends it | The purpose of a timebox is to force a decision on whether more effort is worth it | `RW-TBX-005`, `D-TIMEBOX` |
| `A-66` | Evidence has three grades, and what a role recalls without a retrievable source is not evidence | An agent's unsupported statement cannot be told from a wrong one by a reviewer | `RW-EVD-002`, `RW-EVD-003` |
| `A-67` | Confidence has three levels derived mechanically from the grades and the number of independent items | The reviewer can recompute it without judging the subject | `RW-UNC-001` |
| `A-68` | Accepting the answer and adopting the recommendation are separate, and adoption creates items in TODO without promoting them | A human can trust the findings and still choose otherwise; committing capacity stays a `G-INTAKE` decision | `RW-REC-002`, `RW-REC-005` |
| `A-69` | The answer reaches the waiting items only after `G-OUTCOME` | Other work should not build on findings the human has not accepted | `RW-REC-004`, `HO-10` |
| `A-70` | A defect found during research becomes a bug item at once, without waiting for `G-OUTCOME` | A defect report is an observation, not a recommendation, and may be urgent | `HO-07` |
| `A-71` | A prototype is removed by default and archived only on a human Decision; nothing of it is integrated anywhere | Stated in the brief for this specification; consistent with `A-25` of the feature workflow | §4.6 |
| `A-72` | The review is recorded in a Review log inside `ART-FINDINGS`, not in an `ART-REVIEW` | `ART-REVIEW` has three fixed kinds bound to increments and revisions; adding a kind would redefine it | §2.5 |
| `A-73` | Research reuses the `complexity:*` labels with its own triggers, based on the timebox and on what a prototype needs | One class scale lets the model and effort policy treat the three item types alike | `RW-CPX-001` |
| `A-74` | The parameter defaults of §4.10 | Conservative starting values; all are project-configurable | §4.10 |
| `A-75` | The role names are those of the agent roster in `docs/agents/README.md`, which are those of §1.3 of the feature workflow. The owner of each research phase is assigned in this document | The agent definitions were written in parallel with this specification and leave the bug and research phases to it (their §6.4) | §1.3, §3 |

### 6.3 Open questions

Ranked by how much of the specification depends on the answer.

| ID | Question | Current choice | Depends on it |
|---|---|---|---|
| `OQ-60` | Should research be led by the role that owns the domain, or by a dedicated researcher role? | By domain (`A-60`) | `RW-GEN-003`, every phase owner, the agent definitions |
| `OQ-61` | In which unit is a timebox measured for agents: working time, effort or cost? And are 1 and 5 working days the right class boundaries? | Working time, with an optional effort budget (`A-63`) | §4.2, `RW-CPX-001`, the harness's clock |
| `OQ-62` | May the answer be delivered to a waiting item once the review passes, before the human accepts it? This matters most for an expedited bug | No (`A-69`) | `HO-10`, `RW-REC-004`, the lead time of blocked items |
| `OQ-63` | Is QA the right reviewer for every domain, or should a second role challenge the substance? | QA, with the Security analyst consulted when the recommendation touches a security-sensitive surface (`A-61`) | `RW-REV`, cost per item |
| `OQ-64` | Are the evidence grades and the confidence rule right? In particular, may two secondary sources alone support `medium`? | Yes (`A-66`, `A-67`) | §4.3, §4.4, how often answers are `partially-answered` |
| `OQ-65` | Where do concluded findings live so that later items find them: only in the closed item, or in a knowledge base of the project? | In the closed item, with an optional `EXT-DISPOSITION` step | `RW-GEN-005`, `RW-REF-006`, the tooling prompt |
| `OQ-66` | Should quick research skip the independent review as well as `G-FRAME`? | No: the review is never skipped | `RW-CPX-002`, the cost of the smallest path |

---

## 7. Feedback on the feature workflow

Gaps and conflicts found in [feature-workflow.md](feature-workflow.md) while specifying the bug and research workflows. Nothing was changed in that file. Listed by how much they affect the two new workflows. The agent definitions log their own findings on the feature workflow (`FB-01` to `FB-14`, [docs/agents/README.md](../agents/README.md) §6.3); where one covers the same point, its ID is cited.

| # | Finding | Affects | Suggestion |
|---|---|---|---|
| 1 | Several lists are declared closed for the whole board, although they are true for feature items only: the label set (`FW-LBL-001`: "A project adds labels only in the `x:` namespace"), the gates ("These five are the complete list", §4.7.1), the decision points ("These twelve are the complete list", §4.7.2), the places where a human is required (`FW-HUM-001`) and the allowed transitions (`FW-GEN-001`). The bug and research workflows add to each of them | `FW-LBL-001`, §4.7.1, §4.7.2, `FW-HUM-001`, `FW-GEN-001` | Scope each list to feature items, or state that a sibling workflow specification may add to it |
| 2 | The rules that all three workflows share (columns, `ART-ITEM`, `ART-JOURNAL`, `ART-CLOSURE`, labels, §4.2, §4.5, §4.7.3, parameters) live inside the feature specification. The two new workflows have to cite it through a reading rule (`BW-GEN-003`, `RW-GEN-002`) | §1.6, §2.3, §2.5, §2.16, §4.2, §4.5, §4.6, §4.7.3 | Extract a "board core" specification that the three workflows cite |
| 3 | `ART-ITEM` and `ART-CLOSURE` enumerate feature-only values: `type` is `feature`, `resolution` is `released` or `abandoned`. Bugs need `duplicate`, `cannot-reproduce`, `not-a-defect`, `converted`; research needs `concluded`. The Decision kinds of `ART-JOURNAL` have no value for an expedite, a mitigation, a conversion or a timebox, so `other` is used | §2.3, §2.5, §2.16, `FW-DONE-001` | Make `type` and `resolution` type-specific enumerations, and open the list of Decision kinds |
| 4 | Where the feature workflow creates "a new item in TODO" it does not say of which type, with which content or under which owner: a defect found in review, a defect kept after a failed post-release verification, and the follow-ups of a release | `FW-REV-CODE-102`, `FW-REV-QA-103`, `D-ROLLBACK`, `FW-REL-005`, `FW-TODO-103` | Cite `HO-01` to `HO-03` and the type selection rule `BW-GEN-004`. `FW-REV-SEC` has no equivalent of `FW-REV-CODE-102` and needs one (same gap as `FB-07`) |
| 5 | The human owner of an item created by an agent is undefined before a human takes it, although `FW-TODO-002` requires one before promotion. Both new workflows assume the source item's owner (`A-45`) | `FW-TODO-002`, `FW-TODO-103`, `A-18` | State the default owner of an agent-created item |
| 6 | A feature that needs research is parked through `LB-02` (b) and must pass `G-INTAKE` again to resume. The bug workflow lets an item wait in place with `blocked` (`BW-GEN-005`), which keeps it visible and resumes without a gate | `LB-02`, `FW-GEN-010`, `FW-REF-TECH-102` | Consider letting a feature wait in In Refinement with `blocked` for a research item it created through `HO-09` |
| 7 | Nothing says how a role chooses among several items or increments waiting for it; only Questions have a priority (`FW-QST-006`). Input is ordered, and its pick-up role is the Product manager for every item. With three item types the pick-up role differs per type, and urgent bugs must pre-empt other work | `FW-INPUT`, `FW-INPUT-002`, `FW-QST-006`, `OQ-11` | Define the ordering rule across types and a pre-emption rule, or defer both explicitly to the harness (related: `FB-14`) |
| 8 | Response windows exist in working days only. An urgent item needs a shorter one (`P-EXPEDITED-WINDOW`), and `G-INTAKE` never sends a reminder, even for a critical defect | §4.9, `FW-HUM-005`, `G-INTAKE` | Allow a per-item response window and a requested `G-INTAKE` |
| 9 | The complexity triggers are written for features, and `L6` makes any change on an authentication, authorisation, secret, cryptography, personal-data or payment surface class L, whatever its size. For a one-line fix this brings the plan gate and, in the feature workflow, an integration line | `FW-CPX-001`, `FW-CPX-004` | Confirm that this is intended for small fixes, or separate "needs more scrutiny" from "is large" |
| 10 | An extension step is declared for complexity classes but not for item types, and each hook is named after a feature phase | `FW-EXT-001`, §4.8 | Add the item types to the declaration and state which hooks run in the phases other workflows reuse |
| 11 | `ART-REVIEW` has three fixed kinds bound to an increment and a revision, and the finding IDs follow them, so a review of research findings cannot reuse it (`A-72`). `ART-ACCEPT` requires the Product manager's confirmation of scope conformance, and `ART-PLAN` and `ART-TRACE` are owned by the Architect, which a class S bug fix does not involve | §2.10, §2.11, §2.14, §2.15, `FW-TRC-001` | Allow a kind per workflow in `ART-REVIEW`, and state the ownership of these artifacts per item type (related: `FB-04`, `FB-10`) |
| 12 | A journal Question can be addressed to a role or to the human owner only. A bug reporter, or the person who will take the decision a research item informs, may be a third person | §2.5, `FW-QST-003` | Allow a named human other than the owner as addressee, or state that the owner relays |
| 13 | Board state is "column plus labels" (`PR-4`), yet no label shows the item type, which a board with three types needs at a glance. Both new workflows rely on `ART-ITEM.type` | `FW-LBL-001`, `PR-4` | Decide whether the type is a card field or a `type:*` label |
| 14 | The verification methods have no "observation over a period", which verifying an intermittent bug needs (`BW-VER-002`). The bug workflow describes the window in its own terms | §1.6, Verification method | Add the method, or accept the bug workflow's observation window as a specialisation |

---

## 8. Feedback on the agents

The agent definitions in [docs/agents/](../agents/README.md) were written in parallel with these two specifications. Their roster and role names are the ones used here (`AGA-02`). They cover the feature phases only and leave the bug and research workflows to this prompt (their §6.4). Nothing was changed in those files.

### 8.1 Rows for the responsibility matrix

The accountable role of each new phase, as §3 of each file states it. "Lead role" is the role `RW-GEN-003` derives from the Domain of the brief.

| Bug phase | Accountable | Research phase | Accountable |
|---|---|---|---|
| `BW-TODO` | Human owner | `RW-TODO` | Human owner |
| `BW-TODO-TRIAGE` | QA | `RW-INPUT` | Lead role |
| `BW-INPUT` | QA | `RW-REF` | Lead role |
| `BW-REF` | QA, then the Code writer, then the Architect (M, L) | `RW-PROG` | Lead role |
| `BW-REF-REPRO` | QA | `RW-REV` | QA; the Architect when QA is the lead role |
| `BW-REF-RCA` | Code writer | `RW-RFR` | Human owner |
| `BW-REF-FIXPLAN` | Architect | `RW-REL` | Lead role |
| `BW-PROG` | Code writer | `RW-DONE` | Human owner |
| `BW-REV` | QA for the column exit; the Code reviewer, the Security analyst and QA for the feature sub-phases it applies | | |
| `BW-RFR` | Human owner | | |
| `BW-REL` | Code writer | | |
| `BW-REL-VERIFY` | QA | | |
| `BW-DONE` | Human owner | | |

### 8.2 What the phases need and the definitions do not provide

Listed by how much depends on each.

| # | Finding | Agent rules concerned | Needed by | Suggestion |
|---|---|---|---|---|
| 1 | Each agent's `description`, its Workflow phases table and its inputs and outputs name feature phases and feature artifacts only. An orchestrator reading them would route no bug or research phase to any agent | Every agent file; README §1, §2 | Every `BW-…` and `RW-…` phase | Add the rows of §8.1 and the artifacts `ART-BUG`, `ART-DIAGNOSIS`, `ART-RBRIEF`, `ART-RPLAN` and `ART-FINDINGS` to the files of the roles that write or read them |
| 2 | Root-cause analysis is assigned to the Code writer, whose rules cover implementing (`AG-CW-001`, `AG-CW-005`, `AG-CW-012`) and not diagnosing: executing a reproduction procedure, instrumenting a build, bisecting revisions, writing a causal chain with evidence for each step, confirming it by an experiment. It also runs on the `standard` tier, while README §4 reserves `deep` for work "whose errors are costly and hard to detect afterwards", which a wrong root cause is | `code-writer.md`; README §4 | `BW-REF-RCA` (`A-32`, `OQ-30`) | Add diagnosis rules to the Code writer and run the phase one column higher; or give the phase to the Architect, which changes only its owner and the writer of the Root cause section |
| 3 | Research is led by six agents and none has research rules. Three existing rules already do part of the work: `AG-COMMON-002` (what an agent recalls is a lead to verify) is the agent side of `RW-EVD-003`; `AG-ARCH-007` requires a statement to cite its source or its measurement; `AG-ARCH-105` and `AGA-17` keep throwaway code off the item's lines with its location named, as `RW-PRT-002` does. Missing: logging each evidence item with its grade when it is obtained, logging contradicting evidence, deriving the confidence, and a stop condition for a timebox that has run out (the 5NN block has none) | README §3.1, §3.6; `architect.md` | `RW-REF`, `RW-PROG`, §4.2 to §4.4 | One shared block of research rules in the README, so that six files do not repeat it; or a researcher agent (`OQ-60`) |
| 4 | The findings reviewer is QA, on the `standard` tier, although README §4 puts independent review on `deep`. QA's rules are about running a build (`AG-QA-002` to `AG-QA-004`), not about retrieving cited sources, running an experiment again, recomputing a confidence, or recording a dissent that does not block | `qa.md`; README §4 | `RW-REV` (`A-61`, `OQ-63`) | Run the findings review on the `deep` tier with rules of its own, or assign it to a role that already reviews on that tier |
| 5 | Triage has no agent rules. QA has no board search (the Product manager has one, for overlaps) and no rule for assigning a severity. `G-INTAKE` is "requested by nobody" (README §2, `AG-PM-102`), whereas QA requests it for `sev:1` and `sev:2` items (`BW-HUM-002`), requests `D-EXPEDITE`, and picks bugs up from Input | `qa.md`; `AG-PM-102` | `BW-TODO-TRIAGE`, `BW-INPUT` | QA rules for the defect test, the duplicate search and the severity; a boundary rule for the two requests |
| 6 | The Product manager and the Designer have no shell (`AGA-10`). As lead roles they can read, compare and consult; whatever must be run (an analysis by command, a prototype, a benchmark) goes to the Code writer or the Architect, which `RW-PROG` allows. The Doc writer is "accountable for no phase" (`AGA-03`), yet `RW-GEN-003` makes it the lead role of documentation research | `AGA-10`, `AGA-03` | `RW-GEN-003` | Confirm both, or route the `documentation` domain to the Product manager |
| 7 | No rule lets an agent interrupt a claim for a more urgent item: `AG-COMMON-003` orders Questions, entry criteria and the claim, nothing else. A response window counted in hours also assumes an availability the definitions do not address | `AG-COMMON-003`; `FB-14` | `BW-EXP-003`, `BW-SEV-005` | A shared rule: an `expedited` item comes before any other work, and the interrupted claim is released with a Handoff |
| 8 | The model and effort policy reads the complexity class only (`AG-COMMON-801`). A bug's class is provisional until root-cause analysis, so the triage and the diagnosis of a `sev:1` bug would run on the lowest column | README §4 | `BW-CPX-001` | A rule modelled on `AG-COMMON-802`: `sev:1`, `sev:2` or `expedited` gives at least the M column. Research needs no change: its classes use the same labels (`RW-CPX-001`) |
| 9 | The rules that create an item for a defect found outside an increment (`AG-CR-003`, `AG-QA-007`, `AG-SEC-203`, `AG-CW-202`) give it no type and no content | Those four rules | `HO-01` | Have them create a bug item with a draft `ART-BUG`. The fields `AG-QA-007` requires of a finding map onto the report one to one. The blocking Question of `AG-SEC-203` becomes the `D-EXPEDITE` request once the severity is assigned |
| 10 | `AG-ARCH-203` already describes the trigger of `HO-09`: a Question to the human owner stating what is unknown, what was tried and what a research item would have to answer. It does not yet ask for the draft `ART-RBRIEF`, and no other role has the same stop rule: the Code writer in root-cause analysis and QA in reproduction need it for `HO-05`, the other refinement roles for `HO-09` | `AG-ARCH-203` | `HO-05`, `HO-09` | Generalise the rule as a shared stop condition |
| 11 | `AG-SEC-102` forbids active tests against a released system or with real personal data in every case. `RW-PRT-004` allows a class L research item to use them when the `G-FRAME` Decision names them. By `AG-COMMON-005` the workflow would prevail | `AG-SEC-102`, `AG-COMMON-005` | `RW-PRT-004` | Decide which holds. Until then the agent rule, being the stricter, is the safe reading |
| 12 | The verification after release fits QA's rules (`AG-QA-010`: run once, one recorded retry, report at once; `AG-QA-104`: only the listed checks on a released system). The observation window spans several sessions, and a session has no memory | `qa.md` | `BW-REL-VERIFY`, `BW-VER-002` | A QA rule to record the start of the window, the source consulted and the count in `ART-DIAGNOSIS` at each session |
| 13 | The corrections that feed the learning loop (`AG-COMMON-702`) are those of the feature workflow. The new workflows add: a root cause disproved (`LB-33`, `LB-34`), a duplicate closure that a human overturned, a findings review answered `changes-requested`, a rejected `G-OUTCOME` | `AG-COMMON-702` | The improvement of the definitions | Add them to the list |
| 14 | `AG-COMMON-410` protects `ART-BRIEF` from agents; the report sections of `ART-BUG` and `ART-RBRIEF` need the same protection. `AG-COMMON-401` lets an agent create an item in TODO; a hand-off also needs the draft brief of the item's type | `AG-COMMON-401`, `AG-COMMON-410` | `HO-01` to `HO-09` | Extend both rules |
| 15 | No agent can apply a mitigation: `AG-COMMON-403` and `AG-COMMON-405` keep every agent out of the released environment. This matches `BW-HUM-003`, and leaves mitigations to whoever the project's procedure designates | `AG-COMMON-403` | `D-MITIGATE` (`OQ-34`) | None, unless an operating role is wanted |

---

## 9. Deferred to other prompts

Needs found while specifying the two workflows that are out of scope here. Each is stated as a requirement, not designed.

### 9.1 Agent definitions (a revision of `docs/agents/`)

- The matrix rows of §8.1 and the rules that the findings of §8.2 call for.
- The independence of the findings reviewer (`RW-REV` entry criteria) and of the role that verifies a fix after release (`BW-VER-001`), in the same terms as review independence in the feature workflow (`AG-COMMON-412`).
- A stop rule for the timebox (`RW-TBX-005`, `RW-TBX-008`). The limit on reproduction attempts (`P-REPRO-ATTEMPTS`) already matches the three attempts of `AG-COMMON-501`.
- How each lead role turns the evidence standard into behaviour: what it logs, when, and what it refuses to assert (`RW-EVD-001` to `RW-EVD-005`).
- The drafting of a brief of another type when handing work off (`ART-BRIEF`, `ART-BUG`, `ART-RBRIEF`), for every role that can create an item.

### 9.2 Harness description improvements

- The harness description should present the three item types with their workflows, the hand-offs between them (`HO-01` to `HO-10`) and the type selection rule (`BW-GEN-004`).
- A shared "board core" specification (§7, finding 2) would remove the reading rules.
- The setup of a project must add to the Project Context: the list of core scenarios (`BW-SEV-001`); the mapping of the priority bands to the priority scale (`BW-SEV-003`); the environments designated for reproduction and for experiments; how occurrences are observed in the released environment; the operations that count as mitigations and who may apply them; the unit of the effort budget (`RW-TBX-001`); the default human owner of agent-created items.

### 9.3 Tooling and existing solutions

- A source for the evidence a bug report needs (the error text or trace, the number of occurrences, the affected users) and for counting occurrences after release.
- A channel that reaches a human within `P-EXPEDITED-WINDOW`, and a working-time clock that can be suspended (`RW-TBX-007`).
- A search over open and closed items of every type, for duplicates (`BW-CLS-001`) and for earlier answers (`RW-REF-006`).
- Links between items of different types, shown on the board: depends on, follow-up of, duplicate of.
- A place for prototypes that is isolated from the trunk and from every integration and change line, and a way to check that no prototype revision is contained in them (`RW-REL-004`).
- Storage in which the raw results of experiments stay retrievable after a prototype is removed (`RW-EVD-007`), and in which closed findings stay retrievable (`RW-GEN-005`).
- Labels with the `sev:` and `timebox:` namespaces and the invariants of `BW-LBL-002` and `RW-LBL-002`.

### 9.4 PRD and harness implementation

- Enforcement of the transitions of the two new diagrams, of the label invariants, and of the rule that only a human Decision sets `expedited`.
- The timebox clock: start, suspension, checkpoint reminder, expiry and the label `timebox:expired`.
- Scheduling across item types: how capacity is shared between bugs, features and research (`OQ-33`), and how an expedited item pre-empts other work (`BW-SEV-005`).
- Creation of items through a hand-off in one step: the draft brief, the links, the Handoff in the source item, the owner.
- Metrics: time from report to triage and to fix per severity, recurrence rate, number of expedited items, share of bugs closed without a fix by resolution; timebox overruns and extensions, share of answers by overall status, share of recommendations adopted.
- Registration of the `EXT-DISPOSITION` hook and of the feature hooks on bug items.
- A custom workflow for a post-incident review after an expedited bug, as an extension step, if a project wants one.
