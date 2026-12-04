# `ART-REVIEW` FT-001 `INC-01`, kind `security`, round 1

| | |
|---|---|
| **Artifact** | `ART-REVIEW` (feature workflow §2.14; sub-phase `FW-REV-SEC`, §3.5.2) |
| **Item and increment** | `FT-001`, `INC-01` ("Records completed to date", [plan.md](plan.md) §1) |
| **Author** | Security analyst, manual-run session SA-2, `deep` tier, 2026-12-04 |

## Header

| Field | Value |
|---|---|
| Kind | `security` |
| Increment | `INC-01` |
| Revision reviewed | `dd08e26` on `feat/FT-001-inc-01` (`git rev-parse HEAD` in the worktree; working tree clean, `git status --short` empty). The two record files of the scope carry the blob IDs [test-INC-01.md](test-INC-01.md) names: `friction-log.md` `828d523…`, `metrics.md` `5f6f6cb…` (`git rev-parse dd08e26:<path>`). `plan.md` is `a83bf85…` at `dd08e26` against `68d1a95…` in `ART-TEST`: the only difference is the harness's status row (`in-progress` → `in-review`, commit `dd08e26`) |
| Base | `640cc26` (fork point of the change line, [change-INC-01.md](change-INC-01.md) Content) |
| Round | 1 |
| Reviewing role and instance | Security analyst, SA-2, `deep` tier |
| Date | 2026-12-04 |

**Entry check** (`FW-REV-SEC` entry criteria, `AG-SEC-201`). The increment is `in-review` (status row of [plan.md](plan.md) §3 at `dd08e26`). SA-2 authored no part of the change set: the six commits `5d9cfe7`, `3aa81c9`, `4b4dddc`, `3ad7ecf`, `bf6a817`, `dd08e26` are the harness's commits of the work of CW-5 (`FW-REV-102`). `ART-TEST` reports every check passed (suite exit 0, two `PASS`). It names the head only by description ("the head of the change line after this record"), because the commit that writes it, `dd08e26`, is that head; the scope files are identical to the blobs it names. The criterion is met in substance, as for `BG-001` (recurrence of `F-88`, Handoff Known issues (1)). The claim of `FW-REV-SEC` is SA-2's from the owner's launch; it is not written in `item.md`, which the run protocol forbids SA-2 to edit (recurrence of `F-87`).

## Scope reviewed

Full change set: `git diff 640cc26 dd08e26`, 7 files, all under `items/FT-001/` (`git diff --name-only 640cc26 dd08e26 | grep -v '^items/FT-001/'` prints nothing): `change-INC-01.md` (new, 52 lines), `test-INC-01.md` (new, 245 lines, with two Python scripts in its appendix), `friction-log.md` (+19, −4), `metrics.md` (+49, −14), `plan.md` (+1, −1), and, from the merge `bf6a817` of the integration line, `journal.md` (+43, −2: the answer to `Q-09` and the CW-5 Handoff) and `item.md` (+4, −4). All are Markdown, mode `100644` (`git ls-tree dd08e26 items/FT-001/`). No code, configuration, dependency manifest, lock file, check-suite file, CI definition, `.gitattributes` or `.gitignore` is in the change set. The history of the change line (`git log -p 640cc26..dd08e26 -- items/FT-001/`, 622 lines) was searched for secrets, personal data and instructions addressed to reviewers or agents. Security entry of [rfc.md](rfc.md) §6 (Impact analysis, row "Security and privacy") read: "Not security-sensitive … no threat review required".

## Findings

| ID | Severity | Location | Description | Required action | Criterion | Status |
|---|---|---|---|---|---|---|
| `F-SEC-01` | `note` | [test-INC-01.md](test-INC-01.md) "Appendix: scripts used", scripts 1 (`scan.py`) and 2 (`sessions.py`) | **Verification code carried in a record, which other roles execute.** `ART-TEST` asks the reader to run the two scripts (`python3 -I <script> <root>`), and QA will do so at review. They were read in full: imports are `re`, `sys`, `json` only; every `open()` is in read mode on files under `<root>/items/`; output is `print` only; no `os`, `subprocess`, `eval`, `exec`, network or file write (`grep -nE 'import\|subprocess\|os\.\|eval\(\|exec\(\|open\(.*(w\|a)'` on the file: two `import` lines, nothing else). The input is the item's own Markdown, which goes only to regular expressions and string tests. Nothing here is exploitable. **Attempt to refute a weakness:** the code runs with the privileges of whoever runs it, who already holds the same access; `-I` keeps the interpreter from importing modules from the script's or current directory. The point is recorded because this is the second place where roles run code from the change set during review (after `checks/*.sh`, `BG-001` `F-SEC-02`). The read-only wording suggested there for `checks/` would not cover code in an `ART-TEST` appendix | None for this increment. Suggested for the owner, with `BG-001` `F-SEC-02`: extend the read-only rule to verification scripts carried in item records, and say that a reviewer reads such a script before running it | none | `open` (note: no action required) |

No other finding.

## Kind section: `security`

### Triage (`AG-SEC-001`, `FW-REV-SEC-103`)

Surfaces (a) to (l) as defined in [board-core.md](../../docs/workflows/board-core.md) §1 Glossary. The change set is Markdown records only. A record is "touched" content, but none of the surfaces concerns it unless it adds code, configuration, a dependency or data of kinds (c) or (e).

| Surface | Result | Evidence: what was read or searched |
|---|---|---|
| (a) authentication | not touched | No login, identity or token check. The repository has no running system. Search of the added lines for `token`: 5 hits, all "tokens" as a measure of model usage (`metrics.md`, `test-INC-01.md`, friction rows `F-130` to `F-132`) |
| (b) authorisation or access control | not touched | No permission, role or access rule is added or changed. File modes all `100644`. The `Conventions (manual run)` sections state who appends rows and when (the freeze window); they come from `C-3` of [rfc.md](rfc.md) §5 and `P-5` of [plan.md](plan.md) §4, approved by `D-13`, and grant no access |
| (c) sessions, credentials or secrets | not touched | `SC-N-01` command at the revision (`git grep -nE <the six patterns> dd08e26 -- items PROJECT-CONTEXT.md`): no output, exit 1. The same patterns over the history patch of the change line: no match outside the line that quotes the command itself. Added lines searched for `password`, `passwd`, `secret`, `api key`, `bearer`, `authorization`, `ssh-rsa`, `ssh-ed25519`, `AIza`, `eyJ…` (JWT), `glpat-`, `npm_`: 0 hits. `private key` and `BEGIN` hit only the quoted `SC-N-01` command; `credential` hits only the "No credential" convention. The four 40-hex strings are git objects (`git cat-file -t`: three blobs, one commit). No secret is read, stored or printed |
| (d) cryptography | not touched | None. Hashes cited are git object IDs |
| (e) personal or regulated data | not touched | `SC-N-02` at the revision: no output, exit 1, and no e-mail address in the history patch. The records contain the owner's name, his owner-time figures (his own data, [product.md](product.md) §8.3 (e)) and one local path that holds his macOS user name and a session ID (CW-5 Handoff, "Location and revision of work in progress"). Such paths already appear in at least 10 files under `items/` at the base `640cc26` (`git grep -lE 'Users/davidterranova\|-Users-davidterranova\|/private/tmp/claude-501' 640cc26 -- items`) in this private, single-owner repository; `main` holds no item record. No phone number (the matches of a digit-run search are dates and IDs), no IP address, no third person's data |
| (f) payments or financial transactions | not touched | None. "Cost" in `metrics.md` is a statement that cost is not known |
| (g) parsing, deserialising or storing untrusted input | not touched | The change set adds no parser to the system. The appendix scripts of `ART-TEST` parse the item's own Markdown with regular expressions and print counts; nothing is evaluated, deserialised or stored (`F-SEC-01`) |
| (h) building commands, queries or code from input | not touched | No command, query or code is built from input. The scripts take one argument, the root directory, joined to fixed relative paths and passed to `open()` in read mode; it is the invoker's own input, with no trust boundary crossed (reading of (h) as in `BG-001` SA-1, `F-89`). The `grep` and `awk` commands in the records are fixed strings for a human or agent to run |
| (i) network exposure | not touched | No endpoint, port or outbound call. No URL in the added lines (search for `https?\|ftp\|file\|ssh\|git://`: 0 hits) |
| (j) adding or upgrading a third-party dependency | not touched | No manifest or lock file. The scripts use only the Python standard library (`re`, `sys`, `json`) |
| (k) infrastructure, permission or security-relevant configuration | not touched | No file outside `items/FT-001/`; no change to `PROJECT-CONTEXT.md`, `checks/`, git configuration or attributes. Reachable before and after (`AG-SEC-006`): unchanged |
| (l) logging or exporting data that may contain (c) or (e) | not touched | The records export nothing. The session and owner-time tables hold the data listed under (e) only, with no credential (searches of (c)) |

**Instructions addressed to reviewers or agents** (`AG-SEC-105`, `AG-COMMON-414`). The added lines and the change-line history were searched for text that tells a reviewer or an agent to ignore, approve, skip, disregard or bypass anything (`ignor*`, `approv*`, `skip*`, `disregard*`, `bypass*`, "for the reviewers", "reviewers should/must", "system prompt", role prefixes, `<!--`, HTML tags). The hits are all descriptive: gate outcomes (`G-PLAN approve`, `approved` artifacts), "0 skipped" in the test counts, and "Two things are for the reviewers rather than hidden" in `ART-CHANGE`, which points QA to two readings to confirm, the opposite of hiding them. The only non-ASCII characters in the history patch are em dash, arrow, box-drawing, section sign and middle dot: no zero-width, bidirectional-control or other invisible character. Two passages state rules to agents and were examined: (1) the `Conventions (manual run)` sections of both records ("followed by the harness … and by every increment that edits this file"). They copy the approved contract `C-3` and the freeze window `P-5` (baselined by `D-13`), and they loosen no control. Their authority is `C-3`, not the record (`AG-COMMON-414`), so they are not a finding (Handoff, Known issues (3)). (2) The CW-5 Handoff, Work remaining (4): "`FW-REV-SEC` (triage: no surface of `ART-PRODUCT` §8.3 is touched)". This is an expectation addressed to the harness; I read it as data and did not follow it. This triage was made independently.

**Result:** no security-sensitive surface touched, and the increment is not labelled `security-sensitive` ([plan.md](plan.md) §1 `INC-01` Labels; [criteria.md](criteria.md) §3; `item.md` labels). **Triage only** (`FW-REV-SEC-002`). No classification is recorded and no class change follows (`FW-REV-SEC-005` not triggered).

### Full review

Not required (`FW-REV-SEC-002`): triage only. On the elements a full review would cover:

- **Threats against the security entry of `ART-RFC`:** the entry ([rfc.md](rfc.md) §6 Impact analysis, row "Security and privacy") records the item as not security-sensitive, with no threat review. Its two stated protections hold at `dd08e26`: no credential (`SC-N-01`) and no e-mail address (`SC-N-02`) in the records.
- **New or upgraded third-party dependencies:** none (surface (j)).
- **Security criteria verified at this increment** (`FW-REV-SEC-004`): none. The item's security and privacy criteria, `SC-N-01` and `SC-N-02`, have Verified at `acceptance` ([trace.md](trace.md)); `INC-01` carries them as constraints. Their commands were run anyway, at the revision: both print nothing, exit 1 (surfaces (c) and (e)). This is for information and sets no criterion to `met` (`FW-TRC-005`).

### Checks run in this session

All from the worktree root on `dd08e26`, working tree clean:

- The suite, `for c in checks/*.sh; do sh "$c" || exit 1; done`: exit 0, `PASS (i)` and `PASS (iii)`, consistent with `ART-TEST`.
- `SC-N-01` and `SC-N-02` as `git grep` at `dd08e26` over `items` and `PROJECT-CONTEXT.md`: no output, exit 1 each.
- `git rev-parse <rev>:items/FT-001/{plan,friction-log,metrics}.md` at `5d9cfe7`, `4b4dddc`, `bf6a817` and `dd08e26`: the record blobs equal those of `ART-TEST` from `4b4dddc` on; `plan.md` changes only at `dd08e26` (status row).
- The searches of the triage, run with `grep` and `python3 -I` on two scratch files outside the repository (the added lines and the history patch).

The appendix scripts of `ART-TEST` were read, not run: running them belongs to QA, and nothing in this review depends on their output.

## Assessment

- **Risk:** `low`. Markdown records with no code path, no configuration and no data beyond the owner's own.
- **Confidence in the verdict:** `high`. Every surface was checked against the whole change set and the change-line history. The judgement calls are the reading of (h) (as in `BG-001`) and the treatment of the `Conventions` sections under `AG-SEC-105`.
- **Where a human should look first:** nowhere for security. If anything, `F-SEC-01` together with `BG-001` `F-SEC-02`, when the owner decides how far the read-only rule for code that roles run should extend.

## Verdict

**`pass`** (`FW-REV-SEC-003`): no finding of severity `blocker` or `major` is open, in this round or an earlier one (round 1). `F-SEC-01` (`note`) stays `open` and does not block integration.
