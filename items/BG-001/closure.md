# `ART-CLOSURE` BG-001: PRD-LRN-03 contradicts PRD §7.1 M0 on the first items of the evaluation set

| | |
|---|---|
| **Artifact** | `ART-CLOSURE` (board core §3.4; bug workflow §2.1 adds the result of `BW-REL-VERIFY` to Release and "mitigations removed" to the clean-up checklist) |
| **Item** | `BG-001` |
| **Version** | 1 |
| **Status** | `ready`: the exit criteria of `BW-REL` are met as stated in the Handoff `BW-REL` exit of [journal.md](journal.md) (the harness freezes the artifact at Done, `FW-DONE-102`) |
| **Author** | Code writer, manual-run session CW-4, `standard` tier (`BW-REL`, activities 5 to 7 of `FW-REL`; after the exit of `BW-REL-VERIFY`, `BW-REL-102`) |
| **Date** | 2026-12-04 |

## Resolution

**`released`**, 2026-12-04, Decision **`D-06`** (`G-RELEASE` `approve`, with `D-TRUNK` and `D-CLEANUP` folded in). `released` is the value the bug workflow declares for a fix that is released and verified (bug workflow §2.1, `BC-TYP-002`). The resolution and its date are set in `ART-ITEM` by the harness at `FW-DONE` (`FW-DONE-001`).

## Release

| Element | Value |
|---|---|
| RC revision | `2d6176e` (full `2d6176e4f692e8520ffb8a0d853948f05a79edc0`) on `fix/BG-001-inc-01`, as `ART-ACCEPT` version 2 describes it; `ART-DIAGNOSIS` version 3; class S confirmed (`D-06`) |
| Line integrated into | The run trunk, `feat/FT-001-m0-paper-prototype`, **not `main`** (`D-06`: the line carries `FT-001`'s commits; `FT-001` `F-86`) |
| Trunk revision after integration | **`a7d12f3`** (full `a7d12f394590551df9cda2013dc70e172f8b00f8`): the merge of the change line (`46c00c9`, which contains the RC) with the trunk head of that moment (`973b95f`), made conflict-free by `FW-REL` activity 1; the trunk branch was then fast-forwarded to it. `FW-REL-001` holds: `git merge-base --is-ancestor 2d6176e a7d12f3` and `git merge-base --is-ancestor a7d12f3 HEAD` both succeed (CW-4, 2026-12-04). The system files (everything outside `items/`) of `a7d12f3` equal those of the RC: `git diff --stat 2d6176e a7d12f3 -- ':!items'` prints nothing, and the same command against the head `28ac3ad` prints nothing (CW-4, 2026-12-04; QA-9 evidence V1). The commits after `a7d12f3` (`950cb2a`, `8926513`, `28ac3ad`) change records under `items/` only |
| Who executed the trunk integration | The harness, on the owner's approval `D-06` (`FW-REL-102`; `D-TRUNK` names the harness). No journal entry records the execution itself (`FW-RES-006`); the evidence is the history named above (see the Handoff `BW-REL` exit, Known issues) |
| `EXT-RELEASE` steps and release procedure | None: the Project Context provides no release procedure and registers no `EXT-RELEASE` step, so no step lacks a result (`FW-REL-002`). The release is the integration into the run trunk |
| Post-release verification checks (`BW-REL-VERIFY`, QA-9, 2026-12-04, [evidence/rel-verify-qa9.txt](evidence/rel-verify-qa9.txt), V0 to V17) | (1) Procedure P on the trunk revision (`a7d12f3` and the head `950cb2a`): **pass**, the four conditions of `SC-F-01` hold. (2) The suite command on the same revisions: **pass**, exit 0, 1 script, 2 `PASS`, 0 `FAIL`. Results are in [diagnosis.md](diagnosis.md), section "Post-release verification results" |
| Result of `BW-REL-VERIFY` | **The fix holds on the released system.** Defect signature (the `PRD-LRN-03` row saying the set starts with the `M5` pilot items): 0 occurrences on `a7d12f3` and `950cb2a`. Observation window: not required (`BW-VER-002`, every condition false). Mitigation: none. Post-release obligations: none. Root cause: `confirmed` (`BW-REL-VERIFY-005`) |
| Line verified, and `main` | **Verified on the run trunk.** The fix is **not on `main`**: `main` is at `a426821` and still holds the defect (`git show main:docs/prd.md \| grep -c 'starts with the two pilot items of M5'` prints 1, CW-4, 2026-12-04; QA-9 evidence V15). It reaches `main` when the owner merges the run (`FT-001` `F-86`); that merge is not a step of this item and not a failed check |
| Rollback | None occurred; no `D-ROLLBACK` was requested |
| State re-read for this record (CW-4, 2026-12-04, not a verification: that is QA's, `BW-VER-001`) | The suite command from the repository root at the head `28ac3ad`: exit 0, two `PASS` lines. `sh checks/prd-evaluation-set.sh a426821`: exit 1, first line `FAIL (i)`. The same command at `a7d12f3`: exit 0 |

## Clean-up checklist

Checked against the repository as it is now (CW-4, 2026-12-04), not against the earlier records (`FT-001` `F-121`).

| Entry | Status | Decision ID or reference | What was checked |
|---|---|---|---|
| Change lines removed | **done** | `D-06` (`D-CLEANUP`) | `git branch --list 'fix/*'` prints nothing; `git worktree list` shows only the main checkout; `.worktrees/` does not exist. The change line `fix/BG-001-inc-01` and its worktree were removed by the harness on `D-06`. A copy of the branch (at `f9b14d2`) and of some files under the worktree was restored by iCloud sync of `~/Documents`, found by QA-9 and removed by the harness again (`FT-001` `F-121`); `f9b14d2` is an ancestor of the trunk (the parent of `46c00c9`), so nothing was unmerged on it |
| Scratch lines removed (`BC-GEN-001`) | not applicable | none needed | No scratch line was ever created for this item (no `scratch/BG-001-*` is named in any Handoff or evidence file; `git branch --list 'scratch/*'` prints nothing) |
| Integration line removed | not applicable | none needed | Class S: the change line is the integration line and the release candidate (`BW-CPX-002`); there is no other integration line. The change line is the first entry |
| Shared or remote lines removed | not applicable | none needed | `git remote -v` prints nothing: the repository has no remote, so no shared or remote line exists. The local change line was removed under the confirmation `D-06` anyway (`FW-REL-103`) |
| Temporary environments and resources removed | not applicable | none needed | None was created in the project: no designated environment exists (Project Context, "Not yet provided") and no process, container or resource is listed as left behind in any Handoff. Scratch directories of sessions were in their session scratchpads, outside the repository; whether those are gone is not verified here |
| Temporary flags and configuration removed | not applicable | none needed | None was set. The Project Context entry for the check suite is permanent, decided by `D-03` and effective at `D-06` |
| Claims released | **done** | none needed | `ART-ITEM` `claims` records no claim held: the claim of QA-9 was released by its exit Handoff, and the claim of CW-4 for `BW-REL` is released by the Handoff `BW-REL` exit of this date (`FW-RES-007`) |
| Labels as `FW-LBL-004` requires | **done** (state at closure; the harness derives and re-derives them, `BC-ENF-002`) | none needed | `ART-ITEM` `labels` lists `sev:4` and `complexity:S` only; `phase:verify`, `needs:human-approval` and `assumption:pending` are cleared. `FW-LBL-004` and `BW-LBL-003` allow exactly these at Done |
| Mitigations removed (bug workflow) | not applicable | none needed | No mitigation ever existed: no `D-MITIGATE` Decision, `mitigated` never set (`BW-REL-VERIFY-004`; [diagnosis.md](diagnosis.md) "Mitigation") |

The working tree is not clean: it holds the uncommitted records of this session (`items/BG-001/`, `items/BG-002/`, `items/FT-003/`). By the run protocol the harness commits them; no file outside `items/` is modified.

## Follow-ups

Created in TODO by CW-4 at `FW-REL` activity 6, each typed by the creating role under `BW-GEN-004` (the reading for each is in its Handoff), as `D-06` decided: exactly two items. Both carry the owner `P-DEFAULT-OWNER`, a draft report or brief, and `links` naming `BG-001` and CW-4 (`FW-TODO-103`, `FT-001` `D-05`). Neither is promoted: `G-INTAKE` is the owner's.

| ID | Type | Covers | Source |
|---|---|---|---|
| [`BG-002`](../BG-002/item.md) | bug, with a draft `ART-BUG` ([bug.md](../BG-002/bug.md)) | Project Context check-suite wording: `F-CODE-02` (tools named), `F-CODE-05` (suite command closes the caller's shell), `F-SEC-02` (a check only reads the repository; a change under `checks/` is code every role runs). `FU-2` | `D-05` (A) and `D-06` are the human Decision stating the entry was meant to read otherwise (`BW-GEN-002`) |
| [`FT-003`](../FT-003/item.md) | feature, with a draft `ART-BRIEF` ([brief.md](../FT-003/brief.md)) | Hardening of `checks/prd-evaluation-set.sh`: `F-SEC-01` (option-like revision argument), `F-CODE-01` and `KL-1` (check (i) bound to the defect's wording), `F-QA-01` and `KL-2` (false failure under `zsh`, mode `100644`), `KL-3` (never run on Linux or busybox `sh`), `KL-4` (exit-2 paths not in the suite). `FU-1` and `FU-3`, bundled by `D-06` | `D-06`; no source of expected behaviour exists for any element, so the defect test does not hold and the type is `feature` (`BW-GEN-004`) |

`FT-002` is reserved for the follow-up of `FT-001` (the Draft v3 change log) and is not created or used here.

**Prevention actions of the Root cause section (`BW-REL-003`).** Action 1, the regression check, is done by `INC-01` (it is the first standing check). Actions 2 to 4 (state the first members of the evaluation set once; the trace-table row of `HI-11`; a PRD-editing practice: search for the other rows that state the same fact) have **no item: none, carried to the `FT-001` Draft v3 change log**, which `FT-002` applies (`D-06`, `FU-4`). The Root cause section of [diagnosis.md](diagnosis.md) records the same disposition.

Findings with no follow-up item: `F-CODE-03` (size of `INC-01`, accepted by `D-05` (C)) and `F-CODE-04` (the commit story, a process point of the harness, `D-05` (A)). No `should` criterion exists, so none is unmet.

## Outcome summary

- **`BG-001` is a first reference item of the evaluation set**, with `FT-001` (`HI-07`, `PRD-LRN-03`; `FT-001` `D-04` (3), `D-07` (3)). Its recorded outcome is the resolution **`released`**, 2026-12-04, `D-06`.
- Delivered, compared with the report: the Requirement cell of `PRD-LRN-03` (`docs/prd.md` §4.10) now says the evaluation set starts with the two `M0` items, `FT-001` and `BG-001`, then receives the two pilot items of `M5`, so it agrees with the `M0` row of §7.1; plus a regression check, `checks/prd-evaluation-set.sh`, which is the first standing check of the project, and the Project Context entry that defines the check suite.
- Recorded outcome for the set: `sev:4`, class S, one increment (`INC-01`, about 84 changed lines against an estimate of about 25, accepted by `D-05` (C)), root cause `confirmed`, three independent reviews `pass`, `G-RELEASE` approved at its first request (`RQ-03`, `D-06`), after the owner's Decision on the open findings and readings (`D-05`), no rollback, no mitigation, no observation window, two follow-up items.
- Verified by QA-9 on the run trunk at `a7d12f3` (both post-release checks pass); the fix is not on `main` until the owner merges the run.

## Type sections

None beyond the two additions the bug workflow makes (the result of `BW-REL-VERIFY` under Release, "mitigations removed" in the clean-up checklist), both above.
