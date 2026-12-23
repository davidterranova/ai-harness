package dispatch

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// Once a round posts a new CI handoff in a comment, each earlier handoff of the pull request it
// replaces, in whole or in part, gets a visible line naming the handoffs that now hold the change of
// its files (cihandoff.ReplacedLine). What is replaced comes from the handoffs alone (cihandoff.Read):
// the line is for people, no decision reads it. Only the harness's texts are edited, a failure only
// logs, and the patch and the marker of an edited text stay byte-exact.

// errOverwritten is a write that concurrent writes dropped dismissWrites times.
var errOverwritten = errors.New("the text was overwritten by concurrent writes")

// writeChecked writes a text of the harness (a comment, or the description of pull request pull when
// commentID is 0) from a read made right before the write, then reads it back. build gives the new text
// from a read, the same text when nothing is left to write. When the read-back still needs a write (a
// concurrent write dropped this one), it writes again from the read-back, at most dismissWrites times
// in all; then it fails with errOverwritten. wrote tells whether a write was made.
func (s *Service) writeChecked(ctx context.Context, pull, commentID int64, build func(string) (string, error)) (wrote bool, err error) {
	cur, err := s.readText(ctx, pull, commentID)
	if err != nil {
		return false, err
	}
	for writes := 0; ; writes++ {
		next, err := build(cur)
		if err != nil || next == cur {
			return wrote, err
		}
		if writes == dismissWrites {
			return wrote, fmt.Errorf("write a text of #%d: %w", pull, errOverwritten)
		}
		if err := s.editText(ctx, pull, commentID, next); err != nil {
			return wrote, err
		}
		wrote = true
		if cur, err = s.readText(ctx, pull, commentID); err != nil {
			return wrote, err
		}
	}
}

// markReplaced edits each earlier text of the harness on pr whose handoff the handoff of posted, a
// comment the engine just posted, replaces in whole or in part, and that no person applied or
// dismissed. Failures are logged, never returned: the round's outcome does not depend on them.
func (s *Service) markReplaced(ctx context.Context, ticket int64, pr forge.PullRequest, posted forge.Comment) {
	warn := func(msg string, err error) {
		s.Log.Warn(msg, "issue", ticket, "pull", pr.Number, "error", err)
	}
	is, err := s.T.GetIssue(ctx, pr.Number)
	if err != nil {
		warn("cannot read the pull request to mark replaced CI handoffs", err)
		return
	}
	comments, err := s.T.ListComments(ctx, pr.Number)
	if err != nil {
		warn("cannot read the comments to mark replaced CI handoffs", err)
		return
	}
	pr.Body = is.Body
	hs := cihandoff.Read(nextactions.BotTexts(pr, comments, s.Bot))
	for _, h := range hs {
		if h.Text.CommentID == posted.ID || h.Settled() || !replacedBy(h, hs, posted.ID) {
			continue
		}
		s.writeReplaced(ctx, ticket, pr.Number, h, hs)
	}
}

// replacedBy tells whether a file of h has its current change in a handoff of the comment id.
func replacedBy(h cihandoff.Handoff, hs []cihandoff.Handoff, id int64) bool {
	for _, r := range h.Replaced {
		if hs[r.By].Text.CommentID == id {
			return true
		}
	}
	return false
}

// writeReplaced puts the replaced line of h, one of hs, into its text. Each write is built from a
// fresh read, and only while that read still shows h, unsettled.
func (s *Service) writeReplaced(ctx context.Context, ticket, pull int64, h cihandoff.Handoff, hs []cihandoff.Handoff) {
	line := cihandoff.ReplacedLine(h, hs)
	var by []string
	for _, r := range h.Replaced {
		d := hs[r.By].Digest
		if d == "" {
			d = "too large"
		}
		by = append(by, r.File+"="+d)
	}
	digest := h.Digest
	if digest == "" {
		digest = "too large"
	}
	ordinal := ordinalIn(h, hs)
	wrote, err := s.writeChecked(ctx, pull, h.Text.CommentID, func(cur string) (string, error) {
		fresh, ok := sameHandoff(cur, h, ordinal)
		if !ok || fresh.Settled() {
			return cur, nil
		}
		fresh.Latest, fresh.Replaced = h.Latest, h.Replaced
		return cihandoff.ReplacedText(cur, fresh, line), nil
	})
	attrs := []any{"issue", ticket, "pull", pull, "digest", digest, "replaced_by", by}
	switch {
	case err != nil:
		s.Log.Warn("cannot mark a CI handoff as replaced", append(attrs, "error", err)...)
	case wrote:
		s.Log.Info("marked a CI handoff as replaced", attrs...)
	}
}

// ordinalIn is the position of h among the handoffs of its own text.
func ordinalIn(h cihandoff.Handoff, hs []cihandoff.Handoff) int {
	n := 0
	for _, o := range hs {
		if o.Text.CommentID == h.Text.CommentID {
			if o.MarkEnd == h.MarkEnd {
				return n
			}
			n++
		}
	}
	return -1
}

// sameHandoff finds h in a fresh read of its text: the handoff at the same position, with the same
// marker and the same patch.
func sameHandoff(body string, h cihandoff.Handoff, ordinal int) (cihandoff.Handoff, bool) {
	fresh := cihandoff.Read([]cihandoff.Text{{Body: body, CommentID: h.Text.CommentID, Where: h.Text.Where}})
	if ordinal < 0 || ordinal >= len(fresh) {
		return cihandoff.Handoff{}, false
	}
	f := fresh[ordinal]
	if f.Digest != h.Digest || f.Patch != h.Patch || !reflect.DeepEqual(f.Entries, h.Entries) {
		return cihandoff.Handoff{}, false
	}
	return f, true
}
