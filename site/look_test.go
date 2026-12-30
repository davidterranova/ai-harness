package site

import (
	"crypto/sha256"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// The tests of the look of #783. No browser runs here: they read the built markup and the rules of the built
// style sheet.

const (
	narrow = ""                          // the rules of every width
	wide   = "@media (min-width: 64rem)" // the one width at which the landing page changes layout
	dark   = "@media (prefers-color-scheme: dark)"
)

// cssRule is a rule of the style sheet: media is the @media it stands in, or "".
type cssRule struct {
	media     string
	selectors []string
	values    map[string]string // by property
}

type cssRules []cssRule

var cssCommentRE = regexp.MustCompile(`(?s)/\*.*?\*/`)

// parseCSS reads a style sheet whose only nested rules are those of an @media, and whose strings hold no
// brace.
func parseCSS(t *testing.T, style string) cssRules {
	t.Helper()
	rules := parseBlock(t, "", cssCommentRE.ReplaceAllString(style, ""))
	if len(rules) == 0 {
		t.Fatal("the style sheet has no rule")
	}
	return rules
}

func parseBlock(t *testing.T, media, block string) cssRules {
	t.Helper()
	var rules cssRules
	for {
		prelude, rest, found := strings.Cut(block, "{")
		if !found {
			return rules
		}
		end, depth := 0, 1
		for ; end < len(rest); end++ {
			switch rest[end] {
			case '{':
				depth++
			case '}':
				depth--
			}
			if depth == 0 {
				break
			}
		}
		if depth != 0 {
			t.Fatalf("the rule %q does not end", strings.TrimSpace(prelude))
		}
		body := rest[:end]
		block = rest[end+1:]
		prelude = strings.Join(strings.Fields(prelude), " ")
		if strings.HasPrefix(prelude, "@media") {
			rules = append(rules, parseBlock(t, prelude, body)...)
			continue
		}
		r := cssRule{media: media, selectors: strings.Split(prelude, ", "), values: map[string]string{}}
		for _, d := range strings.Split(body, ";") {
			if name, value, ok := strings.Cut(d, ":"); ok {
				r.values[strings.TrimSpace(name)] = strings.Join(strings.Fields(value), " ")
			}
		}
		rules = append(rules, r)
	}
}

// value is what the rules of a selector set a property to, in a media.
func (rules cssRules) value(media, selector, property string) string {
	value := ""
	for _, r := range rules {
		if v, ok := r.values[property]; ok && r.media == media && slices.Contains(r.selectors, selector) {
			value = v
		}
	}
	return value
}

// want is a value that a rule must hold.
type want struct{ media, selector, property, value string }

func (rules cssRules) check(t *testing.T, wants []want) {
	t.Helper()
	for _, w := range wants {
		if got := rules.value(w.media, w.selector, w.property); got != w.value {
			t.Errorf("%s %s has %s: %q, want %q", w.media, w.selector, w.property, got, w.value)
		}
	}
}

func siteRules(t *testing.T) cssRules {
	t.Helper()
	return parseCSS(t, css(t, build(t, nil)))
}

// palettes gives the colours of the light and of the dark mode, by name. A colour that the dark set leaves
// out is the same in both.
func (rules cssRules) palettes() map[string]map[string]string {
	sets := map[string]map[string]string{"light": {}, "dark": {}}
	for _, r := range rules {
		if !slices.Contains(r.selectors, ":root") {
			continue
		}
		for name, value := range r.values {
			if !strings.HasPrefix(name, "--") {
				continue
			}
			if r.media != dark {
				sets["light"][name] = value
			}
			sets["dark"][name] = value
		}
	}
	return sets
}

func luminance(t *testing.T, colour string) float64 {
	t.Helper()
	n, err := strconv.ParseUint(strings.TrimPrefix(colour, "#"), 16, 32)
	if err != nil || len(colour) != 7 {
		t.Fatalf("%q is no colour of the form #rrggbb", colour)
	}
	channel := func(shift int) float64 {
		c := float64(n>>shift&0xff) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(16) + 0.7152*channel(8) + 0.0722*channel(0)
}

// contrast is the ratio of WCAG between two colours.
func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	la, lb := luminance(t, a), luminance(t, b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

func TestContrastFormula(t *testing.T) {
	if got := contrast(t, "#000000", "#ffffff"); math.Abs(got-21) > 0.001 {
		t.Errorf("black on white is %.3f, want 21", got)
	}
	// The value of the ticket: why a link in a note does not take the accent.
	if got := contrast(t, "#0f766e", "#ffe3d6"); got >= 4.5 || got < 4.4 {
		t.Errorf("the accent on a note is %.3f, want just under 4.5", got)
	}
}

// textPairs are the text and the grounds under it that the style sheet uses.
var textPairs = map[string][]string{
	"--text":              {"--page", "--surface", "--note"},
	"--text-secondary":    {"--page", "--surface"}, // on the surface: code in a menu entry or a paragraph
	"--accent":            {"--page", "--surface"},
	"--on-accent":         {"--accent"},
	"--on-hero":           {"--hero"},
	"--on-hero-secondary": {"--hero"},
	"--on-peach":          {"--peach"},
}

var varRE = regexp.MustCompile(`^var\((--[\w-]+)\)$`)

// AC-2 of #783: each text has a contrast of 4.5:1 or more with its ground, in both modes.
func TestTextContrast(t *testing.T) {
	rules := siteRules(t)
	for mode, palette := range rules.palettes() {
		for text, grounds := range textPairs {
			for _, ground := range grounds {
				if got := contrast(t, palette[text], palette[ground]); got < 4.5 {
					t.Errorf("%s: %s on %s is %.2f:1, want 4.5:1", mode, text, ground, got)
				}
			}
		}
	}
	// The table above holds what the rules use.
	grounds := []string{}
	for _, g := range textPairs {
		grounds = append(grounds, g...)
	}
	for _, r := range rules {
		text := varRE.FindStringSubmatch(r.values["color"])
		if v := r.values["color"]; text == nil && v != "" && v != "inherit" {
			t.Errorf("%q has the colour %q, which is not of the palette", r.selectors, v)
		}
		if text != nil && textPairs[text[1]] == nil {
			t.Errorf("%q has text in %s, whose contrast is not tested", r.selectors, text[1])
		}
		ground := varRE.FindStringSubmatch(r.values["background"])
		if v := r.values["background"]; ground == nil && v != "" && v != "none" {
			t.Errorf("%q has the background %q, which is not of the palette", r.selectors, v)
		}
		if ground == nil || ground[1] == "--hero-line" { // the line between the steps holds no text
			continue
		}
		if !slices.Contains(grounds, ground[1]) {
			t.Errorf("%q has the background %s, whose contrast is not tested", r.selectors, ground[1])
		}
		if text != nil && !slices.Contains(textPairs[text[1]], ground[1]) {
			t.Errorf("%q has %s on %s, whose contrast is not tested", r.selectors, text[1], ground[1])
		}
	}
	// A link on a coloured ground takes the colour of its text, not the accent (UX-10), and code has no box
	// there (UX-8, UX-9).
	rules.check(t, []want{
		{narrow, "a", "color", "var(--accent)"},
		{narrow, ".hero a", "color", "var(--on-hero)"},
		{narrow, ".decision a", "color", "inherit"},
		{narrow, ".gitea-note a", "color", "inherit"},
		{narrow, ".hero code", "background", "none"},
		{narrow, ".decision code", "background", "none"},
		{narrow, ".gitea-note code", "background", "none"},
		{narrow, `nav a[aria-current="page"] code`, "background", "none"},
	})
}

// AC-3 of #783: the outline of the focus has a contrast of 4.5:1 or more with each ground around it.
func TestFocusContrast(t *testing.T) {
	rules := siteRules(t)
	rules.check(t, []want{{narrow, ":focus-visible", "outline", "3px solid var(--focus)"}})
	for _, r := range rules {
		if v := r.values["outline"]; v != "" && !slices.Contains(r.selectors, ":focus-visible") && !slices.Equal(r.selectors, []string{"main:focus"}) {
			t.Errorf("%q has an outline of its own: %q", r.selectors, v)
		}
	}
	for _, area := range []struct {
		selector string
		grounds  []string
	}{
		{"body", []string{"--page", "--surface"}},
		{".menu nav", []string{"--page"}},
		{".gitea-note", []string{"--note"}},
		{".home .site-header", []string{"--hero"}},
		{".hero", []string{"--hero"}},
		{".decision", []string{"--peach"}},
	} {
		focus := varRE.FindStringSubmatch(rules.value(narrow, area.selector, "--focus"))
		if focus == nil {
			t.Errorf("%s sets no colour for the focus", area.selector)
			continue
		}
		for mode, palette := range rules.palettes() {
			for _, ground := range area.grounds {
				if got := contrast(t, palette[focus[1]], palette[ground]); got < 4.5 {
					t.Errorf("%s: the focus in %s, %s on %s, is %.2f:1, want 4.5:1", mode, area.selector, focus[1], ground, got)
				}
			}
		}
	}
}

// AC-5 of #783: text is in the font of the site, then in the system font, which shows while the file loads;
// code is in the monospace font of the system.
func TestFonts(t *testing.T) {
	rules := siteRules(t)
	rules.check(t, []want{
		{narrow, "@font-face", "font-family", `"Schibsted Grotesk"`},
		{narrow, "@font-face", "font-weight", "400 900"},
		{narrow, "@font-face", "font-display", "swap"},
		{narrow, "body", "font", `1rem/1.6 "Schibsted Grotesk", system-ui, sans-serif`},
		{narrow, "code", "font-family", "ui-monospace, monospace"},
		{narrow, ".scroll pre", "font", "0.875rem/1.7 ui-monospace, monospace"},
	})
	for _, r := range rules {
		for _, property := range []string{"font", "font-family"} {
			v := r.values[property]
			if v == "" || v == "inherit" || slices.Contains(r.selectors, "@font-face") {
				continue
			}
			if !strings.HasSuffix(v, `"Schibsted Grotesk", system-ui, sans-serif`) && !strings.HasSuffix(v, "ui-monospace, monospace") {
				t.Errorf("%q has the font %q", r.selectors, v)
			}
		}
	}
}

// AC-6 of #783: the record beside the font names the file that the site serves, and its licence is there.
func TestFontFileIsTheRecordedOne(t *testing.T) {
	_, font := asset(t, build(t, nil), "fonts/")
	record := read(t, "site/assets/fonts/README.md")
	if sum := fmt.Sprintf("%x", sha256.Sum256([]byte(font))); !strings.Contains(record, "| SHA-256 | `"+sum+"` |") {
		t.Errorf("the record does not hold the SHA-256 of the file, %s", sum)
	}
	for _, field := range []string{"Version", "Source", "Licence"} {
		if !regexp.MustCompile(`(?m)^\| ` + field + ` \| \S.* \|$`).MatchString(record) {
			t.Errorf("the record does not name its %s", field)
		}
	}
	if !strings.Contains(read(t, "site/assets/fonts/LICENSE"), "SIL OPEN FONT LICENSE Version 1.1") {
		t.Error("the licence of the font is not beside it")
	}
}

// AC-8 of #783: the steps are one list of six items in the text of the page, and their drawing is silent.
func TestStepsAreAList(t *testing.T) {
	main := one(t, page(t, build(t, nil), "index.html"), "main", tag("main"))
	list := one(t, main, "ol", tag("ol"))
	if attr(list, "role") != "list" { // Safari drops a list without markers
		t.Error("the steps are not declared as a list")
	}
	steps := all(list, tag("li"))
	if len(steps) != 6 {
		t.Fatalf("the list holds %d steps, want 6", len(steps))
	}
	for i, step := range steps {
		label := text(step)
		if you := strings.HasPrefix(label, "You "); you != class("step-you")(step) || !you && !strings.HasPrefix(label, "An agent ") {
			t.Errorf("step %d says %q and is drawn as %q", i+1, label, attr(step, "class"))
		}
		if got := text(one(t, step, "label", class("step-label"))); got != label {
			t.Errorf("step %d holds %q outside its label %q", i+1, label, got)
		}
		for _, n := range all(step, func(n *html.Node) bool { return n.Data == "svg" || class("step-circle")(n) }) {
			if attr(n, "aria-hidden") != "true" {
				t.Errorf("step %d: a screen reader meets the <%s>", i+1, n.Data)
			}
		}
	}
}

var pathEndsRE = regexp.MustCompile(`^M(\d+) (\d+)C.* (\d+) (\d+)$`)

// AC-9 of #783: one line runs from each step to the next one.
func TestTheLineIsContinuous(t *testing.T) {
	list := one(t, page(t, build(t, nil), "index.html"), "ol", tag("ol"))
	steps := all(list, tag("li"))
	lane := func(step *html.Node) string {
		if class("step-you")(step) {
			return "0"
		}
		return "100"
	}
	for i, step := range steps {
		one(t, step, "circle", class("step-circle"))
		if i == len(steps)-1 {
			if len(all(step, tag("svg"))) != 0 {
				t.Error("the line goes on after the last step")
			}
			continue
		}
		from, to := lane(step), lane(steps[i+1])
		for direction, want := range map[string][]string{
			"across": {"0", from, "100", to},
			"down":   {from, "0", to, "100"},
		} {
			d := attr(one(t, step, direction, class(direction)), "d")
			if m := pathEndsRE.FindStringSubmatch(d); m == nil || !slices.Equal(m[1:], want) {
				t.Errorf("step %d: the line %s is %q, want from and to %q", i+1, direction, d, want)
			}
		}
	}
}

// AC-7, AC-9 of #783: the layout of the landing page on a phone and on a wide screen.
func TestLandingPageLayout(t *testing.T) {
	siteRules(t).check(t, []want{
		// The bands.
		{narrow, ".hero", "background", "var(--hero)"},
		{narrow, ".home .site-header", "background", "var(--hero)"},
		{narrow, ".hero .start p:first-child a", "background", "var(--peach)"},
		{narrow, ".decision", "background", "var(--peach)"},
		{narrow, ".install", "background", "var(--surface)"},
		{narrow, ".install .scroll pre", "background", "var(--page)"},
		{narrow, "blockquote .scroll pre", "background", "var(--page)"},
		// The three sections: one column, then three.
		{narrow, ".trio", "display", "grid"},
		{narrow, ".trio", "grid-template-columns", ""},
		{wide, ".trio", "grid-template-columns", "repeat(3, minmax(0, 1fr))"},
		// The steps: a list of blocks, then six columns. The line is the one of the direction.
		{narrow, ".steps", "display", ""},
		{wide, ".steps", "display", "grid"},
		{wide, ".steps", "grid-template-columns", "repeat(6, minmax(0, 1fr))"},
		{narrow, ".step-line .across", "display", "none"},
		{wide, ".step-line .across", "display", "inline"},
		{wide, ".step-line .down", "display", "none"},
		// The circles: outlined for an agent, filled for the reader.
		{narrow, ".step-circle", "border", "5px solid var(--on-hero)"},
		{narrow, ".step-circle", "background", "var(--hero)"},
		{narrow, ".step-you .step-circle", "background", "var(--peach)"},
		// The line stretches and keeps its width; a label wraps and is never cut.
		{narrow, ".step-line path", "vector-effect", "non-scaling-stroke"},
		{narrow, ".step-label", "white-space", ""},
		{narrow, ".step-label", "overflow", ""},
		{narrow, "body", "overflow-wrap", "anywhere"},
	})
}

// AC-10 of #783: the landing page has its menu behind a button at every width, and no column.
func TestLandingPageMenu(t *testing.T) {
	files := build(t, nil)
	doc := page(t, files, "index.html")
	if len(all(doc, class("menu-column"))) != 0 {
		t.Error("the landing page has a menu column")
	}
	if len(all(one(t, doc, "header", tag("header")), func(n *html.Node) bool { return n.Data == "details" && class("menu")(n) })) != 1 {
		t.Error("the landing page has no menu that opens without a script")
	}
	rules := siteRules(t)
	for _, r := range rules {
		if slices.Contains(r.selectors, ".menu") && r.values["display"] == "none" {
			t.Errorf("%s: the menu of the landing page is hidden", r.media)
		}
	}
	rules.check(t, []want{
		{narrow, ".menu nav", "overflow-y", "auto"},
		{narrow, ".menu nav", "position", "fixed"},
		{narrow, ".menu nav", "inset", "var(--header-height) 0 0"},
		{wide, ".home .menu nav", "position", "absolute"},
		{wide, ".home .menu nav", "grid-auto-flow", "column"}, // UX-1: the groups side by side
		{wide, ".home .menu nav", "max-height", "calc(100vh - var(--header-height) - 1rem)"},
	})
	// UX-5: a click outside the menu, or the focus in the page, closes it.
	_, script := asset(t, files, "js/site.")
	for _, want := range []string{
		`document.querySelector(".home details.menu")`,
		`if (!landingMenu.contains(event.target)) landingMenu.open = false;`,
		`if (!event.target.closest(".site-header")) landingMenu.open = false;`,
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the script lacks %s", want)
		}
	}
}

// AC-11 of #783: the header of every page, and the menu column of the others than the landing page.
func TestHeaderAndMenuColumn(t *testing.T) {
	files := build(t, nil)
	for _, name := range htmlPages(files) {
		doc := page(t, files, name)
		header := one(t, doc, "header", tag("header"))
		var got []string
		for n := range header.ChildNodes() {
			if n.Type == html.ElementNode {
				got = append(got, attr(n, "class"))
			}
		}
		if want := []string{"logo", "menu", "search-button"}; !slices.Equal(got, want) {
			t.Errorf("%s: the header holds %q, want %q", name, got, want)
		}
		if name == "index.html" {
			continue
		}
		current := all(one(t, doc, "menu column", class("menu-column")), func(n *html.Node) bool { return attr(n, "aria-current") == "page" })
		want := 1
		if name == "404.html" {
			want = 0
		}
		if len(current) != want {
			t.Errorf("%s: the menu marks %d entries as current, want %d", name, len(current), want)
		}
	}
	siteRules(t).check(t, []want{
		{narrow, ".logo", "margin-right", "auto"},
		{narrow, ".menu-column", "display", "none"},
		{wide, ".menu-column", "display", "block"},
		{wide, "body:not(.home) .menu", "display", "none"},
		{narrow, `nav a[aria-current="page"]`, "background", "var(--accent)"},
		{narrow, `nav a[aria-current="page"]`, "color", "var(--on-accent)"},
		{narrow, `nav a[aria-current="page"]`, "font-weight", "650"},
	})
}

// AC-12 of #783: the parts of a docs page use the palette and its corners.
func TestDocsPageLook(t *testing.T) {
	siteRules(t).check(t, []want{
		{narrow, ".scroll:has(> pre)", "border-radius", "var(--radius)"},
		{narrow, ".scroll pre", "background", "var(--surface)"},
		{narrow, ".gitea-note", "border-radius", "var(--radius)"},
		{narrow, ".gitea-note", "background", "var(--note)"},
		{narrow, "blockquote", "border-radius", "var(--radius)"},
		{narrow, "blockquote", "background", "var(--surface)"},
		{narrow, ".search", "background", "var(--page)"},
		{narrow, ".search input", "border", "1px solid var(--text-secondary)"},
		{wide, ".search", "border", "1px solid var(--line)"},
		{wide, ".search", "border-radius", "var(--radius)"},
		{narrow, ".menu nav", "background", "var(--page)"},
		{wide, ".home .menu nav", "border-radius", "var(--radius)"},
		{narrow, "nav a", "color", "var(--text-secondary)"}, // the menu and "On this page"
		{narrow, "nav a", "border-radius", "var(--radius)"},
		{narrow, ".toc summary", "color", "var(--accent)"},
		{narrow, ".scroll th", "border-bottom", "1px solid var(--line)"},
		{narrow, ".scroll td", "border-bottom", "1px solid var(--line)"},
		{narrow, ".scroll th", "background", ""},
	})
}

// UX-14 of #783: the result of a how-to stands out under its title, and no other page has that style.
func TestOnlyHowTosHaveALead(t *testing.T) {
	files := build(t, nil)
	var got, want []string
	for _, h := range howTos {
		want = append(want, output(h.source))
	}
	for _, name := range htmlPages(files) {
		if class("how-to")(one(t, page(t, files, name), "body", tag("body"))) {
			got = append(got, name)
		}
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("the pages with a lead are %q, want %q", got, want)
	}
}

// AC-13 of #783: the first round of drawing waits for the font, loaded or failed.
func TestDiagramsWaitForTheFont(t *testing.T) {
	_, script := asset(t, build(t, nil), "js/diagrams.")
	for _, want := range []string{
		"  try {\n    await document.fonts.load(`16px ${getComputedStyle(document.body).fontFamily}`);\n  } catch (error) {",
		"let diagramRounds = diagramFont();",
		"diagramRounds = diagramRounds.then(",
		"fontFamily: getComputedStyle(document.body).fontFamily,",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("the script lacks %q", want)
		}
	}
}
