# `ART-BRIEF` FT-001: Validate the harness specifications on real work (M0)

| | |
|---|---|
| **Artifact** | `ART-BRIEF` (feature-workflow §2.4) |
| **Item** | `FT-001` |
| **Version** | 3 (version 2 with the Known constraint on the specification changes and the Dependencies amended by `D-04`; every other section unchanged. Version 2 was version 1 with the header corrected by `D-02`) |
| **Status** | `ready`: intake-complete and endorsed by the human owner at `G-INTAKE` (`D-01`); version 3 amended on the owner's answer to `Q-01` (`D-04`) |
| **Author** | Drafted by the Product manager on the human owner's request (`FW-TODO`, `D-02`). Version 3 amended by the Product manager (manual-run session PM-2) on the human owner's request recorded in `D-04`; owner of the artifact: the human owner |
| **Date** | 2026-12-03 |

## Intent

Run real work through Draft v2 of the harness specifications by hand, before any harness code is written, and turn what that run reveals into the corrections of Draft v3.

## Problem

- **Affected:** the human owner, who is the harness's only user and maintainer, and the eight agent roles that must work from the specifications.
- **Problem:** the specifications (about 60k words across the board core, three workflows and the agent definitions) have never met a real item. The friction is only guessed: the size of Handoffs, the number of gates, IDs that are ambiguous to an agent, the cost of a session, and whether an agent can work from its role file at all (`HI-11`). Milestones `M2` to `M4` of the [PRD](../../docs/prd.md) build code on these rules; every rule that turns out wrong after that costs code rework instead of a document edit.
- **Opportunity:** this repository is the pilot project (`PRD-D-14`), so its own milestones are real work available now, with no infrastructure needed.

## Desired outcome

An observer can check each of these once the feature exists:

1. `FT-001` (this item) and `BG-001` (a bug item, see Known constraints) have reached Done through their workflows, run by hand, and every gate and decision point is recorded in their journals under `items/`.
2. A **friction log** lists every friction point met during the run, each with: where it happened (phase, requirement or rule ID), what happened, what it cost (owner time, agent sessions, tokens or cost when known), and the proposed change.
3. A **Draft v3 change log** for the specifications lists each change adopted from the friction log, with the requirement IDs it touches; or states "no change" for an area, with the reason.
4. A **baseline of measures** for the two items: number of agent sessions per role and phase, human touchpoints, elapsed and owner time per column, cost per session when known, rework rounds, and stop conditions hit with their cause (`item`, `harness` or `environment`, `PRD-STO-05`). These are the first values of `BC-VER-003`.
5. The two items are recorded as the **first reference items** of the evaluation set (`HI-07`, `PRD-LRN-03`).
6. A **verdict** on whether the specifications can drive `M2`: `go`, `go with changes` (listed), or `no-go` (with what must be redone first).

## Known constraints

- **Run by hand.** The human owner plays the harness: checks transitions and gates, records the journal, and launches each agent session in Claude Code with the role file of `docs/agents/` for that phase. Sessions are interactive and attended. No harness code is written in this item.
- **Rules are frozen during the run.** Both items run under Draft v2 from start to end. Spec changes found along the way go into the friction log and are listed in the Draft v3 change log; they are applied by the follow-up item `FT-002`, not by this item (`D-04`; `BC-VER-002`: an item changes harness version only at a gate). Agents propose changes to their own rules; only the owner approves them (`BC-LRN-004`).
- **Storage.** Item records, artifacts and journals are Markdown files under `items/FT-001/` and `items/BG-001/`, one file per artifact and an append-only `journal.md` (`PRD-STO-06`).
- **The bug item.** `BG-001` is the first real defect found during the run, in the specifications, the role files or the repository. If none has been found when `FT-001` leaves In Refinement, the owner names a known one. It runs through the bug workflow by hand, in parallel with `FT-001`.
- **Missing Project Context.** This repository has no Project Context yet (priority scale, `P-DEFAULT-OWNER`, core scenarios, check suite). The run writes the minimum it needs and records each missing entry as friction.
- **Budget.** About 2 to 3 days of owner time (PRD §7.1). Above 1.5 times that, the checkpoint rule applies: stop and re-plan (PRD §7.1).
- **Git.** Work happens on `feat/FT-001-m0-paper-prototype`; the owner merges. The trunk is not touched by an agent.

## Dependencies

None. (`M1` can run in parallel and is not needed by this item; PRD §7.2.) Follow-up, not a dependency: `FT-002`, a feature item created at the closure of this item with the Draft v3 change log as its input, which applies the change log to the specifications (`D-04`).

## Out of scope

- Writing or deploying any harness code, Gitea, or the `ai-harness` namespace (that is `M1` and later).
- Automating any step of the run.
- Changing the specifications while the items are running (see Known constraints).
- The research workflow and the bug expedited path, unless the run produces such an item naturally; then it is recorded, not run.

## References

- [PRD](../../docs/prd.md): `M0` in §7.1, progressive automation in §7.3, `PRD-D-12`, `PRD-D-14`, `PRD-STO-05`, `PRD-STO-06`.
- [feedback-and-suggestions.md](../../feedback-and-suggestions.md): `HI-11` (paper prototype) and `HI-07` (evaluation set).
- Specifications, Draft v2: [board core](../../docs/workflows/board-core.md), [feature workflow](../../docs/workflows/feature-workflow.md), [bug workflow](../../docs/workflows/bug-workflow.md), [agent definitions](../../docs/agents/README.md).
