package dispatch

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// botService is a service of the bot ai-bot, for the functions that only read comments.
func botService() *Service {
	return &Service{Bot: "ai-bot", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

// recordOf reads the one usage record a posted body carries, and fails when it carries another.
func recordOf(t *testing.T, body string) usage.Record {
	t.Helper()
	if n := strings.Count(body, "<!-- ai-harness:usage "); n != 1 {
		t.Fatalf("body carries %d usage records, want 1:\n%s", n, body)
	}
	run, ok, err := usage.Read(body)
	if !ok || err != nil || run.Record == nil {
		t.Fatalf("usage.Read = %+v, %t, %v:\n%s", run, ok, err, body)
	}
	return *run.Record
}

func TestAStateRunReportCarriesItsUsageRecord(t *testing.T) {
	ctx := context.Background()
	end := time.Date(2026, 12, 17, 10, 30, 0, 0, time.UTC)
	res := agent.Result{
		Text: "COMMIT: build: add a Makefile (#4)\n\nAdds targets.", Turns: 12, Duration: 90 * time.Second,
		InputTokens: 100, OutputTokens: 50, CacheReadTokens: 1000, CacheWriteTokens: 200, CostUSD: 0.123456,
		Models: []string{"claude-haiku-5-5", "claude-sonnet-5-5"},
		ByModel: map[string]usage.Usage{
			"claude-sonnet-5-5": {InputTokens: 80, OutputTokens: 40, CacheReadTokens: 900, CacheWriteTokens: 150, CostUSD: 0.1},
			"claude-haiku-5-5":  {InputTokens: 20, OutputTokens: 10, CacheReadTokens: 100, CacheWriteTokens: 50, CostUSD: 0.02},
		},
	}
	runner := &scriptRunner{replies: []agent.Result{res}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
	svc.RunID, svc.Now = "77", func() time.Time { return end }
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	report := lastComment(mem, 4)
	rec := recordOf(t, report)
	if !strings.HasPrefix(rec.RunID, "77-c") || rec.Agent != "implementer" || rec.Model != "claude-sonnet-5-5" || rec.Turns != 12 || rec.DurationS != 90 ||
		rec.Outcome != usage.OK || !rec.End.Equal(end) || rec.Ticket != 4 || rec.Workflow != "feature" || rec.WorkflowVersion != 2 {
		t.Errorf("record = %+v", rec)
	}
	if want := (usage.Usage{InputTokens: 100, OutputTokens: 50, CacheReadTokens: 1000, CacheWriteTokens: 200, CostUSD: 0.123456}); rec.Usage != want {
		t.Errorf("totals = %+v, want %+v (unrounded)", rec.Usage, want)
	}
	// The totals beyond the CLI's per-model figures go to the agent's own model.
	want := []usage.Model{
		{Model: "claude-haiku-5-5", Usage: usage.Usage{InputTokens: 20, OutputTokens: 10, CacheReadTokens: 100, CacheWriteTokens: 50, CostUSD: 0.02}},
		{Model: "claude-sonnet-5-5", Usage: usage.Usage{InputTokens: 80, OutputTokens: 40, CacheReadTokens: 900, CacheWriteTokens: 150, CostUSD: 0.103456}},
	}
	if len(rec.Models) != 2 || rec.Models[0] != want[0] || rec.Models[1].Model != want[1].Model || math.Abs(rec.Models[1].CostUSD-want[1].CostUSD) > 1e-9 {
		t.Errorf("models = %+v, want %+v", rec.Models, want)
	}
	// The footer is the one the previous version wrote, the record right after it.
	if f := footer(runner.agents[0], func() agent.Result { r := res; r.Delegation = svc.delegationFor(runner.agents[0]); return r }(), svc.RunURL); !strings.Contains(report, f+"\n<!-- ai-harness:usage ") {
		t.Errorf("the report does not hold the footer %q followed by the record:\n%s", f, report)
	}
}

// TestTheRecordNamesTheRunsEffort holds #331 (FR-6, NFR-3): an agent that sets no effort of its own
// runs at claude.yaml's defaults.effort, and its usage record and footer name it (the "⏳" line is
// TestPlaceholderShowsModelAndEffort's).
func TestTheRecordNamesTheRunsEffort(t *testing.T) {
	const claudeYAML = "auth: { mode: oauth_token }\nmodels: { default: claude-sonnet-5-5 }\ndefaults: { model: default, effort: medium, max_turns: 5, timeout: 1m }\n"
	tests := map[string]struct {
		run    func(t *testing.T) string // the posted report
		agent  string
		effort string
	}{
		"a state run": {
			agent: "implementer", effort: "medium",
			run: func(t *testing.T) string {
				runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\ny", CostUSD: 0.1}}}
				mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
				cfg, err := agent.Load(fsys(map[string]string{
					"claude.yaml":             claudeYAML,
					"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
				}))
				if err != nil {
					t.Fatal(err)
				}
				svc.Agents = cfg
				if ran, err := svc.RunState(context.Background(), 4); err != nil || !ran {
					t.Fatalf("RunState = %t, %v", ran, err)
				}
				return lastComment(mem, 4)
			},
		},
		"an ask": {
			agent: "assistant", effort: "medium",
			run: func(t *testing.T) string {
				mem, svc := setup(t, &fakeRunner{res: agent.Result{Text: "In main.go.", CostUSD: 0.1}})
				cfg, err := agent.Load(fsys(map[string]string{
					"claude.yaml":           claudeYAML,
					"agents/assistant.yaml": "name: assistant\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true }\n",
				}))
				if err != nil {
					t.Fatal(err)
				}
				svc.Agents = cfg
				mem.AddIssue(5, true)
				return command(t, mem, svc, "/ai ask where is main?")
			},
		},
		"a command's effort": {
			agent: "assistant", effort: "low",
			run: func(t *testing.T) string {
				mem, svc := setup(t, &fakeRunner{res: agent.Result{Text: "In main.go.", CostUSD: 0.1}})
				mem.AddIssue(5, true)
				return command(t, mem, svc, "/ai ask --effort low where is main?")
			},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			body := tt.run(t)
			rec := recordOf(t, body)
			if rec.Agent != tt.agent || rec.Effort != tt.effort {
				t.Errorf("record agent %q, effort %q; want %q, %q", rec.Agent, rec.Effort, tt.agent, tt.effort)
			}
			if want := " · effort " + tt.effort + " · "; !strings.Contains(body, want) {
				t.Errorf("the footer misses %q:\n%s", want, body)
			}
		})
	}
}

func TestAStateRunRecordSumsItsInvocations(t *testing.T) {
	ctx := context.Background()
	first := agent.Result{Text: "done", CostUSD: 0.1, InputTokens: 10, CacheReadTokens: 5,
		ByModel: map[string]usage.Usage{"claude-sonnet-5-5": {InputTokens: 10, CacheReadTokens: 5, CostUSD: 0.1}}}
	second := agent.Result{Text: "COMMIT: build: x (#4)\n\ny", CostUSD: 0.3, InputTokens: 30, CacheReadTokens: 7,
		ByModel: map[string]usage.Usage{"claude-sonnet-5-5": {InputTokens: 20, CacheReadTokens: 4, CostUSD: 0.2}, "claude-haiku-5-5": {InputTokens: 10, CacheReadTokens: 3, CostUSD: 0.1}}}
	runner := &scriptRunner{replies: []agent.Result{first, second}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(runner.tasks) != 2 {
		t.Fatalf("%d agent calls, want 2", len(runner.tasks))
	}
	rec := recordOf(t, lastComment(mem, 4))
	if math.Abs(rec.CostUSD-0.4) > 1e-9 || rec.InputTokens != 40 || rec.CacheReadTokens != 12 {
		t.Errorf("totals = %+v", rec.Usage)
	}
	byModel := map[string]usage.Usage{}
	for _, m := range rec.Models {
		byModel[m.Model] = m.Usage
	}
	if s := byModel["claude-sonnet-5-5"]; s.InputTokens != 30 || s.CacheReadTokens != 9 || math.Abs(s.CostUSD-0.3) > 1e-9 {
		t.Errorf("sonnet = %+v, want the sum of both calls", s)
	}
	if h := byModel["claude-haiku-5-5"]; h.InputTokens != 10 || math.Abs(h.CostUSD-0.1) > 1e-9 || len(byModel) != 2 {
		t.Errorf("models = %+v", rec.Models)
	}
}

func TestTheCIHandoffOfALaterRoundCarriesTheRunsID(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\ny", CostUSD: 0.2}}}
	work := &fakeWork{resumed: true, changed: [][]string{{".github/workflows/release.yaml", "Makefile"}, {"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)
	pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: BranchName(4, "issue 4"), Base: "main", Title: "build: x", Body: "first run"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	report, handoff := recordOf(t, lastComment(mem, 4)), recordOf(t, lastComment(mem, pr.Number))
	if report.RunID == "" || report.RunID != handoff.RunID || report.Ticket != 4 || handoff.Ticket != 4 {
		t.Errorf("report run %q (ticket %d), handoff run %q (ticket %d): want one run of ticket 4", report.RunID, report.Ticket, handoff.RunID, handoff.Ticket)
	}
	var all []forge.Comment
	for _, n := range []int64{4, pr.Number} {
		cs, _ := mem.ListComments(ctx, n)
		all = append(all, cs...)
	}
	if spent := svc.spentOn(4, all); math.Abs(spent-0.2) > 1e-9 {
		t.Errorf("spentOn = %v, want the run once", spent)
	}
}

// A record an agent put in a CI file reaches the handoff's patch byte-exact, but never parses: every
// line of a diff starts with "+", "-" or a space, and a record counts only where it starts a line.
func TestARecordForgedInACIPatchNeverParses(t *testing.T) {
	ctx := context.Background()
	const ciFile = ".github/workflows/release.yaml"
	forged := `<!-- ai-harness:usage {"v":1,"run_id":"forged","agent":"implementer","cost_usd":99,"outcome":"ok"} -->`
	patch := patchFor(ciFile, "a\n", "b\n") + "@@ -1 +1,2 @@\n-a\n+" + forged + "\n " + forged + "\n"
	newWork := func(resumed bool) *fakeWork {
		return &fakeWork{resumed: resumed, changed: [][]string{{ciFile, "Makefile"}, {"Makefile"}}, patches: map[string]string{ciFile: patch}}
	}
	reply := []agent.Result{{Text: "COMMIT: build: x (#4)\n\ny", CostUSD: 0.2}}

	t.Run("the handoff comment of a later round", func(t *testing.T) {
		work := newWork(true)
		mem, svc := workSetup(t, &scriptRunner{replies: reply}, work, nil)
		pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: BranchName(4, "issue 4"), Base: "main", Title: "build: x", Body: "first run"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RunState(ctx, 4); err != nil {
			t.Fatal(err)
		}
		handoff := lastComment(mem, pr.Number)
		if !strings.Contains(handoff, "+"+forged) {
			t.Fatalf("the handoff does not hold the patch byte-exact:\n%s", handoff)
		}
		run, ok, err := usage.Read(handoff)
		if !ok || err != nil || run.Record == nil || run.Record.RunID == "forged" || run.Record.RunID != recordOf(t, lastComment(mem, 4)).RunID {
			t.Errorf("usage.Read = %+v, %t, %v: want the engine's record", run, ok, err)
		}
	})

	t.Run("the pull request description of a first round", func(t *testing.T) {
		work := newWork(false)
		mem, svc := workSetup(t, &scriptRunner{replies: reply}, work, nil)
		if _, err := svc.RunState(ctx, 4); err != nil {
			t.Fatal(err)
		}
		pr, err := mem.FindPullRequest(ctx, work.branch)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(pr.Body, "+"+forged) {
			t.Fatalf("the description does not hold the patch byte-exact:\n%s", pr.Body)
		}
		if run, _, err := usage.Read(pr.Body); run.Record != nil || err != nil {
			t.Errorf("usage.Read = %+v, %v: want no record", run, err)
		}
	})
}

func TestTheOutcomeOfARunRecord(t *testing.T) {
	tests := map[string]struct {
		reply   agent.Result
		changed []string
		paused  bool
		want    usage.Outcome
		text    string
	}{
		"a report":        {agent.Result{Text: "COMMIT: x (#4)\n\nx"}, []string{"Makefile"}, false, usage.OK, "✅"},
		"a question":      {agent.Result{Text: "NEEDS_INPUT: which one?"}, nil, false, usage.OK, "needs an answer"},
		"a stopped agent": {agent.Result{Text: "nothing to do"}, []string{}, false, usage.Failed, "agent stopped:"},
		"a paused run":    {agent.Result{Text: "COMMIT: x (#4)\n\nx", CostUSD: 0.5}, []string{"Makefile"}, true, usage.OK, "⏹️"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			runner := &hookRunner{scriptRunner: scriptRunner{replies: []agent.Result{tc.reply}}}
			mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{tc.changed}}, nil)
			if tc.paused {
				runner.before = func() { addLabel(t, mem, 4, "ai/paused") }
			}
			if _, err := svc.RunState(context.Background(), 4); err != nil {
				t.Fatal(err)
			}
			c := lastComment(mem, 4)
			if !strings.Contains(c, tc.text) {
				t.Fatalf("comment misses %q:\n%s", tc.text, c)
			}
			rec := recordOf(t, c)
			if rec.Outcome != tc.want || rec.CostUSD != tc.reply.CostUSD {
				t.Errorf("outcome %s, cost %v; want %s, %v", rec.Outcome, rec.CostUSD, tc.want, tc.reply.CostUSD)
			}
			if info, _ := ParseRun(c); info.Failed != (tc.want == usage.Failed) || info.Failed != usage.Failure(c) {
				t.Errorf("ParseRun = %+v: the record and the failure texts disagree", info)
			}
		})
	}
}

func TestARunStoppedByTheJobDeadlineCarriesAFailedRecord(t *testing.T) {
	runner := &scriptRunner{replies: []agent.Result{{Text: implementerReport, CostUSD: 0.4}}}
	var clock *jobClock
	checks := func(context.Context, string, string) (string, error) {
		clock.t = jobStart.Add(51 * time.Minute)
		return "", errorString("signal: killed")
	}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"x.go"}}}, checks)
	clock = withJobDeadline(svc)
	if _, err := svc.RunState(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
	c := lastComment(mem, 4)
	if !strings.Contains(c, "job's time ran out") {
		t.Fatalf("comment is not the job-deadline stop:\n%s", c)
	}
	rec := recordOf(t, c)
	if rec.Outcome != usage.Failed || rec.CostUSD != 0.4 || rec.Ticket != 4 || rec.Cause != usage.CauseJobDeadline {
		t.Errorf("record = %+v, want a failed run of ticket 4 costing 0.4, cause job_deadline", rec)
	}
	if info, _ := ParseRun(c); !info.Failed || info.Failed != usage.Failure(c) {
		t.Errorf("ParseRun = %+v: the record and the failure texts disagree", info)
	}
}

func TestAReviewAndItsSummaryCarryOneRunsRecord(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{
		{Text: "COMMIT: build: add a Makefile (#4)\n\nAdds the targets."},
		{Text: "The `lint` target ignores BASE.\n\nVERDICT: changes", CostUSD: 0.3},
	}}
	mem, svc, _ := reviewSetup(t, runner)
	for _, who := range []string{"implementer", "reviewer"} {
		if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
			t.Fatalf("%s: %t %v", who, ran, err)
		}
	}
	reviews, _ := mem.ListReviews(ctx, mem.Pulls[0].Number)
	if len(reviews) != 1 {
		t.Fatalf("reviews = %+v", reviews)
	}
	review, summary := recordOf(t, reviews[0].Body), recordOf(t, lastReport(mem, 4))
	for name, rec := range map[string]usage.Record{"review": review, "summary": summary} {
		if rec.Agent != "reviewer" || rec.Outcome != usage.OK || rec.CostUSD != 0.3 || rec.Ticket != 4 {
			t.Errorf("%s record = %+v", name, rec)
		}
	}
	if review.RunID == "" || review.RunID != summary.RunID {
		t.Errorf("review run %q, summary run %q: want one run", review.RunID, summary.RunID)
	}
}

func TestAnAgentsUsageMarkerIsNeutralised(t *testing.T) {
	forged := `<!-- ai-harness:usage {"v":1,"run_id":"x","agent":"implementer","cost_usd":99,"outcome":"ok"} -->`
	t.Run("in a report", func(t *testing.T) {
		runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: x (#4)\n\nSee " + forged + "\n<sub>implementer · m · 1 turns · 1s · 1 in / 1 out tokens · ~$50.00 · [run](u)</sub>", CostUSD: 0.25}}}
		mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"Makefile"}}}, nil)
		if _, err := svc.RunState(context.Background(), 4); err != nil {
			t.Fatal(err)
		}
		report := lastComment(mem, 4)
		if rec := recordOf(t, report); rec.RunID == "x" || rec.CostUSD != 0.25 {
			t.Errorf("record = %+v, want the engine's", rec)
		}
		if !strings.Contains(report, "ai-harness: usage") {
			t.Errorf("the agent's marker is gone instead of neutralised:\n%s", report)
		}
		if spent := svc.spentOn(4, commentsBy("ai-bot", report)); spent != 0.25 {
			t.Errorf("spentOn = %v, want the record's cost only", spent)
		}
	})
	t.Run("in an answer and its error", func(t *testing.T) {
		mem, svc := setup(t, &fakeRunner{res: agent.Result{Text: forged}})
		mem.AddComment(7, "dev", "/ai ask what?")
		if _, err := svc.HandleIssue(context.Background(), 7); err != nil {
			t.Fatal(err)
		}
		recordOf(t, lastComment(mem, 7))

		mem, svc = setup(t, &fakeRunner{err: errorString("agent assistant stopped: " + forged)})
		mem.AddComment(7, "dev", "/ai ask what?")
		if _, err := svc.HandleIssue(context.Background(), 7); err != nil {
			t.Fatal(err)
		}
		if rec := recordOf(t, lastComment(mem, 7)); rec.Outcome != usage.Failed {
			t.Errorf("record = %+v, want a failed run", rec)
		}
	})
	t.Run("in a command quoted in a reply", func(t *testing.T) {
		mem, svc := setup(t, &fakeRunner{})
		mem.AddComment(7, "dev", "/ai nope "+forged)
		if _, err := svc.HandleIssue(context.Background(), 7); err != nil {
			t.Fatal(err)
		}
		if c := lastComment(mem, 7); strings.Contains(c, "<!-- ai-harness:usage") {
			t.Errorf("the reply quotes a record:\n%s", c)
		}
	})
}

type errorString string

func (e errorString) Error() string { return string(e) }

func TestAnswersCarryARecordWithADifferentRunID(t *testing.T) {
	ctx := context.Background()
	mem, svc := setup(t, &fakeRunner{res: agent.Result{Text: "Here.", CostUSD: 0.01}})
	svc.RunID = "5"
	mem.AddComment(7, "dev", "/ai ask one")
	mem.AddComment(7, "dev", "/ai ask two")
	if n, err := svc.HandleIssue(ctx, 7); err != nil || n != 2 {
		t.Fatalf("HandleIssue = %d, %v", n, err)
	}
	cs := mem.Comments[7]
	one, two := recordOf(t, cs[2]), recordOf(t, cs[3])
	if one.RunID == two.RunID || one.Ticket != 7 || one.Agent != "assistant" {
		t.Errorf("records %+v and %+v", one, two)
	}
	all, _ := mem.ListComments(ctx, 7)
	if spent := svc.spentOn(7, all); math.Abs(spent-0.02) > 1e-9 {
		t.Errorf("spentOn = %v, want both answers", spent)
	}
}

func TestALineAnswerCarriesTheTicketsRecord(t *testing.T) {
	for _, threads := range []bool{true, false} {
		mem, svc, pr := linePull(t, &fakeRunner{res: agent.Result{Text: "Because."}}, threads)
		if _, err := mem.EnsureLabel(context.Background(), forge.LabelSpec{Name: "workflow/feature@2"}); err != nil {
			t.Fatal(err)
		}
		addLabel(t, mem, 7, "workflow/feature@2")
		addLine(mem, pr, "dev", "/ai ask why?")
		handle(t, svc, pr)
		body := ""
		if threads {
			lines, _ := mem.ListLineComments(context.Background(), pr)
			body = lines[len(lines)-1].Body
		} else {
			body = lastComment(mem, pr)
		}
		if rec := recordOf(t, body); rec.Ticket != 7 || rec.Workflow != "feature" || rec.WorkflowVersion != 2 || strings.Contains(rec.RunID, "-l") != threads {
			t.Errorf("threads %t: record = %+v", threads, rec)
		}
	}
}

func TestAnAnswerOnAPullRequestNamesItsTicket(t *testing.T) {
	tests := map[string]struct {
		head   string
		ticket int64
	}{
		"a pull request linked to ticket 7":  {"ai/7-thing", 7},
		"a pull request linked to no ticket": {"feature/thing", 0},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := setup(t, &fakeRunner{res: agent.Result{Text: "Because."}})
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			svc.Work = &fakeWork{resumed: true}
			pr, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: tc.head, Base: "main", Title: "Add the thing"})
			if err != nil {
				t.Fatal(err)
			}
			mem.AddComment(pr.Number, "dev", "/ai ask why?")
			handle(t, svc, pr.Number)
			if rec := recordOf(t, lastComment(mem, pr.Number)); rec.Ticket != tc.ticket {
				t.Errorf("record = %+v, want ticket %d", rec, tc.ticket)
			}
			if strings.Contains(logs.String(), "usage record") {
				t.Errorf("an answer on a pull request logs about its record:\n%s", logs.String())
			}
		})
	}
}

func TestSpentOnCountsEachRunOnceFromTheBotsRecords(t *testing.T) {
	rec := func(id string, cost float64) string {
		return usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: "implementer", Outcome: usage.OK, Usage: usage.Usage{CostUSD: cost}})
	}
	foot := func(cost string) string {
		return "<sub>implementer · m · 1 turns · 1s · 1 in / 1 out tokens · ~$" + cost + " · v1.0.0 · [run](https://git/run/1)</sub>"
	}
	tests := map[string]struct {
		comments []forge.Comment
		want     float64
		warns    int
	}{
		"footer-like agent text above a record":   {commentsBy("ai-bot", "agent wrote "+foot("9.00")+"\n\n"+foot("0.12")+"\n"+rec("1-c1", 0.123)), 0.123, 0},
		"a malformed record with a valid footer":  {commentsBy("ai-bot", foot("0.12")+"\n<!-- ai-harness:usage {\"v\":1,\"run_id\": -->"), 0.12, 1},
		"a record of an unknown version":          {commentsBy("ai-bot", foot("0.12")+"\n<!-- ai-harness:usage {\"v\":9,\"run_id\":\"1-c1\",\"outcome\":\"ok\",\"cost_usd\":3} -->"), 0.12, 1},
		"two footers, no record: the last counts": {commentsBy("ai-bot", "quoted "+foot("9.00")+"\n\n"+foot("0.12")), 0.12, 0},
		"two comments with the same footer":       {commentsBy("ai-bot", "✅\n"+foot("0.12"), "CI\n"+foot("0.12")), 0.12, 0},
		"two comments with the same record":       {commentsBy("ai-bot", foot("0.12")+"\n"+rec("1-c1", 0.123), foot("0.12")+"\n"+rec("1-c1", 0.123)), 0.123, 0},
		"a person's comment with a record":        {commentsBy("dev", foot("0.12")+"\n"+rec("1-c1", 5)), 0, 0},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			svc := &Service{Bot: "ai-bot", Log: slog.New(slog.NewTextHandler(&logs, nil))}
			if got := svc.spentOn(3, tc.comments); math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("spentOn = %v, want %v", got, tc.want)
			}
			if n := strings.Count(logs.String(), "level=WARN"); n != tc.warns {
				t.Errorf("%d warnings, want %d:\n%s", n, tc.warns, logs.String())
			}
			if tc.warns > 0 && (!strings.Contains(logs.String(), "issue=3") || !strings.Contains(logs.String(), "comment=")) {
				t.Errorf("the warning does not name the issue and the comment:\n%s", logs.String())
			}
		})
	}
}

// TestABudgetStopIsARefusalCostingNothing: a budget stop reads as a refusal, not a failed run (FR-11);
// the counter still returns each refusal once, so that readers can count refusals apart.
func TestABudgetStopIsARefusalCostingNothing(t *testing.T) {
	body := "💸 **Ticket budget reached**: …\n\n" + runTag("implementer", 3, 1)
	info, ok := ParseRun(body)
	if !ok || info.Failed || !info.Refused || info.CostUSD != 0 || info.Agent != "implementer" {
		t.Errorf("ParseRun = %+v, %t", info, ok)
	}
	c := usage.Counter{Bot: "ai-bot"}
	n := 0
	for _, cm := range []forge.Comment{{ID: 1, Author: "ai-bot", Body: body}, {ID: 2, Author: "ai-bot", Body: body}} {
		n += len(c.Add(3, cm.ID, cm.Author, cm.Body))
	}
	if n != 2 {
		t.Errorf("two budget stops read as %d refusals, want 2", n)
	}
}
