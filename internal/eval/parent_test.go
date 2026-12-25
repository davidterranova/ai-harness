package eval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

const parentBase = "feature/10-split"

// splitOrigin is an origin with a part's pull request #900 into the parent branch feature/10-split, and
// the parent's pull request #901, merged into main. The parent branch was at start (t0+1h) until it
// merged main, whose last commit is of t0+2h30, and got another commit (t0+4h), then was deleted. The
// part's branch starts from start, has the reviewed commit (t0+2h) and a later one.
type splitOrigin struct {
	origin, seed    string
	start, reviewed string
}

func newSplitOrigin(t *testing.T) splitOrigin {
	t.Helper()
	root := t.TempDir()
	o := splitOrigin{origin: filepath.Join(root, "origin.git"), seed: filepath.Join(root, "seed")}
	git(t, root, t0, "init", "--quiet", "--bare", "--initial-branch=main", o.origin)
	git(t, root, t0, "clone", "--quiet", o.origin, o.seed)
	commit(t, o.seed, "README.md", "hello\n", t0)
	git(t, o.seed, t0, "checkout", "--quiet", "-b", "parent")
	o.start = commit(t, o.seed, "plan.md", "plan\n", t0.Add(time.Hour))
	git(t, o.seed, t0, "checkout", "--quiet", "-b", "part")
	o.reviewed = commit(t, o.seed, "part.txt", "first\n", t0.Add(2*time.Hour))
	commit(t, o.seed, "part.txt", "second\n", t0.Add(4*time.Hour))
	git(t, o.seed, t0, "push", "--quiet", "origin", "part:refs/pull/900/head")
	git(t, o.seed, t0, "checkout", "--quiet", "main")
	commit(t, o.seed, "main.txt", "main\n", t0.Add(150*time.Minute))
	git(t, o.seed, t0, "checkout", "--quiet", "parent")
	git(t, o.seed, t0.Add(4*time.Hour), "merge", "--quiet", "--no-edit", "main")
	commit(t, o.seed, "after.txt", "after\n", t0.Add(4*time.Hour))
	git(t, o.seed, t0, "push", "--quiet", "origin", "parent:refs/heads/"+parentBase, "parent:refs/pull/901/head")
	git(t, o.seed, t0, "checkout", "--quiet", "main")
	git(t, o.seed, t0.Add(5*time.Hour), "merge", "--quiet", "--no-ff", "--no-edit", "parent")
	git(t, o.seed, t0, "push", "--quiet", "origin", "main", ":refs/heads/"+parentBase)
	return o
}

// partSpec is the checkout of the part's review, which started at t0+3h.
func (o splitOrigin) partSpec(base string) CheckoutSpec {
	at := t0.Add(3 * time.Hour)
	return CheckoutSpec{Pull: 900, Base: base, Head: o.reviewed, Submitted: at, Started: at}
}

// addPull adds a merged pull request of the repository.
func addPull(t *testing.T, mem *forge.Memory, head string) {
	t.Helper()
	if _, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: head, Base: "main"}); err != nil {
		t.Fatal(err)
	}
	last := &mem.Pulls[len(mem.Pulls)-1]
	last.Open, last.Merged = false, true
}

// baseRunner records what the candidate sees: HEAD, origin/feature/10-split and .git/config.
type baseRunner struct {
	t                  *testing.T
	calls              int
	head, base, config string
}

func (r *baseRunner) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	r.calls++
	r.head = git(r.t, req.Dir, t0, "rev-parse", "HEAD")
	r.base = git(r.t, req.Dir, t0, "rev-parse", "refs/remotes/origin/"+parentBase)
	config, err := os.ReadFile(filepath.Join(req.Dir, ".git", "config"))
	if err != nil {
		r.t.Error(err)
	}
	r.config = string(config)
	return agent.Result{CostUSD: 1, Turns: 1}, nil
}

// reviewedPart is a memory forge with the part, reviewed at t0+3h, and its merged parent pull request.
func reviewedPart(t *testing.T, o splitOrigin) (*forge.Memory, Set) {
	t.Helper()
	mem, set := reviewedTickets(t, 1, nil, nil)
	mem.Pulls[0].Base = parentBase
	first := &mem.Reviews[900][0]
	first.SubmittedAt = t0.Add(3 * time.Hour)
	first.Body = strings.ReplaceAll(first.Body, strings.Repeat("a", 40), o.reviewed)
	addPull(t, mem, parentBase)
	return mem, set
}

// #623 AC-1, AC-2, AC-10: a part's review and its implementation replay after the parent branch was
// deleted, on the commit the original run had, with the base as at the run; the log names the branch
// and the parent pull request, and the checkout holds no credential.
func TestAPartReplaysAfterItsParentBranchWasDeleted(t *testing.T) {
	for _, tc := range []struct {
		scorer  Scorer
		forge   func(t *testing.T, o splitOrigin) (*forge.Memory, Set)
		wantRef func(o splitOrigin) string
	}{
		{Reviewer{}, reviewedPart, func(o splitOrigin) string { return o.reviewed }},
		{Implementer{}, func(t *testing.T, _ splitOrigin) (*forge.Memory, Set) {
			mem, set := implementedTicket(t, "body") // its run was at t0+2h
			mem.Pulls[0].Base = parentBase
			addPull(t, mem, parentBase)
			return mem, set
		}, func(o splitOrigin) string { return o.start }},
	} {
		t.Run(tc.scorer.Agent(), func(t *testing.T) {
			o := newSplitOrigin(t)
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			mem, set := tc.forge(t, o)
			r := &baseRunner{t: t}
			opts := implementerOptions(t, mem, set, o.origin, r, &checkLog{})
			opts.Scorer = tc.scorer
			opts.Checkout.Creds = func(context.Context) (string, string, error) { return "u", "s3cret", nil }
			var logs bytes.Buffer
			opts.Log = slog.New(slog.NewTextHandler(&logs, nil))
			rep, err := Evaluate(context.Background(), opts)
			if err != nil {
				t.Fatal(err)
			}
			if r.calls != 1 || rep.Runs[0].Outcome != OutcomeOK {
				t.Fatalf("calls %d, run %+v", r.calls, rep.Runs[0])
			}
			if want := tc.wantRef(o); r.head != want || r.base != o.start {
				t.Errorf("HEAD %s, origin/%s %s; want %s and %s", r.head, parentBase, r.base, want, o.start)
			}
			if w := fmt.Sprintf("issue=1 agent=%s round=1 base=%s pull=901", tc.scorer.Agent(), parentBase); !strings.Contains(logs.String(), w) {
				t.Errorf("log misses %q:\n%s", w, logs.String())
			}
			if strings.Contains(r.config, "s3cret") || strings.Contains(strings.ToLower(r.config), "extraheader") {
				t.Errorf(".git/config holds the credentials:\n%s", r.config)
			}
			assertEmpty(t, tmp)
		})
	}
}

// #623 AC-3: a parent branch still on origin is the base, whatever its pull request's ref holds.
func TestAnExistingParentBranchIsTheBase(t *testing.T) {
	o := newSplitOrigin(t)
	git(t, o.seed, t0, "push", "--quiet", "origin", "parent:refs/heads/"+parentBase)
	git(t, o.seed, t0, "checkout", "--quiet", "--orphan", "other")
	commit(t, o.seed, "other.txt", "other\n", t0.Add(time.Hour))
	git(t, o.seed, t0, "push", "--quiet", "--force", "origin", "other:refs/pull/901/head")
	mem, set := reviewedPart(t, o)
	r := &baseRunner{t: t}
	opts := implementerOptions(t, mem, set, o.origin, r, &checkLog{})
	opts.Scorer = Reviewer{}
	if _, err := Evaluate(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if r.calls != 1 || r.base != o.start {
		t.Errorf("calls %d, origin/%s %s; want %s", r.calls, parentBase, r.base, o.start)
	}
}

// checkoutScorer is fakeScorer with a checkout per ticket.
type checkoutScorer struct {
	fakeScorer
	specs map[int64]CheckoutSpec
}

func (s checkoutScorer) Originals(ctx context.Context, src Source, t Ticket) ([]Original, map[string]int, error) {
	xs, counts, err := s.fakeScorer.Originals(ctx, src, t)
	for i := range xs {
		xs[i].Checkout = s.specs[t.ID]
	}
	return xs, counts, err
}

// checkoutOptions are the options of an eval, with the real Prepare, of one closed ticket for each of
// these checkouts, in their order, whose original runs cost $1, $2, ….
func checkoutOptions(t *testing.T, o splitOrigin, mem *forge.Memory, r agent.Runner, checks *checkLog, specs ...CheckoutSpec) Options {
	t.Helper()
	set := Set{Version: 1}
	sc := checkoutScorer{fakeScorer: fakeScorer{cost: map[int64]float64{}}, specs: map[int64]CheckoutSpec{}}
	for i, spec := range specs {
		is, err := mem.CreateIssue(context.Background(), "t", "body", nil)
		if err != nil {
			t.Fatal(err)
		}
		sc.cost[is.Number] = float64(i + 1)
		if err := mem.CloseIssue(context.Background(), is.Number); err != nil {
			t.Fatal(err)
		}
		sc.specs[is.Number] = spec
		set.Tickets = append(set.Tickets, Ticket{ID: is.Number, Runs: []Run{{Agent: AgentReviewer, Round: 1}}})
	}
	opts := implementerOptions(t, mem, set, o.origin, r, checks)
	opts.Scorer = sc
	return opts
}

// listFailsOnce is a forge whose first listing of the merged pull requests fails.
type listFailsOnce struct {
	*forge.Memory
	calls int
}

func (f *listFailsOnce) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	f.calls++
	if f.calls == 1 {
		return nil, errors.New("unexpected EOF")
	}
	return f.Memory.ListMergedPullRequests(ctx)
}

// #623 AC-4, EC-1 to EC-5: a base that cannot be recovered skips its run, with a reason that names the
// branch and the cause, and the other run is replayed.
func TestABaseThatCannotBeRecoveredSkipsTheRun(t *testing.T) {
	o := newSplitOrigin(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	mem := forge.NewMemory(nil)
	addPull(t, mem, "ai/11-part")   // #900
	addPull(t, mem, parentBase)     // #901
	addPull(t, mem, "feature/20-x") // #902
	addPull(t, mem, "feature/20-x") // #903
	addPull(t, mem, "feature/30-x") // #904: origin has no refs/pull/904/head
	if _, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: "feature/40-x", Base: "main"}); err != nil {
		t.Fatal(err)
	}
	mem.Pulls[5].Open = false // closed unmerged
	mem.AddForkPullRequest(forge.PullRequest{Head: "feature/50-x", Base: "main"}, "someone/r")
	mem.Pulls[6].Open, mem.Pulls[6].Merged = false, true

	early := o.partSpec(parentBase)
	early.Started = t0.Add(-time.Hour)
	cases := []struct {
		name  string
		spec  CheckoutSpec
		cause string
	}{
		{"EC-3 the listing fails", o.partSpec(parentBase), "list merged pull requests: unexpected EOF"}, // first: listFailsOnce
		{"EC-1 none", o.partSpec("feature/60-x"), "no merged pull request of this repository"},
		{"EC-1 closed unmerged", o.partSpec("feature/40-x"), "no merged pull request of this repository"},
		{"EC-1 from a fork", o.partSpec("feature/50-x"), "no merged pull request of this repository"},
		{"EC-2 several", o.partSpec("feature/20-x"), "several merged pull requests have it as their head: #902, #903"},
		{"EC-3 the fetch fails", o.partSpec("feature/30-x"), "fetch refs/pull/904/head"},
		{"EC-4 not a parent branch", o.partSpec("release/1"), "not the parent branch of a split ticket"},
		{"EC-5 no commit before the run", early, "last commit of refs/pull/901/head before"},
		{"replayable", o.partSpec(parentBase), ""},
	}
	specs := make([]CheckoutSpec, len(cases))
	for i, c := range cases {
		specs[i] = c.spec
	}
	r := &fakeRunner{results: []agent.Result{{CostUSD: 1, Turns: 1}}}
	opts := checkoutOptions(t, o, mem, r, &checkLog{}, specs...)
	f := &listFailsOnce{Memory: mem}
	opts.Forge = f
	rep, err := Evaluate(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range cases {
		l := rep.Runs[i]
		if c.cause == "" {
			if l.Outcome != OutcomeOK {
				t.Errorf("%s: %s (%s), want ok", c.name, l.Outcome, l.Reason)
			}
			continue
		}
		if l.Outcome != OutcomeSkipped || !strings.Contains(l.Reason, "the base branch "+c.spec.Base+" is gone from origin") || !strings.Contains(l.Reason, c.cause) {
			t.Errorf("%s: %s (%s), want skipped with %q", c.name, l.Outcome, l.Reason, c.cause)
		}
	}
	if r.calls != 1 {
		t.Errorf("runner calls = %d, want 1", r.calls)
	}
	// EC-4 searches no pull request.
	if want := len(cases) - 1; f.calls != want {
		t.Errorf("merged pull requests listed %d times, want %d", f.calls, want)
	}
	assertEmpty(t, tmp)
}

// #623 AC-5, AC-6, AC-7: a dry run lists the run whose base is recovered with its estimate and the
// other as skipped, totals the first only, runs no agent and no check, and leaves no checkout.
func TestDryRunListsTheRunsSkippedAtCheckout(t *testing.T) {
	o := newSplitOrigin(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	mem := forge.NewMemory(nil)
	addPull(t, mem, "ai/11-part")
	addPull(t, mem, parentBase)
	r, checks := &fakeRunner{}, &checkLog{}
	opts := checkoutOptions(t, o, mem, r, checks, o.partSpec("feature/60-x"), o.partSpec(parentBase))
	opts.DryRun = true
	opts.Replay = func(context.Context, *dispatch.Service, dispatch.ReplaySpec) (dispatch.Replay, error) {
		t.Error("the dry run rebuilt a task")
		return dispatch.Replay{}, nil
	}
	rep, err := Evaluate(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	const reason = "the base branch feature/60-x is gone from origin and was not recovered: no merged pull request of this repository has it as its head"
	md := rep.Markdown()
	for _, w := range []string{"| skipped: " + reason + " |", "| dry run |", "| All | 1 | $2.00 | 0 | $2.00 |"} {
		if !strings.Contains(md, w) {
			t.Errorf("markdown misses %q:\n%s", w, md)
		}
	}
	var js bytes.Buffer
	if err := rep.Write(&js, FormatJSON); err != nil {
		t.Fatal(err)
	}
	var out struct {
		Runs []struct {
			Ticket          int64
			Outcome, Reason string
		}
		Totals struct {
			All struct {
				Runs        int
				EstimateUSD float64 `json:"estimate_usd"`
			}
		}
	}
	if err := json.Unmarshal(js.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Runs) != 2 || out.Runs[0].Outcome != OutcomeSkipped || out.Runs[0].Reason != reason || out.Runs[1].Outcome != OutcomeDryRun || out.Runs[1].Reason != "" {
		t.Errorf("json runs = %+v", out.Runs)
	}
	if out.Totals.All.Runs != 1 || out.Totals.All.EstimateUSD != 2 {
		t.Errorf("json totals = %+v, want one run at $2", out.Totals.All)
	}
	if r.calls != 0 || len(checks.dirs) != 0 {
		t.Errorf("runner calls = %d, checks = %d", r.calls, len(checks.dirs))
	}
	assertEmpty(t, tmp)
}

// #623 AC-8, EC-6: a dry run interrupted during the second checkout, once its clone is made, leaves no
// scratch directory, lists that run and the next as not run, and returns the interruption, which
// makes the command exit 1.
func TestAnInterruptedDryRunLeavesNoCheckout(t *testing.T) {
	o := newSplitOrigin(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	mem := forge.NewMemory(nil)
	addPull(t, mem, "ai/11-part")
	addPull(t, mem, parentBase)
	part := o.partSpec(parentBase)
	opts := checkoutOptions(t, o, mem, &fakeRunner{}, &checkLog{}, part, part, part)
	opts.DryRun = true
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	prepared := 0
	opts.Prepare = func(ctx context.Context, spec CheckoutSpec) (Scratch, func() error, error) {
		prepared++
		if prepared == 2 {
			asked := 0
			spec.Creds = func(context.Context) (string, string, error) {
				if asked++; asked == 2 { // the first git command is the clone
					if left, err := os.ReadDir(tmp); err != nil || len(left) != 1 {
						t.Errorf("scratch directories at the interruption: %v, %v; want one", left, err)
					}
					cancel()
				}
				return "", "", nil
			}
		}
		return Prepare(ctx, spec)
	}
	rep, err := Evaluate(ctx, opts)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the interruption", err)
	}
	var got []string
	for _, l := range rep.Runs {
		got = append(got, l.Outcome)
	}
	if want := []string{OutcomeDryRun, OutcomeNotRun, OutcomeNotRun}; strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("outcomes = %v, want %v", got, want)
	}
	if prepared != 2 {
		t.Errorf("checkouts prepared = %d, want 2", prepared)
	}
	assertEmpty(t, tmp)
}
