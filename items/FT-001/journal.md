# `ART-JOURNAL` FT-001

Append-only (board-core §3.3). The only fields ever updated are a Question's or Request's status and answer fields. A correction is a new entry that references the one it corrects.

---

## RQ-01: `G-INTAKE` for FT-001

| Field | Value |
|---|---|
| `id` | `RQ-01` |
| Requesting role | Agent (Claude), on the owner's instruction to draft the brief |
| Date | 2026-12-03 |
| Gate | `G-INTAKE` (requested, `BC-INB-004`) |
| Item | `FT-001` |
| To approve | That FT-001 enters the pipeline now, with the brief as completed or endorsed by you, and with its priority |
| Artifacts | `ART-BRIEF` version 1, [brief.md](brief.md) (`draft`) |
| Options | **1. `promote`**: endorse or edit the brief, set the priority, and FT-001 moves to Input; the Product manager picks it up and refinement starts. **2. Keep in TODO**: the brief needs more work; nothing starts. **3. `abandon`**: M0 is dropped, and M2 is built on unvalidated specifications. |
| Recommendation | **1. `promote`**, priority `P1` on a provisional four-level scale `P1` (highest) to `P4`, matching the bug priority bands (`BW-SEV-003`). M0 gates `M2` and nothing else is waiting. Recording the scale is the first Project Context entry of the run |
| Provisional assumptions to confirm | (a) The scale `P1` to `P4` is acceptable as the project's priority scale until the Project Context is written. (b) The owner is the human owner of every item of this project (`P-DEFAULT-OWNER`). (c) The bug item `BG-001` is created during the run as the brief describes |
| Continues meanwhile | Nothing on FT-001. `M1` can start independently |
| Blocked meanwhile | FT-001 refinement, and therefore `M2` |
| Response window | None: `G-INTAKE` has no reminder unless one is requested; this request asks for none |
| Folded decision points | none |
| Status | `answered` |
| Answer | Verbatim, from David Terranova (human owner), received in the Claude Code conversation on 2026-12-03:<br><br>"- Requesting role should be the product manager<br>- Go ahead with a P1 priority and matching the the priority bands"<br><br>Recorded as `D-01` and `D-02` |

---

## D-01: `G-INTAKE` promote, priority `P1`

| Field | Value |
|---|---|
| `id` | `D-01` |
| Date | 2026-12-03 |
| Decided by | David Terranova (human owner), in the Claude Code conversation |
| Kind | `gate` |
| Gate | `G-INTAKE`, outcome `promote` |
| Statement | FT-001 enters the pipeline with priority `P1`. The project's priority scale is `P1` (highest) to `P4`, matching the bug priority bands of `BW-SEV-003` |
| Rationale | Owner's answer to `RQ-01` |
| Artifacts and versions covered | `ART-BRIEF` version 2, [brief.md](brief.md) (version 1 content, with the authoring role corrected by `D-02`) |
| Provisional assumptions | (a) priority scale: **confirmed**, recorded in [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md). (b) the owner is the human owner of every item of this project (`P-DEFAULT-OWNER`): **not answered**, stays provisional. (c) `BG-001` is created during the run as the brief describes: **not answered**, stays provisional. (b) and (c) are listed in the next gate request (`FW-QST-005`) |
| Transition | TODO → Input (`FW-TODO-005` met) |
| Related | `RQ-01` |

---

## D-02: Correction of `RQ-01`, requesting role

| Field | Value |
|---|---|
| `id` | `D-02` |
| Date | 2026-12-03 |
| Decided by | David Terranova (human owner), in the Claude Code conversation |
| Kind | `other` |
| Statement | The requesting role of `RQ-01` is the **Product manager**, not "Agent (Claude)". The agent that drafted the brief on the owner's request acted as the Product manager, as the participants of `FW-TODO` already allow ("The Product manager helps complete `ART-BRIEF` only when the human owner asks"). `ART-BRIEF` version 2 records the Product manager as the drafting role |
| Rationale | Owner's answer to `RQ-01`. Corrects `RQ-01` without editing it (append-only journal) |
| Artifacts and versions affected | `RQ-01`; `ART-BRIEF` version 1 → 2 (header only) |
| Related | `RQ-01`, `LS-01` |

---

## LS-01: Draft without naming the acting role

| Field | Value |
|---|---|
| `id` | `LS-01` |
| Role | Product manager |
| Date | 2026-12-03 |
| Trigger | The owner corrected the requesting role of `RQ-01` (`D-02`) |
| Pattern | An agent asked to help the human with a TODO item acted without naming the role it plays, although `FW-TODO` names the Product manager for that help. The request then had no valid requesting role |
| Rule concerned | `FW-TODO` (participants); agents README, role selection at session start |
| Proposed change | None to the workflow. The Product manager's role card should open with "you help complete `ART-BRIEF` in TODO only when the human owner asks" so that a session started for that purpose knows its role. Candidate for the friction log |
| Status | `open` |

---

## Handoff: `FW-INPUT` exit (pick-up), 2026-12-03

| Field | Value |
|---|---|
| Phase | `FW-INPUT` |
| Role and instance | Product manager, manual-run session PM-1 (role declared first, as `LS-01` advises) |
| Date | 2026-12-03 |
| Reason | `exit` |
| Transition | Input → In Refinement (forward). Requested here; applied by the harness (the owner), who dates it. The Product manager does not move the item |
| Work done | Read the four sources (`AG-COMMON-001`): `ART-ITEM`; no earlier Handoff and no Question routed to the role; `ART-BRIEF` version 2; `PROJECT-CONTEXT.md`. Open Lesson for the role: `LS-01`, applied as guidance (`AG-COMMON-705`): the acting role is named in every entry. Intake check on the brief as written: `FW-TODO-001` holds (Intent, Problem, Desired outcome with six observable outcomes, Known constraints, Dependencies are all complete); `FW-TODO-002` holds (human owner David Terranova, priority `P1` on the scale of `PROJECT-CONTEXT.md`); `FW-TODO-003` holds (Dependencies: "None"); `FW-TODO-004` not applicable (the item did not arrive through `LB-01` or `LB-02`); `FW-TODO-005` holds (`D-01`, `promote` by the human owner, covers `ART-BRIEF` version 2). `AG-PM-102` met. No dependency outside Done, so no `blocked`. Claim on `FW-REF-PRODUCT` recorded in `ART-ITEM` |
| Work remaining | `FW-REF-PRODUCT` (done in the same session: see the next Handoff) |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, base commit `4f49c13`; changes uncommitted on the owner's instruction. No scratch line |
| Known issues | The entry criterion of `FW-REF-PRODUCT` "the item is in In Refinement" was not literally met when the work started: `ART-ITEM` `column` still reads Input, because the Product manager does not move the item. The session went on at the owner's instruction to run both phases. Fields left to the harness: `column`, `active sub-phases`, `labels` |
| Next action | Owner: apply Input → In Refinement and the labels derived from the claim; then read the Handoff of `FW-REF-PRODUCT` below |

Exit criteria of `FW-INPUT`:

| ID | Result | Where to check |
|---|---|---|
| `FW-INPUT-001` | met: `FW-TODO-001`, `FW-TODO-002` and `FW-TODO-003` hold at pick-up | [brief.md](brief.md) sections Intent to Dependencies; [item.md](item.md) `human owner`, `priority` |
| `FW-INPUT-002` | met: no other item is waiting in Input (the only item on the board is `FT-001`: `items/` on this branch, on `main` and on `docs/apply-decisions-2026-12-03` was listed) | `git ls-tree -r --name-only <branch>` for the three branches |
| `FW-INPUT-003` | met: the claim of the Product manager on `FW-REF-PRODUCT` is recorded | [item.md](item.md) `claims` |

---

## D-03: Skip of `FW-REF-DESIGN`

| Field | Value |
|---|---|
| `id` | `D-03` |
| Date | 2026-12-03 |
| Decided by | Product manager (manual-run session PM-1), under `AG-PM-104` |
| Kind | `other` (no core kind covers the skip of a sub-phase, `BC-TYP-002`) |
| Statement | `FW-REF-DESIGN` is skipped for `FT-001`, because the item is not user-facing (`FW-CPX-004`) |
| Rationale | `ART-PRODUCT` §8.1: the deliverables are Markdown records and specification text; no interface is created or altered (no harness code, brief "Out of scope"). The owner confirms the skip at the next human gate |
| Artifacts and versions affected | `ART-PRODUCT` version 1, [product.md](product.md) §8.1 |
| Related | `FW-REF-001` (a skip is recorded by a Decision) |

---

## Q-01: Does `FT-001` apply the adopted changes to the specifications?

| Field | Value |
|---|---|
| `id` | `Q-01` |
| Asking role | Product manager |
| Addressee | Human owner (`D-QUESTION`). Condition (a) of `FW-QST-003`: the Product manager cannot answer from the artifacts without inventing intent |
| Phase | `FW-REF-PRODUCT` |
| Date | 2026-12-03 |
| Question | At the end of the run, does `FT-001` itself edit the specifications into Draft v3, or does it deliver only the change log? |
| Context | Looked in [brief.md](brief.md) and PRD §7.1. Intent: "turn what that run reveals into the corrections of Draft v3". Known constraints: spec changes "are applied only as this item's change set, at the end". Desired outcome 3 and the M0 exit criteria of PRD §7.1 ask only for "a Draft v3 change log". The constraint says when changes may be applied; it does not say this item must apply them. The answer sets `IS-06` of [product.md](product.md) §4.1, the class triggers `L1` and `L3` (§8.2) and risk `RK-04` |
| Options | **1. Apply (recommended).** The change set of `FT-001` edits the board core, the feature and bug workflows and the agent definitions into Draft v3 at the end. The PRD, `research-workflow.md` and the research companions are listed in the change log as "outside the change set". Consequence: Draft v3 exists when `FT-001` is Done, so `M2` starts on it; the item is larger (class L stays likely) and the plan must carry an open-ended change-set increment. **2. Log only.** `FT-001` delivers the change log; applying it is a follow-up feature item created at closure. Consequence: a smaller item (class M, perhaps S) that fits the 2 to 3 day budget; Draft v3 does not exist at Done and `M2` waits for the follow-up. **3. Apply everywhere.** As 1, plus the PRD and the research files. Consequence: one consistent set of documents, but the largest change set, with files the run did not exercise |
| Recommended answer | Option 1, because the brief calls the edits "this item's change set" and PRD §7.1 makes Draft v3 the result of `M0` |
| `blocking` | no |
| Provisional assumption | Option 1 (`A-1` in [product.md](product.md) §7). If the answer differs, the Product manager corrects `ART-PRODUCT` (scope, class evaluation) before `G-SCOPE`; no other role has finished work that depends on it |
| Status | `answered` |
| Routed to instance | Not applicable in the manual run: the owner is the only human and the harness |
| Answer, answered by, answer date | Verbatim, from David Terranova (human owner), received in the Claude Code conversation on 2026-12-03:<br><br>"Q-01: keep it small, only list them and go with a follow up feature"<br><br>Option 2, **log only**. Recorded as `D-04` |

---

## Q-02: Who issues the verdict on `M2`, and on what basis?

| Field | Value |
|---|---|
| `id` | `Q-02` |
| Asking role | Product manager |
| Addressee | Human owner (`D-QUESTION`). Condition (a) of `FW-QST-003`: the issuer and the basis are intent the brief does not give |
| Phase | `FW-REF-PRODUCT` |
| Date | 2026-12-03 |
| Question | Desired outcome 6 asks for a verdict `go`, `go with changes` or `no-go`. Is it your decision on an agent's recommendation, or is it fixed by a rule you set now? |
| Context | Looked in [brief.md](brief.md) Desired outcome 6 and PRD §7.1 (checkpoint rule): neither says who issues it or by which rule. An agent never performs a human Decision (`AG-COMMON-411`), and the verdict opens `M2`. The answer sets `IS-09` and `SCN-09` of [product.md](product.md) |
| Options | **1. Owner's decision (recommended).** An agent prepares a recommendation from the friction log, the change log and the baseline; you record the verdict as a Decision (kind `other`). No numeric rule. Consequence: the criteria can check that the verdict exists, has one of the three values and lists its changes or its redo list, not that it is right. **2. Fixed rule.** You state now a rule that decides the value from the logs (for example, `no-go` when a friction point of the blocker kind has no adopted change). Consequence: QA can check the verdict against the rule, but the rule is written before any data exists |
| Recommended answer | Option 1: with no data yet, any rule would be a guess, and the verdict is a decision about your own milestone |
| `blocking` | no |
| Provisional assumption | Option 1 (`A-2`) |
| Status | `answered` |
| Routed to instance | Not applicable in the manual run |
| Answer, answered by, answer date | Verbatim, from David Terranova (human owner), received in the Claude Code conversation on 2026-12-03:<br><br>"Q-02: I act as the gate"<br><br>Option 1, **owner's decision**. Recorded as `D-04` |

---

## Q-03: Which items are the first reference items of the evaluation set?

| Field | Value |
|---|---|
| `id` | `Q-03` |
| Asking role | Product manager |
| Addressee | Human owner (`D-QUESTION`). Conditions (a) of `FW-QST-003` (two documents of the owner disagree and the Product manager cannot choose, `AG-COMMON-502`) and (b) (option 2 changes the endorsed brief) |
| Phase | `FW-REF-PRODUCT` |
| Date | 2026-12-03 |
| Question | Desired outcome 5 of the brief makes `FT-001` and `BG-001` the first reference items of the evaluation set, and PRD §7.1 `M0` says "both items kept as the first reference items". `PRD-LRN-03` says the set "starts with the two pilot items of M5". Which holds? |
| Context | Looked in [brief.md](brief.md) Desired outcome 5 (it cites `PRD-LRN-03`), `docs/prd.md` §7.1 (`M0`, `M5`) and `PRD-LRN-03`. They cannot all be true as written. The answer sets `GL-05`, `IS-08` and `SCN-08` of [product.md](product.md) |
| Options | **1. The brief holds (recommended).** `FT-001` and `BG-001` are the first reference items; the `M5` items are added later; `PRD-LRN-03` is corrected outside this item and listed in the change log as "outside the change set". Consequence: outcome 5 stays as written. **2. The PRD holds.** `FT-001` and `BG-001` are kept as candidates and enter the set at `M5`; you amend Desired outcome 5 of the brief (only you edit it). Consequence: `GL-05` and `IS-08` shrink to "kept as candidates" |
| Recommended answer | Option 1: the brief is the owner's endorsed intent (`D-01`), and `PRD-LRN-03` predates the decision that `M0` is an item (`PRD-D-14`) |
| `blocking` | no |
| Provisional assumption | Option 1 (`A-3`) |
| Status | `answered` |
| Routed to instance | Not applicable in the manual run |
| Answer, answered by, answer date | Verbatim, from David Terranova (human owner), received in the Claude Code conversation on 2026-12-03:<br><br>"Q-03: agree as well"<br><br>Option 1, **the brief holds**. Recorded as `D-04` |

---

## Handoff: `FW-REF-PRODUCT` exit, 2026-12-03

| Field | Value |
|---|---|
| Phase | `FW-REF-PRODUCT` |
| Role and instance | Product manager, manual-run session PM-1 |
| Date | 2026-12-03 |
| Reason | `exit` |
| Transition | `FW-REF-PRODUCT` → `FW-REF-CRITERIA` (forward, inside In Refinement). `FW-REF-DESIGN` is skipped (`D-03`). The Scenarios section is complete, so `FW-REF-CRITERIA` can start now and `FW-REF-TECH` MAY start (`FW-REF-PRODUCT` *Parallelism*; `FW-REF-TECH` MUST NOT exit before `G-SCOPE`). The claim on `FW-REF-PRODUCT` is released by this entry (`FW-RES-007`) |
| Work done | [product.md](product.md) version 1, `ready`: problem per user type, 6 goals, 3 non-goals, 17 scenarios (9 main, 8 error or alternative) with the six considerations of `AG-PM-002`, 10 in-scope and 7 out-of-scope entries, constraints, 6 risks, 5 assumptions, classification. `user-facing`: **no**. Provisional class: **L**, resting on `L1` and `L3`, both unknown and counted true (§8.2 shows what lowers it). Surfaces (b) and (k) unknown and counted true: preliminary, for `FW-REF-CRITERIA` to settle. Board overlap search: none found. `D-03` and `Q-01` to `Q-03` written (one batch to the human owner, all non-blocking). `ART-ITEM` updated: complexity class, `user-facing`, artifact index, links, claim |
| Work remaining | `FW-REF-CRITERIA` (Product manager, with QA for Verifiability and, if the surfaces settle as touched, the Security analyst). `FW-REF-TECH` and `FW-REF-PLAN` (Architect). `G-SCOPE` (class L): request by the Product manager once `FW-REF-CRITERIA` has exited, listing `D-03`, the three classifications, `A-1` to `A-5` and the open Questions. Not started here, as instructed |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, base commit `4f49c13`; new file `items/FT-001/product.md`; edited `items/FT-001/item.md` and `items/FT-001/journal.md`. Uncommitted on the owner's instruction. No scratch line; no process or environment started |
| Known issues | (1) Open assumptions `A-1` to `A-3` rest on `Q-01` to `Q-03`; `A-4` and `A-5` are assumptions (b) and (c) of `D-01`, which have no Question ID because they came from a Request. (2) The class and the `user-facing` call are judgement calls under `AG-PM-007`; the owner may lower the class (`D-CLASS`) and confirms the skip of `FW-REF-DESIGN` at the next gate. (3) `RK-04`: the plan for an open-ended change set. (4) Candidate defects for `BG-001`, if the owner wants one now: `PRD-LRN-03` against PRD §7.1 and brief outcome 5 (`Q-03`); the `ART-ITEM` field list of board-core §3.2 has no field for `user-facing` or `security-sensitive`, although `FW-REF-PRODUCT-003` asks for them in `ART-ITEM` (a `user-facing` row was added to [item.md](item.md) for this run). (5) Questions are open: nothing is assumed on the owner's behalf (`FW-QST-008`) |
| Next action | Owner: (a) apply the transition and labels; (b) answer `Q-01` to `Q-03` in the journal, or leave them as provisional assumptions to be confirmed at `G-SCOPE`; (c) confirm or lower the class if wished; (d) launch a Product manager session for `FW-REF-CRITERIA` |

Exit criteria of `FW-REF-PRODUCT` (checked on [product.md](product.md) as stored):

| ID | Result | Where to check |
|---|---|---|
| `FW-REF-PRODUCT-001` | met: every section required for class L is complete (Problem statement, Goals and non-goals, Scenarios, Scope, Dependencies and constraints, Risks, Assumptions, Classification) | [product.md](product.md) §1 to §8 |
| `FW-REF-PRODUCT-002` | met: each of the 10 in-scope entries names a goal; each of the 6 goals cites a part of `ART-BRIEF` | [product.md](product.md) §2, §4.1 |
| `FW-REF-PRODUCT-003` | met: `user-facing` no and class L provisional with `L1` to `L5`, `S1` to `S6`, `X1` to `X3` evaluated, recorded in both artifacts | [product.md](product.md) §8; [item.md](item.md) `complexity class`, `user-facing` |
| `FW-REF-PRODUCT-004` | met: `Q-01`, `Q-02` and `Q-03` are `open` and not blocking; no other Question exists | this journal |
| `FW-REF-PRODUCT-005` | met: the provisional assumptions of `Q-01` to `Q-03` are `A-1` to `A-3` | [product.md](product.md) §7 |
| `FW-REF-PRODUCT-006` | met: no overlapping open item found (`items/` on three branches); `ART-ITEM` links unchanged | [product.md](product.md) §8.4 |
| `FW-REF-PRODUCT-007` | met: status `ready` | [product.md](product.md) header |

Self-verification (`AG-COMMON-601`): product.md was re-read as stored; every ID it cites (`SCN`, `IS`, `OS`, `GL`, `NG`, `RK`, `A`, `Q`, `D`, `FW`, `AG`, `BC`, `PRD`) was checked to exist in this item or in the specifications. Not verified: that a later role can derive criteria from it without guessing; that is `FW-REF-CRITERIA`'s test (`AG-COMMON-606`).

---

## D-04: Answers to `Q-01`, `Q-02` and `Q-03`

| Field | Value |
|---|---|
| `id` | `D-04` |
| Date | 2026-12-03 |
| Decided by | David Terranova (human owner), in the Claude Code conversation (answers recorded verbatim in `Q-01` to `Q-03`) |
| Kind | `amendment` (the answer to `Q-01` changes the endorsed `ART-BRIEF`, condition (b) of `FW-QST-003`) |
| Statement | (1) **Log only.** `FT-001` delivers the Draft v3 change log and does not edit the specifications. Applying the change log is a follow-up feature item, `FT-002`, created at the closure of `FT-001` with the change log as its input. (2) **The `M2` verdict is the owner's Decision**, prepared by an agent's recommendation; no numeric rule. (3) **The brief holds**: `FT-001` and `BG-001` are the first reference items of the evaluation set; `PRD-LRN-03` is corrected outside this item |
| Rationale | Owner's answers. (1) keeps `FT-001` within its 2 to 3 day budget and removes the open-ended change-set increment (`RK-04`, `F-19`) |
| Artifacts and versions affected | `ART-BRIEF` version 2 → 3: the Known constraint "applied only as this item's change set, at the end" becomes "listed in the change log; applied by the follow-up item `FT-002`", and `FT-002` is added to Dependencies as a follow-up. `ART-PRODUCT` version 1 → 2: `A-1` rejected, `A-2` and `A-3` confirmed; `IS-06`, `RK-04` and the class evaluation (§8.2, triggers `L1` and `L3`) to be redone by the Product manager. Both edits are made by the Product manager on the owner's request (`D-02`) |
| Related | `Q-01`, `Q-02`, `Q-03`; `A-1`, `A-2`, `A-3` |

---

## D-05: Default human owner, and items created by agents

| Field | Value |
|---|---|
| `id` | `D-05` |
| Date | 2026-12-03 |
| Decided by | David Terranova (human owner), in the Claude Code conversation |
| Kind | `other` (the confirmation of a provisional assumption carried from a Request; no core kind covers it, `BC-TYP-002`) |
| Statement | Verbatim: "I remain the default owner of every items. if smaller ones get created along the way they are owned by the agent creating them". Assumption (b) of `D-01` (`A-4` of `ART-PRODUCT`) is **confirmed**: `P-DEFAULT-OWNER` is David Terranova, recorded in [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md) |
| How the harness applies the second sentence under the frozen rules | Draft v2 requires the `human owner` of every item to be one named human (board-core §3.2, `BC-TYP-004`), and every gate needs that human. During the run, an item created by an agent therefore keeps David Terranova in `human owner`, and records the creating role and instance in its `links` field as the role that drives it. The owner's intent is a candidate change for Draft v3: friction point `F-24` |
| Rationale | Owner's answer. Rules are frozen during the run (`ART-BRIEF`, Known constraints) |
| Artifacts and versions affected | `PROJECT-CONTEXT.md` (`P-DEFAULT-OWNER`); `ART-PRODUCT` `A-4` |
| Related | `RQ-01`, `D-01` assumption (b); assumption (c) (`A-5`, creation of `BG-001`) was not answered and stays provisional until `G-SCOPE` |

---

## D-06: Draft v2 merged into the trunk

| Field | Value |
|---|---|
| `id` | `D-06` |
| Date | 2026-12-03 |
| Decided by | David Terranova (human owner), in the Claude Code conversation: "merge draft v2 into main" |
| Kind | `other` (a change to the trunk outside any item) |
| Statement | `main` is fast-forwarded from `e516894` to `a426821` (Draft v2, the end of `docs/apply-decisions-2026-12-03`). Local only: the repository has no remote |
| Rationale | `FT-001` runs under Draft v2 (`ART-ITEM` `harness version`), so Draft v2 is the real baseline. With it on the trunk, a defect found in the specifications meets the defect test of `BW-GEN-002` and can become `BG-001` (`F-23` resolved) |
| Artifacts and versions affected | None of this item. `ART-ITEM` `harness version` unchanged (Draft v2, `a426821`) |
| Related | `F-23`; `A-5` |

---

## LS-02: Recommended the larger scope option against a stated budget

| Field | Value |
|---|---|
| `id` | `LS-02` |
| Role | Product manager (recorded by manual-run session PM-2, before resuming the work, `AG-COMMON-702`) |
| Date | 2026-12-03 |
| Trigger | `A-1` of `FT-001` was rejected: the owner answered `Q-01` with option 2, log only (`D-04`). The Product manager (PM-1) had recommended option 1 and assumed it |
| Pattern | When two options of a scope Question differ in size and the brief states a small budget, the recommended option and the provisional assumption were the larger one, which added an open-ended deliverable (a change set discovered during the run) to an item that the brief sizes at 2 to 3 days. The smaller option, with the larger deliverable as a follow-up item, was the one the human chose |
| Rule concerned | `AG-PM-009` (smallest working scope first), `AG-COMMON-103` (recommended option first) |
| Proposed change | Modify the Product manager's role file or `AG-PM-009`: when the options of a Question differ in size and `ART-BRIEF` states a budget, recommend the option that fits the budget and propose the rest as a follow-up item. Candidate for the friction log; not applied (rules frozen) |
| Status | `open` |

---

## Q-05: What is the threshold of the budget checkpoint?

| Field | Value |
|---|---|
| `id` | `Q-05` |
| Asking role | Product manager |
| Addressee | Human owner (`D-QUESTION`). Condition (a) of `FW-QST-003`: the Product manager cannot answer from the artifacts without choosing a number the brief does not give (`AG-PM-006`) |
| Phase | `FW-REF-CRITERIA` (the threshold is the pass condition of `SC-F-15` in [criteria.md](criteria.md); it also sits in [product.md](product.md) §5 Budget, assumption `A-6`) |
| Date | 2026-12-03 |
| Question | The brief says "About 2 to 3 days of owner time. Above 1.5 times that, the checkpoint rule applies: stop and re-plan". At how many days of owner time does the run stop? |
| Context | Looked in [brief.md](brief.md) Known constraints (Budget) and PRD §7.1 (checkpoint rule): the estimate is a range, so "1.5 times that" has three readings. `PM-1` recorded 4.5 days as "chosen" in `ART-PRODUCT` version 1; a threshold in a criterion that `G-SCOPE` approves is a Question (`FW-QST-001` (a)). `D-04` (1) removed the specification edits, which makes the 2 to 3 day estimate more likely to hold |
| Options | **1. 4.5 days (recommended)**: 1.5 times the upper bound of the estimate. Consequence: the run stops latest; the checkpoint is a real overrun signal. **2. 3 days**: 1.5 times the lower bound (2 days), or the upper bound itself. Consequence: the run stops earlier, and may stop on an estimate that was within its own range. **3. Another number you state** |
| Recommended answer | Option 1, because the estimate's upper bound is the figure the brief calls "that" and a range's overrun is measured from its top |
| `blocking` | no |
| Provisional assumption | Option 1 (`A-6` in [product.md](product.md) §7). If the answer differs, the Product manager changes the pass condition of `SC-F-15` before `G-SCOPE`; no other criterion depends on it |
| Status | `answered` |
| Routed to instance | Not applicable in the manual run: the owner is the only human and the harness |
| Answer, answered by, answer date | Verbatim, from David Terranova (human owner), received in the Claude Code conversation on 2026-12-03:<br><br>"follow what you suggest and promote it as P3"<br><br>Option 1, **4.5 days** of owner time, as recommended to the owner in the same conversation. `A-6` confirmed. Recorded in `D-07` |

---

## Q-06: Where is "first reference item of the evaluation set" recorded?

| Field | Value |
|---|---|
| `id` | `Q-06` |
| Asking role | Product manager |
| Addressee | Human owner (`D-QUESTION`). Condition (a) of `FW-QST-003`: no document names the record, and choosing one is intent (`AG-PM-001`) |
| Phase | `FW-REF-CRITERIA` (the check of `SC-F-21` in [criteria.md](criteria.md); scenario `SCN-08` of [product.md](product.md)) |
| Date | 2026-12-03 |
| Question | `D-04` (3) makes `FT-001` and `BG-001` the first reference items of the evaluation set. The evaluation set has no file or format yet. Where does the run record that the two items belong to it? |
| Context | Looked in [brief.md](brief.md) Desired outcome 5, `docs/prd.md` `PRD-LRN-02`, `PRD-LRN-03`, `PRD-Q-06` (the replay tool is `M6`) and board-core `BC-VER-004`: none says where membership is stored. The answer sets the pass condition of `SC-F-21` and `IS-08` |
| Options | **1. In each item's `ART-CLOSURE` (recommended)**: the Outcome summary names the item as a reference item of the evaluation set with its resolution. Consequence: no new kind of file; `M6` can collect the closures later. **2. A new file `items/EVALUATION-SET.md`** listing both items with their outcomes. Consequence: one place for a replay tool to read, but a record kind that no specification defines, to be created by this item |
| Recommended answer | Option 1: it needs no invention beyond the closure records the workflow already requires |
| `blocking` | no |
| Provisional assumption | Option 1 (`A-7` in [product.md](product.md) §7). If the answer differs, the Product manager changes `SC-F-21` and `IS-08` before `G-SCOPE` |
| Status | `answered` |
| Routed to instance | Not applicable in the manual run |
| Answer, answered by, answer date | Verbatim, from David Terranova (human owner), received in the Claude Code conversation on 2026-12-03:<br><br>"follow what you suggest and promote it as P3"<br><br>Option 1, **in each item's `ART-CLOSURE`** (Outcome summary), as recommended. `A-7` confirmed. Recorded in `D-07` |

---

## RQ-02: `D-CLASS` for FT-001: lower the class from L to M?

| Field | Value |
|---|---|
| `id` | `RQ-02` |
| Requesting role | Product manager (manual-run session PM-2) |
| Date | 2026-12-03 |
| Gate or decision point | `D-CLASS` (`FW-CPX-003`, `AG-PM-105`: only the human owner lowers a class) |
| Item | `FT-001` |
| To approve or decide | Whether the complexity class of `FT-001` is lowered from **L** (provisional, of record) to **M**, which is the class the Product manager evaluates after `D-04`; and, if you lower it, whether `G-SCOPE` is still held or waived (`FW-CPX-005`) |
| Artifacts | [product.md](product.md) version 2 §8.2 (the evaluation of `L1` to `L5`, `S1` to `S6`, `X1` to `X3`, with evidence); [item.md](item.md) `complexity class`; [brief.md](brief.md) version 3; `D-04` |
| Options | **1. Lower to M, hold `G-SCOPE` (recommended).** Consequence: the second-Architect plan review (`FW-REF-PLAN-104`) is optional instead of required; role settings follow the M column from the next claim (`AG-COMMON-801`); `G-SCOPE` and `G-PLAN` stay. **2. Keep L.** Consequence: the plan review of `ART-RFC` and `ART-PLAN` by a second Architect instance is required before `G-PLAN`, and the L column applies; this exercises a path of the workflow that the evaluation says the item's size does not need, and adds session cost to a 2 to 3 day item. **3. Lower to M and waive `G-SCOPE`.** Consequence: one gate fewer (`G-PLAN` then covers what `G-SCOPE` would have approved); the run would not exercise `G-SCOPE`, a gate it is meant to test |
| Recommendation | **1.** The two triggers that made the class L were unknown values counted true (`L1`, `L3`); both are false once `D-04` removed the specification edits. Whether to keep L in order to exercise more of the workflow is a purpose the brief does not state, so it is your call, not a reason the Product manager can give |
| Provisional assumptions to confirm | `A-5` (`BG-001` is created during the run as the brief describes; unanswered). `A-6` (budget threshold 4.5 days, `Q-05`) and `A-7` (evaluation-set statement in each `ART-CLOSURE`, `Q-06`) are open Questions; answer them in the same response if convenient. `A-1` to `A-4` are settled (`D-04`, `D-05`) |
| Continues meanwhile | `FW-REF-CRITERIA` (the class does not change what it requires), the QA confirmation of verifiability (`Q-04`) and `FW-REF-TECH` on drafts (`FW-REF-TECH` MAY start once `ART-PRODUCT` is `ready`) |
| Blocked meanwhile | Nothing. The class of record stays L until you decide. The `G-SCOPE` Request, when it is written, states the class as it then stands |
| Response window | Project default (`P-GATE-WINDOW`, 2 working days) |
| Decision points folded into it | None |
| Status | `answered` |
| Answer | Verbatim, from David Terranova (human owner), received in the Claude Code conversation on 2026-12-03:<br><br>"follow what you suggest and promote it as P3"<br><br>Option 1, **lower to M and hold `G-SCOPE`**, as recommended. Recorded as `D-07` |

---

## Handoff: `FW-REF-PRODUCT` re-exit after `D-04`, 2026-12-03

| Field | Value |
|---|---|
| Phase | `FW-REF-PRODUCT` (re-entry: a rejected assumption sends the item back to the sub-phase that relied on it, `FW-QST-005`; no `LB` ID of the register names this case) |
| Role and instance | Product manager, manual-run session PM-2 (role declared first; open Lesson `LS-01` applied as guidance, `LS-02` recorded before resuming the work, `AG-COMMON-702`) |
| Date | 2026-12-03 |
| Reason | `exit` |
| Transition | `FW-REF-PRODUCT` → `FW-REF-CRITERIA` (forward, inside In Refinement). The claim on `FW-REF-PRODUCT` is released by this entry (`FW-RES-007`). `FW-REF-DESIGN` stays skipped (`D-03`) |
| Work done | Read the four sources (`AG-COMMON-001`); processed the answers to `Q-01` to `Q-03` and `D-05` (`FW-QST-006`, `FW-QST-007`). `ART-BRIEF` amended to version 3 as `D-04` states: the Known constraint on specification changes and the Dependencies (follow-up `FT-002`); header updated; no other section changed (done on the owner's request recorded in `D-04`, although `AG-PM-102` and `FW-REF-PRODUCT-103` forbid the Product manager to edit the brief: see Known issues). `ART-PRODUCT` amended to version 2: `A-1` rejected, `A-2` to `A-4` confirmed, `A-5` stays, `A-6` and `A-7` added (`Q-05`, `Q-06`); `IS-06` withdrawn, `IS-11`, `OS-08`, `NG-04`, `SCN-18`, `RK-07` added; `GL-03`, `GL-05`, `GL-06`, `SCN-06`, `SCN-08`, `SCN-09`, `SCN-14`, `OS-03`, `OS-06`, `RK-03`, `RK-04`, `RK-06` and §5 updated; §8 re-evaluated. Class evaluated **M** (`L1` and `L3` false once no specification is edited; `S1` and `S3` unknown, counted false). The evaluation is lower than the class of record L, so it is not applied: `RQ-02` asks the owner for `D-CLASS`. `ART-ITEM` updated: complexity class, claims, artifact index, open gate, links |
| Work remaining | `FW-REF-CRITERIA` (same session, next Handoff). `FW-REF-TECH` MAY start now (`ART-PRODUCT` is `ready`) and MUST NOT exit before `G-SCOPE` |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, base commit `49a3478`; edited `items/FT-001/brief.md`, `product.md`, `item.md`, `journal.md`; uncommitted on the owner's instruction. No scratch line; no process or environment started |
| Known issues | (1) `ART-BRIEF` was edited by the Product manager although `AG-PM-102`, `FW-REF-PRODUCT-103` and `AG-COMMON-410` forbid it; `D-02` covers the drafting in TODO (`FW-TODO`), and `D-04` states the edit as the Product manager's, on the owner's request. Done as the Decision says; the owner is the artifact's owner. (2) The class of record (L) and the evaluation (M) differ until `RQ-02` is answered. (3) `Q-05` and `Q-06` are new Questions that `PM-1` did not raise (a threshold and a location that no document gives). (4) `BG-001`: a directory exists in the working tree; not read, per the run's instruction; `A-5` is still unanswered |
| Next action | Same session continues with `FW-REF-CRITERIA`. Owner: answer `Q-05`, `Q-06` and `RQ-02` when convenient (all non-blocking) |

Exit criteria of `FW-REF-PRODUCT` (checked on [product.md](product.md) version 2 as stored):

| ID | Result | Where to check |
|---|---|---|
| `FW-REF-PRODUCT-001` | met: every section required for the class (L, M) is complete: Problem statement, Goals and non-goals, Scenarios, Scope, Dependencies and constraints, Risks, Assumptions, Classification | [product.md](product.md) §1 to §8 |
| `FW-REF-PRODUCT-002` | met: each of the 11 in-scope entries names a goal (`IS-06`, withdrawn, keeps `GL-03`); each of the 6 goals cites a part of `ART-BRIEF` | [product.md](product.md) §2, §4.1 |
| `FW-REF-PRODUCT-003` | met: `user-facing` no; class evaluated M with `L1` to `L5`, `S1` to `S6`, `X1` to `X3` evaluated, the class of record L pending `D-CLASS`; recorded in both artifacts | [product.md](product.md) §8; [item.md](item.md) `complexity class`, `user-facing` |
| `FW-REF-PRODUCT-004` | met: no Question about `ART-PRODUCT` is both `open` and `blocking` (`Q-05`, `Q-06` are open and not blocking; `Q-04` is about `ART-CRITERIA`) | this journal |
| `FW-REF-PRODUCT-005` | met: the provisional assumptions of `Q-05` and `Q-06` are `A-6` and `A-7` | [product.md](product.md) §7 |
| `FW-REF-PRODUCT-006` | met: no overlapping open item found; `items/` re-listed, the only other entry is `BG-001`, a related item (content not read); `ART-ITEM` links name `FT-002` as follow-up | [product.md](product.md) §8.4; [item.md](item.md) `links` |
| `FW-REF-PRODUCT-007` | met: status `ready` | [product.md](product.md) header |

Self-verification (`AG-COMMON-601`): `product.md` was re-read as stored; every ID it cites (`SCN`, `IS`, `OS`, `GL`, `NG`, `RK`, `A`, `Q`, `D`, `RQ`, `F`, `SC-N`) was checked by a script to resolve in the item's files (`SC-N-01` and `SC-N-02` are defined in [criteria.md](criteria.md)). Not verified: that the estimate of 250 to 450 changed lines is right (it is an estimate; the Architect re-evaluates, `FW-CPX-002`).

---

## Q-04: Confirm the verifiability of every `active` criterion of `ART-CRITERIA` version 1

| Field | Value |
|---|---|
| `id` | `Q-04` |
| Asking role | Product manager |
| Addressee | QA (`FW-QST-003`: evidence and verifiability go to QA; `FW-REF-CRITERIA-004`) |
| Phase | `FW-REF-CRITERIA` |
| Date | 2026-12-03 |
| Question | For each of the 30 `active` criteria of [criteria.md](criteria.md) version 1 (`SC-F-01` to `SC-F-25`, `SC-N-01` to `SC-N-05`), can you write the verification steps from the criterion alone, with the method it names? Write the Verifiability field (`confirmed` with the date) or object |
| Context | `ART-CRITERIA` version 1 is `draft`; the Verifiability field is written by QA only (`FW-ART-004`). The item builds no software: every method is `inspection` or `command` on records and git history. Looked in [product.md](product.md) version 2 (scenarios, `A-6`, `A-7`), [brief.md](brief.md) version 3, the journal and the friction log. Points the Product manager doubts, for you to test first: `SC-F-02` (whether the git history of `item.md` shows each column change), `SC-F-04` and `SC-F-06` (matching a Question or Handoff to a friction entry by rule ID), `SC-F-13` (the "area" is defined as a file of `docs/workflows/`, `docs/agents/` or `docs/prd.md`), `SC-F-18` (a condition that may never occur), `SC-N-05` (a checklist over every cited ID). Commands of `SC-F-14`, `SC-N-01`, `SC-N-02` and `SC-N-04` were run once by the Product manager on the current tree and printed nothing, as expected; that is not verification (`AG-COMMON-606`) |
| Options | **1. Confirm all and name each objection by criterion ID, section and proposed wording (recommended).** Consequence: a criterion with an objection is reworded by the Product manager before `FW-REF-CRITERIA` can exit. **2. Return the whole set as not verifiable** with a reason. Consequence: the Product manager re-enters `FW-REF-PRODUCT` (`LB-04`) if a scenario cannot be expressed as a verifiable criterion |
| Recommended answer | Option 1, because every criterion names a method and a pass condition that is a count, a command output or a field value |
| `blocking` | yes: `FW-REF-CRITERIA` cannot exit without it (`FW-REF-CRITERIA-004`, `FW-REF-CRITERIA-007`). The Product manager continues nothing else in this phase (`FW-QST-004`) |
| Provisional assumption | none (blocking) |
| Status | `answered` |
| Routed to instance | Not applicable in the manual run: the owner launches a QA session for `FW-REF-CRITERIA` |
| Answer, answered by, answer date | **Answered by QA, manual-run session QA-2, 2026-12-03.** (1) **Option chosen: 1** (confirm what can be confirmed, object by criterion ID with a proposed wording), because 19 of the 30 criteria pass the test of `AG-QA-001` and 11 do not. (2) **Version reviewed:** `ART-CRITERIA` version 1 (`draft`), read against `ART-PRODUCT` version 2, `ART-BRIEF` version 3, `friction-log.md`, `metrics.md`, `PROJECT-CONTEXT.md` and the git history of the branch at `a3248c7`. (3) **Result:** **19 confirmed**: `SC-F-02`, `SC-F-03`, `SC-F-05`, `SC-F-09`, `SC-F-10`, `SC-F-11`, `SC-F-12`, `SC-F-13`, `SC-F-14`, `SC-F-16`, `SC-F-19`, `SC-F-20`, `SC-F-21`, `SC-F-22`, `SC-F-24`, `SC-N-01`, `SC-N-02`, `SC-N-04`, `SC-N-05`. **11 objections**: `SC-F-01`, `SC-F-04`, `SC-F-06`, `SC-F-07`, `SC-F-08`, `SC-F-15`, `SC-F-17`, `SC-F-18`, `SC-F-23`, `SC-F-25`, `SC-N-03`. For the 19 confirmed criteria there is **no objection**. (4) **Where written:** the Verifiability field of every row of [criteria.md](criteria.md) (the date, or the objection and a pointer to the numbered objection below). The procedure for each confirmed criterion and each objection with its proposed wording follow in "Answer (continued)" below, as part of this answer. (5) **Effect on my artifacts:** the Verifiability field of `ART-CRITERIA` version 1 only; no other field or file of the item changed. (6) **What the Product manager does now:** reword the 11 criteria (the proposed wordings are ready to use), then ask QA again for those 11 rows only, as one new Question (a reworded criterion needs a new confirmation: `AG-QA-001`); `FW-REF-CRITERIA-004` stays not met until then. `A-6` (4.5 days, `Q-05`) and `A-7` (statement in each closure, `Q-06`) were **taken as written**: the objection to `SC-F-15` does not depend on the threshold, and `SC-F-21` is confirmed on `A-7` as written; if the owner answers `Q-06` with option 2, `SC-F-21` changes and is confirmed again. (7) **Dry runs:** read-only, to check that the commands are well-formed, not a verification of any criterion (`AG-COMMON-606`): `SC-F-14`, `SC-F-25` (as written), `SC-N-01`, `SC-N-02`, `SC-N-04` printed nothing on `a3248c7`. |

**Answer (continued): procedures and objections** (part of the Answer field above; it does not fit in a table cell).

*Common environment of every confirmed criterion* (`AG-QA-001`): a shell with `git` and `grep` at the repository root, on the head revision of `feat/FT-001-m0-paper-prototype` once every record of the item is committed; the data are the files each row names. Before any check the revision is recorded (`AG-QA-003`). Every result gets the capture of `AG-QA-004` (command, output, revision). The deciding observation is the pass condition as written (`AG-QA-008`).

| Criterion | Method | Steps in outline (data beyond the common environment) | Observation that decides `met` |
|---|---|---|---|
| `SC-F-02` | `inspection` + git | Run `git log -p --format='%h %ad' --date=short -- items/FT-001/item.md` and keep each hunk that changes the `column` row (also `git diff HEAD` for uncommitted ones); for each change find in `journal.md` a Handoff or Decision naming the same from-column and to-column, the actor and a date. Granularity is the commit: two transitions in one commit show as one change | 0 changes without such an entry |
| `SC-F-03` | `inspection` | In both journals list Requests with status `answered`; per Request check: Answer field holds quoted words, the human's name and the channel; a Decision cites the `RQ` ID; for kind `gate`, the Decision lists each artifact with its version | 0 failures of the four points. Note, not an objection: answers to Questions addressed to the owner (`D-QUESTION`) are outside this pass condition, though the statement says "decision point" |
| `SC-F-05` | `inspection` | Read each `F-nn` row of `friction-log.md`; check the four columns; a blank or a bare "—" counts as empty (literal reading); an unknown cost must read "not known" with its reason | 0 entries with an empty column. Heads-up: on `a3248c7` many `Cost` cells read "—" and would fail if unchanged |
| `SC-F-09` | `command` + `inspection` | Run the three commands as written. Creation date of `BG-001` = date of the commit that added `items/BG-001/item.md` (`git log --diff-filter=A --format=%ad --date=short -- items/BG-001/item.md`; `item.md` has no creation field); date of `G-PLAN` = the Decision of kind `gate`, gate `G-PLAN`, in `journal.md`. Same day counts as "not later" | Commands succeed, counts at least 1, creation date not later than the `G-PLAN` date |
| `SC-F-10` | `inspection` | Read `items/BG-001/item.md`: `column`; `resolution` against the six bug values of `BC-TYP-002` and a date. Read `closure.md` against the "complete when" column of each section of board-core §3.4 (Release only when `released`) | `column` Done, valid dated `resolution`, every section complete |
| `SC-F-11` | `inspection` | As `SC-F-10` on `item.md` and `closure.md` of `FT-001`, values `released` or `abandoned` | Same |
| `SC-F-12` | `inspection` | List the Decisions of `journal.md` decided by the owner whose Statement adopts friction entries (an `F-nn` named, or "all"); for each adopted `F-nn` find it in `change-log.md` with at least one ID of prefix `BC-`, `FW-`, `BW-`, `AG-` or `PRD-` | 0 adopted entries missing. Note: a change that touches only `LB-`, `AGF-` or similar IDs would count as missing under the listed prefixes |
| `SC-F-13` | `command` + `inspection` | Run `ls docs/workflows docs/agents docs/prd.md`; ignore the directory header lines; search each file name in `change-log.md`; the line must carry a change or "no change" with a reason | 0 files missing. Note: `docs/tooling/` is outside the area list as written |
| `SC-F-14` | `command` | Run `git diff --stat a426821 feat/FT-001-m0-paper-prototype -- docs/workflows docs/agents` | No output |
| `SC-F-16` | `inspection` | `git log -p --format='%h %ad %s' -- PROJECT-CONTEXT.md`; "during the run" = commits of the branch; an entry = a `##` section or a table row added; check each cites an owner Decision ID and that `friction-log.md` names the missing entry | 0 entries without both |
| `SC-F-19` | `inspection` | Per item (`FT-001`, `BG-001`) check the seven measures (elapsed time and owner time are two measures): a value, identifiable to the item by a row naming it or a session whose phases belong to it; "not known" plus reason accepted for cost only | 14 of 14 |
| `SC-F-20` | `inspection` | For each of the seven measures locate its row or table header in `metrics.md` and search for "manual" (`grep -ci manual` for the count) | 0 measures without the word. Heads-up: absent on `a3248c7` |
| `SC-F-21` | `inspection` | In the Outcome summary of each closure search "reference item", "evaluation set" and the resolution value taken from that item's `item.md`; `A-7` as written | 2 of 2 |
| `SC-F-22` | `inspection` | Find the Decision of kind `other` decided by "David Terranova (human owner)"; read the verdict as a whole phrase (`go with changes` and `no-go` are not `go`); for `go with changes` each change is identified by its friction ID or heading and present in `change-log.md`; for `no-go` the list of what to redo | Exactly one value, plus the listed conditions |
| `SC-F-24` | `command` + `inspection` | Run the three commands; read `column` of `items/FT-002/item.md`; read Follow-ups of `items/FT-001/closure.md` | Commands succeed, `column` TODO, `FT-002` named |
| `SC-N-01` | `command` | Run the command as written; if anything is printed, re-run with `-l` instead of `-n` before copying output, so that no secret value enters a record (`AG-COMMON-408`) | No output, exit status 1 |
| `SC-N-02` | `command` | Run the command as written | No output, exit status 1 |
| `SC-N-04` | `command` | Run the pipeline for both journals. Only committed history is seen: an edit to an earlier entry is invisible until committed | No output |
| `SC-N-05` | `inspection` + script | Extract, from `product.md`, `criteria.md` and the closure(s) of status `ready` or `approved`, every ID of the listed kinds, anchored so that it is not part of a longer ID (`PRD-Q-06` is not `Q-06`); for each, find a heading or a row defining it in the item's files. A workflow ID such as `A-15` cited without a definition in the item counts as undefined (literal reading) | 0 IDs without a definition |

**Objections** (`AG-COMMON-204`: section, problem, proposed change). A proposed pass condition replaces the one in `ART-CRITERIA` §1 or §2; the statement, source and priority are unchanged.

| No. | Criterion | Problem | Proposed wording |
|---|---|---|---|
| O-1 | `SC-F-01`, pass condition | The condition checks only the Handoffs that exist, so it is met when none exists (0 entries with an empty field), while the statement requires a Handoff for each ended session | "Every Handoff entry of `journal.md` has all checklist fields non-empty, and every session of the sessions table of `metrics.md` that held a claim on `FT-001` is named in the Role and instance field of at least one Handoff: 0 empty fields, 0 sessions without a Handoff." (A consultation session such as QA-2 holds no claim and writes no Handoff under `AG-COMMON-301`.) |
| O-2 | `SC-F-04`, pass condition and method | "Matched" is undefined. A Question has no instance field and `F-01` to `F-23` carry no session ID, so two instances (PM-1, PM-2, same role, same day) cannot be told apart. A session with a compound outcome ("`exit` (product), `interruption` (criteria)") is also unclear | "Every session of the sessions table whose outcome, or a part of it, is not `exit` is matched by at least one of: an `interruption` Handoff whose Role and instance field names that session; a Question or a friction entry whose text names that session ID (form `(PM-2)`). The matching entry cites a rule ID: 0 unmatched sessions." |
| O-3 | `SC-F-06`, method and pass condition | "Cited as a gap" needs a judgement of what the author meant, which `FW-REF-CRITERIA-102` forbids in a pass condition | "Every rule ID (exact string, prefix `BC-`, `FW-`, `BW-`, `AG-` or `PRD-`) that appears in the `Known issues` field of an `interruption` Handoff, or in the Context field of a Question whose Question or Context field contains one of the words `missing`, `ambiguous`, `contradict`, `tension` or `no rule`, appears in the `Where` column of at least one friction entry: 0 missing." |
| O-4 | `SC-F-07`, statement scope and pass condition | "Such Handoff" (a stop for a missing tool, permission or environment) is a judgement, and nothing links a Handoff to a row of `metrics.md`. The only `interruption` so far (PM-2) is a wait on a Question, not a missing means | "Every Handoff of reason `interruption` of both journals states the block in its Reason field (the missing tool, permission or environment, or the ID of the blocking Question), and the session named in its Role and instance field has a `Cause` of `item`, `harness` or `environment` in `metrics.md`: 0 failures." |
| O-5 | `SC-F-08`, method and pass condition | "Raised under `FW-RES-005`" cannot be read from a Question; the method, "Questions addressed to the role that wrote a Handoff", matches almost every Question | "Every Question of both journals whose text cites `FW-RES-005` has at least one friction entry whose `Where` column cites `FW-RES-005`: 0 missing." |
| O-6 | `SC-F-15`, method and pass condition | (a) `metrics.md` has no owner-time column and no dated owner-time record, so neither the total nor the day it passed 4.5 can be read; (b) "day" has no unit (PRD §7.1 says "working days for one person", with no hours); (c) the second alternative requires a Decision "dated before the day the total passed 4.5 days", which cannot be, since the stop is a response to the crossing; the statement says "before further phase work", which the condition does not test | "`metrics.md` records owner time per working day, and states the hours of a working day. Either the total owner time of `FT-001` at Done is at most 4.5 days, or a Decision of kind `other` naming the stop and the re-plan appears in `journal.md` after the entry of the day on which the cumulative total first exceeded 4.5 days and before any Handoff of a later phase (journal order)." The number is `A-6`; a different answer to `Q-05` changes only the number |
| O-7 | `SC-F-17`, method and pass condition | "Journal entries that name an `LB` ID" counts any mention (`Q-04` names `LB-04` inside an option), not a round; the rework table of `metrics.md` has no `LB` column; the only rework round recorded (`ART-PRODUCT` v1 to v2) has no `LB` ID (`F-35`) | "For each `LB` ID in the Transition field of a Handoff of reason `loop-back`, the number of such Handoffs equals the rounds the rework table of `metrics.md` records for that ID; every row of the table names an `LB` ID or the word `none` and cites the Handoff or Decision it counts: 0 differences, 0 unsupported rows." |
| O-8 | `SC-F-18`, pass condition | "Dated before" cannot order entries of one day (every date of the run is day-level); the round count has the undefined key of `SC-F-17` | "For each `LB` ID counted as in `SC-F-17`, either fewer than 4 Handoffs of reason `loop-back` name it, or the fourth appears in `journal.md` after an answered Request for `D-DISPUTE` (journal order, which is append-only)." |
| O-9 | `SC-F-23`, pass condition | "Dated earlier than the verdict Decision" cannot be decided for entries of the same day; the pass condition also tests that the entry "names" a value, not that it recommends one | "At least one entry by an agent role appears in `journal.md` before the verdict Decision (journal order), names one of the three values as its recommendation, and cites `friction-log.md`, `change-log.md` and `metrics.md` by file name." (If "recommends" must stay a mechanical test, keep "names".) |
| O-10 | `SC-F-25`, method | `git branch --contains <tip>` tests only the tip: if an earlier commit of the item reached the trunk, the tip is still on no other branch and the check passes. A later branch based on the feature branch (`FT-002`) would fail it wrongly. The trunk name is in no Project Context entry | "`git branch --list --contains 1172124 main` prints nothing (`1172124` is the first commit of the item; any later commit on `main` brings it along; `main` is the trunk)." |
| O-11 | `SC-N-03`, inspected set | `change-log.md` is inside the set ("every `.md` under `items/FT-001/` and `items/BG-001/` except four") but has no catalogue name (`F-39`), so "carries the catalogue name" cannot be checked for it | Either add `change-log.md` to the excluded files, or state the name its header must carry (for example "Draft v3 change log") and leave the set as is. |

**Observations that are not objections** (for the Product manager): the prose of [criteria.md](criteria.md) ("Verifiability: pending QA (`Q-04`) for every row", header Status) is stale now and is yours to update; I did not touch it (`FW-ART-004`). The rule-ID prefix lists of `SC-F-06`, `SC-F-12` do not cover `LB-`, `D-`, `AGF-`, `HO-`.

---

## Handoff: `FW-REF-CRITERIA` interruption, 2026-12-03

| Field | Value |
|---|---|
| Phase | `FW-REF-CRITERIA` |
| Role and instance | Product manager, manual-run session PM-2. Claim on `FW-REF-CRITERIA` recorded in `ART-ITEM` `claims` at the start of the work (the journal has no claim entry type: `FW-RES-002` puts it in `ART-ITEM`), released by this entry (`FW-RES-007`) |
| Date | 2026-12-03 |
| Reason | `interruption` (a blocking Question to QA is open, `Q-04`; no work that does not depend on it remains, `FW-QST-004`, `AG-COMMON-105`) |
| Transition | none |
| Work done | [criteria.md](criteria.md) version 1, status `draft`: 25 functional criteria (`SC-F-01` to `SC-F-25`) covering all 18 scenarios and the Git constraint of the brief; 5 non-functional criteria in four categories and six categories marked "not applicable" with a reason; classification `security-sensitive` **no** with all twelve surfaces evaluated; 17 `must`, 13 `should`. Each criterion has a source, a priority, one method (`inspection` or `command`) and a pass condition with a count or an expected output. Four `command` criteria were run once and printed nothing. Open Questions raised: `Q-04` (QA, blocking), `Q-05` and `Q-06` (owner, non-blocking; `A-6` and `A-7`). `RQ-02` (`D-CLASS`) written in the same session. The Security analyst was not asked: the item is not security-sensitive, and `FW-REF-CRITERIA-005` asks for a Question only when it is |
| Work remaining | (1) QA writes the Verifiability field of every criterion, or objects (`Q-04`). (2) The Product manager resolves every objection, re-reads the artifact as stored, sets `ready` and writes the exit Handoff. (3) Then, and only then, the `G-SCOPE` Request (not written: see the table below) |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, base commit `49a3478`; new file `items/FT-001/criteria.md`; edited `items/FT-001/brief.md`, `product.md`, `item.md`, `journal.md`; uncommitted on the owner's instruction. No scratch line; no process or environment started. `items/BG-001/` was not touched |
| Known issues | (1) `G-SCOPE` cannot be requested yet (table below). (2) `Q-05` and `Q-06` assumptions sit in the criteria (`SC-F-15`, `SC-F-21`): if answered differently, those two criteria change before `G-SCOPE`. (3) `SC-F-13`, `SC-F-24` and the baseline location use paths chosen by the Product manager (`items/FT-001/change-log.md`, `closure.md`, `metrics.md`) because the catalogue names no artifact for them; stated in the "Reading guide" of the criteria. (4) The `labels`, `column` and `active sub-phases` fields of `ART-ITEM` are the harness's: `active sub-phases` still reads "FW-REF-CRITERIA ready to be claimed" |
| Next action | Owner: (a) launch a QA session for `Q-04` (role file `docs/agents/qa.md`, phase `FW-REF-CRITERIA`, procedure A); (b) answer `Q-05`, `Q-06` and `RQ-02` (non-blocking; `RQ-02` is the `D-CLASS` decision); (c) after QA, launch a Product manager session to finish `FW-REF-CRITERIA` and write the `G-SCOPE` Request; (d) `FW-REF-TECH` MAY start in parallel (Architect) |

Exit criteria of `FW-REF-CRITERIA` (checked on [criteria.md](criteria.md) version 1 as stored):

| ID | Result | Where to check |
|---|---|---|
| `FW-REF-CRITERIA-001` | **not met**: every section and every field is complete except the Verifiability field, which only QA writes (all 30 rows read "pending QA") | [criteria.md](criteria.md) §1, §2 |
| `FW-REF-CRITERIA-002` | met: all 18 in-scope scenarios (`SCN-01` to `SCN-18`) are referenced by at least one `SC-F` (script check on the table: 0 uncovered); every criterion has a source | [criteria.md](criteria.md) §4 |
| `FW-REF-CRITERIA-003` | met: 10 of 10 categories have a criterion or "not applicable" with a reason (security and privacy, compatibility, data integrity and maintainability have criteria; the other six are not applicable with reasons) | [criteria.md](criteria.md) §2 |
| `FW-REF-CRITERIA-004` | **not met**: Verifiability is not `confirmed` on any criterion; `Q-04` is open | `Q-04`; [criteria.md](criteria.md) §1, §2 |
| `FW-REF-CRITERIA-005` | met: `security-sensitive` no is recorded with the surfaces matched (none); a Question to the Security analyst is required only for "yes" | [criteria.md](criteria.md) §3; [product.md](product.md) §8.3 |
| `FW-REF-CRITERIA-006` | met: `ART-PRODUCT` version 2 is `ready`; `ART-DESIGN` is skipped by `D-03` | [product.md](product.md) header; `D-03` |
| `FW-REF-CRITERIA-007` | **not met**: `Q-04` belongs to `ART-CRITERIA` and is `open` and `blocking` (the others, `Q-05` and `Q-06`, are not blocking) | this journal |
| `FW-REF-CRITERIA-008` | met: 17 criteria have priority `must` | [criteria.md](criteria.md) §1, §2, Coverage |
| `FW-REF-CRITERIA-009` | **not met**: status is `draft` | [criteria.md](criteria.md) header |

Conditions of a `G-SCOPE` Request (`AG-PM-101`; board-core §3.3 Request fields; class M or L needs it, `FW-CPX-004`):

| Precondition | State |
|---|---|
| `FW-REF-PRODUCT` exited | met (Handoff above) |
| `FW-REF-DESIGN` exited or skipped by a Decision | met (`D-03`) |
| `FW-REF-CRITERIA` exited | **not met** (`FW-REF-CRITERIA-001`, `-004`, `-007`, `-009`) |
| Artifact versions to submit | `ART-PRODUCT` version 2, `ART-CRITERIA` at the version QA's confirmation leaves |
| Classifications with evidence | `user-facing` no, `security-sensitive` no, class as `D-CLASS` leaves it (`RQ-02`) |
| Provisional assumptions to list | `A-5`, `A-6`, `A-7` (and the confirmation of the skip `D-03`) |

Self-verification (`AG-COMMON-601`): `criteria.md` was re-read as stored; the count of 30 criteria, 17 `must`, 13 `should` and the coverage of the 18 scenarios were checked by commands; every ID it cites resolves in the item's files, except `Q-04`, `Q-05`, `Q-06` and `RQ-02`, which this session wrote. Not verified: that QA can write the steps from each criterion (`AG-COMMON-606`, `Q-04`); that `grep -rnE` patterns of `SC-N-01` cover every credential format (they cover six common ones).

---

## D-07: `D-CLASS` lowered to M; answers to `Q-05` and `Q-06`; `A-5` settled

| Field | Value |
|---|---|
| `id` | `D-07` |
| Date | 2026-12-03 |
| Decided by | David Terranova (human owner), in the Claude Code conversation: "follow what you suggest and promote it as P3", after being shown the recommendations for `RQ-02`, `Q-05`, `Q-06` and `BG-001` `RQ-01` |
| Kind | `class-change` |
| Statement | (1) The complexity class of `FT-001` is lowered from **L** (provisional) to **M**, and `G-SCOPE` is held (`RQ-02` option 1, `FW-CPX-005`). Role settings follow the M column from the next claim (`AG-COMMON-801`). (2) The budget checkpoint threshold is **4.5 days** of owner time (`Q-05` option 1; `A-6` confirmed). (3) "First reference item of the evaluation set" is recorded in each item's `ART-CLOSURE` Outcome summary (`Q-06` option 1; `A-7` confirmed). (4) `A-5` is confirmed: `BG-001` was created during the run and promoted at `G-INTAKE` (`BG-001` `D-01`) |
| Rationale | Owner's answer, following the recommendations. (1): the two triggers that made the class L were unknown values counted true, both false after `D-04` |
| Artifacts and versions affected | `ART-ITEM` (`complexity class`); `ART-PRODUCT` version 2 §7 (`A-5` to `A-7`) and §8 (class of record): to be updated by the Product manager. `ART-CRITERIA` `SC-F-15` and `SC-F-21` keep their provisional pass conditions, now confirmed |
| Related | `RQ-02`, `Q-05`, `Q-06`; `BG-001` `D-01` |

---

## LS-03: Pass conditions written without opening the records they read

| Field | Value |
|---|---|
| `id` | `LS-03` |
| Role | Product manager (recorded by manual-run session PM-3, before resuming the work, `AG-COMMON-702`) |
| Date | 2026-12-03 |
| Trigger | `Q-04` answered by QA (QA-2) with 11 objections out of 30 criteria of `ART-CRITERIA` version 1, `FT-001`. An objection to verifiability is not in the list of corrections of `AG-COMMON-702`; recorded because the criteria needed a full rework round |
| Pattern | A pass condition was written from the statement of the criterion without opening the records it reads. It then (a) was met when the records it examines do not exist, (b) ordered entries by a date that is day-level, (c) joined two records on a key that neither carries (a session ID, an `LB` ID, a Handoff ID), or (d) asked for a judgement of what the author meant. Most of the 11 objections were of one of these four kinds |
| Rule concerned | `AG-PM-003` (the check "QA can write the verification steps from the criterion alone" is not enough: it does not say to open the records the steps read), `FW-REF-CRITERIA-102` |
| Proposed change | Add to `AG-PM-003`, or to the `success-criteria` skill: before asking QA, list for each pass condition the records and fields it reads, open them and check that each exists in the form the condition assumes, that two entries are never ordered by day-level dates, and that the condition fails when the records are empty. Candidate for the friction log; not applied (rules frozen) |
| Status | `open` |

---

## Q-07: Confirm the verifiability of the 12 reworded or added criteria of `ART-CRITERIA` version 2

| Field | Value |
|---|---|
| `id` | `Q-07` |
| Asking role | Product manager (manual-run session PM-3) |
| Addressee | QA (`FW-QST-003`: verifiability goes to QA; `FW-REF-CRITERIA-004`) |
| Phase | `FW-REF-CRITERIA` |
| Date | 2026-12-03 |
| Question | For each of the 12 rows of [criteria.md](criteria.md) version 2 that were reworded or added after your answer to `Q-04` (`SC-F-01`, `SC-F-04`, `SC-F-06`, `SC-F-07`, `SC-F-08`, `SC-F-15`, `SC-F-17`, `SC-F-18`, `SC-F-23`, `SC-F-25`, `SC-F-26`, `SC-N-03`), can you write the verification steps from the criterion alone, with the method it names? Write the Verifiability field (`confirmed` with the date) or object. The other 19 rows are word for word as in version 1 and keep your confirmation of 2026-12-03 (`Q-04`): they are not asked again |
| Context | Looked in: your answer to `Q-04` (procedures, objections O-1 to O-11, observations); [criteria.md](criteria.md) version 2; [product.md](product.md) version 3; [friction-log.md](friction-log.md); [metrics.md](metrics.md); both journals; git history at `6097d1d` plus the uncommitted working tree. **Where I took your wording as proposed:** `SC-F-01` (O-1, plus a mechanical definition of "held a claim": named in the `claims` field of `item.md` at any revision), `SC-F-04` (O-2), `SC-F-07` (O-4), `SC-F-25` (O-10, hash `1172124`). **Where I differ from your proposed wording, and why:** `SC-F-06` (O-3): the trigger word `missing` is dropped, because `AG-COMMON-101` makes every Question's Context say "what is missing", which would put every rule ID of every Question under the check; `SC-F-07`: split in two (`AG-PM-004`), the second behaviour is the new `SC-F-26`; `SC-F-08` (O-5): the friction entry must also name the Question, and only the `Question` and `Context` fields count (a mention in an answer, as in `Q-04`, is not a failure to resume); the existing `F-07` already cites `FW-RES-005`, so your wording would have been met by an unrelated entry; `SC-F-15` (O-6): the ordering "after the entry of the day" has the same-day problem of your O-8, so the condition says "no Handoff dated after the crossing day comes before the Decision", and the total covers both items (`IS-02`, PRD §7.1: `Chosen` note in the row); `SC-F-17` (O-7): rounds are also read from the `Statement` field of Decisions, because `FW-GEN-006` lets a Decision record a backward transition, and Handoffs are cited by their journal heading since they have no ID (`F-07`); `SC-F-18` (O-8): the fourth round must follow a Decision that cites the answered Request, because a Request keeps the place of the day it was asked, not of the day it was answered; **Where I took your wording and made one point mechanical, or chose between your options:** `SC-F-23` (O-9): "recommends" becomes a field `Recommendation` or the word "recommend"; `SC-N-03` (O-11): your second option, the name `Draft v3 change log` is stated and the set is unchanged. **Commands run once by me, not verification (`AG-COMMON-606`):** the `SC-F-25` command prints nothing on the current tree; the text searches of `SC-F-06` and `SC-F-08` find nothing in either journal, so both are met vacuously today; `SC-F-04` and `SC-F-26` match `PM-2` and `QA-2` on the records as they stand. **Test first:** `SC-F-06` (a text trigger finds no rule gap today, and would not have found the gap of `F-38`, whose rule IDs sit in the Reason field and not in Known issues); `SC-F-15` and `SC-F-17` (they read `metrics.md` fields that do not exist yet: owner time per working day with the hours of a day, an `LB ID` column and a citing column in the rework table; those records are the owner's, listed in my Handoff, and as for `SC-F-20` in your heads-up I ask whether the steps can be written, not whether the records exist); `SC-F-18` (key: journal, `LB` ID, target sub-phase) |
| Options | **1. Confirm each row that passes `AG-QA-001`, and object to each that does not, by criterion ID, section and proposed wording (recommended).** Consequence: a row with an objection is reworded once more by the Product manager and asked again, for that row only. **2. Return the 12 rows as not verifiable, with a reason.** Consequence: the Product manager re-enters `FW-REF-PRODUCT` (`LB-04`) if a scenario then cannot be expressed as a verifiable criterion |
| Recommended answer | Option 1, because every reworded pass condition is a count, a text search or a command output on a named field of a named record |
| `blocking` | yes: `FW-REF-CRITERIA` cannot exit without it (`FW-REF-CRITERIA-004`, `FW-REF-CRITERIA-007`). The Product manager continues nothing else in this phase (`FW-QST-004`) |
| Provisional assumption | none (blocking) |
| Status | `answered` |
| Routed to instance | Not applicable in the manual run: the owner launches a QA session for `FW-REF-CRITERIA` |
| Answer, answered by, answer date | **Answered by QA, manual-run session QA-4, 2026-12-03.** (1) **Option chosen: 1** (confirm each row that passes `AG-QA-001`, object to each that does not). (2) **Version reviewed:** `ART-CRITERIA` version 2 (`draft`) as stored at `1bae7b9`, read against `ART-PRODUCT` version 3, `ART-BRIEF` version 3, `metrics.md`, `friction-log.md`, both journals, `PROJECT-CONTEXT.md` and the git history of the branch. (3) **Result: 12 confirmed, no objection**: `SC-F-01`, `SC-F-04`, `SC-F-06`, `SC-F-07`, `SC-F-08`, `SC-F-15`, `SC-F-17`, `SC-F-18`, `SC-F-23`, `SC-F-25`, `SC-F-26`, `SC-N-03`. With the 19 rows confirmed in `Q-04`, all 31 `active` criteria are `confirmed` (`FW-REF-CRITERIA-004`). (4) **Where written:** the Verifiability field of those 12 rows of [criteria.md](criteria.md) (`confirmed 2026-12-03`); the 19 earlier rows are untouched. The procedure of each row, the readings I applied and six notes follow in "Answer (continued)" below, as part of this answer. (5) **Effect on my artifacts:** the Verifiability field of 12 rows only. The header Status line and the Verifiability sentence of the "Changes" and section 1 prose of `criteria.md` still say "pending QA"; they are the Product manager's to update (`FW-ART-004`). (6) **What the Product manager does now:** re-read `criteria.md` as stored, set it to `ready` and write the exit Handoff. Notes 1 and 2 below concern records that will not pass as they stand (`SC-F-06`, `SC-F-08`, `SC-F-17`); they change no criterion and are for the owner to complete or accept. (7) **Dry runs:** read-only, to check that the commands and searches are well-formed, not a verification of any criterion (`AG-COMMON-606`): listed at the end of the continuation. |

**Answer (continued): procedures, readings and notes** (part of the Answer field above; it does not fit in a table cell). **No objection** to any of the 12 rows.

*Common environment of every row* (`AG-QA-001`): a shell with `git` and `grep` at the repository root, on the head revision of `feat/FT-001-m0-paper-prototype` once every record of the item is committed (the data are the files each row names; the Terms paragraph of [criteria.md](criteria.md) defines a rule ID and journal order). Before any check the revision is recorded (`AG-QA-003`); each result gets the capture of `AG-QA-004` (command or search, output, revision). The deciding observation is the pass condition as written (`AG-QA-008`).

**Procedures**

- **`SC-F-01`** (`inspection` + git). (1) Take the `claims` row of `items/FT-001/item.md` at every revision (`git log -p -- items/FT-001/item.md`, plus `git diff HEAD` for an uncommitted one) and list every session ID it names (the token after "session"): the claim holders. (2) For each, find its row in the sessions table of `metrics.md` and at least one Handoff of `journal.md` whose `Role and instance` field names it. (3) For every Handoff entry check the ten checklist fields of the criterion are non-empty (the text "none" counts as non-empty); for reason `exit` take the exit criteria of the phase from its specification in the feature workflow and check that each ID appears with a result and a pointer. Decides `met`: 0 empty fields, 0 claim holders without a Handoff. A consultation session that holds no claim is outside the check, as the criterion says.
- **`SC-F-04`** (`inspection`). (1) Split each `Outcome` cell of the sessions table at commas outside parentheses; a part that does not begin with the word `exit` puts the session in scope. (2) For each session in scope, look for an `interruption` Handoff in either journal whose `Role and instance` field names the ID; else for a Question of either journal, or a friction entry, whose text contains the literal `(ID)`. (3) Check that the matching entry contains at least one rule ID. Decides `met`: 0 sessions in scope without a match.
- **`SC-F-06`** (`inspection`, text search). (1) Take the `Known issues` field of every Handoff whose reason is `interruption`, in both journals, and extract each rule ID (the pattern of the Terms paragraph, anchored so that `AG-COMMON-41` is not read inside `AG-COMMON-415`). (2) For every Question of both journals, search its `Question` and `Context` fields, case-insensitively, for `ambiguous`, `contradict`, `tension`, `no rule`, `undefined`; for each hit extract the rule IDs of its `Context` field. (3) For each ID check that it appears as an exact token in the `Where` column of at least one friction entry. Decides `met`: 0 missing. Reading: the Handoff branch has no trigger word (the statement says so); only the Question branch does.
- **`SC-F-07`** (`inspection`). List the Handoffs whose `Reason` field begins `interruption` in both journals; for each, read the `Reason` field: it passes when it contains a `Q-nn` that is the ID of a Question of the same journal, or names a tool, permission or environment as missing. Decides `met`: 0 failures.
- **`SC-F-08`** (`inspection`, text search). Search the `Question` and `Context` fields of the Questions of both journals for `FW-RES-005`. For each hit, look for a friction entry whose `Where` column cites `FW-RES-005` and whose text names the item ID immediately followed by the Question ID (`FT-001` `Q-07`, backticks and spaces ignored). Decides `met`: 0 hits without such an entry; no hit is a pass.
- **`SC-F-15`** (`inspection`). (1) In `metrics.md` read the hours of a working day (H) and the owner time per working day and per item; convert to working days (hours divided by H). (2) Sum both items at Done; if at most 4.5, `met`. (3) Otherwise find the first date D on which the cumulative total over both items exceeds 4.5; find in `journal.md` a Decision of kind `other` decided by the human owner that names the stop and the re-plan; list the Handoffs of `journal.md` dated after D and check that none stands before that Decision in the file, and in `items/BG-001/journal.md` that none dated after D is dated strictly before the Decision's date. Decides `met`: the records of the first sentence exist and one alternative holds.
- **`SC-F-17`** (`inspection`). (1) In each journal list the Handoffs whose `Transition` field, and the Decisions whose `Statement` field, contain an `LB-nn` ID; count entries per journal and ID. (2) In the rework table take the rows of the item and the ID; each row is one round (reading: one row, one counted entry); compare the counts. (3) For every row of the table check that the `LB` ID cell names an `LB-nn` or `none`, and that the counted-entry cell gives a Decision ID that exists or the heading of a Handoff that exists. Decides `met`: 0 differences, 0 unsupported rows.
- **`SC-F-18`** (`inspection`). Group the entries counted in `SC-F-17` by journal, `LB` ID and target sub-phase (the "to" of a Handoff transition; the target the Decision states, `FW-GEN-006`). For each group of more than three, take the fourth in file order and check that a Decision earlier in the file cites a Request for `D-DISPUTE` whose status is `answered`. Decides `met`: 0 groups failing. No group of more than three is a pass.
- **`SC-F-23`** (`inspection`, text search). (1) Find the verdict Decision of `SC-F-22`. (2) Among the entries before it in file order, keep those written by one of the eight roles of `AGA-01` (the field naming the role: `Asking role`, `Role and instance`, `Role`, `Decided by`, `requesting role`). (3) In a field named `Recommendation`, or in a sentence containing "recommend", read the value as a whole phrase, longest match first (`go with changes` and `no-go` are not `go`); check that exactly one of the three occurs. (4) Check the entry names `friction-log.md`, `change-log.md` and `metrics.md`. Decides `met`: at least one entry passes (3) and (4).
- **`SC-F-25`** (`command`). Preconditions: `git rev-parse --verify main` succeeds; `git log --reverse --format=%h -- items` prints `1172124` first and `git cat-file -e 1172124^{commit}` succeeds. Run `git branch --list --contains 1172124 main`. Decides `met`: nothing on stdout and exit status 0.
- **`SC-F-26`** (`inspection`). For each `interruption` Handoff of both journals take the session ID named in `Role and instance` (the token after "session"), find its row in the sessions table, and check that `Cause of stop or rework` contains the word `item`, `harness` or `environment`. Decides `met`: 0 failures (a missing row is a failure).
- **`SC-N-03`** (`inspection`). List every `.md` file under `items/FT-001/` and `items/BG-001/` except `item.md`, `journal.md`, `friction-log.md`, `metrics.md`; in the header table of each check the six fields (artifact name, item ID, version, status, author role, date); for `change-log.md` the artifact cell must read `Draft v3 change log`. Decides `met`: 0 files with a field missing.

**Notes that are not objections** (they change no Verifiability; adopting any rewording of a row would need a new confirmation of that row, so I recommend leaving the rows as they are).

1. **`SC-F-06` and `SC-F-08` are not met on today's records; they are not vacuous** (dry run, not verification). The `Context` field of `Q-07` contains "no rule" (in "finds no rule gap") and cites `FW-RES-005`, `AG-COMMON-101`, `AG-COMMON-606`, `AG-PM-004` and `FW-GEN-006`. Only `FW-RES-005` is in a `Where` column (`F-07`), and `F-07` does not name `FT-001` `Q-07`. So `SC-F-08` needs a friction entry that cites `FW-RES-005` and names `FT-001` `Q-07`, and `SC-F-06` needs the four other IDs in a `Where` column. The `Known issues` of the `BW-REF-RCA` interruption Handoff of `BG-001` (session CW-1; that journal was being edited by another session when read) also cite `AG-COMMON-003`, `AG-COMMON-606` and `AG-COMMON-804`, absent from every `Where` column. The statement "met vacuously today" in the `Context` of `Q-07` and in `Known issues` (3) of the Handoff of PM-3 does not match the records. `Q-07` cannot be edited (append-only), so these are the false positives of a text trigger (`F-60`): the owner may log the entries, or QA reports `not-met` at acceptance and proposes `LB-14` (`AG-QA-204`). The `Known issues` of the two `FT-001` interruption Handoffs are covered by existing `Where` cells.
2. **`SC-F-17`**: the second row of the rework table cites "`Q-04` answer", neither a Decision ID nor a Handoff heading, so it is an unsupported row on the literal reading. Citing the Handoff `FW-REF-CRITERIA interruption (second)` or a Decision would meet it. "Rounds" is read as one row per round.
3. **`SC-F-23`**: the journal has no field named "author", hence the mapping in the procedure. Read naively (substring or whole word), "exactly one of `go`, `go with changes`, `no-go`" cannot be satisfied by `go with changes` or `no-go`, which contain `go`; the procedure reads them longest first, as for `SC-F-22`. The test is lexical: a sentence "I do not recommend a no-go" would pass (`F-60`).
4. **`SC-F-04`**: any outcome part other than `exit` puts a session in scope, including a consultation that completed (`answered`, `reproduced`). Today that is PM-2, QA-2, PM-3, QA-3, each matched. This session (QA-4) will need a friction entry or Question with the literal `(QA-4)` when its row is added; `metrics.md` also has no row for CW-1, whose `interruption` Handoff in the `BG-001` journal makes `SC-F-26` fail until the row has its cause.
5. **`SC-F-25`**: if the branch is rewritten so that `1172124` disappears, the command writes an error on stderr and prints nothing on stdout, a pass that checks nothing; hence the preconditions. A positive control: `git branch --list --contains a426821 main` prints `main`.
6. **`SC-N-03`**: "catalogue name" is read as the entry ID or title in the artifact cell (the five files present carry the ID, for example `ART-CRITERIA`); a `.md` file added under an `evidence/` folder would fall in the set.

**Dry runs** (read-only, on `1bae7b9` and the working tree, `AG-COMMON-606`): `SC-F-25` printed nothing with exit status 0, the control printed `main`, `1172124` is the first commit of `items`; claim holders over the history of `item.md` are PM-1, PM-2, PM-3, each named in a Handoff; `SC-F-04` and `SC-F-26` matches as in notes 1 and 4; the five artifact files of `SC-N-03` carry six header fields each. Records not yet complete (owner time, rework-table citations, a row for CW-1) do not make a row unverifiable: each row names the record it reads.

---

## Handoff: `FW-REF-CRITERIA` interruption (second), 2026-12-03

| Field | Value |
|---|---|
| Phase | `FW-REF-CRITERIA` |
| Role and instance | Product manager, manual-run session PM-3 (role declared first; open Lessons `LS-01` and `LS-02` applied as guidance, `LS-03` recorded before resuming the work, `AG-COMMON-702`). Claim on `FW-REF-CRITERIA` recorded in `ART-ITEM` `claims` at the start of the session, released by this entry (`FW-RES-007`) |
| Date | 2026-12-03 |
| Reason | `interruption`: a blocking Question to QA is open, `Q-07` (re-confirmation of the reworded rows, `FW-REF-CRITERIA-004`); no work that does not depend on it remains (`FW-QST-004`, `AG-COMMON-105`) |
| Transition | none |
| Work done | (1) Read the four sources (`AG-COMMON-001`): `ART-ITEM`; the latest Handoff (`FW-REF-CRITERIA` interruption of PM-2) and the answered `Q-04`; `criteria.md` version 1 and `product.md` version 2; the Project Context; open Lessons `LS-01` and `LS-02`. (2) Processed `Q-04` (`FW-QST-006`, `FW-QST-007`): the 11 objections are answered in [criteria.md](criteria.md) **version 2**: 6 accepted (O-1, O-2, O-4, O-9, O-10, O-11; O-1 and O-9 with a clarification), 5 reworded differently (O-3, O-5, O-6, O-7, O-8; reasons in the `Q-07` Context); `SC-F-07` split, `SC-F-26` added (`AG-PM-004`); the 19 confirmed rows are unchanged word for word. 31 `active` criteria: 17 `must`, 14 `should`. (3) The two heads-ups of QA change no criterion (see Known issues (2)). (4) [product.md](product.md) **version 3**, status `ready`, for `D-07`: class of record M, `A-5` to `A-7` confirmed, `RK-03` closed, §5 and §8.4 updated, `BG-001` read (read only). (5) Written: `LS-03`, `Q-07` (QA, blocking, the 12 reworded or added rows only). (6) `ART-ITEM` updated: claims, artifact index, open gate. Not written: the `G-SCOPE` Request (see the tables below) |
| Work remaining | (1) QA answers `Q-07`. (2) The Product manager resolves each objection, re-reads the artifact as stored, sets `criteria.md` to `ready` and writes the exit Handoff (`FW-REF-CRITERIA-009`), then writes the `G-SCOPE` Request (contents below) and ends the session. (3) The owner, as the harness, completes the records listed in Known issues (1) before `FT-001` closes: the criteria read them. They do not block the exit of this phase |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, base commit `6097d1d`; edited `items/FT-001/criteria.md`, `product.md`, `item.md`, `journal.md`; uncommitted on the owner's instruction. Version 1 of the criteria and version 2 of the product spec are retrievable in git (commits `e7be31f` and `a10aa34`). No scratch line; no process or environment started. `items/BG-001/` was only read |
| Known issues | (1) **Records the criteria need and the Product manager cannot write** (the owner as the harness, `FW-ART-004`): (a) `metrics.md` sessions table: a row for PM-3 and every later session, with `Cause of stop or rework` filled for each stop (`SC-F-26`), the session ID the join key (`SC-F-01`, `SC-F-04`); (b) `metrics.md`: the word "manual" in the header or rows of each measure (`SC-F-20`; QA's heads-up), owner time per working day and per item with the hours of a working day stated (`SC-F-15`), and elapsed and owner time per column for both items (`SC-F-19`), none of which exists today; (c) `metrics.md` rework table: a column for the `LB` ID (or `none`) and one citing the Decision ID or the Handoff heading counted (`SC-F-17`); (d) `friction-log.md`: every `Cost` cell that reads "—" replaced by a value or "not known" with the reason (`SC-F-05`; QA's heads-up), the entries about a session naming it as `(PM-3)` (`SC-F-04`), each rule ID of the `Known issues` of an `interruption` Handoff in a `Where` column (`SC-F-06`), a friction entry that cites `FW-RES-005` naming the Question it follows from (`SC-F-08`); (e) every session ends in a commit, so that the git history shows the `claims` and `column` changes (`SC-F-01`, `SC-F-02`, `F-15`, `F-49`); (f) the header of `change-log.md` reads "Draft v3 change log" with the six header fields (`SC-N-03`). Also: entries `F-44` to `F-50` of `friction-log.md` sit after a prose paragraph, outside the table once rendered; each is still a row, but check the table before `SC-F-05`. (2) The two heads-ups of QA are records to complete, not wording to change: `SC-F-05` and `SC-F-20` are as the brief asks (a cost "when known"; `RK-05` marks the manual run), and QA confirmed them. (3) Choices made, for QA and then the owner at `G-SCOPE`: `SC-F-15` counts both items' owner time (`IS-02`, PRD §7.1); `SC-F-06` is a text trigger that finds no rule gap on today's records and would not have found `F-38` (its rule IDs sit in the Reason field), so it is met vacuously now; `SC-F-08` is also vacuous today. (4) The Verifiability field of the 12 rows now holds a pointer to `Q-07`, not a QA statement: the specification has no stored form for "objected" or "pending" (`F-46`). (5) `product.md` was updated under the claim on `FW-REF-CRITERIA`, with no claim on `FW-REF-PRODUCT` (the answers confirm assumptions; none was rejected, so `FW-QST-005` does not send the item back): whether that needs a claim is not stated (`AG-COMMON-415`, `FW-QST-007`). (6) `RQ-02`, `Q-05`, `Q-06` are `answered` (`D-07`); no Question of this item other than `Q-07` is open |
| Next action | Owner: (a) launch a QA session for `Q-07` (role file `docs/agents/qa.md`, phase `FW-REF-CRITERIA`, procedure A, the 12 rows only); (b) complete the records of Known issues (1) as the run goes on; (c) after QA, launch a Product manager session to finish `FW-REF-CRITERIA` and write the `G-SCOPE` Request; (d) `FW-REF-TECH` MAY run in parallel and MUST NOT exit before `G-SCOPE` |

Exit criteria of `FW-REF-CRITERIA` (checked on [criteria.md](criteria.md) version 2 as stored):

| ID | Result | Where to check |
|---|---|---|
| `FW-REF-CRITERIA-001` | **not met**: every section and every field is complete except the Verifiability field of the 12 rows that await QA | [criteria.md](criteria.md) §1, §2 |
| `FW-REF-CRITERIA-002` | met: all 18 in-scope scenarios (`SCN-01` to `SCN-18`) appear in the Source column of at least one `SC-F` (script run in this session: 0 uncovered), and no row has an empty Source cell (31 rows, 0 empty cells) | [criteria.md](criteria.md) §1, §4 |
| `FW-REF-CRITERIA-003` | met: 10 of 10 categories have a criterion or "not applicable" with a reason (unchanged since version 1) | [criteria.md](criteria.md) §2 |
| `FW-REF-CRITERIA-004` | **not met**: Verifiability is `confirmed` on 19 of 31 `active` criteria; the other 12 await `Q-07` | [criteria.md](criteria.md) §1, §2; `Q-07` |
| `FW-REF-CRITERIA-005` | met: `security-sensitive` no, surfaces matched none (re-read in this session: no reworded row touches a surface); a Question to the Security analyst is required only for "yes" | [criteria.md](criteria.md) §3; [product.md](product.md) §8.3 |
| `FW-REF-CRITERIA-006` | met: `ART-PRODUCT` version 3 is `ready`; `ART-DESIGN` is skipped by `D-03` | [product.md](product.md) header; `D-03` |
| `FW-REF-CRITERIA-007` | **not met**: `Q-07` belongs to `ART-CRITERIA` and is `open` and `blocking` | this journal |
| `FW-REF-CRITERIA-008` | met: 17 criteria have priority `must` (script count) | [criteria.md](criteria.md) §1, §2, Coverage |
| `FW-REF-CRITERIA-009` | **not met**: status is `draft` | [criteria.md](criteria.md) header |

Conditions of the `G-SCOPE` Request (`AG-PM-101`, `FW-HUM-003`; class M, `G-SCOPE` held by `D-07`):

| Precondition | State |
|---|---|
| `FW-REF-PRODUCT` exited | met (Handoff of PM-2; `product.md` version 3 `ready` keeps the exit criteria met) |
| `FW-REF-DESIGN` exited or skipped by a Decision | met (`D-03`; the owner confirms the skip in the Request) |
| `FW-REF-CRITERIA` exited | **not met** (`FW-REF-CRITERIA-001`, `-004`, `-007`, `-009`) |

What the Request (`RQ-03`) will contain once QA has confirmed. Requesting role: Product manager. Gate: `G-SCOPE`, item `FT-001`. To approve: `ART-PRODUCT` version 3 ([product.md](product.md)), `ART-CRITERIA` at the version QA's confirmation leaves (2, or 3 if `Q-07` brings objections) ([criteria.md](criteria.md)), `ART-DESIGN` none, skipped by `D-03` (confirm the skip); the classifications with their evidence: `user-facing` no (`product.md` §8.1), `security-sensitive` no (`criteria.md` §3, `product.md` §8.3), class M, lowered from L by `D-07` (`product.md` §8.2). Provisional assumptions to confirm: none open (`A-1` to `A-4` settled by `D-04`, `D-05`; `A-5` to `A-7` by `D-07`); the Request says "none" and lists the choices the Product manager made that the gate approves: `SC-F-13` (the areas are the files of `docs/workflows/`, `docs/agents/` and `docs/prd.md`), the paths of `change-log.md`, `closure.md` and `metrics.md`, `SC-F-15` (both items' owner time), `SC-F-06` (text trigger), `SC-N-03` (name "Draft v3 change log"). Options: **1. `approve` (recommended)**, consequence: `ART-PRODUCT` and `ART-CRITERIA` become `approved` (baselined), later changes need `D-AMEND-SCOPE`, and `FW-REF-TECH` MAY exit; **2. `request-changes`** (`LB-06`), each comment naming an artifact and a section; **3. `park`** (`LB-02`); **4. `abandon`**. Recommendation: approve. Continues meanwhile: `FW-REF-TECH` and `FW-REF-PLAN` on drafts (`FW-REF-TECH` cannot exit), `BG-001`. Blocked meanwhile: the exit of `FW-REF-TECH`, `G-PLAN`. Response window: project default (`P-GATE-WINDOW`, 2 working days). Folded decision points: none. Status `open`.

Self-verification (`AG-COMMON-601` to `AG-COMMON-604`): `criteria.md` and `product.md` were re-read as stored. By script: 31 criteria, 17 `must`, 14 `should`, each row with 7 (functional) or 8 (non-functional) non-empty cells, 18 of 18 scenarios covered, 19 rows `confirmed` and 12 pending `Q-07`; every `SCN`, `SC`, `IS`, `OS`, `GL`, `NG`, `RK`, `A`, `Q`, `D`, `RQ`, `LS` and `F` ID cited in the two files resolves in the item's files. The `SC-F-25` command printed nothing on the current tree; the text searches of `SC-F-06` and `SC-F-08` found nothing in either journal. A pipe character inside the `SC-F-25` method broke the table row; found by the script and fixed. Not verified: that QA can write the steps of the 12 rows (`AG-COMMON-606`, `Q-07`); that a pass condition of `SC-F-15`, `SC-F-17` or `SC-F-26` can be met, since the records they read are not complete yet; whether the owner time of the run fits 4.5 days (nothing records it).

---

## Handoff: `FW-REF-CRITERIA` exit, 2026-12-03

| Field | Value |
|---|---|
| Phase | `FW-REF-CRITERIA` |
| Role and instance | Product manager, manual-run session PM-4 (role declared first; open Lessons `LS-01` to `LS-03` applied as guidance). Claim on `FW-REF-CRITERIA` recorded in `ART-ITEM` `claims` at the start of the session, released by this entry (`FW-RES-007`) |
| Date | 2026-12-03 |
| Reason | `exit` |
| Transition | `FW-REF-CRITERIA` → `G-SCOPE` (forward, inside In Refinement; `FW-REF-DESIGN` skipped by `D-03`, `FW-REF-PRODUCT` exited). `FW-REF-TECH` MAY run meanwhile and MUST NOT exit before `G-SCOPE` is approved |
| Work done | (1) Read the four sources, limited to what the task needed: `ART-ITEM`, the journal from `Q-07` to the Handoff of PM-3, the header and `Verifiability` cells of [criteria.md](criteria.md), the exit-criteria table of `FW-REF-CRITERIA` and the `G-SCOPE` rules, the Request and Handoff fields of board-core §3.3. (2) Took the answer of QA-4 to `Q-07` (12 rows confirmed, no objection, `FW-QST-006`): no criterion is reworded, so `ART-CRITERIA` stays at **version 2**. (3) Set the Status of [criteria.md](criteria.md) to `ready` and replaced the three sentences that still said "pending QA" (header Status, header Author, section 1 intro). No criterion text changed. (4) Checked every exit criterion on the file as stored (table below). (5) Wrote the `G-SCOPE` Request `RQ-03` (below). (6) `ART-ITEM` updated: claims, artifact index, open gate |
| Work remaining | (1) The human owner answers `RQ-03`. (2) On `approve`, the harness sets `ART-PRODUCT` version 3 and `ART-CRITERIA` version 2 to `approved` (§3.3 activities), and `FW-REF-TECH` MAY exit. (3) The owner, as the harness, completes the records of Known issues (1) of the Handoff of PM-3, corrected by Known issues (1) below: the criteria read them, and they do not block `G-SCOPE` |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, base commit `fa4c7b3`. Edited, uncommitted: `items/FT-001/criteria.md` (Status and three prose sentences), `item.md`, `journal.md`. [product.md](product.md) version 3 is unchanged since commit `3f05665`. The criteria text (version 2) is unchanged since its last commit `eb1fd03`; only the status and prose sentences differ in the working tree. The owner commits the working tree before answering, so that the Decision can name the revision (`FW-HUM-006`). No scratch line; no process started |
| Known issues | (1) **Correction to the Handoff of PM-3 and to the `Context` of `Q-07`** (those entries cannot be edited, board-core §3.3 Amendment): they say `SC-F-06` and `SC-F-08` are "met vacuously" on today's records. QA-4's note 1 shows they are not: `Q-07` contains the words "no rule" and cites `FW-RES-005`, `AG-COMMON-101`, `AG-COMMON-606`, `AG-PM-004`, `FW-GEN-006`, and only `FW-RES-005` sits in a `Where` column (`F-07`), which does not name `FT-001` `Q-07`. So `SC-F-06` and `SC-F-08` need friction entries before the final check; the `BG-001` interruption Handoff also cites `AG-COMMON-003`, `AG-COMMON-606`, `AG-COMMON-804` absent from every `Where` column. Records, not criteria: no wording changes, and QA recommends leaving the rows as they are. (2) Other records still to complete, from QA-4's notes: the second row of the rework table cites "`Q-04` answer", which is neither a Decision ID nor a Handoff heading (`SC-F-17`); `metrics.md` has no row for CW-1 (`SC-F-26`), nor yet for PM-3, PM-4, QA-3, QA-4; QA-4 and any later session whose outcome is not `exit` needs a friction entry or Question naming it as `(QA-4)` (`SC-F-04`). (3) All records listed in Known issues (1) (a) to (f) of the Handoff of PM-3 remain to do. (4) Choices the Product manager made that `G-SCOPE` approves are listed in `RQ-03`. (5) The task given to this session did not allow writing `friction-log.md`: frictions met in the session are in the report to the owner, not logged |
| Next action | Owner: (a) commit the working tree; (b) read and answer `RQ-03` (`approve`, `request-changes`, `park` or `abandon`), then record the answer verbatim in a Decision of kind `gate` naming the exact versions and the commit; (c) complete the records of Known issues in parallel; (d) `FW-REF-TECH` may be launched on `ART-PRODUCT` version 3 (`ready`) |

Exit criteria of `FW-REF-CRITERIA` (checked on [criteria.md](criteria.md) version 2 as stored, after the edit above):

| ID | Result | Where to check |
|---|---|---|
| `FW-REF-CRITERIA-001` | met: every section is present (§1 functional, §2 non-functional, §3 classification, §4 coverage). Script run in this session: 31 rows, each with 7 (functional) or 8 (non-functional) cells, 0 empty | [criteria.md](criteria.md) §1, §2 |
| `FW-REF-CRITERIA-002` | met: the Source column of the `SC-F` rows names 18 distinct scenarios, `SCN-01` to `SCN-18` (the 18 of [product.md](product.md)), and no Source cell is empty | [criteria.md](criteria.md) §1, §4 |
| `FW-REF-CRITERIA-003` | met: 10 of 10 categories have a criterion (`SC-N-01` to `SC-N-05`) or "not applicable" with a reason (unchanged) | [criteria.md](criteria.md) §2 |
| `FW-REF-CRITERIA-004` | met: Verifiability reads `confirmed 2026-12-03` on 31 of 31 `active` criteria (19 by QA-2, `Q-04`; 12 by QA-4, `Q-07`); none `withdrawn` | [criteria.md](criteria.md) §1, §2; `Q-07` answer |
| `FW-REF-CRITERIA-005` | met: `security-sensitive` is **no**, surfaces matched: none of (a) to (l), recorded with evidence; a Question to the Security analyst is required only for "yes" | [criteria.md](criteria.md) §3; [product.md](product.md) §8.3 |
| `FW-REF-CRITERIA-006` | met: `ART-PRODUCT` version 3 has status `ready`; `ART-DESIGN` is skipped by `D-03` | [product.md](product.md) header; `D-03` |
| `FW-REF-CRITERIA-007` | met: `Q-04` and `Q-07` are `answered`; no Question of the item is `open` (`Q-01` to `Q-07` all `answered`) | this journal |
| `FW-REF-CRITERIA-008` | met: 17 criteria have priority `must` (script count) | [criteria.md](criteria.md) §1, §2, section 4 |
| `FW-REF-CRITERIA-009` | met: `ART-CRITERIA` has status `ready` (set by this session) | [criteria.md](criteria.md) header |

Self-verification (`AG-COMMON-601` to `AG-COMMON-604`): `criteria.md` was re-read as stored after the edit; the counts above come from a script on the file (31 criteria, 31 `confirmed`, 17 `must`, 18 scenarios). Not verified (`AG-COMMON-606`): that any pass condition is met by the records, which is the work of acceptance, not of this phase.

---

## RQ-03: `G-SCOPE` for FT-001: approve the product spec and the success criteria

| Field | Value |
|---|---|
| `id` | `RQ-03` |
| Requesting role | Product manager (manual-run session PM-4) |
| Date | 2026-12-03 |
| Gate or decision point | `G-SCOPE` (class M, held by `D-07`; `FW-HUM-003`) |
| Item | `FT-001` |
| To approve or decide | Whether the "what" of `FT-001` is settled before any technical work: (1) the two artifacts below at the exact versions named; (2) the classifications; (3) the skip of the design sub-phase, which `D-03` recorded and asks you to confirm here; (4) the provisional assumptions, none open; (5) the choices listed under "Choices you are approving". In one sentence: the item is a hand-run of Draft v2 on two real items that leaves six records (item records, friction log, Draft v3 change log, baseline, two evaluation-set entries, a verdict), edits no specification, and is judged done by 31 criteria that are all checkable on files and git |
| Artifacts | **`ART-PRODUCT` version 3, `ready`**: [product.md](product.md) (last commit `3f05665`). Read §3 scenarios, §4 scope, §8 classification. **`ART-CRITERIA` version 2, `ready`**: [criteria.md](criteria.md) (base commit `fa4c7b3` plus the uncommitted status change of this session: commit before answering). All 31 criteria are `confirmed` by QA (`Q-04`, `Q-07`); 17 `must`, 14 `should`. Read the header, §1 and §2 tables, §4 coverage. **`ART-DESIGN`: none**, skipped by `D-03`. Context if wanted: [brief.md](brief.md) version 3; `D-04` (your answers on scope), `D-07` (class M) |
| Classifications, with evidence | `user-facing`: **no**: the deliverables are Markdown records, no interface is created ([product.md](product.md) §8.1). `security-sensitive`: **no**: none of the 12 surfaces (a) to (l) is touched ([criteria.md](criteria.md) §3; [product.md](product.md) §8.3). Complexity class: **M**, lowered from L by your `D-07` ([product.md](product.md) §8.2) |
| Skip of design (`D-03`) | `FW-REF-DESIGN` was skipped because the item is not user-facing (`FW-CPX-004`). `D-03` was taken by the Product manager and says you confirm it at this gate. Approving confirms it |
| Choices you are approving | These are the places where the criteria rest on a choice the brief does not make: (a) `SC-F-13`: the specification areas of the change log are the files of `docs/workflows/`, `docs/agents/` and `docs/prd.md`. (b) The paths of `change-log.md`, `closure.md` and `metrics.md` under `items/FT-001/` (the catalogue names no artifact for them). (c) `SC-F-15`: the 4.5 day owner-time threshold counts both items together (`A-6`, your answer to `Q-05`). (d) `SC-F-06`: a rule gap is detected by listed words in a Question, a text test that can miss a gap (it would not have found `F-38`). (e) `SC-N-03`: the change log is named `Draft v3 change log` in its header |
| Options | **1. `approve` (recommended).** Consequence: `ART-PRODUCT` version 3 and `ART-CRITERIA` version 2 become `approved` and baselined; any later change to either goes through a scope amendment (`D-AMEND-SCOPE`); the design skip is confirmed; `FW-REF-TECH` may exit and the item goes on to `G-PLAN`. **2. `request-changes` (`LB-06`).** Consequence: each comment must name an artifact and a section (`FW-HUM-004`); the item goes back to the sub-phase that owns it, the criteria and the spec are re-confirmed by QA if a criterion changes, and `G-SCOPE` is asked again. **3. `park` (`LB-02`).** Consequence: the item returns to TODO and waits. **4. `abandon`.** Consequence: the item is abandoned as the workflow defines it for this gate; `BG-001` is a separate item and stays as it is |
| Recommendation | **1, `approve`.** Every scenario of the spec is covered by a criterion, a second role (QA) confirmed that each of the 31 can be checked from its own text, and the open assumptions are all settled by you (`D-04`, `D-05`, `D-07`). Two things to weigh, neither a reason to hold the gate. First, several criteria read records that do not exist yet (owner time per day, the rework-table citations, parts of `metrics.md` and `friction-log.md`, the change log, the closure records): a run is not ready to pass the criteria today, it is ready to be judged by them at the end, and the list of what to complete is in the Handoff of PM-3 and the Handoff `FW-REF-CRITERIA` exit (Known issues). Second, two criteria, `SC-F-06` and `SC-F-08`, will fail on the records as they stand until two friction entries are added (QA-4, note 1); an earlier entry said they passed, and this was wrong |
| Provisional assumptions to confirm | None open. `A-1` to `A-4` settled by `D-04` and `D-05`; `A-5` to `A-7` by `D-07` |
| Continues meanwhile | `FW-REF-TECH` on `ART-PRODUCT` version 3 and `FW-REF-PLAN` on drafts (neither may exit before this gate); completion of the records listed in the Handoffs; `BG-001` |
| Blocked meanwhile | The exit of `FW-REF-TECH` and `G-PLAN`. The item waits at the gate (`stale` after the response window) |
| Response window | Project default (`P-GATE-WINDOW`, 2 working days) |
| Decision points folded into it | None. The confirmation of the design skip (`D-03`) is part of what you approve here, as `D-03` states, and is not a separate decision point |
| Status | `answered` |
| Answer | Verbatim, from David Terranova (human owner), received in the Claude Code conversation on 2026-12-04:<br><br>"approve and follow your recommendations for the rest"<br><br>Option 1, **`approve`**, as recommended; the skip of design (`D-03`) is confirmed. Recorded as `D-08` |

---

## D-08: `G-SCOPE` approve

| Field | Value |
|---|---|
| `id` | `D-08` |
| Date | 2026-12-04 |
| Decided by | David Terranova (human owner), in the Claude Code conversation: "approve and follow your recommendations for the rest" (answer recorded verbatim in `RQ-03`) |
| Kind | `gate` |
| Gate | `G-SCOPE`, outcome `approve` |
| Statement | (1) `ART-PRODUCT` version 3 and `ART-CRITERIA` version 2 are **`approved`** and baselined at commit `97170d0`; a later change to either goes through `D-AMEND-SCOPE`. (2) The classifications are confirmed: not user-facing, not security-sensitive, class M. (3) The skip of `FW-REF-DESIGN` (`D-03`) is **confirmed**. (4) The five choices (a) to (e) listed in `RQ-03` are approved as written. (5) No provisional assumption remains open |
| Rationale | Owner's answer, following the recommendation of the Product manager (PM-4) and of the harness. The two caveats of `RQ-03` (criteria that read records not yet written; `SC-F-06` and `SC-F-08` failing on today's records, `F-71`) were shown to the owner before the answer and do not hold the gate |
| Artifacts and versions covered | `ART-PRODUCT` version 3, [product.md](product.md); `ART-CRITERIA` version 2, [criteria.md](criteria.md); both at `97170d0`. The Status field of each is set to `approved` by the harness (no rule names who writes it, `F-76`) |
| Transition | None of column: the item stays In Refinement. `FW-REF-TECH` may now exit; the next gate is `G-PLAN` |
| Related | `RQ-03`; `D-03`, `D-04`, `D-07` |

---

## Q-08: Does QA object to the test strategy of `ART-RFC` version 1?

| Field | Value |
|---|---|
| `id` | `Q-08` |
| Asking role | Architect (manual-run session AR-1) |
| Addressee | QA (`FW-REF-TECH` participant for the test strategy; verifiability belongs to QA, `FW-QST-003`) |
| Phase | `FW-REF-TECH` |
| Date | 2026-12-04 |
| Question | Do you object to the test strategy of `ART-RFC` version 1 ([rfc.md](rfc.md) §7.1) and to its post-release verification checks `PRV-1` to `PRV-4` (§7.2)? |
| Context | [rfc.md](rfc.md) version 1 (`draft`) §7.1 gives each kind of criterion its approach: `command` criteria run as written; `inspection` criteria by their checklists; no `automated-test` criterion; the criteria that read the whole run's records are verified at acceptance on the records as of the release candidate and re-run after release by `PRV-3`. `PRV-1` and `PRV-2` would check `FT-002` and `FT-001`'s closure if `RQ-04` option 1 is approved. Read before asking: [criteria.md](criteria.md) version 2 (methods confirmed by QA-2 in `Q-04` and QA-4 in `Q-07`), feature-workflow §2.11, §3.5.4, `FW-REL-003`. What the RFC lacks: QA's view on these choices before the RFC is set `ready`. Answer as `AG-COMMON-204` asks: the version reviewed, then each objection with its section, the problem and a proposed change, or the words "no objection" |
| Options | **1. No objection**: §7 stands as written. **2. Objections**, each naming the section, the problem and a proposed change; the Architect resolves each in version 2 of the RFC before it is set `ready` |
| Recommended answer | Option 1 |
| `blocking` | no |
| Provisional assumption | Option 1. An objection is resolved inside `ART-RFC` before `G-PLAN` and invalidates no other role's work (`AG-COMMON-104`) |
| Status | `answered` |
| Routed to instance | A QA instance picked by the owner (manual run). If `RQ-04` is answered with option 1, the QA session that re-confirms the reworded criteria can answer this Question in the same session |
| Answer, answered by, answer date | **Answered by QA, manual-run session QA-7, 2026-12-04 (same session as `Q-10`).** (1) **Option chosen: 2 (objections)**: 5 objections, none blocking; each is resolved inside `ART-RFC` version 2 before it is set `ready` (`AG-COMMON-104`). (2) **Version reviewed:** `ART-RFC` version 1 (`draft`) as stored at `028de4d`: §7.1, §7.2 (`PRV-1` to `PRV-4`), and §4 and §7.4 where they bear on §7; read against `ART-CRITERIA` version 3 (`draft`) and `D-09`. §4 itself is not reviewed here: it still words the four `LB-07` rows as unmet, and the Architect updates it after version 3 is approved (`D-09`, Artifacts affected). (3) **Does §7 still hold after `D-09`?** Its design holds: `command` criteria run as written, `inspection` criteria by their checklists, no `automated-test`, no build to run (the deliverables are Markdown), and the move of `SC-F-24` to `PRV-1`, of the `FT-001` part of `SC-F-11` and `SC-F-21` to `PRV-2`, is a check QA can run (`PRV-1` is the command of `SC-F-24` that QA-2 confirmed; `PRV-2` is an inspection of one file). It does not hold as written: §7 predates `D-09` and has the five defects of the table below. (4) **Effect on my artifacts:** none (no QA artifact changed). (5) **What the Architect does now:** write `ART-RFC` version 2 resolving `OB-1` to `OB-5`; `Q-08` blocks nothing meanwhile. The justification, the dry runs and the objections are in "Answer (continued) to `Q-08`" at the end of this journal, as part of this answer. |

---

## Q-09: Does the Code writer object to the contract and the delivery shape of `ART-RFC` version 1?

| Field | Value |
|---|---|
| `id` | `Q-09` |
| Asking role | Architect (manual-run session AR-1) |
| Addressee | Code writer (`FW-REF-TECH` participant for implementation feasibility; `FW-REF-PLAN` participant for size and order) |
| Phase | `FW-REF-TECH` |
| Date | 2026-12-04 |
| Question | Do you object to the implementability of the shared contract of `ART-RFC` version 1 ([rfc.md](rfc.md) §5, `C-1` to `C-4`) or to the delivery shape of `OPT-B` (§2: two increments, their scope, order and estimated sizes)? |
| Context | [rfc.md](rfc.md) version 1 (`draft`) §2 `OPT-B`, §5, §7.4. Points where the Code writer's view matters most: (a) the change-log increment needs two answers of the owner inside `FW-PROG-IMPL` (`C-2` adoption, `C-4` verdict), so its Code writer writes an `interruption` Handoff while each is pending; (b) the records increment edits `metrics.md` and `friction-log.md`, which the harness appends to meanwhile (`TR-4`); (c) the estimated sizes, 120 to 220 and 250 to 380 changed lines, against `P-INCREMENT-SIZE` (400). Read before asking: feature-workflow §3.4.1, §3.4.2, §4.9; [metrics.md](metrics.md) sessions; the `BG-001` Handoffs of CW-1 and CW-2. Asked now so that `FW-REF-PLAN` needs no second consultation on size and order (`AG-COMMON-103`). Answer as `AG-COMMON-204` asks |
| Options | **1. No objection**: the contract and the delivery shape stand. **2. Objections**, each naming the section, the problem and a proposed change (another split, another order, a contract element changed) |
| Recommended answer | Option 1 |
| `blocking` | no |
| Provisional assumption | Option 1. An objection is resolved in `ART-RFC` or `ART-PLAN` before `G-PLAN` (`AG-COMMON-104`) |
| Status | `open` |
| Routed to instance | The next Code writer instance the owner launches (manual run; `BC-SCH-002`). Under `FW-QST-006` it answers before starting new work. Routing updated by the Architect (AR-2, 2026-12-04): the Code writer of `INC-01`, before it claims ([plan.md](plan.md) §4, `P-6`), answering on the current versions `ART-RFC` version 2 (§2 `OPT-B`, §5) and `ART-PLAN` version 1 (§1), which carry the points (a) to (c) above with the changes listed in [rfc.md](rfc.md) "Changes from version 1"; until then the Architect proceeds on the provisional assumption (`TA-5`) |
| Answer, answered by, answer date | — |

---

## RQ-04: `D-AMEND-SCOPE` for FT-001: amend four approved criteria that cannot be met as worded (`LB-07`)

| Field | Value |
|---|---|
| `id` | `RQ-04` |
| Requesting role | Architect (manual-run session AR-1) |
| Date | 2026-12-04 |
| Gate or decision point | `D-AMEND-SCOPE`, proposed under `LB-07` ("A `must` criterion cannot be met by any option": the Architect proposes; after `G-SCOPE` the human owner decides). The Architect stopped under `AG-ARCH-201` |
| Item | `FT-001`; no increment (none exists) |
| To approve or decide | Whether `ART-CRITERIA` version 2 (approved by `D-08`) is amended on three points. **(A) `SC-N-04` (must)** cannot be met as worded by any option. Evidence: its command run "the same" on `items/BG-001/journal.md` prints one line, `-\| Routed to \| Assigned by the harness (...)`, removed in commit `2675b2c` when CW-1 rerouted `BG-001` `Q-01` to you. That is a routing field, which board-core §3.3 lets change, but the command excludes only lines starting `Routed to instance` (the label `FT-001` uses), and git history cannot be rewritten (`AG-COMMON-406`). Proposed wording: Statement "Given the journals of `FT-001` and `BG-001` have a git history, ..."; in the command, `-e '^-. Routed to'` instead of `-e '^-. Routed to instance'`. **(B) `SC-F-11`, `SC-F-24` and the `FT-001` part of `SC-F-21` (all must)** are true only after `FW-REL` (closure in activity 7, `FT-002` in activity 6) and `FW-DONE` (column Done). `FW-REV-ACCEPT-003` needs every `must` row `met`, `withdrawn` or `waived` before `G-RELEASE`, and "Verified at" of `ART-TRACE` can only be an increment or `acceptance` (feature-workflow §2.11), so no option makes them `met` when QA checks. Proposed: withdraw `SC-F-11` and `SC-F-24` (status `withdrawn`, citing the Decision); reword `SC-F-21` to `BG-001` only: "Given `BG-001` is Done, when its closure record is read, then its Outcome summary states that it is a first reference item of the evaluation set and gives its resolution" (method and pass condition limited to `items/BG-001/closure.md`, 1 of 1). Their checks move to the post-release verification checks `PRV-1` (`FT-002`) and `PRV-2` (`FT-001`'s closure) of [rfc.md](rfc.md) §7.2, which `FW-REL-003` requires to pass with evidence before `FT-001` leaves In Release. The goals stay covered: `GL-01` by `FW-REL-006` and `FW-DONE-001`, `GL-03` by `PRV-1`, `GL-05` by `PRV-2` and the reworded `SC-F-21`. **(C) `SC-F-07` (should)** accepts as the block of an `interruption` Handoff a missing tool, permission or environment, or a `Q-nn` ID; a stop on a decision point waits on a Request (`AG-COMMON-305`), as this session's Handoff waits on `RQ-04`. Proposed: "or a `Q-nn` or `RQ-nn` ID of the same journal" |
| Artifacts | [criteria.md](criteria.md) version 2 (`approved`, `97170d0`), rows `SC-F-07`, `SC-F-11`, `SC-F-21`, `SC-F-24`, `SC-N-04`. [rfc.md](rfc.md) version 1 (`draft`; new, uncommitted on `dfce193`: commit before answering, `FW-HUM-006`): §1.1 row "Journals as stored", §4 (rows marked **LB-07**), §7.2. Rules: feature-workflow §1.5 `LB-07`, §2.11, §3.5.4 `FW-REV-ACCEPT-003`, §3.7 `FW-REL-003`. Evidence command: `git log -p --format= -- items/BG-001/journal.md \| grep -E '^-[^-]' \| grep -vE -e '^-. Status' -e '^-. Routed to instance' -e '^-. Answer'` |
| Options | **1. Approve (A), (B) and (C) as proposed (recommended).** Consequence: `LB-07` to `FW-REF-CRITERIA`; the Product manager writes `ART-CRITERIA` version 3 (five rows); QA re-confirms the Verifiability of the three reworded rows (and can answer `Q-08` in the same session); `G-SCOPE` is requested again for version 3 (`FW-REF-103`); then an Architect session finishes `FW-REF-TECH` and `FW-REF-PLAN` and requests `G-PLAN`. Cost: about one Product manager and one QA session, and one more gate answer. 15 `must` criteria remain. **2. Approve (A) and (C); for (B) keep the criteria and plan a `D-WAIVER`** of `SC-F-11`, `SC-F-24` and the `FT-001` part of `SC-F-21` at acceptance, with `PRV-1` and `PRV-2` as compensating checks. Consequence: the same sessions and second `G-SCOPE` as option 1; three `must` rows end `waived`; `FW-REF-TECH-104` must then be read as met by a planned waiver, which no rule states. **3. Reject the amendment and decide `D-WAIVER` now** for `SC-N-04` (its `BG-001` part), `SC-F-11`, `SC-F-24` and the `FT-001` part of `SC-F-21`, compensated by `PRV-1` to `PRV-3`; `SC-F-07` stays as worded (a `should`, listed at `G-RELEASE` if not met). Consequence: no Product manager or QA session and no second `G-SCOPE`; the Architect resumes at once; four `must` criteria are waived before any work, and `FW-REF-TECH-104` is read as met by waivers (no rule states it). **4. Another wording or instruction** that you state |
| Recommendation | **Option 1.** (A) and (B) are defects of wording and of kind, not risks to accept: waiving them leaves in the approved definition of done criteria that no run can meet, and `FT-001` is to be kept as a reference item of the evaluation set. Option 1 follows `LB-07` as written. Option 3 is the cheapest (it saves two sessions and a gate answer) if the budget matters more to you |
| Provisional assumptions to confirm | None in this Request. `TA-1` and `TA-2` of [rfc.md](rfc.md) §9 go to `G-PLAN`; they need your action now (below) |
| For your attention, not decided here | (1) **`BG-001`'s change line `fix/BG-001-inc-01` contains `FT-001`'s commits from `1172124` to `dfce193`** (created from this branch). Merged into `main` as it is, it would put `FT-001` on the trunk before its `G-RELEASE` and fail `SC-F-25` for good. `F-86` records your intent to integrate it into this branch, which plays the trunk, so that it reaches `main` with the run; keep to that intent, or rebuild its release candidate from `main` (`TR-1`, `TA-1`, confirmed at `G-PLAN`). (2) `BG-001`'s closure must name it a first reference item of the evaluation set (`D-07` (3)); nothing in `BG-001`'s records says so (`TR-2`, `TA-2`). (3) Owner time is still unrecorded; `SC-F-15` needs it per working day and item from 2026-12-03 (`TR-5`) |
| Continues meanwhile | `ART-RFC` version 1 stays `draft`; `Q-08` (QA) and `Q-09` (Code writer), both non-blocking; `BG-001` |
| Blocked meanwhile | The exit of `FW-REF-TECH` (`FW-REF-TECH-003`, `FW-REF-TECH-104`); `FW-REF-PLAN` (its entry criterion needs `ART-RFC` `ready`); `G-PLAN` |
| Response window | Project default (`P-GATE-WINDOW`, 2 working days) |
| Decision points folded into it | None; in option 3 only, `D-WAIVER` for the four criteria named |
| Status | `answered` |
| Answer | Verbatim, from David Terranova (human owner), received in the Claude Code conversation on 2026-12-04:<br><br>"option 1, follow your recommendations, I spent around 1,5h yesterday"<br><br>**Option 1**, as recommended by the Architect and the harness: (A), (B) and (C) approved as proposed. Recorded as `D-09`. The owner-time part of the answer is recorded in [metrics.md](metrics.md) |

---

## Handoff: `FW-REF-TECH` interruption, 2026-12-04

| Field | Value |
|---|---|
| Phase | `FW-REF-TECH` |
| Role and instance | Architect, manual-run session AR-1 (tier `deep`, as the harness states; `AG-COMMON-804`). Open Lessons for the Architect or `all`: none (`LS-01` to `LS-03` are the Product manager's; `BG-001` has none). Claim on `FW-REF-TECH` recorded in `ART-ITEM` `claims` at the start of the session, released by this entry (`FW-RES-007`) |
| Date | 2026-12-04 |
| Reason | `interruption`: stop under `AG-ARCH-201`. Four `must` criteria cannot be met as worded by any option (`SC-N-04`, `SC-F-11`, `SC-F-24`, the `FT-001` part of `SC-F-21`), so `FW-REF-TECH-003` and `FW-REF-TECH-104` cannot hold; the amendment is proposed in `RQ-04` (`D-AMEND-SCOPE`, `LB-07`), awaiting the owner. No RFC work remains that does not depend on the answer. `Q-08` and `Q-09` are open and non-blocking |
| Transition | None. `LB-07` (`FW-REF-TECH` → `FW-REF-CRITERIA`) is proposed in `RQ-04`; after `G-SCOPE` it is the owner's to decide, and the owner's Decision records it (`FW-GEN-006`) |
| Work done | (1) Read the four sources (`AG-COMMON-001`): `ART-ITEM`; the latest Handoffs (`FW-REF-CRITERIA` interruption (second) of PM-3 and exit of PM-4, in full), `RQ-03`, `D-03`, `D-04`, `D-07`, `D-08`; no open Question; [brief.md](brief.md) version 3, [product.md](product.md) version 3, [criteria.md](criteria.md) version 2 in full; [metrics.md](metrics.md) in full; [friction-log.md](friction-log.md) header and all rows by script, `F-55` to `F-81` read; `PROJECT-CONTEXT.md`; `BG-001` read only (`item.md`, journal from `D-02`). Rules read in full: architect role file; agents README §3.1 to §3.7; feature-workflow §2.1, §2.2, §2.9 to §2.11, §3 intro, §3.3, §3.3.4, §3.3.5, §3.4 to §3.8, §4.1, §4.3, §4.4, §4.7, §4.8, §4.9, §1.5; board-core §3.1 to §3.4, §4, §5, §7, §12; the `rfc-reviewer` checklist. (2) Entry criteria of `FW-REF-TECH` met: `ART-PRODUCT` version 3 `approved`, `ART-CRITERIA` version 2 `approved` (`D-08`), claim recorded. (3) Ran in this session: the commands of `SC-F-14`, `SC-F-25`, `SC-N-01`, `SC-N-02` (no output each) and `SC-N-04` (nothing for `FT-001`, one line for `BG-001`); the text search of `SC-F-06` over both journals (7 rule IDs missing from `Where`); git checks on `main`, the branches and `fix/BG-001-inc-01`. (4) Wrote [rfc.md](rfc.md) version 1, `draft`, every section of §2.9 (a full RFC: class M, `FW-CPX-004`): context with sources, `OPT-A` (least change) and `OPT-B` (recommended), declined variants, recommendation with trade-offs, component boundaries, `AG-ARCH-008` answers, coverage of the 31 `active` criteria, shared contract `C-1` to `C-4`, impact analysis and risks `TR-1` to `TR-8`, test strategy, rollout with `PRV-1` to `PRV-4`, rollback, lines, deviations (none), assumptions `TA-1` and `TA-2`; Decision empty. (5) Wrote `Q-08` (QA) and `Q-09` (Code writer), both non-blocking, and `RQ-04`. (6) `ART-ITEM`: claims, active sub-phases, artifact index, open gate |
| Step, attempts, hypothesis (`AG-COMMON-306`) | Step: the check of `FW-REF-TECH-003` and `-104` on §4 of the RFC. Attempt 1: each `must` criterion read against `OPT-B` and against the records and rules its pass condition reads; result: the four criteria above fail as worded under every option (evidence in `RQ-04`). No second attempt: no option changes the result. Hypothesis: defects of the criteria's wording (`SC-N-04`) and of their kind (the item's own closure and follow-up as acceptance criteria), not of the option. Next action: the owner answers `RQ-04` |
| Work remaining | (1) Owner: answer `RQ-04`. (2) On option 1 or 2: the owner records `LB-07`; a Product manager session writes `ART-CRITERIA` version 3; QA re-confirms the reworded rows (and answers `Q-08`); `G-SCOPE` again. On option 3: none of that. (3) A Code writer answers `Q-09`; QA answers `Q-08`. (4) An Architect session resumes `FW-REF-TECH`: §4 updated for the decision, `Q-08` and `Q-09` objections resolved (RFC version 2), the `rfc-reviewer` self-check of `AG-ARCH-008` run to completion, status `ready`, exit Handoff; then `FW-REF-PLAN`: `items/FT-001/plan.md` and `items/FT-001/trace.md` (`ART-TRACE` is produced for every class, §2.11), the delivery shape of `OPT-B` as the starting point, class re-evaluated (two increments: `L1` false), and the `G-PLAN` Request listing `TA-1`, `TA-2` |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, HEAD `dfce193` at the start and `b5f9620` at the end (the brief named `ff55831`; `f24a223`, `bb81d3d`, `dfce193` and `b5f9620`, harness commits made by other sessions, change only `BG-001` files and rows of `FT-001`'s `metrics.md` and `friction-log.md`; none touches a file this session wrote). Uncommitted (agents do not commit in this run): new `items/FT-001/rfc.md`; edited `items/FT-001/item.md`, `items/FT-001/journal.md`. No scratch line: no option needed throwaway code. No process or environment started. `plan.md` and `trace.md` not created |
| Known issues | Friction, proposed changes not applied (rules frozen). For `SC-F-06`, every rule ID below needs a `Where` cell. (1) `FW-REV-ACCEPT-003`, feature-workflow §2.11, `LB-07`: criteria true only after release (the item's own closure, Done, a follow-up item) pass `G-SCOPE` and can never be `met` at acceptance; "Verified at" has no value after acceptance, and `LB-07` does not say whether "cannot be met" counts the time of the check. Proposed: `FW-REF-CRITERIA` requires every criterion to be checkable by `FW-REV-ACCEPT`, and outcomes after release go to the post-release checks of `ART-RFC` (`FW-REL-003`). (2) Board-core §3.3: entry field labels are free text (`Routed to` in `BG-001`, `Routed to instance` in `FT-001`), so a command over the history breaks on wording (`SC-N-04`). Proposed: one fixed label set per entry type. (3) `FW-REF-PLAN` entry criteria ("`ART-RFC` is `ready`") against `FW-REF-102` and `FW-GEN-004` ("MAY start on draft inputs"): AR-1 followed the entry criterion and did not start `FW-REF-PLAN`. Proposed: one wording. (4) Feature-workflow §2.11, column Increments ("at least one `INC` ID"): criteria delivered by no increment (`SC-F-09` true before the plan; `SC-F-10` by `BG-001`; `SC-F-14`, `SC-F-25` constraints on every increment; `SC-F-01`, `SC-F-02` by every session) have no true value. Proposed: allow "none" with the phase, item or constraint that delivers it. (5) `FW-PROG-001`, `FW-REV-ACCEPT-102`, `FW-RFR-101`: with the records stored on the integration line (`PRD-STO-06`), every journal entry changes the line after the release candidate and in Ready for Release (the `G-RELEASE` Decision itself); and an integration line that already holds the records cannot have the approved refinement artifacts as its first revision. Proposed: records on a board line apart from the integration line, or record-only changes exempt by rule. (6) Feature-workflow §3.4.1 Activities ("Create the change line from the head of the integration line") with bug-workflow §2 ("Integration line, for a single increment: the change line"): no rule says from which revision a class S change line starts; `fix/BG-001-inc-01` started from `FT-001`'s branch and carries its commits toward the trunk (`TR-1`); a recurrence of `F-86`, adding the risk to `SC-F-25`. Proposed: a class S change line starts from the trunk; records stay on the board line. (7) `FW-RES-003`: a Decision of one item (`FT-001` `D-07` (3)) sets what another item's artifact must hold (`BG-001`'s closure), and nothing carries it there (`TR-2`). Proposed: the harness copies a cross-item Decision into the other item's journal. (8) `FW-REF-TECH-104`: no rule says whether a `waived` `must` criterion counts as met for the recommended option (options 2 and 3 of `RQ-04`). Proposed: state it. (9) `FW-REF-103`, `FW-GEN-007`: a wording-only amendment of approved criteria needs a Product manager session, a QA session and a full `G-SCOPE` again. Proposed: the `D-AMEND-SCOPE` Decision re-approves the rows QA re-confirms. (10) `AG-COMMON-305` with `SC-F-07`: a stop on a decision point waits on a Request, which `SC-F-07` does not accept as the block; and "`RQ-04`" contains "`Q-04`", a false match for a text search. Proposed: `SC-F-07` amendment (C) of `RQ-04`; IDs matched as whole words. Not friction: (11) the harness's brief said "ask a Question"; a decision point is asked as a Request (`AG-COMMON-305`), so `RQ-04` is a Request. (12) For the sessions table: AR-1's outcome is `interruption`, cause `item` (criteria wording) and `harness` (issues (1), (5), (6)) (`SC-F-26`). (13) Not verified (`AG-COMMON-606`): the `rfc-reviewer` self-check of `AG-ARCH-008` was walked over version 1 but not run to completion, because the RFC cannot be `ready` before `RQ-04`; the estimates of size and session count are estimates, not measurements |
| Next action | Owner: (a) commit the working tree; (b) answer `RQ-04` and record the Decision (and `LB-07` on option 1 or 2); (c) act on the three points "For your attention" of `RQ-04` (`BG-001`'s release candidate, `BG-001`'s closure statement, owner time), before `BG-001` reaches `G-RELEASE`; (d) route `Q-08` to a QA instance and `Q-09` to a Code writer instance; (e) then launch the sessions that `RQ-04`'s answer calls for, ending with an Architect session to finish `FW-REF-TECH`, run `FW-REF-PLAN` and request `G-PLAN` |

Status of the exit criteria of `FW-REF-TECH` on [rfc.md](rfc.md) version 1 as stored (for the next instance; not an exit):

| ID | Result | Where to check |
|---|---|---|
| `FW-REF-TECH-001` | met for every section of §2.9 that class M requires, Decision excepted; Criteria coverage depends on `RQ-04` | [rfc.md](rfc.md) §1 to §9 |
| `FW-REF-TECH-002` | met: `ART-CRITERIA` version 2 and `ART-PRODUCT` version 3 `approved` (`D-08`); `ART-DESIGN` skipped (`D-03`); the RFC names the versions | [rfc.md](rfc.md) header |
| `FW-REF-TECH-003` | **not met**: every `active` criterion is listed (31 rows), but the recommended option is not "met" for `SC-N-04`, `SC-F-11`, `SC-F-24`, `SC-F-21` | [rfc.md](rfc.md) §4; `RQ-04` |
| `FW-REF-TECH-004` | not applicable: not security-sensitive | [criteria.md](criteria.md) §3 |
| `FW-REF-TECH-005` | met: `Q-08` and `Q-09` are non-blocking; `RQ-04` is a Request | this journal |
| `FW-REF-TECH-006` | **not met**: status `draft` | [rfc.md](rfc.md) header |

Self-verification (`AG-COMMON-601` to `AG-COMMON-604`): [rfc.md](rfc.md) was re-read as stored, section by section, and corrected (a pipe character that split a table row, two wrong section pointers, examples marked illustrative). By script in this session: every table row of `rfc.md`, `item.md` and these entries has the cell count of its table; the 74 rule IDs cited in `rfc.md`, these entries and `item.md` occur in `docs/`; the 98 item IDs cited (`SC`, `SCN`, `IS`, `OS`, `GL`, `A`, `Q`, `D`, `RQ`, `F`, `TA`, `TR`, `C`, `PRV`, `OPT`) occur in the item files; the ten commits cited exist (`git cat-file -t`). The `Question` and `Context` fields of `Q-08` and `Q-09` hold none of the trigger words of `SC-F-06` and do not cite `FW-RES-005`. What was not verified is in Known issues (13).

---

## D-09: `D-AMEND-SCOPE`: four criteria amended (`LB-07`)

| Field | Value |
|---|---|
| `id` | `D-09` |
| Date | 2026-12-04 |
| Decided by | David Terranova (human owner), in the Claude Code conversation: "option 1, follow your recommendations" (answer recorded verbatim in `RQ-04`) |
| Kind | `D-AMEND-SCOPE` |
| Statement | `ART-CRITERIA` version 2 (approved by `D-08`) is amended as `RQ-04` proposes. **(A)** `SC-N-04`: the Statement names the journals of `FT-001` and `BG-001`, and the command excludes `-e '^-. Routed to'` instead of `-e '^-. Routed to instance'`. **(B)** `SC-F-11` and `SC-F-24` are `withdrawn` citing this Decision; `SC-F-21` is reworded to `BG-001` only, as `RQ-04` words it. The parts of (B) true only after release are checked by the post-release checks of `ART-RFC` (`PRV-1`, `PRV-2`). **(C)** `SC-F-07` accepts an `RQ-nn` of the same journal as the named block, as `RQ-04` proposes |
| Rationale | Owner's answer, following the recommendation. (A) and (B) are defects of wording and of kind, found at `FW-REF-TECH` (`F-94`, `F-95`): no option can meet them as worded. The harness re-ran the command of (A) and confirmed the one failing line (removed in `2675b2c`) |
| Transition | `LB-07` to `FW-REF-CRITERIA`: the Product manager writes `ART-CRITERIA` version 3; QA re-confirms the Verifiability of the reworded rows; `G-SCOPE` is requested again for version 3 (`FW-REF-103`). Then the Architect resumes `FW-REF-TECH` and `FW-REF-PLAN` |
| Artifacts and versions affected | `ART-CRITERIA` version 2 → 3 (rows `SC-F-07`, `SC-F-11`, `SC-F-21`, `SC-F-24`, `SC-N-04`). `ART-RFC` version 1 (`draft`) §4 to be updated by the Architect after version 3 is approved |
| Related | `RQ-04`; `D-08`; `F-94`, `F-95`, `F-102` |

---

## Q-10: Confirm the verifiability of the 3 rows of `ART-CRITERIA` version 3 reworded by `D-09`

| Field | Value |
|---|---|
| `id` | `Q-10` |
| Asking role | Product manager (manual-run session PM-5) |
| Addressee | QA (`FW-QST-003`: verifiability goes to QA; `FW-REF-CRITERIA-004`) |
| Phase | `FW-REF-CRITERIA` (re-entry, `D-09`) |
| Date | 2026-12-04 |
| Question | For each of the 3 rows of [criteria.md](criteria.md) version 3 that `D-09` reworded (`SC-F-07`, `SC-F-21`, `SC-N-04`), can you write the verification steps from the criterion alone, with the method it names? Write the Verifiability field (`confirmed` with the date) or object. The 2 `withdrawn` rows (`SC-F-11`, `SC-F-24`) and the 26 other `active` rows are word for word as in version 2 and keep your confirmation of 2026-12-03 (`Q-04`, `Q-07`): they are not asked again |
| Context | Looked in: `RQ-04` and `D-09` (the wordings the owner approved, which this version applies as proposed), [criteria.md](criteria.md) version 3 (`draft`) against version 2 (`git diff` on the working tree over `7cd80b5`), [rfc.md](rfc.md) version 1 §7.2 (`PRV-1`, `PRV-2`), both journals. What changed in each row: **`SC-N-04`**: the Statement names both journals; the command excludes `-e '^-. Routed to'` instead of `-e '^-. Routed to instance'`; method and pass condition (no output) unchanged. **`SC-F-07`**: the block may also be an `RQ-nn` ID of the same journal; the pass condition now says how an ID is read, as a whole token (`Q-` or `RQ-` then digits, no letter, digit or hyphen before it, no digit after it), so that `RQ-04` is the Request and is not read as the Question `Q-04`; an ID counts when the same journal has an entry with that heading. **`SC-F-21`**: limited to `BG-001`: Given `BG-001` is Done, its Outcome summary in `items/BG-001/closure.md` holds "reference item", "evaluation set" and its resolution value, 1 of 1; the `FT-001` part moves to `PRV-2`. Run once by me, as a dry run and not as verification: the amended `SC-N-04` command prints nothing for either journal on the committed history at `7cd80b5` (exit status 1 from the last `grep`); the token pattern of `SC-F-07` applied to the `Reason` field of the 3 `interruption` Handoffs of `FT-001` written so far and the 1 of `BG-001` finds `Q-04`, `Q-07`, `RQ-04` with `Q-08` and `Q-09`, and `Q-02`, each as a whole token. **Test first:** (a) the token pattern of `SC-F-07`; (b) the clause "same journal" of `SC-F-07` (a heading `## Q-nn` or `## RQ-nn`); (c) `SC-F-21`: `items/BG-001/closure.md` does not exist yet (`BG-001` is not Done), so the steps can be written but not run today. Answer as `AG-COMMON-204` asks: the version reviewed, then each objection with its section, the problem and a proposed change, or the words "no objection". This answer can be given in the same session as `Q-08` (non-blocking, from the Architect) |
| Options | **1. Confirm each row that passes `AG-QA-001`, and object to each that does not, by criterion ID, section and proposed wording (recommended).** Consequence: a row with an objection is reworded once more by the Product manager and asked again, for that row only, and the second `G-SCOPE` waits. **2. Return the 3 rows as not verifiable, with a reason.** Consequence: the Product manager reports it to the owner, because `D-09` approved these wordings; the wording is then a new scope amendment (`D-AMEND-SCOPE`) |
| Recommended answer | Option 1, because each pass condition is a command output, a count on a named record, or a pattern applied to named fields |
| `blocking` | yes: `FW-REF-CRITERIA` cannot exit without it (`FW-REF-CRITERIA-004`, `FW-REF-CRITERIA-007`). The Product manager continues nothing else in this phase (`FW-QST-004`); `G-SCOPE` is not requested before it |
| Provisional assumption | none (blocking) |
| Status | `answered` |
| Routed to instance | A QA instance picked by the owner (manual run): the owner launches a QA session for `FW-REF-CRITERIA` |
| Answer, answered by, answer date | **Answered by QA, manual-run session QA-7, 2026-12-04.** (1) **Option chosen: 1** (confirm each row that passes `AG-QA-001`). (2) **Version reviewed:** `ART-CRITERIA` version 3 (`draft`) as stored at `028de4d`, rows `SC-F-07`, `SC-F-21` and `SC-N-04`, read against `RQ-04`, `D-09`, [rfc.md](rfc.md) version 1 §4 and §7.2, both journals, [metrics.md](metrics.md), [friction-log.md](friction-log.md), feature-workflow §2.8, §2.11, `FW-REV-ACCEPT` and `FW-REL`. (3) **Result: 3 confirmed, no objection**: `SC-F-07`, `SC-F-21`, `SC-N-04`. For each row I also asked when it can be true and whether QA can hold evidence for it at `acceptance` (`FW-REV-ACCEPT-003`, `F-94`): `SC-F-07` and `SC-N-04` yes, on the records as of the release candidate; `SC-F-21` yes, but only once `BG-001` is Done (a precondition that no rule sets and that the plan must record: see the continuation). (4) **Where written:** the Verifiability field of those 3 rows of [criteria.md](criteria.md) (`confirmed 2026-12-04`). (5) **Effect on my artifacts:** that field of 3 rows only. With the 26 rows confirmed earlier and the 2 `withdrawn` rows, all 29 `active` criteria are `confirmed` (`FW-REF-CRITERIA-004`). The header, the Status line and the Verifiability sentences of `criteria.md` still say "pending QA (`Q-10`)": they are the Product manager's to update (`FW-ART-004`). (6) **What the Product manager does now:** one finding concerns another row, not these three: **`SC-F-15`** (`must`, confirmed by QA-4 in `Q-07`) reads the owner time of both items "at Done"; `FT-001` is never Done when QA checks (acceptance comes before `FW-REL`, and no post-release check runs after Done), so QA could not set it `met` as worded and would leave it `pending` (`AG-QA-008`). I propose rewording "at Done" to "at the date of `ART-ACCEPT`" now, before the second `G-SCOPE` (QA then confirms that row, as one more Question), or the owner states the reading at `G-SCOPE`; I have not changed the row (`AG-QA-102`). Then re-read `criteria.md` as stored, set it to `ready`, exit `FW-REF-CRITERIA`. The procedure of each row, the timing check and the other `must` rows are in "Answer (continued) to `Q-10`" at the end of this journal, as part of this answer. (7) **Dry runs:** read-only, to check that the commands are well-formed, not a verification of any criterion (`AG-COMMON-606`): listed at the end of that continuation. |

---

## Handoff: `FW-REF-CRITERIA` interruption (third), 2026-12-04

| Field | Value |
|---|---|
| Phase | `FW-REF-CRITERIA` (re-entry by `LB-07`, `D-09`) |
| Role and instance | Product manager, manual-run session PM-5 (tier `standard`; role declared first; open Lessons `LS-01` to `LS-03` applied as guidance). Claim on `FW-REF-CRITERIA` recorded in `ART-ITEM` `claims` at the start of the session, released by this entry (`FW-RES-007`) |
| Date | 2026-12-04 |
| Reason | `interruption`: a blocking Question to QA is open, `Q-10` (re-confirmation of the three reworded rows, `FW-REF-CRITERIA-004`); no work that does not depend on it remains (`FW-QST-004`, `AG-COMMON-105`). The exit cannot come first: `FW-REF-CRITERIA-004` needs QA's confirmation, and `G-SCOPE` is requested only after the exit (`FW-REF-CRITERIA-004`, `FW-REF-103`) |
| Transition | none |
| Work done | (1) Read the four sources, limited to the task: `ART-ITEM`; the latest Handoffs (PM-3, PM-4 for the format, AR-1 in full), `RQ-04` in full, `D-08`, `D-09`, `Q-07`, `Q-08`, `Q-09`; [criteria.md](criteria.md) version 2 in full; `product.md` only for `SCN-01`, `SCN-08`, `SCN-14`, `SCN-18`; [rfc.md](rfc.md) §4 and §7.2 by grep (`PRV-1` to `PRV-4`, rows of the five criteria); rules: the Product manager role file in full, agents README `AG-COMMON-001` to `-004`, `-101` to `-106`, `-201` to `-205`, `-301` to `-306`, `-601` to `-606`, feature-workflow §2.8, §3.3.3 (`FW-REF-CRITERIA`), `FW-GEN-001` to `-009`, `FW-REF-103`, `LB-07`, `D-AMEND-SCOPE` rows, board-core §3.3 entry table. No open Question was routed to the Product manager (`Q-08` is QA's, `Q-09` the Code writer's). (2) Applied exactly `D-09` to [criteria.md](criteria.md), now **version 3**, status `draft`. Five rows changed, nothing else: **`SC-N-04`** (A): Statement names both journals, command uses `-e '^-. Routed to'`; Verifiability pending. **`SC-F-11`** and **`SC-F-24`** (B): `withdrawn` by `D-09` (marked at the start of the Statement cell; text of version 2 and confirmation kept, §2.8: never deleted). **`SC-F-21`** (B): reworded to `BG-001` only as `RQ-04` words it (method: `inspection` of `items/BG-001/closure.md`, Outcome summary; pass condition 1 of 1); Verifiability pending. **`SC-F-07`** (C): accepts `Q-nn` or `RQ-nn` of the same journal, with a token rule that keeps `RQ-04` from being read as `Q-04`; Verifiability pending. Header (version, status, author, date, based on), a "Changes from version 2" paragraph, the intro of section 1, three coverage rows (`SCN-01`, `SCN-08`, `SCN-18`) and the priorities sentence updated. (3) Counts: **29 `active`** (15 `must`, 14 `should`), **2 `withdrawn`** (`SC-F-11`, `SC-F-24`), 31 rows; Verifiability `confirmed` on 26 of the 29 `active` rows (plus the 2 withdrawn, unchanged), `pending QA (Q-10)` on 3. (4) Wrote `Q-10` (QA, blocking). (5) `ART-ITEM` updated: claims, active sub-phases, artifact index, open gate. Not written: the `G-SCOPE` Request (not before QA confirms); `ART-RFC` §4 (the Architect's, after approval of version 3) |
| Work remaining | (1) QA answers `Q-10` (and may answer `Q-08` in the same session). (2) A Product manager session: processes the answer (`FW-QST-006`, `FW-QST-007`), resolves any objection, re-reads [criteria.md](criteria.md) as stored, sets it to `ready`, writes the exit Handoff of `FW-REF-CRITERIA` with the nine exit criteria, then writes the second `G-SCOPE` Request (`FW-REF-103`; `AG-PM-101`: versions, three classifications with evidence, provisional assumptions: none) and ends the session. (3) Owner answers `G-SCOPE`; the harness sets version 3 `approved`. (4) An Architect session resumes `FW-REF-TECH` (§4 of the RFC updated for version 3) then `FW-REF-PLAN`. (5) Records the owner or harness completes, from the Handoffs above: unchanged by this session |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, HEAD `7cd80b5`. Edited, uncommitted (agents do not commit in this run, `F-15`, `F-49`): `items/FT-001/criteria.md` (version 3), `items/FT-001/item.md`, `items/FT-001/journal.md` (`Q-10` and this entry appended). Version 2 of the criteria is `git show 7cd80b5:items/FT-001/criteria.md`. No scratch line; no process or environment started; scratch files for edits only under the session scratchpad, outside the repository. `items/BG-001/`, `docs/` and `.worktrees/` untouched |
| Known issues | Friction, proposed changes not applied (rules frozen). For `SC-F-06`, every rule ID below needs a `Where` cell: of the IDs below, only `FW-REF-CRITERIA-002` has none yet. (1) `FW-REF-CRITERIA-002` with `LB-07`: the rule asks that every in-scope scenario is referenced by at least one functional criterion; withdrawing `SC-F-24` leaves `SCN-18` with no `active` criterion, and the rule does not say whether a `withdrawn` criterion still references it. This session kept `SC-F-24` in the coverage row, marked `withdrawn`, and named the post-release check `PRV-1` (`Chosen`, for the owner to read). Proposed: say that a scenario whose criteria are all `withdrawn` by a Decision is covered by the post-release check that Decision names. (2) `FW-ART-004` with `FW-REF-CRITERIA-004` (recurrence of `F-46`): rewording a row means the Product manager overwrites a cell that only QA may write (`confirmed` back to `pending QA`), because no rule says how a stale confirmation is reset; done here as in version 2. Proposed: the amendment of a row clears its Verifiability by rule, and says who does it. (3) `FW-REF-103` (recurrence of `F-101`): a wording-only amendment approved by the owner (`D-09`) still needs this session, a QA session and a second `G-SCOPE`; the owner has already read the wordings in `RQ-04`. Proposed as in `F-101`. (4) `AG-COMMON-305` with `SC-F-07` (recurrence of `F-102`): the substring trap (`RQ-04` contains `Q-04`) is handled in the pass condition by a token rule; prefixes that are not substrings of each other would remove it. (5) Section 2.8 gives the criterion a `Status` field, but the artifact's table has no `Status` column and the item's tables carry it in the intro of the section; a `withdrawn` row therefore carries it at the start of its Statement cell. Proposed: a `Status` column in the table of `ART-CRITERIA`. (6) `AG-COMMON-302` (recurrence of `F-15`, `F-49`): "nothing uncommitted" cannot hold, since the run forbids agents to commit. Not verified (`AG-COMMON-606`): that any pass condition is met by the records (acceptance's work); that QA can write the steps for the three rows (that is `Q-10`); the amended `SC-N-04` and the `SC-F-07` pattern were run once each by me, dry runs |
| Next action | Owner: (a) launch a QA session for `Q-10` (role file `docs/agents/qa.md`, phase `FW-REF-CRITERIA`, procedure A, the 3 rows only; it may answer `Q-08` in the same session); (b) add `FW-REF-CRITERIA-002` to a `Where` cell of the friction log (new entry from Known issues (1)), and a sessions-table row for PM-5 with outcome `interruption` (waiting on QA, `Q-10`) and cause `harness` (Known issues (1) to (3)) (`SC-F-26`); (c) commit the working tree; (d) after QA, launch a Product manager session to finish `FW-REF-CRITERIA` and write the second `G-SCOPE` Request |

Status of the exit criteria of `FW-REF-CRITERIA` on [criteria.md](criteria.md) version 3 as stored (for the next instance; not an exit):

| ID | Result | Where to check |
|---|---|---|
| `FW-REF-CRITERIA-001` | met on the file as stored: sections 1 to 4 present; 31 rows, each with 7 (functional) or 8 (non-functional) cells, none empty (script run in this session) | [criteria.md](criteria.md) §1, §2 |
| `FW-REF-CRITERIA-002` | met if a `withdrawn` criterion still references its scenario (`SCN-18` has only `SC-F-24`, `withdrawn`); the 18 scenarios all appear in the Source column or the coverage table | [criteria.md](criteria.md) §1, §4; Known issues (1) |
| `FW-REF-CRITERIA-003` | met: unchanged, 10 of 10 categories | [criteria.md](criteria.md) §2 |
| `FW-REF-CRITERIA-004` | **not met**: 26 of 29 `active` rows `confirmed`; `SC-F-07`, `SC-F-21`, `SC-N-04` pending (`Q-10`) | [criteria.md](criteria.md) §1, §2; `Q-10` |
| `FW-REF-CRITERIA-005` | met: unchanged, `security-sensitive` no, no surface matched | [criteria.md](criteria.md) §3 |
| `FW-REF-CRITERIA-006` | met: `ART-PRODUCT` version 3 `approved` (`D-08`); `ART-DESIGN` skipped (`D-03`) | [product.md](product.md) header; `D-03` |
| `FW-REF-CRITERIA-007` | **not met**: `Q-10` is `open` and `blocking` | this journal |
| `FW-REF-CRITERIA-008` | met: 15 `must` among the `active` rows (script count) | [criteria.md](criteria.md) §1, §2 |
| `FW-REF-CRITERIA-009` | **not met**: status `draft` | [criteria.md](criteria.md) header |

Self-verification (`AG-COMMON-601` to `AG-COMMON-604`), by script and command in this session on the files as stored: [criteria.md](criteria.md) has 31 `SC` rows, each with the cell count of its table (7 or 8), 29 `active` (15 `must`, 14 `should`), 2 `withdrawn`, 3 `pending QA (Q-10)`, 28 `confirmed` (26 `active` plus the 2 `withdrawn`); the 80 item IDs it cites (`SCN`, `SC`, `IS`, `OS`, `GL`, `NG`, `RK`, `A`, `Q`, `D`, `RQ`, `LS`, `F`, `PRV`) each have a definition in the item's files, `Q-10` included once this entry is appended; the rule IDs cited in [criteria.md](criteria.md), `Q-10` and this entry occur in `docs/`; `git diff -U0` of [criteria.md](criteria.md) shows only the header rows, the new paragraph, the intro of section 1, the five rows, three coverage rows and the priorities sentence. The amended `SC-N-04` command, run on both journals at `7cd80b5`: no output for `FT-001`, none for `BG-001`, exit status 1 each (the version 2 command still prints the one `Routed to` line of `BG-001`). The `SC-F-07` token pattern on the `Reason` fields of the 4 `interruption` Handoffs of both journals written before this entry: `Q-04`; `Q-07`; `RQ-04`, `Q-08`, `Q-09`; `Q-02`.

---

## Answer (continued) to `Q-10`: procedures, timing, other `must` rows, dry runs

Part of the Answer field of `Q-10` (it does not fit in a table cell). QA-7, 2026-12-04, `ART-CRITERIA` version 3 (`draft`) at `028de4d`. **No objection** to `SC-F-07`, `SC-F-21` or `SC-N-04`.

*Common environment* (`AG-QA-001`): a shell with `git`, `grep`, `awk` and `perl` at the repository root, on the release candidate revision (the head of the integration line when QA starts acceptance, after `BG-001` is integrated); the data are the files each row names. Before any check the revision is recorded (`AG-QA-003`); each result gets the capture of `AG-QA-004` (command, output, revision). The deciding observation is the pass condition as written (`AG-QA-008`).

**Procedures**

- **`SC-F-07`** (`inspection`, text match on named fields). (1) In each of the two journals take the `Reason` row of every entry headed `## Handoff:`; keep those whose Reason begins with `interruption` (after an opening backtick), as QA-4 read it in `Q-07`. (2) Extract the ID tokens of the Reason with the pattern of the criterion written as look-arounds, `(?<![A-Za-z0-9-])(R?Q-[0-9]+)(?![0-9])` (perl). Written as the criterion gives it (`grep -E`), the pattern is right as a line test but, with `-o`, it consumes the delimiter and finds only the first of `Q-04,Q-08`; hence the look-arounds. (3) A token counts when the same journal has a line beginning `## ` and the token followed by a non-digit (`## Q-10: ...`). A token written after another item's ID (`FT-001` `Q-07` inside the journal of `BG-001`) is read as the other journal's and does not count. (4) A Reason with no counted token passes only when it names a tool, permission or environment as missing (clause unchanged from version 2). Decides `met`: every such Handoff passes (3) or (4): 0 failures. No `interruption` Handoff in either journal is a pass (the statement is conditional).
- **`SC-F-21`** (`inspection`). (1) Read `column` and `resolution` of `items/BG-001/item.md`. When `column` is not Done or `resolution` is `—`, the Given does not hold: the row stays `pending` and the reason is recorded; it is not met vacuously (`AG-QA-008`). (2) Take V, the `resolution` value (one of the six of `BC-TYP-002`; `released` expected). (3) In `items/BG-001/closure.md` take the text of the section Outcome summary up to the next section; join its lines, collapse whitespace, lower-case it. For a heading form: `awk '/^#+ .*Outcome summary/{f=1;next} /^#+ /{f=0} f' items/BG-001/closure.md` then `tr '\n' ' '`, `tr -s ' '`, `tr 'A-Z' 'a-z'`. (4) Search that text for `reference item`, `evaluation set` and V as a whole word. Decides `met`: the three are found (1 of 1). Readings: the closure is the record of `BG-001`, so the words are read as about `BG-001`; `reference items` contains `reference item` and counts; a phrase broken over two lines counts (hence step 3).
- **`SC-N-04`** (`command`). Environment: committed history only; an uncommitted edit is invisible. (1) Precondition: `git log --merges --oneline -- items/FT-001/journal.md items/BG-001/journal.md` prints nothing, or the diff of each merge to its first parent is read (`git diff <merge>^1 <merge> -- <journal>`), because `git log -p` shows no diff for a merge commit and the integration of `BG-001` into the branch may make one. (2) Run the command as written for `items/FT-001/journal.md`, then for `items/BG-001/journal.md`. (3) Read the content, not the status (`AG-COMMON-603`): the number of removed lines examined, `git log -p --format= -- <journal>` piped to `grep -cE '^-[^-]'`, is not zero. Decides `met`: no output for both journals. Blind spot, not an objection: a removed line that itself begins with `-` (a deleted `---` rule) is not listed by `^-[^-]`; there is none today.

**When can each row be true, and can QA hold the evidence at `acceptance`?** (`F-94`, `FW-REV-ACCEPT-003`)

- **`SC-F-07`**: true from the moment each `interruption` Handoff is written; the set grows until Done. At acceptance: yes, on the Handoffs up to the release candidate; those written later are re-checked by `PRV-3` (§7.1 lists it).
- **`SC-N-04`**: a property of committed history, checkable at any commit. At acceptance: yes, on the release candidate; `PRV-3` re-runs it (§7.1 lists it).
- **`SC-F-21`**: the closure of `BG-001` is issued by its release column (`BW-REL-102`) and `BG-001` is Done after it, so the row is first true when `BG-001` is Done. QA holds evidence at the acceptance of `FT-001` only if `BG-001` is Done by then. No rule requires it: the entry criteria of `FW-REV-ACCEPT` speak of the increments of `FT-001`. `ART-RFC` §2 `OPT-B` makes "`BG-001` Done" a dependency of the second increment, but it calls the delivery shape informative until `ART-PLAN` exists. Needed from the Architect: `ART-PLAN` or `ART-TRACE` records `acceptance` as "Verified at" for `SC-F-21` and `SC-F-10` and states "`BG-001` Done" as a precondition of the acceptance of `FT-001`; otherwise both rows are `pending` at acceptance and `FW-REV-ACCEPT-003` is not met.

**Other `must` rows**, same quick check (reading of the pass condition against the records it reads; not a verification). Verdict first: **no other row is true only after release**; one row cannot be observed by QA as worded, two depend on another actor's timing.

| Row | First true | Evidence at `acceptance` |
|---|---|---|
| `SC-F-03` | When a Request is answered | Yes, on the Requests answered up to the release candidate; the answer to `G-RELEASE` comes later (`PRV-3`) |
| `SC-F-04`, `SC-F-05`, `SC-F-06` | As each session, entry or Handoff is recorded | Yes, on the records to the release candidate |
| `SC-F-09` | Now (`BG-001` exists); the `G-PLAN` Decision it is compared with comes at `G-PLAN` | Yes |
| `SC-F-10` | When `BG-001` is Done | Only if `BG-001` is Done by then: same precondition as `SC-F-21` |
| `SC-F-12`, `SC-F-22` | When the owner answers the adoption and the verdict Questions (`C-2`, `C-4`) | Yes if the owner answers during the second increment; `SCN-06` and `SCN-09` of `product.md` word their Given as "at the end of their runs", while `ART-RFC` `C-1` (4) uses a cutoff: if the owner decides only at the end, both rows (and `SC-F-23`) would be true only after release. The owner confirms the timing at `G-PLAN` |
| `SC-F-13` | When the change log exists | Yes |
| `SC-F-14` | Always (command) | Yes (`PRV-4` repeats it after release) |
| **`SC-F-15`** | **Literally, at Done** (first alternative: "the sum ... of both items at Done") | **No, as worded**: `FT-001` is not Done at acceptance, and the post-release checks run before Done. Proposed wording: "at the date of `ART-ACCEPT`" in place of "at Done" (`BG-001` is Done by then). `ART-RFC` §7.1 already reads it "as of the release candidate" |
| `SC-F-19` | Cells hold values to date; complete after Done | Yes on the records to the release candidate (14 of 14 cells hold a value); the columns after it by `PRV-3`, as `ART-RFC` §4 says |
| `SC-F-25` | Before the trunk integration | Yes at the release candidate; it cannot hold after the integration, by design, so no `PRV` repeats it |

**Dry runs** (read-only, on `028de4d`; not a verification of any criterion, `AG-COMMON-606`). `SC-N-04`: the amended command printed nothing for `items/FT-001/journal.md` and nothing for `items/BG-001/journal.md`, exit status 1 each; control: the version 2 command (`Routed to instance`) prints the one `Routed to` line of `BG-001` (removed in `2675b2c`) and nothing for `FT-001`, so the pipeline can fail; removed lines examined: 21 and 9; no merge commit in the repository; no removed line beginning with `-`. `SC-F-07`: the perl extraction of procedure (1) to (3) on both journals found 5 `interruption` Handoffs (4 of `FT-001`, 1 of `BG-001`) naming `Q-04`; `Q-07`; `RQ-04`, `Q-08`, `Q-09`; `Q-10`; `Q-02`, each with a heading in its own journal; on synthetic strings `RQ-04` is read as `RQ-04` only, `XRQ-04`, `item-Q-04` and `FT-001-Q-04` find nothing, `Q-04,Q-08` finds both with the look-arounds. `SC-F-21`: not run on records: `items/BG-001/closure.md` does not exist, `BG-001` is In Progress with `resolution` `—`; the search of procedure (3) and (4) was tested on a synthetic file in the session scratchpad only (a line break inside "reference item" and a double space inside "evaluation set" were found).

---

## Answer (continued) to `Q-08`: objections to `ART-RFC` version 1 §7

Part of the Answer field of `Q-08`. QA-7, 2026-12-04, `ART-RFC` version 1 (`draft`) at `028de4d`, against `ART-CRITERIA` version 3 (`draft`) and `D-09`.

**Objections** (`AG-COMMON-204`: section, problem, proposed change; none blocking).

| No. | Section | Problem | Proposed change |
|---|---|---|---|
| `OB-1` | §7.1, rows 1 and 2 | Stale after `D-09`. Row 1 lists `SC-F-24` among the `command` criteria that QA runs "at review and at acceptance"; it is `withdrawn` and its command is `PRV-1`, run after release. Row 2 says "all others" are inspections, which takes in the `withdrawn` `SC-F-11`, and `SC-F-21` is now `BG-001` only | Row 1: `SC-F-09`, `SC-F-13`, `SC-F-14`, `SC-F-25`, `SC-N-01`, `SC-N-02`, `SC-N-04`. Row 2: "all other `active` criteria". Add: "`withdrawn` criteria (`SC-F-11`, `SC-F-24`) are not verified at acceptance; their checks are `PRV-2` and `PRV-1`" |
| `OB-2` | §7.2, `PRV-1`, `PRV-2`, `PRV-3` | No revision or line is named for the post-release checks (`AG-QA-003`). `PRV-3` runs "on the trunk revision after step 2 for the records added after the release candidate": after step 2 the trunk holds the release candidate, and those records (the `G-RELEASE` Request and Decision, the sessions since) are committed on the integration line (§7.4, "Where records are written"), not on the trunk; §7.2 plans no later merge, so `PRV-3` cannot see what it checks. `items/FT-002/` and `closure.md` are created at steps 3 and 4, after the integration, so `PRV-1` and `PRV-2` are in the same position | Each `PRV` names where it runs: `PRV-1` to `PRV-3` on the head of the integration line at the time of the check, revision recorded; `PRV-4` on `main`. Or add a step that brings the records to the trunk and say so |
| `OB-3` | §7.2, `PRV-2`; §7.1 row 4 | (a) `PRV-2` is weaker than the withdrawn `SC-F-11` (sections "present", no `Resolution` value or date) and does not read `column` or `resolution` of `item.md`, which `criteria.md` §4 (row `SCN-01`) says it does; it cannot, because the column Done is set after the exit of `FW-REL` (`FW-DONE-001`), after the check. (b) The closure of `FT-001` exists only after release, so two `should` rows read a file nobody checks: `SC-N-03` (six header fields of every `.md` file under `items/FT-001/`) and `SC-N-05` (IDs cited in the closure); neither is in `PRV-2`, and both are missing from the `PRV-3` list | `PRV-2` adds: `Resolution` section holds `released`, the date and the Decision ID; the six header fields (`SC-N-03`); every ID cited in `closure.md` has a definition (`SC-N-05`). §7.2 says that `column` and `resolution` of `item.md` are `FW-DONE-001`'s and no `PRV` checks them. The Product manager corrects the sentence of `criteria.md` §4 (row `SCN-01`) |
| `OB-4` | §7.1, row 4 | `SC-F-15` is listed as "verified at acceptance on the records as of the release candidate", but its pass condition reads owner time "at Done", which neither acceptance nor any `PRV` can observe (see `Q-10`, other rows) | Keep §7.1; the Product manager rewords the row ("at the date of `ART-ACCEPT`"), then QA confirms it. Until then QA leaves `SC-F-15` `pending` at acceptance |
| `OB-5` | §7.1, row 4; §9 | "Verified at acceptance on the records as of the release candidate" rests on the release candidate staying the head of the integration line: `FW-REV-ACCEPT-102` voids `ART-ACCEPT` on any later change, `FW-RFR-002` needs the candidate to be the head, and §7.4 writes every record on that line (`F-98`). Read literally, the `G-RELEASE` Request and Decision void the acceptance | Add a third assumption to §9 (`TA-1` and `TA-2` are the first two), for the owner at `G-PLAN`: in this run, commits after the release candidate that touch only item records (`items/`) do not void `ART-ACCEPT`; QA proves it at `G-RELEASE` and before the trunk integration with `git diff --name-only <RC> <head>` listing nothing outside `items/` |

**Not objected to:** the approach for `command` and `inspection` criteria; "no `automated-test`"; no build or preview (the deliverables are Markdown, `AG-QA-202` does not apply); the check-suite bullet (from the `G-RELEASE` of `BG-001`, `for c in checks/*.sh; do sh "$c" || exit 1; done`); the order of steps 3 to 6 of §7.2 (activities 3 to 6 of `FW-REL` may run together, and `PRV-1` needs `FT-002` and the Follow-ups section first); `PRV-1` and `PRV-4` as written, once `OB-2` names their revision.

**Dry runs** (read-only, `028de4d`; `AG-COMMON-606`): `PRV-4` printed nothing, but `main` is still `a426821`, so the result checks nothing yet; `PRV-1` was not run: `items/FT-002/` does not exist (expected before release); `PRV-2` and `PRV-3` were not run (no closure, no release).

---

## Handoff: `Q-10` and `Q-08` answered, consultation of QA-7, 2026-12-04

| Field | Value |
|---|---|
| Phase | `FW-REF-CRITERIA` (`Q-10`, re-entry by `LB-07`) and `FW-REF-TECH` (`Q-08`): consultation by QA; both phases belong to other roles, whose claims are not mine to release |
| Role and instance | QA, manual-run session QA-7 (tier `standard`; role declared first). Open Lessons for QA or `all`: none (`LS-01` to `LS-03` are the Product manager's) |
| Date | 2026-12-04 |
| Reason | `exit` of a consultation: QA-7 holds no claim and no phase. The Handoff records the answers and the one field of `ART-CRITERIA` that QA wrote (`FW-ART-004`) |
| Transition | None. No column change |
| Work done | Read the four sources (`AG-COMMON-001`), limited to the task: `ART-ITEM`; the Questions addressed to QA (`Q-10` blocking, `Q-08`), answered first (`AG-COMMON-201`); the QA role file; `AG-COMMON-201` to `-205`, `-301` to `-304`, `-601` to `-606`; feature-workflow §2.8, §2.11, `FW-REV-ACCEPT`, `FW-REF-CRITERIA`, `FW-REL`; [criteria.md](criteria.md) in full; `Q-04`, `Q-07`, `RQ-04`, `D-09`, `Q-08`, `Q-10` and the Handoffs of AR-1 and PM-5; [rfc.md](rfc.md) §4, §7, and §2 `OPT-B`, `C-1` to `C-4`; [metrics.md](metrics.md); `F-94`, `F-98`, `F-104`; board-core §3.4. **`Q-10`**: option 1, `SC-F-07`, `SC-F-21`, `SC-N-04` confirmed, no objection; the Verifiability cell of those 3 rows written (`confirmed 2026-12-04`), nothing else in [criteria.md](criteria.md) (`git diff -U0`: 3 lines changed). **`Q-08`**: option 2, five objections `OB-1` to `OB-5` on §7. Other `must` rows checked for post-release-only truth: none is; `SC-F-15` cannot be observed as worded; `SC-F-10` and `SC-F-21` need `BG-001` Done before acceptance; `SC-F-12` and `SC-F-22` need the owner's timing. Independence: I wrote none of the criteria or the RFC |
| Work remaining | Product manager: process `Q-10` (`FW-QST-006`); decide `SC-F-15` (reword before the second `G-SCOPE`, then ask QA for that row only, or leave it to the owner's reading); update the header, Status line and Verifiability sentences of [criteria.md](criteria.md) that still say "pending QA"; correct the sentence of §4 (row `SCN-01`) on `PRV-2`; re-read the file as stored, set it `ready`, exit `FW-REF-CRITERIA`, request the second `G-SCOPE`. Architect: `ART-RFC` version 2 for `OB-1` to `OB-5`; in `ART-PLAN` and `ART-TRACE`, `acceptance` as "Verified at" and "`BG-001` Done" as a precondition for `SC-F-10` and `SC-F-21`. Owner: confirm the timing of the adoption and verdict Questions (`SC-F-12`, `SC-F-22`) and the third assumption of `OB-5` at `G-PLAN`; record the QA-7 row of [metrics.md](metrics.md) and the friction entry below; update the fields of [item.md](item.md) that still list `Q-08` and `Q-10` as open (QA does not write there in this run) |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, HEAD `028de4d`. Uncommitted (QA does not commit in this run): `items/FT-001/criteria.md` (3 cells), `items/FT-001/journal.md` (`Status` and `Answer` of `Q-10` and `Q-08`, two continuations, this entry). Scratch files only in the session scratchpad, outside the repository. No process or environment started; `.worktrees/` and `items/BG-001/` untouched |
| Known issues | Friction, proposed changes not applied (rules frozen). (1) `AG-QA-001`, `FW-REF-CRITERIA-004` (`F-94` already proposes the change): the procedure asks for method, environment and data, steps and deciding observation, not for the phase at which the observation can first be made. `SC-F-15` ("at Done") passed `Q-04` and `Q-07` and can never be `met` at acceptance; it was found only because the owner's brief for this session asked "when can this be true". Proposed: add that element to `AG-QA-001` (the earliest phase with the evidence, and the "Verified at" value it implies). (2) `FW-REV-ACCEPT-003` with `FW-REV-ACCEPT` entry criteria: nothing orders the acceptance of an item after another item's Done, yet `SC-F-10` and `SC-F-21` need `BG-001` Done. Proposed: `FW-REF-PLAN` records cross-item preconditions of acceptance in `ART-PLAN`, and the entry criteria of `FW-REV-ACCEPT` require them. (3) `FW-REL-003`, `FW-REL` activity 4: no rule says on which revision and line a post-release check runs when the records live on the integration line (`F-98`; `OB-2`). Proposed: `ART-RFC` rollout names the revision of each check. (4) `AG-COMMON-302` (recurrence of `F-15`, `F-49`): "nothing uncommitted" cannot hold in a run where agents do not commit. (5) For the owner, `SC-F-04`: this session's outcome `answered` puts QA-7 in scope, and only a friction entry or a Question whose text names `(QA-7)` and cites a rule ID matches it (this entry is an `exit` Handoff and does not count): a friction entry citing `AG-QA-001`, with `(QA-7)`, from (1), would do. Not verified (`AG-COMMON-606`): that any pass condition is met by the records (acceptance's work); `SC-F-21` was not run on records (no closure yet); `PRV-1` to `PRV-3` were not run (no release) |
| Next action | Product manager: process `Q-10`, then decide `SC-F-15` and finish `FW-REF-CRITERIA` (`Work remaining`) |

Exit criteria: not applicable (consultation, not a phase exit; `AG-COMMON-412`: QA does not exit these phases). State as stored, for the next instances, only where my answers change it: `FW-REF-CRITERIA-004` **met**: 29 of 29 `active` rows `confirmed` (`grep` over the rows of [criteria.md](criteria.md): 31 rows `confirmed`, 29 `active` and 2 `withdrawn`, 0 `pending`); `FW-REF-CRITERIA-007` **met on the QA side**: `Q-10` is `answered`, no Question is both `open` and `blocking`; `FW-REF-CRITERIA-009` **not met**: status `draft`; the other criteria of `FW-REF-CRITERIA` (`-001` to `-003`, `-005`, `-006`, `-008`) are the Product manager's, as PM-5 recorded them, not re-assessed. `FW-REF-TECH-001` to `FW-REF-TECH-006`: the Architect's, not re-assessed; `Q-08` is `answered` and non-blocking, so `FW-REF-TECH-005` is unaffected; `FW-REF-TECH-003` and `FW-REF-TECH-006` stay not met until `ART-RFC` version 2.

Self-verification (`AG-COMMON-601` to `AG-COMMON-604`), by command and script in this session on the files as stored: `git diff -U0` shows in [criteria.md](criteria.md) only the Verifiability cell of `SC-F-07`, `SC-F-21` and `SC-N-04` (cell counts kept), and in this journal only appended text plus the `Status` and `Answer` rows of `Q-08` and `Q-10` (the only removed lines; the command of `SC-N-04` on that working diff prints nothing); no `pending QA` is left in a row of [criteria.md](criteria.md); the commands of `SC-N-01` and `SC-N-02` print nothing (exit status 1); the 50 item IDs and the 32 rule IDs cited in the text I added each exist in the item files or in `docs/` (script); every table row I added has the cell count of its table. Not verified: see Known issues.

---

## D-10: `D-AMEND-SCOPE`: `SC-F-15` measured at the date of `ART-ACCEPT`

| Field | Value |
|---|---|
| `id` | `D-10` |
| Date | 2026-12-04 |
| Decided by | David Terranova (human owner), in the Claude Code conversation: "I follow your recommendations", after being shown the harness's recommendation (option 1) on the finding of QA-7 |
| Kind | `D-AMEND-SCOPE` |
| Request | None written by a role: the finding is in QA-7's answer to `Q-10` ("Answer (continued) to `Q-10`", row `SC-F-15`), and the harness put it to the owner with the BG-001 `RQ-02` batch (`F-115`) |
| Statement | In `SC-F-15` of `ART-CRITERIA` version 3, "at Done" is replaced by **"at the date of `ART-ACCEPT`"**, the wording QA-7 proposed. No other change |
| Rationale | As worded, `SC-F-15` can never be `met` at acceptance (`FW-REV-ACCEPT-003`): `FT-001` is not Done when QA checks it (`F-112`, same class as `F-94`). `ART-RFC` §7.1 already reads it "as of the release candidate" |
| Transition | `FW-REF-CRITERIA` stays re-entered: the Product manager writes `ART-CRITERIA` version 4, exits the sub-phase and requests `G-SCOPE` (`FW-REF-103`) |
| Artifacts and versions affected | `ART-CRITERIA` version 3 → 4 (row `SC-F-15`) |
| Related | `D-09`, `D-11`; `Q-10`; `F-112` |

---

## D-11: QA-7's proposed wording of `SC-F-15` counts as its Verifiability confirmation

| Field | Value |
|---|---|
| `id` | `D-11` |
| Date | 2026-12-04 |
| Decided by | David Terranova (human owner), in the same answer as `D-10` |
| Kind | `deviation` |
| Statement | The Verifiability of `SC-F-15` as reworded by `D-10` is recorded as **`confirmed 2026-12-04 (QA-7; wording proposed by QA under `AG-QA-001` in the answer to `Q-10`)`**. No new QA consultation is held for this row. The Product manager copies this into the Verifiability field of version 4 (a cell QA normally writes, `FW-ART-004`), citing this Decision |
| Rationale | QA-7 wrote the wording while applying `AG-QA-001` to the row, with its procedure ("Answer (continued) to `Q-10`"); a separate session to confirm QA's own text would cost about 250k tokens and add no independent check (`F-101`) |
| Related | `D-10`; `AG-QA-001`, `FW-ART-004`, `FW-REF-CRITERIA-004` |

---

## Handoff: `FW-REF-CRITERIA` exit (after `D-09`, `D-10`), 2026-12-04

| Field | Value |
|---|---|
| Phase | `FW-REF-CRITERIA` (re-entry by `LB-07`, `D-09`; continued by `D-10`) |
| Role and instance | Product manager, manual-run session PM-6 (tier `standard`; role declared first; open Lessons `LS-01` to `LS-03` applied as guidance). Claim on `FW-REF-CRITERIA` recorded in `ART-ITEM` `claims` at the start of the session, released by this entry (`FW-RES-007`) |
| Date | 2026-12-04 |
| Reason | `exit` |
| Transition | `FW-REF-CRITERIA` → `G-SCOPE` (forward, inside In Refinement; second `G-SCOPE`, `FW-REF-103`). `FW-REF-TECH` (interrupted by AR-1) stays blocked on this gate: the Architect resumes it after the answer, with `ART-RFC` version 2 |
| Work done | (1) Read the four sources, limited to the task: `ART-ITEM`; `RQ-03`, `D-08`, `RQ-04`, `D-09`, the Handoff of PM-5, `Q-10` with its answer and its continuation, the continuation to `Q-08` (objections `OB-1` to `OB-5`), the Handoff of QA-7, `D-10`, `D-11`; [criteria.md](criteria.md) version 3 in full; the role file of the Product manager in full; `AG-COMMON-001` to `-004`, `-301` to `-305`, `-601` to `-604`; feature-workflow §2.8, §3.3.3 (`FW-REF-CRITERIA`), `FW-REF-103`, §4.7.1; board-core `FW-HUM-001` to `-008`; [rfc.md](rfc.md) §7.1 and `PRV-2` by grep; [product.md](product.md) `SCN-15` and its `A-6` by grep. No Question was routed to the Product manager (`Q-08` answered, `Q-09` the Code writer's and non-blocking). (2) Processed the answer to `Q-10` (`FW-QST-006`): 3 rows confirmed, no objection; nothing to resolve. (3) Wrote **`ART-CRITERIA` version 4** from version 3, by targeted edits: **`SC-F-15`**: in the Pass condition "at Done" became "at the date of `ART-ACCEPT`" (`D-10`, the wording of QA-7), the Source cell notes the change, the Verifiability cell reads `confirmed 2026-12-04 (QA-7; wording proposed by QA under `AG-QA-001` in the answer to `Q-10`; recorded by the Product manager under `D-11`, `deviation`)`, with the earlier confirmation of the old wording kept as history. No other criterion changed. Header: Version, Status (`ready`), Author, Date, Based on; a "Changes from version 3" paragraph; the Verifiability sentence of section 1's intro (it still said `pending QA (Q-10)` for three rows that QA-7 had confirmed). The only prose that quoted the wording "at Done" was the row itself, so no other sentence changed. (4) `ART-PRODUCT` version 3: read for `SCN-15` and `A-6`, which name a checkpoint and a threshold and not a phase: it does not change and stays `approved` (`D-08`). (5) Checked every exit criterion on the file as stored (table below), set the Status to `ready`. (6) Wrote the second `G-SCOPE` Request `RQ-05`. (7) `ART-ITEM` updated: claims, active sub-phases, artifact index, open gate. Not done, on purpose: the sentence of section 4, row `SCN-01`, which says `PRV-2` checks the column Done (objection `OB-3` of QA-7): it is a change to `ART-CRITERIA` with no Decision (`AG-PM-103`); it is laid out as an amendment proposal in `RQ-05` ("For your attention") |
| Work remaining | (1) The owner answers `RQ-05` (`approve`, `request-changes`, `park` or `abandon`) and records the answer verbatim in a Decision of kind `gate`, naming the exact versions and the commit. (2) On `approve`, the harness sets `ART-CRITERIA` version 4 to `approved`; `ART-PRODUCT` version 3 is already. (3) An Architect session resumes `FW-REF-TECH`: `ART-RFC` version 2 for `OB-1` to `OB-5` and §4 for version 4, then `FW-REF-PLAN` (with "`BG-001` Done" as a precondition of the acceptance of `FT-001` for `SC-F-10` and `SC-F-21`, and the revision of each `PRV` check), then `G-PLAN`. (4) Records the owner or harness completes: a row for PM-6 in the sessions table of [metrics.md](metrics.md) (outcome `exit`), a row of its rework table for version 3 → 4 (`D-10`; `SC-F-17` reads an `LB` ID in a `Transition` or `Statement` field, and none of `D-10`, `D-11` or this Handoff names one: the owner decides how the row reads), the friction entries below, owner time of the day (`SC-F-15`, `SC-F-19`) |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, HEAD `64b4f55`. Edited, uncommitted (agents do not commit in this run, `F-15`, `F-49`): `items/FT-001/criteria.md` (version 4: header, one new paragraph, one sentence of section 1, one row), `items/FT-001/item.md` (claims, active sub-phases, artifact index, open gate), `items/FT-001/journal.md` (this entry and `RQ-05`). Version 3 of the criteria is `git show 64b4f55:items/FT-001/criteria.md`. No scratch line; no process or environment started; scratch only in the session scratchpad, outside the repository. `items/BG-001/`, `docs/`, `.worktrees/` untouched. The Request `RQ-05` names `criteria.md` as uncommitted on `64b4f55`: the harness commits before showing it (as `RQ-03`, `F-74`) |
| Known issues | Friction, proposed changes not applied (rules frozen). (1) `FW-ART-004` with `FW-REF-CRITERIA-004` and `D-11` (recurrence of `F-46`, `F-112`): the Product manager wrote a Verifiability cell that only QA may write, by a `deviation` Decision; no rule says how the confirmation of a reworded row is given when QA itself proposed the wording. Proposed: let the owner or the Product manager record, under a named Decision, the confirmation of a wording QA wrote, or have QA write the wording into the criterion itself. (2) `FW-REF-103` (recurrence of `F-101`): three rounds of a gate on one item for wording corrections the owner had read in the Request (`RQ-03`, `RQ-04`, `RQ-05`); a Decision of kind `D-AMEND-SCOPE` that the owner has approved word for word needs a Product manager session, a QA session and a second `G-SCOPE`. Proposed as in `F-101`: an amendment approved word for word does not re-open `G-SCOPE`, or the owner's `D-AMEND-SCOPE` Decision also baselines the new version. (3) `AG-PM-103` with feature-workflow §2.8 ("Amendment"): the rule covers "any change to `ART-PRODUCT` or `ART-CRITERIA`, including a rewording", and does not say whether the coverage table and the prose of `ART-CRITERIA` are covered, or only the criterion rows. The coverage sentence of row `SCN-01` is wrong since `D-09` and could not be corrected without a Decision. Proposed: say that rows are baselined and prose that restates facts of other artifacts MAY be corrected with a Handoff note, or that every sentence needs the Decision. (4) `FW-REF-CRITERIA-002` with `LB-07` (recurrence of Known issue (1) of PM-5): `SCN-18` has only a `withdrawn` criterion (`SC-F-24`); I kept it in the coverage row as in version 3, and read the exit criterion as met by the post-release check `PRV-1` that `D-09` names. Proposed: say that a scenario whose criteria are all `withdrawn` by a Decision is covered by the check that Decision names. (5) `FW-HUM-006` with `AG-COMMON-302` (recurrence of `F-74`, `F-15`, `F-49`): the Request must name an exact revision and the artifact it covers is uncommitted when the Request is written, because agents may not commit in this run. Proposed: the harness commits before showing a Request, and the Request says so (done here). Not verified (`AG-COMMON-606`): that any pass condition is met by the records (acceptance's work); that `SC-F-15` passes at acceptance (it needs owner time per working day in [metrics.md](metrics.md)); no pass condition was run |
| Next action | Owner: (a) commit the working tree, so that `RQ-05` can name the revision; (b) read and answer `RQ-05`, then record the answer verbatim in a Decision of kind `gate`; (c) add the PM-6 row to [metrics.md](metrics.md) and the friction entries from Known issues (a rule ID in a `Where` cell, `SC-F-06`); (d) after `approve`, launch an Architect session for `FW-REF-TECH` (`ART-RFC` version 2) |

Exit criteria of `FW-REF-CRITERIA` (checked on [criteria.md](criteria.md) version 4 as stored, after the edit above, by a script that parsed the file in this session):

| ID | Result | Where to check |
|---|---|---|
| `FW-REF-CRITERIA-001` | met: sections 1 to 4 present; 31 rows (26 `SC-F`, 5 `SC-N`), each with 7 (functional) or 8 (non-functional) cells, none empty; every `id`, Statement, Source, Priority, Verification method, Pass condition, Verifiability and Status (Status carried in the intro of section 1 and at the start of the Statement of a `withdrawn` row, `F-106`) present | [criteria.md](criteria.md) §1, §2 |
| `FW-REF-CRITERIA-002` | met, with the reading of Known issues (4): the 18 scenarios `SCN-01` to `SCN-18` appear in the Source column or the coverage table; `SCN-18` has only `SC-F-24`, `withdrawn`, and `PRV-1`; no Source cell is empty | [criteria.md](criteria.md) §1, §4 |
| `FW-REF-CRITERIA-003` | met: 10 of 10 categories have a criterion (`SC-N-01` to `SC-N-05`) or "not applicable" with a reason; unchanged | [criteria.md](criteria.md) §2 |
| `FW-REF-CRITERIA-004` | met: Verifiability reads `confirmed` on 29 of 29 `active` rows (script count: 31 rows `confirmed`, 29 `active` and 2 `withdrawn`, 0 containing "pending"): the cells hold the confirmations of QA-2 (`Q-04`), QA-4 (`Q-07`) and QA-7 (`Q-10`, for `SC-F-07`, `SC-F-21`, `SC-N-04`); the cell of `SC-F-15` is the exception, a copy by the Product manager of the confirmation `D-11` records, not a new QA confirmation | [criteria.md](criteria.md) §1, §2; `Q-10` answer; `D-11` |
| `FW-REF-CRITERIA-005` | met: `security-sensitive` is **no**, no surface (a) to (l) matched, evidence recorded; re-evaluated against `D-09` and `D-10`: they change commands and wordings that read the records, no authentication, authorisation, cryptographic, network, input-parsing, dependency or configuration surface; a Question to the Security analyst is required only for "yes" | [criteria.md](criteria.md) §3; [product.md](product.md) §8.3 |
| `FW-REF-CRITERIA-006` | met: `ART-PRODUCT` version 3 `approved` (`D-08`); `ART-DESIGN` skipped (`D-03`, confirmed by `D-08`) | [product.md](product.md) header; `D-03`; `D-08` |
| `FW-REF-CRITERIA-007` | met: no Question is `open` and `blocking`: `Q-10` `answered`; `Q-08` `answered`; `Q-09` is `open`, `blocking` no, and its answer belongs in `ART-RFC` | this journal, `Q-08`, `Q-09`, `Q-10` |
| `FW-REF-CRITERIA-008` | met: 15 criteria with priority `must` among the `active` rows (script count) | [criteria.md](criteria.md) §1, §2, section 4 |
| `FW-REF-CRITERIA-009` | met: `ART-CRITERIA` has status `ready` (set by this session) | [criteria.md](criteria.md) header |

Self-verification (`AG-COMMON-601` to `AG-COMMON-604`): [criteria.md](criteria.md) was parsed as stored after the last edit: 31 rows with the cell count of their table (7 or 8), 29 `active` (15 `must`, 14 `should`), 2 `withdrawn`, 31 `confirmed`, 0 `pending`; `git diff -U0` of the file shows only the header rows (version, status, author, date, based on), the new paragraph "Changes from version 3", the intro sentence of section 1 and the row `SC-F-15`; the Pass condition of `SC-F-15` differs from version 3 by "at Done" → "at the date of `ART-ACCEPT`" and nothing else; the phrase "at Done" occurs only in the new paragraph and in the history notes of the `SC-F-15` row. The 54 item IDs and 27 rule IDs cited in the Handoff and in `RQ-05`, and the 85 item IDs and 31 rule IDs cited in [criteria.md](criteria.md), each exist in the files of the item or in `docs/` (script run in this session, 0 missing); `RQ-05` is defined by this journal. The journal diff removes no line. Not verified: see Known issues.

---

## RQ-05: `G-SCOPE` for FT-001, second time: approve the success criteria after the amendments `D-09` and `D-10`

| Field | Value |
|---|---|
| `id` | `RQ-05` |
| Requesting role | Product manager (manual-run session PM-6) |
| Date | 2026-12-04 |
| Gate or decision point | `G-SCOPE`, again (class M; `FW-REF-103`: `G-SCOPE` MUST be passed again when `ART-CRITERIA` changed and the class is M or L; the re-entry was `LB-07`, `D-09`, continued by `D-10`) |
| Item | `FT-001` |
| To approve or decide | Whether the amended success criteria are the definition of done of `FT-001` before the technical work goes on: (1) `ART-CRITERIA` version 4 at the revision named below; (2) that `ART-PRODUCT` version 3 stays as approved; (3) the classifications, unchanged; (4) the four readings listed under "Choices you are approving". In one sentence: the item is still the hand-run of Draft v2 on two real items described in `RQ-03`, and it is now judged by 29 criteria (15 `must`, 14 `should`), because the owner's decisions `D-09` and `D-10` changed six rows that could not be met at acceptance as worded |
| Artifacts | **`ART-CRITERIA` version 4, `ready`**: [criteria.md](criteria.md). **It is uncommitted on `64b4f55`** (HEAD when this Request was written, with `item.md` and `journal.md`): the harness commits it before showing this Request, as it did for `RQ-03` (`F-74`), and the Decision that answers names that commit (`FW-HUM-006`). Read the header ("Changes from version 3", "Changes from version 2"), §1 and §2 tables, §4 coverage. **`ART-PRODUCT` version 3, `approved`** (`D-08`, baselined at `97170d0`): [product.md](product.md), unchanged by any amendment; it does not need to change (its `SCN-15` and `A-6` name a checkpoint and a threshold, not the phase at which the criteria read them). **`ART-DESIGN`: none**, skipped by `D-03`, confirmed by `D-08`. Context: [brief.md](brief.md) version 3; `RQ-04`, `D-09`, `D-10`, `D-11`; `Q-10` and its continuation |
| What changed since `D-08` | Version 2 (approved, `97170d0`): 31 `active`, 17 `must`, 14 `should`. Version 4: 31 rows, **29 `active`** (15 `must`, 14 `should`), **2 `withdrawn`** (`SC-F-11`, `SC-F-24`, both `must` in version 2); 29 of 29 `active` rows `confirmed` by QA. Six rows differ, nothing else does: **`SC-F-07`** (`should`): accepts an `RQ-nn` of the same journal as the block of an `interruption` Handoff, and says how an ID is read, so that `RQ-04` is not read as `Q-04` (`D-09` (C)). **`SC-F-11`** (`must`) and **`SC-F-24`** (`must`): `withdrawn`, because they are true only after `FW-REL` and `FW-DONE`; their checks are `PRV-2` and `PRV-1` of [rfc.md](rfc.md) §7.2 (`D-09` (B)). **`SC-F-21`** (`must`): limited to `BG-001`'s closure, 1 of 1; the `FT-001` part is `PRV-2` (`D-09` (B)). **`SC-F-15`** (`must`): the pass condition reads the owner time "at the date of `ART-ACCEPT`" and no longer "at Done" (`D-10`); its Verifiability is recorded `confirmed` by `D-11`. **`SC-N-04`** (`must`): names the journals of `FT-001` and `BG-001`, and the command excludes `^-. Routed to` (`D-09` (A)). The confirmations: `SC-F-07`, `SC-F-21`, `SC-N-04` by QA-7 in `Q-10`, no objection |
| Classifications, with evidence | `user-facing`: **no**, unchanged ([product.md](product.md) §8.1): the deliverables are Markdown records. `security-sensitive`: **no**, unchanged ([criteria.md](criteria.md) §3; [product.md](product.md) §8.3): re-evaluated against the six changed rows, which only change what a check reads on the records, so none of the 12 surfaces (a) to (l) is touched. Complexity class: **M** (`D-07`), unchanged |
| Skip of design (`D-03`) | Confirmed by `D-08`; nothing in this round touches it |
| Choices you are approving | Those of `RQ-03` (a) to (e) stand, as approved by `D-08`. New in this round: (a) **Withdrawn rows and coverage.** `SCN-18` has no `active` criterion, and the closure and `FT-002` of the release are checked by `PRV-2` and `PRV-1`, which belong to the RFC (a draft), not to the criteria; `FW-REF-CRITERIA-002` does not say whether a `withdrawn` criterion still covers its scenario, and this version reads it as covered by the check `D-09` names. (b) **Budget measured at acceptance.** With `D-10`, `SC-F-15` reads the owner time as of `ART-ACCEPT`; owner time spent in release and closure is outside the pass condition (the first alternative of the rule, a sum of at most 4.5 days, is read at that date; the second alternative, a stop and re-plan Decision, is read by journal order as before). (c) **`SC-F-07` token rule.** An ID counts when it is a whole token (`Q-` or `RQ-` then digits) and its heading exists in the same journal. (d) **`SC-F-15` Verifiability by `D-11`.** No QA instance other than its author read the wording of `SC-F-15`; you decided that this counts as confirmation |
| Options | **1. `approve` (recommended).** Consequence: `ART-CRITERIA` version 4 becomes `approved` and baselined at the named commit; `ART-PRODUCT` version 3 stays `approved`; the baseline of version 2 is replaced; any later change goes through `D-AMEND-SCOPE`; the Architect resumes `FW-REF-TECH` (`ART-RFC` version 2) and `FW-REF-PLAN`, then asks `G-PLAN`. **2. `request-changes` (`LB-06`).** Consequence: each comment must name an artifact and a section (`FW-HUM-004`); the item goes back to the sub-phase that owns it, QA re-confirms any criterion that changes, and `G-SCOPE` is asked a third time. **3. `park` (`LB-02`).** Consequence: the item returns to TODO and waits. **4. `abandon`.** Consequence: the item is abandoned as the workflow defines it for this gate; `BG-001` is a separate item and stays as it is |
| Recommendation | **1, `approve`.** The six changes are the ones you decided (`D-09`, `D-10`, `D-11`): none is new scope, and with them every `must` criterion can be `met` at acceptance except where the records are still to be written. All 29 `active` rows are `confirmed`. `ART-PRODUCT` needs no change. Four things to weigh, none a reason to hold the gate. First, `SC-F-10` and `SC-F-21` are true only once `BG-001` is Done, and no rule orders the acceptance of `FT-001` after it: the plan must record it (QA-7, `F-113`); otherwise both rows stay `pending` at acceptance. Second, `SC-F-12` and `SC-F-22` (and `SC-F-23`) are true only when you decide the adoption and the verdict: if you decide only after release they cannot be `met` at acceptance; confirm the timing at `G-PLAN` (QA-7). Third, `SC-F-15` needs your time per working day and item in [metrics.md](metrics.md); only 2026-12-03 (1.5 h) is recorded. Fourth, the points below |
| For your attention, not decided here | **(1) A sentence of `criteria.md` that is wrong and is left as it is.** Section 4, row `SCN-01`, reads: "`SC-F-01`, `SC-F-02` (`SC-F-11` is `withdrawn`: the closure and the column Done of `FT-001` are checked after release by `PRV-2`)". [rfc.md](rfc.md) §7.2 `PRV-2` checks the closure only, and the column Done is set after that check (`FW-DONE-001`); QA-7 objects in `OB-3` of the answer to `Q-08`. Changing it is a change to `ART-CRITERIA` and needs your Decision (`AG-PM-103`). Proposed text, before: "the closure and the column Done of `FT-001` are checked after release by `PRV-2`"; after: "the closure of `FT-001` is checked after release by `PRV-2`; its column Done and its `resolution` are set by `FW-DONE-001` after that check and no criterion reads them". Evidence: `OB-3`; `PRV-2` row of §7.2. Options: (i) no change, the sentence stays wrong in the baseline; (ii) amend it now, through `request-changes` naming this sentence; (iii) **recommended**: `approve`, then one `D-AMEND-SCOPE` after the Architect's `ART-RFC` version 2, which may change what `PRV-2` checks (`OB-3` proposes it) and so settles which text is true. Increments invalidated: none, none exists. **(2)** `PM-5` and `QA-7` Handoffs list the frictions of this round (`F-94`, `F-101`, `F-112` to `F-115`); mine are in the Handoff `FW-REF-CRITERIA` exit above |
| Provisional assumptions to confirm | None. No criterion rests on an assumption: `A-6` and `A-7` were settled by `D-07`, `A-5` by `D-07` (4) |
| Continues meanwhile | `FW-REF-TECH` on `ART-PRODUCT` version 3 and `ART-CRITERIA` version 4 as drafts (`ART-RFC` version 2 for `OB-1` to `OB-5`), `FW-REF-PLAN` on drafts (neither may exit before this gate); `Q-09` (Code writer, non-blocking); the records listed in the Handoffs; `BG-001` |
| Blocked meanwhile | The exit of `FW-REF-TECH` and `G-PLAN`. The item waits at the gate (`stale` after the response window) |
| Response window | Project default (`P-GATE-WINDOW`, 2 working days) |
| Decision points folded into it | None. `D-AMEND-SCOPE` for the sentence of point (1) is not folded in: it is a separate decision, if you want it |
| Status | `answered` |
| Answer | Verbatim, from David Terranova (human owner), received in the Claude Code conversation on 2026-12-04:<br><br>"agree, following the recommandations"<br><br>Option 1, **`approve`**, as recommended; the sentence of §4 row `SCN-01` is left for one `D-AMEND-SCOPE` after `ART-RFC` version 2 (option (iii) of the Request). Recorded as `D-12` |

---

## D-12: second `G-SCOPE` approve

| Field | Value |
|---|---|
| `id` | `D-12` |
| Date | 2026-12-04 |
| Decided by | David Terranova (human owner), in the Claude Code conversation: "agree, following the recommandations" (answer recorded verbatim in `RQ-05`) |
| Kind | `gate` |
| Gate | `G-SCOPE` (second, `FW-REF-103`, after `D-09` and `D-10`), outcome `approve` |
| Statement | `ART-CRITERIA` version 4 is **`approved`** and baselined at commit `c44bf9d`, replacing the baseline of version 2 (`D-08`); `ART-PRODUCT` version 3 stays `approved` (`D-08`). The sentence of §4 row `SCN-01` about `PRV-2` stays as it is, to be amended by one `D-AMEND-SCOPE` after `ART-RFC` version 2 (`RQ-05`, item (1), option (iii)). The points to weigh listed in `RQ-05` (cross-item order of `SC-F-10` and `SC-F-21`; the timing of the owner's adoption and verdict for `SC-F-12`, `SC-F-22`, `SC-F-23`; owner time for `SC-F-15`) go to `G-PLAN` |
| Rationale | Owner's answer, following the recommendation of the Product manager (PM-6) and of the harness |
| Artifacts and versions covered | `ART-CRITERIA` version 4, [criteria.md](criteria.md), at `c44bf9d`; Status set to `approved` by the harness (`F-76`) |
| Transition | None of column. The Architect resumes `FW-REF-TECH` (`ART-RFC` version 2, answering the objections of `Q-08`) and `FW-REF-PLAN`, then requests `G-PLAN` |
| Related | `RQ-05`; `D-08`, `D-09`, `D-10`, `D-11` |

---

## Handoff: `FW-REF-TECH` exit (resumed after `D-12`), 2026-12-04

| Field | Value |
|---|---|
| Phase | `FW-REF-TECH` (resumed after the interruption of AR-1, on `ART-CRITERIA` version 4 approved by `D-12`) |
| Role and instance | Architect, manual-run session AR-2 (tier `deep`, as the harness states). Open Lessons for the Architect or `all`: none (`LS-01` to `LS-03` are the Product manager's; `BG-001` has none). Claim on `FW-REF-TECH` recorded in `ART-ITEM` `claims` at the start of the session; kept for `FW-REF-PLAN`, which follows in the same session, and released by the Handoff `FW-REF-PLAN` exit below (`FW-RES-007`) |
| Date | 2026-12-04 |
| Reason | `exit` |
| Transition | `FW-REF-TECH` → `FW-REF-PLAN` (forward, inside In Refinement, no `LB` ID). No column change |
| Work done | (1) Read the four sources (`AG-COMMON-001`): `ART-ITEM`; the Handoff `FW-REF-TECH` interruption of AR-1 in full; `Q-08` with "Answer (continued) to `Q-08`" (`OB-1` to `OB-5`) and "Answer (continued) to `Q-10`"; `Q-09` (open, mine to process as asker, not as addressee); `RQ-04`, `D-09` to `D-12`, `RQ-05`, the Handoffs of QA-7 and PM-6; [criteria.md](criteria.md) version 4 in full; [rfc.md](rfc.md) version 1 in full; [metrics.md](metrics.md); the header and the rows `F-91` to `F-123` of [friction-log.md](friction-log.md); [brief.md](brief.md); [product.md](product.md) §3, §4; read only: `BG-001` `item.md`, `RQ-03`, `D-06`, the "Prevention actions proposed" of its `diagnosis.md`, and the headings of the QA-9 commit `8926513`. Rules read in full: architect role file; agents README §3.1 to §3.7; feature-workflow §2.1 to §2.5, §2.9 to §2.11, §3.3, §3.3.4, §3.3.5, §3.4.1, §3.4.2, §3.5, §3.5.4, §3.6, §3.7, §3.8, §4.1, §4.3, §4.4, §4.7.1, §4.7.2, §4.9, §1.5 (`LB-06` to `LB-19`); board-core §3.3, §3.4, §4, §5, `FW-HUM-001` to `-008`; the `rfc-reviewer` checklist. (2) Ran, read-only, at `950cb2a`: the commands of `SC-F-14`, `SC-F-25`, `SC-N-01`, `SC-N-02` (no output each), `SC-N-04` version 4 on both journals (no output; 27 and 13 removed lines examined; the three merge commits that touch the journals read on their first-parent diffs: nothing outside the allowed fields), the check suite under `sh` (exit 0, 2 `PASS`), a dry run of the search of `SC-F-06` (33 rule IDs, 7 absent from `Where`), the cell counts of the friction table (`F-61`: 7 cells), `git branch`, `git merge-base`. (3) Wrote **`ART-RFC` version 2** ([rfc.md](rfc.md)), set `ready`: a "Changes from version 1" table; §1 to the current state (`BG-001` In Release on the run trunk; check suite in force; journals; `main`); §2 and §4 reassessed for criteria version 4 (no **LB-07** row left); `C-1` admits `BG-001`'s prevention actions (`BG-001` `D-06`); `C-2` and `C-4` raised together, with their timing; `C-3` without a new column, owner time appended daily, a freeze window; risks `TR-1`, `TR-2` closed, `TR-3` dropped, `TR-9`, `TR-10` added; §7 rewritten for `OB-1` to `OB-5`; `TA-1`, `TA-2` settled, `TA-3` to `TA-5` added; Decision empty. **Objections of QA-7, each resolved:** `OB-1` (§7.1: `command` and `inspection` rows list only `active` criteria; a `withdrawn` row); `OB-2` (§7.2: each `PRV` names the line and revision it runs on; step 8 brings the records to `main`); `OB-3` (`PRV-2` checks the Resolution value, date and Decision, the Release section, the six header fields and the cited IDs of `closure.md`; §7.2 says that `column` and `resolution` of `item.md` are `FW-DONE-001`'s and no check reads them; the sentence of `criteria.md` §4 row `SCN-01` is proposed for amendment in the `G-PLAN` Request); `OB-4` (already settled by `D-10`; §7.1 reads `SC-F-15` at the date of `ART-ACCEPT`, outside `PRV-3`); `OB-5` (`TA-3`, with its three-command check). (4) **`Q-09` (Code writer, open, non-blocking):** I proceed on its provisional assumption (option 1, no objection), recorded as `TA-5` and listed for confirmation at `G-PLAN` (`FW-QST-005`); its routing field now names the Code writer of `INC-01` and the versions to answer on. (5) Self-check of `AG-ARCH-008` run to completion on version 2 (below) |
| Work remaining | `FW-REF-PLAN` (next, same session) and the `G-PLAN` Request |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, HEAD `950cb2a` at the start, `28ac3ad` at the end (harness commits `8926513` and `28ac3ad`, made by other sessions, change only `BG-001` files and appended rows of `FT-001`'s `metrics.md` and `friction-log.md`; none touches a file this session wrote). Uncommitted (agents do not commit in this run): `items/FT-001/rfc.md` (version 2), `items/FT-001/item.md`, `items/FT-001/journal.md`. Version 1 is `git show 2c2f5d5:items/FT-001/rfc.md`. No scratch line; one throwaway script (the `SC-F-06` dry run) in the session scratchpad, outside the repository; no process started |
| Known issues | Friction, proposed changes not applied (rules frozen); IDs for `SC-F-06`. (1) `AG-COMMON-104` with `FW-QST-005` and `FW-REF-TECH-005`: `Q-09` was classed non-blocking because an objection "is resolved before `G-PLAN`", but in a manual run no Code writer session runs before the gate, so the assumption reaches the gate unanswered and an objection, if any, becomes a post-gate amendment. Proposed: a non-blocking consultation still open at the gate is listed as such, and the rule says whether the gate may proceed on it (it may, under `FW-QST-005`, as here). (2) `FW-REF-002` with `FW-REF-103`, `FW-CPX-005` and `AG-PM-103` (recurrence of `F-101`, `F-116`): a one-sentence correction of the coverage prose of approved criteria, decided at `G-PLAN`, makes a new version of `ART-CRITERIA` that no `G-SCOPE` Decision covers; the only route without a third `G-SCOPE` is a waiver under `FW-CPX-005`, folded into `G-PLAN`. Proposed: as `F-116`. (3) `AG-ARCH-007` with the run protocol: the facts of §1.1 move while the session runs (two harness commits during this session); the RFC names both revisions. Not friction: `SC-F-07` reads this Handoff as an `exit`, so it is out of its scope |
| Next action | Same session: `FW-REF-PLAN` |

Exit criteria of `FW-REF-TECH`, checked on [rfc.md](rfc.md) version 2 as stored:

| ID | Result | Where to check |
|---|---|---|
| `FW-REF-TECH-001` | met: every section of §2.9 for class M is complete (Context and constraints §1; Options §2, two options with an assessment of every `must` criterion, risks, effort, reversibility, effect on contracts; Recommendation §3; Shared contract §5; Criteria coverage §4; Impact analysis §6; Test strategy §7.1; Rollout and rollback §7.2, §7.3; Deviations §8); Decision §10 empty, as required | [rfc.md](rfc.md) §1 to §10 |
| `FW-REF-TECH-002` | met: `ART-CRITERIA` version 4 `approved` (`D-12`), `ART-PRODUCT` version 3 `approved` (`D-08`); `ART-DESIGN` skipped (`D-03`, confirmed by `D-08`); the header names the versions | [rfc.md](rfc.md) header |
| `FW-REF-TECH-003` | met: §4 lists the 29 `active` criteria (and the 2 `withdrawn`); `OPT-B` is "met" for each of the 15 `must` criteria (§2, `OPT-B` table) | [rfc.md](rfc.md) §2, §4 |
| `FW-REF-TECH-004` | not applicable: not security-sensitive | [criteria.md](criteria.md) §3 |
| `FW-REF-TECH-005` | met: `Q-08` `answered`; `Q-09` `open` and `blocking` no (provisional assumption `TA-5`); no other Question belongs in `ART-RFC` | this journal; [rfc.md](rfc.md) §9 |
| `FW-REF-TECH-006` | met: status `ready` | [rfc.md](rfc.md) header |

Self-check of `AG-ARCH-008` (the `rfc-reviewer` checklist, walked over version 2 as stored): problem and current state (§1, §2 question): no finding; goals: the criteria, no finding; options: two real options differing in who completes the records and the increment boundary, least-change option `OPT-A` present, each `must` assessed for each, "when better" stated: no finding; proposed solution: increments and contract specific enough for two Code writers (`C-1` to `C-4` each have format, error cases, invariants, example, compatibility): no finding; trade-offs: "what it gives up" and `TR-1` to `TR-10`; partial failure, retry, timeout, undo and detection answered (§3); security, performance: none, stated; migration and rollback (§6, §7.3): no finding; observability after release: `PRV-1` to `PRV-4` with their lines; test strategy per kind of criterion (§7.1): no finding; cost: `TR-8`; open questions: `TA-3` to `TA-5`, `Q-09`, flagged in §9 and for the Request. Blocking: none. Should fix found and fixed during the walk: `C-3` named in `INC-02`'s scope in a draft of the plan (`FW-REF-PLAN-006`), reworded; facts of §1.1 refreshed to `28ac3ad`. Not verified (`AG-COMMON-606`): the size estimates (estimates, method stated in `TR-9`); that the Code writer has no objection (`TA-5`); the dry runs are not verifications of any criterion.

---

## Handoff: `FW-REF-PLAN` exit, 2026-12-04

| Field | Value |
|---|---|
| Phase | `FW-REF-PLAN` |
| Role and instance | Architect, manual-run session AR-2 (tier `deep`). Claim on `FW-REF-TECH` then `FW-REF-PLAN` recorded in `ART-ITEM` `claims` at the start of the session, released by this entry (`FW-RES-007`) |
| Date | 2026-12-04 |
| Reason | `exit` |
| Transition | `FW-REF-PLAN` → `G-PLAN` (forward, inside In Refinement; Request `RQ-06`). No column change: the item moves to In Progress only on a `G-PLAN` Decision `approve` |
| Work done | (1) Entry criteria met: `ART-RFC` version 2 `ready`; claim recorded. (2) Wrote **`ART-PLAN` version 1** ([plan.md](plan.md), `ready`): two increments of `OPT-B`, `INC-01` (records completed to date, `C-3`, 60 to 150 lines) and `INC-02` (change log, adoption and verdict, `C-1`, `C-2`, `C-4`, 270 to 400 lines, with a pre-agreed split if it passes 400); every field of §2.10; dependency graph, critical path `INC-01`, `INC-02`, parallel groups; status table; **cross-item preconditions and owner-decision timings `P-1` to `P-6`** (§4: `BG-001` Done before `INC-02`; adoption before `INC-02` goes to review; verdict before acceptance; owner time per working day and the 36-hour checkpoint; freeze window; `Q-09` before `INC-01`); integration rules (policy `human`); class re-evaluated: **M**; the variant if the owner chooses `OPT-A` (§8). (3) Wrote **`ART-TRACE` version 1** ([trace.md](trace.md), `ready`): 31 rows, Increments and Verified at for every `active` row, `withdrawn` rows pointing at `PRV-2` and `PRV-1`; Tests "not applicable" (no `automated-test` criterion; the Code writer owns that column). (4) Consultations of §3.3.5: none raised, reasons in [plan.md](plan.md) (header paragraph): `Q-09` covers size and order (provisional), QA-7 already gave the earliest verification points, the order is forced, no document changes. (5) Wrote the `G-PLAN` Request `RQ-06` with the folded `D-AMEND-SCOPE` (the sentence of `criteria.md` §4 row `SCN-01`, `D-12`) and the `G-SCOPE` waiver it needs. (6) `ART-ITEM`: claims, active sub-phases, artifact index, open gate, increments |
| Work remaining | (1) Owner: answer `RQ-06`, record the Decision of kind `gate` naming the versions and the commit; on `approve`, fill the Decision section of [rfc.md](rfc.md) and set the artifacts `approved` (harness), apply the sentence of the folded amendment if approved. (2) Then `FW-PROG`: the owner creates `feat/FT-001-inc-01` from the head of the integration line and launches a Code writer, who answers `Q-09` first (`P-6`), then claims `INC-01` |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, HEAD `28ac3ad`. Uncommitted: new `items/FT-001/plan.md`, `items/FT-001/trace.md`; edited `items/FT-001/rfc.md`, `items/FT-001/item.md`, `items/FT-001/journal.md` (these two Handoffs, `RQ-06`, the routing field of `Q-09`). The harness commits them before showing `RQ-06`, which names that commit (`FW-HUM-006`, as `RQ-05`). No scratch line; no process started; `items/BG-001/`, `docs/`, `.worktrees/` untouched |
| Known issues | Friction, proposed changes not applied (rules frozen); IDs for `SC-F-06`. (1) `FW-REF-PLAN` Questions & escalation, architect procedure B.2 (recurrence of `F-103`): the four consultations read as mandatory although none could change this plan; each would cost a session (about 200k tokens). Proposed: consult only when the answer can change the plan, and record why not. (2) Feature-workflow §2.10 and `FW-PROG-102` (recurrence of `F-113`): dependencies admit only `INC` IDs, so the cross-item precondition `BG-001` Done has no field; I added a row "Cross-item preconditions" and a §4 to the plan. Proposed: as `F-113`, plus a field per increment. (3) `FW-TRC-003`, §2.11 (recurrence of `F-97`): criteria no change set delivers must still name an increment; the cell says so in brackets. (4) `FW-PROG-IMPL` Questions & escalation with `FW-QST-003` (c): the Code writer may ask the human owner "only through the owning role", yet the adoption and verdict are the owner's own choices that no role owns; the contract routes them straight to the owner (`C-2`, `C-4`), as version 1 did. Proposed: say that a choice of preference or risk asked inside an increment goes to the owner directly. (5) `FW-REF-004`, `FW-REF-005` with a decision point folded into `G-PLAN`: approving a new version of `ART-CRITERIA` that exists only after the answer (the folded sentence) cannot name an existing revision; the Request asks the harness to apply the text and name the commit in the Decision, as `D-12` named `c44bf9d`. (6) For the sessions table: AR-2's outcome is `exit` for both sub-phases; cause `—`. Not verified (`AG-COMMON-606`): sizes are estimates; `Q-09` unanswered (`TA-5`) |
| Next action | Owner: (a) commit the working tree so that `RQ-06` can name the revision; (b) answer `RQ-06`; (c) record the Decision and apply what it approves; (d) on `approve`, create `feat/FT-001-inc-01` and launch a Code writer for `Q-09` then `INC-01` |

Exit criteria of `FW-REF-PLAN`, checked on [plan.md](plan.md) and [trace.md](trace.md) as stored:

| ID | Result | Where to check |
|---|---|---|
| `FW-REF-PLAN-001` | met: §1 gives each increment every field of §2.10 (ID, title, scope, dependencies, criteria covered, done-when entries each with a method, documentation, labels, areas, size); §2 graph and critical path; §3 status table; §5 integration rules; §7 amendment history ("None") | [plan.md](plan.md) |
| `FW-REF-PLAN-002` | met: `INC-01` 60 to 150, `INC-02` 270 to 400 changed lines, within 400, with the written contingency for `INC-02` if it passes 400 | [plan.md](plan.md) §1 |
| `FW-REF-PLAN-003` | met: `INC-01` → `INC-02`, no cycle; every dependency is an `INC` ID of the plan | [plan.md](plan.md) §2 |
| `FW-REF-PLAN-004` | met: 31 rows, one per criterion of `ART-CRITERIA` version 4; Increments and Verified at filled on the 29 `active` rows | [trace.md](trace.md) |
| `FW-REF-PLAN-005` | met: `INC-01` and `INC-02` each appear in rows of the trace | [trace.md](trace.md) |
| `FW-REF-PLAN-006` | met: `C-3` in the scope of `INC-01` only; `C-1`, `C-2`, `C-4` in the scope of `INC-02` only | [plan.md](plan.md) §1, rows Scope and Contract elements |
| `FW-REF-PLAN-007` | met: class **M** re-evaluated with `L1` to `L5` and `S1`, recorded in `ART-ITEM` | [plan.md](plan.md) §6; [item.md](item.md) |
| `FW-REF-PLAN-008` | met: `Q-09` is `open` and non-blocking; no other open Question | this journal |
| `FW-REF-PLAN-009` | met: both `ready` | [plan.md](plan.md), [trace.md](trace.md) headers |

---

## RQ-06: `G-PLAN` for FT-001: approve the RFC, the plan and the trace, choose the option

| Field | Value |
|---|---|
| `id` | `RQ-06` |
| Requesting role | Architect (manual-run session AR-2) |
| Date | 2026-12-04 |
| Gate or decision point | **`G-PLAN`** (In Refinement → In Progress; class M), with one **`D-AMEND-SCOPE`** folded in (the sentence of `criteria.md` §4 row `SCN-01` that `D-12` left for "one `D-AMEND-SCOPE` after `ART-RFC` version 2") and the **`D-CLASS`** waiver of `G-SCOPE` for that sentence only (`FW-CPX-005`) |
| Item | `FT-001`; increments `INC-01`, `INC-02` (planned) |
| To approve or decide | (1) The versions of every refinement artifact: `ART-PRODUCT` 3, `ART-CRITERIA` 4 (or 5, item (6)), `ART-RFC` 2, `ART-PLAN` 1, `ART-TRACE` 1. (2) **The option**: `OPT-B` (recommended) or `OPT-A`. (3) **The integration policy**: `human` (recommended) or `delegated`. (4) **The class: M**, confirmed (no L trigger: 2 increments, no deployable component, no incompatible contract, no migration, revertible; `S1` false); phases collapsed or skipped: `FW-REF-DESIGN` skipped (`D-03`); no plan review (class M, no `EXT-REFINEMENT` step declared). (5) **The provisional assumptions** `TA-3`, `TA-4`, `TA-5` (below). (6) **The folded amendment**: before: "`SC-F-01`, `SC-F-02` (`SC-F-11` is `withdrawn`: the closure and the column Done of `FT-001` are checked after release by `PRV-2`)"; after: "`SC-F-01`, `SC-F-02` (`SC-F-11` is `withdrawn`: the closure of `FT-001` is checked after release by `PRV-2` of [rfc.md](rfc.md) §7.2; its column Done and its `resolution` are set by `FW-DONE-001` after that check, and no criterion reads them)". No criterion row, pass condition or Verifiability changes. (7) **The timings of your own decisions and the cross-item preconditions** of [plan.md](plan.md) §4, in short: `BG-001` Done before `INC-02` starts (`P-1`); your adoption answer before `INC-02` goes to review (`P-2`); your verdict before acceptance, preferably in the same answer (`P-3`); your time recorded each working day, checkpoint at 36 hours (`P-4`) |
| Artifacts | **Uncommitted on `28ac3ad`** (HEAD when this Request was written): the harness commits them before showing it, and the Decision names that commit (`FW-HUM-006`). [rfc.md](rfc.md) **version 2, `ready`**: read "Changes from version 1", §2 (options), §3, §5 (contract), §7.2 (rollout, `PRV-1` to `PRV-4`), §9 (assumptions). [plan.md](plan.md) **version 1, `ready`**: §1 (increments), §4 (preconditions and timings), §8 (`OPT-A` variant). [trace.md](trace.md) **version 1, `ready`**. Approved and unchanged: [criteria.md](criteria.md) version 4 (`D-12`, `c44bf9d`), [product.md](product.md) version 3 (`D-08`, `97170d0`). Context: QA-7's objections ("Answer (continued) to `Q-08`") and the Handoffs `FW-REF-TECH` exit and `FW-REF-PLAN` exit above |
| Options | **1. `approve` `OPT-B`, policy `human`, with `TA-3` to `TA-5` confirmed and the folded amendment approved with `G-SCOPE` waived for it (recommended).** Consequence: the artifacts become `approved` at the named commit; the harness applies the sentence of item (6) to [criteria.md](criteria.md) as version 5 and names its commit in the Decision (no Product manager or QA session: no criterion changes); the item moves to In Progress; next sessions: a Code writer (answers `Q-09`, then `INC-01`), three reviewers, `G-INTEGRATE`; then, after `BG-001` is Done, `INC-02` with your adoption and verdict answers, three reviewers, `G-INTEGRATE`; QA acceptance; `G-RELEASE`; release. Estimated: 12 to 16 more sessions and 5 touchpoints (`G-INTEGRATE` twice, one adoption-and-verdict batch, `G-RELEASE`, plus this one). **2. `approve` `OPT-A`** (name [plan.md](plan.md) §8 in the answer): you complete `metrics.md` and `friction-log.md` to `C-3` yourself, then one increment. Consequence: about 4 fewer sessions and one fewer `G-INTEGRATE`, several hours of your time against the 36-hour budget, and the records reach acceptance unreviewed. **3. `request-changes` (`LB-09`)**, each comment naming the artifact and section (`FW-HUM-004`): to `FW-REF-TECH` (another option or contract), `FW-REF-PLAN` (another breakdown) or `FW-REF-PRODUCT`; one more Architect session and this gate again. **4. `park` (`LB-02`) or `abandon`**: not recommended; `BG-001` is nearly Done and the remaining work is records. Sub-choices you may state with 1 or 2: policy `delegated` (saves the two `G-INTEGRATE` answers, but leaves that gate unexercised in the run); the folded amendment (i) approved with `G-SCOPE` waived (recommended), (ii) rejected: the sentence stays wrong in the baseline, harmless to any pass condition, or (iii) approved through a Product manager session and a third `G-SCOPE` |
| Recommendation | **Option 1.** `OPT-B` gets the records that hold 5 of the 15 `must` criteria reviewed before acceptance, where they already failed once unread (`F-71`, `F-73`), at the cost of tokens rather than your time; `human` integration exercises `G-INTEGRATE`, the one gate of Draft v2 the run has not met; the folded sentence corrects a known-wrong statement at no session cost. The timings of item (7) are what lets `SC-F-10`, `SC-F-12`, `SC-F-21`, `SC-F-22` and `SC-F-23` be `met` at acceptance (QA-7) |
| Provisional assumptions to confirm | **`TA-3`** ([rfc.md](rfc.md) §9): commits after the release candidate that change only `items/`, delete nothing in `friction-log.md` and `metrics.md`, and leave `change-log.md` unchanged do not void `ART-ACCEPT`; checked by three commands at `G-RELEASE` and before each trunk integration (answers `OB-5`). **`TA-4`**: a working day is **8 hours**, so the budget of `SC-F-15` is 36 hours of your time for both items (only 2026-12-03, 1.5 h, is recorded). **`TA-5`**: `Q-09` (to the Code writer, open, non-blocking) is answered "no objection"; the Code writer of `INC-01` answers it on `ART-RFC` 2 and `ART-PLAN` 1 before claiming, and an objection becomes an amendment. If you reject `TA-5`, a Code writer consultation runs first and the plan may change (`FW-QST-005`, `LB-09` to `FW-REF-PLAN`). No other provisional assumption is open on the item |
| For your attention, not decided here | (a) **Owner time**: please state your time on 2026-12-04 (both items, and per item if you can) with your answer; from now on the harness appends a row each working day (`P-4`, `F-104`). (b) **`BG-001`**: its closure (with the reference-item statement of `BG-001` `D-06`) and its move to Done are the precondition `P-1` of `INC-02`. (c) The local branch `fix/BG-001-inc-01` reappeared after its removal (`F-121`); merged into `main` it would fail `SC-F-25`; `BG-001`'s clean-up removes it again. (d) `BG-001` `D-06` carries `BG-001`'s prevention actions 2 to 4 into the change log; `C-1` lists them with "Applied by" `FT-002 (BG-001 D-06)` |
| Continues meanwhile | `BG-001` (closure, Done); the harness's records; nothing on `FT-001`'s increments |
| Blocked meanwhile | In Progress: no increment starts, no change line is created (`AG-ARCH-101`). The item waits with `needs:human-approval`; `stale` after the window |
| Response window | Project default (`P-GATE-WINDOW`, 2 working days) |
| Decision points folded into it | `D-AMEND-SCOPE` (the sentence of item (6)) and `D-CLASS` (waiver of `G-SCOPE` for that sentence, `FW-CPX-005`), both only if you approve item (6) |
| Status | `answered` |
| Answer | Verbatim, from David Terranova (human owner), received in the Claude Code conversation on 2026-12-04:<br><br>"1. ok with the recommandation 2. today time spent is 30min"<br><br>Item 1: **option 1**, as recommended. Item 2 (owner time) is recorded in [metrics.md](metrics.md). Recorded as `D-13` |

---

## D-13: `G-PLAN` approve

| Field | Value |
|---|---|
| `id` | `D-13` |
| Date | 2026-12-04 |
| Decided by | David Terranova (human owner), in the Claude Code conversation: "ok with the recommandation" (answer recorded verbatim in `RQ-06`) |
| Kind | `gate` |
| Gate | `G-PLAN`, outcome `approve` |
| Statement | (1) Approved and baselined at `ab37b1c`: `ART-PRODUCT` version 3, `ART-RFC` version 2, `ART-PLAN` version 1, `ART-TRACE` version 1; `ART-CRITERIA` **version 5** at `6a72f0d` (version 4 of `D-12` with the sentence of item (6) applied by the harness). (2) Option **`OPT-B`**. (3) Integration policy **`human`**: each increment's integration needs a `G-INTEGRATE` Decision. (4) Class **M** confirmed. (5) Provisional assumptions **`TA-3`, `TA-4` (a working day is 8 hours) and `TA-5`** confirmed. (6) The folded amendment of §4 row `SCN-01` approved, `G-SCOPE` waived for that sentence only. (7) The timings and cross-item preconditions `P-1` to `P-6` of [plan.md](plan.md) §4 approved; `P-1` (`BG-001` Done) is met (`BG-001` `FW-DONE`, `837eb52`) |
| Rationale | Owner's answer, following the recommendation of the Architect (AR-2) and of the harness |
| Transition | In Refinement → **In Progress**. Next: the owner (harness) creates the change line `feat/FT-001-inc-01` from the head of the integration line; a Code writer answers `Q-09` (`P-6`), then claims `INC-01` |
| Related | `RQ-06`; `D-12`; `TA-3` to `TA-5`; [plan.md](plan.md) |

---
