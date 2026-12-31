package upgrade

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/ciruns"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
)

// The outcomes of a run of the repository's own job.
const (
	OutcomeMerged  = "merged"
	OutcomeWaits   = "waits"
	OutcomeBlocked = "blocked"
	// OutcomeNothing: there is no pull request to merge.
	OutcomeNothing = "nothing to merge"
	// OutcomeWouldMerge is OutcomeMerged in a dry run.
	OutcomeWouldMerge = "would merge"
)

// Outcome is how a run of the repository's own job ends, in one line: an Outcome* status, and why.
type Outcome struct{ Status, Why string }

// Who merges a proposal, as its description says: one paragraph of one line each, so that a run finds
// and replaces it when the mode of the repository has changed.
const (
	choicePropose = "**Your choice:** merge it to upgrade, or close it to decline this release: it is not proposed again, the next one is. To stop the proposals, set `upgrades: off` in `" + ProjectFile + "`."
	choiceAuto    = "**The bot merges this pull request** (`upgrades: auto` in `" + ProjectFile + "`) once its CI has succeeded, if no release it brings has a `required` note, no generated file was edited by hand on the default branch, and its branch holds only the bot's commit. Otherwise it stays open, and a comment says why. To prevent the merge, close it, which declines this release (the next one is proposed), push a commit to its branch, or set `upgrades: propose`."
)

func choice(auto bool) string {
	if auto {
		return choiceAuto
	}
	return choicePropose
}

// openProposal is the open pull request of the target release, as a run found or opened it.
type openProposal struct {
	pr    forge.PullRequest
	check proposalCheck
	// opened is set when this run opened it: its CI may not have started.
	opened bool
	// base is the default branch, current the release it installs, and files what the target renders.
	base, current string
	files         map[string]string
}

// settle ends a run that leaves a proposal open: under upgrades: auto it merges the proposal when
// nothing holds it, and otherwise says on it what a person must know.
func settle(ctx context.Context, f forge.Admin, opt Options, auto bool, p openProposal, rep *Report) error {
	if !opt.DryRun {
		if err := sayWhoMerges(ctx, f, p.pr, auto); err != nil {
			return err
		}
	}
	if !auto {
		rep.Outcome = Outcome{OutcomeWaits, "a person merges or closes " + p.pr.URL}
		return nil
	}
	reasons, waits, err := p.holds(ctx, f, opt)
	if err != nil {
		return err
	}
	switch {
	case p.check.state == proposalWaits:
		// Nothing is said on it before the check has ended: the next run states the reasons that stand.
		rep.Outcome = Outcome{OutcomeWaits, strings.Join(append(waits, reasons...), " ")}
		return nil
	case len(reasons) > 0:
		rep.Outcome = Outcome{OutcomeBlocked, strings.Join(append(reasons, waits...), " ")}
		if opt.DryRun {
			return nil
		}
		return stateReasons(ctx, f, p.pr.Number, p.check.head, reasons)
	case len(waits) > 0:
		rep.Outcome = Outcome{OutcomeWaits, strings.Join(waits, " ")}
		return nil
	case opt.DryRun:
		rep.Outcome = Outcome{OutcomeWouldMerge, p.pr.URL}
		return nil
	}
	err = f.MergePullRequest(ctx, p.pr.Number, p.check.head)
	switch {
	case err == nil:
		rep.Outcome = Outcome{OutcomeMerged, fmt.Sprintf("%s at %s", p.pr.URL, p.check.head)}
		return nil
	case errors.Is(err, forge.ErrHeadMoved), errors.Is(err, forge.ErrMergePending):
		rep.Outcome = Outcome{OutcomeWaits, oneLine(err.Error()) + "; the next run looks again."}
		return nil
	case errors.Is(err, forge.ErrMergeRefused):
		refused := &Refusal{CauseMergeRefused, err}
		reason := fmt.Sprintf("A setting of the repository or a missing right of the bot refuses the merge: %s. An issue says what to change.", oneLine(err.Error()))
		if err := stateReasons(ctx, f, p.pr.Number, p.check.head, []string{reason}); err != nil {
			// Not wrapped as a refusal, which would end the run with success.
			return fmt.Errorf("say that the merge was refused (%v): %w", refused, err)
		}
		return refused
	}
	return err
}

// holds lists what keeps the bot from merging a proposal: the reasons that stand until a person acts,
// and what passes by itself. Nothing in a reason changes from one run to the next while its cause is
// the same, so that it is stated once.
func (p openProposal) holds(ctx context.Context, f forge.Admin, opt Options) (reasons, waits []string, err error) {
	switch p.check.state {
	case proposalKept:
		reasons = append(reasons, "The bot merges only its own upgrade, as it made it: "+p.check.why+".")
	case proposalWaits:
		waits = append(waits, "Not checked to the end: "+p.check.why+".")
	case proposalStale: // it was not made again: this run opened it, and base has just changed
		waits = append(waits, "The next run makes it again: "+p.check.why+".")
	}
	if p.pr.Draft || p.check.state == proposalDraft {
		reasons = append(reasons, "It is a draft: mark it ready for review.")
	}
	reasons = append(reasons, blockingNotes(opt.Harness, p.current, opt.Version)...)

	edited, err := HandEdits(ctx, f, p.base, p.files)
	switch {
	case errors.Is(err, ErrNoRecord):
		reasons = append(reasons, fmt.Sprintf("`%s` has no `%s`, so the bot cannot tell whether a generated file was edited by hand. Merging this pull request by hand creates it.", p.base, onboard.RecordFile))
	case err != nil:
		return nil, nil, err
	case len(edited) > 0:
		reasons = append(reasons, fmt.Sprintf("Generated files were edited by hand on `%s`, and the merge would overwrite them: `%s`.", p.base, strings.Join(edited, "`, `")))
	}
	if p.check.state == proposalKept {
		return reasons, waits, nil // the CI of a head that is not the bot's decides nothing
	}
	reason, wait, err := p.checkCI(ctx, f)
	if err != nil {
		return nil, nil, err
	}
	if reason != "" {
		reasons = append(reasons, reason)
	}
	if wait != "" {
		waits = append(waits, wait)
	}
	return reasons, waits, nil
}

// checkCI reads the latest run of each workflow on the head. Both results are empty when all have ended
// as success or skipped, with a success of a workflow that the harness did not generate. ciruns.Latest
// already leaves out agents.yaml and harness.yaml; the success of any other generated file, such as
// harness-upgrade.yaml, proves nothing about the repository either.
func (p openProposal) checkCI(ctx context.Context, f forge.Admin) (reason, wait string, err error) {
	runs, err := f.CommitRuns(ctx, p.check.head)
	switch {
	case errors.Is(err, forge.ErrForbidden):
		return "The bot may not read the Actions runs of this pull request, so it cannot tell whether CI succeeded: grant it the **Actions** permission (read).", "", nil
	case errors.Is(err, forge.ErrNotFound):
		return "The platform shows the bot no Actions of this repository, so it cannot tell whether CI succeeded: turn Actions on, and grant the bot the **Actions** permission (read).", "", nil
	case err != nil:
		return "", "", fmt.Errorf("read the CI of #%d: %w", p.pr.Number, err)
	}
	latest := ciruns.Latest(runs)
	generated := map[string]bool{}
	for file := range p.files {
		generated[path.Base(file)] = true
	}
	var going, bad []string
	checked := false
	for _, r := range latest {
		switch {
		case !r.Ended():
			going = append(going, r.Workflow)
		case r.Conclusion == forge.RunSuccess:
			checked = checked || !generated[r.Workflow]
		case r.Conclusion != forge.RunSkipped:
			bad = append(bad, fmt.Sprintf("`%s` (%s)", r.Workflow, r.Conclusion))
		}
	}
	slices.Sort(going)
	slices.Sort(bad)
	switch {
	case len(going) > 0:
		return "", "CI is still running: " + strings.Join(going, ", ") + ".", nil
	case len(bad) > 0:
		return "CI did not succeed: " + strings.Join(bad, ", ") + ".", "", nil
	case checked:
		return "", "", nil
	case p.opened:
		return "", "CI has not started yet.", nil
	case len(latest) == 0:
		return "No CI check ran on this pull request, so nothing says that the upgrade works.", "", nil
	}
	return "No CI check of this repository succeeded on this pull request: its runs were skipped, or are those of the harness's own workflows.", "", nil
}

// blockedMarker identifies a reason stated on a proposal for a head commit.
func blockedMarker(head, reason string) string {
	return fmt.Sprintf("<!-- ai-harness:upgrade-blocked head=%s reason=%s -->", head, onboard.Digest(reason)[:16])
}

// stateReasons says on a proposal why the bot does not merge it, in one comment. It leaves out what the
// bot already said for the same head, and comments nothing when that is all.
func stateReasons(ctx context.Context, f forge.Admin, number int64, head string, reasons []string) error {
	said, err := botComments(ctx, f, number)
	if err != nil {
		return err
	}
	fresh := slices.DeleteFunc(slices.Clone(reasons), func(r string) bool {
		return slices.ContainsFunc(said, func(c forge.Comment) bool { return strings.Contains(c.Body, blockedMarker(head, r)) })
	})
	if len(fresh) == 0 {
		return nil
	}
	var b strings.Builder
	for _, r := range fresh {
		b.WriteString(blockedMarker(head, r) + "\n")
	}
	b.WriteString("The bot does not merge this upgrade:\n\n")
	for _, r := range fresh {
		b.WriteString("- " + r + "\n")
	}
	b.WriteString("\nThe `harness-upgrade` job looks again at each run. You can also merge this pull request yourself, or close it to decline the release.")
	if _, err := f.Comment(ctx, number, b.String()); err != nil {
		return fmt.Errorf("comment on #%d: %w", number, err)
	}
	return nil
}

// sayWhoMerges brings the paragraph of a proposal's description that says who merges it in line with the
// mode of the repository. It changes that paragraph only, and nothing when a person rewrote it.
func sayWhoMerges(ctx context.Context, f forge.Admin, pr forge.PullRequest, auto bool) error {
	text := strings.Replace(pr.Body, choice(!auto), choice(auto), 1)
	if text == pr.Body {
		return nil
	}
	if err := f.EditPullRequestBody(ctx, pr.Number, text); err != nil {
		return fmt.Errorf("edit the description of #%d: %w", pr.Number, err)
	}
	return nil
}

// oneLine puts a text on one line.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
