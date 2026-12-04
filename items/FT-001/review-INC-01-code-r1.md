# `ART-REVIEW` FT-001 `INC-01`, kind `code`, round 1

| | |
|---|---|
| **Artifact** | `ART-REVIEW` (feature workflow §2.14, `FW-REV-CODE`) |
| **Kind** | `code` |
| **Increment** | `INC-01` "Records completed to date" (class M; status row in [plan.md](plan.md) §3) |
| **Revision reviewed** | `dd08e26` on `feat/FT-001-inc-01`, the head. Change set: `git diff 640cc26 dd08e26 -- items/FT-001/friction-log.md items/FT-001/metrics.md items/FT-001/plan.md items/FT-001/change-INC-01.md items/FT-001/test-INC-01.md`. `5d9cfe7` is the claim revision, `3aa81c9` holds the records, `4b4dddc` the two `ART` files, `bf6a817` merges the integration line at `3ad7ecf` (only `journal.md` and `item.md`, `git diff --stat 4b4dddc bf6a817`), `dd08e26` records the head and sets `in-review` (3 lines, `git diff --stat bf6a817 dd08e26`). Blob IDs at `dd08e26` equal those `ART-CHANGE` and `ART-TEST` name: `friction-log.md` `828d523`, `metrics.md` `5f6f6cb` (`git ls-tree dd08e26 items/FT-001/`) |
| **Base** | `3ad7ecf` = `git merge-base dd08e26 feat/FT-001-m0-paper-prototype` = head of the integration line; the increment's own base is `640cc26` |
| **Round** | 1 |
| **Reviewing role and instance** | Code reviewer, manual-run session CR-2, `deep` tier. Authored no part of the change set (`FW-REV-102`): authors are CW-5 and the harness |
| **Date** | 2026-12-04 |

## Scope reviewed

**Full change set** (`FW-REV-CODE-101`, `AG-CR-001`): the diff above read in full (88 changed lines in the three records files, `git diff --numstat`: `friction-log.md` 19/4, `metrics.md` 49/14, `plan.md` 1/1; plus the two new `ART` files, 297 lines). Every new or edited row was read against the source it cites: both journals at `dd08e26`, the git history of both `item.md` files, [rfc.md](rfc.md) §5 `C-3`, [plan.md](plan.md) §1 `INC-01`, the `INC-01` rows of [criteria.md](criteria.md) and the procedures of the `Q-07` answer.

### Entry check

| Criterion | Result | Evidence |
|---|---|---|
| Increment `in-review` | met | [plan.md](plan.md) §3 at `dd08e26` |
| Reviewer did not author the change set | met | `git log 640cc26..dd08e26`: CW-5 records and harness commits; CR-2 is a new instance |
| `ART-TEST` names the head revision and reports every check passed | **met in substance, not to the letter** (recurrence of `F-83` and CR-1's Known issues (1)): `ART-TEST` names "the head of the change line after this record", not `dd08e26`, and its checks ran on the uncommitted tree on `640cc26`. The records it tested are byte-identical at `dd08e26` (blob IDs above). Re-run in this session at `dd08e26`: suite `for c in checks/*.sh; do sh "$c" \|\| exit 1; done` exit 0, two `PASS`, no `FAIL`; `scan.py` (appendix 1 of `ART-TEST`) "missing from Where: 0" in both readings (33 and 46 IDs found), "FT-001 Q-07 named: True"; the `DW-01-2` `awk` prints nothing, 134 rows; `SC-F-14` and the `SC-N-01`, `SC-N-02` greps print nothing. Not treated as `not-reviewable` (`AG-CR-201`) | commands above, from the worktree root |
| Head contains the head of the integration line | met: `git rev-parse feat/FT-001-m0-paper-prototype` = `3ad7ecf` = the merge base | above |
| Change Description complete | met: every element of §2.12 present | [change-INC-01.md](change-INC-01.md) |

**Goal of the change, in my words:** write the record conventions `C-3` into the friction log and the baseline, and bring both records to them so that the criteria checked by text search and count (`SC-F-04` to `-06`, `-08`, `-15` to `-17`, `-19`, `-20`, `-26`) can pass on records that stay true to the journals.

**Critical hunks** (`AG-CR-001`, step 3), reviewed first:

1. `friction-log.md:146-150` (`F-130` to `F-134`) and the three edited `Where` cells (`:79` `F-63`, `:117` `F-101`, `:124` `F-108`): a row not true to its source falsifies the input of the Draft v3 change log; a missing ID fails `SC-F-06` (`must`).
2. `metrics.md:64-68`, the rework table: the only input of `SC-F-17`, and the place where a reading was chosen.
3. `metrics.md:21-43`, the `Phases` and cause cells of the sessions table (`SC-F-04`, `SC-F-26`, `DW-01-5`).
4. `metrics.md:91-108`, the new elapsed-time table, and `:76-87`, the owner-time split (`SC-F-15`, `SC-F-19`).
5. `friction-log.md:5-13` and `metrics.md:5-15`, the Conventions paragraphs: the contract text the harness and `INC-02` will follow.

**Correctness against the sources, row by row** (spot-checks asked by the brief; all done in this session):

- `F-130`: `Q-07`'s `Context` cites `FW-RES-005` only to say `F-07` already cites it (journal.md:518); `F-07` does cite it (`friction-log.md:23`); `F-71` is the entry that announced the false positive. True to source.
- `F-131`: `Q-07`'s `Context` contains "no rule" ("finds no rule gap") and cites `AG-COMMON-101`, `AG-COMMON-606`, `AG-PM-004`, `FW-GEN-006` for the reasons the row gives; `AG-COMMON-606` is cited as "Not verified" in the `Known issues` of CW-1 (BG-001 journal, item (9)), PM-5 (end of the field, after item (6)) and AR-1 (item (13)). True.
- `F-132`: AR-1's `Known issues` ends with item (13), the `AG-ARCH-008` self-check "walked over version 1 but not run to completion"; QA-6's ends with item (12), `AG-COMMON-602`, `PRD-LRN-03` and `PA-3`. True.
- `F-133`: QA-6 `Known issues` (11), `FW-REV-SEC-101` and `AG-QA-005`, the `F-SEC-01` argument run in a scratch directory. True.
- `F-134`: QA-6 `Known issues` (1) and (2) (`LB-13` "the wrong remedy", `FW-REV-SEC-003`, `D-WAIVER`, `AG-QA-009`); `AG-QA-009` reads "`do-not-release` is a normal outcome" (`docs/agents/qa.md:87`). True; the new point over `F-107` is (2), the disposition with no request type.
- `Where` edits: `F-63` + `AG-COMMON-804` (CW-1 `Known issues` (5), same tier point); `F-101` + `FW-GEN-007` (AR-1 item (9), same wording-only amendment point); `F-108` + `FW-PROG-TEST-005` (QA-6 item (3), same `DW-4` base point). Each is the point the row already records, so correcting the cell rather than adding a duplicate is right under `C-3` ("search `Where` before adding").
- `F-61`: the pipe replaced by "A pipe character"; no other change to the row.
- Elapsed-time table: every commit reference (21 in 12 rows) and its time re-derived from `git log -- items/<item>/item.md` with the `column` row of each revision; every entry and exit commit is the first revision showing the new column, and every elapsed time is right (e.g. `FT-001` In Refinement `855b63e` 2026-12-03 17:32 to `640cc26` 2026-12-04 10:53 = 17 h 21 min; `BG-001` In Review `dfe5d4d` 08:49 to `f9b14d2` 09:34 = 45 min).
- Owner-time split: the three `BG-001` rows of 2026-12-04 (0.05 + 0.075 + 0.075) sum to the former single row's 0.2 h; each touchpoint falls in the column the item was in at the time (`D-03`, `D-04` before `BW-REF-RCA` exit at 08:40; `D-05` while In Review; `D-06` while Ready for Release). Day totals 1.5 h and 0.5 h, cumulative 2.0 h = 0.25 of 4.5 working days at 8 h. Still marked "estimate". True to source.
- Sessions: the 6 `Phases` cells now begin with `FT-001` (`sessions.py`: `phases_ok=1` on 23 of 23); the 4 new causes cite entries that name the session (`F-71` (QA-4), `F-92` (CR-1), `F-89` and `F-90` (SA-1), `F-51` to `F-58` (QA-3)).
- Rework table: every cited heading exists exactly once (`grep -cF`, 7 headings in the two journals); `D-04`, `D-09`, `D-10`, `D-11` exist; `D-10`'s `Transition` says the sub-phase "stays re-entered", as row 4 states.

## Findings

No finding of severity `blocker`, `major` or `minor`. Six findings of severity `note`.

### `F-CODE-01`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `items/FT-001/metrics.md:12` (the sentence "A `Transition` that only says an `LB` ID does not apply is not a round"), `:66`, `:68`; `items/FT-001/test-INC-01.md:68` (`DW-01-7`) and its `SC-F-17` row under "Behaviours not automatically testable" |
| Related criterion | `SC-F-17`; `DW-01-7` |
| Status | `open` (no action required of the Code writer) |

**Description.** question (non-blocking): The rework table is true to the journals: `BG-001` made no backward transition, and `FT-001`'s one (`LB-07`) is counted once. But `DW-01-7` holds on no single reading of `SC-F-17`, and `ART-TEST` says so only for `BG-001`. I counted independently (`LB-nn` in the `Transition` field of Handoffs and the `Statement` field of Decisions, both journals at `dd08e26`). There are 4 entries: `FT-001` `LB-07` in 1, the AR-1 Handoff `FW-REF-TECH` interruption, whose `Transition` begins "None. `LB-07` ... is proposed in `RQ-04`". `BG-001` `LB-12`, `LB-13` and `LB-34` are in 1 each (CR-1, QA-6, QA-9), all denials.
- **Literal reading:** `FT-001` 0 differences; `BG-001` 3 differences (1 entry against 0 rows for each of the three IDs). Not met.
- **The reading written into `metrics.md:12`, applied to both items:** AR-1's `Transition` also records no transition ("None."), so if it is not counted, `FT-001` has 1 round against 0 entries. The transition itself is recorded in the `Transition` field of `D-09`, which `SC-F-17` does not read (Decisions are read by their `Statement`, and `D-09`'s Statement does not name `LB-07`). Not met either.
- **What makes 0 differences:** counting "entries that name a transition that was actually made". That reading matches the criterion's Given clause ("a phase was repeated through a backward transition"). It is still a judgement, which is what `FW-REF-CRITERIA-102` keeps out of pass conditions. `ART-TEST`'s "met on the reading stated above" applies the letter to `FT-001` and the reading to `BG-001`.

My view: the records are correct and must not change. The only edits that would satisfy the letter for `BG-001` are three rows of rounds that never happened, which would break `C-3` ("one row per round") and falsify the baseline. Under the letter, `DW-01-7` is not met. Under the criterion's intent it is met. The decision is QA's (`DW-01-7` in `FW-REV-QA`). If QA holds to the letter, the remedy is a Decision, not a rework round: `SC-F-17` is `should`, so a waiver can be proposed at acceptance, or a `D-AMEND-SCOPE` can make it read the `Transition` field of Decisions and ignore denials. I do not grade this `major` as "a done-when entry not met" (§2.14). No change to the change set can meet the letter truthfully (`FW-REV-CODE-103`), and the done-when status belongs to the `qa` report (§2.14, kind `qa`).

**Required action.** Code writer: none. Optional, at the next touch of `ART-TEST`: say in the `SC-F-17` row that the `FT-001` match rests on AR-1's proposal and that `D-09`'s `Transition` field records the round. QA (QA-10): decide `DW-01-7` on the facts above.

### `F-CODE-02`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `items/FT-001/friction-log.md:11` (copy rule (c), "not `exit`, or not only `exit`"); `items/FT-001/metrics.md:10` ("not plain `exit`", split at commas, semicolon rule) |
| Related criterion | `SC-F-04`, `SC-F-06`, `SC-F-26`; `DW-01-1`, `DW-01-3`, `DW-01-5` |
| Status | `open` (no action required) |

**Description.** note: My view on the two other readings that CW-5 raised (`Q-09` (4) (c)). Neither changes a result.
- **`SC-F-06`, 7 against 14:** the broad reading includes QA-6's Handoff, whose `Reason` holds an `interruption` part. `sessions.py` already counts that Handoff as an interruption for `SC-F-04` and `SC-F-26`, so it is the consistent reading. Both readings give 0 missing at `dd08e26` (re-run). The 7 extra IDs are covered by entries that record real points (`F-132` to `F-134`, the `F-108` cell), not filler.
- **The semicolon:** splitting at commas is the `Q-07` procedure as QA-4 confirmed it, so "`exit`; `RQ-03`" is one part beginning with `exit`. Re-run with `--strict`, 20 sessions are in scope and 0 are unmatched, so `SC-F-04` holds either way. The reading matters only for `DW-01-5` ("every non-`exit` row has a cause"). Under the semicolon-included reading, 6 rows (PM-4, CW-4, AR-2, QA-8, PM-6, CW-3) hold "—". `SC-F-26` is unaffected: it reads only the 6 interruption Handoffs, 6 of 6 have a cause.

The two Conventions paragraphs define the same scope in two wordings. "not `exit`, or not only `exit`" (the `C-3` text, copied) would on a plain reading include "`exit`; `RQ-03`". "not plain `exit`" in `metrics.md` excludes it.

**Required action.** None for the Code writer. For the Architect at the next `C-3` amendment: one definition of an `exit` outcome, referenced from both files.

### `F-CODE-03`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `items/FT-001/metrics.md:10` ("begins with the item ID (`FT-001` or `BG-001`)"), `:11` (Human touchpoints item prefix), `:12` ("An item with no round has one row that says 0"); `items/FT-001/friction-log.md:9` ("`Cause` is `item`, `harness` or `environment`"); `items/FT-001/change-INC-01.md:42` (Deviations) |
| Related criterion | contract `C-3` ([rfc.md](rfc.md) §5) |
| Status | `open` (no action required) |

**Description.** note: The Conventions paragraphs are not only `C-3`. They add three rules that `C-3` does not state: the item prefix in Human touchpoints, the 0-row for an item without rounds, and the `Cause` values of the friction table. They also narrow one: `C-3` says `Phases` begins with "`FT-001`, `BG-001`, or both", and the convention drops "or both". All four are compatible with `C-3` and with every check, and they describe what the records already do. But the harness and `INC-02` will follow them as contract text (`C-3` "followed by the harness for every row it appends"). `ART-CHANGE` "Deviations" names two readings, the semicolon and the denied `LB` ID, and not these (`AG-CR-001`: claim incomplete). Not a deviation under `FW-PROG-IMPL-007`: nothing in `C-3` is contradicted. A session that works on both items can still begin `Phases` with one ID.

**Required action.** None blocking. Code writer, if the increment is reworked for another reason: list the four in `ART-CHANGE`. Architect: confirm them or fold them into `C-3` at the next amendment (`FW-GEN-007`).

### `F-CODE-04`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `items/FT-001/friction-log.md:9` ("The six columns above") |
| Related criterion | `C-3` ("The six columns as today") |
| Status | `open` (no action required) |

**Description.** nitpick: The Conventions paragraph sits above the table (table header at line 15), so "the six columns above" points the wrong way. I grade it `note` because the table follows directly, and nothing depends on the word: no check, no copy rule, no reader action.

**Required action.** None. "below" (or "of the table below") at the next edit of the paragraph.

### `F-CODE-05`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | [plan.md](plan.md) §1 `DW-01-9` (unchanged at `dd08e26`); `items/FT-001/test-INC-01.md:70` |
| Related criterion | `DW-01-9`; `FW-PROG-IMPL-009`, `FW-PROG-TEST-006` |
| Status | `open` (no action required of the Code writer) |

**Description.** note: `git diff --name-only 3ad7ecf dd08e26` lists five files: the three of `DW-01-9` and `change-INC-01.md` and `test-INC-01.md`. The two extra files are the phase's own artifacts on the change line, required by `FW-PROG-IMPL-009` and `FW-PROG-TEST-006`. Scope conformance is not affected (§Kind section). The amendment the Code writer asked for in `Q-09` (4) (a), adding them to `DW-01-9` (`AG-ARCH-102`), had not been made at `dd08e26`. So `DW-01-9` is met only with the difference `ART-TEST` states.

**Required action.** Architect: the plan amendment of `Q-09` (4) (a), or QA records the difference when deciding `DW-01-9`.

### `F-CODE-06`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `items/FT-001/friction-log.md:147` (`F-131` `Where`) |
| Related criterion | `C-3` ("`Where` cites at least one rule ID and the session"; "Before adding an entry, search `Where` for the rule ID and the session") |
| Status | `open` (no action required) |

**Description.** thought: `F-131` covers `AG-COMMON-606` for four sources (`Q-07` of PM-3, and the `Known issues` of CW-1, PM-5 and AR-1), and its text says so. Its `Where` names only `(PM-3)`. A writer who follows the "search before adding" rule for `(CW-1)` and `AG-COMMON-606` finds the rule ID and not the session. The rule only asks for the session, so this is not a check failure.

**Required action.** None. Optional: `(PM-3, CW-1, PM-5, AR-1)` in the cell.

**Reviewed with no finding:** the `F-61` repair (one word, 6 cells); the 6 `Phases` cells; the 4 cause cells against their friction entries; the cost statement (`C-3` wording, kept in the introduction and referenced from the Sessions convention); the owner-time split; the 12 elapsed-time rows (dates, commits, times, entries); rework rows 1 and 2 (exact headings now, which answers QA-4's note 2 in `Q-07`); row 4 (`D-10`, `D-11`, `none` with its reason); the `SC-F-16` statement of `ART-CHANGE` (three `PROJECT-CONTEXT.md` commits cite `D-01`, `D-05`, `BG-001` `D-03`, as stated); the plan status row (harness's, applied at `dd08e26`). The choice to correct three `Where` cells rather than add duplicates is right under `C-3`.

## Kind section: `code`

| Line | Result | Proof |
|---|---|---|
| Scope conformance | **yes**. Scope entry (1): both Conventions paragraphs exist (`friction-log.md:5-13`, `metrics.md:5-15`); additions beyond `C-3`: `F-CODE-03`. Entry (2): `F-61` repaired; the 7 IDs of the plan (and the 7 of the broad reading) in `Where` (`scan.py` 0 missing both readings); `FT-001` `Q-07` named in `F-130`, whose `Where` cites `FW-RES-005`; `SC-F-04` 0 unmatched under both readings, so no entry needed. Entry (3): `Phases` 23 of 23; cause on every row in scope by the confirmed procedure; cost statement; owner time per day, item and column with totals and the 8 h day; the elapsed-time section for both items; the rework table with exact citations and the v3 → v4 row. Nothing outside the three entries except the phase's own `ART-CHANGE` and `ART-TEST` (`F-CODE-05`). Size: 88 changed lines in the records, within 60 to 150 (`git diff --numstat 640cc26 dd08e26`) and under `P-INCREMENT-SIZE` (400) | `git diff 640cc26 dd08e26`; scripts of `ART-TEST` appendix re-run at `dd08e26` |
| Conformance to the `ART-RFC` contract | **yes**: `C-3` friction-log and metrics bullets each present in substance; nothing in `C-3` contradicted. Additions and one narrowing: `F-CODE-03`; one wording: `F-CODE-02`, `F-CODE-04` | [rfc.md](rfc.md) §5 `C-3` against the two paragraphs |
| Conformance to Project Context rules | **yes**: the Project Context at `3ad7ecf` (read as stored, `AG-CR-103`) holds a priority scale, the default owner, the check suite and "Not yet provided"; no rule on Markdown records that the change could break. The suite passes at `dd08e26`. No credential, no e-mail address in the five files (`SC-N-01`, `SC-N-02` commands, no output) | `git show 3ad7ecf:PROJECT-CONTEXT.md` |
| Test adequacy (each behaviour added or changed has a test that fails when the behaviour is removed) | **yes**. No criterion of `INC-01` is `automated-test` ([trace.md](trace.md) "not applicable"); the verification is by the two scripts and the `awk` of `ART-TEST`, which I re-ran and mutated in a scratch copy (`AG-CR-005`; copy removed): (m1) `F-130` removed → "FT-001 Q-07 named: False"; (m2) `FW-GEN-007` removed from `F-101`'s `Where` → "missing from Where: 1, FW-GEN-007"; (m3) `F-131` and `F-132` removed → 7 missing in the broad reading; (m4) the pipe put back in `F-61` → `awk` prints `F-61`; (m5) `FT-001` removed from PM-1's `Phases` and QA-4's cause set to "—" → `phases_ok=0`, `cause_ok=0`. Each check can fail on the behaviour it guards. The `SC-F-17` count has no script; I counted it independently (`F-CODE-01`). The elapsed and owner-time rows are inspections, re-derived above | mutation runs of this session (summarised here) |
| Documentation | **yes**: none required ([plan.md](plan.md) §1 "Documentation to update": none; specifications frozen, `SC-F-14` command prints nothing at `dd08e26`) | `git diff --stat a426821 dd08e26 -- docs/workflows docs/agents` empty |
| Design conformance (user-facing increments) | **yes**: not applicable, not user-facing ([plan.md](plan.md) §1 Labels; `D-03`) | plan §1 |

**Claims of `ART-CHANGE` and `ART-TEST` checked against the diff** (`AG-CR-001`):

- **Matched:** the blob IDs; 88 changed lines (69 added, 19 deleted); 5 new friction entries and 3 `Where` corrections; 6 `Phases` cells and 4 causes; 134 friction rows; 23 sessions rows (11 `FT-001`, 12 `BG-001`); the 7 and 14 missing IDs before the edit (re-derived against `friction-log.md` at `640cc26`: exactly the 14 IDs listed); 0 after; 13 and 20 sessions in scope, 0 unmatched; the owner-time and elapsed-time figures.
- **Incomplete:** "Deviations: none ... two readings": the four other additions and narrowing of `F-CODE-03`. "`DW-01-7` met on the reading": `F-CODE-01`.
- **Not verified:** the check suite on Linux `sh` (macOS `sh` only, as for CW-5); that the "not known" cost reason satisfies the reader of `SC-F-19` (QA's checklist).

## Assessment

- **Goal:** the friction log and the baseline carry the `C-3` conventions and are completed to them, so the text-search and count criteria can pass on records true to the journals.
- **Risk: low.** Markdown records only, no deployable component, no specification touched. The worst case is a convention the harness follows wrongly later (`F-CODE-02`, `F-CODE-03`), or a criterion that QA reads to the letter and fails (`F-CODE-01`). Either is undone by a later increment or a Decision; the commits revert cleanly.
- **Dependencies not in place:** QA's decision on `DW-01-7` (`F-CODE-01`) and `DW-01-9` (`F-CODE-05`); the Architect's amendment of `DW-01-9`; the freeze window `P-5` until integration (the harness's rows for CW-5, SA-2, QA-10 and this session wait); `G-INTEGRATE` (policy `human`).
- **Where a human should look first:** `metrics.md:64-68` (rework table) with `F-CODE-01`; `friction-log.md:146-150` (the five new entries); `metrics.md:10-12` (the conventions that go beyond `C-3`).
- **Confidence in the verdict: high** on the correctness of the records: every new or edited row was read against its source, and every scripted check was seen to fail on a mutation. **Medium** on whether `DW-01-7` passes, which is QA's reading, not a property of the change. Confidence would rise with QA-10's ruling on `SC-F-17`.

## Verdict

**`pass`** for revision `dd08e26`.

`FW-REV-CODE-002` checked: no `blocker` or `major` finding, of this or an earlier round (none), has status `open`. There is no `minor` finding. Every line of the `code` section is "yes". The six `note` findings require no action of the Code writer. Under `AG-CR-101` this verdict is one input to `G-INTEGRATE`, not an approval of it.
