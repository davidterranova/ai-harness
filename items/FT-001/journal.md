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
| Status | `answered` |
| Answer | Verbatim, from David Terranova (human owner), received in the Claude Code conversation on 2026-12-03:<br><br>"- Requesting role should be the product manager<br>- Go ahead with a P1 priority and matching the the priority bands"<br><br>Recorded as `D-01` and `D-02` |

---

## D-01: `G-INTAKE` promote, priority `P1`

| Field | Value |
|---|---|
| `id` | `D-01` |
| Date | 2026-12-03 |
| Decided by | David Terranova (human owner), in the Claude Code conversation |
| Kind | `gate` |
| Gate | `G-INTAKE`, outcome `promote` |
| Statement | FT-001 enters the pipeline with priority `P1`. The project's priority scale is `P1` (highest) to `P4`, matching the bug priority bands of `BW-SEV-003` |
| Rationale | Owner's answer to `RQ-01` |
| Artifacts and versions covered | `ART-BRIEF` version 2, [brief.md](brief.md) (version 1 content, with the authoring role corrected by `D-02`) |
| Provisional assumptions | (a) priority scale: **confirmed**, recorded in [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md). (b) the owner is the human owner of every item of this project (`P-DEFAULT-OWNER`): **not answered**, stays provisional. (c) `BG-001` is created during the run as the brief describes: **not answered**, stays provisional. (b) and (c) are listed in the next gate request (`FW-QST-005`) |
| Transition | TODO → Input (`FW-TODO-005` met) |
| Related | `RQ-01` |

---

## D-02: Correction of `RQ-01`, requesting role

| Field | Value |
|---|---|
| `id` | `D-02` |
| Date | 2026-12-03 |
| Decided by | David Terranova (human owner), in the Claude Code conversation |
| Kind | `other` |
| Statement | The requesting role of `RQ-01` is the **Product manager**, not "Agent (Claude)". The agent that drafted the brief on the owner's request acted as the Product manager, as the participants of `FW-TODO` already allow ("The Product manager helps complete `ART-BRIEF` only when the human owner asks"). `ART-BRIEF` version 2 records the Product manager as the drafting role |
| Rationale | Owner's answer to `RQ-01`. Corrects `RQ-01` without editing it (append-only journal) |
| Artifacts and versions affected | `RQ-01`; `ART-BRIEF` version 1 → 2 (header only) |
| Related | `RQ-01`, `LS-01` |

---

## LS-01: Draft without naming the acting role

| Field | Value |
|---|---|
| `id` | `LS-01` |
| Role | Product manager |
| Date | 2026-12-03 |
| Trigger | The owner corrected the requesting role of `RQ-01` (`D-02`) |
| Pattern | An agent asked to help the human with a TODO item acted without naming the role it plays, although `FW-TODO` names the Product manager for that help. The request then had no valid requesting role |
| Rule concerned | `FW-TODO` (participants); agents README, role selection at session start |
| Proposed change | None to the workflow. The Product manager's role card should open with "you help complete `ART-BRIEF` in TODO only when the human owner asks" so that a session started for that purpose knows its role. Candidate for the friction log |
| Status | `open` |
