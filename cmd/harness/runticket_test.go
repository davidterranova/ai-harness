package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

type fakeOpener struct {
	rework, state, opened, auto, merge error
	calls                              []string
}

func (f *fakeOpener) Rework(context.Context, int64) (bool, error) {
	f.calls = append(f.calls, "rework")
	return false, f.rework
}

func (f *fakeOpener) AutoResolve(context.Context, int64) error {
	f.calls = append(f.calls, "auto")
	return f.auto
}

func (f *fakeOpener) RunState(context.Context, int64) (bool, error) {
	f.calls = append(f.calls, "state")
	return f.state == nil, f.state
}

func (f *fakeOpener) MergeReady(context.Context, int64) error {
	f.calls = append(f.calls, "merge")
	return f.merge
}

func (f *fakeOpener) RunOpened(context.Context) error {
	f.calls = append(f.calls, "opened")
	return f.opened
}

// fakeIssueRunner adds AfterClose and Ticket to fakeOpener.
type fakeIssueRunner struct {
	fakeOpener
	closed, ticketErr error
	ticket            int64
}

func (f *fakeIssueRunner) AfterClose(context.Context, int64) error {
	f.calls = append(f.calls, "after-close")
	return f.closed
}

func (f *fakeIssueRunner) AutoResolveAfterMerge(context.Context, int64) error {
	f.calls = append(f.calls, "auto-merge")
	return nil
}

func (f *fakeIssueRunner) Ticket(context.Context, int64) (int64, error) {
	f.calls = append(f.calls, "ticket")
	return f.ticket, f.ticketErr
}

func TestRunIssueStartsTheMovedPartsWithOrWithoutATicket(t *testing.T) {
	errClosed, errTicket := errors.New("after close failed"), errors.New("ticket failed")
	tests := map[string]struct {
		f          fakeIssueRunner
		calls      []string
		errs       []error
		wantTicket int64
	}{
		"linked to a ticket": {fakeIssueRunner{ticket: 5}, []string{"after-close", "auto-merge", "ticket", "rework", "auto", "state", "merge", "opened"}, nil, 5},
		"a closed pull request linked to no open ticket": {
			fakeIssueRunner{ticketErr: forge.ErrNotFound}, []string{"after-close", "auto-merge", "ticket", "opened"}, nil, 0,
		},
		"the ticket cannot be read": {
			fakeIssueRunner{ticketErr: errTicket}, []string{"after-close", "auto-merge", "ticket", "opened"}, []error{errTicket}, 0,
		},
		"after close fails": {
			fakeIssueRunner{closed: errClosed, ticket: 5}, []string{"after-close", "auto-merge", "ticket", "rework", "auto", "state", "merge", "opened"}, []error{errClosed}, 5,
		},
		"after close fails, no ticket": {
			fakeIssueRunner{closed: errClosed, ticketErr: forge.ErrNotFound}, []string{"after-close", "auto-merge", "ticket", "opened"}, []error{errClosed}, 0,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ticket, _, err := runIssue(context.Background(), &tt.f, 901)
			if !slices.Equal(tt.f.calls, tt.calls) {
				t.Errorf("calls %v, want %v", tt.f.calls, tt.calls)
			}
			if ticket != tt.wantTicket {
				t.Errorf("ticket %d, want %d", ticket, tt.wantTicket)
			}
			if len(tt.errs) == 0 && err != nil {
				t.Errorf("error %v", err)
			}
			for _, want := range tt.errs {
				if !errors.Is(err, want) {
					t.Errorf("error %v does not hold %v", err, want)
				}
			}
		})
	}
}

func TestRunTicketStartsOpenedPartsEvenWhenAStepFails(t *testing.T) {
	errRework, errState, errOpened := errors.New("rework failed"), errors.New("state failed"), errors.New("opened failed")
	errAuto, errMerge := errors.New("auto resolve failed"), errors.New("merge failed")
	tests := map[string]struct {
		f       fakeOpener
		calls   []string
		errs    []error
		wantRan bool
	}{
		"all succeed":               {fakeOpener{}, []string{"rework", "auto", "state", "merge", "opened"}, nil, true},
		"the state run fails":       {fakeOpener{state: errState}, []string{"rework", "auto", "state", "merge", "opened"}, []error{errState}, false},
		"rework fails":              {fakeOpener{rework: errRework}, []string{"rework", "merge", "opened"}, []error{errRework}, false},
		"state and opened fail":     {fakeOpener{state: errState, opened: errOpened}, []string{"rework", "auto", "state", "merge", "opened"}, []error{errState, errOpened}, false},
		"only the opened one fails": {fakeOpener{opened: errOpened}, []string{"rework", "auto", "state", "merge", "opened"}, []error{errOpened}, true},
		// The automatic resolve-conflicts of #569 does not hold back the state run.
		"the automatic resolve fails": {fakeOpener{auto: errAuto}, []string{"rework", "auto", "state", "merge", "opened"}, []error{errAuto}, true},
		// The merge of #695 does not hold back the opened parts.
		"the merge fails": {fakeOpener{merge: errMerge}, []string{"rework", "auto", "state", "merge", "opened"}, []error{errMerge}, true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ran, err := runTicket(context.Background(), &tt.f, 5)
			if !slices.Equal(tt.f.calls, tt.calls) {
				t.Errorf("calls %v, want %v", tt.f.calls, tt.calls)
			}
			if ran != tt.wantRan {
				t.Errorf("ran %t, want %t", ran, tt.wantRan)
			}
			if len(tt.errs) == 0 && err != nil {
				t.Errorf("error %v", err)
			}
			for _, want := range tt.errs {
				if !errors.Is(err, want) {
					t.Errorf("error %v does not hold %v", err, want)
				}
			}
		})
	}
}
