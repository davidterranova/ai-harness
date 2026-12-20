package agent

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// subtypeMaxTurns is the subtype of a result that stopped at the call's turn limit.
const subtypeMaxTurns = "error_max_turns"

// TurnLimitError is the error of a call that stopped at its turn limit (subtype error_max_turns). Its
// text is today's "agent <name> stopped: error_max_turns", so a comment that quotes it reads as before.
type TurnLimitError struct {
	// Agent is the name of the agent whose call stopped.
	Agent string
	// Result is the call's result, with its figures and its session id.
	Result Result
}

func (e *TurnLimitError) Error() string {
	return fmt.Sprintf("agent %s stopped: %s", e.Agent, subtypeMaxTurns)
}

// TimeoutError is the error of a call that ran out of the agent's own timeout. Its text is today's
// "agent <name> timed out after <timeout>".
type TimeoutError struct {
	// Agent is the name of the agent whose call timed out, and Timeout the agent's timeout.
	Agent   string
	Timeout time.Duration
}

func (e *TimeoutError) Error() string {
	return fmt.Sprintf("agent %s timed out after %s", e.Agent, e.Timeout)
}

// ResumeError is the error of a call with Request.Resume set that did not resume the session: its id is
// not a UUID (no process started), the call gave no result event, or it gave an error result after no
// turn that is not a usage-limit stop (the CLI's answer to an unknown session). Run returns whatever
// figures the call reported along with it. Neither field holds the session id.
type ResumeError struct {
	// Agent is the name of the agent whose call did not resume.
	Agent string
	// Reason says why, with the end of the CLI's stderr when there is one.
	Reason string
}

func (e *ResumeError) Error() string {
	return fmt.Sprintf("agent %s did not resume its session: %s", e.Agent, e.Reason)
}

// sessionID matches a UUID, the form of the CLI's session ids.
var sessionID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ValidSessionID reports whether id is a UUID. Only such an id is kept from the stream and passed to
// --resume.
func ValidSessionID(id string) bool {
	return sessionID.MatchString(id)
}

// resumeReason is the reason of a ResumeError: what went wrong, the process's error and the end of its
// stderr, with every occurrence of the session id masked (before the cut, so no part of it is left).
func resumeReason(what, session string, err error, stderr string) string {
	parts := []string{what}
	if err != nil {
		parts = append(parts, err.Error())
	}
	if s := tail(strings.ReplaceAll(stderr, session, "<session>"), 500); s != "" {
		parts = append(parts, s)
	}
	return strings.ReplaceAll(strings.Join(parts, ": "), session, "<session>")
}
