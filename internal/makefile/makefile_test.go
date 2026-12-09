// Package makefile tests that the Makefile's targets stand for the steps CI and the runner image run.
package makefile

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runMake runs make in the repository root and returns its output.
func runMake(t *testing.T, args ...string) (string, error) {
	t.Helper()
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make is not installed")
	}
	cmd := exec.Command("make", args...)
	cmd.Dir = filepath.Join("..", "..")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestTargetsRunTheStepsOfCI dry-runs each target (make -n) and checks that it would run the command
// of the matching step in .gitea/workflows/ci.yaml, image.yaml and the Dockerfile.
func TestTargetsRunTheStepsOfCI(t *testing.T) {
	cases := map[string][]string{
		"fmt-check":      {`gofmt -l .`},
		"vet":            {`go vet ./...`},
		"lint":           {`golangci-lint run ./...`},
		"test":           {`go test ./...`},
		"test-race":      {`go test -race ./...`},
		"test-claude-it": {`HARNESS_CLAUDE_IT=1 go test ./internal/agent ./internal/dispatch -run Integration`},
		"validate":       {`go run ./cmd/harness validate --base "origin/main"`},
		"build":          {`CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/harness ./cmd/harness`},
		"image": {
			`docker build -f image/Dockerfile --target base -t "git.cbx95.kitesize.fr/ai-bot/harness-runner:build" .`,
			`docker build -f image/Dockerfile --target go -t "git.cbx95.kitesize.fr/ai-bot/harness-runner:build-go" .`,
		},
		"smoke": {`harness validate --project /tmp/project.yaml`, `golangci-lint --version && make --version`},
		// Not CI steps: the local refine-ticket skill.
		"skill":         {`go run ./internal/skill/gen`},
		"install-skill": {`ln -sfn`, `/skills/refine-ticket" "`},
	}
	for target, want := range cases {
		t.Run(target, func(t *testing.T) {
			out, err := runMake(t, "-n", target)
			if err != nil {
				t.Fatalf("make -n %s: %v\n%s", target, err, out)
			}
			for _, w := range want {
				if !strings.Contains(out, w) {
					t.Errorf("make -n %s does not run %q:\n%s", target, w, out)
				}
			}
		})
	}
}

// TestValidateTakesBase checks that BASE overrides the ref validate compares with.
func TestValidateTakesBase(t *testing.T) {
	out, err := runMake(t, "-n", "validate", "BASE=HEAD~1")
	if err != nil {
		t.Fatalf("make -n validate: %v\n%s", err, out)
	}
	if !strings.Contains(out, `--base "HEAD~1"`) {
		t.Errorf("BASE was not used:\n%s", out)
	}
}

// TestCheckCoversCI checks that the default target runs every CI check, in CI's order.
func TestCheckCoversCI(t *testing.T) {
	out, err := runMake(t, "-n")
	if err != nil {
		t.Fatalf("make -n: %v\n%s", err, out)
	}
	pos := 0
	for _, step := range []string{"gofmt -l", "go vet", "golangci-lint run", "go test ./...", "harness validate"} {
		i := strings.Index(out[pos:], step)
		if i < 0 {
			t.Fatalf("default target misses %q (or runs it out of order):\n%s", step, out)
		}
		pos += i + len(step)
	}
}

// TestFmtCheckAndBuildRun runs two targets for real: they are fast and need no network or tools
// beyond Go.
func TestFmtCheckAndBuildRun(t *testing.T) {
	if out, err := runMake(t, "fmt-check"); err != nil {
		t.Errorf("make fmt-check: %v\n%s", err, out)
	}
	bin := filepath.Join(t.TempDir(), "harness")
	if out, err := runMake(t, "build", "BIN="+bin); err != nil {
		t.Fatalf("make build: %v\n%s", err, out)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Errorf("build wrote no binary: %v", err)
	}
}
