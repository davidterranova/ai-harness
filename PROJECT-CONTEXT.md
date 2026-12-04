# Project Context: ai-harness

The Project Context of this repository as a project managed by the harness (`PRD-D-14`): what the board core and the workflows ask a project to provide (board-core `BC-LRN-001`, `BC-LRN-005`). The human owner owns it; it changes only through a change to this repository that the owner approves.

Entries are added as the pilot needs them. An entry still missing is listed under "Not yet provided" and recorded as friction in M0.

## Priority scale

| Value | Meaning | Bug band (`BW-SEV-003`) |
|---|---|---|
| `P1` | Highest: taken first after `expedited` items | `P1` |
| `P2` | High | `P2` |
| `P3` | Normal | `P3` |
| `P4` | Low | `P4` |

Decided by the human owner on 2026-12-03 (`FT-001` `D-01`). The bug bands map one to one onto the scale.

## Default human owner

`P-DEFAULT-OWNER`: David Terranova, the harness owner and only user (`FT-001` `D-05`). The owner's wish that smaller items created by agents be owned by the creating agent is not possible under Draft v2, which requires a human owner on every item; until Draft v3 settles it, such an item keeps the owner as `human owner` and names its creating role in `links` (`FT-001` `F-24`).

## Check suite and standing checks

The check suite is every script `checks/*.sh` of this repository: POSIX shell, using only `sh`, `git` and `grep`. Each script is a standing check: it exits 0 when its check passes, non-zero otherwise. Run the suite from the repository root:

```
for c in checks/*.sh; do sh "$c" || exit 1; done
```

First check: `checks/prd-evaluation-set.sh`, the regression test for `BG-001` (`PRD-LRN-03` and the `M0` row of `docs/prd.md` agree on the first members of the evaluation set); with a git revision as argument it reads `docs/prd.md` at that revision. Decided by the owner in `BG-001` `D-03`; it takes effect when the owner approves the change at `G-RELEASE`.

## Not yet provided

| Entry (`BC-LRN-005` and the workflows) | Status |
|---|---|
| Core scenarios | Not provided |
| Environments for reproduction, experiments, QA and security testing | Not provided |
| Release procedure | Not provided |
| Project parameters (board core §12, feature workflow §4.9) | Defaults apply |
| Research findings location | `docs/research/` (board-core `BC-LRN-005`), not created yet |
