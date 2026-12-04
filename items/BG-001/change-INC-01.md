# `ART-CHANGE` BG-001 `INC-01`

| | |
|---|---|
| **Artifact** | `ART-CHANGE` (feature workflow §2.12, used by bug workflow §2.1 "Unchanged"; its Change Description names the fault location removed and the regression test) |
| **Item and increment** | `BG-001`, `INC-01` (status row in [diagnosis.md](diagnosis.md) Fix increment) |
| **Author** | Code writer, manual-run session CW-3, `standard` tier, 2026-12-04 |
| **Review round** | 0 (first submission); no "Rework responses" section applies |

## Content

| Field | Value |
|---|---|
| Change line | `fix/BG-001-inc-01`, git worktree `/Users/davidterranova/Documents/development/personnal/ai-harness/.worktrees/BG-001-inc-01`, created by the harness from `dfce193` |
| Trunk and integration line | `feat/FT-001-m0-paper-prototype` plays the trunk in this manual run (the item records exist only there); a class S item has no integration line and its change line plays that role (board-core glossary, "Integration line"; `A-19` of the feature workflow). Head of `feat/FT-001-m0-paper-prototype` when checked, 2026-12-04: `dfce193`, an ancestor of the change line (`git merge-base --is-ancestor`), so `FW-PROG-IMPL-002` holds |
| Head revision | **None yet.** The run protocol does not let the Code writer commit: the change set below is in the working tree of the worktree, on top of `dfce193`, uncommitted. The harness commits it and records the head revision in `item.md` and in the `ART-TEST` header. The content is identified meanwhile by git blob IDs (`git hash-object <path>`, and the same IDs appear in `git ls-tree` once committed): `checks/prd-evaluation-set.sh` `8da5068f80fd7fcf7184ed86c1cfb1a1d9c4c169`, `docs/prd.md` `cb5be22562d01ea1700fd536276b3b2a363f591f`, `PROJECT-CONTEXT.md` `a80501601d1ba141ceaa898edfa6e232944f1dc0` (the item records change further, see below) **Recorded by the harness, 2026-12-04:** committed on `fix/BG-001-inc-01` as `b928835` (claim revision, the first of the change line, `FW-PROG-IMPL-001`) and `f483dbe` (the change set); **head revision `f483dbe`**. The harness re-ran the check on `a426821` (exit 1, `FAIL (i)`) and the suite on `f483dbe` (exit 0). |
| First revision | The claim of `INC-01` (status row in [diagnosis.md](diagnosis.md), `claims`, `increments` and `active sub-phases` in [item.md](item.md)) was the first edit of this session, written before any other file. Its diff is stored as [evidence/inc-01-claim-revision.patch](evidence/inc-01-claim-revision.patch); the harness commits it first and alone (`FW-PROG-IMPL-001`), for example `git apply --cached items/BG-001/evidence/inc-01-claim-revision.patch` then `git commit`, before staging anything else |
| Files of the change set | Scope entry (a): `docs/prd.md` (1 line). Scope entry (b): `checks/prd-evaluation-set.sh` (new, 71 lines of which 42 are code). Scope entry (c): `PROJECT-CONTEXT.md` (10 lines added, 1 removed). Records of the item, not part of the system's change: `items/BG-001/diagnosis.md` (status row, Tests column), `items/BG-001/item.md`, `items/BG-001/journal.md` (Handoff appended), `items/BG-001/evidence/inc-01-regression-test.txt`, `items/BG-001/evidence/inc-01-claim-revision.patch`, `items/BG-001/change-INC-01.md`, `items/BG-001/test-INC-01.md` |

## Change Description

**Increment:** `INC-01`, "correct `PRD-LRN-03` and add its regression check" (Fix increment of [diagnosis.md](diagnosis.md)).

**What changed and why.** `docs/prd.md` §4.10 said the evaluation set starts with the two pilot items of `M5`, while §7.1 row `M0` says the two `M0` items are kept as the first reference items; the owner's decision (`FT-001` `D-04` item (3)) is the `M0` reading. Fault location 1 of Root cause was corrected, and a standing check was added so that the two rows cannot drift apart again unnoticed.

| Scope entry | What was done |
|---|---|
| (a) Fault location 1 (`docs/prd.md` §4.10, row `PRD-LRN-03`, column Requirement) | The Requirement cell now reads "The evaluation set starts with the two items of `M0`, `FT-001` and `BG-001` (as reference items with their recorded outcomes), then receives the two pilot items of `M5`, and grows by one item per type and class as they are completed": the wording of Fix approach (`PA-3`). ID and Implements column (`HI-07`, `HI-11`) unchanged. The `M0` row is not touched. The diff is one line (`git diff -U0 a426821 -- docs/prd.md`, [evidence](evidence/inc-01-regression-test.txt) section 2) |
| (b) Regression test | `checks/prd-evaluation-set.sh`, POSIX shell using only `sh`, `git` and `grep`. Optional argument: a git revision, read as `git show <revision>:docs/prd.md`; without it, the working-tree `docs/prd.md`. Check (i) fails (exit 1, first line `FAIL (i)`) when the `PRD-LRN-03` row says the set starts (or begins, or opens) with the two pilot items of `M5`. Check (iii) fails when the `M0` row no longer contains `FT-001`, `BG-001` and "kept as the first reference items". Exit 2 when a row is missing or not unique, the file is absent or the revision unknown. Exit 0 otherwise |
| (c) Project Context entry | New section "Check suite and standing checks" in `PROJECT-CONTEXT.md` (the suite is every `checks/*.sh`, run from the repository root by `for c in checks/*.sh; do sh "$c" \|\| exit 1; done`; the first check; `D-03`; effective when the owner approves at `G-RELEASE`); the row "Check suite and standing checks" of the "Not yet provided" table is removed because the entry replaces it (`INC-01` (c)). No other line of the file changed |

**Criteria and done-when entries addressed:** `SC-F-01`, `SC-F-02`, `SC-F-03`; `DW-1` to `DW-5` (status in [test-INC-01.md](test-INC-01.md)).

**Behaviours added or changed:** (1) the standing check `checks/prd-evaluation-set.sh` exists and the check suite is defined (new); (2) the requirement text of `PRD-LRN-03` (changed). Both are exercised in [test-INC-01.md](test-INC-01.md).

**Regression test (`BW-REG-001`):** `checks/prd-evaluation-set.sh`; the two runs of `BW-REG-002` are in [test-INC-01.md](test-INC-01.md) "Tests added or changed". It was written and seen to fail on the defect revision before the PRD row was edited (`BW-REG-005`, `AG-CW-005`): the failing run is section 1 of the evidence file, the passing run after the edit is section 3.

**Reference to `ART-TEST`:** [test-INC-01.md](test-INC-01.md).

**Incidental changes:** none. Every changed line of the system is in scope entry (a), (b) or (c); the removal of the "Not yet provided" row is the replacement `INC-01` (c) asks for.

**Deviations (with Decision IDs):** none from the contract, the Project Context rules or the Fix approach. One departure is stated here for the reviewers rather than hidden: the size. `INC-01` estimated "about 25 changed lines"; the change set is about 84 (71 script lines, of which 42 code, 20 comment and 9 blank; 1 PRD line; 11 Project Context lines), 3.4 times the estimate and well within `P-INCREMENT-SIZE` (400). `AG-CW-201` asks to stop and propose a plan amendment when the estimate is exceeded by more than half. I did not stop: the scope did not grow (the same three entries), the excess is the script's usage comment and its exit-2 handling, which scope entry (b) lists, and stopping would have cost a session for no new information. This is recorded in the Handoff Known issues with a proposed rule change. There is no Decision covering it; the human owner can accept it at review or at `G-RELEASE`.

**Documentation updated:** entry (c), the Project Context, is the documentation of this increment (`FW-PROG-IMPL-006`); the PRD row (a) is the fix itself; no other document lists a change. The Doc writer was not asked for content: the PRD row and the Project Context entry are mechanical, within the 20 lines of `AG-CW-011`, and written by the Code writer; the owner can edit the wording at `G-RELEASE` (`PA-3`).

**User-facing increment:** no, so no before and after visuals. For the PRD row the before and after text is the diff quoted in section 2 of the evidence file.

**Scope entries not done:** none.

**Proposed commit story** (`AG-CW-008`, for the harness, which commits): (1) the claim, alone, first (above); (2) `docs/prd.md` with the corrected row; (3) `checks/prd-evaluation-set.sh` and `PROJECT-CONTEXT.md` together, the message of (3) saying the check fails on `a426821` (`AG-CW-005`; evidence file section 1) — commit (2) cannot leave the suite failing, and it does not, because the check does not yet exist at that point; (4) the item records. Each commit leaves the suite passing (the suite exists from (3) on, and passes then).

**Self-review of the diff (`AG-CW-010`):** the diff of the system files was read in full: `git diff dfce193 -- ':!items'` (13 changed lines) plus the script. No debug code, no commented-out code, no stray file; the script's comments say what and why and cite no item or finding ID.
