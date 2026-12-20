package dispatch

import (
	"os"
	"strings"
	"testing"
)

// TestPromptsBindContractsNotPaths: a TD-n states a contract, the rest of a design is a starting map
// the implementer may depart from without a question, and each departure carries one mark (NFR-5).
func TestPromptsBindContractsNotPaths(t *testing.T) {
	implementer := []string{
		"Only the binding TD-n bind; the rest of the design is a starting map",
		"A departure from the starting map needs no question of its own",
		"A departure that changes a contract a binding TD-n states is a departure from that TD-n",
		"a TD-n that names a location binds, whether or not it gives a reason",
	}
	tests := []struct {
		prompt string
		want   []string
	}{
		{"architect", []string{
			"A TD-n states a contract: an interface or signature that crosses a package, a data format or a stored record, an invariant or a behaviour, or the test strategy",
			"only when the location is the decision",
			"such a TD-n says why the location matters",
			"on each part's `Components:` line, are a starting map for the implementer and do not bind",
			"These paths are a starting map for the implementer and do not bind",
			"paths of what changes, as a starting map for the implementer that does not bind",
		}},
		{"implementer-decide", append([]string{
			"`- **D-n** (departs from the design) <the point>: (a) <what was done>. Rejected: (b) <what the design named>; … Reason: <one line>.`",
			"A departure from the map that settles a point of the \"When to ask\" list below is still asked",
			"`(departs from the design)` in English, whatever the language of the ticket",
		}, implementer...)},
		{"implementer-ask-first", append([]string{
			"on a list line that starts with the mark `(departs from the design)`",
			"Write the mark in English, whatever the language of the ticket",
		}, implementer...)},
	}
	for _, tt := range tests {
		t.Run(tt.prompt, func(t *testing.T) {
			b, err := os.ReadFile("../../harness/prompts/" + tt.prompt + ".md")
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tt.want {
				if !strings.Contains(string(b), w) {
					t.Errorf("%s.md lacks %q", tt.prompt, w)
				}
			}
		})
	}
}
