package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// A later review round builds on the previous review: the latest review the engine posted on the pull
// request, when it requested changes for the ticket (A-2, A-13). The engine settles before the run
// whether the round reviews only what changed since the commit that review looked at (incremental),
// or the whole change (full), and why (TD-1).

// aiReviewHeading starts the heading of every review the engine posts, approval or changes.
const aiReviewHeading = "🤖 **AI review:"

// The modes of a review round, as the log shows them (FR-20).
const (
	modeIncremental = "incremental"
	modeFull        = "full"
)

// The reasons a round reviews the whole change (FR-8).
const (
	reasonNoPrevious  = "no previous review"
	reasonNoCommit    = "no recorded commit"
	reasonNotAncestor = "not an ancestor of HEAD"
	reasonMissing     = "missing from the checkout"
)

// priorReview is the previous review of a later round, as the engine read it from the pull request.
type priorReview struct {
	ID    int64
	URL   string
	Round int
	// Head is the commit the review looked at, "" when its marker records none or an invalid one.
	Head string
	// Blocking are its blocking findings, about the pull request and about the code (splitBlocking).
	Blocking []finding
	// Text is its findings text: between the heading and the engine's marker.
	Text string
	// Requirements is its Requirements section as posted, "" when it has none the engine can read.
	Requirements string
}

// reviewRound is what a review task says about the round: its number and cap, and in a later round the
// previous review, the mode, the reason of a fallback and the commit checked out.
type reviewRound struct {
	Round, Cap   int
	Prev         *priorReview
	Mode, Reason string
	Head         string
}

// previousReview reads the previous review of the ticket's pull request: the latest review whose author
// is the bot and whose body starts with the engine's heading. A review request Gitea lists as an
// empty bot review, and a person's review, are skipped (EC-5, EC-19). It reports false when that
// review is an approval or when there is none (EC-8). A platform error fails the run (A-8).
func (s *Service) previousReview(ctx context.Context, pr forge.PullRequest, ticket int64) (priorReview, bool, error) {
	reviews, err := s.T.ListReviews(ctx, pr.Number)
	if err != nil {
		return priorReview{}, false, fmt.Errorf("list reviews of #%d: %w", pr.Number, err)
	}
	for i := len(reviews) - 1; i >= 0; i-- {
		rv := reviews[i]
		body := strings.TrimSpace(rv.Body)
		if rv.Author != s.Bot || !strings.HasPrefix(body, aiReviewHeading) {
			continue
		}
		return readPriorReview(rv, body, ticket)
	}
	return priorReview{}, false, nil
}

// readPriorReview reads a review of the engine. Only the body's last review marker counts: the engine
// appends it after the reviewer's text, which may carry a copied one (NFR-3).
func readPriorReview(rv forge.Review, body string, ticket int64) (priorReview, bool, error) {
	p := priorReview{ID: rv.ID, URL: rv.URL}
	text := body
	marked := false
	if all := reviewMarker.FindAllStringSubmatchIndex(body, -1); len(all) > 0 {
		loc := all[len(all)-1]
		text = body[:loc[0]]
		if body[loc[2]:loc[3]] == strconv.FormatInt(ticket, 10) {
			marked = true
			p.Round, _ = strconv.Atoi(body[loc[6]:loc[7]])
			if loc[8] >= 0 {
				p.Head = reviewedCommit(body[loc[8]:loc[9]])
			}
		}
	}
	if !marked {
		m := headingRound.FindStringSubmatch(body)
		if m == nil {
			return priorReview{}, false, nil // an approval
		}
		p.Round, _ = strconv.Atoi(m[1])
	}
	_, text = unfoldReport(text)                          // #602: a folded review reads as the same review in the old layout
	if _, findings, ok := strings.Cut(text, "\n\n"); ok { // the first paragraph is the engine's heading
		text = findings
	} else {
		text = ""
	}
	p.Text = strings.TrimSpace(text)
	// The findings splitBlocking reads, about the pull request and about the code, in the review's order.
	for _, f := range parseFindings(p.Text) {
		if f.Blocking {
			p.Blocking = append(p.Blocking, f)
		}
	}
	p.Requirements, _ = requirementsSection(p.Text)
	return p, true, nil
}

// requirementsSection is the Requirements section of a review: the lines after the line
// `**Requirements**`, up to the next line that starts with `**`. It reports false when the review has
// none, or an empty one (EC-20).
func requirementsSection(text string) (string, bool) {
	var lines []string
	in := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if !in {
			in = trimmed == "**Requirements**" || trimmed == "**Requirements:**"
			continue
		}
		if strings.HasPrefix(trimmed, "**") {
			break
		}
		lines = append(lines, line)
	}
	section := strings.TrimSpace(strings.Join(lines, "\n"))
	return section, section != ""
}

// roundMode decides whether the round reviews what changed since the previous review's commit
// (incremental) or the whole change (full), and why. A check that fails never fails the run: it falls
// back to a full review (NFR-4).
func (s *Service) roundMode(ctx context.Context, ticket int64, pr forge.PullRequest, prev *priorReview, head string) (mode, reason string) {
	switch {
	case prev == nil:
		return modeFull, reasonNoPrevious
	case prev.Head == "":
		return modeFull, reasonNoCommit
	case prev.Head == strings.ToLower(head):
		return modeIncremental, ""
	}
	a, err := s.States.Work.Ancestry(ctx, pr.Head, pr.Base, prev.Head)
	switch {
	case err != nil:
		s.Log.Warn("cannot check the previous review's commit; the round reviews the whole change", "issue", ticket, "previous_review", prev.ID, "error", err)
		return modeFull, reasonMissing
	case a == gitops.Ancestor:
		return modeIncremental, ""
	case a == gitops.NotAncestor:
		return modeFull, reasonNotAncestor
	}
	return modeFull, reasonMissing
}

// changeInstructions is the part of the instructions that says where to see the change: the whole
// change in a first or a fallback round (FR-8, FR-9), and what changed since the previous review in an
// incremental one (FR-7).
func changeInstructions(pr forge.PullRequest, rr reviewRound) string {
	whole := fmt.Sprintf("see the change with `git diff origin/%s...HEAD` and `git log origin/%s..HEAD`.", pr.Base, pr.Base)
	p := rr.Prev
	switch {
	case p == nil:
		return whole
	case rr.Mode != modeIncremental:
		return whole + fmt.Sprintf(" Review the whole change and check every requirement: the previous review's commit cannot be used (%s). Mark each of its blocking findings, under \"Previous review\" below.", rr.Reason)
	case p.Head == strings.ToLower(rr.Head):
		return fmt.Sprintf("no commit was added since the previous review (round %d, %s): `HEAD` is `%s`. Mark each of its blocking findings, under \"Previous review\" below, and check the pull request description. `git diff origin/%s...HEAD` is the whole change, for context only.",
			p.Round, p.URL, p.Head, pr.Base)
	}
	return fmt.Sprintf("the previous review (round %d, %s) looked at commit `%s`. See what changed since with `git log -p --cc %s..HEAD ^origin/%s`: the branch's own commits since that review and the conflict resolutions of its merges, without the commits of `%s`. `git diff origin/%s...HEAD` is the whole change, for context only. Mark each blocking finding of the previous review, under \"Previous review\" below.",
		p.Round, p.URL, p.Head, p.Head, pr.Base, pr.Base, pr.Base)
}

// previousReviewSection is the previous review in a review task: its blocking findings, or its findings
// text when the engine read none (EC-7), and its Requirements section as posted (FR-6), cut together
// to reviewBodyLimit (NFR-1). It carries none of the review's non-blocking findings (TD-2).
func previousReviewSection(p priorReview) section {
	head := fmt.Sprintf("\n## Previous review: round %d (%s)\n\n", p.Round, p.URL)
	var b strings.Builder
	if len(p.Blocking) == 0 {
		b.WriteString("The engine read no blocking finding in it. Its findings text follows; mark each blocking finding in it:\n\n")
		b.WriteString(p.Text + "\n")
	} else {
		b.WriteString("Its blocking findings, each to mark `resolved` or `open`:\n\n")
		for i, f := range p.Blocking {
			fmt.Fprintf(&b, "%d. %s", i+1, f.Subject)
			if f.Anchor != "" {
				fmt.Fprintf(&b, " (`%s`)", f.TaggedAnchor())
			}
			if len(f.IDs) > 0 {
				fmt.Fprintf(&b, "; cites %s", strings.Join(f.IDs, ", "))
			}
			b.WriteString("\n")
		}
	}
	tail := "\n\n"
	if p.Requirements != "" {
		fmt.Fprintf(&b, "\n**Requirements** as posted in round %d:\n\n%s", p.Round, p.Requirements)
	} else {
		tail = "\n\nThe previous review has no readable Requirements section: check every requirement.\n\n"
	}
	return clipped(previousReviewPart, rankPreviousReview, head, strings.TrimSpace(b.String()), reviewBodyLimit, tail)
}

// PreviousFinding is one line of a later round's **Previous findings** section: the reviewer's
// verdict on a blocking finding of round Round, which previousReviewSection listed. Anchor is as the
// task listed it, scope tag included (Finding.TaggedAnchor); "" when the line gives none.
type PreviousFinding struct {
	Round           int
	Subject, Anchor string
	Resolved        bool
}

// previousFindingLine reads "- round p: <subject> (`<anchor>`): resolved|open", the line form
// harness/prompts/reviewer.md asks for; the anchor is optional, as the task leaves out an empty one.
var previousFindingLine = regexp.MustCompile("(?i)^[-*]\\s+round\\s+(\\d+):\\s+(.+?)(?:\\s+\\(`([^`]*)`\\))?:\\s*(resolved|open)\\W*$")

// ParsePreviousFindings reads the list lines under the line **Previous findings** of a review, up to
// the next bold line. It returns the lines it read, and how many list lines of the section it could
// not read (EC-8).
func ParsePreviousFindings(text string) (lines []PreviousFinding, unparsed int) {
	in := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if !in {
			in = trimmed == "**Previous findings**" || trimmed == "**Previous findings:**"
			continue
		}
		if strings.HasPrefix(trimmed, "**") || strings.HasPrefix(trimmed, "#") {
			break
		}
		if !strings.HasPrefix(trimmed, "- ") && !strings.HasPrefix(trimmed, "* ") {
			continue
		}
		m := previousFindingLine.FindStringSubmatch(trimmed)
		if m == nil {
			unparsed++
			continue
		}
		round, _ := strconv.Atoi(m[1])
		lines = append(lines, PreviousFinding{Round: round, Subject: strings.TrimSpace(m[2]), Anchor: strings.TrimSpace(m[3]),
			Resolved: strings.EqualFold(m[4], "resolved")})
	}
	return lines, unparsed
}
