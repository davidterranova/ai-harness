// Package boardsync keeps tickets consistent with their workflow and keeps the boards in step with
// the labels (D2, D9–D11). Labels are the source of truth; cards follow them.
package boardsync

import (
	"fmt"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Location is where an issue's card currently sits, if anywhere.
type Location struct {
	Board  string
	Column string
}

// Decision is what an issue should look like. It is computed from the issue's current state only
// (spike F1, F2): the event that triggered a run is never trusted.
type Decision struct {
	// Skip is set when the issue cannot be managed; Notes say why.
	Skip         bool
	Workflow     workflow.Ref
	State        workflow.State
	Board        string
	AddLabels    []string
	RemoveLabels []string
	// Notes are explained to the humans in one comment.
	Notes []string
	// Reverts are the changes of a person that this decision puts back.
	Reverts []Revert
}

// Decide computes the target labels and card position of one issue. actor is who made the latest
// change (workflow.ActorHuman, or an agent or event actor); when it is empty, transitions are not
// checked, because the change cannot be attributed (a reconcile, or the bot's own follow-up).
func Decide(is tracker.Issue, loc *Location, actor string, cat workflow.Catalog, proj project.Config) Decision {
	return decide(is, loc, actor, nil, cat, proj)
}

// decide is Decide with the history of the ticket's labels: a status or `ai/paused` change by a
// person, which the history shows, is put back. A nil history reverts nothing.
func decide(is tracker.Issue, loc *Location, actor string, h *History, cat workflow.Catalog, proj project.Config) Decision {
	var d Decision
	if is.HasLabel(IgnoreLabel) {
		d.Skip = true
		return d
	}
	ref, ok := resolveWorkflow(is, cat, proj, &d)
	if !ok {
		d.Skip = true
		return d
	}
	w, _ := cat.Get(ref)
	d.Workflow, d.Board = ref, w.Board
	if back, ok := restoreStatus(is, w, h); ok {
		d.State = back
		d.Notes = append(d.Notes, statusRevertNote(w, back, h))
		d.Reverts = append(d.Reverts, Revert{Label: h.StatusLabel, Actor: h.StatusActor, Restored: back.Label})
	} else {
		d.State = resolveState(is, loc, w, &d)
		d.State = checkTransition(is, loc, actor, w, d.State, &d)
	}
	restorePaused(is, h, &d)
	if !is.HasLabel(d.State.Label) {
		d.AddLabels = append(d.AddLabels, d.State.Label)
	}
	for _, l := range is.Labels {
		if strings.HasPrefix(l, workflow.StatusPrefix) && l != d.State.Label {
			d.RemoveLabels = append(d.RemoveLabels, l)
		}
		// A closed ticket has no agent at work any more: ai/failed or ai/needs-input would mislead.
		if !is.Open && strings.HasPrefix(l, "ai/") {
			d.RemoveLabels = append(d.RemoveLabels, l)
		}
	}
	sort.Strings(d.RemoveLabels)
	return d
}

func resolveWorkflow(is tracker.Issue, cat workflow.Catalog, proj project.Config, d *Decision) (workflow.Ref, bool) {
	var found []string
	for _, l := range is.Labels {
		if strings.HasPrefix(l, workflow.LabelPrefix) {
			found = append(found, l)
		}
	}
	sort.Strings(found)

	var ref workflow.Ref
	switch {
	case len(found) == 0:
		ref, _ = proj.Pin(proj.DefaultWorkflow)
	default:
		name, version, ok := workflow.ParseLabel(found[0])
		if !ok {
			d.Notes = append(d.Notes, fmt.Sprintf("`%s` is not a valid workflow label. Use `workflow/<name>`, for example `%s`.", found[0], workflow.BareLabel(proj.DefaultWorkflow)))
			return workflow.Ref{}, false
		}
		if version == 0 {
			pinned, enabled := proj.Pin(name)
			if !enabled {
				d.Notes = append(d.Notes, fmt.Sprintf("Workflow `%s` is not enabled in this repository. Enabled: %s.", name, quoteAll(proj.EnabledNames())))
				return workflow.Ref{}, false
			}
			ref = pinned
		} else {
			ref = workflow.Ref{Name: name, Version: version}
		}
		if len(found) > 1 {
			d.Notes = append(d.Notes, fmt.Sprintf("This ticket had several workflow labels (%s); it keeps `%s`.", quoteAll(found), ref.Label()))
		}
	}
	if _, ok := cat.Get(ref); !ok {
		d.Notes = append(d.Notes, fmt.Sprintf("Workflow `%s` does not exist in the harness catalog.", ref))
		return workflow.Ref{}, false
	}
	if !contains(is.Labels, ref.Label()) {
		d.AddLabels = append(d.AddLabels, ref.Label())
	}
	for _, l := range found {
		if l != ref.Label() {
			d.RemoveLabels = append(d.RemoveLabels, l)
		}
	}
	return ref, true
}

func resolveState(is tracker.Issue, loc *Location, w workflow.Workflow, d *Decision) workflow.State {
	if !is.Open {
		s, _ := w.StateByID(w.ClosedState)
		return s
	}
	var invalid []string
	for _, l := range is.Labels {
		if !strings.HasPrefix(l, workflow.StatusPrefix) {
			continue
		}
		if s, ok := w.StateByLabel(l); ok {
			return s
		}
		invalid = append(invalid, l)
	}
	if len(invalid) == 0 {
		return w.FirstState()
	}
	// The label is not a state of this workflow: go back to where the card is, or to the start.
	back := w.FirstState()
	if loc != nil && loc.Board == w.Board {
		if s, ok := w.StateByColumn(loc.Column); ok {
			back = s
		}
	}
	d.Notes = append(d.Notes, fmt.Sprintf("%s is not a status of workflow `%s`; the ticket stays in **%s** (`%s`). Valid statuses: %s.",
		quoteAll(invalid), w.Ref(), back.Column, back.Label, quoteAll(statusLabels(w))))
	return back
}

// checkTransition reverts a status change the workflow does not allow for the actor. The previous
// state is where the card is: the board shows the last accepted state.
func checkTransition(is tracker.Issue, loc *Location, actor string, w workflow.Workflow, to workflow.State, d *Decision) workflow.State {
	if actor == "" || !is.Open || loc == nil || loc.Board != w.Board {
		return to
	}
	from, ok := w.StateByColumn(loc.Column)
	if !ok || w.Allows(from.ID, to.ID, actor) {
		return to
	}
	var next []string
	for _, s := range w.States {
		if s.ID != from.ID && w.Allows(from.ID, s.ID, actor) {
			next = append(next, s.Label)
		}
	}
	allowed := "none"
	if len(next) > 0 {
		allowed = quoteAll(next)
	}
	d.Notes = append(d.Notes, fmt.Sprintf("Workflow `%s` does not let a %s move a ticket from **%s** to **%s**; it stays in **%s**. Allowed next: %s.",
		w.Ref(), actor, from.Column, to.Column, from.Column, allowed))
	return from
}

func statusLabels(w workflow.Workflow) []string {
	out := make([]string, 0, len(w.States))
	for _, s := range w.States {
		out = append(out, s.Label)
	}
	return out
}

func quoteAll(items []string) string {
	q := make([]string, len(items))
	for i, s := range items {
		q[i] = "`" + s + "`"
	}
	return strings.Join(q, ", ")
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
