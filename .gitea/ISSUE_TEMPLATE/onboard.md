---
name: Onboard repository
about: Onboard a Gitea or GitHub repository to the ai-harness. A dry-run report follows on this issue; `/onboard apply` does it. Only the owner and HARNESS_ALLOWED_USERS may.
labels:
  - harness/ignore
---

<!-- Keep the "###" headings as they are and write each answer under its heading. Only the platform and the repository are required; an empty option takes the default of `harness onboard`. -->

### platform
<!-- gitea or github -->

### repository
<!-- <owner>/<repo> -->

### workflows
<!-- comma-separated; the first is the default. Default: feature -->

### check
<!-- one command per line: what must pass before an agent's change is pushed. Default for Go: gofmt, go vet ./..., go test ./... -->

### maintainers
<!-- comma-separated: who may push to and merge into the default branch. Default: the owner, or the operator for an organisation -->

### allowed-users
<!-- comma-separated: who may command agents. Default: the maintainers -->

### version
<!-- the harness release the repository installs, v0.14.0 or later. Default: the engine's version -->

### claude-auth
<!-- oauth_token (secret CLAUDE_CODE_OAUTH_TOKEN, from `claude setup-token`) or api_key (secret ANTHROPIC_API_KEY). Default: oauth_token -->

### runs-on-agent
<!-- comma-separated runner labels of the agent job. Default: ubuntu-latest -->

### runs-on-sync
<!-- comma-separated runner labels of the board-sync job. Default: ubuntu-latest -->

### agent-container
<!-- an image the agent job runs in, with the repository's toolchain, for example golang:1.27. Default: none, the job runs on the runner -->

### setup
<!-- one command per line, run in the agent job before the agents, for example installing a tool. Default: none -->
