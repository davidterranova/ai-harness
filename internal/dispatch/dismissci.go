package dispatch

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// `/ai dismiss-ci <digest>` clears a CI handoff that a person made another way, or no longer wants, so
// the digest and the ticket's block stop listing it. It edits the text that holds the handoff (the
// apply paragraph becomes a line naming who dismissed it, with the dismissed marker of cihandoff),
// runs no agent and writes to no branch. On a merged pull request it clears a waiting handoff
// (cihandoff.Waiting). On an open pull request the harness opened for a ticket it clears a pending
// one (TD-6, the rule of the "Before merging" block), unless an agent is working on the ticket, and
// then runs the release step (gate.go), which marks the pull request ready once none is pending. When no
// text holds the digest but the block of such a pull request lists it, the patch is lost and the release
// step alone brings the block up to date (dismissLost). A person's open pull request is refused.

const dismissUsage = "Name the handoff by its digest, the 12 hexadecimal characters the digest or the handoff gives, for example `/ai dismiss-ci 0123456789ab`."

// dismissWrites is how many times a dismissal is written before the command gives up: a first write,
// then at most two more when a concurrent write of the description dropped it (TD-7).
const dismissWrites = 3

// dismissTarget is the handoff a dismissal selected, with the pull request that holds it and the
// other handoffs of that pull request, which tell whether it still waits.
type dismissTarget struct {
	pr       forge.PullRequest
	handoff  cihandoff.Handoff
	handoffs []cihandoff.Handoff
}

// dismissCI answers `/ai dismiss-ci <digest>`.
func (s *Service) dismissCI(ctx context.Context, number int64, cmd Command) error {
	digest := strings.ToLower(strings.TrimSpace(cmd.Args))
	if !digestArg.MatchString(digest) {
		s.Log.Info("refused to dismiss a CI handoff", "issue", number, "digest", digest, "author", cmd.Author, "reason", "no digest")
		return s.refuse(ctx, number, cmd, dismissUsage)
	}
	// Two runs may handle the same command: the older claim is the one that goes on (EC-18).
	mine, won, err := s.claimReply(ctx, number, cmd, replyBody(cmd, "⏳ Dismissing the CI handoff… This comment will be replaced by the result. [Run log]("+s.RunURL+")"))
	if err != nil || !won {
		return err
	}
	body, err := s.dismissHandoff(ctx, number, cmd, digest)
	if err != nil {
		// Leave the command pending, so a rerun completes it (TD-7).
		if derr := s.T.DeleteComment(ctx, mine.ID); derr != nil {
			s.Log.Warn("cannot withdraw the claim of a failed command", "issue", number, "command", cmd.CommentID, "error", derr)
		}
		return fmt.Errorf("dismiss the CI handoff %s on #%d: %w", digest, number, err)
	}
	return s.T.EditComment(ctx, mine.ID, replyBody(cmd, body))
}

// dismissRefusal logs a refusal of `/ai dismiss-ci` and gives its reply, with the refusal marker.
func (s *Service) dismissRefusal(number int64, cmd Command, digest, why string) string {
	s.Log.Info("refused to dismiss a CI handoff", "issue", number, "digest", digest, "author", cmd.Author, "reason", why)
	return refusal("❌ " + why + "\n\nNothing was written.")
}

// dismissHandoff does the command and returns the reply. A refusal is a reply, not an error: errors
// are the forge failing, and leave the command to a rerun.
func (s *Service) dismissHandoff(ctx context.Context, number int64, cmd Command, digest string) (string, error) {
	refuse := func(why string) (string, error) { return s.dismissRefusal(number, cmd, digest, why), nil }
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return "", fmt.Errorf("get issue #%d: %w", number, err)
	}
	prs, err := s.dismissPulls(ctx, is)
	if err != nil {
		return "", err
	}
	target, found, err := s.findDismissTarget(ctx, prs, digest)
	if err != nil {
		return "", err
	}
	if !found {
		reply, ok, err := s.dismissLost(ctx, number, cmd, prs, digest)
		if err != nil || ok {
			return reply, err
		}
		return refuse(fmt.Sprintf("No handoff written by the harness has the digest `%s` in the pull requests of #%d. It is wrong, or the text that holds the patch was edited after it was read.", digest, number))
	}
	h := target.handoff
	ticket, ok := LinkedIssue(target.pr)
	if target.pr.Open {
		if why, err := s.openRefusal(ctx, target.pr, ticket, ok); err != nil || why != "" {
			if err != nil {
				return "", err
			}
			return refuse(why)
		}
	}
	switch {
	case h.AppliedIn != "":
		return refuse(fmt.Sprintf("The CI changes of `%s` were applied in `%s`.", digest, h.AppliedIn))
	case h.DismissedBy != "":
		return refuse(fmt.Sprintf("The CI handoff `%s` was already dismissed by @%s.", digest, h.DismissedBy))
	}
	why, err := s.notDismissable(ctx, target)
	if err != nil {
		return "", err
	}
	if why != "" {
		return refuse(why)
	}
	by, err := s.writeDismissal(ctx, target.pr.Number, h, digest, cmd.Author)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(by, cmd.Author) {
		// Another dismissal of the same digest landed first (EC-18).
		return refuse(fmt.Sprintf("The CI handoff `%s` was already dismissed by @%s.", digest, by))
	}
	s.Log.Info("dismissed a CI handoff", "issue", number, "digest", digest, "author", cmd.Author, "pull", target.pr.Number)
	release := ""
	if target.pr.Open {
		// a handoff of an open pull request is settled: its gate follows, from texts read after the marker
		release = replyLines(s.releasePull(ctx, ticket, target.pr).lines())
	}
	if ok {
		s.syncNext(ctx, ticket)
	}
	return fmt.Sprintf("✅ Dismissed the CI handoff `%s` of [#%d](%s): %s. It is no longer listed as waiting; nothing was applied.%s", digest, target.pr.Number, target.pr.URL, quoteAll(h.Files), release), nil
}

// dismissLost answers `/ai dismiss-ci <digest>` for a digest no text of prs, the thread's pull requests,
// holds, when the "Before merging" block of an open one the engine gates still lists it (#749, TD-6): it
// runs the release step, which decides from the texts alone, and writes no dismissed marker, since there
// is no patch to mark. The newest such pull request counts. ok is false when there is none.
func (s *Service) dismissLost(ctx context.Context, number int64, cmd Command, prs []forge.PullRequest, digest string) (reply string, ok bool, err error) {
	pr, found, err := s.findListed(ctx, prs, digest)
	if err != nil || !found {
		return "", false, err
	}
	ticket, linked := LinkedIssue(pr)
	if why, err := s.openRefusal(ctx, pr, ticket, linked); err != nil || why != "" {
		if err != nil {
			return "", false, err
		}
		return s.dismissRefusal(number, cmd, digest, why), true, nil
	}
	o := s.releasePull(ctx, ticket, pr)
	if !o.written && o.note == "" {
		return "", false, nil // closed since it was listed: nothing was written
	}
	s.Log.Info("answered the dismissal of a CI handoff that only the Before merging block listed", "issue", number, "digest", digest, "author", cmd.Author, "pull", pr.Number, "updated", o.written)
	s.syncNext(ctx, ticket)

	lead := fmt.Sprintf("The patch of the CI handoff `%s` is in no text of [#%d](%s): only the **Before merging** block listed it. Nothing was applied.", digest, pr.Number, pr.URL)
	// The command names this handoff itself; the outcome's lines name any other that left with it.
	o.lost = slices.DeleteFunc(o.lost, func(e nextactions.GateEntry) bool { return e.Digest == digest })
	rest := replyLines(o.lines())
	if !o.written {
		return "❌ " + lead + rest + "\n\nIf the block still lists it, post the command again.", true, nil
	}
	state := ""
	switch {
	case len(o.pending) > 0 && !o.ready:
		state = " The pull request stays a draft: other CI changes still wait, as the block lists."
	case len(o.pending) > 0:
		state = " The pull request is ready, but other CI changes still wait, as the block lists."
	case o.ready:
		state = " The pull request is ready."
	}
	return "✅ " + lead + " It left the block." + state + " If the change is still wanted, look for the patch in the edit history of the description." + rest, true, nil
}

// findListed selects the newest of prs that is open, that the engine gates and whose block lists the digest.
func (s *Service) findListed(ctx context.Context, prs []forge.PullRequest, digest string) (forge.PullRequest, bool, error) {
	for _, pr := range slices.Backward(prs) {
		listed := slices.ContainsFunc(nextactions.GateEntries(pr.Body), func(e nextactions.GateEntry) bool { return e.Digest == digest })
		if !listed {
			continue
		}
		gated, err := s.gated(ctx, pr)
		if err != nil {
			return forge.PullRequest{}, false, err
		}
		if gated {
			return pr, true, nil
		}
	}
	return forge.PullRequest{}, false, nil
}

// replyLines puts the lines of a step after the text of a command's reply.
func replyLines(lines []string) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString("\n\n⚠️ " + l)
	}
	return b.String()
}

// openRefusal says why a handoff of the open pull request pr may not be dismissed (TD-6), "" when it
// may: the harness must have opened pr for a ticket (linked, ok), and no agent may be working on that
// ticket.
func (s *Service) openRefusal(ctx context.Context, pr forge.PullRequest, ticket int64, linked bool) (string, error) {
	if !s.isBot(pr.Author) || !linked {
		return fmt.Sprintf("Pull request #%d is open and was not opened by the harness for a ticket: `/ai dismiss-ci` clears a handoff of an open pull request only when the harness opened it, or a handoff of a merged pull request.", pr.Number), nil
	}
	t, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		return "", fmt.Errorf("get issue #%d: %w", ticket, err)
	}
	if t.HasLabel(labelWorking) {
		return fmt.Sprintf("An agent is working on ticket #%d. Post the command again once the run ends.", ticket), nil
	}
	return "", nil
}

// notDismissable says why a handoff that is neither applied nor dismissed may not be dismissed, ""
// when it may. On an open pull request it must be pending, the rule the "Before merging" block lists
// by (TD-4), whether or not its change is on the default branch; on a merged one it must wait
// (notWaiting).
func (s *Service) notDismissable(ctx context.Context, t dismissTarget) (string, error) {
	if !t.pr.Open {
		return s.notWaiting(ctx, t)
	}
	pending, err := s.pendingPatches(ctx, t.pr, t.pr.Body)
	if err != nil {
		return "", err
	}
	for _, p := range pending {
		if p.Digest == t.handoff.Digest {
			return "", nil
		}
	}
	return fmt.Sprintf("A later handoff of pull request #%d replaced `%s`: dismiss that one, if it is not wanted either.", t.pr.Number, t.handoff.Digest), nil
}

// findDismissTarget reads the harness's texts of prs, the thread's pull requests (dismissPulls), and
// selects the newest handoff whose shown patch has the digest (EC-19).
func (s *Service) findDismissTarget(ctx context.Context, prs []forge.PullRequest, digest string) (dismissTarget, bool, error) {
	var t dismissTarget
	found := false
	for _, pr := range prs {
		comments, err := s.T.ListComments(ctx, pr.Number)
		if err != nil {
			return dismissTarget{}, false, fmt.Errorf("list comments of #%d: %w", pr.Number, err)
		}
		hs := cihandoff.Read(nextactions.BotTexts(pr, comments, s.Bot))
		for _, h := range hs {
			if h.Digest == digest {
				t, found = dismissTarget{pr: pr, handoff: h, handoffs: hs}, true
			}
		}
	}
	return t, found, nil
}

// dismissPulls lists the pull requests a command on is reads, by number: is itself when it is a pull
// request (open or merged), else the open and merged pull requests linked to it.
func (s *Service) dismissPulls(ctx context.Context, is forge.Issue) ([]forge.PullRequest, error) {
	open, err := s.T.ListPullRequests(ctx)
	if err != nil {
		return nil, fmt.Errorf("list pull requests: %w", err)
	}
	merged, err := s.T.ListMergedPullRequests(ctx)
	if err != nil {
		return nil, fmt.Errorf("list merged pull requests: %w", err)
	}
	var out []forge.PullRequest
	for _, pr := range append(open, merged...) {
		if is.IsPull && pr.Number == is.Number {
			return []forge.PullRequest{pr}, nil
		}
		if n, ok := LinkedIssue(pr); !is.IsPull && ok && n == is.Number {
			out = append(out, pr)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

// notWaiting says why a handoff no longer waits (TD-3): a later handoff of its pull request replaced
// it, or its change is on the default branch. It is "" when the handoff waits.
func (s *Service) notWaiting(ctx context.Context, t dismissTarget) (string, error) {
	h := t.handoff
	if len(h.Latest) == 0 {
		return fmt.Sprintf("A later handoff of pull request #%d replaced `%s`: dismiss that one, if it is not wanted either.", t.pr.Number, h.Digest), nil
	}
	base, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return "", fmt.Errorf("read the default branch: %w", err)
	}
	waiting, err := cihandoff.Waiting(ctx, []cihandoff.Handoff{h}, nextactions.DefaultTree(s.T, base))
	if err != nil {
		return "", err
	}
	if len(waiting) == 0 {
		return fmt.Sprintf("The change of `%s` is already on `%s`, so it is not listed as waiting.", h.Digest, base), nil
	}
	return "", nil
}

// writeDismissal writes the dismissal into the text that holds the handoff, then reads it back
// (TD-7). by is the login the text's dismissed marker names once the write holds: the author, or the
// person whose dismissal of the same digest is there instead (EC-18). When a concurrent write of the
// text dropped the marker, it writes again; after dismissWrites writes it fails, so the command stays
// pending and the job fails visibly (EC-21).
func (s *Service) writeDismissal(ctx context.Context, pull int64, h cihandoff.Handoff, digest, user string) (by string, err error) {
	writes := 0
	_, err = s.writeChecked(ctx, pull, h.Text.CommentID, func(body string) (string, error) {
		if by = cihandoff.DismissedBy(body, digest); by != "" {
			return body, nil
		}
		if writes++; writes > 1 {
			s.Log.Warn("the dismissal of a CI handoff was overwritten; writing it again", "issue", pull, "digest", digest, "author", user)
		}
		start := digestBlock(body, digest)
		if start < 0 {
			return "", fmt.Errorf("the text that holds the handoff %s of #%d no longer shows its patch", digest, pull)
		}
		return cihandoff.DismissedText(body, start, digest, user), nil
	})
	if err != nil {
		return "", fmt.Errorf("dismiss %s in #%d: %w", digest, pull, err)
	}
	return by, nil
}

// digestBlock is where the last block of a text whose patch has the digest starts, -1 when there is none.
func digestBlock(body, digest string) int {
	start := -1
	for _, b := range cihandoff.Blocks(body) {
		if cihandoff.Digest(b.Patch) == digest {
			start = b.Start
		}
	}
	return start
}

// editText replaces a text of the harness: a comment, or the description of a pull request (id 0).
func (s *Service) editText(ctx context.Context, pull, commentID int64, body string) error {
	if commentID != 0 {
		if err := s.T.EditComment(ctx, commentID, body); err != nil {
			return fmt.Errorf("edit comment %d: %w", commentID, err)
		}
		return nil
	}
	if err := s.T.EditPullRequestBody(ctx, pull, body); err != nil {
		return fmt.Errorf("edit the description of #%d: %w", pull, err)
	}
	return nil
}

// readText reads a text of the harness as it is now: a comment of the pull request, or its
// description (id 0).
func (s *Service) readText(ctx context.Context, pull, commentID int64) (string, error) {
	if commentID == 0 {
		is, err := s.T.GetIssue(ctx, pull)
		if err != nil {
			return "", fmt.Errorf("read the description of #%d: %w", pull, err)
		}
		return is.Body, nil
	}
	comments, err := s.T.ListComments(ctx, pull)
	if err != nil {
		return "", fmt.Errorf("list comments of #%d: %w", pull, err)
	}
	for _, c := range comments {
		if c.ID == commentID {
			return c.Body, nil
		}
	}
	return "", fmt.Errorf("comment %d of #%d: %w", commentID, pull, forge.ErrNotFound)
}
