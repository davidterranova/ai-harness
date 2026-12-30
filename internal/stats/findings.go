package stats

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// UnreadableFinding is the subject of the row of a review that requested changes and holds no
	// blocking finding the engine can read.
	UnreadableFinding = "No blocking finding could be read in this review."
	// NoFindings is the listing of a period in which no finding matches.
	NoFindings = "No blocking finding matches in this period."
)

// FindingDetail is what a blocking finding says.
type FindingDetail struct {
	// Subject is without its class tag; Anchor keeps its scope tag, as the reviewer wrote it.
	Subject, Anchor, Discussion string
	// IDs are the requirement and decision IDs it cites, distinct, in order of first mention.
	IDs []string
}

// Finding is a row of the listing: a blocking finding of a review, on its ticket.
type Finding struct {
	// At is when the review was submitted.
	At     time.Time
	Ticket int64
	Title  string
	// Class is the finding's class, or the key it counts under without one (classKey).
	Class string
	FindingDetail
	// Place is the review.
	Place Place
}

// classKey is the key a finding event counts under in Outcome.ByClass, and its class in the listing.
func classKey(e Event) string {
	if e.Class != "" {
		return e.Class
	}
	return missingKey(e.Engine)
}

// findings lists the finding events from from to to, the ones outcomes counts: by review time, then
// by ticket; the findings of one review keep their order.
func findings(tickets []Ticket, from, to time.Time) []Finding {
	var out []Finding
	for _, t := range tickets {
		for _, e := range t.Events {
			if e.Kind != EventFinding || e.At.Before(from) || e.At.After(to) {
				continue
			}
			f := Finding{At: e.At, Ticket: t.Number, Title: t.Title, Class: classKey(e), Place: e.Place}
			if e.Finding != nil {
				f.FindingDetail = *e.Finding
			} else {
				f.Subject = UnreadableFinding
			}
			out = append(out, f)
		}
	}
	slices.SortStableFunc(out, func(a, b Finding) int {
		return cmp.Or(a.At.Compare(b.At), cmp.Compare(a.Ticket, b.Ticket))
	})
	return out
}

// FindingsOf are the findings of a class; "" keeps them all.
func FindingsOf(fs []Finding, class string) []Finding {
	if class == "" {
		return fs
	}
	var out []Finding
	for _, f := range fs {
		if f.Class == class {
			out = append(out, f)
		}
	}
	return out
}

// withFindings tells whether the selection by shows the listing: only when it is asked for by name,
// never with every table (Tables).
func withFindings(by string) bool { return by == findingTable }

// codeCell is text as inline code in a table cell (CodeSpan), or "–" when it is empty.
func codeCell(s string) string {
	if strings.TrimSpace(s) == "" {
		return "–"
	}
	return CodeSpan(s)
}

func findingsMarkdown(b *strings.Builder, server, repo string, fs []Finding) {
	b.WriteString("\n## Blocking findings\n\nThe blocking findings of the reviewer's reviews that requested changes, as the outcomes count them: one row per finding and review, oldest review first.\n\n")
	if len(fs) == 0 {
		b.WriteString(NoFindings + "\n")
		return
	}
	b.WriteString("| Reviewed | Ticket | Title | Class | Cites | Finding | Anchor | Review |\n|---|---|---|---|---|---|---|---|\n")
	for _, f := range fs {
		ids := "–"
		if len(f.IDs) > 0 {
			ids = strings.Join(f.IDs, ", ")
		}
		fmt.Fprintf(b, "| %s | #%d | %s | %s | %s | %s | %s | [#%d](%s) |\n", f.At.UTC().Format(stamp), f.Ticket, cell(f.Title), f.Class, ids,
			codeCell(f.Subject), codeCell(f.Anchor), f.Place.Number, f.Place.Link(server, repo))
	}
}

// findingJSON is a finding in JSON; the CSV columns follow its fields.
type findingJSON struct {
	ReviewedAt string   `json:"reviewed_at"`
	Ticket     int64    `json:"ticket"`
	Title      string   `json:"title"`
	Class      string   `json:"class"`
	IDs        []string `json:"ids"`
	Subject    string   `json:"subject"`
	Anchor     string   `json:"anchor"`
	Discussion string   `json:"discussion"`
	Link       string   `json:"link"`
}

func findingsJSON(server, repo string, fs []Finding) *[]findingJSON {
	out := make([]findingJSON, 0, len(fs))
	for _, f := range fs {
		out = append(out, findingJSON{ReviewedAt: f.At.UTC().Format(time.RFC3339), Ticket: f.Ticket, Title: f.Title, Class: f.Class,
			IDs: append([]string{}, f.IDs...), Subject: f.Subject, Anchor: f.Anchor, Discussion: f.Discussion, Link: f.Place.Link(server, repo)})
	}
	return &out
}

func findingsCSV(server, repo string, fs []Finding) [][]string {
	out := [][]string{{"table", "reviewed_at", "ticket", "title", "class", "ids", "subject", "anchor", "discussion", "link"}}
	for _, j := range *findingsJSON(server, repo, fs) {
		out = append(out, []string{"findings", j.ReviewedAt, strconv.FormatInt(j.Ticket, 10), j.Title, j.Class, strings.Join(j.IDs, " "), j.Subject, j.Anchor, j.Discussion, j.Link})
	}
	return out
}
