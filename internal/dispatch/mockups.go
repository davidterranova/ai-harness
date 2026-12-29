package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// Mock-ups of an interface (docs/plans/ux-designer.md): the designer writes them in its report, and
// the engine, which alone holds the store's keys, publishes them and links them.

// Mocks publishes one mock-up of a ticket's design round and returns the URL a person reads it at.
type Mocks interface {
	Publish(ctx context.Context, ticket int64, round int, file string, html []byte) (string, error)
}

// The limits of a report's mock-ups.
const (
	maxMockups     = 10
	maxMockupBytes = 2 << 20
)

const mockupsHead = "### Mock-ups"

var (
	mockupLine = regexp.MustCompile(`^MOCKUP:\s*(\S+)\s*$`)
	mockupName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}\.html$`)
)

type mockup struct{ name, html string }

// splitMockups cuts a report at its MOCKUP: lines: what comes before them, and the files.
func splitMockups(text string) (string, []mockup) {
	var head strings.Builder
	var files []mockup
	var cur *strings.Builder
	var bodies []*strings.Builder
	for _, line := range strings.Split(text, "\n") {
		if m := mockupLine.FindStringSubmatch(strings.TrimRight(line, " \t\r")); m != nil {
			files = append(files, mockup{name: m[1]})
			cur = &strings.Builder{}
			bodies = append(bodies, cur)
			continue
		}
		if cur != nil {
			cur.WriteString(line + "\n")
		} else {
			head.WriteString(line + "\n")
		}
	}
	for i, b := range bodies {
		s := strings.TrimSpace(b.String())
		if first, rest, ok := strings.Cut(s, "\n"); ok && strings.HasPrefix(first, "```") {
			s = strings.TrimSpace(strings.TrimSuffix(rest, "```"))
		}
		files[i].html = s
	}
	return head.String(), files
}

func mockupProblems(files []mockup) []string {
	var out []string
	if len(files) > maxMockups {
		out = append(out, fmt.Sprintf("There are %d mock-ups; at most %d are allowed.", len(files), maxMockups))
	}
	seen := map[string]bool{}
	for _, f := range files {
		switch {
		case !mockupName.MatchString(f.name):
			out = append(out, fmt.Sprintf("The mock-up name `%s` must be lower-case letters, digits and hyphens, ending in `.html`.", f.name))
		case seen[f.name]:
			out = append(out, fmt.Sprintf("Two mock-ups are named `%s`.", f.name))
		case !strings.HasPrefix(strings.ToLower(f.html), "<!doctype html"):
			out = append(out, fmt.Sprintf("The mock-up `%s` must be a whole page starting with `<!DOCTYPE html>`.", f.name))
		case len(f.html) > maxMockupBytes:
			out = append(out, fmt.Sprintf("The mock-up `%s` is larger than 2 MB.", f.name))
		}
		seen[f.name] = true
	}
	return out
}

// publishedMockup is a mock-up the store holds: its name without ".html", the URL of its page and,
// when it was rendered, the cell of a comment that shows its pictures.
type publishedMockup struct{ name, url, cell string }

// publishMockups publishes the files and returns those the store holds, and a warning naming those
// that could not be published or rendered: a failed upload never fails a design.
func (r *stateRun) publishMockups(ctx context.Context, files []mockup) (published []publishedMockup, warning string) {
	if r.s.Mocks == nil || len(files) == 0 {
		return nil, ""
	}
	var failed, unrendered []string
	for _, f := range files {
		url, err := r.s.Mocks.Publish(ctx, r.is.Number, r.round, f.name, []byte(f.html))
		if err != nil {
			r.s.Log.Error("mock-up not published", "issue", r.is.Number, "file", f.name, "error", err)
			failed = append(failed, "`"+f.name+"`")
			continue
		}
		m := publishedMockup{name: strings.TrimSuffix(f.name, ".html"), url: url}
		if r.s.States.Project.MocksRender != "" {
			if m.cell, err = r.preview(ctx, m.name, url, f.html); err != nil {
				r.s.Log.Warn("mock-up not rendered", "issue", r.is.Number, "file", f.name, "error", err)
				unrendered = append(unrendered, "`"+f.name+"`")
			}
		}
		published = append(published, m)
	}
	var warnings []string
	if len(failed) > 0 {
		warnings = append(warnings, fmt.Sprintf("⚠️ Not published (see the run log): %s.", strings.Join(failed, ", ")))
	}
	if len(unrendered) > 0 {
		warnings = append(warnings, fmt.Sprintf("⚠️ No preview (see the run log): %s.", strings.Join(unrendered, ", ")))
	}
	return published, strings.Join(warnings, "\n\n")
}

// descriptionMockups is the section of a description that links the pages: Markdown, which the
// removal at closing reads (internal/mockstore). "" with no page.
func descriptionMockups(published []publishedMockup) string {
	var links []string
	for _, m := range published {
		links = append(links, fmt.Sprintf("- [%s](%s)", m.name, m.url))
	}
	if len(links) == 0 {
		return ""
	}
	return mockupsHead + "\n\n" + strings.Join(links, "\n")
}

// commentMockups is the section of a comment that shows the mock-ups: a list of the pages with no
// thumbnail, then the thumbnails side by side. "" with no page.
func commentMockups(published []publishedMockup) string {
	var links, cells []string
	for _, m := range published {
		if m.cell != "" {
			cells = append(cells, m.cell)
		} else {
			links = append(links, "- "+newTabLink(m.url, m.name))
		}
	}
	var parts []string
	if len(links) > 0 {
		parts = append(parts, strings.Join(links, "\n"))
	}
	if table := thumbnailTable(cells); table != "" {
		parts = append(parts, table)
	}
	if len(parts) == 0 {
		return ""
	}
	return mockupsHead + "\n\n" + strings.Join(parts, "\n\n")
}

// questionMockups takes the mock-ups out of a designer's question, which draws the options it offers,
// publishes them, links each where the question names it and lists them after it. A file that cannot
// be shown is named in a warning: its page is never posted as text.
func (r *stateRun) questionMockups(ctx context.Context, q agentQuestion) agentQuestion {
	text, files := splitMockups(q.Text)
	before, more := splitMockups(q.Context)
	files = append(files, more...)
	if len(files) == 0 {
		return q
	}
	q.Text, q.Context = strings.TrimSpace(text), strings.TrimSpace(before)
	var usable []mockup
	var warnings []string
	for _, f := range files {
		if len(usable) < maxMockups && len(mockupProblems([]mockup{f})) == 0 {
			usable = append(usable, f)
		} else {
			warnings = append(warnings, "`"+f.name+"`")
		}
	}
	published, unpublished := r.publishMockups(ctx, usable)
	for _, m := range published {
		q.Text = strings.ReplaceAll(q.Text, "`"+m.name+".html`", newTabLink(m.url, m.name))
	}
	if section := commentMockups(published); section != "" {
		q.Text += "\n\n" + section
	}
	if len(warnings) > 0 {
		q.Text += fmt.Sprintf("\n\n⚠️ Not shown, not a valid page: %s.", strings.Join(warnings, ", "))
	}
	switch {
	case unpublished != "":
		q.Text += "\n\n" + unpublished
	case r.s.Mocks == nil:
		q.Text += "\n\n⚠️ Mock-ups are not shown: no mock-up store is configured."
	}
	return q
}

// withoutMockups removes a mock-ups section from a design: only the engine writes its links.
func withoutMockups(design string) string {
	before, _, _ := strings.Cut(design, "\n"+mockupsHead)
	return strings.TrimSpace(before)
}

// mockupRules is what the designer's task says about mock-ups; "" where there is no store.
const mockupRules = "\nThis repository can show mock-ups to the person. When a picture settles more than a wireframe, add them after the report, each as a line `MOCKUP: <name>.html` followed by one whole self-contained page (`<!DOCTYPE html>`, inline CSS and scripts only, no external file and no network request), drawn for a phone first, with invented data only: the link is readable by anyone who has it. At most 10 files. One page per layout question, its options one under the other, each headed by its letter and showing only the part that differs; name the file in the question in backticks, and draw no wireframe for what a page shows.\n"
