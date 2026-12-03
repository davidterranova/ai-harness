# `ART-DIAGNOSIS` BG-001: PRD-LRN-03 contradicts PRD §7.1 M0 on the first items of the evaluation set

| | |
|---|---|
| **Artifact** | `ART-DIAGNOSIS` (bug workflow §2.4) |
| **Item** | `BG-001` |
| **Version** | 1 |
| **Status** | `draft`: two of the nine sections are written (Reproduction, Fix criteria, both by QA, `BW-REF-REPRO`); the others belong to the Code writer (`BW-REF-RCA`) and are not started. The artifact becomes `ready` when `BW-REF` exits (`BW-REF` Outputs) |
| **Author** | QA, manual-run session QA-3. The report it traces to (`ART-BUG` version 1) and its Triage were written by QA-1; QA-3 did not author them |
| **Date** | 2026-12-03 |
| **Reads** | `ART-BUG` version 1 ([bug.md](bug.md)), Expected behaviour and its source; `docs/prd.md` at the revisions named below |

Sections written by other roles: Root cause, Classification, Fix approach, Fix increment, Verification plan (Code writer, `BW-REF-RCA`); Mitigation and Post-release obligations (the role that records them). **None of them is started here.** This artifact states no cause, no fault location and no fix.

---

## Reproduction (written by QA, QA-3)

| Field | Value |
|---|---|
| **Outcome** | `reproduced` |
| **Environment** | The repository checkout on the owner's machine, `/Users/davidterranova/Documents/development/personnal/ai-harness`, read with `git` (macOS, git 2.54.0). Read-only: no build, no running system, no data changed (`BW-REF-REPRO-101` not engaged). The Project Context designates no reproduction environment (its table "Not yet provided"); the repository is the only environment the defect can exist in |
| **Revision** | `docs/prd.md` on `main` at `a426821` (full `a4268215927136192e4f7995f9514320d9080159`), the revision named in `ART-BUG` |
| **Preconditions** | A clone or checkout of this repository containing commit `a426821`. Nothing else |
| **Reproducibility** | **3 of 3 attempts** (attempts 1 and 2 on `a426821`; attempt 3 on the working tree of `feat/FT-001-m0-paper-prototype`, whose `docs/prd.md` is identical to `main`'s). The input is a stored text, so the result does not vary between runs; "n of m" carries no statistical meaning here |
| **Revisions tested** | `a426821`: reproduced. `ec2074d`: reproduced. `dadaf59`: reproduced. **Last revision known to be free of the defect: none.** `docs/prd.md` does not exist before `dadaf59` (`b381df8` has no such file) and already holds both passages there. Where the contradiction was introduced is not examined here (`BW-REF-RCA`) |
| **Evidence** | [evidence/repro-attempts.txt](evidence/repro-attempts.txt): the commands and their full output, captured by QA-3 on 2026-12-03 22:16 CET |

### Numbered steps (procedure P)

1. Check out the repository so that commit `a426821` is readable (`git rev-parse a426821` prints `a4268215927136192e4f7995f9514320d9080159`).
2. Run, from the repository root:

   ```
   git show a426821:docs/prd.md | awk -F'|' '/^\| `PRD-LRN-03` \|/ {print "line " NR "  PRD-LRN-03 text  : " $3} /^\| `M0` \| \*\*Paper prototype/ {print "line " NR "  M0 exit criteria : " $5}'
   ```

3. Read the two printed lines and answer: "which items does the evaluation set start with?" for each.
4. Decision rule: the defect is **present** when line 1 says the set starts with the two pilot items of `M5` **and** line 2 says the two `M0` items are kept as the first reference items. It is **absent** when the two lines give the same answer, or when line 1 gives none.

### Observed result

Output of step 2 on `a426821` (attempt 1, quoted from the capture):

```
line 241  PRD-LRN-03 text  :  The evaluation set starts with the two pilot items of M5 (as reference items with their recorded outcomes) and grows by one item per type and class as they are completed
line 307  M0 exit criteria :  Both items reach Done with every gate recorded in their journals; every friction point recorded; a Draft v3 change log for the specifications; both items kept as the first reference items
```

Step 3: line 241 (§4.10) says the first items are the two `M5` pilot items; line 307 (§7.1, row `M0`) says they are the two `M0` items. The decision rule gives **present**. The same two passages are quoted in `ART-BUG` Observed behaviour; QA-3 compared them with the stored output and they match.

### Expected result

From `ART-BUG` Expected behaviour (source: `FT-001` `D-04` item (3); `docs/prd.md` §7.1 row `M0`): the two `M0` items, `FT-001` and `BG-001`, are the first reference items of the evaluation set; `PRD-LRN-03` says so or no longer says otherwise; the `M5` items are added later. Not reinterpreted (`BW-REF-REPRO-103`).

### Attempts

| # | Revision and place | How | Result |
|---|---|---|---|
| 1 | `a426821` (`main`) | Procedure P (pattern match, prints line numbers) | Reproduced: lines 241 and 307, quoted above |
| 2 | `main` (same commit) | The command of `ART-BUG` Evidence: `git show main:docs/prd.md \| sed -n '241p;307p'` (fixed line numbers) | Reproduced: prints the two rows of `ART-BUG` |
| 3 | Working tree of `feat/FT-001-m0-paper-prototype` (`git diff main --stat -- docs/prd.md` prints nothing, so the file equals `main`'s) | Independent search by phrase: `grep -n -o 'starts with the two pilot items of M5' docs/prd.md; grep -n -o 'kept as the first reference items' docs/prd.md` | Reproduced: matches on lines 241 and 307 |
| n1 | `ec2074d` | Procedure P | Reproduced (lines 240 and 303; M0 wording "the two items kept as the first reference items") |
| n2 | `dadaf59` | Procedure P | Reproduced (lines 234 and 295; same wording) |

Attempts n1 and n2 are neighbouring-revision tests, not counted in "3 of 3". No attempt failed, so `P-ATTEMPT-LIMIT` and `D-NOREPRO` do not arise.

### Reduction

The shortest form that still shows the defect is the two passages themselves: step 2 prints both. Nothing in the surrounding text is needed. The row `M5`, column Exit criteria (line 312), "the two items added to the evaluation set", is not part of the procedure and does not contradict `M0`; it is noted only because `ART-BUG` records it.

---

## Fix criteria (written by QA, QA-3)

All criteria are `must`. Source of each: `ART-BUG` Expected behaviour (the reading rule `BW-GEN-003` replaces the `SCN`, `FLW` and brief sources of a feature criterion by it). Verifiability is written by QA with the procedure `AG-QA-001` asks for: method, environment and data, steps in outline, deciding observation. Environment for all three: the repository checkout, read-only for QA; data: `docs/prd.md` at the fix revision and at `a426821`.

| `id` | Statement | Priority | Verification method | Pass condition | Verifiability (QA) | Status |
|---|---|---|---|---|---|---|
| `SC-F-01` | Executing the reproduction procedure on the fixed revision yields the expected behaviour | `must` | `inspection` of the output of procedure P (step 2, with `a426821` replaced by the fix revision) against the checklist in the pass condition | On the fix revision, the output of procedure P satisfies all four: (i) the text of `PRD-LRN-03` does not state that the evaluation set starts with, or first holds, the `M5` pilot items; (ii) it names `FT-001` and `BG-001` (or "the two `M0` items") as the first reference items, or states nothing about which items come first; (iii) the `M0` row, column Exit criteria, still says the two `M0` items are kept as the first reference items; (iv) no passage of `docs/prd.md` (searched for "evaluation set" and "reference item") says that the `M5` items come first | `confirmed` by QA-3, 2026-12-03. Steps: run P on the fix revision, read two lines, tick (i) to (iii); run `git grep -n -i 'evaluation set\|reference item' <fix revision> -- docs/prd.md` and read each hit for (iv). Decides `met`: all four ticked. Run once on `a426821` in this session: (i) fails, which is the defect |
| `SC-F-02` | The named regression test fails on the defect revision and passes on the fix revision (`BW-REG-001`, `BW-REG-002`) | `must` | `command`: the named test command | The named command, run on `a426821`, exits non-zero with the failing assertion being the one that checks item (i) of `SC-F-01`; run on the fix revision, it exits zero. Both runs are recorded in `ART-TEST` (revision, command, result). The test is part of the project's check suite (`BW-REG-003`) | `confirmed` by QA-3, 2026-12-03, for the procedure: run the command on the two revisions, observe the two exit codes and the failing assertion. **Not confirmable as to the suite:** the Project Context lists "Check suite and standing checks" as not provided, so `BW-REG-003` has nothing to join; see `Q-01` (non-blocking, provisional assumption: the criterion stands as written) | `active` |
| `SC-F-03` | The change removes the fault at every location the Root cause marks "in scope" (`SC-F-03` of §2.4) | `must` | `inspection` of the change against the Root cause | For each location marked "in scope" in Root cause: the diff changes it, and checklist items (i) and (ii) of `SC-F-01` hold at that location on the fix revision | `confirmed` by QA-3, 2026-12-03, for the procedure: read the Root cause list, apply the diff, read each location. The list of locations comes from `BW-REF-RCA`; a Root cause that lists none leaves this row `pending` | `active` |

**Further criteria:** none beyond the mandatory three. Search made by QA-3 (`git grep -n -i 'evaluation set' main` over the repository outside `items/`): the only statements on which items the set starts with are `docs/prd.md` lines 241 and 307 (the other hits, lines 240, 312, 406 and 420 of the PRD and the hits in `board-core.md`, `existing-solutions.md` and `feedback-and-suggestions.md`, define or cite the set without naming its first members). No released criterion exists (no item is in Done).

### Trace columns (written by their own roles)

| `id` | Increments and Verified at (Architect; `INC-01` for class S) | Tests (Code writer) | Evidence (QA) | Status (QA) |
|---|---|---|---|---|
| `SC-F-01` | pending (not set) | pending | none yet. The defect side is captured in [evidence/repro-attempts.txt](evidence/repro-attempts.txt); no fixed build exists | `pending` |
| `SC-F-02` | pending | pending | none yet | `pending` |
| `SC-F-03` | pending | pending | none yet | `pending` |
