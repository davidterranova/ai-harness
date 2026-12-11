package forge_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const module = "git.cbx95.kitesize.fr/davidterranova/ai-harness"

// TestOnlyTheCLIImportsAnAdapter keeps the port the only way to a platform: no package but
// cmd/harness imports an adapter (internal/forge/<name>), and an adapter imports no domain package.
func TestOnlyTheCLIImportsAnAdapter(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	isAdapter := func(pkg string) bool {
		rest, ok := strings.CutPrefix(pkg, "internal/forge/")
		return ok && rest != "" && !strings.HasPrefix(rest, "forgetest")
	}
	inPort := func(pkg string) bool { return pkg == "internal/forge" || strings.HasPrefix(pkg, "internal/forge/") }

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
		rel, _ := filepath.Rel(root, path)
		dir := filepath.ToSlash(filepath.Dir(rel))
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		checked++
		for _, spec := range file.Imports {
			imp, _ := strconv.Unquote(spec.Path.Value)
			pkg, ok := strings.CutPrefix(imp, module+"/")
			if !ok {
				continue
			}
			switch {
			case isAdapter(pkg) && dir != "cmd/harness" && !strings.HasPrefix(dir, pkg):
				t.Errorf("%s imports the adapter %s: only cmd/harness may", rel, pkg)
			case inPort(dir) && !inPort(pkg):
				t.Errorf("%s, in the port, imports %s: the port and its adapters import no domain package", rel, pkg)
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
