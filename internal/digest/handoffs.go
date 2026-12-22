package digest

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The CI changes merged pull requests handed over and that never reached the default branch: the
// rest of the change may fail without them. Every merged pull request counts, whatever its merge
// date; the rule for "applied" is cihandoff's.

// HandoffEntry is a CI handoff of a merged pull request that waits for a human.
type HandoffEntry struct {
	Number     int64
	Title, URL string
	// Files are the files the default branch lacks the change to.
	Files []string
	// Digest is empty for a handoff too large to show.
	Digest string
	// Where says where the patch is, in Markdown: the description, or a link to a comment.
	Where string
}

// HandoffError is a merged pull request whose handoffs could not be read; Number is 0 when the
// merged pull requests or the default branch could not be read at all.
type HandoffError struct {
	Number     int64
	Title, URL string
	Err        error
}

// handoffSource is what the list reads: the per-run cache for the pull requests and their comments,
// the source for the default branch.
type handoffSource interface {
	ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error)
	ListComments(ctx context.Context, number int64) ([]forge.Comment, error)
}

// waitingHandoffs lists the waiting handoffs of every merged pull request, by number. A pull request
// that cannot be read becomes an error entry, and the others are still listed.
func waitingHandoffs(ctx context.Context, prs handoffSource, src Source, bot string) ([]HandoffEntry, []HandoffError) {
	merged, err := prs.ListMergedPullRequests(ctx)
	if err != nil {
		return nil, []HandoffError{{Err: fmt.Errorf("list merged pull requests: %w", err)}}
	}
	merged = append([]forge.PullRequest(nil), merged...)
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].Number < merged[j].Number })
	var tree *cihandoff.Tree
	var out []HandoffEntry
	var errs []HandoffError
	for _, pr := range merged {
		comments, err := prs.ListComments(ctx, pr.Number)
		if err != nil {
			errs = append(errs, HandoffError{Number: pr.Number, Title: pr.Title, URL: pr.URL, Err: fmt.Errorf("list comments of #%d: %w", pr.Number, err)})
			continue
		}
		hs := cihandoff.Read(nextactions.BotTexts(pr, comments, bot))
		if len(hs) == 0 {
			continue
		}
		if tree == nil {
			base, err := src.DefaultBranch(ctx)
			if err != nil {
				return out, append(errs, HandoffError{Err: fmt.Errorf("read the default branch: %w", err)})
			}
			tree = nextactions.DefaultTree(src, base)
		}
		waiting, err := cihandoff.Waiting(ctx, hs, tree)
		if err != nil {
			errs = append(errs, HandoffError{Number: pr.Number, Title: pr.Title, URL: pr.URL, Err: err})
			continue
		}
		for _, w := range waiting {
			out = append(out, HandoffEntry{Number: pr.Number, Title: pr.Title, URL: pr.URL, Files: w.Unapplied, Digest: w.Digest, Where: w.Text.Where})
		}
	}
	return out, errs
}

// renderHandoffs writes the waiting handoffs of each repository, under "Waiting for a human"; it
// tells whether it wrote any line.
func renderHandoffs(b *strings.Builder, repos []Repo) bool {
	any := false
	for _, r := range repos {
		any = any || len(r.Handoffs) > 0 || len(r.HandoffErrors) > 0
	}
	if !any {
		return false
	}
	b.WriteString("\n**CI changes never applied**: merged pull requests handed them over, and the default branch does not hold them. Apply each in a pull request of your own.\n\n")
	for _, r := range repos {
		for _, h := range r.Handoffs {
			what := fmt.Sprintf("digest `%s`", h.Digest)
			if h.Digest == "" {
				what = "too large to show"
			}
			fmt.Fprintf(b, "- [%s#%d](%s) %s: %s, in %s (%s)\n", r.Name, h.Number, h.URL, oneLine(h.Title), quoteAll(h.Files), h.Where, what)
		}
		for _, e := range r.HandoffErrors {
			if e.Number == 0 {
				fmt.Fprintf(b, "- %s: could not be read: %s\n", r.Name, oneLine(e.Err.Error()))
				continue
			}
			fmt.Fprintf(b, "- [%s#%d](%s) %s: could not be read: %s\n", r.Name, e.Number, e.URL, oneLine(e.Title), oneLine(e.Err.Error()))
		}
	}
	return true
}

func quoteAll(files []string) string {
	q := make([]string, len(files))
	for i, f := range files {
		q[i] = "`" + f + "`"
	}
	return strings.Join(q, ", ")
}
