# Release notes

What each release of ai-harness requires of an onboarded repository, newest first. To upgrade, follow [Upgrading](onboarding.md#upgrading) and apply every entry between the release the repository pins and the target release. An entry that says "no change needed" was checked.

A change that needs action in onboarded repositories adds an entry here, under the unreleased heading; the heading is renamed when the release is made.

**How a release is made.** A maintainer opens a release pull request that bumps `Version` in `internal/version/version.go` and renames the unreleased heading of this file to `## vX.Y.Z`. Merging it into `main` is the release, with nothing else to do by hand:

1. CI tags the merge commit `vX.Y.Z` (`release/tag.sh`). It refuses a version that is not `vMAJOR.MINOR.PATCH` or not above the highest tag, and does nothing when the tag exists.
2. The tag publishes the runner image `harness-runner:vX.Y.Z` and, in the release job, one archive per target (`harness_vX.Y.Z_<os>_<arch>.tar.gz` for darwin/arm64, linux/arm64 and linux/amd64) with a checksum file (`harness_vX.Y.Z_checksums.txt`). It stops before publishing when the tag differs from `Version`, or when this file has no `## vX.Y.Z` section.
3. The release `vX.Y.Z` on the ai-harness release page holds the archives and the checksums. Its description is the body of the `## vX.Y.Z` section below, then a changelog: the pull requests merged into `main` since the previous release, leaving out `test`, `chore` and `docs` titles.

Rerunning a failed release job completes the same release.

## Unreleased (next after v0.12.0)

- **Releases publish downloadable archives.** Each release has a page with `harness_vX.Y.Z_<os>_<arch>.tar.gz` for darwin/arm64, linux/arm64 and linux/amd64, a SHA-256 checksum file, and a description with these notes and a changelog, so the binary no longer has to be built from a checkout ([Upgrading](onboarding.md#upgrading)). Merging the release pull request tags and publishes it. No change needed in onboarded repositories.
- **Workflow `feature@8`: the `fix_part_opened` event.** `feature@8` is `feature@7` plus a move from In Review to Split that only the engine makes, with the new `fix_part_opened` event; a person's move by label is reverted. The engine raises it when the reviewer requests changes on a ticket's own parent pull request and a blocking finding concerns the code: it opens a fix part and moves the ticket to Split ([usage](usage.md#a-split-with-a-parent-branch-feature7)). A person's `/ai fix <what>` or request-changes review on that pull request opens a fix part too, instead of sending the ticket to In Progress. It also pushes the trunk merged into the parent branch, trunk CI files included. Otherwise a `feature@8` ticket behaves like `feature@7`. It is opt-in: raise `workflows.enabled` to `feature@8` in `project.yaml`, or move a ticket with `/ai migrate feature@8`. `feature@4` to `feature@7` and their tickets are unchanged. No change needed otherwise.
- **The implementer can rewrite a pull request's description in a later round.** A review that asked only for a change to the description (for example a list of breaking changes on a `feature@7` parent pull request) used to end the rework round in `ai/failed`, "the agent finished without changing any file". The implementer now sees the description and may end its report with a `PR_DESCRIPTION:` block, which the engine writes to the pull request ([usage](usage.md#the-review)). The bot edits the description through the API, with the access it already has to open pull requests. No change needed.
- **A ticket can go over its budget when a person asks.** The commands that start a ticket's agent take `--budget <usd>`, the ticket's new cap from then on: `/ai retry --budget 15` after "Ticket budget reached" ([usage](usage.md#ticket-budget)). The engine accepts a recorded budget only when the command it names asks for that amount and its author may command agents. A command can give a ticket at most $50 (`defaults.max_ticket_budget_usd` in `harness/claude.yaml`). A repository can set its own ceiling with `limits.max_ticket_budget_usd` in `project.yaml`, 0 for none, but only once it runs this release: older releases reject the field and stop. No change needed otherwise.
- **A model alias for Claude Fable 5.2.** `harness/claude.yaml` adds `xstrong` (`claude-fable-5-2`), for one run (`/ai retry --model xstrong`) or as an agent's model in `project.yaml`. No agent uses it by default. It costs twice Opus's price per token, and the subscription token behind `CLAUDE_CODE_OAUTH_TOKEN` must give access to it. No change needed.
- **ai-harness keeps no registry of the repositories that use it** ([Inc 10](plans/no-registry.md)). No change is needed in onboarded repositories, which never read it. For operators:
  - `projects/` is gone. `harness onboard` writes nothing to your checkout, and `/onboard apply` opens no registry pull request in ai-harness: onboarding is one pull request, in the target.
  - `harness upgrade --all` is removed: run `harness upgrade <owner>/<repo>` for each repository. `--registry` is removed from `onboard`, `upgrade`, `digest` and `workflows`; passing it fails with a pointer here.
  - `harness digest` and `harness workflows` cover the repository they run in (`FORGE_REPO`). The weekly digest in ai-harness reports ai-harness only; a repository that wants its own copies `.gitea/workflows/digest.yaml`.
  - `harness upgrade` checks the repository's open tickets first, also with `--dry-run`, and stops when one is pinned to a workflow version the target release removes ([Upgrading](onboarding.md#upgrading)). This replaces the check ai-harness CI ran across registered repositories (D10).
  - An `onboard/<owner>__<repo>` registry pull request still open in ai-harness can be closed without merging.

## v0.12.0

- **Parts close when their pull request merges into a branch other than the default one.** The platform closes a ticket only when a pull request that says `Closes #n` merges into the default branch, so the engine closes a part itself (it moves to Done and its parent is checked). The workflow `harness onboard` and `harness upgrade` write has a new `pull_request: closed` trigger that runs `harness sync-pull`. A repository without it needs to run `harness upgrade` and apply the new `harness.yaml`; until then the reconcile (every 15 minutes) closes the part.
- **Workflow `feature@7`: a split ticket gets a parent branch and a pull request.** It is available with the image, and raising `workflows.enabled` to it is optional (`feature@4` to `feature@6` and their tickets keep today's behaviour; `bug@1` is unaffected). With it, `/ai approve` on a split makes a parent branch with a plan and a draft pull request, the parts merge into that branch, and the ticket goes to In Review when its parts are done ([usage](usage.md#a-split-with-a-parent-branch-feature7)). It needs the `pull_request: closed` trigger above, and the bot needs to be able to push branches and open pull requests through the API (a branch protection rule that covers `feature/*` stops an approval).
- **`/ai ask` in line comments of a pull request.** The agents workflow has a new `pull_request_review_comment: created` trigger, which starts a run when someone comments on a line of a diff ([usage](usage.md#ask-on-a-line-of-a-pull-request)). A repository without it needs to run `harness upgrade` and apply the new `agents.yaml`; until then a line command is answered only when another event starts a run on the pull request (a submitted review, a comment in the conversation). On Gitea the answer goes in the conversation, quoting the file and line; on GitHub it is a reply in the line's thread.
- **`/ai ask` in a pull request reads the change.** In the conversation of an open pull request, `/ai ask` runs the assistant on the pull request's head branch, with the pull request, its linked ticket and the earlier comments in the task. No change needed.
- **Agents draw Mermaid diagrams.** The refiner, the architect and the implementer add a Mermaid diagram where it helps, and the reviewer checks the docs diagrams a change affects ([usage](usage.md)). No change needed.

## v0.11.0

- **Effort per agent, and model and effort per run.** Agents can set `effort` in their definition (the refiner and the architect run at `high`), and the commands that start an agent take `--model` and `--effort` for one run ([usage](usage.md#comment-commands)). No change needed.
- **Agents get whole comments.** A comment reached an agent cut at 2000 bytes, so a refiner's long batch of questions lost its last ones. Comments now reach agents whole up to 12000 bytes, and the refined ticket and the design up to 32000. No change needed.

## v0.10.0

- **`runs-on: agent` for agent runs.** The workflows `harness onboard` writes send agent runs to `runs-on: agent` (the MacBook and the ThinkCentre; a repository outside the Gitea org `homelab` only gets the ThinkCentre, the Mac runner being registered to that org) and board sync to `runs-on: ubuntu-latest` (any cluster runner). A repository on the `v0.9.0` templates has `runs-on: amd64` for agent runs: change it to `agent` to use the Mac too, or keep it.
- **`FORGE_*` variables (Inc 9).** The workflows `harness onboard` writes set `FORGE_KIND`, `FORGE_URL`, `FORGE_REPO` and `FORGE_TOKEN` instead of `GITEA_URL`, `GITEA_REPO` and `GITEA_TOKEN`. A repository onboarded earlier needs no change: the engine reads each `FORGE_*` variable, then its `GITEA_*` name, and the kind defaults to Gitea. It also strips both token names from what agents and their checks see.
- **`harness onboard` and `harness upgrade` refuse a release before this one (Inc 9).** The workflows they write need an engine that reads `FORGE_*` and has `harness clone`, which `v0.9.0` has not. Repositories already on `v0.9.0` keep their workflows and need no change.
- **`harness clone` in the generated workflows (Inc 9).** The workflows `harness onboard` and `harness upgrade` write clone the repository with `harness clone`, which keeps the bot's credentials out of the shell and the checkout, instead of a `git clone` step with the token in a header. No change needed: the earlier step keeps working, and `harness upgrade` brings the new one.
- **Workflow `feature@6`** (with the architect agent) is available with the image. Raising `workflows.enabled` to it is optional.
- **CI changes are handed over as a patch.** The engine still never pushes an agent's change under `.gitea/` or `.github/`; it now puts it in the pull request as a patch for you to apply, and says on the ticket when it closes if a merged pull request's CI changes never reached the default branch ([usage](usage.md#review-and-merge)). No change needed.

## v0.9.0

- **`runs-on` and multi-architecture images.** The runner image is built for amd64 and arm64. The workflows `harness onboard` writes use `runs-on: amd64` for agent runs and `runs-on: ubuntu-latest` for board sync. Earlier releases are arm64-only: `harness onboard` refuses an `--image-tag` before `v0.9.0`, and a repository onboarded earlier has `runs-on: arm64` in both workflows. Keep those lines until it pins `v0.9.0`; then change them to match, or keep them to stay on the Pi.

## v0.8.1

- **`feature@1` to `feature@3` are retired.** A repository whose `workflows.enabled` names one of them must raise it to `feature@4` or later **before** it pins `v0.8.1`. Otherwise the configuration is rejected as "not in the catalog".

## v0.8.0

- No change needed.

## v0.7.0

- **The `bug` workflow is available.** It is optional. To use it, follow [adding a workflow](onboarding.md#upgrading).

## v0.6.0

- **`HARNESS_PAUSED` in `agents.yaml`.** `agents.yaml` passes the kill switch to the engine: a repository onboarded earlier needs the line `HARNESS_PAUSED: ${{ vars.HARNESS_PAUSED }}` under `env:` when it moves to `v0.6.0`, or `HARNESS_PAUSED` has no effect there.
