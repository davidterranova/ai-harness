package nextactions

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// The block also ends the description of the pull requests the harness opened for a ticket. There it
// is the ticket's block, naming the ticket, and it lists the CI patches the pull request hands over
// that no `/ai apply-ci` has applied yet.

var (
	headIssue = regexp.MustCompile(`^ai/(\d+)(?:-|$)`)
	// ClosesIssue finds the ticket a description closes.
	ClosesIssue = regexp.MustCompile(`(?i)\b(?:closes|fixes|resolves)\s+#(\d+)\b`)
)

// LinkedIssue returns the ticket a pull request implements: from its ai/<n>-… branch, or from a
// "Closes #n" in its description.
func LinkedIssue(pr forge.PullRequest) (int64, bool) {
	if m := headIssue.FindStringSubmatch(pr.Head); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		return n, true
	}
	if m := ClosesIssue.FindStringSubmatch(pr.Body); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		return n, true
	}
	return 0, false
}

// Patch is a CI patch a pull request hands over and no command applied yet.
type Patch struct {
	// Digest is the patch's digest for `/ai apply-ci`; empty for a handoff too large to show.
	Digest string
	// Files are the files the patch changes.
	Files []string
	// Where says where the patch is, in Markdown: the description, or a link to a comment.
	Where string
}

// PatchesIn lists the patches not yet applied that a text of the harness shows, in order. where says
// where the text is (see Patch).
func PatchesIn(text, where string) []Patch {
	applied := cihandoff.Applied(text)
	var out []Patch
	for _, b := range cihandoff.Blocks(text) {
		if d := cihandoff.Digest(b.Patch); !applied[d] {
			out = append(out, Patch{Digest: d, Files: cihandoff.Paths(b.Patch), Where: where})
		}
	}
	if len(out) == 0 && cihandoff.HoldsTooLarge(text) {
		out = append(out, Patch{Files: cihandoff.MarkedPaths(text), Where: where})
	}
	return out
}

func writePatches(b *strings.Builder, patches []Patch) {
	if len(patches) == 0 {
		return
	}
	b.WriteString("\n**CI changes to apply** (comment the command on this pull request):\n\n")
	for _, p := range patches {
		files := "the CI files it hands over"
		if len(p.Files) > 0 {
			files = quoteAll(p.Files)
		}
		if p.Digest == "" {
			fmt.Fprintf(b, "- %s, in %s: too large to apply by command. Apply them by hand, or comment `/ai fix`.\n", files, p.Where)
			continue
		}
		fmt.Fprintf(b, "- `/ai apply-ci %s`: apply the patch to %s, in %s.\n", p.Digest, files, p.Where)
	}
}

func quoteAll(items []string) string {
	quoted := make([]string, len(items))
	for i, it := range items {
		quoted[i] = "`" + it + "`"
	}
	return strings.Join(quoted, ", ")
}

// PullForge is what the block of a pull request needs of the repository.
type PullForge interface {
	forge.Issues
	forge.Comments
	forge.PullRequests
	forge.Files
}

// Pulls brings the block of the pull requests of a ticket up to date. A Pulls keeps the lists of pull
// requests it read, so a reconcile that syncs many tickets lists them once: use one for one run.
type Pulls struct {
	T PullForge
	// Bot is the harness account: only its pull requests and its texts count. Without it nothing is
	// written.
	Bot string
	// Log may be nil.
	Log *slog.Logger

	open, merged []forge.PullRequest
	haveOpen     bool
	haveMerged   bool
	// waiting is the waiting handoffs of each ticket, read once (Waiting).
	waiting     map[int64]waitingSet
	defaultTree *cihandoff.Tree
}

func (p *Pulls) log() *slog.Logger {
	if p.Log == nil {
		return slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return p.Log
}

func (p *Pulls) listOpen(ctx context.Context) ([]forge.PullRequest, error) {
	if !p.haveOpen {
		prs, err := p.T.ListPullRequests(ctx)
		if err != nil {
			return nil, fmt.Errorf("list the open pull requests: %w", err)
		}
		p.open, p.haveOpen = prs, true
	}
	return p.open, nil
}

func (p *Pulls) listMerged(ctx context.Context) ([]forge.PullRequest, error) {
	if !p.haveMerged {
		prs, err := p.T.ListMergedPullRequests(ctx)
		if err != nil {
			return nil, fmt.Errorf("list the merged pull requests: %w", err)
		}
		p.merged, p.haveMerged = prs, true
	}
	return p.merged, nil
}

// linked lists the harness's pull requests of a ticket: the open ones, and, once the ticket is closed,
// the one merged for it. A pull request closed without merging no longer stands for the ticket.
func (p *Pulls) linked(ctx context.Context, ticket int64, open bool) []forge.PullRequest {
	var out []forge.PullRequest
	keep := func(prs []forge.PullRequest) {
		for _, pr := range prs {
			if n, ok := LinkedIssue(pr); ok && n == ticket && strings.EqualFold(pr.Author, p.Bot) {
				out = append(out, pr)
			}
		}
	}
	prs, err := p.listOpen(ctx)
	if err != nil {
		p.log().Error("cannot list the pull requests for the next-actions block", "issue", ticket, "error", err)
	}
	keep(prs)
	if !open {
		merged, err := p.listMerged(ctx)
		if err != nil {
			p.log().Error("cannot list the pull requests for the next-actions block", "issue", ticket, "error", err)
		}
		keep(merged)
	}
	return out
}

// Sync writes the ticket's block at the end of the description of each of its pull requests, with
// the patches each hands over. t is the ticket as it is now; Number is set here. A problem is logged
// and never fails the caller: the next rebuild tries again.
func (p *Pulls) Sync(ctx context.Context, number int64, t Ticket) {
	if p.Bot == "" {
		return
	}
	t.Number = number
	if !t.Open {
		// A closed ticket's merged pull requests list the CI changes they merged without; when those
		// cannot be read, every block is left as it is (NFR-4 of #499).
		if s := p.waitingOf(ctx, number); s.err != nil {
			p.log().Error("cannot read the CI handoffs for the next-actions block", "issue", number, "error", s.err)
			return
		}
	}
	for _, pr := range p.linked(ctx, number, t.Open) {
		p.syncPull(ctx, number, t, pr)
	}
}

func (p *Pulls) syncPull(ctx context.Context, number int64, t Ticket, pr forge.PullRequest) {
	// The description is read right before it is written, so a person's edit saved before is kept.
	read, body, ok := p.pullBlock(ctx, number, t, pr)
	if !ok || body == read {
		return
	}
	// A command may have edited the description since (`/ai dismiss-ci` writes its marker there): read
	// it again, and rebuild once from what is there now, so the write does not drop that edit (TD-7).
	is, err := p.T.GetIssue(ctx, pr.Number)
	if err != nil {
		p.log().Error("cannot read the pull request for the next-actions block", "issue", number, "pull", pr.Number, "error", err)
		return
	}
	if is.Body != read {
		if read, body, ok = p.pullBlock(ctx, number, t, pr); !ok || body == read {
			return
		}
	}
	if err := p.T.EditPullRequestBody(ctx, pr.Number, body); err != nil {
		p.log().Error("cannot write the next-actions block of the pull request", "issue", number, "pull", pr.Number, "error", err)
		return
	}
	p.log().Info("next actions of the pull request updated", "issue", number, "pull", pr.Number)
}

// pullBlock reads the pull request's description and gives it with the block written in: read is
// the description as read, body the one to write. ok is false when there is nothing to write (a
// failure is logged).
func (p *Pulls) pullBlock(ctx context.Context, number int64, t Ticket, pr forge.PullRequest) (read, body string, ok bool) {
	is, err := p.T.GetIssue(ctx, pr.Number)
	if err != nil {
		p.log().Error("cannot read the pull request for the next-actions block", "issue", number, "pull", pr.Number, "error", err)
		return "", "", false
	}
	t.Patches, t.Waiting = nil, nil
	if t.Open {
		if t.Patches, err = p.patches(ctx, pr, is.Body); err != nil {
			p.log().Error("cannot read the patches of the pull request", "issue", number, "pull", pr.Number, "error", err)
			return "", "", false
		}
	} else if pr.Merged {
		if t.Waiting, err = p.mergedWaiting(ctx, number, pr, is.Body); err != nil {
			p.log().Error("cannot read the CI handoffs of the pull request", "issue", number, "pull", pr.Number, "error", err)
			return "", "", false
		}
	}
	body, err = Apply(is.Body, Build(t))
	if errors.Is(err, ErrMarkers) {
		p.log().Warn("the pull request description has unbalanced or repeated next-actions markers; fix them by hand", "issue", number, "pull", pr.Number)
		return "", "", false
	}
	if err != nil {
		return "", "", false
	}
	return is.Body, body, true
}

// patches lists the patches of the pull request that no command applied: the description's, then
// those of the harness's comments, oldest first.
func (p *Pulls) patches(ctx context.Context, pr forge.PullRequest, body string) ([]Patch, error) {
	out := PatchesIn(Strip(body), "the description")
	comments, err := p.T.ListComments(ctx, pr.Number)
	if err != nil {
		return nil, fmt.Errorf("list comments of #%d: %w", pr.Number, err)
	}
	for _, c := range comments {
		if strings.EqualFold(c.Author, p.Bot) {
			out = append(out, PatchesIn(c.Body, fmt.Sprintf("[a comment](%s#issuecomment-%d)", pr.URL, c.ID))...)
		}
	}
	return out, nil
}
