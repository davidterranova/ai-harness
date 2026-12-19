# Using the harness

This is the guide to working with the ai-harness day to day: how a ticket moves, what you type, what the agents do, how to see what happened, and the commands an operator runs. Adding a new repository is covered in [onboarding.md](onboarding.md). The reasoning behind the design is in the [plan](plans/gitea-harness.md).

## The idea in one minute

- **A ticket is a Gitea issue** in the repository it changes. Each repository has its own kanban board (Projects tab).
- **Commands move tickets; the board follows.** A ticket's `status/*` label says where it is. You move it by commenting a command (`/ai start`, `/ai design`, `/ai refine`, `/ai reproduce`, `/ai approve`, `/ai back`; see [Comment commands](#comment-commands)), and the card follows within about a minute. The harness keeps the label and the card in step. The board is only a view: on a platform the harness has no boards for, the labels and their history carry each ticket's state the same way, without the card.
- **States can start agents.** Entering Refinement starts the **refiner**, which turns a new ticket into a formal one. Entering Architecture (`feature@6`, optional) starts the **architect**, which designs the feature. Entering In Progress starts the **implementer**, which opens a pull request. Entering In Review starts the **reviewer**, which reviews that pull request.
- **You talk to the harness in comments**: `/ai ask …`, `/ai fix …`, `/ai approve`, the move commands, `/ai stop` and `/ai resume`, and plain replies when an agent asks you something. **It talks back the same way**: one comment per run, edited in place from "⏳ working" to a report.
- **You decide.** Agents never merge or approve, and never touch CI workflow files. Only maintainers push to and merge into the default branch.
- **Everything runs on the repository's own Actions runners**, which install the pinned harness release, with the bot account `ai-bot` and your Claude credential.

## The feature workflow

New tickets use `feature@9` in this repository (the **feature** issue template, or no template). Its core is `feature@5`, shown here; [Architecture and Split](#architecture-and-split-feature6) adds an optional design step and a state for split tickets, [a split with a parent branch](#a-split-with-a-parent-branch-feature7) merges the parts into one branch that is reviewed as a whole, `feature@8` turns changes requested on that branch's pull request into a fix part (see Fix parts), and `feature@9` has `/ai approve` send a ticket the refiner judged to need a design to Architecture (see [The design verdict](#the-design-verdict-feature9)):

```
 Refinement ──/ai approve──▶ Todo ──/ai start──▶ In Progress ──implementer opens PR──▶ In Review ──you merge──▶ Done
   │  ▲                                        ▲                                       │
   │  └── a reply, or /ai fix <feedback>       └── reviewer requests changes, `/ai fix`, or your review requesting changes
   └── refiner: questions, then the refined ticket
```

| Column | Label | What happens |
|---|---|---|
| Refinement | `status/refinement` | New tickets land here, and the **refiner** starts (read-only). It asks its questions first, all in one comment, if it cannot refine without guessing. Then it rewrites the description in the refinement template (below) and keeps your original request, collapsed, at the bottom. Its report lists the assumptions to check. See [Refine and approve a ticket](#refine-and-approve-a-ticket). |
| Todo | `status/todo` | Nothing. Approved tickets, and the parts of a split, wait here. |
| In Progress | `status/in-progress` | The **implementer** works on branch `ai/<number>-<title>`. The engine runs the repository's checks (one retry if they fail), commits as `ai-bot`, pushes, opens a pull request that closes the ticket, and moves the ticket to In Review. |
| In Review | `status/in-review` | The engine runs the checks on the pull request branch, then the **reviewer** reviews it with their results (read-only; it checks each requirement of the ticket). See [The review](#the-review). No blocking issue: a comment review, and the ticket waits for you. Changes needed: a review headed "changes requested", and the ticket goes back to In Progress (at most 3 [review rounds](#the-review) by default, `limits.review_rounds`: the last round posts its review and stops for you). Gitea refuses "request changes" from a pull request's own author, so on the bot's pull requests that review is a comment. |
| Done | `status/done` | Merging the pull request closes the ticket, which moves it here. |

**Moves, and the command that makes each:** Refinement → Todo (`/ai approve`; on `feature@9`, a ticket whose design verdict is "required" goes to Architecture instead, by `design_required`), Todo → Refinement (`/ai refine`, to refine it again), Todo → In Progress (`/ai start`), In Progress → Todo (`/ai back`). In Review → In Progress is the reviewer's, or `/ai fix` (on `feature@8` with a parent branch, the engine moves the ticket from In Review to Split instead, by `fix_part_opened`; see Fix parts); In Review → Done is the merge. A move command changes the ticket only when its workflow version allows that move from the state it is in; otherwise nothing changes, and the reply lists the commands that work there. Any other move is reverted, with a comment listing the allowed moves.

The implementer first decides whether it can do the ticket without guessing, and asks all its questions before it changes any file.

#### Diagrams

The refiner, the architect and the implementer draw a diagram as Mermaid source in a ```` ```mermaid ```` block, only where it eases understanding beyond the text; a change a sentence explains gets none. They pick the granularity that fits: architecture, components and their interactions, a flow or state machine, or a complex function. The refiner puts it in the Context section of the refined ticket. The architect puts it in the Architecture section of the design, and in an option where it shows how the options differ. The implementer adds one to the repository docs its change touches when the change makes one relevant, and updates every docs diagram its change makes wrong (a diagram in another format, such as ASCII art or an image, stays in its format). It may also put one in its report, which becomes the pull request description; it creates no docs file just to hold a diagram.

A diagram never replaces the text: each is preceded by a sentence saying what it shows. Each holds at most 5,000 characters of Mermaid source, which is what Gitea renders by default, and several small diagrams are preferred to one large one. When an agent leaves part of what a diagram depicts out to fit, the text next to it says what. When the engine cuts a text to fit a task (a ticket body, a design, a comment, or the pull request description given to the reviewer), the task says that it was cut, how long the text is and how much is shown.

The reviewer checks the docs diagrams a change affects. A docs diagram the change makes wrong, or with a Mermaid syntax error the reviewer can see, is an `issue (blocking)`; when it is in a file the diff does not touch, it goes in section B, tagged `[affected]`. A missing diagram where the change makes one relevant, and a docs diagram over 5,000 characters, are a `suggestion (non-blocking)`.

#### The review

The reviewer posts one review body, in this order:

1. **Change assessment**: five scores from 1 to 5, each with a one-line justification that cites evidence (`file:line`, the ticket, the engine's check results) or says "unknown": goal and impact (with the goal in one sentence), risk, dependencies (each one, and whether it is in place), critical changes and complexity (1 to 5 hunks; the score is the highest), and overall confidence (starts at 5 and is capped by blocking issues, untested risky hunks, an unclear goal, missing dependencies, unverified complex hunks, or no evidence that checks ran).
2. **Requirements**: each requirement of the ticket with a coloured badge: green `met`, red `not met` (also for a requirement that is partly met, or that no test covers although one could), yellow `not verifiable` (only what cannot be settled from the checkout, such as a live platform or a measurement). A not met or not verifiable line keeps the reviewer's reason after the badge. The badge is a shields.io image, so a reader's browser loads it from img.shields.io; if it does not load, the alt text still shows the status.
3. **A. Changed code**: line-level comments anchored on lines the diff adds, modifies or deletes. Findings that are not about one line (a failed check, a missing test, the PR description) go here too.
4. **B. Outside the diff**: comments on untouched code, tagged `[affected]` (this change affects it) or `[pre-existing]` (it was already there; a follow-up ticket is suggested, and a security or data-loss one is flagged prominently). Reads "None" when empty.

Every comment follows [Conventional Comments](https://conventionalcomments.org/): `**issue (blocking):** subject`, the `file:line` anchor on the next line, then the discussion. Every review has at least one `praise`; every other comment calls for an action or a decision.

**The verdict** follows the findings, never the scores: `changes` if, and only if, a `(blocking)` comment is in section A or tagged `[affected]`; otherwise `approve`. A failed check, an unmet requirement (which includes an edge case or acceptance criterion that no test covers although one could) and a departure from a Technical design decision (TD-n) are blocking. `[pre-existing]` findings never block. The implementer's next round gets the first 12,000 characters of each review, with blocking comments first; the pull request shows the review in full.

**Review rounds.** A review round is a reviewer run that posted a review with the verdict `changes`. A run that posted no review is not a round: one refused for the ticket budget or because the job ran out of time, one stopped by the job deadline or a pause, one that failed, or one that ended without a `VERDICT:` line. An approval is not a round either. A `changes` review still counts when the run fails after it posted the review. The count starts again after the reviewer's approval, and after a person's request that opened a fix round: a `/ai fix <what to change>` or a request-changes review, by someone allowed to command agents, that opened a fix part or sent the ticket back to the implementer. A request that opened nothing (no text, a fix round already open, a review submitted before the ticket entered review) and `/ai retry` without `--rounds` do not start the count again. The count spans every stay in In Review since it last started again. The review round cap is `limits.review_rounds` in `.ai-harness/project.yaml`, a whole number of 1 or more, and 3 when the key is absent. A review shows its round as "round r of n", where n is the cap in force, and the fix part's title and the stop message show the same number, never above the cap. The rounds before the cap open a fix part, or send the ticket back where the workflow has no fix part; the round at the cap posts its review and stops: the ticket stays in In Review with `ai/needs-input`, and a later `changes` review with no restart since is that round again. With the default cap, rounds 1 and 2 go on and round 3 stops. The engine records each counted review, each approval and each restart in a short comment of its own on the ticket ("review round r of n counted", "the review count starts again"), and counts only those comments. Raising `limits.review_rounds` lets a ticket stopped at the old cap go on with `/ai retry`.

**More rounds for one ticket.** On a ticket stopped at the cap, **`/ai retry --rounds <n>`** (on the ticket or its pull request) grants n more review rounds. The engine records the grant on the ticket ("@alice granted 2 more review rounds by a command on #41; the review count starts again"), and the count starts again with n as the cap: the n-th counted review after the grant that requests changes stops the ticket again, and a new `/ai retry --rounds <n>` grants more. The reviewer does not run again for the review posted at the cap: the engine acts on it as on a review below the cap. On `feature@8` and later, on a parent pull request, it opens that review's fix part and the ticket waits in Split; elsewhere (`feature@4` to `feature@7`, `bug@1`, no parent branch, or a review whose blocking findings are all about the pull request) the ticket goes back to the implementer. The grant's cap holds across stays in review, until the next approval, restart (a person's fix round) or grant; then `limits.review_rounds` applies again. `limits.max_review_rounds` (default 5) is the most review rounds one command may grant: it is the ceiling of a grant, not the cap, and the two keys do not bound each other. A grant recorded before the ceiling was lowered counts as the ceiling. The engine trusts a grant only when the command it names asks for the same `--rounds` and its author may command agents, so a forged record, in an agent's report for example, is ignored with a log line. A ticket that stopped at the cap before this command existed counts as stopped too, and the command acts on the newest AI review that requested changes in its current stay in review.

**The stop message.** At the cap, the reviewer's report says "Changes requested, but this was review round r of n" and names the command to go on, for example `/ai retry --rounds 2 --budget 13`: the implementer fixes the findings of that review without a new review, then the reviewer and the implementer go on for up to 2 more rounds. It also names the other ways on: merge, fix by hand, or `/ai fix <what to do>`. The rounds it suggests are 2, or `limits.max_review_rounds` when that is lower. It adds `--budget <usd>` only when the ticket has a budget and is close to it. The engine estimates what a round costs: what the ticket's reviewer and implementer runs cost, divided by its reviewer runs. The ticket is close to its budget when the budget left is less than that estimate times the rounds suggested, or when no reviewer run carries a cost, so there is no estimate. The budget suggested is the spend plus the estimate times the rounds, rounded up to whole dollars and at most `limits.max_ticket_budget_usd`; without an estimate, it is the amount "Ticket budget reached" suggests. Once the spend has reached `limits.max_ticket_budget_usd`, the message says to raise that key instead. This is only a suggestion, worked out once at the stop: `/ai retry --rounds <n>` works with or without `--budget`, and a ticket at its budget stops its next agent with "Ticket budget reached" as usual. While the ticket waits at the cap, the "Next possible actions" block of the ticket and of its pull requests lists the same command, and its `ai/needs-input` line says that the review round cap was reached. The engine keeps the suggestion in a hidden `ai-harness:review-stop` marker in the reviewer's report, and the block reads it from there; a later run on the ticket, such as a plain `/ai retry`, hides it. A ticket that stopped before this message existed has no marker: its block shows the command after its next stop, and the command works on it all the same.

**The pull request description in a later round.** The implementer's next round also gets the current description of the pull request. Its report then goes into the commit and the ticket, not the description; when the review (or `/ai fix`) asks for a change to the description, the agent ends its report with a `PR_DESCRIPTION:` block and the engine replaces the description with it, keeping `Closes #<n>` first. A round that only rewrites the description changes no file, pushes nothing, and moves the ticket back to In Review like any other round; a round with neither a file change nor a new description still fails.

**The refinement template.** Every refined ticket has these sections, each with numbered items the implementer, the reviewer and you can cite:

- **Summary**, and **Context** (the current behaviour, and where it lives in the code);
- **Functional requirements** (FR-n, "The system shall …", one behaviour each);
- **Non-functional requirements** (NFR-n, with thresholds), walking performance, security and privacy, reliability, compatibility and migration, observability, accessibility, internationalisation and maintainability; a category that does not apply says why;
- **Edge cases** (EC-n: the situation, then how it is handled): invalid input, missing permission, an unavailable dependency, empty or first use, repeated or concurrent actions, interruption;
- **Acceptance criteria** (AC-n, "Given …, when …, then …", one behaviour each, citing the FR, NFR or EC it checks);
- **Out of scope**, and **Assumptions and open questions** (A-n, for you to confirm).

A ticket too big for one pull request gets a **Proposed split**: one block per part, in the same template, created as tickets of their own when you approve. Each part ends with an **`After:` line**: the exact titles of the other parts of the split that it comes after, separated by `;`, or `none`, for example `After: Export open cards; Schedule the export`. A part names another only when it uses code that the other adds, and says why in its `## Context` section. The engine checks the refiner's and the architect's lines (each part has one, each title is another part of the split, and the lines form no cycle): a report that fails gets one more attempt, then the run fails (`ai/failed`). `/ai approve` records the lines as dependencies on the platform (see Dependencies below).

### Architecture and Split (`feature@6`)

`feature@6` is `feature@5` with two more states: an optional design step, and a place for tickets that were split.

```
 Refinement ──/ai approve──▶ Todo            (as in feature@5)
   │  ▲
   │  └──────────────────────────────┐
   └──/ai design──▶ Architecture ──/ai approve──▶ Todo
     (feature@9: or      │  ▲              │
      /ai approve with   │  └ /ai fix …    └── with a split: parts in Todo, this ticket ──▶ Split (open) ──its parts are done──▶ Done
      a "required"       └── architect: options, then the agreed decisions
      design verdict)
```

| Column | Label | What happens |
|---|---|---|
| Architecture | `status/architecture` | `/ai design` moves a **refined** ticket here (from Refinement or Todo; `/ai refine` moves it back), and the **architect** starts (read-only, like the refiner). It designs the feature as a whole, in rounds, and keeps the design in the description. A ticket that was never refined gets a comment saying it needs refinement first, and no agent runs. |
| Split | `status/split` | No agent. A ticket whose split was approved waits here, **open**, until its parts are done; the parts link back to it for the design. It closes on its own once they are done (see below). |

**The rounds.** With no decision yet, the architect proposes **options** (O-1, O-2, …) for the whole feature, with their trade-offs against the ticket's requirements and a recommendation. You choose in a comment, for example **`/ai fix O-2, but keep the CLI flat`**. The next round records your choice as a **decision** (TD-n), citing your comment and the requirements it serves, and details it. A decision is recorded only when a comment of yours chose it, never from the architect's own recommendation. The IDs of options and decisions that did not change stay the same. If your comment chooses an option that does not exist, or two that conflict, the architect asks (❓, `ai/needs-input`) instead of recording anything.

**The design template.** The design sits in the description between `ai-harness:design` markers, after the refined ticket and before the proposed split and your original request, which stay as they are. It is a `## Technical design` heading with these sections, in this order; the engine checks each one (one more attempt if one is missing, then `ai/failed` and the description is left alone):

- **Options under discussion** (O-n, trade-offs, recommendation);
- **Agreed decisions** (TD-n, rationale, the FR and NFR served, the comment that agreed it);
- **Architecture** (components, packages, data flow, interfaces);
- **Data and migration**, and **Test strategy**;
- **Coverage** (each FR and NFR → the TD-n that covers it, or "not covered yet");
- **Risks and open questions**.

An empty section says why in one line. Edit the design yourself if you like: the next round starts from what is there. Remove the markers and the next round designs from scratch. After each round, the architect's report lists the options still open and the requirements not covered yet.

**The architect's split.** The architect reads the split the ticket holds (the refiner's, or its own from an earlier round, with each part's author) and, when the design calls for another breakdown, writes its own: it replaces the whole split. Without a new split in its report, the split stays byte for byte as it is; to drop a split, delete its blocks. The start marker of each block says who wrote it: `<!-- ai-harness:subticket by=refiner -->` or `by=architect` (a block without `by=` is the refiner's).

Each architect part follows the refinement template, keeps the ticket's FR, NFR, EC and AC IDs, and ends with a `## Technical design` slice of four lines: `Binding decisions:` (TD-n), `Components:`, `After:` (the titles of the parts it comes after, separated by `;`, or `none`; `/ai approve` records them as dependencies) and `Covers:` (FR and AC IDs). The engine checks that every FR and AC of the refined ticket is cited by a `Covers:` line, that every TD-n a part names is in the report's `### Agreed decisions`, and that there are at most 8 parts. A split that fails gets one more attempt, then the run fails (`ai/failed`) and the description is left alone. The report says how the split changed (kept, changed, new and removed parts) and why. Edit a part yourself if you like: the next round and `/ai approve` use what is in the description.

**The refiner and an architect split.** A refiner run keeps an architect split as it is, sees it in its task, and drops any parts it proposes over it (its report says so). When its changes may affect the split, it adds an assumption; send the ticket back to Architecture to revise the split.

**In Architecture:**

- **`/ai fix <what to change or which option>`** runs the architect again. Without text, it asks what to change; during `ai/working` it asks you to wait; under `ai/paused`, to `/ai resume`. On a pull request, it points you to the ticket.
- **`/ai approve`** with no split moves the ticket to Todo, even if options are still open. With a split, it creates each part in Todo as the description writes it, each followed by `Technical design: #<this ticket>`, then moves this ticket to Split. A ticket with no design yet is not approved.
- **`/ai approve` in Refinement** goes to Todo; up to `feature@8` it never sends a ticket to Architecture (use `/ai design`). On `feature@9`, a ticket whose design verdict is "required" goes to Architecture instead, with no part created (see [The design verdict](#the-design-verdict-feature9)). A split made there has no design to link; its parts are made in Todo, and the ticket goes to Split. When the split is the **architect's**, `/ai approve` in Refinement creates nothing and replies to approve in Architecture, because the split depends on a design that the refinement may have made stale.
- **Dependencies.** When the ticket moves to Split, the engine marks it as blocked by each part, so Gitea lists the parts in the ticket's sidebar with their state and refuses to close the ticket while one is open. Running `/ai approve` again adds no duplicate. If Gitea refuses the dependencies (for example, they are disabled in the repository settings), the split still completes, the reply says the parts are not linked as dependencies, and the engine logs a warning. `feature@4`, `feature@5` and `bug@1` add none.
- **Part dependencies.** `/ai approve` with a split reads each part's `After:` line from the description as it is then, your edits included (the last line of the part that starts with `After:`). It trims spaces, ignores empty items and counts a title once; a part with no `After:` line comes after none. If a line names a title that is not another part of the split (a typo, a part you emptied, or an older architect line separated by `,`), or the lines form a cycle (a part that names itself included), the approval is refused before the parent branch or any part is made, and the reply names each part and title at fault: edit the lines, then approve again. Otherwise, once the parts exist, each part is marked as blocked by each part its line names, on every workflow with a split. Running `/ai approve` again adds the dependencies that are missing, such as one you added to a line, and removes none: remove a dependency on the platform. This works on the ticket in Split too: there `/ai approve` creates nothing, checks the lines as above (wrong lines are refused and nothing is added), and adds the missing dependencies between the parts that exist, matched by title. A dependency the platform refuses does not stop the split: the reply names each one not recorded, and the engine logs a warning. Parts created before this release have no part dependencies.
- **A part merged before its blocker.** When a part's pull request merges into the parent branch while one of its blockers is open, the part moves to Done but the platform refuses to close it. The part gets one comment that names the open blockers, and it closes on the next check (every reconcile) after they close.
- **Part badges.** Each part's line in the split message ("✅ Approved and split into N tickets…") ends with a text badge: `🟡 **In Progress**` is the column of the part's workflow state, `✅ **Done**` a part closed in Done, `⚫ **Closed**` any other closed part, and `🟡 **Open**` an open part with no workflow state. An open part with an `ai/*` label adds the agent's state: `⚙️ agent working`, `❓ waiting for input`, `❌ run failed` or `⏸️ paused`. An open part that `/ai start` would move, and that open issues block, ends with `⏳ waits for #a, #b` (see Blocked parts wait). The engine refreshes the badges of a part's parent on every `harness sync-issue` of the part and, once per parent, on every reconcile, so a split message from an earlier release gets them on its first refresh. Only the harness account's messages are edited, and only the lines that name a part (`- #<n> …`): the titles, the tail, the hidden marker and the next-actions block are kept, and a line you removed is not added back. A parent marked `harness/ignore` is left alone; a closed parent is refreshed. A failed refresh is logged and the next event or reconcile retries it.
- **In Split**, no agent runs. `/ai fix` and `/ai approve` reply that the ticket is split and list its parts (`/ai approve` first adds the missing part dependencies, see Part dependencies); `/ai ask` still answers. No command moves a ticket into or out of Split: the engine does it.
- **Starting every part at once.** `/ai start` on a ticket in Split starts its parts instead of moving the ticket: each part that `/ai start` on the part would move (a part in Todo) moves to In Progress, and its implementer starts. The other parts stay as they are, and the reply lists each part with what happened: moved, already in In Progress, in a state `/ai start` does not move out of, an agent working on it, marked `harness/ignore`, or closed. A paused part moves, but its agent waits for `/ai resume` on it. A part whose move fails is named with the reason, and the others are still tried; run the command again to retry it. `--model`, `--effort` and `--budget` apply to each part that moves. The implementers run one after another in the job that answers the command, the order of the split; on Gitea each part's move may start a job of its own, and each part still runs once. A part the job's time does not reach stops with the job-deadline report: `/ai retry` it. The parts start in parallel from the parent branch as it is then (`feature@7`), not from one another. When one part's pull request merges into the parent branch, the engine merges that branch into the other parts' branches (see "Keeping the parts up to date" below), so a part that builds on an earlier one gets its work once it merges; a conflict is noted on the part. To keep a part from starting before another, mark it as blocked by that part on the platform (a dependency), and it waits.
- **Blocked parts wait.** `/ai start` leaves a part in Todo while an open issue blocks it: any open issue, a part of the same split, a part split again, or an issue outside the split. Closed blockers and deleted ones do not count. On the split ticket, the reply lists such a part as "waits for #a, #b"; a part whose blockers cannot be read is not moved either, and the reply says so. On the part itself, nothing moves and the reply names the open blockers: once they are closed, `/ai start` starts it; to start it before, remove the dependency on the platform and comment `/ai start` again. `/ai start` again, on the part or on the split ticket, moves the parts unblocked since and leaves the others. Only the command is guarded: a card moved to In Progress by hand moves, and its implementer runs, whatever blocks it. The badge of such a part ends with `⏳ waits for #a, #b` while it is open in a state `/ai start` moves it out of, and its "Next possible actions" block names what it waits for. A ticket that is not a part is not guarded. Each part left waiting and each refused start is logged with `issue`, `part` and `blockers`.
- **A waiting part starts when its last blocker merges.** The reply to `/ai start` on the split ticket records, in a hidden marker and with no label, each part it left waiting. The `agents` workflow also runs on a closed issue and on a closed pull request. On a pull request merged into the parent branch, it first closes the part, as the board sync does. Then, for the issue that closed, it moves each recorded waiting part that the issue blocked and whose blockers are now all closed with a merge, as `/ai start` on the part would, and the part's implementer runs in that job. The split ticket gets one comment for each part started this way, naming the part and the issue whose close unblocked it. An issue closed with a merge has a merged pull request linked to it, or was split again and closed once its own parts were done. When a blocker closed without a merge, the part stays in Todo and gets one comment that names that blocker: `/ai start` on the part starts it. While the harness is paused (`HARNESS_PAUSED`), the merged part still closes but no waiting part moves: it stays in Todo, and `/ai start` on the split ticket starts it once the harness runs again. The engine reads the records on the split ticket of a closed part; for a blocker that is no part, those of every open split ticket.
  - Only a recorded part starts this way. A part that `/ai start` never left waiting stays in Todo, and so does one whose dependency you remove: comment `/ai start`.
  - A recorded part that has left Todo, is closed, is marked `harness/ignore` or has an agent working is not moved. A paused part moves, but its agent waits for `/ai resume` on it.
  - A close that unblocks nothing ends the job with no agent run, and the Claude CLI is not installed. The board sync, the reconcile and the agents jobs of both events may all see the same merge: the part is closed once, its agent runs once, and each comment is posted once.
  - A part the job reaches after its deadline does not move: it stays in Todo, and `/ai start` on the split ticket starts it. A part whose agent the deadline stops gets the job-deadline report: `/ai retry` it.
  - Each automatic start and each part left in place is logged with `issue`, `part` and `blockers`.
  - It needs the `agents` workflow file of this release, from `harness upgrade`. Until then, a waiting part starts only on `/ai start`. A split approved before `harness upgrade` starts its waiting parts only on `/ai start`.
- **Closing a split ticket.** When the last part of a ticket in Split closes, the ticket closes on its own (the `parts_done` event). The engine checks it when any part closes (`harness sync-issue`, run by the `closed` issue event) and on every reconcile, so a lost event does not leave the ticket stuck. It posts one comment that lists each part with its merged pull requests, says which parts were closed without a merged pull request, and shows a part that was split again as "split into #x, #y". Then it moves the ticket to Done and closes it. A part that is itself in Split counts as open until it closes; when it closes, its own parent is checked next. If a part is reopened before the last one closes, the ticket waits; a ticket that is already closed stays closed. Nothing happens for a ticket marked `harness/ignore`, for a workflow without a split state (`feature@4`, `feature@5`, `bug@1`) or for a ticket that is not in Split. If an open issue that is not a part still blocks the ticket (a dependency), the ticket stays open in Split and gets one comment that names the blocking issues; it closes on the next check after they close. Running the check again never posts a second comment.

**Agreed decisions bind the implementer and the reviewer.** When a ticket has a design (or a link `Technical design: #N`), the tasks of the implementer and the reviewer hold a "Technical design" section that lists the binding decisions (TD-n) and the design they come from. The implementer asks a question before it departs from one; the reviewer requests changes for each departure, citing the TD-n. Options under discussion (O-n) bind no one. Which decisions bind:

- a ticket with its own design: every TD-n of its agreed decisions;
- a part whose `## Technical design` slice has a `Binding decisions:` line: only the TD-n that line names; the rest of the linked design is context;
- a part with a design link and no such line (a split approved in Refinement or from a refiner's split): every TD-n of the linked design.

The engine reads the linked design from #N for the agents. If it cannot (the issue is missing, or has no design), the run goes on from the ticket alone, and the section says so. A ticket with no design and no link gets the same task as before.

Tickets on `feature@4` and `feature@5` keep their rules: a split there still closes the ticket. A repository that has not enabled `feature@6` gets no Architecture or Split column and no such label.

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

### A split with a parent branch (`feature@7`)

`feature@7` is `feature@6`, except that a split ticket does not close with its last part: the feature is reviewed as a whole, then a human merges it (`split → in-review` by `parts_done`, instead of `split → done`). `feature@4` to `feature@6` and their parts keep their rules.

- **Approval.** `/ai approve` with a split creates the parent branch `feature/<n>-<slug of the title>` from the tip of the trunk, with one commit that adds the plan `.ai-harness/plans/<n>.md` (the refined ticket, the design if it has one, and the parts), and opens a **draft** pull request from it to the trunk that says `Closes #<n>` and lists the parts. Only then are the parts created. The reply names the branch and links the pull request. The engine records the branch name in a comment on the ticket, so a later title change does not rename it. A title with no letters or digits gives `feature/<n>`.
- **If it fails.** A push or pull request the bot cannot make (branch protection, permissions), or a branch with that name that holds no plan for the ticket, stops the approval before any part is created: the reply says what failed and the ticket stays in its state. Fix the cause and comment `/ai approve` again; it reuses the branch and its plan, opens the pull request if it is missing and creates only the missing parts.
- **The parts.** The implementer starts a part's branch from the parent branch, merges the parent branch into a resumed one, and opens the part's pull request against the parent branch. If the parent branch is gone, the run fails and names the branch: restore it, then `/ai retry`. A part that is split again gets its own parent branch, created from its parent's branch, and its draft pull request targets that branch. The engine never merges the trunk into a parent branch while the ticket is in Split, except that on `feature@8` it merges the trunk when it opens a fix part (see Fix parts).
- **Keeping the parts up to date.** When a part's pull request merges into its ticket's parent branch, `harness sync-pull` closes the part, then merges the parent branch into the branch of every other open part, with no command and no agent run. It works in a clone of its own, made for the job and removed after it, so no workflow file changes. A clean merge is pushed as it is, never forced; it adds the merge commit and nothing else: no comment, label, state change or new review. A part is left out when it has no branch yet (it starts from the parent branch as it is then), when an agent works on it (`ai/working`, logged), when its pull request is already merged, or when it or its ticket is marked `harness/ignore`. A part with `ai/paused`, `ai/needs-input` or `ai/failed` gets the merge. A part that was split again gets the merge into its own parent branch, and then its parts get the merge of that branch's new tip. When the merge **conflicts**, it is abandoned and the part's branch is left as it is. The part gets one comment for each tip of the parent branch: it lists the conflicting files and says how to merge by hand (`git merge origin/<parent branch>` on the part's branch, resolve, commit, push), and, where one exists, the command that has the implementer merge and resolve it: `/ai retry` in In Progress (with no `ai/*` label or with `ai/failed`), an answer to the question with `ai/needs-input`, `/ai resolve-conflicts` in In Review (the implementer merges the parent branch and resolves the conflicts, and the part stays in review; see [Review and merge](#review-and-merge)), `/ai start` in Todo, and `/ai resume` first with `ai/paused`. In any other state (Split, Refinement, Architecture) the comment gives only the merge by hand; a conflict on a part split again also leaves that part's own parts as they are. If the platform refuses the push (a protected branch, or on GitHub a workflow file the token may not change), the part gets the same comment with the platform's reason. If the part's branch moved meanwhile (a run pushed), the push is rejected and only logged. A missing parent branch is only logged. A part that fails (a fetch, the platform) is logged and the others are still merged; the job then fails with the error.
- **Parts left behind.** The 15-minute reconcile catches up every part left behind its parent branch, whatever moved that branch: a merge event that was lost, a part left out while an agent worked on it, a refused push, a person's push, a CI handoff's pull request or a fix round's trunk merge. For every open ticket with a parent branch, after closing the parts whose pull request merged, it asks the platform whether each part's branch holds the parent branch's tip (a comparison, no git work), and runs the merge above only for the parts that do not, with the same rules: the same parts are left out, a conflict is noted once for each tip, and a push that loses a race with a run or with `sync-pull` is only logged. One exception: a part that was split again is a ticket with a parent branch too, so its own parts catch up with its parent branch's current tip even when the merge into it conflicted; each part is still checked once per reconcile. When every part is up to date, the reconcile clones nothing and fetches nothing. A ticket or a part that fails (a comparison, the platform) is logged and the others are still merged; the reconcile then fails with the error, and the next one retries. The reconcile logs how many parts it checked, merged, left with a conflict and skipped.
- **Parts done.** When the last part closes, the engine removes the plan from the parent branch in a commit, marks the pull request ready for review, posts one comment that lists how each part ended and links the pull request, and moves the ticket to In Review. Each step is skipped when it is already done, so the check can run again. If the parent branch is gone, the ticket stays in Split with one comment that names it, and the next check retries. If a human closed the pull request, it is not reopened (the reviewer says there is nothing to review). If no part was merged, the engine closes the pull request unmerged and closes the ticket in Done, as `feature@6` does. A conflict with the trunk is left to the reviewer and the human: the engine does not merge the trunk.
- **Review.** The reviewer reviews the parent pull request (parent branch against the trunk) against every functional and non-functional requirement of the ticket and every TD-n of its design. When it requests changes, the ticket goes back to In Progress and the implementer pushes to the parent branch and the same pull request, or rewrites its description (which the engine wrote at approval, so it lists only the parts); a rework round merges the trunk into the parent branch. The review round at the cap (3 by default, see [Review rounds](#the-review)) posts its review and leaves the ticket in In Review with `ai/needs-input`. A human merges the pull request, which closes the ticket in Done.
- **Fix parts (`feature@8`).** On `feature@8`, when the reviewer requests changes on the parent pull request the engine opens one **fix part** for the round instead of sending the ticket to In Progress. It merges the trunk into the parent branch and pushes a clean merge as it is, creates the part (`Review round <r> of #<n>: changes requested`, in In Progress, with "Split from #<n>", the design link and one acceptance criterion for each blocking code finding, with the IDs it cites and a link to the review), marks the ticket as blocked by the part, and moves the ticket to Split. The reviewer's summary links the part. If the trunk conflicts with the parent branch, the parent branch is left as it is and the part's body records the conflicting files: the part's first round merges the trunk into its own branch and its implementer resolves the conflict, so the part's diff also holds the trunk changes (if conflict markers remain after the attempts, the run fails like any run). The engine starts the part's implementer in the same job that opened it, on every platform, with no command; on Gitea the part's label event may start a job too, and only one of the two runs. As for any part, changes to `.gitea/` or `.github/` made in the part's runs are handed over as a patch, not pushed. The part's branch starts from the parent branch and its pull request targets it. The one exception is a review whose blocking findings the engine read are all tagged `[pull-request]` (they concern only the description): the ticket goes to In Progress. When the engine can read no blocking finding (an empty findings text, or findings in a format it does not recognise), the part gets exactly one acceptance criterion that quotes the review text without its verdict line, clipped, and links the review. Review round 3 (it opens no part: the ticket stays in In Review with `ai/needs-input`), and tickets on `feature@4` to `feature@7` or with no parent branch keep the behaviour above. If the parent branch is gone, the run fails and names it: restore it, then comment `/ai retry`. A round that stopped midway (the part exists, the ticket is not in Split) is finished by `/ai retry`, which does not run the reviewer again and opens no second part. When the part closes (and every other open part with it), the engine posts one parts-done comment for that round, which says so if the part closed without a merged pull request, and moves the ticket back to In Review, where the reviewer reviews the whole feature again; a part that is split again keeps the ticket in Split until it closes. A part closed unmerged never closes the parent pull request, because earlier parts were merged. The job that opens a part runs the reviewer and then the implementer, so its timeout must fit both. Parts opened in a job start even when the job's rework or state run fails afterwards (including a part that the failing run opened); the job still fails with that error, joined with the start error if starting a part fails too. **A person can open a fix part too**, with the same steps: **`/ai fix <what to change>`** on the ticket or on its parent pull request, or a **request-changes review** of the parent pull request by someone allowed to command agents. The part is titled `Changes requested on #<n> by @<author>`. For `/ai fix`, the instruction is its one acceptance criterion; without text, the engine asks for it. For a review, the review's body and that reviewer's line comments made since the ticket entered In Review are one acceptance criterion each (an outdated line comment is labelled so; commands are left out), each with a link. A ticket gets one fix part for each stay in In Review, whatever the source: a review or `/ai fix` that comes while a round is open is not in that part, and the engine replies with a link to the open part (once for a review). In Split, `/ai fix` lists the parts and creates nothing. If a human path fails, the ticket gets a comment and `ai/failed`; `/ai retry` finishes the round and opens no second part. Line comments are not a source for `/ai fix`.

The engine writes the branch, the plan and the pull request through the platform's API; agents get no git write access and no token.

## The bug workflow

Bugs use `bug@1` (the **Bug** issue template), on their own **Bugs** board. A bug is proved before it is fixed:

```
 Triage ──you──▶ Reproduce ──reproducer pushes a failing test──▶ Confirm ──you──▶ Fix ──implementer opens PR──▶ In Review ──you merge──▶ Done
```

| Column | Label | What happens |
|---|---|---|
| Triage | `status/triage` | Nothing. New bugs land here. |
| Reproduce | `status/reproduce` | The **reproducer** writes a test that fails because of the bug, and names the command that runs it. The engine runs that command and requires it to fail (one more attempt if it passes), then commits and pushes the test on `ai/<number>-<title>`, without a pull request, and moves the ticket to Confirm. Its report shows the failure. |
| Confirm | `status/confirm` | You check that the test fails for the reason the ticket describes. Good: `/ai approve` moves it to Fix. Not good: `/ai reproduce` sends it back to Reproduce; add a comment saying why. |
| Fix | `status/in-progress` (the same label as In Progress in the feature workflow) | The **implementer**, with a fix prompt, makes the test pass on the same branch without touching the test, and opens the pull request. |
| In Review | `status/in-review` | As for features. |
| Done | `status/done` | Merging the pull request closes the ticket. |

## Day to day

### Create a ticket

Open an issue with the **feature** template, or with no template; it gets the repository's default workflow. Write what you want and how you'll know it's done: the implementer works from the ticket and the discussion. A good ticket is one pull request's worth of work.

For a bug, use the **Bug** template: what happens, what should happen, and how to see it. It lands in Triage on the Bugs board; comment `/ai reproduce` when you want an agent to prove it with a failing test. `/ai back` takes a ticket in Reproduce back to Triage, and one in Fix back to Confirm.

### Refine and approve a ticket

A new feature ticket starts in Refinement. Within a few minutes the refiner either asks its questions (❓, `ai/needs-input`: reply in a plain comment) or replaces the description with the refined ticket and posts a 📝 report. Your original text stays at the bottom of the description, collapsed.

When you answer, pick an option for each question, or write your own. If you would rather discuss one first, say so ("explain the trade-off before deciding"). An answer that only asks a question back is not taken as a decision: the refiner either asks again or writes how it read your answer as an assumption (A-n) for you to check. Do not edit your reply once it is posted, because the refiner may already have read it. Correct it with `/ai fix` once the report is in.

**Ask or decide.** `refinement.questions` in `.ai-harness/project.yaml` says how the refiner treats an open point. Only that file sets it: what a ticket or a comment says about it changes nothing, and each run uses the value in the file when it starts.

- `ask` (the default, also when the key is absent or empty): the refiner asks whenever it cannot refine without guessing, as described above.
- `decide`: the refiner settles open points on its own and asks, in one batch, only about a goal too unclear to write the Summary, a threshold that neither the ticket nor the code gives, or an option that adds or changes something costly to reverse (stored data or a format, a migration, a command, a flag or a configuration key, tokens, permissions, the CI handoff, a published workflow version) when nothing in the ticket or the code favours it. A design point becomes an assumption marked `(design)`; a ticket claim the code contradicts becomes an assumption that names the stale claim. Every other point becomes a **decided point**, an assumption marked `(decided)` with the option taken, the rejected options, each with a letter, and a reason. The 📝 report lists the decided points first, under their own heading. To overturn one, comment **`/ai fix A-n: (<letter>)`**, for example `/ai fix A-3: (b)`: the refiner takes that option, updates what depends on it and keeps the other IDs. Or edit the description before `/ai approve`.

Any other value, such as `Decide`, makes `harness validate` and `harness dispatch` fail before any agent runs. This repository sets `decide`.

#### The challenger

With **`refinement.challenge: on`** in `.ai-harness/project.yaml` (`off` is the default, also when the key is absent), a second agent, the **challenger**, reads each refined ticket before you do, in the same job. Any other value, such as `yes` or `true`, makes `harness validate` and `harness dispatch` fail. This repository sets `on`.

The challenger has its own prompt and a fresh context. It gets the original request, the refined ticket with its proposed split, the discussion (without the "What the agent found" notes of the refiner's questions) and a read-only checkout of the default branch; it never gets the design block. It reads the ticket as the implementer, the pull request's reviewer and the operator would, and looks for an action run twice or two at once, a difference between Gitea and GitHub, an effect on onboarded repositories or on an upgrade, a claim the code or the git history contradicts, an acceptance criterion that cannot be checked, a requirement that costs much for what the goal needs, and a constraint stricter than the goal needs. It runs on the `strong` model at high effort with the refiner's read-only tools; a repository can change its model and tools under `agents: { challenger: … }`, like any agent's. It never edits a file or the ticket.

It reports at most 6 findings, or none. Each names the IDs it concerns (and the part of the split, when it concerns one), the failure it prevents and the text it proposes, and has one of three kinds:

- **`amend`**: a change the refiner makes on its own. The engine runs the refiner once more with the `amend` findings; it changes only what they ask, keeps the IDs, and may decline a finding with a one-line reason, for example one that removes what the author asked for or overturns a point a person decided in the discussion.
- **`cut`**: removes or relaxes something the author asked for. No agent applies it: you decide.
- **`escalate`**: anything else you must decide, including any finding about a point a person decided in the discussion.

The round still ends in one 📝 report. After the usual refinement report, it lists **Changed after the challenge** (the findings applied), **For you to decide** (the cuts, the escalations, and the `amend` findings that were not applied for a reason other than the refiner declining them, each with its proposed text: apply one with `/ai fix`), **Declined** (with the refiner's reason), and one line saying whether the challenge found nothing, was skipped or did not run, and why. Its footer has one line per agent: the challenger with its cost, the refiner with the cost of both its runs. Long lists are cut to fit the platform's comment limit, and the report says so.

When it runs, and when it does not:

- It runs after the refiner delivers a refined ticket: on a new ticket, after `/ai refine`, after `/ai retry` and after your answer to a question. It does not run after a question round, nor after `/ai fix`, because you are steering then (also when a `/ai retry` came after the `/ai fix`).
- The description holds the first refined ticket before the challenger starts, and `ai/working` stays on until the report is posted, so `/ai fix` and `/ai retry` wait for the round.
- The amended ticket is not challenged again: a round has at most one challenger run and one more refiner run.
- Each run starts only while the ticket's spend is below its budget. Otherwise the report says the challenge, or the amend run, was skipped for the budget, and the `amend` findings go under "For you to decide".
- If the challenger fails, times out or gives no usable report twice, or if the refiner's amend run fails, asks a question or drops an ID, the first refined ticket stands, the report says why, and the ticket is **not** marked `ai/failed`. If you edit the description while the round runs, your edit stays and the `amend` findings go under "For you to decide". If you pause the ticket (`/ai stop`), the description keeps the last version the engine wrote.

**Principles.** If the repository has a non-empty `.ai-harness/principles.md` on its default branch, the challenger is told to read it and cites it in the findings that rest on it. People write it: the repository's standing preferences, such as "no new syntax when an existing mechanism works". The harness never writes it.

Then:

- **Something to change?** Comment **`/ai fix <what to change>`**: the refiner refines it again from the current version, with your instruction. You can also edit the description yourself.
- **Right as it is?** Comment **`/ai approve`**. The ticket moves to Todo; on `feature@9`, to Architecture when the refiner's design verdict is "required" (see [The design verdict](#the-design-verdict-feature9)). Edit or delete the verdict before approving to skip the design; `/ai design` gets one anyway.
- **Split proposed?** `/ai approve` creates each part as a ticket of its own, in Todo, starting with "Split from #n", and closes this ticket with links to them. Edit or delete a part in the description before approving; the engine reads what is there. Run again after a failure, it creates only the missing parts.
- **Clear enough already?** `/ai approve` moves it to Todo as it is. To refine or design a ticket in Todo, comment `/ai refine` or `/ai design` (`feature@6`).

### Start the work

Comment **`/ai start`** on a ticket in Todo. It moves to In Progress, and within a few minutes:

1. a "⏳ The `implementer` agent is working…" comment appears, with a link to the run and the model and effort the run uses, and whether it delegates ([Delegation](#delegation)); the same wording as the report's footer, and an `/ai ask` reply shows them too;
2. it is replaced by a ✅ report (what changed, how it was checked, the files, model, tokens and cost) and a link to the new pull request;
3. the ticket moves to In Review, and the reviewer starts.

### Ask on a line of a pull request

A reviewer can write `/ai ask …` as a **line comment** on a pull request's diff (on a line, a range of lines or a whole file). The `assistant` answers with what it knows for a question in the conversation (the branch, the diff, the description and the linked ticket) plus the comment's file, line and diff hunk and the earlier comments of its thread. A follow-up `/ai ask` in the same thread also sees the thread's earlier questions and answers.

- **Where the answer goes.** On GitHub, a reply in the line's thread: a "⏳" placeholder edited into the answer, with the run footer. Gitea's API cannot reply in a thread yet (`CanReplyInThread` in `internal/forge/gitea/linecomments.go`, to be turned on once `make test-forge-it` shows it works), so on Gitea the answer is a comment in the pull request's conversation that names the file and line and links the line comment.
- **Only `/ai ask` works in a line comment.** Any other command gets a reply saying so; write it in the conversation instead. Line questions are answered on **open** pull requests only; on a merged or closed one the reply says so. A line comment without `/ai`, one by the bot, and one by a user who may not command agents get no reply, and a paused harness answers with the paused notice.
- **An outdated line.** If the diff has changed since the comment, the agent gets the hunk recorded with the comment and is told the line may have changed.
- **When it runs.** A new line comment starts a run (the `pull_request_review_comment` trigger of the agents workflow). A comment in a review that is still pending is not visible yet: it is answered when the review is submitted. Each run looks at every line comment of the pull request, so a missed event is made up by the next run. The conversation's commands come before the line comments' ones, and a run answers at most three in all.

### Answer a question

If the implementer needs a decision, its comment becomes a ❓ question and the ticket gets `ai/needs-input`. The question comes first; under **What the agent found** follows what the agent wrote before it, which the question may refer to (cut at 8 000 bytes). **Reply in a plain comment** (no `/ai`); the agent resumes with your answer. Only allowed users' replies count.

### Review and merge

When the reviewer finds no blocking issue, the ticket waits in In Review. Review the pull request like any other, then merge it: the ticket moves to Done. If you want changes, either:

- **submit a review that requests changes**: the ticket goes back to the implementer with your review; or
- comment **`/ai fix <what to change>`** on the ticket or on the pull request.

The implementer continues on the same branch and pushes to the same pull request.

**When the pull request conflicts with its base.** Comment **`/ai resolve-conflicts`** on the ticket or on its pull request, optionally with guidance after it (`/ai resolve-conflicts keep both entries in docs/releases.md`). It brings the pull request's branch up to date with its base without a fix round: the trunk for a ticket's pull request or a parent pull request, the parent branch for a part's. The ticket stays where it is: no ticket, part or pull request is created, no review round is counted and the review count does not start again, and no reviewer runs afterwards (comment `/ai retry` if you want one).

- The engine merges the base into the pull request's branch in its own checkout. If the branch already holds the base, nothing is pushed and the reply says it is up to date.
- A clean merge is pushed as it is, never forced, with no agent run and no cost. Its commit says `Merge <base> into <branch>`, with `Requested by @<you>` and `Refs #<ticket>`.
- A conflicting merge goes to the implementer with only the merge task: resolve each conflict keeping the intent of both sides, change nothing else except what the project's checks require, and report one line per conflicting file (`<path>: <how it was resolved>`). The checks run as in any implementer run, up to 2 attempts. The engine then commits the merge and pushes it to the same branch, never forced. The text after the command reaches the agent as guidance.
- The report goes on the ticket, in one comment: the conflicting files and how each was resolved, the other files the agent changed, the checks, and the merge commit's short hash. It counts against the ticket's budget like any run. On the pull request, the command gets one line that links the report.
- The ticket's `ai/*` label is put back as it was, whatever the outcome (`ai/needs-input` or `ai/failed` stay). Every ending says how to go on with `/ai resolve-conflicts`, never `/ai retry`: if markers are left or a check still fails after the attempts, or the agent asks a question, nothing is pushed and the branch is as it was; post the command again with guidance after it, or merge by hand. Once the ticket's spend has reached its budget, the merge is abandoned before any agent runs: comment `/ai resolve-conflicts --budget <usd>`.
- The rules of any run hold. It works on a ticket in review whose rework goes to the implementer (In Review on `feature@4` to `feature@9` and on `bug@1`), on an open pull request the harness account opened; in another state the reply names the step that applies (`/ai retry` or an answer in In Progress, `/ai start` in Todo; in Split the engine does not merge the trunk into a parent branch while its parts are open). It is declined while an agent works on the ticket (`ai/working`) or under `ai/paused`. The agent's changes under `.gitea/` or `.github/` are handed over as a patch in a comment on the pull request, while the CI files the base brings stay in the merge commit; a conflict in such a file keeps the base's version. A branch that moves during the run is handled as below, except at the end: when the commit is kept, the ticket gets back the `ai/*` label it had (no `ai/failed`), and the report says to merge the kept branch by hand or post `/ai resolve-conflicts` again. A clean merge whose push is rejected is merged again on the new tip, up to 3 pushes. If the platform refuses the push (a protected branch, or on GitHub a workflow file the App may not change without the **Workflows** permission), the reply gives the reason and the branch is as it was. If the base branch no longer exists, the reply names it: restore it first.

**When the branch moves during a run.** A run fetches its branch when it starts and pushes when it ends. If someone pushes to the branch in between (you, or the engine merging a parent branch into a part's), the run's push is rejected. The engine then merges what the branch gained into the run's commit and pushes again, never forced. A merge that conflicts goes to the implementer in the same run, as a conflict at the start of a run does. It tries up to 3 pushes. If the conflict is still unresolved after the attempts, the branch keeps moving, or the job's time runs out meanwhile, the engine pushes the run's commit to a branch of its own, `<branch>-kept-<short sha>`, and the run fails (`ai/failed`). Its comment names that branch and the conflicting files: merge it into the ticket's branch yourself, or comment `/ai retry`. A push refused for another reason (protection, permission) fails the run as before, with the reason.

**Findings about the parent pull request.** When the reviewer reviews the parent pull request of a split ticket, it anchors a blocking finding that only the pull request description can fix as `` `[pull-request] PR description` `` (the tag goes before the anchor, like `[affected]`). The engine reads these tags from the review. When every blocking finding is so tagged, the ticket goes back to In Progress for a rework of the pull request, whose description the implementer may rewrite. A blocking finding without the tag, or one the engine cannot read, counts as a code finding. The engine keeps the two kinds apart in a review that mixes them. Other reviews are unaffected: the tag is asked only for a parent pull request.

**CI changes are yours to apply.** The harness never pushes an agent's change under `.gitea/` or `.github/` (see [Guardrails](#guardrails)). When the ticket needs one, a new release workflow for example, the implementer still writes it; the engine takes it out of the commit and puts it in the pull request, under **CI changes for you to apply**, as a patch with the files it touches. It is in the description of a new pull request, and in a comment on one that was already open; the ✅ report on the ticket points to it. A run that ends without a pull request (a ❓ question, or a failure) keeps the patch in its comment on the ticket instead, so it is never lost. If the pull request is merged without them anyway, the harness says so on the ticket when it closes (**CI changes not applied**, with the files and a link to the patch): apply them in a pull request of your own. It counts a file as applied once the default branch holds a change to it (or no longer has a file the agent deleted), so you may adapt the patch before applying it. Read it, then apply it on the pull request's branch before you merge: save it as `ci.patch`, run `git apply ci.patch`, commit and push. A later run of the agent starts from your commit.

**Apply a handed-over patch with a comment.** Under the patch, the handoff says: "To apply it as is, comment `/ai apply-ci <digest>`". The digest is the first 12 hexadecimal characters of the SHA-256 of the patch as shown, so the command applies exactly what you read: a patch whose text was edited has another digest and is refused. A handoff too large to show (over 50 000 bytes) has no command line: make those changes by hand, or comment `/ai fix` to have the agent split the work. Anyone who may command agents can post it, on the ticket or on the pull request. It runs no agent and costs nothing. It reads only text the harness account wrote: the description of a pull request it opened, its comments on the pull request, and its comments on the ticket. Where the handoff is decides where the patch goes:

| Where the handoff is | The patch goes to |
|---|---|
| The description of a harness pull request, or a harness comment on it (a first run, or a later round) | That pull request's head branch |
| The ticket's report of a run that stopped before a pull request (❓ or a failure) | The head branch of the ticket's open pull request; with none, a new pull request |
| The ticket's report of a run that changed only CI files | A new pull request |

A new pull request is for the branch `ai-ci/<ticket>-<digest>`, made from the ticket's base branch (the parent branch, for a part of a split ticket) and opened by the harness account. It holds only the patch, and its description says `Refs #<ticket>` and that a human reviews and merges. It is not the ticket's own pull request: the reviewer does not review it, and merging it does not close the ticket.

Before it writes anything, the command checks that the patch is a handoff of CI files only (every path under `.gitea/` or `.github/`, none renamed), that the target pull request is open and was opened by the harness account, that no agent is working on the ticket (`ai/working`; post the command again once the run ends), and that each file on the target branch is still the version the agent started from (a new file is still absent). A refusal names the files and suggests `/ai fix` or applying by hand. It then applies the patch, checks that each file holds the version the patch makes, commits only the patch as the harness account (`ci: apply the CI changes handed over in #<n>`, with `Requested by @<you>` and `Refs #<ticket>`) and pushes without force. If the branch moved meanwhile, the push is refused and the reply says to post the command again.

The reply gives the short commit hash and, for a new pull request, its link. The handoff is edited: its apply instructions now read "Applied in `<sha>` at @<you>'s request", and its patch stays. Posting the command again for an applied handoff only says where it was applied. If a run is interrupted after the push, posting it again makes no second commit: it finds every file already in place and completes the pull request, the edit and the reply. On Gitea, the push starts the pull request's workflows with the repository's secrets, which is intended once a person has asked for the patch. On GitHub, the App needs the **Workflows** permission to push under `.github/workflows`; without it the reply says so.

### Stop or retry

- **Stop one ticket:** comment `/ai stop`. The ticket gets `ai/paused`: no state agent (implementer, reviewer) starts on it, and a run already going stops before it pushes or posts, discarding its work. `/ai ask` still answers. A move command still moves the ticket, and the reply says no agent starts until `/ai resume`.
- **Resume it:** comment `/ai resume`. It removes the pause and starts the agent due in the ticket's current state.
- **Stop everything:** set the Actions variable `HARNESS_PAUSED` to `true` on the repository, or on the `homelab` organisation for all repositories. From the next event, no agent starts and commands are declined with a reply. Delete the variable to resume; a ticket then needs a new event (a `/ai retry` or a move command) to start its agent.
- **Retry after a failure:** comment `/ai retry` on the ticket or its pull request. The agent of the ticket's current state runs again, once. Moving the ticket out of its state and back still works too.
- **Go over the ticket's budget:** comment `/ai retry --budget <usd>`, for example `/ai retry --budget 15`. The ticket gets that new budget and the agent runs again ([Ticket budget](#ticket-budget)).
- **Go past the review round cap:** on a ticket stopped at the cap (`ai/needs-input` after the review at the cap), comment `/ai retry --rounds <n>`, for example `/ai retry --rounds 2`. The implementer fixes the findings of the review posted at the cap, without a new review, and the reviewer and the implementer go on for up to n more rounds ([Review rounds](#the-review)). On a ticket that is not stopped at the cap the command does nothing and says so: plain `/ai retry` runs the state's agent again.

### Next possible actions

You do not have to remember what to do next: the harness tells you, in a collapsed **Next possible actions** block.

- **In the description**, at the very end (after your original request). It shows the ticket's state (column and label), the moves you may make from there (each as the command that makes it), the agent the state runs (its report follows in a comment), the `/ai` commands that work right now, and what each `ai/*` label on the ticket asks of you (`ai/paused` asks for `/ai resume`). In review, without `ai/working` or `ai/paused`, it lists `/ai resolve-conflicts` for when the pull request conflicts with its base (the block is built from the labels, so it lists it whether or not the pull request conflicts). A closed ticket says it is done and lists only `/ai ask`; a ticket in Split says it waits for its parts and closes on its own once they are done, and lists `/ai start` to start its parts.
- **In the description of the ticket's pull requests**, at the end, when the harness account opened the pull request and it is linked to the ticket (branch `ai/<n>-…`, or `Closes #<n>`). It is the ticket's block and names the ticket (`Ticket #<n> is in …`). A pull request a person opened, and the `ai-ci/…` pull request that `/ai apply-ci` opens, get none. When the ticket closes, the block of the pull request merged for it reads "done"; one closed without merging keeps the block it had.
- **CI patches on a pull request.** When the implementer hands over a CI patch it may not push (see [Review and merge](#review-and-merge)), the block on the pull request lists each patch not yet applied: the command `/ai apply-ci <digest>` to comment on the pull request, the files it changes, and where it is (the description, or a link to the harness's comment that holds it), oldest first. A patch too large to show is listed with its files and no command: apply it by hand, or comment `/ai fix`. A patch leaves the list once `/ai apply-ci` has applied it. A patch you applied by hand stays listed, because the harness cannot tell. Only patches written by the harness account are listed. The implementer's report on the ticket gives the same command.
- **In comments**, at the end of what the harness already posts when a run ends (the report, the ❓ question, the failure, including a run the stale-run sweep failed, and the report of `/ai resolve-conflicts`) and of its reply to `/ai approve`, the move commands, `/ai fix`, `/ai stop`, `/ai resume`, `/ai retry` and `/ai migrate`. `/ai ask` answers, replies that decline a command, and the notes about reverted moves carry no block. On a pull request, the block names the ticket it describes (`#<n>`). The harness never posts a comment only to carry the block.

The block is rebuilt, in the ticket and in its pull requests, within about a minute of any change to the ticket's status label, its `ai/*` label, its workflow version, or when it is opened or closed, and by the 15-minute reconcile. It is written only when its content changes. A pull request the harness cannot read, or write, is logged and left for the next rebuild. It is built from the workflow version and the labels, so it is right for every version without anyone maintaining text.

The block sits between `<!-- ai-harness:next -->` and `<!-- /ai-harness:next -->`. **Edits inside the markers are overwritten**, and a deleted block comes back at the end of the description; edits outside them are kept. If a description holds a start marker with no end marker, or more than one block, the harness leaves it alone and logs a warning until you fix the markers. Tickets with `harness/ignore`, or a workflow the harness cannot use, get no block, and nor do their pull requests. The agents never see it, in a ticket or in a pull request.

## Comment commands

Write them at the start of a comment, on an issue or a pull request. Only the repository owner and the users in the repository variable `HARNESS_ALLOWED_USERS` are served; other comments are ignored.

| Command | Where | What it does |
|---|---|---|
| `/ai ask <question>` | any issue or PR | The read-only **assistant** answers from the repository's code and history, citing `file:line`. In the conversation of an **open pull request** it sees the change: the PR's head branch is checked out, and the task holds the PR's title, branches and description, the commands for its diff and commits against the base, the earlier comments of the conversation, and the linked ticket (from an `ai/<n>-…` branch or `Closes #n`) with its description and discussion, which holds the agents' reports and your answers to their questions. It explains why something was done only from that recorded text and says when none of it records the intent. If the branch cannot be fetched (deleted, or from a fork) the answer says it cannot see the code; if no ticket is linked, or it cannot be read, the task says so. On a merged or closed PR it answers as on an issue. In a **line comment** of an open PR's diff it also gets the file, line and diff hunk ([ask on a line](#ask-on-a-line-of-a-pull-request)). |
| `/ai fix <what to change>` | a ticket in review, or its PR; a ticket in Refinement or Architecture | In review: sends the ticket back to the implementer, which reads your instructions with the review. On a `feature@8` ticket that owns a parent branch, it opens a fix part from your instruction instead (see Fix parts), and so does a person's request-changes review of the parent pull request. In Refinement: the refiner refines the ticket again with your instructions. In Architecture: the architect designs it again; name the option you choose, for example `/ai fix O-2`, and name the requirement a design misses (`/ai fix O-1 breaks NFR-3: ...`) rather than asking for all of them. In Split: only lists the parts. Takes `--model` and `--effort` (below). |
| `/ai approve` | a ticket in Refinement or Architecture; a bug in Confirm | Approves the refined (or designed) ticket: moves it to Todo (on `feature@9`, a ticket in Refinement whose design verdict is "required" goes to Architecture instead, and the architect starts), or, with a proposed split, creates the parts in Todo, then closes the ticket (`feature@4`, `feature@5`) or moves it to Split, open (`feature@6`; on `feature@7` it first makes the parent branch and its draft pull request). On a bug in Confirm: moves it to Fix. In Split: only lists the parts. |
| `/ai start` | a ticket in Todo; a ticket in Split | Moves it to In Progress; the implementer starts. In Split: starts every part still in Todo that no open issue blocks, each as `/ai start` on the part would, and the ticket stays in Split (see Architecture and Split). On a part that an open issue blocks: moves nothing and names the blockers. |
| `/ai design` | a ticket in Refinement or Todo (`feature@6`) | Moves it to Architecture; the architect starts (after refinement). |
| `/ai refine` | a ticket in Todo or Architecture (`feature@5`, `feature@6`) | Moves it to Refinement; the refiner starts. |
| `/ai reproduce` | a bug in Triage or Confirm | Moves it to Reproduce; the reproducer starts. |
| `/ai back` | a feature in In Progress; a bug in Fix or Reproduce | Moves it back one step: In Progress → Todo, Fix → Confirm, Reproduce → Triage. |
| `/ai retry` | a ticket, or its PR | Runs the agent of the ticket's current state again, after a failure or to start over. Takes `--model`, `--effort` and `--budget` (below). With `--rounds <n>`, on a ticket stopped at the review round cap: grants n more review rounds and has the implementer fix the review posted at the cap, without a new review ([Review rounds](#the-review)); `--model` and `--effort` then apply to that implementer's next run, on the fix part when one opens. |
| `/ai stop` | a ticket, or its PR | Pauses the ticket (`ai/paused`): no agent starts, and a running one stops before it pushes or posts. |
| `/ai resume` | a ticket, or its PR | Removes the pause and starts the agent due in the ticket's current state. A ticket that is not paused is left as it is. |
| `/ai migrate <workflow>@<version>` | a ticket, or its PR | Moves the ticket to another workflow version, keeping its status. |
| `/ai apply-ci <digest>` | a ticket, or its PR (not a line comment) | Applies the CI patch a handoff shows, once you have read it ([Review and merge](#review-and-merge)). |
| `/ai resolve-conflicts [guidance]` | a ticket in review, or its PR (not a line comment) | Merges the pull request's base into its branch: pushes a clean merge as it is, and has the implementer resolve a conflicting one, with your guidance, then runs the checks. The ticket stays in review, and no review round is counted ([Review and merge](#review-and-merge)). Takes `--model`, `--effort` and `--budget` (below). |
| *(plain reply)* | a ticket with `ai/needs-input` | Answers the agent's question; the agent resumes. |

**The move commands** (`start`, `design`, `refine`, `reproduce`, `back`, and `approve` on a bug) work on every workflow version, and only on a ticket (on a pull request they point to its ticket). A command moves the ticket only if its pinned workflow version lets a human make that move from the current state; otherwise nothing changes and the reply lists the commands that work there. A ticket already in the target state is left as it is, and the reply says so. While an agent works (`ai/working`) a move is declined: wait, or `/ai stop` first. On a paused ticket the move is made, and the reply says no agent starts until `/ai resume`. A closed ticket, or one marked `harness/ignore`, does not move. The reply names the new state and ends with the "Next possible actions" block.

**Model and effort for one run.** The commands that start an agent (`ask`, `fix`, `retry`, `approve`, `resolve-conflicts` and the move commands) take `--model` and `--effort` before the rest of the command, for example `/ai fix --effort max match NFR-2 and NFR-3` or `/ai retry --model strong --effort xhigh`. `--model` takes an alias of `harness/claude.yaml` (`fast` for Haiku, `default` for Sonnet, `strong` for Opus, `xstrong` for Fable 5.2) or a `claude-*` model id; `--effort` takes `low`, `medium`, `high`, `xhigh` or `max`. They apply to the next run of the agent the command starts, then the agent's own settings apply again; the run's footer shows the model and effort it used. A wrong flag gets a reply saying why, and the command does nothing. A command that starts no agent (`/ai approve` into Todo, a move into a state without an agent) says the flags change nothing. A stronger model or a higher effort costs more (Fable 5.2 costs twice Opus's price per token), and counts against the ticket's budget like any run.

**More review rounds.** Only `/ai retry` takes `--rounds <n>`, a whole number of 1 or more and at most `limits.max_review_rounds` (5 by default), among its other flags in any order, for example `/ai retry --rounds 2 --budget 15 --effort max`. Any other command with `--rounds`, `/ai ask` included, gets a reply saying so, and does nothing. A wrong value, a value above the ceiling or another wrong flag in the same command gets a reply saying why, and nothing is done. The grant is refused, with nothing done, on a ticket that is not stopped at the cap (in another state, below the cap, or after a grant, a person's `/ai fix` or a request-changes review already acted on the review at the cap), on a paused ticket, while an agent works, without an open pull request, or where no state takes the fix. If two grants are posted at once, one acts and the other gets the "not stopped at the cap" reply. If the fix part cannot be made, the ticket gets a failure comment and `ai/failed`, the grant stays, and `/ai retry` finishes the round; the part's first run then uses the implementer's own model and effort (use `/ai retry --model …` on the part). If the move to the implementer fails, the grant is withdrawn and the reply says to post the command again.

Each command gets exactly one reply, even when several runs start at once; a command that moves the ticket with `--model`, `--effort` or `--budget` first posts a short notice of them, so the agent of the new state reads them whichever run starts it. A failed command gets a reply saying why, with the run log; post it again to retry.

### Ticket budget

Agents stop on a ticket once their estimated cost for it reaches its budget. That cost adds up every run reported on the ticket and on its open or merged pull requests (an `ai/<n>-…` branch or `Closes #n`): in the conversation, the reviews and the line threads. Each run counts once, at its unrounded cost, even when it is reported in several places. A pull request closed without merging does not count. The check runs before an agent of a state starts; the budget is $5 unless the repository sets another in `project.yaml`. To let them go on, give `--budget <usd>` to a command that starts a ticket's agent (`fix`, `retry`, `approve`, `resolve-conflicts` and the move commands), for example `/ai retry --budget 15`. The value is in dollars (`15`, `7.50` or `$15`) and is the ticket's new total, not an amount to add: it must be more than what agents have already spent there, or the run stops again. Unlike `--model` and `--effort`, it stays for the rest of the ticket's life, until another `--budget` changes it. It can lower the budget too. With `--rounds`, as in `/ai retry --rounds 2 --budget 15`, the budget applies to the ticket just the same. A grant without `--budget` on a ticket at its budget is still recorded and acts: the implementer then stops with "Ticket budget reached", and `/ai retry --budget <usd>` goes on with the grant in force.

A command can give a ticket at most **$50**, the ceiling. A `--budget` above it gets a reply saying why, and nothing is done. A repository sets its own ceiling with `limits.max_ticket_budget_usd` in `.ai-harness/project.yaml` (0 means no ceiling), and the harness default is `defaults.max_ticket_budget_usd` in `harness/claude.yaml`. The ceiling is never below the budget tickets get without a command, and there is none when that budget is no limit. A budget recorded before the ceiling was lowered counts as the ceiling. Once agents have spent the ceiling on a ticket, the "budget reached" comment says to raise `limits.max_ticket_budget_usd` first. The bot records it on the ticket ("💸 The budget of this ticket is now $15.00"), and the engine checks each record against the command it names: the command must ask for that same amount, and its author must be allowed to command agents, so a forged record, in an agent's report for example, is ignored. `/ai ask` takes no `--budget`, since answers never stop at the budget (their cost still counts toward it).

## Labels

| Label | Meaning | Who sets it |
|---|---|---|
| `status/refinement`, `status/todo`, `status/in-progress`, `status/in-review`, `status/done`; `status/architecture`, `status/split` (`feature@6`); `status/triage`, `status/reproduce`, `status/confirm` for bugs | Where the ticket is. Exclusive: a ticket has one. | the move commands, the engine (agent moves, closing, and the move to Split) |
| `workflow/feature`, `workflow/bug` | "Use this workflow", as set by the issue template. | you or the template |
| `workflow/feature@6` | The workflow **version** the ticket follows. Pinned when the ticket is first seen, and kept until `/ai migrate`. | the engine |
| `ai/working` | An agent is running. | the engine |
| `ai/needs-input` | An agent asked a question, or the review round cap was reached (the round at the cap, 3 by default, requested changes). Reply, or `/ai fix <what to do>`, which also starts the review count again; at the cap, `/ai retry --rounds <n>` grants more rounds. At the cap, the stop message and the "Next possible actions" block name the command to use, with `--budget <usd>` when the ticket is close to its budget ([The stop message](#the-review)), and the block's advice says that the review round cap was reached instead of asking for an answer. | the engine |
| `ai/failed` | The last run failed; its comment says why and links the log. | the engine |
| `ai/paused` | No state agent runs on this ticket; `/ai ask` still answers. | `/ai stop` (`/ai resume` removes it) |
| `harness/ignore` | Not a ticket: no workflow, no board, no agent. The weekly digest carries it. | you, or the digest |

**A person's change to a `status/*` label or to `ai/paused` is reverted**, whoever makes it (owners and admins included). Only the harness account sets them, because every move has a command (`/ai start`, `/ai back`, `/ai stop`, `/ai resume`, …) that checks the workflow's rules, keeps the board and the agents in step, and records the move; a label set by hand skips all of that. Within about a minute the harness puts the label back as it was (adding, removing or replacing a status label alike; a ticket opened with a status label starts in the first state) and posts one comment that names the commands that apply from the restored state. No agent starts on the change, and a closed ticket stays in Done. If you add `ai/paused` while an agent runs, the harness removes it; a run that saw it first stops, and its comment says to `/ai retry`.

## Workflow versions

A published workflow version never changes; changes come as a new version. Tickets keep the version they started with:

| Version | Before the work | In Progress | In Review |
|---|---|---|---|
| `feature@9` | as `feature@8`; the refiner gives a design verdict, and `/ai approve` in Refinement sends a ticket judged "required" to the architect (Architecture) | as `feature@8` | as `feature@8` |
| `feature@8` | as `feature@7` | as `feature@7` | as `feature@7`; changes requested on the parent pull request open a fix part, and the ticket waits in Split again |
| `feature@7` | as `feature@6`; a split ticket gets a parent branch and a draft pull request, and waits in Split | implementer, asking first; a part's pull request targets the parent branch | reviewer; once the parts are done, the parent pull request as a whole |
| `feature@6` | refiner (Refinement), then `/ai approve`, or the architect (Architecture) first; a split ticket waits in Split | implementer, asking first | reviewer |
| `feature@5` | refiner (Refinement), then `/ai approve` | implementer, asking first | reviewer |
| `feature@4` | none: tickets start in Todo | implementer, asking first | reviewer |
| `bug@1` | reproducer (Reproduce), then you confirm | implementer (Fix) | reviewer |

A repository chooses the version new tickets get (`workflows.enabled` in `.ai-harness/project.yaml`). To move a ticket to another version, comment **`/ai migrate feature@5`**. It keeps its status, so the move is refused when that status is not a state of the target; the reply lists the target's states. You can migrate between workflows too, for example a ticket filed as a feature that turns out to be a bug.

A version can be removed from ai-harness once no open ticket there is pinned to it: `harness workflows` lists them, and CI fails a pull request that removes a version still in use. Another repository meets the removal when it upgrades: `harness upgrade` stops while one of its open tickets is pinned to a version the target release removes. A removed version's number is retired: closed tickets keep its label, so `validate --base` refuses to publish that number again. `feature@1` to `feature@3` were retired after the first friction round.

## When something goes wrong

- **`ai/failed` on a ticket:** read the bot's comment (it names the cause) and follow its **Run log** link. The log has a transcript of the run: one line per tool call, message and tool error. Retry with `/ai retry`.
- **"The agent changed only CI files":** the whole change was under `.gitea/` or `.github/`, so there was nothing to push and no pull request was opened (`ai/failed`). The comment holds the patch: apply it in a pull request of your own, then move the ticket on, or `/ai retry` if work is left for the agent.
- **"The agent could not start: its command line is too large":** the agent's definition (its prompt, its subagents or its tool rules) does not fit on the command line, so its process never started. A retry, `/ai ask` or `/ai resolve-conflicts` fails the same way until the cause is removed, and nothing in the ticket can shorten it: report it to the harness maintainers. A state run that fails this way gets `ai/failed`.
- **"The agent could not start: its task is too large":** an agent's task holds at most 256 000 bytes. The task of a state's agent (the implementer, the reproducer, the refiner, the challenger, the architect and the reviewer) is first cut to fit, in this order: the ticket's discussion, the review feedback (oldest first), the description of the pull request, the technical design, the refined ticket, the split, the original request, and last the ticket's description; a note at the top of the task tells the agent what was cut or left out, and the job log has a warning. The instructions, the report format, your answer, the design verdict, the binding decisions, the checks report, the challenge's findings, the merge section and the note on kept CI changes are never cut. The task of `/ai ask` is cut the same way: first the earlier comments (of the ticket, of the pull request conversation, of the linked ticket and of the line's thread), then the description of the pull request, and last the ticket's description; your question and the diff hunk of a line question are never cut. This message means the task is still over the limit once every part that can be cut is (or, for the other tasks, that it is over the limit at all), so the agent did not start and nothing was spent. A retry fails the same way until the part the comment names is shortened: do what the comment says (shorten your answer, your question or your guidance, for example), then `/ai retry`, or post the command again. When the comment says the engine writes that part, report it to the harness maintainers. A state run that fails this way gets `ai/failed`.
- **"Ticket budget reached":** the agents' estimated cost on this ticket reached its budget ($5 by default). To go on with this ticket only, comment `/ai retry --budget <usd>` with more than the amount spent and at most the ceiling, $50 by default ([Ticket budget](#ticket-budget)). To raise it for every ticket, set `limits.ticket_budget_usd` in `.ai-harness/project.yaml` (0 means no limit), then `/ai retry`.
- **"Changes requested, but this was review round r of n":** the review round cap stopped the loop (`ai/needs-input`). Comment the `/ai retry --rounds <n>` command the message names for n more rounds (at most `limits.max_review_rounds`, 5 by default); it adds `--budget <usd>` when the ticket is near its budget, and says to raise `limits.max_ticket_budget_usd` when the ticket has spent it. Or merge, fix by hand, or `/ai fix <what to do>`. A reply "not stopped at the review round cap" means the ticket is elsewhere, below the cap, or someone already acted on the review at the cap: use plain `/ai retry`. A reply that the review posted at the cap was not found (it was deleted, or its heading was changed) leaves `/ai fix <what to do>`.
- **"This run never reported":** the job was killed (its 55-minute limit, or a lost runner) before the agent finished. The engine stops its agents and checks 5 minutes before that limit (the job deadline, below), so this is left for a job that setup or a lost runner cut short. The reconcile, every 15 minutes, marks such runs failed after 70 minutes. `/ai retry`.
- **"The harness is paused":** the `HARNESS_PAUSED` variable is set on the repository or the organisation.
- **Nothing happens after a command:** look at the repository's **Actions** tab. `harness` runs sync the board and `agents` runs run the agents. A run waits for a free runner; the image is pulled on each job.
- **The card is in the wrong column:** the label wins. Wait for the reconcile (every 15 minutes, or run the `harness` workflow by hand from the Actions tab).
- **"secret … is not available":** the repository cannot see the Claude secret of its `claude.auth` (`CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY`) or `AI_BOT_TOKEN`. See [onboarding.md](onboarding.md#secrets).
- **"secret … does not start with …":** the secret holds the other kind of credential, or something else. Store the credential of `claude.auth` in its secret, or change `claude.auth` ([Claude credential](#claude-credential)).
- **"Invalid bearer token":** the Claude token was copied with a line break. Re-enter it as one line of 108 characters starting with `sk-ant-oat01-`.

## Guardrails

- Agents **never merge or approve**. The default branch is protected: only maintainers push and merge, and the bot pushes `ai/*` branches.
- Agents **never get the Gitea token**. The engine does every write; the checkout does not store the token either.
- The implementer **cannot commit, push or reach the network**. Changes it makes under `.gitea/` or `.github/` are never pushed, because a pull request from the same repository runs that branch's workflows with the repository's secrets, before anyone reviews them. The engine hands them to you as a patch in the pull request instead ([Review and merge](#review-and-merge)); the reproducer's are only reverted. Only a person's `/ai apply-ci <digest>` makes the engine push such a patch, and only the one that person read. On GitHub, the bot's App has no **Workflows** permission unless you grant it, so GitHub would refuse such a push anyway.
- The assistant and the reviewer are **read-only**.
- Agents run **isolated** from local configuration: the repository's own settings only, with no MCP servers and no skills.

## Delegation

An agent works on the model its workflow gives it and stays responsible for the outcome. Wide searches, long files and build and test output would fill its context, so it hands that work to **subagents** on simpler models. Each subagent works in its own context and returns only its result. The agent briefs it, checks what it returns, asks again or does the work itself until the result meets the ticket, and keeps the design, the decisions and the check against the ticket. It keeps all its own tools, so delegating is its choice, not a rule the engine forces. Any saving in cost is a side effect.

**On by default.** The agents that delegate are the refiner, the architect, the implementer, the reproducer and the reviewer. The assistant does not: its runs are short (about 15 s and $0.07), so starting a subagent would cost more than it saves.

**Tiers.** The subagents' models follow from the run's final model, after the workflow state, `project.yaml` and `--model` overrides. The aliases of `harness/claude.yaml`, with a repository's `claude.models` in their place ([Claude settings per repository](#claude-settings-per-repository)), rank `fast` < `default` < `strong` < `xstrong`. M-2 (searches, extracts, command output) is two ranks below the run's model and M-1 (mechanical patches, implementer only) one rank below, never below `fast`:

| Run's model | M-1 | M-2 |
|---|---|---|
| `xstrong` | `strong` | `default` |
| `strong` (refiner, architect, implementer, reviewer) | `default` | `fast` |
| `default` (reproducer) | `fast` | `fast` |
| `fast`, or a model id that matches no alias | delegation off for that run | |

So `/ai retry --model xstrong` on a strong agent shifts the tiers for that run only. If two aliases name the same model id, the higher rank counts.

**What each agent delegates, and what it keeps.** Every delegating agent can start the `harness-scout` subagent (M-2). It searches, reads files, git history and command output, and returns only what matters; it cannot edit files. Of its main agent's tools it loses every one that writes (`Edit`, `Write`, `gofmt`, `git rm`, `git mv`, `mkdir`, `go mod tidy`), and a broad rule such as `Bash(make:*)` or `Bash(golangci-lint:*)` becomes the checks it covers: `make check`, `make fmt-check`, `make vet`, `make lint`, `make test`, `make validate` (those exact commands) and `golangci-lint run`. The commands that rewrite files (`make fmt`, `make clean`, `golangci-lint fmt`, `--fix`, and the like) are refused to it outright.

| Agent | Delegates | Keeps |
|---|---|---|
| refiner, architect | wide searches, summaries of long files or git history | reads every file it cites; the requirements, options and decisions |
| reviewer | build, vet, test and lint (only the failures come back), searches for callers of the changed code | reads the diff and the code it judges; the verdict |
| implementer | searches, extracts from long files, build, test and lint (only the failures); to `harness-patcher` (M-1), only mechanical patches it specifies exactly, such as a rename or the same change at many call sites, and the patcher builds after patching | the design and every other edit; it reads the resulting diff after each delegated patch |
| reproducer | searches and test runs | writes the failing test |

**Limits and rules.** A subagent has only tools its main agent has (with the repository's additions) and is refused everything the main agent is refused: no `git push`, no `git commit`, no network, and no `Edit` or `Write` where the main agent is read-only. A change a subagent makes under `.gitea/` or `.github/` is handed over as a patch like the main agent's ([Guardrails](#guardrails)). A subagent cannot start subagents. A run uses only the subagents the harness defines, never those in the repository's `.claude/agents/` or the CLI's built-in ones; their definitions, prompts and models come from the harness. Each subagent call stops after **20 turns** (`defaults.subagent_max_turns` in `harness/claude.yaml`; an agent definition can set its own `subagent_max_turns`). A subagent that fails or stops at its limit does not fail the run: the main agent gets the outcome and carries on. The run's effort applies to the main agent only, and the run's timeout bounds everything.

**Turning it off.**

- In the catalog, per agent: `delegation: off` in `harness/agents/<name>.yaml`, with a `delegation_reason:` that says why (the assistant's does). It stays off whatever `project.yaml` says. `defaults.delegation` in `harness/claude.yaml` sets the default for every agent.
- Per repository, for all its agents: `delegation: off` in `.ai-harness/project.yaml`. The setting is not offered per agent or per run.

**In the footer.** A run's footer says `delegation on`, or `delegation off (<reason>)` with the reason `catalog`, `project.yaml`, `fast` (the run's model is `fast`) or `no rank` (the model matches no alias). It names every model that did work in the run, and its tokens and cost cover the main agent and its subagents, so the ticket budget and the digest count them. The "⏳" comment shows the status and the M-1 and M-2 models. The job log marks each step of a subagent (`[reviewer ↳ subagent claude-haiku-5-5]`), and `harness dispatch` logs one `delegation` entry per run with the status, the reason when it is off, and the M-1 and M-2 models. A run in which the agent delegates nothing names only its own model.

## Claude credential

A repository chooses how its agents reach Claude with `claude.auth` in `.ai-harness/project.yaml`:

```yaml
claude:
  auth: oauth_token   # or api_key
```

| `claude.auth` | Secret the jobs read | What it is | Starts with |
|---|---|---|---|
| `oauth_token` (default) | `CLAUDE_CODE_OAUTH_TOKEN` | a subscription token from `claude setup-token` | `sk-ant-oat01-` |
| `api_key` | `ANTHROPIC_API_KEY` | an Anthropic API key | `sk-ant-api03-` |

The setting is optional. Left out, the harness's default applies (`auth.mode` in `harness/claude.yaml`, `oauth_token`). The secret follows from the mode, so there is no other setting to keep in step. Only the chosen credential reaches the `claude` CLI: the engine removes the other from its environment, because the CLI would prefer `ANTHROPIC_API_KEY` when both are set. A secret that is missing, or that starts like the other mode's credential, fails every run with a comment saying which secret and mode to fix. Cost and the model aliases are the same in both modes.

`harness onboard --claude-auth api_key` writes the setting and the matching workflow. To change it later, edit `claude.auth`, add the new secret, and run `harness upgrade`: it rewrites `agents.yaml` to pass the secret of the mode in `project.yaml`. Bedrock, Vertex and gateways are not supported.

`claude.auth` takes the mode only: a mapping such as `{ mode: api_key, secret: … }` is refused, because the secret follows the mode.

## Claude settings per repository

`harness/claude.yaml` sets the model aliases and the run defaults of every onboarded repository. A repository can change them for its own tickets only, in `.ai-harness/project.yaml`. Every key is optional:

```yaml
claude:
  models:                  # add an alias, or replace claude.yaml's of the same name
    strong: claude-opus-5-5
    huge: claude-fable-5-2
  defaults:                # replace claude.yaml's defaults, below every agent definition
    model: default
    effort: medium
    max_turns: 40
    timeout: 30m
    subagent_max_turns: 20
agents:
  implementer:             # one agent: over its definition
    model: huge
    effort: high
    max_turns: 120
    timeout: 45m
    subagent_max_turns: 30
    tools: { allow: ["Bash(make:*)"], deny: ["Bash(rm:*)"] }   # added to the definition's rules
```

**The order.** Each setting of a run takes the value of the strongest level that sets it. A level that leaves a key out keeps the value of the level below. From the weakest to the strongest:

1. `defaults` in `harness/claude.yaml`;
2. `claude.defaults` in `project.yaml`;
3. the agent's definition, `harness/agents/<name>.yaml`;
4. `agents.<name>` in `project.yaml`;
5. the workflow state's `on_enter` (the model only);
6. the command's `--model` or `--effort`, for one run ([Comment commands](#comment-commands)).

`max_turns`, `timeout` and `subagent_max_turns` stop at level 4: neither a state nor a command sets them.

Every shipped agent sets its own `model`, `max_turns` and `timeout`, so `claude.defaults.model`, `claude.defaults.max_turns` and `claude.defaults.timeout` change none of them: use `agents.<name>` for those. `claude.defaults.effort` reaches the agents whose definition sets no effort (the assistant, the reviewer, the implementer and the reproducer), and `claude.defaults.subagent_max_turns` reaches them all.

**Aliases.** Every model reference resolves against `claude.yaml`'s aliases with `claude.models` added or in their place: `claude.defaults.model`, an agent's `model` (in its definition or under `agents.<name>`), a workflow state's `model` and `--model`. So `claude.models.strong` changes the model of every agent on `strong`, of a state that names `strong`, and of `/ai retry --model strong`, and the footer shows that id. The flag help of a command with a wrong flag lists the merged aliases. Delegation ranks a run by `fast`, `default`, `strong` and `xstrong` as the repository sets them, and picks its subagents' models from them ([Delegation](#delegation)). A run on an alias outside those four (`huge` above) has no rank and runs without delegation (`delegation off (no rank)`). `claude.models` adds and replaces only; it cannot remove an alias.

An override a command recorded keeps the model id it resolved when the engine read the command, and a fix part opened by `/ai retry --rounds <n> --model …` keeps the id the grant recorded, even if `claude.models` changes before the run.

**What is refused.** `harness validate`, `harness dispatch` (before any agent starts) and every command that reads `project.yaml` refuse, naming the key:

- an `effort` outside `low`, `medium`, `high`, `xhigh`, `max`;
- a `max_turns` or `subagent_max_turns` that is not a whole number of 1 or more (`0`, `2.5`, `many`);
- a `timeout` that is not a positive duration (`0s`, `-5m`, `40`);
- an alias name that is not a lowercase letter followed by lowercase letters, digits or hyphens, or that starts with `claude-`;
- an alias value that is not a model id: `claude-` followed by letters, digits, `.`, `_` or `-` (not another alias, not empty, no space);
- `claude.defaults.ticket_budget_usd`, `claude.defaults.max_ticket_budget_usd` and `claude.defaults.delegation` (use `limits.ticket_budget_usd`, `limits.max_ticket_budget_usd` and the top-level `delegation`), and `claude.cli` (the harness catalog pins the Claude Code CLI version).

A model reference that is neither an alias nor a model id (`agents.implementer.model: huge` with no alias `huge`) is refused by `harness validate`, by `harness dispatch` before any agent starts, and by `harness upgrade` against the target release's aliases. An agent name the harness does not have under `agents.<name>` is refused by `harness validate`.

The agent's prompt, its deny rules, its `can:` capabilities, the CLI version and the auth secret stay out of reach: `agents.<name>.tools` only adds rules. The engine reads the `project.yaml` of the job's checkout, so a change on an agent's branch takes effect once it is merged. An older engine refuses the new keys as unknown ([releases](releases.md)).

## Runners

A repository says where its two harness jobs run with `runners` in `.ai-harness/project.yaml`. The section is optional; each part left out takes the default.

```yaml
runners:
  agent:                                # the job that runs agents (agents.yaml)
    runs_on: [self-hosted, linux, x64]  # a label or a list of labels. Default: ubuntu-latest
    container: golang:1.27-trixie       # optional: the image the job runs in, with the toolchain
    setup:                              # optional: commands run before the agents, in order
      - go install honnef.co/go/tools/cmd/staticcheck@2025.1
  sync:                                 # the board-sync job (harness.yaml)
    runs_on: ubuntu-latest
    container: ""                       # optional
```

| Key | Meaning | Default |
|---|---|---|
| `runners.agent.runs_on`, `runners.sync.runs_on` | The runner's label, or a list of labels the runner must all have. An empty label is an error. | `ubuntu-latest` |
| `runners.agent.container`, `runners.sync.container` | The image the job runs in. | none: the job runs on the runner |
| `runners.agent.setup` | Shell commands, run in order, in one step before the checkout. The board-sync job has no `setup`, and `validate` rejects one. | none |

`runners` is read when the workflow files are rendered, by `harness onboard` and `harness upgrade`, so a change takes effect when the workflows are rendered again. The runner needs Linux or macOS on amd64 or arm64, with `sh`, `curl`, `tar`, `git`, and `sha256sum` or `shasum`, plus the toolchain the checks need: see [Runners](onboarding.md#runners), which also says what isolation to give the agent job.

## Limits

| Limit | Default | Where |
|---|---|---|
| Turns per run | 40 (implementer 80, assistant 25) | `max_turns` in `harness/claude.yaml` and each agent; `claude.defaults.max_turns` and `agents.<name>.max_turns` in a repository's `project.yaml` ([order](#claude-settings-per-repository)) |
| Effort per run | the CLI's default (refiner, architect and challenger `high`) | `effort` in `harness/claude.yaml` (`defaults`) and each agent: `low`, `medium`, `high`, `xhigh` or `max`; `claude.defaults.effort` and `agents.<name>.effort` in a repository's `project.yaml`; a command can change it for one run ([Comment commands](#comment-commands)) |
| Turns per subagent call | 20 | `defaults.subagent_max_turns` in `harness/claude.yaml` and `subagent_max_turns` in an agent ([Delegation](#delegation)); `claude.defaults.subagent_max_turns` and `agents.<name>.subagent_max_turns` in a repository's `project.yaml` |
| Time per run | 30m (implementer 40m, reviewer 20m, assistant 10m) | `timeout` in the same files; `claude.defaults.timeout` and `agents.<name>.timeout` in a repository's `project.yaml`. A longer `timeout` does not outlast the job: the job deadline below still stops the run, with "the job's time ran out", and the job itself stops at 55 minutes (`timeout-minutes` in the `agents` workflow) |
| Job deadline | 50 minutes after `harness dispatch` starts | The job's 55 minutes minus a fixed 5-minute reserve: `--job-timeout` of `harness dispatch`. No agent or project check runs past it, and none starts after it. A run it stops, or that is due after it, fails with `ai/failed` and a report that the job's time ran out; `/ai retry` runs it again. A command it refuses is answered with the same reason: post it again. If you change `timeout-minutes`, pass a matching `--job-timeout` |
| Cost per ticket | $5, estimated, failed runs included | `defaults.ticket_budget_usd` in `harness/claude.yaml`; `limits.ticket_budget_usd` in a repository's `project.yaml`; `--budget <usd>` on a command, for one ticket ([Ticket budget](#ticket-budget)) |
| Budget a command may set | $50 | `defaults.max_ticket_budget_usd` in `harness/claude.yaml`; `limits.max_ticket_budget_usd` in a repository's `project.yaml`; 0 means no ceiling |
| Review rounds | 3: two automatic fix rounds; round 3 posts its review and stops with `ai/needs-input`. Only `changes` reviews count; an approval or a person's fix round starts the count again ([Review rounds](#the-review)) | `limits.review_rounds` in a repository's `project.yaml`, a whole number of 1 or more; `DefaultReviewRounds` in the engine |
| Review rounds a command may grant | 5: the ceiling of `/ai retry --rounds <n>`, not the cap | `limits.max_review_rounds` in a repository's `project.yaml`, a whole number of 1 or more; `DefaultMaxGrantedRounds` in the engine |
| Check attempts per round | 2 | `MaxAttempts` in the engine |
| Claude Code CLI install | off; the generated `agents.yaml` sets it | `HARNESS_INSTALL_CLAUDE=true`, environment of `harness dispatch`: the first agent run installs the version `claude.yaml` pins, unless the machine has it. Without it, the `claude` on the path runs |
| Kill switch | off | `HARNESS_PAUSED=true`, repository or organisation Actions variable |

## Operator commands

The engine is the `harness` binary: the one you [download from a release](onboarding.md#getting-the-binary) (`bin/harness …`, run from the archive's top directory), `go run ./cmd/harness …` from a checkout of this repository, or the one in the runner image (`ai-harness` only). The commands below are written `harness <command>`. Commands that call the platform read `FORGE_KIND` (`gitea`, the default), `FORGE_URL`, `FORGE_TOKEN` and `FORGE_REPO=<owner>/<name>`; each `FORGE_*` variable falls back to its `GITEA_*` name.

| Command | What it does |
|---|---|
| `harness validate [--base origin/main]` | Checks `harness/` (workflows, agents, prompts and the states' prompt overrides, `claude.yaml`) and `.ai-harness/project.yaml`. With `--base`, also fails if a published workflow version changed, and lists the removed ones. CI runs it. |
| `harness reconcile [--closed-since 24h] [--stale-after 70m]` | Labels, boards, then every open and recently closed ticket: missing labels, pinned versions, card positions. Then fails the runs still "working" after 70 minutes: the agents job stops at 55 minutes, and the engine ends its own runs at the job deadline, 50 minutes in, so the sweep only meets a job the runner killed. Then closes the parts whose pull request merged into a parent branch, merges the parent branch into the open parts whose branch lacks its tip (in a temporary clone, made only when a part is behind; "Parts left behind"), and closes the split tickets whose parts are all done. |
| `harness sync-issue --issue <n> [--sender <login>]` | Syncs one ticket. With `--sender`, a human's move is checked against the workflow. |
| `harness sync-pull --pull <n>` | Closes the part a merged pull request implements, when it merged into a branch other than the default one (the platform only closes a ticket on a merge into the default branch). A pull request closed without a merge, or linked to a ticket that is no part, changes nothing. The reconcile does the same for every open part. When the pull request merged into its ticket's parent branch (`feature@7`, `feature@8`), it then merges that branch into the other open parts' branches, in a temporary clone it removes ("Keeping the parts up to date"). |
| `harness sync-labels` / `harness sync-board` | Creates the labels and the boards the enabled workflows need. |
| `harness dispatch --issue <n> [--job-timeout 55m]` | Answers the pending `/ai` commands of an issue or PR, applies a requested rework, and runs the agent the ticket's state needs. On a closed issue or PR, it first closes a part whose PR merged into a branch other than the default one, then starts the parts that `/ai start` left waiting and that the close unblocked, each with its agent. Also needs the Claude secret of the repository's `claude.auth` (`CLAUDE_CODE_OAUTH_TOKEN` by default). `--job-timeout` is the agents job's time limit (default 55m, its `timeout-minutes`); the job deadline is that, less a 5-minute reserve, counted from the start of the command. A value of 5m or less is refused. |
| `harness onboard [flags] <owner>/<repo>` | Prepares a repository; see [onboarding.md](onboarding.md). Uses the operator's token. Flags include `--version`, `--runs-on-agent`, `--runs-on-sync`, `--agent-container`, `--setup` and `--claude-auth` ([Runners](#runners)). `--toolchain` and `--registry-user` were removed. |
| `harness upgrade [flags] <owner>/<repo>` | Brings an onboarded repository to a newer release with one pull request on `harness/upgrade-<tag>`: re-renders the workflow files and issue templates from `project.yaml` (hand edits are overwritten), keeps `project.yaml` (adds the `runners` and `claude.auth` of a repository still in the runner image, and, with `--latest-workflows`, raises the versions). A repository already at the target version gets a pull request when its workflows no longer match `project.yaml`. It first checks the repository's open tickets, also in a dry run, and stops without writing anything when one is pinned to a workflow version the target release's catalog lacks, listing those tickets. It also stops, naming the key, when a model the repository's `project.yaml` names (`claude.defaults.model`, `agents.<name>.model`) is neither an alias of the target release nor a model id; `--harness` must therefore hold the target release's `claude.yaml`, agents and prompts as well as its workflows. Flags: `--version` (default: the engine's version; `--image-tag` is its deprecated old name), `--latest-workflows` (raise `workflows.enabled`), `--bot`, `--dry-run`. Uses the operator's token; see [Upgrading](onboarding.md#upgrading). |
| `harness digest [--days 7] [--dry-run] [--bot ai-bot] [--harness <dir>]` | Posts the weekly digest issue in `FORGE_REPO`, covering that repository. `--dry-run` prints it. Reads the default ticket budget from `claude.yaml` in the harness directory. |
| `harness stats [--since <date>] [--by <table>] [--format <md, json or csv>] [--bot ai-bot] [--harness <dir>]` | Prints the spend against budget of each ticket of `FORGE_REPO` with a run in the period, the runs of the period by agent, model, workflow and week, and the challenger's counts, with the bot's token ([Statistics](#statistics)). |
| `harness workflows [--base <rev>]` | Lists the open tickets of `FORGE_REPO` pinned to each workflow version. With `--base`, fails if a version removed since that revision still has open tickets there (ai-harness CI runs it). Other repositories are checked when they upgrade (`harness upgrade`). |
| `harness clone [--depth N] <dir>` | Clones the job's repository (`FORGE_URL`/`FORGE_REPO`) into `<dir>` with the bot's credentials: its token, or a GitHub App's installation token minted from `FORGE_APP_ID` and `FORGE_APP_KEY`. The credentials go in a one-off header and never into the checkout, where an agent could read them. |
| `harness claude-version [--harness <dir>]` | Prints the Claude Code CLI version the catalog pins (`cli.version` in `claude.yaml`), which the agent job (`HARNESS_INSTALL_CLAUDE`), `install.sh --claude` and the runner image install. Fails when the catalog pins none. |
| `harness version [--json]` | The harness release that onboarded repositories pin. With `--json`, prints one line, `{"version":"v0.8.1"}`: an object whose `version` field is the same string as the text output. Later releases may add fields; `version` stays. Unknown flags and extra arguments fail. |

Run any of them in a dry or local way first: `validate`, `onboard --dry-run`, `upgrade --dry-run` and `digest --dry-run` change nothing.

### Timeouts reaching Gitea from macOS

Run locally on macOS, a command can time out on every call to Gitea (`dial tcp 192.168.1.10:443: i/o timeout`) while `curl` to the same address answers at once. macOS's Local Network privacy check blocks freshly built binaries (such as `go run` output) and lets system tools through. Two ways out:

- Allow the terminal app, or the binary, in System Settings › Privacy & Security › Local Network, then run the command again.
- Or go around it with a port-forward: `kubectl -n gitea port-forward svc/gitea-http 13000:3000`, and `FORGE_URL=http://localhost:13000` for the command.

A request that times out reaching a private address says so in its error and points here.

### Makefile targets (this repository)

| Target | What it runs |
|---|---|
| `make` / `make check` | `fmt-check`, `vet`, `lint`, `test` and `validate`: what CI and the implementer's checks run |
| `make test-race` | Tests with the race detector (CI cannot run it on the Pis) |
| `make test-dist-it` | The real build of the four release targets: the archives, the checksum file and the Mach-O x86_64 header of the `darwin/amd64` binary (slow; CI runs it as its own step) |
| `make test-claude-it` | Agent definitions against the real `claude` CLI, with your local login (costs a few cents) |
| `make build` / `make image` / `make smoke` / `make size` | The binary, the runner image, the image's smoke test, its size check against the budgets in `image/size-budgets` |

## Where things live

| Path | What |
|---|---|
| `harness/workflows/<name>/v<N>.yaml` | Workflow versions: states, columns, transitions, the agent each state starts |
| `harness/agents/<name>.yaml`, `harness/prompts/<name>.md` | Agents: model, limits, tool rules, what the engine does with their work, and their instructions |
| `harness/claude.yaml` | How agents reach Claude (the default credential mode, model aliases, defaults) |
| `.ai-harness/project.yaml` (each repository) | Enabled workflows and versions, the checks, the Claude credential (`claude.auth`), the runners (`runners`), delegation (`delegation`), model aliases and run defaults (`claude.models`, `claude.defaults`), per-repository agent settings (`agents.<name>`) |
| `.gitea/workflows/harness.yaml`, `agents.yaml` (each repository) | The triggers; each job installs the release the repository pins (`HARNESS_VERSION`) on the runner `runners` names |
| `.gitea/workflows/digest.yaml` (ai-harness) | The weekly digest, Mondays 07:00 UTC |
| `image/Dockerfile` | The runner image (`:<tag>` base, `:<tag>-go` with the Go toolchain) |

## What it costs

Every agent report ends with a footer: agent, model (and effort, repeating the "⏳" comment), turns, duration, tokens and an estimated cost. With the subscription token, that cost is Claude Code's estimate, not a bill. Typical runs so far: an `/ai ask` takes about 15 s and $0.07; an implementer run, a few minutes and $0.05 to $0.15.

Right after the footer, hidden, comes the run's **usage record**: an `<!-- ai-harness:usage {…} -->` HTML comment with a JSON object that machines read. It holds the format version (`v`, 1), the run id, the agent, model and effort, the turns, the duration in seconds, the input, output, cache-read and cache-write tokens, the cost in USD unrounded, the outcome (`ok`, or `failed` for a run that stopped, could not answer or ran out of time; a question or a pause is `ok`), the end time (RFC 3339, UTC), the ticket and its workflow with its version, and the same tokens and cost split by model (`models`; whatever the CLI does not attribute to a model goes to the agent's own). It holds no prompt, no agent text and no credential. A run reported in several places (its report on the ticket and its CI handoff comment on the pull request) carries the same run id everywhere. A usage marker that an agent writes is broken (`ai-harness: usage`) before the harness posts its text, so only the harness's own record counts. The one exception is the patch of a CI handoff, which stays byte-exact so that `/ai apply-ci` applies what was reviewed: a marker inside a changed CI file still never counts, in a handoff comment or in a pull request description, because a record is read only where its marker starts a line: the harness writes its own on a line of its own after the footer, and every line of a patch starts with `+`, `-` or a space.

The runs add up to each ticket's budget, and to the **weekly digest**, each run once: by its record's run id, or, for a comment written before records existed, by its last footer line. A refinement report that the challenger read reports two runs, each with its footer and its record: the refiner's (both of its runs) and the challenger's, so both costs count, each under its agent; a challenge that failed counts as a failed challenger run, never as a failed refiner run, and one skipped for the budget is not a run. Only the harness account's comments count. A record that cannot be read is logged as a warning, and the comment's footer counts instead. The digest is an issue in ai-harness, every Monday, with its open tickets by status, the week's runs, failures and cost, the tickets waiting for a human, a **Refinement** table with the refiner's runs, its question rounds, the questions in them (the numbered items, at least one per round) and the `/ai fix` comments that sent a ticket in Refinement back to it, then a **Challenges** table with the refinements the challenger read to the end, their findings by kind (`amend`, `cut`, `escalate`), the findings the refiner declined, and the `/ai fix` comments in Refinement that followed a challenged refinement (what the challenger missed), and the spend against budget of each ticket with a run that week. It adds up the runs as `harness stats` does. Run the `digest` workflow by hand for one now. It covers ai-harness only; another repository gets its own by adding a copy of `.gitea/workflows/digest.yaml`.

### Statistics

`harness stats` prints the agent runs of `FORGE_REPO` (one repository: the harness keeps no registry of the others) on standard output, read with the bot's token like the digest:

- **Tickets**: one row for each ticket with a run in the period: its number, title, state, spend, budget, the share of the budget used, its runs and its failed runs. The spend, runs and failed runs are over the ticket's whole life, counted as the budget check counts them: the ticket's comments and the conversation, reviews and line threads of its open and merged pull requests, each run once. A run on a pull request closed without merging does not count, even when its record names the ticket. The budget is resolved as the budget check does: a `--budget` a person gave, else `limits.ticket_budget_usd` in the repository's `project.yaml` on its default branch, else the harness default in `claude.yaml`. A budget of 0 reads "no limit". A pull request linked to no ticket gets a row of its own (`PR #n`) with no budget.
- **Open tickets at or over budget**: the open tickets of that table whose spend has reached their budget. Closed tickets and tickets without a limit are never listed.
- **By agent**, **by model**, **by workflow**, **by week**: the runs of the period, failed runs, input, output, cache-read and cache-write tokens, and cost. A run that used several models counts once under each, with that model's share. A week is the ISO week in UTC (`2026-W51`). A run without a record (written before records existed) has its cost only, under the model "(not recorded)", and takes its ticket's current `workflow/*` label.
- **Challenges**: the same counts as the digest's Challenges table, for the refinement reports and `/ai fix` answers posted in the period: challenged refinements, findings by kind, findings declined, and `/ai fix` comments after a challenged refinement.

A run belongs to the period, and to a week, by the end time in its record, or, without a record, by when its comment was created; so a run that ended in the period counts there even when its "⏳" comment was posted before. A run reported only in a line thread of a pull request (an `/ai ask` on a diff line, on GitHub) counts too, with one limit: to keep the cost of the command from growing with the repository's history, only the line comments of the **open** pull requests are searched for the runs of the period. An `/ai ask` answered in a line thread of a pull request that is already merged when `harness stats` or the digest runs is found only through its ticket's whole-life read, so only when that ticket had another run in the period. A ticket's spend and its share of the budget are not affected: its whole-life read covers the line threads of its merged pull requests too. The period starts at `--since` and ends now. With no run in it, the tables are empty and the Markdown says that no agent ran; the command still exits 0.

| Flag | Default | What it does |
|---|---|---|
| `--since` | 7 days ago | The start of the period: a date (`2026-12-01`, from midnight UTC) or an RFC 3339 time. A time in the future is refused. |
| `--by` | every table | One table only: `ticket` (with the at-or-over list), `agent`, `model`, `workflow`, `week` or `challenge`. |
| `--format` | `md` | `md`: Markdown tables, costs rounded to cents. `json`: one object with `repo`, `from`, `to` and the tables (`tickets`, `over_budget`, `by_agent`, `by_model`, `by_workflow`, `by_week`, and the `challenges` object). `csv`: each table as a block of rows that start with the table's name, under a header row, blocks separated by an empty line. JSON and CSV carry the same rows and numbers, with unrounded costs; there a budget of 0 is no limit, and `budget_usd` (null in JSON, empty in CSV) is missing for a pull request, like `share` when there is no limit. |
| `--bot` | the token's owner | The harness account whose comments report runs. |
| `--harness` | `$HARNESS_HOME`, else `./harness` | The harness directory, whose `claude.yaml` gives the default budget. |

A `--budget` counts only when the budget check would trust it: given by the repository owner or by a user in `HARNESS_ALLOWED_USERS`. `harness stats` and `harness digest` read that variable from the environment, so set it as the agents' workflow does: in a copy of the `digest` workflow, add `HARNESS_ALLOWED_USERS: ${{ vars.HARNESS_ALLOWED_USERS }}` to the job's `env`. Without it, a budget an allowed user raised is ignored with a log line, and the ticket shows the base budget.

A missing or invalid `project.yaml` gives a warning on standard error, and the harness default budget applies. An invalid flag, or a read the token is not allowed, fails with `harness: <error>` and exit status 1.
