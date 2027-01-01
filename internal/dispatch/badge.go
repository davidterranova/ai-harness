package dispatch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// splitMessageText is what every split message of a ticket contains (see approve).
const splitMessageText = "✅ Approved and split into"

// agentStates says in words what each exclusive `ai/*` label means, for a part's badge (FR-4).
var agentStates = []struct{ label, text string }{
	{labelWorking, "⚙️ agent working"},
	{labelNeedsInput, "❓ waiting for input"},
	{labelFailed, "❌ run failed"},
	{labelPaused, "⏸️ paused"},
	{labelDeferred, "⏳ deferred"},
	{labelQueued, "🕐 waiting for a runner"},
}

var (
	// partLine is a line of a split message that names a part: "- #8 title [badge]".
	partLine = regexp.MustCompile(`^- #(\d+)(\s.*)?$`)
	// waitRef is a blocker in a badge, as forge.Blocker writes it.
	waitRef = `(?:(?:[\w.-]+/[\w.-]+)?#\d+|` + regexp.QuoteMeta(forge.UnreadBlocker) + `)`
	// badgeSuffix is a badge at the end of a line, as partBadge writes it.
	badgeSuffix = regexp.MustCompile(` (?:🟡|✅|⚫) \*\*[^*]+\*\*(?: (?:⚙️ agent working|❓ waiting for input|❌ run failed|⏸️ paused|⏳ deferred|🕐 waiting for a runner))?(?: ⏳ waits for ` + waitRef + `(?:, ` + waitRef + `)*)?$`)
)

// partBadge is the Markdown badge of a part: an emoji and its column in bold, then the agent's state
// of an open part, then the open issues it waits for (FR-16). A closed part is Done in its workflow's
// closed state, Closed otherwise.
func partBadge(cat workflow.Catalog, is forge.Issue, waits forge.Blockers) string {
	w, st, ok := stateOf(cat, is)
	if !is.Open {
		if ok && st.ID == w.ClosedState {
			return "✅ **Done**"
		}
		return "⚫ **Closed**"
	}
	column := "Open"
	if ok {
		column = st.Column
	}
	badge := "🟡 **" + column + "**"
	for _, a := range agentStates {
		if is.HasLabel(a.label) {
			badge += " " + a.text
			break
		}
	}
	if len(waits) > 0 {
		badge += " ⏳ waits for " + waits.String()
	}
	return badge
}

// waitsFor returns the open issues a part waits for: those that block it while it is open in a state
// that `/ai start` moves it out of. A failure is logged, and the badge shows no wait.
func (b SplitBadges) waitsFor(ctx context.Context, parent int64, p forge.Issue) forge.Blockers {
	w, st, ok := stateOf(b.Catalog, p)
	if !ok || !nextactions.StartWaits(p, w, st) {
		return nil
	}
	open, err := nextactions.OpenBlockers(ctx, b.T, p.Number)
	if err != nil {
		b.log().Warn("cannot read the blockers for the split badges", "issue", parent, "part", p.Number, "error", err)
		return nil
	}
	return open
}

// withBadges sets the badge of each line of a split message that names one of the parts, and keeps
// every other line as it is.
func withBadges(body string, badges map[int64]string) string {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		text, cr := strings.CutSuffix(line, "\r")
		m := partLine.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		n, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			continue
		}
		badge, ok := badges[n]
		if !ok {
			continue
		}
		text = badgeSuffix.ReplaceAllString(text, "") + " " + badge
		if cr {
			text += "\r"
		}
		lines[i] = text
	}
	return strings.Join(lines, "\n")
}

// SplitBadges keeps the part lines of the split messages of a ticket in step with the parts.
type SplitBadges struct {
	T       Forge
	Catalog workflow.Catalog
	// Bot is the login of the harness account; only its comments are split messages.
	Bot string
	// Log may be nil.
	Log *slog.Logger
}

func (b SplitBadges) log() *slog.Logger {
	if b.Log == nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return b.Log
}

// AfterChange refreshes the split messages of the parent of an issue that changed. An issue that is
// no part changes nothing. A failure is logged and never returned: the next event or the next
// reconcile tries again.
func (b SplitBadges) AfterChange(ctx context.Context, number int64) {
	parent, err := b.T.PartOf(ctx, number)
	if errors.Is(err, forge.ErrNotFound) {
		return
	}
	if err != nil {
		b.log().Warn("cannot find the parent for the split badges", "issue", number, "error", err)
		return
	}
	b.refresh(ctx, number, parent)
}

// Reconcile refreshes the split messages of the parent of every open issue and of every issue closed
// since the given time, each parent once.
func (b SplitBadges) Reconcile(ctx context.Context, closedSince time.Time) {
	open, err := b.T.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		b.log().Warn("cannot list open issues for the split badges", "error", err)
		return
	}
	closed, err := b.T.ListIssues(ctx, forge.ListFilter{Open: false, Since: closedSince})
	if err != nil {
		b.log().Warn("cannot list closed issues for the split badges", "error", err)
		closed = nil
	}
	done := map[int64]bool{}
	for _, is := range append(open, closed...) {
		parent, err := b.T.PartOf(ctx, is.Number)
		if errors.Is(err, forge.ErrNotFound) {
			continue
		}
		if err != nil {
			b.log().Warn("cannot find the parent for the split badges", "issue", is.Number, "error", err)
			continue
		}
		if done[parent] {
			continue
		}
		done[parent] = true
		b.refresh(ctx, is.Number, parent)
	}
}

// refresh brings the split messages of parent up to date; part is the issue that led here.
func (b SplitBadges) refresh(ctx context.Context, part, parent int64) {
	pis, err := b.T.GetIssue(ctx, parent)
	if errors.Is(err, forge.ErrNotFound) {
		return
	}
	if err != nil {
		b.log().Warn("cannot read the parent for the split badges", "issue", parent, "part", part, "error", err)
		return
	}
	if pis.HasLabel(labelIgnore) {
		return
	}
	comments, err := b.T.ListComments(ctx, parent)
	if err != nil {
		b.log().Warn("cannot list comments for the split badges", "issue", parent, "part", part, "error", err)
		return
	}
	var messages []forge.Comment
	for _, c := range comments {
		if c.Author == b.Bot && strings.Contains(c.Body, splitMessageText) {
			messages = append(messages, c)
		}
	}
	if len(messages) == 0 {
		return
	}
	parts, err := b.T.ListParts(ctx, parent)
	if err != nil {
		b.log().Warn("cannot list the parts for the split badges", "issue", parent, "part", part, "error", err)
		return
	}
	badges := make(map[int64]string, len(parts))
	for _, p := range parts {
		badges[p.Number] = partBadge(b.Catalog, p, b.waitsFor(ctx, parent, p))
	}
	for _, c := range messages {
		body := withBadges(c.Body, badges)
		if body == c.Body {
			continue
		}
		if err := b.T.EditComment(ctx, c.ID, body); err != nil {
			b.log().Warn("cannot edit the split message", "issue", parent, "part", part, "comment", c.ID, "error", fmt.Errorf("edit comment %d: %w", c.ID, err))
			continue
		}
		b.log().Info("split message badges updated", "issue", parent, "comment", c.ID)
	}
}
