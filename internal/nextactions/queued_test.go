package nextactions

import (
	"context"
	"errors"
	"slices"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

const emptyBlock = Begin + "\n---\nblock\n" + End

// TD-3, TD-4: the label ai/queued replaced counts only on a ticket that has ai/queued and is still in the
// state it was recorded in.
func TestBeforeQueue(t *testing.T) {
	marked := withQueued(emptyBlock, LabelFailed, "status/todo")
	tests := map[string]struct {
		body         string
		labels, want []string
	}{
		"not queued":           {marked, []string{"status/todo", LabelFailed}, []string{"status/todo", LabelFailed}},
		"queued over nothing":  {emptyBlock, []string{"status/todo", LabelQueued}, []string{"status/todo"}},
		"queued over failed":   {marked, []string{"status/todo", LabelQueued}, []string{"status/todo", LabelFailed}},
		"the ticket moved":     {marked, []string{"status/done", LabelQueued}, []string{"status/done"}},
		"a marker outside it":  {"<!-- ai-harness:queued over=ai/failed state=status/todo -->\n" + emptyBlock, []string{"status/todo", LabelQueued}, []string{"status/todo"}},
		"another label's name": {withQueued(emptyBlock, LabelPaused, "status/todo"), []string{"status/todo", LabelQueued}, []string{"status/todo"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			is := forge.Issue{Body: tt.body, Labels: slices.Clone(tt.labels)}
			if got := BeforeQueue(is).Labels; !slices.Equal(got, tt.want) {
				t.Errorf("labels = %v, want %v", got, tt.want)
			}
			if !slices.Equal(is.Labels, tt.labels) {
				t.Errorf("the ticket's own labels changed: %v", is.Labels)
			}
		})
	}
}

// TD-3: every writer of the block keeps the marker while the ticket has ai/queued or the recorded label.
func TestUpdateKeepsTheQueuedMarker(t *testing.T) {
	for label, kept := range map[string]bool{LabelQueued: true, LabelFailed: true, LabelWorking: false} {
		t.Run(label, func(t *testing.T) {
			ctx := context.Background()
			mem := forge.NewMemory(nil)
			mem.AddIssue(4, true, "status/todo", label)
			if err := mem.EditIssueBody(ctx, 4, "text\n\n"+emptyBlock); err != nil {
				t.Fatal(err)
			}
			if err := RecordQueued(ctx, mem, 4, LabelFailed, "status/todo"); err != nil {
				t.Fatal(err)
			}
			if _, err := Update(ctx, mem, 4, func(forge.Issue) (string, bool) { return Begin + "\nnew\n" + End, true }); err != nil {
				t.Fatal(err)
			}
			is, err := mem.GetIssue(ctx, 4)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, ok := readQueued(is.Body); ok != kept {
				t.Errorf("marker kept: %t, want %t\n%s", ok, kept, is.Body)
			}
			if err := RecordQueued(ctx, mem, 4, "", "status/todo"); err != nil {
				t.Fatal(err)
			}
			if is, _ = mem.GetIssue(ctx, 4); queuedMarker.MatchString(is.Body) {
				t.Errorf("an empty record leaves the marker:\n%s", is.Body)
			}
		})
	}
}

func TestRecordQueuedNeedsABlock(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(nil)
	mem.AddIssue(4, true)
	if err := RecordQueued(ctx, mem, 4, LabelFailed, "status/todo"); !errors.Is(err, errNoBlock) {
		t.Errorf("err = %v, want %v", err, errNoBlock)
	}
	if err := RecordQueued(ctx, mem, 4, "", "status/todo"); err != nil {
		t.Errorf("with no label to record: %v", err)
	}
}
