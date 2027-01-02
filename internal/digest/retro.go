package digest

import (
	"context"
	"fmt"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
)

// Failure is a failed or deferred run of the period, with the first line of the comment that reports
// it: empty for a review or a line comment, which only have their link.
type Failure struct {
	Ticket    int64
	Run       stats.Run
	FirstLine string
}

// RecentDays is how far back the closed issues the retro must not repeat go (FR-3, A-12).
const RecentDays = 30

// failures are the failed and deferred runs of tickets from since to to, each run once, in ticket
// order (FR-3).
func failures(tickets []stats.Ticket, comments []forge.Comment, since, to time.Time) []Failure {
	bodies := make(map[int64]string, len(comments))
	for _, c := range comments {
		bodies[c.ID] = c.Body
	}
	var out []Failure
	for _, t := range tickets {
		for _, r := range t.Runs {
			if r.Continues || (!r.Failed && !r.Deferred) || r.At.Before(since) || r.At.After(to) {
				continue
			}
			f := Failure{Ticket: t.Number, Run: r}
			if r.Place.Comment != 0 {
				f.FirstLine = firstLine(bodies[r.Place.Comment])
			}
			out = append(out, f)
		}
	}
	return out
}

// firstLine is the first non-empty line of a comment, on one line and at most 200 bytes.
func firstLine(body string) string {
	for _, l := range strings.Split(body, "\n") {
		if l = oneLine(l); l != "" {
			if len(l) > 200 {
				l = strings.ToValidUTF8(l[:200], "") + " …"
			}
			return l
		}
	}
	return ""
}

// fixComments are the `/ai fix` comments of people in comments written from since to to (FR-3): a
// comment written earlier and only edited in the period is not the period's evidence.
func fixComments(comments []forge.Comment, bot string, since, to time.Time) []forge.Comment {
	var out []forge.Comment
	for _, c := range comments {
		if c.Author == bot || c.CreatedAt.Before(since) || c.CreatedAt.After(to) {
			continue
		}
		if verb, _, ok := dispatch.ParseCommand(c.Body); ok && verb == "fix" {
			out = append(out, c)
		}
	}
	return out
}

// ClosedSince lists the closed issues of src updated in the RecentDays before to (A-12).
func ClosedSince(ctx context.Context, src Source, to time.Time) ([]forge.Issue, error) {
	closed, err := src.ListIssues(ctx, forge.ListFilter{Since: to.AddDate(0, 0, -RecentDays)})
	if err != nil {
		return nil, fmt.Errorf("list the issues closed in the last %d days: %w", RecentDays, err)
	}
	return closed, nil
}

// RetroInput is the retro's input from the digest of repository r (FR-3): rendered is the digest just
// rendered, closed the issues ClosedSince lists, overview the plan's Overview section and note why it is
// missing. serverURL links the runs and comments.
func RetroInput(r Repo, rendered string, closed []forge.Issue, overview, note, serverURL string) dispatch.RetroInput {
	in := dispatch.RetroInput{Repo: r.Name, Digest: rendered, Overview: overview, OverviewNote: note,
		Runs: retroRuns(r.Failures, r.Name, serverURL), Fixes: retroFixes(r.Fixes, r.Name, serverURL)}
	if r.CausesErr != nil {
		in.CausesNote = "The list of known causes could not be read, so every problem line is listed by its exact text: " + oneLine(r.CausesErr.Error())
	}
	for _, p := range r.Problems {
		links := make([]string, 0, len(p.Runs))
		for _, run := range p.Runs {
			links = append(links, run.Place.Link(serverURL, r.Name))
		}
		if p.State == ProblemUnknown {
			in.Problems = append(in.Problems, dispatch.RetroProblem{Text: p.Label(), Links: links})
			continue
		}
		in.Causes = append(in.Causes, dispatch.RetroCause{Name: p.Cause, State: p.StateText(), Texts: p.Texts, Links: links})
	}
	for _, is := range r.Open {
		in.Issues = append(in.Issues, dispatch.RetroIssue{Number: is.Number, Title: is.Title, Open: true})
	}
	for _, is := range closed {
		in.Issues = append(in.Issues, dispatch.RetroIssue{Number: is.Number, Title: is.Title})
	}
	return in
}

// retroRuns are the failed and deferred runs of repository repo as the retro's task takes them.
func retroRuns(failures []Failure, repo, serverURL string) []dispatch.RetroRun {
	var out []dispatch.RetroRun
	for _, f := range failures {
		out = append(out, dispatch.RetroRun{
			Ticket: f.Ticket, Agent: f.Run.Agent, Deferred: f.Run.Deferred, Cause: string(f.Run.Cause),
			FirstLine: f.FirstLine, Link: f.Run.Place.Link(serverURL, repo), Engine: f.Run.Engine,
		})
	}
	return out
}

// retroFixes are the `/ai fix` comments of repository repo as the retro's task takes them.
func retroFixes(comments []forge.Comment, repo, serverURL string) []dispatch.RetroFix {
	var out []dispatch.RetroFix
	for _, c := range comments {
		_, args, _ := dispatch.ParseCommand(c.Body)
		out = append(out, dispatch.RetroFix{
			Ticket: c.Number, Author: c.Author, Text: args,
			Link: stats.Place{Number: c.Number, Comment: c.ID}.Link(serverURL, repo),
		})
	}
	return out
}

// retroSource is the evidence of source name as the retro's task takes it, with each `PROBLEM:` line of
// each run (#840, FR-7).
func retroSource(name string, runs []Failure, fixes []forge.Comment, problems []Problem, serverURL string) dispatch.RetroSource {
	out := dispatch.RetroSource{Name: name, Runs: retroRuns(runs, name, serverURL), Fixes: retroFixes(fixes, name, serverURL)}
	for _, p := range problems {
		row := dispatch.RetroSourceProblem{Runs: len(p.Runs)}
		if p.State != ProblemUnknown {
			row.Cause, row.State = p.Cause, p.StateText()
		}
		for _, run := range p.Runs {
			for _, text := range run.Texts {
				row.Lines = append(row.Lines, dispatch.RetroLine{Text: text, Link: run.Place.Link(serverURL, name), Engine: run.Engine})
			}
		}
		out.Problems = append(out.Problems, row)
	}
	return out
}

// PlanFile is the plan whose Overview the retro reads, relative to the checkout.
const PlanFile = "docs/plans/harness-improvements.md"

// PlanOverview is the `## Overview` section of the plan's Markdown, without its heading, up to the next
// `## ` heading; ok is false when it has none (EC-11).
func PlanOverview(markdown string) (string, bool) {
	lines := strings.Split(markdown, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "## Overview" {
			continue
		}
		end := len(lines)
		for j := i + 1; j < len(lines); j++ {
			if strings.HasPrefix(lines[j], "## ") {
				end = j
				break
			}
		}
		return strings.TrimSpace(strings.Join(lines[i+1:end], "\n")), true
	}
	return "", false
}
