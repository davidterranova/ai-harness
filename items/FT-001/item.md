# `ART-ITEM` FT-001

| Field | Value |
|---|---|
| `id` | `FT-001` |
| `title` | Validate the harness specifications on real work (M0) |
| `type` | `feature` |
| `human owner` | David Terranova (harness owner) |
| `priority` | `P1` (`D-01`), on the scale of [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md) |
| `column` | In Refinement (applied by the harness from the `FW-INPUT` exit Handoff, 2026-12-03) |
| `active sub-phases` | none: `FW-REF-PRODUCT` exited; `FW-REF-DESIGN` skipped (`D-03`); `FW-REF-CRITERIA` ready to be claimed by the Product manager |
| `labels` | `complexity:L` (provisional), `assumption:pending` (`A-5`, assumption (c) of `D-01`; `A-1` to `A-4` settled by `D-04` and `D-05`). Derived by the harness (`BC-ENF-002`) |
| `complexity class` | **L, provisional** (Product manager, 2026-12-03; to be re-evaluated after `D-04` removed the spec edits from scope). Triggers evaluated true: `L1` (unknown, counted true) and `L3` (unknown, counted true). `L2`, `L4`, `L5` false. `S1`, `S3` counted false; `X1` false, `X3` false; `X2` provisional (surfaces (b), (k) unknown). Evaluation and what would lower it: [product.md](product.md) §8.2. Only the owner lowers it (`D-CLASS`) |
| `user-facing` | **no** ([product.md](product.md) §8.1). `FW-REF-DESIGN` skipped by `D-03`, to be confirmed at the next gate. *(Row added for the manual run: board-core §3.2 has no field for it)* |
| `claims` | none. `FW-REF-PRODUCT` was claimed on 2026-12-03 by the Product manager, instance "manual-run session PM-1" (a Claude Code session of the paper-prototype run, which has no instance identity scheme), at pick-up (`FW-INPUT-003`), and released by the exit Handoff of `FW-REF-PRODUCT` (`FW-RES-007`) |
| `artifact index` | `ART-BRIEF`: [brief.md](brief.md), version 2, `ready` · `ART-PRODUCT`: [product.md](product.md), version 1, `ready` · `ART-JOURNAL`: [journal.md](journal.md), up to `D-06` (`Q-01` to `Q-03` answered, `D-04`) |
| `open gate` | none |
| `increments` | none |
| `links` | Created from milestone `M0` of [docs/prd.md](../../docs/prd.md) §7.1 and decision `HI-11` (`FW-TODO-103`). Related: `BG-001` (to be created during the run); follow-up `FT-002` (created at closure to apply the Draft v3 change log, `D-04`). Overlap search of `FW-REF-PRODUCT-006`: none found |
| `harness version` | Started under: specifications Draft v2 (commit `a426821`). Runs under: the same, on `main` since 2026-12-03 (`D-06`) |
| `response window` | Project default |
| `resolution` | — |
