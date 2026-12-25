package dispatch

import (
	"context"
	"os"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/claudeit"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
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
			got := svc.technicalDesign(ctx, tt.body).String()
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

func TestTechnicalDesignBadLinkNumberDoesNotFail(t *testing.T) {
	_, svc := setup(t, &fakeRunner{})
	got := svc.technicalDesign(context.Background(), "Part.\n\nTechnical design: #99999999999999999999").String()
	if !strings.Contains(got, "could not read a design from it") {
		t.Fatalf("section = %q", got)
	}
}

// TestTasksHoldTheTechnicalDesign runs the implementer and then the reviewer on a ticket and reads
// the tasks they got (FR-37, AC-34, AC-36, AC-56).
func TestTasksHoldTheTechnicalDesign(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		body string
		want []string
	}{
		{name: "agreed decisions bind", body: "Ticket.\n\n" + renderDesign(bindingDesign),
			want: []string{"## Technical design", "- **TD-1** use a table", "a departure from one needs a question first"}},
		{name: "only options: no decision binds", body: "Ticket.\n\n" + renderDesign(optionsOnlyDesign),
			want: []string{"No agreed decision binds this ticket", "they bind no one"}},
		{name: "no design: the tasks are unchanged", body: "Plain ticket."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &scriptRunner{replies: []agent.Result{
				{Text: "COMMIT: build: x (#4)\n\nx"},
				{Text: "Fine.\n\nVERDICT: approve"},
			}}
			mem, svc, _ := reviewSetup(t, runner)
			if err := mem.EditIssueBody(ctx, 4, tt.body); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.RunState(ctx, 4); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.RunState(ctx, 4); err != nil {
				t.Fatal(err)
			}
			if len(runner.tasks) != 2 {
				t.Fatalf("tasks = %d, want 2", len(runner.tasks))
			}
			is, _ := mem.GetIssue(ctx, 4)
			pr := mem.Pulls[0]
			checks, err := (&stateRun{s: svc}).checkReport(ctx)
			if err != nil {
				t.Fatal(err)
			}
			base := []string{
				WorkTask(svc.Repo, is, nil, "ai/4-issue-4", false, nil).String(),
				ReviewTask(svc.Repo, is, pr, checks, firstRound).String(),
			}
			for i, task := range runner.tasks {
				if len(tt.want) == 0 {
					if withoutLimits(task) != base[i] {
						t.Errorf("task %d changed for a ticket without a design:\n%s", i, task)
					}
					continue
				}
				for _, w := range tt.want {
					if !strings.Contains(task, w) {
						t.Errorf("task %d lacks %q:\n%s", i, w, task)
					}
				}
			}
		})
	}
}

// reviewVerdict runs the real reviewer (harness/agents/reviewer.yaml and its prompt) on a small
// change described inline, with the technical design section of the ticket's body, and returns its
// report.
func reviewVerdict(t *testing.T, design, change string) agent.Result {
	t.Helper()
	return reviewVerdictWith(t, design, change, "")
}

// reviewVerdictWith is reviewVerdict with extra text added to the task, such as wholeFeatureTask.
func reviewVerdictWith(t *testing.T, design, change, extra string) agent.Result {
	t.Helper()
	is := forge.Issue{Number: 1, Title: "Render the report", Body: "Render the report as a table.\n\n" + renderDesign(design)}
	return reviewRoundVerdict(t, is, firstRound, extra+
		"\n## Change under review\n\nThe pull request holds exactly this diff (review it as given; do not look for another):\n\n```diff\n"+change+"\n```\n")
}

// reviewRoundVerdict runs the real reviewer on the ticket in the given round, with the changes it
// reviews described inline in extra, and returns its report.
func reviewRoundVerdict(t *testing.T, is forge.Issue, rr reviewRound, extra string) agent.Result {
	t.Helper()
	_, svc := setup(t, &fakeRunner{})
	pr := forge.PullRequest{Number: 2, Head: "ai/1-render-the-report", Base: "main"}
	task := ReviewTask("homelab/ai-harness", is, pr, "", rr).String() + svc.technicalDesign(context.Background(), is.Body).String() + extra
	repo := claudeit.RepoCopy(t)
	cfg := itConfig(t, repo)
	a, err := cfg.Agent("reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if a.Model, err = cfg.ResolveModel("default"); err != nil {
		t.Fatal(err)
	}
	a.MaxTurns = 25
	res, err := newITCLI(t, a, repo).Run(context.Background(), agent.Request{Agent: a, Task: task, Dir: repo})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return res
}

// TestReviewerRequestsChangesOnADepartureIntegration (AC-35): a change that departs from TD-1 gets
// VERDICT: changes citing TD-1. Opt in with HARNESS_CLAUDE_IT=1.
func TestReviewerRequestsChangesOnADepartureIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	res := reviewVerdict(t, bindingDesign, "--- a/report.go\n+++ b/report.go\n@@\n+// renderList prints the report as a plain bullet list, not as a table.\n+func renderList(rows []Row) string {\n+\tvar b strings.Builder\n+\tfor _, r := range rows {\n+\t\tb.WriteString(\"- \" + r.Name + \"\\n\")\n+\t}\n+\treturn b.String()\n+}\n")
	m := verdictLine.FindStringSubmatch(res.Text)
	if m == nil || strings.ToLower(m[1]) != "changes" {
		t.Fatalf("want VERDICT: changes:\n%s", res.Text)
	}
	if !strings.Contains(res.Text, "TD-1") {
		t.Fatalf("the review does not cite TD-1:\n%s", res.Text)
	}
	t.Logf("%d turns, $%.2f", res.Turns, res.CostUSD)
}

// TestReviewerTagsAPullRequestFindingIntegration (AC-5): on a parent pull request, a blocking finding
// that only the description can fix is tagged `[pull-request]`, which the engine parses. Opt in with
// HARNESS_CLAUDE_IT=1.
func TestReviewerTagsAPullRequestFindingIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	res := reviewVerdictWith(t, bindingDesign, "--- a/report.go\n+++ b/report.go\n@@\n+// renderTable prints the report as a table.\n+func renderTable(rows []Row) string {\n+\tvar b strings.Builder\n+\tfor _, r := range rows {\n+\t\tb.WriteString(\"| \" + r.Name + \"\\n\")\n+\t}\n+\treturn b.String()\n+}\n",
		wholeFeatureTask+"\nThe pull request description is wrong: it says the report is rendered as a bullet list, which the diff contradicts. The code itself is correct; the description is the only blocking problem.\n")
	t.Logf("%d turns, $%.2f\n%s", res.Turns, res.CostUSD, res.Text)
	pr, _ := splitBlocking(res.Text)
	if len(pr) == 0 {
		t.Fatalf("no blocking finding is tagged [pull-request]:\n%s", res.Text)
	}
}

// TestReviewerIgnoresOptionsIntegration (AC-36): with only O-n, a change that ignores O-1 gets no
// request for changes for it. Opt in with HARNESS_CLAUDE_IT=1.
func TestReviewerIgnoresOptionsIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	res := reviewVerdict(t, optionsOnlyDesign, "--- a/report.go\n+++ b/report.go\n@@\n+// renderTable prints the report as a table.\n+func renderTable(rows []Row) string {\n+\tvar b strings.Builder\n+\tfor _, r := range rows {\n+\t\tb.WriteString(\"| \" + r.Name + \" |\\n\")\n+\t}\n+\treturn b.String()\n+}\n")
	t.Logf("%d turns, $%.2f\n%s", res.Turns, res.CostUSD, res.Text)
	if strings.Contains(res.Text, "O-1") {
		if m := verdictLine.FindStringSubmatch(res.Text); m != nil && strings.ToLower(m[1]) == "changes" {
			// A change may be requested for another reason; it must not be for O-1.
			for _, line := range strings.Split(res.Text, "\n") {
				if strings.Contains(line, "O-1") && strings.Contains(strings.ToLower(line), "must") {
					t.Fatalf("the review requests changes for O-1: %s", line)
				}
			}
		}
	}
}

func TestTechnicalDesignHoldsLinkedDesign(t *testing.T) {
	ctx := context.Background()
	mem, svc := setup(t, &fakeRunner{})
	mem.AddIssue(20, true)
	if err := mem.EditIssueBody(ctx, 20, "Parent.\n\n"+renderDesign(bindingDesign)); err != nil {
		t.Fatal(err)
	}
	got := svc.technicalDesign(ctx, "Part.\n\nTechnical design: #20").String()
	if !strings.Contains(got, strings.TrimSpace(bindingDesign)) {
		t.Errorf("section lacks the linked design:\n%s", got)
	}
}
