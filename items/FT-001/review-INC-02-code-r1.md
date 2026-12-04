# `ART-REVIEW` FT-001 `INC-02`, kind `code`, round 1

| | |
|---|---|
| **Artifact** | `ART-REVIEW` (feature workflow §2.14, `FW-REV-CODE`) |
| **Kind** | `code` |
| **Increment** | `INC-02` "Change log, adoption and verdict" (class M; status row in [plan.md](plan.md) §3) |
| **Revision reviewed** | `478cf54` on `feat/FT-001-inc-02`, the head. Change set: `git diff 81de8b4^..478cf54 -- items/FT-001/change-log.md items/FT-001/plan.md items/FT-001/change-INC-02.md items/FT-001/test-INC-02.md`, with `git show 81de8b4 caa4977 48737f8 45976a6`. `34e34f8` is the claim revision (CW-6), `81de8b4` the change log as proposed (version 1), `ac914b6` merges the integration line at `55ac9cf` (`D-17`, `D-18`, `F-151` to `F-155`), `caa4977` sets `in-review`, `48737f8` applies `D-17` and `D-18` to the log (version 2), `45976a6` adds the two `ART` files, `478cf54` merges the integration line at `611a276` (only `journal.md` and `item.md`, `git show --stat 478cf54`). Blob IDs at `478cf54` equal those `ART-CHANGE` and `ART-TEST` name: `change-log.md` `c0c9b91`, `plan.md` `c66f894` (`git ls-tree 478cf54 items/FT-001/`) |
| **Base** | `611a276` = `git merge-base 478cf54 feat/FT-001-m0-paper-prototype` = head of the integration line; the increment's own fork point is `f59315d` |
| **Round** | 1 |
| **Reviewing role and instance** | Code reviewer, manual-run session CR-3, `deep` tier. Authored no part of the change set (`FW-REV-102`): authors are CW-6, CW-7 and the harness |
| **Date** | 2026-12-04 |

## Scope reviewed

**Full change set** (`FW-REV-CODE-101`, `AG-CR-001`): `change-log.md` (326 lines, read in full at `478cf54`, and the `81de8b4` → `478cf54` diff read in full), the `plan.md` status row, `change-INC-02.md` and `test-INC-02.md` (read in full, appendix scripts included). Read against: [rfc.md](rfc.md) §5 `C-1`, `C-2`, `C-4`; [plan.md](plan.md) §1 `INC-02` (`DW-02-1` to `DW-02-9`), §4, §5, §7; [criteria.md](criteria.md) "Terms" and the rows `SC-F-12`, `SC-F-13`, `SC-F-22`, `SC-F-23`, `SC-N-03`, `SC-N-05`; the journal from `Q-12` to the Handoff of CW-7 (main checkout, integration line at `611a276`); [friction-log.md](friction-log.md) at `478cf54` (byte-identical to the main checkout, `cmp`); `docs/` at `478cf54` for the rule IDs the log cites (frozen, `SC-F-14` prints nothing).

### Entry check

| Criterion | Result | Evidence |
|---|---|---|
| Increment `in-review` | met | [plan.md](plan.md) §3 at `478cf54` |
| Reviewer did not author the change set | met | `git log f59315d..478cf54`: CW-6, CW-7 and harness commits; CR-3 is a new instance |
| `ART-TEST` names the head revision and reports every check passed | **met in substance, not to the letter** (`F-CODE-03`): `ART-TEST` and `ART-CHANGE` still read "Head revision: None yet" and name the work by blob IDs; the harness committed and merged but did not record `478cf54`. The blobs at `478cf54` are the ones named. Re-run in this session at `478cf54` (clean worktree): suite exit 0, two `PASS`, no `FAIL`; `SC-F-14`, `SC-N-01`, `SC-N-02`, `SC-F-25` print nothing (`dw8.sh` of the appendix). Not treated as `not-reviewable` (`AG-CR-201`), as for `INC-01` | commands above, from the worktree root |
| Head contains the head of the integration line | met: `git rev-parse feat/FT-001-m0-paper-prototype` = `611a276` = the merge base | above |
| Change Description complete | met: every element of §2.12 present | [change-INC-02.md](change-INC-02.md) |

**Goal of the change, in my words:** publish the Draft v3 change log that turns the 150 friction entries and three `BG-001` prevention actions into 63 cited, area-filed changes, record the owner's adoption (`D-17`) and verdict (`D-18`) in it so the log and the two Decisions agree, and confirm the `INC-01` records still hold at the head.

**Critical hunks** (`AG-CR-001`, step 3), reviewed first:

1. `change-log.md:15-29`, "Priority for `M2`": the verdict paragraph and the tier table. `M2` will be planned from the tier "Blocks `M2`"; it must equal the 18 `CL` IDs of `D-18`, and the tiers must partition the 63.
2. `change-log.md:31-169`, the `Requirement IDs` and `Sources` columns of the 63 change rows: the contract `C-1` and `SC-F-12` read them, and `FT-002` will apply each change to the file of its subsection.
3. `change-log.md:171-326`, "Friction disposition", against the `Sources` column and the `D-17` Statement: `SC-F-12` and the invariant of `C-1`.
4. `change-log.md:3-13`, the header (`C-1` (1), (4); `SC-N-03`).
5. `test-INC-02.md:58-70` and appendix `dwcheck.py`, `dw5.py`: the evidence QA will rely on.

**Independent checks, written for this review** (script `cl.py` in the session scratchpad, not the Code writer's; run at `478cf54` against both the change-line and the main-checkout journal):

- 63 change rows, `CL-01` to `CL-63` in order, 6 cells each. Per area: 13 + 19 + 11 + 4 + 1 + 1 + 2 + 3 + 2 + 2 + 5 = 63 over 11 files; 5 `No change: <reason>`.
- Every token in a `Requirement IDs` cell exists in `docs/` (including `G-INTEGRATE`, `D-AMEND-SCOPE`, `LB-13`, `HO-03`). **Two rows hold no rule ID** in the sense of [criteria.md](criteria.md) "Terms": `CL-19` and `CL-49` (`F-CODE-01`).
- Every `F` ID in `Sources` exists in `friction-log.md`. Every `Adopted by` cell is exactly `` `D-17` `` (63 of 63). `Applied by` is `FT-002` (58), `FT-002 (BG-001 D-06)` (`CL-59` to `CL-61`) or `outside FT-002 (OS-06)` (`CL-62`, `CL-63`), as `C-1` prescribes.
- Disposition both ways: for each of the 135 `adopted` rows, the set of `CL` IDs in the row equals the set of change rows citing that friction ID; none of the 15 other rows is cited by any change. 0 mismatches. Counts 135 / 13 / 2.
- `D-17` Statement (cut before "The 13 entries"): 135 distinct friction IDs, equal to the `adopted` rows, to the friction IDs cited by the changes, and to the list of `Q-12` option 1; plus `PA-2` to `PA-4`; no range.
- Tiers: 18 + 35 + 10 = 63, 63 distinct, covering `CL-01` to `CL-63`. The blocking tier, the list in the verdict paragraph (`:17`) and the `D-18` Statement are the same set of 18. The caution of `D-18` is copied word for word.
- Areas and dispositions unchanged since `81de8b4` except the `Adopted by` cells (`diff` of the two versions with `proposed` replaced by `` `D-17` ``, from `## Areas` to the end: identical).

**Change rows against the friction they cite** (spot-check, 14 rows, all in this session): `CL-01` (`F-07` `H-nn`, `F-17` escalation field, `F-95` fixed labels, `F-137` loop-back field, `F-138` one `Reason`, `F-142` `LB` in `Transition`): each clause traces to one entry. `CL-06` (`F-06`, `F-37`, `F-59`, `F-69`, `F-77`): the five clauses are the five proposed changes. `CL-16` (`F-11`, `F-20`, `F-43`): follows. `CL-19` (`F-113`): follows; rule ID missing (`F-CODE-01`). `CL-25` (`F-92`, `F-107`, `F-117`, `F-134`): follows, including the `D-WAIVER` disposition of `F-134`. `CL-26` (`F-94`, `F-97`, `F-105`): follows. `CL-30` (`F-74`, `F-76`, `F-150`): follows. `CL-42` (`F-111`): follows; area questioned (`F-CODE-04`). `CL-44` (`F-21`, `F-73`): follows. `CL-45` (`F-16`, `F-48`): follows; see `F-CODE-05` on `F-72`. `CL-48` (`F-132`): follows. `CL-49` (`F-93`): follows; `F-93` itself cites no rule ID. `CL-62` (`F-86`, `F-88`, `F-98`, `F-120`, `F-136`): follows. `CL-63` (`F-47`, `F-74`, `F-104`, `F-139`, `F-146`): follows. Dispositions read against their entries: `F-15`, `F-23`, `F-61`, `F-62`, `F-63`, `F-72`, `F-87`, `F-109`, `F-121` (`no specification change`), `F-70`, `F-125` (`not adopted`): each reason is supported by the entry's own text (remarks in `F-CODE-05`, `F-CODE-07`).

## Findings

One finding of severity `major`, one `minor`, six `note`.

### `F-CODE-01`

| Field | Value |
|---|---|
| Severity | `major` |
| Location | `items/FT-001/change-log.md:60` (`CL-19`, `Requirement IDs` `` `FW-REV-ACCEPT`, `FW-REF-PLAN` ``), `:114` (`CL-49`, `` `FW-REV-CODE` ``); `items/FT-001/test-INC-02.md:66` (`DW-02-4` "met") |
| Related criterion | contract `C-1` ([rfc.md](rfc.md) §5: "`Requirement IDs` (at least one rule ID as [criteria.md](criteria.md) defines it)", and the error case "A change with no rule ID"); `DW-02-4`; `SC-F-12` |
| Status | `open` |

**Description.** issue (blocking): `CL-19` and `CL-49` cite only phase IDs. [criteria.md](criteria.md) "Terms" defines a rule ID as ending in digits and says "A phase ID with no final number (`FW-REF-CRITERIA`) ... [is] not [a rule ID]". `FW-REV-ACCEPT`, `FW-REF-PLAN` and `FW-REV-CODE` are phase IDs (feature workflow §3.5). So the two rows are the error case "A change with no rule ID" of `C-1`, and `DW-02-4` ("Every change row has at least one rule ID") is not met, although `ART-TEST` reports it met (the check that produced "met" is `F-CODE-02`). `F-113` is carried only by `CL-19` and `F-93` only by `CL-49` (disposition rows `:289`, `:269`). If QA reads "requirement ID" in `SC-F-12` (`must`) as the "Terms" define rule IDs, two adopted entries have no requirement ID and `SC-F-12` fails. I tried to refute this: every other row has at least one ID ending in digits (`cl.py`), and the Code writer's own `scan.py` uses the strict definition, so the definition is not in doubt. Rule IDs exist for both changes, for example `FW-REF-PLAN-001` (sections of `ART-PLAN`) and `FW-REV-ACCEPT-003` (the criterion that `F-113` shows cannot be met) for `CL-19`, and `FW-REV-CODE-001` (the report of §2.14) for `CL-49`.

**Required action.** Code writer: add at least one rule ID (ending in digits) to the `Requirement IDs` cell of `CL-19` and of `CL-49`, then re-run `DW-02-4` with the corrected check (`F-CODE-02`) and record the edit in `ART-CHANGE`. The edit touches only the `Requirement IDs` column, not the change sentence or its sources, so I read it as not changing what `D-17` adopted. If the Code writer or the owner reads it otherwise, the other way out is an owner Decision that accepts the two rows as they are, cited in `ART-CHANGE` "Deviations".

### `F-CODE-02`

| Field | Value |
|---|---|
| Severity | `minor` |
| Location | `items/FT-001/test-INC-02.md:200` (`dwcheck.py`, the `RID` pattern of `DW-02-4`, quoted in the description) |
| Related criterion | `DW-02-4`; kind section line "test adequacy" (`AG-CR-005`) |
| Status | `open` |

**Description.** issue (non-blocking): The `DW-02-4` check cannot fail on the defect it guards. Its pattern, ``RID = re.compile(r'`((?:BC|FW|BW|AG|PRD)-[A-Z0-9-]*[0-9A-Z])`')``, accepts any ID that ends in a letter, so a row that holds only a phase ID passes. It also omits the `RW-`, `LB-` and `HO-` prefixes that the "Terms" allow. I mutated a scratch copy: with `CL-02`'s only rule ID `FW-RES-006` replaced by `FW-RES`, `dwcheck.py` still printed "rows without rule ID or source: []". My strict check (`cl.py`) reported `CL-02`, `CL-19` and `CL-49`. The other scripts did fail on their mutations: (m1) one `Adopted by` set to `proposed` → `dw5.py` "others: ['`CL-30`']"; (m2) `CL-44` moved out of the blocking tier → "Blocks tier == D-18 list: False 17 18"; (m3) the `F-77` disposition row removed → `DW-02-3` "rows: 149 ... False"; (m5) `F-113` removed from `CL-19` → "absent from every change row Sources: ['F-113']". The scratch copy was removed.

**Required action.** Code writer: use the rule-ID pattern of [criteria.md](criteria.md) "Terms" in `dwcheck.py`, as `scan.py` already does: `(?:BC|FW|BW|RW|AG|PRD|LB|HO)-(?:[A-Z]+-)*[0-9]+`. Re-run it and update the `DW-02-4` row and the appendix of `ART-TEST`.

### `F-CODE-03`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `items/FT-001/test-INC-02.md:18`, `items/FT-001/change-INC-02.md:17` ("Head revision: None yet"); `items/FT-001/plan.md:71` ("head revision to be recorded by the harness") |
| Related criterion | `FW-PROG-TEST-006`, `AG-CR-201`, `FW-REV-101` |
| Status | `open` (no action required of the Code writer) |

**Description.** note: The Handoff of CW-7 asked the harness to record the head revision in `ART-CHANGE` and `ART-TEST` after committing (Next action). For `INC-01` the harness did so (`dd08e26`). Here it did not: the three files still say the head is to be recorded. The entry check holds only through the blob IDs, which I matched at `478cf54`. This is the `F-83` and `F-88` family, a harness step, not a defect of the change set.

**Required action.** Harness: at the rework commit, record the reviewed head in the two `ART` headers and in the status row of [plan.md](plan.md) §3, as for `INC-01`.

### `F-CODE-04`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `items/FT-001/change-log.md:88` (`CL-42`, under `### docs/workflows/bug-workflow.md`) |
| Related criterion | `C-1` (2) (one subsection per file, changes under the file they change) |
| Status | `open` (no action required) |

**Description.** question (non-blocking): `CL-42` reads "`FW-REV-ACCEPT-008` names the roles per class". `FW-REV-ACCEPT-008` is defined in `docs/workflows/feature-workflow.md` (§3.5, exit criteria of `FW-REV-ACCEPT`), and the bug workflow only cites it (`BW-REV-002`, `bug-workflow.md:492`). An `FT-002` increment that works file by file would look for this change in the wrong file. The second clause ("for a class S bug QA confirms scope conformance against `ART-DIAGNOSIS`") could live in the bug workflow. So could a class-S exception attached to `BW-REV-002`, which is what the area suggests. Is that the intent? The other three rows whose rule IDs are defined elsewhere (`CL-03`, `CL-12`, `CL-54`) are filed where the text they change lives.

**Required action.** None blocking. At the next touch: file `CL-42` under `feature-workflow.md`, or cite `BW-REV-002` and say the change is a bug-workflow exception.

### `F-CODE-05`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `items/FT-001/change-log.md:248` (`F-72` `no specification change`), `:100` (`CL-45` "and the rule says what a consultation records") |
| Related criterion | `C-1` (3); `SC-F-12` |
| Status | `open` (no action required) |

**Description.** thought: `F-72` records "no rule says what a consultation records". `CL-45` proposes exactly that rule, and both cite `AG-COMMON-301`. Yet `F-72` is dispositioned `no specification change` (records convention of `C-3`) and is not a source of `CL-45`. The reason holds for the entry's proposed change, which is about where "no friction" is recorded, but not for the rule gap it also names. `D-17` adopted the dispositions as proposed, so changing it now would need the owner.

**Required action.** None. `FT-002` may cite `F-72` as a further source of `CL-45` when it plans that change.

### `F-CODE-06`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `items/FT-001/change-log.md:13` ("`FT-002` applies what the owner adopted"), `:17` (verdict paragraph), `:168-169` (`CL-62`, `CL-63`, `Applied by` `outside FT-002 (OS-06)`) |
| Related criterion | `C-1` (`Applied by`), `C-4`; `D-18` |
| Status | `open` (no action required) |

**Description.** note: Two of the 18 changes that block `M2` are applied `outside FT-002`, as `C-1` requires for `docs/prd.md`. But the log says nowhere who applies them before `M2`, and line 13 says `FT-002` applies what was adopted. `Q-13` (Options) said they "go into the `M2` plan from `docs/prd.md`", and `D-18` says "or applied to the `M2` input before each is coded". A reader planning `M2` from this log alone could miss that `CL-62` and `CL-63` are theirs to schedule.

**Required action.** None. Optional, with the rework of `F-CODE-01`: one clause in the verdict paragraph saying that `CL-62` and `CL-63` go to the `M2` plan (`Q-13`).

### `F-CODE-07`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `items/FT-001/change-log.md:173` (definition of `no specification change`), `:237` (`F-61`), `:239` (`F-63`) |
| Related criterion | `C-1` (3): "`no specification change` (`environment` or run-protocol entries, with where they go)" |
| Status | `open` (no action required) |

**Description.** note: The log widens the `no specification change` category beyond the two kinds `C-1` names. It adds "content of the Project Context" and "already required by a rule". It also applies the category to entries with cause `harness` (`F-61`, `F-63`, `F-72`). `ART-CHANGE` "Deviations" does not mention this. I read the parenthesis of `C-1` as examples, so I do not grade this a contract deviation. Each of the 13 reasons is supported by its entry. One "where they go" is vague: `F-61` goes to "a project item" with no item named.

**Required action.** None. Architect, at the next `C-1` amendment: list the kinds of `no specification change`.

### `F-CODE-08`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `items/FT-001/change-log.md:29` (tier "Nice to have", reason "Small clarifications, no recorded cost") |
| Related criterion | none |
| Status | `open` (no action required) |

**Description.** nitpick: Several sources of that tier do record a cost. `F-02` reads "Added to the Request; scale decided at the gate", `F-36` "One Lesson of low value", `F-54` "QA-3 wrote three" and `F-13` "X2 left provisional". "No recorded cost beyond the session" or "small recorded cost" would be accurate. Nothing depends on the word.

**Required action.** None.

**Reviewed with no finding:** the header (`C-1` (1) six fields, `Draft v3 change log`, `ready`, version 2 with its history, two sessions in `Author`, cutoff `F-150` at `f59315d` with `F-151` to `F-155` named as out of scope); the 16 subsections and the 5 `No change` reasons (each true: no friction entry cites `research-workflow.md`, `designer.md`, `doc-writer.md`, `research-notes.md` or `reuse-audit.md`, `F-111` and `F-21` placed as stated); `Sources` format of `CL-59` to `CL-61` and their `Applied by` (the example of `C-1`); the move of `CL-44` into its own blocking row with its reason (the minimum of the sessions table, 128,936 tokens, supports "at least about 130k"); the plan status row; the `ART-CHANGE` counts (326 lines, +73/-70 at `48737f8`, 328 changed lines against `f59315d`, within `P-INCREMENT-SIZE`); the three readings stated in `ART-CHANGE` "Deviations" (a) to (c), each consistent with `C-1`, `C-2` and the Decisions.

## Kind section: `code`

| Line | Result | Proof |
|---|---|---|
| Scope conformance | **yes**. Scope entry (1): `C-1` written, 150 dispositions, 16 subsections, `PA-2` to `PA-4` as `CL-59` to `CL-61`. Entry (2): `Q-12` and `Q-13` raised together before `D-17` and `D-18` (journal order); 63 of 63 `Adopted by` cells name `D-17`. Entry (3): `DW-01-1` to `DW-01-7` re-run at the head; no cell found wrong, so `metrics.md` and `friction-log.md` are unchanged; owner time compared with 36 h and stated as a lower bound. Files: `git diff --name-only 611a276 478cf54` and the same from `f59315d` with the merged records excluded both list exactly `change-log.md`, `plan.md`, `change-INC-02.md`, `test-INC-02.md` (`DW-02-9`, as amended by `D-14`) | commands above |
| Conformance to the `ART-RFC` contract | **no**: `C-1` "at least one rule ID" not met by `CL-19`, `CL-49` (`F-CODE-01`). Otherwise `C-1`, `C-2` (explicit list, no range, every adopted ID in a change, every cell names the Decision) and `C-4` (one value in backticks, "recommend", three files cited, `D-18` IDs all adopted, Question before Decision) hold. Remarks `F-CODE-04`, `F-CODE-06`, `F-CODE-07` | `cl.py`; [rfc.md](rfc.md) §5 |
| Conformance to Project Context rules | **yes**: the Project Context at `611a276` (read as stored, `AG-CR-103`) holds a priority scale, the default owner, the check suite and "Not yet provided"; no rule on Markdown records that the change could break. The suite passes at `478cf54`. No credential, no e-mail address (`SC-N-01`, `SC-N-02` commands, no output) | `git show 611a276:PROJECT-CONTEXT.md`; `dw8.sh` |
| Test adequacy (each behaviour added or changed has a test that fails when the behaviour is removed) | **no**: the `DW-02-4` check does not fail when a row holds only a phase ID (mutation m4, `F-CODE-02`). The other behaviours have checks that fail on mutation in a scratch copy (m1, m2, m3, m5, in `F-CODE-02`; copy removed) | mutation runs of this session |
| Documentation | **yes**: none required ([plan.md](plan.md) §1 "Documentation to update": none; `SC-F-14` prints nothing at `478cf54`) | `git diff --stat a426821 -- docs/workflows docs/agents` empty |
| Design conformance (user-facing increments) | **yes**: not applicable, not user-facing ([plan.md](plan.md) §1 Labels; `D-03`) | plan §1 |

**Checks of `ART-TEST` re-run in this session at `478cf54`** (the appendix scripts extracted from `test-INC-02.md` itself; they are byte-identical to the Code writer's scratch copies, and `scan.py` and `sessions.py` to the appendix of [test-INC-01.md](test-INC-01.md)):

- `dwcheck.py`: six header fields and cutoff; 16 files, 16 subsections, 0 missing; 150 rows equal to `F-01` to `F-150` (135, 13, 2); 63 rows, 63 distinct `CL` IDs; 135 cited equal 135 `adopted`; `PA` 2, 3, 4. As reported.
- `dw5.py`: 138 adopted IDs (135 + 3), 0 absent; 63 of 63 `D-17`; no range; tiers 18, 35, 10, total 63; blocking tier equals `D-18` (18). As reported.
- `ids.py` on `change-log.md`: 161 cited IDs, 0 without a definition. As reported.
- `dw8.sh`: `SC-F-14` and `SC-F-25` nothing; `SC-N-01` and `SC-N-02` exit 1; suite exit 0, two `PASS`. As reported.
- `scan.py` (`DW-01-1`, `DW-01-4`): 38 rule IDs found (50 broad), 0 missing from `Where`; `FT-001` `Q-07` named: True. As reported.
- `sessions.py` (`DW-01-3`, `DW-01-5`): 29 rows, 15 in scope (23 with `--strict`), 0 unmatched; cause and `Phases` correct on every row in scope. As reported.
- The `DW-01-2` `awk` prints nothing; 155 friction rows. `SC-N-04`: 0 removed lines in either journal's history on the change line. As reported.

**Claims of `ART-CHANGE` and `ART-TEST` checked against the diff** (`AG-CR-001`):

- **Matched:** blob IDs; line counts; the 63 `Adopted by` edits and nothing else in the areas and dispositions; header edits; the tier move of `CL-44`; dispositions unchanged; files of the change set; every count of `DW-02-1` to `DW-02-9` and `DW-01-1` to `DW-01-7` above.
- **Wrong:** `DW-02-4` "0 rows without a rule ID" (`F-CODE-01`, `F-CODE-02`).
- **Incomplete:** "Deviations: none": the widened `no specification change` category (`F-CODE-07`, not graded a deviation).
- **Not verified:** that the tiers of the 45 non-blocking changes are the right ones for an `M2` design I did not read; the content of the 63 changes against the specification text they would change, beyond the 14 rows spot-checked against their friction entries; the suite on Linux `sh`.

## Assessment

- **Goal:** the Draft v3 change log, adopted by `D-17` and agreeing with the verdict `D-18`, is the input of `FT-002` and of the `M2` plan, with every change traceable to friction and to the rules it touches.
- **Risk: low.** Markdown records, no specification edited, no deployable. The worst case is that `FT-002` applies `CL-19` or `CL-49` without knowing which rule to edit, or files `CL-42` in the wrong workflow, or that `SC-F-12` fails at acceptance for `F-93` and `F-113`. Each is undone by a cell edit; the commits revert cleanly.
- **Dependencies not in place:** the head revision recorded by the harness (`F-CODE-03`); QA's and the Security analyst's reports on the same revision; `G-INTEGRATE` (policy `human`); the freeze window `P-5` until integration.
- **Where a human should look first:** `change-log.md:15-29` (verdict paragraph and tiers: correct, equal to `D-18`); `change-log.md:60` and `:114` (`F-CODE-01`); `test-INC-02.md:200` (`F-CODE-02`).
- **Confidence in the verdict: high.** The log is consistent with `D-17` and `D-18` on every count I could compute independently. The two rows of `F-CODE-01` are a plain breach of the `C-1` wording, confirmed by the definition and by the Code writer's own strict pattern in `scan.py`. Confidence that the rework is small: high (two cells and one regular expression).

## Verdict

**`changes-requested`** for revision `478cf54`.

`FW-REV-CODE-002` checked: `F-CODE-01` (`major`) is `open`; `F-CODE-02` (`minor`) is `open`, not deferred; the lines "Conformance to the `ART-RFC` contract" and "Test adequacy" are "no". The six `note` findings require no action of the Code writer. Under `AG-CR-101` this verdict is one input to `G-INTEGRATE`, not a decision on it.
