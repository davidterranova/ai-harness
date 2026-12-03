# `ART-JOURNAL` FT-001

Append-only (board-core §3.3). The only fields ever updated are a Question's or Request's status and answer fields. A correction is a new entry that references the one it corrects.

---

## RQ-01: `G-INTAKE` for FT-001

| Field | Value |
|---|---|
| `id` | `RQ-01` |
| Requesting role | Agent (Claude), on the owner's instruction to draft the brief |
| Date | 2026-12-03 |
| Gate | `G-INTAKE` (requested, `BC-INB-004`) |
| Item | `FT-001` |
| To approve | That FT-001 enters the pipeline now, with the brief as completed or endorsed by you, and with its priority |
| Artifacts | `ART-BRIEF` version 1, [brief.md](brief.md) (`draft`) |
| Options | **1. `promote`**: endorse or edit the brief, set the priority, and FT-001 moves to Input; the Product manager picks it up and refinement starts. **2. Keep in TODO**: the brief needs more work; nothing starts. **3. `abandon`**: M0 is dropped, and M2 is built on unvalidated specifications. |
| Recommendation | **1. `promote`**, priority `P1` on a provisional four-level scale `P1` (highest) to `P4`, matching the bug priority bands (`BW-SEV-003`). M0 gates `M2` and nothing else is waiting. Recording the scale is the first Project Context entry of the run |
| Provisional assumptions to confirm | (a) The scale `P1` to `P4` is acceptable as the project's priority scale until the Project Context is written. (b) The owner is the human owner of every item of this project (`P-DEFAULT-OWNER`). (c) The bug item `BG-001` is created during the run as the brief describes |
| Continues meanwhile | Nothing on FT-001. `M1` can start independently |
| Blocked meanwhile | FT-001 refinement, and therefore `M2` |
| Response window | None: `G-INTAKE` has no reminder unless one is requested; this request asks for none |
| Folded decision points | none |
| Status | `open` |
| Answer | — |
