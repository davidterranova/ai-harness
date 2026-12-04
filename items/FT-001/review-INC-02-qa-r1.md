# `ART-REVIEW` FT-001 `INC-02`, kind `qa`, round 1

| | |
|---|---|
| **Artifact** | `ART-REVIEW` (feature workflow §2.14; `FW-REV-QA`) |
| **Item** | `FT-001` |
| **Version** | 1 (round 1; immutable once issued except the status of its findings, `FW-ART-004`) |
| **Status** | `issued` |
| **Author** | QA, manual-run session **QA-12**, `standard` tier |
| **Date** | 2026-12-04 |
| **Kind** | `qa` |
| **Increment** | `INC-02` ("Change log, adoption and verdict", [plan.md](plan.md) §1) |
| **Revision verified** | **`478cf54`** (full `478cf54b580962eaa9afd299b0e9e4f8a6a9cef9`), head of `feat/FT-001-inc-02`: the commits of CW-7's work (`caa4977` status row, `48737f8` change log version 2), the records `45976a6` (`ART-CHANGE`, `ART-TEST`) and the update merge `478cf54` of the integration line head `611a276`. The worktree was clean (`git status --short` prints nothing). The blobs of `change-log.md` (`c0c9b91`) and `plan.md` (`c66f894`) are those `ART-CHANGE` and `ART-TEST` name (section E0) |
| **Round** | 1 |
| **Reviewing role and instance** | QA, manual-run session **QA-12**. QA-12 authored no part of the change set (`FW-REV-102`): the change log was written by CW-6 and CW-7. QA-2, QA-4, QA-7, QA-10 and QA-11 wrote the Verifiability procedures and the `INC-01` reviews that this review applies; they are other instances |
| **Evidence** | Commands, scripts and their key output are in the appendix of this file (sections `E0` to `E11`), not in a separate evidence file, because the run protocol of this session lets QA write only this report, the Evidence and Status cells of [trace.md](trace.md) and its Handoff. The scripts are in the session's scratchpad (listed in the appendix) |

## Scope reviewed

Full change set of `INC-02` at `478cf54`: the done-when entries `DW-02-1` to `DW-02-9` ([plan.md](plan.md) §1), run on the files as stored in the worktree, and the two criteria whose Verified at is `INC-02` (`SC-F-12`, `SC-F-13`). The other criteria that `INC-02` delivers or constrains (23 rows of [trace.md](trace.md)) have Verified at `acceptance`: I ran the checks that can be run at this revision and wrote preliminary Evidence, Status left `pending` (`FW-TRC-007`). Reads: [change-log.md](change-log.md) in full, [change-INC-02.md](change-INC-02.md), [test-INC-02.md](test-INC-02.md), the journal from `Q-12` to the Handoff of CW-7, [plan.md](plan.md), [trace.md](trace.md), [criteria.md](criteria.md) version 6, [rfc.md](rfc.md) §5, the procedures of `Q-04`, `Q-07`, `Q-10`, and `review-INC-01-qa-r2.md` as the model.

**Order of work (`AG-QA-002`), stated plainly.** I read `plan.md`, `criteria.md`, `rfc.md` §5, `trace.md` and `change-log.md` first, then `change-INC-02.md`, `test-INC-02.md` (with the scripts of its appendix) and the Handoffs of CW-6 and CW-7, then wrote my own scripts from the plan entries and the criteria, and ran them. I did not run the scripts of CW-6 or CW-7. Where I read their scripts before writing mine I changed the reading when the criteria text asks for it: `dwcheck.py` tests "a rule ID" with a pattern that accepts a phase ID (`FW-REV-ACCEPT`), while [criteria.md](criteria.md) "Terms" excludes it; mine uses the Terms definition (this is the source of `F-QA-07`). Counts that differ from CW-7's are stated; counts that agree are not an agreement of procedure (`AG-COMMON-412`).

**Base of `DW-02-9`.** The update merge `478cf54` brought the integration line (`611a276`) into the change line, so `git merge-base HEAD feat/FT-001-m0-paper-prototype` is now `611a276`, not `f59315d`. I judge the increment's own files, with both bases stated (E5).

### Entry check

| Criterion | Result | Evidence |
|---|---|---|
| `INC-02` is `in-review` | met: the status row of [plan.md](plan.md) §3 at `478cf54` reads `in-review` | E5 (`plan.md` diff) |
| `ART-TEST` names the head revision and reports every check passed | **met in substance, not to the letter**: `test-INC-02.md` says "None yet" for the head and names the blob IDs of `change-log.md` and `plan.md`; they equal the blobs at `478cf54` (`git hash-object` and `git ls-tree`, E0). It reports the checks passed and I ran them again (E4). Same as `F-QA-04` of `INC-01` (open) | E0, E4 |
| A build of the head revision runs in a designated environment | no environment is designated and there is no build (records only, [rfc.md](rfc.md) §7.1). The object verified is the clean worktree at `478cf54`; `AG-QA-202` does not apply, I ran every check | E0 |
| QA holds the claim and did not author the change set | met | header |
| The change line contains the head of the integration line | met when checked: `611a276` is the merge base and the head of `feat/FT-001-m0-paper-prototype` (`git branch -v`, E0). The integration line will move again (the three reviews append, the harness appends rows after integration); `FW-REV-002` then applies | E0 |

## Verification steps (written from the artifacts)

| Step | Serves | Command or observation |
|---|---|---|
| V-1 | `DW-02-1` | Header table of `change-log.md`: six fields of `C-1` present and non-empty, the Artifact cell reads `Draft v3 change log`, the Cutoff row (E1) |
| V-2 | `DW-02-2`, `SC-F-13` | `ls docs/workflows docs/agents docs/prd.md`: parse the 20 output lines into 16 files; one `###` subsection per file; each has the change table header or `No change:` with a reason (E1) |
| V-3 | `DW-02-3` | Disposition IDs against the friction IDs `F-01` to the cutoff `F-150`: equal as sets and in order; kinds; friction IDs after the cutoff (E1) |
| V-4 | `DW-02-4` | Per change row: 6 cells; at least one **rule ID as [criteria.md](criteria.md) "Terms" defines it** (a phase ID with no final number is not one); at least one `F-nn` or `BG-001 D-06 PA-n` source; `CL` IDs distinct; every rule ID cited exists as a token in `docs/`; every adopted friction ID is cited and no other (E1) |
| V-5 | `DW-02-5`, `SC-F-12` | Statement of `D-17`: the adopted part, IDs without ranges, against the options of `Q-12`, the disposition table and the `Sources` cells; every `Adopted by` cell; order of `Q-12` and `D-17` (E2) |
| V-6 | `DW-02-6`, `SC-F-22`, `SC-F-23` | `Q-13`: one `Recommendation` row, value read longest phrase first, "recommend", the three file names, journal order against `D-18`; `D-18` values and `CL` IDs against the log and the tiers (E2) |
| V-7 | `DW-02-7` | Scripts written from the texts of `SC-F-06`, `SC-F-04`, `SC-F-08`, `SC-F-05`, `SC-F-19`, `SC-F-26`, `SC-F-15`, `SC-F-17` (E3) |
| V-8 | `DW-02-8` | The commands of `SC-F-14`, `SC-N-01`, `SC-N-02` as written; the suite under `sh` (E4) |
| V-9 | `DW-02-9` | `git diff --name-only <base> HEAD` with both bases; the `plan.md` hunk; `trace.md` unchanged by the change set (E5) |
| V-10 | `AG-QA-005` | Make V-3, V-2, V-4, V-5 fail on damaged copies of the tree (E6) |
| V-11 | the readings that `test-INC-02.md` asks QA to confirm | The 138 IDs of `D-17` (E2), the semicolon reading of `SC-F-04` (E3), the base of `DW-02-9` (E5) |
| V-12 | the criteria verified at acceptance | `SC-F-01` to `SC-F-03`, `SC-F-10`, `SC-F-21`, `SC-N-03`, `SC-N-04`, `SC-N-05` and the re-checked rows (E7 to E11) |

## Findings

One finding of severity `major`, five of severity `note`. No `blocker`. IDs continue the item's sequence (`F-QA-01` to `F-QA-06` belong to the `INC-01` reports).

### `F-QA-07`

| Field | Value |
|---|---|
| Severity | `major` (a done-when entry not met, §2.14) |
| Location | [change-log.md](change-log.md), "Areas", the `Requirement IDs` cell of `CL-19` (docs/workflows/feature-workflow.md) and of `CL-49` (docs/agents/code-reviewer.md); `478cf54` |
| Related criterion | `DW-02-4` of [plan.md](plan.md); `C-1` of [rfc.md](rfc.md) §5; `SC-F-12` (not affected, see below) |
| Status | `open` |

**Observed.** `DW-02-4` says "Every change row has at least one rule ID". `C-1` says "at least one rule ID as [criteria.md](criteria.md) defines it", and the Terms paragraph of `criteria.md` defines a rule ID as a prefix, capital-letter groups and a final number, and says "A phase ID with no final number (`FW-REF-CRITERIA`) ... [is] not [a] rule ID". Two of the 63 rows cite only phase IDs: `CL-19` cites `FW-REV-ACCEPT` and `FW-REF-PLAN`; `CL-49` cites `FW-REV-CODE`. The other 61 rows each cite at least one numbered rule ID, all of which exist in `docs/` (E1, S4). `test-INC-02.md` reports `DW-02-4` as met: its script matches `(BC|FW|BW|AG|PRD)-[A-Z0-9-]*[0-9A-Z]`, which accepts a phase ID, and the reading is not among the readings the report lists for QA. A negative check shows the strict pattern fails on exactly these two rows, and a row emptied of its source or of its rule ID is caught (E6).

**Why it matters.** A phase ID points at a whole phase, not at the requirement that changes; `FT-002` reads the cell to know which rule to edit (`C-1`, Error cases: "A change with no rule ID"). The fix is two cells.

**Required action.** Either (a) name a numbered rule ID in the `Requirement IDs` cell of `CL-19` (a numbered criterion of `FW-REV-ACCEPT` or of `FW-REF-PLAN`, the two phases the cell names) and of `CL-49` (a numbered criterion of `FW-REV-CODE` or a numbered rule of `code-reviewer.md`); the Code writer chooses the ID, the other cells and the adoption as proposed by `D-17` are unchanged; the Code writer writes it and QA runs `DW-02-4`, `DW-02-1` to `DW-02-3` and `DW-02-9` again on the delta in round 2; or (b) the owner records that a phase ID counts as a rule ID for `DW-02-4` (a Decision under `D-14`'s pattern, and the Terms of `criteria.md` stay as they are). `SC-F-12` passes either way: its pass condition names "a requirement ID (`BC-*`, `FW-*`, ...)" and `FW-REV-ACCEPT` is an `FW-*` ID; `F-113` and `F-93` are each cited by one change with that ID.

### `F-QA-08`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | [friction-log.md](friction-log.md), rows `F-01` to `F-25` (no session in `Where`) and 31 rows with no numbered rule ID in `Where`; `478cf54` |
| Related criterion | `SC-F-05` (met on its pass condition), convention of `C-3` |
| Status | `open` (no action required in this increment) |

**Observed.** The convention of `C-3` says `Where` cites a rule ID and the session as `(PM-3)`. 25 rows name no session, 31 cite no numbered rule ID (4 rows neither); the rows `F-151` to `F-155` all meet it (E3, DW-01-2). This agrees with CW-7's count. It is not a done-when entry (`DW-01-1` to `DW-01-7` do not read it) and not a pass condition of `SC-F-05` (four columns non-empty), so it is not a failure; CW-7 left the cells unchanged because correcting them needs a judgement. **Required action:** none. The owner can decide at acceptance whether `SC-F-05` "(phase and requirement or rule ID)" is read as the pass condition (met) or as the sentence of the Statement. The 18 `Cost` cells reading `not known: none yet` keep `F-QA-05` of `INC-01` open (E3).

### `F-QA-09`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | Files under `items/FT-001/` and `items/BG-001/` named in the evidence cell of `SC-N-03` in [trace.md](trace.md); `478cf54` |
| Related criterion | `SC-N-03` (`should`, verified at `acceptance`) |
| Status | `open` (for acceptance) |

**Observed.** The three files of `INC-02` (`change-log.md`, `change-INC-02.md`, `test-INC-02.md`) carry the six header fields. Of the 24 `.md` files that `SC-N-03` covers (all except `item.md`, `journal.md`, `friction-log.md`, `metrics.md`), **8 fail the literal check** of 6 of 6 field labels `Artifact`, `Item`, `Version`, `Status`, `Author`, `Date` in the header table: `FT-001` `review-INC-01-code-r1.md`, `review-INC-01-security-r1.md`; `BG-001` `accept.md`, `change-INC-01.md`, `review-INC-01-code-r1.md`, `review-INC-01-qa-r1.md`, `review-INC-01-security-r1.md`, `test-INC-01.md` (E9; the missing labels are listed per file there). None of them is changed by `INC-02`, and an issued report is immutable (`FW-ART-004`). **Required action:** none in this increment. As it stands the row cannot be `met` at acceptance; being `should`, it is presented at `G-RELEASE` as a proposed waiver (`A-20`), or the owner amends the criterion or the files by a Decision.

### `F-QA-10`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | [metrics.md](metrics.md), "Rework rounds", the row of `FT-001` for `LB-07`, cell "Counted entry"; [test-INC-02.md](test-INC-02.md) |
| Related criterion | `SC-F-17`, `DW-01-7` |
| Status | `open` (no action required) |

**Observed.** `F-QA-06` (round 2 of `INC-01`) asked that the records re-check of `INC-02` (scope entry (3)) make that cell say `D-09` and keep the Handoffs of PM-5 and AR-1 as the source of the round, not as counted entries. The cell is unchanged and `test-INC-02.md` does not mention the finding. Nothing fails: the row cites `D-09`, which exists, and the count is 1 against 1 (E3, DW-01-7). **Required action:** none; the note stays open with `F-QA-06`.

### `F-QA-11`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | [item.md](item.md) cells `increments`, `artifact index`, `open gate` on the integration line at `611a276` |
| Related criterion | none (harness record, not in the change set) |
| Status | `open` (for the harness) |

**Observed.** On the integration line `item.md` still reads `INC-02` as `planned, may start` and `ART-CRITERIA` as version 4, while [plan.md](plan.md) §3 on the change line says `in-review` and `criteria.md` is version 6. These cells are the harness's (`BC-ENF-002`) and are outside the change set. **Required action:** none for this report; the harness updates them at integration. Logged because the status of an increment is held in two places (`plan.md` and `item.md`).

### `F-QA-12`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | [test-INC-02.md](test-INC-02.md) "Behaviours not automatically testable" |
| Related criterion | `SC-F-12`, `SC-F-04`, `DW-02-9` |
| Status | `resolved` (the three readings are confirmed below) |

**Observed.** `test-INC-02.md` asks QA to confirm three readings. (1) The 138 IDs of `D-17` (135 friction IDs and 3 `BG-001 D-06 PA-n`), cut at "The 13 entries", with `F-70` and `F-125` as denied, not adopted: confirmed. A script that took every ID of the Statement counts 140; the text after the cut names the two entries `not adopted`, and the disposition table and `Q-12` option 1 agree with the cut (E2). (2) The semicolon reading of `SC-F-04`: 0 unmatched under both readings (E3). (3) The base of `DW-02-9`: with the merge base as the entry says, 4 files, all allowed; with `f59315d` the list also shows `friction-log.md`, `item.md`, `journal.md`, `metrics.md`, which the merge brought (E5); the reading of the merge base is the one `D-14` and `F-108` name. **Required action:** none.

## Kind section: `qa`

### Build and environment verified

The tree of `feat/FT-001-inc-02` at `478cf54`, read in the worktree (clean). Local macOS, git, `/bin/sh` of the system (the suite), `python3 -I` for read-only parsing, `awk` and `grep` of the system. Linux `sh` not verified. No designated verification environment exists. I wrote only the files named in the run protocol; the scripts and the damaged copies of the negative checks are in the scratchpad, outside the repository.

### Done-when entries of `INC-02`

| # | Entry | Result | Evidence (method, location, revision, date, role) |
|---|---|---|---|
| `DW-02-1` | `change-log.md` has the six header fields of `C-1` and states its cutoff | **`met`** | Header rows `Artifact` (`Draft v3 change log`), `Item` (`FT-001`), `Version` (2), `Status` (`ready`, cites `D-17` and `D-18`), `Author` (CW-6, CW-7), `Date`, all non-empty, plus `Cutoff`: `F-01` to `F-150` at `f59315d`, entries after it go to the input of `FT-002`. `inspection` by script; E1; `478cf54`; 2026-12-04; QA-12 |
| `DW-02-2` | Each of the 16 files that `ls` lists has a subsection with a change table or `No change: <reason>` | **`met`** | `ls` prints 20 lines: the file operand, two directory headings, two blank lines, 16 files. 16 subsections, 0 missing, 0 extra; 11 with the table header, 5 with `No change:` and a reason (`research-workflow.md`, `designer.md`, `doc-writer.md`, `research-notes.md`, `reuse-audit.md`). `command`, then `inspection` by script; E1; `478cf54`; 2026-12-04; QA-12 |
| `DW-02-3` | Exactly one disposition row per friction ID from `F-01` to the cutoff | **`met`** | 150 rows, 150 unique, equal as a set and in order to `F-01` to `F-150` and to the friction IDs of `friction-log.md` up to `F-150`; 135 `adopted`, 13 `no specification change`, 2 `not adopted`. The friction log holds 155 rows; `F-151` to `F-155` are after the cutoff, which the header states. `inspection` by script; E1; `478cf54`; 2026-12-04; QA-12 |
| `DW-02-4` | Every change row has at least one rule ID and one source; no `CL` ID repeats | **`not-met`** (`F-QA-07`) | 63 rows, 6 cells each, 63 distinct `CL` IDs (`CL-01` to `CL-63`, none repeated); every row has a source (`F-nn` or `BG-001 D-06 PA-n`); the 135 friction IDs cited equal the 135 `adopted` rows, `PA-2` to `PA-4` each once (`CL-59` to `CL-61`). **Rule IDs:** 61 rows cite at least one numbered rule ID (126 distinct, all found as tokens in `docs/`); `CL-19` (`FW-REV-ACCEPT`, `FW-REF-PLAN`) and `CL-49` (`FW-REV-CODE`) cite only phase IDs, which the Terms of `criteria.md` exclude. 12 backticked tokens of other rows are phase or gate IDs beside a numbered ID (not a failure). `inspection` by script with a negative check; E1, E6; `478cf54`; 2026-12-04; QA-12 |
| `DW-02-5` | The adoption Decision exists; every ID it adopts appears in a change row; every `Adopted by` cell names it | **`met`** | `D-17` (kind `other`, decided by David Terranova by name, cites `Q-12`) lists 138 IDs without a range: 135 friction IDs and `BG-001 D-06 PA-2`, `PA-3`, `PA-4`; the list equals option 1 of `Q-12` (138, same order) and the 135 `adopted` dispositions; `F-70` and `F-125` are not in it. 0 adopted IDs absent from the `Sources` of every change row. 63 of 63 `Adopted by` cells read `D-17`; no cell reads `proposed`. `Q-12` comes before `D-17` in journal order. Against `81de8b4` the 63 rows differ only in the `Adopted by` cell, and the disposition section and the other lines of "Areas" are identical. `inspection` by script with two negative checks; E2, E6; `478cf54`; 2026-12-04; QA-12 |
| `DW-02-6` | The verdict Question exists with a `Recommendation` row holding exactly one of the three values and citing the three files | **`met`** | `Q-13` has one `Recommendation` row: "I recommend `go with changes`: ..." (17 `CL` IDs); the match, longest phrase first, finds `go with changes` once and neither `go` nor `no-go`; it contains "recommend"; it names `friction-log.md`, `change-log.md` and `metrics.md` in the row itself. `Q-13` comes before `D-18`. `inspection` by script; E2; `478cf54`; 2026-12-04; QA-12 |
| `DW-02-7` | `DW-01-1` to `DW-01-7` hold at the head | **`met`** | Run in full with new scripts on `478cf54` (the journals equal those of the integration line, `cmp` prints nothing). `DW-01-1`: 0 rule IDs missing from `Where`, of 38 (Reason begins `interruption`, plus the Questions with a trigger word) and of 50 (Reason contains it) (these equal CW-7's counts); `DW-01-2`: the awk prints nothing, 155 rows, 0 empty or dash cells; `DW-01-3`: 29 sessions, 15 in scope (23 with a semicolon also splitting), 0 unmatched; `DW-01-4`: `FT-001` `Q-07` named in `F-130`; `DW-01-5`: `Phases` begins with an item ID on 29 of 29 rows, a cause on 15 of 15 rows in scope, 7 headings carry "manual", the 14 cells hold; `DW-01-6`: 1.5 h and 0.5 h, day totals equal row sums, 2.0 h cumulative, 8 h per day stated; `DW-01-7`: `LB-07` 1 counted entry (`D-09`), 1 round: equal; denials of `LB-12`, `LB-13`, `LB-34` not counted; 0 differences, 0 unsupported rows (6 rows). `inspection` by script; E3; `478cf54`; 2026-12-04; QA-12 |
| `DW-02-8` | As `DW-01-8`: the commands of `SC-F-14`, `SC-N-01`, `SC-N-02` print nothing; the suite exits 0 | **`met`** | `SC-F-14` prints nothing on the integration line and on `HEAD`; the two greps print nothing, exit status 1; the suite exits 0 with the two `PASS` lines. `command`; E4; `478cf54`; 2026-12-04; QA-12 |
| `DW-02-9` | `git diff --name-only <base> HEAD` lists only the allowed files | **`met`** | `<base>` = `git merge-base HEAD feat/FT-001-m0-paper-prototype` = `611a276`: `change-INC-02.md`, `change-log.md`, `plan.md`, `test-INC-02.md`; `plan.md` differs in one line, the status row of `INC-02` (`planned` to `in-review`); `trace.md` is not in the list. `metrics.md` and `friction-log.md` are allowed and unchanged; `docs`, `checks`, `PROJECT-CONTEXT.md`, `items/BG-001` have no difference. With `f59315d` as base the list also holds `friction-log.md`, `item.md`, `journal.md`, `metrics.md` from the merge: not read as failures (see `F-QA-12`). `command`; E5; `478cf54`; 2026-12-04; QA-12 |

### Criteria verified at this increment

| Criterion | Result | Evidence |
|---|---|---|
| `SC-F-12` The adopted changes are listed with their requirement IDs (`must`) | **`met`** | Every friction ID that `D-17` adopts (135) appears in the `Sources` of at least one change row, and each of those rows has at least one `FW-*`, `BW-*`, `AG-*`, `BC-*` or `PRD-*` ID in the literal sense of the pass condition: 0 adopted entries missing. `CL-19` and `CL-49` meet it through `FW-REV-ACCEPT` and `FW-REV-CODE` (an `FW-*` ID); they do not meet the stricter `DW-02-4` (`F-QA-07`). `inspection` by script; E1, E2; `478cf54`; 2026-12-04; QA-12 |
| `SC-F-13` Each specification area has a change or "no change" with a reason (`must`) | **`met`** | The command lists 16 files; each appears in the log with a change table (11) or `No change:` and a reason (5): 0 files missing. `command` and `inspection`; E1; `478cf54`; 2026-12-04; QA-12 |

### Criteria delivered or constrained by `INC-02` and verified at acceptance

Result `deferred-to-acceptance` (`FW-REV-QA-003`, `AG-QA-105`); preliminary evidence in [trace.md](trace.md), Status `pending`. Run at this revision: `SC-F-01` to `SC-F-07`, `SC-F-10`, `SC-F-14`, `SC-F-15`, `SC-F-17` to `SC-F-19`, `SC-F-21` to `SC-F-23`, `SC-F-25`, `SC-F-26`, `SC-N-01` to `SC-N-05` (E3, E4, E7 to E11). Results other than "holds": `SC-N-03` has 8 of 24 files failing the literal check (`F-QA-09`); `SC-F-03` re-checked partly (the artifact-version point of the earlier gate Decisions not re-run); `SC-F-01` not run on the exit-criteria lists of Handoffs other than CW-7's. `SC-F-15` holds at 2.0 h of 36 h and is a lower bound: the owner time after the `G-PLAN` answer is not yet recorded (`P-4`, the harness's append).

### Regression scenarios run (`AG-QA-006`)

Only `SC-F-09` is `met` in `ART-TRACE` before this round (set by `INC-01`); `INC-02` changes none of its files (`items/BG-001/item.md` and `items/FT-001/item.md` are identical to the integration line, E5), and the command of `SC-F-09` was not re-run. Adjacent: `docs`, `checks`, `PROJECT-CONTEXT.md` and `items/BG-001` have no difference from the merge base; the suite exits 0; the journals of the change line and of the integration line are equal; `SC-N-04` holds on both journals (E10).

### Negative and boundary checks (`AG-QA-005`)

Damaged copies of the tree at `478cf54`, each run through the scripts of E1 and E2 (E6): a deleted disposition row (`DW-02-3` prints `missing: F-77`); a renamed subsection heading (`DW-02-2` prints a missing and an extra file); a repeated `CL` ID (`DW-02-4` prints the duplicate and 62 distinct); a row with its source replaced by `none` (`DW-02-4` prints "no source"); one `Adopted by` cell set to `proposed` (`DW-02-5` prints 62 and 1); an extra adopted ID added to the `D-17` Statement (`DW-02-5` prints the ID as absent and the lists unequal). The strict rule-ID pattern prints exactly `CL-19` and `CL-49` on the real tree. Boundaries named by the pass conditions: the `ls` output of 20 lines against 16 files (read in the check); the 140 IDs of the whole `D-17` Statement against its 138 adopted ones (`F-QA-12`); `D-18` names `CL-44` twice, so the list of `CL` IDs is read as a set (18).

## Assessment

- **Risk: low.** Records only, reversible by a revert; no file outside `items/FT-001/` differs from the merge base (E5), and the three files of the change set are the log and its two records.
- **Confidence in the verdict: high** for `DW-02-1` to `DW-02-3`, `DW-02-5` to `DW-02-9` (new scripts, negative checks, agreeing counts with CW-7's where they overlap); high that `DW-02-4` is not met on the definition the plan and `C-1` name, medium on whether the owner reads "rule ID" more loosely, which is why option (b) of `F-QA-07` exists.
- **Not verified here:** that the 13 `no specification change` and 2 `not adopted` dispositions are the right calls, that the tiers of "Priority for `M2`" (including `CL-44`) are the right ones, and the content of each of the 63 changes against the text of `docs/` (CW-7 also did not; I read the friction entries cited by a sample of rows and found them consistent, but this is not a verification, `AG-QA-001`); Linux `sh`.
- **Where a human should look first:** `F-QA-07` (a two-cell correction, or a one-line reading by the owner); then `F-QA-09` (`SC-N-03` as written will fail at acceptance on files this increment does not touch); then the owner's reading of `F-QA-08` for `SC-F-05`.

## Verdict

**`changes-requested`** for revision `478cf54` (`FW-REV-QA-003`): `DW-02-4` is `not-met` (`F-QA-07`, severity `major`, `open`). `DW-02-1` to `DW-02-3` and `DW-02-5` to `DW-02-9` are `met`; `SC-F-12` and `SC-F-13` are `met`; the criteria verified at `acceptance` are `deferred-to-acceptance` with the exceptions of `F-QA-09`. Round 2 runs `DW-02-4` and `DW-02-1` to `DW-02-3`, `DW-02-9` on the delta, and the rest by equal blob IDs.

Exit criteria of `FW-REV-QA`: `FW-REV-QA-001` met (every section of §2.14: Header, Scope reviewed, Findings, Kind section `qa`, Assessment, Verdict); `FW-REV-QA-002` met (every done-when entry and both `INC-02` criteria have a result with evidence obtained on the tree of `478cf54`); `FW-REV-QA-003` **not met** (the verdict is `changes-requested`: one `major` finding is `open`); `FW-REV-QA-004` not applicable (not user-facing); `FW-REV-QA-005` met ([trace.md](trace.md): Evidence and Status of the 25 rows of `INC-02`, `SC-F-12` and `SC-F-13` set to `met`, the others `pending` with preliminary evidence).

---

## Appendix: commands, scripts and key output (`AG-QA-004`)

All run from the worktree root `/private/tmp/claude-501/-Users-davidterranova-Documents-development-personnal-ai-harness/7fe29aaf-66a8-4cd7-a86f-ff424689d351/scratchpad/wt-FT-001-inc-02` at `478cf54` on 2026-12-04, as `python3 -I <script> <root>`. Scripts, written by QA-12, in `.../scratchpad/qa12/`: `lib.py` (parsers), `q1_4.py` (`DW-02-1` to `DW-02-4`), `q5_6.py` (`DW-02-5`, `DW-02-6`, tiers; second argument the journal), `q7.py` (`DW-02-7`), `q_f01_03.py` (`SC-F-01`, `SC-F-03`), `q_n03_n05.py` (`SC-N-03`, `SC-N-05`); damaged copies in `.../scratchpad/qa12/neg/n1` to `n6`; their output in `out_*.txt` of the same folder. The scratchpad may be cleared by a reboot; the key output is quoted here.

**E0 Revision and blobs.** `git rev-parse HEAD` prints `478cf54b580962eaa9afd299b0e9e4f8a6a9cef9`; `git status --short` prints nothing. `git hash-object items/FT-001/change-log.md items/FT-001/plan.md` prints `c0c9b919c53ee191f0f7946a991e24c98d3fa455` and `c66f8948e2478a51633644f3d685e2ac41a298e4`, equal to `git ls-tree HEAD` and to the IDs of `test-INC-02.md`. `git merge-base HEAD feat/FT-001-m0-paper-prototype` prints `611a27614f40838e55393c7b4e74b5d3ecce4a1f`, the head of the integration line. `cmp` of `items/FT-001/journal.md` in the worktree and in the main checkout prints nothing (1509 lines each); the main checkout `git status --short` prints nothing.

**E1 `DW-02-1` to `DW-02-4`** (`q1_4.py`):

```
S1 header rows: ['Artifact', 'Item', 'Version', 'Status', 'Author', 'Date', 'Cutoff']
S1 six fields of C-1 present and non-empty: True   | Artifact is "Draft v3 change log": True | Status begins `ready`: True
S2 ls output lines: 20 | files: 16
S2 subsections: 16 | missing: [] | extra: []
S2 kinds: Counter({'table': 11, 'nochange': 5})
S3 disposition rows: 150 unique: 150 | friction rows total: 155 up to cutoff: 150
S3 sets equal: True | order equal: True | missing: [] | extra: []   | friction IDs after cutoff: F-151..F-155
S3 disposition kinds: adopted 135, no specification change 13, not adopted 2
S4 change rows: 63 | cells per row: {6: 63} | distinct CL: 63 | duplicates: [] | contiguous 01..63: True
S4 rows without rule ID or source: [('`CL-19`', 'no rule ID'), ('`CL-49`', 'no rule ID')]
S4 distinct rule IDs cited: 126 | not found as token in docs/: []
S4 backticked tokens in Requirement cell that are not rule IDs: 12 (FW-INPUT, FW-REF-PLAN, FW-REV-ACCEPT, FW-PROG-IMPL, D-AMEND-SCOPE, G-INTEGRATE, BW-REF, BW-REF-RCA, FW-REV-CODE, FW-TODO)
S4 adopted rows: 135 | cited by changes: 135 | equal: True
S4 prevention actions in Sources: {'2': 1, '3': 1, '4': 1} | Adopted by: {'`D-17`': 63}
S4 Applied by: spec rows `FT-002` 58; docs/prd.md rows: `FT-002 (BG-001 D-06)` 3 (CL-59 to CL-61), `outside FT-002 (OS-06)` 2 (CL-62, CL-63)
S3c adopted rows with no CL, or CL not citing the F back: 0
```

The two cells: `CL-19` Requirement IDs `FW-REV-ACCEPT`, `FW-REF-PLAN`; `CL-49` `FW-REV-CODE`.

**E2 `DW-02-5`, `DW-02-6`** (`q5_6.py` on the worktree journal; the journals are equal):

```
J entries order idx: Q-12 [56] Q-13 [57] D-17 [59] D-18 [60]
S5 Statement IDs total (all text): 140 | in adopted part: 138 (friction 135 , PA 3 ) | duplicates: []
S5 ranges in Statement: []   | denied in text after adopted part: ['F-70', 'F-125']
S5 Q-12 option 1 list: 138 | equals D-17 adopted list: True
S5 disposition adopted: 135 | equals D-17 friction IDs: True | diff: []   | not adopted: F-125, F-70, none in the D-17 list
S5 IDs adopted by D-17 absent from every change row Sources: []
S5 Adopted by cells: {'`D-17`': 63} | all name D-17: True | "proposed" left: []
S6 backticked values in Recommendation row: ['go with changes'] | longest-first match: [('go with changes', 1)] | contains "recommend": True
S6 cites files in the row itself: friction-log.md, change-log.md, metrics.md: True
S6 Question precedes Decision: True | CL IDs in Recommendation: 17 | D-18 distinct CL IDs: 18 (CL-44 named twice)
S6 each D-18 CL is a change row adopted by D-17: True | D-18 minus Recommendation: [CL-44] | Recommendation minus D-18: []
S6 tiers: Blocks `M2` 18, Before `M3` 35, Nice to have 10 | total 63 distinct 63 covers CL-01..CL-63: True
S6 Blocks tier == D-18 list: True
```

Against `81de8b4` (`git show 81de8b4:items/FT-001/change-log.md`): 63 rows equal except the `Adopted by` cell (`proposed` in version 1); the disposition section identical; the non-row lines of "Areas" identical.

**E3 `DW-02-7` and the re-checked criteria** (`q7.py`):

```
DW-01-1  Reason begins interruption: 6 Handoffs, 35 distinct rule IDs in Known issues, missing from Where: []
         Reason contains interruption: 7 Handoffs, 47 IDs, missing: []  | Questions with a trigger word: 1 (5 IDs), missing: []
         union with the Question branch: 38 (strict) and 50 (broad), missing: []
DW-01-2  friction rows: 155; cell count != 6: []; empty or dash cells: []; IDs unique and contiguous F-01..F-155
         awk -F'\|' '/^\| .F-/{if(NF-2!=6) print $2}' items/FT-001/friction-log.md prints nothing
DW-01-3  comma reading: 29 sessions, 15 in scope, unmatched []   | comma+semicolon reading: 23 in scope, unmatched []
DW-01-4  Questions citing FW-RES-005: [FT-001 Q-07] | named in friction entries citing FW-RES-005: ['F-130']
DW-01-5  Phases begins with FT-001 or BG-001: 29 of 29 (17 + 12) | non-exit rows (comma): 15, without cause: [] | headings with "manual": 7 of 7
         SC-F-26: 6 interruption Handoffs, failures [] | touchpoints 11 rows (4 name BG-001) | rework rows FT-001 5, BG-001 1
         elapsed rows FT-001 4, BG-001 8 | owner time rows FT-001 3, BG-001 4, both 2 | cost sentence 1 time, tokens on all rows
         (comma+semicolon reading: 23 rows, 7 without a cause word: PM-4, CW-5, CW-4, AR-2, QA-8, PM-6, CW-3; the Conventions paragraph of metrics.md says a semicolon is not a stop)
DW-01-6  2026-12-03 rows 0.25+1.0+0.25 = 1.5 (total 1.5); 2026-12-04 rows 0.3+0.05+0.075+0.075 = 0.5 (total 0.5)
         cumulative 2.0 h, 8 h per working day stated, 2.0/8 = 0.25 day = 5.6 % of 4.5 days
DW-01-7  entries naming an LB ID in Transition (Handoffs) or Statement/Transition (Decisions): FT-001 AR-1 Handoff (LB-07, "is proposed", not counted),
         D-09 (LB-07, "LB-07 to FW-REF-CRITERIA", counted), CR-2 Handoff (LB-12, "No LB-12"); BG-001 CR-1 (LB-12), QA-6 (LB-13), QA-9 (LB-34): denials, not counted.
         counted FT-001 LB-07: 1 = 1 round in the table; BG-001: 0 = 0. Rows: 5 + 1, each names an LB ID or none and cites an existing Decision ID or Handoff heading
SC-F-07  6 interruption Handoffs; each Reason names a Q-nn or RQ-nn whose heading exists in its journal (CW-6: Q-12, Q-13): 0 failures
Conventions of C-3 on friction rows (F-QA-08): no session in Where 25 rows (F-01 to F-25); no numbered rule ID 31; neither 4; F-151..F-155 meet both; Cost "not known: none yet" 18 rows
```

**E4 `DW-02-8` and constraints** (commands as written):

```
git diff --stat a426821 feat/FT-001-m0-paper-prototype -- docs/workflows docs/agents     (no output, exit 0)
git diff --stat a426821 HEAD -- docs/workflows docs/agents                                (no output, exit 0)
grep -rnE -e '-----BEGIN [A-Z ]*PRIVATE KEY' -e 'AKIA[0-9A-Z]{16}' -e 'gh[pousr]_[A-Za-z0-9]{36,}' -e 'xox[abprs]-[A-Za-z0-9-]{10,}' -e 'sk-[A-Za-z0-9]{20,}' -e '[a-z]+://[^/ :@]+:[^/ @]+@' items PROJECT-CONTEXT.md   (no output, exit 1)
grep -rnEi '[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}' items PROJECT-CONTEXT.md             (no output, exit 1)
git branch --list --contains 1172124 main      (no output, exit 0); preconditions: main exists, 1172124 is the first commit of items; control: --contains a426821 prints "main"
for c in checks/*.sh; do sh "$c" || exit 1; done
  PASS (i): PRD-LRN-03 does not say the evaluation set starts with the M5 pilot items
  PASS (iii): the M0 row names both M0 items and keeps them as the first reference items
  suite exit 0
```

(The commands of `SC-N-01` and `SC-N-02` were run before this report was written; the report itself contains none of the patterns.)

**E5 `DW-02-9`:**

```
git diff --name-only 611a276 HEAD:   items/FT-001/change-INC-02.md, change-log.md, plan.md, test-INC-02.md
git diff --numstat 611a276 HEAD:     53/0, 326/0, 1/1, 312/0
git diff -U0 611a276 HEAD -- items/FT-001/plan.md:  one hunk, line 71, the status row of INC-02 (planned -> in-review)
git diff --stat 611a276 HEAD -- items/FT-001/trace.md docs checks PROJECT-CONTEXT.md items/BG-001:  no output
git diff --name-only f59315d HEAD:   the four files above plus friction-log.md, item.md, journal.md, metrics.md (brought by the merges)
git diff --name-only 611a276 478cf54 -- ... :  the update merge 478cf54 itself changed item.md and journal.md against its first parent 45976a6 (42 lines), not against 611a276
```

**E6 Negative checks** (copies of `git archive 478cf54` in `.../qa12/neg/`): `n1` row `F-77` deleted: `S3 disposition rows: 149 ... sets equal: False | missing: ['F-77']`; `n2` heading `docs/agents/qa.md` renamed: `missing: ['docs/agents/qa.md'] | extra: ['docs/agents/qa-x.md']`; `n3` `CL-05` renamed `CL-04`: `distinct CL: 62 | duplicates: ['CL-04']`; `n4` `CL-02` source set to `none`: `('CL-02', 'no source')` added to the two rows of the base; `n5` one `Adopted by` cell `proposed`: `Counter({'D-17': 62, 'proposed': 1}) | all name D-17: False`; `n6` `F-70` added to the `D-17` adopted list: `equals D-17 adopted list: False | absent from every change row Sources: ['F-70']`. The base copy gives the two rows of `F-QA-07`.

**E7 `SC-F-01` to `SC-F-03`** (`q_f01_03.py`, git history of `item.md`):

```
SC-F-01  Handoff entries 32 (both journals), empty or missing checklist field: []
         claim holders over the history of item.md: FT-001 AR-1, AR-2, CW-5, CW-6, CW-7, PM-1 to PM-6; BG-001 CW-1 to CW-4, QA-1, QA-3, QA-6, QA-8, QA-9
         without a Handoff naming them in Role and instance: []   | holders without a sessions row: CW-7 (the harness appends it after integration)
         CW-7 Handoff holds FW-PROG-IMPL-001..009 and FW-PROG-TEST-001..008: absent []
SC-F-02  column history of item.md by commit: FT-001 TODO (at 1172124) > Input > In Refinement > In Progress (3 changes, at 4f49c13, 855b63e, 640cc26);
         BG-001 TODO ... Done (7 changes). Each change is named with from and to column, actor and date by D-01, D-13, D-06 or a Handoff Transition: 0 without. INC-02 changes no column
SC-F-03  answered Requests: 6 (FT-001) + 3 (BG-001), each with quoted words and at least one Decision citing it. Q-12 and Q-13 answered by David Terranova, verbatim, "in the Claude Code conversation", recorded as D-17 and D-18.
         Not re-run: the artifact-version point of the earlier gate Decisions. No G-INTEGRATE Request or Decision of INC-02 exists yet
```

**E8 `SC-F-10`, `SC-F-21`:** `items/BG-001/item.md` `column` **Done** (`FW-DONE`, 2026-12-04), `resolution` **`released`, 2026-12-04** (`D-06`). `items/BG-001/closure.md` has the sections Resolution, Release, Clean-up checklist, Follow-ups, Outcome summary, Type sections of board-core §3.4, each filled. Its Outcome summary, first line: "`BG-001` is a first reference item of the evaluation set ... Its recorded outcome is the resolution `released`, 2026-12-04, `D-06`": the words "reference item" and "evaluation set" and the resolution value, 1 of 1. `git diff --stat 611a276 HEAD -- items/BG-001` prints nothing.

**E9 `SC-N-03`, `SC-N-05`** (`q_n03_n05.py`): 24 files; fields missing, by file: `FT-001/review-INC-01-code-r1.md` (Item, Version, Status, Author); `FT-001/review-INC-01-security-r1.md` (Item, Version, Status, Date); `BG-001/accept.md` (Status, Date); `BG-001/change-INC-01.md` (Item, Version, Status, Date); `BG-001/review-INC-01-code-r1.md` (Item, Version, Status, Author); `BG-001/review-INC-01-qa-r1.md` (Item, Version, Status, Author); `BG-001/review-INC-01-security-r1.md` (Item, Version, Status, Date); `BG-001/test-INC-01.md` (Item, Version, Status, Date). The parser reads the labels in the bold form `**Field**` of the header table, as the 16 other files write them; some of the 8 give the information under other labels ("Item and increment", "Reviewing role and instance"). `change-log.md`, `change-INC-02.md`, `test-INC-02.md`: 6 of 6; this report: 6 of 6. `SC-N-05`: IDs of the kinds `SCN`, `SC`, `IS`, `OS`, `GL`, `NG`, `RK`, `A`, `Q`, `D`, `RQ`, `LS`, `F` cited by `change-log.md` 161, `criteria.md` 86, `product.md` 83 (references with the `BG-001` prefix excluded): 0 without a defining heading or row in `items/FT-001/*.md`; the `FT-001` closure does not exist yet.

**E10 `SC-N-04`:** `git log -p --format= -- items/FT-001/journal.md | grep -E '^-[^-]' | grep -vE -e '^-. Status' -e '^-. Routed to' -e '^-. Answer'` prints nothing (38 removed lines in total); the same for `items/BG-001/journal.md` prints nothing (13 removed lines). `git log -p -m --first-parent --format=` of the `FT-001` journal with the same filter prints nothing. `git diff 611a276 HEAD -- items/FT-001/journal.md` prints nothing.

**E11 `SC-F-14`, `SC-F-25`, `SC-N-01`, `SC-N-02`:** as E4.
