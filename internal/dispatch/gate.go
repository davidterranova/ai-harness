package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// While a CI handoff of a harness pull request is pending, the pull request is a draft and its
// description starts with the "Before merging" block (nextactions.BuildGate), #576. The engine sets
// both at three steps only (TD-1): hold, right after it adds a handoff to the pull request (deliver,
// handOver, `/ai resolve-conflicts`); release, right after `/ai apply-ci` or `/ai dismiss-ci` settles a
// handoff of it; and the end of an implementer round on it (endGate, #749), which runs release when the
// description has a block. The next-actions sync and the reconcile change neither. A failure of a step
// never fails the run or the command: it gives a line for its report or reply.
//
// Pending is one rule (TD-4): the handoffs of the harness's texts of the pull request that
// cihandoff.Current keeps (nextactions.CurrentPatches), a handoff too large to show included. So is lost
// (#749, TD-4): a handoff the block lists and no such text holds (lostEntries). It cannot be applied nor
// dismissed any more, so it leaves the block, and the log and the report or reply name it.

// pullTexts are the harness's texts of pull request pr, whose description is body as just read: that
// description, without the engine's blocks, and the comments, listed now.
func (s *Service) pullTexts(ctx context.Context, pr forge.PullRequest, body string) ([]cihandoff.Text, error) {
	comments, err := s.T.ListComments(ctx, pr.Number)
	if err != nil {
		return nil, fmt.Errorf("list comments of #%d: %w", pr.Number, err)
	}
	pr.Body = nextactions.Strip(body)
	return nextactions.BotTexts(pr, comments, s.Bot), nil
}

// pendingPatches are the pending handoffs of pull request pr, whose description is body as just read.
func (s *Service) pendingPatches(ctx context.Context, pr forge.PullRequest, body string) ([]nextactions.Patch, error) {
	texts, err := s.pullTexts(ctx, pr, body)
	if err != nil {
		return nil, err
	}
	return nextactions.CurrentPatches(texts), nil
}

// roundGate is what an implementer round knows of its pull request's handoffs and block, from before its
// first write to its end step.
type roundGate struct {
	// held are the handoffs the texts held before the round's first write, which may drop one that was
	// applied; err is set when they could not be read, so a lost handoff cannot be told from those.
	held []cihandoff.Handoff
	err  error
	// leftOut is set when the round's rewrite of the description left out a block with broken markers.
	leftOut bool
	// settled is set when the round delivered the unfinished work of the branch: its record, which only
	// the round's report settles, does not hold the draft.
	settled bool
}

// readGate reads the handoffs of pr before the round's first write to it.
func (s *Service) readGate(ctx context.Context, ticket int64, pr forge.PullRequest) *roundGate {
	g := &roundGate{}
	body, err := s.readText(ctx, pr.Number, 0)
	if err == nil {
		var texts []cihandoff.Text
		texts, err = s.pullTexts(ctx, pr, body)
		g.held = cihandoff.Read(texts)
	}
	if err != nil {
		s.Log.Warn("cannot read the CI handoffs of the pull request before the round writes to it", "issue", ticket, "pull", pr.Number, "error", err)
		g.err = err
	}
	return g
}

// lostEntries are the handoffs of listed, entries of a block, that hs does not hold, each once.
func lostEntries(listed []nextactions.GateEntry, hs []cihandoff.Handoff) []nextactions.GateEntry {
	var out []nextactions.GateEntry
	for _, e := range listed {
		same := func(o nextactions.GateEntry) bool {
			return o.Digest == e.Digest && (e.Digest != "" || slices.Equal(o.Files, e.Files))
		}
		if !slices.ContainsFunc(hs, func(h cihandoff.Handoff) bool { return holdsEntry(h, e) }) && !slices.ContainsFunc(out, same) {
			out = append(out, e)
		}
	}
	return out
}

// holdsEntry tells whether h is the handoff e lists: the one with its digest, or, when it is too large to
// show, one that hands over all its files, since the block lists only the files still current.
func holdsEntry(h cihandoff.Handoff, e nextactions.GateEntry) bool {
	if e.Digest != "" || h.Digest != "" {
		return h.Digest == e.Digest
	}
	return !slices.ContainsFunc(e.Files, func(f string) bool { return !slices.Contains(h.Files, f) })
}

// gateOutcome is what a step did to the block and the draft status of a pull request.
type gateOutcome struct {
	// pull is the pull request as the step read it.
	pull forge.PullRequest
	// written tells that the block is in line with pending, the handoffs that wait. It is false when the
	// step failed (note says why) or left the pull request alone.
	written bool
	pending []nextactions.Patch
	// ready tells that the pull request is no draft after the step.
	ready bool
	// lost are the handoffs the step took off the block because no text held them. unchecked is set
	// instead when some may be lost and the read that tells it had failed.
	lost      []nextactions.GateEntry
	unchecked bool
	// note says what failed, or why the pull request stays a draft with nothing pending.
	note string
}

// settledDraft tells whether o, the outcome of round's end step, says all there is to say of the draft
// status: the pull request is ready, or the release step ran and its note or the block says why it is not.
// After a rewrite that left a broken block out, the step does not try to mark it ready.
func (o gateOutcome) settledDraft(round *roundGate) bool {
	return o.ready || (o.written && !round.leftOut)
}

// lines are the outcome's lines for a report or a reply.
func (o gateOutcome) lines() []string {
	var out []string
	if len(o.lost) > 0 {
		out = append(out, fmt.Sprintf("The \"Before merging\" step of %s listed CI changes whose patch is in no text of the pull request any more: %s. They left the list, and nothing was applied. If one is still wanted, look for its patch in the edit history of the description.", o.pull.URL, lostNames(o.lost)))
	}
	if o.unchecked {
		out = append(out, fmt.Sprintf("CI changes left the \"Before merging\" step of %s, and the engine could not check whether their patch was lost: look in the edit history of the description.", o.pull.URL))
	}
	if o.note != "" {
		out = append(out, o.note)
	}
	return out
}

// lostNames names lost handoffs: by digest, or by files for one too large to show.
func lostNames(lost []nextactions.GateEntry) string {
	names := make([]string, len(lost))
	for i, e := range lost {
		files := "files not named"
		if len(e.Files) > 0 {
			files = quoteAll(e.Files)
		}
		names[i] = fmt.Sprintf("a handoff too large to show (%s)", files)
		if e.Digest != "" {
			names[i] = fmt.Sprintf("`%s` (%s)", e.Digest, files)
		}
	}
	return strings.Join(names, ", ")
}

// addNotes adds to notes the lines it does not hold yet, so two steps that fail alike say it once.
func addNotes(notes []string, lines ...string) []string {
	for _, l := range lines {
		if !slices.Contains(notes, l) {
			notes = append(notes, l)
		}
	}
	return notes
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
// those of the last read-back; gone are the handoffs that left the block and that the last read-back
// does not hold, even when a later read failed.
func (s *Service) writeGate(ctx context.Context, pr forge.PullRequest) (pending []nextactions.Patch, gone []nextactions.GateEntry, err error) {
	var (
		listed []nextactions.GateEntry
		held   []cihandoff.Handoff
	)
	wrote, err := s.writeChecked(ctx, pr.Number, 0, func(cur string) (string, error) {
		texts, err := s.pullTexts(ctx, pr, cur)
		if err != nil {
			return "", err
		}
		pending, held = nextactions.CurrentPatches(texts), cihandoff.Read(texts)
		listed = append(listed, nextactions.GateEntries(cur)...)
		out, err := nextactions.ApplyGate(cur, nextactions.BuildGate(pending))
		if err != nil {
			return "", fmt.Errorf("description of #%d: %w", pr.Number, err)
		}
		return out, nil
	})
	if wrote && !errors.Is(err, errOverwritten) {
		gone = lostEntries(listed, held)
	}
	return pending, gone, err
}

// gateStep is what the steps share: the pull request read fresh from its head, skipped when it is no
// longer open or not gated, then its block written. round is the round that runs the step, nil for a
// command.
func (s *Service) gateStep(ctx context.Context, ticket int64, pr forge.PullRequest, round *roundGate) gateOutcome {
	fresh, err := s.T.FindPullRequest(ctx, pr.Head)
	switch {
	case errors.Is(err, forge.ErrNotFound) || (err == nil && fresh.Number != pr.Number):
		return gateOutcome{pull: pr} // no longer open (EC-13)
	case err != nil:
		return s.gateFailed(ticket, pr, "cannot read the pull request for its draft status", err)
	}
	gated, err := s.gated(ctx, fresh)
	if err != nil {
		return s.gateFailed(ticket, pr, "cannot tell whether the pull request is a split ticket's parent", err)
	}
	if !gated {
		return gateOutcome{pull: fresh}
	}
	pending, gone, err := s.writeGate(ctx, fresh)
	o := gateOutcome{pull: fresh, written: true, pending: pending, ready: !fresh.Draft}
	if err != nil {
		o = s.gateFailed(ticket, pr, "cannot write the Before merging block", err)
	}
	switch {
	case round != nil && round.err != nil:
		o.unchecked = len(gone) > 0
	case round != nil:
		o.lost = lostEntries(gone, round.held)
	default:
		o.lost = gone
	}
	for _, e := range o.lost {
		what := []any{"digest", e.Digest}
		if e.Digest == "" {
			what = []any{"files", e.Files}
		}
		s.Log.Warn("took a lost CI handoff off the Before merging block: no text of the pull request holds it", append([]any{"issue", ticket, "pull", pr.Number}, what...)...)
	}
	return o
}

func (s *Service) gateFailed(ticket int64, pr forge.PullRequest, msg string, err error) gateOutcome {
	s.Log.Warn(msg, "issue", ticket, "pull", pr.Number, "error", err)
	return gateOutcome{pull: pr, note: fmt.Sprintf("The engine could not bring the \"Before merging\" step and the draft status of %s up to date (%s): check them by hand before merging.", pr.URL, oneLine(err.Error()))}
}

// holdPull is the hold step of a run that is no implementer round's delivery: `/ai resolve-conflicts` and
// a stopped run. It returns the text for the run's report, "" when there is nothing to say.
func (s *Service) holdPull(ctx context.Context, ticket int64, pr forge.PullRequest) string {
	return strings.Join(s.holdGate(ctx, ticket, pr, nil).lines(), " ")
}

// holdGate is the hold step (TD-5), right after the engine added a handoff to pr: the block, then the
// draft status while a handoff is pending.
func (s *Service) holdGate(ctx context.Context, ticket int64, pr forge.PullRequest, round *roundGate) gateOutcome {
	o := s.gateStep(ctx, ticket, pr, round)
	if !o.written || len(o.pending) == 0 || !o.ready {
		return o
	}
	if err := s.T.MarkPullRequestDraft(ctx, o.pull.Number); err != nil {
		s.Log.Warn("cannot make the pull request a draft while CI changes wait", "issue", ticket, "pull", o.pull.Number, "error", err)
		o.note = draftNote(o.pull, err, draftForCI)
		return o
	}
	s.Log.Info("made the pull request a draft while CI changes wait", "issue", ticket, "pull", o.pull.Number)
	o.ready = false
	return o
}

// endGate is the end step of an implementer round on the open pull request pr (#749, TD-3), right before
// its report. A description with a block goes through the release step, which changes nothing when the
// markers are broken. Without one, a person may have made the pull request a draft, so it is left alone,
// unless the round's own rewrite left a broken block out: a new block is then written for the pending
// handoffs, and the draft status stays, since the engine cannot tell what the broken block listed.
func (s *Service) endGate(ctx context.Context, ticket int64, pr forge.PullRequest, round *roundGate) gateOutcome {
	if !s.isBot(pr.Author) {
		return gateOutcome{pull: pr}
	}
	body, err := s.readText(ctx, pr.Number, 0)
	if err != nil {
		return s.gateFailed(ticket, pr, "cannot read the description for its Before merging block", err)
	}
	if _, ok := nextactions.CurrentGate(body); ok || nextactions.GateBroken(body) {
		return s.releaseGate(ctx, ticket, pr, round)
	}
	if !round.leftOut {
		return gateOutcome{pull: pr}
	}
	o := s.gateStep(ctx, ticket, pr, round)
	if o.written && len(o.pending) == 0 && !o.ready {
		s.Log.Warn("the pull request stays a draft: its Before merging block was broken", "issue", ticket, "pull", pr.Number)
		o.note = fmt.Sprintf("The \"Before merging\" step of %s had broken markers, so the new description leaves it out. No CI change waits, but the pull request stays a draft: check it by hand, and mark it ready if nothing else holds it.", pr.URL)
	}
	return o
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
	if pr, err = s.withPendingGate(ctx, ticket, pr); err != nil {
		return forge.PullRequest{}, "", err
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

// withPendingGate is pr, a pull request about to open, as a draft with the "Before merging" block when its
// description holds a pending handoff and its head is not the ticket's parent branch; else pr as it is.
func (s *Service) withPendingGate(ctx context.Context, ticket int64, pr forge.PullRequest) (forge.PullRequest, error) {
	// A new pull request has no comments: its pending handoffs are those of its description (TD-4).
	pending := nextactions.CurrentPatches(nextactions.BotTexts(forge.PullRequest{Body: nextactions.Strip(pr.Body), Author: s.Bot}, nil, s.Bot))
	if len(pending) == 0 {
		return pr, nil
	}
	parent, err := s.isParentHead(ctx, ticket, pr.Head)
	if err != nil || parent {
		return pr, err
	}
	body, err := nextactions.ApplyGate(pr.Body, nextactions.BuildGate(pending))
	if err != nil {
		return pr, fmt.Errorf("description of the pull request from %s: %w", pr.Head, err)
	}
	pr.Body, pr.Draft = body, true
	return pr, nil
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

// releasePull is the release step of a command, right after it settled a handoff of pr.
func (s *Service) releasePull(ctx context.Context, ticket int64, pr forge.PullRequest) gateOutcome {
	return s.releaseGate(ctx, ticket, pr, nil)
}

// releaseGate is the release step (TD-5), after a command settled a handoff of pr or at the end of a round:
// the block, then the pull request marked ready once no handoff is pending, as the last read-back shows.
// It never makes a draft. A pull request that holds unfinished work, or for which that cannot be told,
// stays a draft (#724, TD-10), unless the round settled that work.
func (s *Service) releaseGate(ctx context.Context, ticket int64, pr forge.PullRequest, round *roundGate) gateOutcome {
	o := s.gateStep(ctx, ticket, pr, round)
	if !o.written || len(o.pending) > 0 || o.ready {
		return o
	}
	fresh := o.pull
	if round == nil || !round.settled {
		switch on, kept, err := s.holdsUnfinished(ctx, fresh); {
		case err != nil:
			s.Log.Warn("cannot tell whether the pull request holds unfinished work: it stays a draft", "issue", ticket, "pull", fresh.Number, "error", err)
			o.note = fmt.Sprintf("No CI change waits on %s any more, but it stays a draft: the engine could not tell whether it holds unfinished work (%s). If it holds none, mark it ready by hand.", fresh.URL, oneLine(err.Error()))
			return o
		case kept:
			s.Log.Info("the pull request stays a draft: it holds unfinished work", "issue", on, "pull", fresh.Number)
			o.note = fmt.Sprintf("No CI change waits on %s any more, but it stays a draft: it holds unfinished work. Comment `/ai retry` on #%d to continue from it.", fresh.URL, on)
			return o
		}
	}
	if err := s.T.MarkPullRequestReady(ctx, fresh.Number); err != nil {
		s.Log.Warn("cannot mark the pull request ready once no CI change waits", "issue", ticket, "pull", fresh.Number, "error", err)
		o.note = fmt.Sprintf("No CI change waits on %s any more, but it could not be marked ready (%s): mark it ready by hand.", fresh.URL, oneLine(err.Error()))
		return o
	}
	s.Log.Info("marked the pull request ready: no CI change waits", "issue", ticket, "pull", fresh.Number)
	o.ready = true
	return o
}
