package nextactions

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// Once a pull request merged without the CI changes it handed over, the block of that pull request
// and of its closed ticket keeps one line per handoff that still waits for a human (cihandoff.Waiting),
// until the change reaches the default branch or a person dismisses it.

// Waiting is a CI handoff of a merged pull request that waits for a human.
type Waiting struct {
	// Pull is the merged pull request that holds the handoff.
	Pull int64
	// Digest is the patch's digest for `/ai dismiss-ci`; empty for a handoff too large to show.
	Digest string
	// Files are the files the default branch does not hold the change to.
	Files []string
	// Where says where the patch is, in Markdown, as the block it is in reads it: "the description" on
	// the pull request, "the description of #n" on the ticket.
	Where string
}

func writeWaiting(b *strings.Builder, ws []Waiting) {
	if len(ws) == 0 {
		return
	}
	b.WriteString("\n**CI changes never applied** (the pull request merged without them):\n\n")
	for _, w := range ws {
		if w.Digest == "" {
			fmt.Fprintf(b, "- %s, in %s: too large to show; apply it by hand in a pull request of your own.\n", quoteAll(w.Files), w.Where)
			continue
		}
		fmt.Fprintf(b, "- %s, in %s (digest `%s`): apply the change in a pull request of your own, or comment `/ai dismiss-ci %s`.\n", quoteAll(w.Files), w.Where, w.Digest, w.Digest)
	}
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
func DefaultTree(files forge.Files, branch string) *cihandoff.Tree {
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

// waitingSet is what a Pulls computed for a ticket: the waiting handoffs of each merged pull request,
// as that pull request's block reads them, in pull request order.
type waitingSet struct {
	pulls []int64
	by    map[int64][]Waiting
	err   error
}

// Waiting lists the handoffs of the merged pull requests linked to a ticket (whoever opened them)
// that wait for a human, as the ticket's block reads them. It is computed once per ticket for the
// life of the Pulls, so the ticket's block and its pull requests' agree. An error means the
// handoffs or the default branch could not be read: the caller leaves its block as it is.
func (p *Pulls) Waiting(ctx context.Context, ticket int64) ([]Waiting, error) {
	s := p.waitingOf(ctx, ticket)
	if s.err != nil {
		return nil, s.err
	}
	var out []Waiting
	for _, n := range s.pulls {
		for _, w := range s.by[n] {
			w.Where = ticketWhere(w)
			out = append(out, w)
		}
	}
	return out, nil
}

// ticketWhere words where a pull request's handoff is, for the ticket's block.
func ticketWhere(w Waiting) string {
	if w.Where == "the description" {
		return fmt.Sprintf("the description of #%d", w.Pull)
	}
	return fmt.Sprintf("%s on #%d", w.Where, w.Pull)
}

func (p *Pulls) waitingOf(ctx context.Context, ticket int64) waitingSet {
	if s, ok := p.waiting[ticket]; ok {
		return s
	}
	s := p.readWaiting(ctx, ticket)
	if p.waiting == nil {
		p.waiting = map[int64]waitingSet{}
	}
	p.waiting[ticket] = s
	return s
}

func (p *Pulls) readWaiting(ctx context.Context, ticket int64) waitingSet {
	s := waitingSet{by: map[int64][]Waiting{}}
	if p.Bot == "" {
		return s
	}
	merged, err := p.listMerged(ctx)
	if err != nil {
		s.err = err
		return s
	}
	merged = append([]forge.PullRequest(nil), merged...)
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].Number < merged[j].Number })
	for _, pr := range merged {
		if n, ok := LinkedIssue(pr); !ok || n != ticket {
			continue
		}
		ws, err := p.pullWaiting(ctx, pr)
		if err != nil {
			s.err = err
			return s
		}
		s.pulls = append(s.pulls, pr.Number)
		s.by[pr.Number] = ws
	}
	return s
}

// mergedWaiting lists the waiting handoffs of a merged pull request of the ticket, for its own block.
// body is its description as just read: when a command edited it since the ticket's handoffs were
// read (a dismissal, TD-7), the pull request is read again from it, and the ticket's handoffs keep
// that reading, so a ticket's block built later in the same run agrees with it.
func (p *Pulls) mergedWaiting(ctx context.Context, ticket int64, pr forge.PullRequest, body string) ([]Waiting, error) {
	s := p.waitingOf(ctx, ticket)
	if s.err != nil {
		return nil, s.err
	}
	ws, ok := s.by[pr.Number]
	if ok && body == pr.Body {
		return ws, nil
	}
	pr.Body = body
	ws, err := p.pullWaiting(ctx, pr)
	if err != nil {
		return nil, err
	}
	if ok {
		s.by[pr.Number] = ws
	}
	return ws, nil
}

// pullWaiting lists the waiting handoffs of a merged pull request, pr.Body being its description as
// last read.
func (p *Pulls) pullWaiting(ctx context.Context, pr forge.PullRequest) ([]Waiting, error) {
	comments, err := p.T.ListComments(ctx, pr.Number)
	if err != nil {
		return nil, fmt.Errorf("list comments of #%d: %w", pr.Number, err)
	}
	hs := cihandoff.Read(BotTexts(pr, comments, p.Bot))
	if len(hs) == 0 {
		return nil, nil
	}
	tree, err := p.tree(ctx)
	if err != nil {
		return nil, err
	}
	pending, err := cihandoff.Waiting(ctx, hs, tree)
	if err != nil {
		return nil, fmt.Errorf("handoffs of #%d: %w", pr.Number, err)
	}
	var out []Waiting
	for _, w := range pending {
		out = append(out, Waiting{Pull: pr.Number, Digest: w.Digest, Files: w.Unapplied, Where: w.Text.Where})
	}
	return out, nil
}

// tree is the default branch, read once for the life of the Pulls.
func (p *Pulls) tree(ctx context.Context) (*cihandoff.Tree, error) {
	if p.defaultTree == nil {
		base, err := p.T.DefaultBranch(ctx)
		if err != nil {
			return nil, fmt.Errorf("read the default branch: %w", err)
		}
		p.defaultTree = DefaultTree(p.T, base)
	}
	return p.defaultTree, nil
}
