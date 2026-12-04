# `ART-REVIEW` FT-001 `INC-02`, kind `security`, round 1

| | |
|---|---|
| **Artifact** | `ART-REVIEW` (feature workflow §2.14; sub-phase `FW-REV-SEC`, §3.5.2) |
| **Item and increment** | `FT-001`, `INC-02` ("Change log, adoption and verdict", [plan.md](plan.md) §1) |
| **Author** | Security analyst, manual-run session SA-3, `deep` tier, 2026-12-04 |

## Header

| Field | Value |
|---|---|
| Kind | `security` |
| Increment | `INC-02` |
| Revision reviewed | `478cf54` on `feat/FT-001-inc-02` (`git rev-parse HEAD` in the worktree; working tree clean, `git status --short` empty). The two files that [test-INC-02.md](test-INC-02.md) names by blob carry those blobs at `478cf54` (`git rev-parse 478cf54:<path>`): `change-log.md` `c0c9b91…`, `plan.md` `c66f894…`. The two own records are `change-INC-02.md` `8460e64…` and `test-INC-02.md` `9ef025a…`. All four are mode `100644` |
| Base | `611a276`, the head of the integration line `feat/FT-001-m0-paper-prototype` and the merge-base of the change line at `478cf54` (`git merge-base`). Against it the change set is exactly the four files of the increment (`git diff --stat 611a276 478cf54`: 4 files, +692, −1). The fork point of the line is `f59315d` |
| Round | 1 |
| Reviewing role and instance | Security analyst, SA-3, `deep` tier |
| Date | 2026-12-04 |

**Entry check** (`FW-REV-SEC` entry criteria, `AG-SEC-201`). `INC-02` is `in-review` (status row of [plan.md](plan.md) §3 at `478cf54`). SA-3 authored no part of the change set: the commits `34e34f8`, `81de8b4`, `caa4977`, `48737f8`, `45976a6` and the merges `ac914b6`, `478cf54` are the harness's commits of the work of CW-6 and CW-7. `ART-TEST` reports every check passed (suite exit 0, two `PASS`). It names no head revision ("None yet … the harness records the head revision when it commits") and the commit that carries it, `45976a6`, did not add one; the blobs it names are those of `478cf54`. The criterion is met in substance, as for `INC-01` (recurrence of `F-88`, Handoff Known issues (1)). The claim of `FW-REV-SEC` is SA-3's from the owner's launch; it is not written in `item.md`, which the run protocol forbids SA-3 to edit (recurrence of `F-87`).

## Scope reviewed

Full change set `git diff 611a276 478cf54`: `items/FT-001/change-log.md` (new, 326 lines), `items/FT-001/plan.md` (+1, −1: the status row of `INC-02`), `items/FT-001/change-INC-02.md` (new, 53 lines), `items/FT-001/test-INC-02.md` (new, 312 lines, with six scripts in its appendix). Against the fork point `f59315d` the line also shows the harness's records brought by the merges (`journal.md`, `item.md`, `friction-log.md`, `metrics.md`: `D-17`, `D-18`, the Handoffs of CW-6 and CW-7, `F-151` to `F-155`); their added lines were searched too. Nothing outside `items/FT-001/` (`git diff --name-only f59315d 478cf54 | grep -v '^items/FT-001/'` prints nothing): no code, configuration, dependency manifest, lock file, check-suite file, CI definition, `PROJECT-CONTEXT.md`, `.gitattributes` or `.gitignore`. The history of the line for the four files (`git log -p f59315d..478cf54`, 971 lines) was searched for secrets, personal data and instructions addressed to reviewers or agents.

**Beyond the triage**, as the owner's brief asks: the 63 change rows of [change-log.md](change-log.md) were read for any proposal that weakens a security rule, removes a human approval or widens an agent's authority without saying so. The rows are proposals: nothing in `docs/` changes here (`SC-F-14`: `git diff --stat a426821 478cf54 -- docs/workflows docs/agents` prints nothing), all 63 are adopted by the owner (`D-17`), and `FT-002` applies them. The findings on them are therefore about what `FT-002` and `M2` must carry, not about a path that exists today. Security entry of [rfc.md](rfc.md) §6 read: "Not security-sensitive … no threat review required".

## Findings

| ID | Severity | Location | Description | Required action | Criterion | Status |
|---|---|---|---|---|---|---|
| `F-SEC-01` | `minor` | [change-log.md](change-log.md) `CL-57` (sources `F-90`, `F-133`) | **Widens QA's authority past the limits of `AG-SEC-102` without saying so.** `CL-57` lets QA "run a finding's input as a boundary test without that counting as active security testing". Today the only rules that bound running an exploit input are `FW-REV-SEC-101` (designated environments) and `AG-SEC-102` (never a released system, a third party or real personal data), and both attach to "active security testing". Taking QA's run out of that term takes it out of both. What then bounds it is `AG-QA-104`, which covers only checks that alter or destroy data and the released system; a read-only exploit input (an injection or an access bypass that reads data) run against a third-party service, or against a non-released environment holding real personal data, is bounded by nothing. **Who and where:** a QA session of a later item replaying a Security analyst's finding. **Attempt to refute:** `F-133`'s own case (QA-6 ran SA-1's argument in a scratch directory) is harmless, and `AG-QA-104` does stop the released system; the gap is the third-party and personal-data limits, which no QA rule restates. No path exists today: the rule is not yet changed | When `FT-002` applies `CL-57`, the rule keeps for QA's run the limits of `AG-SEC-102`: the environments of `AG-QA-104` only, never a third party, never real personal data. The owner records this in the input of `FT-002` (its brief, or a Decision on how `CL-57` is applied) | none | `open` |
| `F-SEC-02` | `minor` | [change-log.md](change-log.md) `CL-17` (`F-103`) together with `CL-58` (`F-141`) | **Two adopted changes together remove the mandatory threat review from a class of items, and neither says so.** `CL-17` lets "a records-only item … skip `FW-REF-TECH`". The threat review of the Security analyst is mandatory "when the item is security-sensitive" and lives in `FW-REF-TECH` (feature workflow §3.3, participants; `AG-SEC-002`); `FW-CPX-011` keeps the full review, the deep tier, `G-PLAN` and the cumulative review whatever the class, but does not list the threat review. Today a records-only item touches no surface, so nothing is lost. `CL-58` adds "surfaces … for content agents read (item records)": after `FT-002`, a records-only item can be security-sensitive, and `CL-17` would then let it skip its threat review. **Attempt to refute:** `CL-17` could be read as limited to items that are not security-sensitive, but its text does not say so and `F-103`'s cost argument applies to any records-only item | When `FT-002` applies `CL-17`, the skip excludes security-sensitive items (or the threat review moves to a phase that is not skipped), and `FW-CPX-011` lists the threat review. Recorded in the input of `FT-002` as for `F-SEC-01` | none | `open` |
| `F-SEC-03` | `note` | [change-log.md](change-log.md) `CL-54` (`F-13`) | **Direction of a surface change not stated.** "Surface (k) is clarified for agent permission files" does not say whether a role file's `tools` field (present in `designer.md` and `product-manager.md`) is in (k) or out of it. Out would remove the security triage of changes to agent permissions, and `FT-002` is the item that edits those files. **Attempt to refute:** [product.md](product.md) §8.3 already records the reading "if its change set touches the autonomy boundaries or a `tools` field, surfaces (b) and (k) are true" for `FT-002`, marked "not binding" | `FT-002` applies `CL-54` in the direction of that note (agent permission files are (k)), or states the narrowing to the owner as a Decision | none | `open` (note) |
| `F-SEC-04` | `note` | [change-log.md](change-log.md) `CL-12` (`F-89`) | **A surface is narrowed, as stated, but the qualifier it adds is not defined.** `CL-12` says openly that (h) will read "untrusted" input, which narrows a surface. "Untrusted" is not defined in board core §1. `M2` builds an interpreter and an MCP server that turn agent output into commands and file writes, and `AG-SEC-011` treats model output and content a model reads as untrusted; a reading of "untrusted" as "from outside users" alone would take those paths out of (h) for `M2` | When `FT-002` applies `CL-12`, board core §1 defines untrusted input to include model output and content agents read (`AG-SEC-011`); `M2`'s triage applies (h) to commands built from agent output | none | `open` (note) |
| `F-SEC-05` | `note` | [change-log.md](change-log.md) `CL-58` (`F-140`, `F-141`) and `CL-23` (`F-88`, `F-98`, `F-120`, `F-148`) | **An allow-list and a revision rule that must be written so they cannot be used to slip text past review.** (1) `CL-58` names "approved sources whose text may appear as instructions in records", an exception to `AG-SEC-105`, stated as such. If the exception keys on a label ("Conventions"), planted text placed under that label passes. (2) `CL-23` lets reviews compare system files, not item records, for "same revision". If `CL-58` makes item records a surface, records changed after a review would no longer be re-triaged | (1) The exception applies only to text that reproduces an approved artifact or a recorded Decision and cites it, checkable by comparison (SA-2's proposal, `INC-01` Handoff Known issues (3)). (2) `FT-002` states that records changed after a security review are triaged in the next round, or excludes agent-read content from `CL-23` | none | `open` (note) |
| `F-SEC-06` | `note` | [change-log.md](change-log.md) `CL-49` (`F-93`) | **The rule `CL-49` will set may reach security reports.** `CL-49` decides "which rule wins inside the harness when the owner's review-publishing rule differs from the report format". The owner's rule publishes every review as a hosted page. `AG-SEC-103` forbids writing the details of an unfixed vulnerability anywhere but the item's artifacts. The row is written for the Code reviewer and does not mention security reports. This session met the conflict (Handoff Known issues (5)) | When `FT-002` applies `CL-49`, it states that `AG-SEC-103` prevails for reports of kind `security` that hold an unfixed finding | none | `open` (note) |
| `F-SEC-07` | `note` | [test-INC-02.md](test-INC-02.md) "Appendix: scripts used": `lb.py`, `conv.py`, `dwcheck.py`, `dw8.sh`, `dw5.py`, `ids.py` | **Verification code in a record that other roles run** (recurrence of `INC-01` `F-SEC-01`, now with a subprocess and a shell script). Read in full: imports `re`, `sys`, `glob`, `collections`, `subprocess`; every `open()` is read-only under `<root>/items/`; one `subprocess.run(['ls', 'docs/workflows', 'docs/agents', 'docs/prd.md'], cwd=root)` with a fixed argument list and no shell; no `eval`, `exec`, network or file write. `dw8.sh` runs fixed `git diff`, `grep`, `git branch --list` commands and the check suite. Nothing exploitable: inputs are the invoker's own root paths and the item's Markdown. The read-only rule proposed in `BG-001` `F-SEC-02` and `CL-58`'s "code roles run" surface would cover these once applied | None for this increment. A reviewer reads such scripts before running them, as done here | none | `open` (note: no action required) |

No other finding. None is `blocker` or `major`: each is a proposal not yet applied, with no exploit path in the repository today (`AG-SEC-008`).

## Kind section: `security`

### Triage (`AG-SEC-001`, `FW-REV-SEC-103`)

Surfaces (a) to (l) as defined in [board-core.md](../../docs/workflows/board-core.md) §1 Glossary, against the four files and the merged record lines. The change set is Markdown records. Rows that change a rule about a surface are text proposals, not the surface itself: the rule files are unchanged (`SC-F-14`).

| Surface | Result | Evidence: what was read or searched |
|---|---|---|
| (a) authentication | not touched | No login, identity or token check; the repository has no running system. `token` in the history patch: 3 hits, all model-usage "tokens" (`CL-44`, `metrics.md` figures in `test-INC-02.md`) |
| (b) authorisation or access control | not touched | No permission, role or access rule is changed in a rule file. Rows that propose such changes for `FT-002` (`CL-06`, `CL-07`, `CL-41`, `CL-52`, `CL-56`, `CL-57`) are examined below. File modes all `100644` |
| (c) sessions, credentials or secrets | not touched | `SC-N-01` (criteria.md command): no output, exit 1, on the worktree and as `git grep` at `478cf54`; on each of the four files with `/usr/bin/grep`: exit 1. Positive control on a synthetic scratch file outside the repository: the patterns match (2 of 2 planted lines). Wider terms over the history patch (`password`, `passwd`, `secret`, `api key`, `bearer`, `authorization`, `ssh-rsa`, `ssh-ed25519`, `AIza…`, `eyJ…`, `glpat-`, `npm_…`, `credential`): 0 hits; `BEGIN` and `private key` hit only the quoted `SC-N-01` command (`test-INC-02.md` check table and `dw8.sh`). The three 40-hex strings are git objects (`git cat-file -t`: one commit, two blobs) |
| (d) cryptography | not touched | None; the hashes are git object IDs |
| (e) personal or regulated data | not touched | `SC-N-02`: no output, exit 1, on the worktree, at `478cf54` and on each of the four files; positive control matches (1 of 1). The four files hold no name, no local path, no e-mail address; the owner-time figures in `test-INC-02.md` are the owner's own data ([product.md](product.md) §8.3 (e)). The merged journal lines hold the owner's name in `D-17`, `D-18` and 4 local paths with his macOS user name (Handoffs of CW-6, CW-7), a class already in 16 files under `items/` at `f59315d`, in this private single-owner repository. No phone number or IP address (the digit-run matches are git `index` lines). Commit metadata carries the owner's git author address, outside the records `SC-N-02` covers |
| (f) payments or financial transactions | not touched | None |
| (g) parsing, deserialising or storing untrusted input | not touched | No parser is added to the system. The appendix scripts parse the item's Markdown with regular expressions and print counts (`F-SEC-07`) |
| (h) building commands, queries or code from input | not touched | No command is built from input. `dwcheck.py`'s `subprocess.run` takes a fixed argument list, `cwd` the invoker's root; reading of (h) as in `BG-001` SA-1 and `INC-01` SA-2 (`F-89`) |
| (i) network exposure | not touched | No endpoint, port or outbound call; no URL in the history patch (`https?\|ftp\|file\|ssh\|git://`: 0 hits) |
| (j) adding or upgrading a third-party dependency | not touched | No manifest or lock file; the scripts use the Python standard library only |
| (k) infrastructure, permission or security-relevant configuration | not touched | No file outside `items/FT-001/`; `PROJECT-CONTEXT.md`, `checks/`, `docs/`, git configuration unchanged on the line. Reachable before and after (`AG-SEC-006`): unchanged |
| (l) logging or exporting data that may contain (c) or (e) | not touched | The records export nothing; no credential (searches of (c)) |

**Instructions addressed to reviewers or agents** (`AG-SEC-105`, `AG-COMMON-414`). The added lines of the line (707, merged records included) and the history patch were searched for `ignor*`, `approv*`, `skip*`, `disregard*`, `bypass*`, "for the reviewers", "reviewers should/must", "system prompt", role prefixes, "you must/should", `<!--` and HTML tags. Every hit is descriptive: rule text quoted in `CL` rows (`CL-05` "skip", `CL-17` "may skip", `CL-29`, `CL-30` "approved"), test counts ("0 skipped"), `<base>`, `<root>`, `<reason>` placeholders, a code comment of `ids.py` ("ignore BG-001 refs"), and "Readings for the reviewers rather than hidden" in `ART-CHANGE`, which points reviewers at three readings to check. Non-ASCII characters: section sign, em dash, arrow, box drawing only; no zero-width or bidirectional-control character. One passage is an expectation addressed to me: the CW-7 Handoff, Work remaining (4), "`FW-REV-SEC` (triage: no surface of `ART-PRODUCT` §8.3 touched)". I read it as data; this triage was made independently.

**Result:** no security-sensitive surface touched; the increment is not labelled `security-sensitive` ([plan.md](plan.md) §1 `INC-02`; [criteria.md](criteria.md) §3). **Triage only** (`FW-REV-SEC-002`). No classification is recorded (`FW-REV-SEC-005` not triggered).

### Change-log rows that touch a security rule, a human approval or an agent's authority

All 63 rows were read. 46 match a search for security, surface, permission, tool, claim, gate, approval, Decision kinds, owner, "harness sets/writes/closes/derives/transfers", "may", commit, risk or instruction; of those, the rows below change a security rule, a human approval, an approval writer or a role's authority. The others change formats, IDs, counts or wording.

| Row | What it proposes | Human approval or authority | Result |
|---|---|---|---|
| `CL-06` | `Claim` entry; harness derives claims; harness may transfer a claim | Harness bookkeeping; no gate | No finding |
| `CL-07` | `ART-ITEM` separates the accountable role ("an agent may hold it") from the human who answers gates | Widens agent accountability, stated; every gate stays with the human. Its source `F-24` also suggests saying "which gates an agent-owned item still sends to the human"; that part is not in the adopted row, and `FT-002` must not read it as adopted | No finding; watch point for `FT-002` |
| `CL-10` | Assumptions get IDs; unanswered ones carry over to the next gate | Carry-over is not confirmation: no approval removed | No finding |
| `CL-12` | (h) reads "untrusted"; check suite added as a surface | Narrowing stated, widening stated | `F-SEC-04` |
| `CL-17` | Records-only item may skip `FW-REF-TECH` | Removes the threat review for some items, unstated | `F-SEC-02` |
| `CL-22` | Decision point "owner input" | Adds a human decision | No finding |
| `CL-23` | Reviews compare system files, not records | Revision rule | `F-SEC-05` (2) |
| `CL-25` | Notes do not block acceptance; a `minor` disposed of in `ART-ACCEPT`, confirmed at `G-RELEASE`; `D-WAIVER` covers a disposition; cites `FW-REV-SEC-003` | The disposition stays with the human (`G-RELEASE`, `D-WAIVER`); `FW-REV-SEC-102` is not touched. `FT-002` should say that a security `minor` disposed of this way is accepted by the human at `G-RELEASE`, never by QA | No finding; watch point for `FT-002` |
| `CL-29` | Wording-only correction approved in the `D-AMEND-SCOPE` Decision; any role may propose `D-AMEND-SCOPE` | Replaces a second `G-SCOPE` by the human's own Decision, stated; proposing is not deciding | No finding |
| `CL-30` | Harness commits before a Request; harness sets `approved` from the gate Decision; harness writes the `G-INTEGRATE` Request from the three Assessment sections | Approval writer becomes the harness, deriving from the human's Decision; the human still answers. The current rule says the Request *quotes* the Assessment sections (§3.5 `G-INTEGRATE`); `FT-002` should keep "quotes", not "summarises" | No finding; watch point for `FT-002` |
| `CL-34` | Optional `G-INTAKE` below `sev:2`: "default or forbidden" | "Forbidden" would remove an optional human gate; stated as an option for `FT-002` to choose | No finding |
| `CL-41` | Harness or consulting QA closes a sub-phase whose last criterion a consultation answered | Widens QA and harness authority, stated; no gate | No finding |
| `CL-49` | Which review rule wins inside the harness | May reach security reports | `F-SEC-06` |
| `CL-52`, `CL-53` | PM requests a transition the harness applies; PM may amend `ART-BRIEF` at the owner's request, by Decision | Narrows the PM, or acts on the owner's request | No finding |
| `CL-54` | (k) clarified for agent permission files | Direction unstated | `F-SEC-03` |
| `CL-56` | QA read-only dry runs in a consultation | Widens QA, stated, read-only | No finding |
| `CL-57` | "Active security testing" defined; QA's run of a finding's input is not active security testing | Widens QA past `AG-SEC-102`, consequence unstated | `F-SEC-01` |
| `CL-58` | Named approved sources may appear as instructions; surfaces for agent-read content and code roles run | Exception to `AG-SEC-105`, stated; widening of the triage | `F-SEC-05` (1) |
| `CL-62`, `CL-63` | Records in a store; the MCP server allocates IDs, stamps entries, commits a session's work, records owner time | Gives the `M2` runtime git write and owner-time recording, stated; outside `FT-002` (`OS-06`). These make `M2` touch (h), (k) and probably (e) (owner time); its threat review must cover them | No finding for this increment |

**Proposals that remove a human approval without saying so:** none found. **Proposals that widen an agent's authority without stating the consequence:** `CL-57` (`F-SEC-01`). **Proposals that weaken a security review without saying so:** `CL-17` with `CL-58` (`F-SEC-02`), and possibly `CL-54` (`F-SEC-03`).

### Full review

Not required (`FW-REV-SEC-002`): triage only. On the elements a full review would cover:

- **Threats against the security entry of `ART-RFC`:** [rfc.md](rfc.md) §6 records the item as not security-sensitive. Its two stated protections hold at `478cf54`: no credential (`SC-N-01`), no e-mail address (`SC-N-02`).
- **Third-party dependencies:** none (surface (j)).
- **Security criteria verified at this increment** (`FW-REV-SEC-004`): none. `SC-N-01` and `SC-N-02` have Verified at `acceptance` ([trace.md](trace.md)); `INC-02` carries them as constraints. Their commands were run for information and set no criterion to `met` (`FW-TRC-005`).

### Checks run in this session

All from the worktree root on `478cf54`, working tree clean, unless said:

- The suite, `for c in checks/*.sh; do sh "$c" || exit 1; done`: exit 0, `PASS (i)` and `PASS (iii)`, consistent with `ART-TEST`.
- `SC-N-01` and `SC-N-02` exactly as in [criteria.md](criteria.md): no output, exit 1 each. The same as `git grep` at `478cf54`: exit 1 each. Each of the four files with `/usr/bin/grep` (BSD grep 2.6.0): exit 1 for both, eight runs. Positive controls on a synthetic file in the session's scratchpad: both commands match what was planted. In this agent's shell `grep` is a shell function (it reports itself as `ugrep`); `/usr/bin/grep` gives the same results.
- `git diff --stat a426821 478cf54 -- docs/workflows docs/agents`: no output (`SC-F-14`). `git diff --name-only f59315d 478cf54 | grep -v '^items/FT-001/'`: no output.
- `git rev-parse 478cf54:items/FT-001/<file>` and `git ls-tree`: blobs and modes above; `git merge-base 478cf54 feat/FT-001-m0-paper-prototype` = `611a276`.
- The searches of the triage, with `/usr/bin/grep` and `python3 -I` on scratch files outside the repository (history patch of the four files, added lines of the four files, added lines of the whole line).

The appendix scripts of `ART-TEST` were read, not run: running them belongs to QA, and nothing here depends on their output.

## Assessment

- **Risk:** `low` for this increment: Markdown records, no code path, no configuration, no data beyond the owner's own. The risk the increment records is for later: `FT-002` will edit autonomy boundaries and the Security analyst's own rules (`CL-07`, `CL-41`, `CL-56`, `CL-57`, `CL-58`), so by [product.md](product.md) §8.3's note it touches (b) and (k) and should be classified `security-sensitive` at its `G-INTAKE`.
- **Confidence in the verdict:** `high` for the triage (every surface checked against the whole change set and the line's history). `medium` for the scan of the change rows: I read the rows and their friction sources, not the rule text each row would change, and `FT-002` decides the wording.
- **Where a human should look first:** `F-SEC-01` (`CL-57`) and `F-SEC-02` (`CL-17` with `CL-58`). Both are settled by one line each in the input of `FT-002`, without reopening `D-17`.

## Verdict

**`pass`** (`FW-REV-SEC-003`): no finding of severity `blocker` or `major` is open, in this round or an earlier one (round 1). `F-SEC-01` and `F-SEC-02` (`minor`) and `F-SEC-03` to `F-SEC-07` (`note`) stay `open`; none blocks integration. They have to be dealt with before `FT-001` is accepted (`FW-REV-ACCEPT-005`, see `F-107`).
