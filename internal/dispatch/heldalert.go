package dispatch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The alert on a ticket that stands still (#824): under `auto`, when the same hold has held the same head for
// more than heldLimit, the ticket gets one comment, which notifies the people who follow it. It repeats what the
// ticket's block says, so it is the last step of the reconcile and takes the holds of that pass (TD-10 of #810).

const (
	// heldFmt is on the alert: the ticket, the head or "none", and the kind of the hold.
	heldFmt = "<!-- ai-harness:held #%d head=%s kind=%s -->"

	// heldLimit is how long a hold lasts before its alert.
	heldLimit = time.Hour
)

// errAlertSwitchUnknown is an alert that is due in a job that gets no value of the kill switch.
var errAlertSwitchUnknown = errors.New("HARNESS_PAUSED is not passed to the reconcile (the harness workflow must set it)")

// AlertHeld posts the alerts that are due for held, what holds each ticket as SettleAllNeedsYou gave it. None is
// posted without a kill switch known to be off. A ticket's error does not stop the others; the errors are joined,
// and the next reconcile tries again.
func (s *Service) AlertHeld(ctx context.Context, held map[int64]nextactions.Hold) error {
	if s.States == nil || s.KillSwitch == KillSwitchOn {
		return nil
	}
	var errs []error
	for _, n := range slices.Sorted(maps.Keys(held)) {
		h := held[n]
		if s.now().Sub(h.Since) <= heldLimit {
			continue
		}
		err := s.alertHeld(ctx, n, h)
		if errors.Is(err, errAlertSwitchUnknown) { // the same for every other ticket: one line says it
			s.Log.Info("no alert on the tickets held for long: " + err.Error())
			break
		}
		if err != nil {
			s.Log.Error("alert: the ticket is left to the next reconcile", "issue", n, "blocker", h.Kind, "error", err)
			errs = append(errs, fmt.Errorf("#%d: %w", n, err))
		}
	}
	return errors.Join(errs...)
}

// alertHeld alerts on ticket n, held by h for too long. The ticket is read again: a label, its state or its level
// may have changed since its block was written.
func (s *Service) alertHeld(ctx context.Context, n int64, h nextactions.Hold) error {
	is, err := s.T.GetIssue(ctx, n)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", n, err)
	}
	if w, st, ok := stateOf(s.States.Catalog, is); !ok || !nextactions.RestsInReview(is, w, st) {
		return nil
	}
	comments, err := s.T.ListComments(ctx, n)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", n, err)
	}
	if auto, err := s.autoLevel(ctx, n, comments); err != nil || !auto || s.holdTold(comments, n, h) {
		return err
	}
	if s.KillSwitch != KillSwitchOff {
		return errAlertSwitchUnknown
	}
	posted, err := s.saidOnce(ctx, n, alertMarker(n, h), heldBody(h))
	if posted {
		s.Log.Info("alert posted: the ticket is held for long", "issue", n, "pull", h.Pull, "head", h.Head, "blocker", h.Kind, "since", h.Since)
	}
	return err
}

// alertMarker is the marker of the alert on ticket n, held by h.
func alertMarker(n int64, h nextactions.Hold) string {
	return fmt.Sprintf(heldFmt, n, cmp.Or(h.Head, "none"), h.Kind)
}

// holdTold tells whether a comment of the engine told the ticket of the hold, for its head: its alert, a refused
// merge, a rerun that was refused or did not help, a CI fix round that did not start; or, for any head, the
// missing right to read the runs.
func (s *Service) holdTold(comments []forge.Comment, n int64, h nextactions.Hold) bool {
	markers := []string{alertMarker(n, h)}
	switch h.Kind {
	case nextactions.HoldMergeRefused:
		markers = append(markers, fmt.Sprintf(mergeRefusedFmt, n, h.Head))
	case nextactions.HoldRunsRefused:
		markers = append(markers, fmt.Sprintf(runsRefusedFmt, n))
	case nextactions.HoldCICancelled, nextactions.HoldCILost:
		if rec, ok := readCIRerun(comments, s.Bot, n, h.Head); ok && rec.leftOut() {
			return true
		}
		markers = append(markers, fmt.Sprintf(ciRerunToldFmt, n, h.Head))
	case nextactions.HoldPatch: // the comment names the patch and its command
		markers = append(markers, fmt.Sprintf(ciFixRecordFmt, n, h.Head, ciFixHandoff))
	case nextactions.HoldCIFailed:
		markers = append(markers, fmt.Sprintf(ciFixRecordFmt, n, h.Head, ciFixHandoff), fmt.Sprintf(ciFixRecordFmt, n, h.Head, ciFixOwnCommits))
	default: // the engine has no comment of its own for the others
	}
	return slices.ContainsFunc(comments, func(c forge.Comment) bool {
		return s.isBot(c.Author) && slices.ContainsFunc(markers, func(m string) bool { return strings.Contains(c.Body, m) })
	})
}

// heldBody is the alert; saidOnce adds its marker.
func heldBody(h nextactions.Hold) string {
	on := ""
	if h.Head != "" {
		on = fmt.Sprintf(" on the head `%s`", shortSHA(h.Head))
	}
	if h.Pull != 0 {
		on += fmt.Sprintf(" of #%d", h.Pull)
	}
	return fmt.Sprintf("🤖 **This ticket stands still** (`autonomy: auto`): the same thing has held it for more than one hour%s.\n\n%s\n\nThe engine says so once for each cause and head. The expected next step in the ticket's description stays up to date.", on, h.Alert())
}
