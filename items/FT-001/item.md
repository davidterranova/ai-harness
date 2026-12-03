# `ART-ITEM` FT-001

| Field | Value |
|---|---|
| `id` | `FT-001` |
| `title` | Validate the harness specifications on real work (M0) |
| `type` | `feature` |
| `human owner` | David Terranova (harness owner) |
| `priority` | `P1` (`D-01`), on the scale of [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md) |
| `column` | In Refinement (applied by the harness from the `FW-INPUT` exit Handoff, 2026-12-03) |
| `active sub-phases` | none claimed. `FW-REF-CRITERIA` interrupted by PM-3 (Handoff of reason `interruption`), waiting on `Q-07`; `Q-07` answered by QA-4 (all 31 criteria confirmed), so the Product manager can exit `FW-REF-CRITERIA` and request `G-SCOPE`. `FW-REF-PRODUCT` exited; `FW-REF-DESIGN` skipped (`D-03`). Applied by the harness |
| `labels` | `complexity:M` (`D-07`). No `needs:*` label: `Q-07` answered. Derived by the harness (`BC-ENF-002`), 2026-12-03 |
| `complexity class` | **M** (`D-07`, `D-CLASS` by the owner, 2026-12-03), from the Product manager PM-2 evaluation after `D-04` ([product.md](product.md) §8.2). Earlier: L, provisional (PM-1), resting on `L1` and `L3` counted true while unknown. `G-SCOPE` held |
| `user-facing` | **no** ([product.md](product.md) §8.1). `FW-REF-DESIGN` skipped by `D-03`, to be confirmed at the next gate. *(Row added for the manual run: board-core §3.2 has no field for it)* |
| `claims` | none at the end of session PM-4. Claim held by the Product manager, instance "manual-run session PM-4", during the session (2026-12-03): `FW-REF-CRITERIA` (exit after `Q-07`), recorded at the start, released by the Handoff `FW-REF-CRITERIA` exit (`FW-RES-007`). Earlier: none at the end of session PM-3. Claim held by PM-3 during its session: `FW-REF-CRITERIA` (resumption after `Q-04`), released by the Handoff `FW-REF-CRITERIA` interruption (second). Earlier, none at the end of session PM-2. Claims held by PM-2 during its session: `FW-REF-PRODUCT` (re-entry after `D-04`, `FW-QST-005`), released by the Handoff `FW-REF-PRODUCT` re-exit; `FW-REF-CRITERIA`, released by its interruption Handoff (`FW-RES-007`). Earlier: `FW-REF-PRODUCT` by PM-1, released by its exit Handoff |
| `artifact index` | `ART-BRIEF`: [brief.md](brief.md), version 3, `ready` (amended by `D-04`) · `ART-PRODUCT`: [product.md](product.md), version 3, `ready` (`D-07` recorded) · `ART-CRITERIA`: [criteria.md](criteria.md), version 2, `ready` (Verifiability `confirmed` on 31 of 31 `active` criteria: 19 by QA-2 in `Q-04`, 12 by QA-4 in `Q-07`) · `ART-JOURNAL`: [journal.md](journal.md), up to `RQ-03` (`G-SCOPE`) |
| `open gate` | `G-SCOPE`: `RQ-03`, `open`, requested by the Product manager (PM-4) on 2026-12-03 after the exit of `FW-REF-CRITERIA`. Awaits the human owner |
| `increments` | none |
| `links` | Created from milestone `M0` of [docs/prd.md](../../docs/prd.md) §7.1 and decision `HI-11` (`FW-TODO-103`). Related: [`BG-001`](../BG-001/item.md), created on 2026-12-03 by QA (QA-1) from `Q-03` and `D-04` (3), in TODO with `G-INTAKE` requested (link added by the harness, `F-32`); follow-up `FT-002` (created at closure to apply the Draft v3 change log, `D-04`, `ART-BRIEF` version 3 Dependencies). Overlap search of `FW-REF-PRODUCT-006`: none found |
| `harness version` | Started under: specifications Draft v2 (commit `a426821`). Runs under: the same, on `main` since 2026-12-03 (`D-06`) |
| `response window` | Project default |
| `resolution` | — |
