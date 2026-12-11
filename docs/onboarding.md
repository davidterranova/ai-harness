# Onboarding a repository

`harness onboard` prepares a Gitea repository for the harness in one command, then opens one pull request. Merging that pull request switches the harness on. How to work with it afterwards is in [usage.md](usage.md).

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
| `--image-tag` | the engine's `harness version` | The harness release the repository pins. |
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

The repository runs the image tag pinned in its two workflow files. To upgrade:

1. tag a release of `ai-harness` (`vX.Y.Z`), which publishes `harness-runner:vX.Y.Z` and `vX.Y.Z-go`;
2. change the tag in `.gitea/workflows/harness.yaml` and `agents.yaml` of the repository, by hand, or by deleting them and running `harness onboard --image-tag vX.Y.Z` again for a new onboarding pull request.

New workflow versions arrive with the image. To use one, raise `workflows.enabled` in `.ai-harness/project.yaml`. To add a workflow, such as `bug` (from `v0.7.0`), add it to `workflows.enabled` and add its issue template, `.gitea/ISSUE_TEMPLATE/bug.md`; the next reconcile creates its labels and board.

Since `v0.9.0`, the runner image is built for amd64 and arm64. The workflows `harness onboard` writes send agent runs to `runs-on: agent` (the MacBook and the ThinkCentre; a repository outside the Gitea org `homelab` only gets the ThinkCentre, the Mac runner being registered to that org) and board sync to `runs-on: ubuntu-latest` (any cluster runner). The `v0.9.0` templates wrote `runs-on: amd64` for agent runs; change it to `agent` to use the Mac too. Earlier releases are arm64-only: `harness onboard` refuses an `--image-tag` before `v0.9.0`, and a repository onboarded earlier has `runs-on: arm64` in both workflows. Keep those lines until it pins `v0.9.0`; then change them to match, or keep them to stay on the Pi.

From the release after `v0.9.x` (Inc 9), the workflows `harness onboard` writes set `FORGE_KIND`, `FORGE_URL`, `FORGE_REPO` and `FORGE_TOKEN` instead of `GITEA_URL`, `GITEA_REPO` and `GITEA_TOKEN`. A repository onboarded earlier needs no change: the engine reads each `FORGE_*` variable, then its `GITEA_*` name, and the kind defaults to Gitea. It also strips both token names from what agents and their checks see.

Since `v0.6.0`, `agents.yaml` passes the kill switch to the engine: a repository onboarded earlier needs the line `HARNESS_PAUSED: ${{ vars.HARNESS_PAUSED }}` under `env:` when it moves to `v0.6.0`, or `HARNESS_PAUSED` has no effect there.

## Offboarding

Delete `.gitea/workflows/harness.yaml`, `.gitea/workflows/agents.yaml` and `.ai-harness/`, remove `ai-bot` from the collaborators, and delete the registry file in `ai-harness`. Labels, boards and past comments can stay; they are inert without the workflows.

## ai-harness itself

`ai-harness` is onboarded by hand, because it is where the harness is built:
- its workflows run `harness-runner:main`, the latest image, so it always uses what it ships;
- `image.yaml` builds and publishes the image;
- its reconcile waits for a new image after engine changes.

`harness onboard --dry-run homelab/ai-harness` still checks its secrets, variables, protection, labels and boards.
