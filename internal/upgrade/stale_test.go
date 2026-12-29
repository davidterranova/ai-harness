package upgrade

import (
	"context"
	"errors"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

const (
	staleTarget    = "v0.17.0"
	harnessYAML    = ".gitea/workflows/harness.yaml"
	bugTemplate    = ".gitea/ISSUE_TEMPLATE/bug.md"
	smallSyncBlock = "\nrunners:\n  sync:\n    runs_on: small\n"
)

// push commits files to a branch, as a person would.
func push(t *testing.T, f *fakeAdmin, branch string, write map[string]string, remove ...string) {
	t.Helper()
	if changed, err := f.CommitToBranch(context.Background(), branch, "by hand", write, remove); err != nil || !changed {
		t.Fatalf("push to %s: changed %t, %v", branch, changed, err)
	}
	f.files = f.Files["main"]
}

func propose(t *testing.T, f forge.Admin) Report {
	t.Helper()
	rep, err := Run(context.Background(), f, catalog(t), proposal(staleTarget))
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// proposed is a repository on v0.16.0, with no template for bugs, whose job has opened the proposal of
// staleTarget.
func proposed(t *testing.T) *fakeAdmin {
	t.Helper()
	f := onboarded(t, "v0.16.0")
	delete(f.files, bugTemplate)
	if rep := propose(t, f); !rep.Opened {
		t.Fatalf("no proposal: %+v", rep.Steps)
	}
	return f
}

func comments(t *testing.T, f *fakeAdmin, number int64) []forge.Comment {
	t.Helper()
	out, err := f.ListComments(context.Background(), number)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// changeRunners makes the proposal hold something else than what the target renders (EC-11).
func changeRunners(t *testing.T, f *fakeAdmin) {
	push(t, f, "main", map[string]string{ProjectFile: customProject + smallSyncBlock})
}

// editVersion changes on main the line the proposal changes too, which is a real conflict (EC-9).
func editVersion(t *testing.T, f *fakeAdmin) {
	push(t, f, "main", map[string]string{harnessYAML: strings.ReplaceAll(f.files[harnessYAML], "HARNESS_VERSION: v0.16.0", "HARNESS_VERSION: v0.16.0 # ours")})
}

var staleCauses = []struct {
	name  string
	stale func(t *testing.T, f *fakeAdmin)
	why   string
}{
	{"runners changed", changeRunners, "no longer holds what the release renders for .gitea/workflows/harness-upgrade.yaml, " + harnessYAML},
	{"runners changed, merge state not computed", func(t *testing.T, f *fakeAdmin) { // only a conflict waits for it
		changeRunners(t, f)
		f.SetMergeState(f.Pulls[0].Number, forge.MergeUnknown)
	}, "no longer holds what the release renders for "},
	{"a file the release no longer writes", func(t *testing.T, f *fakeAdmin) {
		push(t, f, "main", map[string]string{ProjectFile: strings.Replace(customProject, "    bug: 1\n", "", 1)})
	}, "no longer holds what the release renders for " + bugTemplate},
	{"the same line changed", editVersion, "conflicts with main in " + harnessYAML},
	{"a proposed file deleted", func(t *testing.T, f *fakeAdmin) {
		push(t, f, "main", nil, harnessYAML)
	}, "conflicts with main in " + harnessYAML},
}

// AC-18: a stale proposal is made again from the default branch, once, and the release is not taken as
// declined.
func TestProposeMakesAStaleProposalAgain(t *testing.T) {
	for _, tt := range staleCauses {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			f := proposed(t)
			old := f.Pulls[0]
			tt.stale(t, f)

			rep := propose(t, f)
			if !rep.Opened || len(f.Pulls) != 2 || f.Pulls[0].Open || !f.Pulls[1].Open || rep.PullURL != f.Pulls[1].URL {
				t.Fatalf("pulls %+v, report %+v", f.Pulls, rep)
			}
			if d := detailOf(rep, "stale proposal"); !strings.Contains(d, old.URL) || !strings.Contains(d, tt.why) {
				t.Errorf("the job log says %q, want %q", d, tt.why)
			}
			if said := comments(t, f, old.Number); len(said) != 1 || !strings.Contains(said[0].Body, replacedMarker) || !strings.Contains(said[0].Body, tt.why) {
				t.Errorf("comments on the old proposal: %+v", said)
			}
			tip, err := f.BranchHead(ctx, "main")
			if err != nil {
				t.Fatal(err)
			}
			head, err := f.BranchHead(ctx, BranchPrefix+staleTarget)
			if err != nil {
				t.Fatal(err)
			}
			if c, err := f.Commit(ctx, head); err != nil || len(c.Parents) != 1 || c.Parents[0] != tip {
				t.Errorf("the new proposal is not one commit on main: %+v, %v", c, err)
			}
			if !strings.Contains(f.Pulls[1].Body, headMarker(head)) {
				t.Error("the new proposal does not record its head")
			}

			later := propose(t, f)
			if later.Opened || later.PullURL != f.Pulls[1].URL || len(f.Pulls) != 2 || statusOf(later, "upgrade pull request") != "ok" {
				t.Errorf("a later run must find the new proposal: %+v", later)
			}
		})
	}
}

// AC-17, EC-7: closing the new proposal declines the release, whatever the bot closed before.
func TestAPersonDeclinesAProposalMadeAgain(t *testing.T) {
	f := proposed(t)
	changeRunners(t, f)
	propose(t, f)
	if err := f.ClosePullRequest(context.Background(), f.Pulls[1].Number); err != nil {
		t.Fatal(err)
	}
	// Only the bot's own comment says that the bot replaced it.
	f.AddComment(f.Pulls[1].Number, "alice", "see "+replacedMarker)
	if rep := propose(t, f); rep.Opened || len(f.Pulls) != 2 || !strings.Contains(detailOf(rep, "upgrade"), "declines "+staleTarget) {
		t.Errorf("pulls %+v, steps %+v", f.Pulls, rep.Steps)
	}
}

// EC-7: a proposal replaced by a newer release's is not declined either.
func TestASupersededProposalIsNotDeclined(t *testing.T) {
	f := proposed(t)
	if _, err := Run(context.Background(), f, catalog(t), proposal("v0.18.0")); err != nil {
		t.Fatal(err)
	}
	if f.Pulls[0].Open {
		t.Fatal("the older proposal must be closed")
	}
	if rep := propose(t, f); !rep.Opened {
		t.Errorf("steps %+v", rep.Steps)
	}
}

// FR-7, EC-12: a branch whose head is not the bot's commit stays as it is, stale or not.
func TestProposeLeavesAPersonsWork(t *testing.T) {
	const branch = BranchPrefix + staleTarget
	edited := map[string]string{harnessYAML: "by hand"}
	tests := []struct {
		name  string
		touch func(t *testing.T, f *fakeAdmin)
		why   string
	}{
		{"a person pushed", func(t *testing.T, f *fakeAdmin) { push(t, f, branch, edited) }, "not the commit the bot recorded"},
		{"a person pushed and recorded that head", func(t *testing.T, f *fakeAdmin) {
			push(t, f, branch, edited)
			head, err := f.BranchHead(context.Background(), branch)
			if err != nil {
				t.Fatal(err)
			}
			f.Pulls[0].Body = headMarker(head)
		}, "main does not hold the parent"},
		{"no recorded head", func(_ *testing.T, f *fakeAdmin) { f.Pulls[0].Body = "" }, "not the commit the bot recorded"},
		{"opened by a person", func(_ *testing.T, f *fakeAdmin) { f.Pulls[0].Author = "alice" }, "alice opened it"},
		{"into another branch", func(_ *testing.T, f *fakeAdmin) { f.Pulls[0].Base = "next" }, "it goes into next"},
	}
	for _, tt := range tests {
		for _, cause := range staleCauses {
			t.Run(tt.name+", "+cause.name, func(t *testing.T) {
				f := proposed(t)
				tt.touch(t, f)
				cause.stale(t, f)
				assertLeftAlone(t, f, tt.why)
			})
		}
	}
}

// AC-29, EC-19: what the platform says of the merge is not enough to make a proposal again.
func TestProposeWaitsForTheMergeState(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, f *fakeAdmin)
		why   string
	}{
		{"Gitea's check is running", func(_ *testing.T, f *fakeAdmin) { f.SetMergeState(f.Pulls[0].Number, forge.MergeConflict) }, "a conflict that no file shows"},
		{"both changed a file, far apart", func(t *testing.T, f *fakeAdmin) {
			push(t, f, "main", map[string]string{harnessYAML: f.files[harnessYAML] + "# ours\n"})
			f.SetMergeState(f.Pulls[0].Number, forge.MergeConflict)
		}, "a conflict that no file shows"},
		{"GitHub has not computed it", func(_ *testing.T, f *fakeAdmin) { f.SetMergeState(f.Pulls[0].Number, forge.MergeUnknown) }, "cannot tell yet"},
		{"a real conflict GitHub has not computed", func(t *testing.T, f *fakeAdmin) {
			editVersion(t, f)
			f.SetMergeState(f.Pulls[0].Number, forge.MergeUnknown)
		}, "cannot tell yet"},
		{"a draft on Gitea, with a real conflict", func(t *testing.T, f *fakeAdmin) {
			editVersion(t, f)
			f.Pulls[0].Draft = true
			f.SetMergeState(f.Pulls[0].Number, forge.MergeDraft)
		}, "it is a draft"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := proposed(t)
			tt.setup(t, f)
			assertLeftAlone(t, f, tt.why)
		})
	}
}

// assertLeftAlone runs the job and checks that the one proposal keeps its head and stays open, with no
// comment and no issue, and that the job log says why.
func assertLeftAlone(t *testing.T, f *fakeAdmin, why string) {
	t.Helper()
	ctx := context.Background()
	const branch = BranchPrefix + staleTarget
	before, err := f.BranchHead(ctx, branch)
	if err != nil {
		t.Fatal(err)
	}
	deleted := len(f.deleted)
	rep := propose(t, f)
	after, err := f.BranchHead(ctx, branch)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Opened || len(f.Pulls) != 1 || !f.Pulls[0].Open || after != before || len(f.deleted) != deleted {
		t.Errorf("pulls %+v, head %s then %s, deleted %v", f.Pulls, before, after, f.deleted)
	}
	if n := len(comments(t, f, f.Pulls[0].Number)); n != 0 {
		t.Errorf("%d comments, want none", n)
	}
	if issues, err := f.Memory.ListIssues(ctx, forge.ListFilter{Open: true}); err != nil || len(issues) != 0 {
		t.Errorf("issues %+v, %v; want none", issues, err)
	}
	if d := detailOf(rep, "upgrade pull request"); !strings.Contains(d, why) {
		t.Errorf("the job log says %q, want %q", d, why)
	}
}

// brokenAdmin fails a step of the replacement, or lets something happen during it.
type brokenAdmin struct {
	*fakeAdmin
	commentErr, closeErr, editErr error
	closes                        bool // a close that fails is made all the same
	onComment, onClose            func()
}

func (b *brokenAdmin) Comment(ctx context.Context, number int64, body string) (forge.Comment, error) {
	if b.commentErr != nil {
		return forge.Comment{}, b.commentErr
	}
	if b.onComment != nil {
		b.onComment()
	}
	return b.fakeAdmin.Comment(ctx, number, body)
}

func (b *brokenAdmin) EditComment(ctx context.Context, id int64, body string) error {
	if b.editErr != nil {
		return b.editErr
	}
	return b.fakeAdmin.EditComment(ctx, id, body)
}

func (b *brokenAdmin) ClosePullRequest(ctx context.Context, number int64) error {
	if b.closeErr != nil && !b.closes {
		return b.closeErr
	}
	if b.onClose != nil {
		b.onClose()
	}
	return errors.Join(b.fakeAdmin.ClosePullRequest(ctx, number), b.closeErr)
}

// NFR-4: wherever a run fails, at most one proposal is open, and the next run completes it.
func TestAFailedReplacementIsCompleted(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name  string
		fail  func(b *brokenAdmin, err error)
		opens int // the open proposals after the failure
	}{
		{"the comment", func(b *brokenAdmin, err error) { b.commentErr = err }, 1},
		{"the close", func(b *brokenAdmin, err error) { b.closeErr = err }, 1},
		{"the deletion of the branch", func(b *brokenAdmin, err error) { b.deleteErr = err }, 0},
		{"the new pull request", func(b *brokenAdmin, err error) { b.prErr = err }, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := proposed(t)
			changeRunners(t, f)
			b := &brokenAdmin{fakeAdmin: f}
			tt.fail(b, boom)
			if _, err := Run(context.Background(), b, catalog(t), proposal(staleTarget)); !errors.Is(err, boom) {
				t.Fatalf("err = %v, want %v", err, boom)
			}
			if got := len(strings.Fields(openHeads(f))); got != tt.opens {
				t.Errorf("%d open proposals after the failure, want %d", got, tt.opens)
			}
			tt.fail(b, nil)
			if rep := propose(t, b); !rep.Opened || openHeads(f) != BranchPrefix+staleTarget {
				t.Errorf("open: %q, steps %+v", openHeads(f), rep.Steps)
			}
			if n := markers(t, f, f.Pulls[0].Number); n != 1 {
				t.Errorf("%d comments say that the old proposal is replaced, want 1", n)
			}
		})
	}
}

// markers counts the comments of a pull request that say the bot replaces it.
func markers(t *testing.T, f *fakeAdmin, number int64) int {
	t.Helper()
	n := 0
	for _, c := range comments(t, f, number) {
		if strings.Contains(c.Body, replacedMarker) {
			n++
		}
	}
	return n
}

// AC-17, EC-7: after a close that failed, a person who closes the proposal still declines the release,
// also when the failed run could not take its marker back.
func TestAFailedCloseDoesNotUndoARefusal(t *testing.T) {
	boom := errors.New("boom")
	kept := []struct {
		name string
		then func(t *testing.T, f *fakeAdmin)
	}{
		{"the cause goes away", func(t *testing.T, f *fakeAdmin) { push(t, f, "main", map[string]string{ProjectFile: customProject}) }},
		{"a person pushes", func(t *testing.T, f *fakeAdmin) {
			push(t, f, BranchPrefix+staleTarget, map[string]string{harnessYAML: "by hand"})
		}},
	}
	for _, tt := range kept {
		for name, editErr := range map[string]error{"marker retracted at once": nil, "marker retracted by the next run": boom} {
			t.Run(tt.name+", "+name, func(t *testing.T) {
				f := proposed(t)
				number := f.Pulls[0].Number
				changeRunners(t, f)
				b := &brokenAdmin{fakeAdmin: f, closeErr: boom, editErr: editErr}
				if _, err := Run(context.Background(), b, catalog(t), proposal(staleTarget)); !errors.Is(err, boom) {
					t.Fatalf("err = %v, want %v", err, boom)
				}
				if got, want := markers(t, f, number) == 0, editErr == nil; got != want {
					t.Errorf("marker retracted by the failed run: %t, want %t", got, want)
				}

				tt.then(t, f)
				rep := propose(t, f)
				if rep.Opened || !f.Pulls[0].Open || markers(t, f, number) != 0 {
					t.Fatalf("the proposal must stay open with no marker: pulls %+v, steps %+v", f.Pulls, rep.Steps)
				}
				if said := strings.Contains(detailOf(rep, "stale proposal"), "stays open after all"); said != (editErr != nil) {
					t.Errorf("steps %+v", rep.Steps)
				}

				if err := f.ClosePullRequest(context.Background(), number); err != nil {
					t.Fatal(err)
				}
				if rep := propose(t, f); rep.Opened || len(f.Pulls) != 1 || !strings.Contains(detailOf(rep, "upgrade"), "declines "+staleTarget) {
					t.Errorf("pulls %+v, steps %+v", f.Pulls, rep.Steps)
				}
			})
		}
	}
}

// EC-7: a close that the platform reports as failed, but made, still declines nothing.
func TestACloseThatWasMadeKeepsItsMarker(t *testing.T) {
	f := proposed(t)
	changeRunners(t, f)
	boom := errors.New("boom")
	b := &brokenAdmin{fakeAdmin: f, closeErr: boom, closes: true}
	if _, err := Run(context.Background(), b, catalog(t), proposal(staleTarget)); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	if rep := propose(t, f); !rep.Opened || len(f.Pulls) != 2 {
		t.Errorf("pulls %+v, steps %+v", f.Pulls, rep.Steps)
	}
}

// FR-7, EC-12: once its pull request is closed, a branch that holds a person's commit is not deleted.
func TestABranchWithAPersonsCommitSurvivesItsPullRequest(t *testing.T) {
	const branch = BranchPrefix + staleTarget
	ctx := context.Background()
	byHand := func(t *testing.T, f *fakeAdmin) {
		push(t, f, branch, map[string]string{harnessYAML: "by hand"})
	}
	tests := []struct {
		name string
		run  func(t *testing.T, f *fakeAdmin) Report // closes the pull request, with a push before or during
	}{
		{"superseded", func(t *testing.T, f *fakeAdmin) Report {
			byHand(t, f)
			if _, err := Run(ctx, f, catalog(t), proposal("v0.18.0")); err != nil {
				t.Fatal(err)
			}
			return propose(t, f)
		}},
		{"pushed while the bot comments", func(t *testing.T, f *fakeAdmin) Report {
			changeRunners(t, f)
			return propose(t, &brokenAdmin{fakeAdmin: f, onComment: func() { byHand(t, f) }})
		}},
		{"pushed while the bot closes", func(t *testing.T, f *fakeAdmin) Report {
			changeRunners(t, f)
			return propose(t, &brokenAdmin{fakeAdmin: f, onClose: func() { byHand(t, f) }})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := proposed(t)
			rep := tt.run(t, f)
			for _, when := range []string{"this run", "a later run"} {
				if got, _, err := f.Memory.FileContent(ctx, branch, harnessYAML); err != nil || got != "by hand" {
					t.Fatalf("%s: the person's commit is gone: %q, %v", when, got, err)
				}
				if rep.Opened || strings.Contains(openHeads(f), branch) || !strings.Contains(detailOf(rep, "upgrade"), "not the commit the bot recorded") {
					t.Errorf("%s: open %q, steps %+v", when, openHeads(f), rep.Steps)
				}
				rep = propose(t, f)
			}
		})
	}
}

// NFR-4: a branch whose head is not in the closed pull request is made again only when nothing would be
// lost.
func TestALeftoverBranchAfterAClosedPullRequest(t *testing.T) {
	const branch = BranchPrefix + staleTarget
	tests := []struct {
		name  string
		setup func(t *testing.T, f *fakeAdmin)
		opens bool
	}{
		{"what a failed run made", func(*testing.T, *fakeAdmin) {}, true},
		{"one commit with other content", func(t *testing.T, f *fakeAdmin) {
			push(t, f, "main", map[string]string{ProjectFile: customProject})
		}, false},
		{"already on the default branch", func(t *testing.T, f *fakeAdmin) {
			files := f.files
			f.MergeBranch("main", branch)
			f.Files["main"] = files // a later commit took the upgrade back
		}, true},
		{"recorded in a merged pull request", func(t *testing.T, f *fakeAdmin) {
			push(t, f, "main", map[string]string{ProjectFile: customProject})
			head, err := f.BranchHead(context.Background(), branch)
			if err != nil {
				t.Fatal(err)
			}
			pr, err := f.CreatePullRequest(context.Background(), forge.PullRequest{Head: branch, Base: "main", Body: headMarker(head)})
			if err != nil {
				t.Fatal(err)
			}
			for i := range f.Pulls {
				if f.Pulls[i].Number == pr.Number {
					f.Pulls[i].Open, f.Pulls[i].Merged = false, true
				}
			}
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := proposed(t)
			changeRunners(t, f)
			f.prErr = errors.New("boom")
			if _, err := Run(context.Background(), f, catalog(t), proposal(staleTarget)); !errors.Is(err, f.prErr) {
				t.Fatalf("err = %v, want %v", err, f.prErr)
			}
			f.prErr = nil
			// The in-memory forge gives the first commit of a branch the same hash each time.
			f.Pulls[0].Body = headMarker("another commit")
			tt.setup(t, f)
			deleted := len(f.deleted)
			rep := propose(t, f)
			if rep.Opened != tt.opens || (len(f.deleted) > deleted) != tt.opens {
				t.Errorf("opened %t, deleted %v, want %t; steps %+v", rep.Opened, f.deleted[deleted:], tt.opens, rep.Steps)
			}
		})
	}
}

// movingAdmin is a repository where a person pushes to the proposal while the job checks it.
type movingAdmin struct {
	*fakeAdmin
	push func()
}

func (m *movingAdmin) Commit(ctx context.Context, sha string) (forge.Commit, error) {
	c, err := m.fakeAdmin.Commit(ctx, sha)
	m.push()
	return c, err
}

func TestAPushDuringTheCheckIsKept(t *testing.T) {
	f := proposed(t)
	changeRunners(t, f)
	m := &movingAdmin{fakeAdmin: f, push: func() { push(t, f, BranchPrefix+staleTarget, map[string]string{harnessYAML: "by hand"}) }}
	rep := propose(t, m)
	if rep.Opened || len(f.Pulls) != 1 || !f.Pulls[0].Open || !strings.Contains(detailOf(rep, "upgrade pull request"), "has just moved") {
		t.Errorf("pulls %+v, steps %+v", f.Pulls, rep.Steps)
	}
}

// Only the repository's own job makes a proposal again, and a dry run only says so.
func TestAStaleProposalIsNotReplaced(t *testing.T) {
	dry := proposal(staleTarget)
	dry.DryRun = true
	for name, o := range map[string]Options{"by hand": opts(staleTarget), "dry run": dry} {
		t.Run(name, func(t *testing.T) {
			f := proposed(t)
			changeRunners(t, f)
			rep, err := Run(context.Background(), f, catalog(t), o)
			if err != nil {
				t.Fatal(err)
			}
			if rep.Opened || len(f.Pulls) != 1 || !f.Pulls[0].Open || len(comments(t, f, f.Pulls[0].Number)) != 0 {
				t.Errorf("pulls %+v, report %+v", f.Pulls, rep)
			}
			if want := map[bool]string{true: "dry-run", false: "missing"}[o.DryRun]; statusOf(rep, "stale proposal") != want {
				t.Errorf("steps %+v, want the stale proposal %s", rep.Steps, want)
			}
		})
	}
}
