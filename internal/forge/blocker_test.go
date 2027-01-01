package forge

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestNewBlocker(t *testing.T) {
	tests := map[string]struct {
		repo   string
		number int64
		open   bool
		want   Blocker
		ref    string
		local  bool
	}{
		"this repository":          {repo: "o/r", number: 3, open: true, want: Blocker{Number: 3, Open: true}, ref: "#3", local: true},
		"in another case":          {repo: "O/R", number: 3, want: Blocker{Number: 3}, ref: "#3", local: true},
		"an entry that names none": {number: 3, want: Blocker{Number: 3}, ref: "#3", local: true},
		"another repository":       {repo: "o/other", number: 3, open: true, want: Blocker{Repo: "o/other", Number: 3, Open: true}, ref: "o/other#3"},
		"hidden":                   {want: Blocker{Open: true}, ref: UnreadBlocker},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := NewBlocker("o/r", tt.repo, tt.number, tt.open)
			if got != tt.want || got.String() != tt.ref || got.Local() != tt.local {
				t.Errorf("got %+v, %q, local %t; want %+v, %q, local %t", got, got, got.Local(), tt.want, tt.ref, tt.local)
			}
		})
	}
}

func TestBlockers(t *testing.T) {
	bs := Blockers{{}, {Repo: "o/b", Number: 1}, {Number: 12}, {Repo: "o/a", Number: 9}, {Repo: "o/a", Number: 2}, {Number: 3}}
	bs.Sort()
	if got, want := bs.String(), "#3, #12, o/a#2, o/a#9, o/b#1, "+UnreadBlocker; got != want {
		t.Errorf("sorted = %q, want %q", got, want)
	}
	if !bs.HasLocal(12) || bs.HasLocal(9) || bs.HasLocal(0) {
		t.Errorf("local blockers = %v, want 3 and 12 only", bs.Local())
	}
	if !bs.Elsewhere() || bs[:2].Elsewhere() {
		t.Error("only a list with a blocker of another repository, or an unread one, has one elsewhere")
	}
	var logs bytes.Buffer
	slog.New(slog.NewTextHandler(&logs, nil)).Info("x", "blockers", bs[1:3])
	if want := `blockers="[12 o/a#2]"`; !strings.Contains(logs.String(), want) {
		t.Errorf("log = %s, want %s", logs.String(), want)
	}
}
