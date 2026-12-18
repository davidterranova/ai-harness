package dispatch

import (
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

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
// Today the only such cause is a command line too large for the system (an argument over
// agent.MaxArgLen, or an exec that failed with E2BIG). The task reaches the agent on stdin, so what
// is too large is the agent's definition: no part of the ticket a person can shorten fixes it, and
// only the harness maintainers can (A-2). err is the run's error, kept for the causes to come.
func cannotStartAdvice(_ error, again string) string {
	return fmt.Sprintf("🚫 **The agent could not start: its command line is too large for the system.** A retry fails the same way until the cause is removed. "+
		"The agent's definition (its prompt, its subagents or its tool rules) is too large for the command line, and nothing in this ticket can shorten it: report this to the harness maintainers. "+
		"Once they have fixed it, %s to run the agent again.", again)
}
