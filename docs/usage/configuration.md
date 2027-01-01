# Configuring a repository

[← Table of contents](../usage.md#table-of-contents)

What a repository can set for its own agents and jobs.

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
    tools: { deny: ["Bash(rm:*)"] }   # added to the definition's rules; Bash is general, in the sandbox
```

**The order.** Each setting of a run takes the value of the strongest level that sets it. A level that leaves a key out keeps the value of the level below. From the weakest to the strongest:

1. `defaults` in `harness/claude.yaml`;
2. `claude.defaults` in `project.yaml`;
3. the agent's definition, `harness/agents/<name>.yaml`;
4. `agents.<name>` in `project.yaml`;
5. the workflow state's `on_enter` (the model only);
6. the command's `--model` or `--effort`, for one run ([Comment commands](commands.md#comment-commands)).

`max_turns`, `timeout` and `subagent_max_turns` stop at level 4: neither a state nor a command sets them.

Every shipped agent sets its own `model`, `max_turns` and `timeout`, so `claude.defaults.model`, `claude.defaults.max_turns` and `claude.defaults.timeout` change none of them: use `agents.<name>` for those. `claude.defaults.effort` reaches the agents whose definition sets no effort (the assistant, the reviewer, the implementer and the reproducer, which otherwise run at `harness/claude.yaml`'s `medium`), and `claude.defaults.subagent_max_turns` reaches them all.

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

The harness's prompt of an agent, its deny rules, its `can:` capabilities, the CLI version and the auth secret stay out of reach: `agents.<name>.tools` only adds rules. A repository can add its own guidelines after that prompt ([Repository guidelines per agent](#repository-guidelines-per-agent)). The engine reads the `project.yaml` of the job's checkout, so a change on an agent's branch takes effect once it is merged. An older engine refuses the new keys as unknown ([releases](../releases.md)).

## Repository guidelines per agent

A repository can give one agent its own guidelines, in **`.ai-harness/guidelines/<agent>.md`**: plain Markdown that the harness adds at the end of that agent's system prompt, in every run of that agent and of no other. `<agent>` is the name of a definition in `harness/agents/`: `architect`, `assistant`, `challenger`, `designer`, `implementer`, `refiner`, `reproducer`, `retro`, `reviewer` or `ux-critic`. The directory is optional, and there is no key for it in `project.yaml`. What every agent and every person's session should know stays in `CLAUDE.md`.

**Precedence.** The guidelines come last, after the harness's prompt, a workflow state's prompt and the question rules, under a heading that says where they come from and who wins:

- the repository wins on engineering conventions;
- the harness wins on the report format and on safety (permissions, tools, secrets, checks, what the agent must not do).

The guidelines are text only. The agent's tools, limits and capabilities, the project checks and the way the engine reads its report are the same with and without them; to change an agent's tools or limits, use [`agents.<name>`](#claude-settings-per-repository). Subagents (the implementer's `harness-scout`) do not receive them.

**Limits.** A file holds at most 8 KiB (8,192 bytes). An empty file, or one with only whitespace, counts as absent.

**What is refused.** `harness validate`, and `harness dispatch` before any agent starts, fail with the same message, which names every wrong entry:

- a file not named exactly `<agent>.md` after an agent of the harness: `nobody.md`, `Reviewer.md`, `reviewer.txt`, `README.md`, `.gitkeep`;
- a file above 8 KiB;
- any other entry, such as a subdirectory or a symbolic link, which is never followed;
- `.ai-harness/guidelines` itself when it is a file or a symbolic link.

**When a change takes effect.** Once it is merged into the default branch. Each job reads the guidelines once, from the default branch, before it checks out any other branch, and keeps them for all its runs, retries and resumes included. So a pull request that adds or changes `reviewer.md` is reviewed with the default branch's version, or with none when there is none.

> **Check before you merge.** A wrong entry on the default branch stops **every** agent job of the repository: `harness dispatch` fails before any agent starts, no comment says so, and the reason is only in the job's log. The `harness reconcile` job stays green. No workflow that onboarding generates runs `harness validate`, so nothing warns you in the pull request. Run it yourself, on the branch that changes the directory, from the root of the repository:
>
> ```sh
> harness validate --harness <harness directory of the release the repository pins>
> ```
>
> `--harness` can be left out when `$HARNESS_HOME` names that directory ([Getting the binary](../onboarding.md#getting-the-binary)). To have it checked on each pull request, add the command to your own CI.

**In the footer.** The footer of a run that had guidelines says `repository guidelines`, after the delegation: `reviewer · claude-opus-5-6 · effort high · delegation off (catalog) · repository guidelines · 28 turns · …`. A comment that reports several agents has one footer for each, which speaks for that agent only.

**Where they do not apply.** `harness eval` ignores the directory: it compares the harness's own prompts. `retro.md` has an effect only where `harness digest` runs, which is ai-harness itself: no generated workflow runs it. There, a refused directory leaves the digest posted, and a note on the digest issue says why the retro did not start.

**Examples.** For the reviewer, what is blocking here, in `.ai-harness/guidelines/reviewer.md`:

```markdown
- A change to a public HTTP route without a change to `api/openapi.yaml` is blocking.
- A database migration that drops or renames a column in the release that stops using it is blocking.
- A missing translation is never blocking: mention it as a suggestion.
```

For the implementer, how code is written here, in `.ai-harness/guidelines/implementer.md`:

```markdown
- Write SQL in `internal/store/queries/` and run `make generate`; never edit the generated files.
- A new setting goes in `config/defaults.yaml` and in the table of `docs/config.md`.
- Test handlers through `internal/apitest`, not by calling the handler function.
```

For the refiner, what a ticket must settle here, in `.ai-harness/guidelines/refiner.md`:

```markdown
- When a ticket touches invoices, settle which countries it covers: the rules differ for each.
- When a ticket stores personal data, state how long it is kept and who can read it.
- Every ticket that changes a screen has an acceptance criterion for the French text.
```

## Delegation

An agent works on the model its workflow gives it and stays responsible for the outcome. Long build, test and lint output would fill its context, so an agent can hand that work to a **subagent** on a simpler model, which works in its own context and returns only its result. The agent keeps all its own tools, so delegating is its choice, not a rule the engine forces.

**Off by default; only the implementer delegates.** `defaults.delegation` in `harness/claude.yaml` is `off`, and only `harness/agents/implementer.yaml` turns it on (`delegation: on`). The refiner, the challenger, the architect, the reproducer and the reviewer start no subagent: their runs get no subagent definition and no rule that allows one, so a call to a subagent is refused and the run goes on. The assistant is off by its own definition too, with its reason: its runs are short (about 15 s and $0.07), so starting a subagent would cost more than it saves. Earlier releases had it on for every agent, and 1 recorded run in 57 used a subagent; turning it back on for another agent waits for measured data.

### The scout

The implementer can start one subagent, `harness-scout`, for long build, test or lint output (it reports only the failures) and searches; it reads the code itself. The scout cannot edit files: it has no `Edit`, `Write` or other edit tool. Its definition lists the implementer's read tools and its check commands (`make check`, `make vet`, `go test`, `golangci-lint run` and the like), but the CLI does not narrow a subagent's Bash by those commands: what bounds the scout's commands is the session's allow and deny rules, the job's sandbox, and `harness scout-guard`, a hook on the scout's Bash calls only. The guard refuses the commands that rewrite files (`make fmt`, `make clean`, `gofmt`, `golangci-lint fmt`, `--fix`, `git commit`, `find -delete`, a redirection to a file, and the like), wherever they sit in the line and behind wrappers such as `env`, `nice` or `find -exec`, whatever Bash the implementer has; the implementer's deny rules and the engine's hold for the scout as for the implementer. The `harness-patcher` subagent of earlier releases is retired.

**Tiers.** The scout's model, M-2, follows from the run's final model, after the workflow state, `project.yaml` and `--model` overrides. The aliases of `harness/claude.yaml`, with a repository's `claude.models` in their place ([Claude settings per repository](#claude-settings-per-repository)), rank `fast` < `default` < `strong` < `xstrong`. M-2 is two ranks below the run's model, never below `fast`:

| Run's model | M-2 |
|---|---|
| `xstrong` | `default` |
| `strong` (the implementer's own) | `fast` |
| `default` | `fast` |
| `fast`, or a model id that matches no alias | delegation off for that run |

So `/ai retry --model xstrong` on the implementer shifts the scout's model for that run only. If two aliases name the same model id, the higher rank counts.

**Limits and rules.** The scout has only tools the implementer has (with the repository's additions) and is refused everything the implementer is refused: no `git push`, no `git commit`, no network. A subagent cannot start subagents. A run uses only the subagents the harness defines, never those in the repository's `.claude/agents/` or the CLI's built-in ones; their definitions, prompts and models come from the harness. Each subagent call stops after **20 turns** (`defaults.subagent_max_turns` in `harness/claude.yaml`; an agent definition can set its own `subagent_max_turns`). A subagent that fails or stops at its limit does not fail the run: the main agent gets the outcome and carries on. The run's effort applies to the main agent only, and the run's timeout bounds everything.

**Turning it on or off.**

- In the catalog, per agent: `delegation: on` in `harness/agents/<name>.yaml` (the implementer's), or `delegation: off` with a `delegation_reason:` that says why (the assistant's). An agent that is off in the catalog stays off whatever `project.yaml` says, and on any model. `defaults.delegation` in `harness/claude.yaml` sets the default for every agent.
- Per repository: `delegation: off` in `.ai-harness/project.yaml` turns off the implementer's scout. `delegation: on` there turns on no other agent. The setting is not offered per agent or per run.

**In the footer.** A run's footer says `delegation on`, or `delegation off (<reason>)` with the reason `catalog` (every agent but the implementer), `project.yaml`, `fast` (the run's model is `fast`) or `no rank` (the model matches no alias). It names every model that did work in the run, and its tokens and cost cover the main agent and its subagents, so the ticket budget and the digest count them. The "⏳" comment shows the status and, for a run that delegates, the scout's model (`delegation on (M-2 claude-haiku-5-5)`). The job log marks each step of a subagent (`[implementer ↳ subagent claude-haiku-5-5]`), and `harness dispatch` logs one `delegation` entry per run with the status, the reason when it is off, and the M-2 model (`m2`). A run in which the agent delegates nothing names only its own model.

## Runners

A repository says where its harness jobs run with `runners` in `.ai-harness/project.yaml`. The section is optional; each part left out takes the default.

```yaml
runners:
  agent:                                # the job that runs agents (agents.yaml)
    runs_on: [self-hosted, linux, x64]  # a label or a list of labels. Default: ubuntu-latest
    container: golang:1.27-trixie       # optional: the image the job runs in, with the toolchain
    options: --privileged               # optional, after v0.16.0: the docker options of the container; they replace those the templates choose
    setup:                              # optional: commands run before the agents, in order
      - go install honnef.co/go/tools/cmd/staticcheck@2025.1
    timeout: 90m                        # optional, after v0.21.0: the job's time limit. Default: 55m
  sync:                                 # the light jobs: board sync (harness.yaml), the decision before an agent job (agents.yaml)
    runs_on: ubuntu-latest
    container: ""                       # optional
```

| Key | Meaning | Default |
|---|---|---|
| `runners.agent.runs_on`, `runners.sync.runs_on` | The runner's label, or a list of labels the runner must all have. An empty label is an error. | `ubuntu-latest` |
| `runners.agent.container`, `runners.sync.container` | The image the job runs in. | none: the job runs on the runner |
| `runners.agent.options` | The docker options of the agent job's container, on one line. They replace the ones the templates choose. It needs `runners.agent.container` and a release after `v0.16.0`. | on a GitHub-hosted Ubuntu runner, those the sandbox needs; else none |
| `runners.agent.setup` | Shell commands, run in order, in one step before the checkout. The board-sync job has no `setup`, and `validate` rejects one. | none |
| `runners.agent.timeout` | The time limit of the agents job, a duration in whole minutes such as `90m` or `2h` ([The time limit of the agents job](#the-time-limit-of-the-agents-job)). It needs a release after `v0.21.0`. The light jobs have fixed limits, and `validate` rejects `runners.sync.timeout`. | `55m` |

`runners` is read when the workflow files are rendered, by `harness onboard` and `harness upgrade`, so a change takes effect when the workflows are rendered again. The agent job's runner needs Linux on amd64 or arm64, with `sh`, `curl`, `tar`, `git`, `sha256sum` or `shasum`, `bwrap` and user namespaces allowed ([The sandbox](security.md#the-sandbox)), plus the toolchain the checks need; the board-sync job's runner may also be macOS, and needs no `bwrap`. See [Runners](../onboarding.md#runners), which also says what each kind of runner needs for the sandbox and what isolation to give the agent job.

### The time limit of the agents job

The agents job (`dispatch` in `agents.yaml`) stops after 55 minutes. A repository whose runners allow longer jobs sets another limit with `runners.agent.timeout`, from a release after `v0.21.0`:

```yaml
runners:
  agent:
    timeout: 90m
```

**The value** is a duration (`90m`, `1h30m`, `2h`), a whole number of minutes, longer than the 5 minutes the engine keeps in reserve at the end of the job. Anything else is refused, by `harness validate` too. A missing or empty key means 55 minutes. There is no maximum.

**What follows it:**

- `harness upgrade` writes the limit to `timeout-minutes` of the `dispatch` job and passes it to `harness dispatch` as `--job-timeout`. No agent or check runs past the [job deadline](limits-and-cost.md#limits), 5 minutes before the limit.
- `harness reconcile` marks a run that is still going as failed after the limit plus 15 minutes, and never before 70 minutes. `--stale-after` replaces that.

`agents.<name>.timeout` is a separate limit, on one run of one agent ([Claude settings per repository](#claude-settings-per-repository)). A longer job does not lengthen it: it leaves more time for the checks and for later runs in the same job. In a job shorter than an agent's `timeout`, the job deadline stops the agent.

**To set or raise it**, in this order:

1. Raise the limits outside the engine that are lower than the new value (below).
2. Upgrade the repository to a release after `v0.21.0`, and merge the upgrade. An older engine refuses the key, and every harness job of the repository then fails.
3. Set `runners.agent.timeout`, run `harness upgrade` again and merge its pull request. Until then, the jobs keep the limit of the workflow in place, and only the reconcile waits longer.

**To lower it**, do so when no agent is running, and merge the upgrade right after: the reconcile follows the new value at once, and may mark a longer run as failed before its job ends.

**Limits outside the engine.** Each of them must be at least the value you set. The engine cannot read them:

| Platform | Limit | Default |
|---|---|---|
| Gitea | `timeout` in the runner's configuration | 1 hour on this instance's runners |
| Gitea | `[actions] ENDLESS_TASK_TIMEOUT` in the server's configuration | 3 hours |
| GitHub | a job on a GitHub-hosted runner | 6 hours, fixed |

When one of them is shorter, the platform or the runner kills the job in the middle of a run. The run is then handled as a lost run ([Troubleshooting](troubleshooting.md), "This run never reported"): a state's agent is started again once, the second loss marks the ticket `ai/failed`, and the cost of the killed runs is not recorded, so the ticket budget does not count it.

**Hand edits.** The upgrade overwrites a `timeout-minutes` changed by hand in `agents.yaml`: move the value to `runners.agent.timeout`. The exception is ai-harness itself, whose `agents.yaml` is written by hand and never rendered. There the key changes only the reconcile, so change `timeout-minutes` and `--job-timeout` in the workflow by hand as well.

### The decision before an agent job

From a release after `v0.21.0`, `agents.yaml` has two jobs, so that an event with nothing to do takes no agent runner:

1. **`plan`**, on the `runners.sync` runner, decides whether work is due for the event's issue or pull request: a pending `/ai` command, what follows a close, a rework, a conflict to resolve, an agent to start, or a part to merge. It runs `harness dispatch --plan` ([Operator commands](operators.md#operator-commands)), which applies the rules of the dispatch and writes nothing. It gets the bot's credential, but neither the Claude credential nor the mock-up store's keys, and it ends within 10 minutes. Its log names the step that is due, or `none`.
2. **`dispatch`**, on the `runners.agent` runner, starts when work is due, reads the ticket again and does the work. It is skipped when nothing is due. It also starts when the decision failed or ran out of time, and then reports as usual.

What only a working copy can tell, such as whether a merge conflicts, counts as due, so some `dispatch` jobs still find nothing to do. A command from someone who may not command agents does not count.

**Merged events.** The issue events of one ticket (opened, reopened, closed, a label added or removed) share a concurrency group: at most one `agents` run is in progress and one waits, the newest. The older waiting ones show as cancelled in the Actions tab, and nothing is lost, as a run reads the ticket's current state. A run in progress is never cancelled by a newer event: the newest event waits for it to end, up to [the job's time limit](#the-time-limit-of-the-agents-job) (55 minutes, unless `runners.agent.timeout` changes it). Each comment, review, line comment and closed pull request has a run of its own that no other event cancels, so `/ai stop` does not wait behind a run in progress.

**Two conditions on `runners.sync`:**

- The gain needs `runners.sync` to name **other runners than `runners.agent`**. With the same runners, each decision takes one of the agents' slots.
- **No agent starts while no `runners.sync` runner is available**: every event, an `/ai` command included, waits for its decision first. `runners.sync` also gets one more short job per event of `agents.yaml`, which a private GitHub repository with GitHub-hosted runners is billed for.

## The time limit of a command

The engine stops an agent's Bash command that has run for 10 minutes, so that one command that never returns does not use up the whole run. A repository whose commands need another limit sets it in `.ai-harness/project.yaml`, from a release after `v0.26.0`:

```yaml
limits:
  command_timeout: 15m
```

**The value** is a duration of more than 0 (`90s`, `15m`, `1h`). Anything else is refused, by `harness validate` too. A missing or empty key means 10 minutes. It is one limit for the repository: there is none per agent or per command.

**What it covers:** every Bash command of every agent, those of its subagents and the commands it runs in the background included. It does not cover the [checks at stop](limits-and-cost.md#the-turn-limit-and-retries) nor the engine's own checks, which have 15 minutes each.

**At the limit**, the engine stops the command with every process it started, a detached one included. The agent keeps what the command had printed, and gets exit status 124 and a message that names the limit and advises running the checks separately. Its session goes on. The job log has an entry for each stop ([The run log](troubleshooting.md#the-run-log)).

The limit is read once, when the job starts: a change of `project.yaml` in the checkout during a run has no effect on that run. The end of the agent's call still stops a command earlier, so a limit longer than the agent's `timeout` never applies. A limit of more than 10 minutes also lengthens the time after which a silent call counts as [stalled](limits-and-cost.md#a-stalled-call).

## CI workflows

`ci_workflows` in `.ai-harness/project.yaml` names the repository's CI workflows, from a release after `v0.24.0`. When one of them ends, whatever its result, a full reconcile starts at once instead of within 15 minutes, so that [`needs/you`](other-workflows.md#the-label-needsyou), [a CI fix round](review.md#when-ci-failed) and [the merge of a ready part](involvement-level.md#the-merge-of-parts) follow sooner:

```yaml
ci_workflows: [ci, "Build: all targets"]
```

**The value** is a list of names. Each is the `name:` of a workflow file, not its file name, exactly as written there. Missing or empty, the key changes nothing: the repository keeps the delay of up to 15 minutes. These entries are refused, by `harness validate` too:

- an empty name, one with a line break or another control character, or one listed twice;
- a number or a boolean without quotes: write `"12"`;
- `agents`, `harness` and `harness-upgrade`, in any case: the harness must not start itself in a loop;
- a name that holds `*`, `?`, `+`, `[`, `]` or `\`, or starts with `!`: the platform reads these as a pattern, which could match one of the harness's own workflows. Rename such a CI workflow to list it.

**When it takes effect.** `harness upgrade` writes the names into a `workflow_run` trigger of `harness.yaml`, so a change needs a run of it at the installed version, and the merge of its pull request. An engine that does not know the key refuses it, and every harness job of the repository then fails: follow the [steps in order](../onboarding.md#reconcile-when-ci-ends).

**What the trigger does:**

- When several CI workflows run on one head, the end of each starts a reconcile. The label, the fix round and the merge still wait for the last one.
- CI of a push to the default branch starts no reconcile, as it changes no ticket in review: its `harness` run shows as skipped.
- Reconciles that start together merge into one, and none is cancelled while it runs. The 15-minute schedule stays, for the events the platform loses.
