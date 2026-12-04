# `ART-CHANGE` FT-001 `INC-02`: Change log, adoption and verdict

| | |
|---|---|
| **Artifact** | `ART-CHANGE` (feature-workflow §2.12) |
| **Item** | `FT-001`, increment `INC-02` (status row in [plan.md](plan.md) §3) |
| **Version** | 2 (review round 2 rework by CW-8; version 1 was the first submission, review round 0; the section "Rework responses (round 2)" applies) |
| **Status** | `submitted`, round 2: ready for round 2 of `FW-REV-CODE` and `FW-REV-QA`; whether `FW-REV-SEC` repeats is the harness's call (SA-3 passed at `478cf54`; the rework changes two cells of `change-log.md` and records, see "Round 2") once the harness has committed the rework and brought the line up to date (see Content). Version 1 was `submitted` for round 1 |
| **Author** | Code writer, `standard` tier: manual-run session CW-6 (the change log as proposed, up to the `interruption` Handoff), manual-run session CW-7 (adoption `D-17`, verdict `D-18`, the re-checks, these records) and manual-run session CW-8 (round 2 rework, section "Round 2" and "Rework responses (round 2)") |
| **Date** | 2026-12-04 |

## Content

| Field | Value |
|---|---|
| Change line | `feat/FT-001-inc-02`, a git worktree created by the harness from `f59315d`. At the start of CW-7 its head was `ac914b6` (the integration line `feat/FT-001-m0-paper-prototype` at `55ac9cf`, carrying `D-17` and `D-18`, merged in) |
| Revisions (`F-CODE-03`) | **Round 1 reviewed revision: `478cf54`** (`feat/FT-001-inc-02` head when CR-3, QA-12 and SA-3 reviewed; blobs `change-log.md` `c0c9b91`, `plan.md` `c66f894`). **Round 2 rework started from `7bfbd7d`** (the merge of the integration line at `43e92fb`, carrying the round 1 Handoffs, into the change line; `git rev-parse HEAD` at the start of CW-8). The round 2 head revision is the commit the harness makes of the rework; **the harness records it here, in the header of [test-INC-02.md](test-INC-02.md) and in the status row of [plan.md](plan.md) §3 when it commits** (the Code writer does not commit, run protocol). The blob IDs of the rework are in "Round 2" below |
| Head revision (version 1, round 1) | **None yet for the work of CW-7.** The run protocol does not let the Code writer commit: the work of this session is in the working tree of the worktree, uncommitted, on top of `ac914b6`. The harness commits it and records the head revision here and in the header of [test-INC-02.md](test-INC-02.md). Until then the content is identified by git blob IDs (`git hash-object <path>`): `items/FT-001/change-log.md` `c0c9b919c53ee191f0f7946a991e24c98d3fa455`, `items/FT-001/plan.md` `c66f8948e2478a51633644f3d685e2ac41a298e4`. This file and `test-INC-02.md` cannot carry their own blob IDs |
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

## Round 2 (rework by CW-8, 2026-12-04)

**Starting point.** Worktree `feat/FT-001-inc-02` at `7bfbd7d` (round 1 reviewed revision `478cf54`; see "Revisions" in Content). Findings answered: `F-CODE-01` (`major`), `F-CODE-02` (`minor`), `F-CODE-03` (`note`) of CR-3 and `F-QA-07` (`major`) of QA-12. Round 1 verdicts: code `changes-requested`, QA `changes-requested`, security `pass` (SA-3).

**What changed (nothing else).**

| File | Change |
|---|---|
| `items/FT-001/change-log.md` | Two cells, both in the `Requirement IDs` column. `CL-19` (line 60): `` `FW-REV-ACCEPT`, `FW-REF-PLAN` `` becomes `` `FW-REF-PLAN-001`, `FW-REV-ACCEPT-003`, `FW-REV-ACCEPT`, `FW-REF-PLAN` ``. `CL-49` (line 114): `` `FW-REV-CODE` `` becomes `` `FW-REV-CODE-001`, `FW-REV-CODE` ``. The change sentence, `Sources`, `Adopted by` and `Applied by` cells of both rows are unchanged, and so is every other row, the header (`Version` stays 2: the header table is not touched) and the disposition table. The edit does not change what `D-17` adopted: the same 63 changes, the same 135 friction IDs, the same `Adopted by` cell (`` `D-17` ``). The phase IDs stay in the cells beside the numbered ones |
| `items/FT-001/plan.md` | The status row of `INC-02` keeps `in-review` and notes "round 2 rework by CW-8" and the claim of CW-8 (the claim revision of this session, the first edit of the worktree) |
| `items/FT-001/test-INC-02.md` | Header revisions, the `DW-02-4` pattern of the appendix script `dwcheck.py`, the new section "Round 2" |
| `items/FT-001/change-INC-02.md` | This section, "Revisions" in Content, version, status and author cells |

**Rule IDs chosen** (each verified in `docs/`, the lines are quoted in [test-INC-02.md](test-INC-02.md) "Round 2"):

- `CL-19` (cross-item preconditions of acceptance in `ART-PLAN`, required by the entry criteria of `FW-REV-ACCEPT`): `FW-REF-PLAN-001` ("Every section of `ART-PLAN` is complete (§2.10)": the change adds a precondition record to `ART-PLAN`, so that sections' completeness is the rule it touches) and `FW-REV-ACCEPT-003` (the acceptance exit criterion that `F-113` shows cannot be met while `BG-001` is not Done; it is the rule the new precondition conditions).
- `CL-49` (which rule wins when the owner's review-publishing rule differs from the report format): `FW-REV-CODE-001` ("An `ART-REVIEW` of kind `code` exists for the head revision with every section complete (§2.14)": the report format of the review).

**Check change (`F-CODE-02`).** In `dwcheck.py` (appendix of [test-INC-02.md](test-INC-02.md)) the `DW-02-4` pattern now is the rule ID of [criteria.md](criteria.md) "Terms": `(?:BC|FW|BW|RW|AG|PRD|LB|HO)-(?:[A-Z]+-)*[0-9]+` (the pattern of `scan.py`), and the script exits 1 when a row has no rule ID or no source. Results and negative controls: "Round 2" of `ART-TEST`.

**Not changed, on purpose (`F-CODE-04` to `F-CODE-08`, `F-QA-08` to `F-QA-12`, `F-SEC-01` to `F-SEC-07`).** Notes and a resolved item; acting on `F-CODE-04` (area of `CL-42`), `F-CODE-05` (`F-72`), `F-CODE-07` (kinds of `no specification change`), `F-CODE-08` (tier wording) or the dispositions and tiers would change what `D-17` and `D-18` adopted. They are carried to acceptance (listed in the Handoff of CW-8). `F-CODE-06` (an optional clause on `CL-62` and `CL-63`) is not done for the same reason: the verdict paragraph is part of what `D-18` adopted.

**Deviations (with Decision IDs):** none. The reading stated in the Required action of `F-CODE-01` is followed (only the `Requirement IDs` column changes, so no owner Decision is needed); if a reviewer reads it otherwise, the other way out is the one that finding names.

### Rework responses (round 2)

| Finding | Response | Revision |
|---|---|---|
| `F-CODE-01` (`major`) | `fixed`: numbered rule IDs added to `CL-19` and `CL-49` (above) | the commit the harness makes of this rework; blob IDs in "Round 2" of `ART-TEST`; started from `7bfbd7d` |
| `F-CODE-02` (`minor`) | `fixed`: `dwcheck.py` uses the rule-ID pattern of the Terms and exits 1 on a row without one; run on the fixed log: 0 rows without a rule ID; negative controls fail as they should (`ART-TEST` "Round 2") | same |
| `F-CODE-03` (`note`) | `fixed` as far as the Code writer can: the revisions are recorded in Content ("Revisions") here and in the header of `ART-TEST`: round 1 reviewed `478cf54`, round 2 started from `7bfbd7d`; the round 2 head is recorded by the harness at its commit | same |
| `F-QA-07` (`major`) | `fixed`: same as `F-CODE-01`; option (a) of the Required action | same |
| `F-CODE-04` to `F-CODE-08`, `F-QA-08` to `F-QA-12`, `F-SEC-01` to `F-SEC-07` | not acted on: notes or resolved, no action required of the Code writer; carried to acceptance | not applicable |

**Blob IDs of the rework** (`git hash-object`, at the end of the session): `items/FT-001/change-log.md` `228b81ea1ea49cd8332ab4d42b0d9ac070b17e62`, `items/FT-001/plan.md` `e51f3c11f180ff679770007e163d96482bc816c0`. This file and `test-INC-02.md` cannot carry their own blob IDs.
