# `ART-REVIEW` BG-001 `INC-01`, kind `qa`, round 1

| | |
|---|---|
| **Artifact** | `ART-REVIEW` (feature workflow §2.14; bug workflow §3.5 `BW-REV`, class S: `FW-REV-QA` and `FW-REV-ACCEPT` in one pass) |
| **Kind** | `qa` |
| **Increment** | `INC-01` (class S, single increment; status row in [diagnosis.md](diagnosis.md) Fix increment) |
| **Revision verified** | **`311a2cb`** (full `311a2cb412982dc7b441fa4094985788e10c395e`) on `fix/BG-001-inc-01`, the release candidate and head: the merge of the run trunk `feat/FT-001-m0-paper-prototype` at `9f7e12d` into the change line. The system files (everything outside `items/`) are identical to those of `dfe5d4d`, the revision CR-1 and SA-1 reviewed (`git diff --stat dfe5d4d 311a2cb -- ':!items'` prints nothing; blob IDs `PROJECT-CONTEXT.md` `a805016`, `checks/prd-evaluation-set.sh` `8da5068`, `docs/prd.md` `cb5be22`, the ones `ART-TEST` names; [evidence](evidence/inc-01-qa-r1.txt) section S0). The merge added only item records. |
| **Base** | `dfce193`; defect revision `a426821` (`main`) |
| **Round** | 1 |
| **Reviewing role and instance** | QA, manual-run session **QA-6**, `standard` tier. Authored no part of the change set (`FW-REV-102`). QA-1, QA-3 and QA-5 wrote the report, the reproduction, the fix criteria and the `SC-F-03` row; they are other instances and the change set is not theirs |
| **Date** | 2026-12-04 |
| **Evidence** | [evidence/inc-01-qa-r1.txt](evidence/inc-01-qa-r1.txt): commands, full output, section IDs `S`, `T`, `U`, `V`, `W` cited below |

## Scope reviewed

Full change set for verification: the RC `311a2cb`, verified by running the checks of `diagnosis.md` (procedure P, the `SC-F-01` checklist, the two runs of `SC-F-02`, `DW-1` to `DW-5`) and by negative and boundary checks of my own in scratch copies outside the repository. The two reviews of round 1 are on `dfe5d4d`; they are one input each (`FW-REV-001`): `FW-REV-101` is met in substance because the system content of `dfe5d4d` and `311a2cb` is identical, and `FW-REV-002` is met because the update after the verdicts is the conflict-free merge `311a2cb` and the suite passes on it (S8).

**Order of work (`AG-QA-002`), stated plainly.** The steps below are the procedure that QA-3 and QA-5 wrote under Verifiability in [diagnosis.md](diagnosis.md), applied unchanged to the RC. I had read the two review reports and `ART-CHANGE` and `ART-TEST` before running them, which the rule asks me not to do for the diff; I did not read the diff, the script or the Project Context hunk until the verification runs of sections S and T were finished (section U). Where reading would have changed a step, nothing was changed: the steps are the Verifiability texts.

### Entry check

| Criterion | Result | Evidence |
|---|---|---|
| Increment `in-review` | met | [diagnosis.md](diagnosis.md) status row |
| `ART-TEST` names the head revision and reports every check passed | **met in substance, not to the letter**: `ART-TEST` names `f483dbe` (records written later by `dfe5d4d` and the merge `311a2cb` move the head); the system blobs are identical (S0). Every check it reports was run again by me on `311a2cb` and passed (S6 to S8, T2, T3) | S0 |
| A build of the head revision runs in an environment the Project Context designates | **no designated environment exists** (`PROJECT-CONTEXT.md` "Not yet provided"). There is no build: the RC checkout is the only place the defect and the fix can exist, as for `BW-REF-REPRO`. I ran the checks on that checkout (`git rev-parse HEAD` prints `311a2cb`, S0), on `git archive` copies of `a426821` and `311a2cb` in a scratch directory, and I did not substitute reading for running (`AG-QA-202`). This is a reading of `AG-QA-202`: the owner can reject it, see Known issues of the Handoff | S0, T2, T3 |
| QA holds the claim and did not author the change set | met | header |
| Head contains the head of the integration line / trunk | met: class S, the change line is the integration line; the trunk of this run, `feat/FT-001-m0-paper-prototype`, is at `9f7e12d` and is an ancestor of `311a2cb` | S0 |

## Verification steps (written from the artifacts)

| Step | Serves | Command or observation |
|---|---|---|
| V-1 | `SC-F-01` (i) to (iii), `DW-3` | Procedure P of [diagnosis.md](diagnosis.md) Reproduction, step 2, with `a426821` replaced by `311a2cb`; read the two printed lines |
| V-2 | `SC-F-01` (iv), `DW-3` | `git grep -n -i 'evaluation set\|reference item' 311a2cb -- docs/prd.md`; read each hit |
| V-3 | `SC-F-02`, `DW-1` | `sh checks/prd-evaluation-set.sh a426821`: exit non-zero, first line `FAIL (i)`; also on a `git archive` tree of `a426821` with the script copied in |
| V-4 | `SC-F-02`, `DW-2` | `sh checks/prd-evaluation-set.sh` and `... 311a2cb`: exit 0 |
| V-5 | `SC-F-03` | `git diff a426821 311a2cb -- docs/prd.md`; `git show 311a2cb:docs/prd.md \| grep -F PRD-LRN-03`; the Requirement cell differs and (i), (ii) hold for it |
| V-6 | `DW-4` | `git diff --stat` of the system files, with the base `dfce193` and, for the literal wording, with `a426821` |
| V-7 | `DW-5`, `FW-REV-ACCEPT-002` | `for c in checks/*.sh; do sh "$c" \|\| exit 1; done` from the root of the RC |
| V-8 | `AG-QA-005` | Make it fail: the defect sentence restored (T4), the `M0` row damaged (T5), rewordings of the defect at the boundary of the pattern (T6), the four exit-2 paths (T7) |
| V-9 | `AG-QA-006` | Regression: what else could the change have altered (see below) |

## Findings

One finding, severity `note`. No `blocker`, `major` or `minor`.

### `F-QA-01`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `checks/prd-evaluation-set.sh:50` (`status=0`), revision `311a2cb` |
| Related criterion | none (`SC-F-02` is about `sh`; `PROJECT-CONTEXT.md` documents `sh "$c"`) |
| Status | `open` (no action required) |

**Steps.** From a tree of `311a2cb`: `zsh checks/prd-evaluation-set.sh; echo $?`. **Expected:** the exit status of the check on the fixed row, 0 (what `sh checks/prd-evaluation-set.sh` prints, exit 0). **Observed:** `checks/prd-evaluation-set.sh:50: read-only variable: status`, exit 1, no `PASS` line, on the fixed tree (`zsh` is the owner's login shell; in `zsh` `status` is a special read-only variable). With `sh` (bash 3.2 in POSIX mode), `dash` and `bash --posix` the script gives the expected results (T8, W2). The file has mode `100644`, so `./checks/prd-evaluation-set.sh` does not run either. **Evidence:** [evidence](evidence/inc-01-qa-r1.txt) T8 and W2; `311a2cb`. No criterion, done-when entry or Project Context rule is violated, because the documented invocation is `sh`. It is recorded because a false failure on the fixed revision is what a person running the check from their shell meets first. **Required action:** none; optional at the next touch of the script: rename the variable (for example `rc`).

## Kind section: `qa`

### Build and environment verified

The release candidate `311a2cb`, as a checkout of the worktree `/Users/davidterranova/Documents/development/personnal/ai-harness/.worktrees/BG-001-inc-01` (clean tree at start and at end, S0 and V2 of the evidence), and `git archive` copies of `311a2cb` and `a426821` in a scratch directory outside the repository. Local macOS machine, git 2.54.0, `sh` = bash 3.2.57 in POSIX mode, also `dash`, `bash --posix`, `zsh`. The revision the "build" reports: `git rev-parse HEAD` = `311a2cb412982dc7b441fa4094985788e10c395e`, equal to the revision under review (`AG-QA-003`). No designated verification environment exists (see Entry check).

### Done-when entries of `INC-01`

| # | Entry | Result | Evidence (method, location, revision, date, role) |
|---|---|---|---|
| `DW-1` | The check run on `a426821` exits non-zero and its first line begins `FAIL (i)` | **`met`** | Pass condition: "exits non-zero and its first line begins `FAIL (i)`". Observed on `311a2cb`: exit 1, first line `FAIL (i): PRD-LRN-03 says the evaluation set starts with the M5 pilot items`, then `PASS (iii)`. Also on a `git archive` tree of `a426821` with the script copied in, working-tree mode: same output, exit 1. `command`; S6 and T2; `311a2cb`; 2026-12-04; QA-6 |
| `DW-2` | The check run on the head of the change line exits 0 | **`met`** | Observed: `PASS (i)`, `PASS (iii)`, exit 0, in revision form (`... 311a2cb`) and in working-tree form; also on a `git archive` tree of `311a2cb`. `command`; S7 and T3; `311a2cb`; 2026-12-04; QA-6 |
| `DW-3` | Procedure P on the head prints the new text and the unchanged `M0` text; the `git grep` of `SC-F-01` (iv) has no hit saying the `M5` items come first | **`met`** | P on `311a2cb` prints line 241 "The evaluation set starts with the two items of \`M0\`, \`FT-001\` and \`BG-001\` (as reference items with their recorded outcomes), then receives the two pilot items of \`M5\`, ..." and line 307, the `M0` row, byte-identical to the line printed on `a426821`. The six `git grep` hits (lines 240, 241, 307, 312, 406, 420) were read: none says the `M5` items come first. `inspection` of command output; S2, S3; `311a2cb`; 2026-12-04; QA-6 |
| `DW-4` | The change set shows only entries (a), (b) and (c); the PRD diff is the one row; incidental changes are listed | **`met`, with a stated reading of the base** | Read with the base of the change line, `dfce193`: the system files changed are `docs/prd.md` (one row, `PRD-LRN-03`: 1 line removed, 1 added), `checks/prd-evaluation-set.sh` (new, 71 lines) and `PROJECT-CONTEXT.md` (10 added, 1 removed); no other system file; the only commit of the change line that touches a system file is `f483dbe` (T1, U3). **The literal command of the entry, `git diff a426821..HEAD --stat`, cannot pass:** it also lists 31 lines of `PROJECT-CONTEXT.md` that two `FT-001` commits (`4f49c13`, `49a3478`) added between `a426821` and `dfce193`, and the item records (T1, U2). The entry names the wrong base (the defect revision, not the base of the change line); CW-3 and CR-1 made the same reading (Handoffs). I did not reword the entry; I verified its claim, that the change set holds only (a), (b), (c), on the base the change line has. The owner may reject this reading, see the Request. `inspection`; T1, U2, U3, U4; `311a2cb`; 2026-12-04; QA-6 |
| `DW-5` | The suite command, run from the repository root on the head, exits 0; counts 1 run, 1 passed, 0 failed, 0 skipped | **`met`** | `for c in checks/*.sh; do sh "$c" \|\| exit 1; done`: exit 0; `ls checks/*.sh` lists 1 script; its output has two `PASS` lines and no `FAIL` line, so the read counts are 1 script run, 2 assertions passed, 0 failed, 0 skipped. Also from a `git archive` tree of `311a2cb` (T9). `command`; S8, T9; `311a2cb`; 2026-12-04; QA-6 |

### Fix criteria verified at this increment

`Verified at` is not set in [diagnosis.md](diagnosis.md) (column unwritten for class S, CW-3 Handoff Known issues (4)); `INC-01` is the only increment, so all three are verified here.

| Criterion | Result | Evidence |
|---|---|---|
| `SC-F-01` Executing the reproduction procedure on the fixed revision yields the expected behaviour (`must`; `inspection` of procedure P against the checklist) | **`met`** | Pass condition: all four of (i) to (iv). On `311a2cb` (S2): (i) the `PRD-LRN-03` text does not say the set starts with, or first holds, the `M5` pilot items: it says it starts with the two `M0` items and "then receives the two pilot items of `M5`"; (ii) it names `FT-001` and `BG-001`; (iii) the `M0` row, column Exit criteria, still says "both items kept as the first reference items" (line 307, identical to `a426821`, S1 against S2); (iv) the six hits of the search (S3) were read: none says the `M5` items come first (line 312, the `M5` row, says "the two items added to the evaluation set", consistent with `M0` first). On the defect revision the same procedure fails (i) (S1: the `M5` text), which is the defect. Method `inspection` of the output of P and of the search; location S1 to S3; `311a2cb`; 2026-12-04; QA-6. The check's own run (T4 to T6) is a second line of evidence for (i) and (iii) and does not decide the criterion, see F-CODE-01 below |
| `SC-F-02` The named regression test fails on the defect revision and passes on the fix revision (`must`; `command`) | **`met`** | Pass condition: run on `a426821`, the command exits non-zero with the failing assertion being the one that checks (i) of `SC-F-01`; on the fix revision it exits zero; both runs recorded in `ART-TEST`; the test is part of the project's check suite. Observed: `sh checks/prd-evaluation-set.sh a426821` exit 1, `FAIL (i)` (S6, T2); `sh checks/prd-evaluation-set.sh` and `... 311a2cb` exit 0 (S7, T3). Both runs are recorded in [test-INC-01.md](test-INC-01.md) "The two runs of `BW-REG-002`" (the fix-side run there names the working tree whose system blobs equal `311a2cb`'s, S0). The check seen to fail for the right reason in the other direction: with the `a426821` row put back into a scratch copy of the RC tree, it fails (i) (T4); with the `M0` row damaged two ways it fails (iii) (T5). **Suite membership:** the Project Context at `311a2cb` defines the suite as every `checks/*.sh`, which contains the test (S8); that entry "takes effect when the owner approves the change at `G-RELEASE`" (`D-03` (d)). `met` on the content of the RC; if the owner does not approve the entry, `BW-REG-003` has nothing to join and the row needs his `D-WAIVER`. Method `command`; `311a2cb`; 2026-12-04; QA-6 |
| `SC-F-03` The change removes the fault at every location Root cause marks "in scope" (`must`; `inspection`) | **`met`** | Root cause version 2 marks one location in scope: `docs/prd.md` §4.10, row `PRD-LRN-03`, column Requirement. Step 1: `git diff a426821 311a2cb -- docs/prd.md` has one hunk, that row, Requirement cell changed (S4); Step 2: the §4.10 hit is line 241, the other hit (line 420, the §11 trace table) only cites the ID (S5); on the fix revision (i) and (ii) of `SC-F-01` hold for that cell (S2); Step 3: the table has one location and it was handled. Method `inspection`; S4, S5; `311a2cb`; 2026-12-04; QA-6 |

Evidence valid for the RC (`FW-TRC-007`): obtained on `311a2cb` itself, so it is valid for the release candidate.

### Regression scenarios run (`AG-QA-006`)

No criterion is already `met` (no item is in Done), so no earlier scenario is re-run. Adjacent behaviour of the areas expected to change (`docs/prd.md`, `checks/`, `PROJECT-CONTEXT.md`):

| Scenario | Result |
|---|---|
| The rest of `docs/prd.md` is unchanged: the diff against `a426821` is the one row, 2 changed lines (S4, U1); in particular the `M0` and `M5` rows are untouched | no regression |
| No other passage says which items the evaluation set starts with (search of `SC-F-01` (iv), S3) | no regression |
| Project Context: the diff against the base is the new section and the removed "Not yet provided" row; no other entry changed (U4) | no regression |
| The check reads the file it is told to: revision form and working-tree form give the same result on the same content (S7); the four exit-2 paths give exit 2 with their messages: row missing, row duplicated, no file, unknown revision (T7) | as defined |
| The script under `dash` and `bash --posix`: defect revision exit 1, fixed revision exit 0 (T8); under `zsh`: false failure, `F-QA-01` | one `note` |

### Boundary and negative checks (`AG-QA-005`)

- Defect restored in a scratch copy of the RC tree: check (i) fails, exit 1 (T4). `M0` row damaged by removing `BG-001`, or by removing "kept as the first reference items": check (iii) fails, exit 1, for each (T5).
- Rewordings of the defect at the boundary of the pattern, six wordings in a scratch copy (T6): "begins with the two pilot items of M5" and "opens with the two pilot items of M5" are caught; "starts with the two \`M5\` pilot items", "starts with the pilot items of \`M5\`", "Starts with the two pilot items of M5" (capital S) and "first holds the two pilot items of \`M5\`" give exit 0 (`PASS (i)`). This confirms **by execution** the limitation CR-1 reported as `F-CODE-01` (read by mutation) and that the Fix approach lists as risk (1): check (i) is bound to the wording of the defect. No criterion depends on it: `SC-F-01` (i) is decided by inspection (above) and `SC-F-02` asks only for the two runs. Not a new finding.
- Observed by execution, for the owner's decision at the gate (the findings stay with their reviewers):
  - `F-CODE-05` (CR-1): the suite command as written in `PROJECT-CONTEXT.md`, typed as one line into a shell on a tree where a check fails, ends that shell (`zsh -c '...; echo STILL-IN-THE-SHELL'` prints the `FAIL` line and exit 1 and never the echo); wrapped in a subshell it does not (W1).
  - `F-SEC-01` (SA-1): `sh checks/prd-evaluation-set.sh "--output=<scratch>/x"` made git create the file `<scratch>/x:docs/prd.md` (empty, because the HEAD of this worktree is a merge commit, which `--output` refuses with "combined diff and '--output' cannot be used together"), then the script exited 2. So the argument is parsed by `git show` as an option and git opens an output file for writing, in a directory that I created for the purpose; the repository state did not change (V2 of the evidence). Not verified: a non-merge HEAD, where the content would be written, and any harm beyond the invoker's own privileges (no trust boundary is crossed, as SA-1 reasoned). Run only in a scratch directory; this is an observation for the owner, not security testing.

### Verdicts and findings of the other reviews, read, not re-judged

CR-1 `pass` on `dfe5d4d` (five `note` findings) and SA-1 `pass` on `dfe5d4d` (`F-SEC-01` `minor`, `F-SEC-02` `note`); all of them `open`. `FW-REV-QA-003` asks only that no `blocker` or `major` finding is open: none is, in this round or an earlier one.

## Assessment

- **Risk: low.** A documentation row, a read-only check script and a Project Context entry that takes effect on approval. Reversible by reverting the merge or the commits.
- **Confidence in the verdict: high** for the criteria and done-when entries, which were run on the RC itself and both ways (defect revision and fix). Lower for portability: the script was run on macOS `sh`, `dash`, `bash --posix`; not on Linux or busybox `sh`.
- **Where a human should look first:** the wording of the `PRD-LRN-03` row (`PA-3`); the Project Context entry (it states `only sh, git and grep`, the command that ends an interactive shell, and no rule that a check only reads; `F-CODE-02`, `F-CODE-05`, `F-SEC-02`); the reading of surface (h); and `FW-REV-ACCEPT-005`, which the open findings keep from holding (see [accept.md](accept.md)).

## Verdict

**`pass`** for revision `311a2cb` (`FW-REV-QA-003`): `DW-1` to `DW-5` and `SC-F-01` to `SC-F-03` are `met` with evidence from running the RC, and no `blocker` or `major` finding, of this or an earlier round, is open. The reading of `DW-4` and the suite-membership dependency of `SC-F-02` are stated above for the owner.

Exit criteria of `FW-REV-QA`: `FW-REV-QA-001` met (every section of §2.14 present: Header, Scope reviewed, Findings, Kind section `qa`, Assessment, Verdict); `-002` met (every done-when entry and criterion has a result with evidence on the RC); `-003` met; `-004` not applicable (not user-facing); `-005` met ([diagnosis.md](diagnosis.md) Evidence and Status columns updated).
