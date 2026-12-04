# `ART-ITEM` FT-001

| Field | Value |
|---|---|
| `id` | `FT-001` |
| `title` | Validate the harness specifications on real work (M0) |
| `type` | `feature` |
| `human owner` | David Terranova (harness owner) |
| `priority` | `P1` (`D-01`), on the scale of [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md) |
| `column` | In Refinement (applied by the harness from the `FW-INPUT` exit Handoff, 2026-12-03) |
| `active sub-phases` | none claimed. `FW-REF-TECH` interrupted by the Architect (AR-1, Handoff `FW-REF-TECH` interruption, 2026-12-04): stopped under `AG-ARCH-201`, waiting on `RQ-04`; `FW-REF-PLAN` not started (its entry needs `ART-RFC` `ready`). To be applied by the harness. Earlier: `FW-REF-CRITERIA` exited (PM-4, 2026-12-03); `FW-REF-PRODUCT` exited; `FW-REF-DESIGN` skipped (`D-03`, confirmed at `G-SCOPE` by `D-08`). `FW-REF-TECH` may start and exit (`G-SCOPE` approved, `D-08`). Applied by the harness |
| `labels` | `complexity:M` (`D-07`). `needs:human-approval` cleared (`RQ-03` answered, `D-08`). Derived by the harness (`BC-ENF-002`), 2026-12-04 |
| `complexity class` | **M** (`D-07`, `D-CLASS` by the owner, 2026-12-03), from the Product manager PM-2 evaluation after `D-04` ([product.md](product.md) §8.2). Earlier: L, provisional (PM-1), resting on `L1` and `L3` counted true while unknown. `G-SCOPE` held |
| `user-facing` | **no** ([product.md](product.md) §8.1). `FW-REF-DESIGN` skipped by `D-03`, confirmed at `G-SCOPE` by `D-08`. *(Row added for the manual run: board-core §3.2 has no field for it)* |
| `claims` | none at the end of session AR-1. Claim held by the Architect, instance "manual-run session AR-1", during the session (2026-12-04): `FW-REF-TECH`, recorded at the start (`FW-RES-002`), released by the Handoff `FW-REF-TECH` interruption (`FW-RES-007`). Earlier: none at the end of session PM-4. Claim held by the Product manager, instance "manual-run session PM-4", during the session (2026-12-03): `FW-REF-CRITERIA` (exit after `Q-07`), recorded at the start, released by the Handoff `FW-REF-CRITERIA` exit (`FW-RES-007`). Earlier: none at the end of session PM-3. Claim held by PM-3 during its session: `FW-REF-CRITERIA` (resumption after `Q-04`), released by the Handoff `FW-REF-CRITERIA` interruption (second). Earlier, none at the end of session PM-2. Claims held by PM-2 during its session: `FW-REF-PRODUCT` (re-entry after `D-04`, `FW-QST-005`), released by the Handoff `FW-REF-PRODUCT` re-exit; `FW-REF-CRITERIA`, released by its interruption Handoff (`FW-RES-007`). Earlier: `FW-REF-PRODUCT` by PM-1, released by its exit Handoff |
| `artifact index` | `ART-BRIEF`: [brief.md](brief.md), version 3, `ready` (amended by `D-04`) · `ART-PRODUCT`: [product.md](product.md), version 3, `approved` (`D-08`, baselined at `97170d0`) · `ART-CRITERIA`: [criteria.md](criteria.md), version 2, `approved` (`D-08`, baselined at `97170d0`; Verifiability `confirmed` on 31 of 31 `active` criteria: 19 by QA-2 in `Q-04`, 12 by QA-4 in `Q-07`) · `ART-RFC`: [rfc.md](rfc.md), version 1, `draft` (Architect, AR-1, 2026-12-04; cannot be `ready` before `RQ-04` is answered) · `ART-JOURNAL`: [journal.md](journal.md), up to the Handoff `FW-REF-TECH` interruption, 2026-12-04 (`Q-08`, `Q-09` open, non-blocking; `RQ-04` open) |
| `open gate` | `D-AMEND-SCOPE`, Request `RQ-04`, requested 2026-12-04 by the Architect (AR-1) under `LB-07`; submitted: `ART-CRITERIA` version 2 (rows `SC-F-07`, `SC-F-11`, `SC-F-21`, `SC-F-24`, `SC-N-04`), `ART-RFC` version 1 (`draft`). Earlier: `G-SCOPE` closed by `D-08` (approve, 2026-12-04). Next gate after it: `G-PLAN` (or `G-SCOPE` again, `FW-REF-103`, if the criteria are amended) |
| `increments` | none |
| `links` | Created from milestone `M0` of [docs/prd.md](../../docs/prd.md) §7.1 and decision `HI-11` (`FW-TODO-103`). Related: [`BG-001`](../BG-001/item.md), created on 2026-12-03 by QA (QA-1) from `Q-03` and `D-04` (3), in TODO with `G-INTAKE` requested (link added by the harness, `F-32`); follow-up `FT-002` (created at closure to apply the Draft v3 change log, `D-04`, `ART-BRIEF` version 3 Dependencies). Overlap search of `FW-REF-PRODUCT-006`: none found |
| `harness version` | Started under: specifications Draft v2 (commit `a426821`). Runs under: the same, on `main` since 2026-12-03 (`D-06`) |
| `response window` | Project default |
| `resolution` | — |
