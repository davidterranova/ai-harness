# `ART-CHANGE` FT-001 `INC-02`: Change log, adoption and verdict

| | |
|---|---|
| **Artifact** | `ART-CHANGE` (feature-workflow §2.12) |
| **Item** | `FT-001`, increment `INC-02` (status row in [plan.md](plan.md) §3) |
| **Version** | 1 (review round 0, first submission; no "Rework responses" section applies) |
| **Status** | `submitted`: ready for `FW-REV-CODE`, `FW-REV-SEC` and `FW-REV-QA` once the harness has committed the change set and brought the line up to date (see Content) |
| **Author** | Code writer, `standard` tier: manual-run session CW-6 (the change log as proposed, up to the `interruption` Handoff) and manual-run session CW-7 (adoption `D-17`, verdict `D-18`, the re-checks, these records) |
| **Date** | 2026-12-04 |

## Content

| Field | Value |
|---|---|
| Change line | `feat/FT-001-inc-02`, a git worktree created by the harness from `f59315d`. At the start of CW-7 its head was `ac914b6` (the integration line `feat/FT-001-m0-paper-prototype` at `55ac9cf`, carrying `D-17` and `D-18`, merged in) |
| Head revision | **None yet for the work of CW-7.** The run protocol does not let the Code writer commit: the work of this session is in the working tree of the worktree, uncommitted, on top of `ac914b6`. The harness commits it and records the head revision here and in the header of [test-INC-02.md](test-INC-02.md). Until then the content is identified by git blob IDs (`git hash-object <path>`): `items/FT-001/change-log.md` `c0c9b919c53ee191f0f7946a991e24c98d3fa455`, `items/FT-001/plan.md` `c66f8948e2478a51633644f3d685e2ac41a298e4`. This file and `test-INC-02.md` cannot carry their own blob IDs |
| First revision | The claim of CW-7 was the first edit made in the worktree in this session: the status row of `INC-02` in [plan.md](plan.md) (instance CW-7), written before any other file (`FW-PROG-IMPL-001`). The first revision of the change line itself is the claim of CW-6 (`34e34f8`); this edit replaces the instance in the same cell and, after the claim, sets the row to `in-review` at exit (`FW-PROG-TEST-008`) |
| Bringing the line up to date | The line contains the integration line as of `55ac9cf` (`FW-PROG-IMPL-002` met at the start of this session). The records of this session on the integration line (the claim in `item.md`, the Handoff and the friction rows the harness appends) advance the integration line; the harness merges it again before review (`FW-REV-002`) |
| Files of the change set | `items/FT-001/change-log.md` (new at `81de8b4`, 323 lines; this session: +73, -70 against it, 326 lines now), `items/FT-001/plan.md` (+1, -1 against `f59315d`: the status row). Against the fork point `f59315d` the two files show 326 added lines in `change-log.md` and 1 added, 1 deleted in `plan.md`: **328 changed lines** against the estimate of 270 to 400 (within `P-INCREMENT-SIZE`, 400). Two new files, the increment's own artifacts: `items/FT-001/change-INC-02.md` and `items/FT-001/test-INC-02.md`. Neither is counted, as for `INC-01`. On the integration line, written there and not here (plan §5 "Where records go"): the claim in `items/FT-001/item.md` and the entries of `items/FT-001/journal.md`. `metrics.md` and `friction-log.md` are unchanged (no cell found wrong) |

## Change Description

**Increment:** `INC-02`, "Change log, adoption and verdict" ([plan.md](plan.md) §1). It produces the Draft v3 change log (`C-1`), carries the owner's adoption (`C-2`) and records the verdict where the log must agree with it (`C-4`), and re-checks the records of `INC-01` at the head. No specification file and no other item is touched (`SC-F-14`, `D-04` (1)).

**What changed and why, by scope entry.**

| Scope entry | What was done |
|---|---|
| (1) `C-1`: `change-log.md` | Written by CW-6 (63 changes `CL-01` to `CL-63` over 11 of the 16 files that `ls docs/workflows docs/agents docs/prd.md` lists; `No change: <reason>` for the other 5; 150 disposition rows `F-01` to `F-150`; prevention actions 2 to 4 of `BG-001` as `CL-59` to `CL-61`). Not changed in content by CW-7 except as the two Decisions require (next rows) |
| (2) `C-2`: the `Adopted by` cells | `D-17` adopts all 63 changes as proposed at `81de8b4`, none excluded. The `Adopted by` cell of each of the 63 change rows now reads `` `D-17` `` (was `proposed`). The dispositions are unchanged (135 `adopted`, 13 `no specification change`, 2 `not adopted`: `F-70`, `F-125`) because no change is excluded. Header: `Status` is `ready` and cites `D-17`, `Q-12` and `D-18`; `Version` is 2 (version 1 as proposed at `81de8b4`, version 2 with the Decisions applied); `Author` names CW-6 and CW-7; the cutoff cell now says that `F-151` to `F-155` (logged at `55ac9cf`) and any later entry are not dispositioned and go to the input of `FT-002`. The 13 + 2 friction entries and `F-151` to `F-155` were **not** added to or removed from the disposition table (cutoff `F-150` at `f59315d`) |
| (3) `C-4`: the verdict | `D-18` is `go with changes` with 18 changes, adding `CL-44` to the 17 of the recommendation. In "Priority for `M2`": a paragraph that states the verdict, lists the 18 `CL` IDs and carries the caution of `D-18` (class XS lane, code increment, class L, research workflow not run in `M0`); `CL-44` moved out of the tier "Before `M3`, or when the role or path first runs" (36 to 35 changes) into a tier row "Blocks `M2`" of its own with its reason; the introductory sentence now says 18 of the 63 and that `CL-44` was added by `D-18`. Tier counts after the edit: 18 + 35 + 10 = 63, every `CL` ID in exactly one tier. The 18 of the tier equal the 18 of the `D-18` Statement |
| (4) Re-checks at the head | `DW-01-1` to `DW-01-7` repeated on the change line and on the integration line (`metrics.md` and `friction-log.md` are byte-identical in the two trees; the journals differ only by what the harness will append): all hold; 0 cells found wrong, so `metrics.md` and `friction-log.md` are unchanged. The sum of owner time against `SC-F-15` is stated in [test-INC-02.md](test-INC-02.md) |

**Criteria and done-when entries addressed:** `SC-F-10`, `SC-F-12`, `SC-F-13`, `SC-F-21`, `SC-F-22`, `SC-F-23`, `SC-N-03`, `SC-N-05`; re-checked: `SC-F-04` to `SC-F-06`, `SC-F-08`, `SC-F-15`, `SC-F-17`, `SC-F-19`, `SC-F-26`; `DW-02-1` to `DW-02-9` (status in [test-INC-02.md](test-INC-02.md)). Constraints on this change set checked: `SC-F-14`, `SC-F-25`, `SC-N-01`, `SC-N-02`, `SC-N-04`. No criterion is set to `met` here (`FW-TRC-005`); the Evidence and Status cells of [trace.md](trace.md) are QA's and are unchanged, and the Tests column reads "not applicable" for every `INC-02` row (all are `inspection` or `command`).

**Behaviours added or changed.** The records have no automated test, so each is a property that `ART-TEST` checks by a stated command or an inspection: (1) every `Adopted by` cell of `change-log.md` names `D-17` and the header `Status` is `ready` (changed); (2) every friction ID the `D-17` Statement adopts is cited by at least one change row (unchanged, re-checked); (3) the tier "Blocks `M2`" of the change log equals the `CL` list of the `D-18` Statement (changed); (4) the change log carries the verdict value and the caution (new); (5) the dispositions, the cutoff and the 16 subsections are as at `81de8b4` (unchanged).

**Reference to `ART-TEST`:** [test-INC-02.md](test-INC-02.md).

**Incidental changes:** none to the records. The two files `change-INC-02.md` and `test-INC-02.md` are the increment's own `ART-CHANGE` and `ART-TEST` (`FW-PROG-IMPL-009`, `FW-PROG-TEST-006`), listed by `DW-02-9` as amended by `D-14`. The `Version` bump of `change-log.md` from 1 to 2 and the `Author` cell naming two sessions are the header fields `C-1` and `C-2` ask the log to carry once adopted; no field was added to the header table.

**Deviations (with Decision IDs):** none from the contract, the plan or a Project Context rule. Readings for the reviewers rather than hidden: (a) `C-1` says `Adopted by` holds "the owner's Decision ID"; for the adopted-with-verdict changes it holds `D-17` only (the verdict `D-18` is cited in the priority section, not in the cells, so that `SC-F-12` reads one Decision); (b) the `Cutoff` cell now names `F-151` to `F-155` because they exist at `55ac9cf`; this is a statement, not a disposition, and the instruction of the harness was "at most"; (c) the tier row of `CL-44` is a separate row rather than a merge into an existing row because its reason (cost per session, from `metrics.md`) differs from the others.

**Documentation updated:** no change needed: the specifications are frozen and no Project Context entry changes (plan §1, "Documentation to update": none). The Doc writer was not asked: no document is listed.

**User-facing increment:** no.

**Scope entries not done:** none. **Not done by me, by the run protocol:** the commit, the head revision, the merge of the integration line before review, the recording of friction and of the session row in `friction-log.md` and `metrics.md` (the harness appends them; the Handoff lists the friction found from `F-156`).

**Proposed commit story** (`AG-CW-008`, for the harness): (1) `plan.md` alone, the claim of CW-7 (it also carries the `in-review` value set at exit: if the harness wants the claim apart, apply the claim wording first and the `in-review` value with the records); (2) `change-log.md`; (3) `change-INC-02.md` and `test-INC-02.md`; then the merge of the integration line, and the head revision recorded in the two artifacts. The check suite passes on each (these are records; the suite reads `docs/prd.md`).

**Self-review of the diff (`AG-CW-010`):** `git diff f59315d` limited to the two files of the change set was read in full, and `git diff 81de8b4 -- items/FT-001/change-log.md` (the session's own edit: 63 row lines, the header, the priority section) was read in full. No debug text, no commented-out text, no stray file in the worktree (`git status --short` lists `plan.md` and `change-log.md` as modified and the two new files as untracked). The scripts used live in the session's scratchpad (`cw6/` and `cw7/`), outside the repository; `test-INC-02.md` quotes the commands.
