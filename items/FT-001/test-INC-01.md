# `ART-TEST` FT-001 `INC-01`: Records completed to date

| | |
|---|---|
| **Artifact** | `ART-TEST` (feature-workflow §2.13) |
| **Item** | `FT-001`, increment `INC-01` |
| **Version** | 1 (bound to the working tree described in the Header) |
| **Status** | `submitted` with [change-INC-01.md](change-INC-01.md) |
| **Author** | Code writer, manual-run session CW-5, `standard` tier |
| **Date** | 2026-12-04 |

## Header

| Field | Value |
|---|---|
| Increment | `INC-01` |
| Change line | `feat/FT-001-inc-01` (worktree created by the harness from `640cc26`) |
| Head revision | **None yet:** the change set is uncommitted (run protocol), on top of `640cc26`. This report applies to the working tree whose files have the blob IDs `items/FT-001/friction-log.md` `828d5231234767b17caa18f4b2ef5e7fb050880c`, `items/FT-001/metrics.md` `5f6f6cb952d976ad23778f28961ffcc32d398944`, `items/FT-001/plan.md` `68d1a95761797ba120fdd320b451138a45f07588`, re-checked at the end of the session. The harness records the head revision when it commits; the committed blobs must carry the same IDs (`git ls-tree <head> items/FT-001/`). Until then `FW-PROG-TEST-006` is met only in this form **Recorded by the harness, 2026-12-04:** committed on `feat/FT-001-inc-01` as `5d9cfe7` (claim revision, the first of the change line, `FW-PROG-IMPL-001`), `3aa81c9` (friction log and measures) and `4b4dddc` (these records); brought up to date with the integration line at `3ad7ecf` by `bf6a817` (`FW-PROG-IMPL-002`, conflict-free); **reviewed revision: the head of the change line after this record**. |
| Environment | Local, macOS, git 2.54, `sh` of the system, `python3 -I` (3.15) for the searches of the appendix, `awk` and `grep` of the system. The Project Context lists no shared verification environment ("Environments": not provided), so none was used |
| Base | `git merge-base HEAD feat/FT-001-m0-paper-prototype` prints `640cc26b04b03bd5d138d1d96b0840db8adcd839`; the integration line had the same head when the session ended. It has not been merged into the change line (nothing to merge yet; the harness does it before review) |

## Tests added or changed

None. `INC-01` changes records only, no criterion mapped to it has the method `automated-test` (the Tests column of [trace.md](trace.md) reads "not applicable" for all its rows, and is unchanged), and the plan names no test to write. The verification below is by command or by inspection with a script, as [rfc.md](rfc.md) §7.1 states. The two scripts (`SC-F-06`, `SC-F-08`, and `SC-F-04`, `SC-F-26`, `Phases`) are in the appendix so that every result can be re-run (`F-80`).

## Check results

Environment for all rows: local, from the worktree root, on the working tree of the Header. Counts are of scripts and assertions: the suite has no test runner.

| Check | Command | Result | Passed / failed / skipped |
|---|---|---|---|
| Check suite (`FW-PROG-TEST-003`) | `for c in checks/*.sh; do sh "$c" \|\| exit 1; done` | exit 0; two lines, `PASS (i): PRD-LRN-03 does not say the evaluation set starts with the M5 pilot items` and `PASS (iii): the M0 row names both M0 items and keeps them as the first reference items`; no `FAIL` | 1 script run, 1 passed, 0 failed, 0 skipped; 2 assertions passed |
| Standing checks | The Project Context declares one: `checks/prd-evaluation-set.sh`, the row above | as above | as above |
| `EXT-INCREMENT-BAR` steps | None registered in the Project Context | not applicable | not applicable |
| Build and static checks (`FW-PROG-IMPL-005`) | None is declared: Markdown records, no build | not applicable | not applicable |
| `SC-F-14` | `git diff --stat a426821 feat/FT-001-m0-paper-prototype -- docs/workflows docs/agents`, and the same with the worktree in place of the branch (`git diff --stat a426821 -- docs/workflows docs/agents`) | no output from either | not applicable (`command`: nothing printed is the pass) |
| `SC-N-01` | `grep -rnE -e '-----BEGIN [A-Z ]*PRIVATE KEY' -e 'AKIA[0-9A-Z]{16}' -e 'gh[pousr]_[A-Za-z0-9]{36,}' -e 'xox[abprs]-[A-Za-z0-9-]{10,}' -e 'sk-[A-Za-z0-9]{20,}' -e '[a-z]+://[^/ :@]+:[^/ @]+@' items PROJECT-CONTEXT.md` | no output, exit status 1 (also after this report was written, see "Last runs") | not applicable |
| `SC-N-02` | `grep -rnEi '[A-Z0-9._%+-]+@[A-Z0-9.-]+\.[A-Z]{2,}' items PROJECT-CONTEXT.md` | no output, exit status 1 | not applicable |
| `SC-F-25` | `git branch --list --contains 1172124 main` | no output (positive control: `git branch --list --contains a426821 main` prints `main`) | not applicable |
| `SC-N-04` | `git log -p --format= -- items/FT-001/journal.md \| grep -E '^-[^-]' \| grep -vE -e '^-. Status' -e '^-. Routed to' -e '^-. Answer'` (and for `items/BG-001/journal.md`) | no output for either journal on the committed history of the change line. The journal is not part of this change set; the edit made on the integration line (the answer to `Q-09`: status and answer fields) is checked with `git diff` in the main checkout: the removed lines are `\| Status \| ...` and `\| Answer, ...` only | not applicable |

## Skipped, disabled or removed tests

None. No test of the integration line was skipped, disabled or removed (`FW-PROG-TEST-004`), and no check was weakened (`FW-PROG-TEST-103`).

## Behaviours not automatically testable

Every criterion of `INC-01` is `inspection` (`SC-F-09` is `command` and is run above). The alternative verification of each is the checklist of its row with the procedures confirmed in `Q-04`, `Q-07` and `Q-10`; results are in "Done-when status" and in the appendix scripts. Readings applied, for QA to confirm at review (`Q-09` (4) (c)):

| Behaviour | Reading and result |
|---|---|
| `SC-F-06`, which journals' Handoffs count | Literal (Reason begins with `interruption`): 33 rule IDs found, 7 absent from `Where` before the edit, 0 after. Broad (Reason contains `interruption`, which adds the Handoff of QA-6 whose Reason is "`exit` for `FW-REV-QA`; `interruption` for `FW-REV-ACCEPT`"): 46 found, 14 absent before, 0 after. Both read 0 on the head. Script: appendix 1 (`scan.py`, with and without `--broad`) |
| `SC-F-04`, what is "a part other than `exit`" | The procedure of `Q-07` splits an `Outcome` cell at commas outside parentheses: 13 sessions in scope (PM-2, QA-2, PM-3, QA-4, QA-7, QA-6, PM-5, AR-1, CR-1, SA-1, QA-5, CW-1, QA-3). Splitting also at semicolons adds 7 (PM-4, CW-4, AR-2, QA-8, PM-6, CW-3, CW-2): 20 in scope. Each of the 20 is matched by at least one friction entry whose `Where` cell names it as `(<session>)` and cites a rule ID; 6 of the 20 (PM-2, PM-3, QA-6, PM-5, AR-1, CW-1) are also named by an interruption Handoff. 0 unmatched under both readings. PM-1 and QA-1, plain `exit`, are out of scope. Script: appendix 2 (`sessions.py`, with and without `--strict`) |
| `SC-F-26` and the `Cause` cell | For each of the 6 interruption Handoffs (PM-2, PM-3, PM-5, AR-1, CW-1, QA-6 on its interruption part) the session's row holds `item`, `harness` or `environment`: 6 of 6. The 13 rows in scope by commas hold one; the 7 rows added by semicolons hold `—`, because their exit is a normal exit followed by a Request or an item move (the convention written into `metrics.md`) |
| `SC-F-17`, what counts as a mention | The `Transition` fields of Handoffs and the `Statement` fields of Decisions that contain an `LB` ID: `FT-001`: `LB-07` in 1 entry (Handoff `FW-REF-TECH` interruption, 2026-12-04, AR-1); the rework table records 1 round for `LB-07` (row 3): equal. `BG-001`: `LB-12` (CR-1), `LB-13` (QA-6), `LB-34` (QA-9), 1 entry each, every one saying that the `LB` ID does not apply ("No `LB-12`", "`LB-13` is the wrong remedy", "`LB-34` does not arise"); the table records 0 rounds for `BG-001`, listing the three headings. A purely textual count therefore differs by 3 for `BG-001`; on the reading that a mention that denies a transition is not a round, 0 differences. No row of the table is unsupported: every cited Decision and heading exists (checked with `grep -cF` on the exact heading, 1 each) |
| Elapsed time per column | The dates are the journal's (day-level); the times are the harness's commit times of `item.md`, approximate: no journal entry holds a clock time (`F-47`) |

## Done-when status

| # | Entry | Status | Proof |
|---|---|---|---|
| `DW-01-1` | The search of `SC-F-06` finds no rule ID absent from `Where` | **met** | `python3 -I scan.py <worktree>` and `... --broad`: "missing from Where: 0" for both (before the edit: 7 and 14); the search of `SC-F-08` prints "FT-001 Q-07 named: True", and no Question of `BG-001` cites `FW-RES-005`. Appendix 1 |
| `DW-01-2` | Every friction row has 6 cells and four non-empty columns | **met** | `awk -F'\|' '/^\| .F-/{if(NF-2!=6) print $2}' items/FT-001/friction-log.md` prints nothing (before the edit: `F-61`); the loop over cells 3 to 6 that prints a row ID when a cell is empty or `—` prints nothing; 134 friction rows counted by the same pattern |
| `DW-01-3` | `SC-F-04`: 0 unmatched sessions | **met** | List and readings in "Behaviours not automatically testable": 13 sessions in scope (20 on the wider reading), 0 unmatched. Appendix 2 |
| `DW-01-4` | `SC-F-08`: every Question citing `FW-RES-005` is named in an entry whose `Where` cites it | **met** | `F-130` (`Where`: `FW-RES-005`, `SC-F-08` (PM-3); text names `FT-001` `Q-07`); the only Question of either journal citing `FW-RES-005` in its `Question` or `Context` is `FT-001` `Q-07` |
| `DW-01-5` | `metrics.md`: `Phases` begins with the item ID; every non-exit row has a cause; each heading carries "(manual run)"; the 14 cells of `SC-F-19` hold a value | **met** | `Phases`: 23 of 23 rows begin with `FT-001` (11) or `BG-001` (12) (`sessions.py`: `phases_ok=1` on every row). Cause: 13 of 13 rows in scope (`cause_ok=1`). Headings: `## Conventions`, `Sessions`, `Human touchpoints`, `Rework rounds`, `Owner time`, `Elapsed time per column`, each followed by "(manual run)" (`grep -n '^## ' items/FT-001/metrics.md`), and the title ends "manual run". The 14 cells: checklist below |
| `DW-01-6` | Owner time: one row per working day and item from 2026-12-03 to the last recorded day, a total per day, the hours of a working day | **met** | 2026-12-03: `FT-001` TODO 0.25 h, `FT-001` In Refinement 1.0 h, `BG-001` TODO 0.25 h, total 1.5 h (owner); 2026-12-04: `FT-001` In Refinement 0.3 h, `BG-001` In Refinement 0.05 h, In Review 0.075 h, Ready for Release 0.075 h, total 0.5 h (owner); cumulative 2.0 h = 0.25 of 4.5 working days; hours of a working day: 8 h (`TA-4`, `D-13`). 2026-12-04 is the last day the harness has recorded. `SC-F-15`: the sum, 0.25 working days, is at most 4.5: met on this record; QA re-reads it at the date of `ART-ACCEPT` |
| `DW-01-7` | `SC-F-17`: 0 differences, 0 unsupported rows | **met on the reading stated above**; a textual count differs by 3 for `BG-001` | "Behaviours not automatically testable", row `SC-F-17`. For QA to confirm the reading |
| `DW-01-8` | The commands of `SC-F-14`, `SC-N-01`, `SC-N-02` print nothing; the suite exits 0 | **met** | "Check results": no output from the three, suite exit 0 |
| `DW-01-9` | `git diff --name-only <base> HEAD` lists only `metrics.md`, `friction-log.md` and the plan's status row | **met, with one stated difference** | `git diff --name-only 640cc26` (working tree against the base; no head exists) prints `items/FT-001/friction-log.md`, `items/FT-001/metrics.md`, `items/FT-001/plan.md`; two new files are not tracked yet, the increment's own `change-INC-01.md` and `test-INC-01.md`, which the entry does not list: the answer to `Q-09` (4) (a) asks the Architect to add them. `<base>` is the fork point (`git merge-base`), not a fixed revision (`F-108`) |

**The 14 cells of `SC-F-19`** (7 measures of the brief, 2 items), all in [metrics.md](metrics.md):

| Measure | `FT-001` | `BG-001` |
|---|---|---|
| Sessions per role and phase | Sessions: 11 rows beginning `FT-001` | Sessions: 12 rows beginning `BG-001` |
| Human touchpoints | Human touchpoints: 8 batch rows (gates, Questions, Requests of `FT-001`) | Human touchpoints: 4 batch rows that name `BG-001` (`G-INTAKE`, `Q-01` with the tier deviation, `RQ-02`, `RQ-03`) |
| Elapsed time per column | Elapsed time per column: 4 rows | Elapsed time per column: 8 rows |
| Owner time per column | Owner time: 3 rows, 2 days | Owner time: 4 rows, 2 days |
| Cost per session | "not known: subagent sessions report tokens, not cost", with tokens per row (11 rows) | the same statement, tokens per row (12 rows) |
| Rework rounds | Rework rounds: 4 rows | Rework rounds: 1 row, 0 rounds |
| Stop conditions with their cause | `Cause of stop or rework`: filled for every row in scope (7 rows of `FT-001`) | filled for every row in scope (6 rows of `BG-001`) |

14 of 14 cells hold a value; "not known" appears only for cost, with its reason (`SC-F-19`).

**Other criteria of `INC-01` read on the records** (not set to `met` here, `FW-PROG-TEST-102`): `SC-F-05` (134 rows, four columns non-empty: `DW-01-2`); `SC-F-16` (the three `PROJECT-CONTEXT.md` additions of the run cite `FT-001` `D-01`, `FT-001` `D-05`, `BG-001` `D-03`, and `F-02`, `F-24`, `F-52` log the gaps: `git log --format=%h -- PROJECT-CONTEXT.md` lists 3 commits, read with `git show`); `SC-F-20` ("manual" in the six headings and the title); `SC-F-09` (`test -f items/BG-001/item.md && grep -cE 'type.+bug' items/BG-001/item.md && grep -c 'FT-001' items/BG-001/item.md` prints 1 and 7, exit 0; `BG-001` created 2026-12-03, before `D-13` of 2026-12-04).

**Last runs.** At the end of the session the checks above were run again on the stored files: suite exit 0, `SC-N-01` and `SC-N-02` no output (including the two new files), the searches of the appendix 0 missing, the blob IDs of the Header unchanged. In the main checkout (integration line), `SC-N-01` and `SC-N-02` also print nothing over `items` with the answer to `Q-09`, the claim in `item.md` and the Handoff of CW-5 written there.

No criterion is set to `met` here (`FW-PROG-TEST-102`); the Tests column of [trace.md](trace.md) is unchanged ("not applicable"). The status row of `INC-01` in [plan.md](plan.md) reads `in-progress`, the claim revision; the harness applies `in-review` (`FW-PROG-TEST-008`).

## Appendix: scripts used (`F-80`)

Run as `python3 -I <script> <root>` from any directory, `<root>` being the worktree root; they only read files.

### 1. `scan.py`: `SC-F-06` and `SC-F-08` (`--broad` also counts a Handoff whose Reason merely contains `interruption`)

```python
import re, sys, json
root = sys.argv[1]
broad = '--broad' in sys.argv  # also count a Handoff whose Reason merely contains 'interruption'
RID = re.compile(r'(?<![A-Za-z0-9-])((?:BC|FW|BW|RW|AG|PRD|LB|HO)-(?:[A-Z]+-)*[0-9]+)(?![0-9])')

def entries(path):
    txt = open(path, encoding='utf-8').read().split('\n')
    cur = None
    out = []
    for line in txt:
        if line.startswith('## '):
            cur = {'head': line[3:], 'rows': {}}
            out.append(cur)
        elif cur is not None:
            m = re.match(r'^\| ([^|]+?) \| (.*) \|\s*$', line)
            if m:
                k = m.group(1).strip().strip('`')
                cur['rows'].setdefault(k, m.group(2))
    return out

def friction(path):
    rows = {}
    for line in open(path, encoding='utf-8'):
        if re.match(r'^\| `F-', line):
            cells = line.split('|')
            rows[cells[1].strip().strip('`')] = cells[2:-1]
    return rows

fr = friction(root + '/items/FT-001/friction-log.md')
where = {}
for k, c in fr.items():
    where[k] = c[0]
allwhere = '\n'.join(where.values())
wids = set(RID.findall(allwhere))

TRIG = ['ambiguous', 'contradict', 'tension', 'no rule', 'undefined']
found = {}  # rid -> list of sources
for item, jp in (('FT-001', root + '/items/FT-001/journal.md'), ('BG-001', root + '/items/BG-001/journal.md')):
    for e in entries(jp):
        h = e['head']
        if h.startswith('Handoff'):
            reason = e['rows'].get('Reason', '')
            if ('interruption' in reason) if broad else reason.lstrip().lstrip('`').startswith('interruption'):
                for r in RID.findall(e['rows'].get('Known issues', '')):
                    found.setdefault(r, []).append(f'{item} Handoff {h}')
        if re.match(r'Q-\d+', h):
            q = e['rows'].get('Question', '')
            c = e['rows'].get('Context', '')
            low = (q + ' ' + c).lower()
            hits = [t for t in TRIG if t in low]
            if hits:
                for r in RID.findall(c):
                    found.setdefault(r, []).append(f'{item} {h.split(":")[0]} (trigger: {",".join(hits)})')
missing = {r: s for r, s in found.items() if r not in wids}
print('rule IDs found by search:', len(found), '(broad reading)' if broad else '(Reason begins with interruption)')
print('missing from Where:', len(missing))
for r in sorted(missing):
    print('  ', r, '<-', '; '.join(sorted(set(missing[r]))))
# SC-F-08
for item, jp in (('FT-001', root + '/items/FT-001/journal.md'), ('BG-001', root + '/items/BG-001/journal.md')):
    for e in entries(jp):
        h = e['head']
        if re.match(r'Q-\d+', h):
            if 'FW-RES-005' in e['rows'].get('Question', '') or 'FW-RES-005' in e['rows'].get('Context', ''):
                qid = h.split(':')[0]
                ok = False
                for k, c in fr.items():
                    if 'FW-RES-005' in c[0]:
                        t = ' '.join(c).replace('`', '').replace('  ', ' ')
                        if f'{item} {qid}' in t:
                            ok = True
                print('SC-F-08 question', item, qid, 'named:', ok)
```

### 2. `sessions.py`: `SC-F-04`, `SC-F-26` and the `Phases` and cause cells (`--strict` also splits `Outcome` at semicolons)

```python
import re, sys
root = sys.argv[1]
RID = re.compile(r'(?<![A-Za-z0-9-])((?:BC|FW|BW|RW|AG|PRD|LB|HO)-(?:[A-Z]+-)*[0-9]+)(?![0-9])')

def split_outside(s, seps):
    parts, depth, cur = [], 0, ''
    for ch in s:
        if ch == '(':
            depth += 1
        elif ch == ')':
            depth -= 1
        if depth == 0 and ch in seps:
            parts.append(cur.strip()); cur = ''
        else:
            cur += ch
    parts.append(cur.strip())
    return [p for p in parts if p]

def cells(line):
    return [c.strip() for c in line.strip().strip('|').split('|')]

m = open(root + '/items/FT-001/metrics.md', encoding='utf-8').read().split('\n')
sess = []
insec = False
for line in m:
    if line.startswith('## '):
        insec = line.startswith('## Sessions')
    if insec and re.match(r'^\| `[A-Z]{2}-\d+` ', line):
        c = cells(line)
        sess.append((c[0].strip('`'), c))

# handoffs
def entries(path):
    cur = None; out = []
    for line in open(path, encoding='utf-8').read().split('\n'):
        if line.startswith('## '):
            cur = {'head': line[3:], 'rows': {}}; out.append(cur)
        elif cur is not None:
            mm = re.match(r'^\| ([^|]+?) \| (.*) \|\s*$', line)
            if mm:
                cur['rows'].setdefault(mm.group(1).strip().strip('`'), mm.group(2))
    return out
hand = []
qs = []
for item in ('FT-001', 'BG-001'):
    for e in entries(f'{root}/items/{item}/journal.md'):
        if e['head'].startswith('Handoff') and 'interruption' in e['rows'].get('Reason', ''):
            hand.append((item, e))
        if re.match(r'Q-\d+', e['head']):
            qs.append((item, e))
fr = {}
for line in open(root + '/items/FT-001/friction-log.md', encoding='utf-8'):
    if re.match(r'^\| `F-', line):
        c = line.split('|')
        fr[c[1].strip().strip('`')] = ' | '.join(c[2:-1])

strict = '--strict' in sys.argv
for sid, c in sess:
    outcome = c[7]
    parts = split_outside(outcome, ',;' if strict else ',')
    inscope = any(not re.match(r'^`?exit\b', p) for p in parts)
    cause = c[8]
    causeok = bool(re.search(r'\b(item|harness|environment)\b', cause))
    h = [f'{it}:{e["head"][:40]}' for it, e in hand if sid in e['rows'].get('Role and instance', '')]
    fm = [k for k, t in fr.items() if f'({sid})' in t and RID.search(t)]
    qm = [f'{it}:{e["head"][:5]}' for it, e in qs if f'({sid})' in ' '.join(e['rows'].values())]
    ph = c[2]
    phok = ph.startswith('`FT-001`') or ph.startswith('`BG-001`') or ph.startswith('FT-001') or ph.startswith('BG-001')
    print(f'{sid:5} scope={int(inscope)} cause_ok={int(causeok)} phases_ok={int(phok)} hand={len(h)} fric={fm[:4]} q={qm}  | outcome={outcome[:60]}')
```
