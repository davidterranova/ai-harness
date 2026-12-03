# FT-001 measures (M0 working notes)

Recorded by the owner acting as the harness (`BC-VER-003`, `PRD-STO-05`). Cost in dollars is not reported for subagent sessions in this run; tokens and wall-clock time are recorded instead.

## Sessions

| Session | Role | Phases | Tier (model) | Tokens | Tool calls | Wall clock | Outcome | Cause of stop or rework |
|---|---|---|---|---|---|---|---|---|
| `PM-1` | Product manager | `FW-INPUT` pick-up, `FW-REF-PRODUCT` | `standard` (`sonnet`) | 244,328 | 21 | 9 min 42 s | `exit` (both phases) | — |
| `PM-2` | Product manager | `FW-REF-PRODUCT` re-entry after `D-04`, `FW-REF-CRITERIA` | `standard` (`sonnet`) | 246,936 | 32 | 10 min 8 s | `exit` (product), `interruption` (criteria, waiting on QA, `Q-04`) | `harness` (`F-38`: the phase needs a QA session before it can exit) |
| `QA-2` | QA | `FW-REF-CRITERIA` consultation (`Q-04`, verifiability) | `standard` (`sonnet`) | 195,768 | 23 | 6 min 32 s | answered: 19 confirmed, 11 objected | `item` (criteria wording) and `harness` (`F-47`, `F-48` caused 7 of the 11 objections) |
| `QA-3` | QA | `BG-001` `BW-INPUT` pick-up, `BW-REF-REPRO` | `standard` (`sonnet`) | 175,006 | 31 | 4 min 16 s | `exit` (both), `reproduced` 3 of 3 | — |
| `QA-1` | QA | `BG-001` `BW-TODO-TRIAGE` (item creation and triage) | `standard` (`sonnet`) | 201,667 | 29 | 3 min 55 s | `exit` | — |

Spec reading by `PM-1`: about 1,700 lines (45k to 50k tokens) before working (`F-21`). By `PM-2`: about 2,500 lines, read by grep and section. By `QA-2`: about 150 KB. By `QA-3`: about 120 KB. By `QA-1`: about 130 KB (bug workflow, board core, agents README, `qa.md`); bug rules that point to feature rules cost extra lookups.

## Human touchpoints

| Date | Gate or Question | Response | Latency |
|---|---|---|---|
| 2026-12-03 | `G-INTAKE` (`RQ-01`) | promote, `P1`; requesting role corrected | Same conversation |
| 2026-12-03 | `Q-01` to `Q-03`, assumption (b), merge of Draft v2 (one batch) | `D-04`, `D-05`, `D-06` | Same conversation |
| 2026-12-03 | `RQ-02` (`D-CLASS`), `Q-05`, `Q-06`, `BG-001` `G-INTAKE` (one batch) | `D-07`; `BG-001` `D-01` | Same conversation |

## Rework rounds

| Item | Artifact | Round | Cause |
|---|---|---|---|
| `FT-001` | `ART-PRODUCT` v1 → v2, `ART-BRIEF` v2 → v3 | 1 | `item`: assumption `A-1` rejected by the owner (`D-04`) |
| `FT-001` | `ART-CRITERIA` v1 (11 of 30 criteria objected by QA) | 1 | `item` (4) and `harness` (7: same-day ordering `F-47`, no join keys `F-48`) |
