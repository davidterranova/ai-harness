# `ART-JOURNAL` BG-001

Append-only (board-core §3.3). The only fields ever updated are a Question's or Request's status and answer fields. A correction is a new entry that references the one it corrects.

---

## RQ-01: `G-INTAKE` for BG-001

| Field | Value |
|---|---|
| `id` | `RQ-01` |
| Requesting role | QA (manual-run session QA-1) |
| Date | 2026-12-03 |
| Gate | `G-INTAKE` (requested, `BC-INB-004`). Note: for a `sev:4` item `BW-HUM-002` and `AG-QA-106` do not require a request and the human owner may act on their own initiative; QA makes it because the owner asked for the Request and `BC-INB-004` lets any role request `G-INTAKE`. It therefore gets reminders under `FW-HUM-005` |
| Item | `BG-001` |
| To approve | That `BG-001` enters the pipeline now, with the report sections of `ART-BUG` as drafted by QA or as you edit them, and with its priority |
| Artifacts | `ART-BUG` version 1 (`draft`), [bug.md](bug.md): report sections and the Triage section · `ART-ITEM`, [item.md](item.md) · Origin: [FT-001 journal](../FT-001/journal.md) `Q-03` and `D-04` · The two passages: `docs/prd.md` on `main` at `a426821`, line 241 (§4.10, `PRD-LRN-03`) and line 307 (§7.1, `M0`) |
| Triage result | Defect test: holds, source `FT-001` `D-04` item (3) and PRD §7.1 `M0`. Duplicate: none (only `FT-001` is open, a feature). Severity: `sev:4`, criterion (i). Proposed band: `P4`. Security-sensitive: no. Provisional class: S. Expedited: not eligible |
| Options | **1. `promote` with priority `P4` (recommended).** `BG-001` moves to Input and QA picks it up in the order of `BC-SCH-001`; reproduction starts then. Consequence: the priority matches the band, so the Decision needs no stated reason (`BW-SEV-004`). **2. `promote` with another priority** (for example `P3`, so that it is worked alongside `FT-001`, whose `ART-BRIEF` Desired outcome 1 and `M0` need `BG-001` in Done). Consequence: QA works on it sooner than the band implies; the Decision states the reason (`BW-SEV-004`). **3. Keep in TODO.** The report needs more work; nothing starts. Consequence: `M0` cannot close, because `BG-001` would not reach Done. **4. `abandon`** (`AB-01`). Consequence: the contradiction stays in the PRD until someone else corrects it, and the owner names another defect for the second `M0` item (`SCN-13` of `FT-001` `ART-PRODUCT`) |
| Recommendation | **1. `promote`, priority `P4`.** It is the band `BW-SEV-003` computes (`sev:4`; the `unreleased` adjustment has no effect at the floor). The defect is a documentation contradiction that the owner has already decided (`FT-001` `D-04`); no running system is affected. If you want the item to move at the pace of `FT-001`, option 2 is a legitimate owner choice, not a correction of the severity |
| Provisional assumptions to confirm | (a) The severity rests on reading a contradiction inside a document as "limited to documentation" (criterion (i)) and not as a failing scenario (criterion (h), `sev:3`): confirm or correct it; a correction raises the severity and the band (`BW-SEV-002`). (b) `human owner` is David Terranova and the role that drives the item, QA instance QA-1, is named in `links` (`FT-001` `D-05`, friction `F-24`): carried as in `FT-001`. (c) Assumption (c) of `FT-001` `D-01` (`A-5` of its `ART-PRODUCT`, that `BG-001` is created during the run) is not confirmed by this Request; promoting the item answers it for `BG-001` only, and it stays listed in the next `FT-001` gate request (`FW-QST-005`) |
| Continues meanwhile | `FT-001` is not blocked by this Request. Nothing starts on `BG-001`: no reproduction, diagnosis or fix may start on an item in TODO (`BW-TODO-103`); the item is not eligible for the pre-approval reproduction of `BW-EXP-008` |
| Blocked meanwhile | `BG-001` stays in TODO; `FT-001` outcome 1 cannot be met until `BG-001` is Done |
| Response window | Project default (`P-GATE-WINDOW`, 2 working days; up to `P-REMINDERS` reminders) |
| Folded decision points | none |
| Status | `answered` |
| Answer | Verbatim, from David Terranova (human owner), received in the Claude Code conversation on 2026-12-03:<br><br>"follow what you suggest and promote it as P3"<br><br>What was suggested to the owner in the same conversation for `BG-001`: promote at `P3` rather than `P4` so that it keeps pace with `FT-001`, which cannot reach Done without it; confirm severity `sev:4` (a contradiction inside a document, no running system affected). Recorded as `D-01` |

---

## Handoff: `BW-TODO-TRIAGE` exit, 2026-12-03

| Field | Value |
|---|---|
| Phase | `BW-TODO-TRIAGE` |
| Role and instance | QA, manual-run session QA-1 |
| Date | 2026-12-03 |
| Reason | `exit` |
| Transition | `BW-TODO-TRIAGE` exit inside TODO; no column change and no backward transition. The next transition, TODO → Input, needs the `G-INTAKE` Decision `promote` of the human owner (`RQ-01`). The claim on `BW-TODO-TRIAGE` is released by this entry (`FW-RES-007`) |
| Work done | Read the four sources (`AG-COMMON-001`) as far as they exist for a new item: no earlier Handoff, no Question routed to QA, no Lesson addressed to QA (`LS-01` of `FT-001` is for the Product manager). Read `FT-001` (`item.md`, `brief.md`, `journal.md`) for the origin, `PROJECT-CONTEXT.md` (priority scale, `P-DEFAULT-OWNER`), and the role file, the agents README, the board core and the bug workflow sections cited below. Created `ART-ITEM`, `ART-BUG` (report sections drafted from the Product manager's report, `AG-COMMON-401`) and this journal. Checked the report text on `main` at `a426821` (`git show main:docs/prd.md | sed -n '241p;307p'`). Ran triage: defect test (holds; source `FT-001` `D-04` item (3) and PRD §7.1 `M0`), duplicate search (none), severity (`sev:4`, criterion (i)), proposed band (`P4`), `security-sensitive` (no), provisional class (S), expedited eligibility (no). Wrote `RQ-01` (`G-INTAKE`). No reproduction, diagnosis or fix was attempted (`BW-TODO-103`, `BW-TODO-TRIAGE-104`) |
| Work remaining | In TODO: the human owner answers `RQ-01`, endorses the report sections, and sets the priority; QA changes nothing meanwhile. After a `promote`: QA picks the item up (`BW-INPUT`: intake check, claim of `BW-REF-REPRO`) |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, base commit `49a3478`; new files `items/BG-001/item.md`, `bug.md`, `journal.md`, uncommitted (QA does not commit in this run). No scratch line; no process or environment started |
| Known issues | (1) Labels are not set: `ART-ITEM` lists the ones the state implies, for the harness to derive. (2) `FT-001` `item.md` `links` still reads "`BG-001` (to be created during the run)" and its journal has no entry giving the new ID; QA does not write in another item's artifacts (`AG-COMMON-409`, `FW-ART-004`). The owner or the Product manager records it. (3) No hand-off ID of the bug workflow fits: `HO-01` to `HO-03` start from In Progress, In Review, a failed post-release check or a follow-up at release, and this defect was found in In Refinement; the origin is recorded in `links` under `FW-TODO-103` only. (4) `ART-BUG` is `draft`, not `ready`: the owner has not endorsed the report sections. (5) `priority` is empty until `G-INTAKE`, so `BW-TODO-002` is not met yet. (6) `RQ-01` is written for a `sev:4` item, which the rules do not require: see its Gate field. (7) Not verified: that the owner agrees with the severity reading in assumption (a) of `RQ-01` |
| Next action | Owner: answer `RQ-01` (outcome and priority); record `BG-001` in `FT-001` `links` and journal; apply labels and transition. Then QA (new session): `BW-INPUT` pick-up and `BW-REF-REPRO` |

Exit criteria of `BW-TODO-TRIAGE` (checked on [bug.md](bug.md) and [item.md](item.md) as stored):

| ID | Result | Where to check |
|---|---|---|
| `BW-TODO-TRIAGE-001` | met: every report section except References is complete (Summary, Observed behaviour, Expected behaviour with its source, Where observed, Steps or conditions, Evidence, Workaround, Reporter and origin) | [bug.md](bug.md) sections Summary to Reporter and origin |
| `BW-TODO-TRIAGE-002` | met: defect test holds, source recorded; no `D-CONVERT` needed | [bug.md](bug.md) Triage, Defect test |
| `BW-TODO-TRIAGE-003` | met: `FT-001` compared with the result of `BW-CLS-001` (not a duplicate); the query is given; no compared item satisfies `BW-CLS-001` | [bug.md](bug.md) Triage, Duplicate search |
| `BW-TODO-TRIAGE-004` | met for the record: `sev:4` with criterion (i) and its evidence. The `sev:4` label is the harness's to derive (`BC-ENF-002`) and is not yet applied | [bug.md](bug.md) Triage, Severity; [item.md](item.md) `labels` |
| `BW-TODO-TRIAGE-005` | met: `P4`, with both adjustments of `BW-SEV-003` stated (one not applicable, one applied with no effect) | [bug.md](bug.md) Triage, Proposed priority band |
| `BW-TODO-TRIAGE-006` | met: `security-sensitive` no, with the surfaces considered; provisional class S with its triggers; no Question to the Security analyst is required | [bug.md](bug.md) Triage, Security-sensitive and Provisional complexity class |
| `BW-TODO-TRIAGE-007` | met: `BW-EXP-001` does not hold, so no `D-EXPEDITE`; the severity is not `sev:1` or `sev:2`, so no `G-INTAKE` request is required, and `RQ-01` is written anyway (see its Gate field) | [bug.md](bug.md) Triage, Expedited-path eligibility; this journal, `RQ-01` |

Self-verification (`AG-COMMON-601` to `AG-COMMON-604`): the three files were re-read as stored after writing; the two quoted passages were checked against the output of the `git show` command above in this session; the IDs cited (`BW-*`, `AG-*`, `FW-*`, `BC-*`, `FT-001` `Q-03`, `D-01`, `D-04`, `D-05`, `D-06`, `A-5`, `SCN-13`, `F-24`) were checked to exist in the specifications or in the `FT-001` records. Not verified: that a later QA instance can run `BW-INPUT` from this entry alone (that is the test of `FW-RES-005`).

---

## D-01: `G-INTAKE` promote, priority `P3`

| Field | Value |
|---|---|
| `id` | `D-01` |
| Date | 2026-12-03 |
| Decided by | David Terranova (human owner), in the Claude Code conversation |
| Kind | `gate` |
| Gate | `G-INTAKE`, outcome `promote` |
| Statement | `BG-001` enters the pipeline with priority `P3`, one band above the computed band `P4` (`BW-SEV-003`). Reason (`BW-SEV-004`): `FT-001` cannot reach Done until `BG-001` is Done (`FT-001` `ART-BRIEF` Desired outcome 1), so the bug is worked alongside it rather than after it |
| Rationale | Owner's answer to `RQ-01`, following the recommendation given to the owner |
| Artifacts and versions covered | `ART-BUG` version 1, [bug.md](bug.md), report sections as drafted by QA-1, endorsed as they stand |
| Provisional assumptions | (a) severity `sev:4`, criterion (i): **confirmed**. (b) human owner David Terranova, driving role QA-1 named in `links`: **confirmed** (as `FT-001` `D-05`). (c) `BG-001` is created during the run: **confirmed** for this item (also settles `FT-001` `A-5`) |
| Transition | TODO → Input (`BW-TODO-001` to `BW-TODO-003` met) |
| Related | `RQ-01`; `FT-001` `D-04`, `D-05` |

