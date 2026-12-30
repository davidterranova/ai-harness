// Package site tests the documentation site on real Hugo builds: the pages, the links, the menu and the
// markup a visitor gets.
package site

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

const (
	mirror      = "https://github.com/davidterranova/ai-harness"
	versionFile = "internal/version/version.go"
)

// inputs is what a build reads, by its path in the repository.
var inputs = []string{
	"docs/usage.md", "docs/usage", "docs/onboarding.md", "docs/releases.md", versionFile,
	"site/hugo.yaml", "site/content", "site/layouts", "site/assets",
}

// references gives the reference files of the repository.
func references(t *testing.T) []string {
	t.Helper()
	pages, err := filepath.Glob("../docs/usage/*.md")
	if err != nil || len(pages) == 0 {
		t.Fatalf("no pages in docs/usage: %v", err)
	}
	files := []string{"docs/usage.md", "docs/onboarding.md", "docs/releases.md"}
	for _, p := range pages {
		files = append(files, strings.TrimPrefix(filepath.ToSlash(p), "../"))
	}
	return files
}

// unchanged holds the build of the site as it is, which several tests read.
var unchanged map[string]string

// build builds a copy of the site, with changes (contents by path in the repository) made to it, and
// returns the built files by their path.
func build(t *testing.T, changes map[string]string) map[string]string {
	t.Helper()
	if len(changes) == 0 && unchanged != nil {
		return unchanged
	}
	files, out, err := tryBuild(t, changes)
	if err != nil {
		t.Fatalf("hugo: %v\n%s", err, out)
	}
	if len(changes) == 0 {
		unchanged = files
	}
	return files
}

func tryBuild(t *testing.T, changes map[string]string) (map[string]string, string, error) {
	t.Helper()
	repo, public := t.TempDir(), t.TempDir()
	for _, in := range inputs {
		copyTree(t, filepath.Join("..", in), filepath.Join(repo, in))
	}
	for name, text := range changes {
		write(t, filepath.Join(repo, name), []byte(text))
	}
	cmd := exec.Command("go", "tool", "hugo", "--source", filepath.Join(repo, "site"), "--destination", public)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0") // as in the Makefile
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, string(out), err
	}
	files := map[string]string{}
	err := filepath.WalkDir(public, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(name)
		rel, _ := filepath.Rel(public, name)
		files[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files, "", nil
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(from, name)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(name)
		if err == nil {
			write(t, filepath.Join(to, rel), b)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, name string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// output is the built file of a reference file.
func output(source string) string { return strings.TrimSuffix(source, ".md") + "/index.html" }

// page parses a built page.
func page(t *testing.T, files map[string]string, name string) *html.Node {
	t.Helper()
	text, ok := files[name]
	if !ok {
		t.Fatalf("the site has no %s", name)
	}
	doc, err := html.Parse(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// all gives the elements under n that match, in document order.
func all(n *html.Node, match func(*html.Node) bool) []*html.Node {
	var found []*html.Node
	for d := range n.Descendants() {
		if d.Type == html.ElementNode && match(d) {
			found = append(found, d)
		}
	}
	return found
}

func tag(names ...string) func(*html.Node) bool {
	return func(n *html.Node) bool { return slices.Contains(names, n.Data) }
}

func class(name string) func(*html.Node) bool {
	return func(n *html.Node) bool { return slices.Contains(strings.Fields(attr(n, "class")), name) }
}

// one gives the only element under n that matches.
func one(t *testing.T, n *html.Node, what string, match func(*html.Node) bool) *html.Node {
	t.Helper()
	found := all(n, match)
	if len(found) != 1 {
		t.Fatalf("found %d of %s, want 1", len(found), what)
	}
	return found[0]
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func has(n *html.Node, key string) bool {
	return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == key })
}

func text(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode {
			b.WriteString(d.Data)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func texts(nodes []*html.Node) []string {
	var out []string
	for _, n := range nodes {
		out = append(out, text(n))
	}
	return out
}

func htmlPages(files map[string]string) []string {
	var names []string
	for name := range files {
		if path.Ext(name) == ".html" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func css(t *testing.T, files map[string]string) string {
	t.Helper()
	for name, text := range files {
		if path.Ext(name) == ".css" {
			return text
		}
	}
	t.Fatal("the site has no style sheet")
	return ""
}

// AC-1: one page per reference file, at its path in the repository, titled by its first-level heading.
func TestEachReferenceFileIsAPage(t *testing.T) {
	files := build(t, nil)
	want := []string{"404.html", "index.html"}
	for _, source := range references(t) {
		want = append(want, output(source))
		title, _, _ := strings.Cut(strings.TrimPrefix(read(t, source), "# "), "\n")
		title = strings.ReplaceAll(title, "`", "")
		doc := page(t, files, output(source))
		if got := text(one(t, doc, "h1", tag("h1"))); got != title {
			t.Errorf("%s: the heading is %q, want %q", source, got, title)
		}
		if got := text(one(t, doc, "title", tag("title"))); got != title+" · AI Harness" {
			t.Errorf("%s: the title is %q", source, got)
		}
	}
	slices.Sort(want)
	if got := htmlPages(files); !slices.Equal(got, want) {
		t.Errorf("the site holds %q\nwant %q", got, want)
	}
}

// AC-1: Hugo stays out of the engine's module, which the runner image downloads.
func TestHugoIsOnlyInTheSiteModule(t *testing.T) {
	for _, name := range []string{"go.mod", "go.sum"} {
		if strings.Contains(read(t, name), "gohugoio") {
			t.Errorf("the root %s names Hugo", name)
		}
	}
}

// AC-2: a new page needs no other change; the menu keeps the order of the table of contents.
func TestMenu(t *testing.T) {
	files := build(t, map[string]string{"docs/usage/a-new-page.md": "# A `new` page\n\nText.\n"})
	doc := page(t, files, "docs/usage/a-new-page/index.html")
	menus := all(doc, func(n *html.Node) bool { return n.Data == "nav" && attr(n, "aria-label") == "Site" })
	if len(menus) != 2 {
		t.Fatalf("found %d menus, want the folded one and the column", len(menus))
	}
	want := []string{
		"/docs/usage/", "/docs/usage/tickets/", "/docs/usage/commands/", "/docs/usage/feature-workflow/",
		"/docs/usage/split-tickets/", "/docs/usage/other-workflows/", "/docs/usage/involvement-level/",
		"/docs/usage/review/", "/docs/usage/limits-and-cost/", "/docs/usage/troubleshooting/",
		"/docs/usage/security/", "/docs/usage/configuration/", "/docs/usage/operators/",
		"/docs/usage/a-new-page/", "/docs/onboarding/", "/docs/releases/",
	}
	for _, menu := range menus {
		var got, current []string
		for _, a := range all(menu, tag("a")) {
			got = append(got, attr(a, "href"))
			if attr(a, "aria-current") == "page" {
				current = append(current, text(a))
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("the menu lists %q\nwant %q", got, want)
		}
		if !slices.Equal(current, []string{"A new page"}) {
			t.Errorf("the current page of the menu is %q", current)
		}
	}
}

// AC-3: each relative link leads to the page and the section of the site, or to the mirror.
func TestLinkRewriting(t *testing.T) {
	tests := []struct{ link, want string }{
		{"#same-1", "#same-1"},
		{"tickets.md", "/docs/usage/tickets/"},
		{"tickets.md#day-to-day", "/docs/usage/tickets/#day-to-day"},
		{"../usage.md#table-of-contents", "/docs/usage/#table-of-contents"},
		{"./../onboarding.md", "/docs/onboarding/"},
		{"../plans/gitea-harness.md", mirror + "/blob/main/docs/plans/gitea-harness.md"},
		{"../plans/gitea-harness.md#decisions", mirror + "/blob/main/docs/plans/gitea-harness.md#decisions"},
		{"../../harness/claude.yaml", mirror + "/blob/main/harness/claude.yaml"},
		{"gone.md#x", mirror + "/blob/main/docs/usage/gone.md#x"},
		{"https://example.org/a.md#b", "https://example.org/a.md#b"},
		{"mailto:a@example.org", "mailto:a@example.org"},
	}
	source := "# Links\n\n## Same\n\n## Same\n\n"
	for _, tt := range tests {
		source += fmt.Sprintf("- [link](%s)\n", tt.link)
	}
	files := build(t, map[string]string{"docs/usage/links.md": source})
	var got []string
	for _, a := range all(one(t, page(t, files, "docs/usage/links/index.html"), "main", tag("main")), tag("a")) {
		if text(a) == "link" {
			got = append(got, attr(a, "href"))
		}
	}
	if len(got) != len(tests) {
		t.Fatalf("found %d links, want %d", len(got), len(tests))
	}
	for i, tt := range tests {
		if got[i] != tt.want {
			t.Errorf("link %q leads to %q, want %q", tt.link, got[i], tt.want)
		}
	}
}

// AC-3: on the real site, each internal link reaches a page and a section that exist.
func TestInternalLinksReachTheirSection(t *testing.T) {
	files := build(t, nil)
	ids := map[string]map[string]bool{}
	for _, name := range htmlPages(files) {
		ids[name] = map[string]bool{}
		for _, n := range all(page(t, files, name), func(n *html.Node) bool { return attr(n, "id") != "" }) {
			if id := attr(n, "id"); ids[name][id] {
				t.Errorf("%s holds the id %q twice", name, id)
			} else {
				ids[name][id] = true
			}
		}
	}
	checked := 0
	for _, name := range htmlPages(files) {
		for _, a := range all(page(t, files, name), tag("a")) {
			u, err := url.Parse(attr(a, "href"))
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			if u.IsAbs() {
				continue
			}
			to := name
			if u.Path != "" {
				to = strings.TrimPrefix(path.Join(u.Path, "index.html"), "/")
			}
			checked++
			if _, ok := files[to]; !ok {
				t.Errorf("%s: %q leads to no page", name, u)
			} else if u.Fragment != "" && !ids[to][u.Fragment] {
				t.Errorf("%s: %q leads to no section", name, u)
			}
		}
	}
	if checked == 0 {
		t.Error("the site holds no internal link")
	}
}

// AC-3, AC-4, AC-6: the check finds nothing on the real site, and fails naming each problem of a site built
// from sources that hold some. Its rules are tested in internal/check.
func TestSiteCheck(t *testing.T) {
	tests := []struct {
		name    string
		changes map[string]string
		want    []string // the lines it prints
	}{
		{"the real site", nil, nil},
		{"broken links", map[string]string{
			"docs/usage/links.md": "# Links\n\n[page](gone.md) and [section](tickets.md#gone)\n",
		}, []string{
			`/docs/usage/links/: the link "/docs/usage/tickets/#gone" leads to no section of its page`,
			`/docs/usage/links/: the link "` + mirror + `/blob/main/docs/usage/gone.md" leads to no file of the repository`,
		}},
		{"a resource of another host", map[string]string{
			"docs/usage/image.md": "# Image\n\n![x](https://example.org/a.png)\n",
		}, []string{`/docs/usage/image/: the resource "https://example.org/a.png" is loaded from another host`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			public := t.TempDir()
			for name, text := range build(t, tt.changes) {
				write(t, filepath.Join(public, name), []byte(text))
			}
			cmd := exec.Command("go", "run", "./cmd/sitecheck", public)
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
			var stderr strings.Builder
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if failed := err != nil; failed != (len(tt.want) > 0) {
				t.Errorf("the check ends with %v\n%s", err, stderr.String())
			}
			if got := strings.FieldsFunc(string(out), func(r rune) bool { return r == '\n' }); !slices.Equal(got, tt.want) {
				t.Errorf("the check prints %q\nwant %q", got, tt.want)
			}
		})
	}
}

// The anchors are those of Gitea and GitHub, by the rule of internal/docs/docs_test.go.
func TestAnchors(t *testing.T) {
	tests := []struct{ heading, want string }{
		{"The UX state (`feature@12`)", "the-ux-state-feature12"},
		{"The label needs/you", "the-label-needsyou"},
		{"Creating `ONBOARD_GITHUB_TOKEN`", "creating-onboard_github_token"},
		{"What's next, and why?", "whats-next-and-why"},
		{"A - B", "a---b"},
		{"v0.23.0", "v0230"},
		{"État {braces}", "état-braces"},
		{"Same", "same"},
		{"Same", "same-1"},
		{"Same", "same-2"},
	}
	source := "# Anchors\n"
	for _, tt := range tests {
		source += "\n## " + tt.heading + "\n"
	}
	files := build(t, map[string]string{"docs/usage/anchors.md": source})
	headings := all(page(t, files, "docs/usage/anchors/index.html"), tag("h2"))
	if len(headings) != len(tests) {
		t.Fatalf("found %d headings, want %d", len(headings), len(tests))
	}
	for i, tt := range tests {
		if got := attr(headings[i], "id"); got != tt.want {
			t.Errorf("the anchor of %q is %q, want %q", tt.heading, got, tt.want)
		}
	}
}

var (
	cssLoadRE = regexp.MustCompile(`(?i)@import|url\(`)
	// fetchMethodRE is the definition of a method, not a call: fetch(a,b){
	fetchMethodRE = regexp.MustCompile(`fetch\([\w$]+(?:,[\w$]+)*\)\{`)
	loadCallRE    = regexp.MustCompile(`(?:^|[^.\w$])(?:fetch|import)\(|(?:window|globalThis|self)\.fetch|importScripts|XMLHttpRequest|WebSocket|EventSource|sendBeacon|new (?:Worker|Image|FontFace)\b|createElement\(["'](?:script|link|img|iframe)`)
)

// AC-6: the pages load only files of the site, and the style sheet loads nothing.
func TestNothingIsLoadedFromAnotherHost(t *testing.T) {
	files := build(t, nil)
	for _, name := range htmlPages(files) {
		for _, n := range all(page(t, files, name), func(n *html.Node) bool { return n.Data != "a" }) {
			for _, a := range n.Attr {
				if !slices.Contains([]string{"src", "srcset", "href", "data", "poster", "action", "style"}, a.Key) || a.Val == "data:," {
					continue
				}
				if _, ok := files[strings.TrimPrefix(a.Val, "/")]; !ok {
					t.Errorf("%s: <%s %s=%q> is no file of the site", name, n.Data, a.Key, a.Val)
				}
			}
		}
	}
	if m := cssLoadRE.FindString(css(t, files)); m != "" {
		t.Errorf("the style sheet loads a resource: %s", m)
	}
	for name, text := range files {
		if strings.HasPrefix(name, "mermaid/") {
			// Its text holds addresses (licences, examples) and methods named fetch, but no way to load.
			if m := loadCallRE.FindString(fetchMethodRE.ReplaceAllString(text, "")); m != "" {
				t.Errorf("%s can make a request: %q", name, m)
			}
			continue
		}
		if strings.HasPrefix(name, "js/search.") {
			// Its one request is for the search data, whose address TestSearchPanel checks.
			text = strings.Replace(text, "fetch(searchPanel.dataset.records)", "", 1)
		}
		if path.Ext(name) == ".js" && regexp.MustCompile(`https?:|fetch|import|XMLHttpRequest`).MatchString(text) {
			t.Errorf("%s makes a request", name)
		}
	}
}

// AC-10: the menu and "On this page" open with HTML alone, on every page, the unknown address included.
func TestNavigationNeedsNoScript(t *testing.T) {
	files := build(t, nil)
	for _, name := range htmlPages(files) {
		doc := page(t, files, name)
		menu := one(t, doc, "details.menu", class("menu"))
		if menu.Data != "details" || text(one(t, menu, "summary", tag("summary"))) == "" || len(all(menu, tag("a"))) == 0 {
			t.Errorf("%s: the menu does not open with HTML alone", name)
		}
		// EC-7 of #763: only the search needs a script, and nothing of it shows without one.
		for _, n := range all(doc, func(n *html.Node) bool { return has(n, "hidden") || n.Data == "button" }) {
			hiddenSearch := class("search-button")(n) && has(n, "hidden")
			if !hiddenSearch && !class("search-close")(n) {
				t.Errorf("%s: a <%s class=%q> needs a script", name, n.Data, attr(n, "class"))
			}
		}
		if panel := one(t, doc, "dialog", tag("dialog")); has(panel, "open") || len(all(panel, class("search-close"))) != 1 {
			t.Errorf("%s: the search panel shows without a script, or has no button to close it", name)
		}
	}
	var got []string
	for _, a := range all(one(t, page(t, files, "404.html"), "main", tag("main")), tag("a")) {
		got = append(got, attr(a, "href"))
	}
	if want := []string{"/", "/docs/usage/"}; !slices.Equal(got, want) {
		t.Errorf("the page for an unknown address links to %q, want %q", got, want)
	}
}

// UX-21: "On this page" lists two heading levels and their number, and needs two sections.
func TestOnThisPage(t *testing.T) {
	files := build(t, map[string]string{
		"docs/usage/long.md":  "# Long\n\n## One\n\n### Two `x`\n\n#### Deep\n\n## Three\n",
		"docs/usage/short.md": "# Short\n\n## One\n",
	})
	long := page(t, files, "docs/usage/long/index.html")
	lists := all(long, func(n *html.Node) bool { return n.Data == "nav" && attr(n, "aria-label") == "On this page" })
	if len(lists) != 2 {
		t.Fatalf("found %d lists, want the folded one and the column", len(lists))
	}
	for _, l := range lists {
		if got, want := texts(all(l, tag("a"))), []string{"One", "Two x", "Three"}; !slices.Equal(got, want) {
			t.Errorf("the list holds %q, want %q", got, want)
		}
	}
	toc := one(t, long, "details.toc", class("toc"))
	if got := text(one(t, toc, "summary", tag("summary"))); toc.Data != "details" || got != "On this page (3 sections)" {
		t.Errorf("the folded list is a %s titled %q", toc.Data, got)
	}
	if n := all(page(t, files, "docs/usage/short/index.html"), func(n *html.Node) bool { return attr(n, "aria-label") == "On this page" }); len(n) > 0 {
		t.Error("a page of one section shows the list")
	}
}

// AC-11: every table and code block sits in a named area that takes focus.
func TestScrollAreas(t *testing.T) {
	files := build(t, map[string]string{"docs/usage/areas.md": "# Areas\n\n```sh\na <b>\n```\n\n## A & `b`\n\n| x |\n|--:|\n| 1 |\n\n" +
		"> ```\n> quoted\n> ```\n\n```mermaid\nflowchart LR\n```\n",
		// Code blocks written by indentation, for which Hugo has no hook.
		"docs/usage/indented.md": "# Indented\n\n    first <b>\n\n## Same `$1` & more\n\n    twice\n\nText.\n\n    twice\n\n---\n\n" +
			"- item\n\n      in a list\n\n-     starts an item\n\n>     quoted\n\n```\n<pre><code>fenced</code></pre>\n```\n\n### Last\n\n    a\n\n    b\n"})
	for _, name := range htmlPages(files) {
		for _, n := range all(page(t, files, name), tag("pre", "table")) {
			area := n.Parent
			if !class("scroll")(area) || attr(area, "tabindex") != "0" || attr(area, "role") != "group" ||
				!regexp.MustCompile(`^(Table|Code|Diagram): \S`).MatchString(attr(area, "aria-label")) {
				t.Errorf("%s: a <%s> is in no named area that takes focus: %.60q", name, n.Data, text(n))
			}
		}
	}
	for name, want := range map[string][]string{
		"docs/usage/areas/index.html": {
			"Code: Areas = a <b>", "Table: A & b = x 1", "Code: A & b = quoted", "Diagram: A & b = flowchart LR",
		},
		"docs/usage/indented/index.html": {
			"Code: Indented = first <b>", "Code: Same $1 & more = twice", "Code: Same $1 & more = twice",
			"Code: Same $1 & more = in a list", "Code: Same $1 & more = starts an item", "Code: Same $1 & more = quoted",
			"Code: Same $1 & more = <pre><code>fenced</code></pre>", "Code: Last = a b",
		},
	} {
		var got []string
		for _, n := range all(page(t, files, name), class("scroll")) {
			got = append(got, attr(n, "aria-label")+" = "+text(n))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: the areas are %q\nwant %q", name, got, want)
		}
	}
	if !regexp.MustCompile(`(?s)\.scroll \{[^}]*overflow-x: auto`).MatchString(css(t, files)) {
		t.Error("an area does not scroll on its own")
	}
}

var mermaidBlockRE = regexp.MustCompile("(?ms)^```mermaid\n(.*?)^```$")

// asset gives the name and the text of the only built file whose name starts with prefix.
func asset(t *testing.T, files map[string]string, prefix string) (string, string) {
	t.Helper()
	var names []string
	for name := range files {
		if strings.HasPrefix(name, prefix) {
			names = append(names, name)
		}
	}
	if len(names) != 1 {
		t.Fatalf("the site holds %q, want one file %s…", names, prefix)
	}
	return names[0], files[names[0]]
}

// AC-6 of #764: a page loads Mermaid, from the site, when it holds a diagram and only then.
func TestMermaidIsLoadedOnPagesWithADiagram(t *testing.T) {
	files := build(t, nil)
	library, _ := asset(t, files, "mermaid/")
	loader, _ := asset(t, files, "js/diagrams.")
	withDiagram := map[string]bool{}
	for _, source := range references(t) {
		withDiagram[output(source)] = mermaidBlockRE.MatchString(read(t, source))
	}
	loaded := 0
	for _, name := range htmlPages(files) {
		var got, want []string
		for _, s := range all(page(t, files, name), tag("script")) {
			if src := attr(s, "src"); !strings.HasPrefix(src, "/js/site.") && !strings.HasPrefix(src, "/js/search.") {
				got = append(got, src)
			}
		}
		if withDiagram[name] {
			loaded++
			want = []string{"/" + library, "/" + loader} // the loader needs the library
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s loads %q for its diagrams, want %q", name, got, want)
		}
	}
	if loaded == 0 {
		t.Error("no page holds a diagram")
	}
}

// AC-11 of #764: each diagram of the reference is in its page as written, in an area named as a diagram.
func TestDiagramSourceIsInThePage(t *testing.T) {
	files := build(t, nil)
	for _, source := range references(t) {
		blocks := mermaidBlockRE.FindAllStringSubmatch(read(t, source), -1)
		codes := all(page(t, files, output(source)), class("language-mermaid"))
		if len(codes) != len(blocks) {
			t.Errorf("%s: the page holds %d diagrams, want %d", source, len(codes), len(blocks))
			continue
		}
		for i, code := range codes {
			if code.FirstChild == nil || strings.TrimSpace(code.FirstChild.Data) != strings.TrimSpace(blocks[i][1]) {
				t.Errorf("%s: diagram %d is not in the page as written", source, i+1)
			}
			if area := code.Parent.Parent; !class("scroll")(area) || attr(area, "tabindex") != "0" ||
				!strings.HasPrefix(attr(area, "aria-label"), "Diagram: ") {
				t.Errorf("%s: diagram %d is in no named area that takes focus", source, i+1)
			}
		}
	}
}

// AC-11 of #764: the colours of a diagram are those of the palette, which has a light and a dark set, and
// a change of mode draws again. No browser runs here, so this reads the script.
func TestDiagramsAreDrawnInTheColoursOfTheMode(t *testing.T) {
	files := build(t, nil)
	_, script := asset(t, files, "js/diagrams.")
	sets := regexp.MustCompile(`(?s):root \{.*?\}`).FindAllString(css(t, files), -1)
	if len(sets) != 2 {
		t.Fatalf("found %d palettes, want a light and a dark one", len(sets))
	}
	names := regexp.MustCompile(`colour\("(--[\w-]+)"\)`).FindAllStringSubmatch(script, -1)
	if len(names) == 0 {
		t.Error("the script reads no colour of the palette")
	}
	for _, name := range names {
		for i, set := range sets {
			if !strings.Contains(set, name[1]+": #") {
				t.Errorf("palette %d has no %s, which a diagram uses", i, name[1])
			}
		}
	}
	if m := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|rgb|hsl`).FindString(script); m != "" {
		t.Errorf("the script holds a colour of its own: %q", m)
	}
	for _, want := range []string{
		`matchMedia("(prefers-color-scheme: dark)")`, `addEventListener("change", drawDiagrams)`,
		`securityLevel: "strict"`, `startOnLoad: false`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the script lacks %s", want)
		}
	}
}

// FR-10 and UX-28 of #764: a diagram keeps its natural size, and its area scrolls. Mermaid itself gives a
// drawing the width of its area, at most the natural one. No browser runs here, so this reads the script.
func TestDiagramsKeepTheirNaturalSize(t *testing.T) {
	_, script := asset(t, build(t, nil), "js/diagrams.")
	for _, want := range []string{
		`image.setAttribute("width", image.viewBox.baseVal.width)`,
		`image.setAttribute("height", image.viewBox.baseVal.height)`,
		`image.style.maxWidth = "none"`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the script lacks %s", want)
		}
	}
}

// EC-7 of #764: the source of a diagram that cannot be drawn shows: it is hidden only once the last step of
// the drawing has passed. No browser runs here, so this reads the script.
func TestSourceShowsWhenADiagramCannotBeDrawn(t *testing.T) {
	_, script := asset(t, build(t, nil), "js/diagrams.")
	for _, want := range []string{
		`suppressErrorRendering: true`, // else Mermaid leaves a drawing of its own error in the page
		`let drawn = false;`,
		"drawn = true;\n  } catch (error) {",
		`if (drawn) area.append(drawing);`,
		`source.hidden = drawn;`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the script lacks %q", want)
		}
	}
	if n := strings.Count(script, ".hidden"); n != 1 {
		t.Errorf("the script sets or reads .hidden %d times, want once", n)
	}
}

// The record beside the Mermaid file names the file that the site serves.
func TestMermaidFileIsTheRecordedOne(t *testing.T) {
	_, library := asset(t, build(t, nil), "mermaid/")
	record := read(t, "site/assets/mermaid/README.md")
	if sum := fmt.Sprintf("%x", sha256.Sum256([]byte(library))); !strings.Contains(record, "| SHA-256 | `"+sum+"` |") {
		t.Errorf("the record does not hold the SHA-256 of the file, %s", sum)
	}
	version := regexp.MustCompile(`\| Version \| (\S+) \|`).FindStringSubmatch(record)
	if version == nil || !strings.Contains(library, `"`+version[1]+`"`) {
		t.Errorf("the file is not of the recorded version %q", version)
	}
}

// searchRecord is a record of the search data: a section of a page.
type searchRecord struct{ Page, Section, URL, Text string }

func searchRecords(t *testing.T, files map[string]string) []searchRecord {
	t.Helper()
	var records []searchRecord
	if err := json.Unmarshal([]byte(files["search.json"]), &records); err != nil {
		t.Fatalf("read the search data: %v", err)
	}
	return records
}

// AC-2 and AC-9 of #763: the search data holds each section of each page, a new page included, as plain text.
func TestSearchData(t *testing.T) {
	files := build(t, map[string]string{"docs/usage/a-new-page.md": "# A `new` page\n\nIntro with a [link](tickets.md).\n\n" +
		"## Samples & `<tags>`\n\n```sh\necho \"<b>$1</b>\" && ls\n```\n\n---\n\nAfter the line.\n\n| A | B |\n|---|---|\n| one | two |\n\n" +
		"### Empty\n\n### Last\n\n- item\n- *other*\n"})
	records := searchRecords(t, files)

	var got []searchRecord
	covered := map[string]bool{}
	for _, r := range records {
		covered[r.URL] = true
		if strings.HasPrefix(r.URL, "/docs/usage/a-new-page/") {
			got = append(got, r)
		}
	}
	const address = "/docs/usage/a-new-page/#"
	want := []searchRecord{
		{"A new page", "A new page", address + "a-new-page", "Intro with a link."},
		{"A new page", "Samples & <tags>", address + "samples--tags", `echo "<b>$1</b>" && ls After the line. A B one two`},
		{"A new page", "Empty", address + "empty", ""},
		{"A new page", "Last", address + "last", "item other"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("the records of the new page are %q\nwant %q", got, want)
	}

	sections := 0
	for _, name := range htmlPages(files) {
		if name == "404.html" {
			continue // A-1 of #763
		}
		for _, h := range all(one(t, page(t, files, name), "main", tag("main")), tag("h1", "h2", "h3", "h4", "h5", "h6")) {
			sections++
			if address := "/" + strings.TrimSuffix(name, "index.html") + "#" + attr(h, "id"); !covered[address] {
				t.Errorf("the search data lacks %s", address)
			}
		}
	}
	if len(records) != sections {
		t.Errorf("the search data holds %d records, want one for each of the %d sections", len(records), sections)
	}
}

// AC-9 and AC-19 of #763: results open in a panel of the current page, on every page, with a message for each
// state. No browser runs here, so this reads the markup and the script.
func TestSearchPanel(t *testing.T) {
	files := build(t, nil)
	name, script := asset(t, files, "js/search.")
	for _, p := range htmlPages(files) { // TestEachReferenceFileIsAPage holds that none is a results page
		doc := page(t, files, p)
		one(t, doc, "search script", func(n *html.Node) bool { return attr(n, "src") == "/"+name })
		one(t, one(t, doc, "header", tag("header")), "search button", class("search-button"))
		panel := one(t, doc, "dialog", tag("dialog"))
		if attr(panel, "aria-label") == "" || attr(one(t, panel, "field", tag("input")), "aria-label") == "" {
			t.Errorf("%s: the panel or its field has no name", p)
		}
		if got := attr(panel, "data-records"); got != "/search.json" {
			t.Errorf("%s: the search data is at %q", p, got)
		}
		for _, c := range []string{"search-message", "search-more"} {
			if attr(one(t, panel, c, class(c)), "role") != "status" {
				t.Errorf("%s: the text of %s is not announced", p, c)
			}
		}
	}
	for _, want := range []string{
		`"Type a word, for example: budget"`,
		`"Loading the search…"`,
		"`No result for \"${query}\". Try another word, or use the menu.`",
		`"Search is unavailable. Use the menu to find a page."`,
		"`Showing ${searchLimit} of ${found.length}. Add a word to narrow the list.`",
		`const searchLimit = 20;`,
		`searchButton.hidden = false;`,
		`searchPanel.showModal();`, // a modal dialog closes on Escape
		`searchField.focus();`,
		`searchPanel.close();`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the script lacks %s", want)
		}
	}
	if m := regexp.MustCompile(`"cancel"|"Escape"`).FindString(script); m != "" {
		t.Errorf("the script changes what Escape does: %s", m)
	}
	// NFR-1: the text of the data never runs as HTML.
	if m := regexp.MustCompile(`innerHTML|outerHTML|insertAdjacentHTML|setHTML|document\.write|DOMParser|createContextualFragment|srcdoc|eval\(|Function\(`).FindString(script); m != "" {
		t.Errorf("the script inserts HTML: %s", m)
	}
}

// AC-12: the footer of every page shows the Version constant, and links to the releases.
func TestRelease(t *testing.T) {
	files := build(t, map[string]string{versionFile: "package version\n\nconst Version = \"v9.8.7\"\n"})
	for _, name := range htmlPages(files) {
		footer := one(t, page(t, files, name), "footer", tag("footer"))
		if !strings.HasPrefix(text(footer), "Release v9.8.7 · All releases") {
			t.Errorf("%s: the footer says %q", name, text(footer))
		}
		if got := attr(all(footer, tag("a"))[0], "href"); got != "https://git.cbx95.kitesize.fr/homelab/ai-harness/releases" {
			t.Errorf("%s: the footer links to %q", name, got)
		}
	}
}

func TestUnreadableReleaseFailsTheBuild(t *testing.T) {
	for name, text := range map[string]string{
		"no constant":   "package version\n",
		"empty":         "package version\n\nconst Version = \"\"\n",
		"two constants": "package version\n\nconst Version = \"v1.0.0\"\nconst Version = \"v2.0.0\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, out, err := tryBuild(t, map[string]string{versionFile: text})
			if err == nil {
				t.Fatal("the build passed")
			}
			if !strings.Contains(out, versionFile) {
				t.Errorf("the error does not name %s:\n%s", versionFile, out)
			}
		})
	}
}

// AC-14: the reference has nothing that only the site understands, and names a placeholder repository.
func TestReferenceFiles(t *testing.T) {
	for _, source := range references(t) {
		body := read(t, source)
		if !strings.HasPrefix(body, "# ") {
			t.Errorf("%s does not start with its title", source)
		}
		if strings.Contains(body, "{{<") || strings.Contains(body, "{{%") {
			t.Errorf("%s holds a shortcode", source)
		}
		if strings.Contains(body, "homelab/cqrs") {
			t.Errorf("%s names homelab/cqrs", source)
		}
	}
}

// AC-15, AC-18: one palette with a dark set the device picks, system fonts, a text logo and no button for
// the mode: the header's only button is the search.
func TestIdentity(t *testing.T) {
	files := build(t, nil)
	style := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(css(t, files), "")
	roots := regexp.MustCompile(`(?s):root \{.*?\}`)
	sets := roots.FindAllString(style, -1)
	if len(sets) != 2 || !regexp.MustCompile(`@media \(prefers-color-scheme: dark\) \{\s*:root \{`).MatchString(style) {
		t.Fatalf("found %d palettes, want a light one and a dark one behind the device's setting", len(sets))
	}
	for i, want := range [][]string{
		{"--page: #ffffff", "--surface: #f3f4f6", "--text: #1f2937", "--text-secondary: #4b5563", "--accent: #0f766e"},
		{"--page: #111827", "--surface: #1f2937", "--text: #f3f4f6", "--text-secondary: #d1d5db", "--accent: #5eead4"},
	} {
		for _, w := range want {
			if !strings.Contains(sets[i], w+";") {
				t.Errorf("palette %d has no %q", i, w)
			}
		}
	}
	if m := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b[;,) ]|rgb|hsl`).FindString(roots.ReplaceAllString(style, "")); m != "" {
		t.Errorf("a colour is defined outside the palette: %q", m)
	}
	for _, m := range regexp.MustCompile(`font(?:-family)?: ([^;]*);`).FindAllStringSubmatch(style, -1) {
		if !strings.HasSuffix(m[1], "system-ui, sans-serif") && m[1] != "ui-monospace, monospace" && m[1] != "inherit" {
			t.Errorf("%q is no system font", m[1])
		}
	}
	for _, name := range htmlPages(files) {
		header := one(t, page(t, files, name), "header", tag("header"))
		if got := text(one(t, header, "logo", class("logo"))); got != "AI Harness" {
			t.Errorf("%s: the logo is %q", name, got)
		}
		for _, n := range all(header, tag("img", "svg", "picture", "button", "input", "select")) {
			if !class("search-button")(n) {
				t.Errorf("%s: the header holds a <%s>", name, n.Data)
			}
		}
	}
}
