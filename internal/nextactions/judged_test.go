package nextactions

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// TD-9 of #810: the block of a ticket's description keeps what the logs said, in place of an older result, and a
// new block in review carries it. No other block does.
func TestTheDescriptionKeepsTheJudgementOfACI(t *testing.T) {
	ctx := context.Background()
	w, st := inReviewState(t)
	ticket := Ticket{Workflow: w, State: st, Open: true, Plans: planner, Answer: &Answer{Turn: TurnPerson}}
	mem := forge.NewMemory(nil)
	mem.AddIssue(4, true)
	judged := CIJudgement{Head: "aaa", Runs: map[int64]JudgedRun{901: {End: 7, Lost: true}, 900: {End: 0}}}
	if err := RecordCIJudgement(ctx, mem, 4, judged); !errors.Is(err, errNoBlock) {
		t.Errorf("err = %v, want %v", err, errNoBlock)
	}
	body, err := Apply("text", BuildDescription(ticket, "text"))
	if err != nil {
		t.Fatal(err)
	}
	if err := mem.EditIssueBody(ctx, 4, body); err != nil {
		t.Fatal(err)
	}
	for _, j := range []CIJudgement{{Head: "old", Runs: map[int64]JudgedRun{1: {}}}, judged} {
		if err := RecordCIJudgement(ctx, mem, 4, j); err != nil {
			t.Fatal(err)
		}
	}
	is, err := mem.GetIssue(ctx, 4)
	if err != nil {
		t.Fatal(err)
	}
	const line = "<!-- ai-harness:ci-judged head=aaa runs=900:0:code,901:7:lost -->\n"
	if strings.Count(is.Body, "ci-judged") != 1 || !strings.Contains(is.Body, line+End) {
		t.Errorf("description:\n%s", is.Body)
	}
	if got := ReadCIJudgement(is.Body); got.Head != judged.Head || !maps.Equal(got.Runs, judged.Runs) {
		t.Errorf("read %+v, want %+v", got, judged)
	}
	if block := BuildDescription(ticket, is.Body); !strings.Contains(block, line) {
		t.Errorf("a new block in review drops the line:\n%s", block)
	}
	if block := Build(ticket); strings.Contains(block, "ci-judged") {
		t.Errorf("a comment or a pull request has the line:\n%s", block)
	}
}

// A line outside the block, or an entry that cannot be read, counts for nothing.
func TestADamagedJudgementIsNotRead(t *testing.T) {
	line := "<!-- ai-harness:ci-judged head=aaa runs=x,1:2:maybe,3:4:lost,99999999999999999999:1:lost -->\n"
	if got := ReadCIJudgement(line); got.Head != "" || len(got.Runs) != 0 {
		t.Errorf("outside the block: %+v", got)
	}
	if got := ReadCIJudgement(Begin + "\n" + line + End); !maps.Equal(got.Runs, map[int64]JudgedRun{3: {End: 4, Lost: true}}) {
		t.Errorf("damaged entries: %+v", got)
	}
}
