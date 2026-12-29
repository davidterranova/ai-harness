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

// NFR-1 of #688: one place of the engine uses the merge operation, after all the checks, and only the
// steps of a job lead there: no function of an agent run does. The conformance suite of the port, which
// only tests import, is left out.
func TestOnePlaceMerges(t *testing.T) {
	root := filepath.Join("..", "..")
	suite := filepath.Join(root, "internal", "forge", "forgetest")
	// Each function on the way to the merge, and every function that may use it, once for each use.
	want := map[string][]string{
		"MergePullRequest": {"mergeReady"},
		"mergeReady":       {"mergePart"},
		"mergePart":        {"MergeReady", "MergeReadyParts"},
		"MergeReadyParts":  {"reconcileParts"},
		"MergeReady":       {"mergeRan", "runTicket"},
		"mergeRan":         {"RunOpened", "RunOpened"},
		"RunOpened":        {"runIssue", "runIssue", "runTicket"},
	}
	uses := map[string][]string{}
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
		for _, decl := range file.Decls {
			user := path // a use outside any function
			if fn, ok := decl.(*ast.FuncDecl); ok {
				user = fn.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && want[sel.Sel.Name] != nil {
					uses[sel.Sel.Name] = append(uses[sel.Sel.Name], user)
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, users := range want {
		slices.Sort(uses[name])
		if !slices.Equal(uses[name], users) {
			t.Errorf("%s is used in %v, want %v", name, uses[name], users)
		}
	}
}
