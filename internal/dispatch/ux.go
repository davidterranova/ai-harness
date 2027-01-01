package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// The UX verdict and the one-shot UX critique of a refinement round (refinement.ux,
// docs/plans/ux-designer.md).

// uxCriticAgent reads a refined ticket that changes the user interface.
const uxCriticAgent = "ux-critic"

// The values of a UX verdict.
const (
	uxNone     = "none"
	uxLight    = "light"
	uxRequired = "required"
)

// uxVerdict is the refiner's judgement of how much a ticket changes the user interface.
type uxVerdict struct {
	Value  string
	Reason string
}

var (
	uxLine      = regexp.MustCompile(`(?i)^\**\s*UX\s*\**\s*:\**\s*(.*)$`)
	uxReport    = regexp.MustCompile(`(?i)^[\s*_` + "`" + `]*(none|light|required)\b[*_` + "`" + `]*\s*(?:[—–:\-.,;]+\s*)?(.*)$`)
	uxBlockLine = regexp.MustCompile(`(?i)^(?:[-*]\s+)?\**\s*ux\s*\**\s*:`)
	critique    = regexp.MustCompile(`(?im)^\**\s*CRITIQUE\s*\**\s*:\**[ \t]*`)
)

const uxLineHelp = "`UX: none — <reason>`, `UX: light — <reason>` or `UX: required — <reason>`"

// parseUXLine reads the text after `UX:` in a refiner's report.
func parseUXLine(rest string) (v uxVerdict, problem string) {
	m := uxReport.FindStringSubmatch(strings.TrimSpace(rest))
	if m == nil {
		return uxVerdict{}, fmt.Sprintf("The `UX:` line must give `none`, `light` or `required`, then a one-line reason: %s.", uxLineHelp)
	}
	v = uxVerdict{Value: strings.ToLower(m[1]), Reason: strings.TrimSpace(m[2])}
	if v.Reason == "" {
		return v, fmt.Sprintf("The `UX:` line has no reason: %s.", uxLineHelp)
	}
	return v, ""
}

// uxProblems is what is wrong with the UX verdict of a report that was asked for one.
func (rf refinement) uxProblems(asked bool) []string {
	switch {
	case !asked:
		return nil
	case rf.UX == nil:
		return []string{fmt.Sprintf("The report has no UX verdict: put the line %s between `SUMMARY:` and `TICKET:`.", uxLineHelp)}
	case rf.UXProblem != "":
		return []string{rf.UXProblem}
	}
	return nil
}

// uxRound is what the UX critique adds to a round's report: its section and the critic's footer and
// record. The zero value is a round with no critique.
type uxRound struct {
	section string
	closing string
	points  bool
}

// holds keeps a ticket in Refinement under `auto` while the critique has points a person has not read.
func (u uxRound) holds() []string {
	if !u.points {
		return nil
	}
	return []string{"the UX critique has points to read: `/ai fix` takes the ones you want"}
}

// maxCritique bounds the critique in the report.
const maxCritique = 4000

// parseCritique reads the critic's reply: the text after its `CRITIQUE:` line, "" for `none`.
func parseCritique(text string) (string, []string) {
	loc := critique.FindStringIndex(unwrapFence(text))
	if loc == nil {
		return "", []string{"Your last message has no `CRITIQUE:` line, so it is not a report."}
	}
	out := strings.TrimSpace(unwrapFence(text)[loc[1]:])
	switch {
	case out == "" || strings.EqualFold(strings.TrimRight(out, "."), "none"):
		if out == "" {
			return "", []string{"The `CRITIQUE:` line is followed by nothing: write the points, or `CRITIQUE: none`."}
		}
		return "", nil
	case strings.Contains(out, "<!--"):
		return "", []string{"The critique must not hold an HTML comment."}
	}
	return out, nil
}

// critiqueUX runs the ux-critic on the refined ticket of a round whose UX verdict is light or
// required. It never fails the round: the refinement stands whatever happens. A round started by
// `/ai fix` is not read again, since a person steers it. cr is the round's challenge, nil when none:
// its spend counts against the budget.
func (r *stateRun) critiqueUX(ctx context.Context, w writtenRefinement, in refineInput, cr *challengeRound) uxRound {
	s, n := r.s, r.is.Number
	v := w.Refinement.UX
	// A `required` change goes to the UX state where there is one, so no critic reads it here (UX2).
	_, hasUX := r.w.UXRequiredTarget(r.state)
	if !in.verdict.UX || v == nil || v.Value == uxNone || v.Value == uxRequired && hasUX || fromFix(r.comments, s.Bot, r.agent.Name, r.entry) {
		return uxRound{}
	}
	skipped := func(why string) uxRound {
		s.Log.Warn("UX critique did not run", "issue", n, "agent", uxCriticAgent, "reason", why)
		return uxRound{section: "\n**UX critique:** it did not run: " + why + ".\n"}
	}
	var challenge float64
	if cr != nil {
		challenge = cr.Spent.CostUSD
	}
	if ok, why := r.budgetAllows(challenge); !ok {
		return skipped(why)
	}
	a, err := s.agentNamed(uxCriticAgent, "", "")
	if err != nil {
		return skipped("the ux-critic cannot be loaded: " + oneLine(err.Error()))
	}
	t := r.uxCriticTask(in.base, *v, in.original, w.Body)
	var spent agent.Result
	var out string
	s.Log.Info("UX critique started", "issue", n, "agent", a.Name)
	g := r.newGate()
	_, err = r.attempts(ctx, a, g, t, "Finish with `CRITIQUE: none`, or a `CRITIQUE:` line followed by your points. Do not ask a question.", func(res agent.Result) { addResult(&spent, res) }, true,
		func(text string, _ bool) ([]string, error) {
			var problems []string
			out, problems = parseCritique(text)
			return problems, nil
		})
	s.logMemory(n, a.Name, g)
	u := r.usageContext().measuredBy(g)
	u.id += "-" + uxCriticAgent
	u.budget, u.segBudgets = u.lastBudget(), nil
	res := uxRound{}
	outcome := usage.OK
	switch {
	case err != nil:
		outcome, u = usage.Failed, u.failedWith(g, err)
		res = skipped(runFailure(err))
	case out == "":
		res.section = "\n**UX critique:** nothing to change.\n"
	default:
		res.section = "\n**UX critique** (nothing is applied: comment `/ai fix` with the points you want):\n\n" + truncate(out, maxCritique) + "\n"
		res.points = true
	}
	res.closing = "\n\n" + s.closing(u, a, spent, outcome)
	return res
}

// uxCriticTask is the task of the ux-critic on the ticket a refinement round wrote in body.
func (r *stateRun) uxCriticTask(base string, v uxVerdict, original, body string) task {
	s, n := r.s, r.is.Number
	refined, _ := splitBody(body)
	return task{
		fixed(instructionsPart, "", fmt.Sprintf("Read the refined ticket of issue #%d of the repository %s as the person who will use the interface, before anyone builds it. The repository is checked out in the current directory, on the branch `%s`, for reading only. The refiner judged the change to the interface `%s`: %s\n\n", n, s.Repo, base, v.Value, v.Reason)),
		originalSection(fmt.Sprintf("## Issue #%d: %s\n\n### Original request\n\n", n, r.is.Title), original),
		clipped(refinedPart, rankRefined, "\n### Refined ticket\n\n", withoutVerdict(withoutDesign(refined)), noLimit, "\n"),
		discussionSection(challengeDiscussion(r.comments)),
		fixed(reportPart, "", "\n## Your report\n\nEnd with `CRITIQUE: none`, or with a line `CRITIQUE:` followed by your points.\n"),
	}
}
