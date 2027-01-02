package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// A state run that the job deadline stopped, and whose work is on the ticket's branch (unfinished.go), is
// continued once per stay without a command (#841). The stopped run's report carries continueMark, which makes
// the agent due again (Service.due); only then does ai/working go, which starts the job that runs it. When the
// job ends in between, the sweep takes the label off.

const (
	// continueMark is on the report of a run that the next job continues, on a line after the run tag.
	continueMark = "<!-- ai-harness:continue-run -->"
	// noCallMark is on the report of a run that the job's time ended before its agent's first call: it is no
	// deadline stop, so it does not use up the continuation of the stay.
	noCallMark = "<!-- ai-harness:no-agent-call -->"
)

// anyContinuation finds both marks, which only the engine writes (neutralise).
var anyContinuation = regexp.MustCompile(`(?i)ai-harness:(?:continue-run|no-agent-call)`)

// markedAfterTag tells whether mark is on a line of its own after the last run tag of a comment's body, where
// the engine puts nothing an agent or a person wrote.
func markedAfterTag(body, mark string) bool {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	tags := runMarker.FindAllStringIndex(body, -1)
	if len(tags) == 0 {
		return false
	}
	for line := range strings.Lines(body[tags[len(tags)-1][1]:]) {
		if strings.TrimSuffix(line, "\n") == mark {
			return true
		}
	}
	return false
}

// toContinue tells whether the run that a comment of the harness account reports is to be continued.
func toContinue(body string) bool { return markedAfterTag(body, continueMark) }

// deadlineStopped tells whether the job deadline stopped a run of the agent in this stay, other than the one
// of the comment claim. A run whose agent made no call was not stopped (EC-4 of #841).
func deadlineStopped(comments []forge.Comment, bot, agentName string, entry, claim int64) bool {
	for _, r := range runRecords(comments, bot, agentName, entry) {
		if r.comment.ID == claim || markedAfterTag(r.comment.Body, noCallMark) {
			continue
		}
		// An unreadable record gives a run with none, which a run refused before its start has too.
		if run, ok, _ := usage.Read(r.comment.Body); ok && run.Record != nil && run.Cause == usage.CauseJobDeadline {
			return true
		}
	}
	return false
}

// continuation decides whether the next job continues the run that err stopped, with what became of its work.
// note is what the report of a run that is not continued says of it, "" for nothing. It logs why a deadline
// stop with kept work is not continued.
func (r *stateRun) continuation(ctx context.Context, err error, saved *savedWork) (again bool, note string) {
	if saved.lost != "" || r.causeOf(err) != usage.CauseJobDeadline {
		return false, ""
	}
	why, note, rerr := r.whyNotContinued(ctx)
	if rerr != nil {
		r.logNotContinued("the ticket cannot be read", "error", rerr)
		return false, ""
	}
	if why != "" {
		r.logNotContinued(why)
	}
	return why == "", note
}

// whyNotContinued is why a deadline stop whose work is on the ticket's branch is not continued, "" when it is,
// and the note of its report.
func (r *stateRun) whyNotContinued(ctx context.Context) (why, note string, err error) {
	s, number := r.s, r.is.Number
	if !s.LabelJobs {
		return "the platform starts no job for the engine's label change", "", nil
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return "", "", fmt.Errorf("get issue #%d: %w", number, err)
	}
	if !is.Open {
		return "the ticket is closed", "", nil
	}
	events, err := s.T.LabelEvents(ctx, number)
	if err != nil {
		return "", "", fmt.Errorf("label events of #%d: %w", number, err)
	}
	if !is.HasLabel(r.state.Label) || entryID(events, r.state.Label) != r.entry {
		return "the ticket left the state", "", nil
	}
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return "", "", fmt.Errorf("list comments of #%d: %w", number, err)
	}
	if deadlineStopped(comments, s.Bot, r.agent.Name, r.entry, r.claim.ID) {
		return "the job deadline stopped an earlier run of this stay",
			fmt.Sprintf("The engine does not continue it again by itself: the job's time already ran out on an earlier run of this stay in **%s**.", r.state.Column), nil
	}
	return "", "", nil
}

// logNotContinued logs why a deadline stop with kept work is not continued.
func (r *stateRun) logNotContinued(why string, more ...any) {
	r.s.Log.Warn("stopped run not continued by itself", append([]any{"issue", r.is.Number, "agent", r.agent.Name, "branch", r.work.branch,
		"cause", string(usage.CauseJobDeadline), "reason", why}, more...)...)
}

// handToNextJob releases the ticket once the report that makes its agent due again is posted: the label's
// removal starts the job that continues the run. This job starts no agent on the ticket any more.
func (r *stateRun) handToNextJob(ctx context.Context) {
	s, number := r.s, r.is.Number
	if r.markedLost(ctx) { // the report was not posted: the ticket is another run's
		return
	}
	if s.handedOver == nil {
		s.handedOver = map[int64]bool{}
	}
	s.handedOver[number] = true
	s.setAgentLabel(ctx, number, "")
	s.syncNext(ctx, number)
	s.Log.Info("stopped run handed over: the next job continues it", "issue", number, "agent", r.agent.Name, "branch", r.work.branch,
		"cause", string(usage.CauseJobDeadline))
}
