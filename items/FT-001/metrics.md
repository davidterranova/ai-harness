# FT-001 measures (M0 working notes)

Recorded by the owner acting as the harness (`BC-VER-003`, `PRD-STO-05`). Cost in dollars is not reported for subagent sessions in this run; tokens and wall-clock time are recorded instead.

## Sessions

| Session | Role | Phases | Tier (model) | Tokens | Tool calls | Wall clock | Outcome | Cause of stop or rework |
|---|---|---|---|---|---|---|---|---|
| `PM-1` | Product manager | `FW-INPUT` pick-up, `FW-REF-PRODUCT` | `standard` (`sonnet`) | 244,328 | 21 | 9 min 42 s | `exit` (both phases) | — |
| `QA-1` | QA | `BG-001` `BW-TODO-TRIAGE` (item creation and triage) | `standard` (`sonnet`) | 201,667 | 29 | 3 min 55 s | `exit` | — |

Spec reading by `PM-1`: about 1,700 lines (45k to 50k tokens) before working (`F-21`). By `QA-1`: about 130 KB (bug workflow, board core, agents README, `qa.md`); bug rules that point to feature rules cost extra lookups.

## Human touchpoints

| Date | Gate or Question | Response | Latency |
|---|---|---|---|
| 2026-12-03 | `G-INTAKE` (`RQ-01`) | promote, `P1`; requesting role corrected | Same conversation |
| 2026-12-03 | `Q-01` to `Q-03`, assumption (b), merge of Draft v2 (one batch) | `D-04`, `D-05`, `D-06` | Same conversation |

## Rework rounds

None so far.
