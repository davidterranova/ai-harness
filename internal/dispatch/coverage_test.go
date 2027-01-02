package dispatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// coverageOfRefined is a Coverage section for the ACs of the refined fixture ticket (AC-1, AC-2), for
// the tests of other behaviour whose implementer runs on it.
const coverageOfRefined = "\n\nCoverage:\n- **AC-1** internal/export: TestExport\n- **AC-2** internal/export: TestEmptyBoard"

// acTicket is a refined ticket that defines the given AC IDs.
func acTicket(ids ...string) string {
	var b strings.Builder
	b.WriteString("## Summary\nExport the board.\n\n## Functional requirements\n- **FR-1** The system shall export the board.\n\n## Acceptance criteria\n")
	for _, id := range ids {
		b.WriteString("- **" + id + "** Given a board, when it is exported, then it is a CSV. (FR-1)\n")
	}
	b.WriteString("\n## Out of scope\n- Closed cards.\n")
	return b.String()
}

// coverageReport is an implementer report whose Coverage section has the given lines.
func coverageReport(subject string, lines ...string) string {
	r := "COMMIT: " + subject + "\n\nExports the board.\n\nRan go test ./...: ok."
	if len(lines) > 0 {
		r += "\n\nCoverage:\n" + strings.Join(lines, "\n")
	}
	return r
}

// withOriginal is a body whose original request, collapsed, holds text.
func withOriginal(refined, original string) string {
	return refined + "\n" + originalBegin + "\n" + originalOpen + "\n\n" + original + "\n\n</details>\n" + originalEnd + "\n"
}

func TestAcceptanceIDs(t *testing.T) {
	split := renderSplit([]subticket{{Title: "Export", Body: "## Acceptance criteria\n- **AC-7** a part's criterion"}})
	tests := []struct {
		name string
		body string
		want []string
	}{
		{"a refined ticket, in numeric order", acTicket("AC-10", "AC-2", "AC-1"), []string{"AC-1", "AC-2", "AC-10"}},
		{"other IDs and mentions do not count", "- **FR-1** x\n- **EC-1** y\nSee AC-3 and **AC-4**.\n- **AC-1** z", []string{"AC-1"}},
		{"EC-7: only in the original request", withOriginal("## Done when\n- it exports", "- **AC-1** x"), nil},
		{"EC-7: only in a proposed split", "## Summary\nx\n\n" + split, nil},
		{"EC-7: only in the design", "## Summary\nx\n\n" + renderDesign("## Technical design\n- **AC-3** x"), nil},
		{"the ticket's own, beside the original, split and design", withOriginal(acTicket("AC-1")+"\n"+renderDesign("- **AC-3** x")+"\n\n"+split, "- **AC-2** y"), []string{"AC-1"}},
		{"AC-5, EC-8: a part's description", "Split from #3.\n\n" + acTicket("AC-1", "AC-2"), []string{"AC-1", "AC-2"}},
		{"a Done when section", "## Done when\n- the export works", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := acceptanceIDs(tt.body); !slices.Equal(got, tt.want) {
				t.Errorf("acceptanceIDs = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestUncoveredACs(t *testing.T) {
	acs := []string{"AC-1", "AC-2", "AC-3"}
	tests := []struct {
		name    string
		reports []string
		want    []string
	}{
		{"AC-4: any text counts", []string{"Coverage:\n- **AC-1** nothing\n- **AC-2** nothing\n- **AC-3** nothing"}, nil},
		{"AC-11: several per line, an unknown ID, a repeat", []string{"Coverage:\n- **AC-1**, **AC-2** TestExport\n- **AC-9** x\n- **AC-1** again\n- **AC-3** docs"}, nil},
		{"A-3: anywhere on a list line", []string{"**Coverage**\n* internal/export: TestExport holds AC-1 and AC-3\n1. AC-2 no test: docs"}, nil},
		{"AC-1: one left out", []string{"## Coverage\n- **AC-1** x\n- **AC-3** y"}, []string{"AC-2"}},
		{"AC-10, EC-9: no Coverage section", []string{"COMMIT: x\n\nCovers AC-1, AC-2 and AC-3."}, acs},
		{"a line outside the list does not count", []string{"Coverage:\nAC-1 is covered.\n- **AC-2** x"}, []string{"AC-1", "AC-3"}},
		{"an intro line before the list", []string{"### Coverage\nEach AC and its test:\n\n- **AC-1** x\n- **AC-2** y\n- **AC-3** z"}, nil},
		{"outside the section does not count", []string{"- **AC-1** x\n\nCoverage:\n- **AC-2** y\n- **AC-3** z"}, []string{"AC-1"}},
		{"the section ends at the next paragraph", []string{"Coverage:\n- **AC-1** x\n  continued, AC-2\n\nDecisions taken:\n- **D-1** about AC-3"}, []string{"AC-2", "AC-3"}},
		{"AC-1 does not cover AC-10", []string{"Coverage:\n- **AC-10** x"}, acs},
		{"a fix report adds its lines", []string{"Coverage:\n- **AC-1** x", "Coverage:\n- **AC-2** x\n- **AC-3** y"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := uncoveredACs(acs, tt.reports...); !slices.Equal(got, tt.want) {
				t.Errorf("uncoveredACs = %v, want %v", got, tt.want)
			}
		})
	}
	if got := uncoveredACs(nil, "no section"); got != nil {
		t.Errorf("no AC: %v", got)
	}
}

// checksFailingAt is a check runner that fails only on its n-th run and the one after, which confirms the
// failure (#845).
func checksFailingAt(n int) CheckRunner {
	calls := 0
	return func(context.Context, string, string) (string, error) {
		calls++
		if calls == n || calls == n+1 {
			return "--- FAIL: TestExport", errors.New("exit status 1")
		}
		return "ok", nil
	}
}

// The Coverage check of an implementer's state run (#481).
func TestTheCoverageCheckOfAnImplementerRun(t *testing.T) {
	gap2 := "Coverage: the report gives no line for AC-2."
	covered := coverageReport("feat: export (#4)", "- **AC-1** internal/export: TestExport", "- **AC-2** internal/export: TestEmpty", "- **AC-3** no test: docs")
	partial := coverageReport("feat: export (#4)", "- **AC-1** internal/export: TestExport", "- **AC-3** no test: docs")
	partialReply := coverageReport("feat: export (#4)", "- **AC-1** internal/export: TestExport", "- **AC-3** no test: a manual step")
	none := coverageReport("feat: export (#4)")
	tests := []struct {
		name    string
		body    string
		parent  string // the body of #3, the parent of a part
		steps   []runStep
		work    *fakeWork
		checks  CheckRunner
		pr      bool     // a later round: the ticket has a pull request
		resumes []string // the Resume of each call
		tasks   []string // a prefix of each follow-up's task, from the second call
		posted  []string // in the comment on the ticket
		absent  []string // not in the comment on the ticket
		commit  []string // in the commit message
		failed  bool     // the ticket gets ai/failed
		log     []string
		records []string // the resume reason of each usage record
	}{
		{
			name:    "AC-1 to AC-3, AC-14: one request names AC-2; its reply still leaves it out",
			body:    acTicket("AC-1", "AC-2", "AC-3"),
			steps:   []runStep{finished(partial, sess1, 5, 1), finished(partialReply, sess1, 2, 1)},
			resumes: []string{"", sess1},
			tasks:   []string{"Your report has no line in its `Coverage` section for AC-2. "},
			posted:  []string{"✅", "**AC-3** no test: a manual step", gap2},
			absent:  []string{"**AC-3** no test: docs"},
			commit:  []string{"**AC-3** no test: a manual step", gap2},
			log: []string{
				`msg="coverage request: the report leaves acceptance criteria without a line" issue=4 agent=implementer missing=AC-2`,
				`msg="report posted with a coverage gap" issue=4 agent=implementer missing=AC-2`,
				`msg="agent session resumed" issue=4 agent=implementer session=` + sess1 + ` reason=check_retry`,
			},
			records: []string{"", "check_retry"},
		},
		{
			name:    "AC-4: every AC has a line",
			body:    acTicket("AC-1", "AC-2", "AC-3"),
			steps:   []runStep{finished(coverageReport("feat: export (#4)", "- **AC-1** nothing", "- **AC-2** nothing", "- **AC-3** nothing"), sess1, 5, 1)},
			resumes: []string{""},
			posted:  []string{"- **AC-1** nothing"},
			absent:  []string{"Coverage: the report gives"},
			records: []string{""},
		},
		{
			name:    "AC-5, EC-8: a part is checked against its own ACs",
			body:    "Split from #3.\n\n" + acTicket("AC-1", "AC-2"),
			parent:  acTicket("AC-1", "AC-2", "AC-3", "AC-4", "AC-5"),
			steps:   []runStep{finished(coverageReport("feat: export (#4)", "- **AC-1** x", "- **AC-2** y"), sess1, 5, 1)},
			resumes: []string{""},
			absent:  []string{"Coverage: the report gives"},
		},
		{
			name:    "AC-6: ACs only in the original request",
			body:    withOriginal("## Done when\n- it exports", acTicket("AC-1")),
			steps:   []runStep{finished(none, sess1, 5, 1)},
			resumes: []string{""},
			absent:  []string{"Coverage"},
		},
		{
			name:    "AC-6: ACs only in a proposed split",
			body:    "## Summary\nx\n\n" + renderSplit([]subticket{{Title: "A", Body: acTicket("AC-1")}}),
			steps:   []runStep{finished(none, sess1, 5, 1)},
			resumes: []string{""},
			absent:  []string{"Coverage"},
		},
		{
			name:    "AC-6, FR-10: a Done when section",
			body:    "## Done when\n- the export works",
			steps:   []runStep{finished(none, sess1, 5, 1)},
			resumes: []string{""},
			absent:  []string{"Coverage"},
		},
		{
			name:    "AC-7, FR-7: after a check fix, the request is still sent, and the note on the fix stays",
			body:    acTicket("AC-1", "AC-2", "AC-3"),
			steps:   []runStep{finished(partial, sess1, 5, 1), finished(coverageReport("fix: x (#4)", "- **AC-1** x"), sess1, 2, 1), finished(covered, sess1, 2, 1)},
			checks:  checksFailing(1),
			resumes: []string{"", sess1, sess1},
			tasks:   []string{"The project check `go test ./...` failed", "Your report has no line in its `Coverage` section for AC-2. "},
			posted:  []string{"- **AC-2** internal/export: TestEmpty", "The check `go test ./...` failed on this change and required a fix: Exports the board."},
			absent:  []string{"Coverage: the report gives"},
			records: []string{"", "check_retry", "check_retry"},
		},
		{
			name:    "AC-8, EC-4: the reply to the request breaks a check, which gets its fix",
			body:    acTicket("AC-1", "AC-2", "AC-3"),
			steps:   []runStep{finished(partial, sess1, 5, 1), finished(covered, sess1, 2, 1), finished(covered, sess1, 2, 1)},
			checks:  checksFailingAt(2),
			resumes: []string{"", sess1, sess1},
			tasks:   []string{"Your report has no line in its `Coverage` section for AC-2. ", "The project check `go test ./...` failed on your change:\n\n```\n--- FAIL: TestExport"},
			absent:  []string{"Coverage: the report gives"},
		},
		{
			name:    "AC-9, EC-3: the reply to the request has no COMMIT: line",
			body:    acTicket("AC-1", "AC-2", "AC-3"),
			steps:   []runStep{finished(partial, sess1, 5, 1), finished("I added the line.", sess1, 2, 1)},
			resumes: []string{"", sess1},
			posted:  []string{"**AC-3** no test: docs", gap2},
			absent:  []string{"I added the line."},
			commit:  []string{"feat: export (#4)", gap2},
		},
		{
			name:    "EC-3 is only for the reply to the request: a later fix with no COMMIT: line is a missing report",
			body:    acTicket("AC-1", "AC-2", "AC-3"),
			steps:   []runStep{finished(partial, sess1, 5, 1), finished(covered, sess1, 2, 1), finished("I fixed the test.", sess1, 2, 1)},
			checks:  checksFailingAt(2),
			resumes: []string{"", sess1, sess1},
			tasks:   []string{"Your report has no line in its `Coverage` section for AC-2. ", "The project check `go test ./...` failed on your change"},
			posted:  []string{"the agent gave no report (a `COMMIT:` line)"},
			absent:  []string{"**AC-3** no test: docs", "Coverage: the report gives"},
			failed:  true,
		},
		{
			name:    "AC-10, EC-9: no Coverage section names every AC",
			body:    acTicket("AC-1", "AC-2", "AC-3"),
			steps:   []runStep{finished(none, sess1, 5, 1), finished(covered, sess1, 2, 1)},
			resumes: []string{"", sess1},
			tasks:   []string{"Your report has no line in its `Coverage` section for AC-1, AC-2, AC-3. "},
			posted:  []string{"- **AC-2** internal/export: TestEmpty"},
			absent:  []string{"Coverage: the report gives"},
		},
		{
			name:    "AC-11: several IDs per line, an unknown ID and a repeat",
			body:    acTicket("AC-1", "AC-2"),
			steps:   []runStep{finished(coverageReport("feat: export (#4)", "- **AC-1**, **AC-2** TestExport", "- **AC-9** x", "- **AC-1** again"), sess1, 5, 1)},
			resumes: []string{""},
		},
		{
			name:    "AC-12, FR-9: a later round is checked, and its gap goes into its commit and report",
			body:    acTicket("AC-1", "AC-2", "AC-3"),
			work:    &fakeWork{resumed: true, changed: [][]string{{"x.go"}}},
			pr:      true,
			steps:   []runStep{finished(coverageReport("fix: address the review (#4)", "- **AC-1** x"), sess1, 5, 1), finished(partial, sess1, 2, 1)},
			resumes: []string{"", sess1},
			tasks:   []string{"Your report has no line in its `Coverage` section for AC-2, AC-3. "},
			posted:  []string{gap2},
			commit:  []string{gap2},
		},
		{
			name:    "AC-13, EC-1: a question",
			body:    acTicket("AC-1", "AC-2"),
			steps:   []runStep{finished("I need a decision.\n\nNEEDS_INPUT: CSV or JSON?", sess1, 5, 1)},
			resumes: []string{""},
			posted:  []string{"CSV or JSON?"},
			absent:  []string{"Coverage"},
		},
		{
			name:    "AC-13, EC-2: a later round that changes no file",
			body:    acTicket("AC-1", "AC-2"),
			work:    &fakeWork{resumed: true, changed: [][]string{{}}},
			pr:      true,
			steps:   []runStep{finished("COMMIT: docs: describe (#4)\n\nRewrote the description.\n\nPR_DESCRIPTION:\nThe export.", sess1, 5, 1)},
			resumes: []string{""},
			absent:  []string{"Coverage"},
		},
		{
			name:    "AC-15, EC-5: no session to resume",
			body:    acTicket("AC-1", "AC-2", "AC-3"),
			steps:   []runStep{finished(partial, "", 5, 1), finished(covered, "", 2, 1)},
			resumes: []string{"", ""},
			tasks:   []string{"Your report has no line in its `Coverage` section for AC-2. "},
			log:     []string{`msg="agent session not resumed" issue=4 agent=implementer reason="the stream gave no session id"`},
		},
		{
			name: "AC-21, NFR-4: a ticket in French gets the gap line in English",
			body: "## Résumé\nExporter le tableau.\n\n## Critères d'acceptation\n- **AC-1** Étant donné un tableau, quand on l'exporte, alors c'est un CSV.\n- **AC-2** Étant donné un tableau vide, alors l'en-tête seul.\n",
			steps: []runStep{
				finished("COMMIT: feat: export (#4)\n\nExporte le tableau.\n\nCoverage:\n- **AC-1** internal/export : TestExport", sess1, 5, 1),
				finished("COMMIT: feat: export (#4)\n\nExporte le tableau.\n\nCoverage:\n- **AC-1** internal/export : TestExport", sess1, 2, 1),
			},
			resumes: []string{"", sess1},
			posted:  []string{"Exporte le tableau.", gap2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &stepRunner{steps: tt.steps}
			work := tt.work
			if work == nil {
				work = &fakeWork{changed: [][]string{{"x.go"}}}
			}
			mem, svc := workSetup(t, runner, work, tt.checks)
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			if err := mem.EditIssueBody(ctx, 4, tt.body); err != nil {
				t.Fatal(err)
			}
			if tt.parent != "" {
				mem.AddIssue(3, true)
				if err := mem.EditIssueBody(ctx, 3, tt.parent); err != nil {
					t.Fatal(err)
				}
			}
			if tt.pr {
				if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: BranchName(4, "issue 4"), Base: "main", Title: "feat: export", Body: "Closes #4\n\nfirst run"}); err != nil {
					t.Fatal(err)
				}
			}
			if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
				t.Fatalf("RunState = %t, %v", ran, err)
			}
			if len(runner.reqs) != len(tt.resumes) {
				t.Fatalf("%d calls, want %d", len(runner.reqs), len(tt.resumes))
			}
			for i, req := range runner.reqs {
				if req.Resume != tt.resumes[i] {
					t.Errorf("call %d resumes %q, want %q", i+1, req.Resume, tt.resumes[i])
				}
			}
			for i, want := range tt.tasks {
				if task := runner.reqs[i+1].Task; !strings.HasPrefix(task, want) || strings.Contains(task, "Implement issue") {
					t.Errorf("call %d's task, want it to start with %q:\n%s", i+2, want, task)
				}
			}
			report := lastComment(mem, 4)
			for _, want := range tt.posted {
				if !strings.Contains(report, want) {
					t.Errorf("the report misses %q:\n%s", want, report)
				}
			}
			for _, not := range tt.absent {
				if strings.Contains(report, not) {
					t.Errorf("the report holds %q:\n%s", not, report)
				}
			}
			for _, want := range tt.commit {
				if len(work.commits) != 1 || !strings.Contains(work.commits[0], want) {
					t.Errorf("the commit misses %q: %q", want, work.commits)
				}
			}
			if !tt.pr && len(tt.commit) > 0 && (len(mem.Pulls) != 1 || !strings.Contains(mem.Pulls[0].Body, tt.commit[len(tt.commit)-1])) {
				t.Errorf("the pull request's description misses %q: %+v", tt.commit[len(tt.commit)-1], mem.Pulls)
			}
			if is, _ := mem.GetIssue(ctx, 4); is.HasLabel("ai/failed") != tt.failed {
				t.Errorf("labels %v, want ai/failed %t", is.Labels, tt.failed)
			}
			for _, want := range tt.log {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("the log misses %s:\n%s", want, logs.String())
				}
			}
			if tt.records != nil {
				recs := usageRecordsOf(t, report)
				if len(recs) != len(tt.records) {
					t.Fatalf("%d records, want %d:\n%s", len(recs), len(tt.records), report)
				}
				for i, rec := range recs {
					if rec.Resume != tt.records[i] {
						t.Errorf("record %d resume %q, want %q", i, rec.Resume, tt.records[i])
					}
				}
			}
		})
	}
}

// EC-4: a check that fails on the reply to the Coverage request after the last check attempt fails
// the run as a check failure does today.
func TestACoverageReplyThatBreaksACheckAfterTheLastAttemptFails(t *testing.T) {
	ctx := context.Background()
	partial := coverageReport("feat: export (#4)", "- **AC-1** x")
	runner := &stepRunner{steps: []runStep{finished(partial, sess1, 5, 1), finished(partial, sess1, 2, 1), finished(partial, sess1, 2, 1)}}
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	// Attempt 1 fails a check, attempt 2 passes with a gap, the Coverage reply fails again: no attempt left.
	// A failing check runs twice.
	n := 0
	checks := func(context.Context, string, string) (string, error) {
		n++
		if n != 3 {
			return "--- FAIL: TestExport", errors.New("exit status 1")
		}
		return "ok", nil
	}
	mem, svc := workSetup(t, runner, work, checks)
	if err := mem.EditIssueBody(ctx, 4, acTicket("AC-1", "AC-2")); err != nil {
		t.Fatal(err)
	}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.reqs) != 3 || !strings.HasPrefix(runner.reqs[2].Task, "Your report has no line in its `Coverage` section for AC-2.") {
		t.Fatalf("%d calls, want the third to be the Coverage request", len(runner.reqs))
	}
	if len(work.commits) != 0 {
		t.Errorf("commits %q, want none", work.commits)
	}
	if is, _ := mem.GetIssue(ctx, 4); !is.HasLabel("ai/failed") {
		t.Errorf("labels %v, want ai/failed", is.Labels)
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "still fails after 2 attempts") {
		t.Errorf("report:\n%s", c)
	}
}

// AC-22, EC-10: `/ai stop` during the Coverage request stops the run as for any resumed call.
func TestAPauseDuringTheCoverageRequestStopsTheRun(t *testing.T) {
	ctx := context.Background()
	runner := &stepRunner{}
	work := &fakeWork{changed: [][]string{{"x.go"}}}
	mem, svc := workSetup(t, runner, work, nil)
	if err := mem.EditIssueBody(ctx, 4, acTicket("AC-1", "AC-2")); err != nil {
		t.Fatal(err)
	}
	second := finished(coverageReport("feat: export (#4)", "- **AC-1** x", "- **AC-2** y"), sess1, 2, 1)
	second.do = func() {
		if err := mem.AddIssueLabels(ctx, 4, []string{labelPaused}); err != nil {
			t.Fatal(err)
		}
	}
	runner.steps = []runStep{finished(coverageReport("feat: export (#4)", "- **AC-1** x"), sess1, 5, 1), second}
	if ran, err := svc.RunState(ctx, 4); err != nil || !ran {
		t.Fatalf("RunState = %t, %v", ran, err)
	}
	if len(runner.reqs) != 2 || len(work.commits) != 0 {
		t.Fatalf("%d calls, commits %q; want 2 calls and no commit", len(runner.reqs), work.commits)
	}
	if c := lastComment(mem, 4); !strings.Contains(c, "was stopped (`ai/paused`)") {
		t.Errorf("report:\n%s", c)
	}
}

// AC-16, NFR-3: `/ai resolve-conflicts` (no `COMMIT:` report) gets no Coverage check.
func TestResolveConflictsGetsNoCoverageCheck(t *testing.T) {
	ctx := context.Background()
	runner := &stepRunner{steps: []runStep{finished(resolution, sess1, 5, 1)}}
	mem, svc := workSetup(t, runner, &fakeWork{changed: [][]string{{"a.go"}}}, nil)
	if err := mem.EditIssueBody(ctx, 4, acTicket("AC-1", "AC-2")); err != nil {
		t.Fatal(err)
	}
	is, _ := mem.GetIssue(ctx, 4)
	a, err := svc.Agents.Agent("implementer")
	if err != nil {
		t.Fatal(err)
	}
	r := &stateRun{s: svc, is: is, agent: a}
	out, err := r.resolveAndCheck(ctx, fixedTask("task", "Merge."), gitops.MergeResult{Conflicts: []string{"a.go"}}, false)
	if err != nil || out.text != resolution || len(out.gap) != 0 || len(runner.reqs) != 1 {
		t.Fatalf("resolveAndCheck = %+v, %v; %d calls", out, err, len(runner.reqs))
	}
}
