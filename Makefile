# Common tasks for the harness binary. The check targets (fmt-check, vet, lint, test, validate) run
# the same commands as .gitea/workflows/ci.yaml and `checks` in .ai-harness/project.yaml.

BASE  ?= origin/main
IMAGE ?= git.cbx95.kitesize.fr/ai-bot/harness-runner
BIN   ?= bin/harness

.DEFAULT_GOAL := check
.PHONY: check fmt fmt-check vet lint test test-race test-claude-it validate build image smoke clean

# Everything CI runs, in CI's order.
check: fmt-check vet lint test validate

fmt:
	gofmt -w .

fmt-check:
	test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }

vet:
	go vet ./...

lint:
	golangci-lint run ./...

# No -race here, as in CI (the Pi runners cannot run it); see test-race.
test:
	go test ./...

# Run before pushing: CI cannot.
test-race:
	go test -race ./...

# Checks the agent definitions against the real claude CLI; needs a local Claude login.
test-claude-it:
	HARNESS_CLAUDE_IT=1 go test ./internal/agent ./internal/dispatch -run Integration

# BASE is the target branch; CI passes origin/<base ref>, or HEAD~1 on a push to main.
validate:
	go run ./cmd/harness validate --base "$(BASE)"

# Same flags as image/Dockerfile.
build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BIN) ./cmd/harness

image:
	docker build -f image/Dockerfile --target base -t "$(IMAGE):build" .
	docker build -f image/Dockerfile --target go -t "$(IMAGE):build-go" .

# Same checks as the smoke test in .gitea/workflows/image.yaml.
smoke: image
	docker run --rm "$(IMAGE):build" sh -ec '\
	  printf "workflows:\n  default: feature\n  enabled: { feature: 4 }\n" > /tmp/project.yaml; \
	  harness validate --project /tmp/project.yaml; \
	  claude --version; \
	  git --version'
	docker run --rm "$(IMAGE):build-go" sh -ec 'go version && golangci-lint --version && make --version'

clean:
	rm -rf bin
