package claudeit

import (
	"context"
	"go/parser"
	"go/token"
	"io/fs"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
)

// AC-2, AC-8, FR-2, FR-7: a host that cannot start the sandbox skips the test, or fails it when the
// sandbox is required, with the cause and the in-image route.
func TestProbe(t *testing.T) {
	found := func(string) (string, error) { return "/usr/bin/bwrap", nil }
	denied := func(ctx context.Context, _ string, _ []string) ([]byte, error) {
		// A real exit error, as a bwrap that is refused its namespaces gives.
		_, err := exec.CommandContext(ctx, "sh", "-c", "exit 1").Output()
		return []byte("bwrap: No permission to create new namespace"), err
	}
	tests := map[string]struct {
		sys   sandbox.System
		cause string // empty: the sandbox starts
	}{
		"linux with the sandbox": {sandbox.System{GOOS: "linux", LookPath: found,
			Run: func(context.Context, string, []string) ([]byte, error) { return nil, nil }}, ""},
		"macOS":                  {sandbox.System{GOOS: "darwin"}, "this one runs darwin"},
		"no bwrap":               {sandbox.System{GOOS: "linux", LookPath: func(string) (string, error) { return "", exec.ErrNotFound }}, "bwrap is not installed"},
		"user namespaces denied": {sandbox.System{GOOS: "linux", LookPath: found, Run: denied}, "denies user namespaces"},
	}
	for name, tc := range tests {
		for _, required := range []bool{false, true} {
			t.Run(name+", required "+strconv.FormatBool(required), func(t *testing.T) {
				got := probe(tc.sys, sandbox.Spec{Dir: t.TempDir()}, required)
				if tc.cause == "" {
					if got != (probed{bwrap: "/usr/bin/bwrap"}) {
						t.Fatalf("probe = %+v, want bwrap's path only", got)
					}
					return
				}
				message, other := got.skip, got.fail
				if required {
					message, other = other, message
				}
				if other != "" || got.bwrap != "" {
					t.Errorf("probe = %+v, want one outcome", got)
				}
				for _, w := range []string{tc.cause, "make in-image RUN=test-claude-it"} {
					if !strings.Contains(message, w) {
						t.Errorf("message %q lacks %q", message, w)
					}
				}
			})
		}
	}
}

// TD-1: the package is for tests only, and never imports internal/agent, whose in-package tests import it.
func TestImports(t *testing.T) {
	const module = "git.cbx95.kitesize.fr/davidterranova/ai-harness/"
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		checked++
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		inPackage := filepath.ToSlash(filepath.Dir(rel)) == "internal/claudeit"
		for _, spec := range file.Imports {
			imp, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			switch pkg := strings.TrimPrefix(imp, module); {
			case pkg == "internal/claudeit" && !strings.HasSuffix(path, "_test.go"):
				t.Errorf("%s imports internal/claudeit, which is for tests only", rel)
			case inPackage && pkg != imp && pkg != "internal/sandbox" && pkg != "internal/credproxy":
				t.Errorf("%s imports %s: internal/claudeit needs internal/sandbox and internal/credproxy only", rel, pkg)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 50 {
		t.Fatalf("checked %d files under %s: the walk missed the module", checked, root)
	}
}
