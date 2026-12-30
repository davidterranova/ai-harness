package nextactions

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// fakeFacts answers the rule and records what it was asked.
type fakeFacts struct {
	due, starts, pull bool
	dueErr, pullErr   error
	asked             []string
}

func (f *fakeFacts) AgentDue(context.Context, forge.Issue, workflow.Workflow, workflow.State) (due, starts bool, err error) {
	f.asked = append(f.asked, "agent")
	return f.due, f.starts, f.dueErr
}

func (f *fakeFacts) HasOpenPull(context.Context, int64) (bool, error) {
	f.asked = append(f.asked, "pull")
	return f.pull, f.pullErr
}

// AC-2, AC-7, AC-12, AC-17 and NFR-5 of #715: every state of every published version, with no ai/* label
// and with each one. The rule asks for a fact only where the state needs it (NFR-1).
func TestWhoseTurnOverTheCatalog(t *testing.T) {
	labels := map[string]Turn{
		"": TurnUnknown, LabelNeedsInput: TurnPerson, LabelFailed: TurnPerson, LabelPaused: TurnPerson,
		LabelWorking: TurnOther, LabelQueued: TurnOther, LabelDeferred: TurnOther,
	}
	for _, w := range catalog(t).All() {
		for _, st := range w.States {
			for label, byLabel := range labels {
				t.Run(w.Ref().String()+"/"+st.ID+"/"+label, func(t *testing.T) {
					is := forge.Issue{Number: 4, Open: true, Labels: []string{st.Label}}
					want, asked := byLabel, []string(nil)
					switch {
					case label != "":
						is.Labels = append(is.Labels, label)
					case st.Column == "Confirm":
						want = TurnPerson
					case st.OnEnter == nil:
						want = TurnOther
					case ReviewsWork(w, st):
						want, asked = TurnPerson, []string{"agent", "pull"}
					default:
						want, asked = TurnPerson, []string{"agent"}
					}
					facts := &fakeFacts{}
					got, reason, err := whoseTurn(context.Background(), is, w, st, facts)
					if err != nil || got != want || reason == "" {
						t.Errorf("whoseTurn = %v, %q, %v; want %v", got, reason, err, want)
					}
					if !slices.Equal(facts.asked, asked) {
						t.Errorf("facts read = %v, want %v", facts.asked, asked)
					}
				})
			}
		}
	}
}

func TestWhoseTurnReadsTheFacts(t *testing.T) {
	w := feature11(t)
	failed := errors.New("unreachable")
	tests := map[string]struct {
		state   string
		closed  bool
		labels  []string
		facts   Facts
		want    Turn
		wantErr bool
	}{
		"FR-9: the agent is due":                  {state: "refinement", facts: &fakeFacts{due: true, starts: true}, want: TurnOther},
		"FR-9: the reviewer is due":               {state: "in-review", facts: &fakeFacts{due: true, starts: true, pull: true}, want: TurnOther},
		"EC-15: due, but no job starts it":        {state: "in-progress", facts: &fakeFacts{due: true}, want: TurnPerson},
		"EC-15: the same in review, with a pull":  {state: "in-review", facts: &fakeFacts{due: true, pull: true}, want: TurnPerson},
		"rests in review, in a job with agents":   {state: "in-review", facts: &fakeFacts{starts: true, pull: true}, want: TurnUnknown},
		"FR-5: rests in review, no pull request":  {state: "in-review", facts: &fakeFacts{}, want: TurnPerson},
		"rests in review with a pull request":     {state: "in-review", facts: &fakeFacts{pull: true}, want: TurnUnknown},
		"TD-8: rests in progress, whatever pulls": {state: "in-progress", facts: &fakeFacts{pull: true}, want: TurnPerson},
		"TD-6: the due check fails":               {state: "in-progress", facts: &fakeFacts{dueErr: failed}, want: TurnUnknown, wantErr: true},
		"TD-6: the pull requests cannot be read":  {state: "in-review", facts: &fakeFacts{pullErr: failed}, want: TurnUnknown, wantErr: true},
		"no facts":                                {state: "in-progress", want: TurnUnknown},
		"no facts, a queue":                       {state: "todo", want: TurnOther},
		"FR-12: closed, with a label of a person": {state: "in-progress", closed: true, labels: []string{LabelFailed}, want: TurnOther},
		"two ai labels: the person's wins":        {state: "in-progress", labels: []string{LabelWorking, LabelFailed}, want: TurnPerson},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			st, _ := w.StateByID(tt.state)
			is := forge.Issue{Number: 4, Open: !tt.closed, Labels: tt.labels}
			got, _, err := whoseTurn(context.Background(), is, w, st, tt.facts)
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("whoseTurn = %v, %v; want %v, error %t", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

// FR-15: with an ai/* label of a person and one of an agent, the block names the person's step, as the
// label needs/you does.
func TestTheBlockFollowsTheRuleOnTwoLabels(t *testing.T) {
	w := feature11(t)
	st, _ := w.StateByID("in-progress")
	expected, _ := sections(t, Build(Ticket{Workflow: w, State: st, Open: true, Labels: []string{LabelWorking, LabelFailed}, Plans: planner}))
	if !strings.Contains(expected, "`ai/failed`: the last run failed") || !strings.Contains(expected, "Also on the ticket: `ai/working`") {
		t.Errorf("expected section:\n%s", expected)
	}
}

// FR-15, TD-6: in a state with an agent, the block names a person's step with the label needs/you, and
// none without it.
func TestTheBlockFollowsTheLabel(t *testing.T) {
	const wait = "- Wait: there is nothing for you to do for now."
	tests := map[string]struct {
		state         string
		merges        bool
		with, without string
	}{
		"Refinement":  {state: "refinement", with: "- `/ai approve`", without: wait},
		"In Progress": {state: "in-progress", with: "- `/ai retry`", without: wait},
		"In Review":   {state: "in-review", with: "- Merge the pull request.", without: wait},
		"In Review, where the engine merges": {state: "in-review", merges: true, with: "- Merge the pull request.",
			without: "- Wait: 🤖 under `auto`, the engine merges"},
	}
	w := feature11(t)
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			st, _ := w.StateByID(tt.state)
			tk := Ticket{Workflow: w, State: st, Open: true, Plans: planner, Autonomy: &Autonomy{Level: "auto", EngineMerges: tt.merges}}
			without, _ := sections(t, Build(tk))
			if !strings.Contains(without, tt.without) || strings.Contains(without, tt.with) || len(commandLines(without)) != 0 {
				t.Errorf("without the label:\n%s", without)
			}
			tk.Labels = []string{LabelNeedsYou}
			with, _ := sections(t, Build(tk))
			if !strings.Contains(with, tt.with) || strings.Contains(with, "- Wait") {
				t.Errorf("with the label:\n%s", with)
			}
		})
	}
}

// labelForge counts the label writes of a memory forge, and may fail them.
type labelForge struct {
	*forge.Memory
	writes int
	fail   error
}

func (f *labelForge) AddIssueLabels(ctx context.Context, n int64, labels []string) error {
	if f.fail != nil {
		return f.fail
	}
	f.writes++
	return f.Memory.AddIssueLabels(ctx, n, labels)
}

func (f *labelForge) RemoveIssueLabel(ctx context.Context, n int64, label string) error {
	if f.fail != nil {
		return f.fail
	}
	f.writes++
	return f.Memory.RemoveIssueLabel(ctx, n, label)
}

func writerSetup(t *testing.T, state string) (*labelForge, NeedsYou, func(), *bytes.Buffer) {
	t.Helper()
	ctx := context.Background()
	w := feature11(t)
	st, _ := w.StateByID(state)
	f := &labelForge{Memory: forge.NewMemory(workflow.ExclusiveScopes)}
	for _, name := range []string{st.Label, LabelFailed, ignoreLabel} {
		if _, err := f.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	f.AddIssue(4, true, st.Label)
	logs := &bytes.Buffer{}
	n := NeedsYou{T: f, Facts: &fakeFacts{}, Log: slog.New(slog.NewTextHandler(logs, nil))}
	return f, n, func() { t.Helper(); n.Settle(ctx, issueOf(t, f), w, st) }, logs
}

func issueOf(t *testing.T, f *labelForge) forge.Issue {
	t.Helper()
	is, err := f.GetIssue(context.Background(), 4)
	if err != nil {
		t.Fatal(err)
	}
	return is
}

// AC-1, AC-24, AC-28: the label is created when it is missing, not exclusive, written once, and logged
// with the ticket, the change and the reason.
func TestSettleCreatesAndSetsTheLabelOnce(t *testing.T) {
	f, _, settle, logs := writerSetup(t, "in-progress")
	settle()
	if !issueOf(t, f).HasLabel(LabelNeedsYou) || !issueOf(t, f).HasLabel("status/in-progress") {
		t.Fatalf("labels = %v", issueOf(t, f).Labels)
	}
	labels, _ := f.ListLabels(context.Background())
	i := slices.IndexFunc(labels, func(l forge.Label) bool { return l.Name == LabelNeedsYou })
	if i < 0 || labels[i].Exclusive || labels[i].Color != "#d4237f" || labels[i].Description != NeedsYouSpec.Description {
		t.Errorf("labels = %+v", labels)
	}
	log := logs.String()
	if strings.Count(log, "\n") != 1 {
		t.Errorf("want one log entry:\n%s", log)
	}
	for _, want := range []string{"issue=4", "label=needs/you", "change=added", `reason="no implementer run is due in In Progress"`} {
		if !strings.Contains(log, want) {
			t.Errorf("the log misses %s:\n%s", want, log)
		}
	}
	f.writes = 0
	settle()
	settle()
	if f.writes != 0 {
		t.Errorf("%d label writes on a ticket whose label is right", f.writes)
	}
}

func TestSettleRemovesTheLabel(t *testing.T) {
	f, _, settle, logs := writerSetup(t, "todo")
	setNeedsYou(t, f)
	settle()
	if issueOf(t, f).HasLabel(LabelNeedsYou) {
		t.Error("the label is still on a ticket in Todo")
	}
	if log := logs.String(); !strings.Contains(log, "change=removed") || !strings.Contains(log, `reason="Todo is a queue"`) {
		t.Errorf("log:\n%s", log)
	}
}

func setNeedsYou(t *testing.T, f *labelForge) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.EnsureLabel(ctx, NeedsYouSpec); err != nil {
		t.Fatal(err)
	}
	if err := f.Memory.AddIssueLabels(ctx, 4, []string{LabelNeedsYou}); err != nil {
		t.Fatal(err)
	}
}

// AC-22: another job wrote the label since this one read the ticket.
func TestSettleAcceptsALabelAnotherJobWrote(t *testing.T) {
	ctx := context.Background()
	for name, state := range map[string]string{"added": "in-progress", "removed": "todo"} {
		t.Run(name, func(t *testing.T) {
			f, n, _, logs := writerSetup(t, state)
			w := feature11(t)
			st, _ := w.StateByID(state)
			stale := issueOf(t, f)
			if name == "added" {
				setNeedsYou(t, f)
			} else { // the label was there when the ticket was read, and does not even exist any more
				stale.Labels = append(stale.Labels, LabelNeedsYou)
			}
			n.Settle(ctx, stale, w, st)
			if strings.Contains(logs.String(), "level=WARN") {
				t.Errorf("a problem was reported:\n%s", logs)
			}
			if got := issueOf(t, f).HasLabel(LabelNeedsYou); got != (name == "added") {
				t.Errorf("label on the ticket = %t", got)
			}
		})
	}
}

// NFR-3, TD-6: a failed write or read is logged, and the label stays as it is.
func TestSettleLogsAFailure(t *testing.T) {
	f, n, settle, logs := writerSetup(t, "in-progress")
	f.fail = errors.New("refused")
	settle()
	if log := logs.String(); !strings.Contains(log, "level=WARN") || !strings.Contains(log, "issue=4") || !strings.Contains(log, "refused") {
		t.Errorf("log of a failed write:\n%s", log)
	}
	f.fail = nil
	logs.Reset()
	setNeedsYou(t, f)
	n.Facts.(*fakeFacts).dueErr = errors.New("unreachable")
	settle()
	if log := logs.String(); !strings.Contains(log, "level=WARN") || !strings.Contains(log, "unreachable") {
		t.Errorf("log of a failed read:\n%s", log)
	}
	if !issueOf(t, f).HasLabel(LabelNeedsYou) || f.writes != 0 {
		t.Errorf("an unknown answer changed the label (%d writes)", f.writes)
	}
}

// AC-23: harness/ignore, and a pull request (A-7), keep their labels whatever they are.
func TestSettleLeavesIgnoredIssuesAndPullRequests(t *testing.T) {
	ctx := context.Background()
	w := feature11(t)
	for name, is := range map[string]forge.Issue{
		"ignored, without the label": {Number: 4, Open: true, Labels: []string{LabelFailed, ignoreLabel}},
		"ignored, with the label":    {Number: 4, Open: true, Labels: []string{ignoreLabel, LabelNeedsYou}},
		"a pull request":             {Number: 4, Open: true, IsPull: true, Labels: []string{LabelFailed}},
	} {
		t.Run(name, func(t *testing.T) {
			f, n, _, _ := writerSetup(t, "todo")
			st, _ := w.StateByID("todo")
			n.Settle(ctx, is, w, st)
			n.SettleByLabel(ctx, is)
			if f.writes != 0 || n.Wrong(ctx, is, w, st) {
				t.Errorf("%d label writes", f.writes)
			}
		})
	}
}

func feature11(t *testing.T) workflow.Workflow {
	t.Helper()
	w, ok := catalog(t).Get(workflow.Ref{Name: "feature", Version: 11})
	if !ok {
		t.Fatal("no feature@11 in the catalog")
	}
	return w
}
