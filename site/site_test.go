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

// howTos gives the title of each how-to by its file, in the order of the menu.
var howTos = []struct{ source, title string }{
	{"site/content/how-to/onboard-github.md", "Onboard a GitHub repository"},
	{"site/content/how-to/onboard-gitea.md", "Onboard a Gitea repository"},
	{"site/content/how-to/ship-a-feature.md", "Ship a feature"},
	{"site/content/how-to/fix-a-bug.md", "Fix a bug"},
	{"site/content/how-to/split-a-big-ticket.md", "Split a big ticket"},
	{"site/content/how-to/review-and-rework.md", "Review and rework"},
	{"site/content/how-to/control-cost.md", "Control cost"},
	{"site/content/how-to/upgrade.md", "Upgrade"},
}

const landing = "site/content/_index.md"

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

// output is the built file of a reference file or of a how-to.
func output(source string) string {
	return strings.TrimSuffix(strings.TrimPrefix(source, "site/content/"), ".md") + "/index.html"
}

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
	for _, h := range howTos {
		want = append(want, output(h.source))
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

// siteMenus gives the two copies of the site's menu on a page: the folded one and the column.
func siteMenus(t *testing.T, doc *html.Node) []*html.Node {
	t.Helper()
	menus := all(doc, func(n *html.Node) bool { return n.Data == "nav" && attr(n, "aria-label") == "Site" })
	if len(menus) != 2 {
		t.Fatalf("found %d menus, want the folded one and the column", len(menus))
	}
	return menus
}

var usageLink = regexp.MustCompile(`\]\((usage/[^)#\s]+\.md)\)`)

// referenceMenu gives the addresses the menu must list under "Reference", read from the sources so that a
// new page needs no change here: the index, the pages in the order of its table of contents, the other
// pages of docs/usage/ (those of the repository and added) by name, onboarding and the release notes.
func referenceMenu(t *testing.T, added ...string) []string {
	t.Helper()
	_, contents, found := strings.Cut(read(t, "docs/usage.md"), "\n## Table of contents\n")
	if !found {
		t.Fatal("docs/usage.md has no table of contents")
	}
	contents, _, _ = strings.Cut(contents, "\n## ")
	sources := []string{"docs/usage.md"}
	add := func(source string) {
		if !slices.Contains(sources, source) {
			sources = append(sources, source)
		}
	}
	for _, link := range usageLink.FindAllStringSubmatch(contents, -1) {
		add("docs/" + link[1])
	}
	if len(sources) == 1 {
		t.Fatal("the table of contents of docs/usage.md lists no page")
	}
	pages := slices.DeleteFunc(append(references(t), added...), func(source string) bool {
		return !strings.HasPrefix(source, "docs/usage/")
	})
	slices.Sort(pages)
	for _, source := range pages {
		add(source)
	}
	var addresses []string
	for _, source := range append(sources, "docs/onboarding.md", "docs/releases.md") {
		addresses = append(addresses, "/"+strings.TrimSuffix(source, ".md")+"/")
	}
	return addresses
}

// AC-2: a new page needs no other change; the menu keeps the order of the table of contents.
func TestMenu(t *testing.T) {
	const added = "docs/usage/a-new-page.md"
	files := build(t, map[string]string{added: "# A `new` page\n\nText.\n"})
	want := append([]string{
		"/how-to/onboard-github/", "/how-to/onboard-gitea/",
		"/how-to/ship-a-feature/", "/how-to/fix-a-bug/", "/how-to/split-a-big-ticket/",
		"/how-to/review-and-rework/", "/how-to/control-cost/", "/how-to/upgrade/",
	}, referenceMenu(t, added)...)
	for _, menu := range siteMenus(t, page(t, files, output(added))) {
		if got, want := texts(all(menu, tag("p"))), []string{"Get started", "How-tos", "Reference"}; !slices.Equal(got, want) {
			t.Errorf("the groups of the menu are %q, want %q", got, want)
		}
		if got, want := texts(all(menu, tag("a"))[:3]), []string{"On GitHub", "On Gitea", "Ship a feature"}; !slices.Equal(got, want) {
			t.Errorf("the menu starts with %q, want %q", got, want)
		}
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

// AC-2: the order of the reference on a fixed table of contents, whatever the real pages are: the listed
// pages in the table's order, then the others by name, then onboarding and the release notes.
func TestMenuFollowsTheTableOfContents(t *testing.T) {
	files := build(t, map[string]string{
		"docs/usage.md": "# Using the harness\n\nSee [D](usage/fixture-d.md).\n\n## Table of contents\n\n" +
			"- **[C](usage/fixture-c.md)**: text.\n  - [One](usage/fixture-c.md#one)\n- **[A](usage/fixture-a.md)**: text.\n\n" +
			"## After\n\nSee [E](usage/fixture-e.md).\n",
		"docs/usage/fixture-a.md": "# A\n",
		"docs/usage/fixture-b.md": "# B\n",
		"docs/usage/fixture-c.md": "# C\n\n## One\n",
		"docs/usage/fixture-d.md": "# D\n",
		"docs/usage/fixture-e.md": "# E\n",
	})
	want := []string{
		"/docs/usage/", "/docs/usage/fixture-c/", "/docs/usage/fixture-a/",
		"/docs/usage/fixture-b/", "/docs/usage/fixture-d/", "/docs/usage/fixture-e/",
		"/docs/onboarding/", "/docs/releases/",
	}
	for _, menu := range siteMenus(t, page(t, files, "docs/usage/index.html")) {
		var got []string
		for _, a := range all(menu, tag("a")) {
			// The real pages of docs/usage/ are in the build too: the fixture does not list them.
			if href := attr(a, "href"); slices.Contains(want, href) {
				got = append(got, href)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("the menu lists %q\nwant %q", got, want)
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
	// A section renamed in the reference and in its own links, which only a how-to still links to.
	renamed := map[string]string{}
	for _, name := range references(t) {
		renamed[name] = strings.NewReplacer("a-budget-by-size", "a-size-budget", "### A budget by size", "### A size budget").Replace(read(t, name))
	}
	tests := []struct {
		name    string
		changes map[string]string
		want    []string // the lines it prints
	}{
		{"the real site", nil, nil},
		{"a renamed section that a how-to links to (EC-1 of #765)", renamed, []string{
			`/how-to/control-cost/: the link "/docs/usage/limits-and-cost/#a-budget-by-size" leads to no section of its page`,
		}},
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
	cssLoadRE = regexp.MustCompile(`(?i)(?:@import|url\(|src\(|image-set\()[^;})]*`)
	// fetchMethodRE is the definition of a method, not a call: fetch(a,b){
	fetchMethodRE = regexp.MustCompile(`fetch\([\w$]+(?:,[\w$]+)*\)\{`)
	loadCallRE    = regexp.MustCompile(`(?:^|[^.\w$])(?:fetch|import)\(|(?:window|globalThis|self)\.fetch|importScripts|XMLHttpRequest|WebSocket|EventSource|sendBeacon|new (?:Worker|Image|FontFace)\b|createElement\(["'](?:script|link|img|iframe)`)
)

// styleLoads lists what a style sheet loads: only the font of the site is allowed (NFR-4 of #783).
func styleLoads(style string) []string {
	return cssLoadRE.FindAllString(cssCommentRE.ReplaceAllString(style, ""), -1)
}

// AC-6, and AC-4 of #783: the pages load only files of the site, and the style sheet only the font.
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
	const font = "fonts/schibsted-grotesk.woff2"
	style, allowed := css(t, files), []string{`url("../` + font + `"`}
	if got := styleLoads(style); !slices.Equal(got, allowed) {
		t.Errorf("the style sheet loads %q, want only %q", got, allowed)
	}
	if _, ok := files[font]; !ok {
		t.Errorf("the site has no %s", font)
	}
	// The rule above refuses the font of another host, and any second resource.
	for _, changed := range []string{
		strings.Replace(style, "../"+font, "https://example.org/font.woff2", 1),
		style + `@import "https://example.org/a.css";`,
		style + "body { background: URL(//example.org/a.png); }",
	} {
		if slices.Equal(styleLoads(changed), allowed) {
			t.Error("a resource of another host in the style sheet is not seen")
		}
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

var (
	locRE     = regexp.MustCompile(`<loc>([^<]*)</loc>`)
	addressRE = regexp.MustCompile(`(?i)(?:https?:)?//[^\s"'<>()]+`)
)

// AC-6 of #766: every absolute address of a page or a file of the site is on its public host, and the
// sitemap lists every page but "not found".
func TestAbsoluteAddresses(t *testing.T) {
	const address = "https://harness.kitesize.fr/"
	files := build(t, nil)
	var want, got []string
	for _, name := range htmlPages(files) {
		if name != "404.html" {
			want = append(want, address+strings.TrimSuffix(name, "index.html"))
		}
	}
	for _, m := range locRE.FindAllStringSubmatch(files["sitemap.xml"], -1) {
		got = append(got, m[1])
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("the sitemap lists %q, want %q", got, want)
	}
	for name, text := range files {
		if strings.HasPrefix(name, "mermaid/") {
			continue // a file of another project, whose addresses are its own
		}
		for _, ref := range addressRE.FindAllString(text, -1) {
			u, err := url.Parse(ref)
			if err != nil {
				continue // no address: an example of the documentation
			}
			// A root address of another host is that host's home page, not a page of the site.
			file := strings.Trim(u.Path, "/")
			_, isFile := files[file]
			_, isPage := files[path.Join(file, "index.html")]
			own := u.Hostname() == "harness.kitesize.fr" || file != "" && (isFile || isPage)
			if own && ref+"/" != address && !strings.HasPrefix(ref, address) {
				t.Errorf("%s: the address %q does not start with %s", name, ref, address)
			}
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
		`if (result && menu) menu.open = false;`,       // UX-23: the phone menu does not cover the section
		`searchButton.focus({ preventScroll: true });`, // what closing gives the focus back to
		`if (event.key !== "Tab") return;`,             // Tab stays in the panel
		`to.focus();`,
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

// AC-12 of #765: each command that names a release follows the constant, and no page is written with one.
func TestCommandsNameTheCurrentRelease(t *testing.T) {
	files := build(t, map[string]string{versionFile: "package version\n\nconst Version = \"v9.8.7\"\n"})
	releaseRE := regexp.MustCompile(`v\d+\.\d+\.\d+`)
	for _, name := range []string{
		"index.html", "how-to/onboard-github/index.html", "how-to/onboard-gitea/index.html", "how-to/upgrade/index.html",
	} {
		main := one(t, page(t, files, name), "main", tag("main"))
		want := "curl -fsSLO https://git.cbx95.kitesize.fr/homelab/ai-harness/releases/download/v9.8.7/install.sh sh install.sh v9.8.7"
		if !slices.Contains(texts(all(main, tag("pre"))), want) {
			t.Errorf("%s does not install the current release", name)
		}
		for _, got := range releaseRE.FindAllString(text(main), -1) {
			if got != "v9.8.7" {
				t.Errorf("%s names the release %s", name, got)
			}
		}
	}
	for _, source := range ownPages() {
		if got := releaseRE.FindString(read(t, source)); got != "" {
			t.Errorf("%s holds the release number %s: write the release marker instead", source, got)
		}
	}
}

// ownPages gives the files of the pages that are the site's own.
func ownPages() []string {
	pages := []string{landing}
	for _, h := range howTos {
		pages = append(pages, h.source)
	}
	return pages
}

// AC-1, AC-16 of #765, AC-7 of #783: the landing page holds what FR-4 of #783 lists, in that order, with the
// hero first, and each step says who acts.
func TestLandingPage(t *testing.T) {
	files := build(t, nil)
	main := one(t, page(t, files, "index.html"), "main", tag("main"))
	at, body := 0, text(main)
	for _, want := range []string{
		"AI agents work your tickets. You decide what merges.", "Get started on GitHub", "Using Gitea?",
		"You open an issue", "An agent refines it", "You approve, then start", "An agent opens a pull request",
		"An agent reviews it", "You merge",
		"These steps show the default involvement level, standard. Under autonomy: auto, the engine makes some of these moves itself. You still merge.",
		"Who decides what",
		"What stays your decision", "Agents never approve or merge your ticket's pull request.", "More on who decides what",
		"What it does", "Agents refine your issues, write the code and review it", "How a feature ticket moves",
		"Security", "Agents' commands run in a sandbox", "More on security",
		"What it costs", "Agents stop at an estimated $5 a ticket", "More on budgets and cost",
		"Get started", "Get started on GitHub", "Using Gitea?", "Both begin by installing the current release", "sh install.sh",
	} {
		i := strings.Index(body[at:], want)
		if i < 0 {
			t.Fatalf("the page does not hold %q in its place, after %q", want, body[:at])
		}
		at += i + len(want)
	}
	var anchors []string
	for _, h := range all(main, tag("h1", "h2")) {
		anchors = append(anchors, attr(h, "id"))
	}
	if want := []string{
		"ai-agents-work-your-tickets-you-decide-what-merges",
		"what-stays-your-decision", "what-it-does", "security", "what-it-costs", "get-started",
	}; !slices.Equal(anchors, want) {
		t.Errorf("the headings have the anchors %q, want %q", anchors, want)
	}
	// Each part stands in its band.
	var bands []string
	for _, n := range all(main, class("band")) {
		bands = append(bands, attr(n, "class")+": "+strings.Join(texts(all(n, tag("h1", "h2"))), ", "))
	}
	if want := []string{
		"band hero: AI agents work your tickets. You decide what merges.",
		"band decision: What stays your decision",
		"band trio: What it does, Security, What it costs",
		"band install: Get started",
	}; !slices.Equal(bands, want) {
		t.Errorf("the bands are %q, want %q", bands, want)
	}
	if n := len(all(one(t, main, "ol", tag("ol")), tag("li"))); n != 6 {
		t.Errorf("the numbered list holds %d steps, want 6", n)
	}
	var got []string
	for _, a := range all(main, tag("a")) {
		got = append(got, attr(a, "href"))
	}
	if want := []string{
		"/how-to/onboard-github/", "/how-to/onboard-gitea/", "/docs/usage/involvement-level/",
		"/docs/usage/involvement-level/#involvement-level", "/docs/usage/feature-workflow/", "/docs/usage/security/",
		"/docs/usage/limits-and-cost/",
		"/how-to/onboard-github/", "/how-to/onboard-gitea/",
	}; !slices.Equal(got, want) {
		t.Errorf("the links lead to %q, want %q", got, want)
	}
}

// AC-1, AC-13 of #765: each how-to has the parts of UX-17 in their order, and links to the reference.
func TestHowTos(t *testing.T) {
	files := build(t, nil)
	stepRE := regexp.MustCompile(`^(\d+)\. \S`)
	for _, h := range howTos {
		main := one(t, page(t, files, output(h.source)), "main", tag("main"))
		if got := text(one(t, main, "h1", tag("h1"))); got != h.title {
			t.Errorf("%s: the title is %q, want %q", h.source, got, h.title)
		}
		sections := all(main, tag("h2"))
		names := texts(sections)
		if len(names) < 3 || names[0] != "Before you start" || names[len(names)-1] != "More detail" {
			t.Errorf("%s: the sections are %q", h.source, names)
			continue
		}
		for i, name := range names[1 : len(names)-1] {
			if m := stepRE.FindStringSubmatch(name); m == nil || m[1] != fmt.Sprint(i+1) {
				t.Errorf("%s: %q is not step %d", h.source, name, i+1)
			}
		}
		result := sections[0].PrevSibling
		for result != nil && result.Type != html.ElementNode {
			result = result.PrevSibling
		}
		if result == nil || result.Data != "p" {
			t.Errorf("%s: no result comes before the first section", h.source)
		}
		references := 0
		for n := sections[len(sections)-1].NextSibling; n != nil; n = n.NextSibling {
			references += len(all(n, func(a *html.Node) bool { return strings.HasPrefix(attr(a, "href"), "/docs/") }))
		}
		if references == 0 {
			t.Errorf("%s: More detail links to no page of the reference", h.source)
		}
	}
}

// AC-12, AC-13 of #765: the dependency on the Gitea server is said before any command, with the releases page.
func TestDownloadDependencyIsStated(t *testing.T) {
	files := build(t, nil)
	for _, name := range []string{"onboard-github", "onboard-gitea", "upgrade"} {
		main := one(t, page(t, files, "how-to/"+name+"/index.html"), "main", tag("main"))
		before, _, _ := strings.Cut(text(main), text(all(main, tag("pre"))[0]))
		if want := "Releases are downloaded from the project's Gitea server. If it is down, the install fails; try again later."; !strings.Contains(before, want) {
			t.Errorf("%s does not say %q before its first command", name, want)
		}
		if len(all(main, func(n *html.Node) bool {
			return attr(n, "href") == "https://git.cbx95.kitesize.fr/homelab/ai-harness/releases"
		})) == 0 {
			t.Errorf("%s does not link to the releases page", name)
		}
	}
}

// AC-17 of #765: a Gitea note is plain text of the page, under the step it changes, with or without a script.
func TestGiteaNotes(t *testing.T) {
	files := build(t, nil)
	got := map[string][]string{} // the sections with a note, by how-to
	for _, h := range howTos {
		main := one(t, page(t, files, output(h.source)), "main", tag("main"))
		section := ""
		for n := range main.ChildNodes() {
			if n.Data == "h2" {
				section = text(n)
			}
			if class("gitea-note")(n) {
				got[h.title] = append(got[h.title], section)
				if !strings.HasPrefix(text(n), "On Gitea: ") {
					t.Errorf("%s: a note starts with %.20q", h.source, text(n))
				}
			}
		}
		// The loop sees the children of <main> only: a note inside a folded element would be missed.
		if n := len(all(main, class("gitea-note"))); n != len(got[h.title]) {
			t.Errorf("%s: %d notes, of which %d stand in the text", h.source, n, len(got[h.title]))
		}
	}
	for title, want := range map[string][]string{
		"Ship a feature":     {"2. Have it refined"},
		"Fix a bug":          {"Before you start", "1. Open an issue"},
		"Split a big ticket": {"2. Approve it"},
		"Review and rework":  {"2. Ask about the change", "4. Apply a CI change"},
		"Upgrade":            {"Before you start", "4. Let the bot merge, if you want", "5. Or upgrade by hand"},
	} {
		if !slices.Equal(got[title], want) {
			t.Errorf("%s has its notes under %q, want %q", title, got[title], want)
		}
	}
	siteRules(t).check(t, []want{
		{narrow, ".gitea-note", "background", "var(--note)"},
		{narrow, ".gitea-note", "border-left", ""}, // UX-15 of #783
		{narrow, ".gitea-note", "display", ""},
		{wide, ".gitea-note", "display", ""},
	})
}

// AC-13 of #765: the commands, flags, variables and amounts of the site's own pages are in the reference.
func TestOwnPagesAgreeWithTheReference(t *testing.T) {
	var reference strings.Builder
	for _, source := range references(t) {
		reference.WriteString(read(t, source))
	}
	nameRE := regexp.MustCompile("/ai [a-z][a-z-]+|--[a-z][a-z-]+|\\b[A-Z]+(?:_[A-Z]+)+\\b|`(?:ai|needs|status|workflow)/[^`]+`")
	checked := 0
	for _, source := range ownPages() {
		for _, name := range nameRE.FindAllString(read(t, source), -1) {
			checked++
			if !regexp.MustCompile(regexp.QuoteMeta(name) + `(?:[^a-z-]|$)`).MatchString(reference.String()) {
				t.Errorf("%s: the reference does not hold %q", source, name)
			}
		}
	}
	if checked == 0 {
		t.Error("the pages name no command")
	}
	limits := read(t, "docs/usage/limits-and-cost.md")
	for _, tt := range []struct{ source, claim, limit string }{
		{landing, "an estimated $5 a ticket", "| Cost per ticket | $5, estimated"},
		{"site/content/how-to/control-cost.md", "once it has cost $5, failed runs included", "| Cost per ticket | $5, estimated, failed runs included"},
		{"site/content/how-to/control-cost.md", "at most $50", "| Budget a command may set | $50 |"},
		{"site/content/how-to/review-and-rework.md", "After three reviews that ask for changes", "| Review rounds | 3:"},
	} {
		if !strings.Contains(read(t, tt.source), tt.claim) || !strings.Contains(limits, tt.limit) {
			t.Errorf("%s says %q, and the reference no longer agrees: %q", tt.source, tt.claim, tt.limit)
		}
	}
}

// AC-14 of #765: the examples act on placeholders.
func TestExamplesNameAPlaceholder(t *testing.T) {
	repoRE := regexp.MustCompile(`(?m)(?:--repo |^harness (?:onboard|upgrade) (?:.* )?)([\w.-]+/[\w.-]+)`)
	checked := 0
	for _, source := range ownPages() {
		body := read(t, source)
		for _, m := range repoRE.FindAllStringSubmatch(body, -1) {
			checked++
			if m[1] != "owner/repo" {
				t.Errorf("%s: an example names the repository %s", source, m[1])
			}
		}
		for _, name := range []string{"homelab", "davidterranova", "kitesize"} {
			if strings.Contains(body, name) {
				t.Errorf("%s names %s", source, name)
			}
		}
	}
	if checked == 0 {
		t.Error("no example names a repository")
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

// AC-15, AC-18, and AC-1 of #783: one palette, which holds the colours of the "Relay" look, with a dark set the
// device picks, a text logo and no button for the mode: the header's only button is the search. TestFonts
// checks the fonts.
func TestIdentity(t *testing.T) {
	files := build(t, nil)
	style := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(css(t, files), "")
	roots := regexp.MustCompile(`(?s):root \{.*?\}`)
	sets := roots.FindAllString(style, -1)
	if len(sets) != 2 || !regexp.MustCompile(`@media \(prefers-color-scheme: dark\) \{\s*:root \{`).MatchString(style) {
		t.Fatalf("found %d palettes, want a light one and a dark one behind the device's setting", len(sets))
	}
	palettes := siteRules(t).palettes()
	for _, colour := range []struct{ name, light, dark string }{
		{"--page", "#ffffff", "#071d1b"},
		{"--surface", "#eef5f3", "#0d2b28"},
		{"--text", "#08211f", "#e9f7f4"},
		{"--text-secondary", "#46605d", "#a3c0bb"},
		{"--line", "#d3e0dd", "#1c423e"},
		{"--accent", "#0f766e", "#5eead4"},
		{"--on-accent", "#ffffff", "#06302c"},
		{"--note", "#ffe3d6", "#52260f"},
		{"--hero", "#0b5750", "#0b5750"},
		{"--on-hero", "#ffffff", "#ffffff"},
		{"--on-hero-secondary", "#cfeae5", "#cfeae5"},
		{"--hero-line", "#7fd3c7", "#7fd3c7"},
		{"--peach", "#ffb08a", "#ffb08a"},
		{"--on-peach", "#2b1005", "#2b1005"},
	} {
		if light, dark := palettes["light"][colour.name], palettes["dark"][colour.name]; light != colour.light || dark != colour.dark {
			t.Errorf("%s is %q and %q, want %q and %q", colour.name, light, dark, colour.light, colour.dark)
		}
	}
	colourRE := regexp.MustCompile(`(?i)#[0-9a-f]{3,8}\b[;,) ]|\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color|color-mix)\(|[:, ](?:white|black|gr[ae]y|red|green|blue|teal|orange)[;,) ]`)
	if m := colourRE.FindString(roots.ReplaceAllString(style, "")); m != "" {
		t.Errorf("a colour is defined outside the palette: %q", m)
	}
	for _, name := range htmlPages(files) {
		if m := regexp.MustCompile(`<[^>]* (?:style|fill|stroke|color|bgcolor)=`).FindString(files[name]); m != "" {
			t.Errorf("%s: an element has a style of its own: %q", name, m)
		}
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
