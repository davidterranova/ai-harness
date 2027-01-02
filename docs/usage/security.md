# Security

[← Table of contents](../usage.md#table-of-contents)

What agents can and cannot reach, and how that is enforced.

## Guardrails

- Agents **never merge or approve**, and the engine **never merges into the default branch**. That branch is protected: only maintainers push and merge, and the bot pushes `ai/*` and parent branches. The engine's one merge is that of a ready part into its parent branch, under `auto` ([The merge of parts](involvement-level.md#the-merge-of-parts)).
- Agents **never get the Gitea token**. The engine does every write; the checkout does not store the token either.
- The implementer **cannot commit, push or reach the network**. Changes it makes under `.gitea/` or `.github/` are never pushed, because a pull request from the same repository runs that branch's workflows with the repository's secrets, before anyone reviews them. The engine hands them to you as a patch in the pull request instead ([Review and merge](review.md#review-and-merge)); the reproducer's are only reverted. Only a person's `/ai apply-ci <digest>` makes the engine push such a patch, and only the one that person read. On GitHub, the bot's App has no **Workflows** permission unless you grant it, so GitHub would refuse such a push anyway.
- The assistant, the reviewer, the refiner, the architect and the challenger **change nothing**: they cannot Edit or Write, and the engine discards whatever they write through Bash ([General Bash](#general-bash)).
- Agents run **isolated** from local configuration: the repository's own settings only, with no MCP servers and no skills.
- Agent Bash and the project's checks run in **the sandbox** ([The sandbox](#the-sandbox)): no credential, no network but an allowlist, and writes to the checkout only.

## The sandbox

Every shell command an agent runs (its Bash tool, its subagents' included) and every command of the check runner (the project's checks, the reviewer's checks, the reproducer's `TEST:` command, the Stop hook's checks and `harness eval`'s scoring) runs in one engine sandbox: `bwrap` (bubblewrap) with `harness sandbox-exec` inside it. One policy covers them all, settled once at the job's start from the `.ai-harness/project.yaml` the engine loaded, never from the checkout during a run.

What the boundary holds:

- **No credential.** The command's environment is built from an allowlist (`PATH`, `HOME`, the locale, the Go variables, `CI` and a few more), so the forge token, the App key, `CLAUDE_CODE_OAUTH_TOKEN` and `ANTHROPIC_API_KEY` are not in it. The `claude` process itself holds only a per-run nonce: it reaches Anthropic through a credential proxy of the engine, outside the sandbox, which swaps the nonce for the real credential (both `claude.auth` modes). The command runs in its own user and PID namespaces, so it cannot read the engine's `/proc/<pid>/environ`, and the engine's run directory, `~/.claude`, `~/.config/claude` and the host's temporary directory are hidden behind empty mounts. The one exception is an agent's Bash: its call's shell prefix binds the run's own directory of full texts (`harness-text-*`) back, read-only, so it can read the parts of its task that were cut; the check runner and the Stop hook's checks get no such bind.
- **Network through an allowlist only.** The command has its own network namespace with loopback only. HTTP and HTTPS go through the engine's egress proxy, which allows `proxy.golang.org` and `sum.golang.org`, plus the repository's `sandbox.allow_domains`, and refuses everything else: other hosts, IP addresses and redirects off the list. A raw connection, `git ls-remote` of the forge and Unix sockets (a Docker socket included) fail.
- **Writes to the checkout only**, plus the call's own temporary directory and the toolchain caches (`go env GOCACHE`, `go env GOMODCACHE`, the user cache directory). The rest of the file system is read-only, and so are `.claude/`, `.git/config` and `.git/hooks` in the checkout.

A repository adds hosts its checks need (a package registry, a toolchain download) under `sandbox.allow_domains`. The list only adds to the defaults. An entry is an exact domain or a `*.domain` pattern; a URL, a port, an IP address, an empty entry and a bare `*` are refused by `harness validate` and `harness dispatch`, naming the entry (`sandbox.allow_domains[2]`):

```yaml
sandbox:
  allow_domains:
    - registry.npmjs.org
    - "*.pythonhosted.org"
```

**The checkout's Claude settings.** Before each call, a resume included, the engine reads `.claude/settings.json` and `.claude/settings.local.json` of the checkout and refuses the call when either sets `hooks`, `statusLine`, `env`, `sandbox` or a key ending in `Helper` (such as `apiKeyHelper`): those would run a command outside the sandbox or change it. The refusal names the file and the key; remove the key from the repository. Other keys, the permissions included, are read as before.

**Where it runs.** Agents need a **Linux** runner with `bwrap` and user namespaces allowed. Before the first agent call of a job, the engine probes the sandbox (the OS, `bwrap`, a `bwrap` run of `true` with the real policy's namespaces and mounts). When the probe fails, no agent starts and no check runs: the run fails with `ai/failed` and a comment that names the cause and the fix. On macOS, Windows or a runner without `bwrap`, every agent run fails this way; [Runners](../onboarding.md#runners) says what each kind of runner needs. On a Mac, `make in-image RUN=test-claude-it` or `RUN=eval` runs those targets in the runner image instead, on a copy of the tracked files (a new file counts once you add it with `git add`); `make test-claude-it` run directly there skips every test that needs the sandbox and says so ([Makefile targets](operators.md#makefile-targets-this-repository)).

What it does not cover: the job's own steps (the install, the checkout, `runners.agent.setup`), which run before the engine and outside the sandbox; files the runner itself can read, on a runner with no container; the toolchain caches the commands share within a job; and, on a runner that mounts the Docker socket into the job container, that socket outside the sandbox.

### The preflight

Before an agent's first call, the engine checks the run's environment, so a broken one fails at no cost instead of in a paid run. The preflight makes no Claude call, needs no Claude credential and makes no network request. Its commands run through the shell prefix a real call gets, written by the same code and run as the Claude CLI runs it (the prefix as one program, the command its only argument), so they run in the job's sandbox and never on the host. The checks, in this order:

| Check | What it checks | Who can fix a failure |
|---|---|---|
| `sandbox` | The job's sandbox started (the probe above). | The harness maintainers or the runner's administrator. |
| `shell-prefix` | The shell prefix runs `true`. | The harness maintainers or the runner's administrator. |
| `git` | `git` works in the checkout (`git rev-parse --is-inside-work-tree`, `git log -1`). | The harness maintainers or the runner's administrator. |
| `base` | The run's base resolves: `git rev-parse --verify "$HARNESS_BASE"`. Skipped when the run has no base. | The repository: the base branch was deleted or not fetched. |
| `checks` | The first word of each command of `checks` in `.ai-harness/project.yaml`, after its leading `NAME=value` assignments, resolves with `command -v` in the sandbox's shell (a builtin or keyword such as `cd` or `test` does). A command whose first word holds a `/`, a `$`, a quote, or starts with `(` or `{` (`./bin/lint run`, `(cd web && make test)`, `${GO:-go} test`) is not checked, and the check says so. Skipped when the project has no checks. | The repository: its `checks`, its `runners.agent.setup` or its runner image. |
| `subagents` | Each subagent of the run's plan gets at least one tool. Skipped when the run does not delegate. | The harness maintainers. |

The preflight stops at the first failure, and the later checks are skipped. It stops after 10 seconds and fails, naming the check that was still running.

**The gate.** In a job, the preflight runs after the refusals that cost nothing (the job's time is out, the task is too large, a usage limit holds the run) and before the first agent call. It runs once for each run base and set of subagent definitions; a later run of the same job with the same ones reuses its outcome, a failure included, without running it again. When it fails, no agent process starts: the run fails as `cannot_start` at no cost (it adds nothing to the ticket's spend, and the digest counts it under `cannot_start`), the ticket gets `ai/failed`, and the comment names the failed check, quotes the last 20 lines of its output and says who can fix it. A sandbox that cannot start keeps its own comment, with its cause and **Fix:** line. Once the cause is fixed, `/ai retry` runs the agent again in a new job, whose preflight runs again. The engine logs each preflight with the issue, the agent, its duration and its outcome; a failure at error level with the check.

**`harness doctor [--base <branch>]`** runs the same checks by hand, on the checkout in the current directory, with the harness configuration (`--harness`, or `$HARNESS_HOME`) and `.ai-harness/project.yaml` (`--project`) the engine loads. Without `--base`, the `base` check is skipped. A missing `project.yaml` skips `checks`; an invalid one fails as `harness validate` does. It checks the subagents of every agent of `harness/claude.yaml` whose plan delegates. It prints one line per check (`passed`, `failed: <reason>` with the end of the output, or `skipped: <reason>`), then the duration, and exits 1 when a check failed:

```text
sandbox: passed
shell-prefix: passed
git: passed
base: skipped: the run has no base
checks: passed
subagents: passed
duration: 1.204s
```

The `image` workflow runs `harness doctor` in the `go` image of each architecture, with the agent job's container options, after the smoke test: an image whose preflight fails is neither pushed nor re-tagged.

### General Bash

Inside the sandbox, the implementer, the reproducer, the reviewer, the refiner, the architect, the challenger and the assistant have **general Bash**: any command, with pipes, `&&`, `;`, `||`, redirections and subshells, in one call. There is no per-command list and no one-command-per-call rule. The engine refuses a call whose agent has general Bash when the job's sandbox is not on, so general Bash never runs outside it, and a command the agent asks to run outside the sandbox still runs inside it.

**What stays refused.** The engine adds these deny rules to every run and every subagent, and neither an agent definition nor a repository can drop them, since a deny rule wins over an allow rule: `git commit` and `git push` (the engine commits and pushes), `curl`, `wget`, `WebFetch` and `WebSearch` (the sandbox is the network boundary; these rules only give a clear refusal), `ScheduleWakeup` and `CronCreate`. A call that has a directory of full texts, attachments and CI logs also refuses `Write` and `Edit` there. `Write` and `Edit`, which run outside the sandbox, are refused on the engine's own files in the temporary directory too: the prompt and the subagent definitions of a call (`ai-harness-input-*`), the job's run directory (`ai-harness-run-*`), and, in the call's directory (`ai-harness-hook-*`), its settings, hook, state, lock and sandbox files, the shell prefix, and the files by which the engine follows and stops commands (`command-run-*`, `command-stop-*`). So an agent can lift neither the [time limit of a command](configuration.md#the-time-limit-of-a-command) nor the [memory stop](limits-and-cost.md#the-jobs-memory). The call's own temporary directory, `tmp/` in the call's directory, stays open to them. A compound call with one refused part is refused as a whole, and the refusal names the rule. A repository's own deny rules (`agents.<name>.tools.deny`) apply the same way, compound calls included. The scout subagent gets the implementer's general Bash, bounded by these rules on the session and by its guard ([the scout](configuration.md#the-scout)).

**What the engine checks after every agent call**, on every outcome (success, failure, the turn limit, a timeout), before it discards, hands off or commits anything:

1. **Leftover processes.** The engine stops every process the call left running. On Linux it is a child subreaper and runs `claude` in a process group of its own: it kills that group, then every process reparented to it during the call (after `setsid` or a double fork) and their descendants. Also on Linux only, it collects during the call the orphans that have exited, so they do not stay zombies until the call ends: it looks every second, and at the start of the call for those already there. It signals no process for this. Elsewhere it kills the process group only.
2. **`.git` control files.** It puts back `.git/config`, `config.worktree`, `hooks/`, `info/`, `objects/info/` and `shallow` exactly as they were before the call. Its own git also runs with hooks off, `core.fsmonitor=false`, `GIT_NO_REPLACE_OBJECTS=1` and the auth header scoped to the forge's URL.
3. **The git state.** The run fails, and nothing is pushed, when the agent made a commit (through a wrapper such as `bash -c` or `git -C .` too), moved a branch or HEAD, created or deleted a ref, or ended, started or replaced a merge in progress (`git merge --abort`). The comment names each change. The engine then resets the checkout to what it recorded. `refs/stash` is the one ref an agent may change.
4. **Agents that do not deliver.** After every call of an agent whose changes the engine does not commit (the reviewer, the refiner, the architect, the challenger and the assistant, an `/ai ask` on an issue or on a pull request included), the engine discards the checkout: `git reset --hard`, then `git clean -ffdx`, so untracked and ignored files and nested repositories go too. Whatever they wrote through Bash, such as the reviewer's throw-away test, never reaches a commit or a pull request.

**CI files.** A change under `.gitea/` or `.github/` written through Bash (`cat >`, `cp`) is handed off as a patch, as one made with Edit or Write ([Review and merge](review.md#review-and-merge)). As a second line, each commit the engine makes is checked: a commit that changes a path under `.gitea/` or `.github/` (one hidden from `git status` with `git update-index --skip-worktree`, for example) is undone and fails the run before any push.

**Unfinished work.** The work of an implementer or a reproducer that its time stopped is pushed ([The unfinished work of a stopped run](limits-and-cost.md#the-unfinished-work-of-a-stopped-run)) only after the same checks: a run that changed the git state pushes nothing, even when its time also ran out, CI files are left out, and the push is never forced. The engine recognises unfinished work only by the hidden record its own account wrote after the run tag of a report on the ticket. Only that record lets a run with no file change deliver its branch, and the checks run first. The mark that has the next job [continue a run by itself](limits-and-cost.md#the-automatic-continuation) counts by the same rule. A copy in a person's comment has no effect, and the engine breaks the marks in an agent's text, a check's output and file names before it posts them. The partial merge of a stopped `/ai resolve-conflicts` follows the same rules, with a record of its own after the reply marker of the report, and goes only to a branch of its own ([The partial merge of a stopped `/ai resolve-conflicts`](limits-and-cost.md#the-partial-merge-of-a-stopped-ai-resolve-conflicts)).

**`tools.allow` in `project.yaml`.** A `Bash(…)` rule in `agents.<name>.tools.allow` is still accepted and validates, but is no longer needed: the agents have general Bash. Deny rules still apply ([Claude settings per repository](configuration.md#claude-settings-per-repository)).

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
