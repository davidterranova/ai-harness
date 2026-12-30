// Package check reads the built site and lists what a visitor would find broken: a link that leads nowhere,
// a resource loaded from another host, and a page that the search does not find (TD-8 of #757).
package check

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// Site is a built site and what its links are checked against.
type Site struct {
	Files    fs.FS  // the built files
	Checkout fs.FS  // the repository the site is built from
	Address  string // where the site is published
	Mirror   string // the repository on GitHub, to which a link to a file the site does not render leads
}

// Problems lists every problem of the site, one line each, with the page (or style) and the link or
// resource. The error says that the site could not be read.
func (s Site) Problems() ([]string, error) {
	c, err := s.read()
	if err != nil {
		return nil, err
	}
	var problems []string
	for _, name := range c.names {
		at := c.address.ResolveReference(&url.URL{Path: strings.TrimSuffix(name, "index.html")})
		var found []string
		switch {
		case c.pages[name] != nil:
			found = c.page(at, c.pages[name])
		case path.Ext(name) == ".css":
			text, err := fs.ReadFile(s.Files, name)
			if err != nil {
				return nil, fmt.Errorf("read the built site: %w", err)
			}
			found = c.style(at, string(text))
		}
		// The menu is on a page twice: its links are reported once.
		slices.Sort(found)
		for _, f := range slices.Compact(found) {
			problems = append(problems, at.Path+": "+f)
		}
	}
	missing, err := c.search()
	if err != nil {
		return nil, err
	}
	return append(problems, missing...), nil
}

const (
	searchData = "search.json" // the search data, by its path in the site
	notFound   = "404.html"    // the page for an unknown address, the only one that the search leaves out
)

// search lists the problems of the search data: a page that it does not cover, and a record that leads
// nowhere.
func (c *checker) search() ([]string, error) {
	at := c.address.ResolveReference(&url.URL{Path: searchData})
	text, err := fs.ReadFile(c.Files, searchData)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{at.Path + ": the site has no search data"}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the search data: %w", err)
	}
	var records []struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(text, &records); err != nil {
		return []string{fmt.Sprintf("%s: the search data cannot be read: %v", at.Path, err)}, nil
	}
	var problems []string
	covered := map[string]bool{notFound: true}
	for _, r := range records {
		if p := c.link(at, r.URL); p != "" {
			problems = append(problems, at.Path+": "+p)
			continue
		}
		if u, err := at.Parse(r.URL); err == nil && host(u) == host(c.address) {
			file, _ := c.file(u)
			covered[file] = true
		}
	}
	for _, name := range c.names {
		if c.pages[name] != nil && !covered[name] {
			problems = append(problems, c.address.Path+strings.TrimSuffix(name, "index.html")+": the page is missing from the search data")
		}
	}
	return problems, nil
}

// checker is a site that has been read.
type checker struct {
	Site
	address, mirror *url.URL
	names           []string              // the built files, in order
	pages           map[string]*html.Node // the built pages, by file
	ids             map[string][]string   // the sections of each page, by file
}

func (s Site) read() (*checker, error) {
	c := &checker{Site: s, pages: map[string]*html.Node{}, ids: map[string][]string{}}
	var err error
	if c.address, err = hostURL(s.Address); err != nil {
		return nil, fmt.Errorf("the address of the site: %w", err)
	}
	c.address.Path = strings.TrimSuffix(c.address.Path, "/") + "/"
	if c.mirror, err = hostURL(s.Mirror); err != nil {
		return nil, fmt.Errorf("the address of the mirror: %w", err)
	}
	err = fs.WalkDir(s.Files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		c.names = append(c.names, name)
		if path.Ext(name) != ".html" {
			return nil
		}
		text, err := fs.ReadFile(s.Files, name)
		if err != nil {
			return err
		}
		// Without scripting, the content of <noscript> is read as elements, not as text.
		doc, err := html.ParseWithOptions(bytes.NewReader(text), html.ParseOptionEnableScripting(false))
		if err != nil {
			return fmt.Errorf("parse %s: %w", name, err)
		}
		c.pages[name] = doc
		for n := range doc.Descendants() {
			if id, ok := attr(n, "id"); ok {
				c.ids[name] = append(c.ids[name], id)
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the built site: %w", err)
	}
	if len(c.pages) == 0 {
		return nil, errors.New("the built site holds no page")
	}
	slices.Sort(c.names) // the walk gives "a/x" before "a-b", and file searches them
	return c, nil
}

func hostURL(address string) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	if u.Host == "" {
		return nil, fmt.Errorf("%q names no host", address)
	}
	return u, nil
}

// host is the host of an address in one form, to compare: a browser ignores its case and the default port of
// the scheme.
func host(u *url.URL) string {
	h := strings.ToLower(u.Host)
	switch u.Scheme {
	case "https":
		return strings.TrimSuffix(h, ":443")
	case "http":
		return strings.TrimSuffix(h, ":80")
	}
	return h
}

// page lists the problems of a page.
func (c *checker) page(at *url.URL, doc *html.Node) []string {
	var found []string
	report := func(problem string) {
		if problem != "" {
			found = append(found, problem)
		}
	}
	base := at
	for n := range doc.Descendants() {
		if href, ok := attr(n, "href"); ok && n.Data == "base" {
			u, err := at.Parse(strings.TrimSpace(href))
			if err != nil {
				report(unreadable(href, err))
				break
			}
			base = u
			break // a browser reads the first one only
		}
	}
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || n.Data == "base" {
			continue
		}
		if n.Data == "a" || n.Data == "area" {
			for _, a := range n.Attr {
				if a.Key == "href" {
					report(c.link(base, a.Val))
				}
			}
		} else {
			for _, ref := range resources(n) {
				report(c.resource(base, ref))
			}
		}
		for _, a := range n.Attr {
			if a.Key == "style" || n.Namespace == "svg" && slices.Contains(svgStyles, a.Key) {
				found = append(found, c.style(base, a.Val)...)
			}
		}
		if doc, ok := attr(n, "srcdoc"); ok && n.Data == "iframe" {
			report(fmt.Sprintf("the frame with srcdoc %q cannot be checked: give it a page of the site, with src", doc))
		}
		if n.Data == "style" && n.FirstChild != nil {
			found = append(found, c.style(base, n.FirstChild.Data)...)
		}
	}
	return found
}

// link gives the problem of a link, or "".
func (c *checker) link(base *url.URL, href string) string {
	u, err := base.Parse(strings.TrimSpace(href))
	if err != nil {
		return unreadable(href, err)
	}
	switch host(u) {
	case host(c.address):
		file, ok := c.file(u)
		if !ok {
			return fmt.Sprintf("the link %q leads to no page of the site", href)
		}
		if u.Fragment != "" && !slices.Contains(c.ids[file], u.Fragment) {
			return fmt.Sprintf("the link %q leads to no section of its page", href)
		}
	case host(c.mirror):
		name, ok := c.mirrored(u)
		if !ok {
			return ""
		}
		if _, err := fs.Stat(c.Checkout, name); err != nil {
			return fmt.Sprintf("the link %q leads to no file of the repository", href)
		}
	}
	return ""
}

// file is the built file an address of the site serves. As on GitHub Pages, the address of a directory
// serves its index.html, with or without the last slash.
func (c *checker) file(u *url.URL) (string, bool) {
	name, ok := strings.CutPrefix(u.Path, c.address.Path)
	if !ok {
		return "", false
	}
	files := []string{name, path.Join(name, "index.html")}
	if name == "" || strings.HasSuffix(name, "/") {
		files = files[1:]
	}
	for _, f := range files {
		if _, ok := slices.BinarySearch(c.names, f); ok {
			return f, true
		}
	}
	return "", false
}

// mirrored is the path in the repository that an address of the mirror names on main; false for any other
// address, such as the home page of the mirror. GitHub ignores the case of the owner and the repository.
func (c *checker) mirrored(u *url.URL) (string, bool) {
	repo := strings.TrimSuffix(c.mirror.Path, "/") + "/"
	if len(u.Path) < len(repo) || !strings.EqualFold(u.Path[:len(repo)], repo) {
		return "", false
	}
	view, rest, _ := strings.Cut(u.Path[len(repo):], "/")
	ref, name, _ := strings.Cut(rest, "/")
	if !slices.Contains([]string{"blob", "tree", "raw"}, view) || ref != "main" {
		return "", false
	}
	return path.Clean(name), true
}

// resource gives the problem of a resource that a page or a style loads, or "".
func (c *checker) resource(base *url.URL, ref string) string {
	u, err := base.Parse(strings.TrimSpace(ref))
	if err != nil {
		return unreadable(ref, err)
	}
	switch host(u) {
	case "": // the content is in the address itself, as in data:
		return ""
	case host(c.address):
		if _, ok := c.file(u); !ok {
			return fmt.Sprintf("the resource %q is no file of the site", ref)
		}
		return ""
	}
	return fmt.Sprintf("the resource %q is loaded from another host", ref)
}

func unreadable(ref string, err error) string {
	return fmt.Sprintf("the address %q cannot be read: %v", ref, err)
}

// passiveRels are the relations of a <link> that load nothing. Any other counts as loading.
var passiveRels = []string{"alternate", "author", "bookmark", "canonical", "help", "license", "me", "next", "prev", "search"}

// svgStyles are the attributes of an SVG element that hold a style, which can load a resource with url(…).
var svgStyles = []string{"clip-path", "cursor", "fill", "filter", "marker", "marker-end", "marker-mid", "marker-start", "mask", "stroke"}

// resources lists the addresses that an element, other than a link to follow, makes the browser load.
func resources(n *html.Node) []string {
	if n.Data == "link" {
		rel, _ := attr(n, "rel")
		rels := strings.Fields(strings.ToLower(rel))
		if !slices.ContainsFunc(rels, func(r string) bool { return !slices.Contains(passiveRels, r) }) {
			return nil
		}
	}
	var refs []string
	for _, a := range n.Attr {
		switch a.Key {
		case "src", "href", "poster", "background": // href: <link>, and <use> and <image> of an SVG
			refs = append(refs, a.Val)
		case "data":
			if n.Data == "object" {
				refs = append(refs, a.Val)
			}
		case "srcset", "imagesrcset":
			refs = append(refs, srcset(a.Val)...)
		}
	}
	return refs
}

// srcset lists the addresses of a srcset: "a.png 1x, b.png 2x". An address may hold a comma, but not end
// with one.
func srcset(s string) []string {
	const space = " \t\r\n\f"
	var refs []string
	for {
		s = strings.TrimLeft(s, space+",")
		if s == "" {
			return refs
		}
		end := strings.IndexAny(s, space)
		if end < 0 {
			end = len(s)
		}
		ref := s[:end]
		s = s[end:]
		if trimmed := strings.TrimRight(ref, ","); trimmed != ref {
			ref = trimmed // no descriptor follows
		} else {
			_, s, _ = strings.Cut(s, ",")
		}
		refs = append(refs, ref)
	}
}

// cssRE matches, in this order: a comment, a quoted address after url( or @import, an address without
// quotes, and any other quoted string. Each is consumed whole, so that what looks like an address inside a
// comment or a data: address is not read as one.
var cssRE = regexp.MustCompile(`(?is)/\*.*?\*/` +
	`|(?:url\(|@import)\s*(?:"((?:[^"\\]|\\.)*)"|'((?:[^'\\]|\\.)*)')` +
	`|url\(\s*([^)"'\s]+)` +
	`|"((?:[^"\\]|\\.)*)"|'((?:[^'\\]|\\.)*)'`)

var otherHostRE = regexp.MustCompile(`(?i)^\s*(?:https?:)?//[^\s/]`)

// style lists the problems of a style sheet, a <style> or a style attribute.
func (c *checker) style(base *url.URL, text string) []string {
	var found []string
	for _, m := range cssRE.FindAllStringSubmatch(text, -1) {
		ref := m[1] + m[2] + m[3]
		// A string can be an address too, as in image-set("…"): it counts when it names a host.
		if s := m[4] + m[5]; otherHostRE.MatchString(s) {
			ref = s
		}
		if ref == "" {
			continue
		}
		if p := c.resource(base, ref); p != "" {
			found = append(found, p)
		}
	}
	return found
}

func attr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}
