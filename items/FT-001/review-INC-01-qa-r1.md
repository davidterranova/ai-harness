# `ART-REVIEW` FT-001 `INC-01`, kind `qa`, round 1

| | |
|---|---|
| **Artifact** | `ART-REVIEW` (feature workflow §2.14; `FW-REV-QA`) |
| **Item** | `FT-001` |
| **Version** | 1 (round 1; immutable once issued except the status of its findings, `FW-ART-004`) |
| **Status** | `issued` |
| **Author** | QA, manual-run session QA-10, `standard` tier |
| **Date** | 2026-12-04 |
| **Kind** | `qa` |
| **Increment** | `INC-01` ("Records completed to date", [plan.md](plan.md) §1) |
| **Revision verified** | **`dd08e26`** (full `dd08e267116aec0ad247cd8435198c226464632e`), head of `feat/FT-001-inc-01`: CW-5's three commits (`5d9cfe7`, `3aa81c9`, `4b4dddc`), the update merge `bf6a817` of the integration line head `3ad7ecf`, and the harness's record `dd08e26`. The blobs of `friction-log.md` (`828d523`) and `metrics.md` (`5f6f6cb`) are those `ART-CHANGE` names (evidence S0) |
| **Round** | 1 |
| **Reviewing role and instance** | QA, manual-run session **QA-10**. QA-10 authored no part of the change set (`FW-REV-102`). QA-2, QA-4 and QA-7 wrote the Verifiability procedures this review applies; they are other instances and the change set is not theirs |
| **Evidence** | [evidence/inc-01-qa-r1.txt](evidence/inc-01-qa-r1.txt): every command, its full output, and the scripts (appendix). Sections `S0` to `S16` are cited below. It is a `.txt` file so that it stays outside the set of `SC-N-03` |

## Scope reviewed

Full change set of `INC-01` at `dd08e26`: the done-when entries `DW-01-1` to `DW-01-9` ([plan.md](plan.md) §1) and the criterion whose Verified at is `INC-01` (`SC-F-09`), run on the files as stored in the worktree. The other criteria that `INC-01` delivers or constrains (`SC-F-04` to `SC-F-08`, `SC-F-14` to `SC-F-17`, `SC-F-19`, `SC-F-20`, `SC-F-25`, `SC-F-26`, `SC-N-01`, `SC-N-02`, `SC-N-04`) have Verified at `acceptance`: I ran their checks on these files because the done-when entries read the same records, and recorded the results in [trace.md](trace.md) as preliminary evidence with Status `pending` (`FW-TRC-007`); none is set `met`. The two other reviews of round 1 (CR-2, SA-2) are concurrent and not read.

**Order of work (`AG-QA-002`), stated plainly.** I read the artifacts first (`plan.md`, `trace.md`, `criteria.md`, `rfc.md` §5 and §7, the answers to `Q-04`, `Q-07`, `Q-10`, the CW-5 Handoff and the answer to `Q-09`) and `change-INC-01.md` (the reading list names it; I read it before writing the scripts, so its description of the readings was known to me). I wrote the scripts of the evidence appendix from the criteria and the procedures of `Q-04`, `Q-07`, `Q-10`, and ran them, before reading `test-INC-01.md` or any diff. After the first run I read the diff of `friction-log.md` and `metrics.md` only to cross-check the corrected cells (S12, S13); no step was changed by it. The files under test were read in full, which no rule can avoid (they are the data).

### Entry check

| Criterion | Result | Evidence |
|---|---|---|
| `INC-01` is `in-review` | met | [plan.md](plan.md) §3 at `dd08e26` ("`in-review` (harness, 2026-12-04, from the CW-5 exit Handoff)") |
| `ART-TEST` names the head revision and reports every check passed | **met in substance, not to the letter**: `test-INC-01.md` names the revision as "the head of the change line after this record" and gives the blob IDs, which equal those at `dd08e26` (S0); it reports the checks passed, and I ran them again (S8). See `F-QA-04` | S0, S8 |
| A build of the head revision runs in an environment the Project Context designates | **no environment is designated and there is no build** (records only; `rfc.md` §7.1: "no build, mock or preview is needed"). The checkout at `dd08e26` is the object verified; `git rev-parse HEAD` prints `dd08e26` (S0). `AG-QA-202` does not apply: I ran every check, I read no result off the record | S0 |
| QA holds the claim and did not author the change set | met | header |
| The change line contains the head of the integration line | met: `3ad7ecf` is an ancestor of `HEAD`, and equals `feat/FT-001-m0-paper-prototype` (S0) | S0 |

## Verification steps (written from the artifacts)

| Step | Serves | Command or observation |
|---|---|---|
| V-1 | `DW-01-1`, `SC-F-06` | Procedure of `Q-07`: rule IDs of the `Known issues` of every `interruption` Handoff and of the `Context` of every Question whose `Question` or `Context` holds a trigger word, both journals, against the exact tokens of the `Where` column (S1) |
| V-2 | `DW-01-2`, `SC-F-05` | The `awk` of the entry as written; a check of the four columns for empty and "—" cells; duplicate IDs (S2) |
| V-3 | `DW-01-3`, `SC-F-04` | Procedure of `Q-07`: `Outcome` split at commas outside parentheses, match by `interruption` Handoff, Question or friction entry naming `(ID)` with a rule ID; repeated with a semicolon also splitting (S3) |
| V-4 | `DW-01-4`, `SC-F-08` | Questions citing `FW-RES-005` in `Question` or `Context`, against friction entries whose `Where` cites it and whose text names the item and the Question (S4) |
| V-5 | `DW-01-5`, `SC-F-19`, `SC-F-20`, `SC-F-26` | `Phases` begins with the item ID; non-`exit` rows have a cause; headings carry "(manual run)"; the 14 cells of `SC-F-19` by measure and item (S5) |
| V-6 | `DW-01-6`, `SC-F-15` | One row per day and item from 2026-12-03 to the last recorded day, a total per day equal to the sum, hours of a working day (S5, S6) |
| V-7 | `DW-01-7`, `SC-F-17` | `LB` IDs in `Transition` of Handoffs and `Statement` of Decisions, per journal and ID, against the rework table (S7) |
| V-8 | `DW-01-8`, `SC-F-14`, `SC-N-01`, `SC-N-02` | The three commands as written; the suite under `sh` (S8) |
| V-9 | `DW-01-9` | `git diff --name-only <base> HEAD` with the bases of the entry (S9) |
| V-10 | `SC-F-09` | The three-part command and the dates (S10) |
| V-11 | `SC-F-25`, `SC-N-04`, `SC-F-16`, `SC-F-07` | Commands and searches of `Q-07`, `Q-10` (S5, S11, S16) |
| V-12 | `AG-QA-005` | Make each search fail on a damaged copy in a temporary directory (S14) |
| V-13 | `AG-COMMON-606` items left to QA by CW-5 | Where corrections and new entries against their sources (S12); elapsed times against commit times (S13) |

## Findings

Two findings of severity `major`, three of severity `note`. No `blocker`.

### `F-QA-01`

| Field | Value |
|---|---|
| Severity | `major` (a done-when entry not met, §2.14) |
| Location | [plan.md](plan.md) §1 `INC-01`, `DW-01-9`; revision `dd08e26` |
| Related criterion | `DW-01-9` |
| Status | **`resolved`** (round 2, QA-11, 2026-12-04, [review-INC-01-qa-r2.md](review-INC-01-qa-r2.md): `D-14` amended `DW-01-9`, plan version 1.1; the entry run on `dd08e26` is met) |

**Steps.** In the worktree at `dd08e26`: `git diff --name-only $(git merge-base HEAD feat/FT-001-m0-paper-prototype) HEAD`. **Expected** (the entry): "lists only `items/FT-001/metrics.md`, `items/FT-001/friction-log.md` (and the plan's status row)". **Observed:** five files: `change-INC-01.md`, `friction-log.md`, `metrics.md`, `plan.md`, `test-INC-01.md` (S9). With the fork point `640cc26` as base the list also holds `item.md` and `journal.md`, which the update merge `bf6a817` brought in from the integration line (S9); the base the entry names ("the fork point (`git merge-base`)") is the first form. The two extra files are the increment's own `ART-CHANGE` and `ART-TEST`, which `FW-PROG-IMPL-009` and `FW-PROG-TEST-006` require on the change line; the entry cannot name them (CW-5 said so in the answer to `Q-09` (4) (a) and proposed an amendment; the plan's Amendment history, §7, still reads "None"). **Evidence:** [evidence](evidence/inc-01-qa-r1.txt) S9; `dd08e26`. **Required action:** none on the change set. The Architect adds the two files to `DW-01-9` (`AG-ARCH-102`: no scope or contract change; the same for `DW-02-9`), or the owner records a `D-WAIVER` for the entry. I did not read the entry as if the two files were listed: that would be relaxing a pass condition (`FW-REV-QA-102`, `AG-QA-008`).

### `F-QA-02`

| Field | Value |
|---|---|
| Severity | `major` (a done-when entry not met on its literal pass condition, §2.14); the defect may lie in the criterion, not in the records (`AG-QA-204`) |
| Location | `DW-01-7` of [plan.md](plan.md) §1; `SC-F-17` of [criteria.md](criteria.md) §1; the rework table of [metrics.md](metrics.md) (`BG-001` row); revision `dd08e26` |
| Related criterion | `SC-F-17`, `DW-01-7` |
| Status | **`resolved`** (round 2, QA-11, 2026-12-04, [review-INC-01-qa-r2.md](review-INC-01-qa-r2.md): `D-15` amended the pass condition of `SC-F-17`, criteria version 6, `Q-11` answered; `DW-01-7` run on `dd08e26` is met) |

**Steps.** Run the check of `Q-07` (procedure of `SC-F-17`): in each journal count the Handoffs whose `Transition` field and the Decisions whose `Statement` field name an `LB` ID, per ID; compare with the rounds the rework table records for that item and ID (S7). **Expected:** "0 differences, 0 unsupported rows". **Observed:** `FT-001`: `LB-07` 1 entry (the `Transition` of the AR-1 Handoff), 1 round recorded: 0 differences. `BG-001`: `LB-12` (CR-1 Handoff), `LB-13` (QA-6 Handoff), `LB-34` (QA-9 Handoff), 1 entry each, 0 rounds recorded: **3 differences**. Each of the three `Transition` fields names the `LB` ID only to say that no such transition was made (S7, the `grep` of the lines). The unsupported-rows half holds: every row names an `LB` ID or `none` and cites a Decision or Handoff heading that exists. CW-5 counted the three as denials, not rounds, and recorded `BG-001` with 0 rounds (the reading (2) below). The pass condition as written counts every entry that names the ID. **Evidence:** S7; `dd08e26`. **Required action:** a Question to the Product manager, `Q-11` (journal, same append as the exit Handoff of this review): whether an entry that names an `LB` ID only to deny or to propose it counts as a round. Until the answer the row is not `met`. If the answer is "no", the wording of `SC-F-17` (and with it `DW-01-7`) changes through `D-AMEND-SCOPE` (`FW-REV-QA-102`; proposed wording in `Q-11`) and the records need no edit. If "yes", the rework table must record the three entries, which contradicts its own statement ("each round").

### `F-QA-03`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | [friction-log.md](friction-log.md), "Conventions (manual run)", first bullet, `dd08e26` |
| Related criterion | none |
| Status | `open` (no action required) |

**Steps.** Read the first bullet: "The six columns above." **Observed:** no list of the six columns stands above the paragraph; the table follows it, and the introduction names none. The contract `C-3` says "the six columns as today". **Expected:** a convention that a new writer can follow from the file alone. **Required action:** none; at the next edit, "above" becomes "below". No criterion reads this sentence.

### `F-QA-04`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | [test-INC-01.md](test-INC-01.md) Header, "Base" and "Head revision"; [change-INC-01.md](change-INC-01.md) Content, "Head revision"; `dd08e26` |
| Related criterion | `FW-REV-QA` entry criterion (`ART-TEST` names the head revision) |
| Status | `open` (no action required) |

**Observed.** The two records name the reviewed revision as "the head of the change line after this record" and `test-INC-01.md` still says `git merge-base HEAD feat/FT-001-m0-paper-prototype` prints `640cc26`; at `dd08e26` it prints `3ad7ecf`, because `bf6a817` brought the integration line in (S9). Both statements were true when written. The entry criterion is met in substance by the equal blob IDs (S0). A reader who takes `ART-TEST` alone has no revision to compare with; the harness's record in `dd08e26` is a commit message and a status row. Recurrence of `F-74`, `F-88`, `F-98`.

### `F-QA-05`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | [friction-log.md](friction-log.md), `Cost` cells of `F-78`, `F-79`, `F-85`, `F-90`, `F-91`, `F-98`, `F-119`, `F-122`, `F-123`, `F-126`; not changed by `INC-01` |
| Related criterion | `SC-F-05` (`must`, at acceptance) |
| Status | `open` (for acceptance) |

**Observed.** Ten `Cost` cells read "not known: none yet". `DW-01-2` and `SC-F-05` ask for "not known" with the reason; the text after the colon is non-empty, so I read the pass condition as met (S2). "none yet" states a state, not a reason, and the pass condition does not define "reason". Raised here so that the Product manager or the owner can say at acceptance whether it suffices; I have not asked a Question, because the literal check holds.

## Kind section: `qa`

### Build and environment verified

The checkout of `feat/FT-001-inc-01` at `dd08e26` (worktree named in the header of the evidence file; `git rev-parse HEAD` prints `dd08e267116aec0ad247cd8435198c226464632e`, equal to the revision under review). Local macOS, git 2.54.0, `sh` = bash 3.2.57 in POSIX mode (the suite ran under this `sh`; Linux `sh` not verified). The worktree held two untracked review files of other reviewers while I worked (`git status`, S15); I wrote only the files named in the run protocol. No designated verification environment exists.

### Done-when entries of `INC-01`

| # | Entry | Result | Evidence (method, location, revision, date, role) |
|---|---|---|---|
| `DW-01-1` | The search of `SC-F-06` over both journals at the head finds no rule ID absent from `Where` | **`met`** | Pass condition: "finds no rule ID absent from the `Where` column". Observed: 33 rule IDs found when "interruption Handoff" means a Reason that begins `interruption`, 46 when a two-value Reason counts; **0 missing** in both runs; the search finds `FT-001` `Q-07` as the only Question with a trigger word. Negative check: removing `AG-COMMON-804` from the `Where` of `F-63` in a copy makes the search print 1 missing (S14). `inspection` by script; S1, S14; `dd08e26`; 2026-12-04; QA-10 |
| `DW-01-2` | Every friction row has 6 cells and the four columns non-empty and not "—" | **`met`** | The `awk` of the entry prints nothing; 134 rows, 0 without 6 cells, 0 empty or "—" cell in `Where`, `What happened`, `Cost`, `Proposed change`, 0 duplicate ID, every `Cost` that starts "not known" has a reason after the colon (see `F-QA-05`). Negative check: a pipe character put back into `F-61` of a copy makes the `awk` print `F-61` (S14). `command`; S2, S14; `dd08e26`; 2026-12-04; QA-10 |
| `DW-01-3` | The check of `SC-F-04` on the sessions table: 0 unmatched sessions | **`met`** | 23 sessions; 13 in scope by the procedure of `Q-07` (commas outside parentheses); 13 matched, **0 unmatched**; with a semicolon also splitting, 20 are in scope and 0 are unmatched too (S3). `inspection` by script; S3; `dd08e26`; 2026-12-04; QA-10 |
| `DW-01-4` | Every Question citing `FW-RES-005` is named in an entry whose `Where` cites it | **`met`** | One Question, `FT-001` `Q-07`; named in `F-130`, whose `Where` cites `FW-RES-005`. Negative check: deleting `F-130` from a copy leaves no entry (S14). `inspection` by script; S4, S14; `dd08e26`; 2026-12-04; QA-10 |
| `DW-01-5` | `metrics.md`: `Phases` begins with the item ID; each non-`exit` row has a cause; headings carry "(manual run)"; the 14 cells of `SC-F-19` | **`met`**, on the reading (3) below | 23 of 23 `Phases` cells begin with `FT-001` or `BG-001`; 13 rows are not plain `exit` (commas), each with `item`, `harness` or `environment` in its cause cell; the 6 headings of sections carry "(manual run)"; the 14 cells: sessions per role and phase (both items), human touchpoints (8 rows, both items named), elapsed time (4 rows `FT-001`, 8 rows `BG-001`, 22 cited journal entries all found, S13), owner time (both items, both days), cost (not known with the reason, stated once, tokens kept per row), rework (5 rows, both items), stop causes (cause column). Negative check: blanking the cause of `QA-4` in a copy is reported (S14). `inspection` by script; S5, S13, S14; `dd08e26`; 2026-12-04; QA-10 |
| `DW-01-6` | Owner time: one row per working day and item from 2026-12-03 to the last recorded day, a total per day, the hours of a working day | **`met`** | Rows for 2026-12-03 (`FT-001` 2, `BG-001` 1) and 2026-12-04 (`FT-001` 1, `BG-001` 3), item and column; day totals 1.5 h and 0.5 h equal the sums of their rows; cumulative 2.0 h = 0.25 working day; "Hours of a working day: 8 h" stated; the last dated entry of either journal is 2026-12-04. The split per column is the harness's estimate and says so. `inspection`; S5, S6; `dd08e26`; 2026-12-04; QA-10 |
| `DW-01-7` | The count check of `SC-F-17`: 0 differences, 0 unsupported rows | **`not-met` on the literal pass condition; reading (2) submitted as `Q-11`** | `FT-001`: 0 differences. `BG-001`: 3 differences (the three denials). 0 unsupported rows. See `F-QA-02`. `inspection` by script; S7; `dd08e26`; 2026-12-04; QA-10 |
| `DW-01-8` | The commands of `SC-F-14`, `SC-N-01`, `SC-N-02` print nothing; the check suite exits 0 under `sh` | **`met`** | `git diff --stat a426821 feat/FT-001-m0-paper-prototype -- docs/workflows docs/agents` and the same with `HEAD`: no output; the `SC-N-01` and `SC-N-02` commands: no output, exit status 1 (the tree held the review file of SA-2 at that moment; both rerun at the end, S8 and the self-verification); `for c in checks/*.sh; do sh "$c" \|\| exit 1; done`: exit 0, 1 script, two `PASS` lines, no `FAIL`. `command`; S8; `dd08e26`; 2026-12-04; QA-10 |
| `DW-01-9` | `git diff --name-only <base> HEAD` lists only `metrics.md`, `friction-log.md` (and the plan's status row) | **`not-met`** | Lists those and `change-INC-01.md` and `test-INC-01.md`. See `F-QA-01`. `command`; S9; `dd08e26`; 2026-12-04; QA-10 |

### Criterion verified at this increment

| Criterion | Result | Evidence |
|---|---|---|
| `SC-F-09` `BG-001` exists, type `bug`, links to `FT-001`, dated no later than `G-PLAN` (`must`; `command` + `inspection`) | **`met`** | Pass condition: "The `test` succeeds, both counts are at least 1, and the creation date of `BG-001` is not later than the date of the `G-PLAN` Decision". Observed: the `test` succeeds; the counts are 1 and 7; `BG-001` was created in `fcd594d`, 2026-12-03; the `G-PLAN` Decision `D-13` is dated 2026-12-04. `command`; S10; `dd08e26`; 2026-12-04; QA-10 |

### Criteria delivered or constrained by `INC-01` and verified at acceptance

Result `deferred-to-acceptance` for each (`ART-TRACE` maps them to two increments or to the integrated whole, `FW-REV-QA-003`, `AG-QA-105`); preliminary evidence recorded in [trace.md](trace.md), Status `pending`.

| Criterion | Preliminary result on the records at `dd08e26` | Evidence |
|---|---|---|
| `SC-F-04` | 0 unmatched sessions (also under the semicolon reading) | S3 |
| `SC-F-05` | 134 of 134 entries have the four columns non-empty; `F-QA-05` | S2 |
| `SC-F-06` | 0 missing | S1 |
| `SC-F-07` | 5 `interruption` Handoffs (6 under reading (1)), 0 failures | S5 |
| `SC-F-08` | `Q-07` named in `F-130`, 0 missing | S4 |
| `SC-F-14`, `SC-F-25`, `SC-N-01`, `SC-N-02`, `SC-N-04` | the commands print nothing (`SC-F-25` with its preconditions and its positive control; `SC-N-04` with the first-parent diffs of the 4 merges read) | S8, S11 |
| `SC-F-15` | the record has the per-day and per-item rows and the hours of a day; the cumulative total is 2.0 h, 0.25 of 4.5 working days; the date of `ART-ACCEPT` is not reached | S5, S6 |
| `SC-F-16` | 3 commits add entries to `PROJECT-CONTEXT.md`; each cites an owner Decision; `F-02`, `F-24`, `F-52` log the gaps | S11, S16 |
| `SC-F-17` | **open: `F-QA-02`, `Q-11`** | S7 |
| `SC-F-19` | 14 of 14 cells | S5, S6, S13 |
| `SC-F-20` | the word "manual" in the title and in each section heading | S5 |
| `SC-F-26` | 0 failures over 6 `interruption` Handoffs (both journals) | S5 |

### The three readings of CW-5 (`FW-REV-QA-102`)

1. **`SC-F-06`, a Handoff `Reason` holding two values (the Handoff of QA-6, `BG-001`: "`exit` for `FW-REV-QA`; `interruption` for `FW-REV-ACCEPT`"). Confirmed as to the result, not as a rule.** The procedure of `Q-07` says "every Handoff whose reason is `interruption`" and is silent on a two-value Reason. CW-5 covered the wider set. I ran both: 33 IDs (Reason begins `interruption`) and 46 IDs (Reason contains it) are all in `Where` (S1); `SC-F-07` and `SC-F-26` hold under both (S5). The result does not depend on the reading, so it is not a pass condition that I reinterpret and no Question is needed; covering more IDs than the narrow reading needs cannot fail the criterion. The ambiguity stays latent (it is a recurrence of `F-71`); a later Handoff of two reasons whose `Known issues` hold a rule ID absent from `Where` would make it decisive.
2. **`SC-F-17` / `DW-01-7`, a Handoff that names an `LB` ID only to say it does not apply is not a rework round. Rejected as applied: it is a reading of the pass condition that changes the result (3 differences against 0).** Q-04 O-7 had warned that a textual count counts denials; the criterion and the procedure of `Q-07` were then written without a restriction ("named in the `Transition` field"). Adopting the reading is relaxing the pass condition, which only the Product manager can do and an amendment records. `Q-11` asks. A second wrinkle goes with it: the criterion reads the `Statement` field of a Decision, but the Decision that made the one real round (`D-09`) records it in its `Transition` field; the count of `FT-001` is 1 against 1 only because the AR-1 Handoff proposes the same `LB` ID (`Q-11` asks this too).
3. **`SC-F-04`, a semicolon in an `Outcome` cell versus a comma. Confirmed.** The procedure of `Q-07` splits "at commas outside parentheses"; a part that does not begin with `exit` puts the session in scope. CW-5's convention is that procedure. The result of `SC-F-04` does not depend on it: with a semicolon also splitting, 20 sessions are in scope and 0 are unmatched (S3). One entry depends on it: `DW-01-5` says "every non-`exit` row"; under the stricter reading six rows (`PM-4`, `CW-4`, `AR-2`, `QA-8`, `PM-6`, `CW-3`: `exit` then a Request or an item move) would need a cause, and have none (S5). I apply the definition of `Q-07` to "non-`exit`" in both places, because it is the one notion the two texts share and QA fixed it; a row that exited and raised a Request is not a stop. If the Product manager reads it otherwise, `DW-01-5` is the row that changes.

### Regression scenarios run (`AG-QA-006`)

No criterion of `ART-TRACE` is `met` before this review (`SC-F-09` becomes the first), so no earlier scenario is re-run. Adjacent behaviour of the area expected to change (`items/FT-001/metrics.md`, `items/FT-001/friction-log.md`):

| Scenario | Result |
|---|---|
| No file outside `items/FT-001/` changed since the fork point (`docs`, `checks`, `PROJECT-CONTEXT.md`, `items/BG-001`): `git diff --stat 640cc26 HEAD` on them prints nothing (S8) | no regression |
| The existing friction rows keep their text except `F-61` (pipe), and the `Where` cells of `F-63`, `F-101`, `F-108`, each correct against the Handoff or text it cites (S12) | no regression |
| The existing sessions rows keep their figures; the five edited cells are causes and a `Phases` prefix (diff read, S12, S13) | no regression |
| The suite of the project and `SC-F-14`, `SC-F-25`, `SC-N-01`, `SC-N-02`, `SC-N-04` | as above, no output or exit 0 |

### Negative and boundary checks (`AG-QA-005`)

Each search was made to fail on a damaged copy in a temporary directory (S14): `F-130` removed (`SC-F-08` finds no entry), `AG-COMMON-804` removed from `F-63` (`SC-F-06` finds 1 missing), a pipe in `F-61` (the `awk` prints `F-61`), a cause blanked in `metrics.md` (`QA-4`, then `PM-5` for `SC-F-26`: 1 failure). Boundaries named by the pass conditions: `SC-F-25` positive control (`a426821` is on `main`); `AG-COMMON-41` is not read inside `AG-COMMON-415` and `RQ-04` is not read as `Q-04` (token patterns, appendix). Not made: a sessions row appended after the freeze window; the harness's later rows (`F-135` onward) are not in this revision.

## Assessment

- **Risk: low.** Records only, reversible by a revert; `docs/`, `checks/`, `PROJECT-CONTEXT.md` and `items/BG-001/` are untouched (S8).
- **Confidence in the verdict: high** for the nine done-when entries (each run, most with a negative check); medium for the readings, which rest on `Q-07` and on `Q-11`.
- **Where a human should look first:** `F-QA-01` and `F-QA-02`, which need no edit of the change set: an Architect amendment (or waiver) of `DW-01-9`, and the Product manager's answer to `Q-11`. Then `F-QA-05` before acceptance.

## Verdict

**`changes-requested`** for revision `dd08e26` (`FW-REV-QA-003`): `DW-01-1` to `DW-01-6` and `DW-01-8` and `SC-F-09` are `met` with evidence from running the files at this revision; `DW-01-7` and `DW-01-9` are `not-met` as written (`F-QA-01`, `F-QA-02`, both `major`, `open`). Neither needs an edit of `friction-log.md` or `metrics.md` unless the answer to `Q-11` is "yes, denials count". A round 2 on the same change set verifies the delta (the amended `DW-01-9`, the answer to `Q-11`) and re-runs S7 and S9; I expect no other result to change, because the records are identical.

Exit criteria of `FW-REV-QA`: `FW-REV-QA-001` met (every section of §2.14: Header, Scope reviewed, Findings, Kind section `qa`, Assessment, Verdict); `FW-REV-QA-002` met (every done-when entry and `SC-F-09` has a result with evidence obtained on the checkout of `dd08e26`); `FW-REV-QA-003` the verdict is `changes-requested` because `DW-01-7` and `DW-01-9` are not met; `FW-REV-QA-004` not applicable (not user-facing); `FW-REV-QA-005` met ([trace.md](trace.md): Evidence and Status of `SC-F-09` and Evidence of the 16 rows above).
