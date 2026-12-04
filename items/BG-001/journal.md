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


---

## Handoff: `BW-INPUT` exit (pick-up), 2026-12-03

| Field | Value |
|---|---|
| Phase | `BW-INPUT` |
| Role and instance | QA, manual-run session QA-3 |
| Date | 2026-12-03 |
| Reason | `exit` |
| Transition | **Requested, not applied by QA-3:** Input → In Refinement (`BW-INPUT` exit; the harness applies the column and the labels, `BC-ENF-002`, and here the owner plays it). The claim on `BW-REF-REPRO` is recorded in `ART-ITEM` `claims` (`BW-INPUT-003`). No backward transition |
| Work done | Read the four sources in the order of `AG-COMMON-001`: `ART-ITEM` (type `bug`, harness version Draft v2 `a426821`); the latest Handoff (`BW-TODO-TRIAGE` exit, QA-1) and the open Questions (none in this journal; the open Questions of `FT-001` addressed to QA, `Q-04`, were answered by QA-2 before this session: nothing routed to QA-3, `AG-COMMON-003`); `ART-BUG` version 1 and `D-01`; `PROJECT-CONTEXT.md`. Open Lessons for QA or `all` (`AG-COMMON-701`): none (`LS-01` and `LS-02` of `FT-001` are the Product manager's). Next action was statable from the four sources (`FW-RES-005`). **Intake check (`BW-INPUT-001`), run on `ART-BUG` and `ART-ITEM` as stored:** `BW-TODO-001`: every section of §2.3 except References is complete, checked one by one (Summary; Observed behaviour; Expected behaviour with its source of `BW-GEN-002`; Where observed with environment, revision, exposure, date; Steps or conditions; Evidence with each item given or marked not applicable; Workaround; Reporter and origin; Triage with its eight records). `BW-TODO-002`: `FW-TODO-002` holds (human owner David Terranova, priority `P3` by `D-01`); `FW-TODO-004` not applicable (the item did not arrive through `LB-01` or `LB-02`). Dependency (`BW-INPUT-101`, `FW-INPUT-103`): `ART-ITEM` `links` lists no "depends on"; `FT-001` depends on this item, not the reverse, so no `blocked` |
| Work remaining | `BW-REF-REPRO` (QA-3, same session), then `BW-REF-RCA` (Code writer) |
| Location and revision of work in progress | None open at this Handoff. Only `ART-ITEM` and `ART-JOURNAL` were changed in this phase (`FW-INPUT-101`) |
| Known issues | (1) The harness does not exist, so the move to In Refinement could not be applied before `BW-REF-REPRO` started: the entry criterion "the item is in In Refinement and QA holds the claim" is met in the record by the claim and by this requested transition, not by a column the harness set. (2) `BW-INPUT-001` names `BW-TODO-001` and `BW-TODO-002` only; the dependency check of `FW-TODO-003` reaches this phase through `BW-INPUT-101`, and `ART-BUG` has no dependencies section to check it against (the only place is `ART-ITEM` `links`) |
| Next action | Owner (harness): apply Input → In Refinement and the labels. QA-3: `BW-REF-REPRO` |

Exit criteria of `BW-INPUT` (checked on [item.md](item.md), [bug.md](bug.md) and this journal as stored):

| ID | Result | Where to check |
|---|---|---|
| `BW-INPUT-001` | met: `BW-TODO-001` and `BW-TODO-002` hold at pick-up time (details in Work done) | [bug.md](bug.md) sections Summary to Triage; [item.md](item.md) `priority`, `human owner`; `D-01` |
| `BW-INPUT-002` | met on the first branch: no other item waits in Input (`items/` holds `BG-001` and `FT-001`; `FT-001` is in In Refinement, so it does not wait in Input) and no item is `expedited`, so this is the next item for QA under `BC-SCH-001`. No human Decision is needed or used. The instruction to QA-3 to take this item came from the owner in the conversation and is not a Decision | `ls items/`; `FT-001` [item.md](../FT-001/item.md) `column` |
| `BW-INPUT-003` | met: QA-3's claim on `BW-REF-REPRO` is in `claims` | [item.md](item.md) `claims` |
| `BW-INPUT-101` (constraint) | met: `FW-INPUT-101` to `FW-INPUT-103`: no artifact other than `ART-ITEM` and `ART-JOURNAL` was created or changed in this phase; QA-3 changed no priority; no dependency outside Done | [item.md](item.md), this journal |

---

## Q-01: Where does the regression test of `SC-F-02` live, with no check suite?

| Field | Value |
|---|---|
| `id` | `Q-01` |
| Asking role | QA, manual-run session QA-3 |
| Addressee | Code writer (`FW-QST-003`: `ART-TEST` and the regression test belong to the Code writer). The Code writer escalates to the human owner if the answer needs a Project Context entry (`FW-QST-003` (c)) |
| Phase | `BW-REF-REPRO` |
| Date | 2026-12-03 |
| Question | `SC-F-02` (mandatory) needs a named automated regression test that fails on `a426821` and passes on the fix revision, and `BW-REG-003` needs it to be part of the project's check suite. The Project Context says "Check suite and standing checks: Not provided (Markdown documents only today)". Which of the two options below do you plan for this fix? |
| Context | [diagnosis.md](diagnosis.md) Fix criteria, `SC-F-02`; `BW-REG-001` to `BW-REG-005`; [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md) "Not yet provided". The defect can be exercised mechanically: procedure P of the Reproduction section is a command whose output shows it, and a script that fails on `a426821` is writable. So `BW-REG-004` (cannot be exercised by an automated test) does not literally apply, yet there is no suite for `BW-REG-003` to name |
| Options | **1.** Add a minimal repository script as the first standing check and name it in the Fix increment; the owner adds it to the Project Context "Check suite" entry (a Project Context change the owner approves). **2.** Ask the owner for a `D-WAIVER` under `BW-REG-004`, with procedure P (scripted) as the alternative that QA runs on the defect revision and on the fix revision with captured evidence, recorded under "Behaviours not automatically testable" in `ART-TEST` |
| Recommended answer | Option 1: it follows `BW-REG-001` as written, the script is a few lines, and the missing suite is a Project Context gap to be recorded as friction, not worked around by a waiver. QA does not decide the form of the test (`AG-QA-103`) |
| `blocking` | no |
| Provisional assumption | `SC-F-02` stands as written. Until answered, its row stays `pending` and Verifiability is confirmed only for the procedure (not for the suite) |
| Status | `answered` (2026-12-04, by the human owner). Earlier: `rerouted` (2026-12-03, by the Code writer, manual-run session CW-1) |
| Routed to | Was: assigned by the harness (`BC-SCH-002`); under the manual run, the owner picks the Code writer instance for `BW-REF-RCA` (picked: CW-1). **Now: the human owner, David Terranova (`D-QUESTION`).** Reason (`AG-COMMON-201`, `AG-COMMON-203`, `AG-COMMON-102`): condition (a) of `FW-QST-003` holds, because the Project Context has no check-suite entry for the Code writer to answer from, so choosing option 1 or 2 would mean inventing project rules; and condition (c), because option 2 is an acceptance of risk. Neither option can be carried out by the Code writer alone: option 1 needs a Project Context entry that only the owner approves (`BC-LRN-001`; the Code writer MUST NOT change a Project Context rule file, `AG-COMMON-413`, nor the check suite's configuration unless the increment's scope lists it, `AG-CW-107`), and option 2 is a `D-WAIVER` (`AG-CW-104`). Still `blocking`: no. The Code writer proceeds on the provisional assumption below (`FW-QST-005`) and lists it for `G-RELEASE` (`BW-REF-005`) |
| Answer, answered by, answer date | **Answered by David Terranova (human owner), 2026-12-04**, in the Claude Code conversation, verbatim: "approve and follow your recommendations for the rest", after being shown the recommendation of option 1 with the script `checks/prd-evaluation-set.sh` and the check-suite entry. **Option 1**, with specifics (a) to (d) below as written. Recorded as `D-03`. Earlier text of this field: **Recommendation of the Code writer (CW-1, 2026-12-03), for the owner, not an answer:** **option 1**, with these specifics, which the Fix increment of [diagnosis.md](diagnosis.md) (version 2) already carries. (a) Test form: one POSIX shell script, no dependency beyond `sh`, `git` and `grep`, that reads `docs/prd.md` (or `git show <revision>:docs/prd.md` when given a revision) and exits non-zero when `PRD-LRN-03` says the evaluation set starts with the `M5` pilot items; it also checks that the `M0` row still names the two `M0` items as the first reference items. A throwaway prototype of the first assertion failed on `a426821` and passed on a copy with only the `PRD-LRN-03` row corrected ([evidence/rca-experiments.txt](evidence/rca-experiments.txt), E6), so `SC-F-02` is writable as a command. (b) Place: `checks/prd-evaluation-set.sh` in this repository (the repository has no `scripts/` directory, no CI configuration and no existing check to follow, `AG-CW-001`). (c) Suite: the standing check is every file `checks/*.sh`, run from the repository root by `for c in checks/*.sh; do sh "$c" \|\| exit 1; done`; a later check is added by adding a file. (d) Project Context: the "Check suite and standing checks" row of "Not yet provided" is replaced by that entry. It is listed in the scope of `INC-01` so that `AG-CW-107` is satisfied, and it takes effect only when you approve the change at `G-RELEASE`; if you prefer to edit the Project Context yourself, say so and the entry leaves the scope. (e) Why not option 2: `BW-REG-004` applies "when the defect cannot be exercised by an automated test", and E6 shows it can, so the waiver would not rest on the rule's own condition; a general waiver of a criterion (`FW-CPX-006`) remains yours to give but would also make the observation window mandatory (`BW-VER-002`) and leave the missing suite unrecorded. If you choose option 2: the Fix increment drops its entries (b) and (d), `SC-F-02` needs your `D-WAIVER`, and the Verification plan gets the observation window. Effect on artifacts of the Code writer: none until you answer (provisional assumption: option 1) |

---

## Handoff: `BW-REF-REPRO` exit, 2026-12-03

| Field | Value |
|---|---|
| Phase | `BW-REF-REPRO` |
| Role and instance | QA, manual-run session QA-3 |
| Date | 2026-12-03 |
| Reason | `exit` |
| Transition | Sub-phase exit inside In Refinement: `BW-REF-REPRO` → `BW-REF-RCA`. No column change, no backward transition. The claim on `BW-REF-REPRO` is released by this entry (`FW-RES-007`) |
| Work done | Applied `AG-QA-013`. Read `ART-BUG` and executed its steps on the named revision `a426821` (attempt 1, procedure P; attempt 2, the command of `ART-BUG`; attempt 3, an independent phrase search on the working tree): **`reproduced`, 3 of 3**. Tested neighbouring revisions `ec2074d` and `dadaf59`: reproduced; no revision of `docs/prd.md` is free of the defect (the file first exists at `dadaf59`). Captured the output in [evidence/repro-attempts.txt](evidence/repro-attempts.txt). Wrote the Reproduction and Fix criteria sections of [diagnosis.md](diagnosis.md) version 1 (`SC-F-01` to `SC-F-03`, none beyond the mandatory three, with the search that supports it). Wrote `Q-01`. **Independence:** QA-1, another instance of this role, wrote the report sections and the Triage. QA-3 did not author them and reran the observation with its own commands (attempt 3 uses a different search from QA-1's). No rule of the bug workflow requires the reproducing instance to differ from the reporting one (`AG-COMMON-412` bars only giving one's own work a `pass` or `met`); this is recorded for the friction log. **Triage unchanged:** the reproduction shows no scenario failing and no evidence of a higher severity row, so `sev:4` (`D-01`) stands; QA-3 did not append to the occurrence log (a reproduction of the reported pair is not a new occurrence; the rule is silent) and changed nothing in `bug.md`. No root cause, fault location or fix is stated (`BW-REF-RCA`) |
| Work remaining | `BW-REF-RCA` (Code writer): Root cause, Classification (re-evaluate the provisional class S), and, for class S, Fix approach, Fix increment and Verification plan; answer `Q-01`. QA, later: `SC-F-01` to `SC-F-03` Evidence and Status; `BW-REV`; `BW-REL-VERIFY` |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype` (HEAD `6097d1d` at the end of the session; another session commits on it). New, uncommitted (QA does not commit in this run): `items/BG-001/diagnosis.md`, `items/BG-001/evidence/repro-attempts.txt`; edited: `items/BG-001/item.md`, `items/BG-001/journal.md`. No scratch line, no instrumentation, no process or environment started (`BW-REF-102`, `AG-COMMON-302`; the uncommitted state is the run's rule) |
| Known issues | (1) `ART-DIAGNOSIS` is `draft`: it is complete only for QA's two sections. (2) `SC-F-02` cannot be fully confirmed before `Q-01` is answered. (3) In Fix criteria the Verifiability field is written by QA, and QA wrote the criteria too: there is no second role to confirm, unlike `ART-CRITERIA` (Product manager writes, QA confirms). `AG-COMMON-412` and `AG-QA-001` pull against §2.4 here; QA-3 followed §2.4 and recorded the procedure in each cell so a reader can check it. (4) The "Increments and Verified at" column is owned by the Architect, who has no role in a class S item; `INC-01` for class S is stated in §2.4 but nobody is named to write it. Left `pending`. (5) `BW-REF-REPRO` lists `SC-F-01` and `SC-F-02` as the mandatory outputs and `BW-REF-REPRO-004` asks for "none beyond the mandatory three"; QA-3 also wrote `SC-F-03` (named mandatory in §2.4, writable without the Root cause). (6) The evidence capture file has no entry in the artifact catalogue; it sits in `evidence/` and is indexed in `ART-ITEM`. (7) Not verified: that a Code writer instance can start `BW-REF-RCA` from this entry and `diagnosis.md` alone (`FW-RES-005`) |
| Next action | Code writer: claim `BW-REF-RCA`, process `Q-01`, write Root cause and Classification. The Code writer needs no build: the object is a Markdown file, and procedure P runs on any revision |

Exit criteria of `BW-REF-REPRO` (checked on [diagnosis.md](diagnosis.md) as stored):

| ID | Result | Where to check |
|---|---|---|
| `BW-REF-REPRO-001` | met: the Reproduction section holds the outcome (`reproduced`), environment and revision, preconditions, numbered steps, observed result, expected result, reproducibility "3 of 3", revisions tested with the last free revision ("none", reason given), and the evidence location | [diagnosis.md](diagnosis.md) Reproduction |
| `BW-REF-REPRO-002` | met: QA-3 executed the procedure on `a426821`; n = 3 (at least 1), m = 3 (at least 2); the output of the occurrence is captured | [diagnosis.md](diagnosis.md) Attempts; [evidence/repro-attempts.txt](evidence/repro-attempts.txt) |
| `BW-REF-REPRO-003` | not applicable: the outcome is `reproduced` | [diagnosis.md](diagnosis.md) Reproduction, Outcome |
| `BW-REF-REPRO-004` | met: `SC-F-01` and `SC-F-02` hold every criterion field; `SC-F-03` added; "none beyond the mandatory three" with its search. Caveat: `SC-F-02` Verifiability is for the procedure only until `Q-01` is answered (non-blocking) | [diagnosis.md](diagnosis.md) Fix criteria |
| `BW-REF-REPRO-101` to `-103` (constraints) | met: nothing was changed or loaded (101); the code under test is a document and QA-3 changed no `docs/` file (102); the Expected behaviour is quoted, not reinterpreted (103) | [diagnosis.md](diagnosis.md) Expected result |

Self-verification (`AG-COMMON-601` to `AG-COMMON-604`): `diagnosis.md`, `item.md` and this journal were re-read as stored after writing; the commands of procedure P and attempts 1 to 3 were run in this session and their output is the capture file; the quotations in `diagnosis.md` were compared with that output; IDs cited (`BW-*`, `AG-*`, `FW-*`, `BC-*`, `SC-F-*`, `D-01`, `Q-01`, `RQ-01`) were checked to exist. Not verified (`AG-COMMON-606`): that the Code writer agrees `SC-F-02` is writable as a command; that a fix can satisfy all four checklist items of `SC-F-01` without a wording choice that the owner has not made (a question for `BW-REF-RCA`, not decided here).


---

## Q-02: Does `SC-F-03` name the fault location, and is its Verifiability confirmed for it?

| Field | Value |
|---|---|
| `id` | `Q-02` |
| Asking role | Code writer, manual-run session CW-1 |
| Addressee | QA (`FW-QST-003`: verifiability goes to QA; the Fix criteria section is QA's, `BW-REF-RCA-103`) |
| Phase | `BW-REF-RCA` |
| Date | 2026-12-03 |
| Question | `BW-REF-RCA-005` asks that the Fix criteria table hold `SC-F-03` "naming every fault location marked in scope, with Verifiability `confirmed` by QA". The row as QA-3 stored it states the criterion by reference ("every location the Root cause marks 'in scope'") and says a Root cause that lists none leaves it `pending`. The Root cause of [diagnosis.md](diagnosis.md) version 2 marks one location in scope: `docs/prd.md` §4.10, row `PRD-LRN-03`, column Requirement (line 241 at `a426821`). Which do you do? |
| Context | [diagnosis.md](diagnosis.md) Fix criteria row `SC-F-03` and Root cause "Fault location" (version 2); `BW-REF-RCA-005`; §2.4 of the bug workflow (the definition of `SC-F-03` is itself generic, so a literal "naming" can only be met in the pass condition or the statement). The Code writer does not edit QA's section |
| Options | **1. Update the `SC-F-03` row to name the location** (in its Pass condition, as `docs/prd.md` §4.10 row `PRD-LRN-03`, so that a reader of the row alone knows what to inspect) and set its Verifiability `confirmed` for that location; the Code writer then checks `BW-REF-RCA-005` as stored and writes the exit Handoff. **2. Keep the row as written** and answer here that `BW-REF-RCA-005` is met by its reference to the Root cause list, with Verifiability `confirmed` as QA-3 recorded it; the Code writer then treats it as met. Consequence of 1: one QA edit, a concrete criterion for `BW-PROG`. Consequence of 2: no edit, and the row stays generic |
| Recommended answer | Option 1: it is the literal reading of `BW-REF-RCA-005`, and `BW-PROG` and the QA verdict then have one concrete location to inspect |
| `blocking` | yes: the exit criterion `BW-REF-RCA-005` cannot be recorded as met by the Code writer, who does not write or verify QA's section (`AG-COMMON-412`, `FW-ART-004`). The Code writer has continued all work that does not depend on it (Classification, Fix approach, Fix increment, Verification plan are written) |
| Provisional assumption | Not applicable (blocking) |
| Status | `answered` (2026-12-03, by QA-5) |
| Routed to | QA, instance to be picked by the owner (manual run). Under the harness: `BC-SCH-002` |
| Answer, answered by, answer date | **Option 1**, chosen by QA-5 (QA, manual-run session; answered 2026-12-03). **Reason:** `BW-REF-RCA-005` asks that the row name every fault location in scope; the only generic definition (§2.4) cannot name one, so the naming belongs in the row itself, and a reader of the row alone must know what to inspect. Option 2 would leave a reference to a list that the Code writer, not QA, owns (`BW-REF-RCA-103`) and would make the Verifiability depend on a text QA does not write. QA-3 wrote the row before a Root cause existed, so it could only refer; Root cause version 2 now exists and gives one location (fault location 1). I did not write the Root cause; I checked the location against the repository on the defect side (`git show a426821:docs/prd.md`: the §4.10 row `PRD-LRN-03` exists once, line 241, with the `M5`-first text; the other hit of the ID, line 420, is the §11 trace table and is not the location; `git diff a426821 HEAD -- docs/prd.md` is empty). **Effect on artifacts** (`ART-DIAGNOSIS` version 3, Fix criteria row `SC-F-03` only): Statement now names the location; Pass condition names it (`docs/prd.md` §4.10, row `PRD-LRN-03`, column Requirement, found by ID, line 241 at `a426821` as a locator), requires that the cell differs from its text at `a426821` and that (i) and (ii) of `SC-F-01` hold for it, and says that QA adds any location a later Root cause version marks in scope before the row can be `met`; Verifiability re-written with method, environment and data, steps, and deciding observation, `confirmed` by QA-5 on 2026-12-03 (QA-3's earlier confirmation, by reference, is kept in the cell's history). Status stays `active`; trace columns unchanged (`pending`). No other cell, no other section changed. **What the asker does now:** treat `BW-REF-RCA-005` as met on `ART-DIAGNOSIS` version 3 (re-read the row as stored, `AG-COMMON-601`), write the `BW-REF-RCA` exit Handoff and release the claim; `Q-02` no longer blocks `BW-REF-002`. If `BW-REF-RCA` reopens (`LB-30`) and the fault location changes, ask QA to re-name the row. **Not decided here:** `Q-01` (the owner's), and the fix side of `SC-F-03` (no fix revision exists; the row stays `pending` until `FW-REV-QA`) |

---

## D-02: `BW-REF-FIXPLAN` skipped for this class S item

| Field | Value |
|---|---|
| `id` | `D-02` |
| Date | 2026-12-03 |
| Decided by | Code writer (manual-run session CW-1), as `BW-REF-FIXPLAN` Entry criteria require: "For class S the sub-phase is skipped; the Code writer records the Decision" |
| Kind | `other`: no core or registered Decision kind covers the record of a phase skip that the class fixes (`BC-TYP-002`; `BW-REF-001` asks for "a Decision recording that it is skipped under `BW-CPX-002`" without naming a kind) |
| Statement | `BW-REF-FIXPLAN` is skipped on `BG-001`: the class is S ([diagnosis.md](diagnosis.md) Classification, version 2) and `BW-CPX-002` marks the sub-phase "Skipped" for class S, "fixed by the class". The Fix approach, the Fix increment and the Verification plan are written by the Code writer in `BW-REF-RCA` instead (`BW-REF-RCA-006`). If the class is raised later, `BW-CPX-005` applies |
| Rationale | `BW-CPX-002`; the class evaluation with the result of every trigger |
| Artifacts and versions affected | `ART-DIAGNOSIS` version 2 (Classification) |
| Related | `BW-REF-001`; `BW-REF-FIXPLAN` Entry criteria |

---

## Handoff: `BW-REF-RCA` interruption, 2026-12-03

| Field | Value |
|---|---|
| Phase | `BW-REF-RCA` |
| Role and instance | Code writer, manual-run session CW-1 |
| Date | 2026-12-03 |
| Reason | `interruption` (not `exit`: criterion `BW-REF-RCA-005` waits on QA, `Q-02`, blocking; every other part of the sub-phase is written) |
| Transition | None. The claim on `BW-REF-RCA` is kept (`FW-QST-004`). After the exit: `BW-REF-RCA` → end of `BW-REF` → In Progress, with no `G-FIX` (class S, not security-sensitive, `BW-CPX-002`); the harness applies the column move and the labels, and no Request is written because no human gate precedes In Progress |
| Work done | Read the four sources (`AG-COMMON-001`); no open Lesson for the Code writer or `all`. **`Q-01` processed first** (`FW-QST-006`): rerouted to the human owner (condition (a) and (c) of `FW-QST-003`: option 1 needs a Project Context entry, option 2 a waiver; both are the owner's), with a written recommendation for option 1 and the specifics of test form, place and suite command; non-blocking, so work continued on the provisional assumption (`PA-1`). Claimed `BW-REF-RCA` (`ART-ITEM`). Entry criteria `BW-REF-REPRO-001` to `-004` checked on [diagnosis.md](diagnosis.md) as stored: met. Reproduced the defect myself with procedure P on `a426821` (E1). Ran experiments E1 to E7 ([evidence/rca-experiments.txt](evidence/rca-experiments.txt)): introducing change `dadaf59` (history search; no good revision exists to bisect from), the cited sources, the later edits, the **confirming experiment E5**, a feasibility prototype of the regression check (E6, shows `SC-F-02` is writable), and the blast-radius search (E7). Wrote in [diagnosis.md](diagnosis.md) version 2: Root cause (`confirmed`; one fault location in scope; introducing change; blast radius "none found" with the search; test gap; prevention actions), Classification (class S, triggers and feature-size triggers all evaluated, not security-sensitive), Fix approach (one option, criteria `met`, five provisional assumptions), Fix increment `INC-01` (scope, five done-when entries, status row), Verification plan (observation window not required, each condition evaluated). Wrote `Q-02` (QA, blocking) and `D-02` (skip of `BW-REF-FIXPLAN`). Updated `ART-ITEM`: claim, class evaluation, increments, open Questions, artifact index. **Fix not implemented**: no file outside `items/BG-001/` was changed, including `docs/prd.md` and `PROJECT-CONTEXT.md` |
| Work remaining | (1) QA answers `Q-02` (new session): updates the `SC-F-03` row to name the location and confirms Verifiability, or answers option 2. (2) The owner answers `Q-01` (non-blocking; it can wait until `G-RELEASE`, where `PA-1` is confirmed, but an early answer avoids rework of `INC-01` if it is option 2). (3) A Code writer instance re-checks `BW-REF-RCA-005` on the stored files, writes the `BW-REF-RCA` exit Handoff (short: it can cite this entry) and releases the claim. (4) Then `BW-REF` exit: `BW-REF-001` needs that exit Handoff and `D-02`; `BW-REF-002` needs `Q-02` answered; `BW-REF-003` is not applicable; `BW-REF-004` is met by the Classification section; `BW-REF-005` is met by the assumptions `PA-1` to `PA-5` listed in Fix approach. (5) `BW-PROG` (Code writer): claim `INC-01`, create the change line, implement and test, run `DW-1` to `DW-5` |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, HEAD `ddda4e1` at the start of the session and `1bae7b9` at the end (another session commits on the branch); uncommitted (the Code writer does not commit in this run): edited `items/BG-001/diagnosis.md`, `items/BG-001/item.md`, `items/BG-001/journal.md`; new `items/BG-001/evidence/rca-experiments.txt`. Other uncommitted files in the working tree under `items/FT-001/` belong to another session and were not touched (`AG-COMMON-509`). **No scratch line:** this session cannot create a git line (no state-changing git command is allowed), so the diagnostic commands ran against `git show` output and a temporary directory outside the repository, removed at the end; every command and its output is in the evidence file and can be run again as written (`BW-REF-102` is met in spirit, not as written, see Known issues) |
| Known issues | (1) `BW-REF-RCA-005` versus §2.4: the definition of `SC-F-03` is generic, yet the exit criterion wants the row to "name" the locations, and the activity says "Have QA add `SC-F-03`" although QA-3 wrote it earlier; the sequence between the Code writer's Root cause and QA's row is not stated, so the exit costs one extra QA session. (2) The trace column "Increments and Verified at" is the Architect's, "`INC-01` for class S", but class S has no Architect role; I left it `pending` and did not write it (`FW-ART-004`). Someone has to be named, or the Code writer for class S. (3) `BW-REF-102` and `BC-GEN-001` require diagnostic code on a scratch line; the run forbids git writes here, so no scratch line exists. (4) The experiments ran (read-only) before the claim was recorded in `ART-ITEM`, which `AG-COMMON-003` orders after processing `Q-01` and before work; no artifact was written before the claim except the `Q-01` reroute and the evidence file. (5) `AG-COMMON-805` puts `BW-REF-RCA` on the `deep` tier; this session's tier is not mine to choose or verify (`AG-COMMON-804`). The root cause is `confirmed` by an experiment anyone can re-run (E5), so a reviewer can check it without trusting the session. (6) E5 changed the row with a working wording; the wording proposed for the fix differs and is checked in `BW-PROG` (`DW-3`). (7) The check of criterion (iv) of `SC-F-01` is a heuristic plus reading of the hits, not an exact test; `INC-01` (b) does not automate it. (8) `diagnosis.md` is one file with sections of two roles: the version was raised to 2 for my sections and QA's text was not changed (verified with `git diff`). (9) Not verified (`AG-COMMON-606`): that QA agrees with the form of the check; that the owner accepts the proposed wording and place; that the Project Context entry can be added without a separate Decision |
| Next action | QA: answer `Q-02`. Owner: answer `Q-01`; apply the labels (`assumption:pending`, `needs:agent-answer` or `needs:human-answer` as the open Questions imply). Then a Code writer instance: re-check `BW-REF-RCA-005` and write the exit Handoff |

Exit criteria of `BW-REF-RCA` (checked on [diagnosis.md](diagnosis.md) version 2, [item.md](item.md) and this journal as stored):

| ID | Result | Where to check |
|---|---|---|
| `BW-REF-RCA-001` | met: Root cause has status, the fault location with revision, a four-step causal chain each with its evidence (E1 to E4), the introducing change, the blast radius, the test gap and the prevention actions | [diagnosis.md](diagnosis.md) Root cause |
| `BW-REF-RCA-002` | met: `confirmed`; experiment E5 changes only the faulty condition and procedure P stops showing the defect, and shows it again on the unchanged file | [diagnosis.md](diagnosis.md) Root cause (Status); [evidence/rca-experiments.txt](evidence/rca-experiments.txt) E5 |
| `BW-REF-RCA-003` | met: "none found", with the search (E7, 24 hits, each read) and the two near neighbours excluded with reasons | [diagnosis.md](diagnosis.md) Root cause (Blast radius) |
| `BW-REF-RCA-004` | met: Classification complete, every `L`, `S` and feature-size trigger has a result; the label `complexity:S` already on the card matches (the harness derives it, `BC-ENF-002`) | [diagnosis.md](diagnosis.md) Classification; [item.md](item.md) `labels` |
| `BW-REF-RCA-005` | **not met**: the row holds `SC-F-03` with Verifiability `confirmed` by QA-3, but by reference, without naming the location; awaiting QA (`Q-02`, blocking) | [diagnosis.md](diagnosis.md) Fix criteria; `Q-02` |
| `BW-REF-RCA-006` | met: Fix approach, Fix increment and Verification plan complete; the single option is "met" for every `must` criterion, `SC-F-02` provisionally on `PA-1` (`Q-01`) | [diagnosis.md](diagnosis.md) Fix approach (table) |
| `BW-REF-RCA-007` | met: `Q-01` is open and not blocking; `Q-02` is blocking, but its answer belongs in QA's Fix criteria, not in the sections of `BW-REF-RCA-007` | this journal `Q-01`, `Q-02` |
| `BW-REF-RCA-101` / `BW-REF-101` | met: nothing is implemented; no `ART-CHANGE`; no file outside `items/BG-001/` changed (`git status` shows only `items/BG-001/` and the other session's `items/FT-001/` files) | working tree |
| `BW-REF-102` | not met as written: no scratch line (Known issues (3)); no diagnostic code is on a change or integration line | Known issues |
| `BW-REF-RCA-102` | not applicable: the status is `confirmed` | [diagnosis.md](diagnosis.md) |
| `BW-REF-RCA-103` | met: Reproduction and Fix criteria are unchanged (`git diff` shows header rows and appended sections only) | `git diff -- items/BG-001/diagnosis.md` |

Self-verification (`AG-COMMON-601` to `AG-COMMON-604`): `diagnosis.md`, `item.md` and this journal were re-read as stored after writing; E1 to E7 were run in this session and their output is the evidence file (the second run of the script, after correcting the heuristic of check (iv), is the one stored); the line numbers, the commit hashes and the quotations of Root cause were checked against that output; IDs cited (`BW-*`, `AG-*`, `FW-*`, `BC-*`, `SC-F-*`, `PA-*`, `DW-*`, `Q-*`, `D-*`, `E1` to `E7`) were checked to exist. A section reference was corrected during this check (the trace table is §11 of the PRD, not §10, and the E7 search has 24 hits, not 28).

---

## Handoff: `Q-02` answered, `ART-DIAGNOSIS` version 3, 2026-12-03

| Field | Value |
|---|---|
| Phase | `BW-REF-RCA` (consultation by QA; the phase belongs to the Code writer, CW-1, who still holds the claim) |
| Role and instance | QA, manual-run session QA-5 |
| Date | 2026-12-03 |
| Reason | `exit` of a consultation: QA-5 holds no claim and no phase. The Handoff records the new version of the QA section, as the Amendment rule of §2.4 requires ("each new version is recorded in a Handoff") |
| Transition | None. No column change. The claim of CW-1 on `BW-REF-RCA` is not mine to release |
| Work done | Read the four sources (`AG-COMMON-001`): `ART-ITEM`; the latest Handoff (CW-1, `interruption`) and the open Question addressed to QA (`Q-02`; `Q-01` is routed to the owner, not to QA); the Fix criteria and Root cause of `diagnosis.md` version 2 and `bug.md`; the Project Context was not needed. Answered `Q-02` first (`AG-COMMON-201`). Changed only the `SC-F-03` row of Fix criteria: version 3 of [diagnosis.md](diagnosis.md) (the Version and Author rows of its header name this; no other cell and no section of the Code writer changed, checked with `git diff -- items/BG-001/diagnosis.md`: 3 changed lines, the header rows and the row `SC-F-03`). Re-confirmed Verifiability of `SC-F-03` with the procedure of `AG-QA-001`. Independence: I did not write the Root cause (CW-1) nor the earlier Fix criteria (QA-3); `AG-COMMON-412` is not engaged |
| Work remaining | Code writer: re-check `BW-REF-RCA-005` on the stored row, write the `BW-REF-RCA` exit Handoff. Owner: `Q-01`. QA, later: fix-side evidence and Status of `SC-F-01` to `SC-F-03` (`FW-REV-QA`). Owner or the Code writer: the `ART-ITEM` fields that still say `Q-02` is open (artifact index, `open gate`, `labels`: QA-5 may not write there in this run) |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, HEAD `25403d5` at the end of the session; uncommitted (QA does not commit in this run): `items/BG-001/diagnosis.md`, `items/BG-001/journal.md`. Nothing else open; no process or environment started |
| Known issues | (1) The header of `diagnosis.md` (Version, Author, Status) is not owned by one role; I changed Version and Author to record version 3 and left Status, whose text still says `BW-REF-RCA` has not exited and points at `Q-02`: it is stale as of this entry. (2) `SC-F-03` is verified by naming a location that comes from Root cause version 2; if that section changes, the row can go stale silently, and nothing in §2.4 triggers a re-confirmation. (3) The criterion `SC-F-03` is satisfied by editing one cell, so `SC-F-01` (i) and (ii) at that cell and `SC-F-03` overlap in what they observe; both are kept as the workflow mandates them. (4) Not verified: the fix side of every criterion (no fix revision) |
| Next action | Code writer: re-read `diagnosis.md` version 3 `SC-F-03`, check `BW-REF-RCA-005`, write the `BW-REF-RCA` exit Handoff |

Exit criteria: not applicable (consultation, not a phase exit). `BW-REF-RCA-005` as it stands on version 3, checked on [diagnosis.md](diagnosis.md) as stored: the row names the one location in scope and carries Verifiability `confirmed` by QA-5, 2026-12-03; judged met for the Code writer to confirm (`AG-COMMON-412`: QA does not exit the phase).

Self-verification (`AG-COMMON-601` to `AG-COMMON-604`): `diagnosis.md` and this journal were re-read as stored after writing; the commands of the Verifiability cell were run on the defect side in this session; IDs cited (`BW-REF-RCA-005`, `BW-REF-RCA-103`, `BW-REF-002`, `AG-QA-001`, `LB-30`, `SC-F-01`, `SC-F-03`, `Q-01`, `Q-02`) were checked to exist. Not verified (`AG-COMMON-606`): that the Code writer reads the row as naming the location.

## D-03: Answer to `Q-01`: a repository script as the first standing check

| Field | Value |
|---|---|
| `id` | `D-03` |
| Date | 2026-12-04 |
| Decided by | David Terranova (human owner), in the Claude Code conversation: "approve and follow your recommendations for the rest" (answer recorded in `Q-01`) |
| Kind | `other` (the answer to a Question rerouted to the owner that settles provisional assumptions; no core kind covers it, `BC-TYP-002`, as `FT-001` `D-05`) |
| Statement | `Q-01` **option 1**, with the specifics of the Code writer's recommendation: (a) one POSIX shell script that fails while `PRD-LRN-03` says the evaluation set starts with the `M5` pilot items and checks that the `M0` row still names the two `M0` items; (b) placed at `checks/prd-evaluation-set.sh`; (c) the check suite is every `checks/*.sh`, run from the repository root by `for c in checks/*.sh; do sh "$c" \|\| exit 1; done`; (d) the "Check suite and standing checks" entry of [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md) is part of the scope of `INC-01` and takes effect when the owner approves the change at `G-RELEASE`. `PA-1` and `PA-5` of [diagnosis.md](diagnosis.md) are **confirmed**. `PA-2` to `PA-4` stay provisional until `G-RELEASE` |
| Rationale | Owner's answer, following the recommendation of the Code writer (CW-1) and of the harness. `BW-REG-004` does not apply: the defect can be exercised by an automated test (experiment E6) |
| Artifacts and versions affected | None changed by this Decision. `ART-DIAGNOSIS` version 3 Fix increment `INC-01` already carries option 1; the observation window stays not required (`BW-VER-002`) |
| Related | `Q-01`; `PA-1`, `PA-5`; `FT-001` `F-52` |

---

## D-04: Root-cause analysis run on the `standard` tier accepted

| Field | Value |
|---|---|
| `id` | `D-04` |
| Date | 2026-12-04 |
| Decided by | David Terranova (human owner), in the Claude Code conversation: "approve and follow your recommendations for the rest", after being shown the deviation and the recommendation to accept it |
| Kind | `deviation` |
| Statement | The `BW-REF-RCA` work of the Code writer, manual-run session CW-1, ran on the `standard` tier (sonnet), against `AG-COMMON-805` (`BW-REF-RCA` runs on `deep` whatever the class). The work is **accepted as it stands**; it is not run again. The rest of `BW-REF-RCA`, the re-check of `BW-REF-RCA-005` and the exit Handoff, runs on the `deep` tier (opus) |
| Rationale | The error was the harness's (`F-63`), not the role's (`AG-COMMON-804`). The root cause is `confirmed` by an experiment anyone can re-run (E5, [evidence/rca-experiments.txt](evidence/rca-experiments.txt)), so its quality does not rest on the tier of the session. A rerun would cost one more session (about 200k tokens) for no new evidence |
| Artifacts and versions affected | None. `ART-DIAGNOSIS` version 3 Root cause unchanged |
| Related | `F-63` (`FT-001` friction log); Handoff `BW-REF-RCA` interruption, Known issues (5) |

---

## Handoff: `BW-REF-RCA` exit, 2026-12-04

| Field | Value |
|---|---|
| Phase | `BW-REF-RCA` (resumed after the Handoff `BW-REF-RCA` interruption of CW-1, 2026-12-03, which this entry cites instead of repeating) |
| Role and instance | Code writer, manual-run session CW-2. Tier `deep` as the harness states it (`AG-COMMON-805`); the runtime reports an Opus model; the effort setting is not visible to the role and is not mine to choose (`AG-COMMON-804`) |
| Date | 2026-12-04 |
| Reason | `exit` |
| Transition | `BW-REF-RCA` exit. For this class S item it is the last sub-phase of `BW-REF` (`BW-REF-FIXPLAN` skipped, `D-02`), so the column exits too: **In Refinement → In Progress**, forward, no `LB` ID. **Requested, not applied by CW-2:** the harness applies the column and the labels (`BC-ENF-002`). No `G-FIX`: class S and not security-sensitive ([diagnosis.md](diagnosis.md) Classification; `BW-CPX-002`, `BW-CPX-007`), so no Request is written: no human gate precedes In Progress. The claim of CW-2 on `BW-REF-RCA` is released by this entry (`FW-RES-007`) |
| Work done | Read the four sources (`AG-COMMON-001`): `ART-ITEM`; the latest Handoffs of the phase (CW-1 `interruption`, QA-5 consultation) and every Question of the item (`Q-01` answered by the owner, `D-03`; `Q-02` answered by QA-5); `ART-DIAGNOSIS` version 3 in full, `ART-BUG` (unchanged since `fcd594d`), `D-02` to `D-04`; the Project Context row "Check suite and standing checks". No Question is open in this journal or in `FT-001`'s, so none to process first (`FW-QST-006`); open Lessons for the Code writer or `all`: none (`LS-01` to `LS-03` of `FT-001` are the Product manager's). **The root-cause analysis was not redone** (`D-04`). Entry criteria `BW-REF-REPRO-001` to `-004` still hold on version 3, which changed only the `SC-F-03` row (`git diff 2675b2c HEAD -- items/BG-001/diagnosis.md`: the header rows Version and Author and that row). Recorded the takeover of the claim in `ART-ITEM` `claims` before any write (`FW-RES-002`, `FW-RES-007` second sentence; Known issues (1)). **`BW-REF-RCA-005` re-checked on version 3 as stored and against the repository:** the Statement and the Pass condition of `SC-F-03` name `docs/prd.md` §4.10, row `PRD-LRN-03`, column Requirement; the fault-location table of Root cause marks exactly one location "in scope", that one (`grep -c` of the bold "in scope" marker in `diagnosis.md`: 1); Verifiability is `confirmed` by QA-5, 2026-12-03, with method, environment and data, steps and deciding observation. The location exists as the row states it: `git show a426821:docs/prd.md`, searched for `PRD-LRN-03`, gives line 241 under the heading `### 4.10` (line 235) and line 420 (the §11 trace row), and `git diff a426821 HEAD -- docs/prd.md` is empty. **Fix approach, Fix increment and Verification plan checked against `D-03`: no change needed**, so `ART-DIAGNOSIS` stays at version 3 and nothing is recorded under the amendment rule of §2.4: (1) `INC-01` (b) carries `D-03` (a) and (b), the script form and the place `checks/prd-evaluation-set.sh`; (2) `INC-01` (c) carries `D-03` (c) and (d), the suite as every `checks/*.sh` with the same loop command, character for character, and the Project Context entry in scope, effective on the owner's approval; (3) the Fix approach row `SC-F-02`, "met, provisional on `Q-01` option 1", is met without condition now that option 1 is decided; (4) the Verification plan's "observation window: not required" rests on "regression test waived or deferred: false under `PA-1`", and `PA-1` is confirmed; (5) the assumption table lists `PA-1` to `PA-5`; `D-03` confirms `PA-1` and `PA-5`, and `PA-2` to `PA-4` stay for `G-RELEASE`. The sentences about the option-2 branch are moot but not false, and `D-03` itself records "None changed by this Decision" (Known issues (3)). Wrote this Handoff; updated `ART-ITEM` `claims` and artifact index. No file outside `items/BG-001/` was changed |
| Work remaining | (1) Harness: the column move, labels and `active sub-phases` (Next action). (2) `BW-PROG` (Code writer, new session, on its own change line): claim `INC-01` in the status row of [diagnosis.md](diagnosis.md) Fix increment, create the change line (`FW-PROG-IMPL-001`), implement scope (a) to (c), run `DW-1` to `DW-5`, write `ART-TEST` and the Tests column. (3) Then `BW-REV` (`FW-REV-CODE`, the `FW-REV-SEC` triage, `FW-REV-QA`, by other instances), `G-RELEASE` (class S, `PA-2` to `PA-4`, the Project Context entry), `FW-REL`, `BW-REL-VERIFY` |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, HEAD `f24a223` at the start and at the end of the session (the brief named `ff55831`; `f24a223` changes only `items/FT-001/metrics.md`). Uncommitted (the Code writer does not commit in this run): edited `items/BG-001/item.md`, `items/BG-001/journal.md`. `diagnosis.md` and `evidence/` unchanged. No change line, no scratch line, no process, environment or temporary file started |
| Known issues | (1) **Claim takeover, rules unclear** (`FW-RES-007`, `FW-QST-004`). `FW-RES-007` says the Handoff that "ends or interrupts the work" releases the claim; CW-1 kept it citing `FW-QST-004`, which says nothing about claims (the words "keeps the claim" are in the Questions & escalation field of feature-workflow `FW-PROG-IMPL`). `FT-001` read the rule the other way (PM-2's interruption released its claim; `F-06`). No rule says how another instance takes over a kept claim; `FW-RES-007` second sentence lets the owner or the harness release it "with a Decision", and none is recorded: CW-2's claim rests on the owner's instruction when launching this session. Proposed change: state in `FW-RES-007` that an `interruption` Handoff releases the claim and the next instance claims afresh, or, if kept claims are wanted, that the harness transfers one by recording the new instance in `ART-ITEM` `claims` with no separate Decision. Until then the harness may record the release as a Decision. (2) **`BW-REF-102` stays not met as written** (no scratch line, `F-65`). Treated as a constraint that does not hold the exit: it is not among `BW-REF-001` to `-005` nor `BW-REF-RCA-001` to `-007`. No Decision waives it (`D-04` covers the tier only); the risk it guards against is absent, because no line of the item exists, the E6 prototype lived in a temporary directory outside the repository that was removed, and [evidence/rca-experiments.txt](evidence/rca-experiments.txt) holds commands and output only. The harness may record a `deviation` if it wants this covered formally. For `BW-PROG`: the body of the E6 script was not kept, so E6 cannot be run again as written; write the check from `INC-01` (b), not from E6. (3) **Assumptions confirmed outside a gate** (`FW-QST-005`, `BW-REF-005`). `FW-QST-005` expects each provisional assumption to be confirmed in the next gate's Decision; `D-03`, not a gate, confirmed `PA-1` and `PA-5`, and no rule says whether the writing role updates the listed assumptions. The `G-RELEASE` Request lists `PA-2` to `PA-4` to confirm and cites `D-03` for `PA-1` and `PA-5`. Proposed change: when an answered Question confirms a listed assumption, its writer marks it "confirmed by `D-nn`" at the artifact's next version, without a version of its own. (4) **`ART-DIAGNOSIS` stays `draft` at the `BW-REF` exit** although `BW-REF` Outputs ask for `ready` when `G-FIX` does not apply: the header has no owner role and its Status still says `BW-REF-RCA` has not exited and points at `Q-02` (stale; `F-69`); and the sections Mitigation and Post-release obligations are absent, while §2.4 gives them to "the role that records the `D-MITIGATE` Decision" and "the role that defers the element", so with neither event no role is named to write "none" (`AG-COMMON-604`). The move to In Progress is not held: `BW-PROG` entry needs only `BW-REF-001` to `-005`. Proposed change: the owner of the last `BW-REF` sub-phase (Code writer for class S, Architect for M and L) writes "none" in those two sections when nothing was recorded, and sets `ready` at the column exit. (5) Not verified (`AG-COMMON-606`): E1 to E7 were not run again (`D-04`); the fix side of every criterion (no fix revision); that this session's effort meets "at least the M effort" of `AG-COMMON-805` |
| Next action | Harness (owner): move the item In Refinement → In Progress; derive the labels: clear `phase:rca` (cleared by this exit Handoff, `BW-LBL-001`), keep `sev:4`, `complexity:S` and `assumption:pending` (`PA-2` to `PA-4`), no `needs:*`; set `active sub-phases` to none until `BW-PROG` is claimed; commit. Then a Code writer instance on the class S column (`standard`, `AG-COMMON-801`): `BW-PROG` on `INC-01` |

Exit criteria of `BW-REF-RCA` (checked on [diagnosis.md](diagnosis.md) version 3, [item.md](item.md) and this journal as stored). Rows marked "unchanged" were met in CW-1's table and their sections are unchanged at version 3:

| ID | Result | Where to check |
|---|---|---|
| `BW-REF-RCA-001` | met, unchanged (Root cause not edited since version 2) | [diagnosis.md](diagnosis.md) Root cause; Handoff `BW-REF-RCA` interruption, its table |
| `BW-REF-RCA-002` | met, unchanged: `confirmed` by E5 | [diagnosis.md](diagnosis.md) Root cause, Status; [evidence/rca-experiments.txt](evidence/rca-experiments.txt) E5 |
| `BW-REF-RCA-003` | met, unchanged: "none found", with the E7 search | [diagnosis.md](diagnosis.md) Root cause, Blast radius |
| `BW-REF-RCA-004` | met, unchanged: Classification complete, F1 to F3 false, `complexity:S` on the card matches | [diagnosis.md](diagnosis.md) Classification; [item.md](item.md) `labels` |
| `BW-REF-RCA-005` | **met** (was not met): `SC-F-03` names the one fault location in scope, Verifiability `confirmed` by QA-5 (details in Work done) | [diagnosis.md](diagnosis.md) Fix criteria, row `SC-F-03`; Root cause, Fault location; `Q-02` |
| `BW-REF-RCA-006` | met, re-checked after `D-03`: the three sections are complete; the single option is "met" for `SC-F-01`, `SC-F-02` (no longer provisional: `Q-01` option 1) and `SC-F-03`; no change needed (Work done, (1) to (5)) | [diagnosis.md](diagnosis.md) Fix approach, Fix increment, Verification plan; `D-03` |
| `BW-REF-RCA-007` | met, re-checked: no Question of the item is open (`Q-01` answered, `D-03`; `Q-02` answered by QA-5) | this journal `Q-01`, `Q-02` |
| `BW-REF-RCA-101` / `BW-REF-101` | met: no fix implemented, no `ART-CHANGE`. `git diff a426821 HEAD -- docs/prd.md` is empty, `checks/` does not exist, the Project Context row "Check suite and standing checks" still reads "Not provided" (line 27); `PROJECT-CONTEXT.md` differs from `main` only by the `FT-001` commits `4f49c13` and `49a3478` | working tree at `f24a223` |
| `BW-REF-102` | not met as written; does not hold the exit (Known issues (2)) | Known issues (2); `F-65` |
| `BW-REF-RCA-102` | not applicable: the status is `confirmed` | [diagnosis.md](diagnosis.md) Root cause |
| `BW-REF-RCA-103` | met: CW-2 changed neither section; version 3 changed `SC-F-03` by QA-5, the section's writer | `git diff 2675b2c HEAD -- items/BG-001/diagnosis.md` |

Exit check of `BW-REF` (the column; the entry criteria of `BW-PROG`):

| ID | Result | Where to check |
|---|---|---|
| `BW-REF-001` | met: `BW-REF-REPRO` has its `exit` Handoff (QA-3, 2026-12-03); `BW-REF-RCA` has this one; `BW-REF-FIXPLAN` is skipped by `D-02` under `BW-CPX-002` | this journal |
| `BW-REF-002` | met: no Question of the item is `open` | this journal `Q-01`, `Q-02` |
| `BW-REF-003` | not applicable: `G-FIX` does not apply (class S, `security-sensitive` no; `BW-CPX-002`) | [diagnosis.md](diagnosis.md) Classification |
| `BW-REF-004` | met: F1, F2, F3 recorded false; no `D-CONVERT` needed | [diagnosis.md](diagnosis.md) Classification, feature-size triggers |
| `BW-REF-005` | met: `PA-1` to `PA-5` are listed in `ART-DIAGNOSIS` for `G-RELEASE`; `PA-1` and `PA-5` already confirmed by `D-03`, `PA-2` to `PA-4` provisional (Known issues (3)) | [diagnosis.md](diagnosis.md) Fix approach, provisional assumptions; `D-03` |
| `BW-REF-101` to `-104` (constraints) | 101 met (above); 102 not met as written (Known issues (2)); 103 not applicable (no re-entry); 104 met: `ART-BUG` unchanged since `fcd594d` | `git log -- items/BG-001/bug.md` |

Self-verification (`AG-COMMON-601` to `AG-COMMON-604`): `item.md` and this entry were re-read as stored after writing; `diagnosis.md` version 3 was read in full; every command cited in this entry was run in this session; the IDs cited (`BW-*`, `AG-*`, `FW-*`, `BC-*`, `SC-F-*`, `PA-*`, `DW-*`, `Q-01`, `Q-02`, `D-02` to `D-04`, `E5` to `E7`, `F-06`, `F-65`, `F-69`, `LS-01` to `LS-03`, commits) were checked to exist. Not verified: see Known issues (5).

---
