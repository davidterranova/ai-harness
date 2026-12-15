# Onboarding a repository

`harness onboard` prepares a Gitea or a GitHub repository for the harness in one command, then opens one pull request. Merging that pull request switches the harness on. How to work with it afterwards is in [usage.md](usage.md). There are two ways to run it: [from ai-harness](#onboarding-from-ai-harness), with an issue and two comment commands and no token on your machine, or [by hand](#run-it) from a checkout. The manual steps below are written for Gitea; [GitHub repositories](#github-repositories) says what differs there.

## How a repository relates to ai-harness

- **From the pinned image** (`harness-runner:<tag>`, set in the two workflow files) the repository receives the engine (the `harness` CLI), the workflow catalog and the agents. Changing the tag changes all three at once.
- **The repository owns** `.ai-harness/project.yaml` (its checks, its settings, and `workflows.enabled`, the workflows it uses) and its code.
- **Generated files**, written by `harness onboard` into the onboarding pull request and then the repository's to edit: `.gitea/workflows/harness.yaml` and `.gitea/workflows/agents.yaml` (the two workflows that run the engine) and `.gitea/ISSUE_TEMPLATE/<workflow>.md` (one issue template per workflow).
- **Secrets** connecting the two: `AI_BOT_TOKEN` and the Claude credential, `CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY` as the repository's `claude.auth` says (see [Secrets](#secrets)). **Variables**: `HARNESS_BOT_LOGIN`, `HARNESS_ALLOWED_USERS` and, when needed, `HARNESS_PAUSED`. The bot account is `ai-bot`.
- **Reconcile maintains** the `status/*`, `workflow/*` and `ai/*` labels and the boards, so they follow the workflows the repository enables.
- **ai-harness keeps no record of the repository.** Onboarding and upgrading change the target repository only; what it runs is in its own workflow files and `.ai-harness/project.yaml`. Anyone can onboard a repository from a release of the harness without a change to `ai-harness`.
- **Workflow versions and tickets.** A ticket stays pinned to the workflow version it started with. `workflows.enabled` only sets the version given to new tickets.
- **Onboarding** is described [below](#before-you-start); [Upgrading](#upgrading) moves a repository to a new release, and [release notes](releases.md) say what each release requires. `ai-harness` itself runs `harness-runner:main` and is onboarded by hand: see [ai-harness itself](#ai-harness-itself).

## Onboarding from ai-harness

A maintainer onboards a Gitea or a GitHub repository from `ai-harness` alone: no local checkout, and no operator token on anyone's machine. The manual path below stays available.

1. **Open a request.** New issue in `ai-harness` from the *Onboard repository* template. It carries `harness/ignore`, so no board or agent touches it. Write each answer under its `###` heading and keep the headings as they are:

   | Option | Required | Meaning |
   |---|---|---|
   | `platform` | yes | `gitea` or `github` |
   | `repository` | yes | `<owner>/<repo>` |
   | `workflows` | no | Workflows to enable, comma-separated; the first is the default. Default `feature`. |
   | `check` | no | One command per line: what must pass before an agent's change is pushed. Default for Go: gofmt, `go vet ./...`, `go test ./...`. |
   | `toolchain` | no | `go`, `base` or `auto` (default). |
   | `maintainers` | no | Who may push to and merge into the default branch. |
   | `allowed-users` | no | Who may command agents. Default: the maintainers. |
   | `image-tag` | no | The harness release the repository pins, `v0.10.0` or later. Default: the engine's version. |

   They are the flags of `harness onboard` (`--workflows`, `--check`, …); an empty answer takes the same default. `--bot`, `--registry-user` and `--harness` are not options here. An option the template does not define is reported as invalid.
2. **Read the dry run.** Opening the request posts the report as a comment: every step of the onboarding with its status, and the steps that are `[todo]` (a missing secret, a GitHub App that is not installed) with what to do. Nothing in the target changed. After editing the request, post `/onboard dry-run` for a new report.
3. **Approve with `/onboard apply`.** A comment that starts with `/onboard apply` runs a fresh dry run on the current text of the request, then onboards the target. One reply holds the dry-run report, the apply report, the link of the onboarding pull request in the target, and the `[todo]` steps that remain. A `[todo]` step does not stop the apply. Fix it, then post `/onboard apply` again: it continues where it stopped.
4. **Merge the onboarding pull request**, then close the request. Review it as [below](#review-and-merge-the-onboarding-pull-request). Nothing is written to `ai-harness` but the replies.

Anything else gets a reply and no run: `/onboard` with another word lists the two commands, a request with a missing or invalid option (the reply lists each problem), a request for `ai-harness` itself (onboarded [by hand](#ai-harness-itself)), and a `/onboard` comment on an issue that is not a request, such as the weekly digest.

**Who may.** The owner of `ai-harness` and the users in its `HARNESS_ALLOWED_USERS` variable, for a new request and for each command, judged on the author of that event. Unlike `/ai` commands, a user with write access is not enough, because the run holds an admin token. The requester may approve their own request, and an allowed user may command a request opened by someone else. Anyone else gets a reply saying so, and nothing runs.

**Reruns.** `/onboard apply` is safe to repeat. An open onboarding pull request is reported as already open, and files already merged open none. A run that fails (a repository that does not exist, a token without admin rights) replies with the error and the steps reported before it, and the job fails. A run that was interrupted after the onboarding pull request opened is finished by the next `/onboard apply`.

### Setting it up

`.gitea/workflows/onboard.yaml` and `.gitea/ISSUE_TEMPLATE/onboard.md` are CI files, so a pull request from the engine hands them to a maintainer as a patch to apply (#126). Apply it once `harness-runner:main` has the `harness onboard-request` command. Then set these on `ai-harness` (Settings › Actions), which only `onboard.yaml` reads:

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
- The job runs on the Gitea runners (`ubuntu-latest`) in `harness-runner:main`, and reaches the Gitea instance and `github.com`.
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
- **The runner image has the toolchain.** Today that's `base` or `go`; another language needs a new image variant first.

## Getting the binary

Every release publishes the `harness` binary with its catalog, for four targets: linux/amd64, linux/arm64, darwin/amd64 and darwin/arm64 (`os` is `linux` or `darwin`, `arch` is `amd64` or `arm64`). Each target is one archive, `harness_vX.Y.Z_<os>_<arch>.tar.gz`, next to a checksum file, `harness_vX.Y.Z_checksums.txt`, and `install.sh`. The same six files are in two places, at fixed URLs. The repository is private, so both take your token in the `Authorization` header (`FORGE_TOKEN`, any token that can read the repository; the package registry reads packages of `ai-bot`, which an authenticated user can read):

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

The script downloads without a token, so this works once `ai-harness` is public. Until then, and for a mirror, follow the manual steps below, or set `HARNESS_DOWNLOAD_URL` to the base URL of a mirror that keeps the layout `<base>/vX.Y.Z/<file>`. To guard against a host that serves a changed release, set `HARNESS_SHA256SUMS` to the SHA-256 of the release's checksum file: the script refuses a file that differs.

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
bin/harness onboard --dry-run homelab/cqrs     # see what would change
bin/harness onboard homelab/cqrs
```

From an `ai-harness` checkout, run the same commands with `go run ./cmd/harness` in place of `bin/harness`:

```
go run ./cmd/harness onboard --dry-run homelab/cqrs
go run ./cmd/harness onboard homelab/cqrs
```

Useful flags:

| Flag | Default | Meaning |
|---|---|---|
| `--check <cmd>` (repeatable) | Go: gofmt, `go vet ./...`, `go test ./...` | What must pass before an agent's change is pushed, in order. Set it to what the repository's own CI runs (build tags, test flags). |
| `--workflows feature,bug` | `feature` | Workflows to enable, each at its latest version; the first is the default. `bug` reproduces bugs with a failing test before fixing them, so it needs a repository with tests. |
| `--toolchain go\|base\|auto` | `auto` | Image variant for agents; `auto` picks `go` when there is a `go.mod`. |
| `--image-tag` | the engine's `harness version` | The harness release the repository pins. A release before `v0.10.0` is refused: its engine cannot run the workflows onboarding writes (`FORGE_*` variables, `harness clone`). |
| `--maintainers a,b` | the owner (you, for an organisation) | Who may push to and merge into the default branch. |
| `--allowed-users a,b` | the maintainers | Who may command agents (`HARNESS_ALLOWED_USERS`). |
| `--claude-auth oauth_token\|api_key` | `oauth_token` | The Claude credential agents run with. It is written as `claude.auth` in `project.yaml` and decides the secret: `CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY` (see [Secrets](#secrets)). |

Running it again is safe: each step reports `[ok]` when already in place.

## What it does

| Step | Effect |
|---|---|
| bot access | `ai-bot` becomes a **write** collaborator |
| secrets | checks `AI_BOT_TOKEN` and the Claude secret of `--claude-auth` (`CLAUDE_CODE_OAUTH_TOKEN` or `ANTHROPIC_API_KEY`) at the repository or organisation level, and reports what is missing (`[todo]`); it cannot create tokens |
| variables | `HARNESS_BOT_LOGIN`, `HARNESS_ALLOWED_USERS` on the repository (`HARNESS_PAUSED`, the kill switch, is set only when needed) |
| branch protection | if the default branch has no rule: push and merge by the maintainers only (an existing rule is left alone) |
| labels and boards | the `status/*`, `workflow/*` and `ai/*` labels, and one board per workflow |
| onboarding pull request | branch `harness/onboarding` with `.gitea/workflows/harness.yaml`, `.gitea/workflows/agents.yaml`, `.ai-harness/project.yaml` and `.gitea/ISSUE_TEMPLATE/<workflow>.md` |

It exits with an error while a step is `[todo]`, so you can't miss one.

## Secrets

Both are best set once on the organisation (Settings › Actions › Secrets), where every repository in it sees them:

- **The Claude credential**, one of two, as `--claude-auth` says (the repository's `claude.auth`). Set only the one the repository uses:
  - `oauth_token` (the default): **`CLAUDE_CODE_OAUTH_TOKEN`**, the output of `claude setup-token`, on one line (108 characters, starting with `sk-ant-oat01-`). The agents use that subscription.
  - `api_key`: **`ANTHROPIC_API_KEY`**, an Anthropic API key from the Console, on one line (starting with `sk-ant-api03-`). The agents bill that account.

  The job passes only the chosen one to Claude. A secret of the other kind, left over from before, is not read.
- **`AI_BOT_TOKEN`**: a token of `ai-bot` with the scopes `write:repository, write:issue, read:user, read:package`. To mint it in the Gitea pod and store it on the organisation without printing it, set `TEA_LOGIN` to your `tea` login name (`tea login list`) and run:

  ```
  T=$(kubectl -n gitea exec deploy/gitea -c gitea -- gitea admin user generate-access-token \
        --username ai-bot --token-name "homelab-actions-$(date +%s)-$RANDOM" \
        --scopes write:repository,write:issue,read:user,read:package --raw | tr -d '\r\n')
  echo "token length: ${#T}"
  [ ${#T} -eq 40 ] && printf '{"data":"%s"}' "$T" | tea api --login "$TEA_LOGIN" -X PUT orgs/homelab/actions/secrets/AI_BOT_TOKEN -d @- && echo stored
  unset T
  ```

  - The token name must be unique, even across retries a few seconds apart, hence the epoch seconds and a random suffix.
  - `token length: 40` means the token was minted; no `stored` after it means the `tea` call failed (check `TEA_LOGIN`).
  - The length check stores the secret only if a real token came back, never an empty one.
  - A token minted by an attempt that failed afterwards stays valid but unused. Revoke it from `ai-bot`'s Settings › Applications.

## Review and merge the onboarding pull request

Check two things in it:

- **the checks** in `.ai-harness/project.yaml`: they gate every agent change, so they must pass on the default branch today and match what the repository's own CI expects;
- **the image tag** in the two workflows: the harness release the repository runs.

Then merge. Workflows triggered by issues run from the default branch only, so the harness starts working at the merge. A repository that has `.github/workflows` stops running them on Gitea once `.gitea/workflows` exists.

**First ticket:** open an issue with the *feature* template and set `status/in-progress`.

## Upgrading

The repository runs the image tag pinned in its two workflow files. `harness upgrade` does the work in one pull request:

```
harness upgrade [--image-tag vX.Y.Z] [--toolchain go|base] [--latest-workflows] [--bot ai-bot] [--dry-run] <owner>/<repo>
```

Run the binary of the target release: the files are rendered from the templates and the workflow catalog of the binary that runs. It uses your `FORGE_TOKEN`, as `harness onboard` does, and changes nothing but one branch, `harness/upgrade-<tag>`, and its pull request. It re-renders `harness.yaml`, `agents.yaml` and the issue template of each enabled workflow from the target release, and **overwrites hand edits in them**: the pull request says so, and you restore what you need before merging.

- `--image-tag` is the target release, by default the engine's own version. It refuses a release before `v0.10.0`, whose engine cannot run the workflows it writes, and one older than the repository's current release.
- `--toolchain` forces the image variant; by default the one `agents.yaml` uses (from `go.mod` if it cannot be read).
- `--latest-workflows` raises every workflow in `workflows.enabled` to its latest version, changing only those numbers in `.ai-harness/project.yaml`. Without it, `project.yaml` is not touched.
- `--dry-run` reports the files that would change and the versions that would be raised, and writes nothing.
- **Pinned versions.** Before it writes anything, also with `--dry-run`, it reads the repository's open tickets and checks that each `workflow/<name>@<version>` they are pinned to is in the target release's catalog. A version missing from it would leave the ticket stuck: the engine no longer knows its workflow, and the next reconcile only notes that the version "does not exist in the harness catalog". When one is missing, the upgrade stops, commits nothing and lists each ticket as `<owner>/<repo>#<n> (workflow/<name>@<version>)`. Finish or close those tickets, or move each with `/ai migrate <workflow>@<version>` to a version both releases have, then run it again. It stops too when the open tickets cannot be read. The catalog checked is the binary's own, so when `--image-tag` names another release the step says so: run the binary of the target release. A repository already up to date is not checked, since nothing changes.

**Getting the binary of the target release.** Download, verify and unpack the archive of the target release as [Getting the binary](#getting-the-binary) says, then run, from the archive's top directory:

```
export FORGE_URL=... FORGE_TOKEN=...
bin/harness upgrade --dry-run <owner>/<repo>
```

Alternatively, run the target release from its runner image, which holds the binary and its catalog (`HARNESS_HOME` is set in it):

```
docker run --rm -e FORGE_URL -e FORGE_REPO -e FORGE_TOKEN git.cbx95.kitesize.fr/ai-bot/harness-runner:vX.Y.Z harness upgrade <owner>/<repo>
```

It upgrades one repository per run: `ai-harness` keeps no list of the repositories that use it, so `--all` and `--registry` were removed ([release notes](releases.md)).

A rerun with the same target opens no second pull request: it reports the open one. A branch left by a failed run or a closed pull request is deleted and made again from the default branch. A repository that is already up to date gets no pull request. It upgrades repositories onboarded with `v0.8.1` or later; one that pins a retired workflow version fails validation, so raise it by hand first, as the `v0.8.1` release note says. To do the same by hand:

1. **Pick the target release** (`vX.Y.Z`): a tag of `ai-harness` that publishes `harness-runner:vX.Y.Z` and `vX.Y.Z-go`. [Release notes](releases.md) lists them. Make sure no open ticket is pinned to a workflow version the target removes: the release notes say which versions a release removes, and `harness upgrade --dry-run` checks it.
2. **Change the image tag** in `.gitea/workflows/harness.yaml` and `.gitea/workflows/agents.yaml` of the repository, by hand, or by deleting them and running `harness onboard --image-tag vX.Y.Z` again for a new onboarding pull request.
3. **Apply the [release notes](releases.md)** of every release between the current tag and the target, including the unreleased entry if you run an image built after the last tag. Do this in the same pull request as the tag change.
4. **Optionally raise `workflows.enabled`** in `.ai-harness/project.yaml`. New workflow versions arrive with the image; raising the version only changes what new tickets get, and tickets already open stay pinned to theirs. A release may remove a version (its release note says so): before you move to it, finish or `/ai migrate` the open tickets pinned to that version. To add a workflow, such as `bug`, add it to `workflows.enabled` and add its issue template, `.gitea/ISSUE_TEMPLATE/bug.md`; the next reconcile creates its labels and board.

A repository that pins a release older than `v0.9.0` is arm64-only and has `runs-on: arm64` in both workflows. `harness onboard` refuses an `--image-tag` before `v0.9.0`, so move such a repository by hand, and read the `v0.9.0` `runs-on` note in the [release notes](releases.md#v090).

`ai-harness` itself runs `harness-runner:main`, not a pinned tag, so these steps do not apply to it: see [ai-harness itself](#ai-harness-itself).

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

- **Secrets**, on the repository or its organisation: `AI_BOT_APP_KEY`, the Claude credential (`CLAUDE_CODE_OAUTH_TOKEN`, or `ANTHROPIC_API_KEY` with `--claude-auth api_key`) and `HARNESS_REGISTRY_TOKEN` (see [below](#tokens-and-secrets-on-github)). Onboarding checks they exist, never creates them, and sets the variables `AI_BOT_APP_ID` and `HARNESS_BOT_LOGIN` (the App's bot) itself.
- **Bot access** is the App's installation: onboarding checks it and, when it is missing, gives the install link instead of adding a collaborator.
- **Runners**: the jobs run on the self-hosted runners `harness-agent` (agent runs) and `harness-sync` (board sync), on the operator's MacBook, in a Colima VM of their own: two runners per repository, registered by `local-k3s`'s `infrastructure/github/mac-runner/install.sh owner/repo` (runbook `tasks/github-mac-runner.md`). Board sync runs only while the Mac is on; the next reconcile repairs what it missed.
- **Branch protection** is a ruleset that lets only the repository's admins push to and merge into the default branch (rulesets name roles, not users). GitHub offers rulesets on public repositories and on paid plans only: on a private repository of a free personal account, onboarding reports protection as `unavailable` and carries on. The engine has no merge call and agents never hold the token, but that second line of defence is missing there.
- **No boards**: GitHub's boards are not supported yet, and the labels carry each ticket's state.
- **Generated files** go under `.github/` instead of `.gitea/`.

### Tokens and secrets on GitHub

| Credential | What it is | Where it lives | Lifetime |
|---|---|---|---|
| The GitHub App | the bot | your account (or organisation), installed on each onboarded repository | permanent |
| `AI_BOT_APP_ID` | the App's numeric id | Actions **variable** of the repository; onboarding sets it from `--app-id` | permanent |
| `AI_BOT_APP_KEY` | the App's private key, which mints its tokens | Actions **secret** | until you delete the key |
| `HARNESS_REGISTRY_TOKEN` | a read-only token of `ai-bot` on the Gitea registry the runner image comes from | Actions **secret** | until revoked |
| `CLAUDE_CODE_OAUTH_TOKEN` | the Claude token agents run with, for `--claude-auth oauth_token` (the default) | Actions **secret** | about a year |
| `ANTHROPIC_API_KEY` | an Anthropic API key, instead of the token, for `--claude-auth api_key` | Actions **secret** | until revoked |
| `FORGE_TOKEN` | your own token, as the operator, for `harness onboard` and `harness upgrade` | your shell only, never stored | as short as you like |

The commands below store secrets with the GitHub CLI, which reads the value from a file or a pipe and never prints it. Log it in once with `gh auth login` (an account that administers the repository). Replace `owner/repo` with the repository; for an organisation, `--org <org> --visibility all` (or `--visibility selected --repos <repo>,<repo>`) instead of `--repo` shares a secret with its repositories.

**1. The GitHub App** (once per account or organisation). Settings › Developer settings › GitHub Apps › **New GitHub App**:

- **GitHub App name**: for example `ai-harness`. Its slug, in the App's URL, makes the bot's login `<slug>[bot]`.
- **Homepage URL**: anything, for example this repository's URL.
- **Webhook**: untick **Active**. The harness reacts to Actions events, not webhooks.
- **Repository permissions**: **Contents**, **Issues** and **Pull requests** read and write; **Metadata** read (selected automatically); and **Workflows** read and write, which `/ai apply-ci` needs. Without **Workflows** the bot cannot change `.github/workflows`, and `/ai apply-ci` refuses on that repository; everything else works. The trade-off: with the permission, the App's token can push workflow files, which run with the repository's secrets, so a leaked App key could be used to run code there. The engine pushes a workflow file only on a person's `/ai apply-ci <digest>`, never from an agent run (agent changes under `.github/` are handed over as a patch). Grant it only if you want that command; `harness onboard` reports a to-do line when the installation lacks it, and it is optional. After changing the App's permissions, accept the new permissions on each installation.
- **Where can this GitHub App be installed?**: **Only on this account**.

Then, on the App's page:

- the **App ID** at the top (a number such as `1234567`, not the App's name) is `--app-id`, which onboarding stores as `AI_BOT_APP_ID`;
- **Install App** › your account › **Only select repositories**: add each repository you onboard. Onboarding checks the installation and gives this link when it is missing.

**2. `AI_BOT_APP_KEY`.** On the App's page, **Private keys** › **Generate a private key**: the browser downloads a `.pem` file. Store the whole file as the secret:

```
gh secret set AI_BOT_APP_KEY --repo owner/repo < ~/Downloads/<app>.<date>.private-key.pem
```

Keep the file only as long as you need it for `harness onboard --app-key-file` (onboarding reads it to check the App's installation), then delete it: GitHub keeps only the public half and cannot give the key back. To rotate, generate a new key, store it the same way, then delete the old one on the App's page. An App can hold several keys at once, so the jobs never go without one.

**3. `HARNESS_REGISTRY_TOKEN`.** A token of `ai-bot` with the single scope `read:package`, minted in the Gitea pod and stored on GitHub without printing it:

```
T=$(kubectl -n gitea exec deploy/gitea -c gitea -- gitea admin user generate-access-token \
      --username ai-bot --token-name "github-registry-$(date +%s)-$RANDOM" \
      --scopes read:package --raw | tr -d '\r\n')
echo "token length: ${#T}"
[ ${#T} -eq 40 ] && printf '%s' "$T" | gh secret set HARNESS_REGISTRY_TOKEN --repo owner/repo && echo stored
unset T
```

- `token length: 40` means the token was minted; no `stored` after it means the `gh` call failed (check `gh auth status`).
- `read:package` only lets the jobs pull the image: it cannot touch a repository, an issue or another package.
- With `--registry-user`, mint it for that account instead of `ai-bot`. Revoke an unused one from the account's Settings › Applications.

**4. `CLAUDE_CODE_OAUTH_TOKEN`** (`--claude-auth oauth_token`, the default). The output of `claude setup-token` (one line, 108 characters, starting with `sk-ant-oat01-`). Run the command, then paste the token at the prompt, which does not echo it:

```
claude setup-token
gh secret set CLAUDE_CODE_OAUTH_TOKEN --repo owner/repo
```

With `--claude-auth api_key`, store an Anthropic API key (one line, starting with `sk-ant-api03-`) as `ANTHROPIC_API_KEY` instead. The command prompts for the value and does not echo it:

```
gh secret set ANTHROPIC_API_KEY --repo owner/repo
```

**5. `FORGE_TOKEN`, your operator token.** Settings › Developer settings › Personal access tokens › **Fine-grained tokens** › **Generate new token**:

- **Resource owner**: the account or organisation that owns the repository.
- **Expiration**: short; onboarding and upgrades are occasional.
- **Repository access**: **Only select repositories**, the ones you onboard or upgrade.
- **Repository permissions**, read and write: **Administration** (rulesets), **Contents** (the onboarding branch), **Issues** (labels), **Pull requests** (the onboarding pull request), **Variables**, and **Workflows** (the pull request adds files under `.github/workflows`); read only: **Secrets** (onboarding checks the jobs' secrets exist); **Metadata** read is selected automatically.

Export it only in the shell you onboard from (`export FORGE_TOKEN=…`). The harness never stores it, and the jobs never see it: they act as the App.

## Offboarding

Delete `.gitea/workflows/harness.yaml`, `.gitea/workflows/agents.yaml` and `.ai-harness/`, and remove `ai-bot` from the collaborators. Labels, boards and past comments can stay; they are inert without the workflows.

## ai-harness itself

`ai-harness` is onboarded by hand, because it is where the harness is built:
- its workflows run `harness-runner:main`, the latest image, so it always uses what it ships;
- `image.yaml` builds and publishes the image;
- its reconcile waits for a new image after engine changes.

`harness onboard --dry-run homelab/ai-harness` still checks its secrets, variables, protection, labels and boards.
