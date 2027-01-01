# Bugs, labels and workflow versions

[← Table of contents](../usage.md#table-of-contents)

The workflow of a bug, the labels every workflow uses, and how workflow versions change.

## The bug workflow

Bugs use `bug@1` or `bug@2` (the **Bug** issue template), on their own **Bugs** board. `bug@2` is `bug@1` plus one move the engine makes under the `auto` [involvement level](involvement-level.md#involvement-level): Confirm → Fix, once the engine has seen the reproducing test fail. At the other levels the two versions behave the same. A bug is proved before it is fixed.

The diagram below shows how a bug of `bug@2` goes from Triage to Done, at the `standard` involvement level. [The feature workflow](feature-workflow.md#the-feature-workflow) explains its shapes.

```mermaid
flowchart TD
  S(("Start")) --> TR("You: open the bug (Triage)")
  TR -->|"/ai reproduce"| RP("Reproducer: writes a test that fails because of the bug (Reproduce)")
  RP --> EN("Engine: runs the test, requires it to fail, then pushes it")
  EN --> CF("You: check why the test fails (Confirm)")
  CF --> OKB{"Does it show the bug?"}
  OKB -->|"no: /ai reproduce"| RP
  OKB -->|"yes: /ai approve"| IP("Implementer: makes the test pass (Fix)")
  IP --> PR("Engine: runs the checks and opens the pull request")
  PR --> RV("Reviewer: reviews the pull request (In Review)")
  RV --> CQ{"Reviewer: changes requested?"}
  CQ -->|"yes"| IP
  CQ -->|"no"| MQ{"You: merge it?"}
  MQ -->|"no: /ai fix or a review"| IP
  MQ -->|"yes: merge"| DN(("Done"))
```

Step by step:

1. You open the bug. It waits in Triage until you comment `/ai reproduce`.
2. In Reproduce, the reproducer writes a test that fails because of the bug. The engine runs it, requires it to fail, pushes it and moves the ticket to Confirm.
3. You check that the test fails for the reason the bug describes. When it does not, `/ai reproduce` sends the ticket back to Reproduce. When it does, `/ai approve` moves it to Fix.
4. In Fix, the implementer makes the test pass. The engine runs the checks, opens the pull request and moves the ticket to In Review.
5. The reviewer reviews the pull request. When it requests changes, or you do (`/ai fix`, or a review that requests changes), the ticket goes back to Fix.
6. Otherwise you merge, and the ticket is Done.

The diagram leaves out `/ai back` (from Reproduce to Triage, and from Fix to Confirm), the moves made by hand on the board, the agents' questions, failed runs, [the review round cap](review.md#the-review), and the move the engine makes under `auto`, from Confirm to Fix.

| Column | Label | What happens |
|---|---|---|
| Triage | `status/triage` | Nothing. New bugs land here. |
| Reproduce | `status/reproduce` | The **reproducer** writes a test that fails because of the bug, and names the command that runs it. The engine runs that command and requires it to fail (one more attempt if it passes), then commits and pushes the test on `ai/<number>-<title>`, without a pull request, and moves the ticket to Confirm. Its report shows the failure. |
| Confirm | `status/confirm` | You check that the test fails for the reason the ticket describes. Good: `/ai approve` moves it to Fix. Not good: `/ai reproduce` sends it back to Reproduce; add a comment saying why. |
| Fix | `status/in-progress` (the same label as In Progress in the feature workflow) | The **implementer**, with a fix prompt, makes the test pass on the same branch without touching the test, and opens the pull request. |
| In Review | `status/in-review` | As for [features](feature-workflow.md#the-feature-workflow). |
| Done | `status/done` | Merging the pull request closes the ticket. |

## Labels

| Label | Meaning | Who sets it |
|---|---|---|
| `status/refinement`, `status/todo`, `status/in-progress`, `status/in-review`, `status/done`; `status/architecture`, `status/split` (`feature@6`); `status/triage`, `status/reproduce`, `status/confirm` for bugs | Where the ticket is. Exclusive: a ticket has one. | the move commands, the engine (agent moves, closing, and the move to Split) |
| `workflow/feature`, `workflow/bug` | "Use this workflow", as set by the issue template. | you or the template |
| `workflow/feature@6` | The workflow **version** the ticket follows. Pinned when the ticket is first seen, and kept until `/ai migrate`. | the engine |
| `ai/queued` | An agent run is due and waits for a runner; it starts by itself ([A run that waits for a runner](troubleshooting.md#a-run-that-waits-for-a-runner)). Not on a ticket whose only waiting command is an `/ai ask` while it has `ai/needs-input` or `ai/failed`: that label stays. | the engine (the job that runs the agent replaces it by `ai/working`) |
| `ai/working` | An agent is running. Any other run that is due on the ticket waits until it ends ([A run that waits for a runner](troubleshooting.md#a-run-that-waits-for-a-runner)). | the engine (the run that set it takes it off; so do `/ai stop`, and the reconcile when the run was lost) |
| `ai/needs-input` | An agent asked a question, or the review round cap was reached (the round at the cap, 3 by default, requested changes). Reply, or `/ai fix <what to do>`, which also starts the review count again; at the cap, `/ai retry --rounds <n>` grants more rounds. At the cap, the stop message and the "Next possible actions" block name the command to use, with `--budget <usd>` when the ticket is close to its budget ([The stop message](review.md#the-review)), and the expected step of the block says that the review round cap was reached instead of asking for an answer. | the engine |
| `ai/failed` | The last run failed; its comment says why and links the log. Or a due run never started: that comment has no log to link. | the engine |
| `ai/paused` | No state agent runs on this ticket; `/ai ask` still answers. | `/ai stop` (`/ai resume` removes it) |
| `ai/deferred` | A run stopped on the usage limit and starts again by itself after the reset; `/ai retry` runs it now ([The usage limit](limits-and-cost.md#the-usage-limit)). | the engine (the reconcile removes it after the reset) |
| `needs/you` | The next step is a person's: the "Expected next step" of the ticket's block names it ([below](#the-label-needsyou)). | the engine |
| `harness/ignore` | Not a ticket: no workflow, no board, no agent. The weekly digest and the issue of a [refused upgrade](../onboarding.md#upgrade-pull-requests) carry it. | you, the digest, or the upgrade job |

**A person's change to a `status/*` label or to `ai/paused` is reverted**, whoever makes it (owners and admins included). Only the harness account sets them, because every move has a command (`/ai start`, `/ai back`, `/ai stop`, `/ai resume`, …) that checks the workflow's rules, keeps the board and the agents in step, and records the move; a label set by hand skips all of that. Within about a minute the harness puts the label back as it was (adding, removing or replacing a status label alike; a ticket opened with a status label starts in the first state) and posts one comment that names the commands that apply from the restored state. No agent starts on the change, and a closed ticket stays in Done. If you add `ai/paused` while an agent runs, the harness removes it; a run that saw it first stops, and its comment says to `/ai retry`.

### The label needs/you

`needs/you` marks the open tickets that stand still until a person acts. To list them, filter the issues or the board on the label: `label:needs/you` in GitHub's search, the **Label** menu on Gitea. The ticket's block says what to do ([Next possible actions](tickets.md#next-possible-actions)). In review, the label and the block come from the same answer, and the block names what holds the ticket, since when, and your action ([What holds a ticket in review](tickets.md#what-holds-a-ticket-in-review)).

**It is set** on a ticket:

- with `ai/needs-input`, `ai/failed` or `ai/paused`;
- in Confirm, where you decide on the reproduced bug;
- in a state with an agent (Refinement, Architecture, In Progress, …) whose agent is done and that the engine does not move on by itself;
- in review, when the pull request waits for you:
  - a CI patch is neither applied nor dismissed, or an opt-in suite ([`/ai tests-run`](commands.md#comment-commands)) neither run nor dismissed, even while CI runs;
  - the engine may not read the Actions runs, and a comment on the part says so ([The merge of parts](involvement-level.md#the-merge-of-parts));
  - CI on its head has ended, whatever the result, or no CI applies to it;
  - it conflicts with its base, and no CI run has started on its head.

**It is not set** on a ticket:

- in a queue (Backlog, Triage, Todo), in Split, or closed;
- while an agent works, waits for a runner or for the usage limit, or is about to start;
- before the work starts (Refinement, UX, Architecture and Todo; Reproduce and Confirm for a bug), while an open issue blocks it, since the ticket cannot start until then. Three labels keep `needs/you` on such a ticket, because you can act on them at once: `ai/needs-input`, `ai/failed` and `ai/paused`. When the last blocker closes, `needs/you` comes back if the next step is yours. You can still `/ai approve` a blocked ticket early. Once the work has started, a blocker does not count;
- in review while CI runs, with no CI patch or opt-in suite waiting;
- in review under [`auto`](involvement-level.md#involvement-level), while the engine's own next step is due: a CI fix round, [the rerun of a CI that was cancelled](review.md#when-ci-was-cancelled) or lost its runner until its result shows, the resolution of a conflict, an update from the parent branch, or the merge of a part. When something only you can lift holds that step (the budget, two fix rounds in a row, your own commits on the head, a request for changes, a merge the platform refused), the label follows the rules above;
- with `harness/ignore`: the harness leaves its labels alone.

**It can be up to 15 minutes late.** A new conflict and your own push start no job of the harness: the label follows at the next reconcile, which the schedule runs every 15 minutes. So does the end of CI, unless the repository names its CI workflows in [`ci_workflows`](configuration.md#ci-workflows) ([how to set it](../onboarding.md#reconcile-when-ci-ends)): the end of CI then starts a reconcile, and the label follows within about 2 minutes when a runner is free and no reconcile is already running. The close of a blocker updates the tickets it blocks in its own job, but these changes also wait for the reconcile: a dependency added or removed, a blocker reopened, the close of a blocker in another repository and, on GitHub, a blocker that the engine itself closed, such as a part merged into its parent branch. When the harness cannot read what it needs, such as the CI on GitHub without the App's **Actions** permission ([Tokens and secrets on GitHub](../onboarding.md#tokens-and-secrets-on-github)), or the platform has not computed yet whether the pull request merges, the label stays as it is and the next sync tries again. The exception is a part whose comment says that this permission is missing: it gets the label. A pull request from a fork keeps it as it is too, unless a CI patch waits.

**A ready part can stay without it.** Under `auto`, a part that is ready to merge can stay in review, neither merged nor labelled, in two cases. The expected next step of the ticket names the cause, except where noted:

- the platform keeps reporting a conflict that the engine's trial merge does not find, for example when Gitea's own conflict check failed: the label stays as it is. A push to the part's branch makes the platform check again;
- the reconcile merges no part, because the variable `HARNESS_PAUSED` pauses the harness, or because its workflow does not pass the variable (the kill switch in the reconcile, in [The merge of parts](involvement-level.md#the-merge-of-parts)): the label ignores the variable, so the merge still counts as the engine's next step. A job that does not get the variable cannot name it: the step then says that the merge is due, and the log of the reconcile says why there is none.

**The label notifies nobody.** Under [`auto`](involvement-level.md#involvement-level), when the same thing has held a ticket in review for more than one hour on the same head, the ticket also gets one comment, which does, with the cause and what to do. It comes for a CI that does not end too, though the ticket then has no `needs/you`. The paragraph "The alert on a ticket that stands still" of that section says when it comes and when it does not.

**Do not set it by hand.** A label you add or remove is put right at the next sync, with no comment.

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
| `bug@2` | as `bug@1`; under `autonomy: auto` the engine confirms a test it saw fail | implementer (Fix) | reviewer |
| `bug@1` | reproducer (Reproduce), then you confirm | implementer (Fix) | reviewer |

"Asking first" becomes "deciding and recording" under `questions: decide` ([Ask or decide](involvement-level.md#ask-or-decide)): the engine picks the implementer's rules from the setting when the run starts, so the versions themselves do not change.

### The version of new tickets

New tickets get the newest version of their workflow in the harness release the repository installs. To keep one version instead, write its number under `workflows.enabled` in `.ai-harness/project.yaml`:

```yaml
workflows:
  default: feature
  enabled:
    feature: latest   # the newest version; the same as `feature:` with no value
    bug: 1            # always bug@1
```

A new version arrives when the repository upgrades to a release that has it (`harness upgrade`); its labels and board columns follow at the next reconcile, within 15 minutes. Only the workflows listed are enabled. A ticket already open keeps the version it started with. A release up to `v0.15.1` reads only numbers.

From a release after `v0.15.2`, a repository proposes its own upgrades: the bot opens a pull request for each newer release, and you merge or close it. `upgrades: off` at the top level of `project.yaml` stops that ([Upgrade pull requests](../onboarding.md#upgrade-pull-requests)). From a release after `v0.20.0`, `upgrades: auto` lets the bot merge it, when CI succeeded and nothing in it asks for a person, and `upgrades_min_age: 6h` makes it wait until a release is that old ([Let the bot merge](../onboarding.md#let-the-bot-merge)).

To move a ticket to another version, comment **`/ai migrate feature@5`**. It keeps its status, so the move is refused when that status is not a state of the target; the reply lists the target's states. You can migrate between workflows too, for example a ticket filed as a feature that turns out to be a bug.

A version can be removed from ai-harness once no open ticket there is pinned to it: `harness workflows` lists them, and CI fails a pull request that removes a version still in use. Another repository meets the removal when it upgrades: `harness upgrade` stops while one of its open tickets is pinned to a version the target release removes. A removed version's number is retired: closed tickets keep its label, so `validate --base` refuses to publish that number again. `feature@1` to `feature@3` were retired after the first friction round.
