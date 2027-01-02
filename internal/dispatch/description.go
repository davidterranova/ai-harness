package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
)

// descriptionLine starts the block of an implementer's report that rewrites the description of
// its pull request: the rest of the report, after the line, is the new description.
var descriptionLine = regexp.MustCompile(`(?m)^PR_DESCRIPTION:[ \t]*`)

// splitDescription takes the PR_DESCRIPTION: block off the end of a report. It returns the report
// without the block, and the new description, empty when the report has no block or an empty one.
func splitDescription(report string) (rest, description string) {
	loc := descriptionLine.FindStringIndex(report)
	if loc == nil {
		return report, ""
	}
	return strings.TrimSpace(report[:loc[0]]), unwrapFence(report[loc[1]:])
}

// descriptionTask is the part of a later round's prompt that shows the description of the pull
// request and says how to rewrite it: an agent can change files, but not the pull request. The
// description is cut at rankDescription (A-1); what to do with it never is.
func descriptionTask(pr forge.PullRequest) section {
	n, _ := LinkedIssue(pr)
	head := fmt.Sprintf(`
## Description of pull request #%d

The pull request already exists, so your report goes into the commit message and the ticket, not into its description. Its description is now:

`, pr.Number)
	tail := fmt.Sprintf(`

When the review or the ticket asks you to change this description (a missing section, a wrong summary), end your report with a line `+"`PR_DESCRIPTION:`"+` followed by the whole new description, in Markdown, after everything else. The engine replaces the description with it; keep the line `+"`Closes #%d`"+`. A change to the description alone is a complete round: you need not change a file for it. Without that line, the description stays as it is.
`, n)
	body := nextactions.Strip(pr.Body)
	if cihandoff.HasMarker(body) {
		tail += fmt.Sprintf("\nLeave any section \"%s\" out of the new description: the engine keeps each one that still waits itself.\n", strings.TrimPrefix(cihandoff.SectionTitle, "### "))
	}
	// The records of opt-in suites are left out: the engine keeps them itself (keepRecords).
	s := clipped(descriptionPart, rankDescription, head, optin.StripRecords(body), noLimit, tail)
	s.wrap = quoteBlock
	return s
}

// quoteBlock fences text so that Markdown in it is shown, not rendered into the prompt's structure.
func quoteBlock(text string) string {
	fence := codeFence(text)
	return fence + "markdown\n" + strings.TrimSpace(text) + "\n" + fence
}

// withCloses makes sure a new description still links the ticket first, so the engine finds the
// pull request again (LinkedIssue) and merging it closes the ticket.
func withCloses(description string, number int64) string {
	if m := closesIssue.FindStringSubmatch(description); m != nil && m[1] == fmt.Sprint(number) {
		return description
	}
	return fmt.Sprintf("Closes #%d\n\n%s", number, description)
}

// rewrite replaces the description of pull request pr of ticket number by the one an agent's
// PR_DESCRIPTION: block gives. It notes in round when that left out a "Before merging" block with broken
// markers. On an error the current description stays whole (#749, TD-5).
func (s *Service) rewrite(ctx context.Context, pr forge.PullRequest, number int64, description string, round *roundGate) error {
	current, err := s.readText(ctx, pr.Number, 0)
	if err != nil {
		return err
	}
	body, err := s.rewritten(ctx, pr, number, current, description)
	if err != nil {
		return err
	}
	if err := s.T.EditPullRequestBody(ctx, pr.Number, body); err != nil {
		return fmt.Errorf("rewrite the description of %s: %w", pr.URL, err)
	}
	round.leftOut = nextactions.GateBroken(current)
	return nil
}

// rewritten is the description that replaces current, the one of pull request pr of ticket number: the
// agent's text with the ticket's link and the pending CI handoffs of current (keepHandoffs), the records
// of opt-in suites current holds and the new text lacks (keepRecords), and the blocks. Records in the
// agent's own text were broken before (neutralise), so they do not count.
func (s *Service) rewritten(ctx context.Context, pr forge.PullRequest, number int64, current, description string) (string, error) {
	kept, err := s.keepHandoffs(ctx, pr, number, current, description)
	if err != nil {
		return "", err
	}
	// the "Before merging" block stays first until the end of the round brings it up to date (#749, TD-3),
	// below the statement of unfinished work (#724, TD-8)
	body := nextactions.CarryGate(current, s.withNext(ctx, number, keepRecords(current, kept)))
	return nextactions.CarryUnfinished(current, body), nil
}

// keepHandoffs is text, an agent's, as the start of the description that replaces current, the one of pull
// request pr of ticket number: with the ticket's link, then the section of each pending CI handoff of
// current, copied byte for byte in its order (#749, TD-1). The text itself can hold no handoff and no
// "Before merging" block (TD-2): an exact copy of a kept section goes, and the markers left are broken, with
// the openers of patch blocks, so that an inexact copy does not run into the kept sections after it.
func (s *Service) keepHandoffs(ctx context.Context, pr forge.PullRequest, number int64, current, text string) (string, error) {
	texts, err := s.pullTexts(ctx, pr, current)
	if err != nil {
		return "", err
	}
	var sections []string
	for _, h := range cihandoff.Current(cihandoff.Read(texts)) {
		if h.Text.CommentID == 0 {
			section := cihandoff.Section(h)
			sections = append(sections, section)
			text = strings.ReplaceAll(text, section, "") // the agent may have copied it from its task
		}
	}
	slices.Reverse(sections) // Current gives the newest first
	text = nextactions.BreakGateMarkers(cihandoff.BreakMarkers(text))
	return strings.Join(append([]string{withCloses(strings.TrimSpace(text), number)}, sections...), "\n\n"), nil
}

// notRewritten is the line of a round's report that says pr kept its description, though the round
// delivered the rest (#749, TD-5).
func (s *Service) notRewritten(ticket int64, pr forge.PullRequest, err error) string {
	s.Log.Warn("cannot rewrite the description of the pull request", "issue", ticket, "pull", pr.Number, "error", err)
	return fmt.Sprintf("The description of %s was not changed, though the agent gave a new one (%s). Comment `/ai fix` to ask for it again, shorter if it was too long.", pr.URL, neutralise(oneLine(err.Error())))
}

// keepRecords puts into a new description the record lines of the current one, outside its block and
// its cost section, whose suite the new one has no record for, above its block (FR-15 of #510).
func keepRecords(current, description string) string {
	for _, line := range optin.MissingRecords(nextactions.Strip(current), description) {
		description = nextactions.InsertAbove(description, line)
	}
	return description
}

// describe ends a round whose only change is the description of the pull request: it rewrites the
// description and moves the ticket on, as a delivered round does, with no commit to push.
func (r *stateRun) describe(ctx context.Context, pr forge.PullRequest, report, description string) error {
	s, number := r.s, r.is.Number
	round := s.readGate(ctx, number, pr)
	if err := s.rewrite(ctx, pr, number, description, round); err != nil {
		return err
	}
	next := r.nextState()
	if next != nil {
		if err := s.setStatus(ctx, number, next.Label); err != nil {
			return err
		}
	}
	s.setAgentLabel(ctx, number, "")
	_, summary, _ := reportParts(report)
	var b strings.Builder
	fmt.Fprintf(&b, "✏️ **The `%s` agent rewrote the description of %s**; no file changed.\n", r.agent.Name, pr.URL)
	if summary != "" {
		fmt.Fprintf(&b, "\n%s\n", summary)
	}
	notes := s.endGate(ctx, number, pr, round).lines()
	if note := r.nameUnstable(ctx, pr); note != "" {
		notes = append(notes, note)
	}
	for _, n := range notes {
		fmt.Fprintf(&b, "\n> ⚠️ %s\n", n)
	}
	if next != nil {
		fmt.Fprintf(&b, "\nThe ticket moves to **%s**.\n", next.Column)
	}
	return r.finish(ctx, r.foldRun(report, b.String(), "", fmt.Sprintf("\n%s\n\n%s", r.reportClosing(), r.tag)))
}
