# `ART-ITEM` BG-001

| Field | Value |
|---|---|
| `id` | `BG-001` |
| `title` | `PRD-LRN-03` contradicts PRD §7.1 `M0` on the first items of the evaluation set |
| `type` | `bug` |
| `human owner` | David Terranova (harness owner), `P-DEFAULT-OWNER` (`BC-TYP-004`, `FT-001` `D-05`) |
| `priority` | Not set. Setting it belongs to the human owner at `G-INTAKE` (`BW-TODO-TRIAGE-103`, `BW-SEV-004`). QA proposes `P4` (severity `sev:4`, band adjustments in [bug.md](bug.md) Triage), on the scale of [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md) |
| `column` | TODO |
| `active sub-phases` | none: `BW-TODO-TRIAGE` was claimed and exited by QA-1 on 2026-12-03 (Handoff in [journal.md](journal.md)); the item waits for `G-INTAKE` |
| `labels` | `sev:4`, `complexity:S` (provisional), `needs:human-approval` (open `RQ-01`). Derived by the harness from the recorded state (`BC-ENF-002`), 2026-12-03. Not applicable: `security-sensitive`, `expedited`, `mitigated` |
| `complexity class` | **S, provisional** (QA-1, 2026-12-03, from the report alone). Triggers evaluated true: none of `L1` to `L5`, none of `F1` to `F3`; `S1`, `S2`, `S3`, `S5`, `S6` hold. Evaluation: [bug.md](bug.md) Triage. To be re-evaluated by the Code writer in `BW-REF-RCA` |
| `claims` | none. `BW-TODO-TRIAGE` was claimed by QA, instance "manual-run session QA-1" (a Claude Code session of the paper-prototype run, which has no instance identity scheme), when the item was created, and released by the exit Handoff of `BW-TODO-TRIAGE` (`FW-RES-007`) |
| `artifact index` | `ART-BUG`: [bug.md](bug.md), version 1, `draft` (report sections await the owner's endorsement; Triage section complete) · `ART-JOURNAL`: [journal.md](journal.md), up to the Handoff of `BW-TODO-TRIAGE` exit |
| `open gate` | `G-INTAKE`, `RQ-01`, requested by QA on 2026-12-03; submitted: `ART-BUG` version 1 |
| `increments` | none |
| `links` | Created by hand-off from `FT-001` (`FW-TODO-103`): the finding is `Q-03` of `FT-001`, reported by the Product manager (PM-1) in its Handoff of `FW-REF-PRODUCT` exit (Known issues (4)) and decided in `FT-001` `D-04`; this is the "related" item `BG-001` named in `FT-001` `ART-ITEM` `links`. No hand-off ID of the bug workflow covers it (see the Handoff known issues). **Created and driven by: QA, instance QA-1** (`FT-001` `D-05`: Draft v2 cannot express an agent as owner, so the human owner stays David Terranova and the role that drives the item is named here). Duplicate of: none (search in [bug.md](bug.md) Triage) |
| `harness version` | Started under: specifications Draft v2 (commit `a426821`). Runs under: the same |
| `response window` | Project default |
| `resolution` | — |
