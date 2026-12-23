package dispatch

import (
	"errors"
	"fmt"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/preflight"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
)

// preflightAdvice is the advice of a run whose preflight failed (#474, FR-13): the failed check and
// why, the excerpt of its output, who can fix it, and how to run the agent again.
func preflightAdvice(pf *preflight.Error, again string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "🚫 **The agent could not start: the preflight check `%s` failed.** %s. No agent process started.", pf.Check, strings.TrimSuffix(pf.Reason, "."))
	if pf.Excerpt != "" {
		fence := codeFence(pf.Excerpt)
		fmt.Fprintf(&b, "\n\n%s\n%s\n%s\n\n", fence, pf.Excerpt, fence)
	} else {
		b.WriteString(" ")
	}
	fmt.Fprintf(&b, "%s A retry fails the same way until then. Once it is fixed, %s to run the agent again: a new job runs the preflight again.", pf.Owner, again)
	return b.String()
}

// askRetryLine is the line after the error of a failed `/ai ask`, on a ticket, a pull request or a
// line: the run log and the advice to post the command again, or the honest advice when a retry
// cannot help.
func askRetryLine(err error, runURL string) string {
	if agent.CannotStart(err) {
		return cannotStartAdvice(err, "post `/ai ask` again") + fmt.Sprintf("\n\n[Run log](%s).", runURL)
	}
	return fmt.Sprintf("[Run log](%s). Post the command again to retry.", runURL)
}

// cannotStartAdvice is what a failure comment says, instead of its retry line, when the agent's
// process could not start because of its inputs (agent.CannotStart): the cause, that a retry fails
// the same way until the cause is removed, and what to do. again is how the surface runs the agent
// again once the cause is removed ("comment `/ai retry`").
//
// The sandbox that cannot start, and a full text of a cut part the engine could not write (a
// *textWriteError, #466) or read before the call (a *textReadError, #548), name their cause and the
// runner's fix. There are two other causes. A task over taskLimit (a *taskTooLargeError) names its largest part: the
// advice says how to shorten it, or, when no person can, to report it to the harness maintainers. A
// command line too large for the system (an argument over agent.MaxArgLen, or an exec that failed
// with E2BIG) is the agent's definition, since the task reaches the agent on stdin: no part of the
// ticket a person can shorten fixes it, and only the harness maintainers can (A-2).
func cannotStartAdvice(err error, again string) string {
	var sb *sandbox.Error
	if errors.As(err, &sb) {
		return fmt.Sprintf("🚫 **The agent could not start: the sandbox cannot start.** %s. No agent process started, and no check ran. A retry fails the same way until the runner is fixed. "+
			"**Fix:** %s Once the runner is fixed, %s to run the agent again.", sb.Cause, sb.Fix, again)
	}
	var pf *preflight.Error
	if errors.As(err, &pf) {
		return preflightAdvice(pf, again)
	}
	var big *taskTooLargeError
	if errors.As(err, &big) {
		head := fmt.Sprintf("🚫 **The agent could not start: its task is too large.** It is %d bytes, over the limit of %d. A retry fails the same way until %s is shortened. ", big.size, big.limit, big.part)
		if big.shorten == "" {
			return head + fmt.Sprintf("The engine writes that part, and nothing in this ticket can shorten it: report this to the harness maintainers. Once they have fixed it, %s to run the agent again.", again)
		}
		return head + fmt.Sprintf("To do so, %s, then %s to run the agent again.", big.shorten, again)
	}
	var unread *textReadError
	if errors.As(err, &unread) {
		return fmt.Sprintf("🚫 **The agent could not start: could not read the full text of %s at `%s`.** The cause: %s. Its task names that file, and an agent that cannot read the whole text works from part of it, so no agent process started. "+
			"**Fix:** make sure nothing on the runner removes or changes the files under its temporary directory (`TMPDIR`, else `/tmp`) while a job runs, and that the job's sandbox can read them, then %s to run the agent again: a new run writes the full texts again.",
			unread.part, unread.path, strings.TrimSuffix(unread.err.Error(), "."), again)
	}
	var text *textWriteError
	if errors.As(err, &text) {
		return fmt.Sprintf("🚫 **The agent could not start: %s.** Its task names that file, and an agent that cannot read the whole text works from part of it, so no agent process started. "+
			"A retry fails the same way until the cause is removed. **Fix:** make the runner's temporary directory (`TMPDIR`, else `/tmp`) writable and give it room, then %s to run the agent again.", text.Error(), again)
	}
	return fmt.Sprintf("🚫 **The agent could not start: its command line is too large for the system.** A retry fails the same way until the cause is removed. "+
		"The agent's definition (its prompt, its subagents or its tool rules) is too large for the command line, and nothing in this ticket can shorten it: report this to the harness maintainers. "+
		"Once they have fixed it, %s to run the agent again.", again)
}
