# Using the harness

This is the guide to working with the ai-harness day to day: how a ticket moves, what you type, what the agents do, how to see what happened, and the commands an operator runs. Adding a new repository is covered in [onboarding.md](onboarding.md). The reasoning behind the design is in the [plan](plans/gitea-harness.md).

## The idea in one minute

- **A ticket is a Gitea issue** in the repository it changes. Each repository has its own kanban board (Projects tab).
- **Labels are the truth; the board follows.** A ticket's `status/*` label says where it is. Change the label and the card moves within about a minute. Drag a card instead, and it moves back at the next reconcile (every 15 minutes).
- **States can start agents.** Entering In Progress starts the **implementer**, which opens a pull request. Entering In Review starts the **reviewer**, which reviews that pull request.
- **You talk to the harness in comments**: `/ai ask …`, `/ai fix …`, and plain replies when an agent asks you something. **It talks back the same way**: one comment per run, edited in place from "⏳ working" to a report.
- **You decide.** Agents never merge or approve, and never touch CI workflow files. Only maintainers push to and merge into the default branch.
- **Everything runs on the Gitea Actions runners**, in the runner image, with the bot account `ai-bot` and your Claude token.

## The feature workflow

New tickets use `feature@3`:

```
 Todo ──you──▶ In Progress ──implementer opens PR──▶ In Review ──you merge──▶ Done
                   ▲                                       │
                   └── reviewer requests changes, `/ai fix`, or your review requesting changes
```

| Column | Label | What happens |
|---|---|---|
| Todo | `status/todo` | Nothing. New tickets land here. |
| In Progress | `status/in-progress` | The **implementer** works on branch `ai/<number>-<title>`. The engine runs the repository's checks (one retry if they fail), commits as `ai-bot`, pushes, opens a pull request that closes the ticket, and moves the ticket to In Review. |
| In Review | `status/in-review` | The engine runs the checks on the pull request branch, then the **reviewer** reviews it with their results (read-only; it checks each requirement of the ticket). No blocking issue: a comment review, and the ticket waits for you. Changes needed: a review headed "changes requested", and the ticket goes back to In Progress (at most 3 rounds). Gitea refuses "request changes" from a pull request's own author, so on the bot's pull requests that review is a comment. |
| Done | `status/done` | Merging the pull request closes the ticket, which moves it here. |

**Moves a human can make:** Todo → In Progress, In Progress → Todo (stop), In Progress → In Review (skip the agent), In Review → In Progress (send back), and In Review → Done. Any other move is reverted, with a comment listing the allowed moves.

## Day to day

### Create a ticket

Open an issue with the **feature** template, or with no template; it gets the repository's default workflow. Write what you want and how you'll know it's done: the implementer works from the ticket and the discussion. A good ticket is one pull request's worth of work.

### Start the work

Set the label `status/in-progress`. Within a few minutes:

1. a "⏳ The `implementer` agent is working…" comment appears, with a link to the run;
2. it is replaced by a ✅ report (what changed, how it was checked, the files, model, tokens and cost) and a link to the new pull request;
3. the ticket moves to In Review, and the reviewer starts.

### Answer a question

If the implementer needs a decision, its comment becomes a ❓ question and the ticket gets `ai/needs-input`. **Reply in a plain comment** (no `/ai`); the agent resumes with your answer. Only allowed users' replies count.

### Review and merge

When the reviewer finds no blocking issue, the ticket waits in In Review. Review the pull request like any other, then merge it: the ticket moves to Done. If you want changes, either:

- **submit a review that requests changes**: the ticket goes back to the implementer with your review; or
- comment **`/ai fix <what to change>`** on the ticket or on the pull request.

The implementer continues on the same branch and pushes to the same pull request.

### Stop or retry

- **Stop:** move the ticket back to Todo, or add `ai/paused`: while it is there, no state agent (implementer, reviewer) runs on the ticket. `/ai ask` still answers.
- **Retry after a failure:** move the ticket out of its state and back (for example In Progress → Todo → In Progress). Every new entry into a state starts a new run.

## Comment commands

Write them at the start of a comment, on an issue or a pull request. Only the repository owner and the users in the repository variable `HARNESS_ALLOWED_USERS` are served; other comments are ignored.

| Command | Where | What it does |
|---|---|---|
| `/ai ask <question>` | any issue or PR | The read-only **assistant** answers from the repository's code and history, citing `file:line`. |
| `/ai fix <what to change>` | a ticket in review, or its PR | Sends the ticket back to the implementer, which reads your instructions with the review. |
| *(plain reply)* | a ticket with `ai/needs-input` | Answers the agent's question; the agent resumes. |

Each command gets exactly one reply, even when several runs start at once. A failed command gets a reply saying why, with the run log; post it again to retry.

## Labels

| Label | Meaning | Who sets it |
|---|---|---|
| `status/todo`, `status/in-progress`, `status/in-review`, `status/done` | Where the ticket is. Exclusive: setting one removes the other. | you (moves), the engine (agent moves, closing) |
| `workflow/feature` | "Use the feature workflow", as set by the issue template. | you or the template |
| `workflow/feature@3` | The workflow **version** the ticket follows. Pinned when the ticket is first seen, and kept for its whole life. | the engine |
| `ai/working` | An agent is running. | the engine |
| `ai/needs-input` | An agent asked a question, or the review round cap was reached. Reply, or `/ai fix`. | the engine |
| `ai/failed` | The last run failed; its comment says why and links the log. | the engine |
| `ai/paused` | No state agent runs on this ticket; `/ai ask` still answers. | you |

## Workflow versions

A published workflow version never changes; changes come as a new version. Tickets keep the version they started with:

| Version | In Progress | In Review |
|---|---|---|
| `feature@1` | (no agent) | (no agent) |
| `feature@2` | implementer | (no agent) |
| `feature@3` | implementer | reviewer |

To move a ticket to a newer version, replace its `workflow/feature@N` label with `workflow/feature@3`. That works when its current status exists in the new version, which is the case for all three.

## When something goes wrong

- **`ai/failed` on a ticket:** read the bot's comment (it names the cause) and follow its **Run log** link. Retry by moving the ticket out of its state and back.
- **Nothing happens after a label change:** look at the repository's **Actions** tab. `harness` runs sync the board and `agents` runs run the agents. A run waits for a free runner; the image is pulled on each job.
- **The card is in the wrong column:** the label wins. Fix the label, or wait for the reconcile (every 15 minutes, or run the `harness` workflow by hand from the Actions tab).
- **"secret … is not available":** the repository cannot see `CLAUDE_CODE_OAUTH_TOKEN` or `AI_BOT_TOKEN`. See [onboarding.md](onboarding.md#secrets).
- **"Invalid bearer token":** the Claude token was copied with a line break. Re-enter it as one line of 108 characters starting with `sk-ant-oat01-`.

## Guardrails

- Agents **never merge or approve**. The default branch is protected: only maintainers push and merge, and the bot pushes `ai/*` branches.
- Agents **never get the Gitea token**. The engine does every write; the checkout does not store the token either.
- The implementer **cannot commit, push or reach the network**. Changes it makes under `.gitea/` or `.github/` are reverted, because a pull request from the same repository runs CI with secrets.
- The assistant and the reviewer are **read-only**.
- Agents run **isolated** from local configuration: the repository's own settings only, with no MCP servers and no skills.

## Operator commands

The engine is the `harness` binary (`go run ./cmd/harness …` in this repository; it is also in the runner image). Commands that call Gitea read `GITEA_URL`, `GITEA_TOKEN` and `GITEA_REPO=<owner>/<name>`.

| Command | What it does |
|---|---|
| `harness validate [--base origin/main]` | Checks `harness/` (workflows, agents, prompts, `claude.yaml`) and `.ai-harness/project.yaml`. With `--base`, also fails if a published workflow version changed. CI runs it. |
| `harness reconcile [--closed-since 24h]` | Labels, boards, then every open and recently closed ticket: missing labels, pinned versions, card positions. |
| `harness sync-issue --issue <n> [--sender <login>]` | Syncs one ticket. With `--sender`, a human's move is checked against the workflow. |
| `harness sync-labels` / `harness sync-board` | Creates the labels and the boards the enabled workflows need. |
| `harness dispatch --issue <n>` | Answers the pending `/ai` commands of an issue or PR, applies a requested rework, and runs the agent the ticket's state needs. Also needs `CLAUDE_CODE_OAUTH_TOKEN`. |
| `harness onboard [flags] <owner>/<repo>` | Prepares a repository; see [onboarding.md](onboarding.md). Uses the operator's token. |
| `harness version` | The harness release that onboarded repositories pin. |

Run any of them in a dry or local way first: `validate` and `onboard --dry-run` change nothing.

### Makefile targets (this repository)

| Target | What it runs |
|---|---|
| `make` / `make check` | `fmt-check`, `vet`, `lint`, `test` and `validate`: what CI and the implementer's checks run |
| `make test-race` | Tests with the race detector (CI cannot run it on the Pis) |
| `make test-claude-it` | Agent definitions against the real `claude` CLI, with your local login (costs a few cents) |
| `make build` / `make image` / `make smoke` | The binary, the runner image, the image's smoke test |

## Where things live

| Path | What |
|---|---|
| `harness/workflows/<name>/v<N>.yaml` | Workflow versions: states, columns, transitions, the agent each state starts |
| `harness/agents/<name>.yaml`, `harness/prompts/<name>.md` | Agents: model, limits, tool rules, what the engine does with their work, and their instructions |
| `harness/claude.yaml` | How agents reach Claude (token secret, model aliases, defaults) |
| `.ai-harness/project.yaml` (each repository) | Enabled workflows and versions, the checks, per-repository agent settings |
| `.gitea/workflows/harness.yaml`, `agents.yaml` (each repository) | The triggers; they run the image version the repository pins |
| `projects/<owner>__<repo>.yaml` | The registry of onboarded repositories |
| `image/Dockerfile` | The runner image (`:<tag>` base, `:<tag>-go` with the Go toolchain) |

## What it costs

Every agent report ends with a footer: agent, model, turns, duration, tokens and an estimated cost. With the subscription token, that cost is Claude Code's estimate, not a bill. Typical runs so far: an `/ai ask` takes about 15 s and $0.07; an implementer run, a few minutes.
