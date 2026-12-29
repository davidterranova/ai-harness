package forge

import (
	"errors"
	"fmt"
)

// ErrHeadMoved is returned by a merge whose pull request no longer has the expected head commit.
var ErrHeadMoved = errors.New("the head of the pull request moved")

// ErrAlreadyMerged is returned by a merge of a pull request that was merged before the call.
var ErrAlreadyMerged = errors.New("the pull request is already merged")

// ErrMergeNotReady is returned by a merge while the platform does not report a clean one: it has not
// computed the merge state or its check has not ended, there is a conflict, or the base moved during
// the merge.
var ErrMergeNotReady = errors.New("the pull request is not ready to merge")

// MergeRefusedError is returned by a merge that the platform refuses although the pull request is
// open at the expected head and merges cleanly: a protected branch, a missing right.
type MergeRefusedError struct {
	// Reason is the platform's reason, in its own words.
	Reason string
}

func (e *MergeRefusedError) Error() string { return "the platform refused the merge: " + e.Reason }

// MergeAnswer is a platform's answer that it did not merge a pull request, and that pull request as
// the adapter read it again after the answer.
type MergeAnswer struct {
	// Reason is the platform's reason, in its own words.
	Reason string
	// Says is ErrHeadMoved or ErrMergeNotReady when the platform's words name that cause, nil
	// otherwise: the read may trail the answer, and what the platform saw may have ended since.
	Says error
	// Merged, Head and State are what the pull request read as, after the answer.
	Merged bool
	Head   string
	State  MergeState
}

// Err is the result of Merges.MergePullRequest for the answer: the one rule of every adapter.
func (a MergeAnswer) Err(number int64, head string) error {
	var cause error
	switch {
	case a.Merged:
		cause = ErrAlreadyMerged
	case a.Head != head || errors.Is(a.Says, ErrHeadMoved):
		cause = ErrHeadMoved
	case a.State != MergeClean || errors.Is(a.Says, ErrMergeNotReady):
		cause = ErrMergeNotReady
	default:
		cause = &MergeRefusedError{Reason: a.Reason}
	}
	return fmt.Errorf("merge pull request #%d at %s: %w", number, head, cause)
}

// CheckMergeHead refuses a merge that names no expected head: a platform would merge any head.
func CheckMergeHead(number int64, head string) error {
	if head == "" {
		return fmt.Errorf("merge pull request #%d: no expected head commit", number)
	}
	return nil
}
