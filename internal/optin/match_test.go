package optin

import "testing"

func TestMatch(t *testing.T) {
	tests := []struct {
		pattern, path string
		want          bool
	}{
		{"harness/claude.yaml", "harness/claude.yaml", true},
		{"harness/claude.yaml", "x/harness/claude.yaml", false}, // anchored at the root
		{"harness/claude.yaml", "harness/claude.yaml/x", false},
		{"harness/claude.yaml", "harness/claude.yml", false},
		{"harness/*.yaml", "harness/claude.yaml", true},
		{"harness/*.yaml", "harness/agents/a.yaml", false}, // * stays in its segment
		{"*.go", "main.go", true},
		{"*.go", "cmd/main.go", false},
		{"internal/sandbox/**", "internal/sandbox/sandbox.go", true},
		{"internal/sandbox/**", "internal/sandbox/a/b/c.go", true},
		{"internal/sandbox/**", "internal/sandbox", true}, // ** matches zero segments
		{"internal/sandbox/**", "internal/sandboxes/x.go", false},
		{"**/claude.yaml", "claude.yaml", true},
		{"**/claude.yaml", "a/b/claude.yaml", true},
		{"**/claude.yaml", "a/b/claude.yml", false},
		{"internal/**/forge.go", "internal/forge.go", true},
		{"internal/**/forge.go", "internal/forge/forge.go", true},
		{"internal/**/forge.go", "internal/a/b/forge.go", true},
		{"internal/**/forge.go", "cmd/forge.go", false},
		{"internal/**/**/x", "internal/x", true},
		{"**", "anything/at/all", true},
		{"harness/prompts/*.md", "harness/prompts/reviewer.md", true},
		{"harness/prompts/[ir]*.md", "harness/prompts/reviewer.md", true},
		{"harness/prompts/[ir]*.md", "harness/prompts/architect.md", false},
		{"[", "[", false},                  // an invalid pattern matches nothing
		{"/harness/x", "harness/x", false}, // an invalid pattern matches nothing
	}
	for _, tc := range tests {
		if got := Match(tc.pattern, tc.path); got != tc.want {
			t.Errorf("Match(%q, %q) = %t, want %t", tc.pattern, tc.path, got, tc.want)
		}
	}
}
