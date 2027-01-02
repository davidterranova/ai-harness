# Working on a ticket

[← Table of contents](../usage.md#table-of-contents)

How to take a ticket from a new issue to an agent at work, and what you find in its description.

## Day to day

### Create a ticket

Open an issue with the **feature** template, or with no template; it gets the repository's default workflow. Write what you want and how you'll know it's done: the implementer works from the ticket and the discussion. A good ticket is one pull request's worth of work.

For a bug, use the **Bug** template: what happens, what should happen, and how to see it. It lands in Triage on the Bugs board; comment `/ai reproduce` when you want an agent to prove it with a failing test. `/ai back` takes a ticket in Reproduce back to Triage, and one in Fix back to Confirm.

### The UX critique

With `refinement.ux: on` in `.ai-harness/project.yaml` (default `off`), on `feature@9` and later, the refiner also says how much a ticket changes the user interface: `UX: none`, `light` or `required`, kept in the description with the design verdict. On `light` or `required`, a `ux-critic` reads the refined ticket in the same job, as the person who will use the interface, and puts at most 5 points in the report. Nothing is applied: comment `/ai fix` with the points you want. Under `auto`, a critique with points keeps the ticket in Refinement. A round started by `/ai fix` is not read again. The run counts against the ticket's budget.

### Refine and approve a ticket

A new feature ticket starts in Refinement. Within a few minutes the refiner either asks its questions (❓, `ai/needs-input`: reply in a plain comment) or replaces the description with the refined ticket and posts a 📝 report. Your original text stays at the bottom of the description, collapsed.

On a ticket that changes what a person sees on a screen, the refiner also settles each screen's states (empty, loading, error), its behaviour at phone width and its keyboard and screen-reader access. When a layout choice is open, the options of its question are drawn as text wireframes.

When you answer, pick an option for each question, or write your own. If you would rather discuss one first, say so ("explain the trade-off before deciding"). An answer that only asks a question back is not taken as a decision: the refiner either asks again or writes how it read your answer as an assumption (A-n) for you to check. Do not edit your reply once it is posted, because the refiner may already have read it. Correct it with `/ai fix` once the report is in.

**Steps only a person can run.** An agent run has the checkout and the repository's toolchain. It has no Claude login, no access to the git platform, and no network host but those the [sandbox](security.md#general-bash) allows. The refiner writes no requirement and no acceptance criterion that only a step outside it can meet, such as a paid eval, a live probe or a post on the platform. It lists each such step under **Out of scope**, as `- For a person: <the step, its command, and what its result decides>`, and names it in its TLDR on a 👉 line: run those steps yourself. Writing an opt-in test suite and changing CI files stay the implementer's work.

When the whole change depends on a result only a person can produce, such as a measurement, and neither the ticket nor the discussion holds it, the refiner asks for it before it refines, under either [question setting](involvement-level.md#ask-or-decide). Its suggestion says how to produce the result and never states one, so `ok` does not answer that question: reply with the result. When only part of the change depends on it, the refiner refines the part that can be built now, and the `For a person` line names the rest as a follow-up ticket.

**The refinement template.** Every refined ticket has these sections, each with numbered items the implementer, the reviewer and you can cite:

- **Summary**, and **Context** (the current behaviour, and where it lives in the code);
- **Functional requirements** (FR-n, "The system shall …", one behaviour each);
- **Non-functional requirements** (NFR-n, with thresholds), for the categories that apply among performance, security and privacy, reliability, compatibility and migration, observability, accessibility, internationalisation and maintainability; the others are named on one line, without reasons (`Not applicable: accessibility, internationalisation.`);
- **Edge cases** (EC-n: the situation, then how it is handled), written only for situations the code can meet; the refiner considers invalid input, missing permission, an unavailable dependency, empty or first use, repeated or concurrent actions and interruption as a checklist;
- **Acceptance criteria** (AC-n, "Given …, when …, then …"), which check behaviour instead of restating it: one criterion may cite several FRs, NFRs and ECs when one scenario checks them all, every FR and every EC is cited by at least one, a criterion that would only reword one FR or EC is not written, and independent outcomes stay in separate criteria;
- **Out of scope**, and **Assumptions and open questions** (A-n, for you to confirm).

A ticket too big for one pull request gets a **Proposed split**: one block per part, in the same template, created as tickets of their own when you approve. Each part ends with an **`After:` line**: the exact titles of the other parts of the split that it comes after, separated by `;`, or `none`, for example `After: Export open cards; Schedule the export`. A part names another only when it uses code that the other adds, and says why in its `## Context` section. The engine checks the refiner's and the architect's lines (each part has one, each title is another part of the split, and the lines form no cycle): a report that fails gets one more attempt, then the run fails (`ai/failed`). `/ai approve` records the lines as dependencies on the platform (see [Dependencies](split-tickets.md#architecture-and-split-feature6)).

#### The layout of descriptions and reports

**The description.** After a refinement or design round, the description opens on a short **TLDR**, under the heading `**TLDR**, as of the last refinement or design round:`. The refiner or the architect writes it, in the ticket's language, in at most 10 lines and 1,000 characters: what the ticket changes, where it stands, and what is open for you (decided points to check, questions, open options, open risks). Then come, in this order:

1. a collapsed **Full ticket** section, which holds the refined ticket, the design verdict, the technical design and the proposed split (each part collapsed in its turn), as they were shown before;
2. the original request, collapsed;
3. the **Cost so far** section, once a run has reported a cost;
4. the **Next possible actions** block.

**The marks.** Each line of a TLDR, in the description and in a report, starts with one mark that tells its state before you read it:

| Mark | Meaning |
|---|---|
| ✅ | done or went well; also a line that only states a fact or a result |
| ❓ | a question waiting for your answer |
| 👉 | an action you need to take (approve, choose an option, apply a CI patch, merge) |
| ⚠️ | a risk or something to watch |
| ❌ | failed or blocking |

The mark is the first thing on the line: right after `- ` for a list item, right after `TLDR: ` when the first line is written on the `TLDR:` line itself. A line that fits more than one mark takes the most pressing one, in the order ❌, ❓, 👉, ⚠️, ✅. The marks are the same whatever the ticket's language; the text after a mark is in the ticket's language. The agents write the marks, and the engine does not check them: a TLDR with a missing, unknown or doubled mark is used as written, with no further attempt and no warning, and a mark counts toward the character limit (⚠️ is two characters). A TLDR written before the marks existed stays as it is until the next refinement or design round rewrites it.

Each refinement or design round rewrites the TLDR from its report; a report with no TLDR gives its `SUMMARY:` line instead. Nothing else rewrites it, so after the ticket leaves Refinement and Architecture, its status label and the "Next possible actions" block show where it stands. To edit the ticket before `/ai approve` (set the design verdict to `not needed`, delete a part, change a decided point), open "Full ticket" and edit inside it: the engine reads it as before. An edit of the TLDR is read by nobody, and the next round replaces it. Hidden `ai-harness:tldr` and `ai-harness:full` markers delimit the TLDR and the collapsed text; the agents get the full ticket without the TLDR. A description written before this layout keeps working as it is, and gets the layout at its next refinement or design round.

**Agent reports.** A report of the refiner, the architect, the implementer, the reproducer or the resolver, and the reviewer's review on the pull request, whose visible text is over **1,500 characters** opens on its lead line (📝, 📐, …), unchanged, then the agent's TLDR (at most 5 lines for the implementer, the reviewer, the reproducer and the resolver). The lines that ask you to act stay visible after it: the `/ai fix A-n: (<letter>)` and `/ai fix TD-n: O-m` lines, and the challenger's items for you to decide. The rest of the report follows in a collapsed **Full report** section, then the CI handoff section (with its `/ai apply-ci` line and its patch) whole, then the usage footer and the "Next possible actions" block, as before. Visible text is the comment without its hidden markers, its usage footer and its "Next possible actions" block; the engine's 🤖 move note that a report carries counts toward it, and stays visible after **Full report**. A report of 1,500 characters or less, the question comments (❓), the engine's own replies and the `/ai ask` answers are posted as before.

#### The challenger

With **`refinement.challenge`** in `.ai-harness/project.yaml`, a second agent, the **challenger**, reads a refined ticket before you do, in the same job. The key takes three values:

- **`off`** (the default, also when the key is absent): no refined ticket is challenged.
- **`risky`**: only a risky refined ticket is challenged. A round is risky when the refiner's report for that round gives the design verdict `required`, or when the description the round wrote holds a proposed split: the refiner's own, or an architect's split that is kept. A verdict you edited in the description counts from the next round on. On a workflow version that asks for no design verdict (`feature@8` and earlier, `bug@1`), only a split makes a round risky. A round that is not risky ends in the usual 📝 report with the line "🔎 The challenge was skipped: the design verdict is `not needed` and the ticket proposes no split." (or "… the workflow version `feature@8` asks for no design verdict and the ticket proposes no split."), and no challenger runs or costs anything.
- **`on`**: every refined ticket is challenged.

Any other value, such as `yes`, `true` or `Risky`, makes `harness validate` and `harness dispatch` fail. This repository uses `risky`.

The challenger has its own prompt and a fresh context. It gets the original request, the refined ticket with its proposed split, the discussion (without the "What the agent found" notes of the refiner's questions) and a read-only checkout of the default branch; it never gets the design block. It reads the ticket as the implementer, the pull request's reviewer and the operator would, and looks for an action run twice or two at once, a difference between Gitea and GitHub, an effect on onboarded repositories or on an upgrade, a claim the code or the git history contradicts, an acceptance criterion that cannot be checked, a requirement that costs much for what the goal needs, and a constraint stricter than the goal needs. It runs on the `strong` model at high effort with the refiner's read-only tools; a repository can change its model and tools under `agents: { challenger: … }`, like any agent's. It never edits a file or the ticket.

It reports at most 6 findings, or none. Each names the IDs it concerns (and the part of the split, when it concerns one), the failure it prevents and the text it proposes, and has one of three kinds:

- **`amend`**: a change the refiner makes on its own. The engine runs the refiner once more with the `amend` findings; it changes only what they ask, keeps the IDs, and may decline a finding with a one-line reason, for example one that removes what the author asked for or overturns a point a person decided in the discussion.
- **`cut`**: removes or relaxes something the author asked for. No agent applies it: you decide.
- **`escalate`**: anything else you must decide, including any finding about a point a person decided in the discussion.

The challenger also reports a requirement or criterion that only a step outside the agents' sandbox can meet. Moving that step to a `For a person` line ([steps only a person can run](#refine-and-approve-a-ticket)) is an `amend`, not a `cut`, because the step stays in the ticket: the refiner keeps the moved item's ID in its list, reworded.

Under `autonomy: auto`, on `feature@11`, a round whose design verdict is `required` and whose only holds are open `cut` or `escalate` findings goes to Architecture with no `/ai approve`: the findings are handed to the architect, which settles each one by a decision TD-n that cites it (an accepted `cut` names the IDs it puts out of scope, and the implementer and the reviewer then treat them as out of scope), a `(decide)` risk that cites it, or a question. A `(noted)` risk settles none, and an unsettled finding holds the designed ticket in Architecture ([Engine-made moves under `auto`](involvement-level.md#involvement-level)). Under `standard` and `guided`, and on a `not needed` verdict, nothing changes: you decide them.
The round still ends in one 📝 report. After the usual refinement report, it lists **Changed after the challenge** (the findings applied), **For you to decide** (the cuts, the escalations, and the `amend` findings that were not applied for a reason other than the refiner declining them, each with its proposed text: apply one with `/ai fix`), **Declined** (with the refiner's reason), and one line saying whether the challenge found nothing, was skipped or did not run, and why. Its footer has one line per agent: the challenger with its cost, the refiner with the cost of both its runs. Long lists are cut to fit the platform's comment limit, and the report says so.

When it runs, and when it does not:

- It runs after the refiner delivers a refined ticket: on a new ticket, after `/ai refine`, after `/ai retry` and after your answer to a question (with `risky`, only when the ticket is risky). It does not run after a question round, nor after `/ai fix`, because you are steering then (also when a `/ai retry` came after the `/ai fix`); such a round's report has no challenge line.
- The description holds the first refined ticket before the challenger starts, and `ai/working` stays on until the report is posted, so `/ai fix` and `/ai retry` wait for the round.
- The amended ticket is not challenged again: a round has at most one challenger run and one more refiner run.
- Each run starts only while the ticket's spend is below its budget. Otherwise the report says the challenge, or the amend run, was skipped for the budget, and the `amend` findings go under "For you to decide". With `risky`, the budget is checked first: a round with no budget left says it was skipped for the budget, risky or not.
- A skipped challenge, for the budget or with `risky`, is not a run: the digest and `harness stats` count no challenger run and no challenged refinement for it, and a `/ai fix` after it is not counted as a fix after a challenge.
- If the challenger fails, times out or gives no usable report twice, or if the refiner's amend run fails, asks a question or drops an ID, the first refined ticket stands, the report says why, and the ticket is **not** marked `ai/failed`. If you edit the description while the round runs, your edit stays and the `amend` findings go under "For you to decide". If you pause the ticket (`/ai stop`), the description keeps the last version the engine wrote.

**Principles.** If the repository has a non-empty `.ai-harness/principles.md` on its default branch, the challenger is told to read it and cites it in the findings that rest on it. People write it: the repository's standing preferences, such as "no new syntax when an existing mechanism works". The harness never writes it.

Then:

- **Something to change?** Comment **`/ai fix <what to change>`**: the refiner refines it again from the current version, with your instruction. You can also edit the description yourself.
- **Right as it is?** Comment **`/ai approve`**, or **`/ai approve --start`** to start it at once ([Approve and start](commands.md#approve-and-start)). The ticket moves to Todo; on `feature@9`, to Architecture when the refiner's design verdict is "required" (see [The design verdict](feature-workflow.md#the-design-verdict-feature9)). Edit or delete the verdict before approving to skip the design; `/ai design` gets one anyway.
- **Split proposed?** `/ai approve` creates each part as a ticket of its own, in Todo, starting with "Split from #n", and closes this ticket with links to them. Edit or delete a part in the description before approving; the engine reads what is there. Run again after a failure, it creates only the missing parts.
- **Clear enough already?** `/ai approve` moves it to Todo as it is. To refine or design a ticket in Todo, comment `/ai refine` or `/ai design` (`feature@6`).

### Start the work

Comment **`/ai start`** on a ticket in Todo. It moves to In Progress, and within a few minutes:

1. a "⏳ The `implementer` agent is working…" comment appears, with a link to the run and the model and effort the run uses, and whether it delegates ([Delegation](configuration.md#delegation)); the same wording as the report's footer, and an `/ai ask` reply shows them too. It also says when the run started, when the engine stops it at the latest, and after what time a run still active is not normal, in UTC ([A run that seems too long](troubleshooting.md#a-run-that-seems-too-long));
2. it is replaced by a ✅ report (what changed, how it was checked, the files, model, tokens and cost) and a link to the new pull request;
3. the ticket moves to In Review, and the reviewer starts.

**The Coverage list.** Before it stops, the implementer walks each FR-n and AC-n of the ticket (or of the part it works on) against its own diff. When the ticket defines acceptance criteria, its report has a `Coverage:` section, after how it verified the change (and before `Decisions taken:`, which stays last): one list line per AC-n, with the test that holds it (package and test name) or why no test can (a docs change, a manual step, out of scope by the ticket's words), for example `- **AC-1** internal/export: TestExport` or `- **AC-4** no test: docs only`. The marker `Coverage` is in English, the entries in the ticket's language. This is not the `Coverage` section of the technical design, which maps FR and NFR to TD-n.

The engine reads the AC IDs that the description of the issue being worked on defines (list items that open with the ID in bold, as for a refined ticket), leaving out your original request, a proposed split and the technical design; a part counts only its own. Once a report has passed the checks, the engine counts an AC as covered when its ID appears anywhere on a list line of the `Coverage` section, whatever the line says. When one is missing, it sends **one Coverage request** in the same session (a check retry, see [The turn limit and retries](limits-and-cost.md#the-turn-limit-and-retries)) that names the missing IDs and asks for the whole report again. That request is not one of the 2 attempts, and a run gets at most one; its reply goes through the conflict-marker check, the `COMMIT:` check and the project checks like any attempt, so a check it breaks gets a fix attempt if one is left. The reply becomes the report (with the note on a fixed check, as before); a reply to that request with no `COMMIT:` line leaves the earlier report (a later fix reply with no `COMMIT:` line is a missing report, as in any attempt). When the report still leaves an AC out, it is posted as it is, followed by the line `Coverage: the report gives no line for AC-2, AC-5.` in the commit message, the pull request description of a first round and the report on the ticket, and the run succeeds. This applies to every implementer round with a `COMMIT:` report, review fixes and `/ai fix` included; a ticket with no AC IDs (an older template, a `Done when` section), a question, a round that changes no file and `/ai resolve-conflicts` get no Coverage check. The job log has a `coverage request` entry and a `report posted with a coverage gap` entry, with `issue`, `agent` and the missing IDs.

This diagram shows where the Coverage request sits among an implementer's attempts; it leaves out the conflict markers and questions.

```mermaid
flowchart TD
    A[Agent reply] --> B{COMMIT: line?}
    B -- no --> R1[Report retry, counts as an attempt]
    B -- yes --> C{Project checks pass, a failed one at its second run?}
    C -- no --> R2[Check fix, counts as an attempt]
    C -- yes --> D{Ticket defines AC IDs and an AC has no Coverage line?}
    D -- no --> P[Post the report]
    D -- "yes, first time" --> Q[Coverage request: resume, name the missing IDs]
    Q --> A
    D -- "yes, already asked" --> G[Post the report with a line naming the gap]
```

### Answer a question

If the implementer needs a decision, its comment becomes a ❓ question and the ticket gets `ai/needs-input`. The question comes first; under **What the agent found** follows what the agent wrote before it, which the question may refer to (cut at 8 000 bytes). **Reply in a plain comment** (no `/ai`); the agent resumes with your answer. Only allowed users' replies count. Each question has lettered options and a recommendation; reply `ok` to take every recommendation ([How questions look](involvement-level.md#ask-or-decide)). Under `questions: decide` the implementer asks only what the policy keeps for a person.

### Attachments

An agent has no network and no forge token, so a link to a file tells it nothing. Before each agent run, the engine downloads the files that people attached to the texts of its task (the ticket's description, the comments, the pull request) and gives them to the agent in a directory outside the checkout, removed when the run ends. The task ends with an **Attachments** section that names each file, where it is, its type and its size. The agent opens an image or a document with `Read`, and can copy a file into the repository when the ticket asks for it.

| | Images (PNG, JPEG, GIF, WebP, SVG) | PDF and text files (UTF-8) |
| --- | --- | --- |
| Gitea | yes | yes |
| GitHub, the bot is a GitHub App | yes | **not from a private repository**: GitHub does not serve them to an App (for a public repository, not checked). Paste the text in a comment, attach an image of it, or commit the file to the repository |

- **The platform's own attachments only.** The engine never follows a link to another site, whoever wrote it: paste what matters, or attach it.
- **Limits, per run:** 40 attachments, 10 MB each, 50 MB in all, 2 minutes to download those of a task. Archives, videos and other formats are not given to the agent.
- **A file that is missing does not stop the run.** The section lists it as not available, with the reason, and tells the agent not to guess what it holds and to ask for it when it needs it. The job log says the same.

### The mock-up store

The harness can keep interface mock-ups in an S3-compatible bucket. When a ticket closes, board sync deletes the ticket's objects and replaces their links in the description with `mock-up removed`; the 15-minute reconcile does the same for any closed ticket that still has objects. Without the settings below, nothing happens.

| Environment variable | Holds |
|---|---|
| `HARNESS_MOCKS_ENDPOINT` | the S3 API, addressed path-style |
| `HARNESS_MOCKS_BUCKET` | a bucket of its own |
| `HARNESS_MOCKS_PUBLIC_URL` | where an object is read: this URL, `/`, the key |
| `HARNESS_MOCKS_ACCESS_KEY`, `HARNESS_MOCKS_SECRET_KEY` | keys that may list, put and delete in that bucket only |
| `HARNESS_MOCKS_REGION` | the signing region, `us-east-1` by default |

Set all of the first five or none: some without the others is an error. The board-sync workflow passes them to its sync and reconcile steps: set the two keys as Actions secrets and the others as Actions variables, under the same names.

### Next possible actions

You do not have to remember what to do next: the harness tells you, in a collapsed **Next possible actions** block.

- **In the description**, at the very end (after your original request). It shows the ticket's state (column and label) and its involvement level, then:
  - **Expected next step:** the step the labels and the state call for, from the first rule that applies: `ai/working` (wait for the report, or `/ai stop`), `ai/paused` (`/ai resume`), `ai/deferred` (wait for the usage limit, or `/ai retry`), `ai/queued` (nothing to do: the run starts once a runner is free), `ai/failed` (read the failure comment, then `/ai retry`), `ai/needs-input` (answer in a plain comment, or `/ai fix`; at the review round cap, the `/ai retry --rounds …` the stop names), a state whose agent refines or designs (`/ai approve` and `/ai fix`), review ([what holds the ticket](#what-holds-a-ticket-in-review), or else the merge, or `/ai fix`), Split (wait for the parts, or `/ai start`), a state with a `/ai start` move, another state with an agent (`/ai retry`), and else the move commands. A label's line names the label, and the other `ai/*` labels on the ticket. In another state with an agent than review, and with no `ai/*` label, it names your step only while the ticket has [`needs/you`](other-workflows.md#the-label-needsyou), and says to wait otherwise.

    **A blocked ticket.** Before the work starts, except in Backlog and Triage, a ticket with no `ai/*` label that an open issue blocks says that nothing is required until each open blocker it names is closed or the dependency is removed. When the ticket and a blocker block each other, it asks you to remove one of the two dependencies. In Todo it adds what `/ai start` does: commented now, it makes the ticket start by itself once the blockers close with a merge; on a part of a split, or with [a blocker in another repository](split-tickets.md#architecture-and-split-feature6), it works once they are closed. The commands the engine accepts stay under **Other commands**, `/ai approve` among them; `/ai start` and `/ai approve --start` say there that the ticket waits in Todo, and what starts it.
  - **Other commands:** the other commands the engine accepts now, never repeated, `/ai ask` always among them. A command the engine would decline is left out.
  - One line saying that a command that runs an agent costs a run, counted against the ticket's budget.
  - One line on `/ai migrate`, which always points to [Comment commands](commands.md#comment-commands). It names the newest version of the ticket's workflow in the harness this repository runs, even when `project.yaml` sets an older one:
    - on an older version, it gives the command that moves the ticket there (`/ai migrate feature@14`), and, with `ai/working`, says that it works only once the agent is done;
    - on the newest version, it says that the ticket follows it, and gives no command to move to it;
    - on a closed ticket, or when `project.yaml` no longer enables the ticket's workflow, it names no version.

  Each command line says what the command does, then, after **Then:**, its outcome: the state the ticket is in afterwards, the agent that runs there or that none does (on a paused ticket, that it starts only after `/ai resume`), and, under `auto`, the move the engine makes next by itself out of that state (`event:auto_approved` after a clean round, in UX one that follows your answers to the designer, with the verdict that selects each target; `event:auto_started` when no open issue blocks the ticket, never promised while it waits for its blockers). The outcome comes from the ticket's workflow version, so it is right for every version. The `/ai approve` line names the target the engine's own routing gives for the ticket as it is now (the design state on a `/ai design` request, on a `required` verdict, or in UX when `/ai ux` sent the ticket from Architecture, the parts of a proposed split, else the approved state), and what it was routed from ("with the `not needed` design verdict"), so a line made stale by a later edit of the description shows it. When that routing cannot be read, the line names the approved state and adds that a `required` verdict, or in UX on `feature@14` having come from Architecture, sends the ticket to the design state instead. A ticket `/ai approve` would refuse (no design in Architecture, an architect's split in Refinement) is not offered it. In review, without `ai/working` or `ai/paused`, it lists `/ai resolve-conflicts` for when the pull request conflicts with its base (it is listed whether or not the pull request conflicts; the expected next step names it when the conflict is what holds the ticket). A closed ticket says it is done and lists only `/ai ask`, and the CI changes its merged pull requests left waiting (below); a ticket in Split says it waits for its parts and closes on its own once they are done, and lists `/ai start` to start its parts.

  For example, the block of a ticket in Refinement on `feature@11` under `auto`, whose description holds a `required` design verdict:

  ```markdown
  This ticket is in **Refinement** (`status/refinement`), workflow `feature@11`.

  **Involvement level:** `auto`, the repository's (`autonomy`).

  **Expected next step:**

  - `/ai approve`: accept the ticket as written, with the `required` design verdict. **Then:** the ticket goes to **Architecture**, and the `architect` agent runs. 🤖 Under `auto`, after a clean round, the engine moves the ticket by itself to **Todo** (no agent runs).
  - `/ai fix <what to change>`: the `refiner` agent runs again with your feedback. **Then:** the ticket stays in **Refinement**, and the `refiner` agent runs again and posts a new report. 🤖 Under `auto`, after a clean round, the engine moves the ticket by itself to **Architecture** (the `architect` agent runs) on a `required` design verdict, otherwise to **Todo** (no agent runs).

  **Other commands** (comment on the ticket):

  - `/ai ask <question>`: ask the assistant about this ticket. **Then:** the ticket stays in **Refinement**, and no agent runs: the assistant answers in a comment, and nothing changes.
  - `/ai retry`: run the `refiner` agent again. **Then:** the ticket stays in **Refinement**, and the `refiner` agent runs. 🤖 Under `auto`, after a clean round, the engine moves the ticket by itself to **Architecture** (the `architect` agent runs) on a `required` design verdict, otherwise to **Todo** (no agent runs).
  - `/ai stop`: pause the agents on this ticket (adds `ai/paused`). **Then:** the ticket stays in **Refinement**, and no agent runs until `/ai resume`.
  - `/ai design`: move the ticket to **Architecture**. **Then:** the ticket goes to **Architecture**, and the `architect` agent runs. 🤖 Under `auto`, after a clean round, the engine moves the ticket by itself to **Todo** (no agent runs).

  A command whose outcome runs an agent costs a run, counted against the ticket's budget.

  The newest version of the ticket's workflow is `feature@14`: `/ai migrate feature@14` moves the ticket to it. Moves to other versions and workflows are described under "Comment commands" in `docs/usage.md`.
  ```
- **In the description of the ticket's pull requests**, at the end, when the harness account opened the pull request and it is linked to the ticket (branch `ai/<n>-…`, or `Closes #<n>`). It is the ticket's block and names the ticket (`Ticket #<n> is in …`). A pull request a person opened, and the `ai-ci/…` pull request that `/ai apply-ci` opens, get none. When the ticket closes, the block of the pull request merged for it reads "done"; one closed without merging keeps the block it had.
- **CI patches on a pull request.** When the implementer hands over a CI patch it may not push (see [Review and merge](review.md#review-and-merge)), the block on the pull request lists each patch not yet applied: the command `/ai apply-ci <digest>` to comment on the pull request, the files it changes, and where it is (the description, or a link to the harness's comment that holds it), newest first. Only current handoffs are listed: a later round's handoff holds the whole current change to each file it names, so a handoff whose every file a later one names is left out, and a handoff a later one replaced in part lists the files it is still current for, then each replaced file with the digest of the handoff that holds its change, for example "`/ai apply-ci <D1>`: apply the patch to `g.yaml` (`f.yaml` is in `<D2>`), in the description." When the engine posts a new handoff in a comment (a later round, or a conflict resolution), it edits each earlier text of the harness on the pull request whose handoff the new one replaces and that is neither applied nor dismissed: a line "**Replaced by a later handoff:**" names the files and the handoffs that now hold their change. A wholly replaced handoff's apply instructions give way to that line ("nothing is left to apply from this patch"); a partly replaced one keeps them, after a line saying that applying it applies its change to its current files only. The patch and the handoff marker stay as they were, so the digest keeps its meaning; a person's description is never edited, and a failed edit is only logged. The line is for people: what is replaced is worked out from the handoffs themselves, so the block and the reviewer show it even on texts written before the line existed. A patch too large to show is listed with its files and no command: apply it by hand, or comment `/ai fix`. A patch leaves the list once `/ai apply-ci` has applied it. A patch you applied by hand stays listed, because the harness cannot tell. Only patches written by the harness account are listed. The implementer's report on the ticket gives the same command.
- **CI changes after the merge.** Once the ticket is closed, the block of each pull request merged for it, and the ticket's own block, keep a section **CI changes never applied** while a handoff of that pull request still waits: one line per handoff, with the files the default branch does not hold the change to, where the patch is (the description, or a link to the harness's comment; on the ticket, "the description of #n" or "a comment on #n"), its digest, and the two ways out: apply the change in a pull request of your own, or comment `/ai dismiss-ci <digest>`. A handoff too large to show gives its files and "too large to show", with no command. The ticket's block lists the handoffs of every merged pull request linked to it, whoever opened it; each pull request's block lists its own. A handoff waits by the same rule as [in the digest](review.md#review-and-merge): no `/ai apply-ci` applied it, nobody dismissed it, no later handoff replaced it, and the default branch does not hold its change. The line is rebuilt at each sync of the ticket or the pull request (a comment or another change to it, or the reconcile's window of recently closed tickets), and leaves once the change reaches the default branch or the handoff is dismissed; a change a person pushes to the default branch shows at the next sync, not at the push. When the handoffs or the default branch cannot be read, the failure is logged and both blocks are left as they were.
- **In comments**, at the end of what the harness already posts when a run ends (the report, the ❓ question, the failure, including a run the stale-run sweep failed, and the report of `/ai resolve-conflicts`) and of its reply to `/ai approve`, the move commands, `/ai fix`, `/ai stop`, `/ai resume`, `/ai retry` and `/ai migrate`. `/ai ask` answers, replies that decline a command, and the notes about reverted moves carry no block. On a pull request, the block names the ticket it describes (`#<n>`). A comment's block ends with a line naming the state it was built for (its column, or "done"), and saying that the ticket's description (`#<n>`'s, on a pull request) holds the current block: the harness never rewrites the block of a comment it posted, so comments posted before this line existed keep their old block. The harness never posts a comment only to carry the block.

The block is rebuilt, in the ticket and in its pull requests, within about a minute of any change to the ticket's status label, its `ai/*` label, its workflow version, or when it is opened or closed, and by the 15-minute reconcile. It is written only when its content changes. A pull request the harness cannot read, or write, is logged and left for the next rebuild. After an upgrade that brings a newer workflow version, the first reconcile names it in the open tickets of that workflow and in their pull requests. The block is built from the workflow versions and the labels, and in review also from the state of the pull request, so it is right for every version without anyone maintaining text.

The block sits between `<!-- ai-harness:next -->` and `<!-- /ai-harness:next -->`. **Edits inside the markers are overwritten**, and a deleted block comes back at the end of the description; edits outside them are kept. If a description holds a start marker with no end marker, or more than one block, the harness leaves it alone and logs a warning until you fix the markers. Tickets with `harness/ignore`, or a workflow the harness cannot use, get no block, and nor do their pull requests. The agents never see it, in a ticket or in a pull request.

#### What holds a ticket in review

In review, with no `ai/*` label, the expected next step names the one thing that holds the ticket, since when (in UTC), a link to it when there is one, and one action. For example:

> CI was cancelled: workflow `ci.yaml`, job `e2e`, since 2026-12-20 10:42 UTC (the job, as a link). **To do:** check the runner, then rerun the job.

It follows the same answer as the label [`needs/you`](other-workflows.md#the-label-needsyou), so the two agree:

- **It starts with "Wait"** only when the engine, CI or the platform goes on without you.
- **It gives an action** when the next step is yours.
- **It says "Merge the pull request."** only when the merge is yours and nothing holds it.
- **It says that the state could not be read** when the harness cannot tell. The next sync reads it again, and the label stays as it is.

When several things hold the ticket, it names one: the first you can act on when the next step is yours, otherwise the first that goes on by itself, in the order of this table. CI patches and opt-in suites that wait on the pull request each keep their own line.

| What holds the ticket | What to do |
|---|---|
| `HARNESS_PAUSED` pauses the harness, and the engine was to merge, to rerun a CI that was cancelled or lost its runner, or to start the reviewer, a fix round or the resolution of a conflict | Have a maintainer clear the variable, or do it by hand. For the reviewer, comment `/ai retry` once the variable is cleared |
| A ticket above has `harness/ignore`, and the engine was to merge | Remove the label there, or merge by hand |
| The engine has no parent branch to merge into | Check the parent branch of the split ticket, or merge by hand |
| No open pull request | `/ai retry`, or open one |
| A pull request the engine does not merge, such as one with another base | Set the recorded parent branch as its base, or merge by hand |
| A draft pull request | Finish the work it lists, then mark it ready |
| A person requests changes | `/ai fix`, or have them approve or dismiss the review |
| A CI patch | `/ai apply-ci` or `/ai dismiss-ci`; by hand or `/ai fix` when it is too large |
| An opt-in suite | Run it, then `/ai tests-run`, or `/ai dismiss-tests` |
| A conflict with the base | `/ai resolve-conflicts`; wait when the engine resolves it |
| The platform has not computed whether it merges, or reports a conflict that the engine's trial merge does not find | Wait; if the unconfirmed conflict lasts, push to the branch or merge by hand |
| CI runs, or has not started | Wait |
| CI failed | `/ai fix`; wait when the engine starts the fix round |
| A CI job lost its runner or its Docker daemon (recognised under `auto` only) | Check both, then rerun the job, or `/ai fix` when the change is at fault; wait when the engine [reruns it](review.md#when-ci-failed) |
| CI was cancelled | Check the runner, then rerun the job; wait when the engine [reruns it](review.md#when-ci-was-cancelled) |
| CI ended another way, such as `startup_failure` or `action_required` | Open the run, and do what the step says |
| The engine may not read the Actions runs | Grant the permission that the comment names, or merge by hand |
| No approval of the reviewer covers the head | `/ai retry`, or merge by hand |
| The platform refused the engine's merge | Give the harness account the right to merge into that branch, or merge by hand |
| The reviewer, an update from the parent branch, or the engine's merge is due | Wait; `/ai retry` when no job starts the reviewer |

The time is the platform's when it gives one for that head (a request for changes on an earlier commit counts from the new head, and a cancelled CI that the engine reran counts from that rerun until its result shows), otherwise when the harness first saw the hold: a hidden line in the ticket's block keeps it, and it starts again when the cause or the head commit changes. An `ai/*` label that comes and goes in review, such as during a new review, does not start it again. The block shows no elapsed time, so that it is written only when something changes. A hold that starts or ends with no job of the harness, such as the end of CI, shows at the next reconcile, as for the label.
