package forge

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestMemoryBlockedBy(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(testScopes)
	m.AddIssue(1, true)
	m.AddIssue(2, true)

	for range 2 { // the second call is a success that adds nothing
		if err := m.AddBlockedBy(ctx, 1, 2); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := m.ListBlockedBy(ctx, 1); err != nil || !slices.Equal(got.Local(), []int64{2}) {
		t.Fatalf("ListBlockedBy = %v, %v", got, err)
	}

	if err := m.AddBlockedBy(ctx, 1, 9); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown blocker: %v", err)
	}
	if err := m.AddBlockedBy(ctx, 1, 1); err == nil {
		t.Error("an issue cannot block itself")
	}

	if err := m.CloseIssue(ctx, 1); !errors.Is(err, ErrBlocked) {
		t.Fatalf("closing a blocked issue: %v", err)
	}
	if is, _ := m.GetIssue(ctx, 1); !is.Open {
		t.Error("the blocked issue stays open")
	}
	if err := m.CloseIssue(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if err := m.CloseIssue(ctx, 1); err != nil {
		t.Errorf("closing once the blocker is closed: %v", err)
	}
}

// #801: an open blocker of another repository blocks the close, and its number is not a local issue's.
func TestMemoryBlockedElsewhere(t *testing.T) {
	ctx := context.Background()
	m := NewMemory(testScopes)
	m.AddIssue(1, true)
	m.AddIssue(2, false)
	blocker := Blocker{Repo: "o/other", Number: 2, Open: true}
	m.SetBlockedElsewhere(1, blocker)

	if got, err := m.ListBlockedBy(ctx, 1); err != nil || !slices.Equal(got, Blockers{blocker}) {
		t.Fatalf("ListBlockedBy = %+v, %v", got, err)
	}
	if err := m.CloseIssue(ctx, 1); !errors.Is(err, ErrBlocked) {
		t.Errorf("closing a blocked issue: %v", err)
	}
	blocker.Open = false
	m.SetBlockedElsewhere(1, blocker)
	if err := m.CloseIssue(ctx, 1); err != nil {
		t.Errorf("closing once the blocker is closed: %v", err)
	}
}
