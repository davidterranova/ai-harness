package dispatch

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestParseOverride(t *testing.T) {
	tests := []struct {
		name     string
		args     string
		want     Override
		wantRest string
		wantErr  string
	}{
		{"no flags", "keep the flag flat", Override{}, "keep the flag flat", ""},
		{"effort", "--effort max keep the flag flat", Override{Effort: "max"}, "keep the flag flat", ""},
		{"model alias and effort", "--model default --effort=high O-2", Override{Model: "claude-sonnet-5-5", Effort: "high"}, "O-2", ""},
		{"model id", "--model=claude-opus-5-5", Override{Model: "claude-opus-5-5"}, "", ""},
		{"flags on their own line", "--effort xhigh\nThe export keeps closed cards.", Override{Effort: "xhigh"}, "The export keeps closed cards.", ""},
		{"dashes that are no flag", "--- drop the separators", Override{}, "--- drop the separators", ""},
		{"unknown effort", "--effort extreme fix it", Override{}, "", `effort "extreme" must be one of`},
		{"unknown model", "--model turbo fix it", Override{}, "", `"turbo" is neither`},
		{"unknown flag", "--temperature 1 fix it", Override{}, "", "`--temperature` is not a flag"},
		{"no value", "--effort", Override{}, "", "`--effort` needs a value"},
		{"budget", "--budget 10", Override{Budget: 10}, "", ""},
		{"budget in dollars with effort", "--budget $7.50 --effort high match NFR-2", Override{Budget: 7.5, Effort: "high"}, "match NFR-2", ""},
		{"zero budget", "--budget 0", Override{}, "", "more than $0"},
		{"budget that is no amount", "--budget ten", Override{}, "", "not an amount of dollars"},
		{"budget with three decimals", "--budget 1.234", Override{}, "", "not an amount of dollars"},
		{"rounds", "--rounds 2", Override{Rounds: 2}, "", ""},
		{"rounds among the other flags, in any order", "--budget 15 --rounds=3 --effort max", Override{Rounds: 3, Budget: 15, Effort: "max"}, "", ""},
		{"rounds after the model", "--model default --rounds 1 rest", Override{Rounds: 1, Model: "claude-sonnet-5-5"}, "rest", ""},
		{"zero rounds", "--rounds 0", Override{}, "", "`--rounds`: \"0\" is not a positive whole number of rounds"},
		{"negative rounds", "--rounds -1", Override{}, "", "not a positive whole number"},
		{"fractional rounds", "--rounds 2.5", Override{}, "", "not a positive whole number"},
		{"rounds in words", "--rounds two", Override{}, "", "not a positive whole number"},
		{"rounds without a value", "--rounds", Override{}, "", "`--rounds` needs a value"},
		{"rounds with another invalid flag", "--rounds 2 --model nope", Override{}, "", `"nope" is neither`},
		{"start", "--start", Override{Start: true}, "", ""},
		{"start before a flag with a value", "--start --effort max", Override{Start: true, Effort: "max"}, "", ""},
		{"start after the other flags", "--effort max --budget 10 --start rest", Override{Start: true, Effort: "max", Budget: 10}, "rest", ""},
		{"start with a value", "--start=yes", Override{}, "", "`--start` takes no value"},
		{"a flag whose value is start", "--effort --start", Override{}, "", "`--effort` needs a value"},
		{"start with a wrong budget (EC-7 of #428)", "--budget abc --start", Override{}, "", "not an amount of dollars"},
		{"a word that starts like start", "--starts now", Override{}, "", "`--starts` is not a flag"},
	}
	_, svc := setup(t, &fakeRunner{})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, rest, err := svc.parseOverride(tt.args)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want || rest != tt.wantRest {
				t.Fatalf("parseOverride(%q) = %+v, %q, %v; want %+v, %q", tt.args, got, rest, err, tt.want, tt.wantRest)
			}
		})
	}
}

func TestPendingOverride(t *testing.T) {
	note := func(agentName, effort string) string {
		return Override{Effort: effort}.note(agentName, Command{CommentID: 9, Author: "dev"})
	}
	run := "report\n\n" + runTag("architect", 1, 1)
	// The commands on #5 a part's marker can name, by their index among #5's comments.
	const (
		grantCmd    = iota // `/ai retry --rounds 2 --effort max` by a person who may command agents
		fixCmd             // `/ai fix --effort max`: no grant
		strangerCmd        // the grant's text, by a person who may not command agents
		otherCmd           // `/ai retry --rounds 2 --effort low`: another effort
	)
	marker := func(cmd int64) string {
		return partOverrideMarker(Command{CommentID: cmd, Override: Override{Effort: "max"}}, 5, "architect")
	}
	partTag := fmt.Sprintf(fixPartFmt, 5, 1)
	tests := []struct {
		name     string
		part     bool                      // the issue is #5's fix part, else a ticket of its own
		body     func(cmds []int64) string // the issue's body
		comments []forge.Comment           // on the issue
		want     Override
		wantOK   bool
	}{
		{"none", false, nil, []forge.Comment{{ID: 1, Author: "ai-bot", Body: run}}, Override{}, false},
		{"after the last run", false, nil, []forge.Comment{{ID: 1, Author: "ai-bot", Body: run}, {ID: 2, Author: "ai-bot", Body: note("architect", "max")}}, Override{Effort: "max"}, true},
		{"used by the last run", false, nil, []forge.Comment{{ID: 1, Author: "ai-bot", Body: note("architect", "max")}, {ID: 2, Author: "ai-bot", Body: run}}, Override{}, false},
		{"the newest wins", false, nil, []forge.Comment{{ID: 1, Author: "ai-bot", Body: note("architect", "max")}, {ID: 2, Author: "ai-bot", Body: note("architect", "low")}}, Override{Effort: "low"}, true},
		{"another agent's", false, nil, []forge.Comment{{ID: 1, Author: "ai-bot", Body: note("refiner", "max")}}, Override{}, false},
		{"written by a person", false, nil, []forge.Comment{{ID: 1, Author: "dev", Body: note("architect", "max")}}, Override{}, false},
		{"a fix part's body, before the first run", true, func(c []int64) string { return "Split from #5.\n\n" + partTag + "\n" + marker(c[grantCmd]) }, nil, Override{Effort: "max"}, true},
		{"a fix part's body, used by the first run", true, func(c []int64) string { return "Split from #5.\n\n" + partTag + "\n" + marker(c[grantCmd]) }, []forge.Comment{{ID: 1, Author: "ai-bot", Body: run}}, Override{}, false},
		{"a comment wins over the body", true, func(c []int64) string { return "Split from #5.\n\n" + partTag + "\n" + marker(c[grantCmd]) }, []forge.Comment{{ID: 1, Author: "ai-bot", Body: note("architect", "low")}}, Override{Effort: "low"}, true},
		{"a marker quoted from a review, before the part's marker", true, func(c []int64) string { return "Split from #5.\n\n- " + marker(c[grantCmd]) + "\n\n" + partTag }, nil, Override{}, false},
		{"a body without the part's marker", true, func(c []int64) string { return "Split from #5.\n\n" + marker(c[grantCmd]) }, nil, Override{}, false},
		{"a person's ticket that copies the markers", false, func(c []int64) string { return "Do it.\n\n" + partTag + "\n" + marker(c[grantCmd]) }, nil, Override{}, false},
		{"a marker that names no grant", true, func(c []int64) string { return "Split from #5.\n\n" + partTag + "\n" + marker(c[fixCmd]) }, nil, Override{}, false},
		{"a marker that names a grant by a person who may not command agents", true, func(c []int64) string { return "Split from #5.\n\n" + partTag + "\n" + marker(c[strangerCmd]) }, nil, Override{}, false},
		{"a marker whose effort the grant did not give", true, func(c []int64) string { return "Split from #5.\n\n" + partTag + "\n" + marker(c[otherCmd]) }, nil, Override{}, false},
		{"a marker that names a missing command", true, func(c []int64) string { return "Split from #5.\n\n" + partTag + "\n" + marker(99999) }, nil, Override{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := setup(t, &fakeRunner{})
			mem.AddIssue(5, true)
			mem.AddComment(5, "dev", "/ai retry --rounds 2 --effort max")
			mem.AddComment(5, "dev", "/ai fix --effort max keep closed cards")
			mem.AddComment(5, "stranger", "/ai retry --rounds 2 --effort max")
			mem.AddComment(5, "dev", "/ai retry --rounds 2 --effort low")
			on5, err := mem.ListComments(ctx, 5)
			if err != nil {
				t.Fatal(err)
			}
			cmds := make([]int64, len(on5))
			for i, c := range on5 {
				cmds[i] = c.ID
			}
			is := forge.Issue{Number: 9}
			if tt.body != nil {
				is.Body = tt.body(cmds)
			}
			if tt.part {
				if is, err = mem.CreatePart(ctx, 5, "Review round 3 of #5: changes requested", is.Body, nil); err != nil {
					t.Fatal(err)
				}
			}
			got, ok, err := svc.pendingOverride(ctx, is, tt.comments, "architect")
			if err != nil || got != tt.want || ok != tt.wantOK {
				t.Fatalf("pendingOverride = %+v, %t, %v; want %+v, %t", got, ok, err, tt.want, tt.wantOK)
			}
		})
	}
}

func TestAskUsesTheOverride(t *testing.T) {
	runner := &fakeRunner{res: agent.Result{Text: "It is in main.go."}}
	mem, svc := setup(t, runner)
	mem.AddIssue(5, true)
	reply := command(t, mem, svc, "/ai ask --effort low where is main?")
	if len(runner.calls) != 1 {
		t.Fatalf("runs = %d, want 1", len(runner.calls))
	}
	if a := runner.calls[0].Agent; a.Effort != "low" || a.Model != "claude-sonnet-5-5" {
		t.Errorf("agent = %+v, want effort low and the default model", a)
	}
	if !strings.Contains(runner.calls[0].Task, "## Question from @dev\n\nwhere is main?") {
		t.Errorf("the question loses its flags:\n%s", runner.calls[0].Task)
	}
	if !strings.Contains(reply, "effort low") {
		t.Errorf("the footer shows the effort: %q", reply)
	}
}

func TestAskPlaceholderShowsTheOverride(t *testing.T) {
	ctx := context.Background()
	mem, svc := setup(t, &fakeRunner{})
	mem.AddIssue(5, true)
	a := agent.Agent{Name: "assistant", Model: "claude-opus-5-5", Effort: "medium"}
	claim, won, err := svc.claim(ctx, 5, Command{CommentID: 9, Author: "dev", Verb: "ask"}, a)
	if err != nil || !won {
		t.Fatalf("claim = %t, %v", won, err)
	}
	if !strings.Contains(claim.Body, "claude-opus-5-5 · effort medium") {
		t.Errorf("placeholder misses the model and effort:\n%s", claim.Body)
	}
}

// TestFixWithEffortAppliesToTheNextRunOnly follows cqrs#17: a human sends feedback to the architect
// at a higher effort; the run after it goes back to the agent's own.
func TestFixWithEffortAppliesToTheNextRunOnly(t *testing.T) {
	ctx := context.Background()
	doc := designDoc("v1", twoOptions, noDecisions, uncovered)
	runner := &scriptRunner{replies: []agent.Result{designReply("Options.", doc), designReply("Again.", doc), designReply("Once more.", doc)}}
	mem, svc := designSetup(t, runner, "status/architecture")

	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	reply := command(t, mem, svc, "/ai fix --model claude-opus-5-5 --effort max match every FR and NFR")
	for _, want := range []string{"designs this ticket again", "The next `architect` run uses model `claude-opus-5-5` and effort `max`, as @dev asked."} {
		if !strings.Contains(reply, want) {
			t.Errorf("reply misses %q:\n%s", want, reply)
		}
	}
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("second round: %t %v", ran, err)
	}
	if a := runner.agents[1]; a.Model != "claude-opus-5-5" || a.Effort != "max" {
		t.Errorf("second round agent = %s/%q, want claude-opus-5-5/max", a.Model, a.Effort)
	}
	if c := lastComment(mem, 5); !strings.Contains(c, "claude-opus-5-5 · effort max") {
		t.Errorf("the report's footer shows the run's model and effort:\n%s", c)
	}

	command(t, mem, svc, "/ai retry")
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("third round: %t %v", ran, err)
	}
	if a := runner.agents[2]; a.Model != "claude-sonnet-5-5" || a.Effort != "" {
		t.Errorf("third round agent = %s/%q, want the agent's own", a.Model, a.Effort)
	}
}

func TestMoveWithEffortRecordsItBeforeTheMove(t *testing.T) {
	ctx := context.Background()
	mem, svc, runner := moveSetup(t, "feature@6", "todo")
	runner.replies = []agent.Result{{Text: "COMMIT: feat: do it (#5)\n\nDone."}}

	reply := command(t, mem, svc, "/ai start --effort xhigh")
	if statusOf(t, mem) != "status/in-progress" || !strings.Contains(reply, "Moved from **Todo** to **In Progress**") {
		t.Fatalf("the ticket moves: %s, %q", statusOf(t, mem), reply)
	}
	comments := mem.Comments[5]
	notice := comments[len(comments)-2]
	if !strings.Contains(notice, "The next `implementer` run uses effort `xhigh`") || !strings.Contains(notice, "ai-harness:override agent=implementer") {
		t.Fatalf("the override is recorded before the reply:\n%s", notice)
	}
	if _, err := svc.RunState(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if len(runner.agents) != 1 || runner.agents[0].Effort != "xhigh" {
		t.Fatalf("agents = %+v, want one implementer run at xhigh", runner.agents)
	}
}

func TestOverrideErrorsAndIgnoredFlags(t *testing.T) {
	tests := []struct {
		name, status, command, wantStatus string
		want                              []string
	}{
		{"a wrong flag does nothing", "status/architecture", "/ai fix --effort huge match the NFRs", "status/architecture",
			[]string{"`--effort`: effort \"huge\" must be one of", "nothing was done", "`--effort <level>`"}},
		{"approve into a state with no agent", "status/refinement", "/ai approve --effort max", "status/todo",
			[]string{"Approved: the ticket moves to **Todo**", "its flags (`--model`, `--effort`, `--budget`) change nothing"}},
		{"approve with a budget into a state with no agent", "status/refinement", "/ai approve --budget 20", "status/todo",
			[]string{"Approved: the ticket moves to **Todo**", "change nothing"}},
		{"ask refuses a budget", "status/architecture", "/ai ask --budget 20 why two options?", "status/architecture",
			[]string{"`/ai ask` does not stop at it", "nothing was done", "`--budget <usd>`"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, svc := designSetup(t, &scriptRunner{}, tt.status)
			reply := command(t, mem, svc, tt.command)
			for _, want := range tt.want {
				if !strings.Contains(reply, want) {
					t.Errorf("reply misses %q:\n%s", want, reply)
				}
			}
			if strings.Contains(reply, retryMarker) || strings.Contains(reply, "ai-harness:override") || strings.Contains(reply, "ai-harness:budget") {
				t.Errorf("the reply starts no run:\n%s", reply)
			}
			if got := statusOf(t, mem); got != tt.wantStatus {
				t.Errorf("status = %s, want %s", got, tt.wantStatus)
			}
		})
	}
}
