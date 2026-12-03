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
