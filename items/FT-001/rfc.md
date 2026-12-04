# `ART-RFC` FT-001: Validate the harness specifications on real work (M0)

| | |
|---|---|
| **Artifact** | `ART-RFC` (feature-workflow §2.9) |
| **Item** | `FT-001` |
| **Version** | 1 |
| **Status** | `draft`: `FW-REF-TECH` is interrupted. Four `must` criteria cannot be met as worded (§4, rows marked **LB-07**), so the recommended option cannot meet every `must` criterion (`FW-REF-TECH-104`); the Architect stopped under `AG-ARCH-201` and proposed an amendment in `RQ-04` |
| **Author** | Architect, manual-run session AR-1 |
| **Date** | 2026-12-04 |
| **Based on** | `ART-PRODUCT` version 3 and `ART-CRITERIA` version 2, both `approved` at `G-SCOPE` (`D-08`, baselined at `97170d0`); `ART-BRIEF` version 3; `ART-DESIGN`: none (`D-03`, confirmed by `D-08`); `ART-JOURNAL` up to `D-08`; [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md); repository at `dfce193` |

**Why a full RFC.** The item is class M (`D-07`, confirmed at `G-SCOPE` by `D-08`). `FW-CPX-004` makes `FW-REF-TECH` "Required; at least two options" for class M, and only class S omits the sections marked (M, L) in §2.9 (`FW-CPX-004`, column S). No rule allows a short RFC for class M. Sections that have nothing to say say so with a reason (`FW-ART-008`).

**IDs used here.** `OPT-A`, `OPT-B`: options. `C-n`: elements of the shared contract. `PRV-n`: post-release verification checks. `TR-n`: risks. `TA-n`: assumptions the plan rests on, for the owner to confirm. `CL-nn`: changes of the Draft v3 change log (defined by `C-1`). No rule of `FW-TRC-001` defines these kinds (same gap as `F-10`).

---

## 1. Context and constraints

### 1.1 What the feature touches, as it is today

Every statement was checked in this session at `dfce193`, unless it says otherwise.

| Part | Current state | Source |
|---|---|---|
| Kind of system | No software. The item's deliverables are Markdown records under `items/FT-001/` and the item's own journal entries; the specifications are frozen (`D-04` (1), `OS-08`) | [product.md](product.md) §4, §8.2; [brief.md](brief.md) Known constraints |
| Friction log | [friction-log.md](friction-log.md): 81 entries at `dfce193`, `F-01` to `F-81` (86 at `b5f9620`, a harness commit made during this session that adds `F-82` to `F-86`), in one table of six columns (`ID`, `Where (phase, rule)`, `What happened`, `Cost`, `Proposed change`, `Cause`), followed by a "Recurrences" section in prose. No `Cost` cell is empty or "—". Row `F-61` splits into 7 cells because a pipe character sits inside one of its cells. Written by the owner acting as the harness (file header) | script over the file in this session; lines 89 to 101 |
| Rule IDs not yet logged (`SC-F-06`) | The search of `SC-F-06` over both journals finds 7 rule IDs absent from every `Where` cell: in `FT-001`, `AG-COMMON-101`, `AG-COMMON-606`, `AG-PM-004`, `FW-GEN-006` (from `Q-07`); in `BG-001`, `AG-COMMON-003`, `AG-COMMON-606`, `AG-COMMON-804` (from the `BW-REF-RCA` interruption Handoff of CW-1) | script in this session; same result as QA-4's note 1 (Handoff `FW-REF-CRITERIA` exit, Known issues (1)) |
| Baseline of measures | [metrics.md](metrics.md): Sessions (11 rows, both items mixed, no `Item` column; `Cost` not reported, tokens instead), Human touchpoints (4 rows), Rework rounds (2 rows, with `LB` ID and counted entry), Owner time ("Not yet recorded"). No table of elapsed time per column, none of owner time per column. Each section heading carries "(manual run)" | file as stored |
| Change log, closure | `items/FT-001/change-log.md` and `items/FT-001/closure.md` do not exist (named by [criteria.md](criteria.md), reading guide) | `ls items/FT-001` |
| `BG-001` | In Progress, `INC-01` planned (fix the row `PRD-LRN-03` of `docs/prd.md`, add `checks/prd-evaluation-set.sh` as the first standing check, add the "Check suite and standing checks" entry of the Project Context; `BG-001` `D-03`). Its change line `fix/BG-001-inc-01` exists as a worktree and was created from `feat/FT-001-m0-paper-prototype` at `dfce193`, so it **contains `1172124`, the first commit of `FT-001`**. Since then, CW-3 implemented `INC-01` ([metrics.md](metrics.md) row CW-3), and the harness recorded that `feat/FT-001-m0-paper-prototype` plays the trunk for that change line: the fix reaches `main` only when the owner merges the run (`F-86`) | [items/BG-001/item.md](../BG-001/item.md) `column`, `increments`; `git merge-base`, `git branch --list --contains 1172124 fix/BG-001-inc-01`, `git worktree list` |
| `BG-001` closure | No record of `BG-001` mentions that its `ART-CLOSURE` must name it a reference item of the evaluation set (`D-07` (3) is a Decision of `FT-001`) | `grep -i "reference item"` over `items/BG-001/*.md`: only the bug text |
| Trunk | `main` is `a426821` (Draft v2) and contains no commit of either item; `PROJECT-CONTEXT.md` does not exist on `main` (added on the branch by `4f49c13`) | `git rev-parse main`; `SC-F-25` command printed nothing; `git ls-tree --name-only main` |
| Frozen specifications | No file of `docs/workflows/` or `docs/agents/` changed since `a426821` | `SC-F-14` command printed nothing |
| Journals as stored | `SC-N-04` command on `items/FT-001/journal.md` prints nothing. On `items/BG-001/journal.md` it prints one line: the `Routed to` field of `BG-001` `Q-01`, rewritten by CW-1 in `2675b2c` when it rerouted the Question. Board-core §3.3 allows that update (routing field), but the command excludes only lines starting `Routed to instance`, the field name `FT-001` uses | `git log -p` commands of `SC-N-04`, run in this session |
| Records free of secrets and addresses | `SC-N-01` and `SC-N-02` commands: no output, exit status 1 | run in this session |
| Project Context | No check suite yet ("Not yet provided"); `BG-001` `D-03` makes `checks/*.sh` the check suite once `BG-001`'s `G-RELEASE` approves it. No release procedure. Parameters at their defaults: `P-INCREMENT-SIZE` 400 changed lines, `P-L-INCREMENTS` 5. No architectural style (none applies to records) | [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md); feature-workflow §4.9 |
| Run protocol | Agents run no state-changing git command; the owner, as the harness, creates lines, commits and merges (`F-65`, `F-74`; every Handoff of the run, "Location") | [friction-log.md](friction-log.md); [journal.md](journal.md) |

### 1.2 Constraints

| Constraint | Source |
|---|---|
| No specification file is edited; changes are listed in the change log and applied by `FT-002` | `D-04` (1); `OS-03`, `OS-08`; `SC-F-14` |
| Run by hand: sessions are launched by the owner, who also records the measures and the journal transitions | [brief.md](brief.md) Known constraints |
| Records are Markdown files under `items/<ID>/`, `journal.md` append-only | `PRD-STO-06`; `SC-N-04` |
| Owner time budget: 4.5 days for both items; above it, stop and re-plan | `A-6`, `D-07` (2); `SC-F-15` |
| Nothing reaches the trunk before `G-RELEASE`; the owner merges | [brief.md](brief.md) Known constraints (Git); `SC-F-25` |
| The paths `items/FT-001/change-log.md`, `closure.md`, `metrics.md`; the branch name `feat/FT-001-m0-paper-prototype` and the commit `1172124` are written into the commands of the criteria | [criteria.md](criteria.md) reading guide, `SC-F-14`, `SC-F-25` (approved choice (b) of `RQ-03`) |
| The first-reference-item statement sits in the Outcome summary of each item's `ART-CLOSURE` | `A-7`, `D-07` (3); `SC-F-21` |
| `FT-002` is created at closure with the change log as its input | `IS-11`, `SCN-18`; `SC-F-24` |
| The verdict is the owner's Decision, prepared by an agent's recommendation | `D-04` (2); `SC-F-22`, `SC-F-23` |
| `FT-001` cannot reach Done before `BG-001` | `GL-01`; `SC-F-10` |

---

## 2. Options

The question both options answer: who produces the records the criteria still need, and through which steps, from `G-PLAN` to closure. Both use the same lines (§7.4), the same shared contract (§5) and the same release steps (§7.2).

### `OPT-A`: the harness completes the records; one increment for the change log and the verdict (least change)

**Summary.** The friction log and the baseline stay what their headers say they are: records kept by the owner acting as the harness. The owner completes them to the conventions of `C-3` outside any increment (the missing friction entries, row `F-61`, the owner-time and per-column tables, the per-item split). One increment, written by the Code writer, produces the change log (`C-1`), the adoption Question (`C-2`) and the verdict recommendation (`C-4`), after `BG-001` is Done.

| `must` criterion | Assessment |
|---|---|
| `SC-F-03` | met: the harness records each answer verbatim, as it has done for `RQ-01` to `RQ-03` |
| `SC-F-04`, `SC-F-05`, `SC-F-06` | met, by the owner's completion of the friction log under `C-3`; checked first at acceptance |
| `SC-F-09` | met: already true (`BG-001` created 2026-12-03, type `bug`, links `FT-001`) |
| `SC-F-10` | met: the increment starts after `BG-001` is Done (dependency) |
| `SC-F-11` | **not met as worded**: true only after `FW-REL` and `FW-DONE`, while `FW-REV-ACCEPT-003` needs it `met` before `G-RELEASE` (§4, `RQ-04`) |
| `SC-F-12`, `SC-F-13` | met by the increment (`C-1`, `C-2`) |
| `SC-F-14` | met: no area of the plan is under `docs/workflows/` or `docs/agents/` |
| `SC-F-15` | met if the owner records owner time (`C-3`); the record work itself adds owner time against the budget |
| `SC-F-19` | met, by the owner's completion of `metrics.md`, on records to the release candidate; the columns after it by `PRV-3` |
| `SC-F-21` | **not met as worded** for `FT-001`'s closure (as `SC-F-11`); met for `BG-001`'s if `TA-2` holds |
| `SC-F-22` | met by the increment (`C-4`) |
| `SC-F-24` | **not met as worded**: `FT-002` is created in `FW-REL` (§4, `RQ-04`) |
| `SC-F-25` | met if `TA-1` holds |
| `SC-N-04` | **not met as worded** by any option: the history of `items/BG-001/journal.md` already gives output (§1.1) |

- **Risks.** The owner does several hours of record work (estimated, not measured: the owner time of the run is not recorded yet), which counts against the budget of `SC-F-15`. No independent role reads the completed records before acceptance, so a defect found there sends the item back through `LB-13` at the end of the run. Fewer sessions run from a role file, which is what the brief wants to observe (BRIEF:Problem).
- **Relative effort.** Lowest in sessions: 1 Code writer session, 3 review sessions, 1 `G-INTEGRATE`. Highest in owner time.
- **Reversibility.** Full: every change is a git commit on the item's lines.
- **Effect on existing contracts.** None: the journal and record formats of Draft v2 are kept; `metrics.md` gains sections and a column (additive).
- **When `OPT-A` is the better choice.** When the owner prefers to keep measures and friction as harness records, as the automated harness will (the runtime records sessions, `PRD-RUN`), and values fewer sessions over owner time.

### `OPT-B`: the records are completed in a reviewed increment; the harness keeps appending (recommended)

**Summary.** The boundary moves: the one-time completion of the records becomes an increment, implemented by a Code writer and reviewed by three other instances, while the harness keeps appending raw rows (sessions, touchpoints, friction copied from Handoffs) under the same conventions (`C-3`). A second increment, after `BG-001` is Done, produces the change log, the adoption Question and the verdict recommendation.

Delivery shape (informative; `ART-PLAN` fixes it in `FW-REF-PLAN`):

| Expected increment | Scope | Criteria | Areas | Depends on | Size (estimated) |
|---|---|---|---|---|---|
| Records completed to date | `metrics.md` and `friction-log.md` brought to `C-3`: the 7 missing rule IDs, a `FW-RES-005` entry naming `FT-001` `Q-07`, the non-`exit` sessions named, row `F-61`, the `Item` column, the owner-time and per-column tables (owner time asked of the owner by a Question), the cost statement, the rework citations | `SC-F-04`, `-05`, `-06`, `-08`, `-15`, `-16`, `-17`, `-19`, `-20`, `-26` | `items/FT-001/metrics.md`, `items/FT-001/friction-log.md` | none: starts after `G-PLAN`, alongside `BG-001` | 120 to 220 changed lines |
| Change log and verdict recommendation | `change-log.md` (`C-1`) over every friction entry up to the cutoff; the adoption Question (`C-2`); records re-checked to date; the verdict Question (`C-4`) | `SC-F-12`, `-13`, `-14`, `-22`, `-23`, `SC-N-03` | `items/FT-001/change-log.md` (new); entries of `journal.md`; record cells found wrong by the re-check | the first increment; `BG-001` Done | 250 to 380 changed lines |

| `must` criterion | Assessment |
|---|---|
| `SC-F-03` | met, as `OPT-A` |
| `SC-F-04`, `SC-F-05`, `SC-F-06` | met by the first increment, reviewed; the harness keeps them true for later rows under `C-3`; the second increment re-checks |
| `SC-F-09`, `SC-F-10`, `SC-F-14` | met, as `OPT-A` |
| `SC-F-11`, `SC-F-24` | **not met as worded**, as `OPT-A` |
| `SC-F-12`, `SC-F-13`, `SC-F-22` | met by the second increment |
| `SC-F-15` | met if the owner gives the owner time (Question of the first increment) and the harness appends it daily (`C-3`) |
| `SC-F-19` | met by the first increment on records to date, kept by the harness, re-checked by the second; the columns after the release candidate by `PRV-3` |
| `SC-F-21` | **not met as worded** for `FT-001`'s closure; met for `BG-001`'s if `TA-2` holds |
| `SC-F-25` | met if `TA-1` holds |
| `SC-N-04` | **not met as worded**, as `OPT-A` |

- **Risks.** More sessions: about 2 Code writer sessions, 6 review sessions and 2 `G-INTEGRATE` against `OPT-A`'s 1, 3 and 1 (about 0.6M more tokens, estimated from the 129k to 287k per session of [metrics.md](metrics.md)). The harness and the first increment write the same two files, so updating the change line from the integration line can conflict (`TR-4`). The owner-time values still come from the owner.
- **Relative effort.** Medium in sessions; low in owner time beyond launching sessions and answering two Questions.
- **Reversibility.** Full, as `OPT-A`.
- **Effect on existing contracts.** As `OPT-A`.
- **When `OPT-A` would be better than `OPT-B`.** See `OPT-A`. `OPT-B` is worse when the session cost matters more than the owner's time, or when the records are expected to need little completion.

### Declined variants (kept so they are not proposed again as an oversight, `AG-ARCH-002`)

| Variant | Why declined | When it would be better |
|---|---|---|
| One closing increment after `BG-001` is Done, holding everything of `OPT-B` | Estimated at 370 to 600 changed lines, above `P-INCREMENT-SIZE` (400); nothing is reviewed before the end; one large review round | If `BG-001` reaches Done before `G-PLAN` is approved and the records need little completion |
| A new integration line created from `main` | The commands of `SC-F-14` and `SC-F-25` name `feat/FT-001-m0-paper-prototype` and `1172124`; the records would have to move | If the criteria did not name the branch |
| A check script under `checks/` that runs the `command` criteria on every increment (the linter of `F-61`) | No criterion asks for it (`AG-ARCH-003`); several criteria hold only at the end (`SC-F-24`), so they cannot be standing checks | If `FT-002` or `M2` adopts item-file validation |

---

## 3. Recommendation

**`OPT-B`.** Rationale, by criterion:

- The criteria about the records are the largest group of `must` criteria still open (`SC-F-04`, `SC-F-05`, `SC-F-06`, `SC-F-15`, `SC-F-19`), and they failed once already on records nobody re-read (`F-71`, `F-73`). `OPT-B` gets them reviewed by three instances before acceptance instead of found at acceptance (`LB-13`).
- `SC-F-15` (budget): `OPT-B` moves the record work from the owner to a Code writer session; the owner's part is to answer for the owner time.
- BRIEF:Problem asks whether an agent can work from its role file; `OPT-B` gives the Code writer two increments of the kind the workflow expects.
- `SC-F-12`, `SC-F-13`, `SC-F-22`, `SC-F-23` are met by the same increment in both options.

**What it gives up.** About 4 more sessions than `OPT-A`, a second `G-INTEGRATE`, and a risk of merge conflicts on two shared files (`TR-4`). Neither option meets the four criteria marked **LB-07** in §4 as they are worded; `RQ-04` proposes the amendment.

**Fewest new concepts (`AG-ARCH-003`).** Neither option adds a component, dependency, pattern or technology; `OPT-B` adds one increment, justified above by criterion IDs. Reused as they are (`AG-ARCH-005`): the Draft v2 journal entry types, the friction-log columns, the `metrics.md` sections, the lines of the run.

**Component boundaries (`AG-ARCH-004`).** No architectural style applies to records; each file is a component with one writer per part.

| File | Responsibility | Consumes | Consumed by | Dependency direction |
|---|---|---|---|---|
| `friction-log.md` | Every friction point met, with where, what, cost, proposed change, cause | Handoffs, Questions, sessions | `change-log.md`, QA, `FT-002` | Cites journal entries; nothing cites it back except the change log |
| `metrics.md` | The baseline: sessions, touchpoints, owner and elapsed time, rework, stops with cause | Journal entries, session data from the harness, owner statements | QA, the verdict, `M2` (`BC-VER-003`) | Cites journal entries and friction IDs |
| `change-log.md` (new) | The adopted changes for Draft v3, per specification file | `friction-log.md`, adoption Decisions | `FT-002`, the verdict, QA | Cites friction IDs and Decisions; never cited by the friction log |
| `journal.md` | Questions, Decisions, Requests, Handoffs | Owner answers | Every role | Unchanged format (Draft v2) |

**Failure, retry, timeout, undo, detection (`AG-ARCH-008`).**

- *Partial failure.* A session that ends mid-increment leaves its work in the change line's working tree; the owner commits it, and the next instance resumes from the Handoff (`FW-RES-004`). An owner answer that is late (owner time, adoption, verdict) makes the Code writer write an `interruption` Handoff; nothing is assumed (`FW-HUM-005`).
- *Retry.* The record checks are read-only commands and inspections, safe to repeat. Adding a friction entry is not: before adding one, the writer searches the `Where` column for the rule ID (`C-3`).
- *Timeout.* None: nothing runs unattended.
- *Undo.* Before release, revert the merge of an increment on the integration line. After release, revert the trunk merge (§7.3).
- *Detection after release.* `PRV-1` to `PRV-4` (§7.2).

---

## 4. Criteria coverage

How `OPT-B` satisfies each of the 31 `active` criteria. "First increment" and "second increment" are the rows of the delivery shape in §2. **LB-07** marks a `must` criterion that no option meets as worded; `RQ-04` proposes the amendment.

| Criterion | Priority | How it is satisfied |
|---|---|---|
| `SC-F-01` | should | Each session that claims writes a Handoff (`AG-COMMON-301`); the harness commits each session (`F-15`). Checked at acceptance on the records to the release candidate, then by `PRV-3` |
| `SC-F-02` | should | The harness records each column change in the journal and commits it. As `SC-F-01` |
| `SC-F-03` | must | The harness records each answer verbatim in the Request and a Decision citing it (`C-2`, `C-4` for the two Questions to come). Answers after the release candidate (`G-RELEASE`) by `PRV-3` |
| `SC-F-04` | must | First increment: each non-`exit` session of the sessions table named in a friction entry as `(QA-2)` with a rule ID; then the harness under `C-3` |
| `SC-F-05` | must | First increment: row `F-61` repaired; `C-3` keeps four columns non-empty |
| `SC-F-06` | must | First increment: entries for the 7 rule IDs of §1.1; then the copy rule of `C-3`; re-checked by the second increment |
| `SC-F-07` | should | Each `interruption` Handoff names its block. The pass condition admits a `Q-nn` ID but not a Request ID, and this session's Handoff is blocked by `RQ-04`: amendment (C) of `RQ-04` |
| `SC-F-08` | should | First increment: an entry citing `FW-RES-005` that names `FT-001` `Q-07` |
| `SC-F-09` | must | Already true (§2, `OPT-A`) |
| `SC-F-10` | must | `BG-001` Done is a dependency of the second increment, so it holds before acceptance |
| `SC-F-11` | must | **LB-07.** Delivered by `FW-REL` (activity 7, closure) and `FW-DONE` (column). It cannot be `met` at `FW-REV-ACCEPT`, which `FW-REV-ACCEPT-003` requires; `ART-TRACE` has no "Verified at" value after acceptance (§2.11). Proposed: withdraw it and check the closure by `PRV-2` |
| `SC-F-12` | must | Second increment: `C-1`, `C-2` |
| `SC-F-13` | must | Second increment: `C-1`, one section per file listed by `ls docs/workflows docs/agents docs/prd.md` (16 files today) |
| `SC-F-14` | must | No increment's areas are under `docs/workflows/` or `docs/agents/`; command at each review and at acceptance |
| `SC-F-15` | must | First increment: the owner-time table (`C-3`); then the harness appends a row per working day; the owner applies the checkpoint |
| `SC-F-16` | should | `FT-001` plans no Project Context entry; the two existing ones cite `D-01` and `D-05`. First increment checks the friction side |
| `SC-F-17` | should | First increment: the rework table to `C-3`; then the harness |
| `SC-F-18` | should | No backward transition has reached 3 rounds; the harness requests `D-DISPUTE` if one does |
| `SC-F-19` | must | First increment: per-item split, elapsed and owner time per column, cost statement; second increment re-checks. The columns after the release candidate (Ready for Release, In Release) by `PRV-3` |
| `SC-F-20` | should | `C-3`: each measure section heading carries "(manual run)" |
| `SC-F-21` | must | **LB-07** for `FT-001`'s closure (as `SC-F-11`; proposed: keep it for `BG-001`'s closure only and check `FT-001`'s by `PRV-2`). `BG-001`'s closure: `TA-2` |
| `SC-F-22` | must | Second increment: `C-4` |
| `SC-F-23` | should | Second increment: `C-4` |
| `SC-F-24` | must | **LB-07.** `FT-002` is created in `FW-REL` activity 6 (`IS-11`), after acceptance. Proposed: withdraw it and check by `PRV-1` |
| `SC-F-25` | must | Nothing of `FT-001` is merged into `main` before `G-RELEASE`; `TA-1` for `BG-001`'s release |
| `SC-F-26` | should | First increment and `C-3`: a cause for every non-`exit` row |
| `SC-N-01` | should | `C-3` forbids credentials in records; command at each review and at acceptance |
| `SC-N-02` | should | `C-3` forbids e-mail addresses in records (the git author line is never copied); command as `SC-N-01` |
| `SC-N-03` | should | `C-1` header; this RFC and the plan carry the six header fields |
| `SC-N-04` | must | **LB-07.** The command prints a routing-field line of `BG-001`'s journal (§1.1); git history cannot be rewritten (`AG-COMMON-406`). Proposed: exclude every `Routed to` line |
| `SC-N-05` | should | Each author checks its cited IDs before `ready` (`AG-COMMON-604`) |

---

## 5. Shared contract

Each element is used by more than one increment, by the harness between increments, or by a consumer outside the item. Each is assigned to one increment in `ART-PLAN` (`FW-REF-PLAN-006`).

### `C-1` Layout of the Draft v3 change log

- **Name and location.** `items/FT-001/change-log.md`.
- **Format.** (1) A header table with the six fields of `FW-ART-001`: Artifact `Draft v3 change log`; Item `FT-001`; Version; Status (`draft` or `ready`); Author (role and session); Date (`SC-N-03`). (2) Section "Areas": one subsection per file that `ls docs/workflows docs/agents docs/prd.md` lists, headed by the path; under it either a table of changes or the line `No change: <reason>`. Change table columns: `id` (`CL-nn`, unique, never reused); `Change` (one sentence: what the specification will say); `Requirement IDs` (at least one rule ID as `criteria.md` defines it); `Friction IDs` (at least one `F-nn`); `Adopted by` (the owner's Decision ID; `proposed` until the adoption Decision); `Applied by` (`FT-002`, or `outside FT-002 (OS-06)` for `docs/prd.md`, `research-workflow.md` and the research companion files). (3) Section "Friction disposition": one row per friction entry up to the cutoff, with its disposition: `adopted` (with `CL` IDs), `not adopted` (with the reason), or `no specification change` (`environment` or run-protocol entries, with where they go). (4) The cutoff: the last friction ID dispositioned. Entries after it are left to `FT-002`, whose brief names them (§7.2, step 3).
- **Inputs.** `friction-log.md` up to the cutoff; the adoption Decisions (`C-2`).
- **Error cases.** A change with no rule ID or no friction ID; a friction ID adopted by a Decision and absent from every change (`SC-F-12`); an area with neither a change nor `No change` (`SC-F-13`); a `CL` ID reused.
- **Invariants.** The change log never edits the friction log and never repeats its text: it cites IDs. Every adopted friction ID appears in at least one change.
- **Example** (illustrative: the `CL` number and the Decision are not assigned yet). Under `### docs/workflows/board-core.md`: `CL-07` · "A Handoff entry carries an ID `H-nn`" · `FW-RES-005`, board-core §3.3 Handoff · `F-07` · `D-nn` · `FT-002`.
- **Compatibility.** New; first consumer `FT-002` (`SC-F-24`).

### `C-2` Adoption of friction entries

- **Name.** The adoption Question and the adoption Decision.
- **Form.** A Question to the human owner (`D-QUESTION`), raised by the Code writer of the change-log increment: it cannot choose which changes the owner adopts (`FW-QST-003` (c)). Its Context points at the "Friction disposition" section of `change-log.md` as proposed. Options: (1) adopt as proposed; (2) adopt as proposed except the IDs listed; (3) another disposition stated by the owner. The harness records the answer verbatim and a Decision of kind `other`, decided by the owner by name, whose Statement **lists every adopted friction ID explicitly** (no ranges) and cites the Question.
- **Error cases.** An answer that names no option: the Question stays `open` and nothing is assumed (`FW-HUM-005`). A Decision with ranges: QA cannot match IDs (`SC-F-12`).
- **Invariants.** Every `Adopted by` cell of `C-1` names such a Decision; no change is marked adopted without one.
- **Example** (illustrative: the Decision number is not assigned yet). A Decision of kind `other`: "Adopted: `F-01`, `F-03`, `F-07`; not adopted: `F-62` (environment)".
- **Compatibility.** Uses the Question and Decision entries of board-core §3.3 unchanged.

### `C-3` Conventions of the run records (`friction-log.md`, `metrics.md`)

Written by the first increment, then followed by the harness for every row it appends, and by the second increment.

- **Friction log.** The six columns as today. New entries are appended at the end of the table, above "Recurrences". No `|` inside a cell (write the word "pipe"). `Where` cites at least one rule ID and the session in the form `(PM-3)`. `Cost` is a value or `not known: <reason>`. IDs are never reused. **Copy rules:** (a) every rule ID in the `Known issues` field of an `interruption` Handoff, and in the `Question` or `Context` field of a Question that contains `ambiguous`, `contradict`, `tension`, `no rule` or `undefined`, in either journal, appears in a `Where` cell (`SC-F-06`); (b) every Question that cites `FW-RES-005` is named by item and ID in an entry whose `Where` cites `FW-RES-005` (`SC-F-08`); (c) every session whose `Outcome` is not `exit` is named as `(<session>)` in an entry that cites a rule ID, unless an `interruption` Handoff names it (`SC-F-04`). Before adding an entry, search `Where` for the rule ID.
- **Metrics.** Sections, each heading carrying "(manual run)" (`SC-F-20`): Sessions; Human touchpoints; Rework rounds; Owner time; Elapsed time per column. Sessions: one row per session, key = session ID, with an `Item` column (`FT-001`, `BG-001`, or both); `Cause of stop or rework` holds `item`, `harness` or `environment` for every row whose `Outcome` is not `exit` (`SC-F-26`); the cost per session is stated once as `not known: subagent sessions report tokens, not cost` with the tokens kept per row (`SC-F-19`). Owner time: one row per working day and item, with the column(s) worked in and the hours; the hours of a working day stated once (`SC-F-15`, `SC-F-19`). Elapsed time per column: per item and column, entry and exit dates with the journal entry of each (`SC-F-19`). Rework rounds: `LB` ID or `none`, and the Decision ID or the exact journal heading counted (`SC-F-17`).
- **Both files.** No credential, no e-mail address (`SC-N-01`, `SC-N-02`). Rows are appended by the harness; cells of existing rows are corrected only inside an increment.
- **Error cases.** A row that breaks the table; a rule ID found by the search of `SC-F-06` and absent from `Where`; a non-`exit` session without cause.
- **Example** (illustrative: the next free friction ID at `b5f9620`). Friction: `F-87` · `FW-REV-ACCEPT-003`, §2.11 (AR-1) · … · `not known: part of the AR-1 session` · … · `harness`.
- **Compatibility.** Additive to today's files; `M2` reads the baseline later (`BC-VER-003`).

### `C-4` Verdict recommendation and verdict Decision

- **Form.** A Question to the human owner (`D-QUESTION`) in [journal.md](journal.md), raised by the Code writer of the second increment after the adoption Decision. It has the fields of board-core §3.3 and one more row, `Recommendation`, holding exactly one of `go`, `go with changes`, `no-go` in backticks and a sentence containing "recommend". Its Context cites `friction-log.md`, `change-log.md` and `metrics.md` by file name. For `go with changes`, it lists the `CL` IDs; for `no-go`, what must be redone first. The harness records the answer verbatim and a Decision of kind `other`, decided by the owner by name, whose Statement holds exactly one of the three values and, for `go with changes`, cites a `CL` ID for each change (`SC-F-22`, `SC-F-23`).
- **Error cases.** The `Recommendation` row names two values; a change in the Decision without a `CL` ID.
- **Invariants.** The Question comes before the Decision in journal order.
- **Example** (illustrative: no `CL` ID exists yet). `Recommendation` · "I recommend `go with changes`: `CL-03`, `CL-07`, `CL-12`".
- **Compatibility.** As `C-2`. The text match of `SC-F-23` finds `go` inside the two longer phrases (`F-71`): QA matches the longest phrase first (`TR-6`).

---

## 6. Impact analysis

| Area | Impact and handling |
|---|---|
| Data and migration | None: nothing persisted is migrated (`L4` false, [product.md](product.md) §8.2). `metrics.md` gains a column and two sections; earlier versions stay in git |
| Security and privacy | Not security-sensitive ([criteria.md](criteria.md) §3); no threat review is required (`FW-REF-TECH-004` applies only when it is). Records hold no credential and no e-mail address (`C-3`, `SC-N-01`, `SC-N-02`); owner time is the owner's own data (product §8.3 (e)). No new tool or dependency (`AG-ARCH-012`) |
| Performance | None: no running system |
| Operations and deployment | Nothing is deployed. Lines, commits and merges are made by the owner (run protocol). Record files written by both the harness and an increment can conflict on update (`TR-4`) |
| Compatibility | `change-log.md` is a new format for `FT-002` (`C-1`). The baseline layout grows (`C-3`), additive. **Cross-item:** `BG-001`'s change line contains `FT-001`'s commits (`TA-1`, `TR-1`); `BG-001`'s closure must carry a statement that only `FT-001` records ask for (`TA-2`, `TR-2`). When `BG-001` is released, `main` gains `docs/prd.md`, `checks/` and `PROJECT-CONTEXT.md` changes that the integration line must absorb before acceptance (`FW-REV-ACCEPT-001`, `TR-3`) |

**Risks of `OPT-B`** (with `OPT-A` where shared):

| ID | Risk | Consequence | Mitigation or acceptance |
|---|---|---|---|
| `TR-1` | `BG-001`'s release candidate `fix/BG-001-inc-01` contains `1172124` and every later commit of `FT-001` up to `dfce193` | If it is merged into `main`, `FT-001`'s commits reach the trunk before `FT-001`'s `G-RELEASE`: `SC-F-25` fails, and the trunk history cannot be rewritten (`AG-COMMON-406`) | The harness's current intent avoids it: `BG-001` is integrated into `feat/FT-001-m0-paper-prototype`, which plays the trunk, and reaches `main` with the run (`F-86`). `TA-1` asks the owner to confirm that intent at `G-PLAN`, or to rebuild `BG-001`'s release candidate from `main`. Not `FT-001`'s line to change (`AG-COMMON-409`) |
| `TR-2` | `BG-001` closes without the reference-item statement in its Outcome summary | `SC-F-21` fails for `BG-001`, and a Done item cannot change (`FW-DONE-102`) | The harness carries `D-07` (3) into `BG-001` before its `FW-REL` (`TA-2`) |
| `TR-3` | Only if `BG-001` is released to `main` on its own (not the intent of `F-86`): `PROJECT-CONTEXT.md` exists on the branch but not on `main`, and `BG-001`'s release adds or changes it on `main` | Bringing the integration line up to date with `main` conflicts (`FW-PROG-105`, `FW-REV-ACCEPT-001`) | Resolved by the owner when `main` is merged into the integration line; if not conflict-free, a plan amendment adds the resolution as an increment (`FW-PROG-105`) |
| `TR-4` | The harness appends rows to `metrics.md` and `friction-log.md` on the integration line while the first increment edits them on its change line | Update conflicts | `C-3`: the harness only appends at the table ends; the increment edits cells of existing rows. Conflicts are resolved on the change line before review (`FW-PROG-IMPL-002`) |
| `TR-5` | Owner time is not recorded (last touchpoint: "owner time not given"); `SC-F-15` (must) needs it per working day and item | The budget criterion cannot be checked; day 2026-12-03 must be reconstructed | The owner records time from now on; the first increment asks for the past days |
| `TR-6` | `SC-F-23` and `SC-F-22` match phrases by text; `go` is inside `go with changes` and `no-go` (`F-71`) | A correct recommendation could be read as naming two values | `C-4` form; QA matches the longest phrase first. Accepted |
| `TR-7` | The records keep growing until Done (sessions, Requests, friction) | Criteria checked at acceptance are true on the records to the release candidate only | `PRV-3` re-runs them after release (§7.2). The last records (the `FW-REL` Handoff, the move to Done) are checked by nobody: accepted, inherent to an item whose deliverables are its own records |
| `TR-8` | Session cost: about 8 increment sessions (2 Code writer, 6 review) under `OPT-B`, against 4 under `OPT-A` (estimated) | Tokens and owner launch time | Accepted for the reason of §3; the owner can choose `OPT-A` at `G-PLAN` |

---

## 7. Test strategy, rollout and rollback

### 7.1 Test strategy

| Kind of criterion | Approach | Where |
|---|---|---|
| `command` (`SC-F-09`, `SC-F-13`, `SC-F-14`, `SC-F-24`, `SC-F-25`, `SC-N-01`, `SC-N-02`, `SC-N-04`) | Run as written in [criteria.md](criteria.md); the output (or "no output" with the exit status) is recorded | The Code writer in `ART-TEST` for the criteria of its increment; QA at review and at acceptance |
| `inspection` (all others) | The checklist of the criterion's Verification method, applied to the files as stored | The Code writer lists each as a behaviour not automatically testable with its check (`FW-PROG-TEST-002`); QA at the review named in `ART-TRACE` "Verified at", or at acceptance |
| `automated-test` | None among the 31 criteria; the Tests column of `ART-TRACE` reads "not applicable" | — |
| Criteria that read the whole run's records (`SC-F-01` to `SC-F-08`, `SC-F-15` to `SC-F-20`, `SC-F-26`, `SC-N-01`, `SC-N-02`, `SC-N-04`) | Verified at acceptance on the records as of the release candidate; re-run by `PRV-3` after release | QA |

- **Check suite.** None in the Project Context today. From `BG-001`'s `G-RELEASE` on, `for c in checks/*.sh; do sh "$c" || exit 1; done` (`BG-001` `D-03`), run on each change line once `main` has been merged into the integration line (`FW-PROG-TEST-003`).
- **Verification before release.** The deliverables are Markdown on the change line: QA reads the files at the reviewed revision; no build, mock or preview is needed.
- **Consultation.** QA is asked for objections to this section (`Q-08`), the Code writer for objections to the contract and the delivery shape (`Q-09`); both are non-blocking.

### 7.2 Rollout

The Project Context has no release procedure. Steps after `G-RELEASE` (the owner executes the trunk integration; `P-TRUNK-EXECUTOR` is `human`):

1. `FW-REL` activity 1: the release candidate contains the head of `main` (including `BG-001`'s release, `TR-3`).
2. Trunk integration of the release candidate (`D-TRUNK`, folded into `G-RELEASE`).
3. Activity 6: `FT-002` created in TODO by the Code writer: `items/FT-002/item.md` (type `feature`, `human owner` `P-DEFAULT-OWNER`, `links` naming `FT-001` and the creating role, `D-05`), `brief.md` (draft `ART-BRIEF` naming `items/FT-001/change-log.md` as input, and the friction entries after its cutoff), `journal.md`.
4. Activity 7, first part: `closure.md` with Resolution, Follow-ups (naming `FT-002`) and an Outcome summary containing: "`FT-001` is a first reference item of the evaluation set (`D-04` (3), `D-07` (3)); resolution `released`." (`A-7`).
5. Activity 4: QA runs the post-release verification checks below, after steps 3 and 4.
6. Activity 7, second part: the Release section of `closure.md` records the checks' results; clean-up (`D-CLEANUP`).

**Post-release verification checks** (`FW-REL-003`; QA, `FW-REL` activity 4):

| ID | Check | Pass |
|---|---|---|
| `PRV-1` | The command of `SC-F-24` and the Follow-ups section of `items/FT-001/closure.md` | As the pass condition of `SC-F-24` |
| `PRV-2` | `items/FT-001/closure.md`: every section of board-core §3.4 present; Outcome summary contains "reference item", "evaluation set" and `released` | All three present |
| `PRV-3` | The criteria listed as "whole run" in §7.1, re-run on the trunk revision after step 2 for the records added after the release candidate (the `G-RELEASE` Request and Decision, sessions and touchpoints since) | Each passes as its pass condition states |
| `PRV-4` | `git diff --stat a426821 main -- docs/workflows docs/agents` | Prints nothing |

### 7.3 Rollback

Nothing is deployed and no data is migrated. Rollback is a `git revert` of the trunk merge by the owner (`D-ROLLBACK`); `FT-002`, created in TODO, is removed by the same revert or kept by the owner's Decision. A failed `PRV` check is noticed by QA in `FW-REL` activity 4 and goes to the owner as `D-ROLLBACK` (`LB-19`, or keep and open a bug item, `HO-02`).

### 7.4 Lines

- **Integration line.** `feat/FT-001-m0-paper-prototype`. *Chosen: this branch, because the commands of `SC-F-14` and `SC-F-25` name it and it was created from `a426821`, which is still the head of `main`.* It already holds the item records, not the approved refinement artifacts as its first revision (`FW-PROG-001`): a gap of the rule, not of the plan.
- **Change lines.** One per increment, `feat/FT-001-inc-nn`, created by the owner from the head of the integration line (run protocol, `F-65`), merged by the owner on `G-INTEGRATE`.
- **Where records are written.** The journal, `item.md` and the rows the harness appends are written on the integration line's working tree; an increment's deliverables on its change line.

---

## 8. Deviations

None from a Project Context rule: the Project Context states no rule that this option departs from. The run-protocol differences (agents do not commit; the owner creates lines) come from the brief's "Run by hand", not from a deviation.

## 9. Assumptions the plan rests on

| ID | Assumption | Who confirms | Used in |
|---|---|---|---|
| `TA-1` | `BG-001` reaches `main` without any commit of `FT-001` before `FT-001`'s `G-RELEASE`: as `F-86` records, `BG-001` is integrated into `feat/FT-001-m0-paper-prototype` and reaches `main` with the run | Human owner (owner of `BG-001`), before `BG-001`'s `G-RELEASE` | `SC-F-25`; `TR-1` |
| `TA-2` | `BG-001`'s `ART-CLOSURE` Outcome summary names `BG-001` a first reference item of the evaluation set, with its resolution | Human owner, carrying `D-07` (3) into `BG-001` | `SC-F-21`; `TR-2` |

## 10. Decision

Filled at `G-PLAN`.
