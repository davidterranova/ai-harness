package dispatch

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// sizing is what a state run of the implementer or the reviewer knows of its ticket's size: the size
// (empty when the ticket has none), whether the ticket has a design, and whether the cell of the
// agent's `model_by_size` chose the run's model (Chose).
type sizing struct {
	Size     string
	Designed bool
	Chose    bool
}

// note is what the footer says of a run whose model a cell chose: "(size small)" or "(size medium,
// designed)"; empty when no cell chose it.
func (z sizing) note() string {
	switch {
	case !z.Chose:
		return ""
	case z.Designed:
		return fmt.Sprintf("(size %s, designed)", z.Size)
	}
	return fmt.Sprintf("(size %s)", z.Size)
}

// after is z once a command's override o applies after the cell: a `--model` chose the model, even
// one that names the cell's; an `--effort` alone keeps the cell's model, so the cell still chose it.
func (z sizing) after(o Override) sizing {
	if o.Model != "" {
		z.Chose = false
	}
	return z
}

// ticketSizing reads the size and the design of the ticket is, as its body was read at the start of
// the run. A fix part has those of its parent, the ticket its marker names. A body without a readable
// size, and a parent that cannot be read, give no size: the run keeps the agent's model.
func (s *Service) ticketSizing(ctx context.Context, is forge.Issue) sizing {
	body, err := s.sizeBody(ctx, is)
	if err != nil {
		s.Log.Warn("fix part's parent unreadable: the run keeps the agent's model", "issue", is.Number, "error", err)
		return sizing{}
	}
	size, ok := currentSize(body)
	if !ok {
		return sizing{}
	}
	return sizing{Size: size, Designed: HasDesign(body)}
}

// sizeBody is the description that gives ticket is its size: its own, or for a fix part that of its
// parent, the ticket its marker names. It returns the error of a failed read of the parent.
func (s *Service) sizeBody(ctx context.Context, is forge.Issue) (string, error) {
	m := fixPartTag.FindStringSubmatch(is.Body)
	if m == nil {
		return is.Body, nil
	}
	parent, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return "", fmt.Errorf("read the parent #%s: %w", m[1], err)
	}
	p, err := s.T.GetIssue(ctx, parent)
	if err != nil {
		return "", fmt.Errorf("read the parent #%d: %w", parent, err)
	}
	return p.Body, nil
}

// issueSize is the size of ticket is for its budget: the `Size:` line of the verdict block of its
// description, or of its parent's for a fix part (TD-1); "" for none. Nothing else sets it: not a
// comment, not an agent's report (NFR-4). A fix part whose parent is gone has no size, with a
// warning; any other failed read of the parent is returned.
func (s *Service) issueSize(ctx context.Context, is forge.Issue) (string, error) {
	body, err := s.sizeBody(ctx, is)
	if errors.Is(err, forge.ErrNotFound) {
		s.Log.Warn("fix part's parent not found: the ticket's budget ignores its size", "issue", is.Number, "error", err)
		return "", nil
	}
	if err != nil {
		return "", err
	}
	size, _ := currentSize(body)
	return size, nil
}

// stateAgent resolves the agent a state's hook runs for the ticket is, and what its size chose, in
// this order (FR-12): the definition and the repository's settings (agentFor, without the state's
// model, with the ticket's question policy); for an agent that opens a pull request or reviews, the
// cell of the ticket's size and design (agent.Agent.Sized); then the state's model. A command's
// `--model` and `--effort` come after it (pendingOverride).
func (s *Service) stateAgent(ctx context.Context, is forge.Issue, hook *workflow.Hook, policy project.Policy) (agent.Agent, sizing, error) {
	h := *hook
	h.Model = ""
	a, err := s.agentFor(&h, policy)
	if err != nil {
		return agent.Agent{}, sizing{}, err
	}
	var z sizing
	if a.CanOpenPR || a.CanReview {
		z = s.ticketSizing(ctx, is)
		if z.Size != "" {
			a, z.Chose = a.Sized(z.Size, z.Designed)
		}
	}
	if hook.Model != "" {
		if a.Model, err = s.Agents.ResolveModel(hook.Model); err != nil {
			return agent.Agent{}, sizing{}, fmt.Errorf("agent %s: model override: %w", a.Name, err)
		}
		z.Chose = false
	}
	return a, z, nil
}
