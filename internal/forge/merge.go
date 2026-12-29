package forge

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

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

// Err is the result of Merges.MergeWithCommit for the answer: the one rule of every adapter.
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

// MergeMethod is a way to merge a pull request, by the name both platforms give it.
type MergeMethod string

// mergeMethods are the methods MergeAtHead tries, in this order.
var mergeMethods = []MergeMethod{"merge", "squash", "rebase"}

// PullState is what decides whether a pull request can be merged, in one read.
type PullState struct {
	Open, Merged, Draft bool
	// Head is the hash of the head commit.
	Head  string
	Merge MergeState
}

// MergeRefusal is a platform's refusal of one merge request.
type MergeRefusal struct {
	// Cause is what the refusal means when a new read of the pull request does not explain it:
	// ErrMergeRefused, ErrHeadMoved or ErrMergePending.
	Cause error
	// Message is the platform's.
	Message string
	// TryNext is set when the refusal may be about the method alone.
	TryNext bool
}

func (r *MergeRefusal) Error() string { return r.Cause.Error() + ": " + r.Message }

func (r *MergeRefusal) Unwrap() error { return r.Cause }

// MergeAtHead is Admin.MergePullRequest for an adapter, so that every platform decides the same way.
// read returns the pull request's state now, and merge asks the platform to merge the commit head by
// one method; its error is a *MergeRefusal when the platform refused. Platforms answer several causes
// with one status, so the pull request is read again after a refusal to tell them apart.
func MergeAtHead(number int64, head string, read func() (PullState, error), merge func(MergeMethod) error) error {
	if head == "" { // without it, a platform merges whatever the head is
		return fmt.Errorf("merge pull request #%d: no head commit given", number)
	}
	if done, err := checkMerge(number, head, read); done || err != nil {
		return err
	}
	var messages []string
	for _, method := range mergeMethods {
		err := merge(method)
		if err == nil {
			return nil
		}
		var refusal *MergeRefusal
		if !errors.As(err, &refusal) {
			return fmt.Errorf("merge pull request #%d: %w", number, err)
		}
		if done, err := checkMerge(number, head, read); done || err != nil {
			return err
		}
		if !refusal.TryNext {
			return fmt.Errorf("merge pull request #%d: %w", number, err)
		}
		if !slices.Contains(messages, refusal.Message) {
			messages = append(messages, refusal.Message)
		}
	}
	return fmt.Errorf("merge pull request #%d: %w: %s", number, ErrMergeRefused, strings.Join(messages, "; "))
}

// checkMerge reads the pull request: done when it is merged already, and an error when it cannot be
// merged at head now. A draft passes whatever its merge state, which may never settle: the platform
// refuses it, and says why.
func checkMerge(number int64, head string, read func() (PullState, error)) (done bool, err error) {
	s, err := read()
	switch {
	case err != nil:
		return false, fmt.Errorf("merge pull request #%d: %w", number, err)
	case s.Merged:
		return true, nil
	case !s.Open:
		return false, fmt.Errorf("merge pull request #%d: it is not open", number)
	case s.Head != head:
		return false, fmt.Errorf("merge pull request #%d: %w: it is %q, not %q", number, ErrHeadMoved, s.Head, head)
	case s.Merge != MergeClean && !s.Draft:
		return false, fmt.Errorf("merge pull request #%d: %w (merge state: %s)", number, ErrMergePending, s.Merge)
	}
	return false, nil
}
