package dispatch

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
)

// `/ai tests-run <suite>` and `/ai dismiss-tests <suite> [reason]` record an opt-in test suite of
// .ai-harness/project.yaml (opt_in_tests) as run or dismissed by the commenter, on an open pull
// request the harness opened: a record line (optin.RecordLine) goes into its description, and the
// suite leaves the pull request's block. They run no agent and write to no branch, as `/ai
// dismiss-ci` does: a refusal is a reply that writes nothing, and a forge failure withdraws the claim
// so the command stays pending.

const (
	verbTestsRun     = "tests-run"
	verbDismissTests = "dismiss-tests"
)

// recordWrites is how many times a record is written before the command gives up: a first write,
// then at most two more when a concurrent write of the description dropped it (EC-11 of #510).
const recordWrites = 3

// recording serialises `/ai tests-run` and `/ai dismiss-tests` in this process, from the first read
// of the description to the last sync, so two of them handled at once leave one record and the later
// one is answered as already recorded (EC-10 of #510). It is a package variable, not a Service field,
// because Service values are copied. Across jobs, the read-back of writeRecord is the only guard.
var recording sync.Mutex

// recordTests answers `/ai tests-run` and `/ai dismiss-tests`.
func (s *Service) recordTests(ctx context.Context, number int64, cmd Command) error {
	mine, won, err := s.claimReply(ctx, number, cmd, replyBody(cmd, "⏳ Recording the opt-in test suite… This comment will be replaced by the result. [Run log]("+s.RunURL+")"))
	if err != nil || !won {
		return err
	}
	recording.Lock()
	body, err := s.recordSuite(ctx, number, cmd)
	recording.Unlock()
	if err != nil {
		if derr := s.T.DeleteComment(ctx, mine.ID); derr != nil {
			s.Log.Warn("cannot withdraw the claim of a failed command", "issue", number, "command", cmd.CommentID, "error", derr)
		}
		return fmt.Errorf("/ai %s on #%d: %w", cmd.Verb, number, err)
	}
	return s.T.EditComment(ctx, mine.ID, replyBody(cmd, body))
}

// testsArgs splits the arguments of the command: the suite, then the reason of a dismissal.
func testsArgs(args string) (suite, reason string) {
	args = strings.TrimSpace(args)
	suite, reason, _ = strings.Cut(args, " ")
	return strings.TrimSpace(suite), strings.TrimSpace(reason)
}

// recordSuite does the command and returns the reply. A refusal is a reply, not an error: errors are
// the forge failing, and leave the command to a rerun.
func (s *Service) recordSuite(ctx context.Context, number int64, cmd Command) (string, error) {
	suite, reason := testsArgs(cmd.Args)
	refuse := func(pull int64, why string) (string, error) {
		s.Log.Info("refused to record an opt-in test suite", "issue", number, "pull", pull, "suite", suite, "author", cmd.Author, "reason", why)
		return refusal("❌ " + why + "\n\nNothing was written."), nil
	}
	pr, ok, err := s.harnessPull(ctx, number)
	if err != nil {
		return "", err
	}
	if !ok {
		return refuse(0, fmt.Sprintf("`/ai %s` works only on an open pull request the harness opened for a ticket, not on a ticket, a person's pull request, or a merged or closed one.", cmd.Verb))
	}
	var rules []optin.Suite
	if s.States != nil {
		rules = s.States.Project.OptInTests
	}
	if len(rules) == 0 {
		return refuse(pr.Number, "This repository declares no opt-in test suite (`opt_in_tests` in `.ai-harness/project.yaml`).")
	}
	files, err := s.T.ListPullRequestFiles(ctx, pr.Number)
	if err != nil {
		return "", fmt.Errorf("list the files of #%d: %w", pr.Number, err)
	}
	applying := optin.Due(rules, files, nil)
	var target optin.Pending
	found := false
	for _, p := range applying {
		if p.Name == suite {
			target, found = p, true
		}
	}
	if !found {
		return refuse(pr.Number, unknownSuite(cmd.Verb, suite, rules, applying))
	}
	r := optin.Record{Suite: suite, Outcome: optin.OutcomeRun, By: cmd.Author, Command: cmd.CommentID}
	detail := target.Command
	if cmd.Verb == verbDismissTests {
		r.Outcome, detail = optin.OutcomeDismissed, reason
	}
	got, err := s.writeRecord(ctx, number, pr.Number, r, detail)
	if err != nil {
		return "", err
	}
	if got.Command != r.Command {
		return refuse(pr.Number, fmt.Sprintf("`%s` is already recorded: %s by @%s.", suite, outcomeText(got.Outcome), got.By))
	}
	s.Log.Info("recorded an opt-in test suite", "issue", number, "pull", pr.Number, "suite", suite, "author", cmd.Author, "outcome", r.Outcome)
	if ticket, ok := LinkedIssue(pr); ok {
		s.syncNext(ctx, ticket)
	}
	if r.Outcome == optin.OutcomeRun {
		return fmt.Sprintf("✅ Recorded `%s` (`%s`) as run by @%s. It is no longer listed in the block of this pull request.", suite, target.Command, cmd.Author), nil
	}
	if why := optin.OneLine(reason); why != "" {
		return fmt.Sprintf("⏭️ Recorded `%s` as dismissed by @%s: %s. It is no longer listed in the block of this pull request.", suite, cmd.Author, neutralise(why)), nil
	}
	return fmt.Sprintf("⏭️ Recorded `%s` as dismissed by @%s, with no reason given. It is no longer listed in the block of this pull request.", suite, cmd.Author), nil
}

// harnessPull is the pull request number when it is open, the harness opened it, and it links to a
// ticket; false otherwise.
func (s *Service) harnessPull(ctx context.Context, number int64) (forge.PullRequest, bool, error) {
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return forge.PullRequest{}, false, fmt.Errorf("get issue #%d: %w", number, err)
	}
	if !is.IsPull {
		return forge.PullRequest{}, false, nil
	}
	open, err := s.T.ListPullRequests(ctx)
	if err != nil {
		return forge.PullRequest{}, false, fmt.Errorf("list pull requests: %w", err)
	}
	for _, pr := range open {
		if pr.Number != number {
			continue
		}
		_, linked := LinkedIssue(pr)
		return pr, pr.Open && linked && strings.EqualFold(pr.Author, s.Bot), nil
	}
	return forge.PullRequest{}, false, nil
}

// unknownSuite says why the suite cannot be recorded (no suite named, unknown, or not applying), and
// lists the suites that apply (EC-7 of #510).
func unknownSuite(verb, suite string, rules []optin.Suite, applying []optin.Pending) string {
	var why string
	switch {
	case suite == "":
		why = fmt.Sprintf("Name the suite, for example `/ai %s <suite>`.", verb)
	case !knownSuite(rules, suite):
		why = fmt.Sprintf("`%s` is not an opt-in test suite of this repository.", optin.OneLine(suite))
	default:
		why = fmt.Sprintf("`%s` does not apply to this pull request: none of its paths changed.", suite)
	}
	if len(applying) == 0 {
		return why + " No suite applies to this pull request."
	}
	names := make([]string, len(applying))
	for i, p := range applying {
		names[i] = p.Name
	}
	return why + " The suites that apply: " + quoteAll(names) + "."
}

func knownSuite(rules []optin.Suite, name string) bool {
	for _, r := range rules {
		if r.Name == name {
			return true
		}
	}
	return false
}

func outcomeText(outcome string) string {
	if outcome == optin.OutcomeDismissed {
		return "dismissed"
	}
	return "run"
}

// writeRecord writes the record into the description of pull request pull, unless the description
// already holds one for the suite, and reads it back. It returns the suite's record once the write
// holds: r, or the record of another command that is there first (EC-10). When a concurrent write of
// the description dropped the record, it writes again; after recordWrites writes it fails, so the
// command stays pending (EC-11). Each write starts from the description it read, so two commands
// never leave two lines for one suite.
func (s *Service) writeRecord(ctx context.Context, issue, pull int64, r optin.Record, detail string) (optin.Record, error) {
	line := optin.RecordLine(r, detail)
	for attempt := 0; ; attempt++ {
		body, err := s.readText(ctx, pull, 0)
		if err != nil {
			return optin.Record{}, err
		}
		if got, ok := optin.Find(nextactions.Records(body), r.Suite); ok {
			return got, nil
		}
		if attempt == recordWrites {
			return optin.Record{}, fmt.Errorf("the record of %s in #%d was overwritten %d times", r.Suite, pull, recordWrites)
		}
		if attempt > 0 {
			s.Log.Warn("the record of an opt-in test suite was overwritten; writing it again", "issue", issue, "pull", pull, "suite", r.Suite, "author", r.By)
		}
		if err := s.editText(ctx, pull, 0, nextactions.InsertAbove(body, line)); err != nil {
			return optin.Record{}, err
		}
	}
}
