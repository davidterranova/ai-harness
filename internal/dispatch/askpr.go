package dispatch

import (
	"context"
	"fmt"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// pullAsk is what an `/ai ask` in the conversation of an open pull request knows of the change.
type pullAsk struct {
	PR forge.PullRequest
	// Ticket is the linked ticket, and Discussion its thread; both are empty when TicketNote says
	// why there is no ticket to show.
	Ticket     forge.Issue
	Discussion []forge.Comment
	TicketNote string
	// CodeReady is set when the PR's head branch is checked out; otherwise the answer rests on the
	// recorded text alone.
	CodeReady bool
}

// workspace is the checkout `/ai ask` fetches a pull request's branch into: the one set for it, or
// the state runner's. It is nil when the engine has none.
func (s *Service) workspace() Workspace {
	if s.Work != nil {
		return s.Work
	}
	if s.States != nil {
		return s.States.Work
	}
	return nil
}

// openPull returns the open pull request that the issue number stands for. A merged or closed one
// is not found: the port lists open pull requests only, so such a question is answered as on an
// issue.
func (s *Service) openPull(ctx context.Context, is forge.Issue) (forge.PullRequest, bool, error) {
	if !is.IsPull || !is.Open {
		return forge.PullRequest{}, false, nil
	}
	prs, err := s.T.ListPullRequests(ctx)
	if err != nil {
		return forge.PullRequest{}, false, fmt.Errorf("list pull requests: %w", err)
	}
	for _, pr := range prs {
		if pr.Number == is.Number {
			return pr, true, nil
		}
	}
	return forge.PullRequest{}, false, nil
}

// pullContext gathers what the assistant needs to see a pull request's change: its linked ticket
// and the head branch, checked out in the workspace. The caller discards the tree afterwards.
func (s *Service) pullContext(ctx context.Context, pr forge.PullRequest) pullAsk {
	pa := pullAsk{PR: pr}
	ticket, linked := LinkedIssue(pr)
	switch {
	case !linked:
		pa.TicketNote = "No ticket is linked to this pull request (its branch is not `ai/<n>-…` and its description has no `Closes #<n>`)."
	default:
		is, err := s.T.GetIssue(ctx, ticket)
		var comments []forge.Comment
		if err == nil {
			comments, err = s.T.ListComments(ctx, ticket)
		}
		if err != nil {
			s.Log.Warn("cannot read the ticket of a pull request", "issue", pr.Number, "ticket", ticket, "error", err)
			pa.TicketNote = fmt.Sprintf("The linked ticket #%d could not be read, so its text is not available.", ticket)
			break
		}
		pa.Ticket, pa.Discussion = is, comments
	}
	s.Log.Info("answering a question on a pull request", "issue", pr.Number, "branch", pr.Head, "ticket", ticket)

	work := s.workspace()
	if work == nil {
		s.Log.Warn("no workspace to check out the branch of a pull request", "issue", pr.Number, "branch", pr.Head)
		return pa
	}
	existed, err := work.PrepareBranch(ctx, pr.Head, pr.Base)
	switch {
	case err != nil:
		s.Log.Warn("cannot check out the branch of a pull request", "issue", pr.Number, "branch", pr.Head, "error", err)
	case !existed:
		s.Log.Warn("cannot fetch the branch of a pull request; the code is not the change", "issue", pr.Number, "branch", pr.Head)
	default:
		pa.CodeReady = true
	}
	return pa
}

// discardPull resets the tree after a pull request question, so a state agent run later in the job
// starts from a clean checkout.
func (s *Service) discardPull(ctx context.Context, number int64) {
	work := s.workspace()
	if work == nil {
		return
	}
	if err := work.Discard(ctx); err != nil {
		s.Log.Error("cannot reset the working tree after a question on a pull request", "issue", number, "error", err)
	}
}

// AskPullTask is the prompt the assistant receives for a question in a pull request's conversation:
// the change, its ticket and the conversation so far, then the question. Over the task limit, the
// discussions are cut first, then the pull request's description, then the linked ticket's body
// (A-1); the question is never cut.
func AskPullTask(repo string, pa pullAsk, comments []forge.Comment, cmd Command) task {
	t := task{fixed(instructionsPart, "", fmt.Sprintf("You are answering a question asked in the conversation of pull request #%d of the repository %s.\n\n", pa.PR.Number, repo))}
	return append(t.and(pullSections(pa)...),
		earlierComments(comments, cmd, "Earlier comments of the pull request conversation"),
		questionSection(cmd))
}

// pullSections are what every question on a pull request knows of the change: the pull request, how
// to see its code and the linked ticket with its discussion.
func pullSections(pa pullAsk) task {
	pr := pa.PR
	t := task{clipped(descriptionPart, rankDescription, fmt.Sprintf("## Pull request #%d: %s\n\nBranch `%s` into `%s`.\n\n", pr.Number, pr.Title, pr.Head, pr.Base),
		strings.TrimSpace(nextactions.Strip(pr.Body)), prBodyLimit, "\n")}
	if pa.CodeReady {
		t = append(t, fixed(instructionsPart, "", fmt.Sprintf("\n## The change\n\nThe branch `%s` is checked out in the current directory. See the change with `git diff origin/%s...HEAD` and its commits with `git log origin/%s..HEAD`.\n", pr.Head, pr.Base, pr.Base)))
	} else {
		t = append(t, fixed(instructionsPart, "", fmt.Sprintf("\n## The change\n\nThe code of the change is not available: the branch `%s` could not be fetched (it may be deleted, or come from a fork). The current directory holds the base branch `%s`, not the change: do not answer from it as if it were the change. Rely on the recorded text below, and say that you cannot see the code.\n", pr.Head, pr.Base)))
	}
	if pa.TicketNote != "" {
		return append(t, fixed(instructionsPart, "", fmt.Sprintf("\n## Linked ticket\n\n%s\n", pa.TicketNote)))
	}
	d := discussionSection(pa.Discussion)
	d.name = linkedDiscussionPart
	d.head = fmt.Sprintf("\n## Discussion of ticket #%d (the agents' reports and the answers to their questions)\n\n", pa.Ticket.Number)
	return append(t,
		clipped(linkedTicketBodyPart, rankTicketBody, fmt.Sprintf("\n## Linked ticket #%d: %s\n\n", pa.Ticket.Number, pa.Ticket.Title), nextactions.Strip(pa.Ticket.Body), ticketBodyLimit, "\n"),
		d)
}
