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

func TestClipStatesACutInsideAMermaidBlock(t *testing.T) {
	const limit = 64000
	s := "```mermaid\nflowchart LR\n" + strings.Repeat("  A --> B\n", limit/10) + "```"
	got := clip(s, limit)
	if !strings.HasSuffix(got, fmt.Sprintf("the text is %d bytes long and only the first %d are shown.)_", len(s), limit)) {
		t.Errorf("the cut note must follow the cut text, got the end %q", got[len(got)-120:])
	}
}

// FR-3, #465: the review task cuts the pull request description only when the task is over its limit.
func TestReviewTaskCutsThePullRequestDescriptionOnlyToFit(t *testing.T) {
	is := forge.Issue{Number: 1, Title: "t", Body: "b"}
	tests := []struct {
		name string
		size int
		cut  bool
	}{
		{"over the task's limit", taskLimit + 1000, true},
		{"far over the old limit of its own", 30000, false},
		{"short", 100, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			desc := strings.Repeat("d", tt.size)
			got, cut, err := ReviewTask("o/r", is, forge.PullRequest{Number: 2, Body: desc}, "checks", firstRound).fit(taskLimit)
			if err != nil {
				t.Fatal(err)
			}
			if cut != tt.cut {
				t.Errorf("fit cut = %t, want %t", cut, tt.cut)
			}
			if len(got) > taskLimit {
				t.Errorf("the task is %d bytes, over the limit of %d", len(got), taskLimit)
			}
			whole := strings.Contains(got, desc)
			if noted := strings.Contains(got, "Cut here to fit") || strings.Contains(got, "Left out to fit"); whole == tt.cut || noted != tt.cut {
				t.Errorf("whole description %t, cut note %t; want the description whole and no note unless the task is over its limit", whole, noted)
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
