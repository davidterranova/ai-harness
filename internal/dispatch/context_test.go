package dispatch

import (
	"fmt"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestClip(t *testing.T) {
	tests := []struct {
		name     string
		s        string
		n        int
		want     string
		wantNote bool
	}{
		{"fits", "abc", 3, "abc", false},
		{"cut", "abcdef", 3, "abc …", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := clip(tt.s, tt.n)
			if !strings.HasPrefix(got, tt.want) {
				t.Errorf("clip(%q, %d) = %q, want it to start with %q", tt.s, tt.n, got, tt.want)
			}
			if note := strings.Contains(got, "Cut here to fit"); note != tt.wantNote {
				t.Errorf("clip(%q, %d) = %q, note %t, want %t", tt.s, tt.n, got, note, tt.wantNote)
			}
		})
	}
}

func TestFitThread(t *testing.T) {
	tests := []struct {
		name     string
		entries  []string
		perEntry int
		total    int
		want     []string
		wantNote string
	}{
		{"everything fits", []string{"aa", "bb"}, 10, 10, []string{"aa", "bb"}, ""},
		{"the oldest go first", []string{"aa", "bb", "cc"}, 10, 4, []string{"bb", "cc"}, "the 1 oldest comment is left out"},
		{"a long entry is cut", []string{"aaaaaa", "bb"}, 3, 10, []string{"aaa …", "bb"}, "1 comment is cut"},
		{"nothing fits", []string{"aaaa"}, 10, 2, nil, "the 1 oldest comment is left out"},
		{"empty", nil, 10, 10, nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, note := fitThread(tt.entries, tt.perEntry, tt.total)
			if fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Errorf("kept = %q, want %q", got, tt.want)
			}
			if tt.wantNote == "" && note != "" || !strings.Contains(note, tt.wantNote) {
				t.Errorf("note = %q, want %q", note, tt.wantNote)
			}
		})
	}
}

// TestDiscussionKeepsLongComments checks that a refiner's batch of questions, and the answer to it,
// reach the next round whole: a cut after 2000 bytes once dropped half the questions (cqrs#17).
func TestDiscussionKeepsLongComments(t *testing.T) {
	var questions strings.Builder
	for i := 1; i <= 6; i++ {
		fmt.Fprintf(&questions, "%d. **Question %d?** %s\n\n", i, i, strings.Repeat("Option text with its trade-offs. ", 18))
	}
	if questions.Len() < 3500 {
		t.Fatalf("the questions are %d bytes; the test needs more than the old 2000-byte cut", questions.Len())
	}
	comments := []forge.Comment{
		{ID: 1, Author: "ai-bot", Body: questions.String() + questionMarker},
		{ID: 2, Author: "alice", Body: "Agree with your suggestions besides question 6."},
	}
	got := discussion(comments)
	for _, want := range []string{"6. **Question 6?**", "besides question 6"} {
		if !strings.Contains(got, want) {
			t.Errorf("discussion lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "To fit") {
		t.Errorf("discussion says it cut something:\n%s", got)
	}
}
