package dispatch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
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
// through resumeFixRound, a command (`/ai ask` on an issue, `/ai resolve-conflicts`) through
// resumeCommands at the end of HandleIssue. `/ai retry` runs a deferred run at once, past the gate.
const labelDeferred = nextactions.LabelDeferred

// The kinds of deferral: a state run, whose marker sits next to its run tag, a fix round, whose
// marker is on the comment after the round's claim, and a command (`/ai ask` on an issue, `/ai
// resolve-conflicts`), whose marker is on the command's reply on the ticket.
const (
	deferralState   = "state"
	deferralFix     = "fix"
	deferralCommand = "command"
	// deferralAuto is an automatic `/ai resolve-conflicts` (TD-7 of #569): a command with no comment, whose
	// marker names the pull request, its base and the base's tip instead.
	deferralAuto = "auto"
)

// deferralTag reads a deferral marker, as deferralMarker and commandDeferralMarker write it.
var deferralTag = regexp.MustCompile(regexp.QuoteMeta(usage.DeferredMarker) +
	`until=(\S+) agent=([a-z0-9-]*) kind=(state|fix|command|auto)` +
	`(?: verb=([a-z-]+) on=(\d+) comment=(\d+))?(?: pull=(\d+) base=(\S+) tip=(\S+))?(?: entry=(\d+))?(?: label=(\S+))?( unknown)?( superseded)? -->`)

// resumeTagFmt tags the claim of a deferred command run again (TD-4): the id of the deferral comment.
const resumeTagFmt = "<!-- ai-harness:deferred-resume deferral=%d -->"

// noLabel is the label field of a command deferral whose ticket had no ai/* label to put back.
const noLabel = "none"

// deferral is a deferral marker the bot wrote, and the comment it is in.
type deferral struct {
	comment forge.Comment
	until   time.Time
	agent   string
	kind    string
	entry   int64 // the ticket's stay in its state: the stay in review of a fix round, the one of the run tag of a state run
	unknown bool
	// The command of a command deferral: its verb, the issue or pull request it was written on, the
	// id of its comment, the ai/* label it puts back ("" for none), and whether a later deferral of the
	// ticket replaced it (TD-2).
	verb       string
	on         int64
	cmdComment int64
	label      string
	superseded bool
	// auto is what an automatic run's deferral names (kind=auto): the pull request, the base and its tip.
	auto *autoTrigger
}

// command reports whether the deferral is a command's, by a person or by the engine (kind=auto).
func (d deferral) command() bool { return d.kind == deferralCommand || d.kind == deferralAuto }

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
	d := deferral{comment: c, until: until, agent: m[2], kind: m[3], verb: m[4], label: m[11], unknown: m[12] != "", superseded: m[13] != ""}
	d.on, _ = strconv.ParseInt(m[5], 10, 64)
	d.cmdComment, _ = strconv.ParseInt(m[6], 10, 64)
	d.entry, _ = strconv.ParseInt(m[10], 10, 64)
	if d.kind == deferralAuto {
		pull, _ := strconv.ParseInt(m[7], 10, 64)
		d.auto = &autoTrigger{pull: pull, base: m[8], tip: m[9]}
		d.verb = resolveVerb
	}
	if d.kind == deferralState {
		// A state run's stay is in its run tag, next to the marker.
		if r := runMarker.FindStringSubmatch(c.Body); r != nil {
			d.entry, _ = strconv.ParseInt(r[2], 10, 64)
		}
	}
	if d.label == noLabel {
		d.label = ""
	}
	return d, true
}

// commandDeferralMarker is the hidden marker of a deferred command: the agent, the reset time, the
// command (its verb, the issue it was written on and its comment), the ticket's stay in its state,
// and the ai/* label the command puts back when it ends (FR-29).
func commandDeferralMarker(lim *agent.UsageLimitError, cmd Command, entry int64, label string) string {
	if label != labelFailed && label != labelNeedsInput {
		label = noLabel // ai/deferred is the deferral's own label, never one to put back
	}
	var b strings.Builder
	if a := cmd.auto; a != nil {
		fmt.Fprintf(&b, "%suntil=%s agent=%s kind=%s pull=%d base=%s tip=%s entry=%d label=%s",
			usage.DeferredMarker, lim.ResetAt.UTC().Format(time.RFC3339), lim.Agent, deferralAuto, a.pull, a.base, a.tip, entry, label)
	} else {
		fmt.Fprintf(&b, "%suntil=%s agent=%s kind=%s verb=%s on=%d comment=%d entry=%d label=%s",
			usage.DeferredMarker, lim.ResetAt.UTC().Format(time.RFC3339), lim.Agent, deferralCommand, cmd.Verb, cmd.Number, cmd.CommentID, entry, label)
	}
	if lim.Unknown {
		b.WriteString(" unknown")
	}
	b.WriteString(" -->")
	return b.String()
}

// anyStay, as the entry of pendingDeferral, counts the state and fix deferrals of every stay of the
// ticket: the gate and the wake, which do not read the ticket's state. A deferral of an earlier stay
// still holds the gate until its reset, which the limit warrants, and no longer after it.
const anyStay = -1

// pendingDeferral returns the pending deferral of ticket number, whose comments are given: the
// newest one the bot wrote that no later run took up. A state run's is pending while its comment is
// the latest run record of its agent and entry; a fix round's while no fix-resume claim names it.
// Both count only while their stay is entry, the ticket's current one (stateEntry), or for any stay
// with anyStay: a ticket that left the stay never runs them again (EC-8), so they are retired.
func pendingDeferral(comments []forge.Comment, bot string, number, entry int64) (deferral, bool) {
	var found deferral
	ok := false
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		d, is := parseDeferral(c)
		if !is || !d.ofStay(entry) || !deferralPending(comments, bot, number, d) {
			continue
		}
		found, ok = d, true
	}
	return found, ok
}

// ofStay reports whether deferral d belongs to the ticket's stay entry (any stay for anyStay). A
// command deferral belongs to every stay: resumeCommand retires it when the ticket moved (whyMoved).
func (d deferral) ofStay(entry int64) bool {
	return d.command() || entry == anyStay || d.entry == entry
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
		runs := claimRecords(comments, bot, m[1], entry)
		return len(runs) > 0 && runs[len(runs)-1].comment.ID == d.comment.ID
	case deferralFix:
		tag := fmt.Sprintf(fixResumeFmt, number, d.entry, d.comment.ID)
		for _, c := range comments {
			if c.Author == bot && strings.Contains(c.Body, tag) {
				return false
			}
		}
		return true
	case deferralCommand, deferralAuto:
		return !d.superseded && !resumed(comments, bot, d.comment.ID)
	}
	return false
}

// resumed reports whether the bot claimed the run of the command deferred in comment id (TD-4).
func resumed(comments []forge.Comment, bot string, id int64) bool {
	tag := fmt.Sprintf(resumeTagFmt, id)
	for _, c := range comments {
		if c.Author == bot && strings.Contains(c.Body, tag) {
			return true
		}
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

// noteUndeferred records that this job took ai/deferred off ticket number, so the gate's listing may
// miss its pending deferral (held).
func (s *Service) noteUndeferred(number int64) {
	if s.undeferred == nil {
		s.undeferred = map[int64]bool{}
	}
	s.undeferred[number] = true
}

// held returns the reset time the run of an agent on ticket issue waits for, and whether it must wait:
// the gate's, or the ticket's own pending deferral. The gate's listing misses the ticket's own deferral
// when the run's path set ai/working, which removed ai/deferred, before the run reached the gate
// (FR-10, EC-8): the comments of a ticket this job took ai/deferred off are read too, once per job, and
// no other ticket's, so a job with no deferred ticket reads nothing more (NFR-2). A run `/ai retry`
// asked for is never held (FR-11). A ticket whose comments cannot be read is logged and its run is not
// held for it: the gate fails open.
func (s *Service) held(ctx context.Context, issue int64) (time.Time, bool) {
	if s.retried[issue] {
		return time.Time{}, false
	}
	if until, held := s.gate(ctx); held || !s.undeferred[issue] {
		return until, held
	}
	delete(s.undeferred, issue) // read once: a deferral this job writes reaches the gate in deferTicket
	comments, err := s.T.ListComments(ctx, issue)
	if err != nil {
		s.Log.Warn("cannot read the ticket's deferral; the run is not held for it", "issue", issue, "error", err)
		return s.gateUntil, false
	}
	if d, ok := pendingDeferral(comments, s.Bot, issue, anyStay); ok && d.until.After(s.gateUntil) {
		s.gateUntil = d.until // the ticket's label is gone: the job's later runs wait as well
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
		if d, ok := pendingDeferral(comments, bot, is.Number, anyStay); ok && d.until.After(latest) {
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
		d, pending := pendingDeferral(comments, bot, is.Number, anyStay)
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

// limitSpent reports whether a run the usage limit stopped spent something, so its comment records
// it: a run the gate held before it started spent nothing, and writes no record (A-6).
func limitSpent(lim *agent.UsageLimitError, res agent.Result) bool {
	return !lim.Gated || res.Turns > 0 || res.CostUSD > 0
}

// resetSentence says when the usage limit resets: its date and time in UTC, or that it is unknown and
// the time the engine takes instead (TD-7).
func resetSentence(lim *agent.UsageLimitError) string {
	return "It " + resetClause(lim) + "."
}

// resetClause is resetSentence without its subject: "resets at 2026-12-24 16:00 UTC".
func resetClause(lim *agent.UsageLimitError) string {
	if lim.Unknown {
		return fmt.Sprintf("resets at an unknown time, taken to be %s", agent.FormatReset(lim.ResetAt))
	}
	return fmt.Sprintf("resets at %s", agent.FormatReset(lim.ResetAt))
}

// limitReply answers a command the usage limit stopped that will not run again by itself (FR-22):
// `/ai ask` on a pull request or a line, or a command on a ticket that already has a pending deferral
// (waiting, TD-2). It gives the reset time and asks the person to post the command again after it.
func limitReply(agentName, verb string, lim *agent.UsageLimitError, waiting bool) string {
	why := "this command does not start again by itself"
	if waiting {
		why = "this ticket already has a run waiting for the reset, and holds one at a time, so this command does not start again by itself"
	}
	did := "stopped"
	if verb == "ask" {
		did = "could not answer"
	}
	return fmt.Sprintf("🕓 The `%s` agent %s: it reached the usage limit. %s Post `/ai %s` again after that time: %s.",
		agentName, did, resetSentence(lim), verb, why)
}

// stateEntry is the ticket's current stay in its workflow state (entryID), 0 when the repository or
// the ticket has no workflow state. A deferred command runs again only while it is the same (FR-15).
func (s *Service) stateEntry(ctx context.Context, is forge.Issue) (int64, error) {
	if s.States == nil {
		return 0, nil
	}
	_, st, ok := s.currentState(is)
	if !ok {
		return 0, nil
	}
	events, err := s.T.LabelEvents(ctx, is.Number)
	if err != nil {
		return 0, fmt.Errorf("label events of #%d: %w", is.Number, err)
	}
	return entryID(events, st.Label), nil
}

// commandDeferral decides whether a command the usage limit stopped on ticket may be deferred: not
// when the ticket already has a pending deferral (TD-2), nor when the ticket cannot be read, for one
// pending deferral per ticket (NFR-5). It returns the ticket's stay in its state, for the marker, and
// waiting when it may not because a deferral is pending (not because the ticket cannot be read).
func (s *Service) commandDeferral(ctx context.Context, is forge.Issue) (entry int64, ok, waiting bool) {
	comments, err := s.T.ListComments(ctx, is.Number)
	if err == nil {
		entry, err = s.stateEntry(ctx, is)
	}
	if err != nil {
		s.Log.Error("cannot read the ticket to defer a command; it is answered instead", "issue", is.Number, "error", err)
		return 0, false, false
	}
	if d, pending := pendingDeferral(comments, s.Bot, is.Number, entry); pending {
		s.Log.Info("command not deferred: the ticket already has a pending deferral", "issue", is.Number, "deferral", d.comment.ID)
		return 0, false, true
	}
	return entry, true, false
}

// supersedeCommand marks the pending command deferral of a ticket, if it has one, superseded by a
// state run or fix round deferred now (TD-2): it will not run again by itself, and its comment asks
// the person to post the command again after the reset. A failure is logged: the new deferral matters
// more.
func (s *Service) supersedeCommand(ctx context.Context, number int64) {
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		s.Log.Warn("cannot read the ticket's deferred command", "issue", number, "error", err)
		return
	}
	// Only a command deferral is looked for: with one pending per ticket, it is the newest pending one.
	d, ok := pendingDeferral(comments, s.Bot, number, anyStay)
	if !ok || !d.command() {
		return
	}
	note := fmt.Sprintf("⏭️ Another run of this ticket was deferred since and replaced this one, which will not start again by itself. Post `/ai %s` again after the usage limit resets.", d.verb)
	if err := s.editDeferral(ctx, d, true, note); err != nil {
		s.Log.Warn("cannot mark the deferred command superseded", "issue", number, "deferral", d.comment.ID, "error", err)
		return
	}
	s.Log.Info("deferred command superseded", "issue", number, "deferral", d.comment.ID, "verb", d.verb)
}

// editDeferral adds note to a command's deferral comment, and marks it superseded when asked. The
// comment keeps its markers, its record and its next-actions block.
func (s *Service) editDeferral(ctx context.Context, d deferral, supersede bool, note string) error {
	body := d.comment.Body
	if supersede {
		m := deferralTag.FindString(body)
		body = strings.Replace(body, m, strings.TrimSuffix(m, " -->")+" superseded -->", 1)
	}
	return s.T.EditComment(ctx, d.comment.ID, nextactions.Carry(body, nextactions.Strip(body)+"\n\n"+note))
}

// resumeCommands runs again the deferred commands that are due in this job (FR-13): the one of issue
// number, read from its comments, which are given, and the ones of the tickets `/ai retry` asked for
// (TD-5), whose comments are read. A ticket with no due command deferral costs no call (NFR-2).
// Nothing runs while the harness is paused (EC-11).
func (s *Service) resumeCommands(ctx context.Context, number int64, comments []forge.Comment) error {
	if s.Paused {
		return nil
	}
	tickets := []int64{number}
	for t := range s.retried {
		if t != number {
			tickets = append(tickets, t)
		}
	}
	slices.Sort(tickets)
	var errs []error
	for _, t := range tickets {
		if err := s.resumeCommand(ctx, t, number, comments); err != nil {
			errs = append(errs, fmt.Errorf("resume the deferred command of #%d: %w", t, err))
		}
	}
	return errors.Join(errs...)
}

// dueCommand returns the pending command deferral of ticket among its comments, if it is due: its reset
// time has passed, or `/ai retry` asked for it in this job.
func (s *Service) dueCommand(ticket int64, comments []forge.Comment) (deferral, bool) {
	// Any stay: deferredCommand retires a command deferral whose ticket moved.
	d, ok := pendingDeferral(comments, s.Bot, ticket, anyStay)
	if !ok || !d.command() || (d.until.After(s.now()) && !s.retried[ticket]) {
		return deferral{}, false
	}
	return d, true
}

// resumeCommand runs the pending command deferral of a ticket once, when the usage limit has reset or
// `/ai retry` asked for it: it checks the command and its author again, claims the run in a new
// comment (TD-4; the oldest claim wins), runs the command, which puts back the label the marker names
// (FR-29), and links the claim from the deferral comment, unless the claim was withdrawn. A ticket that moved since, or a command
// gone or no longer allowed, does not run (FR-15): its deferral is retired with a note. A command gone
// or no longer allowed still puts back its label; a ticket that moved keeps the labels of its new state.
// The comments of issue known, read when the job started, are given: a ticket with no due command
// deferral among them is not read again (NFR-2). Since the commands this job handled may have changed
// the deferral (a fix round deferred since supersedes it), the ticket is read again before it runs.
func (s *Service) resumeCommand(ctx context.Context, ticket, known int64, knownComments []forge.Comment) error {
	if ticket == known {
		if _, due := s.dueCommand(ticket, knownComments); !due {
			return nil
		}
	}
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	d, ok := s.dueCommand(ticket, comments)
	if !ok {
		return nil
	}
	is, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", ticket, err)
	}
	if !is.Open || is.HasLabel(labelPaused) {
		return nil // a closed ticket runs nothing; a paused one waits for `/ai resume`
	}
	if s.heldByOther(is) {
		s.logHeld(ticket, "verb", d.verb) // the deferral stays pending, as it is
		return nil
	}
	cmd, why, err := s.commandOf(ctx, is, d, comments)
	if err != nil {
		return err
	}
	if why != "" {
		s.Log.Info("deferred command not run", "issue", ticket, "deferral", d.comment.ID, "verb", d.verb, "reason", why)
		if why != whyMoved {
			// The command ends here: put back its label (FR-29). A ticket that moved keeps the labels of
			// its new state, whose run may be under way.
			s.setAgentLabel(ctx, ticket, d.label)
		}
		return s.editDeferral(ctx, d, true, fmt.Sprintf("⏭️ This command does not start again: %s. Post `/ai %s` again if it still applies.", why, d.verb))
	}
	var a agent.Agent
	text := fmt.Sprintf("%s The usage limit has reset: running `/ai resolve-conflicts` again… This comment will be replaced by the result. [Run log](%s)", claimPrefix, s.RunURL)
	if cmd.Verb == "ask" {
		if a, err = s.Agents.Agent("assistant"); err != nil {
			return err
		}
		a = cmd.Override.apply(a)
		text = fmt.Sprintf("⏳ The usage limit has reset: the `%s` agent is on it again. This comment will be replaced by the answer. [Run log](%s)\n\n%s", a.Name, s.RunURL, s.claimDetails(a, commandAfterCancel(cmd.Verb)))
	}
	body := replyBody(cmd, text)
	if cmd.auto != nil {
		// The claim starts with the prefix, as every placeholder the sweep reads (failClaim).
		body = text + "\n\n" + cmd.auto.line() + "\n\n" + cmd.marker()
	}
	claim, won, err := s.claimResume(ctx, ticket, cmd, body)
	if err != nil || !won {
		return err
	}
	if stands, err := s.claimStands(ctx, ticket, claim.ID, "verb", cmd.Verb); err != nil || !stands {
		return err
	}
	s.Log.Info("deferred command resumed", "issue", ticket, "deferral", d.comment.ID, "verb", cmd.Verb, "claim", claim.ID, "retry", s.retried[ticket], "auto", cmd.auto != nil)
	label := d.label
	if cmd.Verb == "ask" {
		err = s.answer(ctx, ticket, cmd, a, claim, &label)
	} else if err = s.resolveClaimed(ctx, cmd.Number, cmd, claim, &label); err != nil {
		// resolveClaimed withdrew the claim on a forge error, so the deferral is pending again: link nothing.
		return err
	}
	// The deferral links its claim once the run is over, so it never links a claim that was withdrawn.
	if lerr := s.editDeferral(ctx, d, false, fmt.Sprintf("▶️ This command ran again in [a new comment](#issuecomment-%d).", claim.ID)); lerr != nil {
		s.Log.Warn("cannot link the deferral to its run", "issue", ticket, "deferral", d.comment.ID, "error", lerr)
	}
	return err
}

// whyMoved is why a deferred command does not run when its ticket left the stay it was deferred in.
const whyMoved = "the ticket moved since it was deferred"

// deferredCommand reads the command of a command deferral again from the issue it was written on,
// with its flags, and checks that it may still run: the ticket is in the same stay in its state, the
// comment is still that command, and its author may still command agents. why says why not.
func (s *Service) deferredCommand(ctx context.Context, is forge.Issue, d deferral, comments []forge.Comment) (cmd Command, why string, err error) {
	entry, err := s.stateEntry(ctx, is)
	if err != nil {
		return Command{}, "", err
	}
	if entry != d.entry {
		return Command{}, whyMoved, nil
	}
	if d.on != is.Number {
		if comments, err = s.T.ListComments(ctx, d.on); err != nil {
			return Command{}, "", fmt.Errorf("list comments of #%d: %w", d.on, err)
		}
	}
	var c forge.Comment
	for _, x := range comments {
		if x.ID == d.cmdComment {
			c = x
		}
	}
	verb, args, ok := ParseCommand(c.Body)
	if c.ID == 0 || !ok || verb != d.verb {
		return Command{}, "its comment was deleted or changed", nil
	}
	may, err := s.mayCommand(ctx, c.Author)
	if err != nil {
		return Command{}, "", err
	}
	if !may {
		return Command{}, fmt.Sprintf("@%s may no longer command agents here", c.Author), nil
	}
	cmd = Command{CommentID: c.ID, Author: c.Author, Verb: verb, Args: args, Number: d.on, resume: fmt.Sprintf(resumeTagFmt, d.comment.ID)}
	if o, rest, err := s.parseOverride(args); err == nil {
		o.Budget = 0 // recorded when the command first ran
		cmd.Args, cmd.Override = rest, o
	}
	return cmd, "", nil
}

// deferredAuto rebuilds the automatic run of a kind=auto deferral (TD-7 of #569) and checks that it
// may still run: the ticket is in the same stay, in a state that reviews work, and under `auto`. There
// is no command comment nor author to check. It writes no new record: the deferral keeps it.
func (s *Service) deferredAuto(ctx context.Context, is forge.Issue, d deferral) (cmd Command, why string, err error) {
	entry, err := s.stateEntry(ctx, is)
	if err != nil {
		return Command{}, "", err
	}
	if entry != d.entry {
		return Command{}, whyMoved, nil
	}
	if w, st, ok := s.currentState(is); !ok || !nextactions.ReviewsWork(w, st) {
		return Command{}, "the ticket is no longer in a state that reviews work", nil
	}
	auto, err := s.isAuto(ctx, is.Number)
	if err != nil {
		return Command{}, "", fmt.Errorf("involvement level of #%d: %w", is.Number, err)
	}
	if !auto {
		return Command{}, "its involvement level is no longer `auto`", nil
	}
	return Command{Verb: resolveVerb, Number: is.Number, auto: d.auto, resume: fmt.Sprintf(resumeTagFmt, d.comment.ID)}, "", nil
}

// claimResume posts the claim of a deferred command run again, and keeps it only if it is the oldest
// claim of that deferral (TD-4): another job may resume it at the same time.
func (s *Service) claimResume(ctx context.Context, ticket int64, cmd Command, body string) (forge.Comment, bool, error) {
	mine, err := s.T.Comment(ctx, ticket, body)
	if err != nil {
		return forge.Comment{}, false, fmt.Errorf("claim the deferred command %d: %w", cmd.CommentID, err)
	}
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return forge.Comment{}, false, fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	for _, c := range comments {
		if c.Author == s.Bot && c.ID < mine.ID && strings.Contains(c.Body, cmd.resume) {
			s.Log.Info("another run resumed the deferred command first", "issue", ticket, "command", cmd.CommentID)
			return mine, false, s.T.DeleteComment(ctx, mine.ID)
		}
	}
	return mine, true, nil
}
