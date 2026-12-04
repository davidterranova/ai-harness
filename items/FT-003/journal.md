# `ART-JOURNAL` FT-003

Append-only (board-core §3.3). The only fields ever updated are a Question's or Request's status and answer fields. A correction is a new entry that references the one it corrects.

---

## Handoff: creation of `FT-003` (`FW-TODO`), 2026-12-04

| Field | Value |
|---|---|
| Phase | `FW-TODO` (creation of the item as a follow-up, `FW-REL` activity 6 of `BG-001`, `BW-REL`) |
| Role and instance | Code writer, manual-run session CW-4, `standard` tier |
| Date | 2026-12-04 |
| Reason | `interruption`: nothing exits; the item is created in TODO and waits for the owner |
| Transition | none (the item starts in TODO) |
| Work done | Created `ART-ITEM`, `ART-BRIEF` (draft: Intent, Problem, Desired outcome, Known constraints, Dependencies, Out of scope, References; intake-complete as drafted, the owner endorses it) and this journal. **Type selection (`BW-GEN-004`).** `D-06` bundled `FU-1` (`F-SEC-01`) and `FU-3` (`KL-1` to `KL-4`, `F-CODE-01`, `F-QA-01`) into one item. The defect test (`BW-GEN-002`) was read for each of the seven elements. (b) needs a source of expected behaviour. The script's header and the Project Context entry say what the script does and that it is invoked with `sh`; for `F-CODE-01`, `F-QA-01`, `KL-1` to `KL-4` no source says the script should do more, so each is a wanted behaviour with no source, which is a feature (`BW-GEN-002`, last sentence). For `F-SEC-01`, the only candidate source is the universal expectation of no corruption of persisted data, and it needs a person to pass `--output=<path>` to the script; SA-1 found no trust boundary crossed (`BG-001` `D-05` (B)). I read the test as not holding, so the item is a `feature`. The reading to check is that one: if `F-SEC-01` is judged a defect, the owner closes the item and has a bug item created from the same draft (`BW-GEN-004`), and `HO-03` applies |
| Work remaining | Owner: complete or endorse `brief.md`, set the priority, decide `G-INTAKE`. Then `FW-INPUT` by the Product manager |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, head `28ac3ad`; new files `items/FT-003/item.md`, `brief.md`, `journal.md`, uncommitted (the run protocol: the harness commits). No scratch line; no process or environment started |
| Known issues | (1) Labels, priority and class are empty by design. (2) The `human owner` is David Terranova, not the creating agent (`FT-001` `D-05`, `F-24`). (3) Outcome 4 of the brief needs an environment the Project Context does not provide; the brief gives the alternative. (4) A bundle of mixed elements under one type is not provided for by `BW-GEN-004` (see the Handoff `BW-REL` exit of `BG-001`, Known issues). (5) Not verified: that the owner still wants all seven weaknesses in one item; `D-06` decided the bundle |
| Next action | Owner: the actions under Work remaining |

---
