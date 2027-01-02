package dispatch

import (
	"context"
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// A run names its unstable checks in the pull request it delivers to (#846): in the description when it
// opens the pull request, else in a comment on it.

// newDescription is the description of pr, the pull request the run is about to open, with the text e and the
// blocks. The section on the unstable checks fits what the blocks leave, the "Before merging" one included:
// the outputs stay under reportLimit, which leaves room for the blocks to grow, and the tail of e is never
// cut (EC-12).
func (r *stateRun) newDescription(ctx context.Context, pr forge.PullRequest, e runEnding) (string, error) {
	plain := e.written()
	pr.Body = r.s.withNext(ctx, r.is.Number, plain)
	notes := r.gate.checkNotes().forPull()
	if notes.empty() {
		return pr.Body, nil
	}
	posted, err := r.s.withPendingGate(ctx, r.is.Number, pr)
	if err != nil {
		return "", err
	}
	blocks := len(posted.Body) - len(plain)
	return r.s.withNext(ctx, r.is.Number, e.within(notes, reportLimit-blocks, maxCommentBody-blocks)), nil
}

// nameUnstable names the run's unstable checks in a comment on pr, the open pull request it delivered to. The
// comment carries the run's usage record, so that its readers count it as the same run. A comment that cannot
// be posted leaves the delivery as it is: note is then the line of the run's closing comment that says so
// (EC-10).
func (r *stateRun) nameUnstable(ctx context.Context, pr forge.PullRequest) (note string) {
	notes := r.gate.checkNotes().forPull()
	if notes.empty() {
		return ""
	}
	e := runEnding{reportView: reportView{
		Full: fmt.Sprintf("The `%s` agent's run that delivered to this pull request met unstable checks ([run log](%s)).", r.agent.Name, r.s.RunURL),
		Tail: "\n\n" + r.closing(usage.OK),
	}}
	if _, err := r.s.T.Comment(ctx, pr.Number, e.with(notes, maxCommentBody)); err != nil {
		r.s.Log.Warn("cannot name the unstable checks on the pull request", "issue", r.is.Number, "agent", r.agent.Name, "pull", pr.Number, "error", err)
		return fmt.Sprintf("%s does not name the unstable checks of this run: the comment on it could not be posted (%s).", pr.URL, neutralise(oneLine(err.Error())))
	}
	return ""
}
