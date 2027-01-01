package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// Markers around the design the architect keeps in the issue body. The engine writes the block after
// the refined ticket and before the proposed split and the original request, and leaves the rest of
// the body as it is.
const (
	designBegin = "<!-- ai-harness:design -->"
	designEnd   = "<!-- /ai-harness:design -->"
	// splitHeading starts the proposed split of a refined body (see refinedBody).
	splitHeading = "## Proposed split"
	// unrefinedMarker is on the bot's notice that a ticket entered Architecture before it was refined.
	unrefinedMarker = "<!-- ai-harness:unrefined entry=%d -->"
)

// designSections are the headings every design has, in this order (A-3).
var designSections = []string{
	"## Technical design",
	"### Options under discussion",
	"### Agreed decisions",
	"### Architecture",
	"### Data and migration",
	"### Test strategy",
	"### Coverage",
	"### Risks and open questions",
}

var (
	designLine     = regexp.MustCompile(`^DESIGN:\s*(.*)$`)
	optionLine     = regexp.MustCompile(`(?m)^\s*[-*]\s+\*\*O-\d+\*\*.*$`)
	notCoveredLine = regexp.MustCompile(`(?mi)^\s*[-*]\s+.*not covered yet.*$`)
	designHeading  = func() []*regexp.Regexp {
		out := make([]*regexp.Regexp, len(designSections))
		for i, h := range designSections {
			out[i] = regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(h) + `\s*$`)
		}
		return out
	}()
	// anyHeading ends a design section: the next heading of level 2 or 3.
	anyHeading = regexp.MustCompile(`(?m)^#{2,3} `)
)

// designReport is an architect's report. Subtickets is the architect's own split, which replaces the
// one in the ticket; SplitWhy says why (FR-26, FR-27).
type designReport struct {
	// TLDR is the report's `TLDR:` block (#602), empty when it gave none.
	TLDR       string
	Summary    string
	SplitWhy   string
	Design     string
	Subtickets []subticket
}

// parseDesign reads an architect's report: a SUMMARY line, an optional SPLIT line, then a DESIGN:
// section running to the end or to the first SUBTICKET: <title> section; each of these runs to the
// next one or the end.
func parseDesign(text string) (designReport, bool) {
	var out designReport
	var design strings.Builder
	var subs []*strings.Builder
	cur := &design
	found := false
	tldr, text := parseTLDR(unwrapFence(text))
	out.TLDR = tldr
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimRight(line, " \t\r")
		switch {
		case found && subticketLine.MatchString(trimmed):
			out.Subtickets = append(out.Subtickets, subticket{Title: strings.TrimSpace(subticketLine.FindStringSubmatch(trimmed)[1]), By: authorArchitect})
			cur = &strings.Builder{}
			subs = append(subs, cur)
		case found:
			cur.WriteString(line + "\n")
		case summaryLine.MatchString(trimmed):
			out.Summary = strings.TrimSpace(summaryLine.FindStringSubmatch(trimmed)[1])
		case splitWhyLine.MatchString(trimmed):
			out.SplitWhy = strings.TrimSpace(splitWhyLine.FindStringSubmatch(trimmed)[1])
		case designLine.MatchString(trimmed):
			found = true
			if rest := designLine.FindStringSubmatch(trimmed)[1]; rest != "" {
				design.WriteString(rest + "\n")
			}
		}
	}
	out.Design = strings.TrimSpace(design.String())
	for i, b := range subs {
		out.Subtickets[i].Body = strings.TrimSpace(b.String())
	}
	return out, found && out.Design != ""
}

// problems lists what keeps a design from being delivered, as the agent should read it. refined is
// the refined ticket the split has to cover.
func (d designReport) problems(refined string) []string {
	return append(d.designProblems(), d.splitProblems(refined)...)
}

func (d designReport) designProblems() []string {
	var out []string
	var miss []string
	for i, re := range designHeading {
		if !re.MatchString(d.Design) {
			miss = append(miss, "`"+designSections[i]+"`")
		}
	}
	if len(miss) > 0 {
		out = append(out, fmt.Sprintf("The design lacks the sections %s.", strings.Join(miss, ", ")))
	}
	for _, m := range engineMarkers {
		if strings.Contains(d.Design, m) {
			out = append(out, fmt.Sprintf("The design must not contain the engine marker `%s`.", m))
		}
	}
	return append(out, tldrProblems(d.TLDR)...) // FR-5
}

// descriptionTLDR is the TLDR the round writes in the description: the report's, or else its summary (FR-4).
func (d designReport) descriptionTLDR() string {
	if d.TLDR != "" {
		return d.TLDR
	}
	return d.Summary
}

// archDecidedHead heads the architect's decided points in its report; it says how to overturn one, so
// it stays visible in a folded report (FR-11).
const archDecidedHead = "**Decided by the architect**, where no person chose. To overturn one, comment `/ai fix TD-n: O-m` with the option you want"

// engineMarkers are what the engine writes into a body and reads back: the agent must not write them.
var engineMarkers = []string{designBegin, designEnd, verdictBegin, verdictEnd, originalBegin, originalEnd, subticketBegin, subticketEnd, tldrBegin, tldrEnd, fullBegin, fullEnd, uxBegin, uxEnd}

// splitProblems lists what keeps the architect's split from being delivered (FR-28, FR-29): each part
// follows the template and ends with its technical design slice; the parts cover every FR and AC of
// the refined ticket; every decision a part names is agreed in this report's design; and the `After:`
// lines name other parts of the split and form no cycle (FR-4).
func (d designReport) splitProblems(refined string) []string {
	if len(d.Subtickets) == 0 {
		return nil
	}
	var out []string
	if d.SplitWhy == "" {
		out = append(out, "A `SUBTICKET:` split needs a `SPLIT:` line, before `DESIGN:`, that says how the split changed and why.")
	}
	agreed := idSet(tdDefinition, designSection(d.Design, "### Agreed decisions"))
	covered := map[string]bool{}
	for i, st := range d.Subtickets {
		n := i + 1
		if st.Title == "" {
			out = append(out, fmt.Sprintf("Sub-ticket %d has no title on its `SUBTICKET:` line.", n))
		}
		if miss := missingSections(st.Body); len(miss) > 0 {
			out = append(out, fmt.Sprintf("Sub-ticket %d lacks the sections %s.", n, strings.Join(miss, ", ")))
		}
		for _, m := range engineMarkers {
			if strings.Contains(st.Body, m) {
				out = append(out, fmt.Sprintf("Sub-ticket %d must not contain the engine marker `%s`.", n, m))
			}
		}
		if !strings.Contains(st.Body, "\n## Technical design") && !strings.HasPrefix(st.Body, "## Technical design") {
			out = append(out, fmt.Sprintf("Sub-ticket %d lacks the `## Technical design` slice.", n))
		}
		for _, label := range sliceLines {
			if _, ok := sliceLine(st.Body, label); !ok {
				out = append(out, fmt.Sprintf("Sub-ticket %d lacks the line `%s:` in its technical design slice.", n, label))
			}
		}
		binding, _ := sliceLine(st.Body, "Binding decisions")
		for _, td := range tdRef.FindAllString(binding, -1) {
			if !agreed[td] {
				out = append(out, fmt.Sprintf("Sub-ticket %d names %s, which is not in the `### Agreed decisions` section of the design in this report.", n, td))
			}
		}
		covers, _ := sliceLine(st.Body, "Covers")
		for _, id := range reqRef.FindAllString(covers, -1) {
			covered[id] = true
		}
	}
	// A missing `After:` line is told above, with the other lines of the slice (FR-4).
	_, faults := splitOrder(d.Subtickets, false)
	out = append(out, faults...)
	var uncited []string
	for id := range idSet(reqDefinition, refined) {
		if !covered[id] {
			uncited = append(uncited, id)
		}
	}
	if len(uncited) > 0 {
		sort.Slice(uncited, func(i, j int) bool { return idLess(uncited[i], uncited[j]) })
		out = append(out, fmt.Sprintf("No part cites %s on its `Covers:` line: every FR and AC of the refined ticket must be covered.", strings.Join(uncited, ", ")))
	}
	return out
}

// sliceLines are the lines a part ends with, in its `## Technical design` slice (A-9).
var sliceLines = []string{"Binding decisions", "Components", "After", "Covers"}

var (
	splitWhyLine = regexp.MustCompile(`^SPLIT:\s*(.*)$`)
	tdDefinition = regexp.MustCompile(`\*\*(TD-\d+)\*\*`)
	tdRef        = regexp.MustCompile(`\bTD-\d+\b`)
	optionRef    = regexp.MustCompile(`\b(O-\d+)\b`)
	// decidedDecision is the first line of a TD-n item the architect marked `(decided)`.
	decidedDecision = regexp.MustCompile(`(?m)^\s*[-*]\s+\*\*TD-\d+\*\*\s*\(decided\).*$`)
	reqDefinition   = regexp.MustCompile(`\*\*((?:FR|AC)-\d+)\*\*`)
	reqRef          = regexp.MustCompile(`\b(?:FR|AC)-\d+\b`)
)

// idSet returns the IDs that def (whose first group is the ID) defines in text.
func idSet(def *regexp.Regexp, text string) map[string]bool {
	out := map[string]bool{}
	for _, m := range def.FindAllStringSubmatch(text, -1) {
		out[m[1]] = true
	}
	return out
}

// idLess orders IDs such as AC-2, FR-10 by prefix, then by number.
func idLess(a, b string) bool {
	pa, na, _ := strings.Cut(a, "-")
	pb, nb, _ := strings.Cut(b, "-")
	if pa != pb {
		return pa < pb
	}
	x, _ := strconv.Atoi(na)
	y, _ := strconv.Atoi(nb)
	return x < y
}

// sliceLine returns what follows a label such as `Covers:` on its line in a part, bullets and bold
// ignored; false when there is no such line or nothing follows.
func sliceLine(body, label string) (string, bool) {
	re := regexp.MustCompile(`(?mi)^\s*(?:[-*]\s+)?\**` + regexp.QuoteMeta(label) + `\**:\**\s*(.*)$`)
	m := re.FindStringSubmatch(body)
	if m == nil {
		return "", false
	}
	v := strings.TrimSpace(m[1])
	return v, v != ""
}

// designSection returns the text of one section of a design, without its heading.
func designSection(design, heading string) string {
	re := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(heading) + `\s*$`)
	loc := re.FindStringIndex(design)
	if loc == nil {
		return ""
	}
	rest := design[loc[1]:]
	if next := anyHeading.FindStringIndex(rest); next != nil {
		rest = rest[:next[0]]
	}
	return rest
}

// openOptions lists the options still under discussion: the O-n items of the design that the text of
// `### Agreed decisions` does not name, on any line of any decision (FR-10 of #373).
func openOptions(design string) []string {
	settled := idSet(optionRef, designSection(design, "### Agreed decisions"))
	var out []string
	for _, l := range trimmed(optionLine.FindAllString(designSection(design, "### Options under discussion"), -1)) {
		if id := optionRef.FindStringSubmatch(l); id == nil || !settled[id[1]] {
			out = append(out, l)
		}
	}
	return out
}

// decidedDecisions lists the first line of each agreed decision the architect decided on its own,
// marked `(decided)` (FR-9 of #373).
func decidedDecisions(design string) []string {
	return trimmed(decidedDecision.FindAllString(designSection(design, "### Agreed decisions"), -1))
}

// uncoveredRequirements lists the lines of the coverage section that say "not covered yet".
func uncoveredRequirements(design string) []string {
	return trimmed(notCoveredLine.FindAllString(designSection(design, "### Coverage"), -1))
}

func trimmed(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimSpace(l)
	}
	return out
}

// findDesign locates the design block of a body, markers included, before the original request.
func findDesign(body string) (start, end int, ok bool) {
	lo, limit := refinedBounds(body) // #602: after the TLDR, inside "Full ticket"
	start = strings.Index(body[lo:limit], designBegin)
	if start < 0 {
		return 0, 0, false
	}
	start += lo
	rel := strings.Index(body[start:limit], designEnd)
	if rel < 0 {
		return 0, 0, false
	}
	return start, start + rel + len(designEnd), true
}

// HasDesign reports whether a ticket's description holds a design block (FR-14 of #394).
func HasDesign(body string) bool {
	_, ok := currentDesign(body)
	return ok
}

// currentDesign is the design text of a body, without the markers; false when there is none.
func currentDesign(body string) (string, bool) {
	start, end, ok := findDesign(body)
	if !ok {
		return "", false
	}
	text := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(body[start:end], designBegin), designEnd))
	return text, text != ""
}

// renderDesign is the design block the engine writes for a design text.
func renderDesign(text string) string { return designBegin + "\n" + text + "\n" + designEnd }

// withoutDesign removes the design blocks, the interface's and the architect's, from the refined
// part of a body.
func withoutDesign(refined string) string {
	if start, end, ok := findUX(refined); ok {
		refined = strings.TrimSpace(strings.TrimSpace(refined[:start]) + "\n\n" + strings.TrimSpace(refined[end:]))
	}
	start, end, ok := findDesign(refined)
	if !ok {
		return refined
	}
	return strings.TrimSpace(strings.TrimSpace(refined[:start]) + "\n\n" + strings.TrimSpace(refined[end:]))
}

// insertDesign puts a design block in a body: in place of the one it has, or else after the refined
// ticket and before the proposed split and the original request. The rest of the body is unchanged.
func insertDesign(body, block string) string {
	if start, end, ok := findDesign(body); ok {
		return body[:start] + block + body[end:]
	}
	at := len(body)
	if i := strings.Index(body, originalBegin); i >= 0 {
		at = i
	}
	if start, _, ok := findSplit(body); ok {
		at = start
	}
	before := body[:at]
	switch {
	case before == "" || strings.HasSuffix(before, "\n\n"):
	case strings.HasSuffix(before, "\n"):
		before += "\n"
	default:
		before += "\n\n"
	}
	return before + block + "\n\n" + body[at:]
}

// refinedTicket is the refined ticket of a body: without the design verdict, the design, the split
// and the original request. It is empty for a body that was never refined.
func refinedTicket(body string) string {
	refined, _ := splitBody(body)
	refined = withoutVerdict(withoutDesign(refined))
	if start, _, ok := findSplit(refined); ok {
		refined = refined[:start]
	}
	return strings.TrimSpace(refined)
}

// needsRefinement reports whether the architect must not start: the ticket was never refined. notice is
// what the job then posts, once per entry into the state ("" when it said so already); it touches no
// label: this is not a failed run.
func (s *Service) needsRefinement(is forge.Issue, entry int64, comments []forge.Comment) (wait bool, notice string) {
	if refinedTicket(is.Body) != "" {
		return false, ""
	}
	marker := fmt.Sprintf(unrefinedMarker, entry)
	for _, c := range comments {
		if c.Author == s.Bot && strings.Contains(c.Body, marker) {
			return true, "" // said so already
		}
	}
	return true, fmt.Sprintf("**ai-harness**: this ticket needs refinement first, so the architect did not start: its description is not a refined ticket (it has no original request block). Move it to **Refinement**, and once the refined ticket is right, send it back to **Architecture**.\n\n%s", marker)
}

// design runs an agent that designs the refined ticket. The agent only reads the repository; the
// engine writes the design into the issue body and keeps the ticket in its state, where a human sends
// feedback (`/ai fix`, which carries the option they choose) or approves it (`/ai approve`).
func (r *stateRun) design(ctx context.Context) error {
	ctx, base, done, err := r.readOnlyCheckout(ctx)
	if err != nil {
		return err
	}
	defer done()
	_, original := splitBody(r.is.Body)
	current, _ := currentDesign(r.is.Body)
	refined := refinedTicket(r.is.Body)
	handed := r.s.handedFor(r.is.Number, r.comments, r.w, r.state) // #593 TD-2
	task := withHanded(DesignTask(r.s.Repo, r.is, r.comments, base, refined, current, original, currentSplit(r.is.Body), r.answer), handed)
	task = append(task, uxSection(r.is.Body)...)
	if r.revisesForUX && current != "" {
		task = append(task, fixed(instructionsPart, "", interfaceChanged))
	}
	return r.runReport(ctx, task, "design",
		"Finish with the full report in the format of the task: a `SUMMARY:` line, a `SPLIT:` line if you write a split, then `DESIGN:` with every section of the template, from `## Technical design` to `### Risks and open questions`, then a `SUBTICKET: <title>` section per part if you write a split.",
		func(text string) ([]string, func() error, error) {
			rep, ok := parseDesign(text)
			if !ok {
				return []string{"Your last message has no `DESIGN:` section, so it is not a report."}, nil, nil
			}
			if len(rep.Subtickets) > MaxSubtickets {
				return nil, nil, fmt.Errorf("the design proposes %d sub-tickets; at most %d are allowed", len(rep.Subtickets), MaxSubtickets)
			}
			return rep.problems(refined), func() error { return r.deliverDesign(ctx, rep, handed) }, nil
		})
}

// interfaceChanged tells the architect to revise its design after a stay in UX (FR-7 of #838).
const interfaceChanged = "\n### The interface may have changed\n\n" +
	"After the current technical design was written, a person sent this ticket back to the designer, so the interface design may have changed since. " +
	"Compare the two. Revise every decision, section and split part of the technical design that the interface change affects, and keep the rest as it is, with its IDs.\n"

// currentSplit is the split of a body, as a human may have edited it; empty when there is none.
func currentSplit(body string) []subticket {
	start, end, ok := findSplit(body)
	if !ok {
		return nil
	}
	return parseSplit(body[start:end])
}

// deliverDesign writes the design into the body, and the architect's split when the report has one,
// and replaces the run's comment with a report. Without a split in the report, the split is unchanged.
func (r *stateRun) deliverDesign(ctx context.Context, rep designReport, handed *handedRecord) error {
	s, number := r.s, r.is.Number
	// The description is read right before it is written, so a write made during the run is kept.
	current, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("read the description of #%d before writing the design: %w", number, err)
	}
	_, flat := unfoldDescription(current.Body) // #602: edited in the old layout, written in the new one
	body := insertDesign(flat, renderDesign(rep.Design))
	before := currentSplit(flat)
	if len(rep.Subtickets) > 0 {
		body = replaceSplit(body, rep.Subtickets)
	}
	body = foldDescription(rep.descriptionTLDR(), body) // FR-3
	if got, _ := currentDesign(body); got != rep.Design {
		return fmt.Errorf("the design was not written in the description of #%d: the description the engine built holds no design block, or another one; the description is unchanged, and `/ai retry` writes the design again", number)
	}
	if err := s.T.EditIssueBody(ctx, number, body); err != nil {
		return fmt.Errorf("write the design in the description of #%d: %w", number, err)
	}
	if err := s.designWritten(ctx, number); err != nil {
		return err
	}
	s.setAgentLabel(ctx, number, "")
	// FR-11: under `auto`, a design with nothing left open moves on by itself, split by the engine when
	// it has a split (#588). Made before the report is written, so the report says who creates the parts.
	// The `(noted)` risks the move lists when it is made (#587).
	_, noted := designRisks(rep.Design)
	note, split := s.designAdvance(ctx, number, r.w, r.state, moveKey{entry: r.entry, round: r.round}, body, func() []string { return r.handedDesignHolds(rep, body, handed) }, noted)
	var b strings.Builder
	fmt.Fprintf(&b, "📐 **The `%s`"+designedReport, r.agent.Name)
	if rep.Summary != "" {
		b.WriteString(" " + rep.Summary)
	}
	b.WriteString("\n\nThe description now holds the technical design, after the refined ticket.\n")
	if len(rep.Subtickets) > 0 {
		writeSplitChange(&b, before, rep.Subtickets, rep.SplitWhy, split)
	}
	v := reportView{TLDR: rep.descriptionTLDR()}
	if decided := decidedDecisions(rep.Design); len(decided) > 0 {
		writeList(&b, archDecidedHead, "", decided)
		v.Keep = append(v.Keep, archDecidedHead+".")
	}
	writeList(&b, "**Options still open**", "No option is left open.", openOptions(rep.Design))
	writeList(&b, "**Not covered yet** (functional and non-functional requirements)", "Every requirement is covered by a decision.", uncoveredRequirements(rep.Design))
	view := newReportView(b.String())
	v.Lead, v.Full = view.Lead, view.Full
	v.Note, v.Tail = note, fmt.Sprintf("\n%s\n\n%s", r.reportClosing(), r.tag)
	if err := s.finishRun(ctx, number, r.claim.ID, foldReport(v, reportLimit)); err != nil {
		return err
	}
	s.Log.Info("design delivered", "issue", number, "agent", r.agent.Name, "open_options", len(openOptions(rep.Design)))
	return nil
}

// designedReport is in the report of an architect round that delivered a design.
const designedReport = " agent designed this ticket.**"

// deliveredDesign tells whether a run's comment is the report of a delivered technical design.
func deliveredDesign(body, agentName string) bool {
	return strings.HasPrefix(body, fmt.Sprintf("📐 **The `%s`"+designedReport, agentName))
}

// refuseUndesigned refuses `/ai approve` on a ticket whose description holds no design. It tells a
// ticket never designed apart from one whose last architect report delivered a design that the
// description no longer holds (#446).
func (s *Service) refuseUndesigned(ctx context.Context, cmd Command, number int64) error {
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", number, err)
	}
	for _, c := range comments {
		if c.Author == s.Bot && strings.Contains(c.Body, "📐 **The `") && strings.Contains(c.Body, designedReport) {
			return s.refuse(ctx, number, cmd, "The design is missing from the description: the architect's last report delivered one, but the description holds no design block, so there is nothing to approve. `/ai retry` writes the design again.")
		}
	}
	return s.refuse(ctx, number, cmd, "This ticket has no design yet, so there is nothing to approve: wait for the architect's report, or `/ai retry` if it failed.")
}

// designWritten reads the description back after the design was written, and fails when it holds no
// design block: a run never reports a design the description lost (#446).
func (s *Service) designWritten(ctx context.Context, number int64) error {
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("read the description of #%d back after writing the design: %w", number, err)
	}
	if !HasDesign(is.Body) {
		return fmt.Errorf("the design is missing from the description of #%d right after the engine wrote it; `/ai retry` writes it again", number)
	}
	return nil
}

// writeSplitChange says how the architect's split differs from the one the ticket had, and why (FR-27),
// and who creates the parts: the engine, when it split the ticket under `auto` (#588), else `/ai approve`.
func writeSplitChange(b *strings.Builder, before, after []subticket, why string, engineSplit bool) {
	old := map[string]string{}
	for _, st := range before {
		old[st.Title] = st.Body
	}
	fmt.Fprintf(b, "\n**Split** replaced by the architect's: %d parts, in this order (%d before, by %s).", len(after), len(before), splitAuthors(before))
	if why != "" {
		b.WriteString(" Why: " + why)
	}
	b.WriteString("\n\n")
	kept := map[string]bool{}
	for _, st := range after {
		kept[st.Title] = true
		switch prev, had := old[st.Title]; {
		case !had:
			fmt.Fprintf(b, "- new: %s\n", st.Title)
		case prev == st.Body:
			fmt.Fprintf(b, "- kept: %s\n", st.Title)
		default:
			fmt.Fprintf(b, "- changed: %s\n", st.Title)
		}
	}
	for _, st := range before {
		if !kept[st.Title] {
			fmt.Fprintf(b, "- removed: %s\n", st.Title)
		}
	}
	if engineSplit {
		b.WriteString("\nThe engine created the parts: see its note below.\n")
		return
	}
	b.WriteString("\nThe parts are created on `/ai approve` in this state.\n")
}

// splitAuthors names who wrote a split: "nobody" when it is empty.
func splitAuthors(parts []subticket) string {
	if len(parts) == 0 {
		return "nobody"
	}
	if byArchitect(parts) {
		return authorArchitect
	}
	return authorRefiner
}

func writeList(b *strings.Builder, title, none string, items []string) {
	if len(items) == 0 {
		fmt.Fprintf(b, "\n%s: %s\n", title, none)
		return
	}
	fmt.Fprintf(b, "\n%s:\n\n", title)
	for _, it := range items {
		b.WriteString(it + "\n")
	}
}

// DesignTask is the prompt of a design round: the refined ticket, the current design if there is
// one, the original request, the discussion (feedback such as `/ai fix` comes through it) and the
// answer to the agent's last question. split is the split the ticket holds, with the author of each
// part (FR-25). The discussion, the design, the refined ticket, the split and the original request are
// cut in the order of A-1; the instructions and the answer never are.
func DesignTask(repo string, is forge.Issue, comments []forge.Comment, base, refined, design, original string, split []subticket, answer *forge.Comment) task {
	ticket := clipped(refinedPart, rankRefined, fmt.Sprintf("## Issue #%d: %s\n\n### Refined ticket\n\n", is.Number, is.Title), refined, noLimit, "\n").rewritten()
	ticket.wrap = orNone
	t := task{
		fixed(instructionsPart, "", fmt.Sprintf("Design issue #%d of the repository %s. The repository is checked out in the current directory, on the branch `%s`, which its pull request targets, for reading only.\n\n", is.Number, repo, base)),
		ticket,
	}
	if design != "" {
		t = append(t, clipped(designPart, rankDesign, "\n### Current design\n\nThe ticket was designed before; a human may have edited it. Start from this design and change what the discussion asks for, such as a `/ai fix` instruction, a chosen option or an answer.\n\n", design, noLimit, "\n").rewritten())
	}
	if len(split) > 0 {
		var parts strings.Builder
		for _, st := range split {
			fmt.Fprintf(&parts, "#### %s (written by the %s)\n\n%s\n\n", st.Title, st.author(), st.Body)
		}
		t = append(t, clipped(splitPart, rankSplit, "\n### Current split\n\nThe ticket holds this split, with the author of each part. A human may have edited it. Write your own split with `SUBTICKET:` sections to replace it as a whole, or no `SUBTICKET:` section to leave it as it is.\n\n", strings.TrimSpace(parts.String()), noLimit, "\n").rewritten())
	}
	t = append(t, originalSection("\n### Original request\n\n", original), discussionSection(comments))
	return t.and(answerSection(answer)...)
}

// handedDesignHolds is designHolds with the findings handed to the architect (#593 TD-4); it logs the
// hold of an unsettled finding (NFR-4).
func (r *stateRun) handedDesignHolds(rep designReport, body string, handed *handedRecord) []string {
	if f, ok := unsettled(rep.Design, handed); ok {
		r.s.Log.Info("handed finding not settled by the design", "issue", r.is.Number, "finding", fmt.Sprintf("F-%d", f.N))
	}
	return designHolds(rep, body, handed)
}
