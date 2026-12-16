package dispatch

import (
	"context"
	"errors"
	"io"
	"log/slog"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// NextActions builds the "Next possible actions" block of the tickets of one repository, and writes
// it into their descriptions. The dispatcher and the stale-run sweep both use it.
type NextActions struct {
	Catalog workflow.Catalog
	// Plans tells whether an agent refines or designs tickets (agent.Config.Plans); nil means none.
	Plans func(agent string) bool
	// Bot is the harness account: the block is written into the descriptions of its pull requests
	// only. Empty means none is.
	Bot string
	// Log may be nil.
	Log *slog.Logger
}

func (n NextActions) log() *slog.Logger {
	if n.Log == nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return n.Log
}

// stateOf is the workflow and the state a ticket is in, from its labels: the first pinned workflow
// label that is in the catalog, and a status label of that workflow.
func stateOf(cat workflow.Catalog, is forge.Issue) (workflow.Workflow, workflow.State, bool) {
	for _, l := range is.Labels {
		name, version, ok := workflow.ParseLabel(l)
		if !ok || version == 0 {
			continue
		}
		w, ok := cat.Get(workflow.Ref{Name: name, Version: version})
		if !ok {
			return workflow.Workflow{}, workflow.State{}, false
		}
		for _, l2 := range is.Labels {
			if st, ok := w.StateByLabel(l2); ok {
				return w, st, true
			}
		}
	}
	return workflow.Workflow{}, workflow.State{}, false
}

// ticket is what the block of a ticket is built from, as the issue is. name is the ticket's number
// when a reply on a pull request has to name it, else 0. closed says the ticket is about to be
// closed. It returns false when the issue is not a ticket of a workflow in the catalog.
func (n NextActions) ticket(is forge.Issue, name int64, closed bool) (nextactions.Ticket, bool) {
	if is.IsPull {
		return nextactions.Ticket{}, false
	}
	w, state, ok := stateOf(n.Catalog, is)
	if !ok {
		return nextactions.Ticket{}, false
	}
	return nextactions.Ticket{
		Number: name, Workflow: w, State: state, Open: is.Open && !closed, Labels: is.Labels, Plans: n.Plans,
	}, true
}

// Block is the block for a ticket as it is in the issue (see ticket).
func (n NextActions) Block(is forge.Issue, name int64, closed bool) (string, bool) {
	t, ok := n.ticket(is, name, closed)
	if !ok {
		return "", false
	}
	return nextactions.Build(t), true
}

// Sync brings the block of a ticket's description, and of the descriptions of its pull requests, up
// to date. A problem is logged and never fails the caller: a later sync or the reconcile tries again.
func (n NextActions) Sync(ctx context.Context, t Forge, number int64) {
	var state string
	var read *nextactions.Ticket
	wrote, err := nextactions.Update(ctx, t, number, func(is forge.Issue) (string, bool) {
		if _, st, ok := stateOf(n.Catalog, is); ok {
			state = st.ID
		}
		if tk, ok := n.ticket(is, 0, false); ok && !is.HasLabel(labelIgnore) {
			read = &tk
		}
		return n.Block(is, 0, false)
	})
	switch {
	case errors.Is(err, nextactions.ErrMarkers):
		n.log().Warn("the description has unbalanced or repeated next-actions markers; fix them by hand", "issue", number)
	case err != nil:
		n.log().Error("cannot update the next-actions block", "issue", number, "error", err)
	case wrote:
		n.log().Info("next actions updated", "issue", number, "state", state)
	}
	if read != nil {
		(&nextactions.Pulls{T: t, Bot: n.Bot, Log: n.Log}).Sync(ctx, number, *read)
	}
}

// next is the block builder of this service; it needs the workflow catalog, so it exists only in
// repositories that have a project config.
func (s *Service) next() (NextActions, bool) {
	if s.States == nil {
		return NextActions{}, false
	}
	return NextActions{Catalog: s.States.Catalog, Plans: s.Agents.Plans, Bot: s.Bot, Log: s.Log}, true
}

// withNext ends the description of a pull request the engine writes with the block of the ticket it
// implements, for its state now and the patches the description shows. The comments' patches join the
// block at the sync that follows. A problem is logged and leaves the description as it is.
func (s *Service) withNext(ctx context.Context, ticket int64, body string) string {
	n, ok := s.next()
	if !ok {
		return body
	}
	is, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		s.Log.Error("cannot read the ticket for the next-actions block", "issue", ticket, "error", err)
		return body
	}
	t, ok := n.ticket(is, 0, false)
	if !ok || is.HasLabel(labelIgnore) {
		return body
	}
	t.Number = ticket
	t.Patches = nextactions.PatchesIn(nextactions.Strip(body), "the description")
	out, err := nextactions.Apply(body, nextactions.Build(t))
	if err != nil {
		s.Log.Warn("the description has unbalanced or repeated next-actions markers; it is written as it is", "issue", ticket)
		return body
	}
	return out
}

// syncNext brings the description block of a ticket up to date after the engine changed it.
func (s *Service) syncNext(ctx context.Context, ticket int64) {
	if n, ok := s.next(); ok {
		n.Sync(ctx, s.T, ticket)
	}
}

// nextBlock is the block for a ticket's state now, to append to a comment; empty when there is none.
// number is where the comment goes: when it differs from the ticket (a pull request), the block
// names the ticket. A problem is logged and never fails the comment.
func (s *Service) nextBlock(ctx context.Context, ticket, number int64, closed bool) string {
	n, ok := s.next()
	if !ok {
		return ""
	}
	is, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		s.Log.Error("cannot read the ticket for the next-actions block", "issue", ticket, "error", err)
		return ""
	}
	var name int64
	if ticket != number {
		name = ticket
	}
	block, _ := n.Block(is, name, closed)
	return block
}

// replyNext answers a command that changed ticket, with the block for the state it left the ticket
// in. The description block is brought up to date too.
func (s *Service) replyNext(ctx context.Context, number int64, cmd Command, body string, ticket int64, closed bool) error {
	s.syncNext(ctx, ticket)
	// The block is the last thing in the reply, after the hidden marker that ties it to the command.
	_, err := s.T.Comment(ctx, number, nextactions.AppendTo(replyBody(cmd, body), s.nextBlock(ctx, ticket, number, closed)))
	return err
}

// finishRun replaces the claim comment of a run on a ticket with its final text and the block for
// the state the run left the ticket in. The description block is brought up to date too.
func (s *Service) finishRun(ctx context.Context, ticket, commentID int64, body string) error {
	s.syncNext(ctx, ticket)
	return s.T.EditComment(ctx, commentID, nextactions.AppendTo(body, s.nextBlock(ctx, ticket, ticket, false)))
}
