# `ART-ACCEPT` BG-001: PRD-LRN-03 contradicts PRD §7.1 M0 on the first items of the evaluation set

| | |
|---|---|
| **Artifact** | `ART-ACCEPT` (feature workflow §2.15, used by bug workflow §2.1; class S: `FW-REV-ACCEPT` in the same pass as `FW-REV-QA`) |
| **Item** | `BG-001` |
| **Version** | 1, bound to the release candidate `311a2cb` (`FW-REV-ACCEPT-102`). Not submitted to any gate |
| **Author** | QA, manual-run session QA-6, `standard` tier, 2026-12-04 |
| **Recommendation** | **`do-not-release`**, for one stated reason: `FW-REV-ACCEPT-005` does not hold as the reports are stored (Recommendation section). Every technical check passed |

## Release candidate

| Field | Value |
|---|---|
| Integration line | `fix/BG-001-inc-01` (class S: the change line is the integration line and the release candidate, `BW-CPX-002`) |
| RC revision | **`311a2cb`** (`311a2cb412982dc7b441fa4094985788e10c395e`), the merge of the run trunk into the change line. Reviews: CR-1 and SA-1 on `dfe5d4d`, whose system content is identical (`git diff --stat dfe5d4d 311a2cb -- ':!items'` is empty) |
| Trunk revision it contains | **`9f7e12d`**, the head of `feat/FT-001-m0-paper-prototype` on 2026-12-04, which plays the trunk in this run (`git merge-base --is-ancestor 9f7e12d 311a2cb` true). `FW-REV-ACCEPT-001` holds. For information: `main` is at `a426821`, the defect revision, and is an ancestor of the RC |
| What the trunk integration is | `311a2cb` contains `FT-001`'s commits from `1172124` to `9f7e12d`. Integrated into `feat/FT-001-m0-paper-prototype` it is a fast-forward (`9f7e12d` is an ancestor). Integrated into `main` as it stands, it would put `FT-001` on `main` before its own `G-RELEASE` (`FT-001` `RQ-04`, point "For your attention" (1); friction `F-86`). The owner's recorded intent is the first: integrate into the run trunk and reach `main` with the run |

## Check results

| Check | Environment | Result |
|---|---|---|
| Check suite, `for c in checks/*.sh; do sh "$c" \|\| exit 1; done`, from the root of the RC | Local (no shared verification environment, `PROJECT-CONTEXT.md` "Not yet provided"), macOS, git 2.54.0, `sh` = bash 3.2.57 POSIX mode | **exit 0**; 1 script run, 2 assertions passed (`PASS (i)`, `PASS (iii)`), 0 failed, 0 skipped. Also from a `git archive` tree of `311a2cb`. [evidence/inc-01-qa-r1.txt](evidence/inc-01-qa-r1.txt) S8, T9. `FW-REV-ACCEPT-002` holds |
| Regression test on the defect revision | same | `sh checks/prd-evaluation-set.sh a426821`: exit 1, first line `FAIL (i)` (S6, T2) |
| Procedure P on the RC | same | prints the corrected `PRD-LRN-03` text and the unchanged `M0` row (S2) |
| `dash`, `bash --posix`, `zsh` (information) | same | `dash`, `bash --posix`: as `sh`. `zsh`: false failure (`F-QA-01`, `note`) |

## Criteria

`ART-TRACE` for a bug item is the trace columns of the Fix criteria table of [diagnosis.md](diagnosis.md), version 3 (living columns as of this report). Count: 3 criteria, all `must`: **3 `met`**, 0 `not-met`, 0 `waived`, 0 `withdrawn`, 0 `pending`.

| Criterion | Status | Evidence (location) |
|---|---|---|
| `SC-F-01` Executing the reproduction procedure on the fixed revision yields the expected behaviour | `met` | Procedure P and the search on `311a2cb`, items (i) to (iv); [review-INC-01-qa-r1.md](review-INC-01-qa-r1.md); evidence S1 to S3. `BW-REV-003`: QA executed the reproduction procedure on the RC |
| `SC-F-02` The named regression test fails on the defect revision and passes on the fix revision | `met` | QA's own runs on `a426821` and on `311a2cb`; evidence S6 to S8, T2, T3. Depends on the Project Context entry taking effect at `G-RELEASE` (`D-03` (d)) for `BW-REG-003` |
| `SC-F-03` The change removes the fault at every location marked "in scope" | `met` | `git diff a426821 311a2cb -- docs/prd.md`; evidence S4, S5 |

`FW-REV-ACCEPT-003` holds (no row `pending`; no waiver needed). `FW-REV-ACCEPT-004` holds: all evidence was obtained on the RC (`FW-TRC-007`). The done-when entries `DW-1` to `DW-5` are `met` ([review-INC-01-qa-r1.md](review-INC-01-qa-r1.md); `DW-4` with the stated reading of its base).

## Waivers

None. No `D-WAIVER` exists or is proposed for a criterion. No `should` criterion exists.

## Scope conformance

One line per reproduction procedure (bug workflow §2.1), written by QA.

| Reproduction procedure | Expected behaviour restored | Evidence |
|---|---|---|
| Procedure P of [diagnosis.md](diagnosis.md) Reproduction (`PRD-LRN-03` against the `M0` row) | **yes**: on the RC the two lines give the same answer, `FT-001` and `BG-001` first, the `M5` items later | `SC-F-01` above; evidence S2 |

**Product manager confirmation: not obtained.** The Expected behaviour of [bug.md](bug.md) cites a human answer as its source (`FT-001` `D-04` item (3)), so the bug workflow has the Product manager confirm this line. No Product manager session ran in this manual run. The source is the owner's own answer, so the owner's reading at the gate can stand in for it; it is listed among the owner's items below, and the confirmation is a gap in the completeness of this report for the Product manager's part.

## Increments

| Increment | Final status |
|---|---|
| `INC-01` | `in-review`: for class S the single increment stays `in-review` until the trunk integration of `FW-REL` (`FW-REV` exit criteria, last line). It becomes `integrated` there. None `cancelled` |

## Deviations

| Deviation | Decision |
|---|---|
| `BW-REF-RCA` run on the `standard` tier against `AG-COMMON-805`: accepted as it stands, the rest of `BW-REF-RCA` on `deep` | **`D-04`** (kind `deviation`, owner, 2026-12-04). Decided; listed for `G-RELEASE` |
| Size of `INC-01`: about 84 changed lines against an estimate of "about 25", more than the `AG-CW-201` threshold, no plan amendment, no stop | **No Decision.** CR-1 recorded it as `F-CODE-03` (`note`) for the owner's `deviation` Decision at the gate. Within `P-INCREMENT-SIZE` (400); scope did not grow |
| Deviations from Project Context rules | None found (CR-1, "Conformance to Project Context rules": yes). The Project Context wording of the new entry is itself under review: `F-CODE-02`, `F-CODE-05`, `F-SEC-02` |
| Decisions of the Architect under `FW-GEN-013` (contract and plan amendments, deviations, skipped, disabled or weakened tests) | None exist. No Architect session ran on this item (class S, `BW-REF-FIXPLAN` skipped); no plan or contract amendment was proposed; no test was skipped, disabled or weakened (`ART-TEST`, "Skipped, disabled or removed tests": none). The Architect's deviations check was not requested in this run |
| Other Decisions that shape the release | `D-01` (`G-INTAKE`, `P3`), `D-02` (`BW-REF-FIXPLAN` skipped by class S, Code writer), `D-03` (the first standing check, Project Context entry effective at `G-RELEASE`) |

## Open findings

No finding has status `follow-up` with an item ID. **All eight findings (the seven of the two reviews of round 1 and the one of this report) have status `open`**, which `FW-REV-ACCEPT-005` does not allow. None is `blocker` or `major`.

| ID | Source | Severity | Subject | Proposed disposition (QA) |
|---|---|---|---|---|
| `F-SEC-01` | SA-1, `dfe5d4d` | `minor` | A revision argument beginning with `-` is parsed by `git show` as an option. Observed by execution in a scratch directory (QA-6, evidence V1): git creates the named output file. No trust boundary is crossed today | Follow-up item (SA-1 "a follow-up is acceptable"); or fix in one rework round together with `F-CODE-01`, `F-CODE-02` (the `cat`) and `F-QA-01` |
| `F-SEC-02` | SA-1 | `note` | `checks/*.sh` run with the invoker's privileges; the entry does not say a check only reads the repository | Follow-up item that edits the entry after the integration (suggested wording in the report); an edit made before approval changes the RC (see the note under the table) |
| `F-CODE-01` | CR-1 | `note` | Check (i) is bound to the defect's wording. Confirmed by execution: 4 of 6 rewordings of the defect are missed (exit 0, `PASS (i)`), 2 are caught (evidence T6) | None required; optional widening, or a follow-up. `SC-F-01` (i) is decided by inspection, not by the check |
| `F-CODE-02` | CR-1 | `note` | The entry says "using only `sh`, `git` and `grep`"; the script also uses `cat` and `printf`. **Carry to the gate (CR-1)** | Same follow-up item: reword the entry, "POSIX `sh` and its standard utilities, plus `git`" |
| `F-CODE-03` | CR-1 | `note` | The size departure (84 lines against about 25) has no Decision. **Carry to the gate (CR-1)** | Owner records a `deviation` Decision accepting it (or not) |
| `F-CODE-04` | CR-1 | `note` | The commit story was not followed (one commit for the change set, message without the failing-run statement). Process, the harness's | None; the harness follows the story in later runs |
| `F-CODE-05` | CR-1 | `note` | The suite command ends an interactive shell when a check fails. Confirmed by execution (evidence W1). **Carry to the gate (CR-1)** | Same follow-up item: wrap the command in a subshell in the entry, `( for c in checks/*.sh; do sh "$c" \|\| exit 1; done )` |
| `F-QA-01` | QA-6, this round | `note` | The script gives a false failure under `zsh` (variable `status`); `sh`, `dash` and `bash --posix` are fine | None required; optional rename |

**Note on edits before approval.** The Project Context entry is part of the change set. Any edit to it, or to the script or the PRD row, made before the owner approves is a new revision of the line: it voids this report (`FW-REV-ACCEPT-102`), and the approval covers exactly the revision it names (`FW-HUM-006`). So wording changes that the findings suggest are proposed as follow-up items after the integration, or as a rework round (`RQ-02` option 3), not as edits at the gate.

## Security summary

**Triage only: no security-sensitive surface touched** (SA-1, `pass` on `dfe5d4d`, [review-INC-01-security-r1.md](review-INC-01-security-r1.md); the system content of `311a2cb` is identical). The triage rests on a reading of surface (h) that SA-1 left to the owner (see items for the owner). `FW-REV-ACCEPT-006` is not applicable: the item is not `security-sensitive`.

## Change summary

Written by QA at the owner's instruction for this run; the Doc writer was not consulted (Handoff, Known issues).

| List | Entries |
|---|---|
| User-visible changes | None for an end user. One documentation change: the `PRD-LRN-03` row of `docs/prd.md` §4.10 now says the evaluation set starts with the two `M0` items, `FT-001` and `BG-001`, then receives the two pilot items of `M5`, and agrees with the `M0` row of §7.1 |
| Operational changes | The project's check suite is defined for the first time: every `checks/*.sh`, run from the repository root by `for c in checks/*.sh; do sh "$c" \|\| exit 1; done`; first standing check `checks/prd-evaluation-set.sh` (new). The Project Context gains the section "Check suite and standing checks" and loses the "Not yet provided" row of the same name. The entry takes effect when the owner approves the change at `G-RELEASE` (`D-03` (d)) |
| Migration steps | None |

Documentation completeness check (Doc writer): not obtained. The only document the change lists is the Project Context entry, and it is in the change set (`FW-PROG-IMPL-006`, CR-1 "Documentation: yes").

## Extension results

None registered: the Project Context lists no `EXT-PRE-RELEASE` step. `FW-REV-ACCEPT-007` holds.

## Recommendation

**`do-not-release`** (`AG-QA-009`), with the failing criterion stated plainly:

- **`FW-REV-ACCEPT-005` does not hold as stored.** It requires that "no finding of any `ART-REVIEW` of the item has status `open`". Eight findings are `open` (`F-CODE-01` to `F-CODE-05`, `F-SEC-01`, `F-SEC-02`, and `F-QA-01` raised by me): none `blocker` or `major`, one `minor`, seven `note`. QA cannot change the status of another role's finding (§2.14: only the reviewing role updates it), and a `note` has no status other than `open` that fits "no action required". The statuses that satisfy the criterion are `resolved`, `withdrawn`, `follow-up` with an item ID, or `risk-accepted` with a `D-WAIVER` Decision ID. CR-1 also asked that three findings be carried to the gate, which the criterion, placed before the gate, does not allow. See the Handoff, Known issues, for a proposed change to the criterion.
- **`FW-REV-ACCEPT-008`** (complete report) is open in one part: the Product manager's confirmation of the scope conformance line, and the Doc writer's checks, were not obtained (above).

Nothing else stands against release. `FW-REV-ACCEPT-001`, `-002`, `-003`, `-004` and `-007` hold; `-006` is not applicable. Both reviews of round 1 are `pass`; the QA review is `pass`; all three criteria are `met` on the RC itself.

**What turns this into `release`, without a new revision and without rework:** the owner decides the dispositions below (`RQ-02`), the findings take a status that `FW-REV-ACCEPT-005` accepts (or the owner records a `deviation` Decision that, for this item, `-005` is satisfied by listing the open `note` findings here), and QA issues version 2 of this report on the same RC `311a2cb` with the `G-RELEASE` Request. Any change of the line after `311a2cb` voids this report (`FW-REV-ACCEPT-102`).

## For the human owner (what `RQ-02` and then `G-RELEASE` ask)

1. **Dispositions of the open findings** (table "Open findings", proposed dispositions) and the `deviation` Decision on `FW-REV-ACCEPT-005` or the status route.
2. **The reading of surface (h)** (board core §1). SA-1 read it as "input that crosses a trust boundary" and marked it not touched. Read literally, any input, the check script's own revision argument touches it, the item becomes `security-sensitive`, and `FW-REV-SEC-005`, `BW-CPX-007` (`G-FIX` after the fact) and `AG-COMMON-802` follow. QA's view: SA-1's reading is the sensible one, and the observed behaviour (git opens the file named by the invoker's own argument) crosses no boundary. Confirm or reject; a rejection sends the item back (`LB-16`).
3. **`D-04`**, the tier deviation: already decided by the owner, `accepted as it stands`; nothing to decide, listed in Deviations.
4. **The size departure** (`F-CODE-03`): `deviation` Decision, or not.
5. **Provisional assumptions, `BW-RFR-002`, at `G-RELEASE`:** `PA-2` (class **S**: the triggers `L1` to `L5` and `F1` to `F3` are false, `S1`, `S2`, `S3`, `S5`, `S6` true, [diagnosis.md](diagnosis.md) Classification; QA saw nothing that raises it: one increment, no deployable component, undone by a revert; QA recommends confirm); `PA-3` (the wording of the `PRD-LRN-03` row, which the owner may edit; QA recommends confirm or edit now); `PA-4` (`FT-001` `D-04` (1) "`FT-001` does not edit the specifications" limits `FT-001` only, and the PRD is not one of the frozen specifications, so `BG-001` may edit `docs/prd.md`; this is the owner's own Decision to read; QA recommends confirm). `PA-1` and `PA-5` were confirmed by `D-03`.
6. **The Project Context entry** (`D-03` (d)): it takes effect on approval, as it stands in the RC. The wording points `F-CODE-02`, `F-CODE-05`, `F-SEC-02` change the RC if made before approval (note under Open findings); QA proposes them as one follow-up item after the integration.
7. **Trunk integration target** (`D-TRUNK`): into `feat/FT-001-m0-paper-prototype`, not `main` (see Release candidate); and **`D-CLEANUP`**: the change line `fix/BG-001-inc-01` and its worktree `.worktrees/BG-001-inc-01`, local, no remote exists.
8. **Product manager confirmation** of the scope conformance line, or the owner's reading standing in for it.
9. **`FT-001` `D-07` (3)** (`Q-06` option 1): the `ART-CLOSURE` Outcome summary of `BG-001` must state that it is a first reference item of the evaluation set. It is written at `FW-REL` by the Code writer, not here; nothing in `BG-001`'s records says it yet (`FT-001` `RQ-04`, "For your attention" (2)).
10. **Follow-ups to become TODO items at `FW-REL`** (`FW-REL-005`), typed by `BW-GEN-004`: `F-SEC-01` if it is a follow-up; optionally `F-CODE-01`; the prevention actions 2 to 4 of Root cause, which the owner decides at closure; known limitations observed: the check is wording-bound, the script was not run on Linux or busybox `sh`, the exit-2 paths are not part of the suite.

## `G-RELEASE` content required by `BW-HUM-004`, for the Request when it is issued

| Element | Value |
|---|---|
| Severity | `sev:4`, criterion (i) of `BW-SEV-001`, confirmed by `D-01` |
| Root cause and status | `confirmed` (experiment E5, [evidence/rca-experiments.txt](evidence/rca-experiments.txt)): `docs/prd.md` §4.10, row `PRD-LRN-03`, said the set starts with the `M5` items from the first revision of the file (`dadaf59`) |
| Fix approach | One option (class S): replace the Requirement text of the row; add the regression check and the Project Context entry ([diagnosis.md](diagnosis.md) Fix approach) |
| Regression test | `checks/prd-evaluation-set.sh`, check (i); failing on `a426821`, passing on the RC; no waiver |
| Mitigations | None (`D-MITIGATE` not requested) |
| Verification plan and observation window | After the integration: procedure P on the trunk revision and the suite command; window **not required** (`BW-VER-002`, each condition false under `PA-1`, which `D-03` confirmed) |
| `ART-DIAGNOSIS` version, class | Version 3; class **S**, provisional (`PA-2`) |
| Provisional assumptions to confirm | `PA-2`, `PA-3`, `PA-4` |
| Plan review report | Not applicable (class S) |
| Open post-release obligations | None |
| `D-TRUNK`, `D-CLEANUP` | See item 7; `BC-INB-002` allows folding them when nothing changes in between |
