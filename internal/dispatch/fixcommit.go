package dispatch

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// The request's commit of a fix round: the commit of the parent pull request the request was made on,
// whose CI failure the implementer of the fix part gets (#628). It is stored once, in the round's claim
// on the ticket, which is written before the trunk merge moves the parent branch: later rounds, a
// resumed round and a replay read it there (TD-1). A record counts only when the whole comment is a
// claim the engine wrote, so a look-alike in quoted or agent text never does (TD-5).

// fixClaimText is what a claim of a fix round says to people, before its markers.
const fixClaimText = "**ai-harness**: opening the fix part for this request."

// fixCommitFmt records the request's commit, on the line after the claim's fix-round marker.
const fixCommitFmt = "<!-- ai-harness:fix-commit #%d entry=%d pull=%d commit=%s -->"

// fixClaimTag matches a whole claim comment. Its last four groups are the ticket, the entry, the parent
// pull request and the commit of the record, empty for a claim without one.
var fixClaimTag = regexp.MustCompile(`\A` + regexp.QuoteMeta(fixClaimText) +
	`\n\n<!-- ai-harness:fix-round #\d+ entry=\d+ source=(?:review|comment):\d+ -->` +
	`(?:\n<!-- ai-harness:fix-commit #(\d+) entry=(\d+) pull=(\d+) commit=(\S+) -->)?\z`)

// fixCommit is the request's commit of a fix round, on the parent pull request Pull.
type fixCommit struct {
	SHA  string // the full hash, in lower case; "" when the commit is unknown
	Pull int64
	Why  string // why the commit is unknown
}

// fixCommitOn is the request's commit from a value the platform or the engine's review marker gave:
// unknown when the value is not a full hash, or when the pull request comes from a fork (FR-8).
func fixCommitOn(pr forge.PullRequest, value string) fixCommit {
	c := fixCommit{SHA: reviewedCommit(value), Pull: pr.Number}
	switch {
	case pr.Fork:
		c.SHA, c.Why = "", "the parent pull request comes from a fork"
	case value == "":
		c.Why = "the review records no commit"
	case c.SHA == "":
		c.Why = fmt.Sprintf("%q is not a full commit hash", value)
	}
	return c
}

// reviewFixCommit is the commit a review of the parent pull request looked at (TD-3): the one the
// engine's own marker records for this stay in review, and the platform's for a person's review.
func (s *Service) reviewFixCommit(rv forge.Review, pr forge.PullRequest, number, entry int64) fixCommit {
	if rv.Author != s.Bot {
		return fixCommitOn(pr, rv.Commit)
	}
	m, ok := lastReviewMarker(rv.Body)
	if !ok || !m.of(number, entry) {
		return fixCommitOn(pr, "")
	}
	return fixCommitOn(pr, m.Head)
}

// headFixCommit is the head of the parent pull request, for a `/ai fix`: read when the job handles the
// comment, before the engine changes the branch (TD-2). A failed read leaves the commit unknown.
func (s *Service) headFixCommit(ctx context.Context, pr forge.PullRequest) fixCommit {
	if pr.Fork {
		return fixCommitOn(pr, "")
	}
	sha, err := s.T.BranchHead(ctx, pr.Head)
	if err != nil {
		return fixCommit{Pull: pr.Number, Why: fmt.Sprintf("read the head of %s: %v", pr.Head, err)}
	}
	return fixCommitOn(pr, sha)
}

// fixClaimBody is the claim of a fix round, with the record of the request's commit when it is known.
func fixClaimBody(number, entry int64, kind string, source int64, commit fixCommit) string {
	body := fixClaimText + "\n\n" + fmt.Sprintf(fixRoundFmt, number, entry, kind, source)
	if commit.SHA != "" {
		body += "\n" + fmt.Sprintf(fixCommitFmt, number, entry, commit.Pull, commit.SHA)
	}
	return body
}

// recordedFixCommit reads the request's commit from the claim of the ticket's fix round. bare is set
// when that claim is a whole one of the engine without a record, which settleFixCommit may complete.
func recordedFixCommit(comments []forge.Comment, bot string, number, entry int64) (commit fixCommit, bare bool) {
	id, _, _, ok := fixRoundClaim(comments, bot, number, entry)
	if !ok {
		return fixCommit{Why: "the fix round has no claim"}, false
	}
	var m []string
	for _, c := range comments {
		if c.ID == id {
			m = fixClaimTag.FindStringSubmatch(strings.TrimSpace(strings.ReplaceAll(c.Body, "\r\n", "\n")))
		}
	}
	switch {
	case m == nil:
		return fixCommit{Why: "the claim of the fix round is not as the engine writes it"}, false
	case m[4] == "":
		return fixCommit{Why: "the claim of the fix round records no commit"}, true
	case m[1] != strconv.FormatInt(number, 10) || m[2] != strconv.FormatInt(entry, 10):
		return fixCommit{Why: "the commit recorded in the claim is of another fix round"}, false
	}
	sha := reviewedCommit(m[4])
	if sha == "" {
		return fixCommit{Why: fmt.Sprintf("the claim records %q, which is not a full commit hash", m[4])}, false
	}
	pull, err := strconv.ParseInt(m[3], 10, 64)
	if err != nil {
		return fixCommit{Why: fmt.Sprintf("the claim records pull request %q", m[3])}, false
	}
	return fixCommit{SHA: sha, Pull: pull}, false
}

// settleFixCommit makes sure, before the part of a fix round is created, that the round's claim records
// the request's commit. A claim made from a review and left without one is completed: the review still
// gives its commit. One made from a `/ai fix` is not: the head at the time of the comment is gone
// (TD-6). Whatever is missing is logged and never stops the round (NFR-4).
func (s *Service) settleFixCommit(ctx context.Context, number, entry int64, src fixSource) {
	why := src.Commit.Why
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		why = fmt.Sprintf("list comments of #%d: %v", number, err)
	} else {
		recorded, bare := recordedFixCommit(comments, s.Bot, number, entry)
		if recorded.SHA != "" {
			return
		}
		if why == "" {
			why = recorded.Why
		}
		claim, kind, source, _ := fixRoundClaim(comments, s.Bot, number, entry)
		if bare && kind == sourceReview && src.Kind == kind && src.ID == source && src.Commit.SHA != "" {
			err := s.T.EditComment(ctx, claim, fixClaimBody(number, entry, kind, source, src.Commit))
			if err == nil {
				s.Log.Info("commit of the fix request added to its claim", "issue", number, "pull", src.Commit.Pull, "commit", src.Commit.SHA)
				return
			}
			why = fmt.Sprintf("add the commit to the claim: %v", err)
		}
	}
	s.Log.Warn("the commit of the fix request is unknown: its part gets no CI section", "issue", number, "source", src.Kind, "error", why)
}

// requestCommit is the request's commit of the fix part number, whose marker names parent and entry.
// Anyone who can write an issue body can write the marker, so the issue must be the part it names. An
// unknown commit is an error that says why.
func (s *Service) requestCommit(ctx context.Context, number, parent, entry int64) (fixCommit, error) {
	if ok, err := s.isFixPart(ctx, number, parent, entry); err != nil {
		return fixCommit{}, err
	} else if !ok {
		return fixCommit{}, fmt.Errorf("#%d is not the fix part of #%d its marker names", number, parent)
	}
	comments, err := s.T.ListComments(ctx, parent)
	if err != nil {
		return fixCommit{}, fmt.Errorf("list comments of #%d: %w", parent, err)
	}
	commit, _ := recordedFixCommit(comments, s.Bot, parent, entry)
	if commit.SHA == "" {
		return fixCommit{}, errors.New(commit.Why)
	}
	return commit, nil
}
