// Package docs tests the documentation of this repository: its relative links lead to a file and a
// section that exist, and the table of contents of the usage guide lists every page and section.
package docs

import (
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"unicode"
)

const (
	usageIndex = "docs/usage.md"
	usagePages = "docs/usage"
	// notesDir holds the release notes that wait for a release, which copies them into notesFile as
	// they are: their links are written as from that file.
	notesDir  = "docs/releases.d"
	notesFile = "docs/releases.md"
	tocTitle  = "Table of contents"
)

func TestDocumentationLinks(t *testing.T) {
	report(t, checkLinks, os.DirFS(filepath.Join("..", "..")))
}

// AC-14 of #766: a visitor of the README finds the site before its first section.
func TestReadmeLinksToTheSiteFirst(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	top, _, found := strings.Cut(string(text), "\n## ")
	if !found {
		t.Fatal("README.md has no section")
	}
	if !strings.Contains(top, "](https://harness.kitesize.fr/)") {
		t.Error("README.md has no link to https://harness.kitesize.fr/ before its first section")
	}
}

func TestUsageTableOfContents(t *testing.T) {
	report(t, checkContents, os.DirFS(filepath.Join("..", "..")))
}

func report(t *testing.T, check func(fs.FS) ([]string, error), repo fs.FS) {
	t.Helper()
	problems, err := check(repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

func TestCheckLinks(t *testing.T) {
	const target = "# Title\n\n## Ticket budget\n\n## Same\n\n## Same\n\n### The UX state (`feature@12`)\n"
	tests := []struct {
		name, file, text string
		want             []string
	}{
		{"a missing file and a missing section", "docs/a.md", "# A\n\n[x](gone.md)\ntext [y](usage/p.md#gone)\n", []string{
			`docs/a.md:3: link "gone.md": no file docs/gone.md`,
			`docs/a.md:4: link "usage/p.md#gone": docs/usage/p.md has no section #gone`,
		}},
		{"a section at its place before the split", "docs/a.md", "[x](usage.md#ticket-budget)", []string{
			`docs/a.md:1: link "usage.md#ticket-budget": docs/usage.md has no section #ticket-budget`,
		}},
		{"links that lead somewhere", "docs/a.md", "## Here\n\n[a](#here) [b](usage/p.md) [c](usage/p.md#ticket-budget \"title\") [d](../README.md) " +
			"[e](usage/) [`f`](<usage/p.md#same-1>) [g](usage/p.md#the-ux-state-feature12)", nil},
		{"links out of the repository's files", "docs/a.md", "[a](https://example.org/x.md#y) [b](mailto:a@example.org) [c](/x) [d](//example.org/x)", nil},
		{"a path above the repository", "README.md", "[a](../x.md)", []string{`README.md:1: link "../x.md": no file ../x.md`}},
		{"a missing section of the same file", "CLAUDE.md", "[a](#gone)", []string{`CLAUDE.md:1: link "#gone": CLAUDE.md has no section #gone`}},
		{"a table, a list and a quote", "docs/plans/a.md", "| [a](x.md) |\n\n- b\n\n    [b](y.md)\n\n> [c](z.md)\n", []string{
			`docs/plans/a.md:1: link "x.md": no file docs/plans/x.md`,
			`docs/plans/a.md:5: link "y.md": no file docs/plans/y.md`,
			`docs/plans/a.md:7: link "z.md": no file docs/plans/z.md`,
		}},
		{"a link definition", "docs/a.md", "[a][b]\n\n[b]: gone.md\n", []string{`docs/a.md:3: link "gone.md": no file docs/gone.md`}},
		{"a code span", "docs/a.md", "Write `[usage](usage.md#…)` or `` `[x](gone.md)` `` or `two\nlines [y](gone.md)`.", nil},
		{"after a lone backtick", "docs/a.md", "A \\` and a ` then [x](gone.md)\n\n`", []string{`docs/a.md:1: link "gone.md": no file docs/gone.md`}},
		{"code blocks", "docs/a.md", "````markdown\n```\n[x](gone.md)\n````\n\n- item\n\n  ~~~\n  [x](gone.md)\n  ~~~\n\n> ```sh\n> [x](gone.md)\n> ```\n\ntext\n\n    [x](gone.md)\n", nil},
		{"a heading in a code block is no section", "docs/a.md", "```\n## Not here\n```\n\n[x](#not-here)", []string{
			`docs/a.md:5: link "#not-here": docs/a.md has no section #not-here`,
		}},
		{"a release note written as from docs/", "docs/releases.d/1.md", "- [x](usage/p.md#ticket-budget) **Action:** none.", nil},
		{"a release note written as from its own directory", "docs/releases.d/1.md", "- [x](../usage/p.md#ticket-budget) **Action:** none.", []string{
			`docs/releases.d/1.md:1: link "../usage/p.md#ticket-budget": no file usage/p.md`,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := files(map[string]string{"README.md": "", "CLAUDE.md": "", usageIndex: "# Usage\n", "docs/usage/p.md": target, tt.file: tt.text})
			got, err := checkLinks(repo)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func TestCheckContents(t *testing.T) {
	const page = "# %s\n\n[← Table of contents](../usage.md#table-of-contents)\n\n## First\n\n### Second `x`\n"
	pages := map[string]string{"docs/usage/a.md": fmt.Sprintf(page, "A"), "docs/usage/b.md": fmt.Sprintf(page, "B")}
	const a = "- [A](usage/a.md)\n  - [First](usage/a.md#first)\n  - [Second `x`](usage/a.md#second-x)\n"
	const b = "- [B](usage/b.md)\n  - [First](usage/b.md#first)\n  - [Second `x`](usage/b.md#second-x)\n"
	const toc = "# Usage\n\n## Table of contents\n\n"
	tests := []struct {
		name, index string
		pages       map[string]string
		want        []string
	}{
		{"complete", toc + a + b, nil, nil},
		{"a page and a section of another page left out", toc + strings.Replace(a, "  - [Second `x`](usage/a.md#second-x)\n", "", 1), nil, []string{
			"docs/usage.md: the table of contents leaves out the section \"Second `x`\" (usage/a.md#second-x)",
			"docs/usage.md: the table of contents leaves out the page usage/b.md",
		}},
		{"a section under another name", toc + a + strings.Replace(b, "[First]", "[Start]", 1), nil, []string{
			`docs/usage.md: the table of contents names the section "First" (usage/b.md#first) "Start"`,
		}},
		{"a link outside the table does not count", toc + a + "\n## Other\n\n" + b, nil, []string{
			"docs/usage.md: the table of contents leaves out the page usage/b.md",
		}},
		{"no table", "# Usage\n\n" + a + b, nil, []string{`docs/usage.md: no section "Table of contents"`}},
		{"a page with no title and no link back", toc + a + b, map[string]string{"docs/usage/b.md": "## First\n\n### Second `x`\n"}, []string{
			"docs/usage/b.md: it does not start with a title",
			"docs/usage/b.md: no link to ../usage.md#table-of-contents before its first section",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := files(pages)
			for name, f := range files(tt.pages) {
				repo[name] = f
			}
			repo[usageIndex] = &fstest.MapFile{Data: []byte(tt.index)}
			got, err := checkContents(repo)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}
}

func files(texts map[string]string) fstest.MapFS {
	m := fstest.MapFS{}
	for name, text := range texts {
		m[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return m
}

// checkLinks names each relative link of README.md, CLAUDE.md and the Markdown files of docs/ that
// leads to a missing file or a missing section.
func checkLinks(repo fs.FS) ([]string, error) {
	names, err := markdownFiles(repo, "docs")
	if err != nil {
		return nil, err
	}
	docs := map[string]document{}
	read := func(name string) (document, error) {
		if d, ok := docs[name]; ok {
			return d, nil
		}
		raw, err := fs.ReadFile(repo, name)
		if err != nil {
			return document{}, err
		}
		docs[name] = parse(string(raw))
		return docs[name], nil
	}
	var problems []string
	for _, name := range append([]string{"README.md", "CLAUDE.md"}, names...) {
		d, err := read(name)
		if err != nil {
			return nil, err
		}
		from := name
		if path.Dir(name) == notesDir {
			from = notesFile
		}
		for _, l := range d.links {
			file, section, ok := resolve(from, l.target)
			if !ok {
				continue
			}
			problem := func(format string, args ...any) {
				problems = append(problems, fmt.Sprintf("%s:%d: link %q: ", name, l.line, l.target)+fmt.Sprintf(format, args...))
			}
			if _, err := fs.Stat(repo, file); err != nil {
				problem("no file %s", file)
				continue
			}
			if section == "" || path.Ext(file) != ".md" {
				continue
			}
			to, err := read(file)
			if err != nil {
				return nil, err
			}
			if !slices.ContainsFunc(to.headings, func(h heading) bool { return h.anchor == section }) {
				problem("%s has no section #%s", file, section)
			}
		}
	}
	return problems, nil
}

// checkContents names each page of the usage guide, and each section of a page, that the table of
// contents of the index leaves out, each section it lists under other words than its heading, and
// each page that does not start with a title and a link back.
func checkContents(repo fs.FS) ([]string, error) {
	raw, err := fs.ReadFile(repo, usageIndex)
	if err != nil {
		return nil, err
	}
	index := parse(string(raw))
	at := slices.IndexFunc(index.headings, func(h heading) bool { return h.text == tocTitle })
	if at < 0 {
		return []string{fmt.Sprintf("%s: no section %q", usageIndex, tocTitle)}, nil
	}
	toc := index.headings[at]
	end := len(strings.Split(string(raw), "\n")) + 1
	for _, h := range index.headings[at+1:] {
		if h.level <= toc.level {
			end = h.line
			break
		}
	}
	listed := map[string]string{} // the label of each target
	for _, l := range index.links {
		if l.line > toc.line && l.line < end {
			listed[l.target] = l.label
		}
	}

	pages, err := markdownFiles(repo, usagePages)
	if err != nil {
		return nil, err
	}
	back := "../usage.md#" + toc.anchor
	var problems []string
	for _, name := range pages {
		raw, err := fs.ReadFile(repo, name)
		if err != nil {
			return nil, err
		}
		page := parse(string(raw))
		sections := page.headings
		if len(sections) > 0 && sections[0].line == 1 && sections[0].level == 1 {
			sections = sections[1:]
		} else {
			problems = append(problems, name+": it does not start with a title")
		}
		if !slices.ContainsFunc(page.links, func(l link) bool {
			return l.target == back && (len(sections) == 0 || l.line < sections[0].line)
		}) {
			problems = append(problems, fmt.Sprintf("%s: no link to %s before its first section", name, back))
		}
		target := strings.TrimPrefix(name, "docs/")
		if _, ok := listed[target]; !ok {
			problems = append(problems, fmt.Sprintf("%s: the table of contents leaves out the page %s", usageIndex, target))
			continue
		}
		for _, h := range sections {
			to := target + "#" + h.anchor
			if label, ok := listed[to]; !ok {
				problems = append(problems, fmt.Sprintf("%s: the table of contents leaves out the section %q (%s)", usageIndex, h.text, to))
			} else if label != h.text {
				problems = append(problems, fmt.Sprintf("%s: the table of contents names the section %q (%s) %q", usageIndex, h.text, to, label))
			}
		}
	}
	return problems, nil
}

func markdownFiles(repo fs.FS, dir string) ([]string, error) {
	var names []string
	err := fs.WalkDir(repo, dir, func(name string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && path.Ext(name) == ".md" {
			names = append(names, name)
		}
		return err
	})
	return names, err
}

var schemeRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// resolve gives the file and the section a link of the file from leads to; false for a link that is
// not relative.
func resolve(from, target string) (file, section string, ok bool) {
	if schemeRE.MatchString(target) || strings.HasPrefix(target, "/") {
		return "", "", false
	}
	file, section, _ = strings.Cut(target, "#")
	if s, err := url.PathUnescape(file); err == nil {
		file = s
	}
	if s, err := url.PathUnescape(section); err == nil {
		section = s
	}
	if file == "" {
		return from, section, true
	}
	return path.Join(path.Dir(from), file), section, true
}

type heading struct {
	line, level  int
	text, anchor string
}

type link struct {
	line          int
	label, target string // the label is empty for a link definition
}

type document struct {
	headings []heading
	links    []link
}

var (
	quoteRE   = regexp.MustCompile(`^ {0,3}(?:> ?)+`)
	fenceRE   = regexp.MustCompile("^\\s*(?:(?:[-*+]|\\d+[.)])\\s+)?(?:(`{3,})[^`]*|(~{3,}).*)$")
	headingRE = regexp.MustCompile(`^ {0,3}(#{1,6})\s+(.*?)(?:\s+#+)?\s*$`)
	itemRE    = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s`)
	indentRE  = regexp.MustCompile(`^(?: {4}|\t)`)
	linkRE    = regexp.MustCompile(`\]\(\s*<?([^()<>\s]+(?:\([^()\s]*\)[^()<>\s]*)*)>?(?:\s+["'][^)]*)?\s*\)`)
	defRE     = regexp.MustCompile(`(?m)^ {0,3}\[[^\]]+\]:\s+<?([^<>\s]+)`)
)

// parse reads the headings and the links of a Markdown text, leaving out its code blocks and code
// spans. It knows the Markdown this repository writes, not the whole of CommonMark.
func parse(text string) document {
	var d document
	seen := map[string]bool{}
	var block []string // the lines of the open paragraph, list item or table row
	start := 0         // the line block starts at
	fence := ""
	inList := false
	flush := func() {
		if len(block) > 0 {
			d.links = append(d.links, links(strings.Join(block, "\n"), start)...)
		}
		block = nil
	}
	for i, line := range strings.Split(text, "\n") {
		line = quoteRE.ReplaceAllString(line, "")
		if fence != "" {
			if s := strings.TrimSpace(line); len(s) >= len(fence) && strings.Trim(s, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		if m := fenceRE.FindStringSubmatch(line); m != nil {
			flush()
			fence = m[1] + m[2]
			continue
		}
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if m := headingRE.FindStringSubmatch(line); m != nil {
			flush()
			inList = false
			h := heading{line: i + 1, level: len(m[1]), text: m[2], anchor: anchor(m[2])}
			for n, base := 1, h.anchor; seen[h.anchor]; n++ {
				h.anchor = fmt.Sprintf("%s-%d", base, n)
			}
			seen[h.anchor] = true
			d.headings = append(d.headings, h)
			d.links = append(d.links, links(line, i+1)...)
			continue
		}
		switch {
		case itemRE.MatchString(line):
			flush()
			inList = true
		case strings.HasPrefix(strings.TrimSpace(line), "|"):
			flush()
		case len(block) == 0 && indentRE.MatchString(line):
			if !inList {
				continue // an indented code block
			}
		case len(block) == 0 && line[0] != ' ':
			inList = false
		}
		if len(block) == 0 {
			start = i + 1
		}
		block = append(block, line)
	}
	flush()
	return d
}

// anchor is the anchor Gitea and GitHub give a heading: its letters, digits, hyphens and underscores
// in lower case, a hyphen for each space, and nothing for the rest.
func anchor(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return '-'
		case unicode.IsLetter(r), unicode.IsNumber(r), r == '-', r == '_':
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}

// links gives the links of a block of text that starts at a line, in their order.
func links(block string, line int) []link {
	masked := maskCode(block) // the same length as block, so that an index fits both
	var out []link
	add := func(label string, from, to int) {
		out = append(out, link{line + strings.Count(masked[:from], "\n"), label, masked[from:to]})
	}
	for _, m := range linkRE.FindAllStringSubmatchIndex(masked, -1) {
		// linkRE starts at the bracket that closes the label.
		add(block[strings.LastIndex(masked[:m[0]], "[")+1:m[0]], m[2], m[3])
	}
	for _, m := range defRE.FindAllStringSubmatchIndex(masked, -1) {
		add("", m[2], m[3])
	}
	return out
}

// maskCode overwrites the code spans and the escaped characters of a block, keeping its line breaks.
func maskCode(block string) string {
	b := []byte(block)
	mask := func(from, to int) {
		for i := from; i < to; i++ {
			if b[i] != '\n' {
				b[i] = 'x'
			}
		}
	}
	run := func(i int) int { return len(block[i:]) - len(strings.TrimLeft(block[i:], "`")) }
	for i := 0; i < len(block); {
		switch block[i] {
		case '\\':
			end := min(i+2, len(block))
			mask(i, end)
			i = end
		case '`':
			n := run(i)
			end := i + n
			for j := end; j < len(block); {
				k := run(j)
				if k == n {
					end = j + k
					mask(i, end)
					break
				}
				j += max(k, 1)
			}
			i = end
		default:
			i++
		}
	}
	return string(b)
}
