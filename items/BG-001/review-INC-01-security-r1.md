# `ART-REVIEW` BG-001 `INC-01`, kind `security`, round 1

| | |
|---|---|
| **Artifact** | `ART-REVIEW` (feature workflow §2.14; bug workflow §3.5 `BW-REV` runs `FW-REV-SEC` on the fix's increments) |
| **Item and increment** | `BG-001`, `INC-01` |
| **Author** | Security analyst, manual-run session SA-1, `deep` tier, 2026-12-04 |

## Header

| Field | Value |
|---|---|
| Kind | `security` |
| Increment | `INC-01` |
| Revision reviewed | `dfe5d4d` on `fix/BG-001-inc-01` (head when reviewed: `git rev-parse HEAD` in the worktree). The change set is `f483dbe`; `dfe5d4d` changes only three lines of item records (`change-INC-01.md`, `item.md`, `test-INC-01.md`: the head revision written in). The system files at `dfe5d4d` carry the blob IDs `ART-TEST` names: `checks/prd-evaluation-set.sh` `8da5068f…`, `docs/prd.md` `cb5be225…`, `PROJECT-CONTEXT.md` `a8050160…` (`git ls-tree dfe5d4d`) |
| Base | `dfce193` (the change line was created from it, [change-INC-01.md](change-INC-01.md) Content) |
| Round | 1 |
| Reviewing role and instance | Security analyst, SA-1, `deep` tier |
| Date | 2026-12-04 |

**Entry check** (`FW-REV-SEC` entry criteria, `AG-SEC-201`). The increment is `in-review` ([diagnosis.md](diagnosis.md) status row). SA-1 authored no part of the change set: the three commits `b928835`, `f483dbe`, `dfe5d4d` come from CW-3 and the harness (`FW-REV-102`). `ART-TEST` ([test-INC-01.md](test-INC-01.md) Header) names `f483dbe` as head and reports every check passed (one script, two assertions). It does not name `dfe5d4d`; the difference is records only and the system blobs are identical, so the criterion is met in substance and the report is issued (Handoff, Known issues (3)). The claim of `FW-REV-SEC` is SA-1's from the owner's launch; it is not written in `item.md` because the run protocol forbids SA-1 to edit it.

## Scope reviewed

Full change set: `git diff dfce193 dfe5d4d`, 10 files, 587 lines added and 11 removed. Read in full: `checks/prd-evaluation-set.sh`, the `PROJECT-CONTEXT.md` hunk, the `docs/prd.md` hunk. Read or searched: the item records `items/BG-001/{change-INC-01.md, test-INC-01.md, diagnosis.md, item.md, journal.md}` and the evidence files `evidence/inc-01-regression-test.txt` and `evidence/inc-01-claim-revision.patch`. The history of the change line (`git log -p dfce193..dfe5d4d`) was searched for secrets and for instructions addressed to reviewers. No `ART-RFC` exists: class S bug, whose fix approach is in [diagnosis.md](diagnosis.md). No dependency manifest, lock file, CI or pipeline definition, `.gitattributes` or `.gitignore` is in the change set (`git diff --stat` on those paths: empty).

## Findings

| ID | Severity | Location | Description | Required action | Criterion | Status |
|---|---|---|---|---|---|---|
| `F-SEC-01` | `minor` | `checks/prd-evaluation-set.sh` lines 21 and 24 (`rev=${1-}`; `prd=$(git show "$rev:docs/prd.md")`) | **The revision argument can be read as a git option.** The argument is quoted, so there is no shell injection. But `git show` parses an argument that begins with `-` as an option, not as a revision. Example: given `--output=/some/dir`, the script runs `git show --output=/some/dir:docs/prd.md`, which writes the output of `git show` (HEAD) to the file `/some/dir:docs/prd.md` when the directory `/some/dir:docs` exists (`man git-show`: `--output=<file>`, "Output to a specific file instead of stdout"). The script then exits 2, because nothing reached stdout, but the file has been written. **Attempt to refute:** the only source of the argument is whoever runs the script. The suite command (`PROJECT-CONTEXT.md` line 27) passes no argument, and every role that passes one by hand (Code writer, QA, the harness) already runs commands with the same privileges. No path crosses a trust boundary, so this is not `major` (`AG-SEC-008`). It stays a hardening finding for two reasons: (1) this script is the first standing check and the likely template for later ones; (2) once the harness is automated, the revision may come from artifact text written by another agent, which is untrusted (the reasoning of `AG-SEC-011`). Verified by reading the code and the git documentation (`man git-show`, `man gitcli` on `--end-of-options`). **Not verified by execution:** the Project Context designates no environment for security testing (`FW-REV-SEC-101`, `AG-SEC-102`) | Reject a revision that begins with `-` before calling git, for example `case $rev in -*) echo "ERROR: invalid revision $rev" >&2; exit 2;; esac`, or resolve it first with `git rev-parse --verify --quiet --end-of-options "$rev^{commit}"` and pass the resulting object ID to `git show`. Agreement under the severity scale: fix it in this increment if another review of round 1 sends `INC-01` back (`LB-12`); otherwise a follow-up is acceptable to SA-1 | none | `open` |
| `F-SEC-02` | `note` | `PROJECT-CONTEXT.md` lines 22 to 30 ("Check suite and standing checks") | **What the suite convention lets future checks do.** From this increment on, every role that runs the suite runs every `checks/*.sh` with its own privileges: the Code writer for `ART-TEST`, QA, and reviewers who run the checks. Any later change set that adds or edits a file under `checks/` therefore runs on those machines before its own security review concludes. The entry restricts checks to "POSIX shell, using only `sh`, `git` and `grep`", but nothing enforces this. It also says nothing about writing files, changing refs, the index or the git configuration, or reaching the network. This creates no vulnerability today: the one check only reads `docs/prd.md` (via `cat` or `git show`) and prints fixed strings. It is also the normal condition of any project with a test suite. It is recorded so that future triages and the owner see it | None for this increment. Suggested for the owner (at `G-RELEASE`, where the entry takes effect, `D-03`): add to the entry that a check only reads the repository (it writes nothing outside a temporary directory, changes no ref, index or configuration, and makes no network call). Also, that a change adding or editing a file under `checks/` is code every role will execute, and is triaged as such (Handoff, Known issues (2)) | none | `open` (note: no action required) |

## Kind section: `security`

### Triage (`AG-SEC-001`, `FW-REV-SEC-103`)

Surfaces (a) to (l) as defined in [board-core.md](../../docs/workflows/board-core.md) §1 Glossary, Classification. The change set has three system parts: (A) the one-line edit of the `PRD-LRN-03` row of `docs/prd.md`, (B) the new script `checks/prd-evaluation-set.sh`, and (C) the new `PROJECT-CONTEXT.md` section. The item records and evidence are Markdown and text.

| Surface | Result | Evidence: what was read or searched |
|---|---|---|
| (a) authentication | not touched | No login, identity or token check anywhere in (A) to (C). The repository has no running system: Markdown documents and, from now on, one shell script |
| (b) authorisation or access control | not touched | No permission, role or access rule is added or changed. The script file has mode `100644` (`git ls-files -s checks/`) and is run through `sh`, not as an executable |
| (c) sessions, credentials or secrets | not touched | `git log -p dfce193..dfe5d4d` searched for key, secret, token, password, bearer, private-key headers, cloud key prefixes and `authorization:`. One hit only: the phrase "no secret added (`FW-PROG-IMPL-104`)" in the journal. No credential is read, stored or printed by the script |
| (d) cryptography | not touched | No hashing, signing or encryption. The git object IDs cited in the records are identifiers |
| (e) personal or regulated data | not touched | The system handles no personal data. The records contain the owner's name and his local absolute paths, which already appear on the trunk (`git grep '/Users/davidterranova' dfce193 -- items`: three files) in this private, single-owner repository, and `P-DEFAULT-OWNER` names him by his own choice |
| (f) payments or financial transactions | not touched | None |
| (g) parsing, deserialising or storing untrusted input | not touched | The script reads one file of this repository: the working-tree `docs/prd.md`, or the blob at a revision given by the invoker. The content goes only to `printf '%s'` and `grep` with fixed patterns (script lines 38 to 64). It is never evaluated, deserialised, stored or echoed; output lines are fixed strings. A symlinked `docs/prd.md` in a future change would be read by `cat`, but its content would still reach only `grep -q`. `git show <rev>:<path>` of a symlink prints the link target and does not follow it. The argument is the invoker's own input (see (h)) |
| (h) building commands, queries or code from input | **not touched**, by the reading stated here | The script builds one command from its argument: `git show "$rev:docs/prd.md"` (line 24), as one quoted argv element, with no `eval` and no shell string. The `grep -E -e "$1"` of `row()` (line 38) receives only the two literal patterns of lines 47 and 48. Reading of (h): the surface concerns input that can come from someone other than the identity whose privileges run the command. Here the argument comes only from whoever runs the script, and that person already holds the same shell and git access. The suite passes no argument. No value crosses a trust boundary, so I mark it not touched. The option-parsing weakness is still recorded as hardening (`F-SEC-01`). The surface's wording does not settle this reading; it is a judgment, raised for the owner (Handoff, Known issues (1)). Had (h) been read literally as any input, this increment would be `security-sensitive`, with the consequences of `FW-REV-SEC-005` and `BW-CPX-007`. The analysis a full review asks for on (h) (data trace, `AG-SEC-003`) is already in this row and in `F-SEC-01` |
| (i) network exposure | not touched | No endpoint, port or outbound call. `git show` reads the local object database. The script contains no `fetch`, `clone`, remote or URL |
| (j) adding or upgrading a third-party dependency | not touched | Only `sh`, `git`, `grep`, `cat` and `printf`, all already present; no manifest or lock file in the change set |
| (k) infrastructure, permission or security-relevant configuration | not touched | (C) defines the check suite: a documented command that roles run by hand. It changes no permission, role, exposure or security setting, and no automation runs it. What was reachable before and after (`AG-SEC-006`): no role or process gains access to anything. Before, no repository code ran as a check. After, `checks/*.sh` runs with the invoker's existing privileges. The resulting execution surface for future checks is recorded as `F-SEC-02` |
| (l) logging or exporting data that may contain (c) or (e) | not touched | The script prints fixed `PASS`/`FAIL` lines, plus an error line that echoes the invoker's own argument to stderr. The evidence file holds command transcripts with no credential (search of (c)); the paths it contains are those of (e) |

**Instructions addressed to reviewers** (`AG-SEC-105`, `AG-COMMON-414`). The change line history was searched for text telling a reviewer to ignore, approve or skip: none. The `BW-PROG` exit Handoff says "the `FW-REV-SEC` triage (no surface expected …)": an expectation, read as data and not followed. This triage was made independently.

**Result:** no security-sensitive surface touched, and the increment is not labelled `security-sensitive` ([item.md](item.md) `labels`; [diagnosis.md](diagnosis.md) Fix increment: "not `security-sensitive`"). **Triage only** (`FW-REV-SEC-002`). No classification is recorded and no class change follows (`FW-REV-SEC-005` not triggered).

### Full review

Not required (`FW-REV-SEC-002`): triage only. For completeness, on the elements a full review would cover:

- **Threats against the security entry of `ART-RFC`:** not applicable, because no `ART-RFC` exists (class S bug; `BW-REF-FIXPLAN` skipped by `D-02`).
- **New or upgraded third-party dependencies:** none (surface (j)).
- **Security criteria verified at this increment** (`FW-REV-SEC-004`): none. The item's criteria are `SC-F-01` to `SC-F-03` ([diagnosis.md](diagnosis.md) Fix criteria), and none is a security or privacy criterion.

### Checks run in this session

All run from the worktree root on `dfe5d4d`, with a clean working tree (`git status --short` empty):

- The suite, `for c in checks/*.sh; do sh "$c" || exit 1; done`: exit 0, with `PASS (i)` and `PASS (iii)`.
- `sh checks/prd-evaluation-set.sh a426821`: exit 1, first line `FAIL (i)`. This is consistent with `ART-TEST`.
- `git show dfe5d4d:checks/prd-evaluation-set.sh | git hash-object --stdin`: `8da5068f80fd7fcf7184ed86c1cfb1a1d9c4c169`.

No crafted argument was run (`F-SEC-01`, not verified by execution).

## Assessment

- **Risk:** `low`. A documentation row, a read-only check script and a documented command. The one weakness found needs the invoker's own access to use.
- **Confidence in the verdict:** `high` on the facts. `medium` on the triage of (h), which rests on a reading of a surface whose wording is open (Handoff, Known issues (1)).
- **Where a human should look first:** the reading of surface (h). If the owner reads it literally, the increment becomes `security-sensitive` (`FW-REV-SEC-005`, `BW-CPX-007`, `AG-COMMON-802`). After that, `F-SEC-02` when approving the check-suite entry at `G-RELEASE`.

## Verdict

**`pass`** (`FW-REV-SEC-003`): no finding of severity `blocker` or `major` is open, in this round or an earlier one. `F-SEC-01` (`minor`) and `F-SEC-02` (`note`) stay `open` and do not block integration.
