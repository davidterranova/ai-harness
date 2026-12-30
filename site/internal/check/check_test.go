package check

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// problems checks a small built site: a start page that holds body, the page /docs/a/ with the section
// "one", a style sheet, and the changes (contents by built file). Unless they hold the search data, it covers
// every page.
func problems(t *testing.T, address, body string, changes map[string]string) []string {
	t.Helper()
	files := fstest.MapFS{
		"index.html":        {Data: []byte("<!doctype html><h1 id=top-title>Start</h1>" + body)},
		"docs/a/index.html": {Data: []byte("<!doctype html><h2 id=one>One</h2><h2 id=état>État</h2>")},
		"css/site.css":      {Data: []byte("body { margin: 0 }")},
		"font.woff2":        {},
	}
	for name, text := range changes {
		files[name] = &fstest.MapFile{Data: []byte(text)}
	}
	if _, ok := changes["search.json"]; !ok {
		var records []string
		for name := range files {
			if page, ok := strings.CutSuffix(name, "index.html"); ok {
				records = append(records, `{"url": "`+strings.TrimSuffix(address, "/")+`/`+page+`"}`)
			}
		}
		files["search.json"] = &fstest.MapFile{Data: []byte("[" + strings.Join(records, ",") + "]")}
	}
	got, err := Site{
		Files:    files,
		Checkout: fstest.MapFS{"docs/plans/p.md": {}, "README.md": {}},
		Address:  address,
		Mirror:   "https://github.com/o/r",
	}.Problems()
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// expect checks that got holds one problem per line of want, each a list of words it names.
func expect(t *testing.T, got []string, want [][]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("problems %q, want %d naming %q", got, len(want), want)
	}
	for i, words := range want {
		for _, w := range words {
			if !strings.Contains(got[i], w) {
				t.Errorf("the problem %q does not name %q", got[i], w)
			}
		}
	}
}

// AC-3, EC-1: each link reaches a page and a section, or a path of the checkout on the mirror.
func TestLinks(t *testing.T) {
	const noPage, noSection, noFile = "leads to no page", "leads to no section", "leads to no file of the repository"
	tests := []struct {
		name, href string
		want       string // the problem; none when empty
	}{
		{"a page", "/docs/a/", ""},
		{"a page without its last slash", "/docs/a", ""},
		{"a relative link", "docs/a/#one", ""},
		{"a section", "/docs/a/#one", ""},
		{"an encoded section", "/docs/a/#%C3%A9tat", ""},
		{"a section of the same page", "#top-title", ""},
		{"the top of the page", "#", ""},
		{"a file", "/css/site.css", ""},
		{"the full address of a page", "https://site.example/docs/a/#one", ""},
		{"a missing page", "/docs/gone/", noPage},
		{"a missing page with a section", "/docs/gone/#one", noPage},
		{"a directory with no page", "/docs/", noPage},
		{"another case", "/docs/A/", noPage},
		{"the full address of a missing page", "https://site.example/gone/", noPage},
		{"a host in another case", "https://Site.example/docs/a/#one", ""},
		{"a missing page of a host in another case", "https://Site.example/gone/", noPage},
		{"a missing page of a host with its port", "https://site.example:443/gone/", noPage},
		{"a missing file of the mirror in another case", "https://GitHub.com/O/r/blob/main/gone.md", noFile},
		{"a missing section", "/docs/a/#gone", noSection},
		{"a missing section of the same page", "#one", noSection},
		{"a file of the mirror", "https://github.com/o/r/blob/main/docs/plans/p.md#part", ""},
		{"a directory of the mirror", "https://github.com/o/r/tree/main/docs/", ""},
		{"the root of the mirror's main", "https://github.com/o/r/tree/main", ""},
		{"a missing file of the mirror", "https://github.com/o/r/blob/main/docs/gone.md#x", noFile},
		{"a path out of the mirror's repository", "https://github.com/o/r/blob/main/%2e%2e/x", noFile},
		{"the mirror itself", "https://github.com/o/r", ""},
		{"another branch of the mirror", "https://github.com/o/r/blob/v1/gone.md", ""},
		{"another repository", "https://github.com/o/r2/blob/main/gone.md", ""},
		{"another site", "https://other.example/gone", ""},
		{"a mail address", "mailto:a@site.example", ""},
		{"an address that cannot be read", "http://[", "cannot be read"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := problems(t, "https://site.example/", `<a href="`+tt.href+`">x</a>`, nil)
			var want [][]string
			if tt.want != "" {
				want = [][]string{{"/: ", `"` + tt.href + `"`, tt.want}}
			}
			expect(t, got, want)
		})
	}
}

// AC-6, NFR-1: nothing a page or a style loads comes from another host, whatever loads it.
func TestResources(t *testing.T) {
	const other = "loaded from another host"
	tests := []struct {
		name, body string
		want       [][]string
	}{
		{"files of the site", `<link rel=stylesheet href=/css/site.css><img src=font.woff2 srcset="/font.woff2 1x, https://site.example/font.woff2 2x">`, nil},
		{"an address that holds its content", `<link rel=icon href="data:,"><img srcset="data:image/png;base64,AA 1x, /font.woff2 2x">`, nil},
		{"a relation that loads nothing", `<link rel=canonical href="https://x.example/">`, nil},
		{"a script", `<script src="https://x.example/a.js"></script>`, [][]string{{"/: ", "https://x.example/a.js", other}}},
		{"a script with no scheme", `<script src="//x.example/a.js"></script>`, [][]string{{"//x.example/a.js", other}}},
		{"a style", `<link rel="alternate stylesheet" href="https://x.example/a.css">`, [][]string{{"https://x.example/a.css", other}}},
		{"a connection made in advance", `<link rel=preconnect href="https://x.example">`, [][]string{{"https://x.example", other}}},
		{"an image", `<img src="https://x.example/a.png">`, [][]string{{"https://x.example/a.png", other}}},
		{"the images of a srcset", `<img srcset="/font.woff2, https://x.example/a,b.png 2x, https://y.example/c.png">`,
			[][]string{{"https://x.example/a,b.png", other}, {"https://y.example/c.png", other}}},
		{"an image without a script", `<noscript><img src="https://x.example/a.png"></noscript>`, [][]string{{"https://x.example/a.png", other}}},
		{"an image of an SVG", `<svg><image xlink:href="https://x.example/a.png"/></svg>`, [][]string{{"https://x.example/a.png", other}}},
		{"a frame", `<iframe src="https://x.example/"></iframe>`, [][]string{{"https://x.example/", other}}},
		{"an object", `<object data="https://x.example/a"></object>`, [][]string{{"https://x.example/a", other}}},
		{"a poster", `<video poster="https://x.example/a.png"></video>`, [][]string{{"https://x.example/a.png", other}}},
		{"a style attribute", `<p style="background: url(https://x.example/a.png)">`, [][]string{{"https://x.example/a.png", other}}},
		{"a style element", `<style>@import "https://x.example/a.css";</style>`, [][]string{{"https://x.example/a.css", other}}},
		{"a base on another host", `<base href="https://x.example/"><img src="a.png">`, [][]string{{`"a.png"`, other}}},
		{"a file of the site, its host in another case", `<img src="https://Site.example/font.woff2">`, nil},
		{"a mask of an SVG", `<svg><rect mask="url(https://x.example/a.svg#b)"/></svg>`, [][]string{{"/: ", "https://x.example/a.svg#b", other}}},
		{"a fill of an SVG", `<svg><rect fill="url('//x.example/a.svg#b') red"/></svg>`, [][]string{{"//x.example/a.svg#b", other}}},
		{"the page's own parts of an SVG", `<svg><rect fill="url(#b)" stroke="red" clip-path="url('#c')"/></svg>`, nil},
		{"a frame that holds its page", `<iframe srcdoc="<img src='https://x.example/a.png'>"></iframe>`, [][]string{{"/: ", "https://x.example/a.png", "cannot be checked"}}},
		{"a file the site lacks", `<img src="gone.png">`, [][]string{{`"gone.png"`, "no file of the site"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expect(t, problems(t, "https://site.example/", tt.body, nil), tt.want)
		})
	}
}

func TestStyleSheets(t *testing.T) {
	const other = "loaded from another host"
	tests := []struct {
		name, css string
		want      [][]string
	}{
		{"files of the site", `@font-face { src: url(../font.woff2), url("/font.woff2"), url( '../font.woff2' ) }`, nil},
		{"a comment", `/* url(https://x.example/a) "https://x.example/b" */`, nil},
		{"text", `a::after { content: "// see url(https://x.example/)" }`, nil},
		{"an address that holds its content", `a { background: url("data:image/svg+xml,<svg xmlns='http://www.w3.org/2000/svg'/>") }`, nil},
		{"a font", `@font-face { src: URL(https://x.example/f.woff2) }`, [][]string{{"/css/site.css: ", "https://x.example/f.woff2", other}}},
		{"quoted, with no scheme", `a { background: url( "//x.example/a.png" ) }`, [][]string{{"//x.example/a.png", other}}},
		{"an import", `@import 'https://x.example/a.css';`, [][]string{{"https://x.example/a.css", other}}},
		{"an image set", `a { background: image-set("https://x.example/a.png" 1x) }`, [][]string{{"https://x.example/a.png", other}}},
		{"a file the site lacks", `@import "gone.css";`, [][]string{{`"gone.css"`, "no file of the site"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expect(t, problems(t, "https://site.example/", "", map[string]string{"css/site.css": tt.css}), tt.want)
		})
	}
}

// AC-9 of #763: the search data covers every page but the one for an unknown address, and leads to sections
// that exist.
func TestSearchData(t *testing.T) {
	const start, a, missing = `{"url": "/#top-title"}`, `{"url": "/docs/a/#one"}`, "missing from the search data"
	tests := []struct {
		name, data string
		want       [][]string
	}{
		{"every page", "[" + start + "," + a + "]", nil},
		{"a page missing", "[" + start + "]", [][]string{{"/docs/a/: ", missing}}},
		{"no record", "[]", [][]string{{"/docs/a/: ", missing}, {"/: ", missing}}},
		{"a section missing from its page", "[" + start + "," + a + `,{"url": "/docs/a/#gone"}]`,
			[][]string{{"/search.json: ", `"/docs/a/#gone"`, "leads to no section"}}},
		{"a page of another site", "[" + start + `,{"url": "https://x.example/docs/a/"}]`, [][]string{{"/docs/a/: ", missing}}},
		{"unreadable", "{", [][]string{{"/search.json: ", "cannot be read"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			expect(t, problems(t, "https://site.example/", "", map[string]string{"search.json": tt.data, "404.html": "<h1>x</h1>"}), tt.want)
		})
	}

	got, err := Site{
		Files:   fstest.MapFS{"index.html": {Data: []byte("<h1>x</h1>")}},
		Address: "https://site.example/", Mirror: "https://github.com/o/r",
	}.Problems()
	if err != nil {
		t.Fatal(err)
	}
	expect(t, got, [][]string{{"/search.json: ", "no search data"}})
}

// Every problem is listed, by page, and a link that a page holds twice is listed once.
func TestEveryProblemIsListedOnce(t *testing.T) {
	got := problems(t, "https://site.example/", `<a href="/gone/">x</a><a href="/gone/">x</a><img src="//x.example/a">`,
		map[string]string{"docs/b/index.html": `<a href="/gone/">x</a>`, "404.html": `<a href="#gone">x</a>`})
	want := []string{
		`/404.html: the link "#gone" leads to no section of its page`,
		`/docs/b/: the link "/gone/" leads to no page of the site`,
		`/: the link "/gone/" leads to no page of the site`,
		`/: the resource "//x.example/a" is loaded from another host`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("problems %q\nwant %q", got, want)
	}
}

// Pages are found whatever the order of their names: "a-b" sorts before "a/…", but the directory a is read
// first.
func TestPagesWithNamesThatStartAlike(t *testing.T) {
	files := map[string]string{}
	var body string
	for _, name := range []string{"a", "a-b", "a-b-c", "a.b", "a/b"} {
		files[name+"/index.html"] = "<h1>x</h1>"
		body += `<a href="/` + name + `/">x</a>`
	}
	expect(t, problems(t, "https://site.example/", body, files), nil)
}

// A site published below the root of its host has no page above its own address.
func TestSiteBelowTheRootOfItsHost(t *testing.T) {
	got := problems(t, "https://site.example/r", `<a href="/r/docs/a/#one">x</a><a href="docs/a/">x</a><a href="/docs/a/">x</a>`, nil)
	expect(t, got, [][]string{{"/r/: ", `"/docs/a/"`, "leads to no page"}})
}

// A site that cannot be checked never passes.
func TestUnreadableSite(t *testing.T) {
	page := fstest.MapFS{"index.html": {Data: []byte("<h1>x</h1>")}}
	const address, mirror = "https://site.example/", "https://github.com/o/r"
	tests := []struct {
		name string
		site Site
		want string
	}{
		{"no page", Site{Files: fstest.MapFS{"a.css": {}}, Address: address, Mirror: mirror}, "holds no page"},
		{"no address", Site{Files: page, Mirror: mirror}, "the address of the site"},
		{"no mirror", Site{Files: page, Address: address}, "the address of the mirror"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.site.Problems(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("the error is %v, want %q", err, tt.want)
			}
		})
	}
}
