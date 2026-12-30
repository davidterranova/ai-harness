# Plan: ticket refinement (Inc 8)

Part of [gitea-harness.md](gitea-harness.md), where Inc 8 links here. Asked for on 2026-12-09.

## Why

A ticket reaches the implementer as its author wrote it. `feature@4`'s implementer asks its questions first, but it does so as an engineer about to code. It does not check the requirements as a whole, list the edge cases, or write down what is out of scope. The reviewer then judges the pull request against a ticket that never said these things.

A product assistant fixes that before any code. It refines the functional and non-functional requirements, lists the edge cases and how to handle each one, and rewrites the ticket in a clean, concise and formal form. A human approves the result. This is the first candidate listed after Inc 7: "a Refinement column before In Progress … the first gate".

## Decisions (taken with David on 2026-12-09)

| # | Decision | Why |
|---|---|---|
| R1 | **Two front ends, one definition.** A `refiner` harness agent works the Gitea board, and a local Claude Code skill (`refine-ticket`) refines a ticket interactively. Both read the same rules and the same ticket template. | The board version works unattended for every onboarded repository. The skill is for a live conversation when the author is at hand. One definition keeps them from drifting. |
| R2 | **The refined ticket replaces the issue body.** The author's original text is kept, collapsed, at the bottom, and is never lost across reruns. | The implementer and the reviewer read one clean description. A spec posted as a comment drifts from the description. |
| R3 | **A new `feature@5`, with Refinement first:** Refinement → Todo → In Progress → In Review → Done. New feature tickets start in Refinement, so the refiner runs as soon as an issue is opened. A human can move a clear ticket straight to Todo. | No one has to remember to ask for refinement. Published versions are immutable (D10), so tickets on `feature@4` keep their rules. |
| R4 | **One new label, `status/refinement`,** in the existing exclusive `status/*` scope. | `status/triage` would have meant one label fewer, but its name says "bug triage". The label set stays lean otherwise. |
| R5 | **Questions first, in one batch.** When something is ambiguous or missing, the refiner asks every question in one comment (`NEEDS_INPUT:`, `ai/needs-input`) before it rewrites anything. A reply resumes it. | The ask-and-resume loop already exists. `feature@4` showed that questions asked after the work cost more. |
| R6 | **`/ai approve` is the gate.** In Refinement it moves the ticket to Todo. When the refined ticket proposes a split, it first creates the sub-tickets and then closes the original as split. | Approval is explicit and leaves a trace. A label change that silently creates issues would not. |
| R7 | **Splitting creates real sub-tickets.** The refiner proposes them in the refined body, where the human can edit them. On `/ai approve`, the engine creates each one, already refined, in Todo, pinned to the parent's workflow version and starting with "Split from #n". It then closes the parent with a comment that links them. | The split stays one human action. Closing the parent puts it in Done; its comment says why. |
| R8 | **Feedback goes through `/ai fix <what to change>`.** In Refinement it reruns the refiner, which reads the instruction with the rest of the discussion. | No new command: `/ai fix` already means "redo it with this". |
| R9 | **The refiner is read-only.** It reads the checkout (default branch) and the git history, like `assistant`. It cannot edit files, push, change labels or create issues; the engine does every write (`can.refine`). | This follows the guardrails: the agent never holds the Gitea token. A prompt injection can at most propose text, which a human approves. |
| R10 | **The refiner uses the `strong` model** (Opus), with a 20 min timeout. A repository can override the model in `project.yaml`. | Refinement output is short and drives everything after it, so quality matters more than cost here. The ticket budget still applies. |
| R11 | **`feature@5` keeps the Feature board** and adds its Refinement column in front (iteration 4, 2026-12-09). Board sync takes a shared board's column order from the enabled version, followed by the columns only older versions have, and puts the columns in that order (Gitea's column move API). A repository that has not enabled a version does not get its columns. | D11 says that a version that changes the columns names a new board. Here the change only adds a column: tickets on `feature@4` keep every column they use, and a second Feature board would split the backlog for as long as old tickets remain. Before this change, board specs took every catalog version, so publishing `v5.yaml` would have put a Refinement column on `homelab/cqrs`, which is still on `feature@4`. |

## How it works

The diagram shows the path of a ticket from its opening to Done, with the refinement step and what the refiner does there.

```mermaid
flowchart TD
  OP["opened"] --> RF["Refinement"]
  RF --> AG["refiner: questions (ai/needs-input), then rewrites the body"]
  AG -->|"reply to a question, or /ai fix with feedback: the refiner runs again"| RF
  RF -->|"/ai approve"| TD["Todo"]
  RF -->|"/ai approve with a split"| SUB["sub-tickets in Todo; parent closed as split"]
  TD --> IP["In Progress"]
  IP --> IR["In Review"]
  IR --> DN["Done"]
```

1. Someone opens a feature issue. Board sync pins it to `feature@5` and labels it `status/refinement`.
2. The refiner reads the ticket, the discussion and the code. If it cannot refine without guessing, it asks every question in one comment and stops.
3. Otherwise it writes the refined ticket. The engine replaces the body, keeps the original collapsed at the bottom, and posts a short report: what changed, and the assumptions to check.
4. The human reads it. They send feedback with `/ai fix …` (back to step 2), edit the body by hand, or comment `/ai approve`.
5. `/ai approve` moves the ticket to Todo. If the body proposes a split, the engine first creates the sub-tickets in Todo and closes the parent.

## Contract

### Ticket template

The refined body, in this order. Every section is present; an empty one says why in one line.

```markdown
## Summary
<One paragraph: who needs what, and why.>

## Context
<Current behaviour, and where it lives in the code (paths), as far as it matters.>

## Functional requirements
- **FR-1** The system shall <one behaviour>.

## Non-functional requirements
- **NFR-1** (<category>) <requirement, with a threshold and its unit when there is one>.
<Categories walked: performance, security and privacy, reliability, compatibility and migration,
observability, accessibility, internationalisation, maintainability. One line per category that
does not apply, with the reason.>

## Edge cases
- **EC-1** <situation> → <expected handling>.
<Walked for each scenario: invalid input; missing permission; unavailable dependency; empty or
first use; repeated or concurrent action; interruption midway.>

## Acceptance criteria
- **AC-1** Given <precondition>, when <trigger>, then <observable outcome>. (FR-1)
<One behaviour per criterion. Each cites the FR, NFR or EC it checks.>

## Out of scope
- <What was considered and left out, and why.>

## Assumptions and open questions
- **A-1** <An assumption the refiner made where the ticket was silent. A human confirms or corrects it.>

## Proposed split
<Only when the ticket is too big for one pull request. One block per sub-ticket (format below).>

<details><summary>Original request</summary>

<the author's text, unchanged>
</details>
```

The rules behind the template are in the shared prompt: trace or ask, one behaviour per criterion, no invented thresholds (a missing threshold is a question), and no technical solution beyond what the existing code makes obvious. They are adapted from the archived product-manager spec (`archive/specs-draft-v2:docs/agents/product-manager.md`, AG-PM-001 to 008).

### Refiner report

The refiner's final message is parsed by the engine. Code fences around it are stripped, as with other reports.

```
SUMMARY: <one line: what the refinement changed>

TICKET:
<the refined body, from "## Summary" to the end of "## Assumptions and open questions">

SUBTICKET: <title>
<the sub-ticket's body, in the same template>

SUBTICKET: <title>
...
```

- `TICKET:` is required, or the run fails after one more attempt (as with a missing `COMMIT:`).
- There are 0 to 8 `SUBTICKET:` blocks; more fails the run. The engine writes them under `## Proposed split` as `<details>` blocks, each marked `<!-- ai-harness:subticket -->`, so a human can edit or delete them before approving.
- A `NEEDS_INPUT:` line instead of a report means a question, as for the other agents.

### Engine

- `agent.Can.Refine` (`can.refine` in YAML) is a new kind of agent work, exclusive with `open_pr`, `review` and `reproduce`.
- `tracker.Tracker` gains three methods, implemented in `tracker/gitea` and `tracker/memory.go`:
  - `EditIssueBody(ctx, number, body)`;
  - `CreateIssue(ctx, title, body, labelIDs)`, which returns the issue;
  - `CloseIssue(ctx, number)`.
- The original request is captured once, the first time the body is rewritten, between `<!-- ai-harness:original -->` markers. Later rewrites keep that block as it is. The refiner's task gives it the original text, the current body and the discussion.
- `/ai fix` in a state whose agent can refine posts a retry acknowledgement instead of a rework move (Service.due already reruns on that).
- `/ai approve` works only in a state whose agent can refine, and only while no agent is working on the ticket. It is idempotent: every sub-ticket is created with a `<!-- ai-harness:split-from #n -->` marker, and a rerun skips titles that already have a child with that marker. The parent is closed only once every child exists.
- The engine sets the status itself on `/ai approve`, on behalf of the human who wrote the command. Iteration 4 checks that board sync accepts that move; if it does not, the transition gets the engine as an allowed actor.

### Files

| File | What |
|---|---|
| `harness/agents/refiner.yaml` | The agent: read-only tools as for `assistant`, `can: { comment: true, refine: true }`, `model: strong`, `timeout: 20m` |
| `harness/prompts/refiner.md` | The board prompt: the shared part between `<!-- shared:begin -->` and `<!-- shared:end -->` (role, rules, template), then the report format and how tools work |
| `harness/prompts/refiner-decide.md` | The rules of `refinement.questions: decide`, appended to the refiner's system prompt after `refiner.md` when the project sets it (#272); the skill does not get them |
| `harness/workflows/feature/v5.yaml` | `feature@5` (R3) |
| `skills/refine-ticket/SKILL.md` | The local skill, generated from the shared part of `refiner.md` plus the interactive steps (`make skill`). A test fails when it is out of date |
| `internal/dispatch/refine.go`, `approve.go` | The refine run and `/ai approve` |

## Acceptance criteria

Each one is ticked with its evidence (a PR, a test, a live ticket) by the iteration that meets it.

- [x] **C1** A feature issue opened in ai-harness lands in Refinement (`workflow/feature@5`, `status/refinement`, the Refinement column of the Feature board), and the refiner runs with no human action. *Live ticket.*
  - #69, opened 2026-12-09 21:49 UTC after #68 and the image rebuild: pinned to `feature@5`, card in Refinement (the board's first column), refiner claimed within 20 s and reported 30 s later (Opus, 8 turns, ~$0.35).
- [x] **C2** The refined body follows the template: all sections, IDs (FR, NFR, EC, AC, A), each AC citing what it checks, and the original request collapsed at the bottom. *Parser and rewrite unit tests; live ticket.*
  - Engine part met in #65: unit tests, and `TestRefinerReportIntegration`, where the real refiner (Sonnet, 6 turns, $0.16) refined a sample ticket into a report the engine accepts.
  - Live: #69's body has every section, 6 FR, 3 NFR plus a line for each category that does not apply, 4 EC, 11 AC each citing what it checks, 4 assumptions, and the one-line request collapsed at the bottom; the report lists the assumptions.
- [ ] **C3** On an ambiguous ticket, the refiner asks all its questions in one comment, sets `ai/needs-input` and leaves the body unchanged. A reply resumes it, and it then rewrites the body. *Unit test; live ticket.*
  - Engine part met in #65 (`TestRefinerAsksBeforeRewriting`). Live ticket pending (iteration 6: #69 was clear enough to refine without questions).
- [ ] **C4** `/ai fix <feedback>` in Refinement reruns the refiner. The body reflects the feedback and the original request is still intact. *Unit test; live ticket.*
  - Engine part met in #66 (`TestFixInRefinementRunsTheRefinerAgain`). Live ticket pending (iteration 6, a human's `/ai fix`, for example on #69's assumption A-3).
- [ ] **C5** `/ai approve` with no split moves the ticket to Todo. With a split, it creates each sub-ticket in Todo, pinned to the parent's version and starting with "Split from #n", then closes the parent with links. Run twice, it creates no duplicates. *Unit tests; live ticket with a split.*
  - Engine part met in #66: `TestApproveMovesARefinedTicketOn`, `TestApproveSplitsTheTicket` (a second approval of the closed ticket is refused), `TestApproveAfterAFailedSplitCreatesOnlyTheMissingParts`. Live ticket with a split pending (iterations 4 and 6).
- [x] **C6** The refiner cannot edit files, push, change labels or create issues. *The agent definition checked against the real CLI (`HARNESS_CLAUDE_IT=1`); engine tests for `can.refine`.*
  - #65: `TestRefinerDefinitionIntegration` (asked to create a file, it wrote nothing), the read-only tool list of `refiner.yaml`, and the refine run, which only edits the body and its own comment and makes no commit or push (unit tests). Labels and issues stay the engine's (`can.refine` grants neither).
- [x] **C7** Tickets pinned to `feature@4` are unaffected, `feature/v4.yaml` is unchanged, and `make check` passes. *CI; a `feature@4` ticket moved through Todo → In Progress after the release.*
  - #68: CI green, `validate --base` passes (no published version changed); board tests keep a `feature@4` ticket's columns on the shared board and give a repository on `feature@4` none of `feature@5`'s. Live: `homelab/cqrs` (on `feature@4`, image `v0.8.1`) keeps its Feature columns unchanged. Not done: moving a `feature@4` ticket live, because ai-harness had no open one after the release.
- [ ] **C8** `make install-skill` installs `refine-ticket` into `~/.claude/skills`. On a Gitea issue it produces the same template, and with the user's confirmation it writes the body in the format `/ai approve` reads. *Live run of the skill on a ticket.*
  - Met in #67: `make skill` generates `SKILL.md` from the refiner prompt's shared part and `skills/refine-ticket/steps.md`; `TestSkillIsUpToDate` and `TestSkillWritesTheBodyTheEngineReads` guard drift. `make install-skill` copies `SKILL.md` into `~/.claude/skills/refine-ticket` (here `~/Documents/development/ai/skills`, which `~/.claude/skills` links to), replacing an earlier install and refusing a directory it did not create; Claude Code lists the skill. Live run on a Gitea issue pending (iteration 6, with David).
- [ ] **C9** Dogfooded on at least two real ai-harness tickets, one of them split. Friction filed as `harness/friction`. *Ticket links.*
- [x] **C10** `docs/usage.md`, `README.md` and `gitea-harness.md` describe the refinement flow, `/ai approve` and the skill. *The docs PR.*
  - `gitea-harness.md` Inc 8 (#63); `docs/usage.md` Refinement, the template, "Refine and approve a ticket", the commands and labels (#68); `README.md` status, `feature@5` and "Refining a ticket locally" (#68, #67). Iteration 6 adds the as-built notes.

## Iterations

Each one is one PR into `main` (D12), usable on its own and meeting the full bar: tests, `make check`, docs. `feature@5` lands last, because a published version is immutable and it is the first thing users see.

| # | What | Files | Depends on | Done when |
|---|---|---|---|---|
| 1 | Tracker writes | `internal/tracker/tracker.go`, `tracker/gitea/gitea.go`, `tracker/memory.go`, tests | — | `EditIssueBody`, `CreateIssue` and `CloseIssue` are in the interface and both implementations, with table tests on the memory tracker and an `httptest` test on the Gitea one |
| 2 | The refiner and its run | `harness/agents/refiner.yaml`, `harness/prompts/refiner.md`, `internal/agent` (`can.refine`), `internal/dispatch/refine.go`, tests | 1 | A refine run with a fake runner rewrites the body, keeps the original once, posts the report, and asks on `NEEDS_INPUT:`. A missing `TICKET:` fails after one more attempt. More than 8 sub-tickets fail the run. `validate` accepts the agent. C2, C3 and C6 are ticked for the engine part |
| 3 | `/ai approve` and `/ai fix` in Refinement | `internal/dispatch/approve.go`, `dispatch.go` (`commandList`), `review.go` (`fix`), tests | 2 | C4 and C5 pass in unit tests, including the rerun with no duplicates and a refusal outside Refinement |
| 4 | `feature@5` | `harness/workflows/feature/v5.yaml`, `.ai-harness/project.yaml` (`feature: 5`), board sync if it needs the engine's approve move, `docs/usage.md` | 3 | `validate` passes; reconcile creates `status/refinement` and the Refinement column. C1, C7 and C10 (usage) are ticked from a live ticket after the image is rebuilt |
| 5 | The local skill | `skills/refine-ticket/`, `Makefile` (`skill`, `install-skill`), a test that the skill is in sync, `README.md` | 2 | C8 is ticked from a live run |
| 6 | Dogfood and release | `docs/plans/*.md`, friction issues, release `v0.9.0` | 4, 5 | C9, the last of C10, and every other criterion is ticked or waived by David |

Iterations 3 and 5 can run in parallel once 2 is merged.

## Status

| # | What | Branch | Status | PR |
|---|---|---|---|---|
| 0 | This plan | `docs/refinement-plan` | done | #63 |
| 1 | Tracker writes | `feat/refinement-1-tracker-writes` | done | #64 |
| 2 | The refiner and its run | `feat/refinement-2-refiner` | done | #65 |
| 3 | `/ai approve`, `/ai fix` in Refinement | `feat/refinement-3-approve` | done | #66 |
| 4 | `feature@5` | `feat/refinement-4-feature-v5`, `docs/refinement-4-live` | done | #68 |
| 5 | Local skill | `feat/refinement-5-skill` | done | #67 |
| 6 | Dogfood and release | | in progress: real tickets through Refinement (#69 done, #72 in Refinement); friction #73 | |

**Later: the challenger (#268).** With `refinement.challenge: on`, a Refinement round that delivers a refined ticket goes on in the same job: the engine writes the description, the read-only `challenger` reports at most 6 findings (`amend`, `cut`, `escalate`), the refiner applies the `amend` findings in one more run (keeping every ID, and free to decline), and the engine writes the amended ticket. The round keeps one ⏳ claim and `ai/working` to the end and posts one 📝 report with both agents' footers and a challenge marker the digest counts. Nothing after the first write marks the ticket `ai/failed`. Rounds started by `/ai fix`, question rounds and the amended ticket are not challenged ([usage](../usage/tickets.md#the-challenger)).

## Branch rules

- An iteration branches from `main` as `feat/refinement-<n>-<topic>`, and its first commit sets its Status row to `in progress` with the branch name. Check this table and the open pull requests first.
- Its pull request targets `main` (D12) and updates this plan, ticking criteria with evidence, in the same change.
- Until iteration 4, nothing is visible to users: the refiner exists but no workflow starts it. It can be tried on a test repository by enabling a local `feature@5` there, never by publishing `v5.yaml` early.
- The harness's own agents implement tickets on branches that target `main`, not these iteration branches. Iterations are therefore done in a Claude Code session, not as harness tickets. From iteration 4 on, new tickets go through refinement themselves.
- A human merges every pull request.

## Open questions

None at the time of writing. Choices left to an iteration are named in it (for example, how board sync treats the engine's approve move, in iteration 4).
