package forge

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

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
