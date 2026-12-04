# Draft v3 change log, `FT-001`

| | |
|---|---|
| **Artifact** | `Draft v3 change log` (`C-1` of [rfc.md](rfc.md) §5) |
| **Item** | `FT-001` |
| **Version** | 2 (version 1: changes and dispositions as proposed, session CW-6, revision `81de8b4`; version 2: adoption `D-17` and verdict `D-18` applied, session CW-7) |
| **Status** | `ready`: the owner adopted all 63 changes, none excluded, by `D-17` (`Q-12`, option 1; the dispositions are as proposed: 135 adopted, 13 no specification change, 2 not adopted); the verdict for `M2` is `go with changes` (`D-18`, `Q-13`) |
| **Author** | Code writer, `standard` tier (`INC-02`): manual-run session CW-6 (version 1), manual-run session CW-7 (version 2) |
| **Date** | 2026-12-04 |
| **Cutoff** | Friction entries `F-01` to `F-150` of [friction-log.md](friction-log.md) at `f59315d`. Entries added after `F-150` (`F-151` to `F-155` logged at `55ac9cf`, and any later entry) are not dispositioned here and go to the input of `FT-002`, whose draft brief names them |

**What this is.** The changes to the specifications that the run of `FT-001` and `BG-001` found, grouped into 63 changes (`CL-01` to `CL-63`) over 11 of the 16 files of `ls docs/workflows docs/agents docs/prd.md`; each cites its friction entries, so the log never repeats their text. The specifications are not edited here (`SC-F-14`); `FT-002` applies what the owner adopted (`D-17`). The prevention actions 2 to 4 of `BG-001` (`BG-001` `D-06`) are `CL-59` to `CL-61`; action 1 is done (the check `checks/prd-evaluation-set.sh`).

## Priority for `M2`

**Verdict for `M2` (`D-18`, the owner's Decision on `Q-13`): `go with changes`.** The specifications of Draft v2 can drive `M2` once the 18 changes of the tier "Blocks `M2`" below are applied, or applied to the `M2` input before each is coded: `CL-01`, `CL-02`, `CL-03`, `CL-04`, `CL-05`, `CL-06`, `CL-07`, `CL-10`, `CL-16`, `CL-18`, `CL-23`, `CL-25`, `CL-26`, `CL-27`, `CL-30`, `CL-44`, `CL-62`, `CL-63`. All 63 changes are adopted (`D-17`). **Caution recorded with the verdict (`D-18`):** the class XS lane, which `M2` builds first, a code increment, class L and the research workflow were not run in `M0`; their first walk-through is a risk this verdict does not cover.

18 of the 63 changes concern what the `M2` interpreter, store and MCP server must encode and are contradictory, unmeetable or unparseable as written (each cites the friction that shows it), or, for `CL-44`, what `M2` would otherwise automate at the cost measured in `metrics.md`. 17 are the Code writer's proposal; `CL-44` was added by the owner (`D-18`).

| Tier | Changes | Why |
|---|---|---|
| **Blocks `M2`** | `CL-01`, `CL-02`, `CL-03`, `CL-04`, `CL-05`, `CL-07`, `CL-27`, `CL-63` | Journal and store schema: fixed labels, IDs, time, corrections, kinds, `ART-ITEM` fields, criteria Status column. The `M2` store and the `PRD-MCP-04` validation are built from these |
| **Blocks `M2`** | `CL-06`, `CL-10`, `CL-30` | Claim and release contradict each other (`FW-RES-007` against `FW-QST-004`), and gates leave assumptions and approval writers undefined: `PRD-MCP-02` and the interpreter cannot encode them |
| **Blocks `M2`** | `CL-16`, `CL-18`, `CL-23`, `CL-25`, `CL-26` | Entry and exit criteria that no run can meet or that contradict a general rule: the interpreter would deadlock, and the `M2` test walks every transition |
| **Blocks `M2`** | `CL-62` | Records on the project's lines make revision identity unmeetable (`F-88` family); the store removes the cause |
| **Blocks `M2`** | `CL-44` | Role card and item digest (added by `D-18`): every session cost at least about 130k tokens whatever the task (`metrics.md`), and `M2` automates sessions, so without it `M2` automates that cost |
| Before `M3`, or when the role or path first runs | `CL-08`, `CL-09`, `CL-11`, `CL-12`, `CL-14`, `CL-15`, `CL-17`, `CL-19`, `CL-20`, `CL-21`, `CL-22`, `CL-24`, `CL-28`, `CL-29`, `CL-31`, `CL-33`, `CL-34`, `CL-37`, `CL-38`, `CL-40`, `CL-41`, `CL-42`, `CL-45`, `CL-48`, `CL-49`, `CL-50`, `CL-52`, `CL-53`, `CL-55`, `CL-56`, `CL-57`, `CL-58`, `CL-59`, `CL-60`, `CL-61` | Clarifications and fixes of rules a role met in M0 that the runner, the role cards or `bug.yaml` (`M5`) will repeat |
| Nice to have | `CL-13`, `CL-32`, `CL-35`, `CL-36`, `CL-39`, `CL-43`, `CL-46`, `CL-47`, `CL-51`, `CL-54` | Small clarifications, no recorded cost |

## Areas

### docs/workflows/board-core.md

| id | Change | Requirement IDs | Sources | Adopted by | Applied by |
|---|---|---|---|---|---|
| `CL-01` | Every entry type of §3.3 has fixed field labels; a Handoff carries an ID `H-nn`, one `Reason` value and a field `Loop-back made` (an `LB` ID or `none`); a Decision carries its `LB` ID in `Transition`; a Question carries an `escalation condition` field | `FW-RES-005`, `FW-QST-003`, `FW-GEN-006`, `AG-COMMON-205` | `F-07`, `F-17`, `F-95`, `F-137`, `F-138`, `F-142` | `D-17` | `FT-002` |
| `CL-02` | Every journal entry and every column or status move carries a date and a time; journal order stays authoritative inside one instant | `FW-RES-006` | `F-47`, `F-139` | `D-17` | `FT-002` |
| `CL-03` | Entry IDs are allocated by the harness tool, never by reading the last entry; ID prefixes are not substrings of each other (`RQ-nn` against `Q-nn`) | `FW-TRC-001` | `F-102`, `F-136`, `F-146` | `D-17` | `FT-002` |
| `CL-04` | A journal entry type `correction`, appendable by any role, cites the entry it corrects; the journal stays append-only | `FW-ART-004` | `F-147` | `D-17` | `FT-002` |
| `CL-05` | Decision kinds `skip` (phase skipped by class) and `classification` are registered | `BC-TYP-002` | `F-08`, `F-66` | `D-17` | `FT-002` |
| `CL-06` | A `Claim` journal entry type; the harness derives `claims`, `active sub-phases` and the open-Question fields of `ART-ITEM` from the journal; an `interruption` Handoff releases the claim (or the harness transfers it with a journal line); a progress note does not release; an artifact update after an answer is covered by the phase's claim | `FW-RES-002`, `FW-RES-007`, `FW-QST-004`, `AG-COMMON-304` | `F-06`, `F-37`, `F-59`, `F-69`, `F-77` | `D-17` | `FT-002` |
| `CL-07` | `ART-ITEM` gains `user-facing` and `security-sensitive`, separates the accountable role (an agent may hold it) from the human who answers gates, is exempt from the version and status header (or gets a revision field), and `resolution` is written by the closing role in `ART-CLOSURE` and copied by the harness at `FW-DONE` | `BC-TYP-004`, `FW-ART-001`, `FW-DONE-001`, `FW-REF-PRODUCT-003` | `F-09`, `F-24`, `F-40`, `F-128` | `D-17` | `FT-002` |
| `CL-08` | The harness writes both sides of a link when an item is created from another; a cross-item obligation is a link with a due phase on the target item | `AG-COMMON-409`, `FW-RES-003` | `F-32`, `F-99` | `D-17` | `FT-002` |
| `CL-09` | `ART-CLOSURE` has a field for the line and revision verified; the checklist wording "kept with a Decision ID" says which Decision; the executor of a folded `D-TRUNK` or `D-CLEANUP` writes a journal line with the revisions | `FW-REL-001`, `BW-REL-VERIFY-101`, `FW-RES-006` | `F-122`, `F-123`, `F-129` | `D-17` | `FT-002` |
| `CL-10` | Each provisional assumption of a Request has an ID (`RQ-nn.a`) or becomes a Question; a gate response that leaves one unanswered carries it over; an owner's answer to a Question updates the listed assumptions; a rejected assumption re-enters by a loop-back or an amendment; an answer may cite an artifact section | `FW-QST-005`, `FW-QST-007`, `BW-REF-005` | `F-04`, `F-14`, `F-25`, `F-35`, `F-44`, `F-78` | `D-17` | `FT-002` |
| `CL-11` | A Request lists the open non-blocking Questions it depends on, or the harness schedules their addressee before the gate they feed | `FW-HUM-003`, `AG-COMMON-104`, `FW-QST-005` | `F-124` | `D-17` | `FT-002` |
| `CL-12` | Surface (h) of the security-sensitive list reads "untrusted" input, as surface (g) does, and the check suite is added as a surface | `FW-REV-SEC-005`, `BW-CPX-007` | `F-89` | `D-17` | `FT-002` |
| `CL-13` | Before setup exists, the first `G-INTAKE` of a project asks for the missing Project Context entries it needs | `BC-LRN-005` | `F-02` | `D-17` | `FT-002` |

### docs/workflows/feature-workflow.md

| id | Change | Requirement IDs | Sources | Adopted by | Applied by |
|---|---|---|---|---|---|
| `CL-14` | A consistency check of the brief at pick-up, and a clarifying Question allowed in `FW-INPUT` | `FW-TODO-001`, `FW-INPUT` | `F-18` | `D-17` | `FT-002` |
| `CL-15` | The catalogue gives a place to run observations, lets `ART-PRODUCT` declare the deliverable paths of a documentation item, and names an evidence location | `FW-TODO-102`, `FW-EXT-003`, `AG-PM-001` | `F-03`, `F-39`, `F-56` | `D-17` | `FT-002` |
| `CL-16` | Class evaluation says when an estimate suffices, adds a re-evaluation checkpoint and docs-only guidance (no deployable: `S2` true; `L3` for contracts consumed by code), and says whether file layouts count for `S3` and whether spec changes are `user-facing` | `FW-CPX-001`, `AG-PM-007` | `F-11`, `F-20`, `F-43` | `D-17` | `FT-002` |
| `CL-17` | The size of `ART-RFC` follows what the item builds, not the class alone; a records-only item may skip `FW-REF-TECH` | `FW-CPX-004` | `F-103` | `D-17` | `FT-002` |
| `CL-18` | How a discovery-driven item plans (a provisional increment, then a plan amendment); the entry criterion of `FW-REF-PLAN` is aligned with `FW-REF-102` | `FW-REF-PLAN`, `FW-REF-102`, `FW-GEN-004` | `F-19`, `F-96` | `D-17` | `FT-002` |
| `CL-19` | `ART-PLAN` records cross-item preconditions of acceptance, and the entry criteria of `FW-REV-ACCEPT` require them | `FW-REF-PLAN-001`, `FW-REV-ACCEPT-003`, `FW-REV-ACCEPT`, `FW-REF-PLAN` | `F-113` | `D-17` | `FT-002` |
| `CL-20` | An increment's expected areas and done-when file lists include its own `ART-CHANGE` and `ART-TEST` by rule; a done-when entry names the base of the change line by its fork point, not a revision | `FW-PROG-IMPL-004`, `FW-PROG-IMPL-001`, `FW-PROG-TEST-005`, `FW-PROG-IMPL-009` | `F-108`, `F-135`, `F-145` | `D-17` | `FT-002` |
| `CL-21` | `FW-TRC-001` defines ID kinds for goals, scope entries, risks and the other IDs an artifact invents | `FW-TRC-001` | `F-10` | `D-17` | `FT-002` |
| `CL-22` | A decision point "owner input" that an increment can raise and that blocks only its review | `FW-PROG-IMPL`, `FW-QST-003` | `F-126` | `D-17` | `FT-002` |
| `CL-23` | Reviews, the release candidate and `ART-TEST` compare system files, not item records, as the "same revision"; amendments of refinement artifacts are merged into open change lines when decided | `FW-REV-101`, `FW-REV-001`, `FW-REV-ACCEPT-102`, `FW-RFR-101`, `FW-REV-105` | `F-88`, `F-98`, `F-120`, `F-148` | `D-17` | `FT-002` |
| `CL-24` | Each round's `ART-REVIEW` lists the status of every finding so far and earlier reports are frozen; QA grades done-when entries and the code review checks their implementation; a `should` criterion that fails on wording is a note at the increment and a proposed waiver at acceptance | `FW-REV-CODE-103`, `FW-REV-QA-102`, `FW-REV-QA-003`, `AG-QA-008` | `F-143`, `F-144`, `F-149` | `D-17` | `FT-002` |
| `CL-25` | Notes do not block acceptance; a `minor` is disposed of in `ART-ACCEPT` and confirmed at `G-RELEASE` with a follow-up; `D-WAIVER` covers a disposition (or a decision point is added); the amendment rule covers any new version of `ART-ACCEPT` | `FW-REV-ACCEPT-005`, `FW-REV-CODE-002`, `FW-REV-SEC-003`, `AG-QA-009`, `LB-13` | `F-92`, `F-107`, `F-117`, `F-134` | `D-17` | `FT-002` |
| `CL-26` | `ART-TRACE` "Verified at" accepts `post-release` and `acceptance` with no increment, checked by the `FW-REL` verification; a scenario may be covered by a post-release check | `FW-REV-ACCEPT-003`, `FW-REF-CRITERIA-002`, `FW-REL-003` | `F-94`, `F-97`, `F-105` | `D-17` | `FT-002` |
| `CL-27` | The criteria table gets a Status column and `withdrawn` rows are excluded from coverage checks; Verifiability gets a stored form `objected` with a re-check limited to the reworded rows; the exit check reads the stored fields; QA's verifiability review is a planned step, not a blocking Question | `FW-REF-PRODUCT-002`, `FW-REF-CRITERIA-004`, `FW-REF-CRITERIA-009`, `FW-ART-004`, `FW-QST-004` | `F-38`, `F-41`, `F-46`, `F-75`, `F-106` | `D-17` | `FT-002` |
| `CL-28` | A process-quality criterion may use a QA judgement step with a recorded rationale instead of a text search; a text match takes whole phrases, longest first | `FW-REF-CRITERIA-102` | `F-60`, `F-71`, `F-130`, `F-131`, `F-132` | `D-17` | `FT-002` |
| `CL-29` | A wording-only correction of an approved criterion is approved in the `D-AMEND-SCOPE` Decision itself; any role may propose `D-AMEND-SCOPE` with a Request; the recommended option counts a waived `must` criterion as met or not, stated | `FW-REF-103`, `FW-GEN-007`, `FW-REF-TECH-104`, `D-AMEND-SCOPE` | `F-100`, `F-101`, `F-115` | `D-17` | `FT-002` |
| `CL-30` | A gate Request names a revision the harness has committed before it is shown; the harness sets `approved` from the gate Decision; the harness writes the `G-INTEGRATE` Request from the three Assessment sections | `FW-HUM-006`, `G-INTEGRATE` | `F-74`, `F-76`, `F-150` | `D-17` | `FT-002` |
| `CL-31` | The rollout of `ART-RFC` names the revision and line of each post-release check; follow-ups may be bundled per component or declined with "none, carried to <item>"; a bundle is typed by its dominant element | `FW-REL-003`, `FW-REL-005`, `BW-REL-003`, `HO-03`, `BW-GEN-004` | `F-114`, `F-118`, `F-127` | `D-17` | `FT-002` |
| `CL-32` | §2.14 points to board-core §1, not "§1.6", for the list of surfaces | `FW-REV-SEC-005` | `F-89` | `D-17` | `FT-002` |

### docs/workflows/bug-workflow.md

| id | Change | Requirement IDs | Sources | Adopted by | Applied by |
|---|---|---|---|---|---|
| `CL-33` | A reading rule for the source and severity of specification and documentation defects; how a bug is compared with an open feature item that already covers it | `BW-GEN-002`, `BW-SEV-001`, `BW-CLS-001` | `F-26`, `F-27` | `D-17` | `FT-002` |
| `CL-34` | The optional `G-INTAKE` request below `sev:2` is stated (default or forbidden); triage exit criteria are phrased on recorded state, not labels or gate outputs; a reproduction is or is not an occurrence; `ART-BUG` becomes `ready` at endorsement by a creator-triager | `BW-HUM-002`, `BC-INB-004`, `BW-TODO-TRIAGE-004`, `BW-TODO-002`, `BW-TODO-TRIAGE-102` | `F-28`, `F-29`, `F-31`, `F-57` | `D-17` | `FT-002` |
| `CL-35` | A hand-off for a defect found by any role in any phase | `HO-01`, `FW-TODO-103` | `F-30` | `D-17` | `FT-002` |
| `CL-36` | `ART-BUG` gets a dependencies field (or the check is dropped); the criteria format states the bug sources; the `BW-REF-REPRO` activity list says "the mandatory three" | `BW-INPUT-001`, `BW-INPUT-101`, `FW-INPUT-103`, `BW-GEN-003`, `BW-REF-REPRO-004` | `F-54`, `F-55`, `F-58` | `D-17` | `FT-002` |
| `CL-37` | The Code writer fills the location of the fault criterion after the root cause, with QA re-confirming at review; the Code writer owns the class S trace column; who confirms the fix criteria QA wrote is stated | `BW-REF-RCA-005`, `AG-COMMON-412` | `F-51`, `F-53`, `F-64` | `D-17` | `FT-002` |
| `CL-38` | Where the project has no check suite, the fix may create the first standing check | `BW-REG-001`, `BW-REG-003`, `BW-REG-004` | `F-52` | `D-17` | `FT-002` |
| `CL-39` | `ART-DIAGNOSIS` has a header owner, a version rule, and a writer of "none" in Mitigation and Post-release obligations (the owner of the last `BW-REF` sub-phase) | `BW-REF`, `AG-COMMON-304` | `F-68`, `F-69`, `F-79` | `D-17` | `FT-002` |
| `CL-40` | An experiment's evidence keeps the code it ran, or the scratch line is kept until closure; the change set may name Project Context entries; `BW-PROG-103` excepts the Tests column | `BW-REF-102`, `BW-PROG-102`, `BW-PROG-103` | `F-67`, `F-80`, `F-84` | `D-17` | `FT-002` |
| `CL-41` | The harness, or the consulting QA session, closes a sub-phase whose only open criterion the consultation answered | `AG-COMMON-805`, `BW-REF-RCA` | `F-81` | `D-17` | `FT-002` |
| `CL-42` | `FW-REV-ACCEPT-008` names the roles per class; for a class S bug QA confirms scope conformance against `ART-DIAGNOSIS` | `FW-REV-ACCEPT-008` | `F-111` | `D-17` | `FT-002` |
| `CL-43` | The Verification plan names the run trunk, not `main` | `BW-VER-001`, `FW-REL-001` | `F-119` | `D-17` | `FT-002` |

### docs/workflows/research-workflow.md

No change: no friction entry cites a rule of this workflow and no research item ran in M0 (brief, Out of scope); the shared board-core changes above apply to it through `RW-GEN-001`

### docs/agents/README.md

| id | Change | Requirement IDs | Sources | Adopted by | Applied by |
|---|---|---|---|---|---|
| `CL-44` | Until the card generator exists, a role card carries the text of every ID it cites, and each session gets an item digest; the rules a role needs are findable from its card | `AG-COMMON-904` | `F-21`, `F-73` | `D-17` | `FT-002` |
| `CL-45` | An instance is named `<role>-<n>`; every session, a consultation included, ends with an entry carrying its instance ID, and the rule says what a consultation records | `AG-COMMON-301`, `FW-RES-002` | `F-16`, `F-48` | `D-17` | `FT-002` |
| `CL-46` | The model column of an unevaluated class defaults to M | `AG-COMMON-801` | `F-12` | `D-17` | `FT-002` |
| `CL-47` | A Lesson is required on a rejected assumption only when the rejection shows a reasoning error | `AG-COMMON-702` | `F-36` | `D-17` | `FT-002` |

### docs/agents/architect.md

| id | Change | Requirement IDs | Sources | Adopted by | Applied by |
|---|---|---|---|---|---|
| `CL-48` | A draft `ART-RFC` stopped before `ready` records the self-check of `AG-ARCH-008` as a line in Not verified | `AG-ARCH-008` | `F-132` | `D-17` | `FT-002` |

### docs/agents/code-reviewer.md

| id | Change | Requirement IDs | Sources | Adopted by | Applied by |
|---|---|---|---|---|---|
| `CL-49` | The role file or the Project Context says which rule wins inside the harness when the owner's review-publishing rule differs from the report format | `FW-REV-CODE-001`, `FW-REV-CODE` | `F-93` | `D-17` | `FT-002` |

### docs/agents/code-writer.md

| id | Change | Requirement IDs | Sources | Adopted by | Applied by |
|---|---|---|---|---|---|
| `CL-50` | `AG-CW-201` states the tolerance of an estimate and the action above it below 400 lines (an amendment Question, or a note in `ART-CHANGE` reviewed at `FW-REV-CODE`); `AG-CR-204` follows | `AG-CW-201`, `AG-CR-204` | `F-82`, `F-91` | `D-17` | `FT-002` |
| `CL-51` | `AG-CW-010` says whether specification IDs may appear in code, comments and check messages, and where | `AG-CW-010` | `F-85` | `D-17` | `FT-002` |

### docs/agents/designer.md

No change: `FW-REF-DESIGN` was skipped (`D-03`, confirmed by `D-08`), so no Designer session ran and no friction entry cites a Designer rule

### docs/agents/doc-writer.md

No change: no Doc writer session ran (`INC-01` and `INC-02` list no document, `SC-F-14`) and no friction entry cites a Doc writer rule (`F-111` names the role's acceptance check in a bug flow; the change is `CL-42`)

### docs/agents/product-manager.md

| id | Change | Requirement IDs | Sources | Adopted by | Applied by |
|---|---|---|---|---|---|
| `CL-52` | The card states the TODO duty, requires a session to declare its role before writing any entry, and has the Product manager request a transition that the harness applies (entry criterion met by the claim) | `FW-TODO`, `FW-INPUT`, `BC-ENF-003` | `F-01`, `F-05` | `D-17` | `FT-002` |
| `CL-53` | The Product manager may amend `ART-BRIEF` at the owner's request, recorded by a Decision of kind `amendment`; the rule says when a brief ambiguity must be a Question rather than a stated assumption; the Decision requirement of `AG-PM-103` covers criteria rows, prose and coverage follow | `AG-PM-102`, `FW-REF-PRODUCT-103`, `AG-PM-006`, `AG-COMMON-106`, `AG-PM-103` | `F-34`, `F-42`, `F-116` | `D-17` | `FT-002` |
| `CL-54` | Security surfaces are evaluated provisionally in `FW-REF-PRODUCT`; surface (k) is clarified for agent permission files | `FW-CPX-001` | `F-13` | `D-17` | `FT-002` |

### docs/agents/qa.md

| id | Change | Requirement IDs | Sources | Adopted by | Applied by |
|---|---|---|---|---|---|
| `CL-55` | The role file states that a provisional class is evaluated from the report alone, that an objection goes in the answer to the existing Question, the creator-triager rule of `ART-BUG`, and one list of inputs shared with `FW-REV-QA` | `AG-QA-002`, `AG-COMMON-204`, `FW-QST-007`, `BW-CPX-001`, `BW-TODO-TRIAGE-102` | `F-29`, `F-33`, `F-45`, `F-110` | `D-17` | `FT-002` |
| `CL-56` | `AG-QA-001` allows read-only dry runs in a consultation and asks the earliest phase at which each observation can be made, with the "Verified at" value it implies | `AG-QA-001`, `FW-REF-CRITERIA-004` | `F-50`, `F-94`, `F-112` | `D-17` | `FT-002` |

### docs/agents/research-notes.md

No change: a companion of the research workflow; no friction entry cites it and no research item ran in M0

### docs/agents/reuse-audit.md

No change: no friction entry cites it; the role-card point (`F-21`) is carried by `CL-44`

### docs/agents/security-analyst.md

| id | Change | Requirement IDs | Sources | Adopted by | Applied by |
|---|---|---|---|---|---|
| `CL-57` | "Active security testing" is defined, and QA may run a finding's input as a boundary test without that counting as active security testing | `AG-SEC-102`, `FW-REV-SEC-101`, `AG-QA-005` | `F-90`, `F-133` | `D-17` | `FT-002` |
| `CL-58` | The approved sources whose text may appear as instructions in records (the "Conventions" of an approved artifact) are named, and surfaces are added for content agents read (item records) and code roles run | `AG-SEC-105`, `AG-COMMON-414`, `AG-SEC-001`, `FW-REV-SEC-001` | `F-140`, `F-141` | `D-17` | `FT-002` |

### docs/prd.md

| id | Change | Requirement IDs | Sources | Adopted by | Applied by |
|---|---|---|---|---|---|
| `CL-59` | State the first members of the evaluation set once: one of the two rows cites the other instead of restating it | `PRD-LRN-03` | `BG-001 D-06 PA-2` | `D-17` | `FT-002 (BG-001 D-06)` |
| `CL-60` | When a PRD row that states a fact is edited, the document is searched for the other rows stating it (an editing rule in §0) | `PRD-LRN-03` | `BG-001 D-06 PA-3` | `D-17` | `FT-002 (BG-001 D-06)` |
| `CL-61` | Trace table of §11: decide whether the `HI-11` row also lists `PRD-LRN-03` (the owner's call, flagged by `BG-001`) | `PRD-LRN-03` | `BG-001 D-06 PA-4` | `D-17` | `FT-002 (BG-001 D-06)` |
| `CL-62` | Item records live in the store, outside the project's lines, so change lines branch from the real trunk, `ART-TEST` can name its head and records do not void a release candidate | `PRD-STO-06` | `F-86`, `F-88`, `F-98`, `F-120`, `F-136` | `D-17` | `outside FT-002 (OS-06)` |
| `CL-63` | The MCP server allocates entry IDs, stamps every entry and transition, commits a session's work before a Request is published, and records owner time from the timestamps of gates | `PRD-MCP-01`, `PRD-STO-05`, `PRD-RUN-03` | `F-47`, `F-74`, `F-104`, `F-139`, `F-146` | `D-17` | `outside FT-002 (OS-06)` |

## Friction disposition

One row per friction entry from `F-01` to `F-150`: 135 adopted as proposed, 13 with no specification change (run protocol, environment, content of the Project Context, or already required by a rule), 2 not adopted.

| Friction | Disposition | Changes or reason |
|---|---|---|
| `F-01` | adopted | `CL-52` |
| `F-02` | adopted | `CL-13` |
| `F-03` | adopted | `CL-15` |
| `F-04` | adopted | `CL-10` |
| `F-05` | adopted | `CL-52` |
| `F-06` | adopted | `CL-06` |
| `F-07` | adopted | `CL-01` |
| `F-08` | adopted | `CL-05` |
| `F-09` | adopted | `CL-07` |
| `F-10` | adopted | `CL-21` |
| `F-11` | adopted | `CL-16` |
| `F-12` | adopted | `CL-46` |
| `F-13` | adopted | `CL-54` |
| `F-14` | adopted | `CL-10` |
| `F-15` | no specification change | run protocol of the next manual run (who commits, which tools); `AG-COMMON-302` is written for runtime sessions |
| `F-16` | adopted | `CL-45` |
| `F-17` | adopted | `CL-01` |
| `F-18` | adopted | `CL-14` |
| `F-19` | adopted | `CL-18` |
| `F-20` | adopted | `CL-16` |
| `F-21` | adopted | `CL-44` |
| `F-22` | no specification change | `PROJECT-CONTEXT.md` content (non-functional baselines or "none" per category), the owner's |
| `F-23` | no specification change | resolved: Draft v2 was merged into `main` by `FT-001` `D-06` |
| `F-24` | adopted | `CL-07` |
| `F-25` | adopted | `CL-10` |
| `F-26` | adopted | `CL-33` |
| `F-27` | adopted | `CL-33` |
| `F-28` | adopted | `CL-34` |
| `F-29` | adopted | `CL-34`, `CL-55` |
| `F-30` | adopted | `CL-35` |
| `F-31` | adopted | `CL-34` |
| `F-32` | adopted | `CL-08` |
| `F-33` | adopted | `CL-55` |
| `F-34` | adopted | `CL-53` |
| `F-35` | adopted | `CL-10` |
| `F-36` | adopted | `CL-47` |
| `F-37` | adopted | `CL-06` |
| `F-38` | adopted | `CL-27` |
| `F-39` | adopted | `CL-15` |
| `F-40` | adopted | `CL-07` |
| `F-41` | adopted | `CL-27` |
| `F-42` | adopted | `CL-53` |
| `F-43` | adopted | `CL-16` |
| `F-44` | adopted | `CL-10` |
| `F-45` | adopted | `CL-55` |
| `F-46` | adopted | `CL-27` |
| `F-47` | adopted | `CL-02`, `CL-63` |
| `F-48` | adopted | `CL-45` |
| `F-49` | no specification change | run protocol of the next manual run (the harness commits); recurrence of `F-15` |
| `F-50` | adopted | `CL-56` |
| `F-51` | adopted | `CL-37` |
| `F-52` | adopted | `CL-38` |
| `F-53` | adopted | `CL-37` |
| `F-54` | adopted | `CL-36` |
| `F-55` | adopted | `CL-36` |
| `F-56` | adopted | `CL-15` |
| `F-57` | adopted | `CL-34` |
| `F-58` | adopted | `CL-36` |
| `F-59` | adopted | `CL-06` |
| `F-60` | adopted | `CL-28` |
| `F-61` | no specification change | a standing check in `checks/` for item files (a project item, not a specification); `M2` removes the cause |
| `F-62` | no specification change | `PRD-MCP-01` already makes the MCP server the write path; the runtime, not the specifications, avoids file rewrites |
| `F-63` | no specification change | `PRD-RUN-02` already selects tier and effort from phase and class; run protocol until `M3` |
| `F-64` | adopted | `CL-37` |
| `F-65` | no specification change | run protocol: the harness creates the scratch line before the session; see also `CL-40` |
| `F-66` | adopted | `CL-05` |
| `F-67` | adopted | `CL-40` |
| `F-68` | adopted | `CL-39` |
| `F-69` | adopted | `CL-06`, `CL-39` |
| `F-70` | not adopted | no stale case has occurred (entry: "no stale case yet"); revisit on the first recurrence |
| `F-71` | adopted | `CL-28` |
| `F-72` | no specification change | records convention of `C-3` (INC-01): the sessions table holds the outcome of each consultation |
| `F-73` | adopted | `CL-44` |
| `F-74` | adopted | `CL-30`, `CL-63` |
| `F-75` | adopted | `CL-27` |
| `F-76` | adopted | `CL-30` |
| `F-77` | adopted | `CL-06` |
| `F-78` | adopted | `CL-10` |
| `F-79` | adopted | `CL-39` |
| `F-80` | adopted | `CL-40` |
| `F-81` | adopted | `CL-41` |
| `F-82` | adopted | `CL-50` |
| `F-83` | no specification change | run protocol: whether the Code writer commits on its change line; decided for the next manual run |
| `F-84` | adopted | `CL-40` |
| `F-85` | adopted | `CL-51` |
| `F-86` | adopted | `CL-62` |
| `F-87` | no specification change | `PRD-MCP-02` and `PRD-MCP-08` already give each session its own claim through the server |
| `F-88` | adopted | `CL-23`, `CL-62` |
| `F-89` | adopted | `CL-12`, `CL-32` |
| `F-90` | adopted | `CL-57` |
| `F-91` | adopted | `CL-50` |
| `F-92` | adopted | `CL-25` |
| `F-93` | adopted | `CL-49` |
| `F-94` | adopted | `CL-26`, `CL-56` |
| `F-95` | adopted | `CL-01` |
| `F-96` | adopted | `CL-18` |
| `F-97` | adopted | `CL-26` |
| `F-98` | adopted | `CL-23`, `CL-62` |
| `F-99` | adopted | `CL-08` |
| `F-100` | adopted | `CL-29` |
| `F-101` | adopted | `CL-29` |
| `F-102` | adopted | `CL-03` |
| `F-103` | adopted | `CL-17` |
| `F-104` | adopted | `CL-63` |
| `F-105` | adopted | `CL-26` |
| `F-106` | adopted | `CL-27` |
| `F-107` | adopted | `CL-25` |
| `F-108` | adopted | `CL-20` |
| `F-109` | no specification change | `PROJECT-CONTEXT.md` entry "Environments", the owner's |
| `F-110` | adopted | `CL-55` |
| `F-111` | adopted | `CL-42` |
| `F-112` | adopted | `CL-56` |
| `F-113` | adopted | `CL-19` |
| `F-114` | adopted | `CL-31` |
| `F-115` | adopted | `CL-29` |
| `F-116` | adopted | `CL-53` |
| `F-117` | adopted | `CL-25` |
| `F-118` | adopted | `CL-31` |
| `F-119` | adopted | `CL-43` |
| `F-120` | adopted | `CL-23`, `CL-62` |
| `F-121` | no specification change | environment: the owner keeps the repository outside the synced folder; the clean-up check is `CL-09` |
| `F-122` | adopted | `CL-09` |
| `F-123` | adopted | `CL-09` |
| `F-124` | adopted | `CL-11` |
| `F-125` | not adopted | `AR-2` recorded "no new Question" with a reason in `ART-PLAN`, so the cost was a paragraph, not a session; revisit if it recurs |
| `F-126` | adopted | `CL-22` |
| `F-127` | adopted | `CL-31` |
| `F-128` | adopted | `CL-07` |
| `F-129` | adopted | `CL-09` |
| `F-130` | adopted | `CL-28` |
| `F-131` | adopted | `CL-28` |
| `F-132` | adopted | `CL-28`, `CL-48` |
| `F-133` | adopted | `CL-57` |
| `F-134` | adopted | `CL-25` |
| `F-135` | adopted | `CL-20` |
| `F-136` | adopted | `CL-03`, `CL-62` |
| `F-137` | adopted | `CL-01` |
| `F-138` | adopted | `CL-01` |
| `F-139` | adopted | `CL-02`, `CL-63` |
| `F-140` | adopted | `CL-58` |
| `F-141` | adopted | `CL-58` |
| `F-142` | adopted | `CL-01` |
| `F-143` | adopted | `CL-24` |
| `F-144` | adopted | `CL-24` |
| `F-145` | adopted | `CL-20` |
| `F-146` | adopted | `CL-03`, `CL-63` |
| `F-147` | adopted | `CL-04` |
| `F-148` | adopted | `CL-23` |
| `F-149` | adopted | `CL-24` |
| `F-150` | adopted | `CL-30` |
