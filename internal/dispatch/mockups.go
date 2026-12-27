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

// publishMockups publishes the files and returns the section that links them, and a warning naming
// those that could not be published: a failed upload never fails a design.
func (r *stateRun) publishMockups(ctx context.Context, files []mockup) (section, warning string) {
	if r.s.Mocks == nil || len(files) == 0 {
		return "", ""
	}
	var links, failed []string
	for _, f := range files {
		url, err := r.s.Mocks.Publish(ctx, r.is.Number, r.round, f.name, []byte(f.html))
		if err != nil {
			r.s.Log.Error("mock-up not published", "issue", r.is.Number, "file", f.name, "error", err)
			failed = append(failed, "`"+f.name+"`")
			continue
		}
		links = append(links, fmt.Sprintf("- [%s](%s)", strings.TrimSuffix(f.name, ".html"), url))
	}
	if len(links) > 0 {
		section = mockupsHead + "\n\n" + strings.Join(links, "\n")
	}
	if len(failed) > 0 {
		warning = fmt.Sprintf("⚠️ Not published (see the run log): %s.", strings.Join(failed, ", "))
	}
	return section, warning
}

// withoutMockups removes a mock-ups section from a design: only the engine writes its links.
func withoutMockups(design string) string {
	before, _, _ := strings.Cut(design, "\n"+mockupsHead)
	return strings.TrimSpace(before)
}

// mockupRules is what the designer's task says about mock-ups; "" where there is no store.
const mockupRules = "\nThis repository can show mock-ups to the person. When a picture settles more than a wireframe, add them after the report, each as a line `MOCKUP: <name>.html` followed by one whole self-contained page (`<!DOCTYPE html>`, inline CSS and scripts only, no external file and no network request), drawn for a phone first, with invented data only: the link is readable by anyone who has it. At most 10 files. Draw one per option of a layout question.\n"
