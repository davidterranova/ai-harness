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
	// Each function on the way to the merge, and every function that may use it, once for each use.
	wantUsers(t, map[string][]string{
		"MergeWithCommit": {"mergeReady"},
		"mergeReady":      {"mergePart"},
		"mergePart":       {"MergeReady", "MergeReadyParts"},
		"MergeReadyParts": {"reconcileParts"},
		"MergeReady":      {"mergeRan", "runTicket"},
		"mergeRan":        {"RunOpened", "RunOpened"},
		"RunOpened":       {"runIssue", "runIssue", "runTicket"},
	})
}

// NFR-2 of #822, TD-5 of #810: what holds dispatch's Forge cannot ask for a rerun.
func TestForgeLeavesOutTheRerunRole(t *testing.T) {
	port, reruns := reflect.TypeFor[Forge](), reflect.TypeFor[forge.Reruns]()
	for i := range reruns.NumMethod() {
		name := reruns.Method(i).Name
		if _, ok := port.MethodByName(name); ok {
			t.Errorf("dispatch.Forge has %s, a method of forge.Reruns", name)
		}
	}
}

// NFR-2 of #822, TD-5 of #810: one place asks for a rerun, only the reconcile leads there, and only its wiring
// gives the service the role. The other uses of the field, and the type of it, ask for nothing.
func TestOnlyTheReconcileReruns(t *testing.T) {
	wantUsers(t, map[string][]string{
		"RerunRun":      {"askReruns"},
		"askReruns":     {"claimCIRerun"},
		"claimCIRerun":  {"ciRerunTicket"},
		"ciRerunTicket": {"StartCIReruns"},
		"StartCIReruns": {"run"}, // reconciler.run, of cmd/harness
		"Reruns":        {"StartCIReruns", "askReruns", "failureSettled", "forReconcile", filepath.Join("internal", "dispatch", "dispatch.go"), "planRerun", "planRerun"},
	})
}

// wantUsers checks the functions of the repository that use each name as a method or a field, or set it in a
// composite literal: once for each use, sorted. A use outside any function counts as its file's.
func wantUsers(t *testing.T, want map[string][]string) {
	t.Helper()
	root := filepath.Join("..", "..")
	suite := filepath.Join(root, "internal", "forge", "forgetest")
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
			user, err := filepath.Rel(root, path) // a use outside any function
			if err != nil {
				return err
			}
			if fn, ok := decl.(*ast.FuncDecl); ok {
				user = fn.Name.Name
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				var name string
				switch n := n.(type) {
				case *ast.SelectorExpr:
					name = n.Sel.Name
				case *ast.KeyValueExpr:
					if key, ok := n.Key.(*ast.Ident); ok {
						name = key.Name
					}
				}
				if want[name] != nil {
					uses[name] = append(uses[name], user)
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
