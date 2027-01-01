package nextactions

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// LabelQueued says that an agent run is due on a ticket and waits for a runner (#711).
const LabelQueued = "ai/queued"

// queuedMarker records, inside the block of a description, the label that ai/queued replaced and the
// ticket's status label at that time (TD-3 of #711).
var queuedMarker = regexp.MustCompile(`<!-- ai-harness:queued over=(\S+) state=(\S+) -->\n?`)

// errNoBlock is returned when a description has no block to keep a record in.
var errNoBlock = errors.New("the description has no next-actions block")

// readQueued reads the queued marker of a description's block.
func readQueued(body string) (over, state string, ok bool) {
	block, found := Current(body)
	if !found {
		return "", "", false
	}
	m := queuedMarker.FindStringSubmatch(block)
	if m == nil || (m[1] != LabelNeedsInput && m[1] != LabelFailed) {
		return "", "", false // ai/queued replaces no other label
	}
	return m[1], m[2], true
}

// withQueued is the block with the queued marker for over and state as its only one; an empty over
// leaves the block without a marker.
func withQueued(block, over, state string) string {
	block = queuedMarker.ReplaceAllString(block, "")
	if over == "" {
		return block
	}
	return strings.TrimSuffix(block, End) + fmt.Sprintf("<!-- ai-harness:queued over=%s state=%s -->\n", over, state) + End
}

// keepQueued carries the queued marker of the issue's description into the block that replaces the
// one it is in, while the ticket has ai/queued or the recorded label. Otherwise the marker goes.
func keepQueued(is forge.Issue, block string) string {
	over, state, ok := readQueued(is.Body)
	if !ok || (!is.HasLabel(LabelQueued) && !is.HasLabel(over)) {
		return block
	}
	return withQueued(block, over, state)
}

// RecordQueued records in the description's block that ai/queued is about to replace the label over, on
// a ticket with the status label state. An empty over clears an older record. It writes only when the
// description changes, and fails when over cannot be recorded.
func RecordQueued(ctx context.Context, t forge.Issues, number int64, over, state string) error {
	err := editBlock(ctx, t, number, func(block string) string { return withQueued(block, over, state) })
	if over == "" && errors.Is(err, errNoBlock) {
		return nil
	}
	return err
}

// editBlock changes the block of an issue's description, read right before, and writes only a difference. It is
// errNoBlock when the description has no block.
func editBlock(ctx context.Context, t forge.Issues, number int64, edit func(block string) string) error {
	is, err := t.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("read the description of #%d: %w", number, err)
	}
	block, ok := Current(is.Body)
	if !ok {
		return fmt.Errorf("description of #%d: %w", number, errNoBlock)
	}
	body, err := Apply(is.Body, edit(block))
	if err != nil {
		return fmt.Errorf("description of #%d: %w", number, err)
	}
	if body == is.Body {
		return nil
	}
	if err := t.EditIssueBody(ctx, number, body); err != nil {
		return fmt.Errorf("write the description of #%d: %w", number, err)
	}
	return nil
}

// QueuedOver is the label that ai/queued replaced on a ticket that still has it, "" when it replaced
// none or the ticket has moved to another state since.
func QueuedOver(is forge.Issue) string {
	over, state, ok := readQueued(is.Body)
	if !ok || !is.HasLabel(LabelQueued) || !is.HasLabel(state) {
		return ""
	}
	return over
}

// BeforeQueue is the ticket with its labels as they were before the queue (TD-4 of #711): ai/queued is
// replaced by the label it replaced, or removed. What decides on ai/needs-input or ai/failed reads them
// through it; what shows the ticket's state reads the real labels.
func BeforeQueue(is forge.Issue) forge.Issue {
	if !is.HasLabel(LabelQueued) {
		return is
	}
	over := QueuedOver(is)
	is.Labels = slices.DeleteFunc(slices.Clone(is.Labels), func(l string) bool { return l == LabelQueued })
	if over != "" {
		is.Labels = append(is.Labels, over)
	}
	return is
}
