package dispatch

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// Agents may not push CI workflow files (gitops.ProtectedPrefixes): a pull request from a branch of
// the repository runs that branch's workflows with the repository's secrets, before anyone reviews
// it. The engine reverts such changes, but hands them over: it keeps them as a patch and puts it in
// the pull request, for a human to read and apply.

// ciPatchLimit is the largest patch shown in a pull request or a comment. GitHub refuses a body over
// 65536 characters, and the rest of the body needs room.
const ciPatchLimit = 50000

// ciChanges are the agent's reverted changes to CI files, one patch per path. A later attempt of
// the same run replaces the patch of a path it changed again.
type ciChanges map[string]string

func (c ciChanges) paths() []string {
	out := make([]string, 0, len(c))
	for p := range c {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func (c ciChanges) patch() string {
	var b strings.Builder
	for _, p := range c.paths() {
		b.WriteString(c[p])
	}
	return b.String()
}

// changes lists the agent's changes after reverting those to protected paths, which it keeps in
// r.ci for the handoff.
func (r *stateRun) changes(ctx context.Context) ([]string, error) {
	work := r.s.States.Work
	changed, err := work.Changed(ctx)
	if err != nil {
		return nil, err
	}
	prot := gitops.Protected(changed)
	if len(prot) == 0 {
		return changed, nil
	}
	if r.ci == nil {
		r.ci = ciChanges{}
	}
	for _, p := range prot {
		patch, err := work.Patch(ctx, []string{p})
		if err != nil {
			return nil, fmt.Errorf("keep the change to %s: %w", p, err)
		}
		if patch == "" {
			// During a merge, a CI file the merged-in branch changed and the agent did not: not the agent's.
			continue
		}
		r.ci[p] = patch
	}
	if err := work.Restore(ctx, prot); err != nil {
		return nil, err
	}
	r.s.Log.Info("reverted the agent's CI changes, kept as a patch", "issue", r.is.Number, "agent", r.agent.Name, "paths", prot)
	return work.Changed(ctx)
}

// Where the CI changes of ciSection are, from the reader's point of view.
const (
	ciNotInDiff   = "These changes are **not** in this diff"
	ciRunStopped  = "The run stopped before it opened a pull request, so they are kept here; the agent's next run starts without them"
	ciNotInBranch = "They are not on the branch"
)

// applyLead starts the paragraph that says how to apply a handoff; `/ai apply-ci` finds it to
// replace it once the patch is applied (cihandoff.AppliedText).
const applyLead = cihandoff.ApplyLead

// ciSection is the Markdown that hands the CI changes to a human: the files, why the agent could
// not push them, the patch and how to apply it. status says where the changes are (ciNotInDiff…);
// where says where to apply them ("on the branch `ai/4-x`").
func ciSection(c ciChanges, status, where string) string {
	return ciSectionFor(c, status, where, true)
}

// byHandOnly says why a patch on a pull request the harness did not open is applied by hand.
const byHandOnly = "`/ai apply-ci` does not apply it: it works on the harness's own pull requests only"

// ciSectionFor is ciSection; byCommand is false on a pull request the harness did not open, where
// `/ai apply-ci` does not apply (D13), so the section says to apply the patch by hand.
func ciSectionFor(c ciChanges, status, where string, byCommand bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\nThe agent changed CI files, which agents may not push: a branch's workflows run with the repository's secrets before anyone reviews them. %s: %s.\n\n", cihandoff.SectionTitle, status, quoteAll(c.paths()))
	b.WriteString(handoffMarker(c) + "\n\n")
	patch := c.patch()
	if len(patch) > ciPatchLimit {
		fmt.Fprintf(&b, "The patch is %d KB, too large to show here. Make these changes yourself %s, or comment `/ai fix` to have the agent split the work.\n", len(patch)/1024, where)
		return b.String()
	}
	fence := codeFence(patch)
	how := fmt.Sprintf("To apply it as is, comment `/ai apply-ci %s`.", patchDigest(patch))
	if !byCommand {
		how = "Apply it by hand: " + byHandOnly + "."
	}
	fmt.Fprintf(&b, "%s %s: save it as `ci.patch`, run `git apply ci.patch`, commit and push. %s\n\n%s%sdiff\n%s%s\n\n</details>\n", applyLead, where, how, cihandoff.DetailsOpen, fence, patch, fence)
	return b.String()
}

// patchDigest names a shown patch in `/ai apply-ci <digest>` (cihandoff.Digest).
func patchDigest(patch string) string { return cihandoff.Digest(patch) }

// ciStopped is the CI section of the report of a run that ends without a pull request (a question,
// a failure), so a kept patch is never lost; "" when there is none.
func (r *stateRun) ciStopped() string {
	if len(r.ci) == 0 {
		return ""
	}
	return ciSection(r.ci, ciRunStopped, "on the ticket's branch once its pull request is open, or in a pull request of your own")
}

// ciKept tells the agent, on a later attempt of the run, that its CI changes were taken out of the
// working tree on purpose; without it, the agent sees its work gone and writes it again or asks
// (ai-harness-scratch#48). "" before any CI change.
func (r *stateRun) ciKept() string {
	if len(r.ci) == 0 {
		return ""
	}
	return fmt.Sprintf("\n\nNote: the engine took your changes to %s out of the working tree, as it does with every CI file, and keeps them for a human to apply: they are not lost. Do not write them again unless they must change; a new version replaces the kept one.", quoteAll(r.ci.paths()))
}

// withCIKept is t with the note of ciKept after it, as a fixed section: fit never cuts it (FR-5).
func (r *stateRun) withCIKept(t task) task {
	return t.and(fixed(ciKeptPart, "", r.ciKept()))
}

// ciNote is the line of the run's report on the ticket that points at the handoff, and says how to
// apply it: by command when the patch is shown, by hand when it is too large to show.
func ciNote(c ciChanges, at string) string { return ciNoteFor(c, at, true) }

// ciNoteFor is ciNote; byCommand is false on a pull request the harness did not open (ciSectionFor).
func ciNoteFor(c ciChanges, at string, byCommand bool) string {
	note := fmt.Sprintf("The agent changed CI files (%s), which agents may not push. A human must apply them: the patch is in %s.", quoteAll(c.paths()), at)
	patch := c.patch()
	switch {
	case !byCommand:
		return note + " Apply it by hand: " + byHandOnly + "."
	case len(patch) > ciPatchLimit:
		return note + " It is too large to apply by command: apply it by hand."
	}
	return note + fmt.Sprintf(" To apply it as is, comment `/ai apply-ci %s`.", patchDigest(patch))
}

// codeFence is a Markdown code fence longer than any run of backticks in s, so s cannot close it.
func codeFence(s string) string {
	longest, run := 0, 0
	for _, ch := range s {
		if ch == '`' {
			run++
			longest = max(longest, run)
			continue
		}
		run = 0
	}
	return strings.Repeat("`", max(3, longest+1))
}

// handOver ends a round whose only changes were to CI files on a branch whose pull request is open
// (#540): nothing is committed or pushed; the CI changes are handed over in a comment on pr, as a
// delivered later round does, the description is rewritten when the agent gave one, and the ticket
// moves on. A refused description is a line of the report. Any other failure leaves the run to fail, and
// its report then holds the patch (ciStopped).
func (r *stateRun) handOver(ctx context.Context, branch string, pr forge.PullRequest, report, description string) error {
	s, number := r.s, r.is.Number
	round := s.readGate(ctx, number, pr)
	notes := []string{ciNote(r.ci, "a comment on "+pr.URL)}
	described := false
	if description != "" {
		if err := s.rewrite(ctx, pr, number, description, round); err != nil {
			notes = addNotes(notes, s.notRewritten(number, pr, err))
		} else {
			described = true
		}
	}
	handoff := ciSection(r.ci, ciNotInDiff, fmt.Sprintf("on the branch `%s`, before you merge", branch))
	posted, err := s.T.Comment(ctx, pr.Number, handoff+"\n"+r.closing(usage.OK))
	if err != nil {
		return fmt.Errorf("hand the CI changes over on %s: %w", pr.URL, err)
	}
	s.markReplaced(ctx, number, pr, posted)
	notes = addNotes(notes, s.holdGate(ctx, number, pr, round).lines()...)
	next := r.nextState()
	if next != nil {
		if err := s.setStatus(ctx, number, next.Label); err != nil {
			return err
		}
	}
	s.setAgentLabel(ctx, number, "")
	notes = addNotes(notes, s.endGate(ctx, number, pr, round).lines()...)
	if note := r.nameUnstable(ctx, pr); note != "" {
		notes = append(notes, note)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "📤 **The `%s` agent handed CI changes over on %s**; no file was pushed to `%s`.\n", r.agent.Name, pr.URL, branch)
	if _, summary, ok := reportParts(report); ok && summary != "" {
		fmt.Fprintf(&b, "\n%s\n", summary)
	}
	if described {
		b.WriteString("\nIt also rewrote the description of the pull request.\n")
	}
	for _, n := range notes {
		fmt.Fprintf(&b, "\n> ⚠️ %s\n", n)
	}
	if next != nil {
		fmt.Fprintf(&b, "\nThe ticket moves to **%s**.\n", next.Column)
	}
	return r.finish(ctx, r.foldRun(report, b.String(), "", fmt.Sprintf("\n%s\n\n%s", r.closing(usage.OK), r.tag)))
}

// waitForPerson ends a run whose only changes were to CI files on a branch with no open pull request
// (TD-8 of #576): there is nothing to push and no pull request to hand them over in, so the run's
// report on the ticket carries the patch, and starts with the step a person must take. The run did
// its job: the ticket loses its ai/* label, keeps its status, and the usage outcome is ok.
func (r *stateRun) waitForPerson(ctx context.Context, report string) error {
	s, number := r.s, r.is.Number
	s.setAgentLabel(ctx, number, "")
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\nThe `%s` agent changed only CI files, which agents may not push, so nothing was pushed and no pull request was opened. The ticket stays in **%s**.\n",
		waitingStep(r.ci), r.agent.Name, r.state.Column)
	if _, summary, ok := reportParts(report); ok && summary != "" {
		fmt.Fprintf(&b, "\n%s\n", summary)
	}
	ci := "\n" + ciSection(r.ci, ciNotInBranch, "in a pull request of your own")
	s.Log.Info("CI-only run waits for a person", "issue", number, "agent", r.agent.Name, "paths", r.ci.paths())
	// The lead line holds `/ai apply-ci <digest>`, and the CI section stays whole after "Full report" (FR-17).
	return r.finish(ctx, r.foldRun(report, b.String(), ci, fmt.Sprintf("\n%s\n\n%s", r.closing(usage.OK), r.tag)))
}

// waitingStep is the first line of the report of waitForPerson: `/ai apply-ci <digest>` for a shown
// patch, the change by hand for one too large to show (EC-11).
func waitingStep(c ciChanges) string {
	const lead = "⏸️ **Waiting for a person**: "
	patch := c.patch()
	if len(patch) > ciPatchLimit {
		return lead + "make these CI changes by hand in a pull request of your own (the patch is too large to show, so `/ai apply-ci` cannot apply it), then move the ticket on, or comment `/ai retry` if work is left for the agent."
	}
	return lead + fmt.Sprintf("comment `/ai apply-ci %s` to open a pull request with these CI changes, or, if they are not wanted, move the ticket on, or comment `/ai retry` to run the agent again.", patchDigest(patch))
}
