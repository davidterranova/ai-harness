# Board Core Specification

| | |
|---|---|
| **Status** | Draft v2, 2026-12-03 (decisions of feedback-and-suggestions.md applied) |
| **Source** | Extracted from [feature-workflow.md](feature-workflow.md) Draft v1 (§1.6, §2.1, §2.3, §2.5, §2.16, §4.2, §4.5, §4.6, §4.7.3 and the shared rows of §4.9), plus the requirements added by the decisions of 2026-12-03 ([feedback-and-suggestions.md](../../feedback-and-suggestions.md), `FWF-02`) |
| **Scope** | The rules every item type shares: feature, bug and research. Each workflow cites this document and adds only what differs for its type |
| **Cited by** | [feature-workflow.md](feature-workflow.md), [bug-workflow.md](bug-workflow.md), [research-workflow.md](research-workflow.md), [docs/agents/](../agents/README.md) |

## 0. Conventions

**Requirement keywords.** MUST, MUST NOT, SHOULD, SHOULD NOT and MAY are used in the RFC 2119 sense.

**Identifiers.** Identifiers are stable: they are never renumbered or reused. A removed requirement is marked *withdrawn* and keeps its ID.

- Requirements moved here from the feature workflow keep their IDs: `FW-ART-*`, `FW-QST-*`, `FW-RES-*`, `FW-LBL-*`, `FW-HUM-*`. The `FW` prefix records where they were first written, not their scope: they apply to every item type.
- Requirements added for the board core use `BC-<AREA>-NNN`, with the areas `GEN` (shared mechanics), `TYP` (item types), `INB` (human inbox), `SCH` (scheduling), `ENF` (harness enforcement), `VER` (versioning, metrics, evaluation) and `LRN` (Project Context and learning loop).
- Every other kind of identifier (artifacts `ART-*`, gates `G-*`, decision points `D-*`, backward transitions `LB-*`, hand-offs `HO-*`, parameters `P-*`, extension hooks `EXT-*`) follows §0 of the feature workflow.

**How workflows use this document.** A workflow applies every requirement of this document to its item type directly, without a reading rule. Where a requirement here names a feature artifact or phase (for example `ART-PRODUCT` or `FW-REF`), the substitution table of the item's workflow applies (`BW-GEN-003`, `RW-GEN-002`). A workflow adds to the per-type lists of `BC-TYP-003`; it never removes or weakens a requirement of this document.

---

## 1. Glossary

Every term used by at least two workflows. Terms used by one workflow only are defined in that workflow (for example *scenario* and *success criterion* in the feature workflow, *fix criterion* in the bug workflow).

**Board and state**

- **Work item (item).** One unit of work tracked on the board. It has exactly one item type.
- **Item type.** `feature`, `bug` or `research`: a field of the card, fixed at creation (`BC-TYP-001`).
- **Column.** One of the eight board positions: TODO, Input, In Refinement, In Progress, In Review, Ready for Release, In Release, Done. Every item type crosses the same columns.
- **Sub-phase.** A step inside a column with its own owner, artifacts and exit criteria.
- **Phase.** A column or a sub-phase.
- **Label.** A marker on an item or increment that describes its condition in addition to its column. The harness derives it from the item state (`BC-ENF-002`). The set is in §6.
- **Item state.** The item's column, active sub-phases, labels, complexity class, claims, open gate and artifact index, as held in `ART-ITEM`.
- **Claim.** The record that one role instance is working on a sub-phase or increment. At most one claim exists per sub-phase or increment.
- **Human inbox.** The single queue, per human, of every open Request and every Question addressed to that human, across items (`BC-INB-001`).
- **Harness version.** The identified version of the workflow specifications, agent definitions and generated role cards that an item runs under (`BC-VER-001`).

**Work**

- **Increment.** A part of an item's change that is small enough to be reviewed in one pass (within `P-INCREMENT-SIZE`), is implemented on its own change line and meets the full bar before it is integrated. It corresponds to an *iteration* (work package) in `feature-development.mdc`.
- **Increment status.** One of `planned`, `in-progress`, `in-review`, `integrated`, `cancelled`.
- **Full bar.** Everything an increment must satisfy before review: its done-when entries, the project's check suite, the standing checks and its documentation updates.
- **Check suite.** The project's build, static checks (lint, format, types) and automated tests, as defined by the Project Context.
- **Standing check.** A check the Project Context applies to every increment (for example: every translation is complete).

**Lines and revisions** (logical terms; a version-control mapping is given for orientation only)

- **Trunk.** The line of the project from which releases are made (`main`/`master`).
- **Integration line.** The line where an item's integrated increments accumulate, isolated from the trunk until release (the feature branch). A class XS or S item has none: its single change line plays this role.
- **Change line.** The line holding one increment's work in progress (the iteration branch).
- **Scratch line.** A line that is never integrated into an integration line or the trunk, used for throwaway code and for work in progress that another instance must reach (`BC-GEN-001`).
- **Revision.** An identified, immutable state of a line.
- **Release candidate (RC).** The revision of the integration line that `ART-ACCEPT` was produced for and that `G-RELEASE` approves.
- **Shared verification environment.** A place, defined by the Project Context, where the check suite runs independently of the role that wrote the change (for example CI). A project may have none.

**Definition and control**

- **Artifact.** A defined record that a phase produces and other phases consume. Each workflow has its catalogue; the artifacts every type shares are in §3.
- **Baseline.** The version of an artifact approved at a human gate. A baselined artifact changes only through an amendment.
- **Amendment.** A controlled change to a baselined artifact. Three classes exist: scope, contract and plan (`FW-GEN-007`).
- **Verification method.** One of: `automated-test` (an automated test in the project's suite), `command` (a named command or script with a stated expected output), `inspection` (a named artifact or output examined against a stated checklist), `demonstration` (a scripted walkthrough on a running build with captured evidence), `measurement` (a quantity measured by a stated procedure in a stated environment against a threshold), `real-target-check` (a check on the real target named in the criterion: real hardware, a real instance, real data), `observation` (an observation of the released environment over a stated period, with the source consulted, the start and end of the period, and the count of occurrences). The research workflow also uses *observation* as an evidence type; its §1.6 states the distinction.
- **Spend.** The cost of model use by an item or a session, in the cost units the runtime reports. It is the primary limit of a research timebox (research workflow §4.2) and the measure of `P-COST-CEILING`.
- **Evidence.** The record that a verification was performed: method, result, location of the proof, revision, date and role.
- **Human gate (gate).** A transition that happens only on a recorded human approval.
- **Human decision point.** A decision reserved to a human that is not a column transition.
- **Waiver.** A human Decision to accept that a criterion, a done-when entry or a finding is not satisfied.
- **Question, Decision, Handoff, Request, Lesson.** The five entry types of `ART-JOURNAL` (§3.3).
- **Request.** The journal entry that asks a human for a gate or a decision point (`FW-HUM-003`). It is not a Question.
- **Lesson.** The journal entry that records a correction a role received, for the learning loop (`BC-LRN-002`).
- **Provisional assumption.** The answer a role assumes while a non-blocking Question is open. It must be confirmed at the next human gate.
- **Response window.** The time a human is given to respond: `P-QUESTION-WINDOW` or `P-GATE-WINDOW`, unless the item sets its own (`BC-INB-003`).
- **Park.** Return an item to TODO with its artifacts preserved. Possible only before the item's plan gate is approved.
- **Pause.** Stop work on an item in place, by a human Decision, after the item's plan gate is approved. The item keeps its column and gets the label `blocked`.
- **Abandon.** Close an item without releasing it (`AB-01`).

**Classification**

- **Complexity class.** `XS`, `S`, `M` or `L`, determined by the objective triggers of the item's workflow (feature workflow §4.4). Class `XS` exists for feature items only.
- **User-facing.** A change is user-facing when it alters what an end user sees, hears or does in an interface: graphical, command-line, conversational, a notification or a generated document.
- **Security-sensitive surface.** Any of: (a) authentication; (b) authorisation or access control; (c) handling of sessions, credentials or secrets; (d) cryptography; (e) personal or regulated data; (f) payments or financial transactions; (g) parsing, deserialising or storing untrusted input, including file upload; (h) building commands, queries or code from input; (i) network exposure: a new endpoint, port or outbound call; (j) adding or upgrading a third-party dependency; (k) infrastructure, permission or security-relevant configuration changes; (l) logging or exporting data that may contain (c) or (e).
- **Security-sensitive.** An item or increment is security-sensitive when it touches at least one security-sensitive surface. It sets the scrutiny an item receives, not its size (feature workflow `FW-CPX-011`).

**External inputs** (not produced by any workflow)

- **Project Context.** What the project already has and imposes: its code, documentation, architecture records, rules and conventions, check suite, standing checks, release procedure, design patterns, priority scale and the values of the project parameters. It is established when the harness is set up on a project (`BC-LRN-005`) and owned by the project's human owner (`BC-LRN-001`).
- **Human input.** Ideas, answers and decisions given by a human. It enters a workflow only through the item's brief (`ART-BRIEF`, `ART-BUG`, `ART-RBRIEF`) and `ART-JOURNAL`.

---

## 2. Item types and the board

### 2.1 Item types

| Type | Specification | Brief artifact | `resolution` values | Decision kinds it registers |
|---|---|---|---|---|
| `feature` | [feature-workflow.md](feature-workflow.md) | `ART-BRIEF` | `released`, `abandoned` | None beyond the core kinds |
| `bug` | [bug-workflow.md](bug-workflow.md) | `ART-BUG` | `released`, `abandoned`, `duplicate`, `cannot-reproduce`, `not-a-defect`, `converted` | `expedite`, `mitigate`, `no-repro`, `convert` |
| `research` | [research-workflow.md](research-workflow.md) | `ART-RBRIEF` | `concluded`, `abandoned` | `timebox` |

- **BC-TYP-001** *Item type is a card field.* Every item has a `type`: `feature`, `bug` or `research`. It is a field of `ART-ITEM` and of the card, fixed at creation and never changed afterwards; no label carries it. A change of nature happens only through a hand-off that creates a new linked item (`HO-*`; type selection `BW-GEN-004`). A type chosen in error is corrected by closing the item (`AB-01`) and creating a linked item of the right type from the same draft (`BW-GEN-004`).
- **BC-TYP-002** *Per-type value lists.* Each workflow declares the `resolution` values of its type and registers its Decision kinds, as the table above lists. `abandoned` is shared by every type. The core Decision kinds are `gate`, `amendment`, `waiver`, `deviation`, `class-change`, `dispute`, `park`, `pause`, `abandon` and `routing`. Kind `other` is used only for a case no registered kind covers, and its statement says why.
- **BC-TYP-003** *Lists are per type and extensible.* The labels, gates, decision points, places where a human is required and allowed transitions that the feature workflow lists are complete for feature items. A sibling workflow adds to them for its own type, and never removes or weakens one.
- **BC-TYP-004** *Default human owner.* An item created by an agent gets as human owner the human owner of the item it comes from; when there is none, `P-DEFAULT-OWNER`. The human owner MAY hand the item to another human by a Decision.
- **BC-TYP-005** *Waiting on another item.* An item whose progress depends on another item that is not in Done (a research item it created, a dependency recorded in `ART-ITEM`) keeps its column with the label `blocked`, and every part of its work that does not depend on the other item continues. It is not parked and does not pass `G-INTAKE` again. This replaces `LB-02` (b) for every item type and generalises `BW-GEN-005`.

### 2.2 Shared mechanics

- **BC-GEN-001** *Scratch line.* Throwaway code (code written to evaluate an option, diagnostic code, a research prototype) and work in progress that another instance must reach outside a change line MUST be stored on a scratch line, named `scratch/<item ID>-<purpose>`. A scratch line is never integrated into an integration line or the trunk, and the harness refuses any such integration (`BC-ENF-003`). Every Handoff that leaves work on a scratch line names it and its revision. The clean-up of the item removes it, or keeps it by a Decision.
- **BC-GEN-002** *Attempt limit.* Attempts by one role at the same step inside a phase (a failing check under `LB-11`, a reproduction attempt in one environment, any retried step) are bounded by `P-ATTEMPT-LIMIT`. When the limit is reached, the role stops, writes a Handoff of reason `interruption` stating each attempt and its result, and raises the matter to the arbiter the workflow names, or to the human owner when there is none. Loops between roles stay bounded by `P-REWORK-LIMIT` (`FW-GEN-009`).

---

## 3. Artifacts shared by every item type

### 3.1 Common rules

- **FW-ART-001** Every artifact MUST carry: its catalogue name, the item ID, a version, a status, the authoring role and the date of the version.
- **FW-ART-002** An artifact status MUST be one of: `draft` (being produced), `ready` (the exit criteria of its producing phase are met), `approved` (baselined at a human gate), `superseded` (replaced by a later version).
- **FW-ART-003** Every earlier version of an artifact MUST remain retrievable.
- **FW-ART-004** An artifact MUST be created and amended only by the role named as its owner in the catalogue of the item's workflow. Ownership is per section or field: where the catalogue names another role for a section or a field (for example QA for the Verifiability field of `ART-CRITERIA`, or each column of `ART-TRACE`), only that role writes it, and the workflow states such ownership per item type when it differs. Any other role proposes a change through a Question or a review finding. The harness enforces the ownership (`BC-ENF-003`).
- **FW-ART-005** A baselined artifact MUST change only through an amendment (`FW-GEN-007`). An amendment creates a new version and references the Decision that approved it.
- **FW-ART-006** Every existing artifact of an item MUST be listed in the artifact index of `ART-ITEM` with its location, current version and status.
- **FW-ART-007** Artifacts are logical. A project MAY store several of them in one document (for example the feature plan of `feature-development.mdc`, which holds `ART-CRITERIA`, the contract of `ART-RFC`, `ART-PLAN` and the Decisions of `ART-JOURNAL`), provided each catalogue section can be located by name.
- **FW-ART-008** A section is *complete* when it satisfies the condition given for it in the catalogue. A section that does not apply MUST say "none" or "not applicable" with a one-line reason; an empty section is incomplete.
- **FW-ART-009** The "Produced by" and "Consumed by" entries of a catalogue name sub-phases where a column has some. A column with sub-phases consumes and produces what its sub-phases do.

### 3.2 `ART-ITEM`: Item Record

**Purpose.** The single source of truth for the item's state: what a card on the board shows.

| Field | Complete when |
|---|---|
| `id` | Unique on the board and immutable |
| `title` | One line naming the item |
| `type` | `feature`, `bug` or `research` (`BC-TYP-001`) |
| `human owner` | One named human (`BC-TYP-004` for an item created by an agent) |
| `priority` | A value of the project's priority scale that orders the item against every other waiting item, of any type (`BC-SCH-001`) |
| `column` | One of the eight columns |
| `active sub-phases` | The sub-phases currently running, identical to the `phase:*` labels |
| `labels` | The labels currently derived (§6) |
| `complexity class` | `XS`, `S`, `M` or `L`, with `provisional` or `confirmed`, and the triggers evaluated true |
| `claims` | For each active sub-phase and each `in-progress` or `in-review` increment: the role and instance holding it |
| `artifact index` | For every existing artifact: location, current version, status |
| `open gate` | The gate or decision point awaiting a human, the Request ID, the date requested and the artifact versions submitted; or "none" |
| `increments` | Each increment's ID and status, identical to the status table of `ART-PLAN`; or "none" before the plan exists |
| `links` | Related items: depends on, follow-up of, duplicate of, created by hand-off from; or "none" |
| `harness version` | The harness version the item started under and the version it runs under now (`BC-VER-001`) |
| `response window` (optional) | A response window for this item that overrides `P-QUESTION-WINDOW` and `P-GATE-WINDOW` (`BC-INB-003`); or "project default" |
| `resolution` | In Done only: one of the values its type declares (`BC-TYP-002`), with the date |

**Produced by** the TODO column of the item's workflow (`FW-TODO`, `BW-TODO`, `RW-TODO`). **Consumed by** every phase. **Amendment.** Updated continuously: by the human owner (`title`, `priority`, `human owner`, `response window`), by the owner of each phase for the fields its phase changes, and by the harness for derived fields (`column` under `FW-GEN-005`, `labels` under `BC-ENF-002`, `harness version` under `BC-VER-002`). Each change of `column`, `active sub-phases` or increment status has a matching `ART-JOURNAL` entry (`FW-RES-006`). Immutable once in Done.

### 3.3 `ART-JOURNAL`: Item Journal

**Purpose.** The append-only record of everything that must outlive a working session: what was asked, what was decided, where each role left the work, what a human was asked to approve, and what a role learnt.

| Entry type | Required fields | Complete when |
|---|---|---|
| **Question** | `id` (`Q-nn`); asking role; addressee (a role or the human owner, `FW-QST-003`); phase; date; question; context (artifact and section references); options; recommended answer; `blocking` (yes or no); provisional assumption; status (`open`, `answered`, `withdrawn`, `rerouted`); the instance it is routed to (`BC-SCH-002`); answer, answered by, answer date | The question can be answered without reading anything other than the entry and the artifacts it references; at least two options are given, or "open question" is stated; a recommended answer is given; a provisional assumption is given when `blocking` is no |
| **Decision** | `id` (`D-nn`); date; decided by (a named human or a role); kind (a core kind or a kind registered by the item's workflow, `BC-TYP-002`); statement; rationale; artifacts and versions affected; related Question, Request or finding IDs. For kind `gate`: the gate ID, the outcome and the exact artifact versions it covers | Every field is filled; a human Decision names the human and how the response was received |
| **Handoff** | Phase or increment; role and instance; date; reason (`exit`, `interruption`, `loop-back`); transition (from, to, and the `LB` ID when backward; or "none" for an interruption); work done; work remaining; location and revision of work in progress, including any scratch line (`BC-GEN-001`); known issues; next action. For reason `exit`: every exit criterion ID of the phase with its result and where to check it | Another instance of the role can state the next action from the entry and the artifacts alone |
| **Request** | `id` (`RQ-nn`); requesting role; date; the gate or decision point ID; the item, and the increment when the request concerns one; exactly what is to be approved or decided; the artifacts to read with their versions and locations; the options with the consequence of each; the requesting role's recommendation; the provisional assumptions to confirm; what continues and what is blocked meanwhile; the response window; the decision points folded into it (`BC-INB-002`); status (`open`, `answered`, `withdrawn`); the answer verbatim, the human who gave it and how it was received | Every field is filled, so that the human can decide from the entry and the artifacts it references alone (`FW-HUM-003`) |
| **Lesson** | `id` (`LS-nn`); role; date; trigger (the correction: a finding, a rejected assumption, a lost dispute, a rejected gate, and the others the agents' learning loop lists); pattern (what went wrong, stated so that it can recur); rule concerned (the agent rule, workflow requirement or project rule, or "none"); proposed change; status (`open`, `promoted`, `rejected`, `pruned`) with the Decision or change ID that set it | The pattern can be compared with the patterns of other items without reading the item (`BC-LRN-002`) |

**Produced by** the TODO column of the item's workflow (created); every phase appends. **Consumed by** every phase, the human inbox (§7.2) and the retro job (`BC-LRN-003`). **Amendment.** Append-only. The only fields ever updated are: a Question's status, routing and answer fields; a Request's status and answer fields; a Lesson's status. A correction is a new entry referencing the one it corrects. Immutable once in Done, except a Lesson's status.

### 3.4 `ART-CLOSURE`: Closure Record

**Purpose.** Record how the item ended: what was released or concluded or why it was abandoned, what was cleaned up, and what remains to do elsewhere.

| Section | Complete when |
|---|---|
| Resolution | One of the values the item's type declares (`BC-TYP-002`), the date and the Decision ID |
| Release (resolution `released` only) | The RC revision; the trunk revision after integration; who executed the trunk integration; each `EXT-RELEASE` step with its result; each post-release verification check of `ART-RFC` (or of the type's equivalent) with its result; whether a rollback occurred |
| Clean-up checklist | Each of these is "done", "not applicable", or "kept" with a Decision ID: change lines removed; scratch lines removed (`BC-GEN-001`); integration line removed; shared or remote lines removed (needs a human confirmation); temporary environments and resources removed; temporary flags and configuration removed; claims released; labels as `FW-LBL-004` requires |
| Follow-ups | The ID of the item created for each `follow-up` finding, each known limitation and each `should` criterion not met, each with its type chosen by `BW-GEN-004`; or "none" |
| Outcome summary | Three to five lines: what was delivered compared with the brief; for `abandoned`, the reason and what can be reused |
| Type sections | The sections the item's workflow adds for its type; or "none" |

**Produced by** the In Release column of the item's workflow, or by the owner of the phase the item was in when abandoned (`AB-01`). **Consumed by** the Done column; its Follow-ups section is the origin of new items in TODO. **Amendment.** None after Done. Terminal.

---

## 4. Questions and escalation

- **FW-QST-001** A role MUST raise a Question instead of assuming when the missing information would change: (a) the content of an artifact that a human gate approves; (b) a behaviour an end user can observe; or (c) an action that cannot be undone. In any other case it MAY decide and MUST record the choice in the artifact it is producing.
- **FW-QST-002** A Question MUST satisfy the completeness condition of §3.3: self-contained, with options, a recommended answer and a `blocking` flag.
- **FW-QST-003** A Question goes to the role that owns the artifact the answer belongs in, as the catalogue of the item's workflow names it. For a feature item: `ART-PRODUCT` and `ART-CRITERIA` to the Product manager; `ART-DESIGN` to the Designer; `ART-RFC` and `ART-PLAN` to the Architect; `ART-CHANGE` and `ART-TEST` to the Code writer; evidence and verifiability to QA; security to the Security analyst; documentation to the Doc writer. It goes to the human owner (`D-QUESTION`) when: (a) the owning role cannot answer from the artifacts and the Project Context without inventing intent; (b) the answer would change a baselined artifact; (c) it is a choice of priority, preference, cost or risk acceptance; or (d) two roles still disagree after one exchange. The addressee is always a role or the human owner. Another human (a bug reporter, the person a research answer is for) is reached only through the human owner, who relays the Question and records the answer verbatim with that person's name.
- **FW-QST-004** While a `blocking` Question is open, the asking role MUST continue every part of its work that does not depend on the answer, and MUST write a Handoff of reason `interruption` when no such work remains. The harness derives `needs:agent-answer` or `needs:human-answer` from the open Question (`BC-ENF-002`).
- **FW-QST-005** While a non-blocking Question is open, the asking role proceeds on its provisional assumption and lists it in the artifact it affects; the harness derives `assumption:pending`. Every provisional assumption MUST be listed in the next human gate request and confirmed or rejected in that gate's Decision. A rejected assumption sends the item back to the sub-phase that relied on it.
- **FW-QST-006** A role MUST process every open Question routed to it (`BC-SCH-002`), on any item, before it starts new work: it answers, or reroutes the Question to another role or to the human owner with a reason.
- **FW-QST-007** An answer MUST be recorded in the Question entry. When it changes an artifact, the artifact's owner makes the change and references the Question ID.
- **FW-QST-008** No agent answers a Question addressed to a human. Such a Question is closed only by a human answer, or withdrawn by the asking role with a reason.
- **FW-QST-009** A Question addressed to a human has the response window `P-QUESTION-WINDOW`, or the item's own window (`BC-INB-003`). When it elapses, the harness sets `stale` and sends a reminder, once per elapsed window and at most `P-REMINDERS` times. Nothing is assumed on the human's behalf. In In Refinement only, a `blocking` Question still unanswered after the last reminder's window triggers `LB-02` (c). A Request is not a Question: this requirement and `LB-02` do not apply to it; `FW-HUM-005` does.

---

## 5. Resumability

- **FW-RES-001** `ART-ITEM` MUST be current at all times: after any change of column, sub-phase, increment status, label, claim, gate or artifact version, it reflects the change before any other work proceeds.
- **FW-RES-002** A role MUST record its claim in `ART-ITEM` before it starts work on a sub-phase or increment, and MUST write a Handoff when it exits the phase, when it stops without exiting (`interruption`), and when it sends work back (`loop-back`).
- **FW-RES-003** Nothing needed to continue an item may exist only in a conversation or session. An answer, a decision or an agreement between roles MUST be recorded as a Question or Decision before any work relies on it.
- **FW-RES-004** At every Handoff, work in progress MUST be stored where any instance of the role can reach it: on the change line, or on a scratch line (`BC-GEN-001`) when the work does not belong on a change line. The Handoff names its location and revision.
- **FW-RES-005** A role picking up an item MUST be able to determine its next action from four sources only: `ART-ITEM`; the latest Handoff of the phase and the open Questions in `ART-JOURNAL`; the artifacts at the versions the index gives; the Project Context. When it cannot, it MUST raise a Question to the role that wrote the last Handoff, and the gap is recorded as a defect of that Handoff.
- **FW-RES-006** Every change of column, sub-phase or increment status MUST have an `ART-JOURNAL` entry (a Handoff or a Decision) that states the transition, who made it and when.
- **FW-RES-007** A claim MUST be released by the Handoff that ends or interrupts the work. A claim with no `ART-JOURNAL` entry from its holder since the last entry of any other role on the same phase MAY be released by the human owner or the harness, with a Decision.
- **FW-RES-008** Human responses MUST be recorded verbatim in a Decision, a Question answer or a Request answer, with the human's name and how the response was received.

---

## 6. Labels

- **FW-LBL-001** The label set is the following. It is complete for feature items; a sibling workflow adds rows for its type (`BC-TYP-003`), and a project adds labels only in the `x:` namespace (`FW-EXT-006`). There is no `type:*` label: the type is a card field (`BC-TYP-001`). Every label is derived by the harness from the state named in the last column (`BC-ENF-002`).

  | Label | On | Meaning | Derived from (set while … ; cleared when …) |
  |---|---|---|---|
  | `phase:product`, `phase:design`, `phase:criteria`, `phase:tech`, `phase:plan` | Item | The refinement sub-phase is active | Set while `ART-ITEM` records a claim on the sub-phase; cleared by its Handoff of reason `exit` or `loop-back` |
  | `phase:impl`, `phase:test` | Increment | The In Progress sub-phase is active | Set while the increment is `in-progress` and the sub-phase is claimed; cleared by the Handoff of reason `exit` of `FW-PROG-TEST` |
  | `phase:review-code`, `phase:review-security`, `phase:review-qa` | Increment | The review is running | Set while the review sub-phase is claimed; cleared when its `ART-REVIEW` is issued |
  | `phase:acceptance` | Item | `FW-REV-ACCEPT` is running | Set while `FW-REV-ACCEPT` is claimed; cleared by its Handoff of reason `exit` or `loop-back` |
  | `phase:release` | Item | `FW-REL` is running | Set while `FW-REL` is claimed; cleared by its Handoff of reason `exit` |
  | `needs:human-answer` | Item or increment | At least one `blocking` Question addressed to a human is open | Set while such a Question is `open`; cleared when none remains |
  | `needs:human-approval` | Item or increment | A human gate or decision point is open | Set while a Request is `open` (`ART-ITEM` names an open gate); cleared when the Request is answered or withdrawn |
  | `needs:agent-answer` | Item or increment | At least one `blocking` Question addressed to a role is open | Set while such a Question is `open`; cleared when none remains |
  | `assumption:pending` | Item | At least one provisional assumption is unconfirmed | Set while a non-blocking Question carries a provisional assumption that no gate Decision has confirmed or rejected; cleared by the gate Decision that settles the last one |
  | `blocked` | Item or increment | Work cannot progress for a reason other than an open Question or gate: a dependency (`BC-TYP-005`), an undecided amendment, an unavailable environment, a human pause. The reason is in `ART-JOURNAL` | Set by the Decision or Handoff recording the reason; cleared by the entry recording that the reason is gone; for a pause, only by a human Decision |
  | `rework` | Increment | Sent back by review with findings to address | Set by an `ART-REVIEW` with verdict `changes-requested` or `not-reviewable`, or a `request-changes` answer at `G-INTEGRATE`; cleared by the next Handoff of reason `exit` of `FW-PROG-TEST` |
  | `stale` | Item or increment | A `needs:human-answer` or `needs:human-approval` condition is older than its response window | Set when the window elapses; cleared when the human responds |
  | `complexity:XS`, `complexity:S`, `complexity:M`, `complexity:L` | Item | The complexity class (exactly one) | The `complexity class` field of `ART-ITEM`, as set by the classification recorded by the phase owners and by Decisions of kind `class-change`; replaced, never cleared; lowered only on `D-CLASS` |
  | `user-facing` | Item or increment | The change is user-facing (§1) | The `user-facing` classification of `ART-PRODUCT` (item) or of the increment in `ART-PLAN`; cleared only by a Decision of the Product manager |
  | `security-sensitive` | Item or increment | A security-sensitive surface is touched (§1) | The classification of `ART-CRITERIA` (item), of the increment in `ART-PLAN`, or a security triage that marks a surface touched (`FW-REV-SEC-005`); cleared only by a Decision of the Security analyst |
  | `waiver` | Item | At least one human waiver is in effect | Set by a `D-WAIVER` Decision; never cleared |
  | `parked` | Item | Returned to TODO through `LB-01` or `LB-02`, artifacts preserved | Set by the entry recording `LB-01` or `LB-02`; cleared by the `G-INTAKE` Decision |
  | `abandoned` | Item | A human decided to abandon the item | Set by the `D-ABANDON` Decision; never cleared |

- **FW-LBL-002** No agent sets or clears a label: the harness derives every label from the item state (`BC-ENF-002`). A role changes a label only by recording the state it is derived from. The human owner MAY set or clear `x:` labels, and any label that records a human Decision, through that Decision.
- **FW-LBL-003** These invariants MUST hold at all times: an item has exactly one `complexity:*` label from the end of its first refinement sub-phase on; `needs:human-approval` is set if and only if `ART-ITEM` names an open gate or decision point; `needs:human-answer` and `needs:agent-answer` are set if and only if a matching `blocking` Question is `open`; the `phase:*` labels equal the active sub-phases in `ART-ITEM`; `stale` is never set without a `needs:human-*` label. The harness checks them on every state change.
- **FW-LBL-004** An item in Done carries no `phase:*`, `needs:*`, `blocked`, `rework`, `stale`, `parked` or `assumption:pending` label. It keeps `complexity:*`, `user-facing`, `security-sensitive`, `waiver` and `abandoned`, and the labels its workflow keeps for its type.
- **FW-LBL-005** A label never replaces a record: each label that expresses a decision or a reason (`blocked`, `waiver`, `parked`, `abandoned`, `rework`) MUST have the `ART-JOURNAL` entry or `ART-REVIEW` report it is derived from.

---

## 7. Human interaction

### 7.1 Requirements

- **FW-HUM-001** The gates and decision points that each workflow lists for its item type are the only places where a human is required. No other transition waits for one.
- **FW-HUM-002** No agent performs a gate or a decision point, and no agent records a human Decision that the human did not give.
- **FW-HUM-003** Every request to a human MUST be self-contained and recorded as a Request entry in `ART-JOURNAL` (§3.3). It states: the gate or decision point ID; the item, and the increment when the request concerns one; exactly what is to be approved or decided; the artifacts to read with their versions and locations; the options with the consequence of each; the requesting role's recommendation; the provisional assumptions to confirm; what continues and what is blocked meanwhile; the response window.
- **FW-HUM-004** A human response to a gate is one of the outcomes listed for that gate. A `request-changes` response MUST name, for each comment, the artifact and the section it concerns; a response that does not is answered by a Question asking for it, and the gate stays open.
- **FW-HUM-005** Silence is never consent. No gate or decision point resolves by timeout. When a response window elapses, the harness sets `stale` and sends a reminder, once per elapsed window and at most `P-REMINDERS` times.
- **FW-HUM-006** An approval covers exactly the artifact versions and revisions it names. A later change to any of them needs an amendment or a new approval. The only exception is the conflict-free update of `FW-REL` activity 1.
- **FW-HUM-007** The human owner MAY delegate a gate or decision point to another named human. The delegation is recorded as a Decision before the delegate responds.
- **FW-HUM-008** A human MAY intervene at any time outside gates: answer a Question addressed to a role, comment on an artifact, reorder priorities, pause, park or abandon. Each intervention is recorded as a Decision or a Question answer, and the roles concerned treat it as input from then on.

### 7.2 Human inbox

- **BC-INB-001** *Human inbox.* The harness MUST keep, for each human, one queue of every open Request and every open Question addressed to that human, across items and item types. The queue is ordered: items labelled `expedited` first; then by how much work the entry blocks (the number of items, increments and claims waiting on it); then by age. The harness sends each human a daily digest of the queue and records, per Request and per Question, the human minutes spent on it (`BC-VER-003`).
- **BC-INB-002** *Batching.* `D-TRUNK` and `D-CLEANUP` are folded into the `G-RELEASE` Request when nothing they cover changes between the approval and their execution: the Request lists them, and the single response covers them. Likewise, `G-OUTCOME` folds in the `D-TRUNK` of the doc-only change that publishes accepted research findings (research workflow `RW-GEN-007`). When something changes in between, each is requested on its own.
- **BC-INB-003** *Per-item response window.* `ART-ITEM` MAY set a response window for the item. It overrides `P-QUESTION-WINDOW` and `P-GATE-WINDOW` for every Question and Request of that item. Only the human owner sets it, or a workflow rule that names the window (for example `P-EXPEDITED-WINDOW` of the bug workflow).
- **BC-INB-004** *Requested `G-INTAKE`.* A role MAY request `G-INTAKE` for an item, with a Request that follows `FW-HUM-003`; the Request then gets reminders under `FW-HUM-005`. Without a Request, the human owner acts on their own initiative, and no reminder is sent.
- **BC-INB-005** *Immediate alert.* An exposed secret, found anywhere (the trunk, a line, an artifact, a log, a review report), MUST be notified to the human owner at once, by every channel the Project Context configures, outside the order of the inbox. The role that found it stops, records where it was found without ever printing the value, and writes a Handoff of reason `interruption`.

---

## 8. Scheduling

- **BC-SCH-001** *Ordering.* The harness MUST order all work waiting for a role (items in Input, sub-phases and increments ready to be claimed, reviews) on one priority scale across item types: items labelled `expedited` first, then by `priority`, then by age. No capacity share is reserved per type. A human MAY designate another order for one item by a Decision.
- **BC-SCH-002** *Question routing.* The harness MUST route each Question to exactly one instance of the addressed role, and record it in the Question entry. Only that instance answers or reroutes it. When the instance ends without processing it, the harness routes it again.
- **BC-SCH-003** *Pre-emption.* When an `expedited` item needs a role and no instance of that role is free, the harness signals the instance holding the lowest-ordered claim (`BC-SCH-001`). That instance releases its claim at the next safe point: after committing its work in progress and writing a Handoff of reason `interruption`, never in the middle of an edit. The interrupted work returns to the order at its own position.

---

## 9. Harness enforcement

- **BC-ENF-001** *Principle.* What a program can check, the harness enforces, and the agent rules do not restate it. A rule stated only as a prompt exists only for work that needs judgment.
- **BC-ENF-002** *Derived labels.* Every label is derived by the harness from the item state: `ART-ITEM`, the entries of `ART-JOURNAL` and the artifact fields that §6 and each workflow's label table name. No agent sets or clears a label. The human owner MAY set `x:` labels, and labels that record a human Decision, through that Decision.
- **BC-ENF-003** *Enforced mechanisms.* The harness MUST enforce, by its state machine, permissions and hooks rather than by agent instructions:
  - the allowed transitions of each workflow (`FW-GEN-001`), and the rejection of every other;
  - claims: at most one holder per sub-phase or increment (`FW-RES-007`);
  - artifact ownership per section or field (`FW-ART-004`);
  - label derivation and the invariants of `FW-LBL-003`;
  - trunk protection: nothing reaches the trunk without the recorded approval (`FW-REL-101`);
  - no force-push or history rewrite on the trunk or a shared line (`FW-REL-104`), and no skipped hooks or disabled checks;
  - secret protection: agents cannot read or print a secret's value;
  - scratch lines are never integrated (`BC-GEN-001`);
  - `stale`, reminders and the human inbox (§7);
  - Question routing and work ordering (§8);
  - scheduled jobs: observation windows (bug workflow) and the lessons retro (`BC-LRN-003`).

  An agent that hits an enforcement block stops and writes a Handoff of reason `interruption` naming the block. It never works around it.

---

## 10. Versioning, metrics and evaluation

- **BC-VER-001** *Harness version.* The harness (the workflow specifications, the agent definitions and the role cards generated from them) has an identified version. `ART-ITEM` records the version the item started under and the version it runs under now.
- **BC-VER-002** *Migration.* An item in flight moves to a new harness version only at a human gate. The Request of that gate states the change of version and what it changes for the item; the approval covers the move.
- **BC-VER-003** *Metrics.* From the first real item, the harness MUST record per item: rework rounds per role; stop conditions hit, by kind; human touchpoints and human minutes; cost per role and per item; time per column; waivers. Metrics are tagged with the harness version and the complexity class.
- **BC-VER-004** *Evaluation set.* The harness maintainer keeps a set of reference items per type and class (XS, S, M and L features; bugs; research questions) with known good outcomes. Before a rule change is approved, the set is replayed under the changed rules, and the comparison with the current version (outcomes and the metrics of `BC-VER-003`) is attached to the change.

---

## 11. Project Context and learning loop

- **BC-LRN-001** *Project Context ownership.* The project's human owner owns the Project Context. A project rule changes only through a change to the project repository that this owner approves. Agents read the Project Context; they never change it outside such an approved change.
- **BC-LRN-002** *Lessons are journal entries.* Every correction a role receives becomes a Lesson entry in the `ART-JOURNAL` of the item where it happened (§3.3). Lessons live on the board, never in the repository, so that agents on parallel lines never conflict on them and no lesson waits for the trunk. Agents of a role read the open and promoted lessons of their role at the start of each session.
- **BC-LRN-003** *Retro job.* A scheduled harness job groups the open lessons by pattern. A pattern seen on two items becomes a proposed rule change, opened as a pull request on the harness repository (agent definitions, workflow specifications) or on the project repository (project rules), referencing the lessons. Lessons that no longer match any rule or practice are set to `pruned` with a reason.
- **BC-LRN-004** *Approval.* The harness maintainer approves changes to the agent definitions and the workflow specifications; the project's human owner approves changes to project rules. A change is approved only with the replay result of `BC-VER-004` attached. When it is approved, the lessons it covers become `promoted`; when it is refused, `rejected`. Agents never edit their own rules.
- **BC-LRN-005** *Setup entries.* The setup script MUST ask for, and record in the Project Context: the core scenarios; the mapping of the bug priority bands `P1` to `P4` to the project's priority scale; the environments designated for reproduction, for experiments, for QA and for security testing; how occurrences are observed in the released environment; which operations count as mitigations, applied by a human only; `P-DEFAULT-OWNER`; the location of research findings (`docs/research/` in the project repository); the spend unit (the cost units the runtime reports, used by research timeboxes and `P-COST-CEILING`); the channels for the human inbox and for immediate alerts (`BC-INB-005`); and the value of every parameter of §12 and of each workflow.

---

## 12. Shared project parameters

The values are set per project when the harness is set up (`BC-LRN-005`). The defaults are assumptions. Parameters that concern one item type only are in that type's workflow (feature workflow §4.9, bug workflow §4.10, research workflow §4.10).

| Parameter | Meaning | Default |
|---|---|---|
| `P-QUESTION-WINDOW` | Response window for a Question addressed to a human | 1 working day |
| `P-GATE-WINDOW` | Response window for a gate or decision point | 2 working days |
| `P-REMINDERS` | Maximum number of reminders for one request | 2 |
| `P-REWORK-LIMIT` | Rounds of the same backward transition before a human Decision is required | 3 |
| `P-ATTEMPT-LIMIT` | Attempts by one role at the same step inside a phase before it stops (`BC-GEN-002`) | 3 |
| `P-DEFAULT-OWNER` | Human owner of an item created by an agent when the item it comes from has none (`BC-TYP-004`) | None: set at setup |
| `P-COST-CEILING` | Cost per item, per complexity class, at which the role working on it stops and requests a human Decision | None for the first 5 items of a class; then 3 times the median cost of that class's measured items (`BC-VER-003`) |

---

## 13. Changes in Draft v2

**Origin of each section.**

| Section | Origin |
|---|---|
| §1 Glossary | Feature workflow §1.6 (shared terms), plus the new terms |
| §2 Item types and the board | New |
| §3.1 Common rules | Feature workflow §2.1 |
| §3.2 `ART-ITEM` | Feature workflow §2.3 |
| §3.3 `ART-JOURNAL` | Feature workflow §2.5 |
| §3.4 `ART-CLOSURE` | Feature workflow §2.16 |
| §4 Questions and escalation | Feature workflow §4.2 |
| §5 Resumability | Feature workflow §4.5 |
| §6 Labels | Feature workflow §4.6 |
| §7.1 Requirements | Feature workflow §4.7.3 |
| §7.2, §8 to §11 | New |
| §12 Shared project parameters | Feature workflow §4.9 (shared rows), plus new parameters |

**Decisions applied.**

| Decision ID | What changed | Where |
|---|---|---|
| `FWF-02` | The rules every item type shares are extracted into this document; moved requirements keep their IDs | Whole document |
| `HI-09` | One shared glossary that the three workflows cite | §1 |
| `FB-04`, `FWF-11` | Artifact ownership is per section or field | `FW-ART-004` |
| `FB-05` | Request entry type for requests to a human, exempt from `FW-QST-009` and `LB-02` | §3.3, `FW-QST-009`, `FW-HUM-003` |
| `FB-08`, `AGQ-05` | Owner of the Project Context and how a rule in it changes | `BC-LRN-001`, `BC-LRN-004` |
| `FB-11` | Scratch line | §1, `BC-GEN-001`, `FW-RES-004`, §3.4 |
| `FB-12` | Attempt limit inside a phase | `BC-GEN-002`, `P-ATTEMPT-LIMIT` |
| `FB-14` | The harness routes each Question to one instance | `BC-SCH-002`, `FW-QST-006`, §3.3 |
| `FB-07` | Immediate alert for an exposed secret | `BC-INB-005` |
| `FWF-01` | Lists are complete per type and extensible by sibling workflows | `BC-TYP-003`, `FW-LBL-001`, `FW-HUM-001` |
| `FWF-03` | Per-type `resolution` values and registered Decision kinds | §2.1, `BC-TYP-002`, §3.2, §3.3, §3.4 |
| `FWF-05` | Default human owner of an item created by an agent | `BC-TYP-004`, `P-DEFAULT-OWNER` |
| `FWF-06` | An item waiting on another item stays in place with `blocked`; replaces `LB-02` (b) | `BC-TYP-005` |
| `FWF-07`, `OQ-33` | One ordering across item types, `expedited` first, no reserved share | `BC-SCH-001` |
| `FWF-08` | Per-item response window; requested `G-INTAKE` | `BC-INB-003`, `BC-INB-004`, §3.2 |
| `FWF-12` | Another human is reached through the human owner, who relays | `FW-QST-003` |
| `FWF-13` | Item type is a card field, not a label | `BC-TYP-001`, `FW-LBL-001` |
| `FWF-14` | Verification method `observation` | §1 |
| `AGF-07` | Pre-emption with release of the claim at a safe point | `BC-SCH-003` |
| `HI-02` | What a program can check, the harness enforces; labels are derived | §9, `FW-LBL-001`, `FW-LBL-002`, `FW-QST-004`, `FW-QST-005` |
| `HI-04` | Complexity class `XS` added to the shared vocabulary | §1, §3.2, `FW-LBL-001` |
| `HI-05` | Human inbox, batching of `D-TRUNK` and `D-CLEANUP` into `G-RELEASE`, and of the findings publication into `G-OUTCOME` | §7.2 |
| `HI-06` | Harness version recorded per item; migration only at a gate | `BC-VER-001`, `BC-VER-002`, §3.2 |
| `HI-07` | Metrics from the first item; evaluation set replayed before a rule change; cost ceiling | `BC-VER-003`, `BC-VER-004`, `P-COST-CEILING` |
| `HI-08` | Lessons are typed journal entries on the board; retro job | §3.3, `BC-LRN-002`, `BC-LRN-003` |
| `AGQ-03` | Cost ceiling per class as a parameter | `P-COST-CEILING` |
| `OQ-65` | The location of research findings is a setup entry | `BC-LRN-005` |
| `OQ-61` | *Spend* defined; the spend unit is a setup entry | §1, `BC-LRN-005` |
