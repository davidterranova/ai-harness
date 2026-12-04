# FT-001 measures (M0 working notes, manual run)

Recorded by the owner acting as the harness (`BC-VER-003`, `PRD-STO-05`). Cost in dollars is not reported for subagent sessions in this run; tokens and wall-clock time are recorded instead.

## Sessions (manual run)

| Session | Role | Phases | Tier (model) | Tokens | Tool calls | Wall clock | Outcome | Cause of stop or rework |
|---|---|---|---|---|---|---|---|---|
| `PM-1` | Product manager | `FW-INPUT` pick-up, `FW-REF-PRODUCT` | `standard` (`sonnet`) | 244,328 | 21 | 9 min 42 s | `exit` (both phases) | — |
| `PM-2` | Product manager | `FW-REF-PRODUCT` re-entry after `D-04`, `FW-REF-CRITERIA` | `standard` (`sonnet`) | 246,936 | 32 | 10 min 8 s | `exit` (product), `interruption` (criteria, waiting on QA, `Q-04`) | `harness` (`F-38`: the phase needs a QA session before it can exit) |
| `QA-2` | QA | `FW-REF-CRITERIA` consultation (`Q-04`, verifiability) | `standard` (`sonnet`) | 195,768 | 23 | 6 min 32 s | answered: 19 confirmed, 11 objected | `item` (criteria wording) and `harness` (`F-47`, `F-48` caused 7 of the 11 objections) |
| `PM-3` | Product manager | `FW-REF-CRITERIA` resumed after `Q-04` | `standard` (`sonnet`) | 275,113 | 46 | 9 min 8 s | `interruption` (waiting on QA, `Q-07`) | `harness` (`F-46`: no re-confirmation loop; a second QA round is needed) |
| `QA-4` | QA | `FW-REF-CRITERIA` consultation (`Q-07`, re-confirmation of 12 rows) | `standard` (`sonnet`) | 207,273 | 23 | 6 min 37 s | answered: 12 confirmed, 0 objected | — |
| `PM-4` | Product manager | `FW-REF-CRITERIA` exit, `G-SCOPE` Request | `standard` (`sonnet`), **focused brief** (reading list given by the harness) | 128,936 | 16 | 1 min 44 s | `exit`; `RQ-03` | — |
| `CW-4` | Code writer | `BG-001` `BW-REL` activities 5 to 7 (clean-up, follow-ups `BG-002`, `FT-003`, `ART-CLOSURE`) | `standard` (`sonnet`), focused brief | 276,273 | 58 | 8 min 9 s | `exit`; item to Done | — |
| `AR-2` | Architect | `FT-001` `FW-REF-TECH` resumed (RFC v2) and exit, `FW-REF-PLAN` (plan, trace) and exit, `G-PLAN` Request | `deep` (`opus`), focused brief with item digest | 343,927 | 61 | 13 min 35 s | `exit` (both); `RQ-06` | — |
| `QA-9` | QA | `BG-001` `BW-REL-VERIFY` on the run trunk (`a7d12f3`, `950cb2a`) | `standard` (`sonnet`), focused brief | 181,604 | 27 | 3 min 46 s | `exit` | — |
| `QA-8` | QA | `BG-001` `FW-REV-ACCEPT` (version 2 on RC `2d6176e`), `G-RELEASE` Request | `standard` (`sonnet`), focused brief, worktree | 271,125 | 48 | 6 min 50 s | `exit`; `RQ-03` (`BG-001`) | — |
| `PM-6` | Product manager | `FT-001` `FW-REF-CRITERIA` (v4, exit), second `G-SCOPE` Request | `standard` (`sonnet`), focused brief | 181,001 | 29 | 4 min 8 s | `exit`; `RQ-05` | — |
| `QA-7` | QA | `FT-001` consultation: `Q-10` (re-confirm 3 criteria of v3), `Q-08` (RFC test strategy) | `standard` (`sonnet`), focused brief with a "when can this be true?" check | 246,571 | 45 | 9 min 7 s | `answered` (`Q-10` confirmed; `Q-08` 5 objections) | `harness` (`F-112`: found one more `must`, `SC-F-15`, observable only at Done) |
| `QA-6` | QA | `BG-001` `FW-REV-QA` and `FW-REV-ACCEPT` (class S, merged) on RC `311a2cb` | `standard` (`sonnet`), focused brief, worktree | 294,102 | 51 | 11 min 16 s | QA `pass`; acceptance `do-not-release` on `FW-REV-ACCEPT-005`; `RQ-02` | `harness` (`F-107`: open notes block acceptance) |
| `PM-5` | Product manager | `FT-001` `FW-REF-CRITERIA` re-entry by `LB-07` (`ART-CRITERIA` v3) | `standard` (`sonnet`), focused brief | 186,787 | 33 | 4 min 35 s | `interruption` (waiting on QA, `Q-10`) | `harness` (`F-101`: wording-only amendment needs a QA round and a second gate) |
| `AR-1` | Architect | `FT-001` `FW-REF-TECH` (full RFC, class M), stopped before `FW-REF-PLAN` | `deep` (`opus`), focused brief with item digest | 391,035 | 68 | 21 min 56 s | `interruption`; `RQ-04` (`D-AMEND-SCOPE`), `Q-08`, `Q-09` | `item` (four approved criteria unmeetable as worded) and `harness` (`F-94`) |
| `CR-1` | Code reviewer | `BG-001` `FW-REV-CODE` on `INC-01` | `deep` (`opus`), focused brief | 194,383 | 37 | 6 min 50 s | `pass`, 5 notes | — |
| `SA-1` | Security analyst | `BG-001` `FW-REV-SEC` on `INC-01` (triage only: no surface touched) | `deep` (`opus`), focused brief | 171,283 | 31 | 5 min 17 s | `pass`, 1 minor, 1 note | — |
| `CW-3` | Code writer | `BG-001` `BW-PROG` on `INC-01` (regression test, fix, `ART-CHANGE`, `ART-TEST`) | `standard` (`sonnet`), focused brief with item digest, worktree on `fix/BG-001-inc-01` | 207,516 | 57 | 7 min 23 s | `exit`; item to In Review | — |
| `CW-2` | Code writer | `BG-001` `BW-REF-RCA` exit (takeover of the CW-1 claim), `BW-REF` exit check | `deep` (`opus`), focused brief with item digest | 199,435 | 33 | 5 min 6 s | `exit`; item to In Progress | `harness` (`F-63`, `F-64`: a whole session to re-check one criterion and write a Handoff) |
| `QA-5` | QA | `BG-001` `BW-REF-RCA` consultation (`Q-02`) | `standard` (`sonnet`) | 140,030 | 14 | 1 min 38 s | answered (option 1); `ART-DIAGNOSIS` v3 | `harness` (`F-64`: session needed only because of rule ordering) |
| `CW-1` | Code writer | `BG-001` `BW-REF-RCA` | `standard` (`sonnet`): **wrong tier**, `deep` required (`AG-COMMON-805`, `F-63`) | 287,043 | 55 | 9 min 41 s | `interruption` (waiting on QA, `BG-001` `Q-02`) | `harness` (`F-64`: exit needs QA to name locations in `SC-F-03`) |
| `QA-3` | QA | `BG-001` `BW-INPUT` pick-up, `BW-REF-REPRO` | `standard` (`sonnet`) | 175,006 | 31 | 4 min 16 s | `exit` (both), `reproduced` 3 of 3 | — |
| `QA-1` | QA | `BG-001` `BW-TODO-TRIAGE` (item creation and triage) | `standard` (`sonnet`) | 201,667 | 29 | 3 min 55 s | `exit` | — |

Spec reading by `PM-1`: about 1,700 lines (45k to 50k tokens) before working (`F-21`). By `PM-2`: about 2,500 lines, read by grep and section. By `QA-2`: about 150 KB. By `PM-4`: a reading list of about 6 sections, plus the criteria rows and a few lines elsewhere; the cheapest session so far. By `QA-5`: about 40K characters. By `CW-1`: about 330 KB. By `PM-3`: about 3,000 lines of spec and records. By `QA-3`: about 120 KB. By `QA-1`: about 130 KB (bug workflow, board core, agents README, `qa.md`); bug rules that point to feature rules cost extra lookups.

## Human touchpoints (manual run)

| Date | Gate or Question | Response | Latency |
|---|---|---|---|
| 2026-12-03 | `G-INTAKE` (`RQ-01`) | promote, `P1`; requesting role corrected | Same conversation |
| 2026-12-03 | `Q-01` to `Q-03`, assumption (b), merge of Draft v2 (one batch) | `D-04`, `D-05`, `D-06` | Same conversation |
| 2026-12-03 | `RQ-02` (`D-CLASS`), `Q-05`, `Q-06`, `BG-001` `G-INTAKE` (one batch) | `D-07`; `BG-001` `D-01` | Same conversation |
| 2026-12-04 | `G-SCOPE` (`RQ-03`), `BG-001` `Q-01`, `BG-001` tier deviation (`F-63`), owner time (one batch) | `D-08`; `BG-001` `D-03`, `D-04`; owner time not given | Next day (asked 2026-12-03, answered 2026-12-04) |
| 2026-12-04 | `RQ-04` (`D-AMEND-SCOPE`), owner time | `D-09`; owner time 1.5 h on 2026-12-03 | Same conversation |
| 2026-12-04 | `BG-001` `RQ-02` (findings, readings), `FT-001` `SC-F-15` amendment (one batch) | `BG-001` `D-05`; `FT-001` `D-10`, `D-11` | Same conversation |
| 2026-12-04 | `FT-001` `RQ-05` (second `G-SCOPE`), `BG-001` `RQ-03` (`G-RELEASE`, with `D-TRUNK` and `D-CLEANUP` folded) (one batch) | `FT-001` `D-12`; `BG-001` `D-06` | Same conversation |
| 2026-12-04 | `FT-001` `RQ-06` (`G-PLAN`), owner time | `D-13`; 0.5 h on 2026-12-04 | Same conversation |

## Rework rounds (manual run)

| Item | Artifact | Round | `LB` ID | Counted entry | Cause |
|---|---|---|---|---|---|
| `FT-001` | `ART-PRODUCT` v1 → v2, `ART-BRIEF` v2 → v3 | 1 | none (re-entry for a rejected assumption, `FW-QST-005`; no `LB` ID covers it, `F-35`) | `D-04`; Handoff: `FW-REF-PRODUCT` re-exit after `D-04` | `item`: assumption `A-1` rejected by the owner |
| `FT-001` | `ART-CRITERIA` v1 → v2 (11 of 30 criteria objected by QA) | 1 | none (objection inside `FW-REF-CRITERIA`, not a backward transition) | Handoff: `FW-REF-CRITERIA` interruption, 2026-12-03 (PM-3, the second of that heading) | `item` (4 objections) and `harness` (7: same-day ordering `F-47`, no join keys `F-48`) |
| `FT-001` | `ART-CRITERIA` v2 → v3 (5 rows: 3 reworded, 2 withdrawn) | 1 | `LB-07` | `D-09`; Handoff: `FW-REF-CRITERIA` interruption (third), 2026-12-04 (PM-5) | `item` (criteria unmeetable as worded) and `harness` (`F-94`, `F-95`) |

## Owner time (manual run)

Owner time per working day and per item, with the hours of a working day, is required by `SC-F-15` and `SC-F-19`.

Stated by the owner on 2026-12-04, verbatim: "I spent around 1,5h yesterday" (2026-12-03, both items together).

| Date | Item | Column | Owner time | Source |
|---|---|---|---|---|
| 2026-12-03 | `FT-001` | TODO (`G-INTAKE`) | 0.25 h | Harness split of the owner's total by touchpoint (estimate) |
| 2026-12-03 | `FT-001` | In Refinement (`Q-01` to `Q-03`, `RQ-02`, `Q-05`, `Q-06`) | 1.0 h | Harness split (estimate) |
| 2026-12-03 | `BG-001` | TODO (`G-INTAKE`, `RQ-01`) | 0.25 h | Harness split (estimate) |
| 2026-12-03 | both | total | **1.5 h** | Owner |
| 2026-12-04 | `FT-001` | In Refinement (`RQ-03`, `RQ-04`, `D-10`/`D-11`, `RQ-05`, `RQ-06`) | 0.3 h | Harness split of the owner's total by touchpoint (estimate) |
| 2026-12-04 | `BG-001` | In Refinement (`Q-01`, tier deviation) 0.05 h; In Review (`RQ-02`) 0.075 h; Ready for Release (`RQ-03`) 0.075 h | 0.2 h | Harness split (estimate) |
| 2026-12-04 | both | total | **0.5 h** | Owner: "today time spent is 30min" |
| | both | cumulative | **2.0 h** | 0.25 of 4.5 working days (36 h, `TA-4`) |

Hours of a working day: **8 h**, confirmed by the owner at `G-PLAN` (`TA-4`, `D-13`). The split per item and column is the harness's estimate from the touchpoints, not the owner's figure (`F-104`).
