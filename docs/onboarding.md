# Onboarding a repository

`harness onboard` prepares a Gitea or a GitHub repository for the harness in one command, then opens one pull request. Merging that pull request switches the harness on. How to work with it afterwards is in [usage.md](usage.md). The steps below are written for Gitea; [GitHub repositories](#github-repositories) says what differs there.

## How a repository relates to ai-harness

- **From the pinned image** (`harness-runner:<tag>`, set in the two workflow files) the repository receives the engine (the `harness` CLI), the workflow catalog and the agents. Changing the tag changes all three at once.
- **The repository owns** `.ai-harness/project.yaml` (its checks, its settings, and `workflows.enabled`, the workflows it uses) and its code.
- **Generated files**, written by `harness onboard` into the onboarding pull request and then the repository's to edit: `.gitea/workflows/harness.yaml` and `.gitea/workflows/agents.yaml` (the two workflows that run the engine) and `.gitea/ISSUE_TEMPLATE/<workflow>.md` (one issue template per workflow).
- **Secrets** connecting the two: `AI_BOT_TOKEN` and `CLAUDE_CODE_OAUTH_TOKEN` (see [Secrets](#secrets)). **Variables**: `HARNESS_BOT_LOGIN`, `HARNESS_ALLOWED_USERS` and, when needed, `HARNESS_PAUSED`. The bot account is `ai-bot`.
- **Reconcile maintains** the `status/*`, `workflow/*` and `ai/*` labels and the boards, so they follow the workflows the repository enables.
- **The registry** is the file `projects/<owner>__<repo>.yaml` in `ai-harness` (for example `projects/homelab__cqrs.yaml`). It records the `image` and the `workflows` of each onboarded repository.
- **Workflow versions and tickets.** A ticket stays pinned to the workflow version it started with. `workflows.enabled` only sets the version given to new tickets.
- **Onboarding** is described [below](#before-you-start); [Upgrading](#upgrading) moves a repository to a new release, and [release notes](releases.md) say what each release requires. `ai-harness` itself runs `harness-runner:main` and is onboarded by hand: see [ai-harness itself](#ai-harness-itself).

## Before you start

- **The repository is on Gitea**, ideally in the `homelab` organisation, whose secrets all its repositories share. To bring one over from GitHub, use Gitea's *New Migration* (or `POST /repos/migrate`) as a normal, non-mirror repository, so the bot can push branches to it.
- **The bot account `ai-bot` exists**, with TOTP enrolled. This instance enforces 2FA, and Gitea treats an account without it as having no repository access (spike F5). Onboarding never creates accounts.
- **The secrets exist**, at the repository or organisation level (see [Secrets](#secrets)).
- **Your operator token** (`FORGE_TOKEN`, or `GITEA_TOKEN`) has admin rights on the repository: onboarding adds a collaborator, sets variables, and protects the default branch.
- **The runner image has the toolchain.** Today that's `base` or `go`; another language needs a new image variant first.

## Run it

From an `ai-harness` checkout:

```
export FORGE_URL=https://git.cbx95.kitesize.fr FORGE_TOKEN=<operator token>
go run ./cmd/harness onboard --dry-run homelab/cqrs     # see what would change
go run ./cmd/harness onboard homelab/cqrs
```

Useful flags:

| Flag | Default | Meaning |
|---|---|---|
| `--check <cmd>` (repeatable) | Go: gofmt, `go vet ./...`, `go test ./...` | What must pass before an agent's change is pushed, in order. Set it to what the repository's own CI runs (build tags, test flags). |
| `--workflows feature,bug` | `feature` | Workflows to enable, each at its latest version; the first is the default. `bug` reproduces bugs with a failing test before fixing them, so it needs a repository with tests. |
| `--toolchain go\|base\|auto` | `auto` | Image variant for agents; `auto` picks `go` when there is a `go.mod`. |
| `--image-tag` | the engine's `harness version` | The harness release the repository pins. A release before `v0.10.0` is refused: its engine cannot run the workflows onboarding writes (`FORGE_*` variables, `harness clone`). Until `v0.10.0` is tagged, pass `--image-tag main`. |
| `--maintainers a,b` | the owner (you, for an organisation) | Who may push to and merge into the default branch. |
| `--allowed-users a,b` | the maintainers | Who may command agents (`HARNESS_ALLOWED_USERS`). |

Running it again is safe: each step reports `[ok]` when already in place.

## What it does

| Step | Effect |
|---|---|
| bot access | `ai-bot` becomes a **write** collaborator |
| secrets | checks `AI_BOT_TOKEN` and `CLAUDE_CODE_OAUTH_TOKEN` at the repository or organisation level, and reports what is missing (`[todo]`); it cannot create tokens |
| variables | `HARNESS_BOT_LOGIN`, `HARNESS_ALLOWED_USERS` on the repository (`HARNESS_PAUSED`, the kill switch, is set only when needed) |
| branch protection | if the default branch has no rule: push and merge by the maintainers only (an existing rule is left alone) |
| labels and boards | the `status/*`, `workflow/*` and `ai/*` labels, and one board per workflow |
| onboarding pull request | branch `harness/onboarding` with `.gitea/workflows/harness.yaml`, `.gitea/workflows/agents.yaml`, `.ai-harness/project.yaml` and `.gitea/ISSUE_TEMPLATE/<workflow>.md` |
| registry | writes `projects/<owner>__<repo>.yaml` in your `ai-harness` checkout: commit it |

It exits with an error while a step is `[todo]`, so you can't miss one.

## Secrets

Both are best set once on the organisation (Settings › Actions › Secrets), where every repository in it sees them:

- **`CLAUDE_CODE_OAUTH_TOKEN`**: the output of `claude setup-token`, on one line (108 characters, starting with `sk-ant-oat01-`).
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
harness upgrade [--image-tag vX.Y.Z] [--toolchain go|base] [--latest-workflows] [--bot ai-bot] [--registry projects] [--dry-run] <owner>/<repo>
```

Run the binary of the target release: the files are rendered from the templates and the workflow catalog of the binary that runs. It uses your `FORGE_TOKEN`, as `harness onboard` does, and changes nothing but one branch, `harness/upgrade-<tag>`, and its pull request. It re-renders `harness.yaml`, `agents.yaml` and the issue template of each enabled workflow from the target release, and **overwrites hand edits in them**: the pull request says so, and you restore what you need before merging.

- `--image-tag` is the target release, by default the engine's own version. It refuses a release before `v0.10.0`, whose engine cannot run the workflows it writes, and one older than the repository's current release. Until `v0.10.0` is tagged, upgrade to `main` or wait for it.
- `--toolchain` forces the image variant; by default the one `agents.yaml` uses (from `go.mod` if it cannot be read).
- `--latest-workflows` raises every workflow in `workflows.enabled` to its latest version, changing only those numbers in `.ai-harness/project.yaml`. Without it, `project.yaml` is not touched.
- `--dry-run` reports the files that would change and the versions that would be raised, and writes nothing.
- `--registry` is the directory of the registry files. After it opens the pull request, the command sets `image` and `workflows` in `projects/<owner>__<repo>.yaml` and adds `upgrade_pull_request`; commit that file to `ai-harness`. It writes a new file when there is none.

To upgrade every onboarded repository in one run, give `--all` instead of `<owner>/<repo>`:

```
harness upgrade --all [--image-tag vX.Y.Z] [--latest-workflows] [--bot ai-bot] [--registry projects] [--dry-run]
```

It reads every `*.yaml` file of the `--registry` directory, in file-name order, and runs the upgrade above for the repository named in its `repository` field; `--image-tag`, `--latest-workflows` and `--dry-run` apply to all of them. `--toolchain` is refused with `--all`, because each repository keeps its own variant. A repository that fails (a registry file without `repository`, a repository that does not exist or is not reachable with your token, one that is not onboarded) is reported and the run goes on. Each report is printed, then a summary with one outcome per repository: pull request opened (with its URL), already up to date, pull request already open, would change (dry run), or failed (with the error). The command exits 1 when at least one repository failed, 0 otherwise; with an empty or missing registry it says "no registered repository" and exits 0. Each opened pull request updates its registry file as above: commit the changed `projects/` files afterwards. After an interruption, rerun it: repositories already handled report their open pull request, and get no second one.

A rerun with the same target opens no second pull request: it reports the open one. A branch left by a failed run or a closed pull request is deleted and made again from the default branch. A repository that is already up to date gets no pull request. It upgrades repositories onboarded with `v0.8.1` or later; one that pins a retired workflow version fails validation, so raise it by hand first, as the `v0.8.1` release note says. To do the same by hand:

1. **Pick the target release** (`vX.Y.Z`): a tag of `ai-harness` that publishes `harness-runner:vX.Y.Z` and `vX.Y.Z-go`. [Release notes](releases.md) lists them.
2. **Change the image tag** in `.gitea/workflows/harness.yaml` and `.gitea/workflows/agents.yaml` of the repository, by hand, or by deleting them and running `harness onboard --image-tag vX.Y.Z` again for a new onboarding pull request.
3. **Apply the [release notes](releases.md)** of every release between the current tag and the target, including the unreleased entry if you run an image built after the last tag. Do this in the same pull request as the tag change.
4. **Optionally raise `workflows.enabled`** in `.ai-harness/project.yaml`. New workflow versions arrive with the image; raising the version only changes what new tickets get, and tickets already open stay pinned to theirs. A version still pinned by an open ticket stays in the catalog. To add a workflow, such as `bug`, add it to `workflows.enabled` and add its issue template, `.gitea/ISSUE_TEMPLATE/bug.md`; the next reconcile creates its labels and board.
5. **Update the registry file** `projects/<owner>__<repo>.yaml` in `ai-harness`: set `image` to the new tag and `workflows` to the new `workflows.enabled`, and commit it.

A repository that pins a release older than `v0.9.0` is arm64-only and has `runs-on: arm64` in both workflows. `harness onboard` refuses an `--image-tag` before `v0.9.0`, so move such a repository by hand, and read the `v0.9.0` `runs-on` note in the [release notes](releases.md#v090).

`ai-harness` itself runs `harness-runner:main`, not a pinned tag, so these steps do not apply to it: see [ai-harness itself](#ai-harness-itself).

## GitHub repositories

A repository whose code and pull requests stay on GitHub is onboarded the same way, with `FORGE_KIND=github`. What differs:

- **The bot is a GitHub App**, not an account: its bot is `<slug>[bot]`, and the jobs pass the App's id and key to the engine, which mints and renews its tokens itself. [Tokens and secrets on GitHub](#tokens-and-secrets-on-github) says how to create it, and every token and secret below.
- **Your operator token** (`FORGE_TOKEN`, on your machine only) is a GitHub token with admin rights on the repository; see [below](#tokens-and-secrets-on-github).
- **Run it** with the App's id and key, so onboarding can check the App is installed and name the bot after it:

  ```
  export FORGE_KIND=github FORGE_URL=https://github.com FORGE_TOKEN=<operator token>
  go run ./cmd/harness onboard --app-id <App ID> --app-key-file <app>.private-key.pem --dry-run owner/repo
  go run ./cmd/harness onboard --app-id <App ID> --app-key-file <app>.private-key.pem owner/repo
  ```

- **Secrets**, on the repository or its organisation: `AI_BOT_APP_KEY`, `CLAUDE_CODE_OAUTH_TOKEN` and `HARNESS_REGISTRY_TOKEN` (see [below](#tokens-and-secrets-on-github)). Onboarding checks they exist, never creates them, and sets the variables `AI_BOT_APP_ID` and `HARNESS_BOT_LOGIN` (the App's bot) itself.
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
| `CLAUDE_CODE_OAUTH_TOKEN` | the Claude token agents run with | Actions **secret** | about a year |
| `FORGE_TOKEN` | your own token, as the operator, for `harness onboard` and `harness upgrade` | your shell only, never stored | as short as you like |

The commands below store secrets with the GitHub CLI, which reads the value from a file or a pipe and never prints it. Log it in once with `gh auth login` (an account that administers the repository). Replace `owner/repo` with the repository; for an organisation, `--org <org> --visibility all` (or `--visibility selected --repos <repo>,<repo>`) instead of `--repo` shares a secret with its repositories.

**1. The GitHub App** (once per account or organisation). Settings › Developer settings › GitHub Apps › **New GitHub App**:

- **GitHub App name**: for example `ai-harness`. Its slug, in the App's URL, makes the bot's login `<slug>[bot]`.
- **Homepage URL**: anything, for example this repository's URL.
- **Webhook**: untick **Active**. The harness reacts to Actions events, not webhooks.
- **Repository permissions**: **Contents**, **Issues** and **Pull requests** read and write; **Metadata** read (selected automatically). Nothing else: without **Workflows** the bot cannot change `.github/workflows`.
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

**4. `CLAUDE_CODE_OAUTH_TOKEN`.** The output of `claude setup-token` (one line, 108 characters, starting with `sk-ant-oat01-`). Run the command, then paste the token at the prompt, which does not echo it:

```
claude setup-token
gh secret set CLAUDE_CODE_OAUTH_TOKEN --repo owner/repo
```

**5. `FORGE_TOKEN`, your operator token.** Settings › Developer settings › Personal access tokens › **Fine-grained tokens** › **Generate new token**:

- **Resource owner**: the account or organisation that owns the repository.
- **Expiration**: short; onboarding and upgrades are occasional.
- **Repository access**: **Only select repositories**, the ones you onboard or upgrade.
- **Repository permissions**, read and write: **Administration** (rulesets), **Contents** (the onboarding branch), **Issues** (labels), **Pull requests** (the onboarding pull request), **Variables**, and **Workflows** (the pull request adds files under `.github/workflows`); read only: **Secrets** (onboarding checks the jobs' secrets exist); **Metadata** read is selected automatically.

Export it only in the shell you onboard from (`export FORGE_TOKEN=…`). The harness never stores it, and the jobs never see it: they act as the App.

## Offboarding

Delete `.gitea/workflows/harness.yaml`, `.gitea/workflows/agents.yaml` and `.ai-harness/`, remove `ai-bot` from the collaborators, and delete the registry file in `ai-harness`. Labels, boards and past comments can stay; they are inert without the workflows.

## ai-harness itself

`ai-harness` is onboarded by hand, because it is where the harness is built:
- its workflows run `harness-runner:main`, the latest image, so it always uses what it ships;
- `image.yaml` builds and publishes the image;
- its reconcile waits for a new image after engine changes.

`harness onboard --dry-run homelab/ai-harness` still checks its secrets, variables, protection, labels and boards.
