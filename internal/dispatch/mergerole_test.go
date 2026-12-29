package dispatch

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// NFR-1 of #693: what holds dispatch's Forge cannot merge, since the merge is a role of its own.
func TestForgeLeavesOutTheMergeRole(t *testing.T) {
	port, merges := reflect.TypeFor[Forge](), reflect.TypeFor[forge.Merges]()
	for i := range merges.NumMethod() {
		name := merges.Method(i).Name
		if _, ok := port.MethodByName(name); ok {
			t.Errorf("dispatch.Forge has %s, a method of forge.Merges", name)
		}
	}
}

// NFR-1 of #688: one place of the engine uses the merge operation, after all the checks. The conformance
// suite of the port, which only tests import, is left out.
func TestOnePlaceMerges(t *testing.T) {
	root := filepath.Join("..", "..")
	suite := filepath.Join(root, "internal", "forge", "forgetest")
	var uses []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && (path == suite || path != root && strings.HasPrefix(d.Name(), ".")):
			return filepath.SkipDir
		case d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go"):
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "MergePullRequest" {
				uses = append(uses, path)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(root, "internal", "dispatch", "partautomerge.go")}; !slices.Equal(uses, want) {
		t.Errorf("the merge operation is used in %v, want once in %v", uses, want)
	}
}
