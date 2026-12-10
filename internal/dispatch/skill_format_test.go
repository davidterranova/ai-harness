package dispatch

import (
	"os"
	"strings"
	"testing"
)

// TestSkillWritesTheBodyTheEngineReads checks that the refine-ticket skill's steps describe the
// body format refinedBody writes, so `/ai approve` reads a ticket the skill refined.
func TestSkillWritesTheBodyTheEngineReads(t *testing.T) {
	raw, err := os.ReadFile("../../skills/refine-ticket/steps.md")
	if err != nil {
		t.Fatal(err)
	}
	steps := string(raw)
	body := refinedBody(refinement{Ticket: "T", Subtickets: []subticket{{Title: "P", Body: "B"}}}, "O")
	intro := strings.SplitN(strings.SplitN(body, "## Proposed split\n\n", 2)[1], "\n", 2)[0]
	for _, want := range []string{"## Proposed split", intro, subticketBegin, "<details><summary>", subticketEnd, originalBegin, originalOpen, originalEnd} {
		if !strings.Contains(steps, want) {
			t.Errorf("skills/refine-ticket/steps.md lacks %q, which the engine writes and reads", want)
		}
	}
}
