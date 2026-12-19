package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// descriptionLine starts the block of an implementer's report that rewrites the description of
// its pull request: the rest of the report, after the line, is the new description.
var descriptionLine = regexp.MustCompile(`(?m)^PR_DESCRIPTION:[ \t]*`)

// descriptionLimit is how much of the current description the implementer's task shows.
const descriptionLimit = 32000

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
	s := clipped(descriptionPart, rankDescription, head, nextactions.Strip(pr.Body), descriptionLimit, tail)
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

// describe ends a round whose only change is the description of the pull request: it rewrites the
// description and moves the ticket on, as a delivered round does, with no commit to push.
func (r *stateRun) describe(ctx context.Context, pr forge.PullRequest, report, description string) error {
	s, number := r.s, r.is.Number
	if err := s.T.EditPullRequestBody(ctx, pr.Number, s.withNext(ctx, number, withCloses(description, number))); err != nil {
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
	fmt.Fprintf(&b, "\n%s\n\n%s", r.reportClosing(), r.tag)
	return s.finishRun(ctx, number, r.claim.ID, b.String())
}
