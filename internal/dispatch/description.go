package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"strings"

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
	// The records of opt-in suites are left out: the engine keeps them itself (keepRecords).
	s := clipped(descriptionPart, rankDescription, head, optin.StripRecords(nextactions.Strip(pr.Body)), noLimit, tail)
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

// rewritten is the description an agent's PR_DESCRIPTION: block gives pull request pull of ticket
// number: the new text, with the records of opt-in suites the current description holds and the new
// text lacks (keepRecords), the ticket's link and the block. Records in the agent's own text were
// broken before (neutralise), so they do not count.
func (s *Service) rewritten(ctx context.Context, pull, number int64, description string) (string, error) {
	current, err := s.readText(ctx, pull, 0)
	if err != nil {
		return "", err
	}
	// the "Before merging" block stays first until hold or release changes it (TD-3), below the statement
	// of unfinished work (#724, TD-8)
	body := nextactions.CarryGate(current, s.withNext(ctx, number, withCloses(keepRecords(current, description), number)))
	return nextactions.CarryUnfinished(current, body), nil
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
	body, err := s.rewritten(ctx, pr.Number, number, description)
	if err != nil {
		return err
	}
	if err := s.T.EditPullRequestBody(ctx, pr.Number, body); err != nil {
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
	if next != nil {
		fmt.Fprintf(&b, "\nThe ticket moves to **%s**.\n", next.Column)
	}
	return s.finishRun(ctx, number, r.claim.ID, r.foldRun(report, b.String(), "", fmt.Sprintf("\n%s\n\n%s", r.reportClosing(), r.tag)))
}
