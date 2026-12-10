package dispatch

import (
	"context"
	"strings"
	"testing"
)

const bindingDesign = "## Technical design\n\n### Options under discussion\n\n- **O-1** use a queue\n\n### Agreed decisions\n\n- **TD-1** use a table\n- **TD-2** keep the CLI flat\n\n### Architecture\n\nx\n"

const optionsOnlyDesign = "## Technical design\n\n### Options under discussion\n\n- **O-1** use a queue\n\n### Agreed decisions\n\nNone yet.\n"

func TestTechnicalDesign(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		parent  string // body of #20; empty: the issue does not exist
		body    string
		want    []string
		notWant []string
	}{
		{
			name: "own design: every agreed decision binds",
			body: "Ticket.\n\n" + renderDesign(bindingDesign),
			want: []string{"## Technical design", "- **TD-1** use a table", "- **TD-2** keep the CLI flat", "a departure from one needs a question first", "O-n) are not binding", "### Design\n"},
		},
		{
			name: "no design and no link: nothing added",
			body: "Just a ticket.",
		},
		{
			name:    "slice names TD-2 only",
			parent:  "Parent.\n\n" + renderDesign(bindingDesign),
			body:    "Split from #20.\n\n## Technical design\n\nBinding decisions: TD-2\nComponents: x\n\nTechnical design: #20",
			want:    []string{"- **TD-2** keep the CLI flat", "the design of #20, for context", "- **TD-1** use a table"}, // TD-1 appears in the context only
			notWant: []string{"Binding decisions (agreed, so binding; a departure from one needs a question first):\n\n- **TD-1**"},
		},
		{
			name:   "link without a slice: every decision binds",
			parent: "Parent.\n\n" + renderDesign(bindingDesign),
			body:   "Split from #20.\n\nPart.\n\nTechnical design: #20",
			want:   []string{"first):\n\n- **TD-1** use a table\n- **TD-2** keep the CLI flat", "the design of #20"},
		},
		{
			name:   "only options: no decision binds",
			parent: "Parent.\n\n" + renderDesign(optionsOnlyDesign),
			body:   "Part.\n\nTechnical design: #20",
			want:   []string{"No agreed decision binds this ticket", "they bind no one"},
		},
		{
			name: "linked issue missing",
			body: "Part.\n\nTechnical design: #99",
			want: []string{"could not read a design from it", "Work from the ticket alone"},
		},
		{
			name:   "linked issue has no design",
			parent: "A plain parent.",
			body:   "Part.\n\nTechnical design: #20",
			want:   []string{"could not read a design from it"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := setup(t, &fakeRunner{})
			if tt.parent != "" {
				mem.AddIssue(20, true)
				if err := mem.EditIssueBody(ctx, 20, tt.parent); err != nil {
					t.Fatal(err)
				}
			}
			got := svc.technicalDesign(ctx, tt.body)
			if len(tt.want) == 0 && got != "" {
				t.Fatalf("section = %q, want none", got)
			}
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("section lacks %q:\n%s", w, got)
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(got, w) {
					t.Errorf("section holds %q:\n%s", w, got)
				}
			}
		})
	}
}

func TestTechnicalDesignHoldsLinkedDesign(t *testing.T) {
	ctx := context.Background()
	mem, svc := setup(t, &fakeRunner{})
	mem.AddIssue(20, true)
	if err := mem.EditIssueBody(ctx, 20, "Parent.\n\n"+renderDesign(bindingDesign)); err != nil {
		t.Fatal(err)
	}
	got := svc.technicalDesign(ctx, "Part.\n\nTechnical design: #20")
	if !strings.Contains(got, strings.TrimSpace(bindingDesign)) {
		t.Errorf("section lacks the linked design:\n%s", got)
	}
}
