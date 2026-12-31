package upgrade

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
)

const (
	autoFrom   = "v0.21.0"
	autoTarget = "v0.23.0"
	autoBranch = BranchPrefix + autoTarget
	autoKey    = "\nupgrades: auto\n"

	quietNotes = "## v0.23.0\n\n- **B.** **Action:** optional. Look.\n\n## v0.22.0\n\n- **A.** **Action:** none.\n\n## v0.21.0\n\n- **Installed.** **Action:** required. Act.\n"
)

// autoRepo is a repository on autoFrom with upgrades: auto.
func autoRepo(t *testing.T) *fakeAdmin {
	t.Helper()
	f := onboarded(t, autoFrom)
	f.files[ProjectFile] += autoKey
	return f
}

func runAuto(t *testing.T, f forge.Admin, notes fs.FS) Report {
	t.Helper()
	opt := proposal(autoTarget)
	opt.Harness = notes
	rep, err := Run(context.Background(), f, catalog(t), opt)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// ci seeds a run on the head of the upgrade branch as it is now. An empty conclusion is a run going.
func ci(t *testing.T, f *fakeAdmin, id int64, workflow, conclusion string) {
	t.Helper()
	head, err := f.BranchHead(context.Background(), autoBranch)
	if err != nil {
		t.Fatal(err)
	}
	r := forge.Run{ID: id, Commit: head, Workflow: workflow, Status: forge.RunCompleted, Conclusion: conclusion}
	if conclusion == "" {
		r.Status = forge.RunInProgress
	}
	f.SetRun(r)
}

func greenCI(t *testing.T, f *fakeAdmin) { ci(t, f, 1, "ci.yaml", forge.RunSuccess) }

func merges(f *fakeAdmin) int {
	n := 0
	for _, message := range f.Commits["main"] {
		if strings.HasPrefix(message, "Merge pull request") {
			n++
		}
	}
	return n
}

func openIssues(t *testing.T, f *fakeAdmin) []forge.Issue {
	t.Helper()
	is, err := f.Memory.ListIssues(context.Background(), forge.ListFilter{Open: true})
	if err != nil {
		t.Fatal(err)
	}
	return is
}

// AC-4, AC-7, AC-27: the run that opens the proposal waits for CI, and a later one merges it.
func TestAutoMergesOnceCISucceeds(t *testing.T) {
	f := autoRepo(t)
	rep := runAuto(t, f, notesDir(quietNotes))
	if !rep.Opened || rep.Outcome.Status != OutcomeWaits || !strings.Contains(rep.Outcome.Why, "CI has not started") {
		t.Fatalf("report %+v", rep)
	}
	body := f.Pulls[0].Body
	for _, want := range []string{"The bot merges this pull request", "its CI has succeeded", "no release it brings has a `required` note", "close it, which declines this release"} {
		if !strings.Contains(body, want) {
			t.Errorf("the description misses %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "Your choice") {
		t.Error("the description still leaves the merge to a person")
	}

	ci(t, f, 1, "ci.yaml", "")
	ci(t, f, 2, "lint.yaml", forge.RunSuccess)
	if rep := runAuto(t, f, notesDir(quietNotes)); rep.Outcome.Status != OutcomeWaits || !strings.Contains(rep.Outcome.Why, "still running: ci.yaml") {
		t.Fatalf("outcome %+v", rep.Outcome)
	}
	if merges(f) != 0 || len(comments(t, f, f.Pulls[0].Number)) != 0 {
		t.Fatal("while CI runs, nothing is merged or said")
	}

	greenCI(t, f)
	ci(t, f, 3, "docs.yaml", forge.RunSkipped)
	ci(t, f, 4, "agents.yaml", forge.RunFailure) // the engine's own runs are no CI
	rep = runAuto(t, f, notesDir(quietNotes))
	if rep.Outcome.Status != OutcomeMerged || !f.Pulls[0].Merged || merges(f) != 1 {
		t.Fatalf("outcome %+v, pull %+v", rep.Outcome, f.Pulls[0])
	}
	if got := f.Files["main"][harnessYAML]; !strings.Contains(got, "HARNESS_VERSION: "+autoTarget) {
		t.Error("the default branch does not hold the upgrade")
	}
	if len(comments(t, f, f.Pulls[0].Number)) != 0 || len(openIssues(t, f)) != 0 {
		t.Error("a merge needs no comment and no issue")
	}

	f.files = f.Files["main"]
	if rep := runAuto(t, f, notesDir(quietNotes)); rep.Outcome.Status != OutcomeNothing || merges(f) != 1 || len(f.Pulls) != 1 {
		t.Errorf("a run after the merge: %+v", rep)
	}
}

// AC-16, EC-6: with a minimum age, a newer release that has reached it replaces the proposal that waits.
func TestANewerReleaseReplacesTheProposalUnderAMinimumAge(t *testing.T) {
	f := autoRepo(t)
	f.files[ProjectFile] += "upgrades_min_age: 6h\n"
	if _, err := Run(context.Background(), f, catalog(t), proposal("v0.22.0")); err != nil {
		t.Fatal(err)
	}
	runAuto(t, f, notesDir(quietNotes))
	if got := openHeads(f); got != autoBranch {
		t.Errorf("open: %s, want only %s", got, autoBranch)
	}
}

// TD-12, NFR-4: a proposal opened before the minimum age was set waits for its own age, and the run opens
// no second one to the older release that has reached it.
func TestAProposalToAYoungerReleaseWaits(t *testing.T) {
	const older = "v0.22.0"
	tests := map[string]struct {
		keys, author string
		open         string
	}{
		"auto with an age":        {autoKey + "upgrades_min_age: 6h\n", "", autoBranch},
		"auto with no age":        {autoKey, "", autoBranch + " " + BranchPrefix + older},
		"propose with an age":     {"\nupgrades_min_age: 6h\n", "", autoBranch + " " + BranchPrefix + older},
		"a person's pull request": {autoKey + "upgrades_min_age: 6h\n", "alice", autoBranch + " " + BranchPrefix + older},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			f := onboarded(t, autoFrom)
			runAuto(t, f, notesDir(quietNotes))
			greenCI(t, f)
			if tt.author != "" {
				f.Pulls[0].Author = tt.author
			}
			push(t, f, "main", map[string]string{ProjectFile: customProject + tt.keys})
			rep, err := Run(context.Background(), f, catalog(t), proposal(older))
			if err != nil {
				t.Fatal(err)
			}
			if got := openHeads(f); got != tt.open || merges(f) != 0 {
				t.Errorf("open %q, merges %d; want %q", got, merges(f), tt.open)
			}
			if waits := strings.Contains(rep.Outcome.Why, autoTarget+", which waits to be 6h0m0s old"); waits != (tt.open == autoBranch) {
				t.Errorf("why: %s", rep.Outcome.Why)
			}
		})
	}
}

// AC-2, NFR-5: only the repository's own job under upgrades: auto merges.
func TestOnlyAutoMerges(t *testing.T) {
	byHand := opts(autoTarget)
	dry := proposal(autoTarget)
	dry.DryRun = true
	tests := []struct {
		name, key string
		opt       Options
		outcome   string
	}{
		{"no key", "", proposal(autoTarget), OutcomeWaits},
		{"propose", "\nupgrades: propose\n", proposal(autoTarget), OutcomeWaits},
		{"off", "\nupgrades: off\n", proposal(autoTarget), OutcomeNothing},
		{"auto, by hand", autoKey, byHand, ""},
		{"auto, dry run", autoKey, dry, OutcomeWouldMerge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := autoRepo(t)
			runAuto(t, f, notesDir(quietNotes))
			greenCI(t, f)
			push(t, f, "main", map[string]string{ProjectFile: customProject + tt.key + "# set by the owner\n"})
			tt.opt.Harness = notesDir(quietNotes)
			rep, err := Run(context.Background(), f, catalog(t), tt.opt)
			if err != nil {
				t.Fatal(err)
			}
			if merges(f) != 0 || !f.Pulls[0].Open || rep.Outcome.Status != tt.outcome {
				t.Errorf("merges %d, outcome %+v, want %q", merges(f), rep.Outcome, tt.outcome)
			}
			if n := len(comments(t, f, f.Pulls[0].Number)); n != 0 {
				t.Errorf("%d comments, want none", n)
			}
		})
	}
}

// AC-5, AC-6, AC-8, AC-9, AC-10, AC-20, AC-23: what a person must act on leaves the pull request open,
// and is said on it once for each head.
func TestAutoStatesWhyItDoesNotMerge(t *testing.T) {
	const branch = autoBranch
	type repo = fakeAdmin
	none := func(*testing.T, *repo) {}
	tests := []struct {
		name   string
		notes  string
		before func(t *testing.T, f *repo) // before the pull request is opened
		after  func(t *testing.T, f *repo) // before the next run
		want   []string
	}{
		{"a required note in a skipped release",
			strings.Replace(quietNotes, "**A.** **Action:** none.", "**Rotate the key (#12).** **Action:** required. Do it.", 1), none, greenCI,
			[]string{"Release v0.22.0 asks for a person: “Rotate the key ([#12](" + HarnessURL + "/issues/12)).”"}},
		{"a note with no level", strings.Replace(quietNotes, "**A.** **Action:** none.", "A plain note. No change needed.", 1), none, greenCI,
			[]string{"Release v0.22.0 has a note with no readable action level, which counts as `required`: “A plain note."}},
		{"a section with no entry", strings.Replace(quietNotes, "- **A.** **Action:** none.", "Text.", 1), none, greenCI,
			[]string{"cannot be read", "v0.22.0 has no entry"}},
		{"no notes of the target", "## v0.22.0\n\n- a. **Action:** none.\n", none, greenCI, []string{"cannot be read", "no section for v0.23.0"}},
		{"CI failed", quietNotes, none, func(t *testing.T, f *repo) {
			greenCI(t, f)
			ci(t, f, 2, "lint.yaml", forge.RunFailure)
		}, []string{"CI did not succeed: `lint.yaml` (failure)."}},
		{"CI cancelled", quietNotes, none, func(t *testing.T, f *repo) { ci(t, f, 2, "ci.yaml", forge.RunCancelled) }, []string{"`ci.yaml` (cancelled)"}},
		{"a run did not start", quietNotes, none, func(t *testing.T, f *repo) { ci(t, f, 2, "ci.yaml", "action_required") }, []string{"`ci.yaml` (action_required)"}},
		{"a rerun failed", quietNotes, none, func(t *testing.T, f *repo) {
			greenCI(t, f)
			ci(t, f, 2, "ci.yaml", forge.RunFailure)
		}, []string{"`ci.yaml` (failure)"}},
		{"all runs skipped", quietNotes, none, func(t *testing.T, f *repo) { ci(t, f, 2, "ci.yaml", forge.RunSkipped) }, []string{"No CI check of this repository succeeded"}},
		{"only the reconcile", quietNotes, none, func(t *testing.T, f *repo) { ci(t, f, 2, "harness.yaml", forge.RunSuccess) }, []string{"No CI check ran on this pull request"}},
		{"only another workflow of the harness", quietNotes, none, func(t *testing.T, f *repo) { ci(t, f, 2, "harness-upgrade.yaml", forge.RunSuccess) }, []string{"No CI check of this repository succeeded"}},
		{"no run", quietNotes, none, none, []string{"No CI check ran"}},
		{"a hand edit", quietNotes, func(_ *testing.T, f *repo) { f.files[harnessYAML] += "# mine\n" }, greenCI,
			[]string{"edited by hand on `main`", "`" + harnessYAML + "`"}},
		{"no record", quietNotes, func(_ *testing.T, f *repo) { delete(f.files, onboard.RecordFile) }, greenCI,
			[]string{"`main` has no `" + onboard.RecordFile + "`", "by hand creates it"}},
		{"two reasons in one comment", quietNotes, none, func(t *testing.T, f *repo) {
			push(t, f, "main", map[string]string{harnessYAML: f.files[harnessYAML] + "# mine\n"})
			// Git merges the two changes; the in-memory forge compares whole files and reports a conflict.
			f.SetMergeState(f.Pulls[0].Number, forge.MergeClean)
			ci(t, f, 2, "ci.yaml", forge.RunFailure)
		}, []string{"edited by hand", "CI did not succeed"}},
		{"a draft", quietNotes, none, func(t *testing.T, f *repo) {
			greenCI(t, f)
			f.Pulls[0].Draft = true
		}, []string{"It is a draft"}},
		{"a draft whose merge state Gitea does not give", quietNotes, none, func(t *testing.T, f *repo) {
			greenCI(t, f)
			f.Pulls[0].Draft = true
			f.SetMergeState(f.Pulls[0].Number, forge.MergeDraft)
		}, []string{"It is a draft"}},
		{"such a draft, with another reason", quietNotes, none, func(t *testing.T, f *repo) {
			ci(t, f, 1, "ci.yaml", forge.RunFailure)
			f.Pulls[0].Draft = true
			f.SetMergeState(f.Pulls[0].Number, forge.MergeDraft)
		}, []string{"It is a draft", "CI did not succeed"}},
		{"made a draft while the run reads it", quietNotes, none, func(t *testing.T, f *repo) {
			greenCI(t, f)
			f.SetMergeState(f.Pulls[0].Number, forge.MergeDraft)
		}, []string{"It is a draft"}},
		{"a person's commit", quietNotes, none, func(t *testing.T, f *repo) {
			push(t, f, branch, map[string]string{"README.md": "mine"})
			greenCI(t, f)
		}, []string{"not the commit the bot recorded"}},
		{"a person's commit, recorded in the description", quietNotes, none, func(t *testing.T, f *repo) {
			push(t, f, branch, map[string]string{"README.md": "mine"})
			greenCI(t, f)
			head, err := f.BranchHead(context.Background(), branch)
			if err != nil {
				t.Fatal(err)
			}
			f.Pulls[0].Body = headMarker(head)
		}, []string{"does not hold the parent"}},
		{"opened by a person", quietNotes, none, func(t *testing.T, f *repo) {
			greenCI(t, f)
			f.Pulls[0].Author = "alice"
		}, []string{"alice opened it, not the bot"}},
		{"into another branch", quietNotes, none, func(t *testing.T, f *repo) {
			greenCI(t, f)
			f.Pulls[0].Base = "next"
		}, []string{"it goes into next"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := autoRepo(t)
			tt.before(t, f)
			runAuto(t, f, notesDir(tt.notes))
			tt.after(t, f)
			for range 2 {
				rep := runAuto(t, f, notesDir(tt.notes))
				if merges(f) != 0 || len(f.Pulls) != 1 || !f.Pulls[0].Open || rep.Outcome.Status != OutcomeBlocked {
					t.Fatalf("pulls %+v, outcome %+v", f.Pulls, rep.Outcome)
				}
			}
			said := comments(t, f, f.Pulls[0].Number)
			if len(said) != 1 {
				t.Errorf("%d comments, want one", len(said))
			}
			all := ""
			for _, c := range said {
				all += c.Body + "\n"
			}
			for _, want := range tt.want {
				if strings.Count(all, want) != 1 {
					t.Errorf("%q is said %d times, want once:\n%s", want, strings.Count(all, want), all)
				}
			}
			if is := openIssues(t, f); len(is) != 0 {
				t.Errorf("issues %+v, want none", is)
			}
		})
	}
}

// FR-9: a reason is said again for another head, and only the bot's own marker says that it was said.
func TestAReasonIsSaidOncePerHead(t *testing.T) {
	f := autoRepo(t)
	runAuto(t, f, notesDir(quietNotes))
	number := f.Pulls[0].Number
	head, err := f.BranchHead(context.Background(), autoBranch)
	if err != nil {
		t.Fatal(err)
	}
	const none = "No CI check ran on this pull request, so nothing says that the upgrade works."
	f.AddComment(number, "alice", blockedMarker(head, none))
	runAuto(t, f, notesDir(quietNotes))
	if said := comments(t, f, number); len(said) != 2 || !strings.Contains(said[1].Body, none) {
		t.Fatalf("comments %+v", said)
	}
	for range 2 { // each push is a head of its own
		push(t, f, autoBranch, map[string]string{"README.md": f.Files[autoBranch]["README.md"] + "x"})
		runAuto(t, f, notesDir(quietNotes))
		runAuto(t, f, notesDir(quietNotes))
	}
	if n := len(comments(t, f, number)); n != 4 {
		t.Errorf("%d comments, want one more for each push", n)
	}
}

// AC-21, EC-12: a conflicting proposal that holds a person's commit keeps it, and says why it waits.
func TestAutoKeepsAPersonsCommitInAConflict(t *testing.T) {
	f := autoRepo(t)
	runAuto(t, f, notesDir(quietNotes))
	push(t, f, autoBranch, map[string]string{harnessYAML: "by hand"})
	push(t, f, "main", map[string]string{harnessYAML: strings.ReplaceAll(f.files[harnessYAML], "HARNESS_VERSION: "+autoFrom, "HARNESS_VERSION: "+autoFrom+" # ours")})
	greenCI(t, f)
	rep := runAuto(t, f, notesDir(quietNotes))
	if got := f.Files[autoBranch][harnessYAML]; got != "by hand" || merges(f) != 0 || !f.Pulls[0].Open || rep.Outcome.Status != OutcomeBlocked {
		t.Errorf("file %q, outcome %+v", got, rep.Outcome)
	}
	if said := comments(t, f, f.Pulls[0].Number); len(said) != 1 || !strings.Contains(said[0].Body, "not the commit the bot recorded") {
		t.Errorf("comments %+v", said)
	}
}

// AC-18: a proposal made again is checked, and merged, as any other.
func TestAutoMergesAProposalMadeAgain(t *testing.T) {
	f := autoRepo(t)
	runAuto(t, f, notesDir(quietNotes))
	push(t, f, "main", map[string]string{ProjectFile: customProject + smallSyncBlock + autoKey})
	if rep := runAuto(t, f, notesDir(quietNotes)); !rep.Opened || len(f.Pulls) != 2 || rep.Outcome.Status != OutcomeWaits {
		t.Fatalf("pulls %+v, outcome %+v", f.Pulls, rep.Outcome)
	}
	greenCI(t, f)
	if rep := runAuto(t, f, notesDir(quietNotes)); rep.Outcome.Status != OutcomeMerged || !f.Pulls[1].Merged || f.Pulls[0].Merged {
		t.Errorf("pulls %+v, outcome %+v", f.Pulls, rep.Outcome)
	}
}

// AC-25, EC-16: a proposal opened under propose is merged once the mode is auto. Its description
// follows the mode, both ways, and keeps the rest.
func TestAutoMergesAProposalOpenedUnderPropose(t *testing.T) {
	f := onboarded(t, autoFrom)
	runAuto(t, f, notesDir(quietNotes))
	before := f.Pulls[0].Body
	if !strings.Contains(before, choicePropose) {
		t.Fatalf("body:\n%s", before)
	}
	push(t, f, "main", map[string]string{ProjectFile: customProject + autoKey})
	ci(t, f, 1, "ci.yaml", "")
	runAuto(t, f, notesDir(quietNotes))
	if got := f.Pulls[0].Body; got != strings.Replace(before, choicePropose, choiceAuto, 1) {
		t.Errorf("under auto, the body is:\n%s", got)
	}
	push(t, f, "main", map[string]string{ProjectFile: customProject})
	runAuto(t, f, notesDir(quietNotes))
	if got := f.Pulls[0].Body; got != before {
		t.Errorf("under propose again, the body is:\n%s", got)
	}

	push(t, f, "main", map[string]string{ProjectFile: customProject + autoKey})
	greenCI(t, f)
	if rep := runAuto(t, f, notesDir(quietNotes)); rep.Outcome.Status != OutcomeMerged || len(f.Pulls) != 1 || !f.Pulls[0].Merged {
		t.Errorf("pulls %+v, outcome %+v", f.Pulls, rep.Outcome)
	}
}

// AC-29, EC-19: while the platform has not finished its conflict check, nothing is merged or said, even
// when a reason stands. Once the state is clean, the run merges, or states the reason in one comment.
func TestAutoWaitsForTheMergeState(t *testing.T) {
	requiredNotes := strings.Replace(quietNotes, "**A.** **Action:** none.", "**A.** **Action:** required. Do it.", 1)
	failedCI := func(t *testing.T, f *fakeAdmin) { ci(t, f, 1, "ci.yaml", forge.RunFailure) }
	tests := []struct {
		name, notes string
		ci          func(t *testing.T, f *fakeAdmin)
		reason      string // empty when nothing but the merge state holds the proposal
	}{
		{"nothing else holds it", quietNotes, greenCI, ""},
		{"a required note", requiredNotes, greenCI, "Release v0.22.0 asks for a person"},
		{"CI failed", quietNotes, failedCI, "CI did not succeed"},
		{"a draft", quietNotes, func(t *testing.T, f *fakeAdmin) { // GitHub computes the state of a draft too
			greenCI(t, f)
			f.Pulls[0].Draft = true
		}, "It is a draft"},
	}
	for _, tt := range tests {
		for _, state := range []forge.MergeState{forge.MergeUnknown, forge.MergeConflict} {
			t.Run(tt.name+", "+state.String(), func(t *testing.T) {
				f := autoRepo(t)
				runAuto(t, f, notesDir(quietNotes)) // opens it, and says nothing
				number := f.Pulls[0].Number
				tt.ci(t, f)
				f.SetMergeState(number, state)
				for range 2 {
					rep := runAuto(t, f, notesDir(tt.notes))
					if rep.Outcome.Status != OutcomeWaits || !strings.Contains(rep.Outcome.Why, "the next run looks again") || !strings.Contains(rep.Outcome.Why, tt.reason) {
						t.Errorf("while pending: outcome %+v", rep.Outcome)
					}
				}
				if merges(f) != 0 || len(comments(t, f, number)) != 0 || len(openIssues(t, f)) != 0 {
					t.Errorf("while pending: %d merges, comments %+v, issues %+v", merges(f), comments(t, f, number), openIssues(t, f))
				}

				f.SetMergeState(number, forge.MergeClean)
				rep := runAuto(t, f, notesDir(tt.notes))
				said := comments(t, f, number)
				if tt.reason == "" {
					if rep.Outcome.Status != OutcomeMerged || len(said) != 0 {
						t.Errorf("once clean: outcome %+v, comments %+v", rep.Outcome, said)
					}
					return
				}
				if rep.Outcome.Status != OutcomeBlocked || merges(f) != 0 || len(said) != 1 || !strings.Contains(said[0].Body, tt.reason) {
					t.Errorf("once clean: outcome %+v, comments %+v", rep.Outcome, said)
				}
			})
		}
	}
}

// ciAdmin is a repository whose Actions cannot be read, or where something happens once they were: it
// is the last read before the merge.
type ciAdmin struct {
	*fakeAdmin
	err    error
	onRead func()
}

func (c *ciAdmin) CommitRuns(ctx context.Context, sha string) ([]forge.Run, error) {
	if c.err != nil {
		return nil, c.err
	}
	runs, err := c.fakeAdmin.CommitRuns(ctx, sha)
	if c.onRead != nil {
		c.onRead()
	}
	return runs, err
}

// AC-31, EC-20: a bot that may not read Actions merges nothing, and names the permission once.
func TestAutoNamesTheMissingActionsPermission(t *testing.T) {
	for _, cause := range []error{forge.ErrForbidden, forge.ErrNotFound} {
		t.Run(cause.Error(), func(t *testing.T) {
			f := autoRepo(t)
			c := &ciAdmin{fakeAdmin: f, err: cause}
			for range 2 {
				if rep := runAuto(t, c, notesDir(quietNotes)); rep.Outcome.Status != OutcomeBlocked || merges(f) != 0 {
					t.Fatalf("outcome %+v", rep.Outcome)
				}
			}
			if said := comments(t, f, f.Pulls[0].Number); len(said) != 1 || !strings.Contains(said[0].Body, "the **Actions** permission (read)") {
				t.Errorf("comments %+v", said)
			}
		})
	}
}

// Any other failure to read CI fails the run.
func TestAutoFailsWhenCICannotBeRead(t *testing.T) {
	boom := errors.New("boom")
	f := autoRepo(t)
	if _, err := Run(context.Background(), &ciAdmin{fakeAdmin: f, err: boom}, catalog(t), proposal(autoTarget)); !errors.Is(err, boom) {
		t.Errorf("err = %v, want %v", err, boom)
	}
}

// AC-30, EC-13: a push between the check and the merge merges nothing, and says nothing.
func TestAutoWaitsWhenTheHeadMoves(t *testing.T) {
	f := autoRepo(t)
	runAuto(t, f, notesDir(quietNotes))
	greenCI(t, f)
	c := &ciAdmin{fakeAdmin: f, onRead: func() { push(t, f, autoBranch, map[string]string{"README.md": "mine"}) }}
	rep := runAuto(t, c, notesDir(quietNotes))
	if rep.Outcome.Status != OutcomeWaits || !strings.Contains(rep.Outcome.Why, "head moved") || merges(f) != 0 {
		t.Errorf("outcome %+v", rep.Outcome)
	}
	if len(comments(t, f, f.Pulls[0].Number)) != 0 || len(openIssues(t, f)) != 0 {
		t.Error("a head that moved opens no issue and writes no comment")
	}
}

// FR-13, EC-19: a merge call that answers "pending", after the check saw a clean state, opens no issue
// and writes no comment. The next run merges.
func TestAutoWaitsWhenTheMergeIsPending(t *testing.T) {
	for _, state := range []forge.MergeState{forge.MergeUnknown, forge.MergeConflict} {
		t.Run(state.String(), func(t *testing.T) {
			f := autoRepo(t)
			runAuto(t, f, notesDir(quietNotes))
			greenCI(t, f)
			number := f.Pulls[0].Number
			c := &ciAdmin{fakeAdmin: f, onRead: func() { f.SetMergeState(number, state) }}
			rep := runAuto(t, c, notesDir(quietNotes))
			if rep.Outcome.Status != OutcomeWaits || !strings.Contains(rep.Outcome.Why, "merge is pending") || merges(f) != 0 {
				t.Errorf("outcome %+v", rep.Outcome)
			}
			if len(comments(t, f, number)) != 0 || len(openIssues(t, f)) != 0 {
				t.Error("a pending merge opens no issue and writes no comment")
			}
			f.SetMergeState(number, forge.MergeClean)
			if rep := runAuto(t, f, notesDir(quietNotes)); rep.Outcome.Status != OutcomeMerged || merges(f) != 1 {
				t.Errorf("the next run: outcome %+v", rep.Outcome)
			}
		})
	}
}

// commitAdmin is a repository that reports its commits changed by shape.
type commitAdmin struct {
	*fakeAdmin
	shape func(*forge.Commit)
}

func (a *commitAdmin) Commit(ctx context.Context, sha string) (forge.Commit, error) {
	c, err := a.fakeAdmin.Commit(ctx, sha)
	a.shape(&c)
	return c, err
}

// TD-7: a head that the description records, and whose files are right, is still not merged when it is
// not a commit the bot makes: a merge commit, or one whose changes cannot all be listed.
func TestAutoMergesOnlyACommitTheBotMakes(t *testing.T) {
	for name, shape := range map[string]func(*forge.Commit){
		"a merge commit":          func(c *forge.Commit) { c.Parents = []string{c.Parents[0], "another parent"} },
		"an incomplete file list": func(c *forge.Commit) { c.Changed.Complete = false },
	} {
		t.Run(name, func(t *testing.T) {
			f := autoRepo(t)
			runAuto(t, f, notesDir(quietNotes))
			greenCI(t, f)
			rep := runAuto(t, &commitAdmin{fakeAdmin: f, shape: shape}, notesDir(quietNotes))
			if rep.Outcome.Status != OutcomeBlocked || !strings.Contains(rep.Outcome.Why, "is not a commit the bot makes") || merges(f) != 0 || !f.Pulls[0].Open {
				t.Errorf("merges %d, outcome %+v", merges(f), rep.Outcome)
			}
		})
	}
}

// AC-19, EC-10: two overlapping runs make one merge.
func TestOverlappingRunsMergeOnce(t *testing.T) {
	f := autoRepo(t)
	runAuto(t, f, notesDir(quietNotes))
	greenCI(t, f)
	c := &ciAdmin{fakeAdmin: f, onRead: func() { runAuto(t, f, notesDir(quietNotes)) }}
	rep := runAuto(t, c, notesDir(quietNotes))
	if merges(f) != 1 || rep.Outcome.Status != OutcomeMerged || len(f.Pulls) != 1 || len(comments(t, f, f.Pulls[0].Number)) != 0 {
		t.Errorf("merges %d, outcome %+v", merges(f), rep.Outcome)
	}
}

// A reason that cannot be said fails the run, for a refused merge too.
func TestAutoFailsWhenAReasonCannotBeSaid(t *testing.T) {
	boom := errors.New("boom")
	for name, refused := range map[string]string{"CI failed": "", "merge refused": "not allowed"} {
		t.Run(name, func(t *testing.T) {
			f := autoRepo(t)
			runAuto(t, f, notesDir(quietNotes))
			f.MergeRefused = refused
			if refused != "" {
				greenCI(t, f)
			} else {
				ci(t, f, 1, "ci.yaml", forge.RunFailure)
			}
			opt := proposal(autoTarget)
			opt.Harness = notesDir(quietNotes)
			if _, err := Run(context.Background(), &brokenAdmin{fakeAdmin: f, commentErr: boom}, catalog(t), opt); !errors.Is(err, boom) {
				t.Errorf("err = %v, want %v", err, boom)
			}
		})
	}
}

// AC-14, EC-5: a merge that branch protection refuses is said on the pull request and in one issue,
// which names the setting to change. The next run after the change merges.
func TestAutoReportsARefusedMerge(t *testing.T) {
	f := autoRepo(t)
	runAuto(t, f, notesDir(quietNotes))
	greenCI(t, f)
	f.MergeRefused = "User not allowed to merge PR"
	for range 2 {
		rep := runAuto(t, f, notesDir(quietNotes))
		if merges(f) != 0 || !f.Pulls[0].Open || rep.Refused == nil || rep.Refused.Cause != CauseMergeRefused {
			t.Fatalf("report %+v", rep)
		}
	}
	is := openIssues(t, f)
	if len(is) != 1 {
		t.Fatalf("issues %+v, want one", is)
	}
	for _, want := range []string{CauseMergeRefused.marker(), "User not allowed to merge PR", "protection of the default branch", "allow the bot to merge"} {
		if !strings.Contains(is[0].Body, want) {
			t.Errorf("the issue misses %q:\n%s", want, is[0].Body)
		}
	}
	if said := comments(t, f, f.Pulls[0].Number); len(said) != 1 || !strings.Contains(said[0].Body, "User not allowed to merge PR") {
		t.Errorf("comments %+v", said)
	}
	f.MergeRefused = ""
	if rep := runAuto(t, f, notesDir(quietNotes)); rep.Outcome.Status != OutcomeMerged {
		t.Errorf("outcome %+v", rep.Outcome)
	}
}
