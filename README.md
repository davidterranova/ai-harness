# AI Harness

AI agents that work tickets on Gitea. Each repository keeps its issues and its kanban boards. A ticket's labels say what state it is in, and changing a label or writing a `/ai …` comment sets an agent to work on it. The agents run on Gitea Actions runners and work through branches and pull requests. A human always merges.

Workflows, agents and Claude access are defined in YAML in this repository. Other repositories are onboarded with one command and one pull request.

**Status:** Inc 2 of the plan. Status labels drive the kanban board, and `/ai ask` answers questions on any issue.

- The plan, with its decisions, contract and increments: [docs/plans/gitea-harness.md](docs/plans/gitea-harness.md)
- The earlier design specs (Draft v2) and pilot records are kept under the git tags `archive/specs-draft-v2` and `archive/ft-001-inc-02`. They are a source of ideas, not requirements.

## Using the board (Inc 1)

- **Open an issue** with the **Feature** template (or none). The harness gives it `workflow/feature@<version>` and `status/todo`, and puts its card in **Todo** on the **Feature** board.
- **Change state by changing the status label**: `status/in-progress`, `status/in-review`, `status/done`. The card follows within about a minute. Status labels are exclusive, so setting one removes the previous one.
- **Closing an issue** (or merging a PR that says `Closes #n`) moves it to **Done**.
- Cards dragged by hand go back to their label's column at the next reconcile (every 15 minutes). A status that isn't part of the ticket's workflow is reverted, and a comment explains why.

## Asking the agent (Inc 2)

Comment `/ai ask <question>` on any issue or pull request. The `assistant` agent reads the repository (read-only) and answers in place of a "⏳ on it" reply, usually within a minute or two. The answer ends with a footer showing the model, turns, tokens, an estimated cost and a link to the run. Only collaborators with write access can use `/ai`. If a run fails, the reply says why, links the run, and the issue gets `ai/failed`.

Agents, prompts and Claude settings live in `harness/agents/`, `harness/prompts/` and `harness/claude.yaml`. Jobs run in the image built from `image/Dockerfile` (`git.cbx95.kitesize.fr/ai-bot/harness-runner`).

Run the engine locally with `GITEA_URL`, `GITEA_TOKEN` and `GITEA_REPO=owner/name` set:

```
go run ./cmd/harness validate             # check harness/workflows and .ai-harness/project.yaml
go run ./cmd/harness reconcile            # labels, boards, then every open and recently closed issue
go run ./cmd/harness sync-issue --issue 12
go run ./cmd/harness dispatch --issue 12   # also needs CLAUDE_CODE_OAUTH_TOKEN
```

`HARNESS_CLAUDE_IT=1 go test ./internal/agent -run Integration` checks the agent definitions against the real `claude` CLI, using your local Claude login.
