# The harness runner image: the harness engine and its config (workflows, agents, prompts). Jobs run
# in it as a container, so they start without installing anything. Only this repository's own jobs
# use it (onboarded repositories run in install mode).
#
# Two targets, each with only what its jobs call:
#   base  Alpine, git, CA certificates and the engine. Board sync, onboarding and the digest
#         (harness.yaml, onboard.yaml, digest.yaml): git, BusyBox sh/cp/mkdir/grep/base64, harness.
#   go    Debian, for the agent runs (agents.yaml): the Claude Code CLI, git, the Go toolchain,
#         golangci-lint, make, bwrap and the engine. The job container needs the options of
#         internal/sandbox/container-options for bwrap to start. The engine runs `claude`, git and the `checks` of
#         .ai-harness/project.yaml (gofmt, go vet, golangci-lint, go test, go run). `go test ./...`
#         calls sh, git, make, tar and sha256sum.
#
# Build from the repository root, with the pinned CLI version (`make image` does this):
#   docker build -f image/Dockerfile --target go --build-arg CLAUDE_CODE_VERSION="$(sh image/claude-version.sh)" \
#     --build-arg HARNESS_COMMIT="$(git rev-parse --short=12 HEAD)" .
# (`base` needs no CLI, so it takes HARNESS_COMMIT only. Without HARNESS_COMMIT, the engine names its
# release alone, as for a v* tag.)
#
# Size: each target and architecture has a budget in image/size-budgets, checked by
# image/size-check.sh (image.yaml, `make size`). A deliberate increase raises the budget in the
# same pull request.
#
# Layer order: the tools first, this repository's engine and config last, in both targets. A merge
# then changes only the last few MB of each image, and a runner that pulled an earlier one keeps the
# rest. With the harness under the tools, every merge rebuilt the Go toolchain's layers too: about
# 86 MB to pull per merge instead of 4 (arm64, 2026-12-11).

# The engine: a static binary, so it runs on both bases.
FROM golang:1.27-trixie AS engine
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
# The commit the engine names after its release (vX.Y.Z-dev.<commit>, #559): `make image` and image.yaml
# pass it, except for a v* tag; empty, the engine names the release alone. Declared here so that the
# module download above stays cached.
ARG HARNESS_COMMIT=
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version.Commit=${HARNESS_COMMIT}" -o /out/harness ./cmd/harness

# The Go toolchain without what building, vetting and testing Go code does not use: its own tests,
# docs, API listings, misc files, the testdata of the standard library, the pprof and trace tools.
# Pruned here because a delete in a later layer would not shrink the image.
FROM golang:1.27-trixie AS goroot
RUN rm -rf /usr/local/go/test /usr/local/go/doc /usr/local/go/api /usr/local/go/misc \
 && find /usr/local/go/src -type d -name testdata -prune -exec rm -rf {} + \
 && rm -f /usr/local/go/pkg/tool/*/pprof /usr/local/go/pkg/tool/*/trace

# Downloads of the go target: the Claude Code CLI and golangci-lint, each pinned and checked by its
# install script (the CLI's manifest, golangci-lint's checksums), over TLS.
FROM debian:trixie-slim AS downloads
# The Claude Code CLI version has one source, cli.version in harness/claude.yaml. Pass it with
# --build-arg CLAUDE_CODE_VERSION="$(sh image/claude-version.sh)" (image.yaml and `make image` do).
ARG CLAUDE_CODE_VERSION
ARG GOLANGCI_LINT_VERSION=v2.15.0
RUN test -n "${CLAUDE_CODE_VERSION}" || { echo "pass --build-arg CLAUDE_CODE_VERSION (see image/claude-version.sh)" >&2; exit 1; } \
 && apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl \
 && for i in 1 2 3; do curl -fsSL --retry 3 https://claude.ai/install.sh | bash -s "${CLAUDE_CODE_VERSION}" && break; sleep 5; done \
 && cp -L /root/.local/bin/claude /out-claude \
 && curl -fsSL --retry 3 https://raw.githubusercontent.com/golangci/golangci-lint/HEAD/install.sh | sh -s -- -b /out-lint "${GOLANGCI_LINT_VERSION}"

# The go target's tools: git (the engine's gitops and the tests), ca-certificates (git over HTTPS,
# the CLI), make (agents and the tests), bubblewrap (bwrap: the engine's sandbox of agent Bash and the
# checks, #444) and the CLI itself.
FROM debian:trixie-slim AS tools-go
RUN apt-get update \
 && apt-get install -y --no-install-recommends bubblewrap ca-certificates git make \
 && apt-get clean \
 && rm -rf /var/lib/apt/lists/*
COPY --from=downloads /out-claude /usr/local/bin/claude
# The Go toolchain (go, gofmt, the compiler) and golangci-lint, for the `checks`.
COPY --from=goroot /usr/local/go /usr/local/go
COPY --from=downloads /out-lint/golangci-lint /usr/local/bin/golangci-lint
ENV DISABLE_AUTOUPDATER=1 \
    CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 \
    PATH=/usr/local/go/bin:/go/bin:$PATH \
    GOPATH=/go \
    GOTOOLCHAIN=local

# The base target's tools: git (clone, cat-file, diff) and CA certificates (git over HTTPS). cp,
# mkdir, grep -E and base64 -w0 are BusyBox's.
FROM alpine:3.23 AS tools
RUN apk add --no-cache ca-certificates git

# The two targets: the same engine and config on top of each.
FROM tools AS base
COPY --from=engine /out/harness /usr/local/bin/harness
COPY harness /opt/ai-harness/harness
ENV HARNESS_HOME=/opt/ai-harness/harness
RUN (harness 2>&1 || true) | grep -q usage

FROM tools-go AS go
COPY --from=engine /out/harness /usr/local/bin/harness
COPY harness /opt/ai-harness/harness
ENV HARNESS_HOME=/opt/ai-harness/harness
RUN (harness 2>&1 || true) | grep -q usage && claude --version \
 && go version && golangci-lint --version && make --version && bwrap --version
