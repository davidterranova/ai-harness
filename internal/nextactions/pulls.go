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
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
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

// Patch is a CI patch a pull request hands over that is left to apply (cihandoff.Current).
type Patch struct {
	// Digest is the patch's digest for `/ai apply-ci`; empty for a handoff too large to show.
	Digest string
	// Files are the files it is current for: no later handoff names them.
	Files []string
	// Where says where the patch is, in Markdown: the description, or a link to a comment.
	Where string
	// Replaced are its files a later handoff replaced, each with that handoff.
	Replaced []Replaced
}

// Replaced is a file of a patch that a later handoff replaced: Digest (empty when it is too large to
// show) and Where name the handoff that holds the file's current change.
type Replaced struct {
	File, Digest, Where string
}

// CurrentPatches lists the handoffs of the harness's texts of a pull request, in thread order, that
// are left to apply (cihandoff.Current), newest first. A wholly replaced handoff is not listed.
func CurrentPatches(texts []cihandoff.Text) []Patch {
	hs := cihandoff.Read(texts)
	var out []Patch
	for _, h := range cihandoff.Current(hs) {
		p := Patch{Digest: h.Digest, Files: h.Latest, Where: h.Text.Where}
		for _, r := range h.Replaced {
			p.Replaced = append(p.Replaced, Replaced{File: r.File, Digest: hs[r.By].Digest, Where: hs[r.By].Text.Where})
		}
		out = append(out, p)
	}
	return out
}

func writePatches(b *strings.Builder, patches []Patch) {
	if len(patches) == 0 {
		return
	}
	b.WriteString("\n**CI changes to apply** (comment the command on this pull request, newest first):\n\n")
	for _, p := range patches {
		files := "the CI files it hands over"
		if len(p.Files) > 0 {
			files = quoteAll(p.Files)
		}
		files += replacedNote(p.Replaced)
		if p.Digest == "" {
			fmt.Fprintf(b, "- %s, in %s: too large to apply by command. Apply them by hand, or comment `/ai fix`.\n", files, p.Where)
			continue
		}
		fmt.Fprintf(b, "- `/ai apply-ci %s`: apply the patch to %s, in %s.\n", p.Digest, files, p.Where)
	}
}

// replacedNote names, after a partly replaced patch's files, the handoff each replaced file is in.
func replacedNote(rs []Replaced) string {
	if len(rs) == 0 {
		return ""
	}
	var parts []string
	for _, r := range rs {
		in := "a handoff too large to show, in " + r.Where
		if r.Digest != "" {
			in = "`" + r.Digest + "`"
		}
		parts = append(parts, fmt.Sprintf("`%s` is in %s", r.File, in))
	}
	return " (" + strings.Join(parts, "; ") + ")"
}

// MaxSuitePaths is how many matched paths a suite's line shows; the rest are counted, so a broad rule
// cannot push the description past the platform's size limit.
const MaxSuitePaths = 20

func writeSuites(b *strings.Builder, suites []optin.Pending) {
	if len(suites) == 0 {
		return
	}
	b.WriteString("\n**Opt-in tests to run before merging** (comment the command on this pull request once done):\n\n")
	for _, s := range suites {
		fmt.Fprintf(b, "- `%s`: run `%s` (%s). Then `/ai tests-run %s`, or `/ai dismiss-tests %s <reason>`.\n", s.Name, s.Command, suiteReason(s), s.Name, s.Name)
	}
}

// suiteReason says why a suite is listed: the paths it matched, at most MaxSuitePaths of them.
func suiteReason(s optin.Pending) string {
	if s.Incomplete {
		return "the changed files could not all be read, so every suite is listed"
	}
	if len(s.Matched) <= MaxSuitePaths {
		return "for " + quoteAll(s.Matched)
	}
	return fmt.Sprintf("for %s and %d more", quoteAll(s.Matched[:MaxSuitePaths]), len(s.Matched)-MaxSuitePaths)
}

func quoteAll(items []string) string {
	quoted := make([]string, len(items))
	for i, it := range items {
		quoted[i] = "`" + it + "`"
	}
	return strings.Join(quoted, ", ")
}

// Records are the opt-in suites recorded as run or dismissed in the description of a pull request
// the harness opened: the record lines outside the block and the cost section (optin.Records).
func Records(body string) []optin.Record {
	return optin.Records(Strip(body))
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
	// Rules are the opt-in test suites of the default branch's project.yaml. When there are none, no
	// pull request's changed files are read and the block has no opt-in section.
	Rules []optin.Suite

	// files is the listing of the changed files of each pull request, read once (NFR-5 of #510).
	files        map[int64]forge.ChangedFiles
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
// the patches each hands over and, on an open one, the opt-in suites due. t is the ticket as it is now; Number is set here. A problem is logged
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
	t.Patches, t.Waiting, t.Suites = nil, nil, nil
	if t.Open {
		if t.Patches, err = p.patches(ctx, pr, is.Body); err != nil {
			p.log().Error("cannot read the patches of the pull request", "issue", number, "pull", pr.Number, "error", err)
			return "", "", false
		}
		if t.Suites, err = p.suites(ctx, pr, is.Body); err != nil {
			p.log().Error("cannot read the changed files of the pull request", "issue", number, "pull", pr.Number, "error", err)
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

// DueSuites lists the opt-in test suites the block of an open pull request pr, just listed, asks for: none
// on one the harness did not open, which gets no block.
func (p *Pulls) DueSuites(ctx context.Context, pr forge.PullRequest) ([]optin.Pending, error) {
	if !strings.EqualFold(pr.Author, p.Bot) {
		return nil, nil
	}
	return p.suites(ctx, pr, pr.Body)
}

// suites lists the opt-in test suites due on an open pull request (optin.Due). It reads the changed
// files only when there are rules, and once per pull request. body is its description, whose records
// (Records) take their suites off the list; only the harness's pull requests reach here.
func (p *Pulls) suites(ctx context.Context, pr forge.PullRequest, body string) ([]optin.Pending, error) {
	if len(p.Rules) == 0 || !pr.Open {
		return nil, nil
	}
	files, ok := p.files[pr.Number]
	if !ok {
		var err error
		if files, err = p.T.ListPullRequestFiles(ctx, pr.Number); err != nil {
			return nil, fmt.Errorf("list the files of pull request #%d: %w", pr.Number, err)
		}
		if p.files == nil {
			p.files = map[int64]forge.ChangedFiles{}
		}
		p.files[pr.Number] = files
	}
	return optin.Due(p.Rules, files, Records(body)), nil
}

// patches lists the handoffs of the pull request that are left to apply, newest first
// (CurrentPatches): its description, body, and the harness's comments.
func (p *Pulls) patches(ctx context.Context, pr forge.PullRequest, body string) ([]Patch, error) {
	comments, err := p.T.ListComments(ctx, pr.Number)
	if err != nil {
		return nil, fmt.Errorf("list comments of #%d: %w", pr.Number, err)
	}
	pr.Body = Strip(body)
	return CurrentPatches(BotTexts(pr, comments, p.Bot)), nil
}
