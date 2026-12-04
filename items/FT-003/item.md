# `ART-ITEM` FT-003

| Field | Value |
|---|---|
| `id` | `FT-003` (`FT-002` is reserved for the follow-up of `FT-001`, which applies the Draft v3 change log; it is not used here) |
| `title` | Harden the standing check `checks/prd-evaluation-set.sh` (findings `F-SEC-01`, `F-CODE-01`, `F-QA-01` and known limitations `KL-1` to `KL-4` of `BG-001`) |
| `type` | `feature` (chosen by the creating role under `BW-GEN-004`; the reading is in the Known constraints of [brief.md](brief.md) and in the Handoff of [journal.md](journal.md)) |
| `human owner` | David Terranova (harness owner), `P-DEFAULT-OWNER` (`BC-TYP-004`: the human owner of the item it comes from, `BG-001`; `FT-001` `D-05`) |
| `priority` | not set: the human owner sets it at `G-INTAKE` (`FW-TODO-002`) |
| `column` | TODO (created 2026-12-04 by the Code writer, CW-4, at `FW-REL` activity 6 of `BG-001`; the column move, if any, is the harness's) |
| `active sub-phases` | none claimed. Next: the owner completes or endorses the brief, sets the priority and decides `G-INTAKE` (`FW-TODO`) |
| `labels` | none derived yet |
| `complexity class` | not evaluated: provisional class is set in refinement (`FW-CPX-001`) |
| `claims` | none. Created by the Code writer, instance "manual-run session CW-4" (`standard` tier), 2026-12-04 (no claim: creating an item in TODO is not a claim, `AG-COMMON-401`) |
| `artifact index` | `ART-BRIEF`: [brief.md](brief.md), version 1, `draft` (CW-4; the owner completes or endorses it) · `ART-JOURNAL`: [journal.md](journal.md), created with the item (a creation Handoff of CW-4) |
| `open gate` | none. `G-INTAKE` is the owner's to decide on his own initiative; no role has requested it |
| `increments` | none |
| `links` | Follow-up of [`BG-001`](../BG-001/item.md) (created by the Code writer CW-4 at `FW-REL` activity 6, `FW-REL-005`, `BW-GEN-004`, `FW-TODO-103`). Origin findings and limitations: `F-SEC-01`, `F-CODE-01`, `F-QA-01`, `KL-1` to `KL-4` of [accept.md](../BG-001/accept.md); Decisions `BG-001` `D-05` (A), `D-06` (which bundled `FU-1` and `FU-3` into one item). **Created and driven by: Code writer, instance CW-4** (`FT-001` `D-05`: the human owner stays David Terranova and the creating role is named here). Related, not a dependency: [`BG-002`](../BG-002/item.md) (Project Context entry wording, same origin item). Overlap search (`FW-REF-PRODUCT-006` is not run here): `ls items/` lists `BG-001`, `BG-002`, `FT-001` and this item; none other covers the script |
| `harness version` | Started under: specifications Draft v2 (commit `a426821`). Runs under: the same |
| `response window` | Project default |
| `resolution` | — |
