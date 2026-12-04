# `ART-TEST` BG-001 `INC-01`

| | |
|---|---|
| **Artifact** | `ART-TEST` (feature workflow §2.13; bug workflow §2.1 adds the two runs of `BW-REG-002` under "Tests added or changed") |
| **Item and increment** | `BG-001`, `INC-01` |
| **Author** | Code writer, manual-run session CW-3, `standard` tier, 2026-12-04 |

## Header

| Field | Value |
|---|---|
| Increment | `INC-01` |
| Change line | `fix/BG-001-inc-01` (worktree `/Users/davidterranova/Documents/development/personnal/ai-harness/.worktrees/BG-001-inc-01`) |
| Head revision | **None yet:** the change set is uncommitted (run protocol), on top of `dfce193`. This report applies to the working tree whose system files have the blob IDs `checks/prd-evaluation-set.sh` `8da5068f80fd7fcf7184ed86c1cfb1a1d9c4c169`, `docs/prd.md` `cb5be22562d01ea1700fd536276b3b2a363f591f`, `PROJECT-CONTEXT.md` `a80501601d1ba141ceaa898edfa6e232944f1dc0` (re-verified at the end of the session, [evidence](evidence/inc-01-regression-test.txt) section 9). The harness records the head revision when it commits; the committed blobs must carry the same IDs (`git ls-tree <head> checks/ docs/prd.md PROJECT-CONTEXT.md`). Until then `FW-PROG-TEST-006` is met only in this form (see the Handoff, Known issues) **Recorded by the harness, 2026-12-04:** committed on `fix/BG-001-inc-01` as `b928835` (claim revision, the first of the change line, `FW-PROG-IMPL-001`) and `f483dbe` (the change set); **head revision `f483dbe`**. The harness re-ran the check on `a426821` (exit 1, `FAIL (i)`) and the suite on `f483dbe` (exit 0). |
| Environment | Local, macOS, git 2.54.0, `sh` of the system. The Project Context has no shared verification environment ("Environments ... Not provided"), so none was used |
| Evidence | Commands and full output: [evidence/inc-01-regression-test.txt](evidence/inc-01-regression-test.txt) (section numbers below refer to it) |

## Tests added or changed

One test file, one test per assertion; both assertions are lines of the same script.

| Test identifier | Covers |
|---|---|
| `checks/prd-evaluation-set.sh`, check (i) | `SC-F-01` checklist item (i); `SC-F-02` (it is the failing assertion on the defect revision); `SC-F-03` (it reads the Requirement cell of the `PRD-LRN-03` row, the location in scope); `DW-1`, `DW-2` |
| `checks/prd-evaluation-set.sh`, check (iii) | `SC-F-01` checklist item (iii); `DW-2`, `DW-5` |

**The two runs of `BW-REG-002`** (revision, command, result), both from the root of the worktree with the script as stored there:

| Run | Revision of `docs/prd.md` | Command | Result | Failing assertion |
|---|---|---|---|---|
| Defect side | `a426821` | `sh checks/prd-evaluation-set.sh a426821` | exit 1; output `FAIL (i): PRD-LRN-03 says the evaluation set starts with the M5 pilot items` then `PASS (iii): ...`. Section 1, run before the PRD row was edited, and again in section 3 and section 9 after the edit | (i), the one that checks `SC-F-01` checklist item (i), the expected result of the reproduction procedure |
| Fix side | Working tree with the corrected row (head content) | `sh checks/prd-evaluation-set.sh` | exit 0; output `PASS (i): ...` and `PASS (iii): ...`. Sections 3, 6 and 9 | none |

Other revisions run for information, not counted as a run of `BW-REG-002`: `dadaf59`, where check (iii) also fails because its `M0` row names no item ID (section 1, with the reason).

Sensitivity of the test: it was seen to fail for the expected reason on the defect revision before the fix existed (`AG-CW-005`, `BW-REG-005`), and the fix is the only change between the failing and the passing run of the same script (the script is identical in both; only the file read differs).

## Check results

Environment for all rows: local.

| Check | Command | Result | Passed / failed / skipped |
|---|---|---|---|
| Check suite (the whole suite, defined by the Project Context entry of this increment) | `for c in checks/*.sh; do sh "$c" \|\| exit 1; done`, from the worktree root, on the working tree | exit 0; two `PASS` lines, no `FAIL` line (sections 6 and 9) | 1 script run, 1 passed, 0 failed, 0 skipped; 2 assertions passed, 0 failed |
| Standing checks | The Project Context declared none before this increment; its only standing check is `checks/prd-evaluation-set.sh`, the row above | as above | as above |
| `EXT-INCREMENT-BAR` steps | None registered in the Project Context | not applicable | not applicable |
| Build and static checks (`FW-PROG-IMPL-005`) | None is declared in the Project Context: a Markdown and shell change with no build. For information, `shellcheck -s sh checks/prd-evaluation-set.sh` (0.12.0, installed locally, not part of the suite; section 11) reports two info-level SC2016 notes on lines 47 and 48 (literal backticks inside single quotes, which is intended) and nothing else; left as is. The script was run with the system `sh` on macOS, and the two runs of `BW-REG-002` were repeated with `dash` and with bash in POSIX mode (section 10: same exit codes and output); busybox `sh` and a Linux `sh` were not available: not verified there | not applicable | not applicable |

## Skipped, disabled or removed tests

None. No test existed on the trunk (`checks/` does not exist at `dfce193`), so none could be skipped, disabled or removed (`FW-PROG-TEST-004`), and no check was weakened (`FW-PROG-TEST-103`).

## Behaviours not automatically testable

| Behaviour | Alternative verification |
|---|---|
| `SC-F-01` checklist item (ii) (the `PRD-LRN-03` row names `FT-001` and `BG-001`, or says nothing about the first members) | `inspection` (`DW-3`): procedure P on the working tree prints the new text naming both items ([evidence](evidence/inc-01-regression-test.txt) section 4). The test does not check it because the criterion accepts either form |
| `SC-F-01` checklist item (iv) (no other passage says the `M5` items come first) | `inspection` (`DW-3`): `git grep -n -i 'evaluation set\|reference item' -- docs/prd.md`, six hits read, none says the `M5` items come first (section 4). The wording search of E7 in [evidence/rca-experiments.txt](evidence/rca-experiments.txt) covers the other files at `a426821` |
| `SC-F-03`: the Requirement cell differs from its text at `a426821` | `inspection` (`DW-4`): `git diff -U0 a426821 -- docs/prd.md` shows one changed line, the row `PRD-LRN-03` (section 2) |
| The exit-2 paths of the script (row missing, row duplicated, no file, unknown revision) | Run by hand, not part of the suite: four commands, each exit 2 with the message the script defines (section 5). Not covered by an automated test, and no check of the suite would notice a change to those paths |
| The wording of the new `PRD-LRN-03` text | Owner's judgement at `G-RELEASE` (`PA-3`) |

## Done-when status

| # | Entry | Status | Proof |
|---|---|---|---|
| `DW-1` | The check run on `a426821` exits non-zero and its first line begins `FAIL (i)` | **met**, with one difference from the entry's wording: it says "run from the head of the change line", and no head revision exists (uncommitted); the run is from the worktree root, where the script is as it will be committed | Section 1 and section 9: exit 1, first line `FAIL (i): ...` |
| `DW-2` | The check run on the head of the change line exits 0 | **met** on the working tree (same difference as `DW-1`) | Sections 3, 6 and 9: exit 0 |
| `DW-3` | Procedure P on the head prints the new text and the unchanged `M0` text; the `git grep` of `SC-F-01` (iv) has no hit saying the `M5` items come first | **met** on the working tree (same difference) | Section 4: line 241 new text, line 307 `M0` row unchanged (`git diff` of the file touches no other line, section 2); six `git grep` hits read |
| `DW-4` | The change set shows only entries (a), (b) and (c); the PRD diff is the one row; incidental changes listed | **met**, with a difference in the command: `git diff a426821..HEAD --stat` would also list the records of `FT-001` and `BG-001` committed between `a426821` and `dfce193`, and no head exists; used instead `git diff --stat dfce193 -- ':!items'` and `git status --short`, so the base is the line the change line was created from | Section 7: `docs/prd.md` 1 line, `PROJECT-CONTEXT.md` 11 lines, `checks/` new; `ART-CHANGE` lists the item records and "none" for incidental changes |
| `DW-5` | The suite command, run from the repository root on the head, exits 0; counts 1 run, 1 passed, 0 failed, 0 skipped | **met** on the working tree (same difference) | Sections 6 and 9; counts in the Check results table |

No criterion is set to `met` here (`FW-PROG-TEST-102`): the Tests column of the Fix criteria in [diagnosis.md](diagnosis.md) names the tests only. The status row of `INC-01` is `in-review` (`FW-PROG-TEST-008`).
