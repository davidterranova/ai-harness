package dispatch

import (
	"context"
	"errors"
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// While a CI handoff of a harness pull request is pending, the pull request is a draft and its
// description starts with the "Before merging" block (nextactions.BuildGate), #576. The engine sets
// both at two steps only (TD-1): hold, right after it adds a handoff to the pull request (deliver,
// handOver, `/ai resolve-conflicts`), and release, right after `/ai apply-ci` or `/ai dismiss-ci`
// marks a handoff of it applied or dismissed. The next-actions sync and the reconcile change neither. A failure of either step never
// fails the run or the command: it gives a line for its report or reply.
//
// Pending is one rule (TD-4): the handoffs of the harness's texts of the pull request that
// cihandoff.Current keeps (nextactions.CurrentPatches), a handoff too large to show included.

// pendingPatches are the pending handoffs of pull request pr, whose description is body as just
// read: its description and the harness's comments, listed now.
func (s *Service) pendingPatches(ctx context.Context, pr forge.PullRequest, body string) ([]nextactions.Patch, error) {
	comments, err := s.T.ListComments(ctx, pr.Number)
	if err != nil {
		return nil, fmt.Errorf("list comments of #%d: %w", pr.Number, err)
	}
	pr.Body = nextactions.Strip(body)
	return nextactions.CurrentPatches(nextactions.BotTexts(pr, comments, s.Bot)), nil
}

// gated tells whether pr gets the block and a draft status from the engine (TD-4): it is open, the
// harness opened it, it links a ticket, and its head is not that ticket's recorded parent branch.
func (s *Service) gated(ctx context.Context, pr forge.PullRequest) (bool, error) {
	if !pr.Open || !s.isBot(pr.Author) {
		return false, nil
	}
	n, ok := LinkedIssue(pr)
	if !ok {
		return false, nil
	}
	parent, err := s.isParentHead(ctx, n, pr.Head)
	return !parent && err == nil, err
}

// isParentHead tells whether branch is the parent branch the harness recorded on ticket n.
func (s *Service) isParentHead(ctx context.Context, n int64, branch string) (bool, error) {
	comments, err := s.T.ListComments(ctx, n)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", n, err)
	}
	recorded, ok := recordedBranch(comments, s.Bot, n)
	return ok && recorded == branch, nil
}

// writeGate brings the block of pr's description in line with its pending handoffs, computed again
// from each read (writeChecked), so a concurrent write is corrected from fresh texts. pending are
// those of the last read-back.
func (s *Service) writeGate(ctx context.Context, pr forge.PullRequest) (pending []nextactions.Patch, err error) {
	_, err = s.writeChecked(ctx, pr.Number, 0, func(cur string) (string, error) {
		p, err := s.pendingPatches(ctx, pr, cur)
		if err != nil {
			return "", err
		}
		pending = p
		out, err := nextactions.ApplyGate(cur, nextactions.BuildGate(p))
		if err != nil {
			return "", fmt.Errorf("description of #%d: %w", pr.Number, err)
		}
		return out, nil
	})
	return pending, err
}

// gateStep is what hold and release share: the pull request read fresh from its head, skipped when
// it is no longer open or not gated, then its block written. ok is false when the step stops there;
// note then says why when it failed.
func (s *Service) gateStep(ctx context.Context, ticket int64, pr forge.PullRequest) (fresh forge.PullRequest, pending []nextactions.Patch, ok bool, note string) {
	fresh, err := s.T.FindPullRequest(ctx, pr.Head)
	switch {
	case errors.Is(err, forge.ErrNotFound) || (err == nil && fresh.Number != pr.Number):
		return fresh, nil, false, "" // no longer open (EC-13)
	case err != nil:
		return s.gateFailed(ticket, pr, "cannot read the pull request for its draft status", err)
	}
	gated, err := s.gated(ctx, fresh)
	if err != nil {
		return s.gateFailed(ticket, pr, "cannot tell whether the pull request is a split ticket's parent", err)
	}
	if !gated {
		return fresh, nil, false, ""
	}
	if pending, err = s.writeGate(ctx, fresh); err != nil {
		return s.gateFailed(ticket, pr, "cannot write the Before merging block", err)
	}
	return fresh, pending, true, ""
}

func (s *Service) gateFailed(ticket int64, pr forge.PullRequest, msg string, err error) (forge.PullRequest, []nextactions.Patch, bool, string) {
	s.Log.Warn(msg, "issue", ticket, "pull", pr.Number, "error", err)
	return pr, nil, false, fmt.Sprintf("The engine could not bring the \"Before merging\" step and the draft status of %s up to date (%s): check them by hand before merging.", pr.URL, oneLine(err.Error()))
}

// holdPull is the hold step (TD-5), right after the engine added a handoff to pr: the block, then
// the draft status while a handoff is pending. It returns a line for the run's report when a step
// failed, "" otherwise.
func (s *Service) holdPull(ctx context.Context, ticket int64, pr forge.PullRequest) string {
	fresh, pending, ok, note := s.gateStep(ctx, ticket, pr)
	if !ok || len(pending) == 0 || fresh.Draft {
		return note
	}
	if err := s.T.MarkPullRequestDraft(ctx, fresh.Number); err != nil {
		s.Log.Warn("cannot make the pull request a draft while CI changes wait", "issue", ticket, "pull", fresh.Number, "error", err)
		return draftNote(fresh, err, draftForCI)
	}
	s.Log.Info("made the pull request a draft while CI changes wait", "issue", ticket, "pull", fresh.Number)
	return ""
}

// createPull opens a harness pull request of ticket. When its description holds a pending handoff
// and its head is not the ticket's parent branch, it opens as a draft with the block first, so hold
// has nothing left to do (TD-5). With pr.Draft set, it holds unfinished work (#724) and opens as a draft
// whatever its handoffs. A platform without drafts gets it opened once more, ready, with the same body
// (TD-7); note then says so for the run's report.
func (s *Service) createPull(ctx context.Context, ticket int64, pr forge.PullRequest) (opened forge.PullRequest, note string, err error) {
	why := draftForCI
	if pr.Draft {
		why = draftForUnfinished
	}
	// A new pull request has no comments: its pending handoffs are those of its description (TD-4).
	pending := nextactions.CurrentPatches(nextactions.BotTexts(forge.PullRequest{Body: nextactions.Strip(pr.Body), Author: s.Bot}, nil, s.Bot))
	if len(pending) > 0 {
		parent, err := s.isParentHead(ctx, ticket, pr.Head)
		if err != nil {
			return forge.PullRequest{}, "", err
		}
		if !parent {
			body, err := nextactions.ApplyGate(pr.Body, nextactions.BuildGate(pending))
			if err != nil {
				return forge.PullRequest{}, "", fmt.Errorf("description of the pull request from %s: %w", pr.Head, err)
			}
			pr.Body, pr.Draft = body, true
		}
	}
	opened, err = s.T.CreatePullRequest(ctx, pr)
	if !pr.Draft || !errors.Is(err, forge.ErrUnsupported) {
		if err == nil && pr.Draft {
			s.Log.Info("opened the pull request as a draft: "+why, "issue", ticket, "pull", opened.Number)
		}
		return opened, "", err
	}
	s.Log.Warn("the platform has no drafts: the pull request opens ready", "issue", ticket, "branch", pr.Head, "error", err)
	pr.Draft = false
	opened, retry := s.T.CreatePullRequest(ctx, pr)
	if retry != nil {
		return forge.PullRequest{}, "", retry
	}
	return opened, draftNote(opened, err, why), nil
}

// Why the engine makes a pull request a draft.
const (
	draftForCI         = "CI changes wait"
	draftForUnfinished = "it holds unfinished work"
)

// draftNote says that pr could not be made a draft, and for why (draftForCI, draftForUnfinished) not to
// merge it.
func draftNote(pr forge.PullRequest, err error, why string) string {
	warning := "it waits for CI changes, so do not merge it before each one is applied or dismissed."
	if why == draftForUnfinished {
		warning = "it holds unfinished work, so do not merge it."
	}
	return fmt.Sprintf("%s could not be made a draft (%s): %s", pr.URL, oneLine(err.Error()), warning)
}

// releasePull is the release step (TD-5), right after a command settled a handoff of pr: the block,
// then the pull request marked ready once no handoff is pending, as the last read-back shows. It
// never makes a draft. A pull request that holds unfinished work, or for which that cannot be told, stays
// a draft (#724, TD-10). It returns a line for the command's reply when a step failed or the pull request
// stays a draft for that reason, "" otherwise.
func (s *Service) releasePull(ctx context.Context, ticket int64, pr forge.PullRequest) string {
	fresh, pending, ok, note := s.gateStep(ctx, ticket, pr)
	if !ok || len(pending) > 0 || !fresh.Draft {
		return note
	}
	switch on, kept, err := s.holdsUnfinished(ctx, fresh); {
	case err != nil:
		s.Log.Warn("cannot tell whether the pull request holds unfinished work: it stays a draft", "issue", ticket, "pull", fresh.Number, "error", err)
		return fmt.Sprintf("No CI change waits on %s any more, but it stays a draft: the engine could not tell whether it holds unfinished work (%s). If it holds none, mark it ready by hand.", fresh.URL, oneLine(err.Error()))
	case kept:
		s.Log.Info("the pull request stays a draft: it holds unfinished work", "issue", on, "pull", fresh.Number)
		return fmt.Sprintf("No CI change waits on %s any more, but it stays a draft: it holds unfinished work. Comment `/ai retry` on #%d to continue from it.", fresh.URL, on)
	}
	if err := s.T.MarkPullRequestReady(ctx, fresh.Number); err != nil {
		s.Log.Warn("cannot mark the pull request ready once no CI change waits", "issue", ticket, "pull", fresh.Number, "error", err)
		return fmt.Sprintf("No CI change waits on %s any more, but it could not be marked ready (%s): mark it ready by hand.", fresh.URL, oneLine(err.Error()))
	}
	s.Log.Info("marked the pull request ready: no CI change waits", "issue", ticket, "pull", fresh.Number)
	return ""
}
