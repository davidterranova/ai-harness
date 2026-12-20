package eval

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const module = "git.cbx95.kitesize.fr/davidterranova/ai-harness"

// mayImportEval are the only packages allowed to import internal/eval (NFR-4): the CLI, and the
// package itself (its external tests).
var mayImportEval = map[string]bool{"cmd/harness": true, "internal/eval": true}

// evalImporters walks the Go files under root and returns, in walk order, the files that import
// internal/eval from a package that may not, and the number of Go files it read.
func evalImporters(t *testing.T, root string) ([]string, int) {
	t.Helper()
	var bad []string
	checked := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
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
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		checked++
		dir := filepath.ToSlash(filepath.Dir(rel))
		for _, spec := range file.Imports {
			imp, _ := strconv.Unquote(spec.Path.Value)
			if imp == module+"/internal/eval" && !mayImportEval[dir] {
				bad = append(bad, rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return bad, checked
}

func TestEvalImportersFindsAPlantedImport(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{"cli and own tests", map[string]string{
			"cmd/harness/main.go":       "package main\nimport _ \"" + module + "/internal/eval\"\n",
			"internal/eval/x_test.go":   "package eval_test\nimport _ \"" + module + "/internal/eval\"\n",
			"internal/dispatch/d.go":    "package dispatch\nimport _ \"" + module + "/internal/forge\"\n",
			"internal/eval/sub/note.md": "not go",
		}, nil},
		{"a domain package", map[string]string{
			"cmd/harness/main.go":    "package main\nimport _ \"" + module + "/internal/eval\"\n",
			"internal/dispatch/d.go": "package dispatch\nimport (\n\t\"fmt\"\n\tev \"" + module + "/internal/eval\"\n)\n",
		}, []string{"internal/dispatch/d.go"}},
		{"a sub-package of eval", map[string]string{
			"internal/eval/sub/s.go": "package sub\nimport _ \"" + module + "/internal/eval\"\n",
		}, []string{"internal/eval/sub/s.go"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for name, body := range tc.files {
				path := filepath.Join(root, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, _ := evalImporters(t, root)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// TestOnlyTheCLIImportsEval holds NFR-4's first half across the whole module: no package but
// cmd/harness imports internal/eval. The second half, that eval imports no adapter, is held by
// internal/forge's TestOnlyTheCLIImportsAnAdapter.
func TestOnlyTheCLIImportsEval(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	bad, checked := evalImporters(t, root)
	if checked < 50 {
		t.Fatalf("checked %d files under %s: the walk missed the module", checked, root)
	}
	for _, rel := range bad {
		t.Errorf("%s imports internal/eval: only cmd/harness may (NFR-4)", rel)
	}
}
