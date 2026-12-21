package agent

import (
	"strings"
	"testing"
)

// FR-4, FR-8, EC-4, EC-5: the scout guard refuses what rewrites the checkout, commits or pushes,
// wherever it sits in the line, and lets the reads and checks through.
func TestScoutRefuses(t *testing.T) {
	refused := []string{
		"make fmt", "make clean", "make build", "make dist", "make skill", "make install-skill",
		"make test fmt", "make -C . fmt", "make -j4 check clean", "/usr/bin/make fmt",
		"gofmt -w .", "goimports -w x.go", "git rm a.go", "git mv a.go b.go", "mkdir x", "go mod tidy", "go fmt ./...",
		"golangci-lint fmt", "golangci-lint migrate", "golangci-lint custom",
		"golangci-lint run --fix", "golangci-lint run ./... --fix", "golangci-lint --fix run",
		"git commit -am x", "git push", "git -C . commit -m x", "git add .", "git reset --hard", "git checkout main",
		"touch x", "rm -rf internal", "sed -i s/a/b/ README.md", "sed -ni p x", "tee out.txt",
		"echo x > file", "go test ./... >> out.log", "echo x &> out", "echo x 2>&1 >out",
		// Mid-line and nested.
		"go test ./... && git commit -am x", "go vet ./...; make fmt", "ls | xargs rm",
		"go test ./... || make fmt", "echo $(make fmt)", "echo `gofmt -w .`", `echo "$(git push)"`,
		"sh -c 'make fmt'", "bash -lc \"git commit -am x\"", "env FOO=1 make fmt", "FOO=1 make fmt",
		"timeout 60 make fmt", "xargs -n 1 gofmt -w", "eval make fmt", "(make fmt)", "{ make fmt; }",
		"go test ./...\nmake fmt",
		// Fails closed.
		"echo 'unbalanced", `echo "unbalanced`, "echo $(make", "cat <<EOF\nx\nEOF",
	}
	for _, cmd := range refused {
		reason, ok := ScoutRefuses(cmd)
		if !ok {
			t.Errorf("ScoutRefuses(%q) let it through", cmd)
		} else if reason == "" {
			t.Errorf("ScoutRefuses(%q) gave no reason", cmd)
		}
	}
	allowed := []string{
		"go test ./...", "go test ./internal/agent", "go vet ./...", "go build ./...", "go run ./cmd/harness validate",
		"make check", "make test", "make vet", "make lint", "make fmt-check", "make validate",
		"golangci-lint run", "golangci-lint run ./...",
		"git log --oneline -5", "git status", "git diff main", "git show HEAD:README.md", "git ls-tree HEAD", "git -C . log",
		"ls -la", "go test ./... 2>&1", "go test ./... > /dev/null 2>&1", "go test ./... 2>/dev/null | tail -5",
		"grep -rn 'make fmt' docs", `echo "make fmt"`, "sed -n 1,5p README.md", "sh -c 'go test ./...'",
		"cat < README.md", "# a comment\ngo vet ./...",
	}
	for _, cmd := range allowed {
		if reason, ok := ScoutRefuses(cmd); ok {
			t.Errorf("ScoutRefuses(%q) refused it: %s", cmd, reason)
		}
	}
}

func TestScoutGuard(t *testing.T) {
	for _, tc := range []struct {
		name, input string
		refused     bool
	}{
		{"a check", `{"tool_name":"Bash","tool_input":{"command":"go test ./..."}}`, false},
		{"a rewrite", `{"tool_name":"Bash","tool_input":{"command":"make fmt"}}`, true},
		{"another tool", `{"tool_name":"Read","tool_input":{"file_path":"x"}}`, false},
		{"no command", `{"tool_name":"Bash","tool_input":{}}`, true},
		{"not JSON", `make fmt`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reason, refused := ScoutGuard(strings.NewReader(tc.input))
			if refused != tc.refused || (refused && reason == "") {
				t.Errorf("ScoutGuard(%s) = %q, %v; want refused %v with a reason", tc.input, reason, refused, tc.refused)
			}
		})
	}
}
