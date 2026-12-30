package forge_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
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

// TestOnlyTheUpgradeMerges keeps the engine from merging any pull request but its own upgrade
// (NFR-2): the merge is on Admin and not on Forge, which is all dispatch and boardsync see, and no
// package but internal/upgrade, the port and its adapters names it.
func TestOnlyTheUpgradeMerges(t *testing.T) {
	const merge = "MergePullRequest"
	if _, ok := reflect.TypeFor[forge.Forge]().MethodByName(merge); ok {
		t.Errorf("forge.Forge has %s: a ticket or an agent run could reach it", merge)
	}
	if _, ok := reflect.TypeFor[forge.Admin]().MethodByName(merge); !ok {
		t.Errorf("forge.Admin has no %s", merge)
	}

	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	inPort := 0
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
		rel = filepath.ToSlash(rel)
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != merge {
				return true
			}
			switch {
			case strings.HasPrefix(rel, "internal/forge/"):
				inPort++
			case !strings.HasPrefix(rel, "internal/upgrade/"):
				t.Errorf("%s uses %s: only internal/upgrade may", rel, merge)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if inPort == 0 { // the port's own tests call it, so the walk must meet it
		t.Fatalf("no use of %s found under %s: the walk missed the module", merge, root)
	}
}

// platformName matches a platform's name, in any case.
var platformName = regexp.MustCompile(`(?i)gitea|github`)

// actionsContext is the github context of Actions expressions, and the files a step writes variables, outputs
// and paths for later steps to, which both platforms speak. It names its fields, so that a URL such as
// github.com still counts as naming a platform.
var actionsContext = regexp.MustCompile(`\bgithub\.(event_name|event|server_url|repository|run_id|sha|ref)\b|\bGITHUB_(ENV|OUTPUT|PATH)\b`)

// neutral drops what may name a platform without tying the code to one: the Actions context, and
// the list of every platform's CI directory.
func neutral(s string) string {
	s = actionsContext.ReplaceAllString(s, "")
	return strings.ReplaceAll(s, "`.gitea/`, `.github/`", "")
}

// TestNoPlatformIsNamedInTheDomain is the second half of C1: outside the port, its adapters and
// cmd/harness, no code string, onboarding template or agent prompt names a platform. Comments may.
func TestNoPlatformIsNamedInTheDomain(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	// Allowed: gitops.ProtectedPrefixes lists every platform's CI directory on purpose; the
	// refine-ticket skill is a local helper that reads and writes issues through the Gitea MCP tools.
	allowed := map[string]bool{
		`internal/gitops/gitops.go: ".gitea/"`:  true,
		`internal/gitops/gitops.go: ".github/"`: true,
		// The download of golangci-lint, not the platform: the setup that gives a migrated
		// repository the golangci-lint its runner image carried.
		`internal/upgrade/migrate.go: "https://raw.githubusercontent.com/golangci/golangci-lint/"`: true,
		// The variables the Actions runner of both platforms sets; the package is for tests only.
		`internal/handofftest/handofftest.go: "GITHUB_EVENT_NAME"`: true,
		`internal/handofftest/handofftest.go: "GITHUB_REF"`:        true,
	}
	skip := func(rel string) bool {
		return strings.HasPrefix(rel, "internal/forge") || strings.HasPrefix(rel, "internal/skill") || !strings.HasPrefix(rel, "internal/")
	}

	err = filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if skip(rel) {
			return nil
		}
		switch {
		case strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, "_test.go"):
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				if platformName.MatchString(neutral(lit.Value)) && !allowed[rel+": "+lit.Value] {
					t.Errorf("%s names a platform in %s", rel, lit.Value)
				}
				return true
			})
		case strings.HasSuffix(rel, ".tmpl"):
			checkText(t, path, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	prompts, err := filepath.Glob(filepath.Join(root, "harness", "prompts", "*.md"))
	if err != nil || len(prompts) == 0 {
		t.Fatalf("no prompts found: %v", err)
	}
	for _, p := range prompts {
		rel, _ := filepath.Rel(root, p)
		checkText(t, p, filepath.ToSlash(rel))
	}
}

func checkText(t *testing.T, path, rel string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(raw), "\n") {
		if platformName.MatchString(neutral(line)) {
			t.Errorf("%s:%d names a platform: %s", rel, i+1, strings.TrimSpace(line))
		}
	}
}

// TestOnlyTheGiteaAdapterKnowsTheSplitMarker is the first part of C10: how a part is linked to its
// ticket is the platform's business (forge.Parts, G8). On Gitea it is a marker in the part's body;
// no other Go file, tests included, writes or reads it.
func TestOnlyTheGiteaAdapterKnowsTheSplitMarker(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	marker := "ai-harness:" + "split-from" // split so that this file does not name it
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if !strings.HasSuffix(rel, ".go") || strings.HasPrefix(rel, "internal/forge/gitea/") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(raw), marker) {
			t.Errorf("%s names the split-from marker: only the Gitea adapter may", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
