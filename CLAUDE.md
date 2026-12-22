# CLAUDE.md

Conventions of this repository that are not obvious from one file. General engineering standards are in `harness/prompts/implementer.md`; this file only adds what is specific here. Overview: [README.md](README.md).

## Layout and dependencies

- `cmd/harness`: the CLI (`validate`, `reconcile`, `sync-issue`, `dispatch`, `workflows`, `onboard`, `onboard-request`, `digest`, `version`). It reads the environment, builds the logger and the forge client (`cmd/harness/forge.go` is the one place that picks a platform adapter), and wires the packages together. No domain logic here.
- `internal/nextactions`: the "Next possible actions" block, in tickets and in the pull requests of the harness, and where the cost section sits above it (`Strip` and `Carry` cover both; `internal/dispatch/cost.go` computes the section); `internal/cihandoff`: how a CI handoff's patch, digest and markers are read, and the one rule for "applied" (`Read`, `Waiting`), shared by `digest`, `dispatch` (writes and applies handoffs) and `nextactions` (lists the unapplied ones). Both are leaves that `boardsync` and `dispatch` import, so those two never import each other.
- `internal/sandbox`: the sandbox every command of the check runner runs in (bwrap, the egress proxy, the seccomp filter, the probe), with its default allowlist and path and environment rules defined once. A leaf; `cmd/harness` (`sandboxexec.go`) settles a job's policy once from the loaded `project.yaml` and builds the one check runner, `newCheckRunner`. `internal/sandbox/container-options` is the one file of the agent job's container options: `internal/onboard` renders it, `make in-image` reads it, and `.gitea/workflows/agents.yaml` copies its `privileged:` line by hand (a reviewer checks that copy, no test does).
- `internal/preflight`: the checks of the agent environment (#474), the one implementation behind the gate in `dispatch` (`Service.Preflight`, run in `runAgent`) and `harness doctor`; `cmd/harness` (`sandboxexec.go`, `newPreflight`) runs them through the shell prefix a call writes. A leaf: it imports only `agent`, and `dispatch` and `cmd/harness` import it.
- `internal/usage`: the usage record a run's comments carry after the footer, and the one reader of runs (record, else footer) for the budget check and the digest, counting each run once. A leaf: the footer regex lives only here.
- `internal/workflow`: workflows, versioned references, the catalog. `internal/project`: `.ai-harness/project.yaml`. `internal/agent`: `harness/claude.yaml` and agent definitions; `Config.ForRepo` applies a repository's `claude.models`, `claude.defaults` and `agents.<name>` once per job, in `cmd/harness`, so `dispatch` only adds a state's model and a command's flags.
- `internal/forge`: the port to a repository on a git platform, as role interfaces (`Issues`, `Comments`, `Labels`, `PullRequests`, `Access`, `Parts`, `Files`, `Boards`), their sum `Forge`, and `Admin` for onboarding; `forge/gitea` and `forge/github` are the Gitea and GitHub REST adapters; `forge/memory.go` is the in-memory one; `forge/forgetest` is the conformance suite every adapter passes.
- `internal/boardsync`: keeps labels, workflow rules and boards in step. `internal/dispatch`: `/ai` commands and the agent runs. `internal/gitops`: the engine's git (agents never get git write access or the token). `internal/onboard`, `internal/digest`: those commands. `internal/stats`: the aggregation of runs behind `harness stats` and the digest (each ticket's spend against its budget, totals by agent, model, workflow and week); budgets reach it through its `Budgets` interface, which `cmd/harness` fills with `dispatch.Service.TicketBudget`, so it never imports `dispatch`. `internal/onboardreq`: onboarding on request from an `ai-harness` issue (`/onboard dry-run|apply`); the operator's `ONBOARD_*` credentials stay in `cmd/harness` (`onboard_request.go`), which is the only place that names a platform for them. `internal/version`: the engine version.
- Imports go one way: `cmd/harness` → `dispatch`, `boardsync`, `onboard`, `onboardreq`, `digest` (→ `stats`) → `forge`, `workflow`, `project`, `agent`, `gitops`. Domain packages talk to the platform only through the `forge` role interfaces, each declaring the roles it uses (`boardsync.Forge`, `dispatch.Forge`), never through `forge/gitea` or Gitea directly; only `cmd/harness` imports an adapter (a test in `internal/forge` checks it). Adapters never import a domain package. Do not import `dispatch` or `cmd` from the leaf packages.

## Logging

`log/slog` only. The logger is created in `cmd/harness/main.go` and passed in (a `Log` or `log` field or parameter); no global logger. Log state changes and failures with structured fields (`"issue"`, `"agent"`, `"error"`), as `boardsync` and `dispatch` do. Never log tokens.

## Errors

Wrap with context where the layer adds meaning: `fmt.Errorf("list comments of #%d: %w", n, err)`. Use `forge.ErrNotFound` and friends with `errors.Is`. Errors reach the user two ways: a run's failure is written to the ticket as a comment (the "⏳ on it" reply is edited, and the ticket gets `ai/failed`), and the rest are returned to `main`, which prints `harness: <err>` to stderr and exits 1, so they show in the job log.

## Tests

- Table-driven, in the package's `_test.go`.
- Use the in-memory forge (`internal/forge/memory.go`), never a live Gitea. A change to the port's contract goes into the conformance suite (`internal/forge/forgetest`) too.
- Harness config comes from `fstest.MapFS`, not files on disk.
- Pass `slog.New(slog.NewTextHandler(io.Discard, nil))` as the logger.
- The forge conformance suite against a live platform is opt-in (`make test-forge-it`, with `FORGE_IT_URL`, `FORGE_IT_TOKEN` and `FORGE_IT_REPO` naming a scratch repository it writes to, and `FORGE_IT_KIND=github` for GitHub; on GitHub, `FORGE_IT_APP_ID` (the App's numeric App ID, not its name) and `FORGE_IT_APP_KEY_FILE` act as a GitHub App instead of a token; `FORGE_IT_RUN_SUCCESS` and `FORGE_IT_RUN_FAILURE`, the ids of a successful and a failed completed Actions run of the scratch repository, let it read real runs, and without them the run reads are skipped with a message; `FORGE_IT_FORK_PULL`, the number of an open pull request of the scratch repository from a fork, lets it check that it reads as one, and without it that check is skipped). Run it on each platform when you change an adapter or the port's contract.
- The real build of the four release targets (`internal/release`, `TestPackageBuildsTheFourTargets`) is opt-in (`HARNESS_DIST_IT=1`, or `make test-dist-it`): it cross-compiles each target and checks the archives, the checksum file and the `darwin/amd64` Mach-O header. `go test ./...` checks the packaging of the four targets with a fake `go` and builds the host target only. CI runs the opt-in test as its own step; run it when you change `release/package.sh`.
- The check runner's real sandbox (`internal/sandbox`, `cmd/harness/sandboxexec.go`) is tested opt-in (`HARNESS_SANDBOX_IT=1`, or `make test-sandbox-it`; Linux with `bwrap` and user namespaces, and the network for the allowlist checks). Run it when you change the sandbox, its policy or `harness sandbox-exec`. `go test ./...` runs the check runner through a fake `bwrap`.
- Real-CLI tests in `internal/agent` and `internal/dispatch` are opt-in (`HARNESS_CLAUDE_IT=1`, or `make test-claude-it`; needs a local Claude login). Run them when you change agent definitions, prompts whose report the engine parses, tool permissions or `harness/claude.yaml`; CI cannot.

## Checks

`make check` runs what CI runs (`fmt-check`, `vet`, `lint`, `test`, `validate`). Run `make fmt` before committing. `make test-race` is not part of CI; run it before pushing code with concurrency. `internal/makefile` tests that the Makefile matches CI, so change them together.

## Harness rules that are easy to break

- Published workflow versions are immutable (D10). Never edit `harness/workflows/<name>/v<N>.yaml`: add `v<N+1>`. `make validate` fails on a changed version.
- A retired (removed) version number is never reused. Remove a version only when no open ticket in ai-harness is pinned to it (`harness workflows` lists them), and say so in `docs/releases.md`: other repositories meet the removal when they upgrade, and `harness upgrade` refuses it while their open tickets use the version.
- A repository's `project.yaml` can name the aliases of `harness/claude.yaml` (`claude.defaults.model`, `agents.<name>.model`), and `harness upgrade` refuses a target release that lacks one. A release that removes or renames an alias of `harness/claude.yaml` says so in `docs/releases.md`, as for a retired workflow version.
- Keep the label set lean. Reuse the exclusive `status/*` labels instead of adding new ones; new labels belong to the `workflow/*` or `ai/*` scopes and need a reason.
- The engine never pushes an agent's change under `.gitea/` or `.github/` without a person's `/ai apply-ci <digest>` (D13): in an agent run it reverts the change and hands it to a human as a patch in the pull request (`internal/dispatch/handoff.go`). Keep it that way; a branch's workflows run with the repository's secrets before review. Only `/ai apply-ci` (`internal/dispatch/applyci.go`) calls `gitops.Repo.ApplyCI`, once all its checks have passed; an agent run never does, and a test (`TestAgentRunsNeverApplyCIChanges`) holds that.

## Releases

A release is cut by running the `cut` workflow (`.gitea/workflows/cut.yaml`, `release/cut.sh`) with the version: it opens the `chore(release): vX.Y.Z` pull request that bumps `Version` and renames the unreleased heading of `docs/releases.md`, as the bot. Merging it is the release: `release.yaml` tags the merge commit (`release/tag.sh`, `AI_BOT_TOKEN`), the tag runs `image.yaml`, and its `release` job, after the runner image is published, checks the tag against `Version`, writes the notes, builds four archives (linux and darwin, amd64 and arm64) and a checksum file (`make dist`, `release/package.sh`), then publishes them as a Gitea release (`publish.sh`, `AI_BOT_TOKEN`) and in the generic package `ai-bot/harness/vX.Y.Z` (`upload.sh`, `PACKAGES_TOKEN`). The logic is in the shell scripts in `release/`, tested by `internal/release` with a fake `curl`; the workflows only call them. Do not push release tags by hand.

## Docs

User-facing behaviour goes in [docs/usage.md](docs/usage.md), onboarding steps in [docs/onboarding.md](docs/onboarding.md). A change that requires action in onboarded repositories (a workflow file, a variable, a retired workflow version) adds an entry to [docs/releases.md](docs/releases.md), under the unreleased heading. Increments and decisions (D1…) are tracked in [docs/plans/gitea-harness.md](docs/plans/gitea-harness.md).
