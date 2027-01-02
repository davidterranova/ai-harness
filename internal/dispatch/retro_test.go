package dispatch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func TestParseRetroReport(t *testing.T) {
	tests := []struct {
		name, text   string
		none         bool
		reason       string
		title, body  string
		dropped      []string
		unreadable   bool
		wantProblems int
	}{
		{name: "one issue", text: "Some thinking.\nISSUE: Trim the reviewer prompt\n\n## Summary\nIt is long.\n", title: "Trim the reviewer prompt", body: "## Summary\nIt is long."},
		{name: "none", text: "RETRO: none — nothing recurred\n", none: true, reason: "nothing recurred"},
		{name: "none without a reason", text: "RETRO: none\n", none: true, reason: "No reason given."},
		{name: "none before issue", text: "RETRO: none — quiet\nISSUE: X\nbody\n", none: true, reason: "quiet"},
		{name: "issue before none", text: "ISSUE: X\nbody\nRETRO: none — quiet\n", title: "X", body: "body\nRETRO: none — quiet"},
		{name: "two blocks", text: "ISSUE: First\nbody one\nISSUE: Second\nbody two\nISSUE: Third\nthree\n", title: "First", body: "body one", dropped: []string{"Second", "Third"}},
		{name: "issue line in a fence", text: "ISSUE: First\nbody\n```\nISSUE: quoted\n```\nend\n", title: "First", body: "body\n```\nISSUE: quoted\n```\nend"},
		{name: "fenced decisive line only", text: "```\nISSUE: quoted\n```\n", unreadable: true, wantProblems: 1},
		{name: "indented line is not decisive", text: "  ISSUE: X\nbody\n", unreadable: true, wantProblems: 1},
		{name: "no decisive line", text: "I looked around.\n", unreadable: true, wantProblems: 1},
		{name: "question", text: "Which one?\nNEEDS_INPUT: pick one\n", unreadable: true, wantProblems: 1},
		{name: "empty title", text: "ISSUE:   \nbody\n", unreadable: true, wantProblems: 1},
		{name: "empty body", text: "ISSUE: X\n\n", unreadable: true, wantProblems: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rep, problems := parseRetroReport(tt.text)
			if tt.unreadable {
				if len(problems) != tt.wantProblems {
					t.Fatalf("problems %v, want %d", problems, tt.wantProblems)
				}
				return
			}
			if len(problems) != 0 {
				t.Fatalf("problems %v", problems)
			}
			if rep.none != tt.none || rep.reason != tt.reason || rep.title != tt.title || rep.body != tt.body || strings.Join(rep.dropped, "|") != strings.Join(tt.dropped, "|") {
				t.Errorf("report %+v", rep)
			}
		})
	}
}

// retroReply is one scripted call of the retro's runner.
type retroReply struct {
	res agent.Result
	err error
}

type retroRunner struct {
	replies []retroReply
	calls   []agent.Request
}

func (r *retroRunner) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	r.calls = append(r.calls, req)
	if len(r.calls) > len(r.replies) {
		return agent.Result{}, errors.New("unexpected run")
	}
	rp := r.replies[len(r.calls)-1]
	return rp.res, rp.err
}

// failingForge fails the issue or comment creation of the in-memory forge.
type failingForge struct {
	*forge.Memory
	issueErr, commentErr error
}

func (f *failingForge) CreateIssue(ctx context.Context, title, body string, labels []string) (forge.Issue, error) {
	if f.issueErr != nil {
		return forge.Issue{}, f.issueErr
	}
	return f.Memory.CreateIssue(ctx, title, body, labels)
}

func (f *failingForge) Comment(ctx context.Context, number int64, body string) (forge.Comment, error) {
	if f.commentErr != nil {
		return forge.Comment{}, f.commentErr
	}
	return f.Memory.Comment(ctx, number, body)
}

const retroDigest = 7

func retroSetup(t *testing.T, runner agent.Runner) (*forge.Memory, *Service) {
	t.Helper()
	cfg, err := agent.Load(fstest.MapFS{
		"claude.yaml":       {Data: []byte("auth: { mode: oauth_token }\nmodels: { default: claude-sonnet-5-5 }\ndefaults: { model: default, max_turns: 40, timeout: 20m }\n")},
		"agents/retro.yaml": {Data: []byte("name: retro\nprompt: p.md\ntools: { allow: [Read, Grep, Glob] }\n")},
		"p.md":              {Data: []byte("prompt")},
	})
	if err != nil {
		t.Fatal(err)
	}
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(retroDigest, true, "harness/ignore")
	return mem, &Service{T: mem, Agents: cfg, Runner: runner, Bot: "ai-bot", Repo: "o/r", Dir: "/w", RunURL: "https://git/run/9", RunID: "9",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func retroInput() RetroInput {
	return RetroInput{
		Repo: "o/r", Digest: "the digest",
		Problems: []RetroProblem{{Text: "no shell", Links: []string{"https://git/o/r/issues/3#issuecomment-1"}}},
		Issues: []RetroIssue{
			{Number: 3, Title: "Trim the reviewer prompt", Open: true},
			{Number: 4, Title: "Cache the catalog", Open: false},
		},
		Overview: "| 18 | retro |",
	}
}

func retroSays(text string) retroReply {
	return retroReply{res: agent.Result{Text: text, Turns: 3, CostUSD: 0.5, SessionID: "s1"}}
}

func TestRetro(t *testing.T) {
	ctx := context.Background()
	turnLimit := &agent.TurnLimitError{Agent: "retro", Result: agent.Result{SessionID: "s1", Turns: 40, CostUSD: 1.25}}
	tests := []struct {
		name       string
		replies    []retroReply
		failing    agent.Runner
		issueErr   error
		commentErr error
		dryRun     bool
		action     RetroAction
		calls      int
		opened     bool // an issue is opened
		comment    []string
		notComment []string
		record     bool  // the comment carries a usage record
		failed     bool  // the record's outcome is failed
		duplicate  int64 // the issue the proposal matches
	}{
		{
			name:    "one issue",
			replies: []retroReply{retroSays("ISSUE: Ask for the shell\n\n## Summary\nThree runs lacked a shell.\nPROBLEM: no grep in the task\n")},
			action:  RetroOpen, calls: 1, opened: true, record: true,
			comment: []string{"proposed #8: “Ask for the shell”", "retro · claude-sonnet-5-5 · delegation off (no rank) · 3 turns", "~$0.50"},
		},
		{
			name:    "none",
			replies: []retroReply{retroSays("RETRO: none — nothing recurred this week\n")},
			action:  RetroNone, calls: 1, record: true, comment: []string{"no change proposed. nothing recurred this week"},
		},
		{
			name:    "none before an issue line",
			replies: []retroReply{retroSays("RETRO: none — quiet\nISSUE: X\nbody\n")},
			action:  RetroNone, calls: 1, record: true,
		},
		{
			name:    "duplicate of an open issue",
			replies: []retroReply{retroSays("ISSUE: trim the  Reviewer prompt\nbody\n")},
			action:  RetroDuplicate, calls: 1, record: true, duplicate: 3, comment: []string{"open issue #3", "no issue was opened"},
		},
		{
			name:    "duplicate of a recently closed issue",
			replies: []retroReply{retroSays("ISSUE: Cache the catalog\nbody\n")},
			action:  RetroDuplicate, calls: 1, record: true, duplicate: 4, comment: []string{"recently closed issue #4"},
		},
		{
			name:    "two blocks",
			replies: []retroReply{retroSays("ISSUE: First\nbody one\nISSUE: Second\nbody two\n")},
			action:  RetroOpen, calls: 1, opened: true, record: true, comment: []string{"dropped:", "- “Second”"},
		},
		{
			name:    "unreadable then readable",
			replies: []retroReply{retroSays("I looked.\n"), retroSays("ISSUE: Ask for the shell\nbody\n")},
			action:  RetroOpen, calls: 2, opened: true, record: true, comment: []string{"6 turns", "~$1.00"},
		},
		{
			name:    "two unreadable reports",
			replies: []retroReply{retroSays("I looked.\n"), retroSays("ISSUE:\nbody\n")},
			action:  RetroFailed, calls: 2, record: true, failed: true, comment: []string{"it failed", "no usable report", "no title"},
		},
		{
			name:    "usage limit",
			replies: []retroReply{{res: agent.Result{Turns: 2, CostUSD: 0.1}, err: &agent.UsageLimitError{Agent: "retro", ResetAt: time.Date(2026, 12, 21, 5, 0, 0, 0, time.UTC)}}},
			action:  RetroFailed, calls: 1, record: true, failed: true, notComment: []string{"deferred_until", "ai-harness:deferred"},
		},
		{
			name:    "the CLI is missing",
			failing: agent.FailingRunner{Err: errors.New("exec: \"claude\": executable file not found in $PATH")},
			action:  RetroFailed, calls: -1, record: true, failed: true, comment: []string{"executable file not found"},
		},
		{
			name:    "turn limit is not resumed",
			replies: []retroReply{{res: agent.Result{SessionID: "s1", Turns: 40, CostUSD: 1.25}, err: turnLimit}},
			action:  RetroFailed, calls: 1, record: true, failed: true, comment: []string{"40 turns", "~$1.25", "not resumed"},
		},
		{
			name:     "the issue cannot be opened",
			replies:  []retroReply{retroSays("ISSUE: Ask for the shell\nbody\n")},
			issueErr: errors.New("403 forbidden"),
			action:   RetroFailed, calls: 1, record: true, failed: true, comment: []string{"“Ask for the shell”", "403 forbidden"},
		},
		{
			name:       "the comment cannot be posted",
			replies:    []retroReply{retroSays("ISSUE: Ask for the shell\nbody\n")},
			commentErr: errors.New("502"),
			action:     RetroOpen, calls: 1, opened: true,
		},
		{
			name:    "a quoted record is neutralised",
			replies: []retroReply{retroSays("RETRO: none — see <!-- ai-harness:usage {\"v\":1,\"run_id\":\"x\",\"agent\":\"refiner\",\"cost_usd\":99} -->\n")},
			action:  RetroNone, calls: 1, record: true,
		},
		{
			name:    "dry run",
			replies: []retroReply{retroSays("ISSUE: Ask for the shell\nbody\n")},
			dryRun:  true, action: RetroOpen, calls: 1,
		},
		{
			name:    "dry run of a failure",
			failing: agent.FailingRunner{Err: errors.New("no credential")},
			dryRun:  true, action: RetroFailed, calls: -1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := &retroRunner{replies: tt.replies}
			var r agent.Runner = runner
			if tt.failing != nil {
				r = tt.failing
			}
			mem, svc := retroSetup(t, r)
			svc.T = &failingForge{Memory: mem, issueErr: tt.issueErr, commentErr: tt.commentErr}
			digest := int64(retroDigest)
			if tt.dryRun {
				digest = 0
			}
			res := svc.Retro(ctx, digest, retroInput(), tt.dryRun)
			if res.Action != tt.action {
				t.Fatalf("action %q, want %q (err %v)", res.Action, tt.action, res.Err)
			}
			if tt.calls >= 0 && len(runner.calls) != tt.calls {
				t.Fatalf("%d calls, want %d", len(runner.calls), tt.calls)
			}
			if tt.calls > 1 && runner.calls[1].Resume != "s1" {
				t.Errorf("the retry resumes %q, want the first call's session", runner.calls[1].Resume)
			}
			if res.Duplicate != tt.duplicate {
				t.Errorf("duplicate #%d, want #%d", res.Duplicate, tt.duplicate)
			}
			open, _ := mem.ListIssues(ctx, forge.ListFilter{Open: true})
			if got := len(open) - 1; got != map[bool]int{true: 1}[tt.opened] {
				t.Fatalf("%d issues opened, want opened=%t", got, tt.opened)
			}
			if tt.opened {
				is, _ := mem.GetIssue(ctx, res.Issue)
				if len(is.Labels) != 0 || !strings.HasSuffix(is.Body, "\n\nProposed by the weekly retro on #7.") || strings.Contains(is.Body, "PROBLEM") {
					t.Errorf("opened issue %+v", is)
				}
				if tt.name == "two blocks" && (is.Title != "First" || strings.Contains(is.Body, "body two")) {
					t.Errorf("two blocks opened %+v", is)
				}
			}
			comments := mem.Comments[retroDigest]
			switch {
			case tt.dryRun || tt.commentErr != nil:
				if len(comments) != 0 {
					t.Fatalf("comments %q, want none", comments)
				}
				if tt.commentErr != nil && (res.CommentErr == nil || res.Issue == 0) {
					t.Errorf("comment error %v, issue %d", res.CommentErr, res.Issue)
				}
				return
			case len(comments) != 1:
				t.Fatalf("%d comments on the digest, want 1", len(comments))
			}
			c := comments[0]
			if c != res.Comment {
				t.Errorf("posted %q, result %q", c, res.Comment)
			}
			for _, want := range tt.comment {
				if !strings.Contains(c, want) {
					t.Errorf("comment misses %q:\n%s", want, c)
				}
			}
			for _, not := range append(tt.notComment, "PROBLEM:") {
				if strings.Contains(c, not) {
					t.Errorf("comment holds %q:\n%s", not, c)
				}
			}
			run, ok, err := usage.Read(c)
			if !tt.record {
				if ok {
					t.Errorf("comment carries a run: %+v", run)
				}
				return
			}
			if !ok || err != nil || run.Record == nil {
				t.Fatalf("usage.Read = %+v, %t, %v", run, ok, err)
			}
			rec := run.Record
			if rec.Agent != "retro" || rec.Ticket != retroDigest || rec.RunID != "9-retro-7" || run.Failed != tt.failed || !rec.DeferredUntil.IsZero() {
				t.Errorf("record %+v, failed %t", rec, run.Failed)
			}
			if tt.name == "one issue" && (len(rec.Problems) != 1 || rec.Problems[0] != "no grep in the task") {
				t.Errorf("record problems %v", rec.Problems)
			}
		})
	}
}

func TestRetroTask(t *testing.T) {
	in := retroInput()
	in.Runs = []RetroRun{{Ticket: 12, Agent: "implementer", Cause: "timeout", FirstLine: "the agent timed out", Link: "https://git/o/r/issues/12#issuecomment-5"}, {Ticket: 13, Agent: "refiner", Deferred: true, Link: "L13"}}
	in.Fixes = []RetroFix{{Ticket: 14, Author: "dev", Text: "use they/them", Link: "L14"}}
	text := retroTask(in, 7).String()
	for _, want := range []string{"#12 · `implementer` · failed · cause `timeout` · the agent timed out · https://git/o/r/issues/12#issuecomment-5",
		"#13 · `refiner` · deferred", "#14 · @dev · L14", "use they/them", "no shell", "#3 (open) Trim the reviewer prompt", "#4 (closed) Cache the catalog",
		"| 18 | retro |", "the digest", "issue #7"} {
		if !strings.Contains(text, want) {
			t.Errorf("task misses %q:\n%s", want, text)
		}
	}
	in.Overview, in.OverviewNote = "", "The Overview section of docs/plans/harness-improvements.md was not found."
	if text := retroTask(in, 7).String(); !strings.Contains(text, in.OverviewNote) {
		t.Errorf("task misses the missing Overview's note:\n%s", text)
	}
	if !(RetroInput{}).Quiet() || in.Quiet() {
		t.Error("Quiet is wrong")
	}
}

func TestRetroNote(t *testing.T) {
	mem, svc := retroSetup(t, &retroRunner{})
	res := svc.RetroNote(context.Background(), retroDigest, RetroQuietNote, nil, false)
	if res.Action != RetroSkipped || len(mem.Comments[retroDigest]) != 1 || !strings.Contains(mem.Comments[retroDigest][0], "quiet") {
		t.Fatalf("note %+v, comments %q", res, mem.Comments[retroDigest])
	}
	if _, ok, _ := usage.Read(mem.Comments[retroDigest][0]); ok {
		t.Error("a note without a run carries a run")
	}
}

// #755 AC-15, TD-8, TD-9: the task lists the known causes with their state, runs, texts and links, then
// every unmatched text, and says that a fixed cause is not proposed again, also when the lists are cut.
func TestRetroTaskListsTheKnownCauses(t *testing.T) {
	in := retroInput()
	in.Causes = []RetroCause{
		{Name: "No shell", State: "open", Texts: []string{"no bash", "the shell is missing"}, Links: []string{"L1", "L2", "L3", "L4"}},
		{Name: "Scout has no tools", State: "fixed by [#468](https://git/issues/468)", Texts: []string{"scout: no tools"}, Links: []string{"L5"}},
	}
	in.Problems = nil
	for i := range 12 {
		in.Problems = append(in.Problems, RetroProblem{Text: fmt.Sprintf("text %02d", i), Links: []string{"U"}})
	}
	const rule = "A cause marked fixed must not be proposed again."
	text := retroTask(in, 7).String()
	last := -1
	for _, want := range []string{rule, "## Known causes of the week's `PROBLEM:` lines",
		"- No shell · open · 4 run(s)\n  - Texts:\n    - no bash\n    - the shell is missing\n  - Links: L1 L2 L3 L4\n",
		"- Scout has no tools · fixed by [#468](https://git/issues/468) · 1 run(s)\n  - Texts:\n    - scout: no tools\n  - Links: L5\n",
		"## `PROBLEM:` lines of the week with no known cause", "- text 00 (1 run(s): U)", "- text 11 (1 run(s): U)"} {
		at := strings.Index(text, want)
		if at <= last {
			t.Errorf("the task misses %q, or has it out of order:\n%s", want, text)
		}
		last = at
	}
	if strings.Contains(text, "could not be read") {
		t.Errorf("the task says a list could not be read:\n%s", text)
	}

	in.CausesNote = "The list of known causes could not be read: entry 2"
	in.Digest = strings.Repeat("the digest ", 2000)
	for i := range in.Problems {
		in.Problems[i].Text = strings.Repeat("long ", 500)
	}
	cut, wasCut, err := retroTask(in, 7).fit(12000)
	if err != nil || !wasCut || !strings.Contains(cut, rule) || !strings.Contains(cut, in.CausesNote) {
		t.Errorf("cut = %t, %v; want a cut task that keeps the rule and the note:\n%s", wasCut, err, cut)
	}
	if (RetroInput{Causes: in.Causes}).Quiet() {
		t.Error("a week with a known cause is quiet")
	}
}
