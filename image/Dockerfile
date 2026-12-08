# The harness runner image: the harness engine, its config (workflows, agents, prompts), the Claude
# Code CLI and git. Jobs run in it as a container, so they start without installing anything.
#
# Two targets:
#   base  everything an agent needs that does not build code (board sync, /ai ask)
#   go    base plus the Go toolchain, golangci-lint and make, for agents working on Go repositories
#
# Build from the repository root: docker build -f image/Dockerfile --target base .

FROM golang:1.27-trixie AS engine
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/harness ./cmd/harness

FROM debian:trixie-slim AS downloads
# Pinned for reproducible agent behaviour; bump deliberately.
ARG CLAUDE_CODE_VERSION=2.1.339
ARG GOLANGCI_LINT_VERSION=v2.15.0
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl \
 && for i in 1 2 3; do curl -fsSL --retry 3 https://claude.ai/install.sh | bash -s "${CLAUDE_CODE_VERSION}" && break; sleep 5; done \
 && cp -L /root/.local/bin/claude /out-claude \
 && curl -fsSL --retry 3 https://raw.githubusercontent.com/golangci/golangci-lint/HEAD/install.sh | sh -s -- -b /out-lint "${GOLANGCI_LINT_VERSION}"

FROM debian:trixie-slim AS base
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates git \
 && rm -rf /var/lib/apt/lists/*
COPY --from=downloads /out-claude /usr/local/bin/claude
COPY --from=engine /out/harness /usr/local/bin/harness
COPY harness /opt/ai-harness/harness
ENV HARNESS_HOME=/opt/ai-harness/harness \
    DISABLE_AUTOUPDATER=1 \
    CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1
RUN (harness 2>&1 || true) | grep -q usage && claude --version

FROM base AS go
RUN apt-get update \
 && apt-get install -y --no-install-recommends make \
 && rm -rf /var/lib/apt/lists/*
COPY --from=golang:1.27-trixie /usr/local/go /usr/local/go
COPY --from=downloads /out-lint/golangci-lint /usr/local/bin/golangci-lint
ENV PATH=/usr/local/go/bin:/go/bin:$PATH \
    GOPATH=/go \
    GOTOOLCHAIN=local
RUN go version && golangci-lint --version && make --version
