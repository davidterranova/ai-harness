# Plan: repositories bring their own runners and Claude (Inc 11)

Part of [gitea-harness.md](gitea-harness.md), where Inc 11 links here. Asked for on 2026-12-15.

## Why

After Inc 10, ai-harness keeps no record of the repositories that use it. Running the harness still depends on ai-harness and its operator in three ways:

| Coupling | Where it is today | Effect on an adopter |
|---|---|---|
| **Runners** | `runs-on` is fixed per platform in `internal/onboard/onboard.go` (`runners`): `agent` and `ubuntu-latest` on Gitea, and `harness-agent` and `harness-sync` on GitHub, which run on the operator's MacBook (G17). | A repository runs on our machines, or its owner has to edit generated workflows that `harness upgrade` overwrites. |
| **The runner image** | Jobs run in `git.cbx95.kitesize.fr/ai-bot/harness-runner:<tag>[-go]`, from a private registry. Pulling it takes `AI_BOT_TOKEN` on Gitea and `HARNESS_REGISTRY_TOKEN` (a token of `ai-bot`) on GitHub (G15). The image also carries the toolchain (`base` or `go`). | An adopter needs a credential from our Gitea, and any language other than Go needs a new image variant built here. |
| **Claude** | `CLAUDE_CODE_OAUTH_TOKEN` is written into the templates and the secrets check. The auth mode is in the catalog (`harness/claude.yaml`), so it is the same for every repository. Onboarding expects the `homelab` organisation's subscription token. | A repository cannot use an API key, and it uses our subscription unless its owner works out how to swap the secret. |

The goal: an onboarded repository uses ai-harness only as the **provider of harness capabilities** (the engine, the workflow catalog, the agents and prompts, and the pinned Claude Code CLI). It runs them on **its own runners**, with **its own Claude credential**, and its jobs and its developers pull new capabilities from a **public release** of ai-harness.

## Decisions (taken with David on 2026-12-15)

| # | Decision | Why |
|---|---|---|
| O1 | **The harness is installed on the repository's runner, not run from our image.** Each job starts with an install step: it downloads the pinned release's archive for the runner's OS and architecture (binary and catalog), checks it against the release's checksum file, and, in agent jobs, installs the Claude Code CLI version that release pins. There is no image or registry credential in the generated workflows. | Any runner that can reach the release can run the harness, and the toolchain is the repository's (its runner, its container, its setup steps), so a new language needs nothing from ai-harness. Rejected: keeping the image and making the registry configurable, because the toolchain would stay tied to image variants built here. |
| O2 | **A repository chooses its runners in `.ai-harness/project.yaml`** (`runners.agent`, `runners.sync`: labels, an optional container image, optional setup commands). The generated workflows are rendered from it, so `harness upgrade` keeps them. The default is `ubuntu-latest` for both jobs and no container. | Today the labels live only in generated files, which an upgrade overwrites. `project.yaml` is already the repository's own file and is read by every command. |
| O3 | **A repository chooses its Claude credential in `.ai-harness/project.yaml`** (`claude.auth`): `oauth_token`, a subscription token from `claude setup-token` in the secret `CLAUDE_CODE_OAUTH_TOKEN`, or `api_key`, an Anthropic API key in `ANTHROPIC_API_KEY`. `auth.mode` in `harness/claude.yaml` stays as the default (`oauth_token`). The engine passes only the chosen credential to `claude` and strips the other, because the CLI prefers `ANTHROPIC_API_KEY` when both are set. Bedrock, Vertex and gateways are out of scope. | Billing follows the repository's owner. These two modes need no change to the model aliases, the cost estimate or the CLI flags. |
| O4 | **The Claude Code CLI version is pinned once, in `harness/claude.yaml` (`cli.version`).** The install step reads it from the release. `image/Dockerfile` takes it as a build argument from that file, and a test checks that the two agree. | The CLI version is part of agent behaviour, like the prompts, so it ships with the catalog. Today it is only an `ARG` in the Dockerfile, which adopters no longer use. |
| O5 | **ai-harness becomes a public repository**, so its Gitea release pages serve the archives, the checksum file and `install.sh` without a token. The instance lets anonymous visitors read public repositories (`REQUIRE_SIGNIN_VIEW = expensive`, amended after the audit, iteration 3). Before the switch, the full history is audited for secrets and for operator details that should not be public. Changing the visibility is done by David by hand. | Runners and laptops fetch releases with no credential from us. It is also the simplest way to let others read the catalog and prompts they run. |
| O6 | **Image-mode repositories are moved by `harness upgrade`.** When `project.yaml` has no `runners`, the upgrade writes them from the old workflows: their `runs-on` labels, and for the `go` image, a public Go image as the agent container plus a setup step that installs `golangci-lint` at the version the image had. It sets `claude.auth: oauth_token`. The pull request says what it moved. | `homelab/cqrs` and the scratch repositories keep running on the same machines, and no one rewrites workflow files by hand. |
| O7 | **ai-harness itself is unchanged.** It keeps running in `harness-runner:main`, built by `image.yaml`, which stays in use for its own jobs (agents, onboarding requests, digest). Onboarded repositories no longer use the image. | ai-harness builds the harness and must run what it ships at every merge (D12). Moving it to install mode can come later, on its own. |
| O8 | **Agents run with whatever isolation the repository's runner gives.** The engine still strips the forge credentials from the agent's environment (`forge.TokenVars`). The docs recommend ephemeral runners or a container for the agent job, and say that an agent's shell commands run with the runner's access. | Our image used to put every job in a container. A bare self-hosted runner is the adopter's choice, but it must be an informed one. |

| O9 | **A download token, optional.** The Actions secret `HARNESS_DOWNLOAD_TOKEN` is a read-only token of the release host. When it is set, the install step sends it as `Authorization: token <value>` on the downloads of the harness release (`install.sh` itself, the archive and the checksum file), and nowhere else. It is given to the install step only, never to the job. Added at David's request on 2026-12-15. | The instance still requires sign-in until `REQUIRE_SIGNIN_VIEW` is relaxed in `local-k3s` (iteration 3), so anonymous downloads fail. The token keeps install mode working meanwhile, and stays useful for a host that is private for good. |

D3 ("engine in a container image, pinned by tag") and G15 and G17 (GitHub jobs on our runners, pulling our image) are amended in iteration 6: for onboarded repositories, the pinned release is the version the install step installs, and the runners are the repository's.

## Open questions

Each one is settled before the iteration that needs it. The default applies unless David decides otherwise.

- **Q1 (iteration 4). Integrity of the download.** The archive is checked against the checksum file, but both come from the same host. Default: when rendering the workflows, `harness onboard` and `harness upgrade` fetch the release's checksum file and write its SHA-256 into the workflows (`HARNESS_SHA256SUMS`). The install step refuses a checksum file that does not match. A host that serves a changed release is then caught, and the digest changes only with the version. Rendering fails when the release cannot be fetched.
- **Q2 (iteration 4). Cost of installing on every board-sync job.** Board sync runs on every issue event and every 15 minutes, and each run now downloads about 10 MB. Default: no cache at first. The install step reuses `$RUNNER_TOOL_CACHE/ai-harness/<version>` when it is there, which helps self-hosted runners, and we measure before adding `actions/cache`.
- **Q3 (iteration 4). Mirrors.** Default: the install step reads an optional Actions variable `HARNESS_DOWNLOAD_URL`, the base URL of a mirror that keeps the release layout (`<base>/<version>/<file>`). The checksum pin of Q1 still applies.
- **Q4 (iteration 3). What the audit may find.** If the history holds a secret, the secret is revoked first. Rewriting history is a separate decision for David. Operator details in the docs (hostnames, `kubectl` runbooks, the MacBook runners) are either moved to a private runbook or kept, as David chooses, item by item.

## Contract

### `.ai-harness/project.yaml`

Two new optional sections. When they are missing, the defaults below apply.

```yaml
claude:
  auth: oauth_token            # or api_key. The secret: CLAUDE_CODE_OAUTH_TOKEN or ANTHROPIC_API_KEY.

runners:
  agent:                       # the job that runs agents (agents.yaml)
    runs_on: [self-hosted, linux, x64]   # a label or a list of labels. Default: ubuntu-latest.
    container: golang:1.27-trixie        # optional: the image the job runs in, with the toolchain
    setup:                               # optional: commands run before the agents, in order
      - go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
  sync:                        # the board-sync job (harness.yaml)
    runs_on: ubuntu-latest
    container: ""              # optional
```

- `project.Config` gains `Claude.Auth` and `Runners`. `Validate` rejects an unknown auth mode, an empty label, and `setup` under `sync`.
- `claude.auth` replaces the catalog's mode for this repository's runs. The secret name follows from the mode. `auth.secret` in `harness/claude.yaml` is removed.
- A change to `runners` takes effect only when the workflows are re-rendered (`harness upgrade`). Reconcile reports a drift between `runners` and the workflow files as a note, never as a failure.
- **What the runner needs:** Linux or macOS on amd64 or arm64, with `sh`, `curl`, `tar`, `git`, and `sha256sum` or `shasum`. When `container` is set, the image needs the same. The agent job also needs the repository's toolchain, from `container`, from `setup`, or from the runner itself.

### The engine

- `agent.Claude` resolves the auth mode from the project config, then the catalog. `CheckToken` checks the prefix for the mode: `sk-ant-oat01-` for `oauth_token`, `sk-ant-api03-` for `api_key`. It never prints the value.
- The child environment of `claude` holds only the chosen credential. `ANTHROPIC_API_KEY` or `CLAUDE_CODE_OAUTH_TOKEN`, whichever is not chosen, is stripped, like `forge.TokenVars`.
- The run footer keeps its `~$` estimate in both modes. With `api_key` it is close to what the run is billed, and with `oauth_token` it is what the run would have cost at API prices. Budgets work the same in both modes.

### `install.sh`, a release asset

```
install.sh [--claude] [--prefix DIR] VERSION
```

- It downloads `harness_<VERSION>_<os>_<arch>.tar.gz` and `harness_<VERSION>_checksums.txt` from `${HARNESS_DOWNLOAD_URL:-<public release URL>}/<VERSION>/`. With `HARNESS_SHA256SUMS` set, it first checks the checksum file against it (Q1). It verifies the archive, then unpacks it into `<prefix>/ai-harness/<VERSION>/`. The default prefix is `$RUNNER_TOOL_CACHE` in a job and `~/.local/share` elsewhere. An installation already there is checked and reused.
- In a job (`GITHUB_PATH` and `GITHUB_ENV` set), it adds `bin` to the path and sets `HARNESS_HOME`. Elsewhere, it prints the two lines to add to a shell profile.
- With `--claude`, it installs the Claude Code CLI at the release's `cli.version` (`harness claude-version` prints it) with the official installer, and sets `DISABLE_AUTOUPDATER=1` and `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1` as the image did.
- With `HARNESS_DOWNLOAD_TOKEN` set (O9), it sends `Authorization: token <value>` on its harness downloads only, never to the Claude installer. The header goes in through a curl config on stdin or a file of mode 600, never on a command line, and the value is never printed.
- It exits non-zero and names the file when a download or a check fails. Nothing is left on the path.
- `release/package.sh` copies it into the release directory, `harness_<VERSION>_checksums.txt` lists it, and `publish.sh` and `upload.sh` upload it with the archives.

### Generated workflows

`harness.yaml` and `agents.yaml` keep their triggers, `if:` guards, concurrency and steps. What changes:

- `runs-on:` and `container:` come from `runners`. `container` is left out when empty. There are no `credentials:`.
- `env:` gains `HARNESS_VERSION: vX.Y.Z` and, under Q1, `HARNESS_SHA256SUMS`. The agent job passes the one Claude secret its `claude.auth` names.
- A first step, *Install the harness*, fetches `install.sh` from `${HARNESS_DOWNLOAD_URL}` (default: the public release URL) and runs it, with `--claude` in the agent job. In the agent job, `runners.agent.setup` follows as one step, before *Check out the repository*.
- `HARNESS_DOWNLOAD_TOKEN` (O9) is set in the `env:` of the install step only, never at job level, so `harness dispatch` and the agents never see it. The step sends it as a header on the `install.sh` fetch when it is not empty.
- No generated file names `harness-runner`, a registry credential or a fixed runner label. The one mention of the host is the default of `HARNESS_DOWNLOAD_URL` in the install step, the same URL as `install.sh`'s default (a test checks they agree).

### `harness onboard` and `/onboard` requests

- New flags: `--claude-auth oauth_token|api_key` (default `oauth_token`), `--runs-on-agent`, `--runs-on-sync` (default `ubuntu-latest`, comma-separated for several labels), `--agent-container`, and `--setup <cmd>` (repeatable). They are written into `project.yaml`.
- `--toolchain` and `--registry-user` are removed. Passing either fails with a message that names the removal and links [releases.md](../releases.md), as Inc 10 did for `--registry`.
- The `secrets` step checks the forge secret (`AI_BOT_TOKEN` on Gitea, `AI_BOT_APP_KEY` on GitHub) and the secret of the chosen `claude.auth`, and reports `HARNESS_DOWNLOAD_TOKEN` as optional (present, or absent with a note, never a to-do). It checks nothing else. `HARNESS_REGISTRY_TOKEN` and `RegistrySecret` go.
- With a `go.mod` and no `--agent-container`, the dry run adds a note: the agent runner must have Go, or set `--agent-container`.
- The request template gets the options `claude-auth`, `runs-on-agent`, `runs-on-sync`, `agent-container` and `setup`, and loses `toolchain`. `image-tag` is renamed `version`, and `image-tag` stays accepted with a note in the reply.

### `harness upgrade`

- `--toolchain` is removed, like the onboarding flag. `--image-tag` is renamed `--version`, and `--image-tag` stays accepted as an alias for one release.
- When `project.yaml` has no `runners`, the upgrade migrates the repository (O6) and changes `project.yaml` even without `--latest-workflows`. The report lists each moved setting.
- The target release must be the first one with install mode or later. An older target keeps refusing, as G16 does.

## Audit before going public (iteration 3, 2026-12-15)

What was scanned: a mirror clone of every ref the server holds (577 commits, 136 pull request refs, 14 tags, including the `archive/*` tags and their deleted pilot records), every historical blob (1620), every commit message, the bodies of the 206 issues and pull requests and their 403 comments, and the job logs of 26 recent agent, onboarding and board-sync jobs. The tools were `gitleaks` on the history and the logs, plus a pattern scan for Anthropic, GitHub, AWS and Slack tokens, private key bodies, `token|password|secret = <long value>` assignments, and 40-hex strings that are not objects of the repository (the shape of a Gitea token).

### Secrets

**None found.** `gitleaks` flags two test fixtures: a `-----BEGIN RSA PRIVATE KEY-----` header with no body (`internal/forge/config_test.go`) and `githubSecret = "github-operator-secret-value"` (`internal/onboardreq/service_test.go`). Every 40-hex string in the history, the issues and the comments is a git object id: a commit, a blob in a test, or a patch's `from`/`to` in a CI handoff. The sampled job logs hold no credential. Actions masks the secrets (`***`), and the engine hides tokens. Nothing has to be revoked.

The log scan is a sample. There are 4,171 Actions runs, and their logs become readable with the repository, including agent transcripts.

### Blocker: the instance does not serve anonymous users

`git.cbx95.kitesize.fr` requires sign-in for every page and API call: `/explore/repos` redirects to the login page, and the API answers `403 Only signed in user is allowed to call APIs`. That is Gitea's `REQUIRE_SIGNIN_VIEW`. A public repository there is still not downloadable without a token, so O5 as written does not give token-free downloads. Two more things would have to change:

- the instance setting, which is managed by Flux in `local-k3s`: `REQUIRE_SIGNIN_VIEW = false`, or `expensive`, which still keeps anonymous users off the costly pages. Every public repository and user profile of the instance then becomes readable by anyone;
- the `homelab` organisation, which is private today. A public repository in a private organisation is not visible to anonymous users.

The host resolves publicly and answers on its public address, so runners outside the LAN can reach it once anonymous access is on. Only a live run from outside proves it (AC8). Every runner of every adopter would then depend on the homelab being up.

### Personal and operator details that become public

| What | Where | Can it be removed? |
|---|---|---|
| A personal email as commit author | 354 commits authored as `davidp.terranova@gmail.com`; the rest use Gitea noreply addresses | Only by rewriting history: new commit ids for every branch, tag and pull request ref, and every clone breaks. |
| The LAN address of the Gitea host (`192.168.0.132`) | `docs/usage.md` (macOS local network note), `internal/forge/gitea/gitea_test.go`, issue #40, 81 places in history | At `main`, by replacing it with a documentation address (`192.0.2.10`). It stays in history. |
| Homelab layout: machine names (ThinkCentre, pi5, MacBook, Colima), `local-k3s`, `kubectl` runbooks that mint the bot's token in the Gitea pod | 8 files at `main` (`docs/onboarding.md`, `docs/usage.md`, `docs/releases.md`, the plans, `.gitea/workflows/agents.yaml`, `internal/onboard/onboard.go`), hundreds of places in history and in job logs (`macbook` runner name and labels) | At `main`, by moving the runbooks to `local-k3s` and keeping a generic step here. Iteration 4 removes the runner names from `onboard.go` anyway. It stays in history. |
| Home directory paths (`/Users/davidterranova/...`) | 76 places in history (pilot records) | No; it names the account that already owns the repository. |
| The onboarded repositories | `homelab/cqrs`, `davidterranova/ai-harness-scratch` in the deleted `projects/` files and in issues | Low impact. |

### Decisions (taken with David on 2026-12-15)

David chose **A1**: ai-harness is public on our instance.

- `homelab` and `homelab/ai-harness` were switched to public on 2026-12-15. Every other repository stays private.
- Anonymous read needs `REQUIRE_SIGNIN_VIEW = expensive` in `local-k3s` (`infrastructure/gitea/gitea-helmrelease.yaml`, runbook `tasks/gitea-forge.md` item 7.4), in a pull request David merges. Until Flux applies it, the repository is visible only to signed-in users.
- B takes the default: the personal email stays in history.
- C: the LAN address at `main` is replaced by a generic private address (`docs/usage.md`, the Gitea adapter's test). The `kubectl` runbooks stay until David decides whether they move to `local-k3s`.

The options as they were put:


- **A. Token-free downloads.** Either (1) keep O5 and open the instance to anonymous readers (`REQUIRE_SIGNIN_VIEW` off or `expensive` in `local-k3s`, `homelab` public, then ai-harness public), or (2) amend O5: ai-harness stays private, and the release job also publishes the archives, the checksum file and `install.sh` to a public, binary-only repository on GitHub, which is reachable from any runner and independent of the homelab. Recommended: (2). It needs no change to the instance, no history rewrite, and exposes none of the details above. Its cost is a GitHub token in the release job.
- **B. The personal email in history** (only with A1). Recommended: accept it, since a rewrite breaks every clone and pull request ref.
- **C. Operator details at `main`** (only with A1). Recommended: replace the LAN address and move the `kubectl` runbooks to `local-k3s` in this iteration.

## Iteration 6 runbook

The release is cut from `main` (`cut.yaml`, then `release.yaml` tags the merge commit), and onboarding and upgrades accept only a release, `v0.14.0` or later. So the live criteria (AC1 live, AC7's download, AC8, AC9) can only be checked after `feat/own-runtime` has merged into `main` and `v0.14.0` is out. Steps marked **David** need his credentials or his merge.

### A. Before the feature branch merges

1. **David** merges #210 (iteration 5).
2. **David** runs `make test-claude-it` with his local Claude login: `harness/claude.yaml` changed in iterations 1 and 2, and CI cannot run it.
3. AC6, AC10 and AC11 are checked and ticked on `feat/own-runtime`. D3, G15 and G17 are amended in this iteration.
4. The feature branch merges into `main` before the live checks (R1).

### B. Release `v0.14.0`

1. Run the `cut` workflow with `v0.14.0`. **David** merges the `chore(release): v0.14.0` pull request. `release.yaml` tags it, and `image.yaml` publishes the image, the four archives, `install.sh` and the checksum file.
2. Check the release: `install.sh` is on the release page and listed in `harness_v0.14.0_checksums.txt`. On the operator's Mac, `HARNESS_DOWNLOAD_TOKEN=<token> sh install.sh --prefix "$TMPDIR/h" v0.14.0` installs it, and its `harness version` prints `v0.14.0`.

### C. The download token (O9), while the instance requires sign-in

1. **David** mints a read-only token of `ai-bot` for downloads and stores it without printing it (`TEA_LOGIN` is his `tea` login):

   ```
   T=$(kubectl -n gitea exec deploy/gitea -c gitea -- gitea admin user generate-access-token \
         --username ai-bot --token-name "harness-download-$(date +%s)-$RANDOM" \
         --scopes read:repository --raw | tr -d '\r\n')
   echo "token length: ${#T}"
   [ ${#T} -eq 40 ] && printf '{"data":"%s"}' "$T" | tea api --login "$TEA_LOGIN" -X PUT orgs/homelab/actions/secrets/HARNESS_DOWNLOAD_TOKEN -d @- && echo "stored on homelab"
   [ ${#T} -eq 40 ] && printf '%s' "$T" | gh secret set HARNESS_DOWNLOAD_TOKEN --repo davidterranova/ai-harness-scratch && echo "stored on the GitHub scratch repository"
   unset T
   ```

   The organisation secret covers `homelab/ai-harness` (its onboarding requests read the checksum file) and `homelab/cqrs`. A Gitea repository outside `homelab` gets it as a repository secret.
2. Once David merges `local-k3s`'s `feat/gitea-anonymous-read` and Flux applies it, the token is no longer needed. Then AC7's anonymous `curl` is checked, and the secrets can be deleted.

### D. Moving the image-mode repositories (AC9)

Run with the `v0.14.0` binary (step B2) and an operator token, never stored:

1. `homelab/cqrs`: `harness upgrade --dry-run homelab/cqrs`, then without `--dry-run`. In its pull request, check that `runs-on: agent` is kept, the agent container is `golang:1.27-trixie`, golangci-lint is installed by `setup`, and `claude.auth` is `oauth_token`. The setup downloads golangci-lint's install script from `raw.githubusercontent.com`: before merging, check that the `agent` runners (ThinkCentre, MacBook) reach it, for example with `curl -fsSI https://raw.githubusercontent.com/golangci/golangci-lint/v2.15.0/install.sh` from a job on each. **David** merges. Then run `/ai ask` and one small ticket through In Progress to a pull request. Both run links go in AC9.
2. `davidterranova/ai-harness-scratch` (GitHub): `FORGE_KIND=github FORGE_URL=https://github.com harness upgrade --bot 'ai-harness-cbx95[bot]' davidterranova/ai-harness-scratch`, with a GitHub operator token in `FORGE_TOKEN`. It keeps `harness-agent` and `harness-sync`, the MacBook runners. Merge, then the same two runs. Its `HARNESS_REGISTRY_TOKEN` secret can then be deleted.

### E. Running with nothing from the homelab but the release (AC8, AC1 live)

1. **GitHub-hosted runners.** On the GitHub scratch repository, set `runners.agent.runs_on` and `runners.sync.runs_on` to `ubuntu-latest` in `.ai-harness/project.yaml`, then `harness upgrade --version v0.14.0` re-renders the workflows (iteration 5). Merge, then `/ai ask` and a ticket to a pull request. The jobs reach the release over the internet with `HARNESS_DOWNLOAD_TOKEN`, or anonymously after C2.
2. **A Gitea repository onboarded fresh**, which checks the onboarding path end to end: create `davidterranova/harness-adopter`, a small Go repository with tests (R2), then an `/onboard` request in ai-harness for it, with `runs-on-agent: agent`, `runs-on-sync: ubuntu-latest` and `claude-auth: oauth_token`. `/onboard apply`, merge, then `/ai ask` and a ticket.
3. **`api_key`**: waived (R3). The tests of iteration 1 cover it; a live run waits for an API key.

### F. Closing

Tick AC1 and AC7 to AC10 with their links, record any waiver, set this row to done, and update the README's status line. The feature branch is then complete. Fixes found in B to E ship as `v0.14.x` from `main`.

### Questions for David (answered 2026-12-15)

David's answers: **R1** yes, the feature branch merges before the live checks; **R2** `davidterranova/harness-adopter`; **R3** no API key, so AC1's live `api_key` run is waived.


- **R1. How the feature branch reaches `main`.** Recommended: merge #206 once AC2 to AC6, AC10 and AC11 are ticked, with AC1 (live), AC7's download, AC8 and AC9 recorded as checks that run after the release, and fixes shipped as `v0.14.x`. The alternative is a release built from the feature branch, which the release tooling does not support: it tags `main`, and the version guard refuses anything but `vX.Y.Z`.
- **R2. Which Gitea repository to onboard fresh for E2.** Recommended: a new small Go repository, `davidterranova/harness-adopter`. `forge-scratch` belongs to the conformance suite, whose issues would become tickets, and `harness-sandbox` holds the Inc 0 spike's workflows.
- **R3. The `api_key` live run.** Is an Anthropic API key available for one run? If not, AC1's `api_key` part is waived, and the tests cover it.

## Acceptance criteria

- [ ] **AC1** A repository's `claude.auth` decides which credential its agents get. Verified by table-driven tests in `internal/agent` and `internal/dispatch`: only the chosen variable reaches the child environment, `CheckToken` rejects the other mode's prefix, and `project.yaml` validation rejects an unknown mode. Also verified by one live run with each mode (`oauth_token` on the Gitea scratch repository, `api_key` on the GitHub one), or waived by David for `api_key` if no key is available. The live `api_key` run is waived by David (R3, 2026-12-15).
- [x] **AC2** Generated workflows hold no image, registry credential or fixed runner label, and follow `runners`. Verified by render tests in `internal/onboard` across both platforms and the `runners` and `claude` settings, and by `git grep -n -e harness-runner -e HARNESS_REGISTRY_TOKEN -e RunsOnAgent internal/onboard/templates`, which returns nothing. Done in iteration 4 (#211): `internal/onboard/installmode_test.go`, and the `git grep` returns nothing.
- [x] **AC3** `install.sh` installs a release and refuses a bad one. Verified by tests in `internal/release` with a fake `curl`: the right archive for each OS and architecture, a checksum mismatch, a `HARNESS_SHA256SUMS` mismatch, reuse of an existing install, `GITHUB_PATH` and `GITHUB_ENV` written, and `--claude` installing `cli.version`. Done in iteration 2 (#209): `internal/release/install_test.go`; the download token in iteration 4 (#211).
- [x] **AC4** The Claude Code CLI version has one source. Verified by a test that reads `harness/claude.yaml` and `image/Dockerfile`, and by `image.yaml` passing the build argument. Done in iteration 2 (#209): `internal/release/claudepin_test.go`.
- [x] **AC5** Onboarding checks only the secrets the repository's settings need, writes `claude` and `runners` into `project.yaml`, and fails on `--toolchain` and `--registry-user` with a pointer to the release notes. Verified by tests in `internal/onboard`, `internal/onboardreq` and `cmd/harness`. Done in iteration 4 (#211): `internal/onboard`, `internal/onboardreq`, `cmd/harness/removed_test.go`.
- [x] **AC6** `harness upgrade` moves an image-mode repository to install mode and keeps its runners. Verified by a test in `internal/upgrade` on the in-memory forge, starting from the workflows `v0.13.0` renders, for the `base` and `go` images on both platforms, with and without `--dry-run`.
- [ ] **AC7** ai-harness is public, and a release is downloaded with no credential. Verified by the audit record in this plan (iteration 3), and by `curl -fsSLO <public URL>/<version>/install.sh` from a machine with no token.
- [ ] **AC8** A repository runs the harness with nothing from the homelab but the public release. Verified live after the release: on GitHub, the scratch repository on `ubuntu-latest` (GitHub-hosted) with its own Claude secret, where `/ai ask` is answered and a ticket in In Progress gets a pull request; on Gitea, the scratch repository on its own runner label, with the same checks. The runs are linked here.
- [ ] **AC9** `homelab/cqrs` and the GitHub scratch repository are moved by `harness upgrade`, and a ticket runs afterwards. Verified by the upgrade pull requests and one run on each, linked here.
- [x] **AC10** The docs describe the new model. [onboarding.md](../onboarding.md) covers runners, the install step, the Claude modes and the runner requirements, with O8's warning. [usage.md](../usage.md) covers `claude.auth` and `runners`. [releases.md](../releases.md) has an Unreleased entry saying what an upgrade changes in an onboarded repository. [gitea-harness.md](gitea-harness.md) amends D3, and [forges.md](forges.md) amends G15 and G17. Done: `docs/onboarding.md` (runners, the install step and its requirements, both Claude modes, the download token, the isolation warning under "Isolation"), `docs/usage.md` ("Claude credential", "Runners"), the Unreleased entries of `docs/releases.md` (iterations 1, 2, 4 and 5), and the amendments of D3, G15 and G17 (iteration 6).
- [x] **AC11** `make check` passes on every iteration branch and on the feature branch before it merges. Done: CI (`ci / test`, which runs `make check`) passed on each iteration's pull request (#207 to #212); the feature branch's own run is on #206.

## Iterations

| # | What | Files | Depends on | Done when |
|---|---|---|---|---|
| 1 | Claude credential per repository | `internal/project`, `internal/agent` (`agent.go`, `claude.go`), `internal/dispatch`, `cmd/harness/main.go`, `harness/claude.yaml`, the `secrets` step of `internal/onboard` with `--claude-auth`, the secret in both templates (+ tests), `docs/usage.md` | — | AC1 (tests) |
| 2 | Install script and Claude CLI pin | `release/install.sh`, `release/package.sh`, `release/publish.sh`, `release/upload.sh`, `internal/release` (+ tests), `harness/claude.yaml` (`cli.version`), `harness claude-version`, `image/Dockerfile`, `.gitea/workflows/image.yaml` (a patch for a maintainer, per D13) | — | AC3, AC4 |
| 3 | Audit, then make ai-harness public | an audit record in this plan, fixes it calls for in the docs, then David switches the visibility | — | AC7 (the audit; the download is checked after iteration 6's release) |
| 4 | Runners in `project.yaml`, install-mode workflows | `internal/project`, `internal/onboard` (templates, `Render`, flags, removals), `internal/onboardreq` and its request template, `cmd/harness/onboard.go` (+ tests), `docs/onboarding.md` | 1, 2 | AC2, AC5 |
| 5 | Upgrade moves image-mode repositories | `internal/upgrade`, `cmd/harness/upgrade.go` (+ tests), `docs/onboarding.md#upgrading`, `docs/releases.md` | 4 | AC6 |
| 6 | Release, live runs, migrations | cut the release, D3, G15 and G17 amended, the live runs and upgrade pull requests linked here | 3, 4, 5 | AC1 (live), AC7, AC8, AC9, AC10 |

Iterations 1, 2 and 3 are independent. Iteration 4 needs the auth setting (1) and the install script (2). Iteration 6 needs the repository to be public (3) before a runner outside the homelab can download a release.

## Status

| # | What | Branch | Status | PR |
|---|---|---|---|---|
| 0 | This plan | `feat/own-runtime` | in review | #206 |
| 1 | Claude credential per repository | `feat/own-runtime-1-claude-auth` | done | #207 |
| 2 | Install script and Claude CLI pin | `feat/own-runtime-2-install` | done | #209 |
| 3 | Audit, then make ai-harness public | `feat/own-runtime-3-audit` | done | #208 |
| 4 | Runners in `project.yaml`, install-mode workflows | `feat/own-runtime-4-workflows` | done | #211 |
| 5 | Upgrade moves image-mode repositories | `feat/own-runtime-5-upgrade` | done | #210 |
| 6 | Release, live runs, migrations | `feat/own-runtime-6-release` | in progress | #212 |

## Branch rules

- `feat/own-runtime` is the feature branch. Its draft pull request into `main` follows progress. Each iteration branches from it as `feat/own-runtime-<n>-<topic>` and targets it.
- An iteration's first commit sets its Status row to `in progress` with its branch.
- Every iteration meets the bar of [CLAUDE.md](../../CLAUDE.md): tests on the in-memory forge, `make check`, and the docs in the same change. Changes under `.gitea/` go to a maintainer as a patch (D13).
- Until the release of iteration 6, onboarded repositories keep running their image-mode workflows: nothing here changes a repository before it upgrades.
- The feature branch merges into `main` once every acceptance criterion is ticked or waived by David.
