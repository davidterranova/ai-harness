# `ART-REVIEW` FT-001 `INC-02`, kind `qa`, round 2

| | |
|---|---|
| **Artifact** | `ART-REVIEW` (feature workflow §2.14; `FW-REV-QA`) |
| **Item** | `FT-001` |
| **Version** | 1 (round 2; immutable once issued except the status of its findings, `FW-ART-004`) |
| **Status** | `issued` |
| **Author** | QA, manual-run session **QA-13**, `standard` tier |
| **Date** | 2026-12-04 |
| **Kind** | `qa` |
| **Increment** | `INC-02` ("Change log, adoption and verdict", [plan.md](plan.md) §1) |
| **Revision verified** | **`efae599`** (full `efae599f78e7167b1465f427f0d1594a0bf0a29a`), head of `feat/FT-001-inc-02`: the rework commits `b30992a` (claim and status row), `549bd93` (two cells of `change-log.md`), `afdfbb3` (`ART-CHANGE`, `ART-TEST`), `0862193` (Handoff of CW-8) and the update merge `efae599`. Round 1 reviewed `478cf54` |
| **Round** | 2 (round 1: [review-INC-02-qa-r1.md](review-INC-02-qa-r1.md), QA-12, `changes-requested`) |
| **Reviewing role and instance** | QA, manual-run session **QA-13**. QA-13 authored no part of the change set and took no part in round 1 (`FW-REV-102`) |
| **Evidence** | Sections `R0` to `R5` of the appendix below (commands and key output). The script is in the scratchpad of the session, outside the repository: `qa13/dw04.py` |

## Scope reviewed

**Delta since the round-1 report (`FW-REV-105`).** `F-QA-07` and the entries of round 1 that the rework could touch. Run again with commands of my own: `DW-02-4` (R1, R2), `DW-02-8` (R4), `DW-02-9` (R5). Reused from round 1 because the file they read is unchanged (R0): `DW-02-1` to `DW-02-3`, `DW-02-5`, `DW-02-6`, `DW-02-7` (`friction-log.md`, `metrics.md`, `criteria.md` have equal blob IDs at `478cf54` and `efae599`; `change-log.md` differs in two cells; `journal.md` gained 138 lines and lost none). `SC-F-13` rests on `DW-02-2` and stands. Not run again: the preliminary checks of the criteria verified at `acceptance` (their files are unchanged).

### Entry check

| Criterion | Result | Evidence |
|---|---|---|
| `INC-02` is `in-review` | met: the status row of [plan.md](plan.md) §3 reads `in-review`, round 2 rework by CW-8 | R5 (`plan.md`: one line differs from the merge base) |
| Head revision to review is named | met: `efae599`; the round 2 head was recorded by the harness commits, not by `ART-TEST`, which says so ("the harness records the round 2 head") | [test-INC-02.md](test-INC-02.md) Header |

## Findings

No new finding. Status of the findings of round 1 that concern QA (the findings of the code and security reviewers are theirs):

| ID | Severity | Status at round 2 | Note |
|---|---|---|---|
| `F-QA-07` | `major` | **`resolved`** | R1 to R3 |
| `F-QA-08` | `note` | `open`, carried to acceptance (no action in this increment) | Unchanged: `friction-log.md` has the same blob ID as at round 1 (R0); the owner reads `SC-F-05` at acceptance |
| `F-QA-09` | `note` | `open`, carried to acceptance | `SC-N-03` still needs a reading, a waiver at `G-RELEASE` or an amendment; no file it covers outside `INC-02` changed |
| `F-QA-10` | `note` | `open`, carried to acceptance | `metrics.md` unchanged (same blob ID); nothing fails |
| `F-QA-11` | `note` | `open`, for the harness | `item.md` is the harness's: at `efae599` it differs from round 1 by the claim of CW-8 (3 lines), not by the stale cells; the harness updates them at integration |
| `F-QA-12` | `note` | `resolved` (round 1) | Unchanged |

### `F-QA-07`

| Field | Value |
|---|---|
| Severity | `major` |
| Location | [change-log.md](change-log.md), `Requirement IDs` cells of `CL-19` and `CL-49` |
| Related criterion | `DW-02-4` of [plan.md](plan.md); `C-1` of [rfc.md](rfc.md) §5 |
| Status | `resolved` |

**Observed.** Option (a) of round 1 was taken. `CL-19` now reads `FW-REF-PLAN-001`, `FW-REV-ACCEPT-003`, `FW-REV-ACCEPT`, `FW-REF-PLAN` and `CL-49` reads `FW-REV-CODE-001`, `FW-REV-CODE`; the phase IDs are kept beside the numbered ones, which does not matter for "at least one". The three numbered IDs are defined as criteria in `docs/workflows/feature-workflow.md` (lines 649, 801, 744: the `Exit criteria` row of the phase, each ID followed by its text) and are real rules of the phases the cells name. With my own command, on the definition of "Terms" in [criteria.md](criteria.md), `DW-02-4` is met on `efae599` and fails on the log of `478cf54` for exactly `CL-19` and `CL-49` (R1). **Required action:** none.

## Kind section: `qa`

### Build and environment verified

The tree of `feat/FT-001-inc-02` at `efae599` in the worktree; local macOS, git, `/bin/sh` of the system, `python3 -I` read-only. Linux `sh` not verified (as in round 1). The worktree was not changed except the files named in the run protocol.

### Done-when entries of `INC-02`

| # | Entry | Result | Evidence (method, location, revision, date, role) |
|---|---|---|---|
| `DW-02-1` | Six header fields and cutoff | **`met`** (round 1, file unchanged outside two cells) | The two changed lines are rows `CL-19` and `CL-49`; the header is not in the diff. R0; `efae599`; 2026-12-04; QA-13 |
| `DW-02-2` | 16 files, each with a table or `No change:` | **`met`** (round 1, same reason) | `git diff -U0 478cf54 efae599 -- change-log.md` touches lines 60 and 114 only; `docs/` has no difference since `478cf54` (R0) |
| `DW-02-3` | One disposition row per `F-01` to `F-150` | **`met`** (round 1, same reason) | Disposition section not in the diff; `friction-log.md` blob equal (R0) |
| `DW-02-4` | Every change row has at least one rule ID and one source; no `CL` ID repeats | **`met`** | 63 rows, 63 distinct `CL` IDs, 0 without a rule ID (pattern of the Terms, R1), 0 without a source (every `Sources` cell has an `F-nn` that exists in `friction-log.md`, or a `PA-n`); 128 distinct rule IDs in the column, 0 absent from `docs/`; `CL-19` cites `FW-REF-PLAN-001`, `FW-REV-ACCEPT-003`, `CL-49` cites `FW-REV-CODE-001`, all three found as defined rules (R2, R3). `inspection` by script; `efae599`; 2026-12-04; QA-13 |
| `DW-02-5` | `D-17` exists, adopted IDs in change rows, `Adopted by` names it | **`met`** (round 1) | 63 of 63 `Adopted by` cells still read `D-17`; `Sources` cells unchanged; `journal.md` only gained lines (R0) |
| `DW-02-6` | Verdict Question with one `Recommendation` value | **`met`** (round 1) | `journal.md` entries `Q-13`, `D-18` not edited (0 lines removed, R0) |
| `DW-02-7` | `DW-01-1` to `DW-01-7` hold | **`met`** (round 1) | `friction-log.md` and `metrics.md` equal blob IDs (R0); the new Handoffs of CR-3, SA-3, QA-12 and CW-8 are additions to the journal that round 1 and CW-8 read; CW-8 notes 7 `LB` mentions instead of 6, the count `DW-01-7` reads is 1 counted against 1 recorded under the reading of round 1 and I did not find a change of that reading. Not run again in full |
| `DW-02-8` | As `DW-01-8` | **`met`** | `git diff --stat a426821 <HEAD> -- docs/workflows docs/agents` prints nothing (on the change line and on `feat/FT-001-m0-paper-prototype`); the two greps print nothing, exit status 1, on `items` and `PROJECT-CONTEXT.md` of the worktree (and nothing on the main checkout, which holds the journal); the suite exits 0 with `PASS (i)` and `PASS (iii)` (R4) |
| `DW-02-9` | `git diff --name-only <base> HEAD` lists only the allowed files | **`met`** | Base `0862193` (the integration head, after the update merge): `change-INC-02.md`, `change-log.md`, `plan.md`, `test-INC-02.md`, `trace.md` and the three round 1 reports `review-INC-02-{code,qa,sec}-r1.md`. All are allowed by `DW-02-9` as amended by `D-14` (the increment's own records, the review reports, the Evidence and Status cells of `trace.md`); `plan.md` differs in one line, the status row. With `f59315d` the list also shows `friction-log.md`, `item.md`, `journal.md`, `metrics.md`, which the merges brought, not the increment (R5). The increment's own files are the same four as in round 1 (`change-log.md`, `change-INC-02.md`, `test-INC-02.md`, `plan.md` status row) |

### Criteria verified at this increment

| Criterion | Result | Evidence |
|---|---|---|
| `SC-F-12` | **`met`** (unchanged) | The two cells now name numbered rule IDs; `Sources` and `Adopted by` unchanged since `478cf54`. The Evidence cell of [trace.md](trace.md) is updated: its round 1 text said `CL-19` and `CL-49` met the criterion only through a phase ID, which is no longer true. Status stays `met`, set by QA-12 on its own evidence and confirmed here (`FW-TRC-005`) |
| `SC-F-13` | **`met`** (unchanged) | Rests on `DW-02-2`, whose file content is unchanged outside two table cells |

### Criteria delivered or constrained by `INC-02` and verified at acceptance

Unchanged, Status `pending`. The two commands of `SC-N-01` and `SC-N-02` and the command of `SC-F-14` were run again (R4) and hold; the others read files whose blob IDs are equal to round 1 or that only gained review records.

### Negative and boundary checks (`AG-QA-005`)

The same script on the log of `478cf54` (`git show 478cf54:items/FT-001/change-log.md`) reports `CL-19` and `CL-49` with "no rule ID": the check fails when it should and passes on the fixed log (R1).

## Assessment

- **Risk: low.** Two cells of a record changed; nothing outside `items/FT-001/`.
- **Confidence in the verdict: high.** The check is mine, uses the definition of the Terms, fails on the round 1 log and passes on the fixed one; the delta is two lines.
- **Not verified here:** as in round 1, the right calls of the dispositions and tiers, the content of the 63 changes against `docs/`, Linux `sh`; the numbered IDs now cited by `CL-19` and `CL-49` were checked to exist and to belong to the phases named, not that they are the best choice among the criteria of those phases (that is the Code writer's call, round 1 option (a)).
- **Where a human should look first:** the notes carried to acceptance: `F-QA-09` (`SC-N-03` as written will fail on files this increment does not touch), then `F-QA-08` for `SC-F-05`.

## Verdict

**`pass`** for revision `efae599`: `DW-02-1` to `DW-02-9` are `met`, `SC-F-12` and `SC-F-13` are `met`, `F-QA-07` is `resolved`, no finding of severity `blocker` or `major` is open. `F-QA-08` to `F-QA-11` stay `open` as notes, carried to acceptance or to the harness. `G-INTEGRATE` needs three `pass` (`FW-REV-001`): the code and security verdicts are theirs.

## Appendix: commands and key output

**R0. Delta.** `git diff --numstat 478cf54 efae599 -- items/FT-001 items/BG-001 docs checks PROJECT-CONTEXT.md`: `change-INC-02.md` 41/4, `change-log.md` 2/2, `item.md` 3/3, `journal.md` 138/0, `plan.md` 1/1, the three round 1 reports (additions), `test-INC-02.md` 70/7, `trace.md` 25/25 (the round 1 cells); nothing under `docs`, `checks`, `BG-001`, `PROJECT-CONTEXT.md`. `git diff -U0 478cf54 efae599 -- items/FT-001/change-log.md`: line 60 (`CL-19`, `Requirement IDs`) and line 114 (`CL-49`, `Requirement IDs`) only. `git rev-parse` of `friction-log.md`, `metrics.md`, `criteria.md` at both revisions: equal (`0bb560f`, `bfe3030`, `405cd21`). `change-log.md` blob at `efae599`: `228b81e`; `plan.md`: `e51f3c1`.

**R1. `DW-02-4`** (`qa13/dw04.py`: rows are the lines beginning `` | `CL- `` with 6 cells; a rule ID is `(?<![A-Za-z0-9-])(BC|FW|BW|RW|AG|PRD|LB|HO)-([A-Z]+-)*[0-9]+(?![A-Za-z0-9-])` in the `Requirement IDs` cell; a source is an `F-nn` or `PA-n` in `Sources`):

```
efae599:  rows 63 distinct 63 / bad [] / rule IDs total 128 missing in docs [] / exit 0
478cf54:  rows 63 distinct 63 / bad [('CL-19','norule'), ('CL-49','norule')]
```

A second script checks each `F-nn` of `Sources` exists in `friction-log.md`: 63 rows, no bad source, every `Adopted by` cell `D-17`.

**R2.** `CL-19` rule IDs found: `FW-REF-PLAN-001`, `FW-REV-ACCEPT-003`; `CL-49`: `FW-REV-CODE-001`; each present in `docs/` (True).

**R3.** `grep -n "FW-REF-PLAN-001\|FW-REV-ACCEPT-003\|FW-REV-CODE-001" docs/workflows/feature-workflow.md`: lines 649 (`FW-REF-PLAN` exit criteria), 801 (`FW-REV-ACCEPT`), 744 (`FW-REV-CODE`), each as an `Exit criteria` entry of the phase.

**R4. `DW-02-8`.** `git diff --stat a426821 feat/FT-001-inc-02 -- docs/workflows docs/agents`: nothing; the same against `feat/FT-001-m0-paper-prototype`: nothing. `SC-N-01` and `SC-N-02` greps: no output, exit 1. `for c in checks/*.sh; do sh "$c" || exit 1; done`: `PASS (i): PRD-LRN-03 ...`, `PASS (iii): the M0 row ...`, exit 0.

**R5. `DW-02-9`.** `git merge-base HEAD feat/FT-001-m0-paper-prototype` = `0862193`; `git diff --name-only 0862193 HEAD`: the eight files named above. `git diff -U0 0862193 HEAD -- items/FT-001/plan.md`: the status row of `INC-02` only. `git status --short` of the worktree before my writes: clean. With `f59315d`: the same eight plus `friction-log.md`, `item.md`, `journal.md`, `metrics.md`.
