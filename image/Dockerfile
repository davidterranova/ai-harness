# The harness runner image: the harness engine, its config (workflows, agents, prompts), the Claude
# Code CLI and git. Jobs run in it as a container, so they start without installing anything.
#
# Two targets:
#   base  everything an agent needs that does not build code (board sync, /ai ask)
#   go    base plus the Go toolchain, golangci-lint and make, for agents working on Go repositories
#
# Build from the repository root, with the pinned CLI version (`make image` does this):
#   docker build -f image/Dockerfile --target base --build-arg CLAUDE_CODE_VERSION="$(sh image/claude-version.sh)" .
#
# Layer order: the tools first (tools, tools-go), this repository's engine and config last, in both
# targets. A merge then changes only the last few MB of each image, and a runner that pulled an
# earlier one keeps the rest. With the harness under the tools, every merge rebuilt the Go
# toolchain's layers too: about 86 MB to pull per merge instead of 4 (arm64, 2026-12-11).

FROM golang:1.27-trixie AS engine
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/harness ./cmd/harness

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

# What every agent needs, nothing of this repository.
FROM debian:trixie-slim AS tools
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates git \
 && rm -rf /var/lib/apt/lists/*
COPY --from=downloads /out-claude /usr/local/bin/claude
ENV DISABLE_AUTOUPDATER=1 \
    CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1

# tools plus what an agent needs to build and check Go code.
FROM tools AS tools-go
RUN apt-get update \
 && apt-get install -y --no-install-recommends make \
 && rm -rf /var/lib/apt/lists/*
COPY --from=golang:1.27-trixie /usr/local/go /usr/local/go
COPY --from=downloads /out-lint/golangci-lint /usr/local/bin/golangci-lint
ENV PATH=/usr/local/go/bin:/go/bin:$PATH \
    GOPATH=/go \
    GOTOOLCHAIN=local

# The two targets: the same engine and config on top of each.
FROM tools AS base
COPY --from=engine /out/harness /usr/local/bin/harness
COPY harness /opt/ai-harness/harness
ENV HARNESS_HOME=/opt/ai-harness/harness
RUN (harness 2>&1 || true) | grep -q usage && claude --version

FROM tools-go AS go
COPY --from=engine /out/harness /usr/local/bin/harness
COPY harness /opt/ai-harness/harness
ENV HARNESS_HOME=/opt/ai-harness/harness
RUN (harness 2>&1 || true) | grep -q usage && claude --version \
 && go version && golangci-lint --version && make --version
