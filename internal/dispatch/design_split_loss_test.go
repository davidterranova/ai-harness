package dispatch

import (
	"strings"
	"testing"
)

// #446: an architect round that replaces the split must keep the design it writes in the same job,
// even when the design text holds the split heading on a line of its own.
func TestReplacingTheSplitKeepsTheDesignBlock(t *testing.T) {
	oldParts := []subticket{{Title: "A", Body: "## Summary\nA.", By: authorArchitect}}
	newParts := []subticket{{Title: "A2", Body: "## Summary\nA2.", By: authorArchitect}}
	tests := []struct {
		name   string
		design string
	}{
		{name: "plain design", design: "## Technical design\n\n### Agreed decisions\n- **TD-1** Use X."},
		{name: "design quoting the split heading", design: "## Technical design\n\n### Agreed decisions\n- **TD-1** The architect writes:\n\n" + splitHeading + "\n\nthen parts."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := refinedBody(refinement{Ticket: "## Summary\nT.", Subtickets: oldParts}, "The request.")
			// What deliverDesign does with the body.
			body = insertDesign(body, renderDesign(tt.design))
			body = replaceSplit(body, newParts)
			if !HasDesign(body) {
				t.Fatalf("the design block is gone after the split was replaced:\n%s", body)
			}
			if got, _ := currentDesign(body); got != tt.design {
				t.Errorf("design = %q, want %q", got, tt.design)
			}
			if !strings.Contains(body, "A2") {
				t.Errorf("the new split is missing:\n%s", body)
			}
		})
	}
}
