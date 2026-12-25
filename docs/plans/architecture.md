# Plan: architect agent and Architecture state (`feature@6`)

Part of the design step ("Design before implementation") of #72, split into parts. This is the first part, #76. It has no earlier part. See also [refinement.md](refinement.md), whose machinery it reuses.

## Why

The refined ticket says what to build. It does not say how the change fits the code, which options were considered, or which of them the maintainers agreed. A split makes this worse: the parts of a closed parent link to a design that lives in a closed ticket, and nothing shows when the whole feature is done.

This part adds an optional design step between refinement and implementation, and keeps a split ticket open until its parts are done. The later parts make the architect own the breakdown, make the implementer and the reviewer follow the design, and close the parent when its last part is done (#79).

## Decisions

| # | Decision | Why |
|---|---|---|
| AR1 | **The state is `architecture`** (label `status/architecture`, column `Architecture`), not `status/design`. | A future UI designer agent keeps the word "design" for itself (A-1). |
| AR2 | **`feature@6` is `feature@5` plus `architecture` and `split`.** It keeps every `feature@5` transition. `v4.yaml` and `v5.yaml` do not change (D10). Only ai-harness enables it. | Published versions are immutable. A repository without `feature@6` gets nothing new (NFR-4). |
| AR3 | **Architecture is optional, and a human enters it by moving the ticket.** In Refinement, `/ai approve` still goes to Todo (A-2). `approvedState` takes the furthest of the later states a human may move to, so Refinement picks Todo over Architecture. This holds up to `feature@8`; `feature@9` reverses it (AR16). | `/ai approve` stays unambiguous, and the step stays optional. |
| AR4 | **A new capability, `can.design`,** exclusive with the others. The `architect` agent has the refiner's tools and denials, the `strong` model, 40 turns and 20 min (A-4). The ticket budget stays shared. | The architect only reads, as the refiner does. The engine writes the issue. |
| AR5 | **The design run reuses the refinement run.** `runReport` is the loop the refiner already had (one more attempt, `NEEDS_INPUT:`, stop on `ai/paused`); each agent gives it its own report check and delivery. | NFR-6: one machinery for reports. |
| AR6 | **The design lives in the issue body between `ai-harness:design` markers,** after the refined ticket and before the split and the original request. Writing it leaves every other byte as it was. A refiner run keeps the block (and does not show it to the model). | The implementer and the reviewer read one description. The refiner and the architect each own their part. |
| AR7 | **The report is `SUMMARY:` then `DESIGN:`.** The design has the A-3 template, with every section checked by the engine. The report comment lists the options still open (`O-n` items of the options section) and the requirements "not covered yet" (the coverage section). | A missing section is a malformed report, so it gets a retry (NFR-3). |
| AR8 | **A decision is agreed only when a human comment chose it.** `/ai fix O-2 …` carries the choice; there is no `/ai choose`. The prompt says so, and tells the architect to ask (`NEEDS_INPUT:`) on an unknown or conflicting choice. The engine cannot check this: it checks the template, not the reasoning. | One command carries feedback and choice (out of scope: a separate command). The human reads the cited comment in each TD. |
| AR9 | **A ticket that was never refined does not start the architect.** The engine posts one notice per entry and runs nothing. | An architect with no refined ticket would design from a guess (FR-20). |
| AR10 | **`/ai approve` in Architecture needs a design;** with no split it moves the ticket to Todo, even with options open (EC-6). | A human may accept a design with open questions. |
| AR11 | **A split keeps the parent open in `split`.** The workflow names it with `split_state` (A-17). `/ai approve` creates the parts, then moves the parent there with the `split_approved` event. A workflow with no `split_state` closes the parent as before. | The parts link back to an open ticket; the board shows the feature until it is done. |
| AR12 | **The parts of a designed ticket end with `Technical design: #<parent>`** (A-13). They are the refiner's parts, read by `parseSplit` and created by `createParts`, which skips a part whose title exists. They do not carry the design. | The design is read in one place, and a repeated approval creates no duplicate (EC-13, EC-24). |
| AR13 | **Only the engine moves a ticket into or out of Split.** `refinement → split` and `architecture → split` are by `event:split_approved`, `split → done` is by `event:parts_done`. The engine emits `parts_done` (`dispatch.PartsDone`, #90) when the last part closes: it comments, moves the parent to Done and closes it. A human may still close a parent by hand, which moves it to Done. A human's move by label is reverted like any move the workflow does not allow. `feature@8` adds `in-review → split` by `event:fix_part_opened` (`workflow.FixPartTarget`), also engine-only: a person's label move from In Review to Split is reverted. | EC-23, FR-33. |
| AR14 | **No agent runs in Split.** `/ai fix` and `/ai approve` reply with the parts; `/ai ask` still answers. | There is nothing left to rework on the parent. |
| AR15 | **Label and column sets follow the enabled version.** Board sync creates the labels of the versions up to the enabled one, as it already did for columns (D11). | Without it, a `feature@5` repository would get `status/architecture` and `status/split` as soon as `v6.yaml` was published (AC-5). |
| AR16 | **On `feature@9`, `/ai approve` in Refinement follows the refiner's design verdict (#263).** The refiner gives `DESIGN: required\|not needed — <reason>` in its report, and the engine keeps it in the body between `ai-harness:design-verdict` markers, where a person may edit or delete it. A "required" verdict sends the ticket to Architecture with the `design_required` event (`workflow.DesignRequiredTarget`), before any part of a split is created; any other verdict, or none, approves as before. Gated on the workflow version: `feature@8` and earlier neither ask for, write nor read a verdict. This reverses AR3 for `feature@9`. | The architect was almost never used: nothing sent a ticket to it. The verdict comes from the refiner run that already happens, and acts only on a person's approval. |

## Left out

- The architect's own split, and who writes it: the part "Architect owns the breakdown".
- The implementer and the reviewer following the design: "Implementer and reviewer follow the agreed design".
- Emitting `parts_done`, linking the parts as dependencies of the parent, and closing the parent when its last part is done: #79.
- A local Claude Code skill for the architect, other repositories than ai-harness, a UI designer agent, and a `/ai choose O-n` command.

## Checks

- Unit tests on the in-memory tracker: `internal/dispatch/design_test.go` (the design run, the body, the report), `internal/dispatch/split_test.go` (`/ai approve` and `/ai fix` in Architecture, Refinement and Split), `internal/boardsync` (labels and columns, reverted moves), `internal/workflow`, `internal/agent`, and `cmd/harness/published_test.go` (the published `feature@6` and `architect`).
- Real CLI, opt in (`make test-claude-it`): `TestArchitectDefinitionIntegration` asks the architect to create a file with `Write` or `Edit` and checks that it does not exist (NFR-1).
