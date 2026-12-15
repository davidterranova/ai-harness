package main

import (
	"context"
	"errors"
	"slices"
	"testing"
)

type fakeOpener struct {
	rework, state, opened error
	calls                 []string
}

func (f *fakeOpener) Rework(context.Context, int64) (bool, error) {
	f.calls = append(f.calls, "rework")
	return false, f.rework
}

func (f *fakeOpener) RunState(context.Context, int64) (bool, error) {
	f.calls = append(f.calls, "state")
	return f.state == nil, f.state
}

func (f *fakeOpener) RunOpened(context.Context) error {
	f.calls = append(f.calls, "opened")
	return f.opened
}

func TestRunTicketStartsOpenedPartsEvenWhenAStepFails(t *testing.T) {
	errRework, errState, errOpened := errors.New("rework failed"), errors.New("state failed"), errors.New("opened failed")
	tests := map[string]struct {
		f       fakeOpener
		calls   []string
		errs    []error
		wantRan bool
	}{
		"all succeed":               {fakeOpener{}, []string{"rework", "state", "opened"}, nil, true},
		"the state run fails":       {fakeOpener{state: errState}, []string{"rework", "state", "opened"}, []error{errState}, false},
		"rework fails":              {fakeOpener{rework: errRework}, []string{"rework", "opened"}, []error{errRework}, false},
		"state and opened fail":     {fakeOpener{state: errState, opened: errOpened}, []string{"rework", "state", "opened"}, []error{errState, errOpened}, false},
		"only the opened one fails": {fakeOpener{opened: errOpened}, []string{"rework", "state", "opened"}, []error{errOpened}, true},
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
