# `ART-ITEM` BG-001

| Field | Value |
|---|---|
| `id` | `BG-001` |
| `title` | `PRD-LRN-03` contradicts PRD §7.1 `M0` on the first items of the evaluation set |
| `type` | `bug` |
| `human owner` | David Terranova (harness owner), `P-DEFAULT-OWNER` (`BC-TYP-004`, `FT-001` `D-05`) |
| `priority` | `P3` (`D-01`, one band above the computed `P4`, reason in `D-01`), on the scale of [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md) |
| `column` | Input (applied by the harness from `D-01`, 2026-12-03) |
| `active sub-phases` | none at the end of session QA-3 (`BW-REF-REPRO` exited, `BW-REF-RCA` not claimed). Field and `phase:*` labels are the harness's to derive (`BC-ENF-002`); QA-3 did not edit the other derived fields (`column`, `labels`) |
| `labels` | `sev:4`, `complexity:S` (provisional). Derived by the harness (`BC-ENF-002`), 2026-12-03; `needs:human-approval` cleared by `D-01` |
| `complexity class` | **S, provisional** (QA-1, 2026-12-03, from the report alone). Triggers evaluated true: none of `L1` to `L5`, none of `F1` to `F3`; `S1`, `S2`, `S3`, `S5`, `S6` hold. Evaluation: [bug.md](bug.md) Triage. To be re-evaluated by the Code writer in `BW-REF-RCA` |
| `claims` | `BW-REF-REPRO`: QA, instance "manual-run session QA-3", recorded 2026-12-03 at pick-up (`BW-INPUT-003`), released by the Handoff `BW-REF-REPRO` exit of the same date (`FW-RES-007`); none held after it. Earlier: `BW-TODO-TRIAGE` by QA-1, released by its exit Handoff. Under the manual run the harness applies the column move that the pick-up requests (see the Handoff `BW-INPUT` exit), so `column` above still reads Input |
| `artifact index` | `ART-BUG`: [bug.md](bug.md), version 1, report sections endorsed at `G-INTAKE` (`D-01`); Triage section complete · `ART-DIAGNOSIS`: [diagnosis.md](diagnosis.md), version 1, `draft`; Reproduction and Fix criteria written (QA-3, 2026-12-03), the other sections not started · Evidence capture: [evidence/repro-attempts.txt](evidence/repro-attempts.txt) (output of the reproduction attempts, cited by `ART-DIAGNOSIS`; the catalogue has no entry for it) · `ART-JOURNAL`: [journal.md](journal.md), up to the Handoff `BW-REF-REPRO` exit and `Q-01` |
| `open gate` | none (`G-INTAKE` closed by `D-01`) |
| `increments` | none |
| `links` | Created by hand-off from `FT-001` (`FW-TODO-103`): the finding is `Q-03` of `FT-001`, reported by the Product manager (PM-1) in its Handoff of `FW-REF-PRODUCT` exit (Known issues (4)) and decided in `FT-001` `D-04`; this is the "related" item `BG-001` named in `FT-001` `ART-ITEM` `links`. No hand-off ID of the bug workflow covers it (see the Handoff known issues). **Created and driven by: QA, instance QA-1** (`FT-001` `D-05`: Draft v2 cannot express an agent as owner, so the human owner stays David Terranova and the role that drives the item is named here). Duplicate of: none (search in [bug.md](bug.md) Triage) |
| `harness version` | Started under: specifications Draft v2 (commit `a426821`). Runs under: the same |
| `response window` | Project default |
| `resolution` | — |
