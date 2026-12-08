# AI Harness

AI agents that work tickets on Gitea. Each repository keeps its issues and its kanban boards. A ticket's labels say what state it is in, and changing a label or writing a `/ai …` comment sets an agent to work on it. The agents run on Gitea Actions runners and work through branches and pull requests. A human always merges.

Workflows, agents and Claude access are defined in YAML in this repository. Other repositories are onboarded with one command and one pull request.

**Status:** starting over from a minimal version. Nothing is implemented yet.

- The plan, with its decisions, contract and increments: [docs/plans/gitea-harness.md](docs/plans/gitea-harness.md)
- The earlier design specs (Draft v2) and pilot records are kept under the git tags `archive/specs-draft-v2` and `archive/ft-001-inc-02`. They are a source of ideas, not requirements.
