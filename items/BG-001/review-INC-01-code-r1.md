# `ART-REVIEW` BG-001 `INC-01`, kind `code`, round 1

| | |
|---|---|
| **Artifact** | `ART-REVIEW` (feature workflow §2.14; bug workflow §3.5 `BW-REV`) |
| **Kind** | `code` |
| **Increment** | `INC-01` (class S, single increment; status row in [diagnosis.md](diagnosis.md) Fix increment) |
| **Revision reviewed** | `dfe5d4d` on `fix/BG-001-inc-01`, the head. Change set: `git diff dfce193 dfe5d4d`. `b928835` is the claim revision; `f483dbe` holds the change set; `dfe5d4d` only records the head revision in `item.md`, `change-INC-01.md` and `test-INC-01.md` (`git diff f483dbe dfe5d4d`: 3 files under `items/BG-001/`, 3 lines changed). System files at `dfe5d4d` have the blob IDs that `ART-CHANGE` and `ART-TEST` name (`git ls-tree dfe5d4d checks/ docs/prd.md PROJECT-CONTEXT.md`: `8da5068`, `cb5be22`, `a805016`) |
| **Base** | `dfce193` (on `feat/FT-001-m0-paper-prototype`, which plays the trunk in this manual run) |
| **Round** | 1 |
| **Reviewing role and instance** | Code reviewer, manual-run session CR-1, `deep` tier. Authored no part of the change set (`FW-REV-102`) |
| **Date** | 2026-12-04 |

## Scope reviewed

**Full change set** (`FW-REV-CODE-101`, `AG-CR-001`): `git diff dfce193 dfe5d4d`, 10 files. The system part was read in full: `docs/prd.md` (1 line), `checks/prd-evaluation-set.sh` (new, 71 lines), `PROJECT-CONTEXT.md` (+10, -1). The item records were read for the claims they make about the change: `change-INC-01.md` (`ART-CHANGE`), `test-INC-01.md` (`ART-TEST`), the `diagnosis.md` hunks (Tests column, status row), `item.md`, the `BW-PROG` exit Handoff in `journal.md`, and `evidence/inc-01-claim-revision.patch`. `evidence/inc-01-regression-test.txt` was checked by section headings and against the script body. No `ART-RFC`, `ART-PLAN` or `ART-DESIGN` exists for this class S bug (`BW-REF-FIXPLAN` skipped, `D-02`): the contract and plan are the Fix approach and Fix increment of [diagnosis.md](diagnosis.md) version 3, and `D-03`.

### Entry check

| Criterion | Result | Evidence |
|---|---|---|
| Increment `in-review` | met | [diagnosis.md](diagnosis.md) status row; [item.md](item.md) `increments` |
| Reviewer did not author the change set | met | CR-1 is a new instance; authors are CW-1, CW-2, CW-3 and the harness (`git log dfce193..dfe5d4d`) |
| `ART-TEST` names the head revision and reports every check passed | **met in substance, not to the letter.** `ART-TEST` names `f483dbe`; the head is `dfe5d4d`. The delta is the three records lines that write `f483dbe` into the records, so no commit on this line could ever name itself. Every system file is identical between the two (blob IDs above). Re-run in this session on `dfe5d4d`: `sh checks/prd-evaluation-set.sh a426821` exit 1, first line `FAIL (i): ...`; `sh checks/prd-evaluation-set.sh dfe5d4d` exit 0; the suite `for c in checks/*.sh; do sh "$c" \|\| exit 1; done` exit 0 (1 script, 2 `PASS` lines, 0 `FAIL`). Not treated as `not-reviewable` under `AG-CR-201`; see the Handoff, Known issues (1) | commands above, run from the worktree root |
| Head contains the head of the integration line | met: class S, the change line is its own integration line ([change-INC-01.md](change-INC-01.md) Content). For information: the trunk of this run has moved on since the base, to `b5f9620`, which changes only `items/FT-001/friction-log.md` and `metrics.md` (`git diff --stat dfce193 b5f9620`); the change line must be brought up to date before the trunk integration of `FW-REL` (`FW-REV-002`); no conflict is possible on those paths | `git merge-base --is-ancestor dfce193 dfe5d4d` |
| Change Description complete | met: every element of §2.12 is present | [change-INC-01.md](change-INC-01.md) |

**Goal of the change, in my words:** make `PRD-LRN-03` say what §7.1 `M0` and the owner's decision already say, that `FT-001` and `BG-001` are the first reference items of the evaluation set, and add a standing check, run by a newly defined check suite, that fails if the `M5`-first sentence comes back.

**Critical hunks** (`AG-CR-001`, step 3), reviewed first:

1. `docs/prd.md:241`, the `PRD-LRN-03` row: the fault location in scope. A wrong edit here leaves the defect in place (`BW-REV-102`).
2. `checks/prd-evaluation-set.sh:47-69`: the row selection and checks (i) and (iii). A check that cannot fail would make `SC-F-02` and `BW-REG-001` hollow.
3. `PROJECT-CONTEXT.md:22-30`: the check-suite entry, a change to a rule file (`AG-CR-103`) that later reviews will be held to.

## Findings

No finding of severity `blocker`, `major` or `minor`. Five findings of severity `note`.

**`BW-REV-102` (fault left in place) checked, no finding:** Root cause marks one location in scope, `docs/prd.md` §4.10, row `PRD-LRN-03`, column Requirement. At `dfe5d4d` that cell reads "The evaluation set starts with the two items of `M0`, `FT-001` and `BG-001` (as reference items with their recorded outcomes), then receives the two pilot items of `M5`, and grows by one item per type and class as they are completed". It is the Fix approach wording character for character (compared in this session with a shell string test of line 179 of [diagnosis.md](diagnosis.md) against the cell). `SC-F-01` (i) and (ii) hold for it. `git grep -n -i 'evaluation set\|reference item' dfe5d4d -- docs/prd.md` gives six hits (lines 240, 241, 307, 312, 406, 420), and none says the `M5` items come first (`SC-F-01` (iv); QA's inspection decides it).

**`BW-PROG-102` (change set limited) checked, no finding:** the system diff is entry (a) (1 PRD line), the regression test (b) and the documentation and check-suite entry (c) that `D-03` (c) and (d) put in scope. The removed "Not yet provided" row is the replacement (c) asks for. Incidental changes: none. `git diff --numstat dfce193 dfe5d4d -- ':!items'`: `PROJECT-CONTEXT.md` 10/1, `checks/prd-evaluation-set.sh` 71/0, `docs/prd.md` 1/1.

### `F-CODE-01`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `checks/prd-evaluation-set.sh:53` (the pattern of check (i)); `items/BG-001/test-INC-01.md:25` (its stated coverage) |
| Related criterion | `SC-F-01` (i), `SC-F-02` |
| Status | `open` (no action required) |

**Description.** thought: Check (i) catches the defect's own sentence and its verb variants, but misses obvious rewordings of the same defect. `ART-TEST` says check (i) covers `SC-F-01` checklist item (i), and that item reads "does not state that the evaluation set starts with, or first holds, the `M5` pilot items". I ran mutations in a scratch copy of the head (since removed). The `PRD-LRN-03` cell was replaced by each wording below, and the result was exit 0 (`PASS (i)`) for each: "starts with the two \`M5\` pilot items"; "starts with the pilot items of \`M5\`"; "Starts with the two pilot items of M5"; "first holds the two pilot items of \`M5\`". "begins with the two pilot items of \`M5\`" is caught (exit 1). This does not break any criterion: `SC-F-02` asks only for fail on `a426821` and pass on the fix, and both hold. The limitation is also declared in the Fix approach as risk (1) ("a later passage that states 'M5 first' in other words is not caught"). It is a `note` under `AG-CR-004` for that reason. Still, the first standing check of the project is weaker than its own description suggests.

**Required action.** None required. Optional, for the Code writer at the next touch of the script or for a follow-up item: widen the pattern. This one was checked in this session: it matches the defect row of `a426821` and the four wordings above, and does not match the head row or "then receives the two pilot items of \`M5\`": `` (start|starts|begin|begins|open|opens) with the (two )?(pilot items of `?M5|`?M5`? pilot items)|first holds the (two )?(pilot items of `?M5|`?M5`? pilot items) ``. Also reword the coverage cell of `ART-TEST` to "the wording of the defect, for `SC-F-01` (i)". For QA: the inspection of `SC-F-01` (i) remains the deciding verification, not check (i).

### `F-CODE-02`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `PROJECT-CONTEXT.md:24` ("POSIX shell, using only `sh`, `git` and `grep`"); `checks/prd-evaluation-set.sh:33` (`prd=$(cat docs/prd.md)`); `items/BG-001/change-INC-01.md:29` (same claim) |
| Related criterion | none (Fix increment scope (b); `D-03`) |
| Status | `open` (no action required) |

**Description.** note: The new Project Context entry states a rule for every check: "using only `sh`, `git` and `grep`". The first check also uses `cat` (line 33) and `printf` (lines 38, 39, 44, 54, 62-64). Both are POSIX utilities present on any system with `sh`, and `printf` is a builtin of the shells tested, so nothing fails. But the rule text is stricter than its first instance. A later reviewer applying `AG-CR-103` to a new check that uses `sed` or `awk` would read the entry as forbidding them. The `ART-CHANGE` claim for scope (b) is inaccurate in the same way (`AG-CR-001`).

**Required action.** None for the Code writer. For the owner when he approves the entry at `G-RELEASE` (`D-03` (d)): reword it, for example "POSIX `sh` and its standard utilities, plus `git`", or keep the wording and have `cat docs/prd.md` replaced with `grep '' docs/prd.md` at the next touch of the script.

### `F-CODE-03`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `items/BG-001/change-INC-01.md:42` (Deviations: size); estimate in `items/BG-001/diagnosis.md:207` |
| Related criterion | none (`AG-CW-201`; `P-INCREMENT-SIZE`) |
| Status | `open` (no action required) |

**Description.** note: Judged against the rules, as asked. The change set is 84 changed system lines (numstat above) against an estimate of "about 25". That exceeds the estimate by more than half, which is where `AG-CW-201` asks the Code writer to stop and propose a plan amendment. No amendment and no Decision exist. The Code writer disclosed the departure in `ART-CHANGE` instead of hiding it. My findings:

- (1) The reviewer's own stop rule, `AG-CR-204`, applies only above `P-INCREMENT-SIZE` (400). 84 is well under it, and the change set was reviewable in one pass. So it is not a ground for `changes-requested`.
- (2) The scope did not grow. The extra lines are the usage comment (20 comment lines including the shebang) and the exit-2 handling that scope entry (b) itself requires ("exits 2 when a row is missing"). The estimate of about 20 lines for (b) did not match its own specification.
- (3) Under `AG-CR-004` the breach rests on a rule of another role, not on a criterion, contract or Project Context rule. Under `FW-REV-CODE-103` I must not turn it into scope.

The breach of `AG-CW-201` is a process deviation with no Decision. It does not weigh on this verdict.

**Required action.** None for the Code writer. For the harness: put the departure in the `G-RELEASE` Request, so that the owner accepts it with a `deviation` Decision or not. The proposed rule change is in the Handoff, Known issues (2).

### `F-CODE-04`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | commit `f483dbe` (message and content); plan: `items/BG-001/diagnosis.md:218`, `items/BG-001/change-INC-01.md:50` |
| Related criterion | none (`AG-CW-005`, `AG-CW-008`) |
| Status | `open` (no action required) |

**Description.** note: The commit story of the Fix increment and of `ART-CHANGE` was not followed when the change set was committed. Both planned a PRD commit, then a separate script and Project Context commit whose message says the check fails on `a426821`, then the item records. `f483dbe` holds all of them in one commit, and its message does not say the check failed on the defect revision (`AG-CW-005` asks for that statement in the commit that adds the test). The harness made the commit, not the Code writer. The evidence of the failing run is fully recorded in `ART-TEST` and in [evidence/inc-01-regression-test.txt](evidence/inc-01-regression-test.txt) section 1, and I reproduced it in this session. The claim commit `b928835` does follow the plan: its diff equals [evidence/inc-01-claim-revision.patch](evidence/inc-01-claim-revision.patch) byte for byte (`git diff dfce193 b928835 | diff - ...patch`: no difference).

**Required action.** None: rewriting the history of the change line is not warranted for this. For the harness: follow the stated commit story in later runs, or record why not.

### `F-CODE-05`

| Field | Value |
|---|---|
| Severity | `note` |
| Location | `PROJECT-CONTEXT.md:27` (the suite command) |
| Related criterion | none (`D-03` (c)) |
| Status | `open` (no action required) |

**Description.** note: The suite command `for c in checks/*.sh; do sh "$c" || exit 1; done` is right in a script or CI step. But someone who pastes it into an interactive shell has that shell closed when a check fails, because `exit` ends the shell that runs the loop. The Project Context presents it as the command to "run ... from the repository root", and QA and the owner will run it by hand. The wording is `D-03` (c) verbatim, so it is the owner's to change.

**Required action.** None for the Code writer. Optional, for the owner at `G-RELEASE`: wrap it in a subshell, `( for c in checks/*.sh; do sh "$c" || exit 1; done )`, which has the same exit status and leaves the caller's shell open.

## Kind section: `code`

| Line | Result | Proof |
|---|---|---|
| Scope conformance | **yes** | Entries (a), (b), (c) of the Fix increment are each implemented by the diff, and the diff contains nothing else (`BW-PROG-102` paragraph above). Scope entry (b) checked clause by clause against the script: optional revision via `git show <rev>:docs/prd.md` (lines 23-27), working tree otherwise (28-34), exit 1 with first line `FAIL (i)` (52-59), check of the `M0` row (61-69), exit 2 when a row is missing or not unique, or the input cannot be read (24-27, 29-32, 37-48), exit 0 otherwise (71). Size: `F-CODE-03` |
| Conformance to the `ART-RFC` contract | **yes**: no `ART-RFC` exists for this class S bug (`D-02`). Checked instead against the Fix approach and `D-03`: the PRD cell is the proposed wording character for character; ID and Implements column unchanged; `M0` row untouched (`git diff dfce193 dfe5d4d -- docs/prd.md`: one line); the suite command in `PROJECT-CONTEXT.md:27` is the `D-03` (c) command (`grep -c` of the exact string: 1) | `docs/prd.md:241`; [diagnosis.md](diagnosis.md) Fix approach; `D-03` |
| Conformance to Project Context rules | **yes**: the Project Context at the base `dfce193` (read as stored, `AG-CR-103`) holds no rule on Markdown, shell or commit conventions that the change could break. The change to the Project Context itself was reviewed as a change: it implements `D-03` (c) and (d), says it takes effect at `G-RELEASE`, and replaces the "Not yet provided" row. Wording: `F-CODE-02`, `F-CODE-05` | `git show dfce193:PROJECT-CONTEXT.md`; `PROJECT-CONTEXT.md:22-30` |
| Test adequacy (each behaviour added or changed has a test that fails when the behaviour is removed) | **yes**. Behaviour (2), the `PRD-LRN-03` text: with the fix removed (the row reverted to its `a426821` text in a scratch copy of the head), check (i) fails, exit 1, `FAIL (i)` (`AG-CR-005`). Behaviour (1), the standing check: check (iii) fails when `BG-001` is removed from the `M0` row, and when "kept as the first reference items" is removed (exit 1, `FAIL (iii)`). The exit-2 paths give exit 2 with their messages: row missing, row duplicated, no `docs/prd.md`, unknown revision `deadbeef`. Defect revision `a426821`: exit 1, `FAIL (i)`; head `dfe5d4d`: exit 0 (`BW-REG-001`, `BW-REG-002`). The test is in the suite as `D-03` defines it (`BW-REG-003`, effective at `G-RELEASE`), and was seen to fail before the fix ([evidence/inc-01-regression-test.txt](evidence/inc-01-regression-test.txt) section 1, `BW-REG-005`). Coverage of rewordings: `F-CODE-01`. The exit-2 paths are listed under "Behaviours not automatically testable" (`test-INC-01.md:61`): they are testable, only not automated in the suite, which is acceptable for a test's own error paths | scratch-copy mutation runs of this session (commands and outputs summarised here; the copy was removed, `AG-CR-102`) |
| Documentation | **yes**: the Project Context entry documents the suite and the first check (`FW-PROG-IMPL-006`); the PRD row is the fix itself; the PRD has no change log to update (its Status cell gives the draft and date only). The script has a usage and exit-status header that matches its behaviour (lines 2-17, checked against the code) | `PROJECT-CONTEXT.md:22-30`; `checks/prd-evaluation-set.sh:1-17` |
| Design conformance (user-facing increments) | **yes**: not applicable, the increment is not user-facing (Fix increment labels; [change-INC-01.md](change-INC-01.md) "User-facing increment: no") | [diagnosis.md](diagnosis.md) Fix increment |

**Claims of `ART-CHANGE` and `ART-TEST` checked against the diff** (`AG-CR-001`):

- **Matched:** the blob IDs; the one-line PRD diff; the script line counts (71: 20 comment lines including the shebang, 9 blank, 42 code); the Project Context counts (10 added, 1 removed); both runs of `BW-REG-002`; the suite result; the claim patch.
- **Inaccurate in wording only:** "using only `sh`, `git` and `grep`" (`F-CODE-02`); "check (i) ... covers `SC-F-01` checklist item (i)" (`F-CODE-01`); the Tests cell of `SC-F-03` says check (i) "reads the Requirement cell", while it matches the whole row line. No effect on the result, since the ID and Implements cells contain no verb phrase the pattern matches.
- **Not verified:** the `dash` and `bash --posix` runs and the `shellcheck` output (section 10 and 11 of the evidence file; not re-run, the tools were not checked in this session); procedure P output of `DW-3` (QA runs it in `FW-REV-QA`).

**Reviewed with no finding:** the `row()` helper (lines 36-45). Zero matches gives a count of 0 through `grep -c .` on the single empty line. `exit 2` inside the command substitution is propagated by `|| exit 2` (lines 47-48). Patterns beginning `^\|` are a literal pipe in ERE. `set -u` with `${1-}` is safe when no argument is given. Reading a revision with `git show "$rev:docs/prd.md"` is independent of the working directory inside the repository; the working-tree mode needs the repository root and says so. The header comment numbers the checks as the diagnosis checklist does ("(i)", "(iii)"). That is a pointer to an item record, but it carries no ID, and `DW-1` requires the `FAIL (i)` label, so it is not a finding under `AG-CW-010`. File mode `100644` with a shebang: consistent with the documented invocation `sh checks/...`.

## Assessment

Optional for class S (`AG-CR-008` asks it for M and L). Given as a reading aid; not a finding.

- **Goal:** `PRD-LRN-03` now agrees with §7.1 `M0` (`FT-001` and `BG-001` first, then the `M5` pilots), and a first standing check guards that sentence.
- **Risk: low.** Documentation and a read-only shell script, no deployable component. The worst case is a check that misses a reworded regression (`F-CODE-01`) or fails on an exotic `sh`. It is undone by reverting the commits.
- **Dependencies not in place:** the Project Context entry takes effect only at `G-RELEASE` (`D-03` (d)), and with it `BW-REG-003`; `PA-2` to `PA-4` are still provisional; the trunk has moved to `b5f9620` (records of `FT-001` only).
- **Where a human should look first:** `docs/prd.md:241`, the wording (`PA-3`); `PROJECT-CONTEXT.md:22-30`, the first check-suite rule, for `F-CODE-02` and `F-CODE-05`; `F-CODE-03`, the size departure, for a `deviation` Decision.
- **Confidence in the verdict: high.** Every critical hunk was read in full and exercised by mutation. It would be higher with the script run on a Linux `dash` or busybox `sh` (not available here, as for the Code writer).

## Verdict

**`pass`** for revision `dfe5d4d` (and, since every system file is identical, for the change set of `f483dbe`).

`FW-REV-CODE-002` checked: no `blocker` or `major` finding, of this or an earlier round (none), has status `open`. There is no `minor` finding. Every line of the `code` section is "yes". The five `note` findings require no action. Under `AG-CR-101` this verdict is one input to integration, not an approval of it.
