package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// A handoff (handoff.go) is easy to miss: the pull request merges cleanly without the CI changes,
// and its ticket closes as done (ai-harness-scratch#48, #50). When a ticket closes, HandoffCheck
// looks at the pull requests merged for it and says so on the ticket if a CI change they handed
// over is not on the default branch.

var (
	// indexLine is the blob line of a patch made with --full-index.
	indexLine = regexp.MustCompile(`(?m)^index ([0-9a-f]{40})\.\.([0-9a-f]{40})`)
	// unappliedMarker is on the ticket comment that reports the CI changes of a pull request as not
	// applied, so a ticket closed again is not told twice.
	unappliedMarker = "<!-- ai-harness:ci-unapplied #%d -->"
)

// entries are the blobs of each handed-over path, read from its patch. A path whose patch has no
// blob line (a mode change only) is left out: there is no content to look for.
func (c ciChanges) entries() []cihandoff.Entry {
	var out []cihandoff.Entry
	for _, p := range c.paths() {
		if m := indexLine.FindStringSubmatch(c[p]); m != nil {
			out = append(out, cihandoff.Entry{Path: p, From: m[1], To: m[2]})
		}
	}
	return out
}

// handoffMarker is the hidden, machine-readable list of the handed-over paths. encoding/json
// escapes < and >, so no path can close the comment.
func handoffMarker(c ciChanges) string {
	raw, _ := json.Marshal(c.entries()) // a slice of plain structs always marshals
	return "<!-- ai-harness:ci-handoff " + string(raw) + " -->"
}

// HandoffCheck reports, on a ticket that closed, the CI changes handed over in its merged pull
// requests that never reached the default branch. It is safe to run any number of times.
type HandoffCheck struct {
	T Forge
	// Bot is the harness account: only its handoffs count.
	Bot string
	// Log may be nil.
	Log *slog.Logger
}

func (h HandoffCheck) log() *slog.Logger {
	if h.Log == nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return h.Log
}

// AfterClose checks the issue if it is a closed ticket; anything else changes nothing.
func (h HandoffCheck) AfterClose(ctx context.Context, number int64) error {
	is, err := h.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", number, err)
	}
	if is.Open || is.IsPull {
		return nil
	}
	merged, err := h.T.ListMergedPullRequests(ctx)
	if err != nil {
		return fmt.Errorf("list merged pull requests: %w", err)
	}
	var told []forge.Comment
	base := ""
	var tree *cihandoff.Tree
	for _, pr := range merged {
		if n, ok := LinkedIssue(pr); !ok || n != number || !strings.EqualFold(pr.Author, h.Bot) {
			continue // a person's pull request hands nothing over
		}
		if told == nil {
			if told, err = h.T.ListComments(ctx, number); err != nil {
				return fmt.Errorf("list comments of #%d: %w", number, err)
			}
			if base, err = h.T.DefaultBranch(ctx); err != nil {
				return err
			}
			tree = DefaultTree(h.T, base)
		}
		if h.saidOn(told, pr.Number) {
			continue
		}
		missing, err := h.unapplied(ctx, pr, tree)
		if err != nil {
			return err
		}
		if len(missing) == 0 {
			continue
		}
		if _, err := h.T.Comment(ctx, number, unappliedComment(pr, base, missing)); err != nil {
			return fmt.Errorf("comment on #%d: %w", number, err)
		}
		h.log().Warn("merged without its CI changes", "issue", number, "pull", pr.Number, "paths", missing)
	}
	return nil
}

// saidOn tells whether the bot already reported the pull request's CI changes on the ticket.
func (h HandoffCheck) saidOn(comments []forge.Comment, pr int64) bool {
	marker := fmt.Sprintf(unappliedMarker, pr)
	for _, c := range comments {
		if strings.EqualFold(c.Author, h.Bot) && strings.Contains(c.Body, marker) {
			return true
		}
	}
	return false
}

// unapplied lists the paths of the pull request's waiting handoffs that the default branch does not
// hold (cihandoff.Waiting). The description holds the first handoff and the bot's comments the later
// ones; a later handoff of a path replaces the earlier.
func (h HandoffCheck) unapplied(ctx context.Context, pr forge.PullRequest, tree *cihandoff.Tree) ([]string, error) {
	comments, err := h.T.ListComments(ctx, pr.Number)
	if err != nil {
		return nil, fmt.Errorf("list comments of #%d: %w", pr.Number, err)
	}
	texts := BotTexts(pr, comments, h.Bot)
	waiting, err := cihandoff.Waiting(ctx, cihandoff.Read(texts), tree)
	if err != nil {
		return nil, err
	}
	var missing []string
	seen := map[string]bool{}
	for _, w := range waiting {
		for _, p := range w.Unapplied {
			if !seen[p] {
				seen[p] = true
				missing = append(missing, p)
			}
		}
	}
	return missing, nil
}

// BotTexts are the texts of a pull request the harness account wrote, in thread order: its
// description when the harness opened it, then its comments by id.
func BotTexts(pr forge.PullRequest, comments []forge.Comment, bot string) []cihandoff.Text {
	var texts []cihandoff.Text
	if strings.EqualFold(pr.Author, bot) {
		texts = append(texts, cihandoff.Text{Body: pr.Body, Where: "the description"})
	}
	sorted := append([]forge.Comment(nil), comments...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	for _, c := range sorted {
		if strings.EqualFold(c.Author, bot) {
			texts = append(texts, cihandoff.Text{Body: c.Body, CommentID: c.ID, Where: fmt.Sprintf("[a comment](%s#issuecomment-%d)", pr.URL, c.ID)})
		}
	}
	return texts
}

// DefaultTree is the default branch of a repository, read through the forge, each path once.
func DefaultTree(files interface {
	FileContent(ctx context.Context, branch, path string) (content, sha string, err error)
}, branch string) *cihandoff.Tree {
	return cihandoff.NewTree(func(ctx context.Context, p string) (cihandoff.File, error) {
		content, sha, err := files.FileContent(ctx, branch, p)
		switch {
		case errors.Is(err, forge.ErrNotFound):
			return cihandoff.File{}, nil
		case err != nil:
			return cihandoff.File{}, fmt.Errorf("read %s on %s: %w", p, branch, err)
		}
		return cihandoff.File{Content: content, SHA: sha, Found: true}, nil
	})
}

func unappliedComment(pr forge.PullRequest, base string, missing []string) string {
	return fmt.Sprintf("⚠️ **CI changes not applied.** %s closed this ticket, but the CI changes the agent handed over in it are not on `%s`: %s. The ticket's change is not complete without them.\n\nApply the patch under **CI changes for you to apply** in %s (its description, or the harness's latest comment on it) in a pull request of your own.\n\n%s",
		fmt.Sprintf("#%d", pr.Number), base, quoteAll(missing), pr.URL, fmt.Sprintf(unappliedMarker, pr.Number))
}
