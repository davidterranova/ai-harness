# `ART-DIAGNOSIS` BG-001: PRD-LRN-03 contradicts PRD §7.1 M0 on the first items of the evaluation set

| | |
|---|---|
| **Artifact** | `ART-DIAGNOSIS` (bug workflow §2.4) |
| **Item** | `BG-001` |
| **Version** | 3 (version 3: QA-5 rewrites the `SC-F-03` row of Fix criteria, Statement, Pass condition and Verifiability, to name the fault location of Root cause version 2, `Q-02`; no other cell changed; Root cause and the Code writer's sections are untouched. Version 2 and version 1 as follows: version 1: QA-3, Reproduction and Fix criteria; version 2: Code writer CW-1 adds Root cause, Classification, Fix approach, Fix increment and Verification plan, below the trace columns; QA's two sections are unchanged, `BW-REF-RCA-103`) |
| **Status** | **`approved`, final (update 2026-12-04, CW-4, `BW-REL`):** version 3 was baselined at `G-RELEASE` by `D-06` (where `G-FIX` does not apply, `BW-CPX-002`) and is the version `D-06` covers; every section is written (Mitigation and Post-release obligations say "none", at the end of this file); the trace columns Increments and Verified at (the value the §2.4 table fixes for class S, `INC-01`), Tests, Evidence and Status are filled, the three rows `met` (QA); the status row of `INC-01` reads `integrated` at `a7d12f3`; the prevention actions have their disposition (`D-06`); the harness freezes the artifact at Done (`FW-DONE-102`). Version stays 3 (only living parts changed). **Earlier status text, kept:** `draft`: seven of the nine sections are written (Reproduction and Fix criteria by QA-3; Root cause, Classification, Fix approach, Fix increment and Verification plan by CW-1). Mitigation and Post-release obligations are not written (none identified or deferred). The trace columns Increments and Verified at, Tests, Evidence and Status are `pending`. The artifact becomes `ready` when `BW-REF` exits (`BW-REF` Outputs); `BW-REF-RCA` has not exited (see the Handoff and `Q-02`)**Update 2026-12-04 (QA-9, `BW-REL-VERIFY`):** the section "Post-release verification results" at the end records the two post-release checks (both `pass`), the observation window (not required), Mitigation (none) and Post-release obligations (none); the trace columns Evidence of `SC-F-01` to `SC-F-03` carry the post-release runs (Status stays `met`); version stays 3 (living parts). |
| **Author** | QA, manual-run session QA-3 (Reproduction, Fix criteria); QA, manual-run session QA-5 (version 3: `SC-F-03` row only, in answer to `Q-02`). Code writer, manual-run session CW-1 (Root cause, Classification, Fix approach, Fix increment, Verification plan). The report it traces to (`ART-BUG` version 1) and its Triage were written by QA-1; neither QA-3 nor CW-1 authored them |
| **Date** | 2026-12-03 (version 1 and version 2) |
| **Reads** | `ART-BUG` version 1 ([bug.md](bug.md)), Expected behaviour and its source; `docs/prd.md` at the revisions named below; for version 2 also `feedback-and-suggestions.md` at `dadaf59` and `a426821`, `PROJECT-CONTEXT.md`, `FT-001` `journal.md` `D-04` (read only) |

Sections written by other roles: Root cause, Classification, Fix approach, Fix increment, Verification plan (Code writer, `BW-REF-RCA`); Mitigation and Post-release obligations (the role that records them). **None of them is started here.** This artifact states no cause, no fault location and no fix.

*Version 2 (CW-1):* the sentence above describes version 1. Version 2 states the cause, the fault location and the fix approach in the five sections the Code writer owns, below the trace columns; it implements nothing (`BW-REF-RCA-101`).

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
| `SC-F-03` | The change removes the fault at every location the Root cause marks "in scope" (`SC-F-03` of §2.4); at Root cause version 2 that is one location: `docs/prd.md` §4.10, row `PRD-LRN-03`, column Requirement | `must` | `inspection` of the change against the Root cause | For each location marked "in scope" in Root cause: the diff changes it, and checklist items (i) and (ii) of `SC-F-01` hold at that location on the fix revision. Named, from Root cause version 2 (fault location 1, the only one in scope): `docs/prd.md` §4.10, row `PRD-LRN-03`, column Requirement (line 241 at `a426821`; the row is found by its ID, the line number is only a locator). On the fix revision: the Requirement cell of that row differs from its text at `a426821`, and (i) and (ii) of `SC-F-01` hold for that cell. If a later version of Root cause marks another location in scope, QA adds it here, by name, before this row can be `met` | `confirmed` by QA-5, 2026-12-03 (Root cause version 2, location named; earlier by QA-3, 2026-12-03, by reference only). Method: `inspection`. Environment and data: the repository checkout, read-only; `docs/prd.md` at `a426821` and at the fix revision. Steps: (1) `git diff a426821 <fix revision> -- docs/prd.md`, read the hunk for the row `PRD-LRN-03` (changed cell: yes or no); (2) `git show <fix revision>:docs/prd.md \| grep -F 'PRD-LRN-03'`, read the Requirement cell of the §4.10 hit for (i) and (ii) of `SC-F-01` (a second hit, in the trace table of §11, only cites the ID and is not the location); (3) read the Root cause fault-location table: each location marked in scope must have been handled in (1) and (2). Decides `met`: the cell differs from `a426821` and (i) and (ii) hold for it, for every location in the table. Checked by QA-5 on the defect side, this session: at `a426821` the §4.10 row exists once, at line 241 (the only other hit of the ID is line 420, the trace table), with the `M5`-first text (so (i) fails there), and `git diff a426821 HEAD -- docs/prd.md` is empty (no fix yet, so the row would be `not-met` today). Not checked: any fix side (no fix revision exists) | `active` |

**Further criteria:** none beyond the mandatory three. Search made by QA-3 (`git grep -n -i 'evaluation set' main` over the repository outside `items/`): the only statements on which items the set starts with are `docs/prd.md` lines 241 and 307 (the other hits, lines 240, 312, 406 and 420 of the PRD and the hits in `board-core.md`, `existing-solutions.md` and `feedback-and-suggestions.md`, define or cite the set without naming its first members). No released criterion exists (no item is in Done).

### Trace columns (written by their own roles)

| `id` | Increments and Verified at (Architect; `INC-01` for class S) | Tests (Code writer) | Evidence (QA) | Status (QA) |
|---|---|---|---|---|
| `SC-F-01` | `INC-01` (class S: the value §2.4 fixes; no Architect session ran, `D-02`; set by CW-4 at `BW-REL`); verified at the review of `INC-01` and again at acceptance and after release (QA) | `checks/prd-evaluation-set.sh`, checks (i) and (iii): they cover checklist items (i) and (iii) of the pass condition; items (ii) and (iv) are `inspection` (no test, [test-INC-01.md](test-INC-01.md) Behaviours not automatically testable) | **`inspection`** of the output of procedure P and of the `git grep` search on the release candidate `311a2cb`: (i) to (iv) all hold; defect side shown on `a426821`. [evidence/inc-01-qa-r1.txt](evidence/inc-01-qa-r1.txt) sections S1 to S3; [review-INC-01-qa-r1.md](review-INC-01-qa-r1.md). QA-6, 2026-12-04. **Repeated on the release candidate `2d6176e`** (same four items hold): [evidence/inc-01-qa-r2.txt](evidence/inc-01-qa-r2.txt) R2 to R4, QA-8, 2026-12-04. **Post-release, on the released trunk revision `a7d12f3` and on `950cb2a`** (same four items hold; defect signature absent): [evidence/rel-verify-qa9.txt](evidence/rel-verify-qa9.txt) V2 to V7, QA-9, 2026-12-04 | `met` |
| `SC-F-02` | `INC-01` (as `SC-F-01`) | `checks/prd-evaluation-set.sh`, run on `a426821` (exit 1, first line `FAIL (i)`) and on the head (exit 0); part of the check suite through the Project Context entry; both runs in [test-INC-01.md](test-INC-01.md) and [evidence/inc-01-regression-test.txt](evidence/inc-01-regression-test.txt) | **`command`**, QA's own runs: `a426821` exit 1 with `FAIL (i)`; `311a2cb` exit 0; suite exit 0. [evidence/inc-01-qa-r1.txt](evidence/inc-01-qa-r1.txt) S6 to S8, T2, T3. Suite membership rests on the Project Context entry that takes effect at `G-RELEASE` (`D-03` (d)). `311a2cb`, QA-6, 2026-12-04. **Repeated on `2d6176e`**: `a426821` exit 1 with `FAIL (i)`, `2d6176e` exit 0, suite exit 0 (1 script, 2 assertions), seen to fail on the defect row restored and on the `M0` row damaged: [evidence/inc-01-qa-r2.txt](evidence/inc-01-qa-r2.txt) R7 to R10, R14, R15, QA-8, 2026-12-04. **Post-release, on `a7d12f3`**: `a426821` exit 1 with `FAIL (i)`, `a7d12f3` exit 0; suite exit 0 on `a7d12f3` and on `950cb2a` (1 script, 2 `PASS`); the check fails on the defect row restored and on the `M0` row damaged: [evidence/rel-verify-qa9.txt](evidence/rel-verify-qa9.txt) V9 to V13, QA-9, 2026-12-04 | `met` |
| `SC-F-03` | `INC-01` (as `SC-F-01`) | `checks/prd-evaluation-set.sh`, check (i), which reads the Requirement cell of the `PRD-LRN-03` row, the one location in scope; that the cell differs from `a426821` is `inspection` ([test-INC-01.md](test-INC-01.md)) | **`inspection`** of `git diff a426821 311a2cb -- docs/prd.md`: one hunk, the Requirement cell of `PRD-LRN-03` (the one location in scope); (i) and (ii) of `SC-F-01` hold for it. [evidence/inc-01-qa-r1.txt](evidence/inc-01-qa-r1.txt) S4, S5. `311a2cb`, QA-6, 2026-12-04. **Repeated on `2d6176e`**: `git diff a426821 2d6176e -- docs/prd.md` is the same one hunk: [evidence/inc-01-qa-r2.txt](evidence/inc-01-qa-r2.txt) R5, R6, QA-8, 2026-12-04. **Post-release**: `git diff a426821 a7d12f3 -- docs/prd.md` is the same one hunk: [evidence/rel-verify-qa9.txt](evidence/rel-verify-qa9.txt) V8, QA-9, 2026-12-04 | `met` |

---

## Root cause (written by the Code writer, CW-1, 2026-12-03)

**Status: `confirmed`** (`BW-REF-RCA-002`): experiment E5 in [evidence/rca-experiments.txt](evidence/rca-experiments.txt) changes only the faulty condition, the text of the `PRD-LRN-03` row, in a copy of `docs/prd.md` at `a426821`, and procedure P and the checklist of `SC-F-01` then show no contradiction; run again on the unchanged copy they show it. The experiment used a working wording to test the cause; the wording proposed for the fix is in Fix approach and is checked in `BW-PROG`.

Procedure P was first run again by the Code writer on `a426821` and reproduced the defect (E1: lines 241 and 307), so `LB-30` does not arise.

### Fault location

| # | Component, unit | Revision | Scope |
|---|---|---|---|
| 1 | `docs/prd.md` (the PRD, project documentation), section 4.10, row `PRD-LRN-03`, column Requirement: the clause "starts with the two pilot items of M5" | `a426821`, line 241 (the same row is at line 240 in `ec2074d` and line 234 in `dadaf59`) | **in scope** |

The `M0` row (§7.1, line 307 at `a426821`) is not a fault location: it states what the owner decided (`FT-001` `D-04` item (3), read only) and what `ART-BUG` names as the expected behaviour.

### Causal chain

| Step | What happens | Evidence |
|---|---|---|
| 1 | The decisions that the PRD implements say the first reference items of the evaluation set come from the paper prototype (`M0`): `HI-07` "Adopt; the first reference items come from the paper prototype (`HI-11`)", and `HI-11` expected outcome "the first reference items of `HI-07` exist". Both texts exist since the baseline `e516894`, before the PRD | E3: `feedback-and-suggestions.md` lines 439 and 448 at `dadaf59`; `git log -S` shows `e516894` for both phrases |
| 2 | `dadaf59` creates `docs/prd.md` with two rows that state the same fact differently. `PRD-LRN-03` says the set "starts with the two pilot items of M5", and its Implements column cites `HI-07` and `HI-11`, the two decisions that say otherwise. The `M0` row of the same commit says "the two items kept as the first reference items", as `HI-07` does. The contradiction therefore exists in the first revision of the file | E2: `dadaf59` lines 234 and 295; `git log -S` of each phrase returns `dadaf59` only. **Why the row diverged from its cited sources is not determined:** the commit message and the diff give no reason, and no review record of the PRD exists in the repository |
| 3 | The fact is held in two rows with no pointer from one to the other and no check on either. `ec2074d` and `a426821` then edited the neighbouring rows (`a426821` rewrote the `M0` and `M5` rows: two rows, 4 changed lines in the diff) and left `PRD-LRN-03` as it was, so neither edit surfaced the disagreement | E4: the `a426821` diff has 0 hits for `PRD-LRN-03` and 4 changed `M0`/`M5` rows; the single hit in the `ec2074d` diff is an unchanged context line (the `HI-07` trace row, diff line 194) |
| 4 | On `main` a reader of §4.10 and a reader of §7.1 get different answers to "which items does the evaluation set start with?", which is the observed behaviour of `ART-BUG` | E1; [bug.md](bug.md) Observed behaviour |

### Introducing change

`dadaf59` ("docs: record tooling decision and add the PRD", 2026-12-03 16:32), the first revision that contains `docs/prd.md`, for the `PRD-LRN-03` row and for the `M0` clause alike (E2). No earlier revision of the file exists, so this is not a regression and there is no revision to bisect from (`AG-CW-014`: the experiment used instead is the history search of E2 plus the confirming experiment E5). The later revisions `ec2074d` and `a426821` did not introduce it and did not remove it.

### Blast radius

**None found** (`BW-REF-RCA-003`). Searched: every statement outside `items/` about the members of the evaluation set or about reference items, at `a426821` (E7: `git grep -n -i -E 'first reference|reference items?|pilot items?|evaluation set|start(s)? with the two'`, 24 hits), each hit read. Only `docs/prd.md` line 241 and line 307 say which items the set starts with. The other hits (the PRD lines 240, 406 and 420; `README.md`, `board-core.md` `BC-VER-004`, the agents README, `existing-solutions.md`, `feedback-and-suggestions.md` lines 14 and 230) name the set without naming its first members; `feedback-and-suggestions.md` lines 439 and 448 agree with `M0`; PRD line 312 (`M5`: "the two items added to the evaluation set") is consistent with `M0` first. Two near neighbours are not faults of the same kind and are not marked in scope: PRD line 354 (§8, "Recorded for the two pilot items in M5") concerns where the success measures of `G1` are recorded, not membership of the set; PRD lines 159 and 276 use "pilot items" for every item kept under `items/`.

Two dependants, not fault locations: the brief of `FT-001` (Desired outcome 5) cites `PRD-LRN-03` for "`FT-001` and `BG-001` are the first reference items", which becomes true after the fix; and `FT-001` `Q-03` option 1 lists `PRD-LRN-03` in the Draft v3 change log as "outside the change set", which the owner's `FT-001` run records and this item resolves. Neither is changed here (other roles' artifacts, `AG-COMMON-410`).

### Test gap

No check could have caught it. The Project Context lists the check suite as not provided (Markdown documents only), and no review of the PRD is recorded. Specifically: (1) nothing compares two rows of the PRD that state the same fact; (2) nothing compares an Implements citation with the cited decision (`PRD-LRN-03` cites `HI-11`, and the trace table of §11 lists `HI-11` against `M0` only); (3) the edit that rewrote the neighbouring rows (`a426821`) had no step that searches the document for other statements of the same fact. The defect was found by a role reading the PRD against a brief (`FT-001` Product manager, `Q-03`), not by a check. It is not a recurrence of a fixed defect (`BW-REG-006` does not apply: no item is in Done).

### Prevention actions proposed

1. The regression check of this fix (`INC-01`), which becomes the first standing check of the project (provisional on `Q-01`).
2. State the first members of the evaluation set once: after the fix, one of the two rows could cite the other instead of restating it. Not in this change set (`BW-PROG-102`); the owner decides at closure whether it becomes a follow-up item.
3. When a PRD row that states a fact is edited, search the document for the other rows stating it. No rule or check carries this today; it is a PRD-editing practice for the owner, and a candidate for the Draft v3 change log.
4. Trace table: `PRD-LRN-03` cites `HI-11` and the `HI-11` row lists only `M0`. After the fix the citation is right; whether the row should list `PRD-LRN-03` is the owner's call.

No bug item is created for these (the Code writer writes only under `items/BG-001/` in this run, and none is a defect of an expected behaviour with a source). **Mitigation:** none identified: the Project Context designates no operation as a mitigation, and a documentation text has none (`D-MITIGATE` not requested).

**Disposition at `BW-REL` (CW-4, 2026-12-04; `BW-REL-003`, `D-06`).** The text above is unchanged. Action 1 is done: `INC-01` added the regression check, which is the first standing check of the project. **Actions 2 to 4: no item, none, carried to the `FT-001` Draft v3 change log** (`D-06`, `FU-4`; applied by `FT-002`). The follow-up items that `D-06` did create are `BG-002` and `FT-003` (see [closure.md](closure.md), Follow-ups); they cover review findings and known limitations, not these prevention actions.

---

## Classification (written by the Code writer, CW-1, 2026-12-03)

**Complexity class: S**, evaluated on the fix (`BW-CPX-001`); provisional until the human owner confirms it at `G-RELEASE`. Class XS does not apply to a bug.

| Trigger | Result | Reason |
|---|---|---|
| `L1` more than `P-L-INCREMENTS` increments | false | one increment (`INC-01`) |
| `L2` more than one separately deployable component | false | no deployable component is changed: a PRD row, one shell script, one Project Context entry |
| `L3` incompatible change to a contract consumed outside the item's own change | false | judgement: `PRD-LRN-03` keeps its ID and is corrected to say what the brief of `FT-001` already cites it for; no code or build consumes the PRD yet (`M2` to `M6` are not started) |
| `L4` migrates persisted data | false | none |
| `L5` cannot be undone by reverting | false | `git revert` of the change set restores the previous text |
| `S1` one increment within `P-INCREMENT-SIZE` | true | about 25 changed lines against 400 |
| `S2` one deployable component | true | none deployable, so not more than one |
| `S3` no new or changed contract consumed outside the increment | true | as `L3` |
| `S5` no new user-facing flow | true | no user-facing flow |
| `S6` can be undone by reverting | true | as `L5` |

**Feature-size triggers** (`BW-CPX-003`, `BW-REF-004`): `F1` false (the fix restores the Expected behaviour of `ART-BUG` and adds no behaviour an end user can observe; the check script is a maintenance check); `F2` false (one increment); `F3` false (`L3` false). No `D-CONVERT` is needed.

**`security-sensitive`: no.** Surfaces (a) to (l) of §1 of the board core considered: none is touched. In particular (g) no untrusted input is parsed (the check reads this repository's own file), (j) no dependency is added (`sh`, `git`, `grep`), (k) the Project Context entry names a check and is not a security-relevant configuration. So `G-FIX` does not apply (`BW-CPX-002`, `BW-CPX-007`) and no threat review is requested.

**`BW-REF-FIXPLAN` is skipped** by the class (`BW-CPX-002`): the Code writer records the Decision (`D-02`).

---

## Fix approach (written by the Code writer, CW-1, 2026-12-03)

**Option (one, class S).** Replace the Requirement text of `PRD-LRN-03` in `docs/prd.md` §4.10 so that it names the two `M0` items as the first reference items, and add the regression check described in `INC-01`.

*Chosen: name the two `M0` items in the row rather than say nothing about the first members, because `SC-F-01` (ii) accepts either, and `ART-BUG` Workaround records that the PRD carries no pointer to the owner's decision, so a reader of the PRD alone has no way to get the expected answer; naming `FT-001` and `BG-001` gives that pointer.*

Proposed row text (column Requirement only; the ID and the Implements column `HI-07`, `HI-11` are unchanged):

> The evaluation set starts with the two items of `M0`, `FT-001` and `BG-001` (as reference items with their recorded outcomes), then receives the two pilot items of `M5`, and grows by one item per type and class as they are completed

The `M0` row is not touched. The change is a mechanical documentation change of one table row, within the 20 lines of `AG-CW-011`, so the Code writer writes it without asking the Doc writer; the owner can edit the wording at `G-RELEASE`.

| `must` fix criterion | Met by this option? | Reason |
|---|---|---|
| `SC-F-01` | met | (i) the clause naming the `M5` items as first is removed; (ii) the row names `FT-001` and `BG-001`; (iii) the `M0` row is unchanged; (iv) the search of E7 finds no other statement that the `M5` items come first |
| `SC-F-02` | met, **provisional on `Q-01` option 1** | the check of `INC-01` fails on `a426821` and passes on the fix (prototype E6), and is part of the project's check suite through the Project Context entry. If the owner answers option 2, `SC-F-02` is not met and needs his `D-WAIVER` |
| `SC-F-03` | met | the only location marked "in scope" (Root cause, fault location 1) is changed by the option |

**Risks.** (1) The check matches wording: a later passage that states "M5 first" in other words is not caught; the check lowers the risk, it does not remove it. (2) The check is the project's first standing check, so its form and place set a precedent (`Q-01`). (3) The owner may prefer other wording (cost: one edit at `G-RELEASE`). **Reversibility:** full, by reverting the change set. **Effect on existing contracts:** none (ID unchanged; no consumer of the PRD requirement text exists besides the brief of `FT-001`, which the change makes accurate).

**Decision:** approved at `G-RELEASE` (`BW-CPX-002`; `G-FIX` does not apply). **Shared contract:** none: single increment. **Data repair steps:** none. **Deviations from Project Context rules:** none. **Security review reference:** not applicable (not security-sensitive).

**Provisional assumptions to confirm at `G-RELEASE`** (`BW-REF-005`, `FW-QST-005`):

| # | Assumption | Source |
|---|---|---|
| `PA-1` | The first standing check is a repository script run through the loop in `INC-01`, and the Project Context entry is part of the change set (`Q-01` option 1) | `Q-01`, rerouted to the owner |
| `PA-2` | The complexity class is S | Classification above; `BW-CPX-001` |
| `PA-3` | The wording of the `PRD-LRN-03` row above is acceptable | Fix approach, `AG-CW-011` |
| `PA-4` | `FT-001` `D-04` item (1) ("`FT-001` does not edit the specifications") limits `FT-001` only, and the PRD is not one of the frozen specifications (its own header lists the four workflow files and the agents directory as the specifications), so the change set of `BG-001` may edit `docs/prd.md` during the run | `FT-001` `D-04` (1) and (3) read only; PRD header |
| `PA-5` | The place `checks/prd-evaluation-set.sh` is acceptable (no project convention exists) | `AG-CW-001` |

---

## Fix increment (S) (written by the Code writer, CW-1, 2026-12-03)

**`INC-01`: correct `PRD-LRN-03` and add its regression check.** Covers `SC-F-01`, `SC-F-02`, `SC-F-03`. Dependencies: none. Labels: not `user-facing`, not `security-sensitive`. Areas expected to change: `docs/prd.md`, `checks/` (new), `PROJECT-CONTEXT.md`. Estimated size: about 25 changed lines (1 in the PRD, about 20 for the script, about 4 in the Project Context), against `P-INCREMENT-SIZE` 400.

**Scope**

| Entry | Deliverable |
|---|---|
| (a) | The `PRD-LRN-03` row of `docs/prd.md` §4.10, Requirement column, with the text of Fix approach (the fault location "in scope") |
| (b) | The regression check `checks/prd-evaluation-set.sh`: POSIX shell, no dependency beyond `sh`, `git` and `grep`; takes an optional git revision and reads `git show <revision>:docs/prd.md`, otherwise `docs/prd.md`; fails (exit 1, first line `FAIL (i)`) when the `PRD-LRN-03` row says the set starts with the `M5` pilot items; also fails when the `M0` row no longer says the first reference items are the `M0` items; exits 2 when a row is missing; exits 0 otherwise |
| (c) | The Project Context entry for the check suite (`PROJECT-CONTEXT.md`, "Not yet provided" table: the row "Check suite and standing checks" is replaced by an entry naming `checks/*.sh` and the command `for c in checks/*.sh; do sh "$c" \|\| exit 1; done`, run from the repository root). Listed so that `AG-CW-107` holds; effective only on the owner's approval (`BC-LRN-001`); it leaves the scope if the owner edits the Project Context himself, and (b) and (c) leave it if the owner answers `Q-01` with option 2 |
| Documentation to update | (c) only; the PRD row (a) is the fix itself. No other document |

**Commit story** (`AG-CW-008`): one commit for (a), then one for (b) and (c); each leaves the suite passing. The failure of the check on the defect revision is shown by running it against `a426821`, and the commit message of (b) says so (`AG-CW-005`).

**Done-when entries**

| # | Entry | Verification method |
|---|---|---|
| `DW-1` | `sh checks/prd-evaluation-set.sh a426821`, run from the head of the change line, exits non-zero and its first line begins `FAIL (i)` (`SC-F-02`, defect side; recorded in `ART-TEST` with revision, command and result, `BW-REG-002`) | `command` |
| `DW-2` | `sh checks/prd-evaluation-set.sh`, run on the head of the change line, exits 0 (`SC-F-02`, fix side) | `command` |
| `DW-3` | Procedure P run on the head of the change line prints the new `PRD-LRN-03` text and the unchanged `M0` text; the `git grep` of `SC-F-01` (iv) has no hit saying the `M5` items come first (`SC-F-01`) | `inspection` |
| `DW-4` | `git diff a426821..HEAD --stat` shows only entries (a), (b) and (c), the PRD diff is the one row, and any incidental change is listed with its reason (`SC-F-03`, `BW-PROG-102`) | `inspection` |
| `DW-5` | The suite command of (c), run from the repository root on the head, exits 0; `ART-TEST` records its counts (expected: 1 check run, 1 passed, 0 failed, 0 skipped) | `command` |

**Status row**

| Increment | Status | Claim | Change line | `ART-CHANGE` | Review round | Last change |
|---|---|---|---|---|---|---|
| `INC-01` | **`integrated`** at `a7d12f3` on the run trunk `feat/FT-001-m0-paper-prototype` (`FW-REL`: the trunk integration executed by the harness on `D-06`; set by CW-4, 2026-12-04, as `FW-REL` Outputs and the `ART-PLAN` rule of the feature workflow §2.10 say) | none: the claim of Code writer CW-3 was released by the Handoff `BW-PROG` exit of 2026-12-04 (`FW-RES-007`) | `fix/BG-001-inc-01`, **removed** with its worktree on `D-06` (`D-CLEANUP`; checked in [closure.md](closure.md) Clean-up checklist). Release candidate `2d6176e`; the integration revision `a7d12f3` contains it | [change-INC-01.md](change-INC-01.md), with [test-INC-01.md](test-INC-01.md) | 0 (three reviews `pass`, round 1) | 2026-12-04 |

For the record, the row before the release read `in-review` (class S: the increment stays `in-review` until the trunk integration of `FW-REL`, `FW-REV` exit criteria, last line; `ART-ACCEPT` version 2, Increments).

---

## Verification plan (written by the Code writer, CW-1, 2026-12-03)

- **Before release:** the done-when entries `DW-1` to `DW-5` by the Code writer in `ART-TEST`; then, by independent instances, `FW-REV-CODE`, the security triage of `FW-REV-SEC` (no surface expected) and `FW-REV-QA`, in which QA runs procedure P and the checklist of `SC-F-01` on the head, and both runs of `SC-F-02`, and sets the trace columns.
- **Rollout beyond trunk integration:** none. The Project Context has no release procedure ("Not provided"); the release is the integration of the change line into `main`, executed by the owner (`D-TRUNK`, `AG-CW-102`) and folded into the `G-RELEASE` Request when nothing changes in between (`BC-INB-002`).
- **Rollback:** the owner reverts the integration commit on `main`. No data is involved. The revert also removes the check, so the suite and the PRD stay consistent.
- **Post-release verification checks** (`BW-VER-001`, executed by QA in `BW-REL-VERIFY`): (1) procedure P on the trunk revision after integration: pass when the four conditions of `SC-F-01` hold; (2) the suite command of `INC-01` (c) on that revision: pass when it exits 0.
- **Defect signature:** the `PRD-LRN-03` row saying that the set starts with the `M5` pilot items, as procedure P prints it. **Observation window: not required**, each condition of `BW-VER-002` evaluated: outcome not `reproduced`: false (`reproduced`); reproducibility below "m of m": false (3 of 3); root cause `probable`: false (`confirmed`); regression test waived or deferred: false **under `PA-1`** (it becomes true, and the window mandatory, if the owner answers `Q-01` with option 2); more than one occurrence in a released environment: false (exposure `unreleased`, one occurrence).

---

## Post-release verification results (`BW-REL-VERIFY`, written by QA, QA-9, 2026-12-04)

Living section (no new version of the artifact, as the trace columns). Evidence: [evidence/rel-verify-qa9.txt](evidence/rel-verify-qa9.txt), sections V0 to V17. Every check was run once on the released revision; none failed, so no retry (`AG-QA-010`).

**Reading of "released" and of `main`.** The Verification plan above says "the trunk revision after integration" for its checks (1) and (2), and names `main` as the line of the release ("the release is the integration of the change line into `main`"). In this run the trunk is the run branch `feat/FT-001-m0-paper-prototype` (`D-06`, `FT-001` `F-86`, `F-119`): the Project Context has no release procedure, "release" is the integration into the run trunk, and the released system is the trunk revision. The checks were run on the integration revision `a7d12f3` (merge of the RC `2d6176e` with the trunk head `973b95f`; `git diff --stat 2d6176e a7d12f3 -- ':!items'` is empty, V1) and again on the trunk head `950cb2a` (records commit; no system file differs from `a7d12f3`, V1). `main` itself still holds the defect (tip `a426821`, V15): the fix reaches `main` when the owner merges the run. That is expected and is not a failed check; it is stated here so that the closure and the owner do not read "released" as "on `main`".

**Entry criteria.** `FW-REL-001`, first half: the trunk contains the RC (`2d6176e` is an ancestor of `a7d12f3`, which is an ancestor of the trunk head, V0); its second half, `ART-CLOSURE` recording the trunk revision, is the Code writer's activity 7 and comes after this sub-phase. `FW-REL-002`: the Project Context lists no release procedure and no `EXT-RELEASE` step is registered, so no step exists to record (the integration itself is the `D-TRUNK` execution named in `D-06` and in the `column` row of `ART-ITEM`).

| # | Post-release check (Verification plan) | Pass condition | Revision | Observed | Result |
|---|---|---|---|---|---|
| 1 | Procedure P on the trunk revision (`BW-VER-001`, first check) | The four conditions of `SC-F-01` hold | `a7d12f3`, and `950cb2a` | (i) the `PRD-LRN-03` row (line 241) says "starts with the two items of `M0`, `FT-001` and `BG-001`", then "receives the two pilot items of `M5`": it no longer says the set starts with the `M5` items (the signature phrase is present 0 times on `a7d12f3`, 1 time on `a426821`, V7). (ii) it names `FT-001` and `BG-001`. (iii) the `M0` row (line 307) still says "both items kept as the first reference items". (iv) `git grep -n -i 'evaluation set\|reference item'` hits lines 240, 241, 307, 312, 406, 420; each read: only 241 and 307 name the first members, and they agree; 312 ("the two items added to the evaluation set") is consistent with `M0` first; 240, 406, 420 name the set without members. A wider search outside `items/` (V6) finds no other statement | **pass** |
| 2 | The suite command of `INC-01` (c) on that revision | Exit 0 | `a7d12f3` and `950cb2a`, in `git archive` trees outside the repository; and from the repository root on `950cb2a` | `ls checks/*.sh` prints 1 script; two lines `PASS (i)` and `PASS (iii)`, no `FAIL`; `suite exit=0` in the three runs (V9, V10, V11). Read as `AG-COMMON-603` asks: the check exercises the thing, it exits 1 with `FAIL (i)` on `a426821` (V12), with `FAIL (i)` on a scratch copy of the released tree with the defect row restored, and with `FAIL (iii)` with the `M0` row damaged (V13) | **pass** |

Defect signature (`PRD-LRN-03` row saying the set starts with the `M5` pilot items, as procedure P prints it): **0 occurrences on the released revision** (V2, V3, V7); source consulted: `docs/prd.md` read with `git show` at `a7d12f3` and `950cb2a`.

**Observation window: not required** (confirmed: `BW-VER-002` evaluated again on the record, not copied from the plan): reproduction outcome not `reproduced`: false (`reproduced`, 3 of 3); reproducibility below "m of m": false (3 of 3); root cause `probable`: false (`confirmed`, experiment E5); regression test waived or deferred: **false** (the condition the plan left open under `PA-1` is settled: `PA-1` was confirmed by `D-03`; the check exists, is part of the suite through the Project Context entry that took effect at `D-06`, and fails on the defect and passes on the fix, `SC-F-02` `met`; no `D-WAIVER` exists); more than one occurrence in a released environment: false (the occurrence log of `ART-BUG` holds one occurrence, on `main` at `a426821`, exposure `unreleased`). So the harness starts no window (`BW-VER-006`) and `BW-REL-VERIFY-002` does not apply (`AG-QA-014`: nothing was shortened, nothing concluded early).

**Mitigation (status at `BW-REL-VERIFY`, `BW-REL-VERIFY-004`):** none. No `D-MITIGATE` Decision exists (the Decisions of the journal are `D-01` to `D-06`); Root cause records "none identified"; the label `mitigated` was never set. Nothing to remove.

**Post-release obligations (status at `BW-REL-VERIFY`, `BW-REL-VERIFY-003`):** none. The item did not take the expedited path (`BW-EXP-001` does not hold, `D-01`), so no element was deferred under `BW-EXP-003`; [accept.md](accept.md) lists "Open post-release obligations: None"; `D-06` defers none.

**Verdict (`BW-VER-004`):** the fix holds on the released system: both post-release checks pass, no window is required, and no occurrence of the defect signature exists on the released revision. No `D-ROLLBACK` is requested and `LB-34` does not arise. Root cause status: `confirmed` (`BW-REL-VERIFY-005`). **Not verified** (`AG-COMMON-602`): the script under Linux or busybox `sh` (`KL-3` of `ART-ACCEPT`; `dash` and `bash --posix` pass on the released tree, V14, information only); the state of `main`, which the plan names but which the fix has not reached (V15); that the change line `fix/BG-001-inc-01` is gone: it is not, the branch ref still exists (see the Handoff of QA-9, Known issues (3); clean-up is the Code writer's activity 5).

---

## Mitigation (written by the Code writer, CW-4, 2026-12-04, at `BW-REL`)

**None.** No `D-MITIGATE` Decision exists (the Decisions of the journal are `D-01` to `D-06`), Root cause records "none identified", the label `mitigated` was never set, and QA-9 recorded the same result (`BW-REL-VERIFY-004`, section "Post-release verification results" above). Nothing to remove. The table of §2.4 names "the role that records the `D-MITIGATE` Decision" as the writer; with no such Decision no role was named, so the Code writer writes "none" here, as the output "`ART-DIAGNOSIS` (final)" of `BW-REL` asks (see the Handoff `BW-REL` exit, Known issues).

## Post-release obligations (written by the Code writer, CW-4, 2026-12-04, at `BW-REL`)

**None.** The item did not take the expedited path (`BW-EXP-001` does not hold, `D-01`), so no element was deferred under `BW-EXP-003`; `ART-ACCEPT` version 2 lists "Open post-release obligations: None"; `D-06` defers none; QA-9 recorded the same (`BW-REL-VERIFY-003`).
