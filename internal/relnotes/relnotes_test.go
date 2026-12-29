package relnotes

import (
	"reflect"
	"testing"
)

// The levels themselves are tested in internal/release, together with release/cut.sh.

func TestEntries(t *testing.T) {
	tests := []struct {
		name, md, before string
		want             []Entry
	}{
		{"empty", " \n\n", "", nil},
		{"text only", "\nSome text.\n", "Some text.", nil},
		{"one entry over lines", "\n- **A.** First.\n\n  - nested\n\n  **Action:** required. Act.\n\n", "",
			[]Entry{{"- **A.** First.\n\n  - nested\n\n  **Action:** required. Act.", Required}}},
		{"both bullets, a level each", "- a. **Action:** none.\n* b. **Action:** optional. Look.\n- c.\n", "",
			[]Entry{{"- a. **Action:** none.", None}, {"* b. **Action:** optional. Look.", Optional}, {"- c.", Unreadable}}},
		{"text above the first entry", "Text.\n\n- a. **Action:** none.\n", "Text.", []Entry{{"- a. **Action:** none.", None}}},
		{"text after an entry is part of it", "- a. **Action:** none.\n\nText.\n", "", []Entry{{"- a. **Action:** none.\n\nText.", Unreadable}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before, got := Entries(tt.md)
			if before != tt.before || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Entries = %q, %+v, want %q, %+v", before, got, tt.before, tt.want)
			}
		})
	}
}

func TestSections(t *testing.T) {
	md := "# Release notes\n\n- not an entry of a release\n\n## Unreleased\n\npointer\n\n## v0.2.0\n\n- b. **Action:** none.\n\n### Sub\n\n## v0.1.0\n\nIntro.\n\n- a.\n- c.\n"
	want := []Section{
		{Name: "Unreleased"},
		{Name: "v0.2.0", Entries: []Entry{{"- b. **Action:** none.\n\n### Sub", Unreadable}}},
		{Name: "v0.1.0", Entries: []Entry{{"- a.", Unreadable}, {"- c.", Unreadable}}},
	}
	if got := Sections(md); !reflect.DeepEqual(got, want) {
		t.Errorf("Sections = %+v, want %+v", got, want)
	}
	if got := Sections("no heading\n"); got != nil {
		t.Errorf("Sections = %+v, want none", got)
	}
}
