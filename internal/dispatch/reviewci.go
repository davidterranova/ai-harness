package dispatch

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// The reviewer's CI-handoff section (#541, TD-5): a later round hands its CI changes over in a
// comment, so the description's patch may be stale. The section lists the current handoffs
// (cihandoff.Current) and the replaced ones, from the one rule of cihandoff.Read; it never reads the
// replaced line. Its index is fixed, and the patches are a clipped part, so many large patches cannot
// stop a review from starting. Whether the branch holds a handoff is read from the checked-out commit
// (TD-6), so a replay, which checks out the same commit, gives the same section.

// handoffStatus is how the checked-out branch stands to a current handoff's files.
type handoffStatus struct {
	held    []string // the Latest files the branch already holds
	onIt    bool     // every Latest file is held
	unknown bool     // a file could not be read
}

// ciHandoffSections is the reviewer's two parts on the pull request's CI handoffs: the index and the
// current patches. Both are left out when the pull request has no current handoff (FR-4). Comments
// that cannot be listed are logged and leave the parts out, so the review still runs.
func (s *Service) ciHandoffSections(ctx context.Context, issue int64, pr forge.PullRequest) []section {
	comments, err := s.T.ListComments(ctx, pr.Number)
	if err != nil {
		s.Log.Warn("cannot list the comments for the CI handoffs of the review", "issue", issue, "pull", pr.Number, "error", err)
		return nil
	}
	pr.Body = nextactions.Strip(pr.Body)
	hs := cihandoff.Read(nextactions.BotTexts(pr, comments, s.Bot))
	current := cihandoff.Current(hs)
	if len(current) == 0 {
		return nil
	}
	tree := cihandoff.NewTree(s.headFile)
	var index, patches strings.Builder
	index.WriteString("\n## CI handoffs\n\nAgents may not push changes to CI files, so the engine hands them over to a person as patches, in the description or in its comments. The patches listed here are not in the diff you review, except those given as \"already on the branch\": judge them as part of the change. A patch shown elsewhere, the description included, and named below as replaced is not the current change: do not review it as one.\n\nCurrent handoffs, newest first:\n\n")
	for _, h := range current {
		st := branchStatus(ctx, tree, h)
		index.WriteString("- " + currentLine(h, st) + "\n")
		if h.Start >= 0 && !st.onIt {
			fence := codeFence(h.Patch)
			fmt.Fprintf(&patches, "### `%s`, in %s\n\n%sdiff\n%s%s\n\n", h.Digest, h.Text.Where, fence, h.Patch, fence)
		}
	}
	var replaced []string
	for _, h := range hs {
		if len(h.Replaced) > 0 && !h.Settled() {
			replaced = append(replaced, "- "+replacedLine(h, hs))
		}
	}
	if len(replaced) > 0 {
		index.WriteString("\nReplaced handoffs, whose patch for these files is not the current change:\n\n" + strings.Join(replaced, "\n") + "\n")
	}
	out := []section{fixed(ciHandoffsPart, "", index.String())}
	if patches.Len() > 0 {
		out = append(out, clipped(ciPatchesPart, rankHandoffPatches, "\n## Current CI patches\n\n", patches.String(), noLimit, "\n"))
	}
	return out
}

// headFile reads a file of the checked-out commit for cihandoff.Tree.
func (s *Service) headFile(ctx context.Context, p string) (cihandoff.File, error) {
	work := s.workspace()
	if work == nil {
		return cihandoff.File{}, fmt.Errorf("read %s: no checkout", p)
	}
	f, err := work.FileAtHead(ctx, p)
	if err != nil {
		return cihandoff.File{}, fmt.Errorf("read %s at HEAD: %w", p, err)
	}
	return f, nil
}

// branchStatus tells which of a handoff's Latest files the checked-out branch holds.
func branchStatus(ctx context.Context, tree *cihandoff.Tree, h cihandoff.Handoff) handoffStatus {
	missing, err := tree.Unapplied(ctx, h)
	if err != nil {
		return handoffStatus{unknown: true}
	}
	st := handoffStatus{onIt: len(missing) == 0}
	for _, f := range h.Latest {
		if !slices.Contains(missing, f) {
			st.held = append(st.held, f)
		}
	}
	return st
}

// digestOrTooLarge names a handoff by its digest, or says it shows no patch.
func digestOrTooLarge(h cihandoff.Handoff) string {
	if h.Digest == "" {
		return "too large to show"
	}
	return "`" + h.Digest + "`"
}

// currentLine is the index line of a current handoff.
func currentLine(h cihandoff.Handoff, st handoffStatus) string {
	line := fmt.Sprintf("%s, in %s: current for %s", digestOrTooLarge(h), h.Text.Where, quoteAll(h.Latest))
	switch {
	case st.unknown:
		line += "; the engine could not check whether the branch holds it"
	case st.onIt:
		return line + "; already on the branch: the checked-out commit holds its change, so it is in the diff."
	case len(st.held) > 0:
		line += fmt.Sprintf("; the branch already holds %s", quoteAll(st.held))
	}
	if h.Start < 0 {
		return line + "; its patch is too large to show: read its files in its text."
	}
	return line + "; its patch is under \"Current CI patches\"."
}

// replacedLine is the index line of a replaced handoff: each replaced file with the handoff that holds
// its current change.
func replacedLine(h cihandoff.Handoff, hs []cihandoff.Handoff) string {
	var by []string
	for _, r := range h.Replaced {
		n := hs[r.By]
		by = append(by, fmt.Sprintf("`%s` by %s, in %s", r.File, digestOrTooLarge(n), n.Text.Where))
	}
	return fmt.Sprintf("%s, in %s: replaced for %s.", digestOrTooLarge(h), h.Text.Where, strings.Join(by, "; "))
}
