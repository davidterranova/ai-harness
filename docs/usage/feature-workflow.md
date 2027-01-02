# How a feature ticket moves

[← Table of contents](../usage.md#table-of-contents)

The states of a feature ticket, and what sends it to the architect, to the designer or to another model.

## The feature workflow

New tickets use `feature@14`, the newest version, in this repository (the **feature** issue template, or no template). Its core is `feature@5`, which the table below describes; [Architecture and Split](split-tickets.md#architecture-and-split-feature6) adds an optional design step and a state for split tickets, [a split with a parent branch](split-tickets.md#a-split-with-a-parent-branch-feature7) merges the parts into one branch that is reviewed as a whole, `feature@8` turns changes requested on that branch's pull request into a fix part (see [Fix parts](split-tickets.md#a-split-with-a-parent-branch-feature7)), and `feature@9` has `/ai approve` send a ticket the refiner judged to need a design to Architecture (see [The design verdict](#the-design-verdict-feature9)). Later versions add [Backlog](#backlog-feature10), [an engine-made design move](#engine-made-design-move-feature11) and [the UX state](#the-ux-state-feature12).

**Reading the process diagrams.** The diagrams of a whole process (this one, [the bug workflow](other-workflows.md#the-bug-workflow) and [a split ticket](split-tickets.md#architecture-and-split-feature6)) borrow their notation from BPMN:

- a **circle** is the start or the end of the process;
- a **rounded box** is a task. It starts by naming who does it: you, an agent or the engine. A name in parentheses is the board column of the ticket from that task on; a box without one leaves the ticket in its column;
- a **diamond** is a decision, and each arrow that leaves it is labelled with an outcome;
- a **`/ai` command** on an arrow is the comment that takes that way.

The diagram below shows how a ticket of `feature@14` goes from a new issue to the merge, at the `standard` [involvement level](involvement-level.md#involvement-level).

```mermaid
flowchart TD
  S(("Start")) --> BL("You: open the issue (Backlog)")
  BL -->|"/ai refine"| RF("Refiner: asks its questions, then writes the refined ticket (Refinement)")
  RF --> OKR{"You: ticket right?"}
  OKR -->|"no: reply or /ai fix"| RF
  OKR -->|"yes: /ai approve"| UXQ{"UX verdict required?"}
  UXQ -->|"yes"| UX("Designer: designs the interface with you (UX)")
  UX --> OKU{"You: interface right?"}
  OKU -->|"no: reply or /ai fix"| UX
  OKU -->|"yes: /ai approve"| DQ{"Design verdict required, or sent from Architecture?"}
  UXQ -->|"no"| DQ
  DQ -->|"yes"| AR("Architect: proposes options, then records the decisions (Architecture)")
  AR --> OKA{"You: design right?"}
  OKA -->|"no: reply or /ai fix"| AR
  OKA -->|"no, the interface should change: /ai ux"| UX
  OKA -->|"yes: /ai approve"| SQ{"Split proposed?"}
  DQ -->|"no"| SQ
  SQ -->|"yes"| SP("Engine, implementer, reviewer and you: create, build and merge the parts (Split)")
  SQ -->|"no"| TD("You: decide when to start (Todo)")
  TD -->|"/ai start"| IP("Implementer: writes the change (In Progress)")
  IP --> PR("Engine: runs the checks and opens the pull request")
  PR --> RV("Reviewer: reviews the pull request (In Review)")
  SP -->|"engine: all parts done"| RV
  RV --> CQ{"Reviewer: changes requested?"}
  CQ -->|"no"| MQ{"You: merge it?"}
  CQ -->|"yes"| KQ{"Split ticket?"}
  MQ -->|"no: /ai fix or a review"| KQ
  KQ -->|"no"| IP
  KQ -->|"yes: a fix part"| SP
  MQ -->|"yes: merge"| DN(("Done"))
```

Step by step:

1. You open the issue. It waits in Backlog until you comment `/ai refine`.
2. In Refinement, the refiner asks its questions, then writes the refined ticket. Reply or comment `/ai fix` until it is right, then `/ai approve`.
3. When the UX verdict is `required`, the ticket goes to UX, where the designer writes the interface design with you. Reply or `/ai fix` to revise it, `/ai approve` to accept it.
4. When the design verdict is `required`, the ticket goes to Architecture, where the architect designs it. Reply or `/ai fix` to revise the design, `/ai approve` to accept it. When the interface should change, `/ai ux <what to change>` sends the ticket back to UX (step 3), and it returns to Architecture once you accept the new interface.
5. With a proposed split, the ticket goes to Split: the engine creates the parts, the implementer and the reviewer build and review them, and you merge them. When all are done, the engine moves the ticket to In Review (step 8).
6. Without a split, the ticket waits in Todo until you comment `/ai start`.
7. In In Progress, the implementer writes the change. The engine runs the checks, opens the pull request and moves the ticket to In Review.
8. The reviewer reviews the pull request. When it requests changes, or you do (`/ai fix`, or a review that requests changes), a single ticket goes back to In Progress, and a split ticket gets a fix part and goes back to Split.
9. Otherwise you merge, and the ticket is Done.

The diagram leaves out what happens inside Split, drawn in [Architecture and Split](split-tickets.md#architecture-and-split-feature6); the other moves by command (`/ai design` and `/ai ux` ahead of a verdict, `/ai refine` and `/ai back`); the moves made by hand on the board; the agents' questions, failed runs and [the review round cap](review.md#the-review); and the moves and merges the engine makes under `auto` ([Involvement level](involvement-level.md#involvement-level)). A ticket on an older version lacks the states that later versions added.

| Column | Label | What happens |
|---|---|---|
| Refinement | `status/refinement` | New tickets land here, and the **refiner** starts (read-only). It asks its questions first, all in one comment, if it cannot refine without guessing. Then it rewrites the description in the [refinement template](tickets.md#refine-and-approve-a-ticket) and keeps your original request, collapsed, at the bottom. Its report lists the assumptions to check. See [Refine and approve a ticket](tickets.md#refine-and-approve-a-ticket). |
| Todo | `status/todo` | Nothing. Approved tickets, and the parts of a split, wait here. |
| In Progress | `status/in-progress` | The **implementer** works on branch `ai/<number>-<title>`. Each time it tries to stop, the repository's checks run, and one that fails, then fails again at its second run, sends it back to work, at most 2 times per call ([the check at stop](limits-and-cost.md#the-turn-limit-and-retries)). The engine then runs the checks again (one retry if they fail), commits as `ai-bot`, pushes, opens a pull request that closes the ticket, and moves the ticket to In Review. |
| In Review | `status/in-review` | The engine runs the checks on the pull request branch, then the **reviewer** reviews it with their results (read-only; it checks each requirement of the ticket). See [The review](review.md#the-review). No blocking issue: a comment review, and the ticket waits for you. Changes needed: a review headed "changes requested", and the ticket goes back to In Progress (at most 3 [review rounds](review.md#the-review) by default, `limits.review_rounds`: the last round posts its review and stops for you). Gitea refuses "request changes" from a pull request's own author, so on the bot's pull requests that review is a comment. |
| Done | `status/done` | Merging the pull request closes the ticket, which moves it here. |

**Moves, and the command that makes each:** Refinement → Todo (`/ai approve`; on `feature@9`, a ticket whose design verdict is "required" goes to Architecture instead, by `design_required`), Todo → Refinement (`/ai refine`, to refine it again), Todo → In Progress (`/ai start`), In Progress → Todo (`/ai back`). In Review → In Progress is the reviewer's, or `/ai fix` (on `feature@8` with a parent branch, the engine moves the ticket from In Review to Split instead, by `fix_part_opened`; see [Fix parts](split-tickets.md#a-split-with-a-parent-branch-feature7)); In Review → Done is the merge. A move command changes the ticket only when its workflow version allows that move from the state it is in; otherwise nothing changes, and the reply lists the commands that work there. Any other move is reverted, with a comment listing the allowed moves.

The implementer first decides whether it can do the ticket without guessing, and asks all its questions before it changes any file.

### Diagrams

The refiner, the architect and the implementer draw a diagram as Mermaid source in a ```` ```mermaid ```` block, only where it eases understanding beyond the text; a change a sentence explains gets none. They pick the granularity that fits: architecture, components and their interactions, a flow or state machine, or a complex function. The refiner puts it in the Context section of the refined ticket. The architect puts it in the Architecture section of the design, and in an option where it shows how the options differ. The implementer adds one to the repository docs its change touches when the change makes one relevant, and updates every docs diagram its change makes wrong (a diagram in another format, such as ASCII art or an image, stays in its format). It may also put one in its report, which becomes the pull request description; it creates no docs file just to hold a diagram.

A diagram never replaces the text: each is preceded by a sentence saying what it shows. Each holds at most 5,000 characters of Mermaid source, which is what Gitea renders by default, and several small diagrams are preferred to one large one. When an agent leaves part of what a diagram depicts out to fit, the text next to it says what. When the engine cuts a text to fit a task (a ticket body, a design, a comment, or the pull request description given to the reviewer), the task says that it was cut, how long the text is and how much is shown.

The reviewer checks the docs diagrams a change affects. A docs diagram the change makes wrong, or with a Mermaid syntax error the reviewer can see, is an `issue (blocking)`; when it is in a file the diff does not touch, it goes in section B, tagged `[affected]`. A missing diagram where the change makes one relevant, and a docs diagram over 5,000 characters, are a `suggestion (non-blocking)`.

### The design verdict (`feature@9`)

On `feature@9`, the refiner also judges, in the run it already makes, whether the ticket needs a technical design before it is built. The verdict is **required** when the ticket does any of these, and **not needed** otherwise:

- it changes a port or interface contract, or crosses package boundaries;
- it adds stored data, a format or a migration;
- it adds a workflow version, state or label;
- it touches a security surface (tokens, permissions, the CI handoff);
- it has more than one viable approach, with different trade-offs against an NFR;
- it needs a split whose parts depend on each other.

**Where it is.** The engine writes the verdict and its one-line reason into the description, between `ai-harness:design-verdict` markers, after the refined ticket and before the design and the proposed split: `**Design:** required. <reason>`. The refiner's report states it; when it differs from the one the description held, the report says it changed, from what to what, and why. A report with no verdict, or with no reason, gets one more attempt, then the run fails (`ai/failed`) and the description is left alone. A question (`ai/needs-input`) leaves the verdict as it is. Each refinement judges again: the refiner sees the verdict in the description, as you may have edited it, and its new verdict replaces it.

**What `/ai approve` in Refinement does with it.**

- **"required"** (whatever its case): the ticket moves to **Architecture** (by the event `design_required`), and the architect starts. No part of a proposed split is created: the split stays in the description for the architect, and `/ai approve` in Architecture creates the parts. This holds with an architect's split too, and on a ticket that already has a design (the architect revises it). On a paused ticket no agent starts until `/ai resume`. `--model`, `--effort` and `--budget` apply to the architect's run. The reply gives the refiner's reason and the ways to skip the design.
- **"not needed", another value, or no verdict**: as before, the ticket moves to Todo, or its parts are created and it moves to Split; an architect's split is refused, as before. The reply says when the verdict is "not needed" that `/ai design` sends the ticket to Architecture anyway, and quotes any other value it read.

**Overruling the verdict.**

- **To skip a design** the refiner judged required: before `/ai approve`, set the verdict in the description to `not needed`, or delete its block. Once the ticket is in Architecture, the architect has started, and a status label moved by hand is reverted: `/ai stop`, then `/ai refine` to bring the ticket back to Refinement (no agent starts while it is paused), edit or delete the verdict, `/ai approve`, and `/ai resume` once it has moved on.
- **To get a design** the refiner judged not needed: `/ai design`.

A ticket migrated to `feature@9` has no verdict until its next refinement, so `/ai approve` moves it as before. Tickets on `feature@8` and earlier get no verdict: one typed into their description is ignored, and dropped at their next refinement.

### Backlog (`feature@10`)

`feature@10` is `feature@9` with a **Backlog** column first, for tickets that are filed but not wanted yet. A new ticket waits there, and no agent runs until a person sends it on, so filing an idea costs nothing. A repository gets it with `feature: latest` or `feature: 10` under `workflows.enabled` in `.ai-harness/project.yaml`. [`feature@11`](#engine-made-design-move-feature11) adds the engine's move from Refinement to Architecture under `auto`, with the same Backlog. This repository uses `feature@11` under `autonomy: auto`, so its new issues go straight to Refinement (see "A new issue under `auto`" in [Involvement level](involvement-level.md#involvement-level)), and only `/ai back` fills its Backlog; its tickets pinned to `feature@10` keep that version's rules.

| Column | Label | What happens |
|---|---|---|
| Backlog | `status/triage` | Nothing. New tickets wait here. `/ai refine` sends one to Refinement, `/ai design` to Architecture. |
| Refinement, Architecture, Todo, In Progress, In Review, Split, Done | as in `feature@9` | As in `feature@9`. |

`status/triage` is shared with Triage of the bug workflow: its description names both uses.

The diagram shows the moves of `feature@10` that people make with commands. It leaves out the moves made by hand on the board, the moves back from Architecture and Todo to Refinement (`/ai refine`), and what the engine does by itself under `autonomy: auto`: the `auto_approved` and `auto_started` moves ([Involvement level](involvement-level.md#involvement-level)), and the merge of a split ticket's part, which takes the part to Done ([The merge of parts](involvement-level.md#the-merge-of-parts)).

```mermaid
flowchart LR
  BL[Backlog] -->|/ai refine| RF[Refinement]
  BL -->|/ai design: refined before| AR[Architecture]
  BL -.->|/ai design: never refined, then /ai approve| RF
  RF -->|/ai design| AR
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

The commands in Backlog and Todo:

- **`/ai refine`** in Backlog moves the ticket to Refinement, where the refiner starts (on a paused ticket, once `/ai resume` is posted).
- **`/ai design`** in Backlog moves a refined ticket to Architecture, where the architect starts; a proposed split stays in the description for the architect. A ticket never refined (its description holds no refinement by the engine) goes to Refinement first, and the reply says so. The reply records the request, and `/ai approve` in that stay in Refinement then sends the ticket to Architecture (by `design_required`), whatever the refiner's design verdict, also after questions and answers. The request counts only for the stay it started: after `/ai refine` from Architecture, approval follows the verdict again.
- **`/ai back`** in Todo moves the ticket back to Backlog, and no agent runs. A part of a split moved back stays there when `/ai start` is posted on the split ticket.
- `/ai start` and `/ai approve` in Backlog are refused, nothing moves, and the reply lists `/ai refine` and `/ai design`.

### Engine-made design move (`feature@11`)

`feature@11` is `feature@10` plus one transition, **Refinement → Architecture** by `event:auto_approved`. Its states, labels, columns and board are those of `feature@10`, so enabling it changes no board. Under `autonomy: auto`, a refiner round that ends cleanly with a `required` design verdict sends the ticket to the architect with no `/ai approve`; on `feature@10` the ticket waits for your `/ai approve` ([Involvement level](involvement-level.md#involvement-level)). A repository opts in with `feature: 11` under `workflows.enabled` in `.ai-harness/project.yaml`; an engine older than the release that published it refuses the version. Under `guided` and `standard`, `feature@11` behaves as `feature@10`.

### The UX state (`feature@12`)

An optional state between Refinement and Architecture, for a ticket that changes the user interface. There the **designer** works on the interface with you: it asks its layout questions with text wireframes as options, then writes the screens, their states, their behaviour at phone width and its `UX-n` decisions into the description, between `ai-harness:ux` markers.

- **Getting there.** The refiner gives a UX verdict on `feature@12` (`UX: none`, `light` or `required`, a line of the design verdict block). On `required`, `/ai approve` in Refinement sends the ticket to UX, before any part of a split is created; under `auto` the engine does it by itself. `/ai ux` sends any ticket there from Refinement or Todo, and on `feature@14` from Architecture too. To say in the same comment what you want, write it after the command: `/ai ux <what to change>`, for example `/ai ux move the filter above the list`. The designer reads it with the discussion. To skip the state, set the `UX:` line to `light` or `none` before approving.
- **In UX.** Answer its questions in a plain comment, send feedback with `/ai fix`, and accept with `/ai approve`. The ticket then goes to Architecture or on, by its design verdict, unless it came from Architecture.
- **Back from Architecture** (`feature@14`). `feature@14` is `feature@13` plus one move, Architecture → UX by `/ai ux`, for when the technical design shows that the interface should change. The designer starts from the current interface design; the technical design and a proposed split stay in the description, untouched. Once the interface is accepted, by you or by the engine under `auto`, the ticket **returns to Architecture whatever its design verdict**, and no part of a split is created. The architect is then told to revise what the interface change affects, in each of its rounds until it delivers a design. `/ai design` in UX takes the ticket back sooner, with the same instruction. Going through Refinement (`/ai refine`) ends this: the ticket then leaves UX by its verdict. When the engine cannot read where the stay in UX began, nothing moves and the ticket says why: comment `/ai approve` again. An open ticket on an older version gets the move with `/ai migrate feature@14`.
- **Under `auto`, your answers are enough** (`feature@13` and later). `feature@13` is `feature@12` plus two engine-made moves, UX → Todo and UX → Architecture. A clean round that follows your answers to the designer's questions (`ok` included) moves on with no `/ai approve`, so you see the final interface on the pull request. A round that asked no question, or that follows `/ai fix`, still waits for you, and its report says why ([Engine-made moves under `auto`](involvement-level.md#involvement-level)). On `feature@12`, and under `guided` and `standard`, every round waits for you. To keep that under `auto`, set `feature: 12` in `.ai-harness/project.yaml`; `/ai migrate feature@14` moves an open ticket to the new rule.
- **Mock-ups.** With [the mock-up store](tickets.md#the-mock-up-store) configured, the designer can also draw pages you open from your phone: the engine publishes them and links them in the description and its report. Anyone who has a link can open it, and they are removed when the ticket closes.
- **Pictures in comments.** Set `mocks.render` in `project.yaml` to a command of the repository that renders a page to a PNG, called as `<command> <page.html> <picture.png> <width>`. Each mock-up is then rendered at 390 and 1280 px in the sandbox of the checks: the phone picture shows in the comment as a thumbnail, at most 200 px wide and 400 px high, up to 4 side by side, each with the mock-up's name, linked to its page, and a link to the desktop picture. A click on a thumbnail opens the full-size phone picture. Every mock-up link of the comment asks for a new tab, the thumbnail and the page named in a question included. GitHub is expected to remove that request, so a click there stays in the same tab (open the link in a new tab yourself to keep the ticket). The links in the description do not ask for one. The runner needs what the command needs, such as a headless browser. A picture that fails leaves the link and a warning.
- **Checked before you see them.** With both the store and `mocks.render` set, the designer renders its mock-ups itself first, at the same two widths, opens the pictures and fixes what is wrong before it asks or reports. It names a mock-up it could not check, or a fault it left, with a ⚠️ in its report or in its question. Its own pictures go to `.harness-pictures/` at the root of the checkout, which the engine removes when the run ends and never commits or publishes.
- **It binds.** The implementer and the reviewer get the agreed interface, and each part of a split holds an `Interface design: #N` link to it.
- **Afterwards.** The architect's task holds the agreed interface, and a later refinement keeps the block.

### Model by ticket size

Whenever the refiner gives a design verdict, it also gives the ticket's size, on a `SIZE: small|medium|large — <reason>` line of its report:

- **small**: one package, no new exported type, no change to a port, a stored format or a workflow, and few tests;
- **large**: it crosses package boundaries, adds or changes a port, a stored format or a workflow, or needs tests in several packages;
- **medium**: anything else.

The engine writes the size into the verdict block, on its own line after the design line (`**Size:** small. <reason>`), and the refiner's report states it. A report with no `SIZE:` line before `TICKET:`, another value, or no reason gets one more attempt, as for the `DESIGN:` line. You may edit the line: each run reads the block as it stands when it starts, the line that says `Size:` (bold and a list mark optional), its value compared without case; any value other than the three means the ticket has no size. The next refinement shows the block as you left it, and its size replaces yours.

**The map.** An agent that opens a pull request or reviews (the implementer and the reviewer) may choose its model by the ticket's size and whether its description holds a design, with `model_by_size` in its definition (`harness/agents/<name>.yaml`):

```yaml
model_by_size:
  small: {model: default, effort: high}
  medium_designed: {model: default, effort: high}
```

The keys are `small`, `medium`, `large`, `small_designed`, `medium_designed` and `large_designed`. Each cell needs a `model` (an alias of `harness/claude.yaml`, or of the repository's `claude.models`, or a `claude-*` id) and may set an `effort`; without one, the agent's effort stays. `harness validate` refuses an unknown key, a cell without a model, an unknown alias, an invalid effort and a map on any other agent. A designed ticket takes only its `<size>_designed` cell, never the `<size>` one; a ticket with no size, or whose cell is not listed, keeps the agent's model. **The shipped definitions list one cell**: the implementer's `small: {model: default, effort: high}` (#601), so the implementer runs on `default` (`claude-sonnet-5-6`) at effort high on an undesigned ticket sized small. The reviewer lists no cell, and every other cell of the implementer (`small_designed`, `medium`, `medium_designed`, `large`, `large_designed`) is off: those runs use the agent's model. A cell is turned on only once a `harness eval --model default` report holds up against a `--model strong` one on the cell's tickets; to keep the implementer on its model, set `agents.implementer.model` or `agents.implementer.effort` in `project.yaml`. Split parts and bug tickets have no verdict block, so no size, unless a part is refined (`/ai refine`). A fix part takes the size and the design of its parent.

**The order**, weakest first: `harness/claude.yaml`'s defaults, the repository's `claude.defaults`, the agent's definition, the repository's `agents.<name>`, then the cell, then the workflow state's model, then a command's `--model` and `--effort`. A repository that sets `agents.<name>.model` or `agents.<name>.effort` in `project.yaml` turns that agent's map off. A state's model or a `--model` replaces only the cell's model: the run keeps the cell's effort. The map applies to the runs a ticket's state starts (the first run, `/ai retry`, review and fix rounds, a deferred run), not to `/ai resolve-conflicts`, nor to the candidate runs of `harness eval`.

**The footer.** When a cell chose the run's model, the footer says so after the model and effort: `claude-sonnet-5-6 · effort high (size small)`, or `(size medium, designed)`. A command's `--model` takes the note away, even one that names the cell's model; an `--effort` alone keeps it. The usage record of every implementer and reviewer run on a ticket with a size keeps `size`, `designed` and `size_cell` (whether a cell chose the model), so runs can be compared by cell.

**Turning a cell on.** Turn a cell on only once eval backs it. `harness/eval/set.yaml` gives each ticket a `size` (`small`, `medium` or `large`; `harness validate` refuses any other value), and the eval report totals the runs by cell, in Markdown (rows after `Undesigned`, in the order above) and in JSON (`totals.cells.<cell>`). A run counts in a cell when its ticket has a size in the set, designed when its description holds a design block, as for the Designed and Undesigned totals; a ticket with no size counts only in those, and a cell no run reaches shows 0 runs and `n/a`. Run `harness eval --agent <implementer|reviewer> --model default` and the same with `--model strong`, compare the two reports' totals for the cell (recall, and for the implementer the files and the checks, against the cost), and if `default` holds up, add the cell to the definition.
