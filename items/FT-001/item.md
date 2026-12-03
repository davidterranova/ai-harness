# `ART-ITEM` FT-001

| Field | Value |
|---|---|
| `id` | `FT-001` |
| `title` | Validate the harness specifications on real work (M0) |
| `type` | `feature` |
| `human owner` | David Terranova (harness owner) |
| `priority` | `P1` (`D-01`), on the scale of [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md) |
| `column` | In Refinement (applied by the harness from the `FW-INPUT` exit Handoff, 2026-12-03) |
| `active sub-phases` | none claimed. `FW-REF-CRITERIA` interrupted by PM-2 (Handoff of reason `interruption`, 2026-12-03), waiting on `Q-04` (QA, blocking). `FW-REF-PRODUCT` exited (re-exit after `D-04`); `FW-REF-DESIGN` skipped (`D-03`). Applied by the harness |
| `labels` | `complexity:L` (provisional, class of record; `RQ-02` asks to lower it to M), `needs:agent-answer` (`Q-04` to QA, blocking), `needs:human-approval` (`D-CLASS` in `RQ-02`), `assumption:pending` (`A-5`; `A-6` and `A-7` from `Q-05` and `Q-06`). Derived by the harness (`BC-ENF-002`), 2026-12-03 |
| `complexity class` | **L, provisional** (class of record; Product manager PM-1, 2026-12-03). **Re-evaluated by the Product manager PM-2 on 2026-12-03 after `D-04`: M**, not applied because only the owner lowers a class (`D-CLASS`, `AG-PM-105`); decision requested in `RQ-02`. Triggers evaluated: `L1` to `L5` false; `S1` and `S3` unknown, counted false; `X1` false; `X2` true; `X3` true (the evaluation is in [product.md](product.md) §8.2). The L trigger values before the re-evaluation were `L1` and `L3` counted true (unknown)
| `user-facing` | **no** ([product.md](product.md) §8.1). `FW-REF-DESIGN` skipped by `D-03`, to be confirmed at the next gate. *(Row added for the manual run: board-core §3.2 has no field for it)* |
| `claims` | none at the end of session PM-2. Claims held by the Product manager, instance "manual-run session PM-2", during the session (2026-12-03): `FW-REF-PRODUCT` (re-entry for the amendment of `ART-PRODUCT` after `D-04`, `FW-QST-005`), released by the Handoff `FW-REF-PRODUCT` re-exit; `FW-REF-CRITERIA`, claimed at the start of the session, released by the Handoff `FW-REF-CRITERIA` interruption (`FW-RES-007`). Earlier: `FW-REF-PRODUCT` by PM-1, released by its exit Handoff |
| `artifact index` | `ART-BRIEF`: [brief.md](brief.md), version 3, `ready` (amended by `D-04`) · `ART-PRODUCT`: [product.md](product.md), version 2, `ready` · `ART-CRITERIA`: [criteria.md](criteria.md), version 1, `draft` (Verifiability pending QA, `Q-04`) · `ART-JOURNAL`: [journal.md](journal.md), up to the Handoff of `FW-REF-CRITERIA` (interruption) of PM-2 |
| `open gate` | none. Open decision point: `D-CLASS` in `RQ-02` (requested 2026-12-03, non-blocking). Open Questions: `Q-04` (QA, blocking `FW-REF-CRITERIA`), `Q-05` and `Q-06` (human owner, non-blocking). `G-SCOPE` is not requested yet: `FW-REF-CRITERIA` has not exited |
| `increments` | none |
| `links` | Created from milestone `M0` of [docs/prd.md](../../docs/prd.md) §7.1 and decision `HI-11` (`FW-TODO-103`). Related: [`BG-001`](../BG-001/item.md), created on 2026-12-03 by QA (QA-1) from `Q-03` and `D-04` (3), in TODO with `G-INTAKE` requested (link added by the harness, `F-32`); follow-up `FT-002` (created at closure to apply the Draft v3 change log, `D-04`, `ART-BRIEF` version 3 Dependencies). Overlap search of `FW-REF-PRODUCT-006`: none found |
| `harness version` | Started under: specifications Draft v2 (commit `a426821`). Runs under: the same, on `main` since 2026-12-03 (`D-06`) |
| `response window` | Project default |
| `resolution` | — |
