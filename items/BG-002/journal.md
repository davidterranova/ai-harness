# `ART-JOURNAL` BG-002

Append-only (board-core §3.3). The only fields ever updated are a Question's or Request's status and answer fields. A correction is a new entry that references the one it corrects.

---

## Handoff: creation of `BG-002` (`BW-TODO`), 2026-12-04

| Field | Value |
|---|---|
| Phase | `BW-TODO` (creation of the item as a follow-up, `FW-REL` activity 6 of `BG-001`, `BW-REL`) |
| Role and instance | Code writer, manual-run session CW-4, `standard` tier |
| Date | 2026-12-04 |
| Reason | `interruption`: nothing exits; the item is created in TODO and waits for QA and the owner |
| Transition | none (the item starts in TODO) |
| Work done | Created `ART-ITEM`, `ART-BUG` (report sections drafted from the findings and Decisions named in `links`; `AG-COMMON-401`) and this journal. **Type selection (`BW-GEN-004`).** Defect test (`BW-GEN-002`), read by the creating role: (a) the observed behaviour is on the run trunk, which plays the trunk in this run (`BG-001` `D-06`, `FT-001` `F-86`): `PROJECT-CONTEXT.md` at `a7d12f3`. (b) A source of expected behaviour exists: a human Decision stating that the entry was intended to read otherwise, `BG-001` `D-05` (A) confirmed by `D-06`, with the wording in `accept.md`. So the test is read as holding and the type is `bug`, as `BG-001` itself was (a documentation text against a Decision). Reading to check: the Decision is the only source, and one of the three findings (`F-SEC-02`) asks for missing text rather than correcting a wrong one; the owner or QA may judge the test not to hold, in which case `BW-GEN-004` has the owner close the item (`AB-01`) and have a feature item created from the same draft |
| Work remaining | QA: `BW-TODO-TRIAGE` (defect test, duplicate search, severity, band, class, expedited eligibility). Owner: priority and `G-INTAKE` |
| Location and revision of work in progress | Working tree of `feat/FT-001-m0-paper-prototype`, head `28ac3ad`; new files `items/BG-002/item.md`, `bug.md`, `journal.md`, uncommitted (the run protocol: the harness commits). No scratch line; no process or environment started |
| Known issues | (1) Labels, priority and class are empty by design (not mine to set). (2) The `human owner` is David Terranova, not the creating agent (`FT-001` `D-05`, `F-24`). (3) The entry is changed only through a change set approved at `G-RELEASE`, because `PROJECT-CONTEXT.md` is a Project Context rule file that no agent changes on its own (`AG-COMMON-413`; `ART-ACCEPT` of `BG-001`, "Note on edits before approval"). (4) Not verified: that the three rewordings listed in `BG-001` `accept.md` are still the owner's wish; the owner reads them at `G-INTAKE` |
| Next action | QA (new session): `BW-TODO-TRIAGE` on `bug.md`. Owner: set the priority; `G-INTAKE` when the item should enter the pipeline |

---
