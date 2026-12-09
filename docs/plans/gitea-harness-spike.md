# Inc 0 spike: platform findings

Date: 2026-12-08. Gitea 28.4.0, `gitea-runner` 5.2.3 (2 runners × capacity 2, arm64). Sandbox: `davidterranova/harness-sandbox` (private, default branch `spike`). Probe workflows and scripts are in that repo under `.gitea/`. Evidence is in its Actions runs and in issue #1 and PR #2.

## Results

| # | Assumption | Result | Evidence |
|---|---|---|---|
| A1 | Claude Code runs headless on the arm64 runners with a token from a secret | **Yes** | Run 38: native installer on `aarch64` in about 8 s, Claude Code 2.1.339, `claude -p … --output-format json` answered with the user secret `CLAUDE_CODE_OAUTH_TOKEN`. The JSON has `usage` and `total_cost_usd` (F9). |
| A2 | Issue, comment, PR and review events trigger workflows with the fields we need | **Yes, with differences** (F2, F3, F4, F8) | Issue opened, comment created, labels (run 20), PR opened (31), review by `ai-bot` (32), PR merged (33), and the issue closed by `Closes #1` (34) |
| A3 | Runs are triggered by actions done with the bot PAT, and not by actions done with the per-job token | **Yes** | `/relabel`: `spike/by-bot` started a run with sender `ai-bot`; `spike/by-job` started none |
| A4 | The bot token can create boards and columns, add an issue to a column and move it | **Yes** | api-probe run 17: project, columns, add (201), move (204), list |
| A4b | Exclusive scoped labels stay exclusive through the API | **Yes** | `status/todo` then `status/in-progress` leaves only `status/in-progress` |
| A4c | `workflow/feature@2` labels work as an exclusive scope; issue templates apply labels | **Yes** | `workflow/feature@2` then `workflow/bug@1` leaves only `workflow/bug@1`. Issue #3, created from the Bug template in the UI, got `workflow/bug`. |
| A4d | A repository board refuses another repo's issue | **Yes** | HTTP 404 `issue does not exist [… repo_id: 2 …]` |
| A5 | `concurrency:` keeps one run per issue at a time | **Yes, but queued runs are dropped** (F1) | runs 4, 7, 10, 21–23, 26 cancelled |
| A6 | A job in repo X can pull a private image from `ai-harness`'s registry | **Yes** (checked in Inc 2) | `harness-sandbox` run 90 pulled `ai-bot/harness-runner:main` with the bot's `read:package` token and ran Claude in it |

## Findings that change the design

- **F1. Events coalesce.** When several events arrive for the same concurrency group, Gitea keeps the running job and only the newest pending one. Every other pending run is cancelled. So `harness dispatch` must not depend on the event that started it. Each run reads the ticket's current labels, comments and PRs and acts on that state, and the 15-minute reconciler catches anything missed. This was already the logic of `board-sync`; it now applies to agent dispatch too.
- **F2. Label changes arrive as `issues` / `label_updated`**, not `labeled` / `unlabeled`, and `label` is null. The payload only has the full current label list. This works with F1: compare the labels to the state, don't parse the change.
- **F3. `author_association` is always null.** The "collaborators only" guard must call `GET /repos/{o}/{r}/collaborators/{user}/permission`, once per run.
- **F4. `issue.id` (global) is in every payload.** The board endpoints take the global id, not the issue number, so no extra lookup is needed.
- **F5. 2FA is enforced on this instance, and Gitea 28 treats any account without 2FA as having no repo access**: 404 on every repo route, even for a write collaborator. The bot therefore has TOTP enrolled. Its password and TOTP secret are kept in the Kubernetes Secret `gitea/ai-bot-credentials`. Every future bot or service account needs the same step, so `harness onboard` must not create users.
- **F6. Gitea 28 has no CSRF tokens in its web forms.** It checks the `Origin` header instead. This matters only for scripts that use the web UI, such as the TOTP enrollment.
- **F8. Reviews arrive as `pull_request_review` / `reviewed`.** The verdict is in `review.type` (`pull_request_review_rejected` for a change request). A merge arrives as `pull_request` / `closed` with `merged: true`, followed by `issues` / `closed` when the PR says `Closes #n`.
- **F9. Claude's `--output-format json` reports `usage` (tokens, cache) and `total_cost_usd`**, even on a subscription token. Inc 6 can build its run footer and its cost tracking on it.
- **F10 (found after Inc 2 merged). Only repository admins can look up another user's permission** (`GET …/collaborators/{user}/permission` returns 403 for a write collaborator). F3 was checked with an admin token, so the spike missed it. The bot stays a write collaborator, and the harness lets in the repository owner and the users listed in the `HARNESS_ALLOWED_USERS` Actions variable (which only admins can set). Anyone else needs a lookup the bot is allowed to make.
- **F11 (found after Inc 3 merged). The runners are no longer all arm64, and they keep moving tags.** An amd64 runner (`thinkcentre`) now takes `ubuntu-latest` jobs. It built one `:main` as amd64, which the arm64 runners cannot run, and it ran a reconcile with the old image, which raced with the build. The runners also use `force_pull: false`, so a runner that already has `:main` keeps its old copy. For now: build and run harness jobs on `arm64`, and reconcile after the image is published. To do: a multi-arch image, and `force_pull: true` on the runners (or immutable tags).
- **F12 (found after Inc 6 merged). Jobs on one runner share its Docker daemon.** A runner with capacity 2 ran the image builds of the #25 and #26 merges side by side. Both tagged their image with the same local name (`:build`), so both pushed the same one, and `:main` (and `sha-4f15745…`) got the older engine; the kill switch then did nothing on ai-harness. Builds now use a local tag per run, and only the build of `main`'s current tip moves `:main`.
- **F7. Cold start: 5.5 minutes** to pull `runner-images:ubuntu-latest` on a Pi on first use. The harness image must be small, and the runners should pull it ahead of time.

## Setup created during the spike

- User `ai-bot`: TOTP enrolled, write collaborator on `ai-harness` and `harness-sandbox`. One token per repo (`ai-harness-actions`, `harness-sandbox-actions`), with scopes `write:repository, write:issue, read:user, read:package`, stored as the repo secret `AI_BOT_TOKEN`.
- Repo `harness-sandbox`: kept as the test bed for later increments.
