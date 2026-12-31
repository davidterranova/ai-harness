package dispatch

import (
	"fmt"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// stateAfterCancel is what a "⏳" claim of a state's run says follows the cancel of a run that is past
// the job's limit: the reconcile finds it lost (Sweep).
const stateAfterCancel = "The engine then starts it again once, or marks it failed and names the next step, within about 15 minutes."

// commandAfterCancel is stateAfterCancel for the run of the command `/ai <verb>`, which the engine does
// not start again.
func commandAfterCancel(verb string) string {
	return fmt.Sprintf("Then post `/ai %s` again once the ticket no longer has `%s`.", verb, labelWorking)
}

// claimDetails is what a "⏳" claim that names agent a at work holds below its first paragraph: the
// run's times, then placeholderLine. afterCancel is what follows the cancel of a run past its limit.
func (s *Service) claimDetails(a agent.Agent, afterCancel string) string {
	if times := s.runTimes(a, afterCancel); times != "" {
		return times + "\n\n" + s.placeholderLine(a)
	}
	return s.placeholderLine(a)
}

// runTimes says when a run of agent a that is claimed now started, when the engine stops it at the
// latest, and from when a run still active is not normal; "" without a job deadline. The claim is never
// edited to update them. The agent's timeout is named only when it can end a call before the deadline,
// and as the limit of one call: a run can hold several, with checks between them.
func (s *Service) runTimes(a agent.Agent, afterCancel string) string {
	if s.Deadline.IsZero() {
		return ""
	}
	now := s.now()
	text := fmt.Sprintf("Started %s. The engine stops it at %s at the latest, then reports.",
		claimTime(now), claimTime(ceilMinute(s.Deadline)))
	if a.Timeout > 0 && a.Timeout < s.Deadline.Sub(now) {
		text += fmt.Sprintf(" Each call of the agent ends after %s at most.", minutes((a.Timeout + time.Minute - 1).Truncate(time.Minute)))
	}
	return text + fmt.Sprintf("\n\nStill active after %s? That is not normal: cancel the run on its page. %s",
		claimTime(ceilMinute(s.Deadline.Add(JobReserve))), afterCancel)
}

// ceilMinute is t rounded up to a whole minute, so that no limit is shown earlier than it is.
func ceilMinute(t time.Time) time.Time { return t.Add(time.Minute - 1).Truncate(time.Minute) }

// claimTime writes t with its date and time zone, in UTC, to the minute, rounded down.
func claimTime(t time.Time) string { return t.UTC().Format("2006-01-02 15:04 UTC") }
