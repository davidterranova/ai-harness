# Bug Workflow Specification

| | |
|---|---|
| **Status** | Draft v2, 2026-12-03 (decisions of [feedback-and-suggestions.md](../../feedback-and-suggestions.md) applied; see §7) |
| **Source of intent** | [brainstorming.md](../../brainstorming.md), "A set of different kind of tickets" and the general ideas |
| **Board core** | [board-core.md](board-core.md). Its rules (glossary, item types, shared artifacts, Questions, Requests, resumability, labels, human interaction and inbox, scheduling, enforcement, versioning, learning loop, shared parameters) apply to bug items directly, without a reading rule |
| **Reference specification** | [feature-workflow.md](feature-workflow.md). This document reuses its columns, feature-specific artifacts, gates and phase requirements by name and ID, and defines only what differs for bugs |
| **Sibling specification** | [research-workflow.md](research-workflow.md). Feedback on the feature workflow and on the agents, and the needs deferred to other prompts, are at the end of that file and cover both |
| **Agent definitions** | [docs/agents/README.md](../agents/README.md). Roles are referred to by the names of its roster. The feedback on them (§8 of the research workflow, `AGF-01` to `AGF-15`) was decided on 2026-12-03 and is applied in their Draft v2 |
| **Scope** | The bug workflow only. Agent definitions, tooling and the PRD are out of scope |

## 0. Conventions

The conventions of [feature-workflow.md](feature-workflow.md) §0 and [board-core.md](board-core.md) §0 apply: the requirement keywords, the stability of identifiers and the class markers `(S)`, `(M, L)`. A reference such as `FW-REV-001`, `ART-TEST` or "§4.2 of the feature workflow" points to that document; a `BC-*` ID, or a moved ID (`FW-ART-*`, `FW-QST-*`, `FW-RES-*`, `FW-LBL-*`, `FW-HUM-*`), or "§n of the board core" points to the board core. A bare "§n" points to this one.

New identifiers are unique across the three workflows.

| Kind | Form in this document | Example |
|---|---|---|
| Column or sub-phase | `BW-<COLUMN>` or `BW-<COLUMN>-<SUBPHASE>` | `BW-REF-RCA` |
| Exit criterion, constraint of a phase | `<phase ID>-0NN`, `<phase ID>-1NN` | `BW-REF-RCA-002` |
| Cross-cutting requirement | `BW-<AREA>-NNN`, areas `GEN`, `SEV`, `EXP`, `REG`, `CLS`, `VER`, `CPX`, `LBL`, `HUM` | `BW-REG-001` |
| Artifact | `ART-BUG`, `ART-DIAGNOSIS` | |
| Human gate, human decision point | `G-FIX`; `D-EXPEDITE`, `D-MITIGATE`, `D-NOREPRO`, `D-CONVERT` | |
| Backward transition, closure without a fix | `LB-30` to `LB-34`, `AB-30` to `AB-33` | `LB-33` |
| Hand-off between workflows | `HO-NN`. `HO-01` to `HO-05` are defined here, `HO-06` to `HO-10` in the research workflow | `HO-04` |
| Project parameter | `P-EXPEDITED-WINDOW`, `P-VERIFY-WINDOW`; `P-REPRO-ATTEMPTS` is withdrawn (§4.10) | |
| Assumption, open question | `A-30` to `A-49`, `OQ-30` to `OQ-38` | |

---

## 1. Overview

### 1.1 Purpose

The bug workflow takes a reported defect to a fix that is verified in the released system. It defines how a report is triaged, reproduced and diagnosed, how the fix is built with a regression test, reviewed and released, and how the harness checks that the fix holds. It also defines an expedited path for urgent bugs and the ways a bug closes without a fix.

Bug items sit on the same board as feature and research items, cross the same eight columns and obey the same rules for Questions, Requests, Handoffs, labels and human decisions: those of the [board core](board-core.md). An item's type is a card field, `bug` (`BC-TYP-001`).

### 1.2 How it differs from the feature workflow, and why

| # | Difference | Why |
|---|---|---|
| 1 | Work starts from an observation (`ART-BUG`), not from an intent (`ART-BRIEF`). The definition of done is "the expected behaviour is restored", so no product or design specification is written | The expected behaviour already has a source (`BW-GEN-002`). A report without one is not a bug and leaves through `HO-04` |
| 2 | TODO contains real work: triage (`BW-TODO-TRIAGE`) | A human cannot decide what enters the pipeline without knowing the severity, and a duplicate must be caught before anything is spent on it |
| 3 | In Refinement is diagnosis: reproduction, root-cause analysis, and a fix plan for classes M and L. One artifact, `ART-DIAGNOSIS`, replaces `ART-PRODUCT`, `ART-DESIGN`, `ART-CRITERIA`, `ART-RFC` and `ART-TRACE` | The unknown in a bug is the cause, not the scope. The fix criteria derive mechanically from the reproduction |
| 4 | A class S fix has two human gates (`G-INTAKE`, `G-RELEASE`). The fix-approach gate `G-FIX` exists for classes M and L, and for a security-sensitive fix of any class (`BW-CPX-007`) | A small fix that is undone by reverting it does not justify a plan approval; the human sees the root cause and the fix at `G-RELEASE`. A fix on a security-sensitive surface needs scrutiny whatever its size |
| 5 | Every fix carries a regression test that fails before the fix and passes after it (§4.4) | A fix without one can regress silently |
| 6 | In Release ends with a verification sub-phase (`BW-REL-VERIFY`), and a failed verification returns the item to root-cause analysis (`LB-34`) instead of closing it | A feature is done when it is released; a bug is done when the defect is gone |
| 7 | An expedited path exists (§4.3), triggered only by a human | A defect that loses data or stops the system cannot wait for the queue. It compresses the path and bypasses no verification |
| 8 | A bug can close without a release: `duplicate`, `cannot-reproduce`, `not-a-defect`, `converted` (§4.5) | These outcomes do not exist for features |

Everything else is reused: the eight columns, the phases `FW-PROG-IMPL`, `FW-PROG-TEST`, `FW-REV-CODE`, `FW-REV-SEC`, `FW-REV-QA`, `FW-REV-ACCEPT`, `FW-RFR`, `FW-REL` and `FW-DONE`, the artifacts listed in §2.1, the labels, the gates `G-INTAKE`, `G-INTEGRATE` and `G-RELEASE`, the whole board core, and the feature requirements listed in `BW-GEN-001`.

The class XS lane of the feature workflow does not apply to bug items: a class S fix is already the short path (`BW-CPX-006`).

### 1.3 Roles

The roles are those of §1.3 of the feature workflow, which are the eight agents of [docs/agents/README.md](../agents/README.md) §1, plus the human owner and the harness. This table gives what each is accountable for on a bug item.

| Role | Accountable for |
|---|---|
| Human owner | `G-INTAKE`, `G-FIX`, `G-RELEASE`, the decision points, the priority, the report sections of `ART-BUG` |
| QA | Triage, reproduction, the fix criteria, the QA verdict, `ART-ACCEPT`, the verification after release |
| Code writer | Root-cause analysis (run on the `deep` tier, `OQ-30`), the fix approach of a class S fix, `ART-CHANGE`, `ART-TEST`, the integration of increments (`FW-REV-002` to `FW-REV-004`), the release |
| Architect | The fix plan of a class M or L fix: options, `ART-PLAN`, amendments. A second, independent Architect instance gives the plan review before `G-FIX` (`BW-REF-FIXPLAN-104`) |
| Code reviewer, Security analyst | Their review verdicts, as in the feature workflow. The Security analyst also confirms the severity of a security-related report and gives the threat review of a security-sensitive fix |
| Product manager | Answers on expected behaviour when its source is ambiguous or missing |
| Doc writer | Documentation content inside the fix, delivered as patches that the Code writer applies (as `FW-PROG-IMPL` states for features); release material |
| Designer | Answers on the expected appearance or content of a state, on request |
| Harness | The mechanical duties of the board core (§9 of the board core), plus the response window of `BW-EXP-003` and the observation window of `BW-VER-006` |

Where a column has several successive owners (`BW-REF`: QA, then the Code writer, then the Architect for classes M and L) or concurrent ones (`BW-REV`), there is one accountable role per period, as `FW-GEN-012` states: each period is named in the *Owner / participants* field of the column.

### 1.4 State diagram

Columns, sub-phases, backward transitions, closures and hand-offs. `LB-01` to `LB-18` and `AB-01` are defined in §1.5 of the feature workflow and apply through the reading rule (`BW-GEN-003`); trigger (b) of `LB-02` is withdrawn for every type (`BC-TYP-005`). The other IDs are defined in §1.5 and §5.

```mermaid
stateDiagram-v2
    direction TB

    state "Feature workflow item" as FWI
    state "Research workflow item" as RWI

    state "TODO (BW-TODO)" as TODO {
        state "Report captured" as REPORT
        state "Triage (BW-TODO-TRIAGE)" as TRIAGE
        [*] --> REPORT
        REPORT --> TRIAGE: summary and observed behaviour complete
        TRIAGE --> [*]: triage complete
    }

    state "Input (BW-INPUT)" as INPUT

    state "In Refinement (BW-REF), diagnosis" as REF {
        state "Reproduction (BW-REF-REPRO)" as REPRO
        state "Root-cause analysis (BW-REF-RCA)" as RCA
        state "Fix plan (BW-REF-FIXPLAN), class M and L" as FIXPLAN
        state "G-FIX human gate, class M and L or security-sensitive, not expedited" as GFIX

        [*] --> REPRO
        REPRO --> RCA: reproduced, or D-NOREPRO proceed on evidence
        RCA --> REPRO: LB-30 reproduction insufficient
        RCA --> FIXPLAN: class M or L
        RCA --> [*]: class S, not security-sensitive
        RCA --> GFIX: class S, security-sensitive, not expedited
        FIXPLAN --> RCA: LB-31 root cause incomplete
        FIXPLAN --> GFIX: not expedited, after the plan review (L)
        FIXPLAN --> [*]: expedited, G-FIX merged into G-RELEASE
        GFIX --> FIXPLAN: LB-32 changes requested
        GFIX --> RCA: LB-32 changes requested
        GFIX --> [*]: approved by human
    }

    state "In Progress (BW-PROG), per increment" as PROG {
        state "Fix implementation (FW-PROG-IMPL)" as IMPL
        state "Regression test and full bar (FW-PROG-TEST)" as TEST
        [*] --> IMPL: increment claimed
        IMPL --> TEST
        TEST --> IMPL: LB-11 check fails
        TEST --> [*]: full bar met, regression test fails before and passes after
    }

    state "In Review (BW-REV)" as REV {
        state "Code, security and QA reviews, concurrent (FW-REV-CODE, FW-REV-SEC, FW-REV-QA)" as REVIEWS
        state "G-INTEGRATE gate, more than one increment" as GINT
        state "Fix acceptance (FW-REV-ACCEPT)" as ACCEPT
        [*] --> REVIEWS
        REVIEWS --> GINT: three verdicts pass, several increments
        REVIEWS --> ACCEPT: three verdicts pass, single increment
        GINT --> ACCEPT: every increment integrated
        ACCEPT --> [*]: every fix criterion met or waived
    }

    state "Ready for Release (BW-RFR)" as RFR

    state "In Release (BW-REL)" as REL {
        state "Trunk integration and release (FW-REL activities 1 to 3)" as RELEASE
        state "Fix verification (BW-REL-VERIFY)" as VERIFY
        [*] --> RELEASE
        RELEASE --> VERIFY: released
        VERIFY --> [*]: fix holds, obligations done
    }

    state "Done (BW-DONE)" as DONE

    [*] --> TODO: defect reported
    FWI --> TODO: HO-01, HO-02, HO-03 bug item created
    RWI --> TODO: HO-07 bug item created
    TODO --> INPUT: G-INTAKE promoted by human, or D-EXPEDITE approved
    INPUT --> TODO: LB-01 report incomplete or withdrawn
    INPUT --> REF: picked up by QA
    REF --> TODO: LB-02 parked
    REF --> PROG: diagnosis complete, G-FIX approved when required
    PROG --> REV: increment handed to review
    PROG --> REF: LB-33 class S, LB-10 class M and L, root cause or approach disproved
    REV --> PROG: LB-12 rework, LB-13 acceptance failed
    REV --> REF: LB-14 fix criterion or expected behaviour wrong
    REV --> RFR: acceptance passed
    RFR --> REL: G-RELEASE approved by human
    RFR --> PROG: LB-15 changes requested
    RFR --> REF: LB-16 expected behaviour change requested
    REL --> REV: LB-17 release candidate broken by trunk
    REL --> RFR: LB-18 approval revoked
    REL --> REF: LB-34 fix does not hold
    REL --> DONE: verified and cleaned up

    TODO --> FWI: HO-04 feature item created
    REF --> FWI: HO-04 feature item created
    REF --> RWI: HO-05 research item created, bug waits blocked
    RWI --> REF: HO-10 answer delivered

    TODO --> DONE: AB-30 duplicate, AB-32 not a defect, AB-33 converted, AB-01 abandoned
    INPUT --> DONE: AB-01 abandoned
    REF --> DONE: AB-30 duplicate, AB-31 cannot reproduce, AB-32 not a defect, AB-33 converted, AB-01 abandoned
    PROG --> DONE: AB-01 abandoned
    REV --> DONE: AB-01 abandoned
    RFR --> DONE: AB-01 abandoned
    DONE --> [*]
```

The increment-level diagram of §1.4 of the feature workflow applies unchanged when the fix has more than one increment. A class S fix has one increment, `INC-01`, whose status is held in `ART-DIAGNOSIS`.

### 1.5 Transition register

Transitions that the feature workflow does not define. Each carries what `FW-GEN-006` requires, plus what is listed here.

| ID | From | To | Trigger | Decided by | Carries |
|---|---|---|---|---|---|
| `LB-30` | `BW-REF-RCA` | `BW-REF-REPRO` | The reproduction procedure does not isolate the defect: it passes on the revision it names, it needs a precondition it does not state, or the root-cause analysis contradicts its observed result | Code writer raises, QA reopens | Question naming the step or precondition and the contradicting evidence |
| `LB-31` | `BW-REF-FIXPLAN` | `BW-REF-RCA` | No fix option can be assessed against a `must` fix criterion because the causal chain lacks a step, or an option's assessment contradicts the recorded root cause | Architect raises, Code writer reopens | Question naming the missing or contradicted step of the causal chain |
| `LB-32` | `G-FIX` | `BW-REF-FIXPLAN` or `BW-REF-RCA` | The human owner answers `request-changes` | Human owner | Gate Decision whose comments each name a section of `ART-DIAGNOSIS` or `ART-PLAN` |
| `LB-33` | In Progress (class S) | `BW-REF-RCA` | The implemented fix does not make the regression test or the reproduction procedure pass, and the cause is the recorded root cause or fix approach, not the implementation. For classes M and L the same trigger follows `LB-10`, because the approach is baselined | Code writer; the human owner is informed | Handoff with the failing result, the revision, and the step of the causal chain it disproves |
| `LB-34` | In Release (`BW-REL-VERIFY`) | `BW-REF-RCA` | A post-release verification check fails, or an occurrence matching the defect signature is recorded on the released revision during the observation window. Replaces `LB-19` for bug items | QA establishes the failure; the human owner decides, through `D-ROLLBACK`, only whether the released change is rolled back | The failed results, the `D-ROLLBACK` Decision, the released revision. The root cause returns to status `probable` |
| `AB-30` | TODO or In Refinement | Done | The item satisfies the duplicate test `BW-CLS-001` against an open item | The owner of the phase that establishes it: QA (`BW-TODO-TRIAGE`, `BW-REF-REPRO`) or Code writer (`BW-REF-RCA`). The human owner is informed | `ART-CLOSURE` with resolution `duplicate` naming the surviving item; what `BW-CLS-002` transfers |
| `AB-31` | `BW-REF-REPRO` | Done | The human owner answers `close` at `D-NOREPRO` | Human owner | `ART-CLOSURE` with resolution `cannot-reproduce`; the attempts recorded in `ART-DIAGNOSIS` |
| `AB-32` | TODO or In Refinement | Done | The human owner answers `close` at `D-CONVERT`: the observed behaviour is the intended one | Human owner, on the assessment of QA or the Product manager | `ART-CLOSURE` with resolution `not-a-defect` and the source of the intended behaviour |
| `AB-33` | TODO or In Refinement | Done | The human owner answers `convert` at `D-CONVERT` | Human owner | `ART-CLOSURE` with resolution `converted` and the ID of the feature item created through `HO-04` |

`LB-02` applies to bug items for its triggers (a) and (c). Trigger (b) is withdrawn for every item type: a dependency on another item never parks an item; it waits in place with `blocked` (`BC-TYP-005`, `BW-GEN-005`).

### 1.6 Terms

The glossary of the board core (§1 of the board core: among others scratch line, Request, verification method `observation`) and the feature terms of §1.6 of the feature workflow apply. These are added.

- **Defect.** An observed behaviour of the trunk or of a released version that contradicts a source of expected behaviour (`BW-GEN-002`).
- **Scenario fails.** The outcome that the source of expected behaviour states for a situation is not obtained.
- **Core scenario.** A scenario the Project Context lists as core; the setup script asks for the list (`BC-LRN-005`). A project that lists none has no core scenario.
- **Workaround.** A sequence of steps, recorded in `ART-BUG`, by which the affected user obtains the expected outcome without a change to the system.
- **Exposure.** `released` when the defect is present in a version that users can reach; `unreleased` when it is present only on the trunk.
- **Occurrence.** One recorded instance of the defect in an environment.
- **Defect signature.** The observable that identifies an occurrence without interpretation: an error text, an event, a measured value beyond a threshold.
- **Defect revision.** The revision the fix starts from, on which the defect is present.
- **Reproduction procedure.** The numbered steps, with their environment and preconditions, that make the defect appear. Recorded in `ART-DIAGNOSIS`.
- **Root cause.** The fault in the system (a location at a revision) together with the causal chain from that fault to the observed behaviour.
- **Proximate cause.** The fault location and the causal chain alone, without the introducing change, the blast radius beyond that location and the test gap.
- **Blast radius.** The other locations, versions and persisted data affected by the same fault.
- **Regression test.** An automated test, part of the check suite, that fails on the defect revision and passes on the fix.
- **Mitigation.** An operation that the Project Context's release or operations procedure already defines (rolling back to an earlier release, switching off an existing flag or configuration value) and that reduces the effect of a defect without a change set.
- **Severity.** The effect of the defect, one of `sev:1` to `sev:4` (`BW-SEV-001`).
- **Priority band.** The default priority of a bug, one of `P1` to `P4` (`BW-SEV-003`). The Project Context maps each band to a value of the project's priority scale.
- **Expedited path.** The variant of this workflow defined in §4.3.
- **Post-release obligation.** An element deferred by the expedited path or by a regression-test waiver, which must be completed before Done.
- **Observation window.** The period after release during which occurrences of the defect signature are counted. It is verified with the verification method `observation` (§1 of the board core).
- **Feature-sized.** A fix for which at least one trigger of `BW-CPX-003` is true.

---

## 2. Artifacts

### 2.1 Reused from the board core and the feature workflow

The common rules `FW-ART-001` to `FW-ART-009` (§3.1 of the board core) apply to every artifact of a bug item, including ownership per section (`FW-ART-004`): where a section below names a writing role, only that role writes it.

| Artifact | Use on a bug item | What the bug workflow declares |
|---|---|---|
| `ART-ITEM` | As §3.2 of the board core | `type` is `bug` (`BC-TYP-001`). Resolution values for this type (`BC-TYP-002`): `released` (the fix is released and verified), `abandoned`, `duplicate`, `cannot-reproduce`, `not-a-defect`, `converted`. `increments` is `INC-01` for class S. For an expedited item, the item response window is `P-EXPEDITED-WINDOW` (`BC-INB-003`) |
| `ART-JOURNAL` | As §3.3 of the board core | Decision kinds registered for this type (`BC-TYP-002`): `expedite` (`D-EXPEDITE`), `mitigate` (`D-MITIGATE`), `no-repro` (`D-NOREPRO`), `convert` (`D-CONVERT`). A duplicate closure uses kind `routing`. Every request for `G-INTAKE`, `G-FIX`, `G-RELEASE` and each decision point of §4.9 is a Request entry |
| `ART-PLAN` | Classes M and L only, produced by `BW-REF-FIXPLAN`; owner: Architect | "Criteria covered" lists fix criteria. Class S has no `ART-PLAN`: its single increment is the Fix increment section of `ART-DIAGNOSIS`, written by the Code writer |
| `ART-CHANGE` | Unchanged | The Change Description names the fault locations removed and the regression test |
| `ART-TEST` | Unchanged | Adds the two runs of `BW-REG-002` under "Tests added or changed" |
| `ART-REVIEW` | Unchanged; kinds `code`, `security`, `qa`, and `plan` for the plan review of `BW-REF-FIXPLAN-104` | None |
| `ART-ACCEPT` | Unchanged | "Scope conformance" has one line per reproduction procedure: expected behaviour restored, yes or no, from QA's evidence for `SC-F-01`. It is written by QA; the Product manager writes the confirmation in that section only when the Expected behaviour section cites a Product manager or human answer as its source. "Criteria" reads the Fix criteria table |
| `ART-CLOSURE` | As §3.4 of the board core | `Resolution` takes the values of `ART-ITEM`. The Release section is filled for `released` only and adds the result of `BW-REL-VERIFY`. The clean-up checklist adds "mitigations removed". For `converted`, the link to the feature item is required (`BW-CLS-008`) |

Not used on a bug item: `ART-BRIEF`, `ART-PRODUCT`, `ART-DESIGN`, `ART-CRITERIA`, `ART-RFC`, `ART-TRACE`. `ART-BUG` and `ART-DIAGNOSIS` take their place as §2.2 states. The trace content that `ART-TRACE` holds for a feature is held by the Fix criteria table of `ART-DIAGNOSIS`, with one writing role per column (§2.4).

### 2.2 Reading rule

- **BW-GEN-003** The board core applies to bug items directly and needs no reading rule. When this document applies a phase, an exit criterion, a constraint, a transition or a cross-cutting requirement of the feature workflow to a bug item, each reference in it to a feature artifact or role is read as follows. The table holds only artifact and role substitutions.

  | The feature workflow says | Read, for a bug item |
  |---|---|
  | feature | fix |
  | `ART-BRIEF` | The report sections of `ART-BUG` |
  | `ART-PRODUCT`, its scenarios and scope | The Expected behaviour and Observed behaviour of `ART-BUG`, and the reproduction procedure. The scope is restoring the expected behaviour at the fault locations marked in scope |
  | `ART-DESIGN` | The existing design that the expected behaviour refers to. None is produced |
  | `ART-CRITERIA`, criterion | The Fix criteria table of `ART-DIAGNOSIS`, fix criterion |
  | `ART-TRACE` | The trace columns of the Fix criteria table |
  | `ART-RFC` | The Fix approach and Verification plan of `ART-DIAGNOSIS` |
  | `ART-PLAN`, for class S | The Fix increment section of `ART-DIAGNOSIS` |
  | `G-PLAN` | `G-FIX`; where `G-FIX` does not apply (`BW-CPX-002`), the exit of `BW-REF` |
  | `G-SCOPE` | Not applicable |
  | In Refinement and its sub-phases, as the target of `LB-10`, `LB-14`, `LB-16` | `BW-REF`, at the sub-phase the Decision names |
  | Scope amendment (`D-AMEND-SCOPE`) | A change to the Expected behaviour of `ART-BUG` or to a fix criterion after its baseline |
  | Contract amendment, change of the chosen option (`D-AMEND-OPTION`) | A change to the Fix approach after its baseline |
  | Product manager, as the role that picks up from Input and sets the provisional class | QA |
  | Architect, as the role that re-evaluates the class, approves a plan amendment or a deviation, for class S | Code writer for the class; the Architect for an amendment or a deviation, consulted through a Question |
  | Integration line, for a single increment | The change line, as for a class S feature |
  | Post-release verification checks of `ART-RFC` | The Verification plan of `ART-DIAGNOSIS`, executed in `BW-REL-VERIFY` |

### 2.3 `ART-BUG`: Bug Report

**Purpose.** The statement of what was observed and what was expected. It is the root every later artifact of the item traces back to.

| Section | Complete when |
|---|---|
| Summary | One line naming the observed defect. Required at creation |
| Observed behaviour | States what happened as an observation: an output, a message, a state, a measured value. Required at creation |
| Expected behaviour | States what should have happened and names its source among those of `BW-GEN-002` |
| Where observed | The environment, the version or revision, the exposure (`released` or `unreleased`) and the date of the first observation |
| Steps or conditions | The steps or conditions that led to the observation, as far as the reporter knows them; or "unknown" |
| Evidence | Each of these is given or marked "not captured": the error text or trace; logs or captures; the number of occurrences over a stated period; the number or share of affected users |
| Workaround | The workaround, or "none known" |
| Reporter and origin | The role or human who reported it; for an item created through a hand-off, the source item and finding or check ID |
| References (optional) | Links, related items |
| **Triage** (written by QA) | Each of these is recorded: the defect test result with the source used; the duplicate search (the items compared and the result of `BW-CLS-001` for each, or "none found"); the severity with the criterion matched and the evidence it rests on; the proposed priority band with the adjustments applied; `security-sensitive` yes or no with the surfaces matched; the provisional complexity class with the triggers evaluated; expedited-path eligibility, yes or no; an occurrence log to which later occurrences are appended |

The report is **triage-complete** when every section except References is complete.

**Owner.** The human owner for the report sections; an agent that creates the item MUST draft them (an agent-created item always carries a draft report), and the human owner endorses them by promoting the item. No agent changes a report section after the human owner has endorsed it, as for `ART-BRIEF`. QA for the Triage section. **Produced by** `BW-TODO` (report sections), `BW-TODO-TRIAGE` (Triage). **Consumed by** `BW-INPUT`, `BW-REF-REPRO`, `BW-REF-RCA`, `BW-REF-FIXPLAN`, `BW-PROG`, `BW-REV`, `BW-RFR`, `BW-REL-VERIFY`. **Amendment.** The report sections are amended only by the human owner. After the item leaves TODO, a change to Expected behaviour is a scope amendment (`D-AMEND-SCOPE`, read through `BW-GEN-003`). QA updates the Triage section when new evidence arrives; every change of severity has a Decision (`BW-SEV-002`).

### 2.4 `ART-DIAGNOSIS`: Diagnosis

**Purpose.** Everything between the report and the fix: how the defect is reproduced, what causes it, what "fixed" means, how it will be fixed and how the fix will be verified. Each section has one writing role, as the columns of `ART-TRACE` do.

| Section | Written by | Complete when |
|---|---|---|
| Reproduction | QA | States: the outcome (`reproduced`, `not-reproduced` or `evidence-only`); the environment and revision; the preconditions; the numbered steps; the observed result; the expected result; the reproducibility as "n of m attempts"; the revisions tested, with the last one known to be free of the defect or "not determined"; the location of the captured evidence. For `not-reproduced` and `evidence-only`: each attempt with its environment and how it differed |
| Fix criteria | QA; trace columns as stated | A table of criteria using the criterion fields of `ART-CRITERIA` (§2.8 of the feature workflow) plus four trace columns: Increments and Verified at (Architect; `INC-01` for class S), Tests (Code writer), Evidence and Status (QA, as `FW-TRC-005` requires). Three criteria are mandatory, all `must`: `SC-F-01` executing the reproduction procedure on the fixed build yields the expected behaviour; `SC-F-02` the named regression test fails on the defect revision and passes on the fix revision; `SC-F-03` the change removes the fault at every location the Root cause marks "in scope". A further criterion exists for each released criterion or documented behaviour that the defect violates beyond the reproduction procedure, or the table says "none beyond the mandatory three" |
| Root cause | Code writer | States: the status (`confirmed` or `probable`, as `BW-REF-RCA-002` defines); each fault location (component, unit, revision); the causal chain from the fault to the observed behaviour, each step with its evidence (code at a revision, a log or trace, or an experiment with its result); the introducing change (a revision or an item) or "not determined" with what was examined; the blast radius, each entry marked "in scope", or carrying the ID of the bug item created for it, or "none found" with what was searched; the test gap (why the check suite did not detect the defect); the prevention actions proposed, or "none" |
| Classification | Code writer; Architect for classes M and L | The complexity class with the triggers of `FW-CPX-001` evaluated on the fix; the result of each feature-size trigger of `BW-CPX-003`; `security-sensitive` yes or no with the surfaces matched |
| Fix approach | Code writer (S); Architect (M, L) | States: the options, one for class S and at least two for classes M and L unless a Decision by the Architect records "single viable option" with the reason; for each option a summary, "met" or "not met" with a reason for every `must` fix criterion, the risks, the reversibility and the effect on existing contracts; the recommendation; the Decision (filled at `G-FIX`, or "approved at `G-RELEASE`" where `G-FIX` does not apply under `BW-CPX-002`); the shared contract or "none: single increment"; the data repair steps or "none"; the deviations from Project Context rules or "none"; when the item is security-sensitive, the reference to the Security analyst's threat review |
| Fix increment (S) | Code writer | `INC-01` with: its scope (the fault locations, the regression test, the documentation to update or "none"); its done-when entries, each with a verification method; a status row with the fields of the status table of `ART-PLAN`. For classes M and L: "see `ART-PLAN`" |
| Verification plan | Code writer (S); Architect (M, L) | States: how the fixed build is verified before release; the rollout steps beyond trunk integration or "standard project release"; the rollback procedure; the post-release verification checks, each with a method and a pass condition, the first being the reproduction procedure on the released build; the defect signature and the observation window, verified with the method `observation`, or "not required" with each condition of `BW-VER-002` evaluated false |
| Mitigation | The role that records the `D-MITIGATE` Decision | For each mitigation: what it is, the Decision ID, who applied it and when, how it is removed, and its status (`applied`, `removed`, or `kept` with a Decision ID); or "none" |
| Post-release obligations | The role that defers the element | For each: what is owed, the owning role, the status (`open`, `done` with a reference, `waived` with a Decision ID); or "none" |

**Produced by** `BW-REF-REPRO` (Reproduction, Fix criteria), `BW-REF-RCA` (Root cause, Classification; for class S also Fix approach, Fix increment, Verification plan), `BW-REF-FIXPLAN` (Fix approach, Verification plan, trace columns Increments and Verified at). **Consumed by** `BW-REF-RCA`, `BW-REF-FIXPLAN`, `BW-PROG`, `BW-REV`, `BW-RFR`, `BW-REL`, `BW-REL-VERIFY`; its blast radius and prevention actions are the origin of new items in TODO. **Amendment.** Baselined at `G-FIX` where it applies (`BW-CPX-002`), otherwise at `G-RELEASE`. Before baseline, each section is changed only by its writing role and each new version is recorded in a Handoff. After baseline, the amendments of `FW-GEN-007` apply through `BW-GEN-003`. The trace columns, the status row, Mitigation and Post-release obligations are living. Terminal at Done.

---

## 3. Phase specifications

Every phase uses the fourteen-field template of §3 of the feature workflow, and the three rules stated at the head of that section apply. Where a field says that criteria or constraints of the feature workflow "apply", they are read through `BW-GEN-003`.

The *Labels* field of each phase lists the labels that apply while the phase runs. No role sets or clears a label: the harness derives every label from the item state (`BC-ENF-002`), and "sets" or "clears" in a *Labels* field names the state change that makes the harness do so (a claim, a Request, a Decision, a recorded severity).

**Phases compared with the list in the brief for this specification.**

- *Intake and triage* is split between the column `BW-TODO`, owned by the human, and the sub-phase `BW-TODO-TRIAGE`, owned by QA, so that each has one accountable role.
- *Reproduction* and *root-cause analysis* are separate sub-phases because their owners differ (QA, Code writer).
- One sub-phase is added: `BW-REF-FIXPLAN`, for classes M and L only. A fix that spans several increments or cannot be reverted needs options and a plan, as a feature does; a class S fix does not.
- *Fixing with a regression test* and *review* are not new phases: `BW-PROG` and `BW-REV` apply the feature sub-phases by reference and add the bug-specific criteria.
- *Release* and *verification that the fix holds* are the column `BW-REL` and its sub-phase `BW-REL-VERIFY`. The verification is a sub-phase, not an activity, because QA owns it and it can last for an observation window.

### 3.1 TODO

| Field | Content |
|---|---|
| **ID** | `BW-TODO` |
| **Goal** | Hold defect reports until they are triaged and a human decides to work on them, and guarantee that no report enters the pipeline unless a human decides it. |
| **Owner / participants** | Owner: human owner. Participants: any role or human reports a defect; QA triages (§3.1.1); the Product manager answers on expected behaviour. |
| **Entry criteria** | One of: (a) a new `ART-ITEM` exists with an `id`, a `title`, type `bug`, and an `ART-BUG` whose Summary and Observed behaviour are complete; (b) the item is created through `HO-01`, `HO-02`, `HO-03` or `HO-07` with the draft that hand-off requires; (c) the item arrives through `LB-01` or `LB-02` with the entry that explains why. |
| **Inputs** | Human input or the reporting role's observation. For (b): the finding, the failed check or the evidence of the source item. For (c): the item's existing artifacts. |
| **Activities** | Capture the report. Run `BW-TODO-TRIAGE`. Assign the human owner and the priority. Resolve the reasons recorded by `LB-01` or `LB-02`. Promote the item (`G-INTAKE`), expedite it (`D-EXPEDITE`), or close it (`AB-01`, `AB-30`, `AB-32`, `AB-33`). |
| **Outputs** | `ART-ITEM`, `ART-BUG`, `ART-JOURNAL` (all created here). |
| **Exit criteria** | `BW-TODO-001` `ART-BUG` is triage-complete (§2.3).<br>`BW-TODO-002` `FW-TODO-002` and `FW-TODO-004` hold: the item has a human owner and a priority, and each reason of an earlier `LB-01` or `LB-02` is resolved or dismissed.<br>`BW-TODO-003` A `G-INTAKE` Decision `promote` by the human owner is recorded, or a `D-EXPEDITE` Decision `approve` was given while the item was in TODO (`BW-EXP-003`). |
| **Constraints** | `BW-TODO-101` `FW-TODO-101` and `FW-TODO-103` apply.<br>`BW-TODO-102` No artifact other than `ART-ITEM`, `ART-BUG`, `ART-JOURNAL` and, for a closure, `ART-CLOSURE` is created in this column.<br>`BW-TODO-103` No role starts a reproduction, a diagnosis or a fix on an item in TODO. The only exception is the reproduction that `BW-EXP-008` allows while a `D-EXPEDITE` request is pending. |
| **Human gate** | Yes: `G-INTAKE`, as in the feature workflow, with the differences stated in `BW-HUM-002`: QA requests it for `sev:1` and `sev:2` items, as a requested `G-INTAKE` (`BC-INB-004`) that gets reminders under `FW-HUM-005`. Decision points: `D-EXPEDITE`, `D-CONVERT`. |
| **Questions & escalation** | To the human owner: information missing from the report, including what must be asked of a human reporter who is not the owner; the owner answers or obtains the answer and relays it (`FW-QST-003`: a human other than the owner is reached only through the owner). To the Product manager: the source of the expected behaviour. While waiting: triage continues on the other sections. |
| **Failure & loop-back** | No backward transition: this is the first column. Closures: `AB-01`, `AB-30`, `AB-32`, `AB-33`. Hand-off: `HO-04`. |
| **Parallelism** | Any number of items. No other phase depends on an item in TODO. |
| **Labels** | Receives `parked`. Through triage and the decisions: `phase:triage`, `sev:*`, `complexity:*`, `security-sensitive`, `needs:human-approval`, `needs:human-answer`, `expedited`. On promotion clears `parked` and `stale`. |

#### 3.1.1 Triage

| Field | Content |
|---|---|
| **ID** | `BW-TODO-TRIAGE` |
| **Goal** | Establish, from the report and existing records alone, whether it describes a defect, whether the defect is already known, how severe it is and which priority to propose, so that the human owner can decide at `G-INTAKE`. |
| **Owner / participants** | Owner: QA. Participants: Product manager (source of expected behaviour), Security analyst (severity of a security-related report), human owner (answers). |
| **Entry criteria** | The Summary and Observed behaviour of `ART-BUG` are complete and the item has no `sev:*` label; or new evidence reached a triaged item (`BW-CLS-002`, a new occurrence). QA holds the claim. |
| **Inputs** | `ART-BUG`; the Project Context (documentation, core scenarios, criteria of released items); the open and closed items of the board; `ART-JOURNAL`. |
| **Activities** | Obtain the missing report sections through Questions. Apply the defect test (`BW-GEN-002`). Search for duplicates (`BW-CLS-001`). Assign the severity (`BW-SEV-001`). Compute the proposed priority band (`BW-SEV-003`). Classify the item as security-sensitive or not and set the provisional complexity class. Check the eligibility for the expedited path and request `D-EXPEDITE`. Request `G-INTAKE` for `sev:1` and `sev:2`. |
| **Outputs** | `ART-BUG` (Triage section); `ART-ITEM` (labels, links, provisional class). |
| **Exit criteria** | `BW-TODO-TRIAGE-001` Every report section of `ART-BUG` except References is complete.<br>`BW-TODO-TRIAGE-002` The defect test result is recorded with the source used. When no source exists, a `D-CONVERT` request is issued and this sub-phase does not exit before its Decision.<br>`BW-TODO-TRIAGE-003` The duplicate search lists the items compared with the result of `BW-CLS-001` for each, or "none found", and no compared item satisfies `BW-CLS-001`.<br>`BW-TODO-TRIAGE-004` The severity is recorded with the criterion matched and the evidence of `ART-BUG` it rests on, and the matching `sev:*` label is set.<br>`BW-TODO-TRIAGE-005` The proposed priority band is recorded with each adjustment of `BW-SEV-003` applied or marked not applicable.<br>`BW-TODO-TRIAGE-006` The `security-sensitive` classification with the surfaces matched and the provisional complexity class with its triggers are recorded. When the item is security-sensitive, a Question to the Security analyst about the severity is `answered`.<br>`BW-TODO-TRIAGE-007` When `BW-EXP-001` holds, a `D-EXPEDITE` request is issued. When the severity is `sev:1` or `sev:2`, a `G-INTAKE` request is issued. |
| **Constraints** | `BW-TODO-TRIAGE-101` The severity is assigned from the criteria of `BW-SEV-001` only: the effort to fix and the identity of the reporter are not inputs.<br>`BW-TODO-TRIAGE-102` QA does not edit the report sections; missing information is a Question to the human owner.<br>`BW-TODO-TRIAGE-103` QA proposes a priority band and does not set the priority (`FW-INPUT-102`).<br>`BW-TODO-TRIAGE-104` Triage uses the report and existing records only; it runs no reproduction. |
| **Human gate** | None in this sub-phase. Its output is submitted to `G-INTAKE`. Decision points: `D-CONVERT`, `D-EXPEDITE`. |
| **Questions & escalation** | To the human owner: missing report sections. To the Product manager: whether a documented behaviour covers the situation. To the Security analyst: whether a security control is bypassed. While waiting: the severity is assigned on the available evidence and raised when the answer requires it (`BW-SEV-002`). |
| **Failure & loop-back** | `AB-30` (duplicate). `AB-32` or `AB-33` on the `D-CONVERT` Decision. A report whose blocking Question to a human stays unanswered after the last reminder remains in TODO with `stale`; nothing else happens. |
| **Parallelism** | Any number of items. For an expedited item, the exit criteria not needed for `D-EXPEDITE` (`-003`, `-005`, `-006`) MAY be completed concurrently with `BW-REF-REPRO` (`BW-EXP-003`). |
| **Labels** | Sets `phase:triage`, `sev:*`, `complexity:*`, `security-sensitive`, `needs:human-approval` (requests). Clears `phase:triage` on exit. |

### 3.2 Input

| Field | Content |
|---|---|
| **ID** | `BW-INPUT` |
| **Goal** | Hold the bugs a human committed to the pipeline, in priority order, and guarantee that the next bug picked up is the highest-priority one with a triage-complete report. |
| **Owner / participants** | Owner: QA (pick-up and intake check). Participant: human owner (orders priorities, may withdraw the item). |
| **Entry criteria** | `BW-TODO-001` to `BW-TODO-003` are met. |
| **Inputs** | `ART-ITEM`, `ART-BUG`. |
| **Activities** | Those of `FW-INPUT`. At pick-up: run the intake check, claim `BW-REF-REPRO`, move the item to In Refinement. An expedited item is picked up at once. |
| **Outputs** | `ART-ITEM` (claim, column, labels), `ART-JOURNAL` (Handoff). |
| **Exit criteria** | `BW-INPUT-001` The intake check passes: `BW-TODO-001` and `BW-TODO-002` hold at pick-up time.<br>`BW-INPUT-002` The item is the next one the harness orders for QA under `BC-SCH-001` (one priority scale across item types, `expedited` first), or a human Decision designates it.<br>`BW-INPUT-003` QA's claim on `BW-REF-REPRO` is recorded in `ART-ITEM`. |
| **Constraints** | `BW-INPUT-101` `FW-INPUT-101`, `FW-INPUT-102` and `FW-INPUT-103` apply. |
| **Human gate** | None. The human owner MAY reorder, withdraw (`LB-01`) or abandon (`AB-01`) the item at any time. |
| **Questions & escalation** | None. A deficient report goes back through `LB-01` with the list of what is missing. |
| **Failure & loop-back** | `LB-01` to TODO. `AB-01` to Done. |
| **Parallelism** | Any number of items wait. In Refinement depends on this phase. |
| **Labels** | As `FW-INPUT`: sets and clears `blocked` for a dependency that is not in Done; `LB-01` sets `parked`. |

### 3.3 In Refinement (diagnosis)

| Field | Content |
|---|---|
| **ID** | `BW-REF` |
| **Goal** | Turn a triaged report into a diagnosis: a reproduction, a root cause, the fix criteria and a fix approach, approved by a human when the fix is class M or L, such that the fix starts with no open blocking question. |
| **Owner / participants** | Owner: QA until `BW-REF-REPRO` exits, then the Code writer until `BW-REF-RCA` exits, then (M, L) the Architect until the column exits. Participants: Security analyst, Product manager, Designer, Doc writer, human owner. |
| **Entry criteria** | `BW-INPUT-001` to `BW-INPUT-003` are met; or the item arrives through `LB-10`, `LB-14`, `LB-16`, `LB-33` or `LB-34` with an entry naming the target sub-phase. |
| **Inputs** | `ART-ITEM`, `ART-BUG`, `ART-JOURNAL`, Project Context, human input. On re-entry: every existing artifact. When the item waited on a research item: the answer delivered through `HO-10`. |
| **Activities** | Run the sub-phases (§3.3.1 to §3.3.3). Propose a mitigation when one exists (`D-MITIGATE`). Evaluate the feature-size triggers and request `D-CONVERT` when one is true. Where `G-FIX` applies (`BW-CPX-002`): obtain the plan review when required (`BW-REF-FIXPLAN-104`), submit `G-FIX` and, on approval, set the approved versions to `approved`. On re-entry: restart at the sub-phase the entry names, then re-check the exit criteria of every later sub-phase. |
| **Outputs** | `ART-DIAGNOSIS`: `approved` when `G-FIX` applies, `ready` otherwise. `ART-PLAN` (M, L). `ART-ITEM` (class). |
| **Exit criteria** | `BW-REF-001` Each sub-phase has a Handoff of reason `exit`, or a Decision recording that it is skipped under `BW-CPX-002`.<br>`BW-REF-002` No Question of the item is both `open` and `blocking`.<br>`BW-REF-003` Where `G-FIX` applies (`BW-CPX-002`): a `G-FIX` Decision `approve` by the human owner names the versions of `ART-BUG`, `ART-DIAGNOSIS` and `ART-PLAN`, the chosen option, the integration policy and the complexity class; each named artifact has status `approved` at that version.<br>`BW-REF-004` Every feature-size trigger of `BW-CPX-003` is recorded false for the chosen approach, or a `D-CONVERT` Decision `keep` or `split` is recorded.<br>`BW-REF-005` Every provisional assumption is confirmed or rejected in the `G-FIX` Decision; when `G-FIX` does not apply, each is listed in `ART-DIAGNOSIS` for confirmation at `G-RELEASE` (`FW-QST-005`). |
| **Constraints** | `BW-REF-101` No `ART-CHANGE` is created in this column.<br>`BW-REF-102` Code written to diagnose (instrumentation, experiments, bisection scripts) is throwaway: it lives on a scratch line (`BC-GEN-001`), named in the Handoff, and never on a change line or an integration line of the item.<br>`BW-REF-103` After a re-entry, `G-FIX` MUST be passed again when it applies.<br>`BW-REF-104` No role changes the Expected behaviour of `ART-BUG`; a change is a scope amendment decided by the human owner. |
| **Human gate** | `G-FIX` where `BW-CPX-002` requires it: submitted by the Architect once `BW-REF-FIXPLAN` has exited (M, L), or by the Code writer once `BW-REF-RCA` has exited (class S, security-sensitive). The human owner approves the root cause as recorded with its status, the fix criteria, the option chosen, `ART-PLAN`, the verification plan, the complexity class, the integration policy and each provisional assumption. No response: the item waits with `needs:human-approval`; `stale` after `P-GATE-WINDOW`; nothing is implemented. Decision points: `D-NOREPRO`, `D-CONVERT`, `D-MITIGATE`. |
| **Questions & escalation** | See each sub-phase. |
| **Failure & loop-back** | `LB-02` (a), (c) to TODO. Inside the column: `LB-30`, `LB-31`, `LB-32`. Closures: `AB-01`, `AB-30`, `AB-31`, `AB-32`, `AB-33`. Hand-offs: `HO-04`, `HO-05`. A dependency on another item: `blocked` in place (`BW-GEN-005`). |
| **Parallelism** | The sub-phases run in sequence. For an expedited item, `BW-REF-REPRO` and `BW-REF-RCA` run concurrently (`BW-EXP-003`). A mitigation MAY be applied at any time after its Decision, by a human only (`BW-HUM-003`). In Progress depends on this column. |
| **Labels** | Sets `phase:repro`, `phase:rca`, `phase:fixplan` (through the sub-phases), `complexity:*`, `security-sensitive`, `mitigated`, `blocked`, `needs:human-approval`. Clears every `phase:*` label and `needs:human-approval` on exit. |

#### 3.3.1 Reproduction

| Field | Content |
|---|---|
| **ID** | `BW-REF-REPRO` |
| **Goal** | Produce a reproduction procedure that makes the defect appear on a named revision, and the fix criteria derived from it; or establish, with a record of what was tried, that the defect cannot be reproduced. |
| **Owner / participants** | Owner: QA. Participants: Code writer (how to put a build in a given state), Product manager (expected behaviour), human owner (answers, `D-NOREPRO`). |
| **Entry criteria** | The item is in In Refinement and QA holds the claim. On re-entry (`LB-30`): the Question naming what the procedure lacks exists. |
| **Inputs** | `ART-BUG`; the Project Context (environments designated for verification); builds of the affected revision; human input. |
| **Activities** | Execute the steps of `ART-BUG` on the affected revision. Reduce them to the shortest procedure that still shows the defect. Test neighbouring revisions to find the last one free of the defect. Capture evidence. Write the Reproduction section. Write the mandatory fix criteria `SC-F-01` and `SC-F-02` and any criterion for a further violated behaviour. When the defect does not appear: record each attempt, ask for the missing information, then request `D-NOREPRO`. |
| **Outputs** | `ART-DIAGNOSIS` (Reproduction, Fix criteria). |
| **Exit criteria** | `BW-REF-REPRO-001` The Reproduction section is complete (§2.4) and states an outcome.<br>`BW-REF-REPRO-002` For outcome `reproduced`: QA executed the procedure on the named revision, the reproducibility "n of m" has n ≥ 1 and m ≥ 2, and evidence of at least one occurrence is captured.<br>`BW-REF-REPRO-003` For any other outcome: at least `P-ATTEMPT-LIMIT` attempts (`BC-GEN-002`) are recorded for each environment named in `ART-BUG`, or for the nearest environment the Project Context designates; a Question asking for the missing information is `answered` or has passed its last reminder; and a `D-NOREPRO` Decision `proceed-on-evidence` is recorded.<br>`BW-REF-REPRO-004` The Fix criteria table holds `SC-F-01` and `SC-F-02` with every criterion field complete, and a row for each further violated behaviour or "none beyond the mandatory three". |
| **Constraints** | `BW-REF-REPRO-101` A reproduction that changes data or adds load runs only in an environment the Project Context designates for verification.<br>`BW-REF-REPRO-102` QA does not change the code under test.<br>`BW-REF-REPRO-103` QA does not reinterpret the Expected behaviour; an ambiguity is a Question to the Product manager, and a change is a scope amendment. |
| **Human gate** | None. Decision point: `D-NOREPRO`. |
| **Questions & escalation** | To the human owner: the missing conditions of the observation. To the Code writer: how to reach a state. To the Product manager: the expected result of a step. While waiting: attempts continue in the other environments. |
| **Failure & loop-back** | `AB-31` (`D-NOREPRO`: `close`). `LB-02` (a) to TODO (`D-NOREPRO`: `park`). `AB-30` when the procedure shows the item is a duplicate. |
| **Parallelism** | `BW-REF-RCA` depends on it, except for an expedited item, where both run concurrently and `BW-REF-RCA` cannot exit before this sub-phase states an outcome. |
| **Labels** | Sets `phase:repro`; clears it on exit. Sets `needs:human-approval` at `D-NOREPRO`. |

#### 3.3.2 Root-cause analysis

| Field | Content |
|---|---|
| **ID** | `BW-REF-RCA` |
| **Goal** | Establish the fault and the causal chain from it to the observed behaviour, with evidence for each step, and determine how large the fix is. For a class S fix, also state the fix approach and how it will be verified. |
| **Owner / participants** | Owner: Code writer. Participants: QA (reproduction, fix criteria), Architect (consulted on the system's structure; takes over for classes M and L), Security analyst (when a security-sensitive surface is involved), human owner (decision points). |
| **Entry criteria** | `BW-REF-REPRO-001` to `BW-REF-REPRO-004` are met and the Code writer holds the claim. For an expedited item: `ART-BUG` is triage-complete for the sections `BW-EXP-003` requires. On re-entry (`LB-31`, `LB-32`, `LB-33`, `LB-34`, `LB-10`): the entry naming what is disproved or missing exists. |
| **Inputs** | `ART-BUG`; `ART-DIAGNOSIS` (Reproduction, Fix criteria); the Project Context (the system, its history, its rules); on re-entry, the failing results; the answer of a research item delivered through `HO-10`. |
| **Activities** | Locate the fault. Build the causal chain and support each step with evidence. Confirm the root cause by an experiment. Identify the introducing change. Search for the blast radius and create a bug item for each affected location left out of scope. State the test gap and the prevention actions. Evaluate the complexity class and the feature-size triggers. Have QA add the fix criterion `SC-F-03`. (S) Write the Fix approach, the Fix increment and the Verification plan. Propose a mitigation when one exists. |
| **Outputs** | `ART-DIAGNOSIS` (Root cause, Classification; for class S also Fix approach, Fix increment, Verification plan); `ART-ITEM` (class, labels); new bug items for blast-radius entries out of scope. |
| **Exit criteria** | `BW-REF-RCA-001` The Root cause section is complete (§2.4): every step of the causal chain cites its evidence.<br>`BW-REF-RCA-002` The status is `confirmed` when an experiment is recorded in which changing only the faulty condition makes the reproduction procedure stop showing the defect; otherwise it is `probable`, with the reason no such experiment was possible.<br>`BW-REF-RCA-003` Every blast-radius entry is marked "in scope" or carries the ID of an existing bug item, or the section says "none found" with what was searched.<br>`BW-REF-RCA-004` The Classification section is complete, the `complexity:*` label matches it, and each feature-size trigger has a result.<br>`BW-REF-RCA-005` The Fix criteria table holds `SC-F-03` naming every fault location marked in scope, with Verifiability `confirmed` by QA.<br>`BW-REF-RCA-006` (S) The Fix approach, Fix increment and Verification plan sections are complete, and the single option is "met" for every `must` fix criterion.<br>`BW-REF-RCA-007` No Question whose answer belongs in these sections is both `open` and `blocking`. |
| **Constraints** | `BW-REF-RCA-101` No fix is implemented in this sub-phase (`BW-REF-101`, `BW-REF-102`).<br>`BW-REF-RCA-102` A root cause with status `probable` MUST be stated as such in every later gate request, and makes the observation window mandatory (`BW-VER-002`).<br>`BW-REF-RCA-103` The Code writer does not change the Reproduction or Fix criteria sections; it uses `LB-30` or a Question to QA. |
| **Human gate** | None in this sub-phase. For class S its output is approved at `G-RELEASE`; for classes M and L at `G-FIX`. Decision points: `D-CONVERT`, `D-MITIGATE`. |
| **Questions & escalation** | To QA: the reproduction. To the Architect: the intended structure and contracts. To the Security analyst: whether a security control is involved. To the human owner: through the owning role only (`FW-QST-003`). A question that no role and no human can answer from existing knowledge: `HO-05`. While waiting: the analysis continues on the other steps of the chain. |
| **Failure & loop-back** | `LB-30` to `BW-REF-REPRO`. `AB-30` when the fault is the root cause of an open item. `AB-33` or `HO-04` on `D-CONVERT`. After `P-REWORK-LIMIT` re-entries through `LB-33` or `LB-34`: the Code writer, as owner of this sub-phase, requests `D-DISPUTE` (`FW-GEN-009`). A failing step inside the sub-phase is bounded by `P-ATTEMPT-LIMIT` (`BC-GEN-002`). |
| **Parallelism** | `BW-REF-FIXPLAN` (M, L) or In Progress (S) depends on it. For an expedited item it MAY exit on the proximate cause, the rest becoming post-release obligations (`BW-EXP-003`). |
| **Labels** | Sets `phase:rca`; clears it on exit. Updates `complexity:*`; sets `security-sensitive`; sets `blocked` while the item waits on another item. |

#### 3.3.3 Fix plan (M, L)

| Field | Content |
|---|---|
| **ID** | `BW-REF-FIXPLAN` |
| **Goal** | Produce a fix approach chosen among compared options and an `ART-PLAN` whose increments, once complete, satisfy every fix criterion. |
| **Owner / participants** | Owner: Architect. Participants: Code writer (root cause, sizing), QA (where each fix criterion can be verified), Security analyst (threat review, mandatory when the item is security-sensitive), Doc writer, human owner (answers; chooses the option at `G-FIX`). |
| **Entry criteria** | `BW-REF-RCA-001` to `BW-REF-RCA-005` and `-007` are met, the class is M or L, and the Architect holds the claim. For class S the sub-phase is skipped; the Code writer records the Decision. On re-entry (`LB-32`, `LB-10`): the entry naming what to change exists. |
| **Inputs** | `ART-DIAGNOSIS` (Reproduction, Fix criteria, Root cause, Classification); `ART-BUG`; Project Context. |
| **Activities** | Build the fix options and assess each against every `must` fix criterion. Recommend one. Define the shared contract when increments share one. Write the data repair steps when the blast radius lists affected data. Write the Verification plan. Produce `ART-PLAN` as `FW-REF-PLAN` requires. Fill the trace columns Increments and Verified at. Obtain the threat review when the item is security-sensitive. Re-evaluate the class and the feature-size triggers. |
| **Outputs** | `ART-DIAGNOSIS` (Fix approach, Verification plan, trace columns); `ART-PLAN`; `ART-ITEM` (class, increments). |
| **Exit criteria** | `BW-REF-FIXPLAN-001` The Fix approach and Verification plan sections are complete (§2.4), except Decision.<br>`BW-REF-FIXPLAN-002` The recommended option is "met" for every `must` fix criterion.<br>`BW-REF-FIXPLAN-003` `ART-PLAN` satisfies `FW-REF-PLAN-001`, `FW-REF-PLAN-002`, `FW-REF-PLAN-003` and `FW-REF-PLAN-006`, and every fix criterion has Increments and Verified at filled.<br>`BW-REF-FIXPLAN-004` When the item is security-sensitive: a Question to the Security analyst requesting a threat review of the current Fix approach is `answered` and every objection is resolved.<br>`BW-REF-FIXPLAN-005` The class and each feature-size trigger are re-evaluated and recorded.<br>`BW-REF-FIXPLAN-006` No Question whose answer belongs in these sections or in `ART-PLAN` is both `open` and `blocking`. |
| **Constraints** | `BW-REF-FIXPLAN-101` `FW-REF-PLAN-101` to `FW-REF-PLAN-103` apply.<br>`BW-REF-FIXPLAN-102` The Architect does not change the Reproduction, Fix criteria or Root cause sections; it uses `LB-31` or a Question.<br>`BW-REF-FIXPLAN-103` No option adds or changes a behaviour that an end user can observe beyond the Expected behaviour of `ART-BUG`; such an option makes trigger F1 of `BW-CPX-003` true.<br>`BW-REF-FIXPLAN-104` *Plan review.* (L) Before `G-FIX` is requested, an Architect instance that did not author the fix plan reviews `ART-DIAGNOSIS` (Fix approach, Verification plan) and `ART-PLAN` as a whole, with the same checklist as the plan review of the feature workflow, and issues an `ART-REVIEW` of kind `plan`; the `G-FIX` request includes it. (M) A project MAY declare the same review as an extension step. When `G-FIX` does not apply because the item is expedited, the review is completed before `G-RELEASE` is requested and is part of that request. |
| **Human gate** | None in this sub-phase. `G-FIX` follows it (§3.3), except for an expedited item. |
| **Questions & escalation** | To the Code writer: the fault and the size of a change. To QA: the earliest increment at which a criterion can be verified. To the Security analyst: threats. To the human owner: an early choice between options when the breakdown differs per option, asked as a blocking Question. While waiting: work continues on the other options. |
| **Failure & loop-back** | `LB-31` to `BW-REF-RCA`. `LB-32` brings the item back here from `G-FIX`. `HO-04` on `D-CONVERT`. |
| **Parallelism** | Nothing else runs on the item. In Progress depends on it through `G-FIX`. |
| **Labels** | Sets `phase:fixplan`; clears it on exit. Updates `complexity:*`; sets `user-facing` and `security-sensitive` on the increments concerned. `G-FIX` sets and clears `needs:human-approval`. |

### 3.4 In Progress (fix)

| Field | Content |
|---|---|
| **ID** | `BW-PROG` |
| **Goal** | Implement and test the fix to the full bar, with a regression test that fails before the fix and passes after it, and with nothing reaching the trunk. |
| **Owner / participants** | Owner: Code writer. Participants: Architect (amendments; deviations, within the limits of the feature workflow), Doc writer (documentation patches, which the Code writer applies on the change line), QA (answers on the reproduction and the fix criteria), human owner (decision points). |
| **Entry criteria** | `BW-REF-001` to `BW-REF-005` are met; or the item arrives through `LB-13` or `LB-15` with a plan amendment (M, L) or a Decision naming what to rework (S). An increment arrives through `LB-12` with its `ART-REVIEW` reports. |
| **Inputs** | `ART-DIAGNOSIS`, `ART-PLAN` (M, L), `ART-BUG`, `ART-JOURNAL`, Project Context. |
| **Activities** | For each increment, run `FW-PROG-IMPL` then `FW-PROG-TEST`. Write the regression test, run it on the defect revision and record the failure; implement the fix; run it again and record the pass. Implement the data repair steps as an increment when the Fix approach lists some. Fill the Tests column of the Fix criteria table. |
| **Outputs** | Per increment: `ART-CHANGE`, `ART-TEST`. `ART-DIAGNOSIS` (Tests column; status row for class S). `ART-PLAN` (status table, M and L). |
| **Exit criteria** | `BW-PROG-001` `FW-PROG-002` and `FW-PROG-003` hold; `FW-PROG-001` holds when `ART-PLAN` has more than one increment.<br>`BW-PROG-002` For each increment, `FW-PROG-IMPL-001` to `FW-PROG-IMPL-009` and `FW-PROG-TEST-001` to `FW-PROG-TEST-008` hold.<br>`BW-PROG-003` `BW-REG-001` to `BW-REG-003` are satisfied on the head revision, or a `D-WAIVER` Decision under `BW-REG-004` is recorded. |
| **Constraints** | `BW-PROG-101` `FW-PROG-101` to `FW-PROG-106`, `FW-PROG-IMPL-101` to `FW-PROG-IMPL-104` and `FW-PROG-TEST-101` to `FW-PROG-TEST-103` apply.<br>`BW-PROG-102` The change set contains only: the removal of the fault at the locations in scope, the regression test, the documentation updates and the data repair steps of the Fix approach. An incidental change is allowed only when the check suite cannot pass without it, and is listed with that reason. Any other improvement becomes a new item.<br>`BW-PROG-103` The Code writer does not change the Reproduction or Fix criteria sections of `ART-DIAGNOSIS`. |
| **Human gate** | None to work in this column. Decision points: `D-WAIVER` (regression test, done-when entry), `D-AMEND-SCOPE`, `D-AMEND-OPTION`, `D-PAUSE`. |
| **Questions & escalation** | As `FW-PROG-IMPL` and `FW-PROG-TEST`. To QA: a step of the reproduction procedure, and what counts as proof for a fix criterion. |
| **Failure & loop-back** | `LB-11` inside the column. `LB-33` (S) or `LB-10` (M, L) to `BW-REF` when the root cause or the approach is disproved. `AB-01` to Done. |
| **Parallelism** | Increments with no dependency between them run concurrently (M, L). The item's column is derived as `FW-GEN-005` states when `ART-PLAN` exists; a class S item follows its single increment. |
| **Labels** | As `FW-PROG`: `phase:impl`, `phase:test`, `blocked`; receives `rework`. |

### 3.5 In Review

| Field | Content |
|---|---|
| **ID** | `BW-REV` |
| **Goal** | Guarantee that no fix becomes a release candidate without independent `pass` verdicts from the code, security and QA perspectives on the same revision, and without proof that the whole meets every fix criterion. |
| **Owner / participants** | Owner: the Code reviewer, the Security analyst and QA, each for the feature sub-phase it owns; the Code writer for the integration of each reviewed increment (`FW-REV-002` to `FW-REV-004`); QA for the acceptance and the column exit. Participants: Code writer, Architect, Product manager, Doc writer, human owner (`G-INTEGRATE`). |
| **Entry criteria** | For an increment: `BW-PROG-002` and `BW-PROG-003` are met. For the item re-entering through `LB-17`: the Handoff naming the conflict or the failing checks exists. |
| **Inputs** | `ART-CHANGE`, `ART-TEST`, `ART-DIAGNOSIS`, `ART-PLAN` (M, L), `ART-BUG`, Project Context, earlier `ART-REVIEW` reports. |
| **Activities** | Run `FW-REV-CODE`, `FW-REV-SEC` and `FW-REV-QA` concurrently on the same head revision, then `FW-REV-ACCEPT`; for class S in the same pass, as for a class S feature. In addition QA executes the reproduction procedure on a build of the head revision, and runs the regression test itself on the defect revision and on the head revision. Request `G-RELEASE` (a Request entry) with the additions of `BW-HUM-004`. A defect found during review that exists independently of the fix becomes a new bug item through the rules of `FW-REV-CODE`, `FW-REV-SEC` and `FW-REV-QA`. |
| **Outputs** | Per increment and round: three `ART-REVIEW` reports. `ART-DIAGNOSIS` (Evidence, Status). `ART-PLAN` (status, M and L). `ART-ACCEPT`. |
| **Exit criteria** | `BW-REV-001` Per increment: `FW-REV-001` and `FW-REV-002` hold; `FW-REV-003` and `FW-REV-004` hold when `ART-PLAN` has more than one increment.<br>`BW-REV-002` `FW-REV-ACCEPT-001` to `FW-REV-ACCEPT-008` hold.<br>`BW-REV-003` The evidence for `SC-F-01` comes from QA executing the reproduction procedure on a build of the release candidate revision, and the evidence for `SC-F-02` from QA's own runs on both revisions. When the Reproduction outcome is `evidence-only`, `SC-F-01` is `waived` by a `D-WAIVER` Decision or verified by the alternative that Decision names.<br>`BW-REV-004` The `G-RELEASE` request contains every element of `BW-HUM-004`. |
| **Constraints** | `BW-REV-101` `FW-REV-101` to `FW-REV-106` and the constraints of `FW-REV-CODE`, `FW-REV-SEC`, `FW-REV-QA` and `FW-REV-ACCEPT` apply.<br>`BW-REV-102` A finding that the change leaves the fault in place at a location marked in scope has severity `blocker`. |
| **Human gate** | `G-INTEGRATE`, as in the feature workflow, only when `ART-PLAN` has more than one increment and the integration policy is `human`. |
| **Questions & escalation** | As `FW-REV`. |
| **Failure & loop-back** | `LB-12` to `FW-PROG-IMPL`. `LB-13` to In Progress. `LB-14` to `BW-REF` when a fix criterion or the Expected behaviour is wrong and the human owner decides so. `AB-01` to Done. |
| **Parallelism** | As `FW-REV`. For an expedited item each reviewing role claims its review before any other work (`BW-EXP-003`). |
| **Labels** | As `FW-REV`: `phase:review-code`, `phase:review-security`, `phase:review-qa`, `phase:acceptance`, `needs:human-approval`, `rework`, `waiver`. |

### 3.6 Ready for Release

| Field | Content |
|---|---|
| **ID** | `BW-RFR` |
| **Goal** | Obtain an informed human decision to release one identified fix. |
| **Owner / participants** | Owner: human owner. Participants: QA, Code writer and Architect (answers). |
| **Entry criteria** | `BW-REV-002` to `BW-REV-004` are met. The item re-enters through `LB-18` with the Decision revoking the approval. |
| **Inputs** | `ART-ACCEPT`, `ART-DIAGNOSIS`, `ART-BUG`, `ART-JOURNAL` (waivers, Decisions). |
| **Activities** | Those of `FW-RFR`. |
| **Outputs** | A `G-RELEASE` Decision in `ART-JOURNAL`; `ART-ITEM`; `ART-DIAGNOSIS` (status `approved`, and `waived` rows for accepted proposals). |
| **Exit criteria** | `BW-RFR-001` `FW-RFR-001` and `FW-RFR-002` hold.<br>`BW-RFR-002` When `G-FIX` did not apply (class S, expedited): the `G-RELEASE` Decision also names the `ART-DIAGNOSIS` version and the complexity class, and confirms or rejects each provisional assumption. |
| **Constraints** | `BW-RFR-101` `FW-RFR-101` to `FW-RFR-103` apply. |
| **Human gate** | Yes: `G-RELEASE`, as in the feature workflow, with the additions of `BW-HUM-004`. |
| **Questions & escalation** | As `FW-RFR`. |
| **Failure & loop-back** | `LB-15` to In Progress. `LB-16` to `BW-REF`. `AB-01` to Done. A rejected provisional assumption sends the item to the sub-phase that relied on it (`FW-QST-005`), through `LB-16`. |
| **Parallelism** | Other items are unaffected. In Release depends on this phase. |
| **Labels** | As `FW-RFR`. |

### 3.7 In Release

| Field | Content |
|---|---|
| **ID** | `BW-REL` |
| **Goal** | Bring the approved fix into the trunk, release it by the project's procedure, establish that the defect is gone from the released system, and leave nothing behind, mitigations included. |
| **Owner / participants** | Owner: Code writer; QA for `BW-REL-VERIFY`. Participants: human owner (trunk integration by default; confirmations), Doc writer (release material), Architect (a rollout step that fails). |
| **Entry criteria** | `BW-RFR-001` and `BW-RFR-002` are met. |
| **Inputs** | `ART-ACCEPT`, `ART-DIAGNOSIS` (Verification plan, Mitigation, Post-release obligations, Root cause), `ART-PLAN` (M, L), `ART-JOURNAL` (`G-RELEASE` Decision), Project Context (release procedure). |
| **Activities** | Activities 1 to 3 of `FW-REL`, including the data repair steps of the Fix approach as release steps. Then `BW-REL-VERIFY`, which takes the place of activity 4. Then removal of each mitigation, and activities 5 to 7 of `FW-REL`. Follow-up items are also created for each prevention action of the Root cause section. |
| **Outputs** | `ART-CLOSURE`; `ART-DIAGNOSIS` (final); `ART-ITEM`; new items in TODO. |
| **Exit criteria** | `BW-REL-001` `FW-REL-001`, `FW-REL-002`, `FW-REL-004`, `FW-REL-005` and `FW-REL-006` hold.<br>`BW-REL-002` `BW-REL-VERIFY-001` to `BW-REL-VERIFY-005` are met.<br>`BW-REL-003` An item exists in TODO for each prevention action of the Root cause section, or the section says "none". |
| **Constraints** | `BW-REL-101` `FW-REL-101` to `FW-REL-105` apply.<br>`BW-REL-102` `ART-CLOSURE` is not issued before `BW-REL-VERIFY` exits.<br>`BW-REL-103` A data repair step runs on real data only as the Verification plan and the `G-RELEASE` Decision describe it. |
| **Human gate** | No new gate. Decision points: `D-TRUNK`, `D-CLEANUP` (folded into the `G-RELEASE` request when nothing they cover changes in between, `BC-INB-002`), `D-ROLLBACK`, `D-WAIVER` (a post-release obligation). No response: as `FW-REL`. |
| **Questions & escalation** | As `FW-REL`. |
| **Failure & loop-back** | `LB-17` to `FW-REV-ACCEPT`. `LB-18` to Ready for Release. `LB-34` to `BW-REF-RCA`. `LB-19` is not used. |
| **Parallelism** | The release steps and the removal of mitigations MAY overlap after the trunk integration. Done depends on this phase. |
| **Labels** | Sets `phase:release` until the release steps are done, then `phase:verify` (through `BW-REL-VERIFY`). Sets `needs:human-approval` at each decision point. Clears `mitigated` when the last mitigation is removed. |

#### 3.7.1 Fix verification

| Field | Content |
|---|---|
| **ID** | `BW-REL-VERIFY` |
| **Goal** | Establish, on the released system, that the defect no longer occurs, and complete what the expedited path deferred. |
| **Owner / participants** | Owner: QA. Participants: Code writer (release state, mitigations), the owners of the post-release obligations, human owner (`D-ROLLBACK`, waivers). |
| **Entry criteria** | `FW-REL-001` and `FW-REL-002` hold: the trunk contains the fix and every release step has a recorded result. QA holds the claim. |
| **Inputs** | `ART-DIAGNOSIS` (Reproduction, Verification plan, Mitigation, Post-release obligations); the released revision; the Project Context (how occurrences are observed in the released environment); `ART-BUG` (occurrence log). |
| **Activities** | Execute each post-release verification check, starting with the reproduction procedure on the released build. When an observation window applies: the harness observes the released environment for the window (`BW-VER-006`); QA records the evidence and the verdict at the end of the window, and on each occurrence. Check that each post-release obligation is done. Check that each mitigation is removed or kept by a Decision. Record the results. A human reporter SHOULD be told that the fix is released, through the human owner (`FW-QST-003`). |
| **Outputs** | `ART-DIAGNOSIS` (results, obligations, mitigation status); the verification results for `ART-CLOSURE`. |
| **Exit criteria** | `BW-REL-VERIFY-001` Every post-release verification check of the Verification plan has result `pass` with evidence obtained on the released revision.<br>`BW-REL-VERIFY-002` When `BW-VER-002` requires an observation window: the window has elapsed since the release, and the record states the source consulted and a count of zero occurrences of the defect signature on the released revision.<br>`BW-REL-VERIFY-003` Every post-release obligation has status `done` with a reference, or `waived` with a `D-WAIVER` Decision.<br>`BW-REL-VERIFY-004` Every mitigation has status `removed`, or `kept` with a Decision ID.<br>`BW-REL-VERIFY-005` The root cause has status `confirmed`, or the observation window of `-002` has elapsed with zero occurrences. |
| **Constraints** | `BW-REL-VERIFY-101` Evidence comes from the released system or from the environment the Verification plan names; a result obtained before the release is not evidence here.<br>`BW-REL-VERIFY-102` QA does not shorten the observation window; a shorter one needs a human Decision (`BW-VER-003`).<br>`BW-REL-VERIFY-103` Verification on the released system changes no user data and runs only what the Verification plan lists. |
| **Human gate** | None. Decision points: `D-ROLLBACK` on a failed check or an occurrence; `D-WAIVER` for an obligation, or for the window when occurrences cannot be observed (`BW-VER-005`). No response: the item stays in In Release; nothing is rolled back. |
| **Questions & escalation** | To the Code writer: the state of the release and of a mitigation. To the human owner: confirmation by a human reporter, when the Verification plan asks for it. While waiting: the other checks and the observation continue. |
| **Failure & loop-back** | `LB-34` to `BW-REF-RCA`. |
| **Parallelism** | The checks, the observation and the obligations run concurrently. Clean-up and `ART-CLOSURE` depend on this sub-phase. |
| **Labels** | Sets `phase:verify`; clears it on exit. Sets `needs:human-approval` at a decision point. |

### 3.8 Done

| Field | Content |
|---|---|
| **ID** | `BW-DONE` |
| **Goal** | Hold closed bug items with a complete and immutable record, whatever their resolution. |
| **Owner / participants** | Owner: human owner. Participants: none. |
| **Entry criteria** | Resolution `released`: `BW-REL-001` to `BW-REL-003` are met. Resolution `abandoned`: as `FW-DONE`. Resolution `duplicate`, `cannot-reproduce`, `not-a-defect` or `converted`: the Decision that §1.5 names for `AB-30` to `AB-33` exists, and the owner of the phase the item was in has written an `ART-CLOSURE` with that resolution, what the register requires and a complete clean-up checklist. |
| **Inputs** | `ART-CLOSURE`, `ART-ITEM`, `ART-JOURNAL`. |
| **Activities** | Those of `FW-DONE`. |
| **Outputs** | `ART-ITEM` (final). Every artifact of the item becomes terminal. |
| **Exit criteria** | None: Done is terminal. The item is closed when `FW-DONE-001`, `FW-DONE-003` and `FW-DONE-004` hold and:<br>`BW-DONE-001` The labels are as `BW-LBL-003` requires. |
| **Constraints** | `BW-DONE-101` `FW-DONE-101` and `FW-DONE-102` apply. A recurrence of a defect whose item is in Done is a new item (`BW-CLS-003`). |
| **Human gate** | None. |
| **Questions & escalation** | None. |
| **Failure & loop-back** | None. |
| **Parallelism** | Not applicable. |
| **Labels** | Clears and keeps what `BW-LBL-003` states. |

---

## 4. Cross-cutting requirements

Only what differs from or adds to §4 of the feature workflow and to the board core.

### 4.1 General

- **BW-GEN-001** The board core applies to bug items in full and directly, with the per-type lists this document declares (`BC-TYP-002`, `BC-TYP-003`): the glossary, `BC-TYP-*`, §3.1 to §3.4 (`FW-ART-*`, `ART-ITEM`, `ART-JOURNAL`, `ART-CLOSURE`), §4 (`FW-QST-001` to `FW-QST-009`), §5 (`FW-RES-001` to `FW-RES-008`), §6 (`FW-LBL-001` to `FW-LBL-005`, with the labels of §4.8 added), §7 (`FW-HUM-001` to `FW-HUM-008`, `BC-INB-*`), §8 to §11 and the shared parameters of §12. These requirements of the feature workflow apply through the reading rule (`BW-GEN-003`): `FW-GEN-001` to `FW-GEN-012`, with the allowed transitions being those of §1.4 and §1.5; §4.3 (`FW-TRC-001` to `FW-TRC-010`), the chain of `FW-TRC-002` reading `ART-BUG` → fix criterion → increment → test → evidence → `G-RELEASE` Decision → trunk revision; `FW-CPX-001`, `FW-CPX-003` and `FW-CPX-008`; §4.8, an extension step of `EXT-INCREMENT-BAR`, `EXT-REVIEW`, `EXT-PRE-RELEASE` or `EXT-RELEASE` running on a bug item, in the phase that applies its host phase, only when its declaration names the item type `bug` (`FW-EXT-001`); the feature parameters of §4.9 that this document uses (`P-INCREMENT-SIZE`, `P-L-INCREMENTS`, `P-TRUNK-EXECUTOR`). `FW-CPX-004` and `FW-CPX-005` are replaced by `BW-CPX-002`. For a bug item, the gates and decision points of §4.9 are the only places where a human is required (`FW-HUM-001`).
- **BW-GEN-002** *Defect test.* An item is of type `bug` only when (a) the observed behaviour is present on the trunk or in a released version, and (b) it contradicts at least one source of expected behaviour: a criterion with status `met` of an item in Done; the project's documentation; a contract or rule of the Project Context; one of the universal expectations (no loss or corruption of persisted data, no bypass of a security control, no crash or hang, no failure of the check suite on the trunk); or a human Decision stating that the behaviour was intended to be otherwise. A behaviour observed only on a line that is not yet integrated into the trunk belongs to the item that owns that line and is raised there as a review finding or a Question. A wanted behaviour that has no source is a feature (`HO-04`).
- `BW-GEN-003` is the reading rule, stated in §2.2.
- **BW-GEN-004** *Type selection.* The role that creates an item, in any workflow, chooses its type by this rule: `bug` when the defect test holds; `research` when what is needed is an answer and no change is specified yet; `feature` otherwise. A bug item created this way carries a draft `ART-BUG` (§2.3). The feature workflow's rules for a defect found outside an increment (`FW-REV-CODE-102`, `FW-REV-QA-103`, the equivalent rule of `FW-REV-SEC`, `D-ROLLBACK`, `FW-REL-005`, `FW-TODO-103`) apply this rule through `HO-01` to `HO-03`. The type is immutable (`BC-TYP-001`): while the item is in TODO, the human owner corrects a wrong type by closing the item (`AB-01`) and having an item of the right type created from the same draft, linked to it; later, a bug changes type only through `D-CONVERT`.
- **BW-GEN-005** `BC-TYP-005` applies: a bug item that depends on another item (`HO-05`, or a dependency recorded in `ART-ITEM`) is not parked; it keeps its column with `blocked` until that item is in Done or its answer is delivered (`HO-10`), and every part of its work that does not depend on the other item continues. This rule, first stated here, is now the rule for every item type.

### 4.2 Severity and priority

- **BW-SEV-001** Every triaged bug has exactly one severity: the first row of this table, read from the top, of which at least one criterion is true. Each criterion is evaluated on the evidence recorded in `ART-BUG` and `ART-DIAGNOSIS`, without regard to any mitigation.

  | Severity | Criteria |
  |---|---|
  | `sev:1` critical | (a) persisted data is lost, corrupted, or disclosed to a party not authorised to see it; (b) a security control is bypassed: the evidence shows an access or an action that authentication or authorisation should refuse; (c) the released system, or one of its deployable components, does not start or serves no request; (d) a core scenario fails for every user and no workaround exists |
  | `sev:2` major | (e) a scenario fails and no workaround exists; (f) a measured value violates the threshold of a non-functional criterion with status `met` of an item in Done; (g) the check suite fails on the head of the trunk |
  | `sev:3` minor | (h) a scenario fails and a workaround exists |
  | `sev:4` trivial | (i) no scenario fails: the defect is limited to wording, layout, logging or documentation |

- **BW-SEV-002** QA sets the severity in `BW-TODO-TRIAGE`. Any role that observes a criterion of a higher row MUST raise the severity at once, with a Decision citing the criterion and the evidence. Only the human owner lowers a severity. Each change updates the `sev:*` label and the Triage section.
- **BW-SEV-003** The proposed priority band is the severity's number (`sev:1` gives `P1`, down to `sev:4` giving `P4`), moved one band more urgent, not beyond `P1`, when `ART-BUG` or the Reproduction section shows that the behaviour was correct in the previous release; and moved one band less urgent, not beyond `P4`, when the exposure is `unreleased` or the label `mitigated` is set. Both adjustments MAY apply and then cancel out. The Project Context maps each band to one value of the project's priority scale, with `P1` mapped to its highest value.
- **BW-SEV-004** The human owner sets the priority of `ART-ITEM` at `G-INTAKE`. When it differs from the mapped value of the proposed band, the Decision states the reason. When the severity, the exposure or the `mitigated` label changes, QA recomputes the proposed band and informs the human owner; the priority itself changes only by the human owner (`FW-INPUT-102`).
- **BW-SEV-005** `BC-SCH-001` applies: the harness orders the work waiting for a role on one priority scale across item types, `expedited` first, then priority, then age; an `expedited` bug pre-empts other work under `BC-SCH-003`. The proposed band of `BW-SEV-003` only proposes the priority; the human owner sets it.
- **BW-SEV-006** QA MUST assign a severity to every report in TODO that has no `sev:*` label before it starts any other new work, after the open Questions addressed to it (`FW-QST-006`).

### 4.3 Expedited path

- **BW-EXP-001** *Eligibility.* An item is eligible when its severity is `sev:1` or `sev:2` and its exposure is `released`, or when its severity rests on criterion (g).
- **BW-EXP-002** *Trigger.* The expedited path starts only on a `D-EXPEDITE` Decision `approve` by the human owner, for an eligible item. Any role MAY propose it; QA MUST request it in triage for an eligible `sev:1` item. The request is a Request entry. The label `expedited` is derived from that Decision (`BW-EXP-007`).
- **BW-EXP-003** *Effects.* The expedited path changes the following and nothing else:
  - (a) A `D-EXPEDITE` Decision `approve` given while the item is in TODO is also its `G-INTAKE` Decision `promote`, with the priority mapped to `P1`. The request says so. Before it is requested, `BW-TODO-TRIAGE-002`, `-004` and the Summary, Observed behaviour, Expected behaviour and Where observed sections MUST be complete; the remaining triage exit criteria are completed before `G-RELEASE` is requested.
  - (b) The item is picked up from Input at once. The harness orders its phases and Questions before any other work (`BC-SCH-001`) and pre-empts other claims under `BC-SCH-003`: the pre-empted instance releases its claim at the next safe point, after a commit and a Handoff of reason `interruption`, never in the middle of an edit.
  - (c) `BW-REF-REPRO` and `BW-REF-RCA` run concurrently. `BW-REF-RCA` MAY exit on the proximate cause; the introducing change, the blast radius beyond the fault location, the test gap and the prevention actions then become post-release obligations.
  - (d) `G-FIX` is not requested. `BW-REF-FIXPLAN` is still required for classes M and L and MAY present a single option. What `G-FIX` would approve is approved at `G-RELEASE`.
  - (e) The item response window (`BC-INB-003`) is set to `P-EXPEDITED-WINDOW`: it applies to every Question, gate and decision point of the item in place of `P-QUESTION-WINDOW` and `P-GATE-WINDOW`, and the item's requests come first in the human inbox (`BC-INB-001`).
  - (f) QA or the Code writer MUST request `D-MITIGATE` as soon as a mitigation is identified.
- **BW-EXP-004** *Safeguards.* The expedited path never skips or weakens: the recorded human Decision that starts it; `FW-GEN-001` and the records of §5 of the board core; a located fault with its causal chain (`BW-REF-RCA-001`, `-002`); the regression test (`BW-REG-001` to `BW-REG-003`), unless a human waives it under `BW-REG-004`; the full bar (`FW-PROG-TEST-003`); three `pass` verdicts on the same revision by instances that did not author the change (`FW-REV-001`, `FW-GEN-008`); `FW-REV-ACCEPT`; `G-RELEASE` by the human owner; `FW-REL-101` to `FW-REL-104`; `BW-REL-VERIFY`. Silence remains no consent (`FW-HUM-005`).
- **BW-EXP-005** Each element deferred under `BW-EXP-003` MUST be recorded as a post-release obligation in `ART-DIAGNOSIS`, with its owning role, when it is deferred. The `G-RELEASE` request lists the open obligations. The item does not reach Done before each is `done` or `waived` (`BW-REL-VERIFY-003`).
- **BW-EXP-006** The expedited path ends only by a human Decision: a `D-EXPEDITE` Decision `end`, or the human owner lowering the severity below `sev:2`. From then on the normal rules apply to every phase not yet exited, `G-FIX` included.
- **BW-EXP-007** The harness derives the label `expedited` from the `D-EXPEDITE` Decision `approve` (`BC-ENF-002`) and keeps it in Done.
- **BW-EXP-008** *Reproduction while the request is pending.* While a `D-EXPEDITE` request is pending for an eligible `sev:1` item, QA MAY start reproduction only: it runs in an environment the Project Context designates for reproduction, never in production, with read-only access to production telemetry. No code is changed, no released system is changed, no other phase starts, and no claim other than QA's is recorded. The attempts and evidence are recorded in the Reproduction section of `ART-DIAGNOSIS` as soon as it exists. On `refuse`, the record stays and the item follows the normal path. *Why:* it changes nothing and saves the first hours of a severe incident.
- **BW-EXP-009** *Vulnerabilities and exposed secrets.* A vulnerability found on the trunk or in a released version, by any workflow, becomes a bug item whose severity follows `BW-SEV-001` (criterion (b) when a control is bypassed); when it is eligible, the finding role proposes `D-EXPEDITE`. The expedited path is then the urgent path for it. An exposed secret is notified at once under `BC-INB-005`, outside the inbox order, and the role that found it stops; the bug item for the exposure follows.

### 4.4 Regression test

- **BW-REG-001** Every fix MUST contain at least one automated test that exercises the fault named in the Root cause section, fails on the defect revision and passes on the head revision of the change line.
- **BW-REG-002** `ART-TEST` MUST record both runs: the revision, the command and the result. In the failing run, the assertion that fails MUST be the one that checks the expected result of the reproduction procedure or, for the outcome `evidence-only`, the behaviour at the fault location.
- **BW-REG-003** The regression test MUST be part of the project's check suite, so that every later run of the suite executes it. `FW-PROG-TEST-004` and `FW-PROG-TEST-103` protect it from being skipped, removed or weakened.
- **BW-REG-004** When the defect cannot be exercised by an automated test, the fix is released only with a `D-WAIVER` Decision by the human owner that names the alternative: a scripted procedure, recorded in `ART-DIAGNOSIS`, that QA executes on the defect revision and on the fix revision with captured evidence. `ART-TEST` lists the behaviour under "Behaviours not automatically testable". For an expedited item, the Decision MAY instead defer the automated test as a post-release obligation, with the same alternative in the meantime.
- **BW-REG-005** The regression test SHOULD be written and seen to fail before the fix is implemented.
- **BW-REG-006** When an item's defect is a recurrence of a defect fixed by an item in Done, the Root cause section MUST state why that item's regression test did not detect it.

### 4.5 Closing without a fix

- **BW-CLS-001** *Duplicate test.* Item B is a duplicate of an open item A when their Expected behaviour does not differ and at least one holds: (a) executing A's reproduction procedure in B's environment and revision produces B's Observed behaviour; (b) B's evidence (an error text or a trace) names a fault location recorded in A's Root cause; (c) a build containing A's fix no longer shows B's Observed behaviour.
- **BW-CLS-002** When the test holds, the surviving item is the one in the more advanced column, or the older one in the same column. The role that closes the other item (`AB-30`) MUST record a Decision in the surviving item's `ART-JOURNAL` giving the closed item's ID, environment and evidence, and MUST add its occurrences to the occurrence log. QA then re-evaluates the severity and the proposed band of the surviving item. No human gate applies; the human owner is informed and MAY create a new item if they disagree (`FW-DONE-101`). A closure the human owner overturns is recorded as a Lesson for the closing role (`BC-LRN-002`).
- **BW-CLS-003** No item is closed as a duplicate of an item in Done. A defect that reappears after its item was closed is a new item whose `ART-ITEM` links name the closed one.
- **BW-CLS-004** *Cannot reproduce.* QA requests `D-NOREPRO` only when `BW-REF-REPRO-003` is satisfied up to the Decision. The human owner answers: `close` (`AB-31`); `park` (`LB-02` (a): the item waits in TODO for a new occurrence); or `proceed-on-evidence`, allowed only when the Evidence section of `ART-BUG` holds an error text or a trace that names a location in the system. The Reproduction outcome then becomes `evidence-only`. No response: the item waits in `BW-REF-REPRO`; nothing is closed.
- **BW-CLS-005** The `ART-CLOSURE` of a `cannot-reproduce` item SHOULD record the defect signature to watch for, so that a later occurrence can be linked to it.
- **BW-CLS-006** *Not a defect.* A role that finds no source of expected behaviour (`BW-GEN-002`), or finds that the observed behaviour is the documented one, requests `D-CONVERT`. Only the human owner closes an item as `not-a-defect` (`AB-32`) or `converted` (`AB-33`).
- **BW-CLS-007** Every closure without a fix has an `ART-CLOSURE` whose clean-up checklist is complete, including the removal of any mitigation or a Decision keeping it.
- **BW-CLS-008** *Converted bugs stay visible.* An item closed as `converted` (`AB-33`) MUST carry an `ART-ITEM` link to the feature item created through `HO-04`, and that feature item a link back; the board MUST show the link on both cards, so that a defect still present in production remains visible until the feature is released.

### 4.6 Verification after release

- **BW-VER-001** A fix is verified on the released system by QA, not by the role that wrote it. The first post-release verification check is the reproduction procedure executed on the released build, unless the outcome is `evidence-only`.
- **BW-VER-002** An observation window, verified with the verification method `observation` (§1 of the board core), is required when at least one holds: the Reproduction outcome is not `reproduced`; the reproducibility is below "m of m"; the root cause has status `probable`; the regression test is waived or deferred; `ART-BUG` records more than one occurrence in a released environment.
- **BW-VER-003** The window lasts `P-VERIFY-WINDOW` from the release. The Verification plan MAY set a longer one and SHOULD do so when the mean interval between the recorded occurrences exceeds one third of `P-VERIFY-WINDOW`: it then lasts at least three times that interval. A shorter window needs a human Decision.
- **BW-VER-004** The fix holds when every post-release check passes and, where a window is required, no occurrence matching the defect signature is recorded on the released revision during it. Otherwise QA requests `D-ROLLBACK` and the item follows `LB-34`, whatever the human decides about the rollback.
- **BW-VER-005** When the Project Context provides no way to observe occurrences in the released environment, QA records "not observable" and the window is satisfied only by a `D-WAIVER` Decision of the human owner.
- **BW-VER-006** *The harness keeps the window.* An observation window spans several sessions, so the harness tracks it as a scheduled job (`BC-ENF-003`): it records the start (the release), the source consulted, each occurrence of the defect signature on the released revision with its time, and the end. It notifies QA at each occurrence and when the window ends. QA records the evidence and the verdict in `ART-DIAGNOSIS`; no session has to remember the window.

### 4.7 Scaling with the size of the fix

- **BW-CPX-001** A bug item has one complexity class, `S`, `M` or `L`, determined by the triggers of `FW-CPX-001` evaluated on the fix (L6 and S4 are withdrawn: a security-sensitive surface no longer decides the class, `BW-CPX-007` does the rest). Class XS does not apply to bug items. QA sets it provisionally in triage from what the report shows; the Code writer evaluates it in `BW-REF-RCA`; the Architect re-evaluates it in `BW-REF-FIXPLAN`; the human owner confirms it at `G-FIX`, or at `G-RELEASE` when `G-FIX` does not apply. `FW-CPX-003` governs raising and lowering it.
- **BW-CPX-002** Phases apply per class as follows.

  | Phase or gate | S | M | L | Who decides a skip |
  |---|---|---|---|---|
  | `BW-TODO-TRIAGE`, `G-INTAKE` | Required | Required | Required | Never skipped |
  | `BW-REF-REPRO` | Required | Required | Required | Never skipped; outcome `evidence-only` only through `D-NOREPRO` |
  | `BW-REF-RCA` | Required; includes the fix approach | Required | Required | Never skipped |
  | `BW-REF-FIXPLAN` | Skipped | Required; at least two options or a "single viable option" Decision | Same as M | Fixed by the class |
  | Plan review (`BW-REF-FIXPLAN-104`) | Not applicable | Optional, when the project declares it | Required | Fixed by the class |
  | `G-FIX` | Required when security-sensitive (`BW-CPX-007`); otherwise not applicable: approved at `G-RELEASE` | Required | Required | Fixed by the class and the `security-sensitive` classification; merged into `G-RELEASE` by `D-EXPEDITE` |
  | `ART-PLAN`, integration line | None: one increment in `ART-DIAGNOSIS`, the change line is the release candidate | `ART-PLAN` required; integration line when it has more than one increment | Same as M | Fixed by the class |
  | `FW-PROG-IMPL`, `FW-PROG-TEST`, regression test | Required | Required | Required | Never skipped; `BW-REG-004` for the test |
  | `FW-REV-CODE`, `FW-REV-QA` | Required | Required | Required | Never skipped |
  | `FW-REV-SEC` | Triage always; full review when a surface is touched | Same as S, plus the cumulative review in `FW-REV-ACCEPT` when security-sensitive and the fix has an integration line | Same as M | Security analyst, from the triage |
  | `G-INTEGRATE` | Not applicable | By the integration policy, when more than one increment | Same as M | Human owner, at `G-FIX` |
  | `FW-REV-ACCEPT` | Same pass as `FW-REV-QA` | Required | Required | Never skipped |
  | `G-RELEASE`, `FW-REL`, `BW-REL-VERIFY` | Required | Required | Required | Never skipped |

- **BW-CPX-003** *Feature-size triggers.* A fix is feature-sized when at least one is true: F1, the fix approach adds or changes a behaviour that an end user can observe, other than restoring the Expected behaviour of `ART-BUG`; F2, `ART-PLAN` has more than `P-L-INCREMENTS` increments; F3, trigger L3 of `FW-CPX-001` is true (an incompatible change to a contract consumed outside the item's own change). The role that finds a trigger true MUST request `D-CONVERT` before `BW-REF` exits.
- **BW-CPX-004** `FW-CPX-006` applies: no role, including a human, skips a phase marked "Never skipped" for one item.
- **BW-CPX-005** `FW-CPX-007` applies: when the class is raised after `BW-REF` has exited, the Architect completes the sections and the `ART-PLAN` that `BW-REF-FIXPLAN` requires before `G-RELEASE` is requested, the request states the change, and `G-FIX` is not requested after the fact.
- **BW-CPX-006** *Smallest path.* A class S bug that is not security-sensitive crosses three sub-phases before implementation (triage, reproduction, root-cause analysis) and two human gates (`G-INTAKE`, `G-RELEASE`), and produces two artifacts before the change set (`ART-BUG`, `ART-DIAGNOSIS`). The smallest feature path outside the XS lane crosses four sub-phases, three gates and six artifacts.
- **BW-CPX-007** *Scrutiny is separate from size.* A fix that touches a security-sensitive surface (§1 of the board core) gets, whatever its class: the label `security-sensitive`; the full security review on every increment that touches a surface; the threat review of its fix approach by the Security analyst; the `deep` tier for its reviewers (agents README); and a human plan review at `G-FIX`, unless `D-EXPEDITE` merges `G-FIX` into `G-RELEASE`. For class S, the Code writer requests `G-FIX` once `BW-REF-RCA` exits, with the Fix approach, Fix increment and Verification plan of `ART-DIAGNOSIS`. *Why:* a one-line fix to an authentication check is small, but its mistakes are costly; forcing it into class L ceremony would push people around the process.

### 4.8 Labels

- **BW-LBL-001** Every label of `FW-LBL-001` (§6 of the board core) keeps its meaning on a bug item. These are added for the type `bug` (`BC-TYP-003`). Like every label, they are derived by the harness from the item state (`BC-ENF-002`); no role sets or clears them.

  | Label | On | Meaning | Derived from |
  |---|---|---|---|
  | `phase:triage`, `phase:repro`, `phase:rca`, `phase:fixplan`, `phase:verify` | Item | The sub-phase is active | Set by the claim on the sub-phase; cleared by its Handoff of reason `exit` or `loop-back` |
  | `sev:1`, `sev:2`, `sev:3`, `sev:4` | Item | The severity (exactly one) | The severity recorded in the Triage section of `ART-BUG` and its latest change Decision (`BW-SEV-002`); replaced, never cleared; lowered only by a Decision of the human owner |
  | `expedited` | Item | The item is on the expedited path | Set by a `D-EXPEDITE` Decision `approve`; cleared by the Decision that ends the path (`BW-EXP-006`); kept in Done when the path ran to the end |
  | `mitigated` | Item | At least one mitigation has status `applied` | The Mitigation section of `ART-DIAGNOSIS`: set while a mitigation is `applied`, cleared when the last one is `removed` |

- **BW-LBL-002** These invariants hold in addition to `FW-LBL-003`: an item has exactly one `sev:*` label from the exit of `BW-TODO-TRIAGE` on; `expedited` is set if and only if a `D-EXPEDITE` Decision `approve` exists that no later Decision ended; `mitigated` is set if and only if `ART-DIAGNOSIS` lists a mitigation with status `applied`; an item has exactly one `complexity:*` label from the exit of `BW-TODO-TRIAGE` on.
- **BW-LBL-003** A bug item in Done carries the labels `FW-LBL-004` allows, plus `sev:*`, `expedited`, and `mitigated` when a mitigation is `kept`. It carries none of the `phase:*` labels above.

### 4.9 Human interaction

- **BW-HUM-001** The gates of a bug item are `G-INTAKE`, `G-FIX`, `G-INTEGRATE` and `G-RELEASE`. Its decision points are those of §4.7.2 of the feature workflow, read through `BW-GEN-003`, plus the four defined below. These lists are complete for the type `bug` (`BC-TYP-003`). `G-SCOPE` and `G-PLAN` do not exist for a bug item. Every request for one of them is a Request entry in `ART-JOURNAL` and reaches the human through the human inbox (`BC-INB-001`).

  | Gate | Transition | Classes | Requested by | What the human approves | Outcomes | No response |
  |---|---|---|---|---|---|---|
  | `G-FIX` | In Refinement → In Progress | M, L; S when security-sensitive (`BW-CPX-007`); not expedited | Architect (M, L); Code writer (S) | The stated versions of `ART-BUG`, `ART-DIAGNOSIS` and `ART-PLAN` (M, L); the root cause with its status; the fix option chosen; the verification plan; the integration policy; the complexity class; the plan review report when one was issued (`BW-REF-FIXPLAN-104`); each provisional assumption | `approve`; `request-changes` (`LB-32`); `park` (`LB-02`); `abandon` | The item waits. `stale` after `P-GATE-WINDOW`. Nothing is implemented |

  | ID | When it arises | What the human decides | While waiting, and on no response |
  |---|---|---|---|
  | `D-EXPEDITE` | A role proposes the expedited path for an eligible item, or the human starts it | `approve`, `refuse`, or later `end` | The normal path applies; only the reproduction of `BW-EXP-008` MAY start. The request is reminded per `FW-HUM-005` with the window `P-EXPEDITED-WINDOW` |
  | `D-MITIGATE` | A role identifies a mitigation, on any bug item | Apply it (naming the human who applies it, among those the Project Context's procedure designates), or refuse; later, remove it or keep it | No mitigation is applied or removed. Diagnosis and the fix continue |
  | `D-NOREPRO` | `BW-CLS-004` | `close`, `park`, or `proceed-on-evidence` | The item waits in `BW-REF-REPRO` |
  | `D-CONVERT` | (a) No source of expected behaviour exists, or the observed behaviour is the documented one (`BW-CLS-006`); (b) a feature-size trigger is true (`BW-CPX-003`) | For (a): `convert` (the behaviour is wanted: `HO-04`, `AB-33`), `keep` (the human states that the behaviour was expected; the Decision becomes the source), `close` (`AB-32`). For (b): `convert` (`HO-04`, `AB-33`), `split` (this item continues with the reduced fix the Decision names; a feature item takes the rest through `HO-04`), `keep` (the item continues as a bug of its class) | The phase that raised it does not exit. Work that does not depend on the answer continues |

- **BW-HUM-002** `G-INTAKE` applies to bug items as the feature workflow defines it, with two differences: for a `sev:1` or `sev:2` item QA requests it at the exit of triage, as a requested `G-INTAKE` (`BC-INB-004`), so the request follows `FW-HUM-003` and gets reminders under `FW-HUM-005`; the request states the severity with its criterion and the proposed priority band. For `sev:3` and `sev:4` items the human owner acts on their own initiative and no reminder is sent.
- **BW-HUM-003** Only a human applies or removes a mitigation, on a `D-MITIGATE` Decision; no agent does, whatever access it has (`OQ-34`). No mitigation involves a change set. An operation that needs one is a fix and follows this workflow.
- **BW-HUM-004** A `G-RELEASE` request for a bug item contains, in addition to what `FW-HUM-003` and `ART-ACCEPT` require: the severity; the root cause with its status (`confirmed` or `probable`); the fix approach; the regression test or its waiver; each mitigation and its status; the verification plan with the observation window; and, when `G-FIX` did not apply, the `ART-DIAGNOSIS` version, the complexity class, the provisional assumptions to confirm, the plan review report when `BW-REF-FIXPLAN-104` required one, and the open post-release obligations. When nothing they cover changes in between, the request also covers `D-TRUNK` and `D-CLEANUP` (`BC-INB-002`).

### 4.10 Project parameters

The shared parameters of §12 of the board core (among them `P-ATTEMPT-LIMIT` and `P-DEFAULT-OWNER`) and the feature parameters named in `BW-GEN-001` apply. These are added; the defaults are assumptions (`A-47`).

| Parameter | Meaning | Default |
|---|---|---|
| `P-EXPEDITED-WINDOW` | Item response window (`BC-INB-003`) set on an expedited item: applies to its Questions, gates and decision points | 2 hours |
| `P-REPRO-ATTEMPTS` | *Withdrawn (`FB-12`): reproduction uses `P-ATTEMPT-LIMIT` per environment (`BW-REF-REPRO-003`).* | — |
| `P-VERIFY-WINDOW` | Length of the observation window | 2 working days |

---

## 5. Hand-offs to other workflows

A hand-off creates a new item in another workflow, or closes this one in favour of it. Nothing moves between workflows in any other way. A hand-off is defined in the file of its source workflow, or in the file of its destination when the source is the feature workflow: `HO-01` to `HO-03` are defined here once, and the feature workflow cites them. `HO-07` (research finds a defect) and `HO-10` (a research answer reaches a waiting bug) are defined in [research-workflow.md](research-workflow.md) §5.

Three rules apply to every hand-off, in both files:

- The role named under "Created by" creates the new item with `ART-ITEM` links naming the source item (`FW-TODO-103`) and records a Handoff in the source item's `ART-JOURNAL` giving the new item's ID. The new item carries the draft the table names: an agent-created item always carries a draft brief or report (§2.3).
- The new item's human owner is the source item's human owner until a human changes it (`BC-TYP-004`; `A-45`).
- Creating an item commits nothing: it enters the pipeline only through its own `G-INTAKE`. A human MAY give that Decision in the same response as the Decision that triggers the hand-off; the two are recorded separately.

| ID | From → to | Trigger | Decided by | Created by | Carried to the new item | The new item starts in | The source item |
|---|---|---|---|---|---|---|---|
| `HO-01` | Feature → Bug | While a feature is in In Progress or In Review, a role finds a defect that exists on the trunk independently of the increment (`FW-REV-CODE-102`, `FW-REV-QA-103`, the equivalent rule of `FW-REV-SEC`; a failing check or a vulnerability found the same way) and the defect test holds | The finding role (creation); the human owner (`G-INTAKE`) | The finding role | A draft `ART-BUG`: Summary, Observed behaviour, Expected behaviour with its source, Where observed (the revision), Steps, Evidence, and as origin the feature item and the finding ID | `BW-TODO`, awaiting `BW-TODO-TRIAGE`. A vulnerability: the finding role proposes `D-EXPEDITE` when eligible (`BW-EXP-009`) | Continues; it is not blocked unless the increment makes the defect worse. The finding gets status `follow-up` with the bug item's ID |
| `HO-02` | Feature → Bug | A post-release verification check of a feature fails and the human owner keeps the release (`D-ROLLBACK`) | Human owner (`D-ROLLBACK`); then `G-INTAKE` or `D-EXPEDITE` | QA | A draft `ART-BUG`: the failed check as Observed behaviour, the criterion it verifies as the source of Expected behaviour, the released trunk revision, exposure `released`, the check results as Evidence, and as origin the feature item and its `ART-CLOSURE` | `BW-TODO`; QA triages it before any other new work (`BW-SEV-006`) and requests `D-EXPEDITE` when eligible | Continues to Done, as `FW-REL` states |
| `HO-03` | Feature → Bug | A follow-up of `FW-REL-005` (a `follow-up` finding or a known limitation) satisfies the defect test | The Code writer creating the follow-up (type, `BW-GEN-004`); the human owner (`G-INTAKE`) | Code writer | A draft `ART-BUG` built from the finding or limitation, with the feature item and the finding ID as origin | `BW-TODO`, awaiting `BW-TODO-TRIAGE` | Its `ART-CLOSURE` lists the bug item under Follow-ups |
| `HO-04` | Bug → Feature | `D-CONVERT` answered `convert` or `split` | Human owner (`D-CONVERT`) | The role that requested `D-CONVERT` | A draft `ART-BRIEF` that is intake-complete (§2.4 of the feature workflow): Intent from the Summary; Problem from the Observed and Expected behaviour and the affected users; Desired outcome, which for trigger (b) includes "the reproduction procedure of this bug yields the expected behaviour"; Known constraints, including the severity, any mitigation in place and the regression test of `BW-REG-001` as a required criterion; Dependencies; References to the `ART-BUG` and `ART-DIAGNOSIS` versions | `FW-TODO`. The human owner completes or endorses the brief and promotes it through `G-INTAKE` | `convert`: closes through `AB-33`; any mitigation is kept by a Decision and listed in the brief. `split`: continues with the reduced fix |
| `HO-05` | Bug → Research | The owner of `BW-REF-REPRO`, `BW-REF-RCA` or `BW-REF-FIXPLAN` cannot complete the phase because of a question that no role can answer from the artifacts and the Project Context, and that a diagnostic experiment within the phase did not settle. It raises a blocking Question to the human owner stating what is unknown, what was tried and what a research item would have to answer, and the human owner answers that a research item is to be opened | Human owner (the answer to that Question; then `G-INTAKE` of the research item) | The phase owner, on that answer | A draft `ART-RBRIEF`: the Question; as Decision to inform, the fix of this bug, with this item as the waiting item; the Domain; the Useful answer; a proposed Timebox; the severity and the `expedited` label as Known constraints; the `ART-BUG` and `ART-DIAGNOSIS` versions as Known material | `RW-TODO` | Stays in its column with `blocked` and a dependency link (`BC-TYP-005`, `BW-GEN-005`). It resumes when the answer is delivered through `HO-10` |

The reverse situations need no hand-off of their own: a bug found while fixing another bug is a new bug item created by the role that finds it (`BW-REF-RCA-003`), and a bug that needs a feature first is a dependency recorded in `ART-ITEM` (`BW-GEN-005`).

---

## 6. Assumptions and open questions

### 6.1 Settled with the human owner

Decided on 2026-12-02, before this specification was written. They are not assumptions.

| Decision | Affects |
|---|---|
| `G-INTAKE` and `G-RELEASE` apply to every bug; the fix-approach gate `G-FIX` applies only to class M and L fixes. Extended 2026-12-03 (`FWF-09`): also to a security-sensitive class S fix (`BW-CPX-007`) | §3.3, `BW-CPX-002`, `BW-HUM-001` |
| The expedited path compresses and never bypasses: it jumps the queue, allows a mitigation first, merges `G-FIX` into `G-RELEASE` and defers the full root-cause record; the regression test, the three reviews and `G-RELEASE` stay before release. Only a human triggers it | §4.3 |

### 6.2 Assumptions

| ID | Assumption | Rationale | Affects |
|---|---|---|---|
| `A-30` | Triage sits in TODO and diagnosis in In Refinement; no column is added | The column set is shared; triage must precede the human's decision to promote | §3.1, §3.3 |
| `A-31` | QA owns triage, reproduction, the fix criteria and the verification after release | The feature workflow routes evidence and verifiability to QA (`FW-QST-003`) | §1.3 |
| `A-32` | The Code writer owns root-cause analysis and the fix approach of a class S fix; the Architect owns the fix plan of classes M and L. Confirmed 2026-12-03 (`OQ-30`): root-cause analysis runs on the `deep` tier | Locating a fault needs running and instrumenting the code; a small fix should not need a second role before it starts | `BW-REF-RCA`, `BW-REF-FIXPLAN` |
| `A-33` | One artifact, `ART-DIAGNOSIS`, with one writing role per section, replaces five feature artifacts; `ART-PLAN` is used only for classes M and L | Keeps a small bug to two artifacts before the change set | §2.4, `BW-GEN-003` |
| `A-34` | Severity has four levels with the criteria of `BW-SEV-001` and ignores mitigations; priority is a band derived from severity, adjusted for regressions, exposure and mitigation, and mapped to the project's priority scale | Severity must be objective; priority stays a human choice with an objective default | §4.2 |
| `A-35` | The Project Context lists the core scenarios and maps the four bands to its priority scale. Confirmed 2026-12-03 (`OQ-32`): the setup script asks for both (`BC-LRN-005`) | Neither existed in the Project Context; without the list, criterion (d) never applies | `BW-SEV-001`, `BW-SEV-003` |
| `A-36` | A duplicate is closed by the owner of the phase that finds it, without a human gate. Confirmed 2026-12-03 (`OQ-35`) | The test is objective, nothing is lost (evidence is transferred), and a human gate per duplicate would slow triage | `AB-30`, `BW-CLS-002` |
| `A-37` | Closing as `cannot-reproduce`, `not-a-defect` or `converted` needs a human Decision | Each accepts the risk that a real defect stays unfixed (`FW-QST-003` (c)) | `AB-31` to `AB-33` |
| `A-38` | A failed verification after release returns the item to root-cause analysis in the same item, whether or not the change is rolled back | A bug item exists to remove the defect; closing it while the defect persists would make the board untrue | `LB-34` |
| `A-39` | A bug that waits on another item stays in its column with `blocked` instead of being parked. Generalised 2026-12-03 to every item type (`FWF-06`, `BC-TYP-005`) | A known open defect should stay visible in the pipeline and resume without a second `G-INTAKE` | `BW-GEN-005` |
| `A-40` | A mitigation is an operation the project already defines and involves no change set; it needs a human Decision, on any bug, and a human applies it (`OQ-34`) | Keeps "nothing reaches the trunk unreviewed" intact while allowing a fast reduction of harm | `D-MITIGATE`, `BW-HUM-003` |
| `A-41` | Only a human waives the regression test | It is the safeguard that outlives the item | `BW-REG-004` |
| `A-42` | Eligibility for the expedited path is `sev:1` or `sev:2` with exposure `released`, or a broken trunk | An objective threshold prevents the path from becoming the default | `BW-EXP-001` |
| `A-43` | A fix is feature-sized on triggers F1 to F3, not on the complexity class | The class measures the size of the fix; feature-size is about whether new behaviour is added. Since `L6` is withdrawn (`FWF-09`), a security-sensitive fix is scrutinised through `BW-CPX-007`, not through its class | `BW-CPX-003`, `BW-CPX-007` |
| `A-44` | Converting a bug closes it (`converted`); the feature item carries the defect from then on. Confirmed 2026-12-03 (`OQ-37`), with the board link made mandatory (`BW-CLS-008`) | One item per piece of work; the links keep the history | `AB-33`, `HO-04` |
| `A-45` | An item created by an agent through a hand-off takes the source item's human owner. Now a statement of the board core (`FWF-05`, `BC-TYP-004`) | One named human per item is required | §5 |
| `A-46` | The role names are those of the agent roster in `docs/agents/README.md`, which are those of §1.3 of the feature workflow. The owner of each bug phase is assigned in this document | The agent definitions were written in parallel with this specification and leave the bug and research phases to it (their §6.4) | §1.3, §3 |
| `A-47` | The parameter defaults of §4.10. `P-VERIFY-WINDOW` confirmed as a starting value 2026-12-03 (`OQ-36`) | Conservative starting values; all are project-configurable | §4.10 |
| `A-48` | The feature workflow's extension hooks run on bug items in the phases that apply their host phases, when the extension step declares the type `bug`. Now a statement of the feature workflow (`FWF-10`, `FW-EXT-001`) | A fix must pass the same increment bar and release steps as any change | `BW-GEN-001` |
| `A-49` | *Withdrawn 2026-12-03 (`OQ-33`, `FWF-07`): replaced by `BC-SCH-001`, one priority scale across item types, `expedited` first, no reserved share.* | — | `BW-INPUT-002`, `BW-SEV-005` |

### 6.3 Open questions

All were settled on 2026-12-03 in [feedback-and-suggestions.md](../../feedback-and-suggestions.md) §7. The rows are kept for traceability.

| ID | Question | Decision (2026-12-03) | Applied in |
|---|---|---|---|
| `OQ-30` | Who owns root-cause analysis: the Code writer, the Architect, or a dedicated role? | Settled: the Code writer, on the `deep` tier. It moves to the Architect if the first real bugs show wrong root causes | `A-32`, §1.3; agents README (tier) |
| `OQ-31` | May diagnosis of an eligible `sev:1` bug start before a human answers `D-EXPEDITE`, for example outside working hours? | Settled: reproduction only, in a designated non-production environment with read-only production telemetry; nothing else starts | `BW-EXP-008`, `BW-TODO-103` |
| `OQ-32` | Are the severity criteria and the band adjustments right, and where does the list of core scenarios come from? | Settled: kept; the setup script asks for the core scenarios (`BC-LRN-005`); the table is reviewed after the first 20 bugs | `A-35`, §1.6 |
| `OQ-33` | How is capacity shared between bugs, features and research: a reserved share for bugs, or one queue ordered by priority across types? | Settled: one priority scale across types, `expedited` first, no reserved share (`BC-SCH-001`) | `BW-INPUT-002`, `BW-SEV-005`, `A-49` withdrawn |
| `OQ-34` | Who applies a mitigation in the released environment: a human only, or a role with operational access? | Settled: a human only, for v1 | `BW-HUM-003`, `D-MITIGATE`, `A-40` |
| `OQ-35` | Should a duplicate closure be confirmed by a human? | Settled: no; an overturned closure becomes a Lesson | `A-36`, `BW-CLS-002` |
| `OQ-36` | Is the observation window of 2 working days right, and should it scale with severity? | Settled: kept as a starting value, lengthened by `BW-VER-003` | `A-47` |
| `OQ-37` | Should a converted bug stay open until the feature that replaces it is released? | Settled: no, with the board link mandatory | `A-44`, `BW-CLS-008` |
| `OQ-38` | Should a class S fix on the normal path be shown to the human before work starts, without a gate? | Settled: no | `BW-CPX-002` |

---

## 7. Changes in Draft v2

Decisions of [feedback-and-suggestions.md](../../feedback-and-suggestions.md) applied to this document on 2026-12-03.

| Decision ID | What changed | Where |
|---|---|---|
| `FWF-02` | The board core applies directly; the reading rule keeps only artifact and role substitutions | Header, §0, `BW-GEN-001`, `BW-GEN-003` |
| `FWF-03` | The bug's resolution values and Decision kinds (`expedite`, `mitigate`, `no-repro`, `convert`) are declared per type instead of using `other` | §2.1 |
| `FWF-01` | The bug's gates and decision points are complete for the type `bug` and extend the feature lists | `BW-HUM-001`, `BW-LBL-001` |
| `FWF-04`, `FB-07` | `HO-01` to `HO-03` are the single definition the feature workflow cites; the security review's rule for defects outside the increment is included; vulnerabilities use the expedited path; an exposed secret is alerted at once | `BW-GEN-004`, §5, `BW-EXP-009` |
| `FWF-05` | Default human owner of an agent-created item cites the board core | §5, `A-45` |
| `FWF-06` | Waiting in place with `blocked` is now the rule for every type; `LB-02` (b) withdrawn | §1.4, §1.5, `BW-GEN-005`, `A-39` |
| `FWF-07`, `OQ-33` | One priority scale across types, ordered by the harness | `BW-INPUT-002`, `BW-SEV-005`, `A-49` |
| `FWF-08` | `G-INTAKE` requested by QA for `sev:1` and `sev:2` is a requested `G-INTAKE`; `P-EXPEDITED-WINDOW` is an item response window | `BW-HUM-002`, `BW-EXP-003` (e), §4.10 |
| `FWF-09` | L6 and S4 withdrawn; a security-sensitive fix of any class gets `G-FIX` and the deep-tier reviews; XS does not apply to bugs | §1.2, §1.4, `BW-CPX-001`, `BW-CPX-002`, `BW-CPX-006`, `BW-CPX-007`, `G-FIX`, `A-43` |
| `FWF-10` | Extension steps run on bug items only when declared for the type `bug` | `BW-GEN-001`, `A-48` |
| `FWF-11` | Section ownership stated for class S (Fix increment by the Code writer; `ART-ACCEPT` Scope conformance by QA); review kind `plan` | §2.1 |
| `FWF-12` | A reporter who is not the human owner is reached through the owner, who relays | `BW-TODO`, `BW-REL-VERIFY` |
| `FWF-13` | The type is an immutable card field; a wrong type is corrected by a new item | §1.1, `BW-GEN-004` |
| `FWF-14`, `AGF-12` | The observation window uses the method `observation`; the harness keeps the window as a scheduled job, QA records evidence and verdict | §1.6, §2.4, `BW-VER-002`, `BW-VER-006`, `BW-REL-VERIFY` |
| `FB-01` | Documentation of a fix is delivered as patches applied by the Code writer | §1.3, `BW-PROG` |
| `FB-02`, `FB-03` | The Code writer integrates increments; one accountable role per period | §1.3, `BW-REV` |
| `FB-05` | Every gate and decision request is a Request entry | §2.1, `BW-EXP-002`, `BW-HUM-001`, `BW-REV` |
| `FB-06`, `FB-12` | The Code writer requests `D-DISPUTE` at the rework limit in root-cause analysis; `P-REPRO-ATTEMPTS` withdrawn in favour of `P-ATTEMPT-LIMIT` | `BW-REF-RCA`, `BW-REF-REPRO-003`, §4.10 |
| `FB-11` | Diagnostic code lives on a scratch line | `BW-REF-102` |
| `FB-13` | Plan review (`ART-REVIEW` kind `plan`) before `G-FIX`: required for L, optional for M | `BW-REF-FIXPLAN-104`, `BW-CPX-002`, `G-FIX`, `BW-HUM-004` |
| `AGF-07` | Pre-emption releases claims at the next safe point | `BW-EXP-003` (b) |
| `AGF-14` | An agent-created item always carries a draft report; endorsed report sections are protected | §2.3 |
| `HI-02` | Labels are derived by the harness; the label table gives what each is derived from | §3 (head), `BW-LBL-001`, `BW-EXP-007` |
| `HI-05` | `D-TRUNK` and `D-CLEANUP` folded into `G-RELEASE` when nothing changes in between; requests go through the human inbox | `BW-REL`, `BW-HUM-001`, `BW-HUM-004` |
| `HI-08` | An overturned duplicate closure is recorded as a Lesson | `BW-CLS-002` |
| `OQ-30` | Root-cause analysis stays with the Code writer, on the `deep` tier | §1.3, `A-32` |
| `OQ-31` | Reproduction only while `D-EXPEDITE` is pending | `BW-EXP-008`, `BW-TODO-103`, `D-EXPEDITE` |
| `OQ-32`, `OQ-35`, `OQ-36`, `OQ-38` | Kept; core scenarios come from the setup script | §1.6, `A-35`, `A-36`, `A-47`, §6.3 |
| `OQ-34`, `AGF-15` | A human only applies or removes a mitigation | `BW-HUM-003`, `D-MITIGATE`, §3.3, `A-40` |
| `OQ-37` | Converted bug closes; the link to the feature item is mandatory and shown on the board | `BW-CLS-008`, §2.1, `A-44` |
