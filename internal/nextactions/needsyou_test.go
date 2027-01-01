package nextactions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// fakeFacts answers the rule and records what it was asked.
type fakeFacts struct {
	due, starts, pull  bool
	step, waits        string
	ci                 CI
	conflict           bool
	dueErr, pullErr    error
	stepErr, waitsErr  error
	ciErr, conflictErr error
	blockers           forge.Blockers
	blockersErr        error
	asked              []string
	holds              []Hold
	holdsErr           error // comes after holds
	seen               Seen
}

func (f *fakeFacts) Holds(_ context.Context, _ forge.Issue, seen Seen) iter.Seq2[Hold, error] {
	f.seen = seen
	return func(yield func(Hold, error) bool) {
		for _, h := range f.holds {
			if !yield(h, nil) {
				return
			}
		}
		if f.holdsErr != nil {
			yield(Hold{}, f.holdsErr)
		}
	}
}

func (f *fakeFacts) OpenBlockers(context.Context, int64) (forge.Blockers, error) {
	f.asked = append(f.asked, "blockers")
	return f.blockers, f.blockersErr
}

func (f *fakeFacts) AgentDue(context.Context, forge.Issue, workflow.Workflow, workflow.State) (due, starts bool, err error) {
	f.asked = append(f.asked, "agent")
	return f.due, f.starts, f.dueErr
}

func (f *fakeFacts) OpenPull(context.Context, int64) (forge.PullRequest, bool, error) {
	f.asked = append(f.asked, "pull")
	return forge.PullRequest{Number: 9, Open: f.pull}, f.pull, f.pullErr
}

func (f *fakeFacts) EngineStep(context.Context, forge.Issue, forge.PullRequest) (string, error) {
	f.asked = append(f.asked, "step")
	return f.step, f.stepErr
}

func (f *fakeFacts) PullWaits(context.Context, int64, forge.PullRequest) (string, error) {
	f.asked = append(f.asked, "waits")
	return f.waits, f.waitsErr
}

func (f *fakeFacts) PullCI(context.Context, forge.PullRequest) (CI, error) {
	f.asked = append(f.asked, "ci")
	return f.ci, f.ciErr
}

func (f *fakeFacts) PullConflicts(context.Context, int64, forge.PullRequest) (bool, error) {
	f.asked = append(f.asked, "conflict")
	return f.conflict, f.conflictErr
}

// AC-2, AC-7, AC-12, AC-17 and NFR-5 of #715: every state of every published version, with no ai/* label
// and with each one. The rule asks for a fact only where the state needs it (NFR-1). AC-2, AC-3, AC-4, AC-16
// and AC-17 of #744: the same with an open blocker, read last, and only before the work starts.
func TestWhoseTurnOverTheCatalog(t *testing.T) {
	labels := map[string]Turn{
		"": TurnUnknown, LabelNeedsInput: TurnPerson, LabelFailed: TurnPerson, LabelPaused: TurnPerson,
		LabelWorking: TurnOther, LabelQueued: TurnOther, LabelDeferred: TurnOther,
	}
	for _, w := range catalog(t).All() {
		for _, st := range w.States {
			for label, byLabel := range labels {
				for _, blockers := range []forge.Blockers{nil, local(7, 9)} {
					t.Run(fmt.Sprintf("%s/%s/%s/blocked by %v", w.Ref(), st.ID, label, blockers), func(t *testing.T) {
						is := forge.Issue{Number: 4, Open: true, Labels: []string{st.Label}}
						want, asked := byLabel, []string(nil)
						switch {
						case label != "":
							is.Labels = append(is.Labels, label)
						case st.Column == "Confirm":
							want, asked = TurnPerson, []string{"blockers"}
						case st.OnEnter == nil:
							want = TurnOther
						case ReviewsWork(w, st):
							want, asked = TurnPerson, []string{"agent", "pull"}
						case st.OnEnter.Agent == Implementer:
							want, asked = TurnPerson, []string{"agent"}
						default:
							want, asked = TurnPerson, []string{"agent", "blockers"}
						}
						held := len(blockers) > 0 && slices.Contains(asked, "blockers")
						if held {
							want = TurnOther
						}
						facts := &fakeFacts{blockers: blockers}
						a, err := whoseTurn(context.Background(), is, w, st, facts)
						got, reason := a.Turn, a.Reason
						if err != nil || got != want || reason == "" {
							t.Errorf("whoseTurn = %v, %q, %v; want %v", got, reason, err, want)
						}
						if named := reason == "open issues block it: #7, #9"; named != held {
							t.Errorf("reason = %q, names the blockers: want %t", reason, held)
						}
						if !slices.Equal(facts.asked, asked) {
							t.Errorf("facts read = %v, want %v", facts.asked, asked)
						}
					})
				}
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
		"rests in review, in a job with agents":   {state: "in-review", facts: &fakeFacts{starts: true, pull: true, ci: CIOver}, want: TurnPerson},
		"FR-5: rests in review, no pull request":  {state: "in-review", facts: &fakeFacts{}, want: TurnPerson},
		"TD-8: rests in progress, whatever pulls": {state: "in-progress", facts: &fakeFacts{pull: true}, want: TurnPerson},
		"TD-6: the due check fails":               {state: "in-progress", facts: &fakeFacts{dueErr: failed}, want: TurnUnknown, wantErr: true},
		"TD-6: the pull requests cannot be read":  {state: "in-review", facts: &fakeFacts{pullErr: failed}, want: TurnUnknown, wantErr: true},
		"no facts":                                {state: "in-progress", want: TurnUnknown},
		"no facts, a queue":                       {state: "todo", want: TurnOther},
		"#744 AC-13: the blockers are unread":     {state: "architecture", facts: &fakeFacts{blockersErr: failed}, want: TurnUnknown, wantErr: true},
		"#744 A-5: due, no job, blocked":          {state: "architecture", facts: &fakeFacts{due: true, blockers: local(7)}, want: TurnOther},
		"FR-12: closed, with a label of a person": {state: "in-progress", closed: true, labels: []string{LabelFailed}, want: TurnOther},
		"two ai labels: the person's wins":        {state: "in-progress", labels: []string{LabelWorking, LabelFailed}, want: TurnPerson},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			st, _ := w.StateByID(tt.state)
			is := forge.Issue{Number: 4, Open: !tt.closed, Labels: tt.labels}
			got, err := whoseTurn(context.Background(), is, w, st, tt.facts)
			if got.Turn != tt.want || (err != nil) != tt.wantErr {
				t.Errorf("whoseTurn = %+v, %v; want %v, error %t", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

// TD-7, NFR-1: the lines of the rule in review with an open pull request, in their order. Each reads only
// the facts up to the line that applies, and a fact that cannot be read leaves the answer unknown.
func TestWhoseTurnInReview(t *testing.T) {
	failed := errors.New("unreachable")
	tests := map[string]struct {
		facts fakeFacts
		want  Turn
		asked []string
		fails bool
	}{
		"FR-10: an engine step comes before a patch": {fakeFacts{step: "a CI fix round", waits: "a CI patch", ci: CIOver}, TurnOther, []string{"step"}, false},
		"FR-6: a patch waits while CI runs":          {fakeFacts{waits: "a CI patch", ci: CIRunning}, TurnPerson, []string{"step", "waits"}, false},
		"FR-7: CI is over":                           {fakeFacts{ci: CIOver, conflict: true}, TurnPerson, []string{"step", "waits", "ci"}, false},
		"A-2: CI runs, whatever conflicts":           {fakeFacts{ci: CIRunning, conflict: true}, TurnOther, []string{"step", "waits", "ci"}, false},
		"FR-7: a conflict and no CI run":             {fakeFacts{conflict: true}, TurnPerson, []string{"step", "waits", "ci", "conflict"}, false},
		"CI has not started":                         {fakeFacts{}, TurnOther, []string{"step", "waits", "ci", "conflict"}, false},
		"EC-4: the engine's steps":                   {fakeFacts{stepErr: failed, ci: CIOver}, TurnUnknown, []string{"step"}, true},
		"EC-4: the patches":                          {fakeFacts{waitsErr: failed, ci: CIOver}, TurnUnknown, []string{"step", "waits"}, true},
		"EC-4: CI":                                   {fakeFacts{ciErr: failed}, TurnUnknown, []string{"step", "waits", "ci"}, true},
		"EC-4: the merge state":                      {fakeFacts{conflictErr: failed}, TurnUnknown, []string{"step", "waits", "ci", "conflict"}, true},
	}
	w := feature11(t)
	st, _ := w.StateByID("in-review")
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			facts := tt.facts
			facts.pull = true
			a, err := whoseTurn(context.Background(), forge.Issue{Number: 4, Open: true}, w, st, &facts)
			got, reason := a.Turn, a.Reason
			if got != tt.want || (err != nil) != tt.fails || (reason == "") != tt.fails {
				t.Errorf("whoseTurn = %v, %q, %v; want %v, error %t", got, reason, err, tt.want, tt.fails)
			}
			if want := append([]string{"agent", "pull"}, tt.asked...); !slices.Equal(facts.asked, want) {
				t.Errorf("facts read = %v, want %v", facts.asked, want)
			}
		})
	}
}

// namesPersonsStep tells whether the expected step of a block asks a person to act: anything but a wait, a
// queue or a run that goes on by itself.
func namesPersonsStep(expected string) bool {
	for _, waits := range []string{"- Wait", "- Nothing is required until", "- `ai/working`", "- `ai/queued`", "- `ai/deferred`"} {
		if strings.Contains(expected, waits) {
			return false
		}
	}
	return true
}

// AC-26: in every state of every published version, with each ai/* label and with none, the label and the
// block agree on who acts. Only a queue names a step without the label: a person may pick a ticket there. The
// two other cases AC-26 allows, a due agent and review while the engine or CI is busy, agree too, since the
// block follows the label.
func TestTheLabelAndTheBlockAgreeOverTheCatalog(t *testing.T) {
	facts := map[string]fakeFacts{
		"rests":            {pull: true, ci: CIOver},
		"no pull request":  {},
		"agent due":        {due: true, starts: true, pull: true},
		"due, no job":      {due: true, pull: true},
		"CI runs":          {pull: true, ci: CIRunning},
		"patch, CI runs":   {pull: true, waits: "a CI patch", ci: CIRunning},
		"engine step due":  {pull: true, step: "the merge of the part", ci: CIOver},
		"conflict, no run": {pull: true, conflict: true},
		"blocked":          {pull: true, ci: CIOver, blockers: local(7)},
		"blocked, due":     {due: true, starts: true, pull: true, blockers: local(7)},
	}
	ctx := context.Background()
	for _, w := range catalog(t).All() {
		for _, st := range w.States {
			if st.ID == w.ClosedState {
				continue // the ticket is closed there, and its block names no expected step
			}
			for _, label := range []string{"", LabelNeedsInput, LabelFailed, LabelPaused, LabelWorking, LabelQueued, LabelDeferred} {
				for name, f := range facts {
					for _, merges := range []bool{false, true} {
						is := forge.Issue{Number: 4, Open: true, Labels: []string{st.Label}}
						if label != "" {
							is.Labels = append(is.Labels, label)
						}
						answer, err := whoseTurn(ctx, is, w, st, &f)
						turn := answer.Turn
						if err != nil || turn == TurnUnknown {
							t.Fatalf("%s/%s/%s/%s: whoseTurn = %v, %v", w.Ref(), st.ID, label, name, turn, err)
						}
						if turn == TurnPerson {
							is.Labels = append(is.Labels, LabelNeedsYou)
						}
						expected, _ := sections(t, Build(Ticket{Workflow: w, State: st, Open: true, Labels: is.Labels, Answer: &answer, Plans: planner, Autonomy: &Autonomy{Level: "auto", EngineMerges: merges}, Blocked: Blocked{By: f.blockers}}))
						queue := label == "" && standingOf(true, is.Labels, w, st) == standQueue
						if person := namesPersonsStep(expected); person != (turn == TurnPerson) && !queue {
							t.Errorf("%s/%s/%s/%s, engine merges %t: label %t, but the block says:\n%s", w.Ref(), st.ID, label, name, merges, turn == TurnPerson, expected)
						}
					}
				}
			}
		}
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
// none without it. In review, it follows the answer that set the label (TD-1 of #810).
func TestTheBlockFollowsTheLabel(t *testing.T) {
	const wait = "- Wait: there is nothing for you to do for now."
	tests := map[string]struct {
		state         string
		with, without string
	}{
		"Refinement":  {state: "refinement", with: "- `/ai approve`", without: wait},
		"In Progress": {state: "in-progress", with: "- `/ai retry`", without: wait},
		"In Review":   {state: "in-review", with: "- Merge the pull request.", without: wait},
	}
	w := feature11(t)
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			st, _ := w.StateByID(tt.state)
			tk := Ticket{Workflow: w, State: st, Open: true, Plans: planner, Autonomy: &Autonomy{Level: "auto"}, Answer: &Answer{Turn: TurnOther}}
			without, _ := sections(t, Build(tk))
			if !strings.Contains(without, tt.without) || strings.Contains(without, tt.with) || len(commandLines(without)) != 0 {
				t.Errorf("without the label:\n%s", without)
			}
			tk.Labels, tk.Answer = []string{LabelNeedsYou}, &Answer{Turn: TurnPerson}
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
