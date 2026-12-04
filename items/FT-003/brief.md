# `ART-BRIEF` FT-003: Harden the standing check `checks/prd-evaluation-set.sh`

| | |
|---|---|
| **Artifact** | `ART-BRIEF` (feature-workflow §2.4) |
| **Item** | `FT-003` |
| **Version** | 1 |
| **Status** | `draft`: drafted by the creating agent; the human owner completes or endorses it before `G-INTAKE` (feature-workflow §2.4, `AG-COMMON-401`, `AG-COMMON-410`) |
| **Author** | Drafted by the Code writer (manual-run session CW-4, `standard` tier) at `FW-REL` activity 6 of `BG-001`, from the review findings of `BG-001`, the known limitations of its `ART-ACCEPT` and the owner's Decisions `D-05` (A) and `D-06`; owner of the artifact: the human owner |
| **Date** | 2026-12-04 |

## Intent

Make the first standing check of the project, `checks/prd-evaluation-set.sh` (the regression test of `BG-001`), robust against the weaknesses its reviews and its release recorded, so that it can serve as the model for the next checks.

## Problem

- **Affected:** the human owner and the roles that run the check suite by hand (Code writer, QA, reviewers); later, the harness, which will run checks unattended and may pass arguments that come from artifact text written by another agent.
- **Problem:** `BG-001` released the script with seven recorded weaknesses, none of which blocked the release (`BG-001` `D-05` (A), `D-06`, `ART-ACCEPT` "Open findings" and "Known limitations observed"):
  1. `F-SEC-01` (`minor`): a revision argument that begins with `-` is read by `git show` as an option. Given `--output=<path>`, the script writes a file named `<path>:docs/prd.md` when the directory exists, then exits 2. No trust boundary is crossed today (the suite passes no argument).
  2. `F-CODE-01` and `KL-1` (`note`): check (i) matches the wording of the defect, not its meaning. Four of the six rewordings tried (QA-6, evidence T6, after CR-1) were missed, for example "starts with the two `M5` pilot items" and "first holds the two pilot items of `M5`"; CR-1 proposed a wider pattern in its review.
  3. `F-QA-01` and `KL-2` (`note`): under `zsh`, the owner's login shell, the script fails with "read-only variable: status" on a tree that is fixed (exit 1, no `PASS` line); the file mode is `100644`, so `./checks/prd-evaluation-set.sh` does not run either. The documented invocation is `sh`.
  4. `KL-3`: the script was run on macOS `sh` (bash 3.2 in POSIX mode), `dash` and `bash --posix`, never on Linux or busybox `sh`.
  5. `KL-4`: the four exit-2 paths (row missing, row duplicated, no `docs/prd.md`, unknown revision) were checked by hand and are not part of the suite, so nothing fails if one of them stops exiting 2.
- **Opportunity:** the script is small and its behaviour is pinned by the regression test of `BG-001`, so the hardening is a bounded change with a known fail-before and pass-after on the defect revision `a426821`.

## Desired outcome

An observer can check each of these once the feature exists:

1. `sh checks/prd-evaluation-set.sh --output=<path>` (any argument beginning with `-`) exits 2 with a message on stderr, before any `git` command runs, and creates no file (`F-SEC-01`).
2. Running the check on scratch copies of `docs/prd.md` whose `PRD-LRN-03` row says the evaluation set starts with the `M5` pilot items in each of the rewordings listed in `F-CODE-01` fails with `FAIL (i)`, and still passes on the row as it stands on the run trunk (`F-CODE-01`, `KL-1`).
3. `zsh checks/prd-evaluation-set.sh` prints the same lines and exits with the same status as `sh checks/prd-evaluation-set.sh`, on the run trunk and on `a426821` (`F-QA-01`, `KL-2`); the Project Context or the script header states how the script is meant to be invoked (with `sh`, or executable).
4. The results of running the script on at least one Linux `sh` and on busybox `sh` are recorded, on the run trunk and on `a426821`; or the Project Context states that the script was verified only on the shells listed (`KL-3`).
5. The check suite exercises the four exit-2 paths: when a path stops exiting 2 (or exits 0), the suite exits non-zero (`KL-4`).
6. On `a426821` the suite still exits 1 with the first line `FAIL (i)`, and on the run trunk it exits 0: the regression behaviour of `BG-001` `SC-F-02` is unchanged.

## Known constraints

- **No weakening.** The check keeps failing on `a426821` and passing on the run trunk; no assertion is removed, no pattern narrowed (`FW-PROG-TEST-103`; the criteria `SC-F-01` to `SC-F-03` of `BG-001` stay `met`).
- **The suite convention holds.** Every script `checks/*.sh` is a standing check, POSIX shell, run from the repository root by the suite command of `PROJECT-CONTEXT.md` (`BG-001` `D-03`). A new script under `checks/` joins the suite automatically, so a check that exercises the exit-2 paths is itself a standing check and obeys the same rules. The Project Context is the owner's file (`AG-COMMON-413`): any wording change there goes through the owner's approval at `G-RELEASE`.
- **Same entry as `BG-002`.** `BG-002` (the follow-up for `F-CODE-02`, `F-CODE-05`, `F-SEC-02`) edits the same Project Context entry. This item avoids editing that entry unless outcome 3 or 4 needs a sentence there; if it does, it follows `BG-002` or is agreed with the owner.
- **A Linux or busybox environment is needed for outcome 4.** The Project Context designates no environment for verification (`PROJECT-CONTEXT.md`, "Not yet provided"). If none can be provided, the second alternative of outcome 4 applies; that choice is the owner's.
- **Run on the run trunk only.** The script reaches `main` when the owner merges the run (`FT-001` `F-86`); the item works from the run trunk or from `main` after that merge, as the owner decides.
- **Rules are frozen during the run** (Draft v2): friction found while working goes into the friction log of `FT-001` while that run is open, and into the Draft v3 change log afterwards.
- **Type.** The creating role typed this item `feature` under `BW-GEN-004`: of the seven weaknesses, none contradicts a source of expected behaviour (the script does what its header and the Project Context say), so the defect test does not hold for any of them on the record. `F-SEC-01` is the closest; if the owner or QA judges that it holds, the owner closes this item (`AB-01`) and has a bug item created from the same draft (`BW-GEN-004`).

## Dependencies

None. `BG-002` is related (same origin item, same Project Context entry) and is not a dependency.

## Out of scope

- The wording of the Project Context entry (`F-CODE-02`, `F-CODE-05`, `F-SEC-02`): `BG-002`.
- The prevention actions 2 to 4 of `BG-001`'s Root cause (state the first members of the evaluation set once, the trace-table row of `HI-11`, a PRD-editing practice): carried to the Draft v3 change log of `FT-001` (`BG-001` `D-06`).
- Any other check, and a general framework for checks.
- Any change to `docs/prd.md` or to the specifications.

## References

- [BG-001 closure](../BG-001/closure.md), Follow-ups; [BG-001 accept.md](../BG-001/accept.md), Open findings and Known limitations observed (`KL-1` to `KL-4`).
- Findings: [review-INC-01-security-r1.md](../BG-001/review-INC-01-security-r1.md) `F-SEC-01`; [review-INC-01-code-r1.md](../BG-001/review-INC-01-code-r1.md) `F-CODE-01`; [review-INC-01-qa-r1.md](../BG-001/review-INC-01-qa-r1.md) `F-QA-01`; evidence T6 to T8 of [evidence/inc-01-qa-r1.txt](../BG-001/evidence/inc-01-qa-r1.txt).
- [BG-001 journal](../BG-001/journal.md): `D-05`, `D-06`, `RQ-03`.
- `checks/prd-evaluation-set.sh`; `PROJECT-CONTEXT.md`, section "Check suite and standing checks".
