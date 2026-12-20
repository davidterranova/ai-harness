package dispatch

import (
	"context"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

func TestQuestions(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []string
	}{
		{"empty", "  \n", nil},
		{"numbered, with options and a fence", "1. **First?**\n\n   - (a) x\n\n```\n2. not a question\n```\n2) **Second?**\n  3. nested, still top-level\n    4. indented code",
			[]string{"**First?**", "**Second?**", "nested, still top-level"}},
		{"unnumbered", "Should the export\ninclude closed cards?", []string{"Should the export include closed cards?"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Questions(c.text); !slices.Equal(got, c.want) {
				t.Errorf("Questions = %q, want %q", got, c.want)
			}
		})
	}
	if got := AskedQuestions("No question.\n\nSUMMARY: done"); got != nil {
		t.Errorf("a reply without NEEDS_INPUT asks %q", got)
	}
	if got := AskedQuestions(threeQuestions); len(got) != 3 || got[1] != "**Are closed cards exported?**" {
		t.Errorf("AskedQuestions = %q", got)
	}
}

// #403: the first refinement is the first refiner run that asked or refined, with the questions of its
// comment; runs that posted neither are passed over.
func TestFirstRefinement(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name      string
		replies   []agent.Result
		asked     bool
		questions int
	}{
		{"asked three questions", []agent.Result{{Text: threeQuestions}}, true, 3},
		{"refined without asking", []agent.Result{{Text: "SUMMARY: Settled.\n\nTICKET:\n" + ticket("v1")}}, false, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			runner := &scriptRunner{replies: c.replies}
			mem, svc := refineSetup(t, runner, &fakeWork{})
			// A failed run first: it posted neither questions nor a refinement.
			mem.AddComment(5, "ai-bot", "**ai-harness**: the `refiner` agent stopped: boom\n\n"+runTag("refiner", 0, 1))
			mem.AddComment(5, "ai-bot", "🔁 Running the `refiner` agent again.\n\n"+retryMarker)
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("refiner: %t %v", ran, err)
			}
			f, err := svc.FirstRefinement(ctx, 5, "refiner")
			if err != nil {
				t.Fatal(err)
			}
			if !f.Found || f.Asked != c.asked || len(f.Questions) != c.questions || f.DefaultBranch != "main" || f.Ticket.Number != 5 {
				t.Fatalf("first refinement = %+v", f)
			}
			if strings.Contains(f.Comment.Body, "boom") || !strings.Contains(f.Comment.Body, "refiner") {
				t.Errorf("comment = %q", f.Comment.Body)
			}
			if c.asked && f.Questions[0] != "**Which separator does the CSV use (A-1)?**" {
				t.Errorf("questions = %q", f.Questions)
			}
		})
	}
}

func TestFirstRefinementNone(t *testing.T) {
	_, svc := refineSetup(t, &scriptRunner{}, &fakeWork{})
	f, err := svc.FirstRefinement(context.Background(), 5, "refiner")
	if err != nil || f.Found {
		t.Errorf("first refinement = %+v, %v", f, err)
	}
	if _, err := svc.FirstRefinement(context.Background(), 99, "refiner"); err == nil || !strings.Contains(err.Error(), "#99") {
		t.Errorf("unknown ticket: %v", err)
	}
}
