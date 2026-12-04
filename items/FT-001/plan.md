# `ART-PLAN` FT-001: Validate the harness specifications on real work (M0)

| | |
|---|---|
| **Artifact** | `ART-PLAN` (feature-workflow §2.10) |
| **Item** | `FT-001` |
| **Version** | 1.1 (`D-14`, see §7) |
| **Status** | `ready` (AR-2, 2026-12-04); baselined at `G-PLAN` |
| **Author** | Architect, manual-run session AR-2. The status table rows are the Code writer's once `FW-PROG` starts; the role that integrates an increment sets `integrated` |
| **Date** | 2026-12-04 |
| **Based on** | `ART-RFC` version 2, [rfc.md](rfc.md) (`ready`, option `OPT-B` recommended); `ART-CRITERIA` version 4 (`approved`, `D-12`, `c44bf9d`); `ART-PRODUCT` version 3 (`approved`, `D-08`); `ART-DESIGN`: none (`D-03`); `BG-001` `D-06`; repository at `28ac3ad` |

**What remains is records, not code.** Since `G-SCOPE`, `FT-001` has two deliverables left to build (the completed baseline and friction log; the Draft v3 change log) and three owner decisions to obtain (adoption, verdict, budget checkpoint when reached). The rest of the item is the run itself: sessions write Handoffs, the harness records answers and measures, `BG-001` reaches Done, and the closure and `FT-002` follow release. This plan breaks the recommended option `OPT-B` into two increments; §8 gives the breakdown if the owner chooses `OPT-A` at `G-PLAN`.

**Consultations of `FW-REF-PLAN`** (§3.3.5, architect procedure B.2). *Chosen: no new Question*, because: Code writer (size and order): `Q-09` is open and non-blocking; this plan proceeds on its provisional assumption (`TA-5` of [rfc.md](rfc.md) §9), and the Code writer of `INC-01` answers it before claiming. QA (earliest verification point): answered for every `must` row in QA-7's continuation of `Q-10` ("When can each row be true"), which [trace.md](trace.md) follows. Product manager (ordering by value): no ordering choice exists, the order is forced by the dependencies below. Doc writer (documents per increment): no document can change: the specifications are frozen (`SC-F-14`) and no Project Context entry is needed (`SC-F-16`).

---

## 1. Increments

### `INC-01` Records completed to date

| Field | Value |
|---|---|
| **Scope** | (1) **`C-3`** of [rfc.md](rfc.md) §5, written as a short "Conventions (manual run)" paragraph under the title of `friction-log.md` and of `metrics.md`. (2) `friction-log.md`: row `F-61` repaired (no pipe inside a cell); an entry for each rule ID that the search of `SC-F-06` finds absent from `Where` (7 at `950cb2a`: `AG-ARCH-008`, `AG-COMMON-101`, `AG-COMMON-606`, `AG-COMMON-804`, `AG-PM-004`, `FW-GEN-006`, `FW-GEN-007`; the search is re-run on the change line's head); an entry citing `FW-RES-005` that names `FT-001` `Q-07` (`SC-F-08`); an entry naming `(<session>)` with a rule ID for each session of the sessions table whose outcome is not `exit` and that no `interruption` Handoff names (`SC-F-04`). (3) `metrics.md`: the `Phases` cell of each sessions row begins with the item ID; a cause in `Cause of stop or rework` for each non-`exit` row (`SC-F-26`); the cost statement of `C-3`; the Owner time section to `C-3` (per working day, item and column, a total per day, the hours of a working day as the `G-PLAN` Decision confirms `TA-4`); a new section "Elapsed time per column (manual run)" for both items, with entry and exit dates and the journal entry of each; the rework table to `C-3`, including the version 3 to 4 round of `ART-CRITERIA` (`D-10`, `D-11`) |
| **Dependencies** | none |
| **Cross-item preconditions** | none |
| **Criteria covered** | `SC-F-04`, `SC-F-05`, `SC-F-06`, `SC-F-08`, `SC-F-15`, `SC-F-16`, `SC-F-17`, `SC-F-19`, `SC-F-20`, `SC-F-26`; constraints on its change set and sessions: `SC-F-01`, `SC-F-02`, `SC-F-03`, `SC-F-07`, `SC-F-09`, `SC-F-14`, `SC-F-18`, `SC-F-25`, `SC-N-01`, `SC-N-02`, `SC-N-04` (see [trace.md](trace.md)) |
| **Contract elements** | `C-3` |
| **Done-when** | **DW-01-1** The search of `SC-F-06` (procedure of QA-4 in `Q-07`) over both journals at the head of the change line finds no rule ID absent from the `Where` column of `friction-log.md` (inspection by script; output in `ART-TEST`).<br>**DW-01-2** Every row of the friction table has 6 cells and non-empty `Where`, `What happened`, `Cost`, `Proposed change`: `awk -F'\|' '/^\| .F-/{if(NF-2!=6) print $2}' items/FT-001/friction-log.md` prints nothing, and the same check of the four columns finds no empty or "—" cell.<br>**DW-01-3** The check of `SC-F-04` on the sessions table at the head: 0 unmatched sessions (inspection, list in `ART-TEST`).<br>**DW-01-4** The check of `SC-F-08`: every Question citing `FW-RES-005` named in an entry whose `Where` cites it (inspection).<br>**DW-01-5** `metrics.md`: every sessions row's `Phases` cell begins with `FT-001` or `BG-001`; every non-`exit` row has `item`, `harness` or `environment` in its cause cell; each section heading carries "(manual run)"; the 14 cells of `SC-F-19` hold a value or "not known" with a reason (cost only) (inspection, checklist in `ART-TEST`).<br>**DW-01-6** Owner time: one row per working day and item from 2026-12-03 to the last working day the harness has recorded, a total per day, and the hours of a working day stated (inspection).<br>**DW-01-7** The count check of `SC-F-17`: 0 differences, 0 unsupported rows (inspection).<br>**DW-01-8** The commands of `SC-F-14`, `SC-N-01` and `SC-N-02` print nothing; the check suite exits 0 under `sh`.<br>**DW-01-9** `git diff --name-only <base> HEAD` on the change line lists only `items/FT-001/metrics.md`, `items/FT-001/friction-log.md` (and the plan's status row, `FW-PROG-IMPL-001`), plus the increment's own records written on the change line: its `ART-CHANGE` and `ART-TEST` (`change-INC-0n.md`, `test-INC-0n.md`), its `ART-REVIEW` reports (`review-INC-0n-*.md`), the Evidence and Status cells of `items/FT-001/trace.md`, and files under `items/FT-001/evidence/` (amended by `D-14`), where `<base>` is the fork point of the change line (`git merge-base`), not a fixed revision (`F-108`) |
| **Documentation to update** | none: the specifications are frozen (`SC-F-14`, `D-04` (1)) and no Project Context entry changes |
| **Labels** | not `user-facing`, not `security-sensitive` |
| **Areas expected to change** | `items/FT-001/metrics.md`, `items/FT-001/friction-log.md` |
| **Estimated size** | 60 to 150 changed lines (within `P-INCREMENT-SIZE`, 400) |

### `INC-02` Change log, adoption and verdict

| Field | Value |
|---|---|
| **Scope** | (1) **`C-1`**: `items/FT-001/change-log.md`, every friction entry from `F-01` to the cutoff dispositioned, one subsection per file of `ls docs/workflows docs/agents docs/prd.md`, and the prevention actions 2 to 4 of `BG-001` that `BG-001` `D-06` carries (`Sources` `BG-001 D-06 PA-n`). (2) **`C-2`** and **`C-4`**: the adoption Question and the verdict Question, raised together in [journal.md](journal.md) once the change log is complete as proposed; after the adoption Decision, the `Adopted by` cells filled. (3) The records re-checked at the head: done-when entries DW-01-1 to DW-01-7 repeated, cells found wrong corrected following the conventions `INC-01` wrote into the two files; the sum of recorded owner time compared with the 4.5-day threshold of `SC-F-15` and stated in `ART-TEST` |
| **Dependencies** | `INC-01` |
| **Cross-item preconditions** | `P-1` (`BG-001` Done) before the claim; `P-2` (adoption Decision) before the hand-off to review. See §4 |
| **Criteria covered** | `SC-F-10`, `SC-F-12`, `SC-F-13`, `SC-F-21`, `SC-F-22`, `SC-F-23`, `SC-N-03`, `SC-N-05`; re-checked: `SC-F-04` to `SC-F-06`, `SC-F-08`, `SC-F-15`, `SC-F-17`, `SC-F-19`, `SC-F-26`; constraints as `INC-01` (see [trace.md](trace.md)) |
| **Contract elements** | `C-1`, `C-2`, `C-4` |
| **Done-when** | **DW-02-1** `change-log.md` has the six header fields of `C-1` and states its cutoff (inspection).<br>**DW-02-2** Each file that `ls docs/workflows docs/agents docs/prd.md` lists (16 at `28ac3ad`) has a subsection with a change table or `No change: <reason>` (command, then inspection).<br>**DW-02-3** The "Friction disposition" section has exactly one row per friction ID from `F-01` to the cutoff (script: the two ID lists are equal).<br>**DW-02-4** Every change row has at least one rule ID and one source; no `CL` ID repeats (script).<br>**DW-02-5** The adoption Decision exists in [journal.md](journal.md); every ID it adopts appears in at least one change row; every `Adopted by` cell names it (inspection, the check of `SC-F-12`).<br>**DW-02-6** The verdict Question exists in [journal.md](journal.md) with a `Recommendation` row holding exactly one of the three values and citing `friction-log.md`, `change-log.md` and `metrics.md` (inspection, the check of `SC-F-23` without the Decision).<br>**DW-02-7** DW-01-1 to DW-01-7 hold at the head.<br>**DW-02-8** As DW-01-8.<br>**DW-02-9** `git diff --name-only <base> HEAD` lists only `items/FT-001/change-log.md`, `items/FT-001/metrics.md`, `items/FT-001/friction-log.md` (and the plan's status row), plus the increment's own records written on the change line: its `ART-CHANGE` and `ART-TEST` (`change-INC-0n.md`, `test-INC-0n.md`), its `ART-REVIEW` reports (`review-INC-0n-*.md`), the Evidence and Status cells of `items/FT-001/trace.md`, and files under `items/FT-001/evidence/` (amended by `D-14`) |
| **Documentation to update** | none, as `INC-01` |
| **Labels** | not `user-facing`, not `security-sensitive` |
| **Areas expected to change** | `items/FT-001/change-log.md` (new); `items/FT-001/metrics.md` and `items/FT-001/friction-log.md` (cells found wrong); entries of `items/FT-001/journal.md` written on the integration line (§5) |
| **Estimated size** | 270 to 400 changed lines (estimated: about 140 disposition rows, 16 subsections, 40 to 70 changes, header, re-check corrections). **Contingency (`FW-REF-PLAN-002`, `TR-9`):** the Code writer counts the friction entries up to the cutoff before writing; when the estimate passes 400, it proposes a plan amendment splitting the increment in two by area (`INC-02` for `docs/workflows/`, a new `INC-03` for `docs/agents/` and `docs/prd.md`, with `C-2` and `C-4` in the second), which the Architect approves alone (`AG-ARCH-102`: no scope or contract change) |

---

## 2. Dependency graph and critical path

```
G-PLAN ──> INC-01 ──> G-INTEGRATE ──┐
                                    ├──> INC-02 ──(P-2)──> G-INTEGRATE ──(P-3)──> FW-REV-ACCEPT ──> G-RELEASE ──> FW-REL ──> Done
BG-001: FW-REL ──> closure ──> Done ┘ (P-1)
```

- **Graph.** `INC-01` → `INC-02`. No cycle; every dependency is an `INC` ID of this plan. `P-1` is a cross-item precondition, not an `INC` dependency (§2.10 allows only `INC` IDs, `F-113`).
- **Critical path.** `INC-01`, `INC-02`; then acceptance. `INC-01` satisfies criteria end to end at the first position (`AG-ARCH-009`).
- **Parallel groups.** Group 1: `INC-01`, alongside `BG-001`'s closure and move to Done (another item, disjoint files: `BG-001` writes only under `items/BG-001/`). Group 2: `INC-02`. `INC-01` and `INC-02` overlap in `metrics.md` and `friction-log.md`; they are ordered (`AG-ARCH-010`).
- **Expected waits.** `G-INTEGRATE` twice (policy `human`, §5); the adoption answer inside `INC-02` (the Code writer keeps the claim with an `interruption` Handoff); the verdict answer before acceptance; `BG-001` Done before `INC-02`.

## 3. Status table

| Increment | Status | Claim | Change line | `ART-CHANGE` | Review round | Last change |
|---|---|---|---|---|---|---|
| `INC-01` | `integrated` (`D-16`, 2026-12-04: merged into the integration line at `8677731`, reviewed revision `dd08e26`) | claim of CW-5 released | `feat/FT-001-inc-01`, created by the harness from `640cc26` | [change-INC-01.md](change-INC-01.md), [test-INC-01.md](test-INC-01.md) | 0 | 2026-12-04 |
| `INC-02` | `in-review` (set by the Code writer at exit, `FW-PROG-TEST-008`; head revision to be recorded by the harness); round 2 rework by CW-8 | claim of CW-8 (round 2 rework), released by its exit Handoff (CW-7 released by its exit Handoff, CW-6 by its `interruption` Handoff) | `feat/FT-001-inc-02`, created by the harness from `f59315d` | [change-INC-02.md](change-INC-02.md), [test-INC-02.md](test-INC-02.md) | 0 | 2026-12-04 |

## 4. Cross-item preconditions and owner-decision timings

What the acceptance of `FT-001` needs from outside its increments, with who provides it and by when. QA checks `P-1` to `P-4` before claiming `FW-REV-ACCEPT`; a precondition not met leaves the rows that read it `pending`, and `FW-REV-ACCEPT-003` cannot be met (`F-113`: the entry criteria of `FW-REV-ACCEPT` do not list them).

| ID | Precondition | Provided by | Due | Criteria | Source |
|---|---|---|---|---|---|
| `P-1` | `BG-001` is Done: `column` Done, `resolution` a declared value with its date, `items/BG-001/closure.md` complete with the Outcome summary statement of `BG-001` `D-06` ("reference item", "evaluation set", the resolution) | `BG-001`'s Code writer (closure) and the harness (Done) | Before `INC-02` is claimed, hence before acceptance | `SC-F-10`, `SC-F-21`; `SC-F-19` (`BG-001`'s columns complete) | QA-7 (answer to `Q-10`); `F-113`; `BG-001` `D-06` |
| `P-2` | The owner's adoption Decision (`C-2`) | Human owner, answering the adoption Question of `INC-02` | Before `INC-02` is handed to review | `SC-F-12` | `D-12`; [rfc.md](rfc.md) `C-2` |
| `P-3` | The owner's verdict Decision (`C-4`), after the agent's recommendation | Human owner, answering the verdict Question of `INC-02`; recommended in the same answer as `P-2`, at the latest before `FW-REV-ACCEPT` is claimed | Before acceptance | `SC-F-22`, `SC-F-23` | `D-12`; [rfc.md](rfc.md) `C-4` |
| `P-4` | Owner time recorded per working day and item, with the hours of a working day; when the cumulative total passes 4.5 working days (36 hours under `TA-4`), a Decision of the owner recording a stop and a re-plan before any further phase work | Human owner (states the time); the harness (appends a row by the end of each working day, `C-3`; compares the total with 36 hours at each append and raises the checkpoint) | Every working day until the date of `ART-ACCEPT` | `SC-F-15`, `SC-F-19` | `D-10`; `TA-4`; `F-104` |
| `P-5` | Freeze window: no harness write to `metrics.md` or `friction-log.md` between an increment's hand-off to review and its integration | The harness | During each review round of `INC-01` and `INC-02` | `TR-4`; `FW-REV-002` | [rfc.md](rfc.md) `C-3` |
| `P-6` | `Q-09` answered by the Code writer of `INC-01` before it claims | Code writer | Before `INC-01` is claimed (`FW-QST-006`) | — (`TA-5`) | [rfc.md](rfc.md) §9 |

**Recorded today (`28ac3ad`).** Owner time: 2026-12-03, 1.5 h (both items); 2026-12-04 not recorded. At the provisional 8 hours, 1.5 h is 0.19 of 4.5 working days.

## 5. Integration rules

- **Integration policy.** `human` (`FW-REF-PLAN-103`): each increment's integration needs a `G-INTEGRATE` Decision naming its revision. The owner may set `delegated` at `G-PLAN` (`AG-ARCH-101`: the Architect does not).
- **Integration line.** `feat/FT-001-m0-paper-prototype` (exists; [rfc.md](rfc.md) §7.4). The trunk is `main`.
- **Change lines.** `feat/FT-001-inc-01`, `feat/FT-001-inc-02`, created by the owner from the head of the integration line when the increment is claimed; worktrees allowed (as `BG-001`).
- **Keeping up.** The Code writer merges the integration line into its change line before the hand-off to review (`FW-PROG-IMPL-002`), resolving the harness's appended rows under `C-3`; the freeze window `P-5` keeps the reviewed revision mergeable until integration. If `main` moves, the owner merges it into the integration line (`FW-PROG-105`); a conflict becomes a plan amendment.
- **Where records go.** Journal entries (including the Questions of `C-2` and `C-4`), `item.md` and the harness's appended rows are written on the integration line's working tree; an increment's deliverables on its change line.
- **Check suite.** `for c in checks/*.sh; do sh "$c" || exit 1; done`, under `sh`, on each change line's head (`FW-PROG-TEST-003`) and on the integration line after each integration (`FW-REV-004`).
- **Pre-release verification.** As [rfc.md](rfc.md) §7.1: QA reads the files at the reviewed revision and runs the `command` criteria; no build or preview. Acceptance reads the release candidate; commits after it follow `TA-3`.

## 6. Complexity class re-evaluated (`FW-REF-PLAN-007`)

**M, unchanged** (`D-07`, confirmed by `D-08` and `D-12`). L triggers: `L1` false (2 increments, `P-L-INCREMENTS` 5; 3 under the contingency of `INC-02`); `L2` false (no deployable component); `L3` false (`change-log.md` is a new format and `metrics.md` changes additively: no existing contract changes incompatibly); `L4` false (no persisted data migrated); `L5` false (every change is revertible). S conditions: `S1` false (two increments), so the class is M, not S. Phases collapsed or skipped by the class: `FW-REF-DESIGN` skipped (not user-facing, `D-03`, confirmed by `D-08`); the plan review is not run (class M, no `EXT-REFINEMENT` step declared, `FW-REF-PLAN-104`); single-author mode not allowed (class M).

## 7. Amendment history

| Version | Date | Decision | Change |
|---|---|---|---|
| 1.1 | 2026-12-04 | `D-14` (owner, `deviation`: amended by the owner without an Architect session) | `DW-01-9` and `DW-02-9`: the allowed file list also names the increment's own records on the change line (`ART-CHANGE`, `ART-TEST`, `ART-REVIEW`, `ART-TRACE` cells, evidence files). Answers `F-QA-01` of QA-10 and observation (a) of `Q-09` (CW-5); applied by the harness |

## 8. Variant if the owner chooses `OPT-A` at `G-PLAN`

Then the plan has one increment and the records work is the harness's:

- **`INC-01` (`OPT-A`) Change log, adoption and verdict**: the scope, done-when entries, size and preconditions of `INC-02` above, with `C-3` added to its contract elements and DW-01-1 to DW-01-7 as done-when entries checked on records the harness completed; dependencies none; cross-item preconditions `P-1`, `P-2`.
- **Before it is claimed**, the owner, as the harness, completes `friction-log.md` and `metrics.md` to `C-3` (the scope of `INC-01` above), outside any increment.
- [trace.md](trace.md) then reads `INC-01` wherever it reads `INC-01` or `INC-02`. The `G-PLAN` Decision names this section to choose it; no new planning session is needed.
