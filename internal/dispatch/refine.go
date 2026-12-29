package dispatch

import (
	"context"
	"errors"
	"fmt"
	"html"
	"regexp"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// MaxSubtickets bounds the sub-tickets one refinement may propose: a split is for a ticket too big
// for one pull request, not a backlog.
const MaxSubtickets = 8

// Markers around the parts of a refined body the engine reads back: the author's original request,
// and each proposed sub-ticket (which `/ai approve` creates).
const (
	originalBegin = "<!-- ai-harness:original -->"
	originalEnd   = "<!-- /ai-harness:original -->"
	// subticketBegin starts the start marker of a part, which records who wrote it (FR-30):
	// `<!-- ai-harness:subticket by=architect -->`. A marker without `by=` is the refiner's.
	subticketBegin = "<!-- ai-harness:subticket"
	subticketEnd   = "<!-- /ai-harness:subticket -->"
	originalOpen   = "<details><summary>Original request</summary>"
	// subticketStart is the start marker the engine writes; its argument is the author of the part.
	subticketStart = subticketBegin + " by=%s -->"
)

// The authors of a split (FR-30).
const (
	authorRefiner   = "refiner"
	authorArchitect = "architect"
)

// templateSections are the headings every refined ticket and sub-ticket has, in this order.
var templateSections = []string{
	"## Summary",
	"## Context",
	"## Functional requirements",
	"## Non-functional requirements",
	"## Edge cases",
	"## Acceptance criteria",
	"## Out of scope",
	"## Assumptions and open questions",
}

var (
	summaryLine   = regexp.MustCompile(`^SUMMARY:\s*(.*)$`)
	sizeLine      = regexp.MustCompile(`^SIZE:\s*(.*)$`)
	ticketLine    = regexp.MustCompile(`^TICKET:\s*(.*)$`)
	subticketLine = regexp.MustCompile(`^SUBTICKET:\s*(.*)$`)
	assumption    = regexp.MustCompile(`(?m)^\s*[-*]\s+\*\*A-\d+\*\*.*$`)
	// decidedPoint is an assumption line the refiner decided in decide mode. The marker is fixed and
	// written in English whatever the language of the ticket (prompts/refiner-decide.md).
	decidedPoint = regexp.MustCompile(`^\s*[-*]\s+\*\*A-\d+\*\*\s*\(decided\)`)
)

// subticket is one part of a proposed split. By is who wrote it: authorArchitect, or the refiner's
// when empty.
type subticket struct {
	Title string
	Body  string
	By    string
}

// author is who wrote the part: the refiner unless the part says it is the architect's.
func (st subticket) author() string {
	if st.By == authorArchitect {
		return authorArchitect
	}
	return authorRefiner
}

// byArchitect reports whether a split is the architect's: it holds a part the architect wrote.
func byArchitect(parts []subticket) bool {
	for _, st := range parts {
		if st.author() == authorArchitect {
			return true
		}
	}
	return false
}

// refinement is a refiner's report. Verdict is its design verdict, nil when it gave none, and
// VerdictProblem what is wrong with the verdict line it gave.
type refinement struct {
	// TLDR is the report's `TLDR:` block (#602), empty when it gave none.
	TLDR           string
	Summary        string
	Ticket         string
	Subtickets     []subticket
	Verdict        *designVerdict
	VerdictProblem string
	// Size is its size, nil when it gave none, and SizeProblem what is wrong with the size line.
	Size        *sizeVerdict
	SizeProblem string
	// UX is the refiner's UX verdict, nil when it gave none, and UXProblem what is wrong with its line.
	UX        *uxVerdict
	UXProblem string
}

// parseRefinement reads a refiner's report: a SUMMARY line, an optional DESIGN: verdict line, a
// TICKET: section, then any number of SUBTICKET: <title> sections, each running to the next marker
// line or the end. A DESIGN: line after TICKET: is ticket text.
func parseRefinement(text string) (refinement, bool) {
	var out refinement
	var cur *strings.Builder
	var subs []*strings.Builder
	var ticket strings.Builder
	found := false
	tldr, text := parseTLDR(unwrapFence(text))
	out.TLDR = tldr
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimRight(line, " \t\r")
		switch {
		case summaryLine.MatchString(trimmed) && !found:
			out.Summary = strings.TrimSpace(summaryLine.FindStringSubmatch(trimmed)[1])
		case designLine.MatchString(trimmed) && !found && out.Verdict == nil:
			v, problem := parseVerdictLine(designLine.FindStringSubmatch(trimmed)[1])
			out.Verdict, out.VerdictProblem = &v, problem
		case sizeLine.MatchString(trimmed) && !found && out.Size == nil:
			v, problem := parseSizeLine(sizeLine.FindStringSubmatch(trimmed)[1])
			out.Size, out.SizeProblem = &v, problem
		case uxLine.MatchString(trimmed) && !found && out.UX == nil:
			v, problem := parseUXLine(uxLine.FindStringSubmatch(trimmed)[1])
			out.UX, out.UXProblem = &v, problem
		case ticketLine.MatchString(trimmed) && !found:
			found = true
			cur = &ticket
			if rest := ticketLine.FindStringSubmatch(trimmed)[1]; rest != "" {
				cur.WriteString(rest + "\n")
			}
		case subticketLine.MatchString(trimmed) && found:
			out.Subtickets = append(out.Subtickets, subticket{Title: strings.TrimSpace(subticketLine.FindStringSubmatch(trimmed)[1])})
			cur = &strings.Builder{}
			subs = append(subs, cur)
		case cur != nil:
			cur.WriteString(line + "\n")
		}
	}
	if !found {
		return refinement{}, false
	}
	out.Ticket = strings.TrimSpace(ticket.String())
	for i, b := range subs {
		out.Subtickets[i].Body = strings.TrimSpace(b.String())
	}
	return out, out.Ticket != ""
}

// descriptionTLDR is the TLDR the round writes in the description: the report's, or else its summary (FR-4).
func (rf refinement) descriptionTLDR() string {
	if rf.TLDR != "" {
		return rf.TLDR
	}
	return rf.Summary
}

// problems lists what keeps a refinement from being delivered, as the agent should read it: among
// them, a part with no valid `After:` line (FR-4). askVerdict is whether the task asked for a
// design verdict.
func (rf refinement) problems(askVerdict bool) []string {
	var out []string
	switch {
	case !askVerdict:
	case rf.Verdict == nil:
		out = append(out, fmt.Sprintf("The report has no design verdict: put the line %s between `SUMMARY:` and `TICKET:`.", verdictLineHelp))
	case rf.VerdictProblem != "":
		out = append(out, rf.VerdictProblem)
	}
	switch {
	case !askVerdict:
	case rf.Size == nil:
		out = append(out, fmt.Sprintf("The report has no size: put the line %s between `SUMMARY:` and `TICKET:`.", sizeLineHelp))
	case rf.SizeProblem != "":
		out = append(out, rf.SizeProblem)
	}
	out = append(out, tldrProblems(rf.TLDR)...) // FR-5
	if miss := missingSections(rf.Ticket); len(miss) > 0 {
		out = append(out, fmt.Sprintf("The ticket lacks the sections %s.", strings.Join(miss, ", ")))
	}
	for _, m := range []string{verdictBegin, verdictEnd} {
		if strings.Contains(rf.Ticket, m) {
			out = append(out, fmt.Sprintf("The ticket must not contain the engine marker `%s`: give the verdict on the `DESIGN:` line only.", m))
		}
	}
	for i, st := range rf.Subtickets {
		if st.Title == "" {
			out = append(out, fmt.Sprintf("Sub-ticket %d has no title on its `SUBTICKET:` line.", i+1))
		}
		if miss := missingSections(st.Body); len(miss) > 0 {
			out = append(out, fmt.Sprintf("Sub-ticket %d lacks the sections %s.", i+1, strings.Join(miss, ", ")))
		}
	}
	_, faults := splitOrder(rf.Subtickets, true) // FR-4
	return append(out, faults...)
}

// sectionHeading matches each heading of templateSections on a line of its own.
var sectionHeading = func() []*regexp.Regexp {
	out := make([]*regexp.Regexp, len(templateSections))
	for i, h := range templateSections {
		out[i] = regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(h) + `\s*$`)
	}
	return out
}()

func missingSections(body string) []string {
	var miss []string
	for i, re := range sectionHeading {
		if !re.MatchString(body) {
			miss = append(miss, "`"+templateSections[i]+"`")
		}
	}
	return miss
}

// splitBody separates an issue body into its refined part and the author's original request. A
// body that was never refined is all original.
func splitBody(body string) (refined, original string) {
	body = nextactions.Strip(body)    // the engine's block is neither refined text nor the author's request
	_, body = unfoldDescription(body) // #602: neither the TLDR nor the "Full ticket" markup reaches a task
	start := strings.Index(body, originalBegin)
	end := strings.Index(body, originalEnd)
	if start < 0 || end < start {
		return "", strings.TrimSpace(body)
	}
	inner := strings.TrimSpace(body[start+len(originalBegin) : end])
	inner = strings.TrimSpace(strings.TrimPrefix(inner, originalOpen))
	inner = strings.TrimSpace(strings.TrimSuffix(inner, "</details>"))
	return strings.TrimSpace(body[:start]), inner
}

// refinedBody is the issue body after a refinement: the ticket, the design verdict if any, the
// proposed split if any, and the original request, collapsed.
func refinedBody(rf refinement, original string) string {
	var b strings.Builder
	b.WriteString(rf.Ticket + "\n")
	if rf.Verdict != nil {
		b.WriteString("\n" + renderVerdict(*rf.Verdict, rf.Size, rf.UX) + "\n")
	}
	if len(rf.Subtickets) > 0 {
		b.WriteString("\n" + renderSplit(rf.Subtickets))
	}
	fmt.Fprintf(&b, "\n%s\n%s\n\n%s\n\n</details>\n%s\n", originalBegin, originalOpen, original, originalEnd)
	return b.String()
}

// renderSplit is the proposed-split section of a body: its heading and one block per part, each
// marked with its author.
func renderSplit(parts []subticket) string {
	var b strings.Builder
	b.WriteString(splitHeading + "\n\nEach part becomes a ticket of its own on `/ai approve`, and this ticket is closed. Edit or delete a part before approving.\n")
	for _, st := range parts {
		fmt.Fprintf(&b, "\n"+subticketStart+"\n<details><summary>%s</summary>\n\n%s\n\n</details>\n%s\n", st.author(), html.EscapeString(st.Title), st.Body, subticketEnd)
	}
	return b.String()
}

// findSplit locates the proposed-split section of a body: from its heading to the original request, or
// to the design block when that comes after the split. A heading inside the design block is not the
// split's (#446), and when the text before the parts holds the heading more than once (a section that
// quotes it), the split's is the last one before its first part.
func findSplit(body string) (start, end int, ok bool) {
	lo, end := refinedBounds(body) // #602: after the TLDR, inside "Full ticket"
	dStart, dEnd, hasDesign := findDesign(body)
	outside := func(i int) bool { return !hasDesign || i < dStart || i >= dEnd }
	firstPart := end
	for from := lo; from < end; {
		i := strings.Index(body[from:end], subticketBegin)
		if i < 0 {
			break
		}
		if outside(from + i) {
			firstPart = from + i
			break
		}
		from += i + len(subticketBegin)
	}
	start = -1
	for from := max(lo-1, 0); from < end; {
		i := strings.Index(body[from:end], "\n"+splitHeading)
		if i < 0 {
			break
		}
		at := from + i + 1
		from = at + len(splitHeading)
		if !outside(at) {
			continue
		}
		if start >= 0 && at > firstPart {
			break // a heading inside a part
		}
		start = at
		if firstPart == end {
			break // no part to anchor to: the first heading is the split's
		}
	}
	if start < 0 {
		return 0, 0, false
	}
	if hasDesign && dStart > start && dStart < end {
		end = dStart
	}
	return start, end, true
}

// architectSplitSection returns the proposed-split section of a body, as it is written, when the
// architect wrote it.
func architectSplitSection(body string) (string, bool) {
	start, end, ok := findSplit(body)
	if !ok || !byArchitect(parseSplit(body[start:end])) {
		return "", false
	}
	return body[start:end], true
}

// replaceSplit puts a split in a body in place of the one it has, or else before the original request.
// The rest of the body is unchanged.
func replaceSplit(body string, parts []subticket) string {
	start, end, ok := findSplit(body)
	if !ok {
		start = end // no split yet: it goes where the original request begins
	}
	return strings.TrimRight(body[:start], "\n") + "\n\n" + renderSplit(parts) + "\n" + body[end:]
}

// refine runs an agent that rewrites the ticket in the refinement template. The agent only reads
// the repository; the engine replaces the issue body and keeps the ticket in its state, where a
// human sends feedback (`/ai fix`) or approves it (`/ai approve`).
func (r *stateRun) refine(ctx context.Context) error {
	ctx, base, done, err := r.readOnlyCheckout(ctx)
	if err != nil {
		return err
	}
	defer done()
	in := r.gatherRefine(base)
	task, original, verdict, previous := in.task, in.original, in.verdict, in.previous
	retry := "Finish with the full report in the format of the task: a `SUMMARY:` line, then `TICKET:` with every section of the template, then a `SUBTICKET: <title>` section per part if you propose a split."
	if verdict.Ask {
		retry = "Finish with the full report in the format of the task: a `SUMMARY:` line, a `DESIGN:` line with your verdict and its reason, a `SIZE:` line with the ticket's size and its reason, then `TICKET:` with every section of the template, then a `SUBTICKET: <title>` section per part if you propose a split."
	}
	if verdict.UX {
		retry += " Give the `UX:` line too: " + uxLineHelp + "."
	}
	return r.runReport(ctx, task, "refinement", retry,
		func(text string) ([]string, func() error, error) {
			rf, ok := parseRefinement(text)
			if !ok {
				return []string{"Your last message has no `TICKET:` section, so it is not a report."}, nil, nil
			}
			if !verdict.Ask { // feature@8 and earlier: a verdict is neither asked for nor written
				rf.Verdict, rf.VerdictProblem, rf.Size, rf.SizeProblem = nil, "", nil, ""
			}
			if _, kept := architectSplitSection(r.is.Body); !kept && len(rf.Subtickets) > MaxSubtickets {
				return nil, nil, fmt.Errorf("the refinement proposes %d sub-tickets; at most %d are allowed", len(rf.Subtickets), MaxSubtickets)
			}
			if !verdict.UX {
				rf.UX, rf.UXProblem = nil, ""
			}
			return append(rf.problems(verdict.Ask), rf.uxProblems(verdict.UX)...), func() error {
				return r.deliverRefinement(ctx, rf, previous, refineInput{base: base, original: original, verdict: verdict})
			}, nil
		})
}

// refineInputs is what a refinement round is built from: its task, the author's original request, the
// design verdict it asks for, and the verdict the description held before the run (nil when none).
type refineInputs struct {
	task     task
	original string
	verdict  verdictTask
	previous *designVerdict
}

// gatherRefine gathers a refinement round's inputs, with base the branch checked out. The real
// run and a replay (Service.ReplayRequest) both build their task here, so they match (FR-7).
func (r *stateRun) gatherRefine(base string) refineInputs {
	// The decide rules come from the project config alone, in the system prompt (agentFor), never in
	// the task that holds the ticket and the discussion.
	refined, original := splitBody(r.is.Body)
	// The design verdict is asked for only on a workflow version where it routes the approval.
	in := refineInputs{original: original}
	if _, ask := r.w.DesignRequiredTarget(r.state); ask {
		in.verdict.Ask = true
		_, hasUX := r.w.UXRequiredTarget(r.state)
		in.verdict.UX = hasUX || r.s.States.Project.Refinement.UX
		in.verdict.Current, _ = verdictText(r.is.Body)
		if v, ok := currentVerdict(r.is.Body); ok {
			in.previous = &v
		}
	}
	// The design block and the verdict block are not the refiner's to rewrite: they are shown to
	// neither the model nor the ticket template. The design is put back after the new ticket (FR-19),
	// and the verdict is the one of the report.
	in.task = RefineTask(r.s.Repo, r.is, r.comments, base, withoutVerdict(withoutDesign(refined)), original, r.answer, in.verdict)
	return in
}

// readOnlyCheckout prepares a fresh checkout of the run's base (workBase: the default branch, or a
// part's parent branch) for an agent that only reads, and returns ctx carrying that base, the branch,
// and the function that discards the checkout. An earlier run may have left another branch checked out.
func (r *stateRun) readOnlyCheckout(ctx context.Context) (_ context.Context, base string, done func(), err error) {
	s := r.s
	base, err = s.workBase(ctx, r.is, r.w)
	if err != nil {
		return ctx, "", nil, err
	}
	if _, err := s.States.Work.PrepareBranch(ctx, base, base); err != nil {
		return ctx, "", nil, err
	}
	return WithBase(ctx, base), base, func() { _ = s.States.Work.Discard(ctx) }, nil
}

// runReport runs the agent on task until its reply is a report the engine can deliver, with one more
// attempt (MaxAttempts) when it is not. A reply ending in NEEDS_INPUT: posts the questions instead.
// check reads one reply: it returns the problems that keep it from being delivered, told to the
// agent with retry, or else the function that delivers it. what names the report in the failure.
func (r *stateRun) runReport(ctx context.Context, t task, what, retry string, check func(text string) (problems []string, deliver func() error, err error)) error {
	var deliver func() error
	_, err := r.attempts(ctx, r.agent, r.resumeGate(), t, retry, r.add, false, func(text string, _ bool) ([]string, error) {
		problems, d, err := check(text)
		deliver = d
		return problems, err
	})
	var q *questionError
	var u *unusableError
	switch {
	case errors.As(err, &q):
		return r.ask(ctx, q.q)
	case errors.As(err, &u):
		return &reportError{"the agent gave no usable " + what + ": " + strings.Join(u.problems, " ")}
	case err != nil:
		return err
	}
	return deliver()
}

// writtenRefinement is a refinement as the engine wrote it in the description: Body is the
// description, and Refinement the report with the parts it kept.
type writtenRefinement struct {
	Body       string
	Refinement refinement
	KeepSplit  bool
	Dropped    int
}

// writeRefinement writes the refined body in the description, whose current text is current, and
// returns what it wrote (FR-7).
func (r *stateRun) writeRefinement(ctx context.Context, rf refinement, original, current string) (writtenRefinement, error) {
	number := r.is.Number
	_, current = unfoldDescription(current) // #602: edited in the old layout, written in the new one
	// An architect split is kept as it is, and the refiner's parts are dropped (A-11).
	kept, keepSplit := architectSplitSection(current)
	dropped := 0
	if keepSplit {
		dropped, rf.Subtickets = len(rf.Subtickets), nil
	}
	body := refinedBody(rf, original)
	if keepSplit {
		at := strings.Index(body, originalBegin)
		body = body[:at] + kept + body[at:]
	}
	if start, end, ok := findUX(current); ok {
		body = insertUX(body, current[start:end])
	}
	if start, end, ok := findDesign(current); ok {
		body = insertDesign(body, current[start:end])
	}
	body = foldDescription(rf.descriptionTLDR(), body) // FR-3: the round's TLDR replaces the old one
	body = nextactions.Carry(current, body)            // the block stays at the end of the rewritten description
	if err := r.s.T.EditIssueBody(ctx, number, body); err != nil {
		return writtenRefinement{}, fmt.Errorf("rewrite the description of #%d: %w", number, err)
	}
	return writtenRefinement{Body: body, Refinement: rf, KeepSplit: keepSplit, Dropped: dropped}, nil
}

// deliverRefinement writes the refined body, challenges it when the round is challenged, and replaces
// the run's comment with one report. previous is the design verdict the description held before the
// run, nil when none. ai/working stays on until the report is posted (FR-8).
func (r *stateRun) deliverRefinement(ctx context.Context, rf refinement, previous *designVerdict, in refineInput) error {
	s, number := r.s, r.is.Number
	// The description is read right before it is written, so a write made during the run is kept (#446).
	current, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("read the description of #%d before writing the refinement: %w", number, err)
	}
	w, err := r.writeRefinement(ctx, rf, in.original, current.Body)
	if err != nil {
		return err
	}
	if !r.challenged() {
		ux := r.critiqueUX(ctx, w, in, nil)
		report := r.refinementReport(w, previous) + ux.section
		note := r.refineMove(ctx, w, nil, false, ux.holds()...)
		v := newReportView(report)
		v.TLDR, v.Keep = rf.descriptionTLDR(), refinementKeep(report, nil)
		v.Note, v.Tail = note, fmt.Sprintf("\n%s%s\n\n%s", r.reportClosing(), ux.closing, r.tag)
		s.setAgentLabel(ctx, number, "")
		return s.finishRun(ctx, number, r.claim.ID, foldReport(v, reportLimit))
	}
	cr, final := r.challenge(ctx, w, in)
	// Under refinement.challenge: risky, a round that is not risky was not due a challenge (FR-10).
	ux := r.critiqueUX(ctx, final, in, cr)
	note := r.refineMove(ctx, final, cr, r.notRisky(w) == "", ux.holds()...)
	body := fitChallengedReport(cr, r.refinementReport(final, previous)+ux.section, final.Refinement.descriptionTLDR(), note, cr.closing(r)+ux.closing, r.tag)
	s.setAgentLabel(ctx, number, "")
	return s.finishRun(ctx, number, r.claim.ID, body)
}

// fitChallengedReport is the report of a challenged refiner round, fitted to the limit: the move note and
// its markers go in the tail with the closing and the run tag, which fitReport never cuts (FR-17, NFR-3).
// Over the threshold, the report is folded (#602): only the text in "Full report" is ever cut.
func fitChallengedReport(cr *challengeRound, report, tldr, note, closing, tag string) string {
	closingTail := fmt.Sprintf("\n%s\n\n%s", closing, tag)
	tail := note + closingTail
	if mid, _ := cr.report(0, 0); visibleLen(report+mid+note) <= commentThreshold { // the note is visible text (NFR-1)
		return cr.fitReport(report, tail)
	}
	build := func(cut int, keepFindings bool) string {
		mid, _ := cr.report(cut, 0)
		v := newReportView(report + mid)
		v.TLDR, v.Note, v.Tail, v.Keep = tldr, note, closingTail, refinementKeep(report, nil)
		if keepFindings {
			v.Keep = append(v.Keep, cr.decideBlock(cut))
		}
		return foldReport(v, reportLimit)
	}
	// The findings for a person stay visible, their texts cut as the old layout cuts them when they are
	// too long; when even that does not fit, they stay in "Full report" only.
	for _, try := range []struct {
		cut  int
		keep bool
	}{{0, true}, {300, true}, {300, false}} {
		if out := build(try.cut, try.keep); len(out) <= challengeReportLimit {
			return out
		}
	}
	return cr.fitReport(report, tail) // a lead line too long to keep whole: the old layout's cut
}

// refineMove makes the engine-made move of a refinement round under `auto` (FR-10) and returns its
// note for the report. A ticket that `/ai design` sent here, never refined, is held (A-5). The move
// goes where `/ai approve` would send the ticket: to the architect on a `required` verdict, on a version
// that lets the engine make that move (feature@11), else to Todo (TD-1 of #552).
func (r *stateRun) refineMove(ctx context.Context, w writtenRefinement, cr *challengeRound, due bool, more ...string) string {
	to, _ := approvalTarget(r.w, r.state, w.Refinement.Verdict)
	uxTo, toUX := r.w.UXRequiredTarget(r.state)
	if toUX = toUX && w.Refinement.UX != nil && w.Refinement.UX.Value == uxRequired; toUX {
		to = uxTo
	}
	key := moveKey{entry: r.entry, round: r.round}
	// #593 TD-3: under a `required` verdict the engine may send to the architect, the open `cut` and
	// `escalate` findings hold the round only alongside another hold; alone, they are handed.
	var hand []*challengeFinding
	if v := w.Refinement.Verdict; !toUX && due && v != nil && v.required() && designAuto(r.w, r.state) {
		hand = handable(cr)
	}
	open := make([]string, 0, len(hand))
	for _, f := range hand {
		open = append(open, openFindingLine(f))
	}
	extras := moveExtras{}
	if len(hand) > 0 {
		extras.hand = func() ([]string, []string) {
			design, _ := currentDesign(w.Body)
			lines, hold := r.s.handFindings(ctx, r.is.Number, key, hand, design)
			if hold != "" {
				return nil, append([]string{hold}, open...)
			}
			return lines, nil
		}
	}
	note, _ := r.s.advanceWith(ctx, r.is.Number, r.w, r.state, to, key, func() []string {
		holds := append(refineHolds(w, cr, due, designAuto(r.w, r.state)), more...)
		switch requested, err := r.s.designRequested(ctx, r.is); {
		case err != nil:
			holds = append(holds, "the engine could not tell whether `/ai design` sent the ticket here: "+oneLine(err.Error()))
		case requested:
			holds = append(holds, "`/ai design` sent the ticket here, never refined: `/ai approve` sends it to the architect")
		}
		if others := slices.DeleteFunc(slices.Clone(holds), func(h string) bool { return slices.Contains(open, h) }); len(others) == 0 {
			return nil // only handable findings are left: hand them (extras.hand)
		}
		return holds // FR-2: with another hold, each open finding is listed as today
	}, extras)
	return note
}

// refinementReport is the 📝 report of a written refinement, without its footer.
func (r *stateRun) refinementReport(w writtenRefinement, previous *designVerdict) string {
	rf, keepSplit, dropped := w.Refinement, w.KeepSplit, w.Dropped
	var b strings.Builder
	fmt.Fprintf(&b, "📝 **The `%s` agent refined this ticket.**", r.agent.Name)
	if rf.Summary != "" {
		b.WriteString(" " + rf.Summary)
	}
	b.WriteString("\n\nThe description now holds the refined ticket; your original request is kept, collapsed, at the bottom.\n")
	if rf.Verdict != nil {
		writeVerdictReport(&b, *rf.Verdict, rf.Size, previous)
		if rf.UX != nil {
			fmt.Fprintf(&b, "\n**UX:** %s. %s\n", rf.UX.Value, rf.UX.Reason)
		}
	}
	b.WriteString(assumptionsReport(rf.Ticket, r.policy.RefinerDecides))
	switch n := len(rf.Subtickets); {
	case keepSplit && dropped > 0:
		fmt.Fprintf(&b, "\n**Proposed split**: the architect wrote this ticket's split, so it is kept as it is, and what this refinement proposed (%d parts) was dropped. To change the split, send the ticket back to Architecture.\n", dropped)
	case keepSplit:
		b.WriteString("\n**Proposed split**: the architect wrote it, and it is kept as it is. Check the assumptions above for what this refinement may change in it.\n")
	case n > 0:
		fmt.Fprintf(&b, "\n**Proposed split** into %d tickets, created on approval:\n\n", n)
		for _, st := range rf.Subtickets {
			fmt.Fprintf(&b, "- %s\n", st.Title)
		}
	}
	return b.String()
}

// decidedPointsHead heads the decided points of a refinement report; it says how to overturn one, so
// it stays visible in a folded report (FR-11).
const decidedPointsHead = "**Decided points**, settled by the refiner (`questions: decide` or `refinement.questions: decide`). To overturn one, comment `/ai fix A-n: (<letter>)` with the option you want, or edit the description before `/ai approve`:"

// refinementKeep is what stays visible in a folded refinement report (FR-11): the line that says how to
// overturn a decided point, and the challenger's findings for a person to decide.
func refinementKeep(report string, cr *challengeRound) []string {
	var keep []string
	if strings.Contains(report, decidedPointsHead) {
		keep = append(keep, decidedPointsHead)
	}
	if cr != nil {
		keep = append(keep, cr.decideBlock(0))
	}
	return keep
}

// assumptionsReport is the part of a refinement report that lists the ticket's assumptions. In
// decide mode, the decided points come first, under their own heading that says how to overturn one;
// the other assumptions follow as in ask mode.
func assumptionsReport(ticket string, decides bool) string {
	var decided, others []string
	for _, a := range assumption.FindAllString(ticket, -1) {
		a = strings.TrimSpace(a)
		if decides && decidedPoint.MatchString(a) {
			decided = append(decided, a)
		} else {
			others = append(others, a)
		}
	}
	var b strings.Builder
	if len(decided) > 0 {
		b.WriteString("\n" + decidedPointsHead + "\n\n")
		for _, a := range decided {
			b.WriteString(a + "\n")
		}
	}
	if len(others) > 0 {
		b.WriteString("\n**Check these assumptions**, made where the ticket was silent:\n\n")
		for _, a := range others {
			b.WriteString(a + "\n")
		}
	}
	return b.String()
}

// RefineTask is the prompt of a refinement round: the original request, the current refined
// version if there is one, the discussion (feedback such as `/ai fix` comes through it) and the
// answer to the agent's last question. verdict says whether to ask for a design verdict, and shows
// the one the description holds. The discussion, the refined version and the original request are
// cut in the order of A-1; the instructions, the verdict and the answer never are.
func RefineTask(repo string, is forge.Issue, comments []forge.Comment, base, refined, original string, answer *forge.Comment, verdict verdictTask) task {
	t := task{
		fixed(instructionsPart, "", fmt.Sprintf("Refine issue #%d of the repository %s. The repository is checked out in the current directory, on the branch `%s`, which its pull request targets, for reading only.\n\n", is.Number, repo, base)),
		originalSection(fmt.Sprintf("## Issue #%d: %s\n\n### Original request\n\n", is.Number, is.Title), original),
	}
	if refined != "" {
		t = append(t, clipped(refinedPart, rankRefined, "\n### Current refined version\n\nThe ticket was refined before. Start from this version and change what the discussion asks for, such as a `/ai fix` instruction or an answer.\n\n", refined, noLimit, "\n").rewritten())
	}
	if _, ok := architectSplitSection(refined); ok {
		t = append(t, fixed(instructionsPart, "", "\nThe `## Proposed split` above was written by the architect (its blocks say `by=architect`). The engine keeps it as it is and drops any `SUBTICKET:` section you write. If your changes may affect it, add an assumption (A-n) that names the part and the change.\n"))
	}
	t = t.and(verdictSection(verdict)...)
	t = append(t, discussionSection(comments))
	return t.and(answerSection(answer)...)
}

// originalSection is the original request after head, cut at rankOriginal (A-1), or a line saying
// it is empty.
func originalSection(head, original string) section {
	s := clipped(originalPart, rankOriginal, head, original, originalLimit, "\n")
	s.wrap = orNone
	return s
}

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(empty: the author wrote only the title)"
	}
	return s
}
