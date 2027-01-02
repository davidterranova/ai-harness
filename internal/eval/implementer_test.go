package eval

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// implemented is an origin whose pull request #900 started from m0, changed a.txt and b.txt, and merged
// main (which gained other.txt) in between; it was squash-merged and its branch deleted. The
// implementer's run started at t0+2h, when main was at m0.
type implemented struct {
	origin string
	m0     string
}

func newImplemented(t *testing.T) implemented {
	t.Helper()
	root := t.TempDir()
	o := implemented{origin: filepath.Join(root, "origin.git")}
	seed := filepath.Join(root, "seed")
	git(t, root, t0, "init", "--quiet", "--bare", "--initial-branch=main", o.origin)
	git(t, root, t0, "clone", "--quiet", o.origin, seed)
	o.m0 = commit(t, seed, "README.md", "hello\n", t0)
	git(t, seed, t0, "push", "--quiet", "origin", "HEAD:main")
	git(t, seed, t0, "checkout", "--quiet", "-b", "pr")
	commit(t, seed, "a.txt", "a\n", t0.Add(3*time.Hour))
	git(t, seed, t0, "checkout", "--quiet", "main")
	commit(t, seed, "other.txt", "other\n", t0.Add(3*time.Hour))
	git(t, seed, t0, "push", "--quiet", "origin", "HEAD:main")
	git(t, seed, t0, "checkout", "--quiet", "pr")
	git(t, seed, t0.Add(4*time.Hour), "merge", "--quiet", "--no-edit", "main")
	commit(t, seed, "b.txt", "b\n", t0.Add(5*time.Hour))
	git(t, seed, t0, "push", "--quiet", "origin", "HEAD:refs/pull/900/head")
	git(t, seed, t0, "checkout", "--quiet", "main")
	commit(t, seed, "a.txt", "a\n", t0.Add(6*time.Hour))
	git(t, seed, t0, "push", "--quiet", "origin", "HEAD:main")
	return o
}

// implementedTicket is a memory forge with closed ticket #1, whose first implementer run was resumed
// once ($1 and $0.5, 40 and 20 turns, ending at t0+2h30) and whose pull request #900 was merged.
func implementedTicket(t *testing.T, body string) (*forge.Memory, Set) {
	t.Helper()
	ctx := context.Background()
	mem := forge.NewMemory(nil)
	mem.Bot = "ai-bot"
	if _, err := mem.CreateIssue(ctx, "export the board", body, nil); err != nil {
		t.Fatal(err)
	}
	end := t0.Add(150 * time.Minute)
	report := "COMMIT: feat: export the board (#1)\n\n" +
		usage.Format(usage.Record{Version: 1, RunID: "9-c1", Agent: "implementer", Model: "claude-orig", Effort: "high", Turns: 40, DurationS: 1800, Usage: usage.Usage{CostUSD: 1}, Outcome: usage.OK, End: end}) + "\n" +
		usage.Format(usage.Record{Version: 1, RunID: "9-c1-r1", Agent: "implementer", Model: "claude-orig", Turns: 20, Usage: usage.Usage{CostUSD: 0.5}, Outcome: usage.OK, End: end, Resume: "turn_limit"}) +
		"\n\n<!-- ai-harness:run agent=implementer entry=3 round=1 -->"
	mem.AddComment(1, "ai-bot", report)
	mem.SetCreated(1, 0, t0.Add(2*time.Hour))
	if err := mem.CloseIssue(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/1-export-the-board", Base: "main", Title: "feat: export the board", Body: "Closes #1"}); err != nil {
		t.Fatal(err)
	}
	for i := range mem.Pulls {
		mem.Pulls[i].Open, mem.Pulls[i].Merged = false, true
	}
	return mem, Set{Version: 1, Tickets: []Ticket{{ID: 1, Runs: []Run{{Agent: AgentImplementer, Round: 1}}}}}
}

// checkLog records the checks the eval runs: where, and with which environment.
type checkLog struct {
	dirs []string
	env  []string
	fail string
}

func (c *checkLog) run(_ context.Context, dir, command string) (string, error) {
	c.dirs = append(c.dirs, dir)
	c.env = os.Environ()
	if command == c.fail {
		return "1 test failed", errors.New("exit status 1")
	}
	return "ok", nil
}

// implementerOptions are the options of an eval of the implementer with the real checkout and scorer,
// and a replay that gives the task the ticket's number.
func implementerOptions(t *testing.T, mem *forge.Memory, set Set, origin string, r agent.Runner, checks *checkLog) Options {
	t.Helper()
	return Options{
		Forge: mem, Runner: r, Scorer: Implementer{}, Set: set,
		Service: &dispatch.Service{Bot: "ai-bot", States: &dispatch.StateRunner{
			Project: project.Config{Checks: []string{"make lint", "make test"}}, Checks: checks.run}},
		Checkout: CheckoutSpec{URL: origin},
		Replay: func(_ context.Context, svc *dispatch.Service, spec dispatch.ReplaySpec) (dispatch.Replay, error) {
			return dispatch.Replay{Request: agent.Request{Agent: agent.Agent{Name: "implementer", Model: "claude-a"}, Dir: svc.Dir, Task: fmt.Sprint(spec.Ticket)}}, nil
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// editRunner checks the candidate's checkout out and writes its files there.
type editRunner struct {
	t      *testing.T
	files  []string
	head   string
	calls  int
	result agent.Result
}

func (r *editRunner) Run(ctx context.Context, req agent.Request) (agent.Result, error) {
	r.calls++
	head, err := (gitops.Repo{Dir: req.Dir}).HeadCommit(ctx)
	if err != nil {
		r.t.Error(err)
	}
	r.head = head
	for _, f := range r.files {
		if err := os.WriteFile(filepath.Join(req.Dir, f), []byte("candidate\n"), 0o644); err != nil {
			r.t.Error(err)
		}
	}
	return r.result, nil
}

// AC-1: a closed ticket whose run was resumed once and whose merged pull request touched two files;
// the candidate edits one of them, from the branch's start commit.
func TestEvaluateImplementer(t *testing.T) {
	origin := newImplemented(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	mem, set := implementedTicket(t, designBody)
	checks := &checkLog{fail: "make test"}
	r := &editRunner{t: t, files: []string{"a.txt"}, result: agent.Result{CostUSD: 0.8, Turns: 30}}
	rep, err := Evaluate(context.Background(), implementerOptions(t, mem, set, origin.origin, r, checks))
	if err != nil {
		t.Fatal(err)
	}
	if r.calls != 1 || len(rep.Runs) != 1 {
		t.Fatalf("calls %d, runs %+v", r.calls, rep.Runs)
	}
	if r.head != origin.m0 {
		t.Errorf("the candidate started from %s, want the branch's start %s", r.head, origin.m0)
	}
	l := rep.Runs[0]
	if l.Outcome != OutcomeOK || l.Original.CostUSD != 1.5 || l.Original.Turns != 60 || l.Original.Resumed != 1 || l.Original.Model != "claude-orig" {
		t.Errorf("line = %+v", l)
	}
	if l.Score == nil || *l.Score.Files != (FileOverlap{Shared: 1, Merged: 2, Candidate: 1}) || l.Score.Num != 1 || l.Score.Den != 2 {
		t.Fatalf("score = %+v", l.Score)
	}
	if c := *l.Score.Checks; !c.Ran || c.Passed || c.Failed != "make test" {
		t.Errorf("checks = %+v", c)
	}
	if len(checks.dirs) != 3 || filepath.Dir(checks.dirs[0]) != tmp { // the failing check runs twice (#845)
		t.Errorf("checks ran in %v, want the scratch checkout under %s", checks.dirs, tmp)
	}
	md := rep.Markdown()
	for _, w := range []string{
		"# Eval of the implementer",
		"| #1 | 1 | yes | claude-orig | high | $1.50 | 60 |",
		"files: 1 of 2 merged, 1 of 1 changed; checks: fail: make test",
		"resumed ×1",
		"| Files recall | Files precision | Checks passed |",
		"| All | 1 | $1.50 | 60 | $1.50 | $0.80 | 30 | 1/2 | 1/1 | 0 of 1 |",
		"| Designed | 1 | $1.50 | 60 | $1.50 | $0.80 | 30 | 1/2 | 1/1 | 0 of 1 |",
		"| Undesigned | 0 | $0.00 | 0 | $0.00 | $0.00 | 0 | n/a | n/a | 0 of 0 |",
	} {
		if !strings.Contains(md, w) {
			t.Errorf("markdown misses %q:\n%s", w, md)
		}
	}
	if strings.Contains(md, "fresh checks report") {
		t.Errorf("the implementer's report has the reviewer's checks note:\n%s", md)
	}
	var js strings.Builder
	if err := rep.Write(&js, FormatJSON); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`"files": {`, `"shared": 1`, `"merged": 2`, `"candidate": 1`, `"failed": "make test"`, `"precision_den": 1`, `"checks_ran": 1`} {
		if !strings.Contains(js.String(), w) {
			t.Errorf("json misses %q:\n%s", w, js.String())
		}
	}
	assertEmpty(t, tmp)
}

// #845 AC-24, FR-17: a check that fails once then passes counts as passed, and the log names it with the
// ticket.
func TestEvaluateImplementerCountsAnUnstableCheckAsPassed(t *testing.T) {
	origin := newImplemented(t)
	mem, set := implementedTicket(t, "body")
	opts := implementerOptions(t, mem, set, origin.origin, &editRunner{t: t, files: []string{"a.txt"}}, &checkLog{})
	ran := 0
	opts.Service.States.Checks = func(context.Context, string, string) (string, error) {
		ran++
		if ran == 2 { // the first run of `make test`
			return "1 test failed", errors.New("exit status 1")
		}
		return "ok", nil
	}
	var logs strings.Builder
	opts.Log = slog.New(slog.NewTextHandler(&logs, nil))
	rep, err := Evaluate(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if s := rep.Runs[0].Score; s == nil || !s.Checks.Passed || ran != 3 {
		t.Errorf("score = %+v after %d runs of the checks, want them passed after 3", s, ran)
	}
	if want := `msg="project check settled" issue=1 agent=implementer check="make test"`; !strings.Contains(logs.String(), want) || !strings.Contains(logs.String(), "result=unstable") {
		t.Errorf("the log misses %s with result=unstable:\n%s", want, logs.String())
	}
}

// #847 NFR-4, EC-9: the eval's log names the checks that the candidate's Stop hook found unstable, and warns
// when the hook's state could not be read.
func TestTheEvalLogsTheStopHook(t *testing.T) {
	for name, tt := range map[string]struct {
		hook agent.HookOutcome
		want string
	}{
		"unstable checks": {agent.HookOutcome{Blocks: 1, Unstable: []agent.UnstableCheck{{Check: "make test", Output: "FAIL"}, {Check: "no check"}}},
			`level=INFO msg="stop hook" issue=1 agent=implementer blocks=1 reasons=[] unstable="[make test]"`},
		"a state not read": {agent.HookOutcome{Unread: errors.New("no state")},
			`level=WARN msg="stop hook state not read: its blocks and its unstable checks are unknown" issue=1 agent=implementer error="no state"`},
	} {
		t.Run(name, func(t *testing.T) {
			origin := newImplemented(t)
			mem, set := implementedTicket(t, "body")
			opts := implementerOptions(t, mem, set, origin.origin, &editRunner{t: t, files: []string{"a.txt"}, result: agent.Result{StopHook: &tt.hook}}, &checkLog{})
			var logs strings.Builder
			opts.Log = slog.New(slog.NewTextHandler(&logs, nil))
			if _, err := Evaluate(context.Background(), opts); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(logs.String(), tt.want) {
				t.Errorf("the log misses %s:\n%s", tt.want, logs.String())
			}
		})
	}
}

// AC-3, EC-3: a candidate that changes nothing has an overlap of 0, and the checks run on the
// unchanged tree.
func TestEvaluateImplementerWithNoChange(t *testing.T) {
	origin := newImplemented(t)
	mem, set := implementedTicket(t, "body")
	checks := &checkLog{}
	r := &editRunner{t: t, result: agent.Result{CostUSD: 0.1, Turns: 2}}
	rep, err := Evaluate(context.Background(), implementerOptions(t, mem, set, origin.origin, r, checks))
	if err != nil {
		t.Fatal(err)
	}
	s := rep.Runs[0].Score
	if s == nil || *s.Files != (FileOverlap{Merged: 2}) || s.Num != 0 || s.Den != 2 {
		t.Fatalf("score = %+v", s)
	}
	if !s.Checks.Passed || len(checks.dirs) != 2 {
		t.Errorf("checks = %+v, ran %d", s.Checks, len(checks.dirs))
	}
	if got := rep.Runs[0].score(); got != "files: 0 of 2 merged, 0 of 0 changed; checks: pass" {
		t.Errorf("score = %q", got)
	}
	if tot := rep.Totals(); tot.Undesigned.Display != "0/2" || tot.Undesigned.ChecksPassed != 1 {
		t.Errorf("totals = %+v", tot.Undesigned)
	}
}

// AC-2, EC-2: a start commit not in the history of refs/pull/<n>/head skips the run with the reason.
func TestEvaluateImplementerSkipsAMissingStart(t *testing.T) {
	origin := newImplemented(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	// An unrelated history in refs/pull/900/head: nothing in common with main.
	seed := filepath.Join(t.TempDir(), "orphan")
	git(t, filepath.Dir(seed), t0, "init", "--quiet", "--initial-branch=x", seed)
	commit(t, seed, "c.txt", "c\n", t0.Add(time.Hour))
	git(t, seed, t0, "push", "--quiet", "--force", origin.origin, "HEAD:refs/pull/900/head")
	mem, set := implementedTicket(t, "body")
	r := &editRunner{t: t}
	rep, err := Evaluate(context.Background(), implementerOptions(t, mem, set, origin.origin, r, &checkLog{}))
	if err != nil {
		t.Fatal(err)
	}
	if r.calls != 0 {
		t.Errorf("runner calls = %d", r.calls)
	}
	if l := rep.Runs[0]; l.Outcome != OutcomeSkipped || !strings.Contains(l.Reason, "start commit of pull request #900 is not in the history of refs/pull/900/head") {
		t.Errorf("line = %s: %s", l.Outcome, l.Reason)
	}
	assertEmpty(t, tmp)
}

// A ticket the implementer never ran on, or with no merged pull request, has nothing to replay: the
// eval is refused, with the reason.
func TestImplementerOriginals(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name   string
		strip  func(mem *forge.Memory)
		reason string
	}{
		{"no run", func(mem *forge.Memory) { mem.Comments, mem.Authors = nil, nil }, "no implementer run"},
		{"no merged pull request", func(mem *forge.Memory) { mem.Pulls[0].Merged = false }, "no merged pull request"},
	} {
		t.Run(c.name, func(t *testing.T) {
			mem, set := implementedTicket(t, "body")
			c.strip(mem)
			r := &editRunner{t: t}
			_, err := Evaluate(ctx, implementerOptions(t, mem, set, "unused", r, &checkLog{}))
			var ref *RefusalError
			if !errors.As(err, &ref) || !strings.Contains(err.Error(), "#1 has no implementer run to replay ("+c.reason+")") {
				t.Errorf("err = %v", err)
			}
		})
	}
}
