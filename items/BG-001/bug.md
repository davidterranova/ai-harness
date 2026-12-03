# `ART-BUG` BG-001: PRD-LRN-03 contradicts PRD §7.1 M0 on the first items of the evaluation set

| | |
|---|---|
| **Artifact** | `ART-BUG` (bug workflow §2.3) |
| **Item** | `BG-001` |
| **Version** | 1 |
| **Status** | `draft`: the report sections are a draft by the creating agent until the human owner endorses them by promoting the item at `G-INTAKE` (`AG-COMMON-401`, `AG-COMMON-410`); the Triage section is complete |
| **Author** | Report sections: drafted by QA (manual-run session QA-1) from the report of the Product manager (session PM-1) and from the owner's instruction to create the item; owner of the sections: the human owner. Triage section: QA (QA-1) |
| **Date** | 2026-12-03 |

## Summary

`docs/prd.md` states two incompatible things about the first members of the evaluation set: requirement `PRD-LRN-03` says it starts with the two pilot items of `M5`, and the exit criteria of milestone `M0` in §7.1 say the two `M0` items are kept as the first reference items.

## Observed behaviour

On `main`, `docs/prd.md` contains both of these statements, quoted verbatim:

1. §4.10 (Learning loop and evaluation), row `PRD-LRN-03`: "The evaluation set starts with the two pilot items of M5 (as reference items with their recorded outcomes) and grows by one item per type and class as they are completed".
2. §7.1 (Plan), row `M0`, column Exit criteria: "Both items reach Done with every gate recorded in their journals; every friction point recorded; a Draft v3 change log for the specifications; both items kept as the first reference items".

Both cannot hold: the first items of the set are either the two `M5` items or the two `M0` items.

## Expected behaviour

The two `M0` items (`FT-001` and `BG-001`) are the first reference items of the evaluation set, and `PRD-LRN-03` says so (or no longer says otherwise). The `M5` items are added to the set later.

**Source** (`BW-GEN-002`): (1) a human Decision stating that the behaviour was intended to be otherwise: `FT-001` `D-04` item (3), answer of David Terranova (human owner) to `Q-03`, 2026-12-03: "The brief holds: `FT-001` and `BG-001` are the first reference items of the evaluation set; `PRD-LRN-03` is corrected outside this item"; (2) the project's documentation: `docs/prd.md` §7.1, row `M0`, quoted above. Supporting, not a source on its own: Desired outcome 5 of `ART-BRIEF` of `FT-001`, endorsed at `G-INTAKE` (`FT-001` `D-01`).

## Where observed

| | |
|---|---|
| Environment | The repository, `docs/prd.md` on the trunk `main` (no deployed system exists) |
| Revision | `main` at `a426821` (full: `a4268215927136192e4f7995f9514320d9080159`), which is Draft v2 merged into the trunk (`FT-001` `D-06`) |
| Exposure | `unreleased`: present on the trunk only; the harness has no release |
| First observation | 2026-12-03, by the Product manager (PM-1) while refining `FT-001`; it asked the owner as `Q-03` of `FT-001` |

## Steps or conditions

1. Read `docs/prd.md` on `main` at `a426821`, §4.10, row `PRD-LRN-03`.
2. Read the same file, §7.1, row `M0`, column Exit criteria.
3. Compare what each says the evaluation set starts with.

No condition other than having both passages in view is known.

## Evidence

- Error text or trace: not applicable (a document, not a running system). The two passages are quoted under Observed behaviour.
- Capture: `git show main:docs/prd.md | sed -n '241p;307p'` run by QA-1 on 2026-12-03 prints exactly the two rows quoted above (line 241 and line 307 of the file at `a426821`).
- Read in the same session, not part of the report: §7.1 row `M5`, column Exit criteria, ends "the two items added to the evaluation set" (line 312). No analysis is attempted here (`BW-TODO-103`).
- Occurrences over a period: one pair of passages, first seen 2026-12-03.
- Affected users: the harness owner, who is the only user, and whoever builds `M2` to `M6` from the PRD. Not measured.

## Workaround

A reader who knows `FT-001` `D-04` item (3) takes `FT-001` and `BG-001` as the first reference items and obtains the expected outcome without any change. The PRD itself carries no pointer to that Decision, so a reader of the PRD alone has no workaround.

## Reporter and origin

Reported by the Product manager (PM-1): `FT-001` journal, Handoff of `FW-REF-PRODUCT` exit, Known issues (4), and `Q-03`. The owner decided the question in `FT-001` `D-04`. The item was created by QA (QA-1) on the owner's instruction, in the manual run of `FT-001`. Origin item: `FT-001` (finding: `Q-03`).

## References

- [FT-001 journal](../FT-001/journal.md): `Q-03`, `D-04`, Handoff of `FW-REF-PRODUCT` exit, `D-06`.
- [FT-001 brief](../FT-001/brief.md): Desired outcome 5.
- `docs/prd.md` §4.10 `PRD-LRN-03`, §7.1 `M0` and `M5`; `feedback-and-suggestions.md` `HI-07`.

## Triage (written by QA, QA-1, 2026-12-03)

**Defect test** (`BW-GEN-002`): **holds.**
- (a) Present on the trunk: `docs/prd.md` on `main` at `a426821` (`git show main:docs/prd.md`, lines 241 and 307).
- (b) Contradicts a source of expected behaviour: the source used is the human Decision `FT-001` `D-04` item (3) (the behaviour was intended to be otherwise), and the project's documentation `docs/prd.md` §7.1 row `M0`. No `D-CONVERT` is needed: a source exists.

**Duplicate search** (`BW-CLS-001`, `AG-QA-011`):

| Item compared | State | Result of `BW-CLS-001` |
|---|---|---|
| `FT-001` | open, type `feature` | Not a duplicate. The test needs an Expected behaviour that does not differ, and one of: (a) a reproduction procedure of A, (b) a fault location in A's Root cause, (c) a fix of A. `FT-001` is a feature item and has none of them, so none of (a) to (c) can hold. `FT-001` is the origin of this item, not a duplicate of it |

Query: `ls items/` on the working tree, and `git ls-tree -r --name-only <branch> | grep '^items/'` on each of the three local branches (`main`, `docs/apply-decisions-2026-12-03`, `feat/FT-001-m0-paper-prototype`); the repository has no remote. Only `items/FT-001` exists, on `feat/FT-001-m0-paper-prototype`. No closed item exists. Other defect candidates in the `FT-001` friction log (`F-07`, `F-09`) are log entries, not items, and have different expected behaviours.

**Severity** (`BW-SEV-001`, `AG-QA-012`): **`sev:4` trivial**, criterion (i): "no scenario fails: the defect is limited to wording, layout, logging or documentation".
- Rows (a) to (d) are false: no persisted data, security control, deployable component or core scenario is involved; the Project Context lists no core scenario.
- Rows (e) to (h) need "a scenario fails". The evidence shows none: the defect is a contradiction between two passages of a document, and no situation has occurred in which the outcome stated by the source was not obtained (the evaluation set does not exist yet, `M5` has not started). Row (h) would also need a workaround, and one exists (see Workaround).
- Judgement recorded: this reading treats a contradiction inside a document as "limited to documentation" rather than as a failing scenario. Row (h) (`sev:3`) would apply if the owner or later evidence shows that someone acted on the wrong passage. Any evidence of a higher row raises the severity at once, with a Decision (`BW-SEV-002`).

**Proposed priority band** (`BW-SEV-003`): **`P4`**, which the Project Context maps to `P4` (low) of its scale. Adjustments: "behaviour was correct in the previous release": not applicable (no earlier release, no Reproduction section yet); "exposure `unreleased` or `mitigated`": applies (exposure `unreleased`), one band less urgent, which has no effect because `P4` is the floor. QA proposes the band; the human owner sets the priority (`BW-TODO-TRIAGE-103`).

**Security-sensitive** (board core §1 glossary, surfaces (a) to (l)): **no**. A requirement text touches none of the surfaces. No Question to the Security analyst is needed.

**Provisional complexity class** (`BW-CPX-001`, from what the report shows; the Code writer evaluates it on the fix in `BW-REF-RCA`): **S**. Class XS does not apply to bug items. `L1` to `L5`: false (one increment expected, one document, no contract changed incompatibly, no data migrated, undone by a revert). `S1`, `S2`, `S3`, `S5`, `S6`: true. Feature-size triggers `F1` to `F3` (`BW-CPX-003`): false on the report.

**Expedited-path eligibility** (`BW-EXP-001`): **no**. The severity is not `sev:1` or `sev:2`, and criterion (g) (check suite failing on the trunk) does not apply.

**Occurrence log**

| # | Date | Environment and revision | Evidence |
|---|---|---|---|
| 1 | 2026-12-03 | `docs/prd.md` on `main` at `a426821` | The two passages quoted under Observed behaviour; reported by PM-1 |
