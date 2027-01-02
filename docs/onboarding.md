# Onboarding a repository

`harness onboard` prepares a Gitea or a GitHub repository for the harness in one command, then opens one pull request. Merging that pull request switches the harness on. How to work with it afterwards is in [usage.md](usage.md). There are two ways to run it: [from ai-harness](#onboarding-from-ai-harness), with an issue and two comment commands and no token on your machine, or [by hand](#run-it) from a checkout. The manual steps below are written for Gitea; [GitHub repositories](#github-repositories) says what differs there.

## How a repository relates to ai-harness

- **From the pinned release** (`HARNESS_VERSION` in the workflow files) the repository receives the engine (the `harness` CLI), the workflow catalog, the agents and the Claude Code version they use. Each job installs that release on the repository's own runner, checks it against the checksum pinned in `HARNESS_SHA256SUMS`, and runs it. There is no runner image and no registry credential. Changing the version changes all of it at once.
- **The repository runs it on its own runners**, which `runners` in `.ai-harness/project.yaml` names (see [Runners](#runners)). The toolchain is the repository's too: its runner, its container image, or its setup commands.
- **The repository owns** `.ai-harness/project.yaml` (its checks, its runners, its settings, and `workflows.enabled`, the workflows it uses) and its code.
- **Generated files**, written by `harness onboard` into the onboarding pull request and then the repository's to edit: `.gitea/workflows/harness.yaml` and `.gitea/workflows/agents.yaml` (the two workflows that run the engine), `.gitea/workflows/harness-upgrade.yaml` (from a release after `v0.15.2`: [proposes newer releases](#upgrade-pull-requests)), `.gitea/ISSUE_TEMPLATE/<workflow>.md` (one issue template per workflow) and, from a release after `v0.20.0`, `.ai-harness/generated.sha256` ([the record of the others](#the-record-of-the-generated-files), not to be edited).
- **Secrets** connecting the two: `AI_BOT_TOKEN` and the Claude credential, `CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY` as the repository's `claude.auth` says, and, only if the release host requires sign-in, `HARNESS_DOWNLOAD_TOKEN` (see [Secrets](#secrets)). **Variables**: `HARNESS_BOT_LOGIN`, `HARNESS_ALLOWED_USERS` and, when needed, `HARNESS_PAUSED` or `HARNESS_DOWNLOAD_URL` (a mirror of the releases). The bot account is `ai-bot`.
- **Reconcile maintains** the `status/*`, `workflow/*` and `ai/*` labels, the label [`needs/you`](usage/other-workflows.md#the-label-needsyou) and the boards, so they follow the workflows the repository enables.
- **ai-harness keeps no record of the repository.** Onboarding and upgrading change the target repository only; what it runs is in its own workflow files and `.ai-harness/project.yaml`. Anyone can onboard a repository from a release of the harness without a change to `ai-harness`.
- **Workflow versions and tickets.** A ticket stays pinned to the workflow version it started with. `workflows.enabled` only sets the version given to new tickets: the latest one of the installed release, or the number you write there ([usage](usage/other-workflows.md#the-version-of-new-tickets)).
- **Onboarding** is described [below](#before-you-start); [Upgrading](#upgrading) moves a repository to a new release, and [release notes](releases.md) say what each release requires. `ai-harness` itself still runs the runner image it builds and is onboarded by hand: see [ai-harness itself](#ai-harness-itself).

## Onboarding from ai-harness

A maintainer onboards a Gitea or a GitHub repository from `ai-harness` alone: no local checkout, and no operator token on anyone's machine. The manual path below stays available.

1. **Open a request.** New issue in `ai-harness` from the *Onboard repository* template. It carries `harness/ignore`, so no board or agent touches it. Write each answer under its `###` heading and keep the headings as they are:

   | Option | Required | Meaning |
   |---|---|---|
   | `platform` | yes | `gitea` or `github` |
   | `repository` | yes | `<owner>/<repo>` |
   | `workflows` | no | Workflows to enable, comma-separated; the first is the default. Default `feature`. |
   | `check` | no | One command per line: what must pass before an agent's change is pushed. Default for Go: gofmt, `go vet ./...`, `go test ./...`. |
   | `maintainers` | no | Who may push to and merge into the default branch. |
   | `allowed-users` | no | Who may command agents. Default: the maintainers. |
   | `version` | no | The harness release the repository installs, `v0.14.1` or later. Default: the engine's version. `image-tag`, its old name, is still accepted, and the reply notes it. |
   | `claude-auth` | no | `oauth_token` (default) or `api_key`. |
   | `runs-on-agent` | no | Runner labels of the agent job, comma-separated. Default `ubuntu-latest`. |
   | `runs-on-sync` | no | Runner labels of the light jobs, comma-separated: the board sync and the decision before an agent job. Default `ubuntu-latest`. |
   | `agent-container` | no | An image the agent job runs in, with the repository's toolchain. Default: none. |
   | `setup` | no | One command per line, run in the agent job before the agents. Default: none. |

   They are the flags of `harness onboard` (`--workflows`, `--check`, …); an empty answer takes the same default. `--bot` and `--harness` are not options here. `toolchain` was removed: a request that still has it is reported as invalid, with the options to use instead. An option the template does not define is reported as invalid.
2. **Read the dry run.** Opening the request posts the report as a comment: every step of the onboarding with its status, and the steps that are `[todo]` (a missing secret, a GitHub App that is not installed) with what to do. Nothing in the target changed. After editing the request, post `/onboard dry-run` for a new report.
3. **Approve with `/onboard apply`.** A comment that starts with `/onboard apply` runs a fresh dry run on the current text of the request, then onboards the target. One reply holds the dry-run report, the apply report, the link of the onboarding pull request in the target, and the `[todo]` steps that remain. A `[todo]` step does not stop the apply. Fix it, then post `/onboard apply` again: it continues where it stopped.
4. **Merge the onboarding pull request**, then close the request. Review it as [below](#review-and-merge-the-onboarding-pull-request). Nothing is written to `ai-harness` but the replies.

Anything else gets a reply and no run: `/onboard` with another word lists the two commands, a request with a missing or invalid option (the reply lists each problem), a request for `ai-harness` itself (onboarded [by hand](#ai-harness-itself)), and a `/onboard` comment on an issue that is not a request, such as the weekly digest.

**Who may.** The owner of `ai-harness` and the users in its `HARNESS_ALLOWED_USERS` variable, for a new request and for each command, judged on the author of that event. Unlike `/ai` commands, a user with write access is not enough, because the run holds an admin token. The requester may approve their own request, and an allowed user may command a request opened by someone else. Anyone else gets a reply saying so, and nothing runs.

**Reruns.** `/onboard apply` is safe to repeat. An open onboarding pull request is reported as already open, and files already merged open none. A run that fails (a repository that does not exist, a token without admin rights) replies with the error and the steps reported before it, and the job fails. A run that was interrupted after the onboarding pull request opened is finished by the next `/onboard apply`.

### Setting it up

`.gitea/workflows/onboard.yaml` and `.gitea/ISSUE_TEMPLATE/onboard.md` are CI files, so a pull request from the engine hands them to a maintainer as a patch to apply (#126). Apply it once `harness-runner:main` has the `harness onboard-request` command (it also needs the options above, so wait for a build of `main` that has them). Then set these on `ai-harness` (Settings › Actions), which only `onboard.yaml` reads:

| Name | Kind | Value |
|---|---|---|
| `ONBOARD_GITEA_TOKEN` | secret | A maintainer's Gitea token with admin rights on the organisations of the targets (the same as `FORGE_TOKEN` of the manual path). Used on the Gitea instance that hosts `ai-harness`. |
| `ONBOARD_GITHUB_TOKEN` | secret | A maintainer's GitHub token with admin rights on the target repositories; see [below](#creating-onboard_github_token). |
| `ONBOARD_GITHUB_APP_ID` | variable | The App ID of the GitHub App that is the bot (the number, not the name). |
| `ONBOARD_GITHUB_APP_KEY` | secret | The App's private key, the whole `.pem` file; see [Tokens and secrets on GitHub](#tokens-and-secrets-on-github). |

A Gitea target needs `ONBOARD_GITEA_TOKEN`; a GitHub target needs the other three. When one is missing, the reply names it (never a value) and nothing runs. `HARNESS_ALLOWED_USERS` and `HARNESS_BOT_LOGIN` of `ai-harness` are the ones the other workflows read.

What keeps the credentials safe:

- The job runs no agent and has no `CLAUDE_CODE_OAUTH_TOKEN`. The `ONBOARD_*` values reach the target repository only; the only writes to `ai-harness`, the replies, are the bot's, with `AI_BOT_TOKEN`.
- No expression over the issue or comment text appears in a shell step: the engine reads the request through the API.
- The engine hides the values in every reply and log line. Still, never put a token in a request.
- The job runs on the Gitea runners (`ubuntu-latest`) in `harness-runner:main`, and reaches the Gitea instance and `github.com`. It reads the checksum file of the release to pin it, with the bot's token (the release host is the same instance); set the optional `HARNESS_DOWNLOAD_TOKEN` secret on `ai-harness` (`onboard.yaml` passes it to the job) if the instance does not let the bot read it.
- Gitea applies the template's label when it creates the issue, so a new request gets its dry run at once. If the instance adds the label in a later event instead, post `/onboard dry-run` once.

#### Creating `ONBOARD_GITHUB_TOKEN`

Onboarding changes the target's settings, so the token needs administration rights on a repository that, at the time of the request, may not be in the token's list yet. Two ways:

- **A classic token** (Settings › Developer settings › Personal access tokens › Tokens (classic)), with the scopes `repo` and `workflow`, and `admin:org` when the target belongs to an organisation (onboarding reads the organisation's secrets). It reaches every repository its owner administers, so set a short expiry and rotate it.
- **A fine-grained token.** A fine-grained token cannot name a repository before it exists, so before each onboarding add the target to the token's **Only select repositories** list (Settings › Developer settings › Fine-grained tokens), then post `/onboard apply`. Give it the permissions of [`FORGE_TOKEN` on GitHub](#tokens-and-secrets-on-github): read and write **Administration**, **Contents**, **Issues**, **Pull requests**, **Variables** and **Workflows**, read **Secrets**. Its resource owner is the account or organisation of the target.

Store either as the `ONBOARD_GITHUB_TOKEN` secret of `ai-harness`. The GitHub App must also be installed on the target; the dry run says so with a `[todo]` step and the install link until it is.

## The manual path

Everything below is the manual way, from a checkout with your own token. It does the same steps as the automated path, and writes nothing to your checkout.

## Before you start

- **The repository is on Gitea**, ideally in the `homelab` organisation, whose secrets all its repositories share. To bring one over from GitHub, use Gitea's *New Migration* (or `POST /repos/migrate`) as a normal, non-mirror repository, so the bot can push branches to it.
- **The bot account `ai-bot` exists**, with TOTP enrolled. This instance enforces 2FA, and Gitea treats an account without it as having no repository access (spike F5). Onboarding never creates accounts.
- **The secrets exist**, at the repository or organisation level (see [Secrets](#secrets)).
- **Your operator token** (`FORGE_TOKEN`, or `GITEA_TOKEN`) has admin rights on the repository: onboarding adds a collaborator, sets variables, and protects the default branch.
- **The runners can run the harness and build the repository.** See [Runners](#runners): they bring the toolchain, from the runner itself, from a container image, or from setup commands.

## Runners

The generated jobs run on the repository's own runners, chosen in `.ai-harness/project.yaml`:

```yaml
runners:
  agent:                                # the job that runs agents (agents.yaml)
    runs_on: [self-hosted, linux, x64]  # a label or a list of labels. Default: ubuntu-latest
    container: golang:1.27-trixie       # optional: the image the job runs in, with the toolchain
    options: --privileged               # optional, after v0.16.0: the docker options of the container
    setup:                              # optional: commands run before the agents, in order
      - go install honnef.co/go/tools/cmd/staticcheck@2025.1
    timeout: 90m                        # optional, after v0.21.0: the job's time limit. Default: 55m
  sync:                                 # the light jobs: board sync (harness.yaml), the decision before an agent job (agents.yaml)
    runs_on: ubuntu-latest
    container: ""                       # optional
```

`harness onboard` writes the section from `--runs-on-agent`, `--runs-on-sync`, `--agent-container`, `--agent-container-options` and `--setup` (repeatable), and the workflows follow it. A change to `runners` takes effect when the workflows are rendered again, with `harness upgrade`. `runners.agent.timeout` has no flag: set it in the file once the repository runs a release after `v0.21.0`, and only up to what the runner and the platform allow ([The time limit of the agents job](usage/configuration.md#the-time-limit-of-the-agents-job)). `ubuntu-latest` is a GitHub-hosted runner on GitHub, and a label of your own runners on Gitea.

**What a runner needs.** On amd64 or arm64, `sh`, `curl`, `tar`, `git`, and `sha256sum` or `shasum`. The board-sync job runs on Linux or macOS. The agent job runs on **Linux only**, and also needs `bash` (the Claude Code installer runs in it), the repository's toolchain, and the sandbox's prerequisites: `bwrap` (the `bubblewrap` package) and user namespaces that `bwrap` may create ([The sandbox](usage/security.md#the-sandbox), and [below](#the-sandbox-on-the-agent-runner)). When `container` is set, the image needs the same tools, and the runner must be able to run containers. The first step of each job, *Install the harness*, downloads the release for the runner's system and architecture, checks it, and puts `harness` on the path. The Claude Code version the release pins is installed by the engine, in the agent job, only when an agent is about to run: most events start none, and the download is large (from 20 seconds to a few minutes). An install of the harness is kept in the runner's tool cache, so a runner that keeps its cache downloads a release once.

**Give `runners.sync` a light runner of its own.** From a release after `v0.21.0`, each event of `agents.yaml` first runs a short decision job, `plan`, on `runners.sync`, and takes an agent runner only when work is due; the issue events of one ticket are merged, with at most one run in progress and one waiting ([The decision before an agent job](usage/configuration.md#the-decision-before-an-agent-job)). This means one more job on `runners.sync` per event, besides the board sync. It needs what the board-sync job needs: no `bwrap`, no toolchain and no Claude credential, on Linux or macOS. Two conditions:

- The gain needs `runners.sync` to name other runners than `runners.agent`: with the same runners, the decisions take the agents' slots.
- Agents no longer start while no `runners.sync` runner is available, since every event waits for its decision.

**The toolchain** comes from one of three places:

- the runner itself, as with a self-hosted runner that already has Go;
- `agent-container`, an image with the toolchain, such as `golang:1.27-trixie`;
- `setup`, commands that install what is missing. They run in one step before the checkout, so they cannot read the repository. They run in every agent job, also one that starts no agent.

**`setup` in a container on a self-hosted GitHub runner.** GitHub mounts the same `$HOME` (`/github/home`) into every container job of the runner, while the rest of the container is new each time. An installer that keeps its state in `$HOME` and links its command elsewhere then works in the first job only: in the next one it reports the tool as already installed and does not link it again, and the checks fail with "command not found". Install outside `$HOME`, for example `UV_TOOL_DIR=/opt/uv-tools UV_TOOL_BIN_DIR=/usr/local/bin uv tool install yamllint==1.38.0`, and test the commands on two containers that share a home folder, not on one fresh container.

For a repository with a `go.mod` and no `--agent-container`, the dry run notes that the agent runner must have Go, or that `--agent-container` should be set.

**Isolation.** The engine runs agent Bash and the repository's checks in its sandbox: without the credentials, with the network limited to an allowlist (`sandbox.allow_domains`) and with writes limited to the checkout ([The sandbox](usage/security.md#the-sandbox)). The job's own steps (the install, the checkout, `setup`) run outside it, with the runner's access, and so does the engine itself. On a runner with no container, a sandboxed command can still read the runner's files that are not hidden. Use ephemeral runners (a fresh machine or container per job), or set `container`, and do not run the agent job on a machine that holds other secrets.

### The sandbox on the agent runner

The probe at the start of each agent job checks that `bwrap` can start; when it cannot, the run fails with `ai/failed` and a comment that names the cause and the fix, and no agent runs. What each kind of runner needs:

| Agent runner | What to do |
|---|---|
| GitHub-hosted Ubuntu (`ubuntu-latest`, the default on GitHub), no container | Nothing: `harness onboard` and `harness upgrade` render an *Install the sandbox* step that installs `bubblewrap` with `apt-get` and changes no kernel setting. |
| GitHub-hosted Ubuntu with `runners.agent.container` | `harness onboard` and `harness upgrade` run the container with `--security-opt seccomp=unconfined --security-opt apparmor=unconfined --security-opt systempaths=unconfined` (the `unconfined:` line of `internal/sandbox/container-options` in ai-harness), which lets `bwrap` start without `--privileged`. The setup runs inside the container, so **add the `bubblewrap` install to `runners.agent.setup`** for the image, for example `apt-get update && apt-get install -y bubblewrap` on a Debian-based image such as `golang:1.27-trixie` (it runs as root there). |
| Self-hosted runner, no container | Install `bubblewrap` on the machine, or in `runners.agent.setup`. Allow unprivileged user namespaces: on Ubuntu 24.04 and later, `kernel.apparmor_restrict_unprivileged_userns=0` or an AppArmor profile for `/usr/bin/bwrap`; elsewhere, a `user.max_user_namespaces` above 0. |
| Self-hosted runner with a job container | `bubblewrap` in the image or in `runners.agent.setup`. The container must be allowed to create user namespaces: the three `unconfined` options above on a host that allows them, or `--privileged` in a VM with Ubuntu's `restrict_userns` (Colima's default VM, a Kata VM), where the three options get `bwrap` its namespaces but not loopback. Write them in `runners.agent.options`, for example `options: --privileged`, from a release after `v0.16.0`: the templates choose none for a self-hosted runner. On Gitea, an act_runner drops them unless its config has `container.privileged: true`. |
| macOS or Windows | Not supported for the agent job: move `runners.agent.runs_on` to a Linux runner. The board-sync job may stay on macOS. |

The options are kept in one file, `internal/sandbox/container-options` of ai-harness: the onboarding templates render it, ai-harness's own `agents.yaml` copies its `privileged:` line, and `make in-image` reads it.

## Getting the binary

Every release publishes the `harness` binary with its catalog, for four targets: linux/amd64, linux/arm64, darwin/amd64 and darwin/arm64 (`os` is `linux` or `darwin`, `arch` is `amd64` or `arm64`). Each target is one archive, `harness_vX.Y.Z_<os>_<arch>.tar.gz`, next to a checksum file, `harness_vX.Y.Z_checksums.txt`, and `install.sh`. The same six files are in two places, at fixed URLs. While the instance requires sign-in (`REQUIRE_SIGNIN_VIEW`), both take a token in the `Authorization` header (`FORGE_TOKEN`, any token that can read the repository; the package registry reads packages of `ai-bot`, which an authenticated user can read):

| Where | URL |
|---|---|
| The release page | `$FORGE_URL/homelab/ai-harness/releases/download/vX.Y.Z/<file>` (the page itself: `…/releases/tag/vX.Y.Z`, the newest: `…/releases/latest`) |
| The package registry | `$FORGE_URL/api/packages/ai-bot/generic/harness/vX.Y.Z/<file>` |

**With `install.sh`.** One command installs a release on a Linux or macOS machine, a runner or a laptop:

```
curl -fsSLO https://git.cbx95.kitesize.fr/homelab/ai-harness/releases/download/vX.Y.Z/install.sh
sh install.sh vX.Y.Z
```

It picks the archive for the machine, downloads it with the checksum file, checks the archive against it, and unpacks it into `~/.local/share/ai-harness/vX.Y.Z/` (`--prefix DIR` changes the `~/.local/share`; in a job the default is `$RUNNER_TOOL_CACHE`). Then it prints two lines for your shell profile: `PATH` with `bin/` added, and `HARNESS_HOME`. It fails, names the file and installs nothing when a download or a check fails. An install already there is reused, so a second run downloads nothing. `--claude` also installs the Claude Code version the release pins (`harness claude-version` prints it).

The script downloads without a token once the instance serves anonymous readers. Before that, set `HARNESS_DOWNLOAD_TOKEN` to a read-only token: the script sends it as `Authorization: token <value>` on the downloads of the release (the checksum file and the archive), and nowhere else. It reaches `curl` through its standard input, so it is on no command line, and it is never printed. To fetch `install.sh` itself, send the same header: `curl -fsSL -H "Authorization: token $HARNESS_DOWNLOAD_TOKEN" -O …/install.sh` (the generated workflows do it for you). For a mirror, set `HARNESS_DOWNLOAD_URL` to its base URL, which keeps the layout `<base>/vX.Y.Z/<file>`. To guard against a host that serves a changed release, set `HARNESS_SHA256SUMS` to the SHA-256 of the release's checksum file: the script refuses a file that differs (the generated workflows set it).

**By hand.**

```
export FORGE_URL=https://git.cbx95.kitesize.fr FORGE_TOKEN=<token>
v=vX.Y.Z; os=linux; arch=amd64
mkdir harness-$v && cd harness-$v
for f in harness_${v}_${os}_${arch}.tar.gz harness_${v}_checksums.txt; do
  curl -fL -H "Authorization: token $FORGE_TOKEN" -O "$FORGE_URL/homelab/ai-harness/releases/download/$v/$f"
done
# or, from the package registry:
#   curl -fL -H "Authorization: token $FORGE_TOKEN" -O "$FORGE_URL/api/packages/ai-bot/generic/harness/$v/$f"
```

**Verify the checksum** before you run anything. The checksum file lists the four archives and `install.sh`, and you downloaded one archive, so ignore the others:

```
sha256sum --ignore-missing -c harness_${v}_checksums.txt                       # Linux
grep " harness_${v}_${os}_${arch}.tar.gz\$" harness_${v}_checksums.txt | shasum -a 256 -c   # macOS
```

It prints `OK` for your archive. Then unpack it:

```
tar -xzf harness_${v}_${os}_${arch}.tar.gz
cd harness_${v}_${os}_${arch}
bin/harness version          # prints vX.Y.Z
```

**On macOS**, the binary is not signed or notarised, and the system quarantines what a browser downloaded. `curl` does not set the quarantine flag, but a download through a browser does, and Gatekeeper then refuses to run the binary. Clear it with:

```
xattr -d com.apple.quarantine bin/harness
```

Run `bin/harness` from the archive's top directory: it reads the `harness/` catalog next to it. **The binary uses the catalog that `--harness`, `$HARNESS_HOME` or `./harness` points to**, so a `$HARNESS_HOME` left set to an older checkout pairs the new binary with an old catalog: unset it (`unset HARNESS_HOME`) before you run the archive.

## Run it

With the binary of the release you want (see [Getting the binary](#getting-the-binary)), from the archive's top directory:

```
export FORGE_URL=https://git.cbx95.kitesize.fr FORGE_TOKEN=<operator token>
bin/harness onboard --dry-run owner/repo       # see what would change
bin/harness onboard owner/repo
```

From an `ai-harness` checkout, run the same commands with `go run ./cmd/harness` in place of `bin/harness`:

```
go run ./cmd/harness onboard --dry-run owner/repo
go run ./cmd/harness onboard owner/repo
```

Useful flags:

| Flag | Default | Meaning |
|---|---|---|
| `--check <cmd>` (repeatable) | Go: gofmt, `go vet ./...`, `go test ./...` | What must pass before an agent's change is pushed, in order. Set it to what the repository's own CI runs (build tags, test flags). |
| `--workflows feature,bug` | `feature` | Workflows to enable; the first is the default. Each is written as `latest`, so new tickets follow its newest version (a release up to `v0.15.1` reads only numbers, and gets the newest number). `bug` reproduces bugs with a failing test before fixing them, so it needs a repository with tests; its latest version, `bug@2`, also lets the engine move a bug from Confirm to Fix by itself under `autonomy: auto` ([usage](usage/involvement-level.md#involvement-level)). |
| `--version vX.Y.Z` | the engine's `harness version` | The harness release the repository installs. It must be a release of `v0.14.1` or later: the generated workflows need its engine, which installs the Claude Code CLI when an agent is due. `--image-tag` is the old name, still accepted, with a deprecation note. |
| `--runs-on-agent a,b` | `ubuntu-latest` | Runner labels of the agent job (`runners.agent.runs_on`). |
| `--runs-on-sync a,b` | `ubuntu-latest` | Runner labels of the light jobs: the board sync and the decision before an agent job (`runners.sync.runs_on`). |
| `--agent-container <image>` | none | The image the agent job runs in, with the repository's toolchain (`runners.agent.container`). |
| `--agent-container-options <options>` | none | The docker options of that container (`runners.agent.options`), such as `--privileged` ([when it is needed](#the-sandbox-on-the-agent-runner)). The `/onboard` form has no field for it. |
| `--setup <cmd>` (repeatable) | none | A command the agent job runs before the agents (`runners.agent.setup`). |
| `--maintainers a,b` | the owner (you, for an organisation) | Who may push to and merge into the default branch. |
| `--allowed-users a,b` | the maintainers | Who may command agents (`HARNESS_ALLOWED_USERS`). |
| `--claude-auth oauth_token\|api_key` | `oauth_token` | The Claude credential agents run with. It is written as `claude.auth` in `project.yaml` and decides the secret: `CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY` (see [Secrets](#secrets)). |

`--toolchain` and `--registry-user` were removed with the runner image. Passing either fails with a pointer to the [release notes](releases.md).

Running it again is safe: each step reports `[ok]` when already in place.

## What it does

| Step | Effect |
|---|---|
| bot access | `ai-bot` becomes a **write** collaborator |
| release checksum | reads `harness_<version>_checksums.txt` from the release host and pins its SHA-256 in the workflows (`HARNESS_SHA256SUMS`), so a host that serves a changed release is caught. It fails, naming the URL, when the file cannot be read. It uses `HARNESS_DOWNLOAD_TOKEN` from your environment if set, else `FORGE_TOKEN` when the release host is the forge's host. A dry run does it too |
| secrets | checks `AI_BOT_TOKEN` and the Claude secret of `--claude-auth` (`CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY`) at the repository or organisation level, and reports what is missing (`[todo]`); it cannot create tokens. `HARNESS_DOWNLOAD_TOKEN` is optional: reported as set, or as not set with a note, never as a `[todo]` |
| variables | `HARNESS_BOT_LOGIN`, `HARNESS_ALLOWED_USERS` on the repository (`HARNESS_PAUSED`, the kill switch, is set only when needed) |
| branch protection | if the default branch has no rule: push and merge by the maintainers only (an existing rule is left alone) |
| labels and boards | the `status/*`, `workflow/*` and `ai/*` labels, `needs/you`, and one board per workflow |
| onboarding pull request | branch `harness/onboarding` with `.gitea/workflows/harness.yaml`, `.gitea/workflows/agents.yaml`, `.gitea/workflows/harness-upgrade.yaml`, `.ai-harness/project.yaml` (with `claude` and `runners`), `.gitea/ISSUE_TEMPLATE/<workflow>.md` and `.ai-harness/generated.sha256` |

It exits with an error while a step is `[todo]`, so you can't miss one.

## Secrets

Both are best set once on the organisation (Settings › Actions › Secrets), where every repository in it sees them:

- **The Claude credential**, one of two, as `--claude-auth` says (the repository's `claude.auth`). Set only the one the repository uses:
  - `oauth_token` (the default): **`CLAUDE_CODE_OAUTH_TOKEN`**, the output of `claude setup-token`, on one line (108 characters, starting with `sk-ant-oat01-`). The agents use that subscription.
  - `api_key`: **`ANTHROPIC_API_KEY`**, an Anthropic API key from the Console, on one line (starting with `sk-ant-api03-`). The agents bill that account.

  The job passes only the chosen one to Claude. A secret of the other kind, left over from before, is not read.

  A run that fails with "the `<VAR>` variable is empty in this job" has two possible causes, to check in this order: the workflow file does not pass the secret to the job (its `env:` lacks `<VAR>: ${{ secrets.<VAR> }}`), or the secret does not reach the repository (it is not set on the repository or its organisation; a user-level secret does not reach organisation repositories).
- **`AI_BOT_TOKEN`**: a token of `ai-bot` with the scopes `write:repository, write:issue, read:user`. (`read:package` is no longer needed by an onboarded repository, which pulls no image; `ai-harness` itself still pulls its own.) To mint it in the Gitea pod and store it on the organisation without printing it, set `TEA_LOGIN` to your `tea` login name (`tea login list`) and run:

  ```
  T=$(kubectl -n gitea exec deploy/gitea -c gitea -- gitea admin user generate-access-token \
        --username ai-bot --token-name "homelab-actions-$(date +%s)-$RANDOM" \
        --scopes write:repository,write:issue,read:user --raw | tr -d '\r\n')
  echo "token length: ${#T}"
  [ ${#T} -eq 40 ] && printf '{"data":"%s"}' "$T" | tea api --login "$TEA_LOGIN" -X PUT orgs/homelab/actions/secrets/AI_BOT_TOKEN -d @- && echo stored
  unset T
  ```

  - The token name must be unique, even across retries a few seconds apart, hence the epoch seconds and a random suffix.
  - `token length: 40` means the token was minted; no `stored` after it means the `tea` call failed (check `TEA_LOGIN`).
  - The length check stores the secret only if a real token came back, never an empty one.
  - A token minted by an attempt that failed afterwards stays valid but unused. Revoke it from `ai-bot`'s Settings › Applications.
- **`HARNESS_DOWNLOAD_TOKEN`** (optional): a read-only token of the release host. Set it only while the host requires sign-in: once the instance serves anonymous readers, `install.sh` downloads with no credential and you can delete the secret. The install step sends it as `Authorization: token <value>` on the downloads of the release, and the step is the only one that sees it: not `harness dispatch`, not the agents. Any account that can read `ai-harness` will do, and it needs no more than the scope `read:repository`. To mint one in Gitea: sign in as that account, **Settings › Applications › Generate New Token**, name it `ai-harness-download`, choose the scope `read:repository` only, and copy it once. Then store it as the secret, on the repository or the organisation:

  ```
  printf 'token: '; read -rs T; echo
  printf '{"data":"%s"}' "$T" | tea api --login "$TEA_LOGIN" -X PUT orgs/<org>/actions/secrets/HARNESS_DOWNLOAD_TOKEN -d @- && echo stored
  unset T
  ```

  (or paste it in Settings › Actions › Secrets). On GitHub: `gh secret set HARNESS_DOWNLOAD_TOKEN --repo owner/repo`. To get the release from a mirror instead, set the variable `HARNESS_DOWNLOAD_URL`.

## Review and merge the onboarding pull request

Check two things in it:

- **the checks** in `.ai-harness/project.yaml`: they gate every agent change, so they must pass on the default branch today and match what the repository's own CI expects. A check that compares with the target branch, as CI compares with the pull request's base, reads `HARNESS_BASE`, which the engine sets to `origin/<the branch the run's pull request targets>` (a part's parent branch included), with a fallback for runs outside the engine ([usage](usage/limits-and-cost.md#the-turn-limit-and-retries)):

  ```yaml
  checks:
    - make test
    - go run ./cmd/harness validate --harness harness --base "${HARNESS_BASE:-origin/main}"
  ```

- **the runners and the version**: `runners` in `project.yaml` (where the jobs run, and the toolchain they have) and `HARNESS_VERSION` in the two workflows (the harness release the repository installs). The runners are the repository's own, so check that they meet the [requirements](#runners) and read the isolation warning there.

These settings of `project.yaml` are optional, and onboarding does not write them. Add them before or after the merge:

- `delegation: off` turns off the implementer's `harness-scout` subagent, the only delegation the harness offers; it is off for every other agent already ([usage](usage/configuration.md#delegation)).
- `questions` says whether the refiner, the architect and the implementer ask their questions (`ask`, the default) or decide open points on their own and record them (`decide`) ([usage](usage/involvement-level.md#ask-or-decide)). The engine of the release that adds it, or a later one, must run every job that reads the file, the runner image included: an older engine refuses the key ("field questions not found").
- `refinement.questions` says the same for the refiner alone. When both keys are set, they must hold the same value.
- `autonomy` is the repository's involvement level: `guided` (the agents ask), `standard` (the default: they follow `questions` and `refinement.questions`) or `auto` (they decide). `guided` with a `decide` question key, and `auto` with an `ask` one, are refused. A ticket can set its own level with `--autonomy` on `/ai refine`, `/ai approve` or `/ai start` ([usage](usage/involvement-level.md#involvement-level)). Set it only once every engine that reads the file runs the release that adds it, the runner image included: an older engine refuses the key ("field autonomy not found").
- `refinement.challenge` says whether a challenger reviews each refined ticket in the same job (`off`, the default; `risky`, only a ticket whose design verdict is `required` or that has a proposed split; or `on`, every ticket) ([usage](usage/tickets.md#the-challenger)).
- `ci_workflows` lists the `name:` of each CI workflow, so that the end of CI starts a reconcile at once. Set it after you merge the onboarding pull request, from a release after `v0.24.0`: add the names to `project.yaml`, then run `harness upgrade` at the installed version, which writes the trigger ([steps 2 to 4](#reconcile-when-ci-ends)). Without it, what waits for CI keeps a delay of up to 15 minutes.
- `claude.models` adds model aliases, or replaces `harness/claude.yaml`'s, for this repository only ([usage](usage/configuration.md#claude-settings-per-repository)).
- `claude.defaults` replaces `harness/claude.yaml`'s `model`, `effort`, `max_turns`, `timeout` and `subagent_max_turns` defaults, below every agent definition.
- `agents.<name>` changes one agent: its `model`, `effort`, `max_turns`, `timeout` and `subagent_max_turns`, over its definition, and `tools.allow` and `tools.deny`, added to its rules. Agents with Bash get general Bash, in the job's sandbox, so a repository lists no tools for its language; a `Bash(…)` allow rule is accepted but adds nothing, and a deny rule (`Bash(rm:*)`) still refuses that command, inside a compound call too. The engine denies `git commit`, `git push`, `curl`, `wget`, `WebFetch`, `WebSearch`, `ScheduleWakeup` and `CronCreate` to every agent run and its subagents: the engine commits and pushes, and a pending wakeup would keep the job waiting after the agent's report. A `tools.allow` that names one of them is accepted, but it stays denied.
- `.ai-harness/guidelines/<agent>.md`, a file beside `project.yaml` and not a key of it, gives one agent the repository's own guidelines, after the harness's prompt. A wrong entry on the default branch stops every agent job, so run `harness validate` before you merge a change to it ([usage](usage/configuration.md#repository-guidelines-per-agent)).

Then merge. Workflows triggered by issues run from the default branch only, so the harness starts working at the merge. A repository that has `.github/workflows` stops running them on Gitea once `.gitea/workflows` exists.

**First ticket:** open an issue with the *feature* template. The refiner starts on its own: answer its questions if it has any, comment `/ai approve` on the refined ticket, then `/ai start` to have it implemented. Do not set a `status/*` label by hand: the harness reverts it ([usage](usage/commands.md#comment-commands)). An issue that is not a ticket needs the `harness/ignore` label when you create it.

## Upgrading

The repository installs the release pinned in its workflow files (`HARNESS_VERSION`, with `HARNESS_SHA256SUMS`). An upgrade is one pull request that moves the pin.

### Upgrade pull requests

From a release after `v0.15.2`, the repository looks for a newer release by itself. Every half hour (once a day up to `v0.20.0`), or when you run it by hand (Actions → `harness-upgrade`), a job on the `runners.sync` runner compares the installed release with the newest one, and the bot opens the upgrade's pull request. Nothing is merged for you, unless you [let the bot merge](#let-the-bot-merge):

- **Merge it** to upgrade, after reading the release notes it links. Its description lists the `optional` ones of the releases it brings, which the repository works without; when they cannot be read, it says so and why.
- **Close it** to decline that release. It is not proposed again; the next release is. `harness upgrade` by hand still opens it.
- **Leave it open** to decide later. When a newer release comes out, its pull request replaces this one, which the bot closes with a comment; the branch stays, with what you pushed to it.
- **Push to it** to change it, for example to restore a hand edit. The bot then leaves the branch as it is, even when it goes stale: resolving a conflict is yours.
- **Set `upgrades: off`** in `.ai-harness/project.yaml` to stop the proposals and stay on the installed release. The job then ends without looking. It takes effect once on the default branch.

**A stale proposal is made again.** When the open pull request conflicts with the default branch, or no longer holds what the release renders (you changed `runners` in `project.yaml`, for example), the next run closes it with a comment that says why, deletes its branch and opens a new one from the default branch. That does not decline the release; closing the new one does. The job log says what the run did, or why it left the pull request as it is. The bot replaces only a pull request it opened, whose head is still the commit it made: the description records that commit in a hidden comment. A proposal with no such record, from an earlier release, is left alone too. The same holds for the branch of a pull request the bot has closed: when it holds a commit you pushed, the bot neither deletes it nor proposes that release again until you delete the branch, and the job log says so. A conflict counts only when a merge of the files confirms it: while the platform is still checking, the run waits for the next one.

To know before you leave it on:

- The job installs the new release and runs its `harness upgrade` with the bot's token, before you have reviewed anything: the files are rendered from the templates of that release. Its archive is checked against its checksum file, which comes from the same host. No agent runs, and the job has no Claude credential.
- On GitHub, the App needs the **Workflows** permission, as for `/ai apply-ci`. Without it the upgrade is refused.
- A refused upgrade opens no pull request. The bot opens one issue per cause instead, and the job succeeds: an open ticket on a workflow version the release drops, a model alias that is gone, another setting of `project.yaml` the release refuses, or a bot that may not change the workflow files. The issue says what to do and carries `harness/ignore`, so no agent picks it up. Later runs keep it up to date. Close it once the cause is gone: the bot does not, and it opens a new one if you close it while the cause remains. The job still fails on any other error, or when it cannot write the issue. By hand, a refused `harness upgrade` fails and opens no issue.
- With `HARNESS_DOWNLOAD_URL`, the mirror's URL must end in `/download`, and the page beside it, `/latest`, must redirect to `/tag/<newest release>`, as on Gitea and GitHub. Otherwise the job fails; set `upgrades: off`.
- The job runs about 1,440 times a month, whatever `upgrades` says. Most runs end in seconds, but on a private GitHub repository with GitHub-hosted runners each one is billed at least one minute: a self-hosted runner in `runners.sync` avoids that.
- GitHub stops scheduled workflows in a public repository after 60 days without activity.

A repository onboarded before gets the job with one last upgrade by hand.

### Let the bot merge

From a release after `v0.20.0`, `upgrades: auto` in `.ai-harness/project.yaml` lets the bot merge its own upgrade pull request. The default stays `propose`. Set `auto` only once the repository runs such a release: an older one refuses the value, and its jobs fail.

Each run of `harness-upgrade` looks at the open pull request, one opened under `propose` too, and merges it when all of this holds:

- **It is the bot's own upgrade**: opened by the bot from `harness/upgrade-<tag>` of the repository into the default branch, its head one commit that holds exactly what the release renders. A commit you push to it keeps it open, and so does turning it into a draft.
- **No release it brings asks for a person**: none has a `required` note, or a note with no readable action level, and the notes can be read.
- **CI succeeded on its head**: the latest run of every Actions workflow, the engine's `agents.yaml` and `harness.yaml` left out, ended as `success` or `skipped`, with at least one `success` from a workflow that the harness did not generate. A repository with no CI on pull requests is never merged automatically, and statuses of external systems do not count.
- **No generated file was edited by hand** on the default branch, as [the record](#the-record-of-the-generated-files) tells. With no record yet, merge one upgrade by hand: it creates the record.

Otherwise the pull request stays open, and the bot says why in a comment, once for each reason and head. What passes by itself (CI still running, a conflict check that has not finished, a push during the run) is only in the job log, and the next run looks again. The log of every run ends with an `Outcome:` line, or with a `Blocked` line that names the issue. To prevent a merge, close the pull request, which declines the release, push a commit to it, or set `upgrades: propose`.

**A minimum age.** To let a release prove itself elsewhere first, set how long it must have been published before the bot takes it:

```yaml
upgrades: auto
upgrades_min_age: 6h   # a duration such as 90m or 48h; 0, the default, does not wait
```

- The bot then proposes and merges the newest release that has reached that age. When releases come out more often than that, the repository still moves, some releases behind. The job log names the newer releases that are still too young.
- The age counts from the publication of the release on the release host. The job reads it from the host's list of releases: the API of Gitea (`/api/v1/repos/<owner>/<repo>/releases`) or of GitHub. When the host, or the mirror in `HARNESS_DOWNLOAD_URL`, gives no list or no publication dates, the job fails, says why, and proposes and merges nothing.
- A proposal to a younger release, opened before you set the age, waits until that release is old enough; nothing else is proposed meanwhile. Close it to decline that release and take an older one now. If that release is withdrawn from the host, close its proposal yourself: until then, or until a still newer release is old enough, it holds back the older ones.
- It has no effect under `propose`. As for `auto`, set it only once the repository runs a release after `v0.20.0`: an older one refuses the key, and its jobs fail.

**What you give up.** The new release reaches the repository, and runs with its secrets, before any person there has reviewed it. And a bot that may merge can, through its token, merge any pull request: the engine merges only its own upgrade, but the protection no longer stops whoever holds the token. To undo an upgrade, revert its pull request.

**What to allow.** `harness onboard` protects a default branch that has no rule, for the maintainers only. Neither it nor `harness upgrade` changes an existing rule or gives the bot the right to merge. Give the bot the right to merge yourself, and nothing more:

- **Gitea**: Settings › Branches, the rule of the default branch: add `ai-bot` to the **merge** whitelist only, not to the push whitelist. If the rule asks for approvals, the bot's pull request needs them too.
- **GitHub**: Settings › Rules › Rulesets, the ruleset of the default branch: add the App to the **bypass list**, with **For pull requests only**. A bypass skips every rule of that ruleset, for any pull request merged with the App's token: keep required checks in a second ruleset, without a bypass.
- **On both, the bot must be able to read Actions runs**: on GitHub, the App's **Actions** read permission. Without it nothing is merged, and the comment names the permission.

When a setting or a missing right refuses the merge, the pull request stays open with the reason, and the bot opens one issue, labelled `harness/ignore`, that gives the platform's message and what to change.

### By hand

`harness upgrade` opens the same pull request:

```
harness upgrade [--version vX.Y.Z] [--latest-workflows] [--bot ai-bot] [--dry-run] <owner>/<repo>
```

**Repositories onboarded before install mode** (those whose workflows run in the `harness-runner` image, up to `v0.13.0`) are moved to install mode by the same command, and keep running on the same machines. When `project.yaml` has no `runners`, the upgrade reads the old `agents.yaml` and `harness.yaml` and writes into `project.yaml`, without regenerating it (its comments and other settings stay):

- `runners.agent.runs_on` and `runners.sync.runs_on`: the `runs-on` labels of the `dispatch` and `board-sync` jobs, exactly as they were (a label or a list).
- For the `go` image: `runners.agent.container: golang:1.27-trixie`, the public image the runner image took its Go toolchain from, and one `runners.agent.setup` command that downloads the golangci-lint release (`v2.15.0`, the version the image carried) and installs it. The `base` image gets no container and no setup.
- `claude.auth: oauth_token` when the file does not set it, which is the credential the old workflows already read (`CLAUDE_CODE_OAUTH_TOKEN`).

The report, also with `--dry-run`, and the pull request list each moved setting under *Moved from the runner image to install mode*. If `project.yaml` already has `runners`, they win and the old labels are not applied; the report says so. In the pull request, review:

- **The labels.** They are the old ones, so the jobs land on the same machines. The runner must now provide `sh`, `curl`, `tar`, `git` and `sha256sum` (or `shasum`) itself, since the image no longer does ([Runners](#runners)); the board-sync job has no container any more.
- **The Go container and the setup** (go repositories): the toolchain is the public `golang` image, not the runner image, so a `go` directive newer than its Go, or a check that needs a tool the image lacks (the image has `git`, `curl`, `tar`, `make`, `sha256sum` and `gcc`), fails on the next run. Add what is missing to `runners.agent.setup`. A repository on the `base` image has no container: its runner must have what the checks need.
- **The Claude secret.** `CLAUDE_CODE_OAUTH_TOKEN` for `oauth_token`. A GitHub repository no longer needs `HARNESS_REGISTRY_TOKEN`.
- **Hand edits** in the two workflows, which the re-render overwrites.

Moving back is a revert of the pull request. Merge it only after the target release is published: the workflows download it.

**To change where the jobs run**, edit `runners` in `.ai-harness/project.yaml` (see [Runners](#runners)) and run `harness upgrade` at the version the repository already has: the upgrade compares the files it renders with the repository's, not the versions, so it opens a pull request with the new `runs-on` (or container, or setup) when they differ, and says the repository is up to date when they do not.

Run the binary of the target release: the files are rendered from the templates and the workflow catalog of the binary that runs. Point `--harness` at the target release's whole harness directory (workflows, `claude.yaml`, agents and prompts): the upgrade stops, naming the key, when a model the repository's `project.yaml` names (`claude.defaults.model`, `agents.<name>.model`) is not an alias of that release nor a model id. It uses your `FORGE_TOKEN`, as `harness onboard` does, and changes nothing but one branch, `harness/upgrade-<tag>`, and its pull request. It re-renders `harness.yaml`, `agents.yaml` and the issue template of each enabled workflow from the target release and from the repository's `runners`, and **overwrites hand edits in them**: the pull request says so, and you restore what you need before merging. It reads the release's checksum file to pin it in the workflows, as onboarding does.

- `--version` is the target release, by default the engine's own version (`--image-tag`, its old name, still works with a deprecation note). It refuses a release before `v0.14.1`, which the generated workflows do not work with, and one older than the repository's current release.
- `--toolchain` was removed; the toolchain is the repository's own ([Runners](#runners)).
- **Workflow versions.** A workflow set to `latest` in `workflows.enabled` gets the newest version of the target release, and the pull request says which. A number is a pin, and the upgrade keeps it, with one exception: up to `v0.15.1`, `harness onboard` wrote the numbers itself, so the first upgrade from such a release to a later one changes each of them to `latest`, and nothing else in that section. To keep a version, write its number back in the pull request.
- `--latest-workflows` changes every number in `workflows.enabled` to `latest`, pins included. It needs a target release after `v0.15.1`.
- **Container options.** Options added by hand to the agent job's `container:` move to `runners.agent.options` of `project.yaml` on the first upgrade to a release after `v0.16.0`, in the same pull request, and later upgrades keep them. An upgrade that cannot keep them stops and says why.
- `--dry-run` reports the files that would change and the workflows that would move to `latest`, and writes nothing.
- **Pinned versions.** Before it writes anything, also with `--dry-run`, it reads the repository's open tickets and checks that each `workflow/<name>@<version>` they are pinned to is in the target release's catalog. A version missing from it would leave the ticket stuck: the engine no longer knows its workflow, and the next reconcile only notes that the version "does not exist in the harness catalog". When one is missing, the upgrade stops, commits nothing and lists each ticket as `<owner>/<repo>#<n> (workflow/<name>@<version>)`. Finish or close those tickets, or move each with `/ai migrate <workflow>@<version>` to a version both releases have, then run it again. It stops too when the open tickets cannot be read. The catalog checked is the binary's own, so when `--version` names another release the step says so: run the binary of the target release. A repository already up to date is not checked, since nothing changes.

**Getting the binary of the target release.** Download, verify and unpack the archive of the target release as [Getting the binary](#getting-the-binary) says, then run, from the archive's top directory:

```
export FORGE_URL=... FORGE_TOKEN=...
bin/harness upgrade --dry-run <owner>/<repo>
```

It upgrades one repository per run: `ai-harness` keeps no list of the repositories that use it, so `--all` and `--registry` were removed ([release notes](releases.md)).

A rerun with the same target opens no second pull request: it reports the open one, and by hand never makes a stale one again (close it and rerun). A branch left by a failed run or a closed pull request is deleted and made again from the default branch (by hand, also when someone pushed to it; the repository's own job keeps such a branch). A repository that is already up to date gets no pull request. A repository that pins a workflow version the target release retired fails validation: set it to `latest`, or to a version the release has, or run the upgrade with `--latest-workflows`. To do the same by hand, on a repository already in install mode:

1. **Pick the target release** (`vX.Y.Z`): a tag of `ai-harness` with a release page. [Release notes](releases.md) lists them. Make sure no open ticket is pinned to a workflow version the target removes: the release notes say which versions a release removes, and `harness upgrade --dry-run` checks it.
2. **Change `HARNESS_VERSION` and `HARNESS_SHA256SUMS`** in `.gitea/workflows/harness.yaml`, `.gitea/workflows/agents.yaml` and, when there is one, `.gitea/workflows/harness-upgrade.yaml` of the repository: the version, and the SHA-256 of `harness_vX.Y.Z_checksums.txt` (`curl -fsSL <release URL>/vX.Y.Z/harness_vX.Y.Z_checksums.txt | sha256sum`). Or delete these files and run `harness onboard --version vX.Y.Z` again for a new onboarding pull request.
3. **Apply the [release notes](releases.md)** of every release between the current version and the target, and, if you run a build made after the last tag, the pending release notes, one file per change in `docs/releases.d/` of `ai-harness` (and any entry left under the unreleased heading). Do this in the same pull request as the version change.
4. **Check `workflows.enabled`** in `.ai-harness/project.yaml`. New workflow versions arrive with the release, and a workflow set to `latest` follows them; raise a number by hand, or replace it with `latest` (from a release after `v0.15.1`). Either only changes what new tickets get, and tickets already open stay pinned to theirs. A release may remove a version (its release note says so): before you move to it, finish or `/ai migrate` the open tickets pinned to that version. To add a workflow, such as `bug`, add it to `workflows.enabled` and add its issue template, `.gitea/ISSUE_TEMPLATE/bug.md`; the next reconcile creates its labels and board.

A change to `runners` in `project.yaml` takes effect only when the workflows are rendered again: edit `runners`, then run `harness upgrade`, which keeps the version when it is already the target.

Changing the generated files by hand leaves [their record](#the-record-of-the-generated-files) as it was, so they count as edited until the next `harness upgrade` is merged.

`ai-harness` itself runs `harness-runner:main`, not an installed release, so these steps do not apply to it: see [ai-harness itself](#ai-harness-itself).

### Reconcile when CI ends

The label [`needs/you`](usage/other-workflows.md#the-label-needsyou), [a CI fix round](usage/review.md#when-ci-failed) and [the merge of a ready part](usage/involvement-level.md#the-merge-of-parts) wait for a reconcile once CI has ended. The schedule runs one every 15 minutes. A repository that names its CI workflows in `ci_workflows` gets one as soon as one of them ends, whatever its result, and what waited follows within about 2 minutes when a `runners.sync` runner is free and no reconcile is already running. It is optional: a repository that does nothing keeps the delay of up to 15 minutes, and everything else works the same.

In a repository already onboarded, follow these steps **in this order**:

1. **Upgrade to a release after `v0.24.0`**, by the [upgrade pull request](#upgrade-pull-requests) or [by hand](#by-hand), and merge it. `HARNESS_VERSION` in `harness.yaml` on the default branch says which release runs. Do not set the key before: an older engine refuses it, and every harness job of the repository then fails.
2. **Set `ci_workflows`** in `.ai-harness/project.yaml`, on the default branch. Write the `name:` at the top of each CI workflow's file, not its file name. For a file that starts with `name: ci`:

   ```yaml
   ci_workflows: [ci]
   ```

   For several workflows, list each one that runs on pull requests, or on pushes to their branches:

   ```yaml
   ci_workflows:
     - ci
     - lint
     - "Build: all targets"   # quote a name that holds a colon
   ```

   When a CI workflow has no `name:`, first add one to its file on the default branch, then list it. [CI workflows](usage/configuration.md#ci-workflows) says which names are refused.
3. **Run `harness upgrade` at the installed version**, and merge its pull request. It writes the trigger into `harness.yaml`; the scheduled `harness-upgrade` job does not, as it only looks for a newer release. Use [the binary](#getting-the-binary) of the installed release. If an upgrade pull request to that release is still open, merge or close it first: a rerun by hand only reports it.

   ```
   export FORGE_URL=... FORGE_TOKEN=...
   bin/harness upgrade --dry-run <owner>/<repo>   # lists harness.yaml among the files that change
   bin/harness upgrade <owner>/<repo>
   ```

4. **Check that it works.** Let CI end on a pull request, then open the Actions tab: a run of the `harness` workflow starts within seconds. It is listed on the default branch, not on the pull request's branch.

**When no run starts**, look at these, in this order:

- `harness.yaml` on the default branch has a `workflow_run` trigger. If not, the pull request of step 3 is not merged.
- Each name under its `workflows:` is exactly the `name:` of the CI workflow's file on the default branch. A name that matches no workflow gives no error: nothing starts.
- The CI run was not one of a push to the default branch. Its `harness` run shows as skipped, on purpose: that CI changes no ticket in review.

Meanwhile nothing is lost: the schedule still reconciles within 15 minutes, also when the platform loses an event.

**When a CI workflow is added, renamed or removed**, change `ci_workflows` to match, then do step 3 again. Until its pull request is merged, `harness.yaml` keeps the former names. A repository that does nothing keeps the delay of up to 15 minutes for a workflow that was added or renamed. A removed one does no harm in the list.

**To go back**, remove the key and do step 3 again. Remove it before you move to a release that refuses it.

What differs on GitHub is in [GitHub repositories](#github-repositories).

### The record of the generated files

From a release after `v0.20.0`, `harness onboard` and `harness upgrade` also write `.ai-harness/generated.sha256`: one `<sha256>  <path>` line, the format of `sha256sum`, for each workflow file and issue template, as it was rendered. It leaves out itself and `project.yaml`, which is yours to edit. With it, a generated file that somebody edited or deleted can be told from one that only waits for a change of `project.yaml` to be rendered. To list the edited files yourself, run `sha256sum -c .ai-harness/generated.sha256` at the root of the repository.

Do not edit the record, not even after a hand edit of a generated file: each upgrade writes it again. A repository gets it with its first upgrade to such a release.

## GitHub repositories

A repository whose code and pull requests stay on GitHub is onboarded the same way, with `FORGE_KIND=github`. What differs:

- **The bot is a GitHub App**, not an account: its bot is `<slug>[bot]`, and the jobs pass the App's id and key to the engine, which mints and renews its tokens itself. [Tokens and secrets on GitHub](#tokens-and-secrets-on-github) says how to create it, and every token and secret below.
- **Your operator token** (`FORGE_TOKEN`, on your machine only) is a GitHub token with admin rights on the repository; see [below](#tokens-and-secrets-on-github).
- **Run it** with the App's id and key, so onboarding can check the App is installed and name the bot after it:

  ```
  export FORGE_KIND=github FORGE_URL=https://github.com FORGE_TOKEN=<operator token>
  bin/harness onboard --app-id <App ID> --app-key-file <app>.private-key.pem --dry-run owner/repo
  bin/harness onboard --app-id <App ID> --app-key-file <app>.private-key.pem owner/repo
  ```

  (`bin/harness` is the downloaded binary, [above](#getting-the-binary); from a checkout, `go run ./cmd/harness`.)

- **Secrets**, on the repository or its organisation: `AI_BOT_APP_KEY` and the Claude credential (`CLAUDE_CODE_OAUTH_TOKEN`, or `ANTHROPIC_API_KEY` with `--claude-auth api_key`); see [below](#tokens-and-secrets-on-github). There is no registry token any more: the jobs pull no image. `HARNESS_DOWNLOAD_TOKEN` is optional, for a release host that requires sign-in. Onboarding checks they exist, never creates them, and sets the variables `AI_BOT_APP_ID` and `HARNESS_BOT_LOGIN` (the App's bot) itself.
- **Bot access** is the App's installation: onboarding checks it and, when it is missing, gives the install link instead of adding a collaborator.
- **Runners** are the repository's own, chosen in `runners` of `project.yaml` ([Runners](#runners)): the default is `ubuntu-latest`, so GitHub-hosted runners work as they are (the agent job installs `bubblewrap` itself; with a job container, add it to `runners.agent.setup`, see [The sandbox on the agent runner](#the-sandbox-on-the-agent-runner)), and a self-hosted runner is a label you set with `--runs-on-agent` and `--runs-on-sync`. The jobs install the harness release from the release host, which the runner must reach. A GitHub-hosted runner has Go and most toolchains; set `--agent-container` or `--setup` for the rest.
- **Branch protection** is a ruleset that lets only the repository's admins push to and merge into the default branch (rulesets name roles, not users). GitHub offers rulesets on public repositories and on paid plans only: on a private repository of a free personal account, onboarding reports protection as `unavailable` and carries on. The engine merges nothing into the default branch but its own upgrade pull request, and only under [`upgrades: auto`](#let-the-bot-merge) (its other merge is that of the [parts of a split ticket](usage/involvement-level.md#the-merge-of-parts) into their parent branch), and agents never hold the token, but that second line of defence is missing there.
- **No boards**: GitHub's boards are not supported yet, and the labels carry each ticket's state.
- **Generated files** go under `.github/` instead of `.gitea/`.
- **The end of CI** starts a reconcile as on Gitea, once [`ci_workflows`](#reconcile-when-ci-ends) is set. What differs:
  - The trigger needs no permission of the App beyond those [listed below](#tokens-and-secrets-on-github): **Workflows**, for an upgrade pull request that the repository's own job opens to change `harness.yaml`, and **Actions** (read), for the engine to read the result of CI.
  - On a private repository with GitHub-hosted runners, each reconcile it starts is billed at least one minute. A self-hosted runner in `runners.sync` avoids that.
  - A [CI fix round](usage/review.md#when-ci-failed) still waits for your `/ai retry`: the reconcile only moves the ticket and posts the comment that asks for it.

### Tokens and secrets on GitHub

| Credential | What it is | Where it lives | Lifetime |
|---|---|---|---|
| The GitHub App | the bot | your account (or organisation), installed on each onboarded repository | permanent |
| `AI_BOT_APP_ID` | the App's numeric id | Actions **variable** of the repository; onboarding sets it from `--app-id` | permanent |
| `AI_BOT_APP_KEY` | the App's private key, which mints its tokens | Actions **secret** | until you delete the key |
| `HARNESS_DOWNLOAD_TOKEN` | optional: a read-only token of the release host, while it requires sign-in | Actions **secret** | until revoked |
| `CLAUDE_CODE_OAUTH_TOKEN` | the Claude token agents run with, for `--claude-auth oauth_token` (the default) | Actions **secret** | about a year |
| `ANTHROPIC_API_KEY` | an Anthropic API key, instead of the token, for `--claude-auth api_key` | Actions **secret** | until revoked |
| `FORGE_TOKEN` | your own token, as the operator, for `harness onboard` and `harness upgrade` | your shell only, never stored | as short as you like |

The commands below store secrets with the GitHub CLI, which reads the value from a file or a pipe and never prints it. Log it in once with `gh auth login` (an account that administers the repository). Replace `owner/repo` with the repository; for an organisation, `--org <org> --visibility all` (or `--visibility selected --repos <repo>,<repo>`) instead of `--repo` shares a secret with its repositories.

**1. The GitHub App** (once per account or organisation). Settings › Developer settings › GitHub Apps › **New GitHub App**:

- **GitHub App name**: for example `ai-harness`. Its slug, in the App's URL, makes the bot's login `<slug>[bot]`.
- **Homepage URL**: anything, for example this repository's URL.
- **Webhook**: untick **Active**. The harness reacts to Actions events, not webhooks.
- **Repository permissions**: **Contents**, **Issues** and **Pull requests** read and write; **Metadata** read (selected automatically); **Actions** read, with which the reconcile tells within minutes that an agent's job lost its runner (without it, such a run is marked failed after 70 minutes, or later with a longer [`runners.agent.timeout`](usage/configuration.md#the-time-limit-of-the-agents-job)), with which the label [`needs/you`](usage/other-workflows.md#the-label-needsyou) follows the CI of a ticket in review (without it, a ticket in review that waits on CI or a merge keeps the label as it is), and which [`upgrades: auto`](#let-the-bot-merge) and [the merge of parts](usage/involvement-level.md#the-merge-of-parts) under `autonomy: auto` need to read the CI (without it, the engine merges no part, and says so on the part), or, optionally, **Actions** read and write, with which the engine [reruns a cancelled CI](usage/review.md#when-ci-was-cancelled) under `autonomy: auto` (with read only, the ticket gets a comment that names the permission instead; the trade-off: write also lets the App's token cancel and delete runs, and only the engine holds that token, never an agent); and **Workflows** read and write, which `/ai apply-ci` and the [upgrade pull requests](#upgrade-pull-requests) need. Without **Workflows** the bot cannot change `.github/workflows`, and `/ai apply-ci` refuses on that repository; `/ai resolve-conflicts` fails too when the base branch has changed a file under `.github/workflows/` since the pull request's branch was created, since the merge it pushes carries that change. For the same reason, a [part of a split ticket whose blocker's work is missing from its parent branch](usage/split-tickets.md#a-split-with-a-parent-branch-feature7) cannot start when the default branch has changed such a file: the push of the default branch's merge into the parent branch is refused, and the part gets `ai/failed` before its agent starts. When that merge conflicts, the refusal comes only after the agent has run, and its work is lost. An implementer's run is refused its push too when the base gained such a change while it worked, since the engine [merges the base before its checks](usage/review.md#review-and-merge): the run fails, and its change is kept as unfinished work without that merge. Everything else works. The trade-off: with the permission, the App's token can push workflow files, which run with the repository's secrets, so a leaked App key could be used to run code there. The engine pushes an agent's change to a workflow file only on a person's `/ai apply-ci <digest>`, never from an agent run (agent changes under `.github/` are handed over as a patch); its merges carry the workflow files already on the branch they merge. Grant it if you want that command, if you split tickets whose parts wait for other tickets, or if your workflow files change while agents work; `harness onboard` reports a to-do line when the installation lacks it, and it is optional. After changing the App's permissions, accept the new permissions on each installation.
- **Where can this GitHub App be installed?**: **Only on this account**.

Then, on the App's page:

- the **App ID** at the top (a number such as `1234567`, not the App's name) is `--app-id`, which onboarding stores as `AI_BOT_APP_ID`;
- **Install App** › your account › **Only select repositories**: add each repository you onboard. Onboarding checks the installation and gives this link when it is missing.

**2. `AI_BOT_APP_KEY`.** On the App's page, **Private keys** › **Generate a private key**: the browser downloads a `.pem` file. Store the whole file as the secret:

```
gh secret set AI_BOT_APP_KEY --repo owner/repo < ~/Downloads/<app>.<date>.private-key.pem
```

Keep the file only as long as you need it for `harness onboard --app-key-file` (onboarding reads it to check the App's installation), then delete it: GitHub keeps only the public half and cannot give the key back. To rotate, generate a new key, store it the same way, then delete the old one on the App's page. An App can hold several keys at once, so the jobs never go without one.

**3. `CLAUDE_CODE_OAUTH_TOKEN`** (`--claude-auth oauth_token`, the default). The output of `claude setup-token` (one line, 108 characters, starting with `sk-ant-oat01-`). Run the command, then paste the token at the prompt, which does not echo it:

```
claude setup-token
gh secret set CLAUDE_CODE_OAUTH_TOKEN --repo owner/repo
```

With `--claude-auth api_key`, store an Anthropic API key (one line, starting with `sk-ant-api03-`) as `ANTHROPIC_API_KEY` instead. The command prompts for the value and does not echo it:

```
gh secret set ANTHROPIC_API_KEY --repo owner/repo
```

**4. `FORGE_TOKEN`, your operator token.** (Optionally, `HARNESS_DOWNLOAD_TOKEN`, as [Secrets](#secrets) says, with `gh secret set HARNESS_DOWNLOAD_TOKEN --repo owner/repo`.) Settings › Developer settings › Personal access tokens › **Fine-grained tokens** › **Generate new token**:

- **Resource owner**: the account or organisation that owns the repository.
- **Expiration**: short; onboarding and upgrades are occasional.
- **Repository access**: **Only select repositories**, the ones you onboard or upgrade.
- **Repository permissions**, read and write: **Administration** (rulesets), **Contents** (the onboarding branch), **Issues** (labels), **Pull requests** (the onboarding pull request), **Variables**, and **Workflows** (the pull request adds files under `.github/workflows`); read only: **Secrets** (onboarding checks the jobs' secrets exist); **Metadata** read is selected automatically.

Export it only in the shell you onboard from (`export FORGE_TOKEN=…`). The harness never stores it, and the jobs never see it: they act as the App.

## Offboarding

Delete `.gitea/workflows/harness.yaml`, `.gitea/workflows/agents.yaml`, `.gitea/workflows/harness-upgrade.yaml` and `.ai-harness/` (with `project.yaml` and `generated.sha256`), and remove `ai-bot` from the collaborators. Labels, boards and past comments can stay; they are inert without the workflows.

## ai-harness itself

`ai-harness` is onboarded by hand, because it is where the harness is built:
- its workflows run `harness-runner:main`, the latest image, so it always uses what it ships (it does not use install mode);
- `image.yaml` builds and publishes the image;
- its reconcile waits for a new image after engine changes;
- its `harness.yaml` is written by hand, so the CI workflows whose end starts a reconcile, `ci` and `image`, are named there and not in `ci_workflows`;
- `image.yaml` checks on each pull request to `main` how much the change grows the image over `:main` ([the image size checks](usage/operators.md#makefile-targets-this-repository)). It pulls `:main` and `:main-go` anonymously, which works only if the registry serves anonymous readers; else it uses the optional Actions secret `PACKAGES_READ_TOKEN`: a token of the `ai-bot` account (the login user is `ai-bot`) with the scope `read:package` only, never one with write scopes. Only the first step of the job, `.gitea/scripts/pull-base.sh`, sees it, on standard input of `docker login`; the login lives in a temporary `DOCKER_CONFIG` that the script removes, and that the next step removes too (`pull-base.sh release-configs`, `if: always()`) before any file of the branch runs, should the pull step have been stopped at its timeout. Without it, or when it is refused or expired, pull requests get the ceiling check only, and the log says why;
- its agents job runs `harness-runner:main-go`, which ships `bubblewrap`, with `--privileged` (the `privileged:` line of `internal/sandbox/container-options`): the `agent` runner (the ThinkCentre) runs job containers in a Kata VM, where only that lets `bwrap` start, as it does in a VM with Ubuntu's `restrict_userns` (Colima). Its act_runner config must have `container.privileged: true`, or the option is dropped and every agent run fails at the probe.

`harness onboard --dry-run homelab/ai-harness` still checks its secrets, variables, protection, labels and boards.
