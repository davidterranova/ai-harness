# The harness runner image: the harness engine, its config (workflows, agents, prompts), the Claude
# Code CLI and git. Jobs run in it as a container, so they start without installing anything.
# Build from the repository root: docker build -f image/Dockerfile .

FROM golang:1.27-trixie AS engine
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/harness ./cmd/harness

FROM debian:trixie-slim AS claude
# Pinned for reproducible agent behaviour; bump deliberately.
ARG CLAUDE_CODE_VERSION=2.1.339
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl \
 && for i in 1 2 3; do curl -fsSL --retry 3 https://claude.ai/install.sh | bash -s "${CLAUDE_CODE_VERSION}" && break; sleep 5; done \
 && cp -L /root/.local/bin/claude /out-claude

FROM debian:trixie-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates git \
 && rm -rf /var/lib/apt/lists/*
COPY --from=claude /out-claude /usr/local/bin/claude
COPY --from=engine /out/harness /usr/local/bin/harness
COPY harness /opt/ai-harness/harness
ENV HARNESS_HOME=/opt/ai-harness/harness \
    DISABLE_AUTOUPDATER=1 \
    CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1
RUN (harness 2>&1 || true) | grep -q usage && claude --version
