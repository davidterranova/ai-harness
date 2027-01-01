package nextactions

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// holdKinds are the kinds hold.go declares, read from its source so that none is left out.
func holdKinds(t *testing.T) []HoldKind {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "hold.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []HoldKind
	ast.Inspect(file, func(n ast.Node) bool {
		v, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		if typ, ok := v.Type.(*ast.Ident); ok && typ.Name == "HoldKind" {
			for _, value := range v.Values {
				s, err := strconv.Unquote(value.(*ast.BasicLit).Value)
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, HoldKind(s))
			}
		}
		return true
	})
	if len(out) == 0 {
		t.Fatal("hold.go declares no kind")
	}
	return out
}

// NFR-4, FR-6: every kind has its texts, and its step starts with "Wait" exactly when it is waited for. The
// alert always gives an action (FR-2, FR-6 of #824).
func TestEveryKindOfHoldHasItsTexts(t *testing.T) {
	kinds := holdKinds(t)
	if len(kinds) != len(holdTexts) {
		t.Errorf("%d kinds, %d texts", len(kinds), len(holdTexts))
	}
	for _, kind := range kinds {
		text, ok := holdTexts[kind]
		if !ok || text.cause == nil || (text.action == nil && text.wait == "") {
			t.Errorf("%s has no text", kind)
			continue
		}
		if text.action != nil {
			if step := (Hold{Kind: kind}).step(); strings.HasPrefix(step, "Wait") || !strings.Contains(step, "**To do:** ") {
				t.Errorf("%s, for a person: %s", kind, step)
			}
		}
		if text.wait != "" {
			if step := (Hold{Kind: kind, Waits: true}).step(); !strings.HasPrefix(step, "Wait: ") || !strings.HasSuffix(step, text.wait) {
				t.Errorf("%s, waited for: %s", kind, step)
			}
			if text.check == "" {
				t.Errorf("%s has no text for the alert of a wait that lasts", kind)
			} else if alert := (Hold{Kind: kind, Waits: true}).Alert(); strings.HasPrefix(alert, "Wait") || !strings.HasSuffix(alert, "**To do:** "+text.check+".") {
				t.Errorf("%s, the alert of a wait: %s", kind, alert)
			}
		}
	}
}

// inReviewState is In Review of feature@11.
func inReviewState(t *testing.T) (workflow.Workflow, workflow.State) {
	t.Helper()
	return catState(t, workflow.Ref{Name: "feature", Version: 11}, "in-review")
}

// FR-7, FR-8, EC-1, TD-2: one hold is chosen once the turn is known, and a hold that cannot be read leaves the
// turn as it is.
func TestTheRuleChoosesOneHold(t *testing.T) {
	draft, changes := Hold{Kind: HoldDraft}, Hold{Kind: HoldChanges}
	unknown, runs := Hold{Kind: HoldMergeUnknown, Waits: true}, Hold{Kind: HoldCIRunning, Waits: true}
	failed := errors.New("unreachable")
	tests := map[string]struct {
		facts   fakeFacts
		turn    Turn
		want    HoldKind
		unread  bool
		wantErr bool
	}{
		"a person's turn: the first a person lifts":    {facts: fakeFacts{ci: CIOver, holds: []Hold{unknown, draft, changes}}, turn: TurnPerson, want: HoldDraft},
		"a person's turn: else what is waited for":     {facts: fakeFacts{ci: CIOver, holds: []Hold{unknown}}, turn: TurnPerson, want: HoldMergeUnknown},
		"a person's turn: nothing holds it":            {facts: fakeFacts{ci: CIOver}, turn: TurnPerson},
		"no person's turn: what is waited for":         {facts: fakeFacts{ci: CIRunning, holds: []Hold{draft, runs}}, turn: TurnOther, want: HoldCIRunning},
		"no person's turn: else what a person lifts":   {facts: fakeFacts{step: "the merge", holds: []Hold{{Kind: HoldPaused}}}, turn: TurnOther, want: HoldPaused},
		"the reading stops at the chosen hold":         {facts: fakeFacts{ci: CIOver, holds: []Hold{draft}, holdsErr: failed}, turn: TurnPerson, want: HoldDraft},
		"a hold cannot be read":                        {facts: fakeFacts{ci: CIOver, holds: []Hold{unknown}, holdsErr: failed}, turn: TurnPerson, unread: true},
		"EC-1: the turn cannot be read":                {facts: fakeFacts{ciErr: failed, holds: []Hold{draft}}, unread: true, wantErr: true},
		"EC-8: the turn is not settled, the hold is":   {facts: fakeFacts{ciErr: ErrUnsettled, holds: []Hold{unknown}}, want: HoldMergeUnknown, wantErr: true},
		"the reviewer is due: no pull request is read": {facts: fakeFacts{due: true, starts: true, holds: []Hold{{Kind: HoldReviewer, Waits: true}}}, turn: TurnOther, want: HoldReviewer},
	}
	w, st := inReviewState(t)
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			facts := tt.facts
			facts.pull = true
			a, err := whoseTurn(context.Background(), forge.Issue{Number: 4, Open: true}, w, st, &facts)
			if (err != nil) != tt.wantErr || a.Turn != tt.turn || (a.Unread != nil) != tt.unread {
				t.Errorf("whoseTurn = %+v, %v", a, err)
			}
			got := HoldKind("")
			if a.Hold != nil {
				got = a.Hold.Kind
			}
			if got != tt.want {
				t.Errorf("hold = %q, want %q", got, tt.want)
			}
		})
	}
}

// EC-1, FR-9: without a hold, the step says to merge on a person's turn only, and that the state could not be
// read when it was not.
func TestTheStepWithoutAHold(t *testing.T) {
	const merge, unread = "- Merge the pull request.", "could not be read"
	w, st := inReviewState(t)
	for name, tt := range map[string]struct {
		answer *Answer
		want   string
	}{
		"a person's turn":  {&Answer{Turn: TurnPerson}, merge},
		"EC-1: unknown":    {&Answer{Unread: errors.New("x")}, unread},
		"a hold is unread": {&Answer{Turn: TurnPerson, Unread: errors.New("x")}, unread},
		"no answer yet":    {nil, "- Wait: "},
	} {
		t.Run(name, func(t *testing.T) {
			expected, _ := sections(t, Build(Ticket{Workflow: w, State: st, Open: true, Labels: []string{LabelNeedsYou}, Plans: planner, Answer: tt.answer}))
			for _, step := range []string{merge, unread, "- Wait: "} {
				if strings.Contains(expected, step) != (step == tt.want) {
					t.Errorf("want %q only:\n%s", tt.want, expected)
				}
			}
		})
	}
}

// FR-3, FR-4, AC-5, AC-6, TD-3: the time a hold began is the platform's, else the one the description keeps
// for the same kind and head, else now.
func TestAHoldKeepsItsTime(t *testing.T) {
	nine := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	now := nine.Add(40*time.Minute + 300*time.Millisecond)
	w, st := inReviewState(t)
	ticket := func(a Answer) Ticket { return Ticket{Workflow: w, State: st, Open: true, Plans: planner, Answer: &a} }
	hold := func(kind HoldKind, head string) Answer {
		return Answer{Turn: TurnPerson, Hold: &Hold{Kind: kind, Head: head}}
	}
	body, err := Apply("text", BuildDescription(ticket(hold(HoldDraft, "aaa").Dated("text", nine)), "text"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "<!-- ai-harness:hold kind=draft head=aaa since=2026-12-20T09:00:00Z -->\n"+End) || !strings.Contains(body, "since 2026-12-20 09:00 UTC") {
		t.Fatalf("description:\n%s", body)
	}
	given := hold(HoldDraft, "aaa")
	given.Hold.Since = nine.Add(-time.Hour)
	tests := map[string]struct {
		answer Answer
		body   string
		want   time.Time
	}{
		"AC-5: the same hold":                {hold(HoldDraft, "AAA"), body, nine},
		"AC-6: a new head":                   {hold(HoldDraft, "bbb"), body, now.Truncate(time.Second)},
		"another kind":                       {hold(HoldCICancelled, "aaa"), body, now.Truncate(time.Second)},
		"the platform's time":                {given, body, nine.Add(-time.Hour)},
		"an unreadable time":                 {hold(HoldDraft, "aaa"), strings.Replace(body, "since=2026", "since=x", 1), now.Truncate(time.Second)},
		"a future time":                      {hold(HoldDraft, "aaa"), strings.Replace(body, "since=2026", "since=2027", 1), now.Truncate(time.Second)},
		"a line outside the block":           {hold(HoldDraft, "aaa"), "<!-- ai-harness:hold kind=draft head=aaa since=2026-12-20T09:00:00Z -->", now.Truncate(time.Second)},
		"the block of an older release":      {hold(HoldDraft, "aaa"), "text\n\n" + emptyBlock, now.Truncate(time.Second)},
		"a request with no head of its own ": {hold(HoldNoPull, ""), body, now.Truncate(time.Second)},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := tt.answer.Dated(tt.body, now).Hold.Since; !got.Equal(tt.want) {
				t.Errorf("since = %s, want %s", got, tt.want)
			}
		})
	}
	// An unknown answer keeps the line; a known one without a hold drops it, and only a description has one.
	for name, tt := range map[string]struct {
		block string
		keeps bool
	}{
		"unknown":               {BuildDescription(ticket(Answer{Unread: errors.New("x")}), body), true},
		"nothing holds it":      {BuildDescription(ticket(Answer{Turn: TurnPerson}), body), false},
		"comment, pull request": {Build(ticket(hold(HoldDraft, "aaa").Dated(body, now))), false},
	} {
		if got := strings.Contains(tt.block, "ai-harness:hold kind=draft head=aaa since=2026-12-20T09:00:00Z"); got != tt.keeps {
			t.Errorf("%s: the line is there: %t\n%s", name, got, tt.block)
		}
	}
}
