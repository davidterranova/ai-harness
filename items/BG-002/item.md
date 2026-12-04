# `ART-ITEM` BG-002

| Field | Value |
|---|---|
| `id` | `BG-002` |
| `title` | The Project Context entry "Check suite and standing checks" misdescribes the suite (tools named, suite command, read-only property) |
| `type` | `bug` (chosen by the creating role under `BW-GEN-004`; the reading is in the Handoff of [journal.md](journal.md)) |
| `human owner` | David Terranova (harness owner), `P-DEFAULT-OWNER` (`BC-TYP-004`: the human owner of the item it comes from, `BG-001`; `FT-001` `D-05`) |
| `priority` | not set: the human owner sets it at `G-INTAKE` (`FW-TODO-002`); QA proposes a band at `BW-TODO-TRIAGE` (`BW-TODO-TRIAGE-103`) |
| `column` | TODO (created 2026-12-04 by the Code writer, CW-4, at `FW-REL` activity 6 of `BG-001`; the column move, if any, is the harness's) |
| `active sub-phases` | none claimed. Next: `BW-TODO-TRIAGE` by QA, then `G-INTAKE` by the human owner |
| `labels` | none derived yet (`sev:*` and `complexity:*` come from the triage, `BC-ENF-002`) |
| `complexity class` | not evaluated: provisional class is QA's at `BW-TODO-TRIAGE` |
| `claims` | none. Created by the Code writer, instance "manual-run session CW-4" (`standard` tier), 2026-12-04 (no claim: creating an item in TODO is not a claim, `AG-COMMON-401`) |
| `artifact index` | `ART-BUG`: [bug.md](bug.md), version 1, `draft` (report sections by CW-4; Triage section not written, QA's) · `ART-JOURNAL`: [journal.md](journal.md), created with the item (a creation Handoff of CW-4) |
| `open gate` | none. `G-INTAKE` is not requested: no role has to request it for an item that QA triages as `sev:3` or `sev:4` (`BW-HUM-002`); QA requests it for `sev:1` or `sev:2` (`BW-TODO-TRIAGE-007`) |
| `increments` | none |
| `links` | Follow-up of [`BG-001`](../BG-001/item.md) (created by the Code writer CW-4 at `FW-REL` activity 6, `FW-REL-005`, `BW-GEN-004`, `FW-TODO-103`; no hand-off ID covers a bug-to-bug follow-up, see the Handoff of [journal.md](journal.md)). Origin findings: `F-CODE-02`, `F-CODE-05` ([review-INC-01-code-r1.md](../BG-001/review-INC-01-code-r1.md)), `F-SEC-02` ([review-INC-01-security-r1.md](../BG-001/review-INC-01-security-r1.md)); Decisions `BG-001` `D-05` (A), `D-06`. **Created and driven by: Code writer, instance CW-4** (`FT-001` `D-05`: the human owner stays David Terranova and the creating role is named here). Related, not a dependency: [`FT-003`](../FT-003/item.md) (hardening of `checks/prd-evaluation-set.sh`, same origin item; the two touch different files). Duplicate of: none known; the duplicate search is QA's |
| `harness version` | Started under: specifications Draft v2 (commit `a426821`). Runs under: the same |
| `response window` | Project default |
| `resolution` | — |
