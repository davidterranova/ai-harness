# `ART-TEST` FT-001 `INC-02`: Change log, adoption and verdict

| | |
|---|---|
| **Artifact** | `ART-TEST` (feature-workflow §2.13) |
| **Item** | `FT-001`, increment `INC-02` |
| **Version** | 2 (round 2 rework by CW-8, section "Round 2"; version 1 bound to the working tree described in the Header) |
| **Status** | `submitted`, round 2, with [change-INC-02.md](change-INC-02.md). Version 1 was `submitted` for round 1 |
| **Author** | Code writer, `standard` tier: manual-run session CW-7 (version 1), manual-run session CW-8 (version 2, round 2) |
| **Date** | 2026-12-04 |

## Header

| Field | Value |
|---|---|
| Increment | `INC-02` |
| Change line | `feat/FT-001-inc-02` (worktree created by the harness from `f59315d`; head `ac914b6` at the start of this session, the integration line at `55ac9cf` merged in) |
| Revisions (`F-CODE-03`) | Round 1 reviewed revision: `478cf54`. Round 2 rework started from `7bfbd7d`. The harness records the round 2 head revision when it commits (see "Round 2") |
| Head revision (version 1, round 1) | **None yet for the work of CW-7:** the change set is uncommitted (run protocol), on top of `ac914b6`. This report applies to the working tree whose files have the blob IDs `items/FT-001/change-log.md` `c0c9b919c53ee191f0f7946a991e24c98d3fa455`, `items/FT-001/plan.md` `c66f8948e2478a51633644f3d685e2ac41a298e4`, re-checked at the end of the session (section "Last runs"). The harness records the head revision when it commits; the committed blobs must carry the same IDs (`git ls-tree <head> items/FT-001/`). Until then `FW-PROG-TEST-006` is met only in this form |
| Environment | Local, macOS, git, `sh` of the system, `python3 -I` for the scripts of the appendix, `awk` and `grep` of the system. The Project Context lists no shared verification environment ("Environments": not provided), so none was used |
| Base | `git merge-base HEAD feat/FT-001-m0-paper-prototype` prints `55ac9cf9f140857067f1b477ba9b2a1fb53961b9` (the integration line was merged into the change line, so the fork point moved from `f59315d` to its head). `git diff --name-only f59315d` also lists the four files that came in through the merge (`friction-log.md`, `item.md`, `journal.md`, `metrics.md`: the harness's records), which is why `DW-02-9` is read with the merge-base (`F-108`) |

## Tests added or changed

None. `INC-02` changes records only, no criterion mapped to it has the method `automated-test` (the Tests column of [trace.md](trace.md) reads "not applicable" for all its rows, and is unchanged), and the plan names no test to write. The verification below is by command or by inspection with a script, as [rfc.md](rfc.md) §7.1 states. The scripts are in the appendix (`F-80`).

## Check results

Environment for all rows: local, from the worktree root, on the working tree of the Header. Counts are of scripts and assertions: the suite has no test runner.

| Check | Command | Result | Passed / failed / skipped |
|---|---|---|---|
| Check suite (`FW-PROG-TEST-003`) | `for c in checks/*.sh; do sh "$c" \|\| exit 1; done` | exit 0; two lines, `PASS (i): PRD-LRN-03 does not say the evaluation set starts with the M5 pilot items` and `PASS (iii): the M0 row names both M0 items and keeps them as the first reference items`; no `FAIL` | 1 script run, 1 passed, 0 failed, 0 skipped; 2 assertions passed |
| Standing checks | The Project Context declares one: `checks/prd-evaluation-set.sh`, the row above | as above | as above |
| `EXT-INCREMENT-BAR` steps | None registered in the Project Context | not applicable | not applicable |
| Build and static checks (`FW-PROG-IMPL-005`) | None is declared: Markdown records, no build | not applicable | not applicable |
| `SC-F-14` | `git diff --stat a426821 feat/FT-001-m0-paper-prototype -- docs/workflows docs/agents`, and with the worktree in place of the branch (`git diff --stat a426821 -- docs/workflows docs/agents`) | no output from either | not applicable (`command`: nothing printed is the pass) |
| `SC-N-01` | `grep -rnE -e '-----BEGIN [A-Z ]*PRIVATE KEY' -e 'AKIA[0-9A-Z]{16}' -e 'gh[pousr]_[A-Za-z0-9]{36,}' -e 'xox[abprs]-[A-Za-z0-9-]{10,}' -e 'sk-[A-Za-z0-9]{20,}' -e '[a-z]+://[^/ :@]+:[^/ @]+@' items PROJECT-CONTEXT.md` | no output, exit status 1 | not applicable |
| `SC-N-02` | `grep -rnEi '[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}' items PROJECT-CONTEXT.md` | no output, exit status 1 | not applicable |
| `SC-F-25` | `git branch --list --contains 1172124 main` | no output | not applicable |
| `SC-N-04` | `git log -p --format= -- items/FT-001/journal.md \| grep -E '^-[^-]' \| grep -vE -e '^-. Status' -e '^-. Routed to' -e '^-. Answer'` (and for `items/BG-001/journal.md`) on the change line; `git diff -- items/FT-001/journal.md` in the main checkout for the entries of this session | see "Last runs" | not applicable |

## Skipped, disabled or removed tests

None. No test of the integration line was skipped, disabled or removed (`FW-PROG-TEST-004`), and no check was weakened (`FW-PROG-TEST-103`).

## Behaviours not automatically testable

Every criterion of `INC-02` is `inspection` or `command`. The alternative verification of each is the checklist of its row with the procedures confirmed in `Q-04`, `Q-07`, `Q-10`; results are in "Done-when status" and in the scripts of the appendix. Readings applied, for QA to confirm at review:

| Behaviour | Reading and result |
|---|---|
| `SC-F-12`, which IDs the adoption Decision adopts | The Statement of `D-17` up to "The 13 entries" (the text after it names the 2 entries `not adopted`, `F-70` and `F-125`, and is not an adoption). 138 IDs, no range: 135 friction IDs and 3 `BG-001 D-06 PA-n`. Each appears in the `Sources` cell of at least one change row (appendix 3, `dw5.py`): 0 missing. A search that took every ID of the Statement would count 140 and report `F-70` and `F-125` as missing; that reading takes a denial for an adoption and is not used |
| `SC-F-13`, "no change" files | 16 files listed by `ls docs/workflows docs/agents docs/prd.md` (20 output lines: the file operand first, two directory headings, two blank lines, 16 files); 16 subsections; 11 with a change table, 5 with `No change: <reason>` (`research-workflow.md`, `designer.md`, `doc-writer.md`, `research-notes.md`, `reuse-audit.md`) |
| `SC-F-22`, `SC-F-23`, order and values | `Q-13` (journal line order) comes before `D-18`; its `Recommendation` row holds `go with changes` in backticks (neither `go` alone nor `no-go` appears in backticks), contains "recommend", and cites `friction-log.md`, `change-log.md` and `metrics.md`. The `D-18` Statement holds `go with changes` and cites 18 `CL` IDs, each a row of `change-log.md` adopted by `D-17`. The Recommendation row lists 17, `D-18` adds `CL-44`: the owner's choice, recorded in `Q-13`'s answer. The change log's tier "Blocks `M2`" has the same 18 |
| `SC-F-04`, what is "a part other than `exit`" | Commas outside parentheses (the procedure of `Q-07`): 15 sessions in scope of 29 rows; splitting also at semicolons: 23. 0 unmatched under both readings (each is named by a Handoff or by a friction entry citing a rule ID and `(<session>)`). The new row, `CW-6` (`interruption`), is named by its Handoff and by `F-151` to `F-155` |
| `SC-F-17`, what counts as a mention | The `Transition` fields of Handoffs and the `Statement` and `Transition` fields of Decisions that name an `LB` ID (`lb.py`): `FT-001` `LB-07` in 2 entries (the Handoff of AR-1 proposes it, `D-09` makes it: 1 transition made, the pass condition of version 6, `D-15`) and the rework table records 1 round for `LB-07`: equal; the `INC-01` review round (`D-14`, `D-15`) made no `LB` transition and the table says `none`. `BG-001`: `LB-12`, `LB-13`, `LB-34` named only to say they do not apply: 0 rounds recorded: equal. 0 differences, 0 unsupported rows (6 rows). No `LB` ID in any entry written since `INC-01` was integrated |
| Owner time against `SC-F-15` | Recorded: 1.5 h on 2026-12-03 and 0.5 h on 2026-12-04, cumulative 2.0 h = 0.25 of a working day of 8 h (`TA-4`, `D-13`) = 5.6 % of the 4.5 working days (36 h) of the checkpoint. **A lower bound:** the owner time of 2026-12-04 after `RQ-06` (the reviews of `INC-01`, `D-14` to `D-18`, the sessions CW-6 and CW-7) is not recorded yet; the harness appends it (`P-4`). At the recorded value the checkpoint is far away; I make no estimate of the missing time |

## Done-when status

| # | Entry | Status | Proof |
|---|---|---|---|
| `DW-02-1` | `change-log.md` has the six header fields of `C-1` and states its cutoff | **met** | `python3 -I dwcheck.py <worktree>`: header fields `Artifact`, `Item`, `Version`, `Status`, `Author`, `Date` (and `Cutoff`): six present, cutoff stated (`F-150`, and after it `F-151` to `F-155` and later go to `FT-002`'s input). `Version` 2, `Status` `ready` citing `D-17` and `D-18` |
| `DW-02-2` | Each file that `ls` lists (16) has a subsection with a table or `No change: <reason>` | **met** | `dwcheck.py`: 16 files listed, 16 subsections, 0 missing, 0 extra, 0 subsections with neither a table nor `No change:` (11 tables, 5 `No change`) |
| `DW-02-3` | Exactly one disposition row per friction ID from `F-01` to the cutoff | **met** | `dwcheck.py`: 150 rows, 150 unique, equal to `F-01` to `F-150` in order and to the friction IDs of `friction-log.md` up to `F-150`; by kind: 135 `adopted`, 13 `no specification change`, 2 `not adopted` (unchanged from `81de8b4`). `friction-log.md` holds 155 rows at the head (`F-151` to `F-155` are after the cutoff) |
| `DW-02-4` | Every change row has a rule ID and a source; no `CL` ID repeats | **met** (round 1 reading, superseded: the pattern accepted a phase ID, so two rows passed that did not, `F-CODE-01`, `F-CODE-02`, `F-QA-07`; the result of record is "Round 2") | Round 1: `dwcheck.py`: 63 change rows, 63 distinct `CL` IDs, 0 rows without a rule ID or a source; the 135 friction IDs cited by the changes equal the 135 `adopted` rows; prevention actions 2, 3, 4 each in a change row (`CL-59` to `CL-61`) |
| `DW-02-5` | The adoption Decision exists; every ID it adopts appears in a change row; every `Adopted by` cell names it | **met** | `D-17` exists in `journal.md` (integration line and change line). `dw5.py`: 138 adopted IDs (135 friction, 3 `PA`), 0 absent from every change row; 63 change rows, 63 with `Adopted by` exactly `` `D-17` ``, 0 others; no range in the Statement; `Q-12` before `D-17` in journal order. Citation check of every `F`, `D`, `Q`, `SC` and other ID that `change-log.md` cites: 161 IDs, 0 without a defining heading or row (`ids.py`; control: a file citing `D-99` and `F-999` reports both) |
| `DW-02-6` | The verdict Question exists with a `Recommendation` row holding exactly one of the three values and citing the three files | **met** | `Q-13` exists (before `D-18`); one `Recommendation` row; `go with changes` in backticks, no other value; contains "recommend"; cites `friction-log.md`, `change-log.md`, `metrics.md` (the check of `SC-F-23` without the Decision; the Decision `D-18` exists too) |
| `DW-02-7` | `DW-01-1` to `DW-01-7` hold at the head | **met** | Below, entry by entry |
| `DW-02-8` | As `DW-01-8`: the commands of `SC-F-14`, `SC-N-01`, `SC-N-02` print nothing; the suite exits 0 | **met** | "Check results": no output from the three commands (`dw8.sh`: `SC-N-01 exit 1`, `SC-N-02 exit 1`), suite exit 0 |
| `DW-02-9` | `git diff --name-only <base> HEAD` lists only the allowed files | **met, in the form stated** | `<base>` the fork point, `git merge-base HEAD feat/FT-001-m0-paper-prototype` = `55ac9cf`: tracked changes `items/FT-001/change-log.md`, `items/FT-001/plan.md` (the status row); untracked, the increment's own records: `items/FT-001/change-INC-02.md`, `items/FT-001/test-INC-02.md` (`git ls-files --others --exclude-standard`). `metrics.md` and `friction-log.md` are allowed and unchanged; `trace.md` is unchanged (its Evidence and Status cells are QA's). There is no head yet to name in `<base> HEAD`: the working tree stands for it. With `f59315d` as `<base>` the list also shows `friction-log.md`, `item.md`, `journal.md`, `metrics.md` that the merge brought from the integration line |

**`DW-01-1` to `DW-01-7` at the head** (change line `feat/FT-001-inc-02` and main checkout, `feat/FT-001-m0-paper-prototype`; `metrics.md` and `friction-log.md` are byte-identical in the two trees, checked with `cmp`):

| # | Result |
|---|---|
| `DW-01-1` | `scan.py` on both trees: 38 rule IDs found (Reason begins `interruption`), 0 missing from `Where`; with `--broad`: 50 found, 0 missing; `SC-F-08`: `FT-001` `Q-07` named in `F-130`: True. (Before CW-6's Handoff and `F-151` to `F-155`: 33 and 46; the new entries and the Handoff of CW-6 cite rules that are in `Where`) |
| `DW-01-2` | The awk of `DW-01-2` prints nothing; 155 friction rows; the loop over cells 3 to 6 prints no empty or `—` cell |
| `DW-01-3` | `sessions.py`: 29 sessions rows, 15 in scope (23 when a semicolon also splits), 0 unmatched |
| `DW-01-4` | As `DW-01-1`: the only Question of either journal that cites `FW-RES-005` is `FT-001` `Q-07`, named in `F-130` |
| `DW-01-5` | `Phases` begins with `FT-001` (17 rows) or `BG-001` (12) on 29 of 29 rows; a cause (`item`, `harness` or `environment`) on 15 of 15 rows in scope by commas (the 8 rows added by semicolons hold `—`, the convention written into `metrics.md`); the six section headings and the title carry "manual run"; the 14 cells of `SC-F-19` hold: sessions 17 + 12 rows, touchpoints 11 batch rows (4 name `BG-001`), elapsed time 4 + 8 rows, owner time 3 + 4 rows over 2 days, cost "not known: subagent sessions report tokens, not cost" stated once with tokens per row, rework 5 + 1 rows (0 rounds for `BG-001`), causes filled for every row in scope; "not known" only for cost |
| `DW-01-6` | Owner time: 2026-12-03 rows 0.25 + 1.0 + 0.25 h = total 1.5 h; 2026-12-04 rows 0.3 + 0.05 + 0.075 + 0.075 h = total 0.5 h; cumulative 2.0 h; 8 h per working day stated. 2026-12-04 is still the last day the harness has recorded |
| `DW-01-7` | `lb.py` and the rework table: 0 differences, 0 unsupported rows (reading above) |

**Cells found wrong: none** by `DW-01-1` to `DW-01-7`, so `metrics.md` and `friction-log.md` are unchanged in this increment (scope entry (3)). One gap outside those entries, not corrected because it needs a judgement and was stated by CW-6: the convention of `C-3` that `Where` cites a rule ID and the session is met by the rows written since `INC-01` and by none of `F-01` to `F-25` (they name no session) and by 31 rows that cite a phase or table instead of a rule ID of the form `XX-nn-nn` (`conv.py`); no row of `F-151` to `F-155` is flagged. QA may read this against `SC-F-05`.

**Other criteria of `INC-02` read on the records** (not set to `met` here, `FW-PROG-TEST-102`): `SC-F-10` and `SC-F-21` (`P-1`: `items/BG-001/item.md` `column` is Done and `resolution` `released`, 2026-12-04, `D-06`; `closure.md` Outcome summary names "reference item" and "evaluation set": read, QA checks them against the rows); `SC-N-03` (`change-log.md` carries the six header fields; the catalogue name is `Draft v3 change log`); `SC-N-05` (every cited `F`, `D`, `Q`, `SC` ID of `change-log.md` is defined: `ids.py`, 161 IDs, 0 without a definition; the checklist of the row covers `product.md`, `criteria.md` and the closure, which this increment does not change); `SC-F-12`, `SC-F-13`, `SC-F-22`, `SC-F-23` (the readings above). `P-3` (the verdict Decision) is met (`D-18`), `P-2` is met (`D-17`).

**Last runs.** At the end of the session, after the Handoff of CW-7 was appended to the journal in the main checkout, the checks above were run again on the stored files and their output read. **Change line (worktree, with the two new records):** the suite exits 0 (two `PASS`, no `FAIL`); `SC-N-01` and `SC-N-02` print nothing (exit status 1 each); `SC-F-14` and `SC-F-25` print nothing; `SC-N-04`: 0 lines removed from either journal in the committed history; the blob IDs of the Header are unchanged (`change-log.md` `c0c9b919c53ee191f0f7946a991e24c98d3fa455`, `plan.md` `c66f8948e2478a51633644f3d685e2ac41a298e4`); `git status --short` lists the two modified files and the two untracked records; `dwcheck.py` and `dw5.py` give the counts above. **Main checkout (integration line, with the claim in `item.md` and the Handoff written there):** `SC-N-01` and `SC-N-02` print nothing; `SC-F-14` and `SC-F-25` print nothing; `SC-N-04`: the diff of `journal.md` removes 0 lines (41 lines added, the Handoff of CW-7), and the committed history 0; `scan.py` on the integration line: 38 and 50 rule IDs found, 0 missing from `Where`, `Q-07` named. Not run: the suite on a system other than macOS `sh`.

No criterion is set to `met` here (`FW-PROG-TEST-102`); the Tests column of [trace.md](trace.md) is unchanged ("not applicable"). The status row of `INC-02` in [plan.md](plan.md) reads `in-review`, set at exit (`FW-PROG-TEST-008`); the harness records the head revision after its commits and the merge of the integration line.

## Round 2 (rework by CW-8, 2026-12-04)

**Revisions (`F-CODE-03`).** Round 1 reviewed revision: `478cf54`. Round 2 rework started from `7bfbd7d` (merge of the integration line at `43e92fb` into the change line; `git rev-parse --short HEAD` at the start and at the end of the session). The change set of round 2 is uncommitted (run protocol): the harness records the round 2 head revision, here, in the header, in [change-INC-02.md](change-INC-02.md) and in the status row of [plan.md](plan.md) §3, when it commits. Until then the content is identified by blob IDs (`git hash-object`): `items/FT-001/change-log.md` `228b81ea1ea49cd8332ab4d42b0d9ac070b17e62`, `items/FT-001/plan.md` `e51f3c11f180ff679770007e163d96482bc816c0` (round 1: `c0c9b91`, `c66f894`). The committed blobs must carry the same IDs (`git ls-tree <head> items/FT-001/`).

**Delta against `7bfbd7d`** (`git diff --stat HEAD`, then the two new records): `change-log.md` 2 lines changed (the `Requirement IDs` cell of `CL-19`, line 60, and of `CL-49`, line 114); `plan.md` 1 line (status row of `INC-02`); `change-INC-02.md` and `test-INC-02.md` (this file). Scratch files (the scripts as extracted from the appendix, the copy of the round 1 log, the negative controls) are in `.../scratchpad/cw8/`, outside the repository.

### Rule IDs added (`F-CODE-01`, `F-QA-07`)

Rule ID as [criteria.md](criteria.md) "Terms" defines it: prefix, capital-letter groups, ending in digits. Command, from the worktree root: `for id in FW-REF-PLAN-001 FW-REV-ACCEPT-003 FW-REV-CODE-001; do grep -rn "\`$id\`" docs; done`. The line that **defines** each ID (the other lines cite it):

| Cell | ID | Matching line (`grep -n`) |
|---|---|---|
| `CL-19` | `FW-REF-PLAN-001` | `docs/workflows/feature-workflow.md:649`: "**Exit criteria** \| `FW-REF-PLAN-001` Every section of `ART-PLAN` is complete (§2.10)." (the first of the nine exit criteria of `FW-REF-PLAN`, on the file's own line) |
| `CL-19` | `FW-REV-ACCEPT-003` | `docs/workflows/feature-workflow.md:801`: "`FW-REV-ACCEPT-003` Every row of `ART-TRACE` for a `must` criterion has status `met`, `withdrawn`, or `waived` by a `D-WAIVER` Decision recorded before this exit. ... No row is `pending`." (also cited at `:1060`, assumption `A-20`) |
| `CL-49` | `FW-REV-CODE-001` | `docs/workflows/feature-workflow.md:744`: "`FW-REV-CODE-001` An `ART-REVIEW` of kind `code` exists for the head revision with every section complete (§2.14)." |

Every rule ID of the `Requirement IDs` column (63 rows): 128 distinct IDs matching the Terms pattern, 0 missing as a token of `docs/**/*.md` (inline script, `python3 -I`, reading `change-log.md` and `docs/`). At `478cf54` the same count gave 126 distinct IDs (QA-12 found the same, `F-QA-07`); the difference is `FW-REF-PLAN-001` and `FW-REV-CODE-001`, new to the log; `FW-REV-ACCEPT-003` was already cited by another row.

Cells, before and after (only the column `Requirement IDs`; `git diff -U0 items/FT-001/change-log.md`):

- `CL-19`: `` `FW-REV-ACCEPT`, `FW-REF-PLAN` `` becomes `` `FW-REF-PLAN-001`, `FW-REV-ACCEPT-003`, `FW-REV-ACCEPT`, `FW-REF-PLAN` ``.
- `CL-49`: `` `FW-REV-CODE` `` becomes `` `FW-REV-CODE-001`, `FW-REV-CODE` ``.

### `DW-02-4` check tightened (`F-CODE-02`)

In `dwcheck.py` (appendix) the line `RID = re.compile(r'`((?:BC|FW|BW|AG|PRD)-[A-Z0-9-]*[0-9A-Z])`')`, which accepts any ID ending in a letter, is replaced by `RID = re.compile(r'`((?:BC|FW|BW|RW|AG|PRD|LB|HO)-(?:[A-Z]+-)*[0-9]+)`')`: the Terms definition, the same pattern as `scan.py`, with the prefixes `RW-`, `LB-` and `HO-` that the old one omitted. A last line makes the script exit 1 when a row has no rule ID or no source (the old script only printed the list, so no run could fail). The script is the appendix text, extracted by script into `cw8/dwcheck.py`; the round 1 script is kept as `cw8/dwcheck.r1.py`.

| Run | Command (from `cw8/`) | Result |
|---|---|---|
| Old pattern on the round 1 log (`git show 478cf54:items/FT-001/change-log.md`) | `python3 -I dwcheck.r1.py r1 \| grep DW-02-4` | `rows without rule ID or source: []` (the defect, reproduced) |
| New pattern on the round 1 log | `python3 -I dwcheck.py r1; echo $?` | `rows without rule ID or source: [('CL-19', 'no rule ID'), ('CL-49', 'no rule ID')]`, exit 1 (the check now sees `F-CODE-01`) |
| **New pattern on the fixed log** | `python3 -I dwcheck.py <worktree>; echo $?` | **`DW-02-4 change rows: 63 distinct CL IDs: 63 rows without rule ID or source: []`**, exit 0 |
| Negative control A: scratch copy of the fixed log (`cw8/neg/`), `CL-49` cell `` `FW-REV-CODE-001`, `FW-REV-CODE` `` replaced by `` `FW-REV-CODE` `` | `python3 -I dwcheck.py neg; echo $?` | `[('CL-49', 'no rule ID')]`, **exit 1: fails as it must**. The old pattern on the same copy: `[]` (does not fail) |
| Negative control B: A, and the only rule ID of `CL-02`, `` `FW-RES-006` ``, replaced by the phase ID `` `FW-RES` `` | same | `[('CL-02', 'no rule ID'), ('CL-49', 'no rule ID')]`, **exit 1: fails as it must** |

The scratch copy holds `change-log.md` and `friction-log.md` copied from the worktree and a symlink `docs` to the worktree's `docs/`; the repository was not touched by the controls (`git status --short` lists only the intended files, below).

### Done-when status, round 2

Environment: local, macOS, from the worktree root, on the working tree of this session (blobs above). The scripts are the appendix scripts as extracted (`scan.py`, `sessions.py` from the appendix of [test-INC-01.md](test-INC-01.md)); `dw5.py` and `ids.py` read the journal of the integration line (main checkout, which holds the round 1 Handoffs and the claim of CW-8).

| # | Round 2 result | Evidence (command, output) |
|---|---|---|
| `DW-02-1` | **met**, unchanged | `python3 -I dwcheck.py <worktree>`: header fields `Artifact`, `Item`, `Version`, `Status`, `Author`, `Date`, `Cutoff`: six present, cutoff stated |
| `DW-02-2` | **met**, unchanged | same run: 16 files listed, 16 subsections, 0 missing, 0 extra, 0 subsections with neither table nor `No change:` |
| `DW-02-3` | **met**, unchanged | same run: 150 rows, 150 unique, equal to `F-01` to `F-150` and to the friction log up to `F-150`; 135 `adopted`, 13 `no specification change`, 2 `not adopted` |
| `DW-02-4` | **met**, now with the Terms definition | same run: 63 change rows, 63 distinct `CL` IDs, 0 rows without a rule ID or a source, exit 0; 135 friction IDs cited equal the 135 `adopted` rows; `PA` 2, 3, 4 each in a row. Negative controls above fail as they must |
| `DW-02-5` | **met**, unchanged | `python3 -I dw5.py <worktree> <main checkout>`: 138 adopted IDs (135 friction, 3 `PA`), 0 absent from every change row; 63 of 63 `Adopted by` `` `D-17` ``, 0 others; no range |
| `DW-02-6` | **met**, unchanged | same run: tiers 18 + 35 + 10 = 63, 63 distinct, covering `CL-01` to `CL-63`; "Blocks `M2`" equals the `D-18` list (18, 18); every `CL` of `D-18` is a change row; `go with changes` twice in the log, `no-go` 0, `` `go` `` alone 0. `Q-13` and `D-18` are read in the journal, which this rework does not change |
| `DW-02-7` | **met**, unchanged | `scan.py` (both readings): 38 and 50 rule IDs found, 0 missing from `Where`, `FT-001` `Q-07` named: True, on both trees. `sessions.py`: 15 sessions in scope (23 with `--strict`), 0 unmatched (no row with `scope=1` and neither a Handoff, a friction entry nor a Question), every `phases_ok=1` and, in scope, `cause_ok=1`. `lb.py`: same output on both trees, 7 entries naming an `LB` ID (see the note below). `conv.py`: same output on both trees, unchanged. `metrics.md` and `friction-log.md` were not edited (`git status`) |
| `DW-02-8` | **met**, unchanged | `sh dw8.sh` in the worktree: `SC-F-14` prints nothing (worktree and branch), `SC-N-01 exit 1`, `SC-N-02 exit 1`, `SC-F-25` prints nothing, suite exit 0 with the two `PASS` lines; and `for c in checks/*.sh; do sh "$c" \|\| exit 1; done`: the two `PASS` lines, exit 0, no `FAIL` |
| `DW-02-9` | **met, in the form stated** | `git merge-base HEAD feat/FT-001-m0-paper-prototype` = `43e92fb`; `git diff --name-only 43e92fb HEAD` (committed state `7bfbd7d`) lists `change-INC-02.md`, `change-log.md`, `plan.md`, `test-INC-02.md` and, committed by the harness after round 1, the three review reports and `trace.md` (QA's evidence); `item.md` and `journal.md` come from the integration line. Uncommitted in this session: `git diff --name-only HEAD` lists `change-log.md`, `plan.md`; the two records `change-INC-02.md` and `test-INC-02.md` change as well; no other file. `metrics.md`, `friction-log.md`, `trace.md`, `criteria.md`, `docs/` unchanged by this session; `plan.md` differs from `HEAD` in the one status row |

**Note on `DW-01-7` at this head.** The Handoff of CR-3 (round 1) names `LB-12` in its `Transition` ("`LB-12` applies once every review of the round has issued its report; it is not made by this entry"): the 7th entry of `lb.py`, after the six that `ART-TEST` of round 1 lists. It is the same case as the Handoff of CR-2 for `INC-01` (already among the six): the transition is named and not made, so it is not a round (the convention of `metrics.md`, "Rework rounds"), and the table of `metrics.md` is unchanged. The harness records the round of `LB-12` when it makes the transition (`FW-REV-104`); `DW-01-7` should be read again then. Not corrected here (`metrics.md` is the harness's).

**Check suite** (`FW-PROG-TEST-003`): `for c in checks/*.sh; do sh "$c" || exit 1; done` from the worktree root: exit 0; `PASS (i): PRD-LRN-03 does not say the evaluation set starts with the M5 pilot items` and `PASS (iii): the M0 row names both M0 items and keeps them as the first reference items`; no `FAIL`. 1 script, 1 passed, 0 failed, 0 skipped. No test skipped, disabled or removed, no check weakened: the only check changed is `DW-02-4`, which now fails where it did not (`FW-PROG-TEST-103`).

**Other constraints:** `SC-N-04` (no journal line removed): `git log -p --format= -- items/FT-001/journal.md | grep ...` prints 0 lines for both journals on the change line; the journal of the main checkout was only appended to (the claim is in `item.md`, the Handoff is one `cat >>`). The five reviewers' notes and findings other than the four answered are not acted on (see [change-INC-02.md](change-INC-02.md) "Round 2").


## Appendix: scripts used (`F-80`)

Run as `python3 -I <script> <root>` from any directory, `<root>` being the worktree root (`dw5.py` takes the root of the change line and the root of the integration line, in that order); they only read files. `scan.py` (`SC-F-06`, `SC-F-08`) and `sessions.py` (`SC-F-04`) are those of the appendix of [test-INC-01.md](test-INC-01.md), byte for byte (checked); they are not repeated. Listed here: `lb.py` (`SC-F-17`), `conv.py` (the conventions of `C-3` on the friction rows), `dwcheck.py` (`DW-02-1` to `DW-02-4`; the `DW-02-4` pattern and the exit status are those of round 2), `dw8.sh` (`DW-02-8`, `SC-F-25`), `dw5.py` (`DW-02-5`, `DW-02-6` and the tiers), `ids.py` (`SC-N-05`).

### lb.py

`lb.py`: `SC-F-17`: `LB` IDs in `Transition` and `Statement` fields

```python
import re,sys
root=sys.argv[1]
def entries(path):
    cur=None;out=[]
    for line in open(path,encoding='utf-8').read().split('\n'):
        if line.startswith('## '):
            cur={'head':line[3:],'rows':{}};out.append(cur)
        elif cur is not None:
            m=re.match(r'^\| ([^|]+?) \| (.*) \|\s*$',line)
            if m: cur['rows'].setdefault(m.group(1).strip().strip('`'),m.group(2))
    return out
LB=re.compile(r'LB-\d+')
for item in ('FT-001','BG-001'):
    for e in entries(f'{root}/items/{item}/journal.md'):
        h=e['head']
        fields=[]
        if h.startswith('Handoff'): fields=['Transition']
        elif re.match(r'D-\d+',h): fields=['Statement','Transition']
        for f in fields:
            ids=LB.findall(e['rows'].get(f,''))
            if ids: print(item,'|',h[:70],'|',f,'|',sorted(set(ids)))
```

### conv.py

`conv.py`: conventions of `C-3` on friction rows

```python
import re,sys
root=sys.argv[1]
RID=re.compile(r'(?<![A-Za-z0-9-])((?:BC|FW|BW|RW|AG|PRD|LB|HO)-(?:[A-Z]+-)*[0-9]+)(?![0-9])')
RID2=re.compile(r'(?<![A-Za-z0-9-])((?:BC|FW|BW|RW|AG|PRD|LB|HO)-[A-Z0-9-]+)')
SESS=re.compile(r'\((?:[A-Z]{2}-\d+|harness)(?:[,/ ][^)]*)?\)')
for line in open(root+'/items/FT-001/friction-log.md',encoding='utf-8'):
    if not re.match(r'^\| `F-',line): continue
    c=line.split('|')
    fid=c[1].strip(); where=c[2]; cost=c[4].strip(); cause=c[6].strip()
    probs=[]
    if not RID.search(where):
        probs.append('no rule ID (strict)' + (' but loose match: '+ ','.join(RID2.findall(where)) if RID2.search(where) else ''))
    if not re.search(r'\([A-Z]{2}-\d+',where) and 'harness' not in where:
        probs.append('no session')
    if not re.search(r'\d',cost) and not cost.lower().startswith('not known'):
        probs.append('cost: %r'%cost[:50])
    if cause.strip('`') not in ('item','harness','environment'): probs.append('cause '+cause)
    if probs: print(fid,probs,'| where=',where.strip()[:80])
```

### dwcheck.py

`dwcheck.py`: `DW-02-1` to `DW-02-4` on `change-log.md`

```python
import re, subprocess, sys
root = sys.argv[1]
t = open(root + '/items/FT-001/change-log.md', encoding='utf-8').read()
lines = t.split('\n')

# DW-02-1: six header fields and the cutoff
head = [l for l in lines[:14] if l.startswith('| **')]
names = [re.match(r'\| \*\*([^*]+)\*\*', l).group(1) for l in head]
need = ['Artifact', 'Item', 'Version', 'Status', 'Author', 'Date']
print('DW-02-1 header fields:', names, 'six present:', all(n in names for n in need), 'cutoff stated:', 'Cutoff' in names and 'F-150' in t.split('## Priority')[0])

# DW-02-2: one subsection per file of ls docs/workflows docs/agents docs/prd.md
out = subprocess.run(['ls', 'docs/workflows', 'docs/agents', 'docs/prd.md'], cwd=root, capture_output=True, text=True).stdout.split('\n')
files = ['docs/prd.md']
cur = None
for l in out:
    if l.endswith(':'):
        cur = l[:-1]
    elif l.strip() and cur:
        files.append(cur + '/' + l.strip())
heads = re.findall(r'^### (docs/\S+)$', t, re.M)
missing = [f for f in files if f not in heads]
extra = [h for h in heads if h not in files]
print('DW-02-2 files listed by ls:', len(files), 'subsections:', len(heads), 'missing:', missing, 'extra:', extra)
sub = re.split(r'^### ', t.split('## Areas')[1].split('## Friction disposition')[0], flags=re.M)[1:]
bad = []
for s in sub:
    h = s.split('\n')[0]
    body = s[len(h):]
    if not (body.strip().startswith('No change: ') or '| id | Change |' in body):
        bad.append(h)
print('DW-02-2 subsections with neither table nor "No change:":', bad)

# DW-02-3: disposition IDs equal friction IDs F-01..F-150
disp = re.findall(r'^\| `(F-\d+)` \| ([a-z ]+) \|', t.split('## Friction disposition')[1], re.M)
ids = [d[0] for d in disp]
want = ['F-%02d' % i for i in range(1, 151)]
fl = re.findall(r'^\| `(F-\d+)` \|', open(root + '/items/FT-001/friction-log.md').read(), re.M)
print('DW-02-3 rows:', len(ids), 'unique:', len(set(ids)), 'equal to F-01..F-150:', ids == want, 'equal to friction log IDs up to F-150:', [f for f in fl if int(f[2:]) <= 150] == ids)
import collections
print('  by kind:', dict(collections.Counter(d[1] for d in disp)))

# DW-02-4: every change row has a rule ID and a source; no CL ID repeats
areas = t.split('## Areas')[1].split('## Friction disposition')[0]
rows = [l for l in areas.split('\n') if re.match(r'^\| `CL-\d+` \|', l)]
# rule ID as criteria.md "Terms" defines it: prefix, capital-letter groups, ending in digits (a phase ID such as FW-REV-CODE is not one)
RID = re.compile(r'`((?:BC|FW|BW|RW|AG|PRD|LB|HO)-(?:[A-Z]+-)*[0-9]+)`')
SRC = re.compile(r'`(F-\d+|BG-001 D-06 PA-[2-4])`')
cl = []
problems = []
for r in rows:
    c = [x.strip() for x in r.strip().strip('|').split('|')]
    cid = c[0].strip('`')
    cl.append(cid)
    if not RID.search(c[2]):
        problems.append((cid, 'no rule ID'))
    if not SRC.search(c[3]):
        problems.append((cid, 'no source'))
print('DW-02-4 change rows:', len(rows), 'distinct CL IDs:', len(set(cl)), 'rows without rule ID or source:', problems)
# every friction ID cited by a change exists in the disposition as adopted
cited = set()
for r in rows:
    cited |= set(re.findall(r'`(F-\d+)`', r.split('|')[4]))
adopted = {d[0] for d in disp if d[1].strip() == 'adopted'}
print('  friction IDs cited by changes:', len(cited), 'adopted rows:', len(adopted), 'equal:', cited == adopted)
pa = set(re.findall(r'BG-001 D-06 PA-(\d)', areas))
print('  prevention actions in change rows:', sorted(pa))
sys.exit(1 if problems else 0)  # DW-02-4 fails the run when a row has no rule ID or no source
```

### dw8.sh

`dw8.sh`: `DW-02-8`: `SC-F-14`, `SC-N-01`, `SC-N-02`, `SC-F-25` and the check suite (run from a worktree root)

```sh
# DW-02-8 commands (as DW-01-8): run from a worktree or checkout root
git diff --stat a426821 -- docs/workflows docs/agents; echo "SC-F-14 worktree/checkout vs a426821: exit $?"
git diff --stat a426821 feat/FT-001-m0-paper-prototype -- docs/workflows docs/agents; echo "SC-F-14 branch: done"
grep -rnE -e '-----BEGIN [A-Z ]*PRIVATE KEY' -e 'AKIA[0-9A-Z]{16}' -e 'gh[pousr]_[A-Za-z0-9]{36,}' -e 'xox[abprs]-[A-Za-z0-9-]{10,}' -e 'sk-[A-Za-z0-9]{20,}' -e '[a-z]+://[^/ :@]+:[^/ @]+@' items PROJECT-CONTEXT.md; echo "SC-N-01 exit $?"
grep -rnEi '[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}' items PROJECT-CONTEXT.md; echo "SC-N-02 exit $?"
git branch --list --contains 1172124 main; echo "SC-F-25 done"
for c in checks/*.sh; do sh "$c" || exit 1; done; echo "suite exit $?"
```

### dw5.py

`dw5.py`: `DW-02-5`, `DW-02-6` (Decision side) and the tiers of "Priority for `M2`"

```python
import re, sys
root = sys.argv[1]          # change line: change-log.md
jroot = sys.argv[2]         # journal root (integration line)
cl = open(root + '/items/FT-001/change-log.md', encoding='utf-8').read()
j = open(jroot + '/items/FT-001/journal.md', encoding='utf-8').read()
# D-17 entry
m = re.search(r'^## D-17:.*?(?=^## )', j, re.M | re.S)
d17 = m.group(0)
stmt = [l for l in d17.split('\n') if l.startswith('| Statement')][0]
stmt_a = stmt.split('The 13 entries')[0]
ids = re.findall(r'`(F-\d+|BG-001 D-06 PA-\d)`', stmt_a)
adopted = ids
areas = cl.split('## Areas')[1].split('## Friction disposition')[0]
rows = [l for l in areas.split('\n') if re.match(r'^\| `CL-\d+` \|', l)]
print('DW-02-5 D-17 adopted IDs:', len(adopted), 'friction:', sum(1 for i in adopted if i.startswith('F-')), 'PA:', sum(1 for i in adopted if i.startswith('BG')), 'distinct:', len(set(adopted)))
missing = []
for i in adopted:
    if not any(('`%s`' % i) in r.split('|')[4] for r in rows):
        missing.append(i)
print('  adopted IDs absent from every change row Sources:', missing)
bad = [r.split('|')[1].strip() for r in rows if r.split('|')[5].strip() != '`D-17`']
print('  change rows:', len(rows), 'with Adopted by exactly `D-17`:', len(rows) - len(bad), 'others:', bad)
# no ranges in the Decision
print('  ranges ("to" between IDs / ".." ) in D-17 Statement:', bool(re.search(r'F-\d+`? (to|\.\.|-) `?F-\d+', stmt)))
# Priority tiers
pr = cl.split('## Priority for `M2`')[1].split('## Areas')[0]
trows = [l for l in pr.split('\n') if l.startswith('| ') and 'CL-' in l]
tiers = {}
for l in trows:
    c = [x.strip() for x in l.strip().strip('|').split('|')]
    tiers.setdefault(c[0].strip('*'), []).extend(re.findall(r'CL-\d+', c[1]))
for k, v in tiers.items(): print('  tier', k, len(v))
allp = sum(tiers.values(), [])
print('  tier total', len(allp), 'distinct', len(set(allp)), 'covers CL-01..CL-63:', sorted(set(allp)) == ['CL-%02d' % i for i in range(1, 64)])
blocks = sorted(tiers['Blocks `M2`'])
d18 = re.search(r'^## D-18:.*?(?=^## |\Z)', j, re.M | re.S).group(0)
s18 = [l for l in d18.split('\n') if l.startswith('| Statement')][0]
d18ids = sorted(set(re.findall(r'`(CL-\d+)`', s18)))
print('  Blocks tier == D-18 list:', blocks == d18ids, len(blocks), len(d18ids))
print('  every D-18 CL adopted by D-17 (all 63 adopted):', all(any(r.startswith('| `%s` |' % c) for r in rows) for c in d18ids))
print('  verdict words in change-log:', cl.count('go with changes'), 'no-go:', cl.count('no-go'), ' "`go`" alone:', len(re.findall(r'`go`', cl)))
```

### ids.py

`ids.py`: `SC-N-05`: IDs cited by a file and defined in the item

```python
import re, sys, glob
root, jroot, fn = sys.argv[1], sys.argv[2], sys.argv[3]
t = open(fn, encoding='utf-8').read()
# cited IDs of kinds SCN SC IS OS GL NG RK A Q D RQ LS F (not preceded by item prefix other than FT-001; ignore BG-001 refs)
pat = re.compile(r'(?<![A-Za-z0-9-])(?:`)?(SCN-\d+|SC-[FN]-\d+|IS-\d+|OS-\d+|GL-\d+|NG-\d+|RK-\d+|A-\d+|Q-\d+|D-\d+|RQ-\d+|LS-\d+|F-\d+)(?![\w-])')
ids = set()
for line in t.split('\n'):
    # drop "BG-001 D-nn" / "BG-001 Q-nn" references: defined in the other item
    line2 = re.sub(r'`?BG-001`? `?(D|Q|RQ)-\d+`?(?: PA-\d)?', '', line)
    line2 = re.sub(r'`?BG-001`? `?D-06`? `?PA-\d`?', '', line2)
    ids |= set(pat.findall(line2))
defs = ''
for f in glob.glob(root + '/items/FT-001/*.md'):
    if f.endswith('journal.md'): continue
    defs += open(f, encoding='utf-8').read() + '\n'
defs += open(jroot + '/items/FT-001/journal.md', encoding='utf-8').read()
missing = []
for i in sorted(ids):
    ok = re.search(r'^(##? |\| `?|### `?|\*\*|- \*\*)`?%s\b' % re.escape(i), defs, re.M) or re.search(r'^## .*`%s`' % re.escape(i), defs, re.M)
    if not ok: missing.append(i)
print(fn.split('/')[-1], 'cited IDs:', len(ids), 'without a defining heading or row:', missing)
```

