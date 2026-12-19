package dispatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// A run that stops on the usage limit of a Claude subscription is deferred, not failed: the ticket gets
// labelDeferred, and the run's comment says when the limit resets and carries the deferral marker. No
// agent starts in the repository before the latest pending reset (the gate, in runAgent).
// `harness reconcile` removes the label once the reset has passed (WakeDeferred), and the label event
// starts the ticket's job, which runs the deferred agent once: a state run through due, a fix round
// through resumeFixRound.
const labelDeferred = nextactions.LabelDeferred

// The kinds of deferral: a state run, whose marker sits next to its run tag, and a fix round, whose
// marker is on the comment after the round's claim.
const (
	deferralState = "state"
	deferralFix   = "fix"
)

// deferralTag reads a deferral marker, as deferralMarker writes it.
var deferralTag = regexp.MustCompile(regexp.QuoteMeta(usage.DeferredMarker) +
	`until=(\S+) agent=([a-z0-9-]*) kind=(state|fix)(?: entry=(\d+))?( unknown)? -->`)

// deferral is a deferral marker the bot wrote, and the comment it is in.
type deferral struct {
	comment forge.Comment
	until   time.Time
	agent   string
	kind    string
	entry   int64 // the stay in review of a fix round; 0 for a state run
	unknown bool
}

// deferralMarker is the hidden marker of a deferred run: the agent, the reset time in RFC 3339, the
// kind, and for a fix round the ticket's stay in review.
func deferralMarker(lim *agent.UsageLimitError, kind string, entry int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%suntil=%s agent=%s kind=%s", usage.DeferredMarker, lim.ResetAt.UTC().Format(time.RFC3339), lim.Agent, kind)
	if kind == deferralFix {
		fmt.Fprintf(&b, " entry=%d", entry)
	}
	if lim.Unknown {
		b.WriteString(" unknown")
	}
	b.WriteString(" -->")
	return b.String()
}

// parseDeferral reads the deferral marker of a comment, if it has one that parses.
func parseDeferral(c forge.Comment) (deferral, bool) {
	m := deferralTag.FindStringSubmatch(c.Body)
	if m == nil {
		return deferral{}, false
	}
	until, err := time.Parse(time.RFC3339, m[1])
	if err != nil {
		return deferral{}, false
	}
	entry, _ := strconv.ParseInt(m[4], 10, 64)
	return deferral{comment: c, until: until, agent: m[2], kind: m[3], entry: entry, unknown: m[5] != ""}, true
}

// pendingDeferral returns the pending deferral of ticket number, whose comments are given: the
// newest one the bot wrote that no later run took up. A state run's is pending while its comment is
// the latest run record of its agent and entry; a fix round's while no fix-resume claim names it.
func pendingDeferral(comments []forge.Comment, bot string, number int64) (deferral, bool) {
	var found deferral
	ok := false
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		d, is := parseDeferral(c)
		if !is || !deferralPending(comments, bot, number, d) {
			continue
		}
		found, ok = d, true
	}
	return found, ok
}

// deferralPending reports whether no later run took deferral d up.
func deferralPending(comments []forge.Comment, bot string, number int64, d deferral) bool {
	switch d.kind {
	case deferralState:
		m := runMarker.FindStringSubmatch(d.comment.Body)
		if m == nil {
			return false
		}
		entry, _ := strconv.ParseInt(m[2], 10, 64)
		runs := runRecords(comments, bot, m[1], entry)
		return len(runs) > 0 && runs[len(runs)-1].comment.ID == d.comment.ID
	case deferralFix:
		tag := fmt.Sprintf(fixResumeFmt, number, d.entry, d.comment.ID)
		for _, c := range comments {
			if c.Author == bot && strings.Contains(c.Body, tag) {
				return false
			}
		}
		return true
	}
	return false
}

// deferralBody is the text of a deferred run's comment: the agent, the date and time of the reset in
// UTC (or that it is unknown), that the run starts again by itself, and the commands that run it now
// or cancel it. It holds no text that makes usage.Failure true.
func (s *Service) deferralBody(name string, lim *agent.UsageLimitError) string {
	when := fmt.Sprintf("until %s, when the limit resets. The run will start again by itself after that time.", agent.FormatReset(lim.ResetAt))
	if lim.Unknown {
		when = fmt.Sprintf("and the reset time is unknown. The run will start again by itself after %s.", agent.FormatReset(lim.ResetAt))
	}
	return fmt.Sprintf("🕓 **Deferred**: the `%s` agent was paused by the usage limit %s\n\nComment `/ai retry` to run it now, or `/ai stop` to cancel it. [Run log](%s)", name, when, s.RunURL)
}

// deferTicket labels a ticket whose run is deferred, which leaves a paused ticket alone, and logs the
// deferral. The gate of this job holds every later run until the reset.
func (s *Service) deferTicket(ctx context.Context, number int64, lim *agent.UsageLimitError) {
	s.setAgentLabel(ctx, number, labelDeferred)
	if lim.ResetAt.After(s.gateUntil) {
		s.gateUntil = lim.ResetAt
	}
	attrs := []any{"issue", number, "agent", lim.Agent, "until", lim.ResetAt.UTC().Format(time.RFC3339), "gated", lim.Gated}
	if lim.Unknown {
		attrs = append(attrs, "unknown", true, "raw", lim.Raw)
	}
	s.Log.Warn("run deferred until the usage limit resets", attrs...)
}

// gate returns the latest reset time of the repository's pending deferrals, and whether it is still
// ahead, so no agent may start. It reads the deferred tickets once per job (NFR-2); a deferral this
// job writes is added as it is made (deferTicket). A listing that fails is logged and lets the run
// start: the gate fails open.
func (s *Service) gate(ctx context.Context) (time.Time, bool) {
	if !s.gateRead {
		s.gateRead = true
		until, err := latestDeferral(ctx, s.T, s.Bot, s.Log)
		if err != nil {
			s.Log.Warn("cannot read the deferred tickets; the run is not held", "error", err)
		}
		if until.After(s.gateUntil) {
			s.gateUntil = until
		}
	}
	return s.gateUntil, s.gateUntil.After(s.now())
}

// latestDeferral is the latest reset time of the pending deferrals of the open tickets labelled
// ai/deferred, the zero time when none: one listing, and one comment read per such ticket. A ticket
// whose comments cannot be read is logged and skipped.
func latestDeferral(ctx context.Context, t Forge, bot string, log *slog.Logger) (time.Time, error) {
	issues, err := t.ListIssues(ctx, forge.ListFilter{Open: true, Label: labelDeferred})
	if err != nil {
		return time.Time{}, fmt.Errorf("list the deferred tickets: %w", err)
	}
	var latest time.Time
	for _, is := range issues {
		comments, err := t.ListComments(ctx, is.Number)
		if err != nil {
			log.Warn("cannot read a deferred ticket for the gate", "issue", is.Number, "error", err)
			continue
		}
		if d, ok := pendingDeferral(comments, bot, is.Number); ok && d.until.After(latest) {
			latest = d.until
		}
	}
	return latest, nil
}

// WakeDeferred removes ai/deferred from each open ticket whose pending deferral's reset time is not
// after now, or that has no pending deferral (a label set by hand, a run taken up since). The label
// event starts the ticket's job, which runs the deferred agent. A ticket that cannot be read or
// unlabelled is logged and the others are still handled; the errors are returned together. It
// returns how many tickets it woke.
func WakeDeferred(ctx context.Context, t Forge, bot string, now time.Time, log *slog.Logger) (int, error) {
	issues, err := t.ListIssues(ctx, forge.ListFilter{Open: true, Label: labelDeferred})
	if err != nil {
		return 0, fmt.Errorf("list the deferred tickets: %w", err)
	}
	woke := 0
	var errs []error
	for _, is := range issues {
		comments, err := t.ListComments(ctx, is.Number)
		if err != nil {
			log.Error("cannot read a deferred ticket", "issue", is.Number, "error", err)
			errs = append(errs, fmt.Errorf("list comments of #%d: %w", is.Number, err))
			continue
		}
		d, pending := pendingDeferral(comments, bot, is.Number)
		if pending && d.until.After(now) {
			continue
		}
		if err := t.RemoveIssueLabel(ctx, is.Number, labelDeferred); err != nil {
			log.Error("cannot wake a deferred ticket", "issue", is.Number, "agent", d.agent, "error", err)
			errs = append(errs, fmt.Errorf("remove %s from #%d: %w", labelDeferred, is.Number, err))
			continue
		}
		if pending {
			log.Info("deferred run woken", "issue", is.Number, "agent", d.agent, "until", d.until.UTC().Format(time.RFC3339))
		} else {
			log.Info("ai/deferred removed: no pending deferral", "issue", is.Number)
		}
		woke++
	}
	return woke, errors.Join(errs...)
}
