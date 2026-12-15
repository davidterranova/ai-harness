package dispatch

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// `/ai apply-ci <digest>` applies a CI handoff (handoff.go) that a person has read: the engine never
// pushes an agent's change under .gitea/ or .github/ by itself (D13), but a person with write access
// who asks for exactly the patch they read is the review that rule exists for. The digest names the
// patch as the text shows it now, so an edited text is refused, not applied. No agent runs.
//
// Where the handoff is decides where the patch goes (the checks come before any write, NFR-1):
//   - the description of a bot PR, or a bot comment on it: that PR's head branch;
//   - the ticket's report of a stopped run: the head branch of the ticket's open PR, or, with none,
//     a new PR;
//   - the ticket's report of a CI-only run: a new PR from ai-ci/<ticket>-<digest>. Its branch is not
//     ai/<n>-…, and its description says Refs, so LinkedIssue does not take it for the ticket's PR
//     and merging it does not close the ticket.

var (
	digestArg = regexp.MustCompile(`^[0-9a-f]{12}$`)
	// appliedMarker is hidden in the handoff once it is applied, so a rerun finds the commit.
	appliedMarker   = "<!-- ai-harness:ci-applied digest=%s commit=%s -->"
	appliedMarkerRe = regexp.MustCompile(`<!-- ai-harness:ci-applied digest=([0-9a-f]{12}) commit=([0-9a-f]+) -->`)
	diffHeader      = regexp.MustCompile(`^diff --git a/(.+) b/(.+)$`)
)

const (
	applyUsage = "Name the handoff by its digest, the 12 hexadecimal characters in its line \"To apply it as is, comment `/ai apply-ci <digest>`\", for example `/ai apply-ci 0123456789ab`."
	// tooLarge is in a handoff that shows no patch (handoff.go).
	tooLarge = "too large to show here"
)

// patchBlock is a patch shown in a text, with where its block starts.
type patchBlock struct {
	start int
	patch string
}

// patchBlocks finds the patches ciSection shows in a text, in order.
func patchBlocks(text string) []patchBlock {
	var out []patchBlock
	for from := 0; ; {
		i := strings.Index(text[from:], detailsOpen)
		if i < 0 {
			return out
		}
		start := from + i
		rest := text[start+len(detailsOpen):]
		from = start + len(detailsOpen)
		n := len(rest) - len(strings.TrimLeft(rest, "`"))
		if n < 3 || !strings.HasPrefix(rest[n:], "diff\n") {
			continue
		}
		body := rest[n+len("diff\n"):]
		end := strings.Index(body, rest[:n]+"\n\n</details>")
		if end < 0 {
			continue
		}
		out = append(out, patchBlock{start: start, patch: body[:end]})
		from += n + len("diff\n") + end
	}
}

// ciSource is a text that may hold a handoff: the description of a pull request (commentID 0) or a
// comment, written by the bot.
type ciSource struct {
	text      string
	number    int64 // the issue or pull request that holds the text
	commentID int64
	pull      bool // number is a pull request
}

// ciHandoff is the handoff a command selected.
type ciHandoff struct {
	ciSource
	patch string
	start int
}

// ciThread is what the command reads: the bot's texts, the pull request in play and the ticket.
type ciThread struct {
	sources []ciSource
	pr      *forge.PullRequest
	ticket  int64 // 0 when the pull request is linked to none
}

func (s *Service) isBot(login string) bool { return strings.EqualFold(login, s.Bot) }

// readThread reads the bot's texts for a command on is (FR-5), oldest first: a description before the
// comments, and comments in the order of their ids. A pull request that is not open gives no thread.
func (s *Service) readThread(ctx context.Context, is forge.Issue) (ciThread, bool, error) {
	var t ciThread
	addComments := func(number int64, pull bool) error {
		comments, err := s.T.ListComments(ctx, number)
		if err != nil {
			return fmt.Errorf("list comments of #%d: %w", number, err)
		}
		for _, c := range comments {
			if s.isBot(c.Author) {
				t.sources = append(t.sources, ciSource{text: c.Body, number: number, commentID: c.ID, pull: pull})
			}
		}
		return nil
	}
	addPull := func(pr forge.PullRequest) error {
		t.pr = &pr
		if s.isBot(pr.Author) {
			t.sources = append(t.sources, ciSource{text: pr.Body, number: pr.Number, pull: true})
		}
		return addComments(pr.Number, true)
	}
	if is.IsPull {
		pr, open, err := s.openPull(ctx, is)
		if err != nil || !open {
			return ciThread{}, false, err
		}
		if err := addPull(pr); err != nil {
			return ciThread{}, false, err
		}
		if n, ok := LinkedIssue(pr); ok {
			t.ticket = n
			if err := addComments(n, false); err != nil {
				return ciThread{}, false, err
			}
		}
	} else {
		t.ticket = is.Number
		if err := addComments(is.Number, false); err != nil {
			return ciThread{}, false, err
		}
		switch pr, err := s.pullForIssue(ctx, is.Number); {
		case err == nil:
			if err := addPull(pr); err != nil {
				return ciThread{}, false, err
			}
		case !errors.Is(err, forge.ErrNotFound):
			return ciThread{}, false, err
		}
	}
	sort.SliceStable(t.sources, func(i, j int) bool { return t.sources[i].commentID < t.sources[j].commentID })
	return t, true, nil
}

// selectHandoff is the newest handoff whose shown patch has the digest (FR-6). big tells that a text
// of the thread holds a handoff too large to show, which is what an unmatched digest may have meant.
func (t ciThread) selectHandoff(digest string) (h ciHandoff, found, big bool) {
	for _, src := range t.sources {
		if strings.Contains(src.text, "ai-harness:ci-handoff") && strings.Contains(src.text, tooLarge) {
			big = true
		}
		for _, b := range patchBlocks(src.text) {
			if patchDigest(b.patch) == digest {
				h, found = ciHandoff{ciSource: src, patch: b.patch, start: b.start}, true
			}
		}
	}
	return h, found, big
}

// parseHandoffPatch splits a handoff's patch into one patch per path, and refuses what is not a
// handoff: a path outside the protected prefixes (FR-8), a renamed or copied one, or a path that
// does not read the same on both sides of the header.
func parseHandoffPatch(patch string) (ciChanges, error) {
	c := ciChanges{}
	var cur string
	inHeader := false
	for _, line := range strings.SplitAfter(patch, "\n") {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "diff --git ") {
			m := diffHeader.FindStringSubmatch(strings.TrimSuffix(line, "\n"))
			if m == nil || m[1] != m[2] {
				return nil, fmt.Errorf("the header %q does not name one path", strings.TrimSpace(line))
			}
			p := m[1]
			if p != path.Clean(p) || len(gitops.Protected([]string{p})) == 0 {
				return nil, fmt.Errorf("`%s` is not under %s", p, quoteAll(gitops.ProtectedPrefixes))
			}
			if _, dup := c[p]; dup {
				return nil, fmt.Errorf("`%s` is in the patch twice", p)
			}
			cur, inHeader = p, true
			c[cur] = ""
		}
		if cur == "" {
			return nil, errors.New("the patch does not start with a `diff --git` header")
		}
		if strings.HasPrefix(line, "@@") || strings.HasPrefix(line, "GIT binary patch") || strings.HasPrefix(line, "Binary files") {
			inHeader = false
		}
		if inHeader {
			for _, bad := range []string{"rename ", "copy ", "similarity "} {
				if strings.HasPrefix(line, bad) {
					return nil, fmt.Errorf("`%s` is renamed or copied", cur)
				}
			}
		}
		c[cur] += line
	}
	if len(c) == 0 {
		return nil, errors.New("the patch changes no path")
	}
	return c, nil
}

// wanted turns handed-over entries into the blobs ApplyCI checks.
func wanted(es []ciEntry) []gitops.PathBlob {
	out := make([]gitops.PathBlob, len(es))
	for i, e := range es {
		out[i] = gitops.PathBlob{Path: e.Path, Blob: e.To}
	}
	return out
}

// blobAt is the blob a path has on a branch, zeroBlob when it has none.
func (s *Service) blobAt(ctx context.Context, branch, p string) (string, error) {
	_, sha, err := s.T.FileContent(ctx, branch, p)
	switch {
	case errors.Is(err, forge.ErrNotFound):
		return zeroBlob, nil
	case err != nil:
		return "", fmt.Errorf("read %s on %s: %w", p, branch, err)
	}
	return sha, nil
}

// differing lists the entries whose path is not at the blob pick chooses on the branch.
func (s *Service) differing(ctx context.Context, branch string, es []ciEntry, pick func(ciEntry) string) ([]string, error) {
	var out []string
	for _, e := range es {
		got, err := s.blobAt(ctx, branch, e.Path)
		if err != nil {
			return nil, err
		}
		if got != pick(e) {
			out = append(out, e.Path)
		}
	}
	return out, nil
}

// ciBase is the branch a new CI pull request starts from and targets: the ticket's work base.
func (s *Service) ciBase(ctx context.Context, ticket forge.Issue) (string, error) {
	if s.States != nil {
		if w, _, ok := s.currentState(ticket); ok {
			return s.workBase(ctx, ticket, w)
		}
	}
	return s.T.DefaultBranch(ctx)
}

// ciRefusal logs a refusal and gives its reply.
func (s *Service) ciRefusal(number int64, cmd Command, digest, why string) string {
	s.Log.Info("refused to apply a CI handoff", "issue", number, "digest", digest, "author", cmd.Author, "reason", why)
	return "❌ " + why + "\n\nNothing was written."
}

// applyCI answers `/ai apply-ci <digest>`.
func (s *Service) applyCI(ctx context.Context, number int64, cmd Command) error {
	digest := strings.ToLower(strings.TrimSpace(cmd.Args))
	if !digestArg.MatchString(digest) {
		return s.reply(ctx, number, cmd, applyUsage)
	}
	// Two runs may handle the same command: the older claim is the one that goes on, so at most one
	// commit is made (NFR-6).
	mine, err := s.T.Comment(ctx, number, replyBody(cmd, "⏳ Applying the CI changes… This comment will be replaced by the result. [Run log]("+s.RunURL+")"))
	if err != nil {
		return fmt.Errorf("claim command %d: %w", cmd.CommentID, err)
	}
	older, err := s.olderReply(ctx, number, cmd, mine.ID)
	if err != nil {
		return err
	}
	if older {
		s.Log.Info("another run claimed the command first", "issue", number, "command", cmd.CommentID)
		return s.T.DeleteComment(ctx, mine.ID)
	}
	body, err := s.applyHandoff(ctx, number, cmd, digest)
	if err != nil {
		// Leave the command pending, so a rerun completes it (EC-23).
		if derr := s.T.DeleteComment(ctx, mine.ID); derr != nil {
			s.Log.Warn("cannot withdraw the claim of a failed command", "issue", number, "command", cmd.CommentID, "error", derr)
		}
		return fmt.Errorf("apply the CI changes of %s on #%d: %w", digest, number, err)
	}
	return s.T.EditComment(ctx, mine.ID, replyBody(cmd, body))
}

// ciTarget is where a handoff's patch goes.
type ciTarget struct {
	pr           *forge.PullRequest // nil: a new pull request
	branch, base string
	ticket       int64 // the ticket the change is for; 0 when the pull request is linked to none
}

// applyHandoff does the command and returns the reply. A refusal is a reply, not an error: errors are
// the forge or git failing, and leave the command to a rerun.
func (s *Service) applyHandoff(ctx context.Context, number int64, cmd Command, digest string) (string, error) {
	refuse := func(why string) (string, error) { return s.ciRefusal(number, cmd, digest, why), nil }
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return "", fmt.Errorf("get issue #%d: %w", number, err)
	}
	if !is.Open {
		return refuse(fmt.Sprintf("#%d is closed.", number))
	}
	work := s.workspace()
	if work == nil {
		return refuse("This repository has no checkout to apply a patch in.")
	}
	thread, open, err := s.readThread(ctx, is)
	if err != nil {
		return "", err
	}
	if !open {
		return refuse(fmt.Sprintf("Pull request #%d is not open.", number))
	}
	h, found, big := thread.selectHandoff(digest)
	switch {
	case !found && big:
		return refuse("The handoff is too large to show, so it cannot be applied by a command: apply it by hand.")
	case !found:
		return refuse(fmt.Sprintf("No handoff written by the harness has the digest `%s`. It is wrong, or the text that holds the patch was edited after it was read.", digest))
	}
	for _, m := range appliedMarkerRe.FindAllStringSubmatch(h.text, -1) {
		if m[1] == digest {
			s.Log.Info("CI handoff already applied", "issue", number, "digest", digest, "author", cmd.Author, "commit", m[2])
			return fmt.Sprintf("The CI changes of `%s` were applied in `%s`. Nothing was written.", digest, m[2]), nil
		}
	}
	changes, err := parseHandoffPatch(h.patch)
	if err != nil {
		return refuse("That patch is not a handoff of CI files: " + err.Error() + ".")
	}
	entries := changes.entries()

	target := ciTarget{ticket: thread.ticket}
	if !h.pull && strings.Contains(h.text, ciNotInBranch) {
		// The run's agent changed only CI files: no branch of the ticket holds anything (case 4).
	} else {
		target.pr = thread.pr
	}
	if why := s.checkTarget(target); why != "" {
		return refuse(why)
	}
	if target.ticket != 0 {
		t := is
		if is.IsPull {
			if t, err = s.T.GetIssue(ctx, target.ticket); err != nil {
				return "", fmt.Errorf("get issue #%d: %w", target.ticket, err)
			}
		}
		if t.HasLabel(labelWorking) {
			return refuse(fmt.Sprintf("An agent is working on ticket #%d. Post the command again once the run ends.", target.ticket))
		}
		if target.pr == nil {
			if target.base, err = s.ciBase(ctx, t); err != nil {
				return "", err
			}
		}
	}
	if target.pr != nil {
		target.branch, target.base = target.pr.Head, target.pr.Base
	} else if target.ticket == 0 {
		return refuse("No ticket is linked to this pull request, so there is no ticket to open a pull request for.")
	} else {
		target.branch = fmt.Sprintf("ai-ci/%d-%s", target.ticket, digest)
	}

	commit, there, why, err := s.alreadyThere(ctx, target, entries, len(changes))
	if err != nil {
		return "", err
	}
	if why != "" {
		return refuse(why)
	}
	if !there {
		// Before anything is written, the files must be what the agent started from (FR-12).
		from := target.branch
		if target.pr == nil {
			from = target.base
		}
		off, err := s.differing(ctx, from, entries, func(e ciEntry) string { return e.From })
		if err != nil {
			return "", err
		}
		if len(off) > 0 {
			return refuse(fmt.Sprintf("%s on `%s` no longer match what the agent started from, so the patch would not give what it shows. Comment `/ai fix` to have the agent redo the change, or apply it by hand.", quoteAll(off), from))
		}
		var reply string
		if reply, commit, err = s.pushPatch(ctx, work, h, target, entries, cmd); err != nil {
			return "", err
		} else if reply != "" {
			return refuse(reply)
		}
	}
	return s.finishApply(ctx, number, cmd, digest, h, target, commit, there)
}

// alreadyThere tells whether the target branch holds every file as the patch leaves it, for example
// after a run that pushed and then failed (FR-19); commit is then the branch's head. A new pull
// request's branch that exists without them is refused (why).
func (s *Service) alreadyThere(ctx context.Context, target ciTarget, entries []ciEntry, paths int) (commit string, there bool, why string, err error) {
	if target.pr == nil {
		exists, err := s.branchExists(ctx, target.branch)
		if err != nil || !exists {
			return "", false, "", err
		}
	}
	off, err := s.differing(ctx, target.branch, entries, func(e ciEntry) string { return e.To })
	if err != nil {
		return "", false, "", err
	}
	switch {
	case len(off) == 0 && len(entries) == paths: // a mode-only path has no blob to tell by
		head, err := s.T.BranchHead(ctx, target.branch)
		if err != nil {
			return "", false, "", fmt.Errorf("read the branch %s: %w", target.branch, err)
		}
		return shortSHA(head), true, "", nil
	case target.pr == nil:
		return "", false, fmt.Sprintf("The branch `%s` exists but does not hold the changes of the patch.", target.branch), nil
	}
	return "", false, "", nil
}

// checkTarget refuses a pull request that is not the bot's (FR-10); why is the refusal. The pull
// requests the port lists are open.
func (s *Service) checkTarget(t ciTarget) (why string) {
	if t.pr == nil {
		return ""
	}
	switch {
	case !t.pr.Open:
		return fmt.Sprintf("Pull request #%d is not open.", t.pr.Number)
	case !s.isBot(t.pr.Author):
		return fmt.Sprintf("Pull request #%d was not opened by the harness account, and a branch a person owns gets nothing applied.", t.pr.Number)
	}
	return ""
}

// pushPatch applies the patch on the target branch in the checkout, commits it and pushes it, never
// forced. reply is not empty when the patch was refused or the push did not go through for a reason
// a person can fix.
func (s *Service) pushPatch(ctx context.Context, work Workspace, h ciHandoff, target ciTarget, entries []ciEntry, cmd Command) (reply, commit string, err error) {
	if err := work.Discard(ctx); err != nil {
		return "", "", err
	}
	if _, err := work.PrepareBranch(ctx, target.branch, target.base); err != nil {
		return "", "", fmt.Errorf("prepare the branch %s: %w", target.branch, err)
	}
	message := fmt.Sprintf("ci: apply the CI changes handed over in #%d\n\nRequested by @%s", h.number, cmd.Author)
	if target.ticket != 0 {
		message += fmt.Sprintf("\nRefs #%d", target.ticket)
	}
	commit, err = work.ApplyCI(ctx, h.patch, message, wanted(entries))
	if errors.Is(err, gitops.ErrPatch) {
		return "The patch does not apply as it shows (" + oneLine(err.Error()) + "). Comment `/ai fix` to have the agent redo the change, or apply it by hand.", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if err := work.Push(ctx, target.branch); err != nil {
		msg := strings.ToLower(err.Error())
		switch {
		case strings.Contains(msg, "workflows` permission") || strings.Contains(msg, "workflows permission"):
			return "The App the harness acts as needs the **Workflows** permission (read and write) to push a change to a workflow file. See `docs/onboarding.md`.", "", nil
		case strings.Contains(msg, "non-fast-forward") || strings.Contains(msg, "fetch first") || strings.Contains(msg, "[rejected]"):
			return fmt.Sprintf("The branch `%s` moved while the patch was applied, so the push was rejected. Post the command again.", target.branch), "", nil
		}
		return "", "", fmt.Errorf("push %s: %w", target.branch, err)
	}
	return "", commit, nil
}

// finishApply opens the pull request of a new branch, edits the handoff and gives the reply. It is
// also what a rerun does after a push that was not followed through (alreadyThere).
func (s *Service) finishApply(ctx context.Context, number int64, cmd Command, digest string, h ciHandoff, target ciTarget, commit string, alreadyThere bool) (string, error) {
	link := ""
	if target.pr == nil {
		pr, err := s.T.FindPullRequest(ctx, target.branch)
		if errors.Is(err, forge.ErrNotFound) {
			title := fmt.Sprintf("ci: apply the CI changes handed over in #%d", h.number)
			pr, err = s.T.CreatePullRequest(ctx, forge.PullRequest{
				Head: target.branch, Base: target.base, Title: title,
				Body: fmt.Sprintf("Refs #%d\n\nThe CI changes an agent handed over in #%d (patch `%s`), applied as is at @%s's request. A human reviews and merges.", target.ticket, h.number, digest, cmd.Author),
			})
		}
		if err != nil {
			return "", fmt.Errorf("pull request from %s: %w", target.branch, err)
		}
		link = fmt.Sprintf(" The pull request is %s, into `%s`: a person reviews and merges it.", pr.URL, target.base)
	}
	if err := s.markApplied(ctx, h, digest, commit, cmd.Author); err != nil {
		return "", err
	}
	s.Log.Info("applied a CI handoff", "issue", number, "digest", digest, "author", cmd.Author, "branch", target.branch, "commit", commit)
	if alreadyThere {
		return fmt.Sprintf("The change is already there: `%s` holds every file as the patch leaves it (`%s`), so no commit was made.%s", target.branch, commit, link), nil
	}
	return fmt.Sprintf("✅ Applied the CI changes of `%s` in `%s` on `%s`.%s", digest, commit, target.branch, link), nil
}

// markApplied edits the handoff's text so its apply instructions say it is applied (FR-17). The
// patch and the ci-handoff marker stay: HandoffCheck reads the marker, and a rerun finds the patch.
func (s *Service) markApplied(ctx context.Context, h ciHandoff, digest, commit, user string) error {
	text := appliedText(h.text, h.start, digest, commit, user)
	if h.commentID != 0 {
		if err := s.T.EditComment(ctx, h.commentID, text); err != nil {
			return fmt.Errorf("edit comment %d: %w", h.commentID, err)
		}
		return nil
	}
	if err := s.T.EditPullRequestBody(ctx, h.number, text); err != nil {
		return fmt.Errorf("edit the description of #%d: %w", h.number, err)
	}
	return nil
}

// appliedText replaces the paragraph that says how to apply the patch whose block starts at start with
// the line that says it was applied, and the hidden marker that holds the digest and the commit.
func appliedText(text string, start int, digest, commit, user string) string {
	line := fmt.Sprintf("Applied in `%s` at @%s's request.\n%s\n\n", commit, user, fmt.Sprintf(appliedMarker, digest, commit))
	from := start
	if lead := strings.LastIndex(text[:start], applyLead); lead >= 0 && !strings.Contains(text[lead:start], "</details>") {
		from = lead
	}
	return text[:from] + line + text[start:]
}

// shortSHA is the 12-character form of a commit.
func shortSHA(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
