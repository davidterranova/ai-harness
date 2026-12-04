# `ART-RFC` FT-001: Validate the harness specifications on real work (M0)

| | |
|---|---|
| **Artifact** | `ART-RFC` (feature-workflow §2.9) |
| **Item** | `FT-001` |
| **Version** | 2 (version 1 amended before baseline, §2.9: see "Changes from version 1" below; version 1 is `git show 2c2f5d5:items/FT-001/rfc.md`) |
| **Status** | `ready` (AR-2, 2026-12-04). Earlier: version 1 `draft` (AR-1), interrupted on `RQ-04` |
| **Author** | Architect. Version 1: manual-run session AR-1. Version 2: manual-run session AR-2 |
| **Date** | 2026-12-04 |
| **Based on** | `ART-PRODUCT` version 3 (`approved`, `D-08`, `97170d0`); `ART-CRITERIA` version 4 (`approved`, `D-12`, `c44bf9d`); `ART-BRIEF` version 3; `ART-DESIGN`: none (`D-03`, confirmed by `D-08`); `ART-JOURNAL` up to `D-12`, with the answer of QA-7 to `Q-08` (objections `OB-1` to `OB-5`); `BG-001` `D-06` and the Handoff `BW-REL-VERIFY` exit (QA-9); [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md); repository at `950cb2a` (session start) and `28ac3ad` (harness records committed during the session; they change no fact this version relies on except where §1.1 says so) |

**Why a full RFC.** The item is class M (`D-07`, confirmed by `D-08` and `D-12`). `FW-CPX-004` makes `FW-REF-TECH` "Required; at least two options" for class M; only class S omits the sections marked (M, L) in §2.9. Sections with nothing to say say so with a reason (`FW-ART-008`).

**IDs used here.** `OPT-A`, `OPT-B`: options. `C-n`: elements of the shared contract. `PRV-n`: post-release verification checks. `TR-n`: risks. `TA-n`: assumptions for the owner to confirm at `G-PLAN`. `CL-nn`: changes of the Draft v3 change log (defined by `C-1`). `OB-n`: objections of QA-7 to version 1 (answer to `Q-08`). No rule of `FW-TRC-001` defines these kinds (`F-10`). IDs are never reused: `TR-3` and `TA-1`, `TA-2` keep their numbers although they are closed.

## Changes from version 1

| What | Change | Why |
|---|---|---|
| §1 Context | Rows brought to `950cb2a`: `BG-001` integrated into the run trunk and In Release; check suite in force; 120 friction entries; journals and `SC-N-04`; `main` | `AG-ARCH-007`; `BG-001` `D-06` |
| §2, §4 | Assessments rewritten for `ART-CRITERIA` version 4: `SC-F-11` and `SC-F-24` `withdrawn`, `SC-F-21` limited to `BG-001`, `SC-N-04` and `SC-F-07` reworded (`D-09`), `SC-F-15` at the date of `ART-ACCEPT` (`D-10`). No **LB-07** row remains; the recommended option is "met" for every `must` criterion (`FW-REF-TECH-003`, `-104`) | `D-09`, `D-10`, `D-12` |
| `C-1` | Column `Friction IDs` becomes `Sources`, which also admits the prevention actions of `BG-001` that `BG-001` `D-06` carries into the change log; `Applied by` admits an owner Decision that schedules a change outside `FT-002` | `BG-001` `D-06` (`FU-4`) |
| `C-2`, `C-4` | The adoption and verdict Questions are raised together (`AG-COMMON-103`); the adoption Decision is due before the change-log increment goes to review, the verdict Decision before `FW-REV-ACCEPT` starts | QA-7 (answer to `Q-10`, rows `SC-F-12`, `SC-F-22`); `D-12` |
| `C-3` | No `Item` column: the `Phases` cell names the item; owner time appended by the harness each working day, hours of a working day stated (`TA-4`), no Question to the owner inside the increment; a freeze window for the two record files while an increment that changes them is in review | `TR-4`; `TR-5`; `F-104` |
| §6 risks | `TR-1`, `TR-2` closed by `BG-001` `D-06`; `TR-3` no longer applies; `TR-5` updated; `TR-9` (size of the change-log increment) and `TR-10` (owner decisions late) added | `BG-001` `D-06`; plan sizing |
| §7.1 | `OB-1`: command and inspection rows list only `active` criteria; a row for the `withdrawn` ones. `OB-4`: `SC-F-15` read at the date of `ART-ACCEPT`, not in `PRV-3`. `SC-N-04`: merge commits read on their first-parent diff | `OB-1`, `OB-4`, `D-10`; QA-7 procedure for `SC-N-04` |
| §7.2 | `OB-2`: each `PRV` names its line and revision; a final records-only integration step brings `FT-002` and the closure to the trunk. `OB-3`: `PRV-2` checks the Resolution value, date and Decision, the Release section, the six header fields and the IDs of `closure.md`; `column` and `resolution` of `item.md` are `FW-DONE-001`'s and no check reads them | `OB-2`, `OB-3`, `F-114` |
| §9 | `TA-1`, `TA-2` closed; `TA-3` (records-only commits after the RC, `OB-5`), `TA-4` (hours of a working day), `TA-5` (provisional answer to `Q-09`) added | `OB-5`; `D-12`; `Q-09` |

How each objection of QA-7 is resolved: `OB-1` in §7.1 rows 1 to 3; `OB-2` in §7.2 (column "Runs on", step 8) and §7.4; `OB-3` (a) in `PRV-2` and the sentence after the `PRV` table, (b) in `PRV-2` (header and IDs of `closure.md`), and the sentence of [criteria.md](criteria.md) §4 row `SCN-01` proposed for amendment in the `G-PLAN` Request (`AG-ARCH-104`: the Architect does not edit `ART-CRITERIA`); `OB-4` by `D-10` and §7.1 row 4; `OB-5` by `TA-3` and the check it names.

---

## 1. Context and constraints

### 1.1 What the feature touches, as it is today

Every statement was checked in session AR-2 at `950cb2a` unless it says otherwise.

| Part | Current state | Source |
|---|---|---|
| Kind of system | No software. The deliverables are Markdown records under `items/FT-001/` and the item's own journal entries; the specifications are frozen (`D-04` (1), `OS-08`) | [product.md](product.md) §4, §8.2; [brief.md](brief.md) Known constraints |
| Friction log | [friction-log.md](friction-log.md): 120 entries at `950cb2a`, `F-01` to `F-120` (123 at `28ac3ad`, a harness commit made during this session that adds `F-121` to `F-123`), in one table of six columns (`ID`, `Where (phase, rule)`, `What happened`, `Cost`, `Proposed change`, `Cause`), then a "Recurrences" section in prose. Row `F-61` has 7 cells (a pipe inside a cell); no other row deviates. No cell of the four columns of `SC-F-05` is empty or "—". Kept by the owner acting as the harness (file header) | `awk` over the rows (pipe as field separator), run in this session |
| Rule IDs not yet logged (`SC-F-06`) | A dry run of the search of `SC-F-06` over both journals (script in the session scratchpad, not a verification) finds 33 rule IDs, of which 7 are absent from every `Where` cell: `AG-ARCH-008`, `AG-COMMON-101`, `AG-COMMON-606`, `AG-COMMON-804`, `AG-PM-004`, `FW-GEN-006`, `FW-GEN-007` | script run in this session |
| Baseline of measures | [metrics.md](metrics.md): Sessions (20 rows at `950cb2a`, 21 with `QA-9` at `28ac3ad`, both items mixed, no `Item` column; the item is named in the `Phases` cell from `QA-8` on, not in the rows `PM-1` to `PM-4`, `QA-2`, `QA-4`; tokens per row, cost stated once as not reported); Human touchpoints (7 rows); Rework rounds (3 rows: none, none, `LB-07`); Owner time: 2026-12-03 only, 1.5 h, split per item and column by the harness (estimate), hours of a working day "not yet stated; provisionally 8 h". No table of elapsed time per column. Every section heading carries "(manual run)" | file as stored |
| Change log, closure | `items/FT-001/change-log.md` and `items/FT-001/closure.md` do not exist | `ls items/FT-001` |
| `BG-001` | **In Release** since `BG-001` `D-06` (`G-RELEASE` approve, with `D-TRUNK` and `D-CLEANUP`): integrated into the run trunk `feat/FT-001-m0-paper-prototype` (fast-forward to `a7d12f3`, which is an ancestor of `950cb2a`), **not into `main`**. `D-06` carries `FT-001` `D-07` (3) into `BG-001`: its `ART-CLOSURE` Outcome summary states it is a first reference item of the evaluation set. `D-06` also carries `BG-001`'s prevention actions 2 to 4 ([diagnosis.md](../BG-001/diagnosis.md) "Prevention actions proposed") to the Draft v3 change log of `FT-001`. At `28ac3ad` its post-release verification has exited (QA-9, Handoff `BW-REL-VERIFY` exit) and its closure is still to write: `items/BG-001/closure.md` does not exist and `resolution` reads `—`. The local branch `fix/BG-001-inc-01` is listed by `git branch` (at `f9b14d2`) although `BG-001` `item.md` says it was removed: a stale copy restored by the cloud sync of the working copy (`F-121`); `BG-001`'s clean-up, not this item's | [items/BG-001/item.md](../BG-001/item.md); `BG-001` journal `RQ-03`, `D-06`, Handoff `BW-REL-VERIFY` exit; `git merge-base --is-ancestor a7d12f3 HEAD`; `git branch`; `ls items/BG-001` |
| Trunk | `main` is `a426821` (Draft v2) and contains no commit of either item; `git branch --list --contains 1172124 main` prints nothing. `BG-001`'s fix (`docs/prd.md`, `checks/`, `PROJECT-CONTEXT.md`) reaches `main` only with `FT-001`'s trunk integration (`BG-001` `RQ-03`, "Integration target") | `git rev-parse main`; `SC-F-25` command |
| Frozen specifications | No file of `docs/workflows/` or `docs/agents/` changed since `a426821` | `SC-F-14` command printed nothing |
| Journals as stored | The command of `SC-N-04` (version 4) prints nothing for `items/FT-001/journal.md` (27 removed lines examined) nor for `items/BG-001/journal.md` (13). Three merge commits touch the journals (`a7d12f3`, `2d6176e`, `311a2cb`); `git log -p` shows no diff for them, and their first-parent diffs remove no line outside the allowed fields | commands run in this session (QA-7 procedure (1) for `SC-N-04`) |
| Records free of secrets and addresses | `SC-N-01`, `SC-N-02` commands: no output, exit status 1 | run in this session |
| Project Context | **Check suite in force** since `BG-001` `D-06`: `for c in checks/*.sh; do sh "$c" \|\| exit 1; done`; one script, `checks/prd-evaluation-set.sh`; exits 0 at `950cb2a` (2 `PASS` lines). No release procedure, no environments, no architectural style. Parameters at their defaults: `P-INCREMENT-SIZE` 400 changed lines, `P-L-INCREMENTS` 5, `P-TRUNK-EXECUTOR` `human`. No `EXT-REFINEMENT` step declared, so no plan review for class M (`FW-REF-PLAN-104`) | [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md); suite run in this session; feature-workflow §4.9 |
| Run protocol | Agents run no state-changing git command; the owner, as the harness, creates lines, commits and merges (`F-65`, `F-74`). The harness commits records on `feat/FT-001-m0-paper-prototype` several times a day (`git log`) | [friction-log.md](friction-log.md); `git log --oneline` |

### 1.2 Constraints

| Constraint | Source |
|---|---|
| No specification file is edited; changes are listed in the change log and applied by `FT-002` | `D-04` (1); `OS-03`, `OS-08`; `SC-F-14` |
| Run by hand: sessions are launched by the owner, who also records the measures and the journal transitions | [brief.md](brief.md) Known constraints |
| Records are Markdown files under `items/<ID>/`, `journal.md` append-only | `PRD-STO-06`; `SC-N-04` |
| Owner time budget: 4.5 days for both items, read at the date of `ART-ACCEPT`; above it, stop and re-plan | `A-6`, `D-07` (2), `D-10`; `SC-F-15` |
| Nothing of `FT-001` reaches `main` before its `G-RELEASE`; the owner merges | [brief.md](brief.md) Known constraints (Git); `SC-F-25` |
| The paths `items/FT-001/change-log.md`, `closure.md`, `metrics.md`; the branch `feat/FT-001-m0-paper-prototype` and the commit `1172124` are written into the commands of the criteria | [criteria.md](criteria.md) reading guide, `SC-F-14`, `SC-F-25` |
| `BG-001` must be Done, with its closure statement, before `FT-001` is accepted | `SC-F-10`, `SC-F-21` (version 4); QA-7 (answer to `Q-10`); `F-113` |
| The adoption and the verdict are the owner's Decisions, prepared by agents, and must exist before `FT-001` is accepted | `D-04` (2); `SC-F-12`, `SC-F-22`, `SC-F-23`; `D-12` |
| The closure of `FT-001` and `FT-002` are checked after release, by `PRV-2` and `PRV-1` | `D-09` (B) |
| `BG-001`'s prevention actions 2 to 4 are listed in the change log | `BG-001` `D-06` |

---

## 2. Options

The question both options answer: who produces the records the criteria still need, and through which steps, from `G-PLAN` to closure. Both use the same lines (§7.4), the same shared contract (§5) and the same release steps (§7.2).

### `OPT-A`: the harness completes the records; one increment for the change log and the verdict (least change)

**Summary.** The friction log and the baseline stay what their headers say: records kept by the owner acting as the harness. The owner completes them to `C-3` outside any increment (the 7 missing rule IDs, row `F-61`, the item per session, owner time and elapsed time per column). One increment, written by the Code writer after `BG-001` is Done, produces the change log (`C-1`) and raises the adoption and verdict Questions (`C-2`, `C-4`).

| `must` criterion | Assessment |
|---|---|
| `SC-F-03` | met: the harness records each answer verbatim, as for `RQ-01` to `RQ-05` |
| `SC-F-04`, `SC-F-05`, `SC-F-06` | met, by the owner's completion of the friction log under `C-3`; first checked at acceptance |
| `SC-F-09` | met: already true (`BG-001` created 2026-12-03, type `bug`, links `FT-001`) |
| `SC-F-10`, `SC-F-21` | met: the increment and acceptance wait for `BG-001` Done (`P-1` of the plan), whose closure carries the statement (`BG-001` `D-06`) |
| `SC-F-12`, `SC-F-13`, `SC-F-22` | met by the increment (`C-1`, `C-2`, `C-4`), with the owner's Decisions timed before acceptance |
| `SC-F-14` | met: no area of the plan is under `docs/workflows/` or `docs/agents/` |
| `SC-F-15` | met if the harness records owner time per working day and item (`C-3`); the record work adds owner time against the budget |
| `SC-F-19` | met by the owner's completion of `metrics.md` on records to the release candidate |
| `SC-F-25` | met: nothing of `FT-001` is merged into `main` before `G-RELEASE`; `BG-001` went to the run trunk (`D-06`) |
| `SC-N-04` | met: the command prints nothing for both journals at `950cb2a`; the journals stay append-only |

- **Risks.** The owner does several hours of record work (estimated: not measured), against the budget of `SC-F-15`. No independent role reads the completed records before acceptance, so a defect found there sends the item back through `LB-13` at the end of the run. Fewer sessions run from a role file, which is what the brief wants to observe (BRIEF:Problem).
- **Relative effort.** Lowest in sessions: 1 Code writer session, 3 review sessions, 1 `G-INTEGRATE`. Highest in owner time.
- **Reversibility.** Full: every change is a git commit on the item's lines.
- **Effect on existing contracts.** None: the Draft v2 journal and record formats are kept; `metrics.md` gains sections (additive).
- **When `OPT-A` is the better choice.** When the owner prefers to keep measures and friction as harness records, as the automated harness will (the runtime records sessions, `PRD-RUN`), and values fewer sessions over owner time. The plan gives its breakdown (`ART-PLAN` §8), so it can be chosen at `G-PLAN` without a new planning session.

### `OPT-B`: the records are completed in a reviewed increment; the harness keeps appending (recommended)

**Summary.** The one-time completion of the records becomes an increment, implemented by a Code writer and reviewed by three other instances, while the harness keeps appending rows under the same conventions (`C-3`). A second increment, after `BG-001` is Done, produces the change log and raises the adoption and verdict Questions.

| Increment (fixed in [plan.md](plan.md)) | Scope | Areas | Depends on | Size (estimated) |
|---|---|---|---|---|
| `INC-01` Records completed to date | `C-3`; `metrics.md` and `friction-log.md` brought to it | `items/FT-001/metrics.md`, `items/FT-001/friction-log.md` | none | 60 to 150 changed lines |
| `INC-02` Change log, adoption and verdict | `C-1`, `C-2`, `C-4`; records re-checked | `items/FT-001/change-log.md` (new), the two record files; Questions in `journal.md` | `INC-01`; cross-item: `BG-001` Done | 270 to 400 changed lines |

| `must` criterion | Assessment |
|---|---|
| `SC-F-03`, `SC-F-09`, `SC-F-14`, `SC-F-25`, `SC-N-04` | met, as `OPT-A` |
| `SC-F-04`, `SC-F-05`, `SC-F-06` | met by `INC-01`, reviewed; kept true for later rows by the harness under `C-3`; re-checked by `INC-02` and at acceptance |
| `SC-F-10`, `SC-F-21` | met, as `OPT-A` (`INC-02` waits for `BG-001` Done) |
| `SC-F-12`, `SC-F-13`, `SC-F-22` | met by `INC-02` and the owner's Decisions it asks for, timed before acceptance (`C-2`, `C-4`) |
| `SC-F-15` | met: the harness appends owner time per working day (`C-3`); `INC-01` brings the table to shape; read at the date of `ART-ACCEPT` |
| `SC-F-19` | met by `INC-01` on records to date, kept by the harness, re-checked by `INC-02` and at acceptance |

- **Risks.** More sessions: about 2 to 3 Code writer sessions, 6 review sessions and 2 `G-INTEGRATE` against `OPT-A`'s 1, 3 and 1 (about 0.6M to 0.8M more tokens, estimated from the 130k to 390k per session of [metrics.md](metrics.md)). The harness and `INC-01` write the same two files (`TR-4`). `INC-02` is near `P-INCREMENT-SIZE` (`TR-9`).
- **Relative effort.** Medium in sessions; low in owner time beyond launching sessions and two answer batches.
- **Reversibility.** Full, as `OPT-A`.
- **Effect on existing contracts.** As `OPT-A`.
- **When `OPT-A` would be better than `OPT-B`.** See `OPT-A`. `OPT-B` is worse when the session cost matters more than owner time, or when the records need little completion (the dry runs of §1.1 find 7 rule IDs, one broken row, the item missing on 6 session rows and two owner-time and elapsed-time tables to build).

### Declined variants (kept so they are not proposed again as an oversight, `AG-ARCH-002`)

| Variant | Why declined | When it would be better |
|---|---|---|
| One closing increment after `BG-001` is Done, holding everything of `OPT-B` | Estimated at 330 to 550 changed lines, above `P-INCREMENT-SIZE` (400); nothing is reviewed before the end | If `BG-001` were Done before `G-PLAN` and the records needed little completion |
| A new integration line created from `main` | The commands of `SC-F-14` and `SC-F-25` name `feat/FT-001-m0-paper-prototype` and `1172124`; `BG-001` is already integrated into that branch | If the criteria did not name the branch |
| A check script under `checks/` that runs the `command` criteria on every increment (the linter of `F-61`) | No criterion asks for it (`AG-ARCH-003`); several criteria hold only at acceptance, so they cannot be standing checks | If `FT-002` or `M2` adopts item-file validation |
| The adoption and verdict asked of the owner at the end of the run, after release | `SC-F-12`, `SC-F-22`, `SC-F-23` could then never be `met` at acceptance (QA-7, answer to `Q-10`), the defect `D-09` corrected for `SC-F-11` and `SC-F-24` | If the owner wants to decide on the complete friction log; it then needs a `D-AMEND-SCOPE` moving those rows to post-release checks |

---

## 3. Recommendation

**`OPT-B`.** Rationale, by criterion:

- The criteria about the records are the largest group of `must` criteria (`SC-F-04`, `SC-F-05`, `SC-F-06`, `SC-F-15`, `SC-F-19`), and they failed once already on records nobody re-read (`F-71`, `F-73`). `OPT-B` gets them reviewed by three instances before acceptance instead of found at acceptance (`LB-13`).
- `SC-F-15` (budget): `OPT-B` moves the record work from the owner to a Code writer session; the owner's part is to state the time spent each working day.
- BRIEF:Problem asks whether an agent can work from its role file; `OPT-B` gives the Code writer two increments of the kind the workflow expects, and runs `G-INTEGRATE`, which no item of the run has exercised yet (`BG-001` is class S, which has none).
- `SC-F-12`, `SC-F-13`, `SC-F-22`, `SC-F-23` are met by the same increment in both options.

**What it gives up.** About 4 to 5 more sessions than `OPT-A`, a second `G-INTEGRATE`, and a risk of conflicts on two shared files (`TR-4`).

**Fewest new concepts (`AG-ARCH-003`).** Neither option adds a component, dependency, pattern or technology; `OPT-B` adds one increment, justified above by criterion IDs. Reused as they are (`AG-ARCH-005`): the Draft v2 journal entry types, the friction-log columns, the `metrics.md` sections, the lines of the run, the check suite of `BG-001` `D-03`.

**Component boundaries (`AG-ARCH-004`).** No architectural style applies to records; each file is a component with one writer per part.

| File | Responsibility | Consumes | Consumed by | Dependency direction |
|---|---|---|---|---|
| `friction-log.md` | Every friction point met, with where, what, cost, proposed change, cause | Handoffs, Questions, sessions | `change-log.md`, QA, `FT-002` | Cites journal entries; nothing cites it back except the change log |
| `metrics.md` | The baseline: sessions, touchpoints, owner and elapsed time, rework, stops with cause | Journal entries, session data from the harness, owner statements | QA, the verdict, `M2` (`BC-VER-003`) | Cites journal entries and friction IDs |
| `change-log.md` (new) | The adopted changes for Draft v3, per specification file | `friction-log.md`, `BG-001` `D-06`, the adoption Decision | `FT-002`, the verdict, QA | Cites friction IDs and Decisions; never cited by the friction log |
| `journal.md` | Questions, Decisions, Requests, Handoffs | Owner answers | Every role | Unchanged format (Draft v2) |

**Failure, retry, timeout, undo, detection (`AG-ARCH-008`).**

- *Partial failure.* A session that ends mid-increment leaves its work in the change line's working tree; the owner commits it, and the next instance resumes from the Handoff (`FW-RES-004`). A late owner answer (adoption, verdict) makes the Code writer write an `interruption` Handoff that keeps the claim; nothing is assumed (`FW-HUM-005`).
- *Retry.* The record checks are read-only commands and inspections, safe to repeat. Adding a friction entry is not: before adding one, the writer searches the `Where` column for the rule ID and the session (`C-3`).
- *Timeout.* None: nothing runs unattended.
- *Undo.* Before release, revert the merge of an increment on the integration line. After release, revert the trunk merge (§7.3).
- *Detection after release.* `PRV-1` to `PRV-4` (§7.2).

---

## 4. Criteria coverage

How `OPT-B` satisfies each of the 29 `active` criteria of `ART-CRITERIA` version 4, and where the 2 `withdrawn` ones are checked. `INC-01` and `INC-02` are the increments of [plan.md](plan.md); `P-n` are its cross-item preconditions and owner-decision timings.

| Criterion | Priority | How it is satisfied |
|---|---|---|
| `SC-F-01` | should | Each session that claims writes a Handoff (`AG-COMMON-301`); the harness commits each session (`F-15`). Checked at acceptance on the records to the release candidate, then by `PRV-3` |
| `SC-F-02` | should | The harness records each column change in the journal. As `SC-F-01` |
| `SC-F-03` | must | The harness records each answer verbatim in the Request and a Decision citing it (`G-PLAN`, two `G-INTEGRATE`, `G-RELEASE`). Answers after the release candidate by `PRV-3` |
| `SC-F-04` | must | `INC-01`: each non-`exit` session named `(<session>)` in a friction entry with a rule ID; then the harness under `C-3` |
| `SC-F-05` | must | `INC-01`: row `F-61` repaired; `C-3` keeps the four columns non-empty |
| `SC-F-06` | must | `INC-01`: entries for the rule IDs the search finds missing (7 at `950cb2a`); then copy rule (a) of `C-3`; re-checked by `INC-02` |
| `SC-F-07` | should | Each `interruption` Handoff names its block, a `Q-nn` or `RQ-nn` of the same journal or a missing means (version 4 wording) |
| `SC-F-08` | should | `INC-01`: an entry citing `FW-RES-005` that names `FT-001` `Q-07` |
| `SC-F-09` | must | Already true (§2); the date is compared with the `G-PLAN` Decision |
| `SC-F-10` | must | `P-1`: `BG-001` Done before `INC-02` starts, hence before acceptance |
| `SC-F-11` | — | `withdrawn` (`D-09`): checked after release by `PRV-2` |
| `SC-F-12` | must | `INC-02`: `C-1`, `C-2`; the adoption Decision before `INC-02` goes to review (`P-2`) |
| `SC-F-13` | must | `INC-02`: `C-1`, one subsection per file listed by `ls docs/workflows docs/agents docs/prd.md` (16 files at `950cb2a`) |
| `SC-F-14` | must | No increment's areas are under `docs/workflows/` or `docs/agents/`; command at each review and at acceptance; `PRV-4` on `main` |
| `SC-F-15` | must | `C-3`: the harness appends owner time per working day and item (`P-4`); `INC-01` brings the table to shape with the hours of a working day (`TA-4`); `INC-02` re-checks the sum; read at the date of `ART-ACCEPT` (`D-10`) |
| `SC-F-16` | should | `FT-001` plans no Project Context entry; the existing entries cite `D-01`, `D-05` and `BG-001` `D-03`. `INC-01` checks the friction side |
| `SC-F-17` | should | `INC-01`: the rework table to `C-3` (including the version 3 to 4 round of `D-10`); then the harness |
| `SC-F-18` | should | No backward transition has reached 3 rounds; the harness requests `D-DISPUTE` if one does |
| `SC-F-19` | must | `INC-01`: item per session, elapsed and owner time per column, cost statement; `INC-02` re-checks; `BG-001`'s columns are complete once it is Done (`P-1`) |
| `SC-F-20` | should | `C-3`: each measure section heading carries "(manual run)" |
| `SC-F-21` | must | `P-1`: `BG-001` Done with its closure; the statement is carried by `BG-001` `D-06`. The `FT-001` closure: `PRV-2` |
| `SC-F-22` | must | `INC-02`: `C-4`; the verdict Decision before `FW-REV-ACCEPT` starts (`P-3`) |
| `SC-F-23` | should | `INC-02`: `C-4`, the Question comes before the Decision |
| `SC-F-24` | — | `withdrawn` (`D-09`): checked after release by `PRV-1` |
| `SC-F-25` | must | Nothing of `FT-001` is merged into `main` before `G-RELEASE`; `BG-001` was integrated into the run trunk (`BG-001` `D-06`). Checked at the release candidate; it cannot hold after the trunk integration, by design |
| `SC-F-26` | should | `INC-01` and `C-3`: a cause for every non-`exit` row |
| `SC-N-01` | should | `C-3` forbids credentials in records; command at each review and at acceptance |
| `SC-N-02` | should | `C-3` forbids e-mail addresses (the git author line is never copied); as `SC-N-01` |
| `SC-N-03` | should | `C-1` header; this RFC, the plan and the trace carry the six header fields; `closure.md` by `PRV-2` |
| `SC-N-04` | must | The journals stay append-only; the command (version 4) prints nothing for both at `950cb2a`; at acceptance with merge commits read on their first-parent diff (§7.1) |
| `SC-N-05` | should | Each author checks its cited IDs before `ready` (`AG-COMMON-604`); `closure.md` by `PRV-2` |

---

## 5. Shared contract

Each element is used by more than one increment, by the harness between increments, or by a consumer outside the item. Each is assigned to one increment in `ART-PLAN` (`FW-REF-PLAN-006`): `C-3` to `INC-01`; `C-1`, `C-2`, `C-4` to `INC-02`.

### `C-1` Layout of the Draft v3 change log

- **Name and location.** `items/FT-001/change-log.md`.
- **Format.** (1) A header table with the six fields of `FW-ART-001`: Artifact `Draft v3 change log`; Item `FT-001`; Version; Status (`draft` or `ready`); Author (role and session); Date (`SC-N-03`). (2) Section "Areas": one subsection per file that `ls docs/workflows docs/agents docs/prd.md` lists, headed by the path (`### docs/workflows/board-core.md`); under it either a table of changes or the line `No change: <reason>`. Change table columns: `id` (`CL-nn`, unique, never reused); `Change` (one sentence: what the specification will say); `Requirement IDs` (at least one rule ID as [criteria.md](criteria.md) defines it); `Sources` (at least one `F-nn`, or `BG-001 D-06 PA-n` for prevention action n of `BG-001`'s [diagnosis.md](../BG-001/diagnosis.md), n from 2 to 4); `Adopted by` (the owner's Decision ID; `proposed` until the adoption Decision); `Applied by` (`FT-002`; or `outside FT-002 (OS-06)` for `docs/prd.md`, `research-workflow.md` and the research companion files, unless an owner Decision schedules it elsewhere, which is then cited, as `FT-002 (BG-001 D-06)`). (3) Section "Friction disposition": one row per friction entry from `F-01` to the cutoff, with its disposition: `adopted` (with `CL` IDs), `not adopted` (with the reason), or `no specification change` (`environment` or run-protocol entries, with where they go). (4) The cutoff: the last friction ID dispositioned, stated in the header. Entries after it are left to `FT-002`, whose draft brief names them (§7.2, step 3).
- **Inputs.** `friction-log.md` up to the cutoff; `BG-001` `D-06` and [diagnosis.md](../BG-001/diagnosis.md) "Prevention actions proposed"; the adoption Decision (`C-2`).
- **Error cases.** A change with no rule ID or no source; a friction ID adopted by the Decision and absent from every change (`SC-F-12`); an area with neither a change nor `No change` (`SC-F-13`); a `CL` ID reused; a friction ID up to the cutoff with no disposition row.
- **Invariants.** The change log never edits the friction log and never repeats its text: it cites IDs. Every adopted friction ID appears in at least one change. The count of disposition rows equals the count of friction entries up to the cutoff.
- **Example** (illustrative: `CL` number and Decision not assigned). Under `### docs/workflows/board-core.md`: `CL-07` · "A Handoff entry carries an ID `H-nn`" · `FW-RES-005`, board-core §3.3 Handoff · `F-07` · `D-nn` · `FT-002`.
- **Compatibility.** New; first consumer `FT-002` (`PRV-1`).

### `C-2` Adoption of friction entries

- **Name.** The adoption Question and the adoption Decision.
- **Form.** A Question to the human owner (`D-QUESTION`), raised in [journal.md](journal.md) by the Code writer of `INC-02` once the change log is complete as proposed: it cannot choose which changes the owner adopts (`FW-QST-003` (c)). `blocking` yes for `INC-02`. Issued together with the verdict Question (`C-4`, `AG-COMMON-103`). Its Context points at the "Friction disposition" section of `change-log.md` as proposed, at the revision of the change line. Options: (1) adopt as proposed; (2) adopt as proposed except the IDs listed; (3) another disposition stated by the owner. The harness records the answer verbatim and a Decision of kind `other`, decided by the owner by name, whose Statement **lists every adopted friction ID and every adopted `BG-001 D-06 PA-n` explicitly** (no ranges) and cites the Question. The Code writer then fills the `Adopted by` cells.
- **Timing.** The Decision exists before `INC-02` is handed to review (`P-2`).
- **Error cases.** An answer that names no option: the Question stays `open`, the Code writer keeps the claim with an `interruption` Handoff, nothing is assumed (`FW-HUM-005`). A Decision with ranges: QA cannot match IDs (`SC-F-12`).
- **Invariants.** Every `Adopted by` cell of `C-1` names that Decision; no change is marked adopted without one.
- **Example** (illustrative). A Decision of kind `other`: "Adopted: `F-01`, `F-03`, `F-07`, `BG-001 D-06 PA-3`; not adopted: `F-62` (environment)".
- **Compatibility.** Uses the Question and Decision entries of board-core §3.3 unchanged.

### `C-3` Conventions of the run records (`friction-log.md`, `metrics.md`)

Written into both files by `INC-01` (a short "Conventions" paragraph under each title), then followed by the harness for every row it appends, and by `INC-02`.

- **Friction log.** The six columns as today. New entries are appended at the end of the table, above "Recurrences". No `|` inside a cell (write the word "pipe"). `Where` cites at least one rule ID and the session in the form `(PM-3)`. `Cost` is a value or `not known: <reason>`. IDs are never reused. **Copy rules:** (a) every rule ID in the `Known issues` field of an `interruption` Handoff, and in the `Context` field of a Question whose `Question` or `Context` field contains `ambiguous`, `contradict`, `tension`, `no rule` or `undefined`, in either journal, appears in a `Where` cell (`SC-F-06`); (b) every Question that cites `FW-RES-005` is named by item and ID in an entry whose `Where` cites `FW-RES-005` (`SC-F-08`); (c) every session of the sessions table whose `Outcome` is not `exit`, or not only `exit`, is named as `(<session>)` in an entry that cites a rule ID, unless an `interruption` Handoff names it (`SC-F-04`). Before adding an entry, search `Where` for the rule ID and the session.
- **Metrics.** Sections, each heading carrying "(manual run)" (`SC-F-20`): Sessions; Human touchpoints; Rework rounds; Owner time; Elapsed time per column. **Sessions:** one row per session, key = session ID; the `Phases` cell begins with the item ID (`FT-001`, `BG-001`, or both) (*chosen over a new `Item` column, which would rewrite every row and conflict with the harness's appends, `TR-4`*); `Cause of stop or rework` holds `item`, `harness` or `environment` for every row whose `Outcome` is not `exit` (`SC-F-26`); the cost per session is stated once as `not known: subagent sessions report tokens, not cost`, with the tokens kept per row (`SC-F-19`). **Owner time:** one row per working day, item and column worked in, with the hours; a total row per working day as the owner states it; the hours of a working day stated once (`TA-4`); rows appended by the harness by the end of each working day (`P-4`); a split the harness estimates says "estimate" in its source cell (`SC-F-15`, `SC-F-19`). **Elapsed time per column:** per item and column, the entry and exit dates and the journal entry of each (`SC-F-19`). **Rework rounds:** `LB` ID or `none`, and the Decision ID or the exact journal heading counted (`SC-F-17`).
- **Both files.** No credential, no e-mail address (`SC-N-01`, `SC-N-02`). Rows are appended by the harness; cells of existing rows are corrected only inside an increment. **Freeze window:** from the hand-off to review of an increment that changes either file until its integration, the harness defers its writes to that file and makes them right after the integration; `journal.md` and `item.md` are not frozen (`TR-4`, `FW-REV-002`).
- **Error cases.** A row that breaks the table (cell count); a rule ID found by the search of `SC-F-06` and absent from `Where`; a non-`exit` session without cause; a working day without an owner-time row.
- **Example** (illustrative: the next free friction ID at `28ac3ad`). Friction: `F-124` · `FW-REF-PLAN`, `AG-ARCH-009` (AR-2) · … · `not known: part of the AR-2 session` · … · `harness`.
- **Compatibility.** Additive to today's files; `M2` reads the baseline later (`BC-VER-003`).

### `C-4` Verdict recommendation and verdict Decision

- **Form.** A Question to the human owner (`D-QUESTION`) in [journal.md](journal.md), raised by the Code writer of `INC-02` together with the adoption Question (`AG-COMMON-103`). `blocking` no for `INC-02` (provisional assumption: the recommended value). It has the fields of board-core §3.3 and one more row, `Recommendation`, holding exactly one of `go`, `go with changes`, `no-go` in backticks and a sentence containing "recommend". Its Context cites `friction-log.md`, `change-log.md` and `metrics.md` by file name and says that the `CL` IDs listed assume the adoption as proposed. For `go with changes`, it lists the `CL` IDs; for `no-go`, what must be redone first. The harness records the answer verbatim and a Decision of kind `other`, decided by the owner by name, whose Statement holds exactly one of the three values and, for `go with changes`, cites a `CL` ID for each change, each of them adopted by the `C-2` Decision (`SC-F-22`, `SC-F-23`).
- **Timing.** The owner MAY answer with the adoption, or later after reading the reviewed change log; the Decision exists before `FW-REV-ACCEPT` starts (`P-3`).
- **Error cases.** The `Recommendation` row names two values; a change in the Decision without a `CL` ID, or with a `CL` ID the adoption Decision did not adopt.
- **Invariants.** The Question comes before the Decision in journal order.
- **Example** (illustrative). `Recommendation` · "I recommend `go with changes`: `CL-03`, `CL-07`, `CL-12`".
- **Compatibility.** As `C-2`. The text match of `SC-F-23` finds `go` inside the two longer phrases (`F-71`): QA matches the longest phrase first (`TR-6`).

---

## 6. Impact analysis

| Area | Impact and handling |
|---|---|
| Data and migration | None: nothing persisted is migrated (`L4` false, [product.md](product.md) §8.2). `metrics.md` gains two sections and cell corrections; earlier versions stay in git |
| Security and privacy | Not security-sensitive ([criteria.md](criteria.md) §3); no threat review required (`FW-REF-TECH-004`). Records hold no credential and no e-mail address (`C-3`, `SC-N-01`, `SC-N-02`); owner time is the owner's own data (product §8.3 (e)). No new tool or dependency (`AG-ARCH-012`) |
| Performance | None: no running system |
| Operations and deployment | Nothing is deployed. Lines, commits and merges are made by the owner (run protocol). The harness and an increment write the same two record files (`TR-4`, freeze window of `C-3`) |
| Compatibility | `change-log.md` is a new format for `FT-002` (`C-1`). The baseline layout grows (`C-3`), additive. **Cross-item:** `FT-001`'s trunk integration also brings `BG-001`'s fix to `main` (`docs/prd.md`, `checks/`, `PROJECT-CONTEXT.md`, `BG-001` `RQ-03`); `SC-F-14` and `PRV-4` read only `docs/workflows` and `docs/agents`, so they are unaffected |

**Risks of `OPT-B`** (with `OPT-A` where shared):

| ID | Risk | Consequence | Mitigation or acceptance |
|---|---|---|---|
| `TR-1` | *Closed by `BG-001` `D-06`*: `BG-001`'s release candidate carried `FT-001`'s commits toward `main` | — | `BG-001` was integrated into the run trunk, not `main` (`a7d12f3`); `main` is still `a426821`. Residual: the local branch `fix/BG-001-inc-01` still exists; merged into `main` it would fail `SC-F-25`. `BG-001`'s clean-up (`D-06`, `D-CLEANUP`) removes it |
| `TR-2` | *Closed by `BG-001` `D-06`*: `BG-001` closing without the reference-item statement | — | `D-06` carries the instruction into `BG-001`; `SC-F-21` checks it at acceptance after `P-1` |
| `TR-3` | *No longer applies*: `BG-001` released to `main` on its own | — | `BG-001` went to the run trunk; nothing of it reaches `main` before `FT-001` |
| `TR-4` | The harness appends rows to `metrics.md` and `friction-log.md` on the integration line while `INC-01` or `INC-02` edits them on its change line | Update conflicts; a reviewed revision that no longer contains the head of the integration line (`FW-REV-002`) | `C-3`: appends at table ends only; no new column; the Code writer merges the integration line into the change line before the hand-off to review (`FW-PROG-IMPL-002`); freeze window from the hand-off to the integration |
| `TR-5` | Owner time recorded only for 2026-12-03 (1.5 h); the hours of a working day are not stated | `SC-F-15` (`must`) cannot be checked at acceptance | `TA-4` (hours of a working day) and the owner's time for 2026-12-04 asked in the `G-PLAN` Request; then the harness appends a row per working day (`P-4`) |
| `TR-6` | `SC-F-22` and `SC-F-23` match phrases by text; `go` is inside `go with changes` and `no-go` (`F-71`) | A correct recommendation could be read as naming two values | `C-4` form; QA matches the longest phrase first. Accepted |
| `TR-7` | The records keep growing until Done (sessions, Requests, friction) | Criteria checked at acceptance are true on the records to the release candidate only | `PRV-3` re-runs them after release (§7.2). The last records (the `FW-REL` Handoff, the move to Done) are checked by nobody: accepted, inherent to an item whose deliverables are its own records |
| `TR-8` | Session cost: about 9 to 10 increment sessions under `OPT-B`, against 4 under `OPT-A` (estimated) | Tokens and owner launch time | Accepted for the reasons of §3; the owner can choose `OPT-A` at `G-PLAN` ([plan.md](plan.md) §8) |
| `TR-9` | `INC-02` is estimated at 270 to 400 changed lines: about 140 friction disposition rows by the time it runs (123 entries at `28ac3ad`, 3 to 5 added per session), 16 area subsections and 40 to 70 changes | Above `P-INCREMENT-SIZE` (400): one review round too large | Contingency in the plan: the Code writer measures at the start and, above 400, proposes a plan amendment splitting the change log by area (`docs/workflows` against `docs/agents` and `docs/prd.md`), which the Architect approves alone (`AG-ARCH-102`: no scope or contract change) |
| `TR-10` | The owner answers the adoption or the verdict late | `INC-02` waits (adoption); acceptance waits (verdict); the run's elapsed time grows | Both asked in one batch (`C-2`, `C-4`); the verdict may follow later but before acceptance (`P-3`). No default (`FW-HUM-005`) |

---

## 7. Test strategy, rollout and rollback

### 7.1 Test strategy

| Kind of criterion | Approach | Where |
|---|---|---|
| `command`: `SC-F-09`, `SC-F-13`, `SC-F-14`, `SC-F-25`, `SC-N-01`, `SC-N-02`, `SC-N-04` | Run as written in [criteria.md](criteria.md); the output (or "no output" with the exit status) is recorded with the revision. For `SC-N-04`, merge commits that touch a journal are read on their first-parent diff (`git diff <merge>^1 <merge> -- <journal>`), because `git log -p` shows them no diff (QA-7 procedure (1)) | The Code writer in `ART-TEST` for the criteria of its increment; QA at review and at acceptance |
| `inspection`: all other `active` criteria | The checklist of the criterion's Verification method, applied to the files as stored, with the procedures confirmed in `Q-04`, `Q-07` and `Q-10` | The Code writer lists each as a behaviour not automatically testable with its check (`FW-PROG-TEST-002`); QA at the review named in [trace.md](trace.md) "Verified at", or at acceptance |
| `withdrawn`: `SC-F-11`, `SC-F-24` | Not verified at acceptance; their checks are `PRV-2` and `PRV-1` (§7.2) | QA in `FW-REL` activity 4 |
| Criteria that read the whole run's records: `SC-F-01` to `SC-F-08`, `SC-F-16` to `SC-F-20`, `SC-F-26`, `SC-N-01`, `SC-N-02`, `SC-N-04` | Verified at acceptance on the records as of the release candidate; re-run by `PRV-3` after release on the records added since | QA |
| `SC-F-15` | Verified at acceptance at the date of `ART-ACCEPT` (`D-10`); not in `PRV-3`, because its pass condition stops at that date | QA |
| `SC-F-10`, `SC-F-21` | Verified at acceptance, once `BG-001` is Done (`P-1`) | QA |
| `automated-test` | None among the 29 `active` criteria; the Tests column of [trace.md](trace.md) reads "not applicable" | — |

- **Check suite.** In force since `BG-001` `D-06`: `for c in checks/*.sh; do sh "$c" || exit 1; done`, run with `sh` (not `zsh`, `BG-001` `F-QA-01`) on each change line's head and at acceptance (`FW-PROG-TEST-003`, `FW-REV-ACCEPT-002`). It checks `docs/prd.md`, which no increment touches; it is the bar, not evidence for a criterion.
- **Verification before release.** The deliverables are Markdown on the change line: QA reads the files at the reviewed revision; no build, mock or preview is needed.
- **Consultation.** QA objected to version 1 (`Q-08`, `OB-1` to `OB-5`), resolved here (see "Changes from version 1"). The Code writer has not answered `Q-09`; this version proceeds on its provisional assumption (`TA-5`).

### 7.2 Rollout

The Project Context has no release procedure. `FT-001`'s trunk is `main`; its integration line is `feat/FT-001-m0-paper-prototype`, on which the harness writes every record (§7.4). Steps after `G-RELEASE` (the owner executes trunk integrations; `P-TRUNK-EXECUTOR` is `human`):

1. `FW-REL` activity 1: the release candidate contains the head of `main`; if `main` moved, the conflict-free update of `FW-REL` activity 1.
2. Before the trunk integration, the check of `TA-3` on the head of the integration line against the release candidate. Then activity 2: trunk integration of that head into `main` (`D-TRUNK`, folded into `G-RELEASE`).
3. Activity 6: `FT-002` created in TODO by the Code writer, on the integration line: `items/FT-002/item.md` (type `feature`, `human owner` `P-DEFAULT-OWNER`, `links` naming `FT-001` and the creating role, `D-05`), `brief.md` (draft `ART-BRIEF` naming `items/FT-001/change-log.md` as input, and the friction entries after its cutoff), `journal.md`.
4. Activity 7, first part: `closure.md` on the integration line, with the six header fields, Resolution (`released`, the date, the `G-RELEASE` Decision ID), Release (RC revision, `main` revision after step 2, who executed it), Follow-ups (naming `FT-002`) and an Outcome summary containing: "`FT-001` is a first reference item of the evaluation set (`D-04` (3), `D-07` (3)); resolution `released`." (`A-7`).
5. Activity 4: QA runs the post-release verification checks below, after steps 3 and 4.
6. Activity 7, second part: the Release section of `closure.md` records each check's result and revision; clean-up (`D-CLEANUP`): change lines `feat/FT-001-inc-01` and `feat/FT-001-inc-02` removed; the integration line kept until step 8.
7. `FW-REL` exits (`FW-REL-001` to `FW-REL-006`); the harness sets the column Done and the resolution (`FW-DONE-001`).
8. Records to the trunk: the owner merges the integration line into `main` once more, after checking that `git diff --name-only <main> <head> -- . ':!items'` prints nothing (records only), so that `FT-002`, the closure and the last records are on the trunk. It is covered by the `D-TRUNK` of the `G-RELEASE` Request, which must say so (`TA-3`). `PRV-4` is run again on `main` after it. Whether the integration line is then removed is the `D-CLEANUP` of the same Request.

**Post-release verification checks** (`FW-REL-003`; QA, `FW-REL` activity 4):

| ID | Check | Runs on | Pass |
|---|---|---|---|
| `PRV-1` | The command of `SC-F-24` (version 2 text, kept in [criteria.md](criteria.md)), the `column` of `items/FT-002/item.md`, and the Follow-ups section of `items/FT-001/closure.md` | The head of the integration line after steps 3 and 4, revision recorded | As the pass condition of `SC-F-24`: the three commands succeed, `column` reads TODO, Follow-ups names `FT-002` |
| `PRV-2` | `items/FT-001/closure.md`: (a) every section of board-core §3.4 present; (b) Resolution holds `released`, a date and the `G-RELEASE` Decision ID; (c) Release names the RC revision, the `main` revision after step 2 and who executed the integration; (d) Outcome summary contains "reference item", "evaluation set" and `released` (procedure of `SC-F-21` in the answer to `Q-10`, applied to this file); (e) the six header fields (`SC-N-03`); (f) every item ID cited has a definition in the item's files (`SC-N-05`) | As `PRV-1` | (a) to (f) all hold |
| `PRV-3` | The criteria listed as "whole run" in §7.1, re-run on the records added after the release candidate (the `G-RELEASE` Request and Decision, sessions, touchpoints and friction since) | As `PRV-1` | Each passes as its pass condition states |
| `PRV-4` | `git diff --stat a426821 main -- docs/workflows docs/agents` | `main` after step 2, and again after step 8 | Prints nothing |

The `column` (Done) and the `resolution` of `items/FT-001/item.md` are set by the harness under `FW-DONE-001` after `FW-REL` exits, that is after these checks; no `PRV` and no criterion reads them. The withdrawn `SC-F-11` is covered by `PRV-2` for the closure only.

### 7.3 Rollback

Nothing is deployed and no data is migrated. Rollback is a `git revert` of the trunk merge by the owner (`D-ROLLBACK`); `FT-002`, created in TODO, is removed by the same revert or kept by the owner's Decision. A failed `PRV` check is noticed by QA in `FW-REL` activity 4 and goes to the owner as `D-ROLLBACK` (`LB-19`, or keep and open a bug item, `HO-02`).

### 7.4 Lines

- **Integration line.** `feat/FT-001-m0-paper-prototype`. *Chosen: this branch, because the commands of `SC-F-14` and `SC-F-25` name it, it was created from `a426821`, still the head of `main`, and `BG-001` is integrated into it.* It already holds the item records, not the approved refinement artifacts as its first revision (`FW-PROG-001`): a gap of the rule, not of the plan.
- **Change lines.** One per increment, `feat/FT-001-inc-01` and `feat/FT-001-inc-02`, created by the owner from the head of the integration line (run protocol, `F-65`), optionally as worktrees under `.worktrees/`, merged by the owner on `G-INTEGRATE`.
- **Where records are written.** The journal, `item.md` and the rows the harness appends are written on the integration line's working tree; an increment's deliverables on its change line. The Questions of `C-2` and `C-4` are journal entries, written on the integration line.

---

## 8. Deviations

None from a Project Context rule: the Project Context states no rule that this option departs from (the check suite is run as its entry says). The run-protocol differences (agents do not commit; the owner creates lines) come from the brief's "Run by hand", not from a deviation.

## 9. Assumptions the plan rests on

| ID | Assumption | Who confirms | Used in |
|---|---|---|---|
| `TA-1` | *Settled by `BG-001` `D-06`*: `BG-001` reaches `main` without any commit of `FT-001` before `FT-001`'s `G-RELEASE` (integrated into the run trunk at `a7d12f3`, not `main`) | — | `SC-F-25`; `TR-1` |
| `TA-2` | *Settled by `BG-001` `D-06`*: `BG-001`'s `ART-CLOSURE` Outcome summary names it a first reference item of the evaluation set with its resolution | — | `SC-F-21`; `TR-2` |
| `TA-3` | Commits on the integration line after the release candidate do not void `ART-ACCEPT` (`FW-REV-ACCEPT-102`) nor break `FW-RFR-002` and `FW-RFR-101` when, between the RC and the head: (a) `git diff --name-only <RC> <head> -- . ':!items'` prints nothing; (b) `git diff --numstat <RC> <head> -- items/FT-001/friction-log.md items/FT-001/metrics.md` shows 0 deleted lines; (c) `git diff --quiet <RC> <head> -- items/FT-001/change-log.md` exits 0. QA checks it when it requests `G-RELEASE`, and the owner before each trunk integration (steps 2 and 8 of §7.2). The `G-RELEASE` Decision names both the RC and the head checked (as `BG-001` `D-06`) | Human owner, at `G-PLAN` | `OB-5`; `F-98`; §7.2 |
| `TA-4` | A working day of the owner is 8 hours, so the 4.5-day threshold of `SC-F-15` is 36 hours of owner time for both items | Human owner, at `G-PLAN` | `SC-F-15`; `C-3`; [metrics.md](metrics.md) Owner time |
| `TA-5` | Provisional answer to `Q-09` (non-blocking, open): option 1, the Code writer does not object to the contract or the delivery shape. The Code writer of `INC-01` answers `Q-09` on this version and on `ART-PLAN` version 1 before claiming (`FW-QST-006`); an objection is handled as a contract or plan amendment (`AG-ARCH-102`), or `D-AMEND-OPTION` if it changes the option | Human owner, at `G-PLAN` (`FW-QST-005`) | §5; [plan.md](plan.md) |

## 10. Decision

Filled at `G-PLAN`.
