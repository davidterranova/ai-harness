# `ART-REVIEW` FT-001 `INC-01`, kind `qa`, round 2

| | |
|---|---|
| **Artifact** | `ART-REVIEW` (feature workflow §2.14; `FW-REV-QA`) |
| **Item** | `FT-001` |
| **Version** | 1 (round 2; immutable once issued except the status of its findings, `FW-ART-004`) |
| **Status** | `issued` |
| **Author** | QA, manual-run session **QA-11**, `standard` tier |
| **Date** | 2026-12-04 |
| **Kind** | `qa` |
| **Increment** | `INC-01` ("Records completed to date", [plan.md](plan.md) §1) |
| **Revision verified** | **`dd08e26`** (full `dd08e267116aec0ad247cd8435198c226464632e`), unchanged since round 1: head of the change set of `feat/FT-001-inc-01`. The line head `8379dec` adds only the round-1 review records (`git diff --name-status dd08e26 8379dec`: the three round-1 reports, the evidence file of round 1, and `trace.md`; evidence R0) |
| **Round** | 2 (round 1: [review-INC-01-qa-r1.md](review-INC-01-qa-r1.md), QA-10, `changes-requested`) |
| **Reviewing role and instance** | QA, manual-run session **QA-11**. QA-11 authored no part of the change set (`FW-REV-102`) and took no part in round 1 |
| **Evidence** | [evidence/inc-01-qa-r2.txt](evidence/inc-01-qa-r2.txt): every command, its full output, and the scripts (appendix). Sections `R0` to `R6` are cited below. It is a `.txt` file so that it stays outside the set of `SC-N-03` |

## Scope reviewed

**Delta since the round-1 report, `FW-REV-105`.** The change set is the same revision, so the delta is in the pass conditions, not in the records. The owner amended two of them after round 1: `DW-01-9` of [plan.md](plan.md) (version 1.1, `D-14`) and the pass condition of `SC-F-17` in [criteria.md](criteria.md) (version 6, `D-15`; `DW-01-7` reads it). Both amended texts were read from the integration line checkout, `ab56927` (evidence R1). The work is limited as follows:

- **Run again, on the amended texts:** `DW-01-7` (R2) and `DW-01-9` (R3), the two entries that were `not-met`.
- **Reused from round 1:** `DW-01-1` to `DW-01-6`, `DW-01-8` and `SC-F-09`. The files they read are unchanged at `dd08e26`: the blob IDs of `friction-log.md`, `metrics.md`, `journal.md` and `item.md` of `FT-001`, `plan.md`, `change-INC-01.md`, `test-INC-01.md`, the journal and `item.md` of `BG-001`, and `PROJECT-CONTEXT.md` are equal at `dd08e26` and `8379dec`, and `docs`, `checks`, `PROJECT-CONTEXT.md` and `items/BG-001` have no difference between the two (R0). I also ran again the cheap checks on the extracted tree of `dd08e26`: the `DW-01-2` awk, the check suite, the commands of `SC-N-01`, `SC-N-02`, `SC-F-14`, and the command of `SC-F-09` (R4); each gives the round-1 result.
- **Not run again:** the preliminary checks of the criteria verified at `acceptance` other than `SC-F-17`; their evidence cells in [trace.md](trace.md) stand (same files).

**Order of work (`AG-QA-002`), stated plainly.** I read the amended `DW-01-7`, `DW-01-9`, the pass condition of `SC-F-17`, `D-14`, `D-15`, `Q-11` and the round-1 report first, then wrote the scripts of the evidence appendix from the amended pass conditions, and ran them. Before writing them I had read the round-1 code report (the reading list names it) and, in the round-1 evidence file, the sections `S7` and `S9` and the driver; so I knew which entries name an `LB` ID and which files the change line lists. My scripts are new: I did not run the round-1 scripts, and the classification of each entry is mine, made on the full field text printed by the script. I did not read the diff of `friction-log.md` or `metrics.md` and I did not read `test-INC-01.md` or `change-INC-01.md` in this round.

### Entry check

| Criterion | Result | Evidence |
|---|---|---|
| `INC-01` is `in-review` | met: the status row of [plan.md](plan.md) §3 at `dd08e26` | R3 (`plan.md` diff) |
| `ART-TEST` names the head revision and reports every check passed | **met in substance, not to the letter**, as in round 1 (`F-QA-04` stays `open`); the records `ART-TEST` tested are byte-identical at `dd08e26` | R0 |
| A build of the head revision runs in a designated environment | no environment is designated and there is no build (records only, `rfc.md` §7.1); the object verified is the tree of `dd08e26`, which I extracted and read; `AG-QA-202` does not apply, I ran every check | R0 |
| QA holds the claim and did not author the change set | met | header |
| The change line contains the head of the integration line | met when the reviews were made: `3ad7ecf` is the merge base, and the integration line has since moved to `ab56927` (R0, R6); see Assessment and `FW-REV-002` | R0, R6 |

## Verification steps (written from the amended texts)

| Step | Serves | Command or observation |
|---|---|---|
| W-1 | `DW-01-7`, `SC-F-17` (version 6) | In each journal, list every Handoff whose `Transition` field and every Decision whose `Statement` or `Transition` field names an `LB` ID; read each field; keep the entries that state a transition made, drop an entry that says it does not apply or that it is only proposed; per item and `LB` ID compare the count with the sum of the `Round` column of the rework table; check that each row names an `LB` ID or `none` and cites an existing Decision ID or Handoff heading (R2) |
| W-2 | `DW-01-7` | Make W-1 fail: a round count changed in a copy, the one counted `Transition` made not to name its ID in a copy, a denial counted as made (the round-1 literal reading) (R2, S7d) |
| W-3 | `DW-01-9` (version 1.1) | `git diff --name-only <base> HEAD` with `<base>` = `git merge-base` with the integration line; every name against the allowed set: the two named files, `plan.md` as the status row only, `change-INC-01.md`, `test-INC-01.md`, `review-INC-01-*.md`, `trace.md` as Evidence and Status cells only, files under `evidence/` (R3) |
| W-4 | `DW-01-9` | Make W-3 fail: the fixed fork point `640cc26` as base (R3, S9c); inspect the `plan.md` hunk and the `trace.md` cells (R3, S9b) |
| W-5 | the reused entries | Equal blob IDs of every file read, no difference outside the round-1 records, spot re-runs (R0, R4) |
| W-6 | `Q-11` and the correction entry | Count the rows of `trace.md` as QA-10 left them (R5) |

## Findings

**Status of the round-1 findings** (the reviewing role sets its own findings' status; the status is also written in the round-1 report, the only field of an issued report that changes):

| ID | Severity | Status after round 2 | Reason |
|---|---|---|---|
| `F-QA-01` | `major` | **`resolved`** | `DW-01-9` was not met because the entry could not name the increment's own records. `D-14` amended the entry (plan version 1.1). Run on the amended entry, `dd08e26` lists five files, all allowed (R3). No edit of the change set was needed or made |
| `F-QA-02` | `major` | **`resolved`** | `DW-01-7` was not met because `SC-F-17` counted denials and missed the `Statement` against `Transition` field of a Decision. `D-15` amended the pass condition (criteria version 6). Run on the amended condition: 0 differences, 0 unsupported rows (R2). No edit of the records was needed or made |
| `F-QA-03` | `note` | `open` (no action required) | `friction-log.md` is unchanged at `dd08e26` (blob `828d523`); "The six columns above" still stands. At the next edit, "above" becomes "below" |
| `F-QA-04` | `note` | `open` (no action required) | `change-INC-01.md` and `test-INC-01.md` are unchanged; they still name the revision as "the head of the change line after this record". Met in substance by equal blob IDs (R0) |
| `F-QA-05` | `note` | `open` (for acceptance) | The ten `Cost` cells "not known: none yet" are unchanged (same `friction-log.md`); the Product manager or the owner can say at acceptance whether "none yet" is a reason for `SC-F-05` |

One new finding, severity `note`. No `blocker` or `major`.

### `F-QA-06`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | [metrics.md](metrics.md), "Rework rounds", the row of `FT-001` for `LB-07`, cell "Counted entry"; `dd08e26` |
| Related criterion | `SC-F-17`, `DW-01-7` |
| Status | `open` (no action required) |

**Observed.** The cell lists three entries: `D-09`, the Handoff of PM-5 and the Handoff of AR-1 "whose `Transition` names `LB-07`". The AR-1 Handoff says `LB-07` "is proposed in `RQ-04`"; since `D-15` such an entry "is not counted", and the Handoff of PM-5 does not name an `LB` ID in its `Transition` (R2). The criterion counts one entry for `LB-07`, `D-09`, and the table records one round, so nothing fails: the row cites `D-09`, which exists. The column is called "Counted entry" and the cell still lists an entry that is not counted. The row was written before `D-15` and was true under the reading CW-5 then applied. **Required action:** none. At the records re-check of `INC-02` (scope entry (3)), the cell says `D-09` and keeps the two Handoffs as the source of the round, not as counted entries.

## Kind section: `qa`

### Build and environment verified

The tree of `feat/FT-001-inc-01` at `dd08e26` (`git rev-parse HEAD` prints `8379dec` in the worktree, the line head; the tree of `dd08e26` is extracted with `git archive` into a temporary directory and read there, and the git commands name `dd08e26`). Local macOS, git 2.54.0, `sh` = bash 3.2.57 in POSIX mode for the suite, `python3 -I` for read-only parsing. Linux `sh` not verified. No designated verification environment exists. The worktree was clean when I started (`git status`, R0); I wrote only the files named in the run protocol.

### Done-when entries of `INC-01`

| # | Entry | Result | Evidence (method, location, revision, date, role) |
|---|---|---|---|
| `DW-01-1` | The search of `SC-F-06` over both journals finds no rule ID absent from `Where` | **`met`** (round 1, reused) | 0 missing of 33 and of 46 rule IDs. Files unchanged (R0). `inspection` by script; [round 1](review-INC-01-qa-r1.md), [evidence r1](evidence/inc-01-qa-r1.txt) S1, S14; `dd08e26`; 2026-12-04; QA-10; unchanged files confirmed by QA-11 |
| `DW-01-2` | Every friction row has 6 cells and the four columns non-empty and not "—" | **`met`** (reused; the awk run again) | The awk prints nothing, 134 rows (R4). `command`; evidence r1 S2, S14; R4; `dd08e26`; 2026-12-04; QA-10, QA-11 |
| `DW-01-3` | The check of `SC-F-04` on the sessions table: 0 unmatched | **`met`** (round 1, reused) | 23 sessions, 13 in scope, 0 unmatched, also under the semicolon reading. evidence r1 S3; `dd08e26`; QA-10 |
| `DW-01-4` | Every Question citing `FW-RES-005` is named in an entry whose `Where` cites it | **`met`** (round 1, reused) | `FT-001` `Q-07` in `F-130`. evidence r1 S4, S14; `dd08e26`; QA-10 |
| `DW-01-5` | `metrics.md`: `Phases`, causes, headings, the 14 cells | **`met`** (round 1, reused, on the reading (3) of round 1) | evidence r1 S5, S13, S14; `dd08e26`; QA-10 |
| `DW-01-6` | Owner time: one row per working day and item, totals, hours of a day | **`met`** (round 1, reused) | evidence r1 S5, S6; `dd08e26`; QA-10 |
| `DW-01-7` | The count check of `SC-F-17`: 0 differences, 0 unsupported rows | **`met`** (run in round 2, on the pass condition of version 6) | Pass condition: "the number of such entries equals the rounds that the rework table records for that item and `LB` ID ... An entry that names an `LB` ID only to say that it does not apply, or that it is proposed and not yet decided, is not counted ... 0 differences, 0 unsupported rows". **Observed**, two journals at `dd08e26`, five entries name an `LB` ID in a field the criterion reads (full text read, R2): the Handoff of AR-1 (`FT-001`, `LB-07`: "is proposed in `RQ-04`", not counted); **`D-09`** (`FT-001`, `LB-07`: "`LB-07` to `FW-REF-CRITERIA`: ...", a transition made, counted); the Handoffs of CR-1, QA-6, QA-9 (`BG-001`, `LB-12`, `LB-13`, `LB-34`: "No `LB-12`", "No `LB`: QA proposes none", "`LB-34` does not arise", not counted). Counted: `FT-001` `LB-07` 1, against 1 round in the table: equal; `BG-001`: none counted, no `LB` row in the table: 0 differences. Unsupported rows: 0 (five rows; each names an `LB` ID or `none` and cites an existing Decision ID or Handoff heading). Sensitivity: with the journal of `FT-001` as it stands on the integration line (`Q-11`, `D-14`, `D-15` and the Handoffs of round 1, which add one denial, `LB-12` in the Handoff of CR-2), the result is the same (R2, S7c). Negative checks: a round count of 2 in a copy makes the check print a difference; the `Transition` of `D-09` without its `LB` ID makes it print a difference and a classification failure; a denial counted as made (the round-1 reading) prints the difference of round 1 (R2, S7d). `inspection` by script; R2; `dd08e26`; 2026-12-04; QA-11 |
| `DW-01-8` | The commands of `SC-F-14`, `SC-N-01`, `SC-N-02` print nothing; the suite exits 0 under `sh` | **`met`** (round 1, reused; run again on the extracted tree) | The three `git diff --stat` commands print nothing; the two greps print nothing (exit 1); the suite exits 0 with two `PASS` lines (R4). `command`; evidence r1 S8; R4; `dd08e26`; 2026-12-04; QA-10, QA-11 |
| `DW-01-9` | `git diff --name-only <base> HEAD` lists only `metrics.md`, `friction-log.md` (and the plan's status row) plus the increment's own records (amended by `D-14`) | **`met`** (run in round 2, on the entry of version 1.1) | `<base>` = `git merge-base dd08e26 feat/FT-001-m0-paper-prototype` = `3ad7ecf`. Observed: `change-INC-01.md`, `friction-log.md`, `metrics.md`, `plan.md`, `test-INC-01.md`: five files, each allowed. `plan.md` differs in one line, the status row of `INC-01` (two changed lines, `git diff -U0`). No `trace.md`, `review-*` or `evidence/` file at `dd08e26`. At the line head `8379dec` the list adds the three round-1 reports, the round-1 evidence file and `trace.md`; all allowed, and the 17 changed rows of `trace.md` differ from `dd08e26` only in the Evidence and Status columns (R3, S9b). Negative check: the fixed fork point `640cc26` as base lists `item.md` and `journal.md` too (the update merge `bf6a817` brought them from the integration line): both are reported not allowed. The entry says the base is `git merge-base`, "not a fixed revision" (`F-108`), so I read it as the first form, as round 1 did (R3, S9c). `command`; R3; `dd08e26`; 2026-12-04; QA-11 |

### Criterion verified at this increment

| Criterion | Result | Evidence |
|---|---|---|
| `SC-F-09` `BG-001` exists, type `bug`, links to `FT-001`, dated no later than `G-PLAN` (`must`) | **`met`** (round 1, reused; the command run again) | The `test` succeeds, the counts are 1 and 7 (R4); `BG-001` created 2026-12-03 (`fcd594d`), `D-13` dated 2026-12-04 (evidence r1 S10). Files unchanged. `command`; evidence r1 S10; R4; `dd08e26`; 2026-12-04; QA-10, QA-11 |

### Criteria delivered or constrained by `INC-01` and verified at acceptance

Result `deferred-to-acceptance` (`FW-REV-QA-003`, `AG-QA-105`). The evidence of round 1 stands for each row except `SC-F-17`. **`SC-F-17`:** `D-15` amended the criterion, so under `FW-TRC-008` the row is `pending` and its earlier evidence (the literal count of round 1: 3 differences) is no longer valid. The preliminary evidence is replaced by the result of `DW-01-7` above: 0 differences, 0 unsupported rows under version 6, with Status `pending` (Verified at `acceptance`; obtained again at the release candidate, `FW-TRC-007`). The journals will have grown by then; the sensitivity run (R2, S7c) shows that the entries already written do not change the count.

### The three readings of CW-5 (`FW-REV-QA-102`)

Reading (2), a Handoff that names an `LB` ID only to say it does not apply is not a round, is now the written pass condition (`D-15`); it was rejected in round 1 only because it was not yet written. Readings (1) and (3) are unchanged from round 1 and do not change a result.

### Regression scenarios run (`AG-QA-006`)

Only `SC-F-09` is `met` in `ART-TRACE` (set in round 1); round 2 confirms it (R4), so no other earlier scenario is re-run. The amended texts touch `plan.md` and `criteria.md` only, on the integration line, not on the change set; the change line differs from `3ad7ecf` in the five files above (R3). Adjacent scenarios: `docs`, `checks`, `PROJECT-CONTEXT.md` and `items/BG-001` have no difference from the fork point (R4); the suite exits 0 (R4); the two greps of `SC-N-01`, `SC-N-02` find nothing in the tree of `dd08e26` (R4). The integration line has moved: it and the change line both edit `plan.md`, in different hunks (line 70 on the change line, lines 30, 45 and 104 to 106 on the integration line); the update merge of `FW-REV-002` is the Code writer's (R6; not run here).

### Negative and boundary checks (`AG-QA-005`)

`DW-01-7`: three damaged or reclassified copies (above). `DW-01-9`: the fixed-revision base. Boundaries named by the pass conditions: an entry that names an `LB` ID in a field other than the ones the criterion reads is listed as context, not counted (R2: ten Handoffs name an `LB` ID in `Work done`, `Known issues` and other fields, none of them counted; R2b); a `Decision` read by `Transition`, as `D-09` writes it, and by `Statement`, as the criterion also reads it (R2: no Decision names an `LB` ID in `Statement`). Not made: a damaged copy that adds a counted entry to `BG-001` (the third negative gives the same evidence with the classification reversed).

## Assessment

- **Risk: low.** Records only, reversible by a revert; no file outside `items/FT-001/` differs from the fork point (R4).
- **Confidence in the verdict: high** for `DW-01-7` and `DW-01-9` (run on the amended texts, each with a negative check) and for the reused entries (same blobs, spot re-runs); medium that a later reader gets the same count from the free text of `Transition`, which is why `F-QA-06` and the field proposed in the round-1 Handoff matter.
- **Where a human should look first:** `FW-REV-002`. The integration line has moved to `ab56927` (plan version 1.1, criteria version 6, the journal); so the verdicts name a revision that does not contain the integration head. The two lines edit `plan.md` in different hunks (R6), so a textual conflict is not expected, but it is not verified here: if the Code writer's update merge is conflict-free and the suite passes on the result, the verdicts stand; otherwise `FW-REV-002` repeats the reviews on the delta. Then `F-QA-05` before acceptance. The amended `D-14` is applied in `plan.md` but the header of the file still reads "Version 1" (the amendment row says 1.1); that is the Architect's or the harness's to align.

## Verdict

**`pass`** for revision `dd08e26` (`FW-REV-QA-003`): `DW-01-1` to `DW-01-9` and `SC-F-09` are `met` with evidence obtained on the tree of `dd08e26`, `DW-01-7` on the pass condition of `SC-F-17` version 6 and `DW-01-9` on the entry of plan version 1.1, both run in this round; the criteria verified at `acceptance` are `deferred-to-acceptance`; `F-QA-01` and `F-QA-02` are `resolved`; no finding of severity `blocker` or `major` is open. With the `pass` verdicts of round 1 of the Code reviewer (CR-2) and the Security analyst (SA-2) on the same revision, the three verdicts of the round exist (`FW-REV-001`).

Exit criteria of `FW-REV-QA`: `FW-REV-QA-001` met (every section of §2.14: Header, Scope reviewed, Findings, Kind section `qa`, Assessment, Verdict); `FW-REV-QA-002` met (every done-when entry and `SC-F-09` has a result with evidence obtained on the tree of `dd08e26`, two of them in this round, the others reused with the unchanged files confirmed); `FW-REV-QA-003` met (the verdict is `pass`: each result `met` or `deferred-to-acceptance`, no `blocker` or `major` open); `FW-REV-QA-004` not applicable (not user-facing); `FW-REV-QA-005` met ([trace.md](trace.md): Evidence of `SC-F-17` replaced, Status `pending`, `SC-F-09` Evidence updated, `met`).
