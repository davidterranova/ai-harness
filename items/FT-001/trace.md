# `ART-TRACE` FT-001: Validate the harness specifications on real work (M0)

| | |
|---|---|
| **Artifact** | `ART-TRACE` (feature-workflow §2.11) |
| **Item** | `FT-001` |
| **Version** | 1 |
| **Status** | `ready` (AR-2, 2026-12-04): columns Criterion, Increments and Verified at. Living afterwards: Tests by the Code writer, Evidence and Status by QA |
| **Author** | Architect, manual-run session AR-2 (first three columns) |
| **Date** | 2026-12-04 |
| **Based on** | `ART-CRITERIA` version 4 (`approved`, `D-12`, `c44bf9d`); `ART-PLAN` version 1, [plan.md](plan.md); `ART-RFC` version 2, [rfc.md](rfc.md) §4, §7.1 |

**Reading the Increments column.** Every `active` criterion maps to at least one increment (`FW-TRC-003`, `FW-REF-PLAN-004`). Several criteria are not delivered by an increment's change set: they hold on the records the sessions and the harness write, or they constrain every change set (`SC-F-14`, `SC-F-25`). For them the cell names the increments whose sessions and change sets they constrain, and says so in brackets (`F-97`: §2.11 has no value for "no increment"). `P-n` are the cross-item preconditions of [plan.md](plan.md) §4. "Verified at" `acceptance` means on the release candidate in `FW-REV-ACCEPT`; `PRV-n` checks are run after release ([rfc.md](rfc.md) §7.2).

| Criterion | Priority | Increments | Verified at | Tests | Evidence | Status |
|---|---|---|---|---|---|---|
| `SC-F-01` | should | `INC-01`, `INC-02` (constraint on their sessions) | `acceptance`; `PRV-3` after release | not applicable: `inspection` | — | `pending` |
| `SC-F-02` | should | `INC-01`, `INC-02` (constraint on their sessions) | `acceptance`; `PRV-3` | not applicable: `inspection` | — | `pending` |
| `SC-F-03` | must | `INC-01`, `INC-02` (their `G-INTEGRATE` Requests; the harness records answers) | `acceptance`; `PRV-3` | not applicable: `inspection` | — | `pending` |
| `SC-F-04` | must | `INC-01`; re-checked by `INC-02` | `acceptance`; `PRV-3` | not applicable: `inspection` | — | `pending` |
| `SC-F-05` | must | `INC-01`; re-checked by `INC-02` | `acceptance`; `PRV-3` | not applicable: `inspection` | — | `pending` |
| `SC-F-06` | must | `INC-01`; re-checked by `INC-02` | `acceptance`; `PRV-3` | not applicable: `inspection` | — | `pending` |
| `SC-F-07` | should | `INC-01`, `INC-02` (constraint on their sessions' Handoffs) | `acceptance`; `PRV-3` | not applicable: `inspection` | — | `pending` |
| `SC-F-08` | should | `INC-01` | `acceptance`; `PRV-3` | not applicable: `inspection` | — | `pending` |
| `SC-F-09` | must | `INC-01` (already true; compared with the date of the `G-PLAN` Decision) | `INC-01` | not applicable: `command` | — | `pending` |
| `SC-F-10` | must | `INC-02` (`P-1`) | `acceptance` | not applicable: `inspection` | — | `pending` |
| `SC-F-11` | — | none: `withdrawn` (`D-09`) | `PRV-2` after release | not applicable | — | `withdrawn` (`D-09`) |
| `SC-F-12` | must | `INC-02` (`P-2`) | `INC-02` | not applicable: `inspection` | — | `pending` |
| `SC-F-13` | must | `INC-02` | `INC-02` | not applicable: `command` and `inspection` | — | `pending` |
| `SC-F-14` | must | `INC-01`, `INC-02` (constraint on every change set) | `acceptance`; `PRV-4` on `main` | not applicable: `command` | — | `pending` |
| `SC-F-15` | must | `INC-01`; re-checked by `INC-02` (`P-4`) | `acceptance`, at the date of `ART-ACCEPT` | not applicable: `inspection` | — | `pending` |
| `SC-F-16` | should | `INC-01` | `acceptance`; `PRV-3` | not applicable: `inspection` | — | `pending` |
| `SC-F-17` | should | `INC-01`; re-checked by `INC-02` | `acceptance`; `PRV-3` | not applicable: `inspection` | — | `pending` |
| `SC-F-18` | should | `INC-01`, `INC-02` (constraint on their rework rounds) | `acceptance`; `PRV-3` | not applicable: `inspection` | — | `pending` |
| `SC-F-19` | must | `INC-01`; re-checked by `INC-02` (`P-1` for `BG-001`'s columns) | `acceptance`; `PRV-3` | not applicable: `inspection` | — | `pending` |
| `SC-F-20` | should | `INC-01` | `acceptance`; `PRV-3` | not applicable: `inspection` | — | `pending` |
| `SC-F-21` | must | `INC-02` (`P-1`) | `acceptance` | not applicable: `inspection` | — | `pending` |
| `SC-F-22` | must | `INC-02` (`P-3`) | `acceptance` | not applicable: `inspection` | — | `pending` |
| `SC-F-23` | should | `INC-02` (`P-3`) | `acceptance` | not applicable: `inspection` | — | `pending` |
| `SC-F-24` | — | none: `withdrawn` (`D-09`) | `PRV-1` after release | not applicable | — | `withdrawn` (`D-09`) |
| `SC-F-25` | must | `INC-01`, `INC-02` (constraint: nothing merged into `main`) | `acceptance` (release candidate, before the trunk integration) | not applicable: `command` | — | `pending` |
| `SC-F-26` | should | `INC-01`; re-checked by `INC-02` | `acceptance`; `PRV-3` | not applicable: `inspection` | — | `pending` |
| `SC-N-01` | should | `INC-01`, `INC-02` (constraint on every change set and record) | `acceptance`; `PRV-3` | not applicable: `command` | — | `pending` |
| `SC-N-02` | should | `INC-01`, `INC-02` (as `SC-N-01`) | `acceptance`; `PRV-3` | not applicable: `command` | — | `pending` |
| `SC-N-03` | should | `INC-02` (`change-log.md`) | `acceptance`; `closure.md` by `PRV-2` | not applicable: `inspection` | — | `pending` |
| `SC-N-04` | must | `INC-01`, `INC-02` (constraint: journals append-only) | `acceptance`; `PRV-3` | not applicable: `command` | — | `pending` |
| `SC-N-05` | should | `INC-02` | `acceptance`; `closure.md` by `PRV-2` | not applicable: `inspection` | — | `pending` |

31 rows: 29 `active` (15 `must`, 14 `should`), 2 `withdrawn`. Every increment appears in at least one row (`FW-REF-PLAN-005`): `INC-01` in 21, `INC-02` in 25.
