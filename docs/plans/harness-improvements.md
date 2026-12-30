# Harness improvements: plan from the December 2026 evaluation

An evaluation of the harness (workflow graph, agents, prompts, engine) against four goals:

- features done at the best price/quality ratio;
- autonomous by design: agents ask only when a person must decide, and a person can tune their involvement with arguments;
- no unnecessary request to a person, and the process moves on by itself when all is well;
- merging stays manual.

It also compares the harness with [Unhobbling agent harnesses](https://claude.dev/blog/unhobbling-agent-harnesses/) (Dec 2026). Each item below has enough context to write an issue: the problem and its evidence, the proposal, where it lands in the code, acceptance criteria, the effect on onboarded repositories, and its size.

The [Overview](#overview) is the priority order: the open items first, by impact, then the done ones. Within impact, what removes the most friction for a person comes first, then what lowers the cost of runs or raises their quality, then what makes the harness improve itself; a cheap item that unblocks a bigger one moves up. The sections below group the items by kind, in tiers, and keep their numbers: a number is an ID, not a rank. The weekly retro (#18) reads the Overview, so the pull request that adds or finishes an item edits its row in place, by the rule of [CLAUDE.md](../../CLAUDE.md#plan-items); a person restores the order from time to time, in a pull request that only sorts.

Items 1 to 21 come from the first evaluation (2026-12-18). Items 22 to 30 come from the digest of the week of 2026-12-14 ([#463](https://git.cbx95.kitesize.fr/homelab/ai-harness/issues/463)), the first one with outcome signals and `PROBLEM:` lines. Items 31 to 33 come from the runs of 2026-12-21 to 2026-12-23 (#464 to #507), read before the next digest. Items 34 to 39 were filed with their issues on 2026-12-23 (#552 to #559); their sections here are short, and the issue holds the detail. Items 40 to 42 come from the runs of 2026-12-23 (#505 to #585). Item 45 was filed with its issue, #595, on 2026-12-24.

## Evidence

The evidence comes from the usage records and footers of 30 `workflow/feature@8/9` tickets on homelab/ai-harness (#216 to #307, runs from 2026-12-15 to 2026-12-18), 151 runs in all. Only 57 runs carry a usage record; the others give the rounded footer cost. It is one repository and four days of dense activity: read the numbers as indications, not measurements.

| Fact | Value |
|---|---|
| Total spend | $195.57: implementer 50%, reviewer 33%, refiner + architect + challenger 17% |
| Tickets that hit the $5 budget | 9 of 30 (237, 240, 242, 245, 249, 263, 268, 293, 303), nearly every ticket with more than one review round |
| Human comments | 106, of which 87 commands. `/ai retry` 30 (18 with `--budget`), `/ai start` 19, `/ai approve` 17, `/ai fix` 10 |
| Budget raises | 21% of all commands; #268 had 4 raises, #303 had 3 |
| Failed runs | 14, $24.47 (12.5% of spend). The 5-hour usage limit: 6 runs, $13.05. Max turns: 1 run, $8.55 (#268, 81 turns). `fork/exec claude: argument list too long`: 1 run (#303, still `ai/failed`) |
| Reviewer `changes` reviews | 28. Of the ~27 classified: ~12 real bugs, 6 missing tests, 3–4 a CI patch not applied, 2 ticket wording, 3 sandbox limits; 0 failing checks, 0 blocking docs nits |
| Refiner question rounds | 8 rounds, 31 questions; in about 6 of the 8 the person took the refiner's suggestions wholly or almost wholly |
| Implementer `NEEDS_INPUT` | 12 runs. 6: a part started before its dependency merged (addressed by #249). 3: the architect left an option open, and the person chose its recommendation each time. 2: real conflicts, both settled with the agent's recommendation |
| Delegation | "on" in 105 runs; 1 of the 57 recorded runs used a subagent ($0.03 of Haiku) |
| Model change | Implementer and reviewer moved from Sonnet to Opus around Dec 17. Reviewer median $0.17 → $1.08 (about 6×), with no measure of the effect on quality |

### Second round: the digest of 2026-12-14 to 2026-12-21 (#463)

The digest of #463 covers homelab/ai-harness only, 641 runs. It is the first digest with the Outcomes table (#14) and the Problems section (#15). Some of its counts start before those changes, so classes and causes are missing for older runs ("not recorded"). The `PROBLEM:` lines were grouped by hand for this plan.

| Fact | Value |
|---|---|
| Runs and spend | 641 runs, 52 failed, ~$782. Implementer 251 runs, ~$419 (54%); reviewer 237, ~$180 (23%); refiner 84, ~$94; architect 36, ~$55; challenger 26, ~$34 |
| A person's commands | 302, on 102 tickets: `/ai approve` 97, `/ai start` 81, `/ai retry` 52, `/ai fix` 25, `/ai back` 12, `/ai resolve-conflicts` 8, `/ai design` 8; 10 refused. ai-harness is still on `feature@9`, with no `autonomy` key: `feature@10` and `autonomy` (#5, #6) are merged but this repository does not use them yet |
| Budget | At the $20 budget: 30 raises and 27 runs refused at the budget. The refusals are 27 of the 52 "failed" runs. The digest's "Added" column reads **~$-14.00**: `BudgetRaises` measures each raise against today's base budget ($20), so a `--budget 8` given when the base was $5 counts as a $12 cut. #240 spent 124% of its budget and #263 101% |
| Failed runs by cause | 27 budget, 21 not recorded, 2 `cannot_start`, 1 `job_deadline`, 1 `report` |
| Review | 49 review rounds that asked for changes and 73 approvals, on 33 tickets. 127 blocking findings: 28 `requirement`, 9 `test`, 5 `design`, 3 `bug`, 82 not recorded. Among the classified findings, a missed requirement is the most common cause of a review round by far |
| Refinement | 84 refiner runs, 22 question rounds, 84 questions. 25 challenged rounds gave 84 amends, 5 cuts and 14 escalations; 2 `/ai fix` after a challenge |
| `PROBLEM:` lines | 58 lines. **40 are about a broken agent environment**, each fixed after agents reported it: `make validate` with no `origin/main` or the wrong base (13, fixed by #457, #461, #462), the `harness-scout` subagent with no tools (12, #468 open), every Bash call failing with exit 127 on the sandbox shell prefix (8, fixed by PR #467), the parent branch missing from a part's checkout (3, #461), Unix sockets refused in the check sandbox (2, PR #470), `make validate` reading a harness directory outside the checkout (2). Then: a task cut at 32 KB or a PR description cut at 6 KB (5, #458), no `claude` CLI, `bwrap` or Docker for a spike (6), `Closes #430` that a narrowed part could not change (2), and one each: CI log unreadable on `/ai fix`, a ticket started before the dependency it names merged, `go env` refused, 40 minutes too short for an L ticket, no `principles.md` |
| Weekly retro | Its first run failed with 0 turns: "the CLAUDE_CODE_OAUTH_TOKEN secret is not available to this repository (a user-level secret does not reach organisation repositories)". The real cause: the CI handoff of `.gitea/workflows/digest.yaml` from #435 (PR #440) was never applied, so the digest job has no Claude credential and no `claude` CLI. The message guesses wrong |

### Third round: the runs of 2026-12-21 to 2026-12-23 (#464 to #507)

Read by hand from the comments and usage records of #464 to #507, before the digest of 2026-12-28. Few runs, so read them as leads: each item below has at least two cases.

| Fact | Value |
|---|---|
| Image size check | Three `/ai fix` in under 30 minutes on 2026-12-21, for one cause: the engine's growth used up the base image's 10 % margin, so PR #482, PR #486 and PR #487 failed the `image` job for growth they did not cause. The budget was raised twice that day (#481, #485), with a conflict between the pull requests that each raised it |
| Race detector | `go test -race` cannot run in agent runs (no C compiler in the `go` image, cgo off) and CI does not run it: #466 (implementer), #490 (reviewer, whose design asked for it) |
| Opt-in tests | The real-CLI tests (`make test-claude-it`) and the sandbox tests (`make test-sandbox-it`) cannot run in agent runs, and say so only in `PROBLEM:` lines: #468 (3 runs), #474, #497 |
| A person's commands | Under `autonomy: auto`, a large ticket still takes two: `/ai approve` after refinement and `/ai approve --start` after the design (#491, #504), because a proposed split waits for a person (#438). Not an item then: that hold was deliberate. The fourth round reconsiders it (#42), and #588 lifts it on that new evidence (six designs of 2026-12-23 whose splits were each approved as written): under `auto`, a designed split of at most 5 parts that nothing else holds is approved and split by the engine |

### Fourth round: the runs of 2026-12-23 (#505 to #585)

Read from the usage records and comments of the issues #505 to #585, before the digest of 2026-12-28: 158 runs that carry a usage record, about $179 (implementer $99, reviewer $35, refiner $19, architect $15, challenger $10). The comments of pull requests are not counted. Few days, so read them as leads.

| Fact | Value |
|---|---|
| A person's commands | 21 `/ai approve` (counting `--start`), 8 `/ai resolve-conflicts` (#36 now runs them under `auto`), 5 `/ai apply-ci` (D13, by design), 1 `/ai retry`, 1 `/ai ask`; 8 plain answers |
| `/ai approve` after refinement | 9, each right after a clean `📝 refined` report with a `required` design verdict: #508, #510, #541, #542, #552, #554, #557, #558, #576. `feature@11` (#34) moves these on by itself, but ai-harness still enables `feature: 10` (#40) |
| `/ai approve --start` after a design | 9 designs held in Architecture under `auto`, each approved as written. 5 for an "open risk" (#508, #510, #542, #558, #559), several of them only a consequence or a challenger finding the architect chose not to apply (#41). 6 for a split the person approved unchanged: #505, #510, #542, #554, #558, #576 (#42) |
| Architect questions | 3 rounds (#508, #541, #554), all about tokens, permissions or CI workflows, answered with the recommendation (`ok`, `ok`, `(a)`). Real security choices: not an item |
| `PROBLEM:` lines | 5, all on #508 and #532: the reviewer read a round-1 CI handoff and a task file was missing (fixed by #541, #542, #547, #548); no network in the assistant's sandbox (#532) |
| Failed runs | 2, both a fix round that changed only CI files (#508, #567), fixed by #540 and #579 |

## Overview

Track progress in this table. ☐ not done, ◐ in progress (an issue is open, or part of the item is merged), ☑ done (merged on the default branch). When you open an issue for an item, put its number in the Issue column. The pull request of a ticket that names a plan item updates its row and its section's **Status** line in the same change, editing the row where it is and never moving it, by the rule of [CLAUDE.md](../../CLAUDE.md#plan-items). (Markdown task lists, `- [ ]`, do not render inside a table, hence the ballot-box characters.)

The order to keep is: open rows first, by impact, then done rows, by number. Since rows are edited in place, a done row can sit among the open ones and a new row sits last until a person restores that order, from time to time, in a pull request that only sorts.

| Done | # | Item | Impact | Size | Depends on | Issue |
|---|---|---|---|---|---|---|
| ☑ | 41 | Under `auto`, a design risk that needs no decision does not hold the ticket | Friction (5 designs held for a risk, approved unchanged) | S | – | #587 (PR #591) |
| ☑ | 42 | Under `auto`, a proposed split whose decisions are all made goes ahead by itself | Friction (6 splits approved unchanged) | S | 41 (soft) | #588 (PR #592) |
| ◐ | 17 | Model by ticket size and design: Sonnet where the work allows it | Cost | S | 16, 21 (soft) | #434 (PR #439) done; #599: eval set extended with small tickets; #601: implementer `small` cell on, reviewer `small` and every other cell off; follow-up in the digests by `size_cell` |
| ☑ | 1 | A repository overrides `claude.yaml` in `project.yaml`; ai-harness sets its budget to $20 | Friction: high | M | – | #324 (PR #325) |
| ☑ | 2 | Defer runs stopped by the usage limit, instead of failing them | Friction: high, waste: $13 | M | – | #338 (parts' PRs #348, #350, #349, #351, #353; to main: PR #342) |
| ☑ | 3 | Pass the task on stdin | Stuck tickets | XS | – | #309 (PR #310) |
| ☑ | 4 | Decide by default: architect and implementer | Friction: high | M | – | #373 (PR #375) |
| ☑ | 5 | An involvement level, set in `project.yaml` and per ticket | Autonomy | L | 4 | #422 (with #6; parts #428, #430, #438; to main: PR #427) |
| ☑ | 6 | Backlog before Refinement: the board of `feature@10` | Cost, control | M | 5 (soft) | #422 (with #5; part #429, PR #431; to main: PR #427) |
| ☑ | 7 | Resume the session on a check retry and after max turns | Cost, quality | M | – | #362 (parts' PRs #369, #370, #371; to main: PR #364) |
| ☑ | 8 | Tell agents their limits | Quality, waste | S | – | #378 (PR #380), #384 |
| ☑ | 9 | A round-aware reviewer, and a scorecard only for a person | Cost (33% of spend) | S | – | #377 (PR #382) |
| ☑ | 10 | Delegation off by default; trim its prompt text | Cost, simplicity | S | – | #379 (PR #381) |
| ☑ | 11 | Trim the refinement template and the prompt rituals | Cost, readability | S | – | #388 (PR #391) |
| ☑ | 12 | Run the challenger only on risky tickets | Cost | XS | – | #334 (PR #336) |
| ☑ | 13 | An explicit effort for every agent | Predictability | XS | – | #331 (PR #333) |
| ☑ | 14 | Outcome signals in the digest and `harness stats` | Self-improvement | M | – | #390 (parts' PRs #399, #405, #404; to main: PR #395) |
| ☑ | 15 | A `PROBLEM:` line: agents report harness problems | Self-improvement | S | 14 (soft) | #421 (PR #426) |
| ☑ | 16 | `harness eval`: replay closed tickets with a candidate configuration | Self-improvement, cost | L | – | #394 (parts' PRs #406, #413, #415, #414; to main: PR #400) |
| ☑ | 18 | A weekly retro agent that proposes one harness change | Self-improvement | M | 14, 15 | #435 (PR #440); its CI handoff applied on 2026-12-22 (#27) |
| ☑ | 19 | The completion loop inside the session (Stop hook) | Cost, quality | M | 7 | #423 (PR #433) |
| ☑ | 20 | Credential out of the agent's reach, sandbox, general Bash | Unhobbling, onboarding | XL | – | #444 (parts #448, #449, #450, #455; to main: PR #447), #445 (PR #459) |
| ☑ | 21 | The design's altitude: decisions bind contracts, paths are a map | Quality | XS | – | #389 (PR #392) |
| ☑ | 22 | ai-harness moves to `feature@10` and `autonomy: auto` | Friction: highest (81 `/ai start`, 97 `/ai approve` in a week) | XS | 5, 6 | #473 (PR #478) |
| ☑ | 23 | Preflight: check the agent environment before a paid run, and smoke-test each runner image | Waste, quality (40 of 58 `PROBLEM:` lines) | M | – | #474 (PR #479); the image job's step: #506 (PR #507) |
| ☑ | 24 | A budget by ticket size, and a refusal at the budget is not a failed run | Friction: high (30 raises, 27 refused runs) | S | 17 | #480 (parts #484, PR #487; #485, PR #486; to main: PR #483) |
| ☑ | 25 | Give agents the whole ticket: size task parts against the task limit | Quality (planners read cut tickets) | M | – | #458 (parts #465, PR #472; #466, PR #477; to main: PR #464) |
| ☑ | 26 | The implementer checks every acceptance criterion before it stops | Cost (review rounds), quality | S | 19 | #481 (PR #482) |
| ☑ | 27 | Let the retro run and the image job check the doctor, and list unapplied CI handoffs | Self-improvement (the retro never ran), waste | XS | 18, 23 | #491 (parts #496, PR #500; #497, PR #501; #498, PR #502; #499, PR #503; to main: PR #495) |
| ☑ | 28 | Digest numbers to trust: budget raises, budgets of the time, reviewer runs | Self-improvement | S | 14 | #504 (parts #512, #513, #514; to main: PR #511) |
| ☑ | 29 | `/ai fix` on a failing pull request gets the CI failure | Quality, friction | M | – | #505 (parts #516, #517; to main: PR #515) |
| ☑ | 30 | Hold `/ai start` on a ticket whose declared dependency is still open | Waste | S | – | #490 (PR #494) |
| ☑ | 31 | The image size check fails a pull request on its own growth, not the engine's | Friction (3 `/ai fix` in a day) | S | – | #508 (PR #535) |
| ☑ | 32 | Check concurrent code with the race detector before merge | Quality | S | – | #509 (PR #519) |
| ☑ | 33 | Tell the person who merges which opt-in test suites a pull request needs and did not run | Quality (untested agent and sandbox changes) | S | – | #510 (parts #526 to #530; to main: PR #525) |
| ☑ | 34 | Under `auto`, a clean refinement round that needs a design goes to Architecture by itself (`feature@11`) | Friction (10 `/ai approve` that decided nothing since #474) | M | 5, 22 | #552 (PR #556); ai-harness enables it: #586 (#40) |
| ☑ | 35 | Release notes in one file per change, so parallel pull requests stop conflicting on `docs/releases.md` | Friction | – | – | #553 (PR #555) |
| ☑ | 36 | Under `auto`, the engine resolves a pull request's conflicts with its base without a command | Friction | – | – | #554 (parts #569, #570, #571; to main: PR #568) |
| ☑ | 37 | Under `auto`, a CI failure on the pull request's head starts one fix round without a command | Friction (5 `/ai fix` that only pointed at a failed job) | L | – | #557 (PR #566) |
| ☑ | 38 | A scheduled cut opens the release pull request, so onboarded repositories stop lagging behind `main` | Friction | – | – | #558 (parts #561, #562; to main: PR #560) |
| ☑ | 39 | Runs name the build that ran them, not only the last release | Self-improvement (the digest counted the current engine as older) | – | – | #559 (PR #563) |
| ☑ | 40 | ai-harness moves to `feature@11` | Friction (9 `/ai approve` after a clean refinement on 2026-12-23) | XS | 34 | #586 (PR #589) |
| ☑ | 45 | The change of a plan item updates its row in the plan, so the retro reads a current Overview | Self-improvement (the Overview fell behind within hours) | S | – | #595 |
| ☑ | 43 | Under `auto`, an open challenger `escalate` or `cut` finding on a ticket that needs a design goes to the architect | Friction (8 refinement rounds approved as written for an open finding on 2026-12-23) | L | 40, 41 | #593 |
| ☑ | 46 | Long descriptions and comments open on a TLDR, with the full text collapsed | Friction (descriptions of 10 to 45 KB, reports over 4 KB) | L | – | #602, #609 |
| ☑ | 47 | Next possible actions put the expected step first, and say what each action does and where the ticket ends up | Friction (every command had the same weight; `/ai approve` named no target) | L | – | #603 |

Sizes: XS under an hour, S a day or less, M a few days, L a week, XL more.

---

## Tier 1: remove friction for a person

### 22. ai-harness moves to `feature@10` and `autonomy: auto`

**Status: done** in #473 (PR #478). `.ai-harness/project.yaml` enables `feature: 10` and `bug: 2` and sets `autonomy: auto`.

**Problem.** #5 and #6 are merged, but ai-harness, the harness's first user, does not use them. `.ai-harness/project.yaml` still enables `feature: 9` and `bug: 1`, and sets no `autonomy`. Every approved ticket then waits for a second gesture, `/ai start`, that adds no decision, and every new issue starts the refiner, even for an idea nobody will build yet. Under `standard`, the architect and the implementer of this repository still ask (`refinement.questions: decide` covers the refiner only).

**Evidence.** Week of #463: 302 commands by a person, of which 97 `/ai approve` and 81 `/ai start`. The `feature@10` release note says "this repository stays on `feature@9`".

**Proposal.**
- In `.ai-harness/project.yaml`: `feature: 10`, `bug: 2` and a top-level `autonomy: auto`. `refinement.questions: decide` agrees with `auto` and can stay or go.
- What changes under `auto`: a clean refinement round (design verdict "not needed", no `cut`, `escalate` or question) goes to Todo and then In Progress by itself; a design with no open risk does the same; a bug goes from Confirm to Fix once the engine has seen its test fail; the architect and the implementer decide and record instead of asking. Merging stays manual. The $20 budget (#24 later) stays the cost guard, and `/ai stop` or `--autonomy guided` steer one ticket.
- Trade-off to settle in refinement: under `auto` a new issue goes straight to Refinement, so `feature@10`'s Backlog only holds tickets sent back with `/ai back`. The alternative is `autonomy: standard` on `feature@10`: Backlog for new issues, and `/ai approve --start` as one command. Recommendation: `auto`, since the plan's goal is a process that moves on by itself when all is well.
- No release is needed: this repository's jobs run the `:main` and `:main-go` images, which already accept the keys. Tickets pinned to `feature@9` and `bug@1` keep their rules.

**Where.** `.ai-harness/project.yaml` (keys and comments), `docs/releases.md` (the `feature@10` note that says this repository stays on `feature@9`).

**Acceptance.**
- `make validate` passes with the new keys.
- The next new feature issue gets `workflow/feature@10`, and the Feature board shows the Backlog column first.
- A ticket whose refinement round is clean reaches In Progress with no command from a person, and the round's report notes the engine-made moves.
- The next digest shows fewer `/ai start` and `/ai approve` per ticket.

**Size.** XS. **Depends on** #5, #6 (done).

### 24. A budget by ticket size, and a refusal at the budget is not a failed run

**Status: done** in #480, in two parts: the budget by size (#484, PR #487) and refusals counted apart from failed runs (#485, PR #486); merged into main by PR #483. ai-harness sets `small: 10`, `medium: 20`, `large: 40`. The size is read again at every budget check, so anyone who can edit the description can change it, up to the map's largest value under the ceiling. Refusals now count under "Refused at budget" only: the `budget` cause is gone from "Failed by cause", which settles that part of #28.

**Problem.** At $20, the budget still stops this repository's tickets, and a person still raises it every time: the stop protects nothing (the same finding as #1, one level up). One number for every ticket is too much for a one-line fix and too little for a large ticket. A refused run is also counted as a failed run, which hides real failures (see #28).

**Evidence.** Week of #463: 30 budget raises, 27 runs refused at the budget, 27 of the 52 "failed" runs. Large tickets end near or above $20: #240 124%, #263 101%, #438 97%, #307 96%, #373 91%, #435 82%.

**Proposal.**
- `limits.ticket_budget_usd_by_size` in `project.yaml`, keyed by the refiner's `SIZE:` line (#17): for example `small: 10`, `medium: 20`, `large: 40`. A ticket with no size, or a size the map lacks, keeps `limits.ticket_budget_usd`. A part of a split takes its own size. `--budget` still wins, and `limits.max_ticket_budget_usd` stays the ceiling.
- Set ai-harness's values from the spend of its closed tickets by size (`harness stats`), and say where they come from in the comment.
- The size comes from an agent, the refiner, so its output now sets a budget. Bound it: the largest size's budget never exceeds `limits.max_ticket_budget_usd`, the size in force is the one in the description that a person approved, and a size a person edits there counts like the refiner's.
- The refusal message names the ticket's size, the budget that applied and where it came from, and the one command that raises it.
- A refused run is recorded with its own outcome, not as a failure, so `harness stats` and the digest count it apart (the counting is #28).

**Where.** `internal/project` (key and checks), `internal/dispatch` (`TicketBudget`, reading the ticket's size; the refusal message), `internal/usage` (the outcome), `docs/usage.md` (Ticket budget), `docs/releases.md`, `.ai-harness/project.yaml`.

**Onboarded repositories.** Nothing changes unless a repository sets the key. An older engine refuses it, so the release note says to set it only once every engine that reads the repository runs the release.

**Acceptance.**
- A ticket refined `large` runs to its `large` budget without a command; a `small` one stops at its `small` budget; a ticket with no size keeps `ticket_budget_usd`.
- `--budget` overrides the size, up to the ceiling.
- An unknown size key, or a value above the ceiling, fails `harness validate` with an error that names the key.
- A run refused at the budget is not counted among the failed runs.

**Size.** S. **Depends on** #17 (done: the `SIZE:` line).

### 1. A repository overrides `claude.yaml` in `project.yaml`; ai-harness sets its budget to $20

**Status: done** in #324 (PR #325), split into #326 (ai-harness's budget, $20) and #327 (`claude.models`, `claude.defaults` and the `agents.<name>` run settings in `project.yaml`, applied once per job by `agent.Config.ForRepo`).

**Decision (2026-12-19).** The budget is the repository's choice, not a harness-wide rule. The harness default stays at $5; ai-harness sets its own budget in `.ai-harness/project.yaml`. More generally, a repository can override any key of `harness/claude.yaml` in its `project.yaml`. This replaces the first version of this item, which raised `defaults.ticket_budget_usd` to 20 for every repository.

**Problem.** The $5 default stops agents on nearly every ticket that needs a review round. A person then answers with `/ai retry --budget <usd>`: 18 of 87 commands, 21%. The stop protects nothing: the person always raised it. The agent does not see the budget, so it is not the blog's "undersized budget" anti-pattern, which makes an agent stop early. Here it is pure human friction.

The budget can already be set per repository (`limits.ticket_budget_usd`, `limits.max_ticket_budget_usd`), but the rest of `harness/claude.yaml` cannot. A repository can set only `claude.auth`, `delegation: off`, and `agents.<name>.model` and `.tools`. Turns, timeout, effort, the model aliases, the default model and subagent turns are rules the harness imposes on every onboarded repository.

**Evidence.** 9 of 30 tickets hit the budget. Tickets with review rounds cost $8–15 (#237 $8.41, #293 $9.23, #263 $15.08). Outliers ran to $22–33 (#303, #268).

**Proposal.**
- `claude.models` and `claude.defaults` in `project.yaml` take the keys of `harness/claude.yaml`:
  - `models` is merged with the harness aliases, adding or replacing one;
  - `defaults` takes `model`, `effort`, `max_turns`, `timeout` and `subagent_max_turns`.
- `agents.<name>` also takes `effort`, `max_turns`, `timeout` and `subagent_max_turns`.
- Order, weakest first:
  1. `claude.yaml` defaults;
  2. `claude.defaults` in `project.yaml`;
  3. the agent's definition;
  4. `agents.<name>` in `project.yaml`;
  5. the workflow state's override;
  6. `--model` / `--effort` on a command.
- Keys that keep one home: the budget stays under `limits.*`, and delegation under the top-level `delegation`. Under `claude.defaults` they are refused, with an error that names the right key.
- Not overridable: `cli.version`, `auth.secret`, an agent's prompt, the tools it denies and its capabilities. Tool rules can still only be added.
- The values pass the same checks as `claude.yaml`, in `harness validate` and when the engine loads the configuration.
- ai-harness's `.ai-harness/project.yaml` sets `limits.ticket_budget_usd: 20`.
- Revisit that value once #14 gives the cost distribution per ticket over a month.

**Where.** `internal/project` (keys, checks), `internal/agent` (merging the repository's settings into the catalog), `internal/dispatch/work.go` (`agentNamed`), `cmd/harness` (validate), `.ai-harness/project.yaml`, `docs/usage.md` (Limits, a section on repository settings), `docs/onboarding.md` (optional settings), `docs/releases.md`.

**Onboarded repositories.** Nothing changes unless a repository sets the new keys. An older engine refuses them, so the release note says to set them only once every engine that reads the repository's `project.yaml` runs the release.

**Acceptance.**
- `claude.defaults.effort: medium` applies to agents whose definition sets no effort. The refiner stays at `high`.
- `agents.implementer.max_turns: 120` applies to the implementer only.
- `claude.models.strong` set to another `claude-*` id moves every agent on `strong` to it.
- A refused key or an invalid value fails with an error that names the key.
- A `project.yaml` without the new keys gives the same agents as before. A table-driven test checks the order.
- A ticket on ai-harness with no `--budget` runs until $20; other repositories keep $5.

**Size.** M.

### 2. Defer runs stopped by the usage limit, instead of failing them

**Status: done** in #338 (parts' PRs #348, #350, #349, #351, #353, into the parent branch; merged into main by PR #342 after three review fix rounds), built in five parts: the forge's label filter (#343), `deferred_until` in the usage record with the deferred runs counted apart in `harness stats` and the digest (#344), the usage limit recognised in the agent runner under `claude.auth: oauth_token` (#345), state runs and fix rounds deferred with `ai/deferred`, the gate in `runAgent` and the wake in `harness reconcile` (#346), and deferred commands with `/ai retry`, `/ai resume` and the docs (#347). It departs from the proposal below in six places. **Resume path:** no schedule and no `--resume-deferred`; the reconcile removes `ai/deferred` after the reset, and the ticket's job runs the deferred run through the paths that already make a run due (`due`, `resumeFixRound`, and a resume step for commands at the end of `HandleIssue`). **Usage record:** no `deferred` outcome; the outcome stays `failed` and the new optional field `deferred_until` marks the run, so older readers keep working. **PR exception:** `/ai ask` on a pull request, and a command on a ticket that already waits for a reset, are answered with the reset time and a request to post again, not deferred. **Challenger and kept work:** a challenger that stops on the limit is a failed challenge whose note gives the reset time, and a run whose work was kept on a branch of its own fails with the reset time in its message; neither is deferred. **`api_key`:** the engine adds no retry; the Claude CLI retries rate-limit errors itself (`CLAUDE_CODE_MAX_RETRIES`). **Claim comment:** a resumed command claims its run in a new comment (`deferred-resume`, the oldest claim wins) that the deferral comment links to, instead of replacing the deferral comment, which keeps its record.

**Issue:** #338.

**Decision (2026-12-19).** Resume option (a) of A-1: from the reconcile that `harness.yaml` already runs every 15 minutes, which needs no CI change in onboarded repositories. With O-1, the deferral is a run outcome: the gate sits in `Service.runAgent`, a run the gate holds and a real stop return the same typed error, and `/ai resolve-conflicts` written on a pull request is deferred on its ticket and resumed from the ticket's job.

**Problem.** With `auth.mode: oauth_token`, a run that meets the subscription's 5-hour usage limit fails. The ticket gets `ai/failed` and a person must `/ai retry` after the reset. Runs that had made progress lose it.

**Evidence.** 6 of the 14 failed runs, $13.05 lost: #307 (implementer, $5.81 after 102 turns), #268 (implementer $6.83, then again at $0), #303 (reviewer), #263, #220. The engine has no handling for it today (no match for "usage limit" in `internal/`).

The issue added an open question: resume from the reconcile that `harness.yaml` already runs every 15 minutes, which needs no CI change in onboarded repositories, rather than from a new schedule in `agents.yaml`. It also noted that a new `deferred` outcome in the usage record would break older readers, which accept only `ok` and `failed`.

**Proposal.**
- Recognise the CLI's usage-limit result (error subtype or message, and the reset time when the CLI gives it) in `internal/agent/claude.go`, and return a typed error (`agent.ErrUsageLimit` with `ResetAt`).
- In dispatch: do not mark `ai/failed`. Edit the "⏳" comment to "paused until <reset time> (usage limit)", and leave a hidden marker `<!-- ai-harness:deferred until=<RFC3339> agent=<name> -->`.
- Before starting any run, skip it when a deferral is pending, so the next jobs don't hit the limit again.
- Resume deferred runs once the reset has passed. Two options:
  - Preferred: a scheduled trigger of the agents workflow (cron every 30 min) that runs `harness dispatch --resume-deferred`.
  - Or: the sweep (`internal/dispatch/sweep.go`) resumes them on the next job.
- With item 7, resume the CLI session instead of starting over.

**Where.** `internal/agent/claude.go` (result parsing), `internal/dispatch/work.go` (failure path), `internal/dispatch/sweep.go` or a new `deferred.go`, `cmd/harness` (flag), `.gitea/workflows/agents.yaml` (schedule).

**Onboarded repositories.** A CI change (the schedule) for onboarded repositories: a `docs/releases.md` entry. The engine cannot push it itself (D13); it goes through `/ai apply-ci`, or each repository edits its copy.

**Acceptance.**
- A run that meets the usage limit leaves the ticket without `ai/failed`, with a comment giving the reset time.
- No agent starts on that repository before the reset.
- After the reset, the run starts again with no command from a person.
- The usage record marks the run `deferred`, not `failed`, and the digest counts it apart.
- With `auth.mode: api_key`, a rate-limit error is retried with backoff in the same job.

**Size.** M.

### 3. Pass the task on stdin

**Status: done** in #309 (PR #310). `internal/agent/claude.go` sends the task on stdin, the agent prompt goes in a file (`--append-system-prompt-file`), and every task is bounded to 256 000 bytes and cut in a set order (#313–#316). #303, the ticket that failed with this error, has since been merged (PR #306).

**Problem.** The task goes on the command line (`-p <task>`, `internal/agent/claude.go:51`). After a few review rounds it exceeds the OS argument limit, and the run fails before Claude starts.

**Evidence.** #303: `fork/exec claude: argument list too long`, and the ticket is still `ai/failed`.

**Proposal.** Run `claude -p` with the task on stdin (the CLI reads the prompt from stdin in print mode), and keep `--append-system-prompt` for the agent prompt. Add a test with a task over 2 MiB using the fake CLI of the agent tests.

**Where.** `internal/agent/claude.go` (`Args`, `Run`), its tests; an opt-in real-CLI test (`HARNESS_CLAUDE_IT=1`).

**Acceptance.**
- A task of any size up to the context limit reaches the agent.
- `/ai retry` on #303 runs.

**Size.** XS.

### 4. Decide by default: architect and implementer

**Status: done** in #373 (PR #375). A top-level `questions: ask|decide` key of `project.yaml` (`project.Config.Questions`, `Decides()`) sets the question policy of the refiner, the architect and the implementer; the default stays `ask`. `Service.agentFor` applies it whenever it resolves a state's agent (`internal/dispatch/questions.go`): under `decide` it swaps `prompts/implementer-ask-first.md` for `prompts/implementer-decide.md` (so In Progress on `feature@4..9`, its review fix rounds and `/ai resolve-conflicts`, with no new workflow version), appends `prompts/architect-decide.md` to the architect and `prompts/refiner-decide.md` to the refiner, and under either setting appends `prompts/questions.md`, the question layout and how to read `ok`, to the architect and the implementer. The 📐 report lists `(decided)` TD-n first and no longer lists an option a decision names; `/ai fix TD-n: O-m` in Architecture is checked against the design and refused, at no cost, when it names an unknown ID; the question comment of the refiner, the architect and the implementer ends with "Reply `ok` to take every recommendation.", and a plain `ok` reaches the agent with a note that it took every recommendation; the reviewer checks each D-n. It departs from the proposal below in four places. **Alias:** `refinement.questions` is not an alias of `questions`: it keeps covering the refiner alone, so a repository that opted in for its refiner sees no change in its architect and implementer, and both keys must agree when both are set. **This repository:** ai-harness keeps `refinement.questions: decide` in this change, so only its refiner decides; it switches to a top-level `questions: decide` in a change of its own, once the published `:main` images accept the key, as for `refinement.challenge` in item 12. **Digest:** the count of questions per agent stays with item 14. **Where:** "ask first" is swapped on `feature@4..9`, not only `feature@6..9`, and `bug@1` Fix keeps `prompts/fix.md`, gaining only the question layout.

**Issue:** #373.

**Decision (2026-12-19).** Refinement (decided by the refiner under `refinement.questions: decide`): two set keys must hold the same value (A-1); the `ok` line goes on the questions of the refiner, the architect and the implementer only (A-4); a plain `ok` is the whole reply, in any case, with one trailing `.` or `!` (A-5); the implementer decides on `feature@4..9`, not in `bug@1` Fix (A-6); `/ai fix TD-n: O-m` takes any agreed TD-n and any O-n the design names, under either setting (A-7), and records the swap as a person's choice (A-8); the engine does not refuse a design with an open option or a report without "Decisions taken" (A-10); a later round's decisions go in its own report (A-11); a D-n is overturned with `/ai fix` in review (A-12); a D-n against the policy is a `question (blocking)` of the reviewer (A-13).

**Decision (2026-12-19).** F-5 (b), chosen by a person's `ok` to the implementer's question: `refinement.questions` covers the refiner only, and only the top-level `questions` reaches the architect and the implementer. This replaces A-2, and changes A-3, EC-18, AC-3 and AC-4 accordingly.

**Decision (2026-12-19).** O-1 of the design, chosen the same way: the engine picks the rules in `Service.agentFor`, and one shared `prompts/questions.md` holds the question layout; the refiner keeps its own layout (`Suggestion:`) in the shared part of `refiner.md`, so the refine-ticket skill does not change.

**Problem.** Only the refiner has a decide mode (`refinement.questions: decide`, `harness/prompts/refiner-decide.md`). Two agents still stop for decisions a person then hands back to them:
- The architect may never record its own recommendation as a decision ("Your own recommendation is never a decision", `harness/prompts/architect.md`). Every designed ticket therefore costs two architect rounds and a person's pick, and when a design leaves an option open, the implementer asks again.
- The implementer asks before it starts (`harness/prompts/implementer-ask-first.md`), after the ticket was refined, maybe challenged, approved and maybe designed.

**Evidence.**
- #362 (2026-12-19): the architect's first round recorded no decision and recommended O-1. After `/ai approve`, the implementer stopped before any change with 7 questions ($0.51). 4 of them came with no recommendation, and 3 repeated points the architect had left to a person (O-1, F-4, F-5). Answering them took `/ai back`, a comment and a second architect round ($1.29).
- 3 of the 12 implementer questions were an architect's open option; each time the person picked the recommendation (#293, part of #294 and #268).
- Both real conflicts (#263, #278) were settled with the agent's recommendation.
- In about 6 of the 8 refiner question rounds, the person took the suggestions. Many replies read "go with your suggestions", "(a)", "O-2".

**Proposal.** One question policy for every agent, taken from `refiner-decide.md`:
- Ask only about a goal too unclear to state, a threshold neither the ticket nor the code gives, or a choice that is costly to reverse and that nothing in the ticket or the code favours. Costly to reverse means stored data or a format, a migration, a command, a flag or a configuration key, tokens, permissions, the CI handoff, a published workflow version.
- Settle everything else and record it in a form a person can overturn by letter or ID:
  - **Architect.** When no person chose an option, record the recommended one as `TD-n (decided)`, with the rejected options kept under their O-n IDs. `/ai fix TD-n: O-2` swaps it. Ask only under the policy above.
  - **Implementer.** Replace "ask first" with "decide and record". Settle an open point, list it in the report under "Decisions taken" (`D-n`: the point, the option, the rejected ones, the reason), and the reviewer and the person see it in the PR. A binding TD-n is still never overturned without asking.
  - **Reproducer.** Unchanged: it asks only when it cannot reproduce.
  - **Every question that is still asked** gives lettered options and the agent's recommendation, and ends with "Reply `ok` to take every recommendation". The engine reads `ok` as that answer. On #362, 4 of the implementer's 7 questions had no recommendation.
- The engine lists decided points first in the report, as it does for the refiner, so a person reviews them at a glance.
- Settings: generalise `refinement.questions` to a `questions: ask|decide` key for every agent, and keep `refinement.questions` as an alias. Item 5 replaces both with the involvement level.

**Where.** `harness/prompts/architect.md` (+ `architect-decide.md`), `implementer.md`, `implementer-ask-first.md` (replaced by `implementer-decide.md`), `internal/project` (key), `internal/dispatch/design.go` (`/ai fix TD-n: O-m`), the report builders, `docs/usage.md`.

**Workflow versions.** `on_enter` of `in-progress` names `prompts/implementer-ask-first.md` in `feature@6..9`: a published version is immutable, so the prompt choice must be made by the engine from the setting, not by a new prompt path in the workflow. If a new prompt path is needed, publish `feature@10` (with item 6).

**Acceptance.**
- In decide mode, an architect round with no human choice writes a complete design, with decided TD-n and their alternatives, and no `NEEDS_INPUT`.
- `/ai fix TD-2: O-3` takes O-3, updates what depends on it, and keeps every other ID.
- The implementer asks only under the policy above; its report has a "Decisions taken" section the reviewer checks.
- The digest counts questions per agent (#14) so the effect shows.

**Size.** M.

### 5. An involvement level, set in `project.yaml` and per ticket

**Status: done** in #422 (to main: PR #427), with #6, in three parts: `/ai approve --start` (#428, PR #432), the `autonomy` key and the `--autonomy` record (#430, PR #437), and the engine-made moves under `auto` with `bug@2` (#438, PR #441). ai-harness itself does not use it yet: that is #22.

**Problem.** Today a person's involvement is scattered:
- one repository-wide key for the refiner (`refinement.questions`);
- human gates at every move (approve, then start);
- a bug-flow Confirm gate even when the engine has already proven the test fails.

Nothing says "this ticket can go straight to a PR", and nothing says "I want to steer this one closely".

**Evidence.** `/ai start` is the second most used command (19): a second gesture right after `/ai approve` (17) that adds no decision.

**Proposal.**
- One key, `autonomy: guided | standard | auto`, in `.ai-harness/project.yaml` (default `standard`).
- A per-ticket override from a command flag, for example `/ai refine --autonomy auto` or `/ai approve --autonomy guided`. It is recorded and checked like a `--budget` record: only from a person allowed to command agents, and never from text in the ticket or an agent's report.

| | guided | standard (default) | auto |
|---|---|---|---|
| Questions (all agents) | ask | decide (#4) | decide (#4) |
| Refinement → next state | `/ai approve` | `/ai approve` | automatic when the design verdict is "not needed" and the round has no `cut`, no `escalate` and no question; otherwise `/ai approve` |
| Architecture → Todo | `/ai approve` | `/ai approve` | automatic when the design has no open risk for a person |
| Todo → In Progress | `/ai start` | `/ai start`, or `/ai approve --start` | automatic |
| Bug: Confirm → Fix | person | person | automatic once the engine has seen the test fail |
| Review → Done | person merges | person merges | person merges |

- Add `--start` to `/ai approve` (every level): approve and start in one command. On a split, it starts every part that nothing blocks, as `/ai start` on the split ticket does.
- In `auto`, the engine-made moves need new `event:` transitions (`event:auto_approved`, `event:auto_started`), hence a new workflow version (`feature@10`, `bug@2`).
- Merge stays manual at every level.

**Where.** `internal/project` (key, compatibility with `refinement.questions`), `internal/dispatch/approve.go`, `move.go`, `reproduce.go`, a record like the budget record (`internal/dispatch/override.go`), `harness/workflows/feature/v10.yaml`, `bug/v2.yaml`, `internal/nextactions`, `docs/usage.md`, `docs/releases.md`.

**Acceptance.**
- `auto` on a ticket with a "not needed" verdict and a clean refinement round goes from Refinement to a PR in review with no human command.
- `guided` asks every question and never moves a ticket by itself.
- A forged autonomy record (in an agent's report, or from a user not allowed) is ignored.
- `/ai approve --start` approves and starts in one command.

**Size.** L. **Depends on** #4.

### 6. Backlog before Refinement: the board of `feature@10`

**Status: done** in #429 (PR #431), merged into main with #5 by PR #427. ai-harness stays on `feature@9` until #22.

**Problem.** Every new issue starts the refiner on Opus at high effort, about $1–2, even for an idea nobody will build. The person cannot file a ticket without starting work. The Feature board also differs from the flow agreed in the evaluation (2026-12-18, from the flowchart a person proposed): a ticket enters at Refinement, and no column holds an idea that is filed but not yet wanted.

**The agreed board.**

```mermaid
flowchart LR
  BL[Backlog] -->|/ai refine| RF[Refinement]
  BL -.->|/ai design: refiner first if never refined| AR[Architecture]
  RF -->|/ai design| AR
  AR -->|/ai refine| RF
  RF -->|/ai approve| TD[Todo]
  AR -->|/ai approve| TD
  RF -->|/ai approve with a split| SP[Split]
  AR -->|/ai approve with a split| SP
  TD -->|/ai back| BL
  TD -->|/ai start| IP[In Progress]
  IP -->|implementer| IR[In Review]
  IR -->|reviewer, or /ai fix| IP
  SP -->|parts done| IR
  IR -->|merge, by a person| DN[Done]
```

| Column, in board order | Label | Agent on entry | In the proposed flowchart |
|---|---|---|---|
| Backlog | `status/triage` (shared with the bug workflow's Triage) | none | Backlog |
| Refinement | `status/refinement` | refiner | Refinement - product |
| Architecture | `status/architecture` | architect | Technical design - architecture |
| Todo | `status/todo` | none | the second Backlog (approved, ready to start) |
| In Progress | `status/in-progress` | implementer | Implementation |
| In Review | `status/in-review` | reviewer | Review |
| Split | `status/split` | none | Split |
| Done | `status/done` | none | Done |

Where the board departs from the flowchart, on purpose:
- **Approved tickets go to Todo, not back to Backlog.** One column for unrefined ideas and approved tickets would need another label to tell them apart, and would offer `/ai start` on ideas nobody refined.
- **In Progress → In Review stays automatic, and In Review → In Progress stays `/ai fix`**, not `/ai review` and `/ai refactor` (see [Decisions this plan does not change](#decisions-this-plan-does-not-change)).
- **The column names stay those of `feature@9`.** Versions that share a board contribute their columns (D11, `boardsync.BoardSpecs`) and the harness never deletes a column, so renaming them (Technical design, Implementation, Review) would leave the old columns on the Feature board for as long as `feature@9` tickets are open, and change every doc and reply that names a column. Decide this when writing the issue; recommendation: keep the names.

**Proposal.**
- Publish `feature@10`, with the states in the table's order:
  - new tickets land in **Backlog**, with no agent;
  - `/ai refine` moves a ticket to Refinement, and `/ai design` moves it to Architecture (refined first if it never was);
  - Todo → Backlog by `/ai back`.
- Reuse an existing status label for Backlog rather than adding one, as the bug workflow reuses `status/in-progress` for Fix: `status/triage`, column "Backlog". The rest is `feature@9`.
- Board order needs no new code: `SyncBoards` already orders a board's columns as the enabled version lists its states, then the columns only older versions have.
- A repository that wants today's behaviour keeps `feature@9`, or sets `autonomy: auto` (#5), under which a new ticket starts in Refinement.

**Where.** `harness/workflows/feature/v10.yaml`, `internal/boardsync` (a test of the Feature board's columns and of the shared `status/triage` description), the new-issue handling in `internal/dispatch`, `docs/usage.md` (the feature diagram and the column table), `docs/releases.md` (upgrade note; `.ai-harness/project.yaml` of this repository enables `feature: 10`).

**Acceptance.**
- A new feature issue on `feature@10` sits in Backlog with no run.
- `/ai refine` starts the refiner; `/ai design` on a ticket never refined starts the refiner, then the architect after approval.
- `/ai back` in Todo moves a ticket to Backlog, and no agent starts.
- The Feature board of a repository on `feature@10` shows the columns in the table's order, Backlog first; no column is removed while `feature@9` tickets are open.
- `feature@9` tickets keep their rules.

**Size.** M. **Depends on** #5 for the `auto` exception (can ship without it).

---

### 31. The image size check fails a pull request on its own growth, not the engine's

**Status: done** in #508 (PR #535).

**Problem.** The base runner image is mostly the harness binary, and its budget in `image/size-budgets` is a fixed size plus 10 %. Each feature grows the engine a little. Once the margin is gone, every open pull request that touches `cmd/`, `internal/` or `harness/` fails the `image` job at once, for growth it did not cause. A person sends each back with `/ai fix`, and each implementer raises the same budget line in its own pull request.

**Evidence.** 2026-12-21: three `/ai fix` in under 30 minutes for this one cause (PR #482 on #481, PR #486 on #485, PR #487 on #484). The budget was raised twice that day (`46e92e5`, `b5579c4` for #481; `cf7c88e` for #485); both commits say the engine grew by about 3.5 MB and the pull request's own code by a few KB. The binary is already stripped, so there is nothing cheap to cut. The pull requests that raised the line conflicted (`/ai resolve-conflicts` on PR #483).

**Proposal.**
- Fail on what a pull request adds: compare the image with the image of its base (`:main`, already published) and fail when it grows by more than a set amount, kept in `image/size-budgets`. Keep an absolute ceiling as a backstop, raised on purpose and rarely.
- Or budget the toolchain layers apart from the harness binary, so the binary's growth is reported and the toolchains keep a fixed budget.
- The message says which happened (this change grew the image, or the ceiling was reached) and what to edit.
- `image.yaml` changes go through `/ai apply-ci` (D13).

**Where.** `image/size-check.sh`, `image/size-budgets`, `.gitea/workflows/image.yaml` (handoff), the tests of `size-check.sh`.

**Acceptance.**
- A pull request that only grows the binary by a few hundred KB passes, even past the old margin.
- A pull request that adds a large layer fails, and the message names the growth and the file to edit.
- Two pull requests open at once do not both need to edit `image/size-budgets`.

**Size.** S.

### 34. Under `auto`, a clean refinement round that needs a design goes to Architecture by itself

**Status: done** in #552 (PR #556), which published `feature@11`, and #586 (item 40), with which ai-harness enables `feature: 11` in `.ai-harness/project.yaml` (every job runs a `:main` or `:main-go` runner image, which holds the version). Its tickets pinned to `feature@10` keep that version's rules.

**Problem.** Under `autonomy: auto`, a clean refiner round moves the ticket on only when its design verdict is `not needed` (item 5's table, which this item changes without rewriting it). With a `required` verdict, the ticket waits for a person's `/ai approve`, which decides nothing: the refiner and the challenger have settled the ticket, and the architect round has its own holds (questions, open risks, undecided options, a split).

**Evidence.** Ten tickets since #474 took a `/ai approve` right after a clean, challenged refiner round, each followed by the architect: #474, #480, #490, #491, #504, #505, #508, #510, #541, #542.

**Proposal.**
- Publish `feature@11`: `feature@10` plus Refinement → Architecture by `event:auto_approved`. Published versions are immutable, so `feature@10` keeps holding a `required` ticket.
- The engine's approval out of Refinement goes where `/ai approve` would send the ticket: the design target on a `required` verdict, Todo otherwise. Every other hold of the move to Todo stays (a question, a split, an open challenge finding, a ticket `/ai design` sent there). The `Depends on` lines are checked at the move out of Architecture, as after `/ai approve`.
- `harness validate` refuses an event that leads out of a state to more than one target, except `auto_approved` when one target is the state's `design_required` one.

**Where.** `harness/workflows/feature/v11.yaml`, `internal/workflow` (validation), `internal/dispatch` (`automove.go`, `refine.go`), `docs/usage.md`, a release note.

**Acceptance.**
- Under `auto` on `feature@11`, a clean refiner round with a `required` verdict moves the ticket to Architecture and the architect starts, with a 🤖 line that names the verdict.
- Under `standard` and `guided`, or on `feature@10`, nothing changes.
- A second run of the same round does not move the ticket again.

**Size.** M.

### 35. Release notes in one file per change

**Status: done** in #553 (PR #555). Each change adds `docs/releases.d/<issue>.md`; the cut gathers the notes into the release's section, so two pull requests that each add a note no longer conflict on `docs/releases.md`.

### 36. Under `auto`, the engine resolves a pull request's conflicts with its base

**Status: done** in #554, in three parts (#569, #570, #571); merged into main by PR #568. Under `auto`, a conflict of a part with its parent branch, or of a pull request with the trunk, starts the resolution without a person's `/ai resolve-conflicts` (8 such commands on 2026-12-23).

### 37. Under `auto`, a CI failure on the pull request's head starts one fix round

**Status: done** in #557 (PR #566). Under `auto`, one automatic fix round per failing head, with no `/ai fix`.

### 38. A scheduled cut opens the release pull request

**Status: done** in #558, in two parts (#561, #562); merged into main by PR #560. The `cut` workflow runs every Monday, an hour after the digest, picks the version from the notes waiting, and opens the release pull request; merging stays a person's act. Replaced on 2026-12-30: the workflow, now named `Release`, is started by hand with patch, minor or major and commits the release to `main` with no pull request, and the weekly run is gone, since it would publish with nobody looking.

### 40. ai-harness moves to `feature@11`

**Status: done** in #586 (PR #589). `.ai-harness/project.yaml` enables `feature: 11`; tickets pinned to `feature@10` keep its rules.

**Problem.** #34 published `feature@11`, but `.ai-harness/project.yaml` still enables `feature: 10`, so every new ticket of this repository that needs a design still waits for a `/ai approve` that decides nothing.

**Evidence.** 9 such approvals on 2026-12-23 (fourth round).

**Proposal.** `feature: 11` in `.ai-harness/project.yaml`, once every runner image the repository's jobs pull accepts the version (#22: they run `:main` and `:main-go`). Tickets pinned to `feature@10` keep its rules.

**Acceptance.** `make validate` passes; the next feature issue gets `workflow/feature@11`; a clean refinement with a `required` verdict reaches Architecture with no command.

**Size.** XS. **Depends on** #34 (done).

### 41. Under `auto`, a design risk that needs no decision does not hold the ticket

**Status: done** in #587 (PR #591).

**Problem.** Under `auto`, any list item of the design's "Risks and open questions" holds the ticket in Architecture (`designHolds`). The architect writes both questions a person must settle and risks it only records there, so a recorded risk costs a `/ai approve --start` that decides nothing.

**Evidence.** 5 designs held for a risk on 2026-12-23, each approved unchanged (#508, #510, #542, #558, #559).

**Proposal.** The architect marks each item `(decide)` or `(noted)`; only a `(decide)` item, or an unmarked one, holds the ticket. The move comment names the noted risks. Questions about tokens, permissions and CI workflows stay questions.

**Where.** `harness/prompts/architect.md`, `internal/dispatch/automove.go`, `docs/usage.md`.

**Size.** S.

### 42. Under `auto`, a proposed split whose decisions are all made goes ahead by itself

**Status: done** in #588 (PR #592). Under `auto`, a designed split of at most 5 parts (a fixed cap, no `project.yaml` key) that nothing else holds is approved and split through the same code as `/ai approve`, and its parts start as with `--start`; no new workflow version. A refiner's split still holds a ticket whose engine approval goes to Todo.

**Problem.** Under `auto`, a proposed split always waits for a person (#438), who approved every one as written on 2026-12-23. This reverses the earlier choice, on that evidence.

**Evidence.** 6 split designs approved unchanged: #505, #510, #542, #554, #558, #576.

**Proposal.** When a design proposes a split and no other hold applies, the engine approves it as `/ai approve` would, creates the parts and starts the first ones. A split over a cap of parts still waits. Under `standard` and `guided`, nothing changes.

**Where.** `internal/dispatch/automove.go`, the split creation of `/ai approve`, `docs/usage.md`.

**Size.** S. **Depends on** #41 (soft): most held splits were also held for a risk.

### 43. Under `auto`, an open challenger `escalate` or `cut` finding on a ticket that needs a design goes to the architect

**Status: done** in #593. Under `auto`, on `feature@11`, a refinement round with a `required` design verdict whose only holds are open `cut` or `escalate` findings moves to Architecture; the engine records the findings in a bot comment before the move, gives each architect round a section "Challenger findings to settle", and holds the designed ticket until a new decision or open risk cites each one. No new workflow version.

**Problem.** Under `auto`, an open `cut` or `escalate` finding holds a refined ticket in Refinement, even when the architect runs next and can settle it.

**Evidence.** 8 refinement rounds held for an open finding on 2026-12-23, each approved as written: #505, #508, #510, #541, #542, #554, #557, #558.

**Proposal.** Hand the open findings to the architect, which settles each by a decision, a `(decide)` risk or a question. A `not needed` verdict keeps the hold; `standard` and `guided` change nothing.

**Where.** `internal/dispatch/handed.go`, `internal/dispatch/automove.go`, `harness/prompts/architect.md`, `docs/usage.md`.

**Size.** L. **Depends on** #40, #41 (done).

### 46. Long descriptions and comments open on a TLDR, with the full text collapsed

**Status: done** in #602, and #609 adds the status marks: every line of an agent's TLDR starts with one mark of a fixed legend (✅ ❓ 👉 ⚠️ ❌), asked by the prompts and not checked by the engine. A refined or designed description opens on the refiner's or architect's TLDR, with the refined ticket, the design verdict, the design and the split in a collapsed "Full ticket" section; agent reports over 1,500 characters of visible text open on their lead line and TLDR, with the rest in a collapsed "Full report". Agents still get the full text without the TLDR, and old-layout descriptions keep working.

**Problem.** Descriptions and the agents' reports grew to 10 to 45 KB per ticket: a person scrolls through requirements and design before finding what changed and what is asked of them.

**Evidence.** #586, #588, #593, #594, #599: descriptions of 11.6 to 44.1 KB, and 2 to 5 bot comments over 4 KB each.

**Proposal.** A TLDR written by the agent, in the ticket's language, delimited by engine markers; the full text in a collapsed section the readers unfold before reading.

**Where.** `internal/dispatch/fold.go`, the report builders of `internal/dispatch`, `harness/prompts/`, `docs/usage.md`.

**Size.** L.

### 47. Next possible actions put the expected step first, and say what each action does and where the ticket ends up

**Status: done** in #603. The block opens with the step the labels and state expect; every command line gives its outcome (the state afterwards, the agent that runs there or that none does, and under `auto` the engine's next move); `/ai approve` names the target its routing chooses, from the same rule as the command; a comment's block names the state it was built for.

**Problem.** Every command of the block had the same weight, a move line named only its column, `/ai approve` named no target, the label advice was a second list, and a comment's block did not say which state it described.

**Where.** `internal/nextactions`, `internal/workflow` (`EngineMoves`), `internal/dispatch` (`routeApproval`, `ApprovalRoute`), `internal/boardsync`, `cmd/harness`, `docs/usage.md`.

**Size.** L.

## Tier 2: lower the cost of runs and raise their quality

### 23. Preflight: check the agent environment before a paid run, and smoke-test each runner image

**Status: done in the engine** in #474 (PR #479): `internal/preflight`, the gate in `runAgent` (a failure is `cannot_start` at no cost, naming the check) and `harness doctor`. It departs from the proposal in two places: the doctor runs in the `go` image only, since the base image runs no agent, and inside the image build job, before the push. The build job's `Doctor` step, a CI handoff of PR #479 that was not applied before its merge, landed in #506: each architecture's image is checked before it is pushed or re-tagged.

**Problem.** The harness changes its agents' environment often: the sandbox (#20), the run's base (#457), the subagents' tools. It learns that a change broke the environment only from the agents' `PROBLEM:` lines, one paid run at a time, and from the digest days later. A run in a broken environment either fails, or delivers code it could not build or test: the implementer on #461 wrote "I cannot build or run tests myself", and a reviewer then reviews untested code. Each fix so far was made by hand after the fact (PR #467, PR #470, #457, #461, #462, #468), and nothing stops the next one.

**Evidence.** Week of #463: 40 of the 58 `PROBLEM:` lines. The sandbox shell prefix made every Bash call fail with exit 127 in 8 runs of four agents (refiner, challenger, architect, implementer) on #445, #457 and #461, until PR #467. The `harness-scout` subagent started with no tools in 12 runs on 10 tickets (#468 still open). `make validate` lacked its base in 13 runs on 11 tickets, until #457. Unix sockets were refused in the check sandbox (2 runs, PR #470).

**Proposal.**
- A preflight, `harness doctor`, that runs with no Claude call, in the agent's own sandbox and through its shell prefix, in a few seconds:
  - the shell prefix runs `true`, and `git` works in the checkout;
  - the run's base, `HARNESS_BASE`, resolves (`git rev-parse --verify`);
  - the first word of each `checks` command of `project.yaml` is on the `PATH`;
  - each subagent an agent may spawn resolves to at least one tool;
  - the sandbox probe passes (`internal/sandbox` has one).
- `Service.runAgent` runs the preflight once per job, before the first run that costs money. On a failure, no agent starts in that job; the ticket gets a `cannot_start` failure that names the failed check, nothing counts against the budget, and the digest lists it under its own cause.
- After `image.yaml` publishes `:main` and `:main-go`, a CI job runs `harness doctor` in each image with the agent job's container options, so a broken image is caught before an agent uses it. Changing `image.yaml` goes through `/ai apply-ci` (D13).
- Keep it to checks that need no network and no Claude credential, so the preflight cannot itself fail on a quota or a token.

**Where.** `cmd/harness` (`doctor`), `internal/sandbox` (the probe), `internal/agent` (the subagents' tools), `internal/dispatch` (the gate in `runAgent`, the `cannot_start` cause), `.gitea/workflows/image.yaml` (handoff), `docs/usage.md`, `docs/releases.md`.

**Onboarded repositories.** The preflight runs inside the existing agents job: no CI change. The image job is ai-harness's own.

**Acceptance.**
- With the shell-prefix bug of PR #467 put back, no agent run starts, and the ticket's failure names the shell prefix.
- With a subagent that resolves to no tools, or a base that does not resolve, the same, naming that check.
- A healthy job spends under 10 seconds on the preflight; a test holds that it makes no Claude call.
- The image job fails on an image whose preflight fails.

**Size.** M.

### 25. Give agents the whole ticket: size task parts against the task limit

**Status: done** in #458, split into #465 (size task parts against the task limit, PR #472) and #466 (let an agent read a part that is still cut, PR #477); merged into main by PR #464.

**Problem.** Fixed cuts, 32 000 bytes for a ticket and 6 000 for a pull request description, hid part of large tickets from the agents that plan and check them, well below the task limit of 256 000 bytes (#3).

**Evidence.** Week of #463: 5 `PROBLEM:` lines. #444's refined ticket was 78 762 bytes, and the refiner and the challenger read only its first 32 000 bytes; the refiner rebuilt the missing sections "from the architect's parts", so their wording may differ. The reviewer of #435 could not review the `digest.yaml` handoff patch, cut from the description at 6 000 bytes.

**Acceptance.** As in #458.

**Size.** M.

### 26. The implementer checks every acceptance criterion before it stops

**Status: done** in #481 (PR #482). On a ticket that defines AC IDs, the implementer's report has a `Coverage:` section, one line per AC-n; the engine asks once more in the same session when one is missing, then posts the report with the gap named. The reviewer starts from the list. Still to check, over the next four digests: whether `requirement` findings per reviewed ticket go down.

**Problem.** Among the classified blocking findings, a missed requirement is by far the most common. Each one costs a review round: an implementer fix run and another review. The Stop hook (#19) makes the implementer pass the project checks before it stops, but nothing makes it check the ticket's acceptance criteria.

**Evidence.** Week of #463: 127 blocking findings, of which 28 `requirement`, 9 `test`, 5 `design`, 3 `bug` and 82 not recorded. 49 review rounds asked for changes on 33 reviewed tickets. This week's mean run cost was ~$1.67 for the implementer and ~$0.76 for the reviewer.

A sample (2026-12-21) of the 23 `[requirement]` blocking findings in the reviews of 27 recent pull requests (#399 to #472): 7 are "no test holds AC-n", for behaviour that exists (#413 ×3, #440 ×2, #456, #469); 8 are real misses (FR-9 not built in #441, a docs header in #443, the Stop hook dead under the sandbox in #453, …); 6 are one scope mismatch repeated over two rounds (#437 says `Closes #430` but delivers only half of it, a split problem, not an implementer's miss); 2 are judgment calls (#439, #452). A coverage list catches the first group by construction, and an AC walk before stopping catches part of the second.

**Proposal.**
- The implementer's report gets a coverage list, one line per AC-n of the ticket (or of the part): the test that checks it, or why none can (a docs change, a manual step).
- Before it stops, the implementer walks each FR-n and AC-n against its own diff, so the list is the result of a check, not a summary.
- The engine reads the ticket's AC IDs and asks once more, as for a missing `COMMIT:` line, when the list leaves one out. It does not judge the answers.
- The reviewer starts from the list, and raises a `requirement` finding only where an entry is wrong or missing.

**Where.** `harness/prompts/implementer.md` (and its decide and ask-first variants), the implementer's report parser in `internal/dispatch`, `harness/prompts/reviewer.md`, `docs/usage.md`. Score it with `harness eval --agent implementer` (#16) before and after.

**Acceptance.**
- An implementer report that leaves out an AC gets one more request that names it.
- Over the next four digests, `requirement` findings per reviewed ticket go down, and the implementer's cost per run does not rise by more than the review rounds it saves.

**Size.** S. **Depends on** #19 (done).

### 29. `/ai fix` on a failing pull request gets the CI failure

**Status: done** in #505, in two parts: the port's reads (#516) and the CI failure in `/ai fix` and the reviewer's task (#517); merged into main by PR #515. Sized M: the forge port reads only a run's status (`Runs.Run`), so both adapters need a read of a commit's runs, their jobs and a job's log. Decided in refinement: the log tails of all failed jobs share 12 000 bytes in a task, spent on the failed step's output without the per-line timestamps.

**Problem.** When CI fails on an agent's pull request, the person writes `/ai fix` and has to paste the failure, because the implementer cannot read the CI run. Its own sandbox may not reproduce the failure: the tests can pass there and fail in CI.

**Evidence.** #435 (PR #440): `/ai fix the unit tests fail, fix them`; the implementer reported "The '/ai fix' request gives no failing output, the tests pass in this sandbox, and I can't read the CI run's log." 25 `/ai fix` in the week of #463.

**Proposal.**
- When a fix round starts on a pull request whose head commit has a failed status, the engine reads the failed job of that run and adds to the fix task the job's name, the failed step and the tail of its log, cut to fit the task limit (#25).
- The same for the reviewer, so it does not approve a change whose CI failed without saying so.
- Reading the log goes through the forge port (a role for run logs, in the conformance suite), never through a token given to the agent.

**Where.** `internal/forge` (a run-log read, the conformance suite), `forge/gitea`, `forge/github`, `internal/dispatch` (the fix task), `docs/usage.md`.

**Acceptance.**
- `/ai fix` on a pull request whose CI failed: the task holds the failed step and the end of its log.
- On a pull request whose CI passed or is still running, the task does not change.
- The conformance suite reads the log of a failed run (`FORGE_IT_RUN_FAILURE`).

**Size.** S, or M if neither adapter can read a job's log yet.

### 30. Hold `/ai start` on a ticket whose declared dependency is still open

**Status: done** in #490 (PR #494).

**Problem.** The engine holds a part of a split until its blockers are closed (#249), but not a top-level ticket that names another ticket it needs. Under `autonomy: auto` (#22) the engine starts tickets by itself, which makes this matter more.

**Evidence.** #445 (plan item 20, part 2) was moved to In Progress while #444, the part 1 it builds on, was not merged; the implementer reported "the ticket's own dependency (#444) isn't merged into the branch".

**Proposal.**
- The refiner writes a `Depends on #n` line when a ticket needs another one; the engine records it as it records a split's blockers.
- `/ai start`, `/ai approve --start` and the engine's own start under `auto` refuse while a recorded blocker is open, with its number, as for a part; the reconcile starts the ticket once its last blocker closes (#253).
- Optionally, read the forge's own issue dependencies as blockers too.

**Where.** `harness/prompts/refiner.md` (the line, inside `shared:`, then `make skill`), the refine report parser, `internal/dispatch` (the blocker check of a split, reused), `docs/usage.md`.

**Acceptance.**
- `/ai start` on a ticket that depends on an open ticket is refused, and the reply names the blocker.
- When the blocker closes, the ticket starts with no command.

**Size.** S.

### 7. Resume the session on a check retry and after max turns

**Status: done** in #362 (parts' PRs #369, #370, #371, into the parent branch; merged into main by PR #364), built in three parts: the agent contract (#365, PR #369: `Result.SessionID`, `Request.Resume` and `Request.MaxTurns`, `*TurnLimitError` and `*ResumeError`), the per-segment usage records and the readers that count a resumed run once (#366, PR #370), and the resumes in `Service.runAgent` with the docs (#367, PR #371). A run of any agent that stops at its turn limit is resumed once with half its `max_turns`, rounded up, when it has a session id, the ticket's spend is below its budget, the ticket is not paused and the job deadline is far enough. The second attempt of `resolveAndCheck` and of `stateRun.attempts` resumes the latest call's session, and falls back cold. It departs from the proposal below in three places. **Reserve:** a turn-limit resume needs at least 5 minutes left before the job deadline (`ResumeReserve`), not only time left. **Report retry:** the report retry of the refiner, the architect, the refiner's amend run and the challenger resumes too, not only the implementer's check retry. **Message:** the resumed segment gets "Your run stopped at its turn limit. You have <N> more turns: continue the task where you left off and finish it. Only if you cannot finish in <N> turns, report what is left.", since with the proposed "finish, or report what is left" the measured model only reported.

**Problem.** When a project check fails, the second attempt (`internal/dispatch/work.go:446`, `MaxAttempts = 2`) is a fresh `claude -p` that gets only `FixTask(failed, output)`. It has none of the first run's context, re-reads the code, and has no idea what it changed or why. A run that stops at max turns loses all its work.

**Evidence.** #268: an implementer run stopped at 81 turns, $8.55, nothing kept. Check retries never showed up as review blockers (the loop works), but each pays for a cold start.

**More evidence (2026-12-19).** Building item 2 lost two more implementer runs at the 80-turn limit, $15.33 with nothing pushed: #338 (run 10728, 81 turns, $8.80) had written all its code and passed the existing tests; #347 (run 10988, 81 turns, $6.53) had written its code and tests and was running `go test ./...`, with only the docs and the report left. Both were started again from zero. As a stopgap, ai-harness raised `agents.implementer.max_turns` to 120 in its `project.yaml` (PR #352): a run that reaches the limit still loses everything. Item 2's deferred runs also start over after the reset; resuming them across jobs needs the session to outlive the job, which this item leaves out.

**Issue:** #362. It resumes once after the turn limit for every agent, with half the agent's `max_turns`, and leaves resuming across jobs out of scope.

**Decision (2026-12-19).** A-2: the resumed segment's turn limit is half of `max_turns`, rounded up, so at least one turn is left.

**Decision (2026-12-19).** A-4: every turn-limit resume checks the ticket's budget, `/ai ask` and line threads included, which read the budget and the spend only at a turn-limit stop.

**Decision (2026-12-19).** A-5: at most one turn-limit resume per run, which is not an attempt of `MaxAttempts`; check-retry resumes stay within `MaxAttempts`, so a failed check after a turn-limit resume is still fixed in the same session.

**Decision (2026-12-19).** A-6: a resumed run counts as one run in `harness stats`, the digest and `roundCost`, and each segment's cost counts once.

**Decision (2026-12-19).** A-7: every segment's record carries the run's final outcome, and its reset time when the run is deferred.

**Decision (2026-12-19).** A-9: a resumed run has one footer, with the totals of all segments and a `resumed ×<n>` part before the turn count.

**Decision (2026-12-19).** A-10: only a UUID is accepted as a session id, since an id starting with `-` would read as a flag.

**Decision (2026-12-19).** A-11: a resumed segment gets the agent's full `timeout`, bounded by the job deadline, as any call.

**Decision (2026-12-19).** TD-1: the turn-limit resume, the check-retry resume and its cold fallback live in `Service.runAgent`, the one place every run starts, with a resume gate per run (`resumeGate`) that knows the budget, the spend, the pause and whether the run used its resume; `internal/agent` only reads the session id, runs `--resume` and returns typed errors.

**Decision (2026-12-19).** TD-2: a turn-limit resume needs at least 5 minutes left before the job deadline (`ResumeReserve`); with less, or once the deadline has passed, no resume runs and the failure names the job deadline. This replaces A-3.

**Decision (2026-12-19).** TD-3: the report retry of `stateRun.attempts` (refiner, architect, the refiner's amend run, challenger) resumes the session of the latest call too, with today's retry task and the same cold fallback. The reproducer and `resolveMoved` stay out. This replaces A-8.

**Decision (2026-12-19).** TD-4: a segment's record carries the optional field `"resume":"turn_limit"|"check_retry"` besides the `-r<n>` suffix of its run id; records stay `"v": 1`. This settles A-12.

**Decision (2026-12-19).** TD-5: measured on the CLI: `--max-turns`, `num_turns` and the tokens of `usage` count per call, while `total_cost_usd` and `modelUsage` (tokens and cost per model) cover the whole session, so the engine counts only what a resumed call added to them (corrected in #717, on the measurement of #612); a resume of an unknown session ends with `error_during_execution` and no turn, which is a failed resume; sessions are stored per working directory, so a resume runs in the same checkout. This settles A-13 and A-14.

**Decision (2026-12-19).** TD-6: the resumed segment's message asks the agent to go on ("continue the task where you left off and finish it"), and to report what is left only if it cannot finish in its turns.

**Decision (2026-12-19).** TD-7: the item is built in three parts, the agent contract, the per-segment records and the resumes in dispatch with the docs, the third after the other two.

**Proposal.**
- Keep the CLI session id of each run (the stream-json result carries it).
- On a check retry, a conflict-marker retry or a missing `COMMIT:` line: run `claude -p --resume <session>` with the fix message, in the same job, while the prompt cache is warm.
- On max turns: resume once with a raised turn limit and the message "you reached the turn limit: finish, or report what is left", within the job deadline and the budget.
- The usage record keeps one run id per resumed segment, so the digest counts each once.

**Where.** `internal/agent/claude.go` (`--resume`, session id in `Result`), `internal/dispatch/work.go`, `internal/usage` (segments), the agent tests with the fake CLI; an opt-in real-CLI test.

**Acceptance.**
- A failed check is fixed in the same session; the task of the retry holds only the failure.
- A max-turns stop is resumed once and either delivers or fails with what it did.
- Cost per retry drops (cache reads), visible in the records.

**Size.** M.

### 8. Tell agents their limits

**Problem.** An agent does not know its turn limit, its time limit, or the job deadline. The blog calls this "hidden resource signals": Claude cannot pace itself against a limit it cannot see. Implementers ran 80–102 turns and hit max turns or the usage limit mid-way.

**Decision (2026-12-20).** The ticket budget stays out of the task, unlike the proposal below. The engine checks the budget only before a run starts or resumes, and never stops a run partway on it, so an agent has nothing to pace against; and an agent that sees a small budget tends to stop early (the blog's "undersized budget"). The section gives the call's turns and its time (the smaller of the agent's timeout and the time left before the job deadline) only. #378 added it to every call `runAgent` starts and the line to each prompt; #384 added it to the task of a turn-limit resume, with that segment's turns and time.

**Proposal.**
- Add a short "Limits of this run" block to every task: turns, timeout, the time the job deadline leaves, and the ticket's budget left (dollars).
- Give the real values only. No countdown theatrics, no warnings to hurry.
- One line in each prompt, under "How your tools work": what happens at each limit (the engine stops the run; nothing is pushed).

**Where.** The task builders in `internal/dispatch` (`context.go`), `harness/prompts/*.md` (one line each).

**Acceptance.** Every task holds the four values. A test checks the block for each agent.

**Size.** S.

### 9. A round-aware reviewer, and a scorecard only for a person

**Status: done** in #377 (PR #382). The review task names the round and the cap; the review marker records the reviewed head (`head=<sha>`); from round 2, a "Previous review" section gives the previous blocking findings and the commits since, with the trunk's kept out, and falls back to a full review when the recorded commit is missing (`internal/dispatch/prevreview.go`). A `changes` review below the cap has no scorecard and no required praise; an approval, or a review at the cap, keeps the full format.

**Problem.** The reviewer is 33% of spend.
- **Round 2 and later start from zero.** It re-reviews the whole change from scratch: the prompt has nothing for a second round.
- **Every review carries human-facing rituals:** a 5-dimension scorecard that by its own rule "never decides the verdict", at least one praise, and a badge for every requirement. That holds even when the only reader is the implementer agent.

**Evidence.**
- Its `changes` reviews mostly found real bugs (~12 of ~27) or missing tests (6): it is worth keeping on a strong model.
- Its median run is $1.08 on Opus, against $0.17 on Sonnet.

**Proposal.**
- **Later rounds.** The task gives the previous review's blocking findings and the diff since that review. The reviewer:
  1. checks each previous blocking finding: resolved or not;
  2. reviews the new diff;
  3. re-checks only the requirements the new diff touches, listing the others as "unchanged since round r".
- **Agent-facing reviews** (verdict `changes` in rounds 1 and 2): section A and the blocking requirements only, with no scorecard and no mandatory praise.
- **The review a person reads** (an approval, or round 3): the full format, with the scorecard, the requirements and the praise.

**Where.** `harness/prompts/reviewer.md`, `internal/dispatch/review.go` (task: previous findings, diff since the last reviewed commit), `docs/usage.md` (The review).

**Acceptance.**
- A round 2 review lists each round 1 blocking finding as resolved or open.
- A `changes` review in rounds 1–2 has no scorecard.
- Approvals keep the full format.
- Reviewer cost per round 2+ drops (records).

**Size.** S.

### 10. Delegation off by default; trim its prompt text

**Problem.** Delegation is on by default, with two subagents (`harness-scout`, `harness-patcher`) and a "Delegation" section in five prompts. Opus 5.5 almost never uses it. The definitions and the prompt text are paid for on every run.

**Evidence.** 1 of 57 recorded runs used a subagent ($0.03). The blog: offer a subagent, don't mandate one; avoid fixed roles.

**Proposal.**
- Set `defaults.delegation: off` in `harness/claude.yaml`.
- Remove the "Delegation" sections from `refiner.md`, `architect.md`, `challenger.md` and `reviewer.md`.
- Keep `harness-scout` offered to the implementer only (`delegation: on` in `implementer.yaml`), for long test output, with one sentence in its prompt.
- Retire `harness-patcher` (`delegate_patches`).
- Keep the tier code: it costs nothing when off.
- Revisit with #16 data.

**Where.** `harness/claude.yaml`, `harness/agents/*.yaml`, `harness/prompts/*.md`, `internal/agent/delegation.go` (patcher), `docs/usage.md` (Delegation), `docs/releases.md`.

**Acceptance.**
- Footers show `delegation off (catalog)` except for the implementer.
- No prompt mentions subagents except the implementer's.
- The real-CLI tests pass.

**Size.** S.

### 11. Trim the refinement template and the prompt rituals

**Status: done** in #388 (PR #391). The refiner lists only the NFR categories that apply and names the others on one line, without reasons. Its acceptance criteria check behaviour instead of restating an FR or an EC. The Bash rule (one command per call, no chaining, pipes or redirections) is written once, in `prompts/bash.md`, which the engine appends to every agent's prompt. The skill is regenerated. Still to check, from the digest: whether refined tickets got shorter with no rise in `/ai fix` after refinement.

**Problem.** The templates ask for exhaustive walks whatever the ticket:
- the refiner writes all eight NFR categories, each "not applicable" one with its reason (accessibility, i18n on a Go CLI);
- it walks six edge-case classes per scenario.

The resulting tickets are long, and every later run (challenger, architect, implementer, each reviewer round) reads them again. The tool paragraph ("one command per Bash call, no pipes…") is repeated in every prompt. This is the blog's "fixed process guidance" and "verification ritual" pattern.

**Proposal.**
- **Refiner.**
  - NFRs: list only the categories that apply. Drop the "not applicable" lines, or keep one line naming the skipped categories.
  - Edge cases: keep the classes as a checklist to think with, not as sections to fill.
  - Keep the IDs, the Given/When/Then and the traceability: those carry value downstream.
- **Reviewer.** Covered by #9.
- **Tool paragraph.** Check whether the pinned CLI (2.1.339) still refuses a compound command whose parts each match an allow rule. If not, drop the paragraph; if so, keep it in one shared include rather than in five copies.
- **Run the audit.** Run the blog's `/claude-api prompt-audit` on `harness/prompts`, and fold in its findings that #16 confirms.

**Where.** `harness/prompts/refiner.md` (inside the `shared:` block: `make skill` regenerates `skills/refine-ticket`), the other prompts, `docs/usage.md` (The refinement template).

**Acceptance.**
- A refined ticket lists only the NFR categories that apply.
- The skill is regenerated.
- The digest shows refined-ticket length or refiner output tokens going down, with no rise in `/ai fix` after refinement.

**Size.** S.

### 12. Run the challenger only on risky tickets

**Status: done** in #334 (PR #336). `refinement.challenge` takes `off | risky | on` (`project.ChallengeMode`). The proposal below said to make `risky` what `on` means; instead `on` keeps a challenge on every round, a missing key stays `off`, and `risky` is a third value a repository chooses. Under `risky`, `stateRun.notRisky` (`internal/dispatch/challenge.go`) skips the challenge of a round whose refiner report gives no `required` verdict and whose written description holds no split, after the budget check, with the `outcome=skipped` marker and a reason line. ai-harness switches its `project.yaml` to `risky` in a change of its own, once the published `:main` images accept the value: done, `.ai-harness/project.yaml` sets `challenge: risky`.

**Problem.** With `refinement.challenge: on`, each refinement round costs up to three Opus runs at high effort before a person reads it: the refiner, the challenger, and the refiner again to apply the amends. The blog finds intermediate review steps add cost without accuracy, and puts review at the final completion check.

**Evidence.** Too little data: one challenge (#307: 5 amends applied, $1.95 plus the amend run).

**Issue:** #334.

**Decision (2026-12-19).** `on` keeps its meaning, a challenge on every round, so no repository that sets it sees a change on upgrade. `risky` is a value a repository chooses; ai-harness sets it. A round is risky when the refiner's design verdict is `required` or the ticket has a split, the refiner's or a kept architect split. On a workflow version with no design verdict, only a split counts.

**Proposal.**
- Replace `refinement.challenge: on|off` with `on | risky | off`. `risky` challenges a ticket only when the refiner's design verdict is "required" or the ticket has a split.
- Decide whether to keep it from the digest's "`/ai fix` after a challenged refinement" count (#14), compared with unchallenged rounds, after a month.

**Where.** `internal/project`, `internal/dispatch/challenge.go`, `docs/usage.md` (The challenger).

**Acceptance.** With `risky`, a ticket with a "not needed" verdict and no split is not challenged, and the report says why in its one-line challenge status.

**Size.** XS.

### 13. An explicit effort for every agent

**Status: done** in #331 (PR #333). `harness/claude.yaml` sets `defaults.effort: medium`, the default of the pinned CLI 2.1.339 for every model alias (a real run, `output_config.effort` of its requests, OAuth, 2026-12-19). The four definitions keep no `effort`, and `TestShippedAgentsNameAnEffort` (`internal/agent`) fails when a shipped agent resolves to none.

**Problem.** The implementer, reviewer, reproducer and assistant have no `effort` set: they take the CLI's default. A CLI upgrade (pinned in `harness/claude.yaml`) can change it silently, and with it the cost.

**Issue:** #331.

**Decision (2026-12-19).** Set `defaults.effort` in `harness/claude.yaml`, not `effort` in each agent definition. Since #1 (#324), `claude.defaults.effort` in a repository's `project.yaml` reaches only the agents whose definition sets no effort. An effort in every definition would cut that lever off.

**Proposal.**
- Set `defaults.effort` in `harness/claude.yaml` to the pinned CLI's current default, so nothing changes. Find it from the CLI, and write the value and its source in the comment.
- The implementer, reviewer, reproducer and assistant keep no `effort` of their own and inherit it.
- If the CLI's default differs by model, set `effort` only in the definitions whose model's default differs, with the reason.
- Mention effort in the `cli.version` comment, the CLI-bump checklist.
- Tune each agent with #16, not by hand.

**Where.** `harness/claude.yaml`, a catalog test, `docs/usage.md` (Limits), `docs/releases.md`.

**Acceptance.**
- Every run's "⏳" line, footer and usage record name an effort.
- A test checks that every shipped agent resolves to a non-empty effort.
- `claude.defaults.effort` in a repository still reaches the four agents.

**Size.** XS.

### 21. The design's altitude: decisions bind contracts, paths are a map

**Problem.** The architect names "the packages, types and interfaces to change or add, as paths" (`harness/prompts/architect.md`), and its designs come out explicit down to the files. Only the TD-n bind: the implementer follows them (`implementer-decide.md`, `implementer-ask-first.md`) and the reviewer treats the rest of the design as background (`reviewer.md`). But a TD-n worded as "edit file X" makes the file list binding, and the reviewer then blocks any departure from it. A design is written from a read-only reading of the code, so some of its details are wrong; its paths go stale as the parts of a split land; and an implementer, more so a cheaper one (#17), may follow a wrong plan rather than question it. Raised in #17's discussion (2026-12-20).

**Proposal.**
- First, check the TD-n of about five recent designs for file-level wording, to size the problem.
- Architect: a TD-n states a contract: an interface or signature that crosses a package, a data format, an invariant, a behaviour, the test strategy. It never makes a file or a function's location an obligation unless the location is the decision (a layering rule, a leaf package). The paths in "Architecture" are a starting map.
- Implementer (both prompts): departing from the non-binding parts of the design needs no question. Record it as a D-n marked `(departs from the design)`, with the reason. A binding TD-n still needs a question.
- Reviewer: unchanged.

**Where.** `harness/prompts/architect.md`, `implementer-decide.md`, `implementer-ask-first.md`, `docs/usage.md` (the design).

**Acceptance.**
- A new design's TD-n state contracts, not file edits.
- An implementer that puts a change in another file than the Architecture section names records a D-n, and the reviewer raises no blocking finding for it.

**Size.** XS.

**Status: done** in #389 (PR #392). `architect.md` has a TD-n state a contract and bind a location only when the location is the decision, with the reason, and calls the paths of the Architecture section and of `Components:` a starting map. Both implementer prompts depart from the map without a question and mark each departure `(departs from the design)`: a D-n under decide, a list line of the report under ask. `TestPromptsBindContractsNotPaths` holds the phrases; `TestImplementerDepartsFromTheMapIntegration` holds a real departure. The three recent designs (#338, #362, #377) sized it: 6 of their 18 TD-n named a file, path or function, and no blocking review finding in their 12 pull requests cited a TD-n for where code was put.

---

### 32. Check concurrent code with the race detector before merge

**Status: done** in #509 (PR #519): a race job on the amd64 runner.

**Problem.** `CLAUDE.md` asks for `make test-race` before pushing code with concurrency. Agents cannot run it, since the `go` runner image has no C compiler and the race detector needs cgo, and CI does not run it. A change to concurrent code is checked for races only if a person runs it by hand.

**Evidence.** #466 (implementer): "`go test -race` cannot run in this environment (cgo is disabled)". #490 (reviewer): "cgo is disabled and there is no `gcc`, so the race check the design asks for could not be done."

**Proposal.**
- Run `make test-race` in CI (`ci.yaml`), on pull requests that change Go code. It holds for people's changes too and adds nothing to the image. A CI change, so through `/ai apply-ci` (D13).
- The alternative, a C compiler in the `go` image, costs image size (#31) and helps only when an agent thinks to run it.
- Update `CLAUDE.md` and the `internal/makefile` test that matches the Makefile to CI.

**Where.** `.gitea/workflows/ci.yaml` (handoff), `Makefile`, `internal/makefile`, `CLAUDE.md`.

**Acceptance.**
- A pull request that adds a data race fails a required check that names it.
- The Makefile and CI still agree (`internal/makefile`).

**Size.** S.

### 33. Tell the person who merges which opt-in test suites a pull request needs and did not run

**Status: done** in #510, in five parts (#526 to #530); merged into main by PR #525.

**Problem.** Some tests are opt-in because they need what an agent run lacks: a Claude login and the network (`make test-claude-it`), or `bwrap` with user namespaces (`make test-sandbox-it`). `CLAUDE.md` says when each must run. In agent runs nobody runs them, and the only trace is a `PROBLEM:` line deep in a run comment, so a change to agent definitions or to the sandbox can be merged with the tests that cover it never run.

**Evidence.** #468 (implementer, 3 runs): the `HARNESS_CLAUDE_IT=1` tests could not run. #474 (implementer): the sandbox test could not run, "so AC-7 was not measured". #497 (reviewer): the real-CLI tests need a login, "and TD-5 changes how agent output is neutralised".

**Proposal.**
- The engine works out from a pull request's changed paths which opt-in suites apply, from rules kept once in the repository (for example in `project.yaml`, so an onboarded repository can declare its own), and lists them in the pull request's Next possible actions block, with each command, until a person records them run or dismisses them.
- The reviewer names the suites that apply and did not run as a non-blocking note.
- Not proposed: running them in CI with the Claude credential, since a branch's code would run with it before review (D13).

**Where.** `internal/project`, `internal/nextactions`, `internal/dispatch`, `harness/prompts/reviewer.md`, `.ai-harness/project.yaml`, `docs/usage.md`, `docs/releases.md` if a key is added.

**Acceptance.**
- A pull request that changes `harness/agents/implementer.yaml` lists `make test-claude-it` as a person's step; one that changes only `docs/` lists nothing.
- The line goes away once a person records the suite as run, or dismisses it.
- A repository with no rules sees no change.

**Size.** S, or M with validated rules in `project.yaml`.

## Tier 3: make the harness improve itself

### 27. Let the retro run and the image job check the doctor: apply #440's and #479's CI handoffs, and list unapplied CI handoffs

**Status: done.** #440's `digest.yaml` handoff was applied by a person on 2026-12-22, and #479's `image.yaml` one in #506 (PR #507). The rest is #491 (to main: PR #495), in four parts: the missing-credential message (#496, PR #500), the digest's list of unapplied handoffs of merged pull requests (#497, PR #501), `/ai dismiss-ci <digest>` (#498, PR #502), and a line for a waiting handoff in the block of a merged pull request (#499, PR #503). The first retro run is due with the digest of 2026-12-28.

**Problem.** The weekly retro (#18) has never run. The CI handoff of `.gitea/workflows/digest.yaml` in PR #440 (the Claude credential, the `agent` runner, the `main-go` image, a 55-minute timeout) was never applied, and the pull request is merged, so `/ai apply-ci` can no longer apply it and its next-actions block no longer lists it. Nothing else reminds anyone. The failed retro's message also blames a user-level secret, which is not the cause.

**Evidence.** The retro comment on #463: 0 turns, "the CLAUDE_CODE_OAUTH_TOKEN secret is not available to this repository (a user-level secret does not reach organisation repositories)". `digest.yaml` on main passes only `AI_BOT_TOKEN`. The message comes from `internal/agent/claude.go`.

**More evidence (2026-12-21).** The same happened to #474 (PR #479): its `image.yaml` step, which runs `harness doctor` in the build job before the push, was a CI handoff that was not applied before the merge. Its test, `doctorstep_test.go`, skips while the step is missing, so nothing fails. Two forgotten handoffs out of the last few merged ones.

**Proposal.**
- Now, by a person: apply the `digest.yaml` change of #440's handoff in a pull request of its own, as was done for #279 (`ci: apply the CI changes handed over in #279`), then check the next Monday's digest. The `image.yaml` change of #479's handoff has landed, in #506.
- The missing-credential message says what the engine sees: the variable is empty in this job, so the workflow does not pass it, or the secret does not reach the repository. It names `docs/onboarding.md` for both.
- The digest lists, under "Waiting for a human", the CI handoffs of merged pull requests that were never applied, with the pull request and the file (the `cihandoff` package already tells applied from unapplied).

**Where.** `.gitea/workflows/digest.yaml` (by a person), `internal/agent/claude.go` (the message), `internal/digest` and `internal/cihandoff` (the list), `docs/usage.md`.

**Acceptance.**
- The next digest's retro comment shows a run with turns, and either an issue or `RETRO: none` with a reason.
- A merged pull request with an unapplied handoff shows in the digest until a person applies the change.
- A test holds the new message.

**Size.** XS. **Depends on** #18 (done).

### 28. Digest numbers to trust: budget raises, budgets of the time, reviewer runs

**Status: done** in #504, in three parts (#512, #513, #514); merged into main by PR #511. Decided in refinement: each run's usage record stores the ticket's budget when the run starts, a new optional field; older runs fall back to the newest accepted `--budget` record or refusal, else today's budget, marked as today's.

**Problem.** The retro (#18) and the model and budget choices (#17, #24) read the digest. Some of its numbers are wrong or misleading.

**Evidence.** Digest #463:
- **"Added ~$-14.00" for 30 budget raises.** `Service.BudgetRaises` (`internal/dispatch/outcomes.go`) measures the first raise against `baseBudget()`, today's base of $20, so a `--budget 8` given when the base was $5 reads as a $12 cut.
- **27 of the 52 "failed" runs are refusals at the budget**: runs that never started and cost nothing. They are counted in Failed, per repository and per agent.
- **The Spend against budget table gives today's budget** ($20) to tickets that ran under $5, such as #121 to #307.
- **237 reviewer runs for 122 reviews** (49 rounds that asked for changes, 73 approvals, 23 failed runs): the table does not say what the other runs are (report retries, resumed segments, reviews of fix parts).
- 82 of 127 blocking findings have no class and 21 of 52 failures no cause. Expected for runs before #397 and #398, but no check says that none comes from a later run.

**Proposal.**
- Measure a raise against the budget in force when it was given: the previous accepted record, or the budget a refusal named just before it. When that is unknown, count the raise without an amount. Never show a negative "Added".
- ~~Count refusals at the budget apart from the failed runs.~~ Done with #24 (#485, PR #486).
- Give each ticket in the spend table the budget in force at its last run.
- Explain the reviewer's run count in the table (or count report retries and segments as one run, as #7 does for resumes).
- Count findings without a class and failures without a cause apart for runs written by an engine that records them, so a regression shows.

**Where.** `internal/dispatch/outcomes.go`, `internal/stats`, `internal/digest`, `docs/usage.md` (Statistics).

**Acceptance.**
- On the comments of #463's week, "Added" is not negative, and Failed no longer includes the 27 refusals.
- A test with a record given under a $5 base and read under a $20 base gives the raise from $5.

**Size.** S. **Depends on** #14 (done).

### 14. Outcome signals in the digest and `harness stats`

**Status: done** in #390 (parts' PRs #399, #405, #404, into the parent branch; merged into main by PR #395 after two review fix rounds, #408 and #411), built in three parts: the Outcomes table of `harness stats --by outcome` and the digest, per agent and per ISO week (#396: question rounds, questions and `ok` rounds; budget raises and the dollars added; runs refused at the budget; review rounds, approvals, fix rounds and grants; a person's commands by verb, refused ones included), the cause of a failed run in the usage record (`cause`) and the failed runs by cause (#397), and a class tag on each blocking review finding, counted by class (#398). It departs from the proposal below by leaving out four signals: human commits on an `ai/*` branch and edits of the pull request, pull requests closed without merging and reverts of agent commits, the time from approve to merge, and departures from a design. Take them up when the retro agent (#18) or a model question (#17) needs them.

**Problem.** The harness records cost well (usage records, `harness stats`, the weekly digest with its Refinement and Challenges tables), but not whether a run's output was good. Without outcome signals, nothing tells a prompt or model change that helped from one that hurt.

**Proposal.** Add per agent and per week:
- **Questions answered with the agent's suggestion.** The share of question replies that only pick the agent's suggested option. The engine knows each question's suggestion; it reads the reply's letters. This measures unnecessary questions; today it is close to 100%.
- **Budget raises** (`--budget` records) and budget stops.
- **Blocking findings by class.** A short class tag on each `issue (blocking)` in the reviewer's output: `bug`, `test`, `requirement`, `check`, `design`, `ci-handoff`, `sandbox`.
- **Human commits** on an `ai/*` branch before merge, and whether a person edited the PR.
- **PRs closed without merging**, and reverts of merged agent commits (a `Revert "…(#n)"` commit on the default branch).
- **Deferred and failed runs by cause** (with #2).
- **Time from approve to merge**, and the person's commands per ticket.
- **Departures from a design.** On a designed ticket, the implementer's D-n marked as departing from the design's non-binding parts (#21 adds the mark), and the reviewer's blocking findings that cite a TD-n. Many departures say the design is too detailed or wrong; none at all, on a cheaper implementer (#17), may say it follows a wrong plan without question.

**Where.** `internal/stats`, `internal/digest`, `internal/usage` (fields in the record where the engine knows them at run time), `harness/prompts/reviewer.md` (class tag), `docs/usage.md` (Statistics).

**Acceptance.**
- `harness stats --by agent` gives each signal.
- The digest has an "Outcomes" table.
- Records written before the change still parse.

**Size.** M.

### 15. A `PROBLEM:` line: agents report harness problems

**Status: done** in #421 (PR #426). Every agent may end its reply with up to five `PROBLEM: <one line>` lines. The engine removes them from every reply before a report reader, a posted comment or a later task sees them, and keeps them in the run's own usage record (`problems`), whatever the outcome. `harness stats --by problem` and a Problems section of the digest list them grouped by exact text, with the agents and links to the runs. `harness eval` removes them before scoring. Left out: fuzzy grouping, and any notice on the ticket.

**Problem.** An agent that meets a problem with its environment or task has no channel for it: no Docker (#216), timings it cannot measure (#231), a fix part that did not carry the review text (#295). It either asks a person, fails, or works around it silently. The blog recommends exactly this tool for unattended harnesses: the reports reveal harness problems.

**Proposal.**
- Any agent may end its reply with `PROBLEM: <one line>` lines, before or after its report: a missing tool, a refused command it needed, missing context in the task, a broken premise.
- The engine strips them from the posted text and stores them in the usage record (`problems: [...]`).
- The digest lists them grouped, with links to the runs.
- A problem never fails a run.

**Where.** `harness/prompts/*.md` (one line each, in "Limits"), the report parsers in `internal/dispatch`, `internal/usage`, `internal/digest`.

**Acceptance.** A run that writes `PROBLEM: go version is refused` has it in its record and in the next digest, and not in the ticket comment.

**Size.** S. **Depends on** #14 (soft: the digest section).

### 16. `harness eval`: replay closed tickets with a candidate configuration

**Status: done** in #394 (parts' PRs #406, #413, #415, #414, into the parent branch; merged into main by PR #400 after a review fix round, #418). `harness eval --agent reviewer|refiner|implementer` (and `make eval`) replays the original runs of one agent on the closed tickets of `harness/eval/set.yaml` with a candidate `--model` and `--effort`, in a scratch directory, with no forge token, and never writes to the forge. The reviewer is scored by its recall of the original's confirmed blocking findings, the refiner by its first round's questions against the original's, the implementer by the project checks on its change and its files against the merged pull request's. The report gives cost, turns and score per run, with totals for designed and undesigned tickets. `--dry-run` estimates the cost from the original runs, and `--max-usd` caps it. It departs from the proposal below in two places: the implementer is not scored by a reviewer's verdict, and the refiner's score has no share of questions answered with the suggestion (the Outcomes table of #14 gives it from live tickets).

**Problem.** Every model, effort or prompt change so far was decided by judgement. For example, the move of the implementer and reviewer to Opus raised reviewer cost about 6×, and its effect on quality is unknown. The blog: run evals before and after each harness change and compare score and cost.

**Proposal.** `harness eval --tickets 237,263,293,… --agent reviewer --model default --effort high`:
- For each closed ticket, check out the commit the original run saw, rebuild the original task from the ticket's history, and run the agent with the candidate configuration in a scratch directory.
- Never post or push anything.
- Score against what happened:
  - **Reviewer:** did it find the blocking findings the original review found (by class and location), and did it raise new ones that a person confirmed?
  - **Implementer:** do the project checks pass, and does the diff touch the files the merged PR touched? Optionally, the reviewer's verdict on the result.
  - **Refiner:** question count, and the share that the person answered with the suggestion.
- Report cost, turns and score per ticket and in total, as Markdown or JSON.
- Keep a frozen eval set of 15–25 tickets in `harness/eval/` (ids and expectations; #599 raised the bound to 35 to add small tickets for #17). Include designed tickets (those that went through Architecture), marked as such, so that a configuration is scored separately on tickets with and without a design (#17).
- Run it opt-in (`make eval`), before every prompt, model, effort or CLI-version change.

**Where.** `cmd/harness` (`eval`), a new `internal/eval`, reusing `internal/dispatch` task builders and `internal/agent`; `harness/eval/set.yaml`; `docs/usage.md` (Operator commands).

**Acceptance.**
- `harness eval` on 5 tickets with the reviewer on `default` and on `strong` gives a cost and a finding-recall per configuration.
- The report gives score and cost separately for designed and undesigned tickets.
- Nothing is written to the forge.

**Size.** L.

### 17. Model by ticket size and design: Sonnet where the work allows it

**Status: the mechanism is done** in #434 (PR #439): the refiner's `SIZE:` line and a `model_by_size` map that ships with no cells, so nothing changes until a cell is turned on after a `harness eval` run. What is left is turning on a cell, one at a time (see [Suggested order](#suggested-order)). #24 reuses the `SIZE:` line for the budget. In #599 the eval set grew with undesigned small tickets (`harness/eval/set.yaml`, #389 and the block marked #599; #506 left out as a CI handoff). In #601 a person ran `harness eval` with `default` and `strong` on those 9 tickets (2026-12-24) and decided per agent with the rule fixed there. **Cell on:** the implementer's `small: {model: default, effort: high}`: 9 runs under each model, checks 9 of 9 on both, files recall 36/38 on both, $4.17 against $8.62. **Cells off:** the reviewer's `small`, inconclusive, since only 1 of the 9 small round-1 reviews had a blocking finding (FR-3 needs 5 counted reviews, FR-5 needs 3; measuring it needs small tickets whose round-1 review had findings), and every other cell of both agents (`small_designed`, `medium`, `medium_designed`, `large`, `large_designed`). **Follow-up check:** the eval replays round 1 only, so compare review rounds and cost per small ticket in the digests by `size_cell`, and turn the implementer's cell off if rounds go up.

**Problem.** The implementer runs on Opus for every ticket: median $0.70, p90 $4.82. Small tickets (a flag, a message, a doc) do not need it. On Sonnet in Dec 15–16 the median implementer run was $0.38.

**Discussion (2026-12-20): does a design make a cheaper implementer enough?** The architect's designs are explicit, down to the packages, types and files to change. The question raised: once an architect has run, most of the thinking is done, so should the implementer run on a cheaper model, or should the architect stay more abstract, or should nothing change? The conclusion, for now: keep the implementer on `strong`, treat "has a design" as a second input to this item next to the size, and decide it with #16 rather than by judgement. The reasons:
- **Designed tickets are the hard ones.** Under `feature@9` the architect runs only when the refiner judges a design `required`. Lowering the model because a ticket was designed would put the riskiest tickets on the weaker model.
- **A design settles decisions, not execution.** The implementer's turns go to reading code, writing tests and fixing failed checks. The reviewer's `changes` reviews found ~12 real bugs and 6 missing tests out of ~27 (Evidence): implementation quality, which a good plan does not remove.
- **Review rounds cost more than the switch saves.** Sonnet saves about $0.32 per implementer run at the median. One extra review round costs an implementer re-run plus an Opus review (median $1.08), and nearly every ticket that hit the $5 budget had more than one round.
- **The planner/executor pattern fits a mechanical executor.** A strong model plans and a cheaper one edits (Aider's architect/editor mode, Claude Code's `opusplan`). It pays when the plan is near edit-level and the executor's job is mechanical. Our implementer also tests, debugs and fits the code to the repository's conventions. The mechanical part already goes to a cheaper model: the `harness-patcher` subagent (M-1).
- **Nothing measures it yet.** The move of the implementer and reviewer to Opus was not measured either (Evidence). This is one more model question waiting on #14 and #16, which raised their place in the suggested order.
- **The altitude of the design is a separate question.** A detailed design is useful as long as only its decisions bind. That is #21; a cheaper implementer makes it matter more, since a weaker model is more likely to follow a wrong plan.

**Proposal.**
- The refiner adds `SIZE: small|medium|large — <reason>` next to its design verdict (criteria: files touched, new types, contracts, tests to write).
- The implementer and reviewer models follow the size and whether the ticket has a design. Starting hypothesis, to be confirmed or refuted by #16: small → `default` at high effort; medium with a design → `default` at high effort if #16 shows the same check pass rate and review rounds as `strong`; large, and medium without a design → `strong`.
- `--model` and the involvement level (#5) still override.
- Turn it on only once #16 shows Sonnet's quality is enough on each cell it is turned on for.

**Where.** `harness/prompts/refiner.md`, the refine report parser, `internal/dispatch` (model choice, reading whether the issue holds a design block), `harness/agents/*.yaml` (a `model_by_size` map, with the design as a key), `docs/usage.md`.

**Acceptance.**
- A ticket refined "small" runs the implementer on `default` and the footer says why.
- A designed ticket follows its cell of the map, and the footer says the design counted.
- A person can force `strong` with `--model`.

**Size.** S. **Depends on** #16, and #21 (soft) before a designed ticket runs on `default`.

### 18. A weekly retro agent that proposes one harness change

**Status: done** in #435 (PR #440). Its first run, on #463, failed with 0 turns: the CI handoff of `.gitea/workflows/digest.yaml` (the Claude credential, the `agent` runner and the `main-go` image, a 55-minute timeout) had not been applied. It was applied on 2026-12-22 (#27); the first retro run is due with the digest of 2026-12-28.

**Problem.** The digest reports, but nobody acts on it until a person reads it closely. Recurring friction becomes a ticket only when a person notices it.

**Proposal.**
- A `retro` agent (read-only, strong model) runs in the digest job after the digest is posted. Its inputs:
  - the week's digest, including the outcome signals of #14;
  - the `PROBLEM:` lines (#15);
  - the failed and deferred runs with their errors;
  - the questions answered with the agent's suggestion;
  - the `/ai fix` comments after refinement and review;
  - the harness prompts and configuration.
- It opens **at most one** issue in ai-harness: the single change with the best expected effect, with its evidence (ticket numbers, counts) and a way to check it with `harness eval` (#16).
- The issue follows the normal flow: refinement, approval, PR, and a person merges.
- The agent never edits a prompt, the catalog or `principles.md` itself. When the `/ai fix` comments show a recurring preference, it may propose a `principles.md` line in its issue.
- With no change worth proposing, it opens nothing and says so in the digest.

**Where.** `harness/agents/retro.yaml`, `harness/prompts/retro.md`, `internal/digest` (run the agent, open the issue with the bot), `.gitea/workflows/digest.yaml` (unchanged trigger), `docs/usage.md`.

**Acceptance.**
- A digest week with recurring friction yields one issue with evidence and an eval plan.
- A quiet week yields none.
- The issue is labelled like any new feature ticket.

**Size.** M. **Depends on** #14, #15.

### 19. The completion loop inside the session (Stop hook)

**Status: done** in #423 (PR #433). #26 adds the acceptance criteria to what the implementer checks before it stops.

**Problem.** Today the engine checks after the agent finishes and starts a second run on failure (#7 makes it a resume). The blog's model is a completion check inside the session: the agent cannot stop until its completion criteria pass, with bounded retries. `/goal` is the CLI's way, but `--disable-slash-commands` turns it off.

**Proposal.**
- For the implementer and the reproducer, pass a settings file (`--settings`) with a Stop hook. The hook runs the repository's checks (for the reproducer: the `TEST:` command must fail) and, on failure, returns the failing check's output to the agent as the reason not to stop, at most N times (N = 2).
- The engine's own checks stay as the backstop before any push.
- Keep the hook script in the harness, not in the repository, so a repository cannot change it.

**Where.** `internal/agent/claude.go` (settings file, hook script path), a small `harness check-hook` subcommand the hook calls, `internal/dispatch/work.go` (the outer loop becomes a backstop), the real-CLI tests.

**Acceptance.**
- An implementer run whose first attempt fails `go vet` fixes it in the same session, and the engine's checks pass on the first try.
- After N failures, the run stops and the engine reports the failing check as today.

**Size.** M. **Depends on** #7.

---

### 39. Runs name the build that ran them

**Status: done** in #559 (PR #563). Outside a release, a run records `vX.Y.Z-dev.<commit>`, so the digest stops counting the current engine as an older one.

### 45. The change of a plan item updates its row in the plan

**Status: done** in #595. A ticket that names a plan item ("(plan item N)" in its title, or a "Plan item: N" line) updates the item's row and Status line in its own pull request, editing the row in place; for a split, the last part in build order does it. The rule is in [CLAUDE.md](../../CLAUDE.md#plan-items), and the reviewer blocks a pull request that lacks the update. The order of the Overview is restored from time to time, in a pull request that only sorts.

## Tier 4: unhobble the tools

### 20. Credential out of the agent's reach, sandbox, general Bash

**Status: done.** Part 1 is done in #444 (to main: PR #447; parts #448, #449, #450, and #455 for the review round): the check runner and agent Bash run in one engine sandbox (bwrap, an egress proxy, a seccomp filter), and the credentials stay out of the agents' reach. Its rollout broke the agent environment more than once (the shell prefix, the scout, Unix sockets, `make validate`): see #23. Part 2 is done in #445 (PR #459): general Bash for every agent in the sandbox, with `git commit`, `git push`, `curl`, `wget`, `WebFetch` and `WebSearch` still refused, and engine guards after each run that undo what an agent may not do.

**Problem.** The Claude credential sits in the agent's process environment, so the harness must deny `Read(//proc/**)` and keep Bash to a narrow allowlist (`go test:*`, `git log:*`…). Hence:
- no pipes, no `go version`, no `go doc`;
- one command per call;
- a paragraph in every prompt about refused commands;
- a per-language tool list for every onboarded repository.

The blog: prefer general tools with simple interfaces, and keep narrow ones only where they enforce a boundary. Here the boundary that matters is: no token, no network, no push.

**Proposal.**
- Move the credential out of the agent's reach. For example, the CLI talks to Anthropic through a local proxy that adds the credential, or it uses a credential helper that the sandboxed Bash cannot reach.
- Run Bash in Claude Code's sandbox, or in a container with no network but the proxy, the checkout as the only writable path, and no token in its environment.
- Then allow `Bash` broadly. Keep these denials:
  - `git push` and `git commit` (the engine commits);
  - network tools;
  - writes outside the checkout.
- `.gitea/` and `.github/` changes stay handed off (D13).
- Drop the tool paragraph from the prompts.
- Onboarding no longer needs a per-language allowlist.

**Where.** The runner image (`image/`), `internal/agent/claude.go`, `harness/agents/*.yaml`, `docs/onboarding.md`, a security review of the result, the real-CLI tests.

**Acceptance.**
- An agent can run `go version | head -1`.
- It cannot read the credential (a test tries `env`, `/proc/*/environ`, the proxy's config) and cannot reach the network except the proxy.
- The guardrail tests (`TestAgentRunsNeverApplyCIChanges`, and the others) still pass.

**Size.** XL.

---

## Decisions this plan does not change

- **The review stays automatic.** An explicit `/ai review` step between implementation and review would add a gesture with no decision. The reviewer is the best-value agent: most of its change requests were real bugs or missing tests. `/ai retry` already runs it again.
- **`/ai fix` keeps its name.** A `/ai refactor` command would suggest restructuring code rather than addressing a review.
- **Merging stays manual** at every involvement level. Agents never approve or merge (D6).
- **The regex-parsed report lines** (`COMMIT:`, `NEEDS_INPUT:`, `VERDICT:`, `SUBTICKET:`, `F-n`) stay. The sample had no parse errors.
- **The engine owns every write, and agents never get the forge token.**

## Suggested order

#1 to #16, #18 to #42 and #45 are done; #17's mechanism is merged, with only the implementer's `small` cell on (#601).

1. #40 first: one line of `project.yaml`, and it removes the most frequent `/ai approve` that decides nothing.
2. #41, then #42, which take the remaining approvals out of Architecture under `auto`; #42 leans on #41's marks.
3. Turn on the next cell of #17's map (the implementer's `small` is on since #601), one at a time, once a `harness eval` run compares `default` and `strong` on the eval set for it: the implementer is more than half of the spend.
4. Check what the done items changed in the next digests: the first retro run (#18, #27), fewer `/ai approve` per ticket (#22, #34, #40), no environment `PROBLEM:` lines that the preflight should have caught (#23), fewer budget raises (#24), fewer `requirement` findings per reviewed ticket (#26), no ticket started before its dependency (#30), no `/ai resolve-conflicts` or `/ai fix` that only pointed at a conflict or a failed job (#36, #37).
