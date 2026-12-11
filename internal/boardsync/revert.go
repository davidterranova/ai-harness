package boardsync

import (
	"fmt"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// PausedLabel is the label `/ai stop` sets and `/ai resume` removes.
const PausedLabel = "ai/paused"

// History is what the label events of a ticket say about changes made by hand. Only the harness
// account sets `status/*` labels and `ai/paused`: a change by anyone else is put back.
type History struct {
	// StatusChanged is set when the latest status label event is a person's. StatusLabel and
	// StatusActor are that event's label and login.
	StatusChanged bool
	StatusLabel   string
	StatusActor   string
	// Accepted lists the status labels the harness set, or that were there before the history
	// starts, newest first.
	Accepted []string

	// PausedChanged is set when the latest `ai/paused` event is a person's; PausedBefore is whether
	// the label was set before that change.
	PausedChanged bool
	PausedBefore  bool
	PausedActor   string
}

// Revert is one change of a person that a sync put back.
type Revert struct {
	Label    string
	Actor    string
	Restored string
}

// isPerson tells whether a label event was made by someone other than the harness account. An event
// without an actor is not attributed to anyone.
func isPerson(actor, bot string) bool {
	return actor != "" && !strings.EqualFold(actor, bot)
}

// Analyse reads the label events of a ticket (any order). bot is the login of the harness account.
func Analyse(events []tracker.LabelEvent, bot string) History {
	sorted := append([]tracker.LabelEvent(nil), events...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	var h History
	var latestStatus, latestPaused *tracker.LabelEvent
	for i := range sorted {
		e := &sorted[i]
		switch {
		case strings.HasPrefix(e.Label, workflow.StatusPrefix):
			latestStatus = e
			if e.Added && !isPerson(e.Actor, bot) {
				h.Accepted = append([]string{e.Label}, h.Accepted...)
			}
		case e.Label == PausedLabel:
			latestPaused = e
			if !isPerson(e.Actor, bot) {
				h.PausedBefore = e.Added
			}
		}
	}
	if latestStatus != nil && isPerson(latestStatus.Actor, bot) {
		h.StatusChanged, h.StatusLabel, h.StatusActor = true, latestStatus.Label, latestStatus.Actor
	}
	if latestPaused != nil && isPerson(latestPaused.Actor, bot) {
		h.PausedChanged, h.PausedActor = true, latestPaused.Actor
	}
	return h
}

// restoreStatus returns the state to put back when a person changed the status and the ticket's
// labels are not that state's yet. It is the last accepted state of this workflow, or the first.
func restoreStatus(is tracker.Issue, w workflow.Workflow, h *History) (workflow.State, bool) {
	if h == nil || !h.StatusChanged || !is.Open {
		return workflow.State{}, false
	}
	back := w.FirstState()
	for _, l := range h.Accepted {
		if s, ok := w.StateByLabel(l); ok {
			back = s
			break
		}
	}
	var have []string
	for _, l := range is.Labels {
		if strings.HasPrefix(l, workflow.StatusPrefix) {
			have = append(have, l)
		}
	}
	if len(have) == 1 && have[0] == back.Label {
		return workflow.State{}, false
	}
	return back, true
}

func statusRevertNote(w workflow.Workflow, back workflow.State, h *History) string {
	msg := fmt.Sprintf("Only the harness sets status labels, so the change to `%s` was reverted: the ticket stays in **%s** (`%s`).",
		h.StatusLabel, back.Column, back.Label)
	moves := w.MoveCommands(back)
	if len(moves) == 0 {
		return msg + " No `/ai` command moves it from here."
	}
	parts := make([]string, len(moves))
	for i, m := range moves {
		parts[i] = fmt.Sprintf("`/ai %s` (to **%s**)", m.Verb, m.To.Column)
	}
	return msg + " To move it, comment " + strings.Join(parts, ", ") + "."
}

// restorePaused adds or removes `ai/paused` on the decision when a person changed it.
func restorePaused(is tracker.Issue, h *History, d *Decision) {
	if h == nil || !h.PausedChanged || !is.Open || is.HasLabel(PausedLabel) == h.PausedBefore {
		return
	}
	if h.PausedBefore {
		d.AddLabels = append(d.AddLabels, PausedLabel)
		d.Notes = append(d.Notes, "Only the harness sets `ai/paused`, so removing it was reverted. Comment `/ai resume` to resume the agents.")
		d.Reverts = append(d.Reverts, Revert{Label: PausedLabel, Actor: h.PausedActor, Restored: "set"})
		return
	}
	d.RemoveLabels = append(d.RemoveLabels, PausedLabel)
	d.Notes = append(d.Notes, "Only the harness sets `ai/paused`, so adding it was reverted. Comment `/ai stop` to pause the agents.")
	d.Reverts = append(d.Reverts, Revert{Label: PausedLabel, Actor: h.PausedActor, Restored: "unset"})
}
