# Common tasks for the harness binary. The check targets (fmt-check, vet, lint, test, validate) run
# the same commands as .gitea/workflows/ci.yaml and `checks` in .ai-harness/project.yaml.

# The engine sets HARNESS_BASE (origin/<the base of the run's pull request>) for its checks; outside a
# run, origin/main. An explicit BASE= wins over both.
BASE  ?= $(or $(HARNESS_BASE),origin/main)
IMAGE ?= git.cbx95.kitesize.fr/ai-bot/harness-runner
BIN   ?= bin/harness
DIST  ?= dist
# The Claude Code CLI version the image installs: cli.version of harness/claude.yaml.
CLAUDE_CODE_VERSION ?= $(shell sh image/claude-version.sh)
VERSION ?= $(shell sed -n 's/^const Version = "\(.*\)"$$/\1/p' internal/version/version.go)
# The commit build and image stamp into the engine, so it names VERSION-dev.<commit> (#559); empty outside
# a git checkout, and COMMIT= builds the release alone. dist never stamps it.
COMMIT ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null)

.DEFAULT_GOAL := check
.PHONY: check fmt fmt-check vet lint test test-race test-claude-it test-sandbox-it eval in-image test-dist-it test-forge-it validate build dist image smoke size skill install-skill site-build site-preview site-check clean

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

# No -race here, as in CI's test job (the Pi runners cannot run it); see test-race.
test:
	go test ./...

# CI runs the same command in its race job, on the amd64 runner, for changes to Go code. Needs cgo
# and a C compiler.
test-race:
	go test -race ./...

# Checks the agent definitions against the real claude CLI; needs a local Claude login. The tests that
# need the job's sandbox are skipped on a host without it (see in-image); -v shows each skip and why. No
# time limit for a package, since each agent call has its own, and no cached result: Go's cache does not
# see that a prompt changed.
test-claude-it:
	HARNESS_CLAUDE_IT=1 go test ./internal/agent ./internal/dispatch -run Integration -count=1 -timeout=0 -v

# Runs commands through the real check runner's sandbox (bwrap, the egress proxy, the seccomp
# filter); needs Linux with bwrap and user namespaces, and the network for the fetch checks.
test-sandbox-it:
	HARNESS_SANDBOX_IT=1 go test ./cmd/harness -run SandboxIntegration -v

# Replays the agent runs of harness/eval/set.yaml with a candidate configuration (`harness eval`).
# It costs money: CI never runs it. Needs the FORGE_* variables and a local Claude login, for
# example EVAL_ARGS="--agent reviewer --model strong --dry-run".
eval:
	go run ./cmd/harness eval $(EVAL_ARGS)

# Runs RUN (test-claude-it or eval) in the go runner image, under the local Docker or Colima: agents
# need Linux and bwrap (TD-6 of #444), so this is how a Mac runs them. The container gets the options
# of the `privileged:` line of internal/sandbox/container-options, as ai-harness's agents job does, and
# the credential by name only (-e NAME, never a value). There is no unsandboxed variant: with
# HARNESS_SANDBOX_REQUIRED=1, a sandbox that cannot start fails the tests instead of skipping them. The
# container has no mount: it gets a tar of the tracked files, with their working-tree content, on its
# standard input, and makes a git repository of it (a new file counts once `git add` has added it).
# Pull the image first: docker login git.cbx95.kitesize.fr.
CLEAN_COPY := internal/claudeit/clean-copy.sh
IN_IMAGE ?= $(IMAGE):main-go
CONTAINER_OPTIONS_FILE := internal/sandbox/container-options
IN_IMAGE_OPTIONS = $(shell sed -n 's/^privileged:[[:space:]]*//p' $(CONTAINER_OPTIONS_FILE))
in-image:
	@case "$(RUN)" in test-claude-it|eval) ;; *) echo "make in-image: set RUN=test-claude-it or RUN=eval" >&2; exit 1 ;; esac
	@if [ -z "$${CLAUDE_CODE_OAUTH_TOKEN:-}" ] && [ -z "$${ANTHROPIC_API_KEY:-}" ]; then \
	  echo "make in-image: CLAUDE_CODE_OAUTH_TOKEN is not set (or ANTHROPIC_API_KEY): set it, it is passed to the container by name" >&2; exit 1; fi
	@test -n "$(IN_IMAGE_OPTIONS)" || { echo "make in-image: $(CONTAINER_OPTIONS_FILE) has no privileged: line" >&2; exit 1; }
	set -e; tar=$$(mktemp); trap 'rm -f "$$tar"' EXIT; trap 'exit 1' HUP INT TERM; \
	sh $(CLEAN_COPY) archive . > "$$tar"; \
	docker run --rm $(IN_IMAGE_OPTIONS) -i \
	  -e CLAUDE_CODE_OAUTH_TOKEN -e ANTHROPIC_API_KEY -e HARNESS_SANDBOX_REQUIRED=1 \
	  -e FORGE_KIND -e FORGE_URL -e FORGE_REPO -e FORGE_TOKEN -e FORGE_APP_ID -e FORGE_APP_KEY -e EVAL_ARGS \
	  "$(IN_IMAGE)" \
	  sh -ec 'mkdir -p /work && cd /work && tar -xf - --no-same-owner && sh $(CLEAN_COPY) commit . && make "$$1"' sh "$(RUN)" < "$$tar"

# Builds the four release targets for real (cross-compiled) and checks the archives and the
# darwin/amd64 Mach-O header; slow, so not in `go test ./...`. CI runs it as its own step.
test-dist-it:
	HARNESS_DIST_IT=1 go test ./internal/release -run TestPackageBuildsTheFourTargets -v

# Runs the forge conformance suite against a real scratch repository; it writes to it. Needs
# FORGE_IT_URL, FORGE_IT_TOKEN and FORGE_IT_REPO (owner/name); FORGE_IT_KIND=github for GitHub.
test-forge-it:
	HARNESS_FORGE_IT=1 go test ./internal/forge/... -run Conformance -v

# BASE is the target branch; CI passes origin/<base ref>, or HEAD~1 on a push to main. --harness reads
# the checkout's harness/, even when HARNESS_HOME names the image's catalog.
validate:
	go run ./cmd/harness validate --harness harness --base "$(BASE)"

# Same flags as image/Dockerfile, the commit stamp included (COMMIT).
build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version.Commit=$(COMMIT)" -o $(BIN) ./cmd/harness

# The four archives and the checksum file of a release, built by the script the release job runs.
# VERSION names them (the Version constant by default; the release job passes the tag).
dist:
	sh release/package.sh "$(VERSION)" "$(DIST)"

image:
	docker build -f image/Dockerfile --target base --build-arg CLAUDE_CODE_VERSION="$(CLAUDE_CODE_VERSION)" --build-arg HARNESS_COMMIT="$(COMMIT)" -t "$(IMAGE):build" .
	docker build -f image/Dockerfile --target go --build-arg CLAUDE_CODE_VERSION="$(CLAUDE_CODE_VERSION)" --build-arg HARNESS_COMMIT="$(COMMIT)" -t "$(IMAGE):build-go" .

# Same checks as the smoke test in .gitea/workflows/image.yaml: the scripts are piped into the image.
smoke: image
	docker run --rm -i "$(IMAGE):build" sh -es < image/smoke-base.sh
	cat image/smoke-base.sh image/smoke-go.sh | docker run --rm -i "$(IMAGE):build-go" sh -es

# Same size check as image.yaml, on the images `make image` builds: the ceilings and the growth limit
# of image/size-budgets are read, but only the ceilings are checked (no base image is pulled).
size: image
	sh image/size-check.sh base="$(IMAGE):build" go="$(IMAGE):build-go"

# The refine-ticket skill is generated from the refiner's prompt; a test fails when it is stale.
skill:
	go run ./internal/skill/gen

# Links the skill into Claude Code's user skills. Replaces an earlier link, never a real directory.
SKILLS_DIR ?= $(HOME)/.claude/skills
# Copies the generated skill (not a link: the skills folder may be synced to other machines, and a
# link into a checkout breaks when the checkout goes). It replaces an earlier install or link, and
# refuses a refine-ticket directory it did not install.
install-skill:
	@dest="$(SKILLS_DIR)/refine-ticket"; \
	if [ -L "$$dest" ]; then rm "$$dest"; \
	elif [ -e "$$dest" ] && ! grep -qs 'Generated by `make skill`' "$$dest/SKILL.md"; then \
	  echo "$$dest exists and was not installed by make install-skill; remove it first" >&2; exit 1; fi; \
	mkdir -p "$$dest" && cp skills/refine-ticket/SKILL.md "$$dest/SKILL.md" && echo "installed $$dest/SKILL.md"

# The documentation site (site/), with the Hugo that site/go.mod pins; the first run compiles it.
# CGO_ENABLED=0 needs no C compiler, and lets every command and the tests of site/ share one build.
HUGO := cd site && CGO_ENABLED=0 go tool hugo

# Writes the site into site/public.
site-build:
	$(HUGO) --cleanDestinationDir

# Serves the site on http://localhost:1313 and follows each change of its sources, docs/ included.
site-preview:
	$(HUGO) server --disableFastRender

# Tests the site's module, builds the site, then checks the links, the resources and the search data of the
# built files.
# CI runs it in its site job; not part of check. -count=1: Go's test cache does not see a change of the
# files the tests read outside site/, such as docs/.
site-check:
	cd site && CGO_ENABLED=0 go test -count=1 ./...
	$(HUGO) --cleanDestinationDir
	cd site && CGO_ENABLED=0 go run ./cmd/sitecheck

clean:
	rm -rf bin dist site/public site/resources
