package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// The commits of the tests of the row of automatic rounds.
var (
	shaA = strings.Repeat("a", 40)
	shaB = strings.Repeat("b", 40)
	shaC = strings.Repeat("c", 40)
	shaD = strings.Repeat("d", 40)
)

// rowEnv is ticket #4 in In Review under `auto`, with a pull request whose head the test sets.
type rowEnv struct {
	t    *testing.T
	mem  *forge.Memory
	f    *ciFixForge
	svc  *Service
	copy *fakeCopy
	logs *bytes.Buffer
	runs int64
}

func newRowEnv(t *testing.T) *rowEnv {
	t.Helper()
	mem, f, svc := ciFixSetup(t, project.AutonomyAuto)
	e := &rowEnv{t: t, mem: mem, f: f, svc: svc, copy: newFakeCopy(mem), logs: &bytes.Buffer{}, runs: 100}
	svc.Log = slog.New(slog.NewTextHandler(e.logs, nil))
	mem.AddIssue(4, true, "workflow/feature@1", "status/in-review")
	branch := BranchName(4, "x")
	if _, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Title: "x", Head: branch, Base: "main", Body: "Closes #4"}); err != nil {
		t.Fatal(err)
	}
	f.heads = map[string]string{}
	return e
}

// head makes sha the pull request's head, whose CI failed.
func (e *rowEnv) head(sha string) {
	e.f.heads[e.mem.Pulls[0].Head] = sha
	e.ci(sha, forge.RunFailure)
}

func (e *rowEnv) ci(sha, conclusion string) {
	e.runs++
	setCI(e.mem, e.runs, sha, conclusion)
}

// pushed records the engine's push of sha, long before any review.
func (e *rowEnv) pushed(sha, by string) {
	e.comment("✅ report\n" + headRecordLine(4, sha, by))
}

// round records an automatic round started on the failed head sha.
func (e *rowEnv) round(sha string) { e.comment(fmt.Sprintf(ciFixRecordFmt, 4, sha, ciFixRound)) }

func (e *rowEnv) approved(sha string) {
	e.comment(reviewCountBody(4, reviewEvent{Kind: reviewEventApprove, Head: sha}))
}

func (e *rowEnv) comment(body string) {
	e.mem.AddComment(4, "ai-bot", body)
	e.mem.SetCreated(4, len(e.mem.Comments[4])-1, time.Date(2026, 11, 1, 0, len(e.mem.Comments[4]), 0, 0, time.UTC))
}

// reconcile runs the CI fix step and checks how many rounds it started.
func (e *rowEnv) reconcile(want int) {
	e.t.Helper()
	started, err := e.svc.StartCIFixes(context.Background(), e.copy.open)
	if err != nil || started != want {
		e.t.Fatalf("StartCIFixes = %d, %v; want %d\n%s", started, err, want, e.logs)
	}
	if got, want := status(e.mem, 4), map[int]string{0: "status/in-review", 1: "status/in-progress"}[want]; got != want {
		e.t.Errorf("status = %s, want %s", got, want)
	}
}

// #658 AC-19 to AC-22, AC-28, EC-14, TD-6: how many automatic rounds run in a row, and what ends a row.
func TestCIFixRow(t *testing.T) {
	// two is a row of two rounds: on A, which pushed B, then on B, which pushed C.
	two := func(e *rowEnv) {
		e.pushed(shaA, headByImplementer)
		e.round(shaA)
		e.pushed(shaB, headByCIFix)
		e.round(shaB)
		e.pushed(shaC, headByCIFix)
		e.approved(shaC)
	}
	tests := map[string]struct {
		build func(e *rowEnv)
		round int // the number of the round started, 0 for none
		log   string
	}{
		"AC-19, AC-28 a second round": {func(e *rowEnv) {
			e.pushed(shaA, headByImplementer)
			e.round(shaA)
			e.pushed(shaB, headByCIFix)
			e.approved(shaB)
			e.head(shaB)
		}, 2, "round=2"},
		"AC-20 no third round": {func(e *rowEnv) { two(e); e.head(shaC) }, 0, `reason="2 automatic rounds in a row"`},
		"AC-21 the engine merges the base": {func(e *rowEnv) {
			two(e)
			e.ci(shaC, forge.RunFailure)
			e.pushed(shaD, headByResolve)
			e.head(shaD)
		}, 0, `reason="2 automatic rounds in a row"`},
		"AC-21 a person merges the base": {func(e *rowEnv) {
			two(e)
			e.ci(shaC, forge.RunFailure)
			e.copy.onlyMerges = true
			e.head(shaD)
		}, 0, `reason="2 automatic rounds in a row"`},
		"EC-14 a merge between two rounds": {func(e *rowEnv) {
			e.pushed(shaA, headByImplementer)
			e.round(shaA)
			e.pushed(shaB, headByCIFix)
			e.pushed(shaC, headByParentMerge)
			e.head(shaC)
		}, 2, ""},
		"AC-22 a fix round that is not automatic": {func(e *rowEnv) {
			two(e)
			e.pushed(shaD, headByImplementer)
			e.approved(shaD)
			e.head(shaD)
		}, 1, ""},
		"CI passed on the second round's head": {func(e *rowEnv) {
			two(e)
			e.ci(shaC, forge.RunSuccess)
			e.pushed(shaD, headByResolve)
			e.head(shaD)
		}, 1, ""},
		"CI passed on the first round's head": {func(e *rowEnv) {
			e.pushed(shaA, headByImplementer)
			e.round(shaA)
			e.pushed(shaB, headByCIFix)
			e.ci(shaB, forge.RunSuccess)
			e.pushed(shaC, headByResolve)
			e.round(shaC)
			e.pushed(shaD, headByCIFix)
			e.approved(shaD)
			e.head(shaD)
		}, 2, ""},
		"a rerun passes on a head already acted on": {func(e *rowEnv) {
			two(e)
			e.ci(shaB, forge.RunFailure)
			e.ci(shaB, forge.RunSuccess)
			e.head(shaC)
		}, 0, ""},
		"CI of the second round's head was cancelled": {func(e *rowEnv) {
			two(e)
			e.ci(shaC, forge.RunCancelled)
			e.pushed(shaD, headByResolve)
			e.head(shaD)
		}, 0, ""},
		"a round that pushed nothing ends no row": {func(e *rowEnv) {
			e.pushed(shaA, headByImplementer)
			e.round(shaA)
			e.pushed(shaB, headByResolve)
			e.round(shaB)
			e.pushed(shaA, headByImplementer) // a round that pushed nothing new names an older commit
			e.pushed(shaC, headByResolve)
			e.head(shaC)
		}, 0, ""},
		"AC-27 the round pushed nothing": {func(e *rowEnv) {
			e.pushed(shaA, headByImplementer)
			e.approved(shaA)
			e.round(shaA)
			e.head(shaA)
		}, 0, ""},
		"other outcomes are no rounds": {func(e *rowEnv) {
			e.pushed(shaA, headByResolve)
			e.comment(fmt.Sprintf(ciFixRecordFmt, 4, shaA, ciFixHandoff))
			e.comment(fmt.Sprintf(ciFixRecordFmt, 4, shaB, ciFixOwnCommits))
			e.pushed(shaC, headByResolve)
			e.head(shaC)
		}, 1, ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newRowEnv(t)
			tt.build(e)
			records := len(ciFixComments(e.mem, 4))
			e.reconcile(min(tt.round, 1))
			recs := ciFixComments(e.mem, 4)
			if len(recs)-records != min(tt.round, 1) {
				t.Errorf("%d record(s) written, want %d", len(recs)-records, min(tt.round, 1))
			}
			if tt.round > 0 && !strings.Contains(recs[len(recs)-1], fmt.Sprintf("automatic round %d of at most 2", tt.round)) {
				t.Errorf("comment does not name round %d:\n%s", tt.round, recs[len(recs)-1])
			}
			if !strings.Contains(e.logs.String(), tt.log) {
				t.Errorf("log misses %q:\n%s", tt.log, e.logs)
			}
			if e.copy.opened != 0 {
				t.Errorf("%d clone(s), want none", e.copy.opened)
			}
		})
	}
}

// TD-6 of #658: when the CI of an older head cannot be read, nothing starts and nothing is recorded; the
// next reconcile that can read it starts the round.
func TestCIFixRowReadFails(t *testing.T) {
	e := newRowEnv(t)
	e.pushed(shaA, headByImplementer)
	e.round(shaA)
	e.pushed(shaB, headByCIFix)
	e.round(shaB)
	e.pushed(shaC, headByCIFix)
	e.ci(shaC, forge.RunSuccess)
	e.pushed(shaD, headByResolve)
	e.head(shaD)
	rf := &runsForge{Memory: e.mem, errs: map[string]error{shaC: errors.New("runs: unreachable")}}
	e.svc.T = headForge{rf, e.f}
	e.reconcile(0)
	if n := len(ciFixComments(e.mem, 4)); n != 2 || !strings.Contains(e.logs.String(), "cannot count the automatic rounds") {
		t.Fatalf("%d records, log:\n%s", n, e.logs)
	}
	rf.errs = nil
	e.reconcile(1)
}

// headForge is a runsForge with the branch heads of a ciFixForge.
type headForge struct {
	*runsForge
	f *ciFixForge
}

func (h headForge) BranchHead(ctx context.Context, branch string) (string, error) {
	return h.f.BranchHead(ctx, branch)
}

// #658 AC-23 to AC-26, AC-29, AC-33, EC-11 to EC-13, EC-17, TD-7 to TD-10: a failed head a person pushed
// gets a round when it only merges the base on top of the engine's head; what it holds is read last, from
// a clone, and a head that holds more is remembered.
func TestCIFixOnAPersonsHead(t *testing.T) {
	approvedA := func(e *rowEnv) { e.pushed(shaA, headByImplementer); e.approved(shaA) }
	tests := map[string]struct {
		build func(e *rowEnv)
		// onlyMerges and err are what the clone tells.
		onlyMerges bool
		err        error
		started    int
		record     string // the outcome recorded, "" for no record
		clones     int
		log        string
		// again changes the ticket before a second reconcile, which starts againStarted rounds.
		again        func(e *rowEnv)
		againStarted int
		againClones  int
	}{
		"AC-23 only base merges, reviewed": {build: approvedA, onlyMerges: true, started: 1, record: ciFixRound, clones: 1},
		"AC-23 the engine's head from resolve-conflicts needs no review": {build: func(e *rowEnv) { e.pushed(shaA, headByResolve) },
			onlyMerges: true, started: 1, record: ciFixRound, clones: 1},
		"AC-23 the engine's head from a parent merge needs no review": {build: func(e *rowEnv) { e.pushed(shaA, headByParentMerge) },
			onlyMerges: true, started: 1, record: ciFixRound, clones: 1},
		"AC-26 the review of the engine's head is due": {build: func(e *rowEnv) { e.pushed(shaA, headByImplementer) },
			onlyMerges: true, log: "review of the head due", again: func(e *rowEnv) { e.approved(shaA) }, againStarted: 1, againClones: 1},
		"FR-16 a review of a later commit counts": {build: func(e *rowEnv) { e.pushed(shaA, headByImplementer); e.approved(shaB) },
			onlyMerges: true, started: 1, record: ciFixRound, clones: 1},
		"TD-9 a changes review of a later commit counts": {build: func(e *rowEnv) {
			e.pushed(shaA, headByImplementer)
			e.mem.AddReview(e.mem.Pulls[0].Number, "ai-bot", forge.ReviewComment, fmt.Sprintf(reviewMarkerFmt, 4, 7, 1, shaB))
		}, onlyMerges: true, started: 1, record: ciFixRound, clones: 1},
		"TD-9 a late review of an older engine head does not": {build: func(e *rowEnv) {
			e.pushed(shaB, headByImplementer)
			e.pushed(shaA, headByImplementer)
			e.approved(shaB)
		}, onlyMerges: true, log: "review of the head due"},
		"TD-9 a review from before the engine's head does not": {build: func(e *rowEnv) {
			e.approved(shaB)
			e.pushed(shaA, headByImplementer)
		}, onlyMerges: true, log: "review of the head due"},
		"AC-24, AC-33 more than base merges": {build: approvedA, record: ciFixOwnCommits, clones: 1,
			log: "commits other than merges of the base", again: func(*rowEnv) {}},
		"AC-25 the clone cannot tell": {build: approvedA, err: errors.New("fetch: refused"), clones: 1, log: "cannot tell whether the head only merges the base",
			again: func(e *rowEnv) { e.copy.mergesErr, e.copy.onlyMerges = nil, true }, againStarted: 1, againClones: 1},
		"AC-26 budget spent": {build: func(e *rowEnv) {
			approvedA(e)
			e.svc.Agents.Claude.TicketBudgetUSD = 1
			e.comment("a run\n" + usage.Format(usage.Record{Version: usage.Version, RunID: "1-c1", Agent: "implementer", Model: "m", Usage: usage.Usage{CostUSD: 2}, Outcome: usage.OK, Ticket: 4}))
		}, onlyMerges: true, log: "budget reached"},
		"AC-26 a label holds the ticket": {build: func(e *rowEnv) {
			approvedA(e)
			if err := e.mem.AddIssueLabels(context.Background(), 4, []string{labelPaused}); err != nil {
				e.t.Fatal(err)
			}
		}, onlyMerges: true},
		"AC-26, TD-10 a CI handoff covers the failure": {build: func(e *rowEnv) {
			approvedA(e)
			const file = ".gitea/workflows/ci.yaml"
			ci := ciChanges{file: patchFor(file, "old\n", "new\n")}
			e.mem.SetFile("main", file, "old\n")
			e.mem.AddComment(e.mem.Pulls[0].Number, "ai-bot", ciSectionAt(ci, ciNotInDiff))
		}, onlyMerges: true, log: `reason="waiting CI handoff"`},
		"AC-27 a fork":                    {build: func(e *rowEnv) { approvedA(e); e.mem.Pulls[0].Fork = true }, onlyMerges: true},
		"no head the engine pushed":       {build: func(*rowEnv) {}, onlyMerges: true, log: "the engine pushed no head"},
		"a record by a person counts not": {build: func(e *rowEnv) { e.mem.AddComment(4, "dev", headRecordLine(4, shaA, headByResolve)) }, onlyMerges: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newRowEnv(t)
			tt.build(e)
			e.head(shaD)
			e.copy.onlyMerges, e.copy.mergesErr = tt.onlyMerges, tt.err
			before := len(e.mem.Comments[4])
			e.reconcile(tt.started)
			written := e.mem.Comments[4][before:]
			if tt.record == "" && len(written) != 0 {
				t.Errorf("written: %q, want nothing", written)
			}
			if tt.record != "" && (len(written) != 1 || !strings.Contains(written[0], fmt.Sprintf(ciFixRecordFmt, 4, shaD, tt.record))) {
				t.Errorf("written: %q, want one record with outcome=%s", written, tt.record)
			}
			if tt.record == ciFixOwnCommits {
				for _, want := range []string{shortSHA(shaD), shortSHA(shaA), "`test`", "other than merges of `main`", "`/ai fix`"} {
					if !strings.Contains(written[0], want) {
						t.Errorf("comment misses %q:\n%s", want, written[0])
					}
				}
			}
			if e.copy.opened != tt.clones {
				t.Errorf("%d clone(s), want %d", e.copy.opened, tt.clones)
			}
			if want := strings.Join([]string{e.mem.Pulls[0].Head, "main", shaA, shaD}, " "); tt.clones > 0 && e.copy.checked[0] != want {
				t.Errorf("checked %q, want %q", e.copy.checked[0], want)
			}
			if !strings.Contains(e.logs.String(), tt.log) {
				t.Errorf("log misses %q:\n%s", tt.log, e.logs)
			}
			if tt.again == nil {
				return
			}
			tt.again(e)
			before = len(e.mem.Comments[4])
			e.reconcile(tt.againStarted)
			if got := len(e.mem.Comments[4]) - before; got != tt.againStarted {
				t.Errorf("second reconcile wrote %d comment(s), want %d", got, tt.againStarted)
			}
			if got := e.copy.opened - tt.clones; got != tt.againClones {
				t.Errorf("second reconcile made %d clone(s), want %d", got, tt.againClones)
			}
		})
	}
}

// EC-13, TD-10 of #658: no working copy, so the engine cannot tell: no round and no record.
func TestCIFixWithoutAWorkingCopy(t *testing.T) {
	e := newRowEnv(t)
	e.pushed(shaA, headByResolve)
	e.head(shaD)
	started, err := e.svc.StartCIFixes(context.Background(), func(context.Context) (MergeCopy, func(), error) {
		return nil, nil, errors.New("clone: refused")
	})
	if err != nil || started != 0 || len(ciFixComments(e.mem, 4)) != 0 {
		t.Errorf("StartCIFixes = %d, %v, %d records; want nothing", started, err, len(ciFixComments(e.mem, 4)))
	}
}

// AC-29 of #658: with no failed head a person pushed, the step clones nothing.
func TestCIFixClonesOnlyForAPersonsFailedHead(t *testing.T) {
	e := newRowEnv(t)
	e.pushed(shaA, headByResolve)
	e.f.heads[e.mem.Pulls[0].Head] = shaD // a person's head, whose CI passed
	e.ci(shaD, forge.RunSuccess)
	addCIFixTicket(t, e.mem, 8, headByImplementer, true) // the engine's failed head
	started, err := e.svc.StartCIFixes(context.Background(), e.copy.open)
	if err != nil || started != 1 || e.copy.opened != 0 {
		t.Errorf("StartCIFixes = %d, %v with %d clone(s); want 1 round and none", started, err, e.copy.opened)
	}
}
