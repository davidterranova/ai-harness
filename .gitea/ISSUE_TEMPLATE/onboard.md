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

### toolchain
<!-- go, base or auto. Default: auto (go when the repository has a go.mod) -->

### maintainers
<!-- comma-separated: who may push to and merge into the default branch. Default: the owner, or the operator for an organisation -->

### allowed-users
<!-- comma-separated: who may command agents. Default: the maintainers -->

### image-tag
<!-- the harness release the repository pins, v0.10.0 or later. Default: the engine's version -->
