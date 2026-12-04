# `ART-REVIEW` FT-001 `INC-02`, kind `code`, round 2

| | |
|---|---|
| **Artifact** | `ART-REVIEW` (feature workflow §2.14, `FW-REV-CODE`) |
| **Kind** | `code` |
| **Increment** | `INC-02` "Change log, adoption and verdict" (class M; status row in [plan.md](plan.md) §3) |
| **Revision reviewed** | `efae599` on `feat/FT-001-inc-02`, the head. Round 1 reviewed `478cf54` ([review-INC-02-code-r1.md](review-INC-02-code-r1.md), CR-3). The rework is `b30992a` (status row of [plan.md](plan.md)), `549bd93` ([change-log.md](change-log.md), two cells) and `afdfbb3` ([change-INC-02.md](change-INC-02.md), [test-INC-02.md](test-INC-02.md)); `7bfbd7d` and `efae599` merge the integration line (records only: `journal.md`, `item.md`, the three round 1 reports, `trace.md`). Blob IDs at `efae599` equal those `ART-CHANGE` and `ART-TEST` name for round 2: `change-log.md` `228b81e`, `plan.md` `e51f3c1` (`git ls-tree efae599 items/FT-001/`) |
| **Base** | `0862193` = `git merge-base efae599 feat/FT-001-m0-paper-prototype` = head of the integration line |
| **Round** | 2 (delta review, `AG-CR-007`) |
| **Reviewing role and instance** | Code reviewer, manual-run session CR-4, `deep` tier. Authored no part of the change set or the rework (`FW-REV-102`): authors are CW-6, CW-7, CW-8 and the harness |
| **Date** | 2026-12-04 |

## Scope reviewed

**Delta only:** `git show b30992a 549bd93 afdfbb3`, read in full; `git diff 478cf54 efae599 -- items/FT-001/change-log.md`; the appendix script `dwcheck.py` as stored in [test-INC-02.md](test-INC-02.md) at `efae599`; the Handoff of CW-8 (main checkout journal). Read against the three findings that required action (`F-CODE-01` to `F-CODE-03`), [criteria.md](criteria.md) "Terms", `docs/workflows/feature-workflow.md` §3.5 (`FW-REF-PLAN`, `FW-REV-CODE`, `FW-REV-ACCEPT`) and [friction-log.md](friction-log.md) `F-93`, `F-113`. Nothing outside the delta was re-reviewed.

### Entry check

| Criterion | Result | Evidence |
|---|---|---|
| Increment `in-review` | met | [plan.md](plan.md) §3 at `efae599`: `in-review`, "round 2 rework by CW-8" |
| Reviewer did not author the change set | met | `git log 478cf54..efae599`: CW-8 and harness commits; CR-4 is a new instance |
| `ART-TEST` names the head revision and reports every check passed | **met in substance, not to the letter** (`F-CODE-03`, as in round 1): `ART-TEST` names the round 1 revision `478cf54`, the start of the rework `7bfbd7d` and the round 2 blob IDs, which match `efae599`; the round 2 head itself is not recorded. Every check reported passed; re-run below | `git ls-tree efae599 items/FT-001/` |
| Head contains the head of the integration line | met: `git rev-parse feat/FT-001-m0-paper-prototype` = `0862193` = the merge base | above |
| Change Description complete | met: "Round 2" and "Rework responses (round 2)" added; every finding has a response | [change-INC-02.md](change-INC-02.md) |

## Verification of the round 1 findings

**`F-CODE-01` (rule IDs of `CL-19`, `CL-49`).** `git diff 478cf54 efae599 -- items/FT-001/change-log.md` shows exactly two changed lines, both only in the `Requirement IDs` column: `CL-19` (`:60`) now `` `FW-REF-PLAN-001`, `FW-REV-ACCEPT-003`, `FW-REV-ACCEPT`, `FW-REF-PLAN` ``; `CL-49` (`:114`) now `` `FW-REV-CODE-001`, `FW-REV-CODE` ``. Change sentence, `Sources`, `Adopted by`, `Applied by`, the header, the tiers and the disposition table are unchanged, so what `D-17` adopted is unchanged. The three IDs exist and are defined at `docs/workflows/feature-workflow.md:649` (`FW-REF-PLAN-001`, "Every section of `ART-PLAN` is complete (§2.10)"), `:801` (`FW-REV-ACCEPT-003`, every `must` row `met`, `withdrawn` or `waived`) and `:744` (`FW-REV-CODE-001`, the `code` report of §2.14). They fit: `CL-19` adds a record to `ART-PLAN`, whose completeness `FW-REF-PLAN-001` governs, and conditions acceptance on another item, which is what `F-113` shows `FW-REV-ACCEPT-003` cannot meet without; the entry criteria of `FW-REV-ACCEPT` (`:797`) carry no numbered ID, so the phase ID kept beside them is the right pointer to the text that changes. `CL-49` is about which rule wins over the report format that `FW-REV-CODE-001` requires (`F-93`). These are the IDs round 1 suggested. Independent check (`rid.py`, this session, strict Terms pattern, `Requirement IDs` column only): 63 rows, 0 without a rule ID, 128 distinct rule IDs (126 at `478cf54`), every one present in `docs/` (three are defined in bold in role files, `AG-COMMON-104`, `AG-CR-204`, `AG-CW-201`, unchanged since round 1). **Resolved** by `549bd93`.

**`F-CODE-02` (`DW-02-4` check).** The appendix `dwcheck.py` at `efae599` uses ``RID = re.compile(r'`((?:BC|FW|BW|RW|AG|PRD|LB|HO)-(?:[A-Z]+-)*[0-9]+)`')``, the Terms definition, applies it to the `Requirement IDs` cell only (`c[2]`), and ends with `sys.exit(1 if problems else 0)`. Script extracted from `test-INC-02.md` itself and run in this session with `python3 -I`:

| Run | `DW-02-4` output | Exit |
|---|---|---|
| Fixed log (worktree at `efae599`) | 63 rows, 63 distinct `CL` IDs, `[]`; `DW-02-1` to `DW-02-3` and the cited-equals-adopted line as `ART-TEST` reports (150 rows, 135/13/2; 135 = 135; `PA` 2, 3, 4) | 0 |
| Round 1 log (`git show 478cf54:items/FT-001/change-log.md`) | `[('CL-19', 'no rule ID'), ('CL-49', 'no rule ID')]` | 1 |
| Mutation m1 (mine): `CL-21` `Requirement IDs` `` `FW-TRC-001` `` set to the phase ID `` `FW-TRC` ``, while its Change cell still holds `` `FW-TRC-001` `` (tests that the column, not the row, is read) | `[('CL-21', 'no rule ID')]` | 1 |
| Positive control m2 (mine): the same cell set to `` `LB-13` `` only (a prefix the old pattern lacked) | `[]` | 0 |

The check fails on the defect it guards and accepts every prefix of the Terms. Scratch copies outside the repository. **Resolved** by `afdfbb3`.

**`F-CODE-03` (revisions recorded).** The Code writer's part is done: [change-INC-02.md](change-INC-02.md) "Revisions" and [test-INC-02.md](test-INC-02.md) Header and "Round 2" record the round 1 revision `478cf54`, the start of the rework `7bfbd7d` and the round 2 blob IDs. The harness's part recurs: neither `ART` file nor the status row of [plan.md](plan.md) (`:71`, "head revision to be recorded by the harness") names `549bd93`, `afdfbb3` or `efae599` (`grep`: no match). The blobs bind the reports to `efae599`, so the entry check holds in substance. Required action unchanged and still the harness's; no action of the Code writer. **Open** (`note`), not blocking.

**Rework scope.** `git diff --name-only 0862193 efae599` lists the four records of the increment plus the three round 1 reports and `trace.md`, which the harness committed after round 1 (the reading CW-8 records under `DW-02-9`; I agree). `b30992a` changes one line, the status row. No other change to the change set.

## Findings

No new finding. Status of every finding so far:

| ID | Severity | Status | Note |
|---|---|---|---|
| `F-CODE-01` | `major` | `resolved` (`549bd93`) | above |
| `F-CODE-02` | `minor` | `resolved` (`afdfbb3`) | above |
| `F-CODE-03` | `note` | `open` | harness action: record the round 2 head in the two `ART` headers and the status row |
| `F-CODE-04` | `note` | `open` | area of `CL-42`; no action of the Code writer; carried to acceptance |
| `F-CODE-05` | `note` | `open` | `F-72` not a source of `CL-45`; carried to acceptance (`FT-002` may cite it) |
| `F-CODE-06` | `note` | `open` | who schedules `CL-62`, `CL-63` before `M2`; not done because the verdict paragraph is part of what `D-18` adopted, a reading I accept; carried to acceptance |
| `F-CODE-07` | `note` | `open` | kinds of `no specification change`; carried to the next `C-1` amendment |
| `F-CODE-08` | `note` | `open` | tier wording; carried to acceptance |

The six open notes require nothing of the Code writer. `FW-REV-ACCEPT-005` requires that no finding of the item be `open` at the exit of acceptance, so QA must dispose of them there (resolved, withdrawn or follow-up).

## Kind section: `code`

| Line | Result | Proof |
|---|---|---|
| Scope conformance | **yes**: the rework touches two cells of `change-log.md`, the status row and the two `ART` records; nothing else in the change set | `git show --stat b30992a 549bd93 afdfbb3`; `git diff 478cf54 efae599 -- items/FT-001/change-log.md` |
| Conformance to the `ART-RFC` contract | **yes**: every change row now holds at least one rule ID (`C-1`); the rest of round 1's contract checks are unaffected by a two-cell edit | `rid.py`; `dwcheck.py` exit 0 |
| Conformance to Project Context rules | **yes**: the suite passes at `efae599`; no Project Context rule touched | suite run below |
| Test adequacy | **yes**: the `DW-02-4` check now fails when a row holds only a phase ID (round 1 log, m1) and passes a valid `LB-` ID (m2) | table above |
| Documentation | **yes**: none required; `git diff --stat 478cf54 efae599 -- docs checks PROJECT-CONTEXT.md` empty | command |
| Design conformance (user-facing increments) | **yes**: not applicable, not user-facing | [plan.md](plan.md) §1 |

**Check suite**, from the worktree root at `efae599` (clean, `git status --short` empty): `for c in checks/*.sh; do sh "$c" || exit 1; done` exits 0 with the two `PASS` lines (`PRD-LRN-03`, the `M0` row), no `FAIL`.

**Not verified:** the suite on Linux `sh`; anything outside the delta (reviewed in round 1).

## Assessment

- **Risk: low.** Two cells of a Markdown record and one regular expression in an `ART-TEST` appendix; reverts cleanly.
- **Dependencies not in place:** the round 2 head recorded by the harness (`F-CODE-03`); QA's round 2 report; `G-INTEGRATE` (policy `human`).
- **Confidence in the verdict: high.** Each fix was checked against the diff, the definitions in `docs/`, and checks I wrote or mutated myself.

## Verdict

**`pass`** for revision `efae599`.

`FW-REV-CODE-002` checked: no `blocker` or `major` finding of round 1 or 2 is `open` (`F-CODE-01` `resolved`); the one `minor` (`F-CODE-02`) is `resolved`; every line of the `code` section is "yes". `FW-REV-CODE-003`: every finding states a location and a required action (round 1 report). The open notes `F-CODE-03` to `F-CODE-08` do not block. Under `AG-CR-101` this verdict is one input to `G-INTEGRATE`, not a decision on it.
