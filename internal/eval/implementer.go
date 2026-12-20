package eval

import (
	"context"
	"fmt"
	"slices"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
)

// Implementer scores a replayed implementer run (#402): by whether the project checks pass on the
// candidate's change (FR-3), and by how the files it changed overlap with those the merged pull request
// changed, as recall and precision (FR-4, O-12).
type Implementer struct{}

func (Implementer) Agent() string { return AgentImplementer }

// Originals reads the ticket's first implementer run and its merged pull request. Only round 1 replays
// (A-2): the set refuses other rounds. A ticket without a run or a merged pull request is skipped with
// the reason.
func (Implementer) Originals(ctx context.Context, src Source, t Ticket) ([]Original, map[string]int, error) {
	h, err := src.WorkHistory(ctx, t.ID, AgentImplementer)
	if err != nil {
		return nil, nil, err
	}
	designed := dispatch.HasDesign(h.Ticket.Body)
	var out []Original
	for _, run := range t.Runs {
		if run.Agent != AgentImplementer {
			continue
		}
		o := Original{Ticket: t.ID, Round: run.Round, Designed: t.Designed, HasDesign: designed, Size: t.Size,
			Spec: dispatch.ReplaySpec{Ticket: t.ID, Agent: AgentImplementer, Round: run.Round}}
		switch {
		case run.Round != 1:
			o.Skip = fmt.Sprintf("only the first implementer run replays, not round %d", run.Round)
		case h.Run == nil:
			o.Skip = "no implementer run"
		case h.Pull == nil:
			readCost(&o, h.Runs, AgentImplementer, h.Run.CreatedAt)
			o.Skip = "no merged pull request"
		default:
			readCost(&o, h.Runs, AgentImplementer, h.Run.CreatedAt)
			o.Checkout = CheckoutSpec{Pull: h.Pull.Number, Base: h.Pull.Base, Started: o.Cutoff, FromStart: true}
		}
		out = append(out, o)
	}
	return out, map[string]int{}, nil
}

// Score runs the project checks on the candidate's change, the unchanged tree included (EC-3), and
// compares the files it changed with those the merged pull request's branch changed from the same start
// commit. A failed run keeps the merged pull request's files as its denominator, matches nothing and
// runs no check. The files are read before the checks, which may write build output.
func (Implementer) Score(ctx context.Context, o Original, a Attempt) Score {
	repo := a.Scratch.Repo
	merged, err := repo.BranchFiles(ctx, a.Scratch.Commit, fmt.Sprintf("refs/pull/%d/head", o.Checkout.Pull))
	if err != nil {
		return Score{Checks: &CheckOutcome{Error: fmt.Sprintf("files of pull request #%d: %v", o.Checkout.Pull, err)}}
	}
	s := Score{Den: len(merged), Files: &FileOverlap{Merged: len(merged)}, Checks: &CheckOutcome{}}
	if a.Err != nil {
		return s
	}
	cand, err := repo.Changed(ctx)
	if err != nil {
		s.Checks.Error = fmt.Sprintf("files the candidate changed: %v", err)
		return s
	}
	s.Files.Candidate = len(cand)
	for _, f := range cand {
		if slices.Contains(merged, f) {
			s.Files.Shared++
		}
	}
	s.Num = s.Files.Shared
	if a.Checks == nil {
		return s
	}
	failed, _, err := a.Checks(ctx)
	if err != nil {
		s.Checks.Error = err.Error()
		return s
	}
	s.Checks.Ran, s.Checks.Passed, s.Checks.Failed = true, failed == "", failed
	return s
}
