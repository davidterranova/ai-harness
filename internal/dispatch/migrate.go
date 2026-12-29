package dispatch

import (
	"context"
	"fmt"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// migrate moves a ticket to another workflow version (`/ai migrate feature@4`). A version is
// immutable (D10), so a ticket keeps the one it was pinned to; migrating is the explicit way to
// change it. The ticket keeps its status, which must therefore be a state of the target: the
// move changes the rules from now on, not where the ticket is.
func (s *Service) migrate(ctx context.Context, number int64, cmd Command) error {
	if s.States == nil {
		return s.refuse(ctx, number, cmd, "`/ai migrate` needs a repository with a workflow (`.ai-harness/project.yaml`).")
	}
	ref, err := workflow.ParseRef(strings.TrimSpace(cmd.Args))
	if err != nil {
		return s.refuse(ctx, number, cmd, "Name the workflow version to move to, for example `/ai migrate feature@4`.")
	}
	target, ok := s.States.Catalog.Get(ref)
	if !ok {
		return s.refuse(ctx, number, cmd, fmt.Sprintf("`%s` is not a workflow version of this harness.", ref))
	}
	if _, enabled := s.States.Project.Enabled[ref.Name]; !enabled {
		return s.refuse(ctx, number, cmd, fmt.Sprintf("Workflow `%s` is not enabled in this repository (`workflows.enabled` in `.ai-harness/project.yaml`).", ref.Name))
	}
	ticket, err := s.Ticket(ctx, number)
	if err != nil {
		return s.refuse(ctx, number, cmd, "This pull request is not linked to a ticket, so there is nothing to migrate.")
	}
	is, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		return err
	}
	from, state, ok := s.currentState(is)
	switch {
	case !ok:
		return s.refuse(ctx, number, cmd, fmt.Sprintf("Ticket #%d has no workflow status yet.", ticket))
	case from.Ref() == ref:
		return s.refuse(ctx, number, cmd, fmt.Sprintf("Ticket #%d already follows `%s`.", ticket, ref))
	case is.HasLabel(labelWorking):
		return s.refuse(ctx, number, cmd, fmt.Sprintf("An agent is working on ticket #%d: wait for it, or `/ai stop` it, then migrate.", ticket))
	}
	st, ok := target.StateByLabel(state.Label)
	if !ok {
		var cols []string
		for _, t := range target.States {
			cols = append(cols, "**"+t.Column+"**")
		}
		return s.refuse(ctx, number, cmd, fmt.Sprintf("Cannot move ticket #%d to `%s`: its status `%s` (**%s**) is not a state there. `%s` has %s. Move the ticket to one of them first, then migrate.",
			ticket, ref, state.Label, state.Column, ref, strings.Join(cols, ", ")))
	}
	// A version above the one project.yaml sets has no labels yet: the label sync leaves them out.
	if s.EnsureVersionLabels != nil {
		if err := s.EnsureVersionLabels(ctx, ref); err != nil {
			return fmt.Errorf("create the labels of %s for #%d: %w", ref, ticket, err)
		}
	}
	// Pinned workflow labels are one exclusive scope: adding the new one removes the old one.
	if err := s.addLabelByName(ctx, ticket, ref.Label()); err != nil {
		return err
	}
	where := "This ticket"
	if ticket != number {
		where = fmt.Sprintf("Ticket #%d", ticket)
	}
	return s.replyNext(ctx, number, cmd, fmt.Sprintf("🔀 %s moved from `%s` to `%s`. It stays in **%s**, and follows `%s` from now on.", where, from.Ref(), ref, st.Column, ref), ticket, false)
}
