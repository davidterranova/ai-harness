package agent

import (
	"errors"
	"syscall"
)

// ErrCannotStart is matched (errors.Is) by every error that kept the agent's process from starting
// because of its inputs: a retry fails the same way until the cause is removed.
var ErrCannotStart = errors.New("the agent cannot start")

// StartError is why a run could not start its process: an argument over MaxArgLen, or an exec that
// failed with E2BIG. It matches ErrCannotStart.
type StartError struct {
	// Reason says what was too large, without its content.
	Reason string
	// Err is the underlying error, if any.
	Err error
}

func (e *StartError) Error() string {
	if e.Err == nil {
		return "cannot start the agent: " + e.Reason
	}
	return "cannot start the agent: " + e.Reason + ": " + e.Err.Error()
}

func (e *StartError) Is(target error) bool { return target == ErrCannotStart }

func (e *StartError) Unwrap() error { return e.Err }

// CannotStart reports whether err says the agent's process cannot start with its inputs: an
// ErrCannotStart, or an E2BIG from anywhere (a runner that wraps it, too), so that callers need not
// import syscall or match on the error's text.
func CannotStart(err error) bool {
	return errors.Is(err, ErrCannotStart) || errors.Is(err, syscall.E2BIG)
}
