package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
)

var (
	hiddenMarker = regexp.MustCompile(`<!-- ai-harness:[^>]*-->`)
	runLogLink   = regexp.MustCompile(`\[Run log\]\(([^)]+)\)`)
)

// claimPrefix starts the placeholder comment a run posts before its agent starts.
const claimPrefix = "⏳"

// SweepStale fails the runs that never reported. When the runner kills a job (its time limit, a
// lost runner), the engine cannot edit its placeholder: the issue keeps ai/working and a "working"
// comment for good. An issue whose ai/working is older than maxAge gets ai/failed instead, and its
// last placeholder says what happened. Open pull requests follow the same rule. It returns how many it swept.
// A non-nil next adds the "Next possible actions" block to the failure comment and brings the
// description block up to date.
func SweepStale(ctx context.Context, t tracker.Tracker, bot string, now time.Time, maxAge time.Duration, next *NextActions) (int, error) {
	issues, err := t.ListIssues(ctx, tracker.ListFilter{Open: true})
	if err != nil {
		return 0, fmt.Errorf("list open issues: %w", err)
	}
	// ListIssues never returns pull requests: a pull request is an issue for its labels and
	// comments, so each open one is fetched as an issue.
	pulls, err := t.ListPullRequests(ctx)
	if err != nil {
		return 0, fmt.Errorf("list open pull requests: %w", err)
	}
	for _, pr := range pulls {
		is, err := t.GetIssue(ctx, pr.Number)
		if err != nil {
			return 0, fmt.Errorf("get pull request #%d: %w", pr.Number, err)
		}
		issues = append(issues, is)
	}
	var failedID int64
	swept := 0
	for _, is := range issues {
		if !is.HasLabel(labelWorking) {
			continue
		}
		events, err := t.LabelEvents(ctx, is.Number)
		if err != nil {
			return swept, fmt.Errorf("label events of #%d: %w", is.Number, err)
		}
		var since time.Time
		for _, e := range events {
			if e.Added && e.Label == labelWorking {
				since = e.CreatedAt
			}
		}
		if since.IsZero() || now.Sub(since) < maxAge {
			continue
		}
		if err := failClaim(ctx, t, bot, is.Number, since, failedBlock(next, is)); err != nil {
			return swept, err
		}
		if failedID == 0 {
			if failedID, err = labelID(ctx, t, labelFailed); err != nil {
				return swept, err
			}
		}
		if err := t.AddIssueLabels(ctx, is.Number, []int64{failedID}); err != nil { // ai/* is exclusive: replaces ai/working
			return swept, fmt.Errorf("label #%d: %w", is.Number, err)
		}
		if next != nil {
			next.Sync(ctx, t, is.Number)
		}
		swept++
	}
	return swept, nil
}

// failedBlock is the block for an issue the sweep is about to mark ai/failed: its labels as they will
// be, since the comment is rewritten before the label is set. It is empty without a builder.
func failedBlock(next *NextActions, is tracker.Issue) string {
	if next == nil {
		return ""
	}
	labels := make([]string, 0, len(is.Labels)+1)
	for _, l := range is.Labels {
		if !strings.HasPrefix(l, agentPrefix) { // the ai/* labels are one exclusive scope
			labels = append(labels, l)
		}
	}
	is.Labels = append(labels, labelFailed)
	block, _ := next.Block(is, 0, false)
	return block
}

// failClaim rewrites the issue's last placeholder, keeping its hidden markers so the run or the
// command still counts as handled. A non-empty block is added to the comment.
func failClaim(ctx context.Context, t tracker.Tracker, bot string, number int64, since time.Time, block string) error {
	comments, err := t.ListComments(ctx, number)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", number, err)
	}
	for i := len(comments) - 1; i >= 0; i-- {
		c := comments[i]
		if c.Author != bot || !strings.HasPrefix(strings.TrimSpace(c.Body), claimPrefix) {
			continue
		}
		next := "Post the command again to retry."
		if runMarker.MatchString(c.Body) {
			next = "Comment `/ai retry` to run it again."
		}
		log := ""
		if m := runLogLink.FindStringSubmatch(c.Body); m != nil {
			log = fmt.Sprintf(" [Run log](%s).", m[1])
		}
		body := fmt.Sprintf("⚠️ **This run never reported.** It has been working since %s UTC: its job most likely hit the runner's time limit or lost its runner.%s %s\n\n%s",
			since.UTC().Format("2006-01-02 15:04"), log, next, strings.Join(hiddenMarker.FindAllString(c.Body, -1), "\n"))
		return t.EditComment(ctx, c.ID, nextactions.AppendTo(body, block))
	}
	return nil // no placeholder: the label alone was left behind
}

func labelID(ctx context.Context, t tracker.Tracker, name string) (int64, error) {
	labels, err := t.ListLabels(ctx)
	if err != nil {
		return 0, err
	}
	for _, l := range labels {
		if l.Name == name {
			return l.ID, nil
		}
	}
	return 0, fmt.Errorf("label %s: %w", name, tracker.ErrNotFound)
}
