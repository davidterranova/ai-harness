# `ART-ACCEPT` BG-001: PRD-LRN-03 contradicts PRD §7.1 M0 on the first items of the evaluation set

| | |
|---|---|
| **Artifact** | `ART-ACCEPT` (feature workflow §2.15, used by bug workflow §2.1; class S: `FW-REV-ACCEPT` in the same pass as `FW-REV-QA`) |
| **Item** | `BG-001` |
| **Version** | **2**, bound to the release candidate **`2d6176e`** (`FW-REV-ACCEPT-102`). Version 1 was bound to `311a2cb`, was never submitted to a gate and is kept in the history (`git show b817272:items/BG-001/accept.md`). This version is submitted to `G-RELEASE` by `RQ-03`; from that moment it is not edited (`FW-RFR-103`, `AG-QA-101`): answers go to the journal |
| **Author** | QA, manual-run session QA-8, `standard` tier, 2026-12-04. QA-8 authored no part of the change set; version 1, the QA review and the reproduction were written by other instances (QA-1, QA-3, QA-5, QA-6) |
| **Recommendation** | **`release`**, `FW-REV-ACCEPT-001` to `-007` hold (`AG-QA-009`); `-005` holds by the owner's `deviation` Decision `D-05`, not by the letter of the criterion (Recommendation section) |

## Changes from version 1

| What | Version 1 | Version 2 |
|---|---|---|
| RC revision | `311a2cb` | **`2d6176e`**: the merge of the run trunk (head `64b4f55`) into the change line, made by the harness after `D-05` (parents `d64945c` and `64b4f55`) |
| Trunk head contained | `9f7e12d` | `64b4f55` |
| System content (everything outside `items/`) | `PROJECT-CONTEXT.md` `a805016`, `checks/prd-evaluation-set.sh` `8da5068`, `docs/prd.md` `cb5be22` | **Identical**: `git diff --stat X 2d6176e -- ':!items'` is empty for `X` = `311a2cb`, `f483dbe` and `dfe5d4d`; the three blob IDs are equal (evidence R1). The files that differ from `311a2cb` are records only: `items/BG-001/*` and `items/FT-001/*` |
| Evidence | Obtained on `311a2cb` | **Obtained again on `2d6176e`** (evidence R0 to R16, [evidence/inc-01-qa-r2.txt](evidence/inc-01-qa-r2.txt)); the evidence of round 1 stays valid by `FW-TRC-007` (b) as well, because the system files are the same and no increment was integrated after it |
| Recommendation | `do-not-release` (`FW-REV-ACCEPT-005`, `-008`) | `release`: `D-05` (A) disposes of the open findings, (D) stands in for the Product manager's confirmation |
| Findings | Eight, all `open` | The same eight, no new one. Each has its disposition from `D-05` (Open findings) |

## Release candidate

| Field | Value |
|---|---|
| Integration line | `fix/BG-001-inc-01` (class S: the change line is the integration line and the release candidate, `BW-CPX-002`) |
| RC revision | **`2d6176e`** (`2d6176e4f692e8520ffb8a0d853948f05a79edc0`). Clean working tree when the checks ran |
| Trunk revision it contains | **`64b4f55`**, the head of `feat/FT-001-m0-paper-prototype` on 2026-12-04, which plays the trunk in this run (`git merge-base --is-ancestor 64b4f55 2d6176e` true, evidence R0). `FW-REV-ACCEPT-001` holds. For information: `main` is at `a426821`, the defect revision, an ancestor of the RC |
| What the trunk integration is | The RC contains the whole trunk, so integrating it into `feat/FT-001-m0-paper-prototype` is a fast-forward of that branch. What it adds outside `items/`: the three system files, 82 lines added and 2 removed (evidence R1). Integrated into `main` as it stands it would put `FT-001`'s commits on `main` before the `G-RELEASE` of `FT-001` itself (`FT-001` `RQ-04`, "For your attention" (1); friction `F-86`). The owner's recorded intent is the first: integrate into the run trunk, and reach `main` with the run. The defect therefore stays on `main` until `FT-001` is released |

## Check results

| Check | Environment | Result |
|---|---|---|
| Check suite, `for c in checks/*.sh; do sh "$c" \|\| exit 1; done`, from the root of the RC | Local (no shared verification environment, `PROJECT-CONTEXT.md` "Not yet provided"), macOS, git 2.54.0, `sh` = bash 3.2.57 POSIX mode | **exit 0**; 1 script run, 2 assertions passed (`PASS (i)`, `PASS (iii)`), 0 failed, 0 skipped. Also from a `git archive` tree of `2d6176e` (R9, R10). `FW-REV-ACCEPT-002` holds |
| Regression test on the defect revision | same | `sh checks/prd-evaluation-set.sh a426821`: exit 1, first line `FAIL (i)`; also on a `git archive` tree of `a426821` with the script copied in: same (R7, R10) |
| Regression test on the RC | same | `sh checks/prd-evaluation-set.sh 2d6176e` and the working-tree form: exit 0 (R8) |
| Procedure P on the RC | same | prints the corrected `PRD-LRN-03` text and the unchanged `M0` row (R3) |
| Make it fail (`AG-QA-005`), on scratch copies of the RC | same | defect row restored: exit 1, `FAIL (i)`; `M0` row damaged: exit 1, `FAIL (iii)` (R14, R15) |
| `dash`, `bash --posix` (information) | same | as `sh`, exit 0 (R11) |

## Criteria

`ART-TRACE` for a bug item is the trace columns of the Fix criteria table of [diagnosis.md](diagnosis.md), version 3 (living columns; the Evidence cells now cite the runs on `2d6176e`). Count: 3 criteria, all `must`: **3 `met`**, 0 `not-met`, 0 `waived`, 0 `withdrawn`, 0 `pending`.

| Criterion | Status | Evidence (location), on `2d6176e` |
|---|---|---|
| `SC-F-01` Executing the reproduction procedure on the fixed revision yields the expected behaviour | `met` | Procedure P and the search, items (i) to (iv): (i) the `PRD-LRN-03` text no longer says the set starts with the `M5` items, it says it starts with the two `M0` items and "then receives" the two `M5` items; (ii) it names `FT-001` and `BG-001`; (iii) the `M0` row is byte-identical to its text on `a426821`; (iv) the six hits of the search (lines 240, 241, 307, 312, 406, 420) were read, none says the `M5` items come first. Evidence R2 to R4 |
| `SC-F-02` The named regression test fails on the defect revision and passes on the fix revision | `met` | `a426821` exit 1, `FAIL (i)`; `2d6176e` exit 0; suite exit 0; seen to fail on the defect row restored and the `M0` row damaged. Evidence R7 to R10, R14, R15. Suite membership depends on the Project Context entry taking effect at `G-RELEASE` (`D-03` (d), `BW-REG-003`) |
| `SC-F-03` The change removes the fault at every location marked "in scope" | `met` | `git diff a426821 2d6176e -- docs/prd.md`: one hunk, the Requirement cell of `PRD-LRN-03` (the one location in scope); (i) and (ii) hold for it; the second hit of the ID (line 420) only cites it. Evidence R5, R6 |

The done-when entries `DW-1` to `DW-5` were verified in the QA review of round 1 on `311a2cb` ([review-INC-01-qa-r1.md](review-INC-01-qa-r1.md)) and again here on `2d6176e`: `DW-1` (R7), `DW-2` (R8), `DW-3` (R3, R4), `DW-5` (R9), and `DW-4` on the base of the change line, `dfce193`: three system files, the PRD diff one row (R13), with the reading of its base that QA-6 stated. `FW-REV-ACCEPT-003` holds (no row `pending`, no waiver needed). `FW-REV-ACCEPT-004` holds: all evidence was obtained on the RC (`FW-TRC-007`).

## Waivers

None. No `D-WAIVER` exists or is proposed for a criterion. No `should` criterion exists.

## Scope conformance

One line per reproduction procedure (bug workflow §2.1), written by QA.

| Reproduction procedure | Expected behaviour restored | Evidence |
|---|---|---|
| Procedure P of [diagnosis.md](diagnosis.md) Reproduction (`PRD-LRN-03` against the `M0` row) | **yes**: on the RC the two lines give the same answer, `FT-001` and `BG-001` first, the `M5` items later | `SC-F-01` above; evidence R3 |

**Product manager confirmation: stood in for by the owner**, `D-05` (D): the source of the Expected behaviour of [bug.md](bug.md) is the owner's own answer (`FT-001` `D-04` (3)), and the owner decided that his reading stands in for the confirmation. No Product manager session ran.

## Increments

| Increment | Final status |
|---|---|
| `INC-01` | `in-review`: for class S the single increment stays `in-review` until the trunk integration of `FW-REL` (`FW-REV` exit criteria, last line), where it becomes `integrated`. This is how QA reads the first half of `FW-REV-ACCEPT-005` for class S. None `cancelled` |

## Deviations

| Deviation | Decision |
|---|---|
| `BW-REF-RCA` run on the `standard` tier against `AG-COMMON-805` | **`D-04`** (`deviation`, owner, 2026-12-04) |
| `FW-REV-ACCEPT-005` read as satisfied by listing the open `note` and `minor` findings here with a disposition each | **`D-05` (A)** (`deviation`, owner, 2026-12-04) |
| Size of `INC-01`: about 84 changed lines against an estimate of "about 25" (`AG-CW-201`, `F-CODE-03`), within `P-INCREMENT-SIZE` (400), no plan amendment | **`D-05` (C)**: accepted |
| Product manager's confirmation of scope conformance (`FW-REV-ACCEPT-008`) | **`D-05` (D)**: the owner's reading stands in |
| Deviations from Project Context rules | None found (CR-1, "Conformance to Project Context rules": yes). The wording of the new entry is itself the subject of `F-CODE-02`, `F-CODE-05`, `F-SEC-02` |
| Decisions of the Architect under `FW-GEN-013` (contract and plan amendments, deviations, skipped, disabled or weakened tests) | **None exist.** No Architect session ran (class S, `BW-REF-FIXPLAN` skipped by `D-02`); no plan or contract amendment was proposed; no test was skipped, disabled or weakened (`ART-TEST`). The Architect's deviations check was not requested (reading R-3 of `RQ-03`) |
| Other Decisions that shape the release | `D-01` (`G-INTAKE`, `P3`), `D-02` (`BW-REF-FIXPLAN` skipped by class S), `D-03` (the first standing check; Project Context entry effective at `G-RELEASE`), `D-05` (B) (surface (h): not `security-sensitive`) |

## Open findings

No finding has status `follow-up` with an item ID yet: the follow-up items are created in TODO at `FW-REL` activity 6 (`D-05` (A), `FW-REL-005`), so the ID column reads "at `FW-REL`". **All eight findings keep status `open` inside their review reports**, which only the reviewing role may change (§2.14); `D-05` (A) is their disposition and this table lists each. None is `blocker` or `major`.

| ID | Source | Severity | Subject | Disposition (`D-05` (A)) | Item |
|---|---|---|---|---|---|
| `F-SEC-01` | SA-1, `dfe5d4d` | `minor` | A revision argument beginning with `-` is parsed by `git show` as an option (QA-6 observed git creating the named output file, evidence V1 of round 1). No trust boundary is crossed today | Follow-up item | `FU-1`, at `FW-REL` |
| `F-SEC-02` | SA-1 | `note` | `checks/*.sh` run with the invoker's privileges; the entry does not say a check only reads the repository | One follow-up item that edits the Project Context entry after the integration | `FU-2`, at `FW-REL` |
| `F-CODE-02` | CR-1 | `note` | The entry says "using only `sh`, `git` and `grep`"; the script also uses `cat` and `printf` | `FU-2`: reword, "POSIX `sh` and its standard utilities, plus `git`" | `FU-2` |
| `F-CODE-05` | CR-1 | `note` | The suite command ends an interactive shell when a check fails (evidence W1 of round 1) | `FU-2`: wrap the command in a subshell, `( for c in checks/*.sh; do sh "$c" \|\| exit 1; done )` | `FU-2` |
| `F-CODE-01` | CR-1 | `note` | Check (i) is bound to the defect's wording: 4 of 6 rewordings missed (evidence T6 of round 1) | No action (`D-05`); listed as a known limitation, see below | `FU-3` if the owner agrees (known limitation `KL-1`) |
| `F-QA-01` | QA-6 | `note` | The script gives a false failure under `zsh` (variable `status`) | No action (`D-05`); listed as a known limitation | `FU-3` if the owner agrees (`KL-2`) |
| `F-CODE-03` | CR-1 | `note` | The size departure of `INC-01` | Accepted, `D-05` (C) | none |
| `F-CODE-04` | CR-1 | `note` | The commit story was not followed. Process, the harness's | None | none |

**Note on edits before approval.** The Project Context entry is part of the change set. Any edit to it, to the script or to the PRD row after this report is a new revision of the line: it voids this report (`FW-REV-ACCEPT-102`), and the approval covers exactly the revision it names (`FW-HUM-006`). The wording changes of `FU-2` are therefore made after the integration, not at the gate.

### Known limitations observed (`AG-QA-009`, `FW-REL-005`)

| ID | Limitation | Source |
|---|---|---|
| `KL-1` | The check is bound to the wording of the defect: a passage that says "`M5` first" in other words is not caught. `SC-F-01` (i) is decided by inspection, not by the check | `F-CODE-01`; Fix approach risk (1) |
| `KL-2` | The script fails under `zsh` (false failure) and is not executable (mode `100644`); the documented invocation is `sh` | `F-QA-01` |
| `KL-3` | The script was run on macOS `sh` (bash 3.2 POSIX mode), `dash` and `bash --posix`, never on Linux or busybox `sh` | QA-6, QA-8 |
| `KL-4` | The four exit-2 paths (row missing, row duplicated, no file, unknown revision) are checked by hand only, not part of the suite | QA-6, evidence T7 of round 1 |

`FW-REL-005` asks for an item in TODO for each known limitation. QA proposes one bundled item, `FU-3` (harden the check: `KL-1` to `KL-4`), which `RQ-03` puts to the owner; `D-05` marked `F-CODE-01` and `F-QA-01` "no action (optional follow-up)".

## Security summary

**Triage only: no security-sensitive surface touched** (SA-1, `pass` on `dfe5d4d`, [review-INC-01-security-r1.md](review-INC-01-security-r1.md); the system content of `2d6176e` is identical). The triage rests on SA-1's reading of surface (h), which the owner confirmed in `D-05` (B). `FW-REV-ACCEPT-006` is not applicable.

## Change summary

Written by QA, as for version 1; the Doc writer was not consulted (reading R-2 of `RQ-03`).

| List | Entries |
|---|---|
| User-visible changes | None for an end user. One documentation change: the `PRD-LRN-03` row of `docs/prd.md` §4.10 now says the evaluation set starts with the two `M0` items, `FT-001` and `BG-001`, then receives the two pilot items of `M5`, and agrees with the `M0` row of §7.1 |
| Operational changes | The project's check suite is defined for the first time: every `checks/*.sh`, run from the repository root by `for c in checks/*.sh; do sh "$c" \|\| exit 1; done`; first standing check `checks/prd-evaluation-set.sh` (new). The Project Context gains the section "Check suite and standing checks" and loses the "Not yet provided" row of the same name. The entry takes effect when the owner approves the change at `G-RELEASE` (`D-03` (d)) |
| Migration steps | None |

Documentation completeness check: the only document the change lists is the Project Context entry, and it is in the change set (`FW-PROG-IMPL-006`, CR-1 "Documentation: yes").

## Extension results

None registered: the Project Context lists no `EXT-PRE-RELEASE` step. `FW-REV-ACCEPT-007` holds.

## Exit criteria of `FW-REV-ACCEPT`, checked on `2d6176e`

| ID | Result | Where |
|---|---|---|
| `FW-REV-ACCEPT-001` | holds: the RC contains `64b4f55`, the trunk head today | R0 |
| `FW-REV-ACCEPT-002` | holds: suite exit 0, locally (no shared environment) | R9, R10 |
| `FW-REV-ACCEPT-003` | holds: three `must` rows `met`, no `should` row, no waiver | Criteria |
| `FW-REV-ACCEPT-004` | holds: all evidence obtained on the RC | Criteria; evidence R2 to R15 |
| `FW-REV-ACCEPT-005` | **holds by `D-05` (A), not by the letter**: the single increment is `in-review` by the class S rule; the eight findings are `open` in their reports and disposed of in the table above | Open findings; `D-05` |
| `FW-REV-ACCEPT-006` | not applicable: not `security-sensitive` (`D-05` (B)) | Security summary |
| `FW-REV-ACCEPT-007` | holds: no `EXT-PRE-RELEASE` step registered | Extension results |
| `FW-REV-ACCEPT-008` | holds, with three readings the owner may reject (`RQ-03`): R-1 the owner stands in for the Product manager (`D-05` (D), decided); R-2 QA compiled the change summary and documentation check (not covered by `D-05`); R-3 the Architect's deviations check was not requested because no Decision of `FW-GEN-013` exists. The `G-RELEASE` request is `RQ-03` | Scope conformance; Deviations; `RQ-03` |
| `FW-REV-ACCEPT-101`, `-103` | hold: no criterion set `met` without evidence valid for the RC; no criterion reworded | Criteria |
| `FW-REV-ACCEPT-102` | holds for this version: bound to `2d6176e`. The harness's records commit that follows moves the head past `2d6176e` with records only (see `RQ-03`, "RC revision to name") | header |

## Recommendation

**`release`** (`AG-QA-009`). Every technical check passed on the RC, all three `must` criteria are `met` on `2d6176e` itself, the three reviews of round 1 are `pass` on a revision whose system content is identical, no finding is `blocker` or `major`, and the owner has disposed of the eight open findings and decided the readings that stood between version 1 and release (`D-05`).

What the owner approves at `G-RELEASE` is stated in `RQ-03`: the RC `2d6176e` as this version describes it; the class and the provisional assumptions; the trunk integration into `feat/FT-001-m0-paper-prototype`; the Project Context entry taking effect; the follow-up items; the closure statement required by `FT-001` `D-07` (3).

Not verified (`AG-COMMON-602`): the script on Linux or busybox `sh` (`KL-3`); `F-SEC-01` on a non-merge `HEAD` (the content written to the named file); the Project Context entry taking effect (it needs approval); the wording of the `PRD-LRN-03` row (`PA-3`, the owner's judgement).

## `G-RELEASE` content required by `BW-HUM-004`

| Element | Value |
|---|---|
| Severity | `sev:4`, criterion (i) of `BW-SEV-001`, confirmed by `D-01` |
| Root cause and status | `confirmed` (experiment E5, [evidence/rca-experiments.txt](evidence/rca-experiments.txt)): `docs/prd.md` §4.10, row `PRD-LRN-03`, said the set starts with the `M5` items from the first revision of the file (`dadaf59`) |
| Fix approach | One option (class S): replace the Requirement text of the row; add the regression check and the Project Context entry ([diagnosis.md](diagnosis.md) Fix approach) |
| Regression test | `checks/prd-evaluation-set.sh`, check (i); failing on `a426821`, passing on the RC; no waiver |
| Mitigations | None (`D-MITIGATE` not requested) |
| Verification plan and observation window | After the integration: procedure P on the trunk revision and the suite command; window **not required** (`BW-VER-002`, each condition false under `PA-1`, confirmed by `D-03`). The Verification plan names `main` as the target of the integration; the target is the run trunk (`D-TRUNK`, `RQ-03`), and the checks run on its revision after the integration |
| `ART-DIAGNOSIS` version, class | **Version 3**; class **S**, provisional (`PA-2`) |
| Provisional assumptions to confirm | `PA-2`, `PA-3`, `PA-4` (`PA-1`, `PA-5` confirmed by `D-03`) |
| Plan review report | Not applicable (class S) |
| Open post-release obligations | None |
| `D-TRUNK`, `D-CLEANUP` | Folded into `RQ-03` (`BC-INB-002`): nothing they cover changes between approval and execution |
