package dispatch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// challengerAgent is the agent that reads a refined ticket before a person does (refinement.challenge).
const challengerAgent = "challenger"

// MaxFindings bounds the findings of one challenge: more is a review, not a challenge (FR-15).
const MaxFindings = 6

// maxCommentBody is the longest comment GitHub accepts (see ciPatchLimit).
const maxCommentBody = 65536

// challengeReportLimit is how long a challenged round's report may be. It leaves room, under
// maxCommentBody, for the next-actions block finishRun appends.
const challengeReportLimit = 60000

// principlesFile is the repository's standing preferences, written by people, that the challenger
// cites when it exists (FR-12).
const principlesFile = ".ai-harness/principles.md"

// The kinds of finding (FR-15).
const (
	kindAmend    = "amend"
	kindCut      = "cut"
	kindEscalate = "escalate"
)

// What became of a finding in the round.
const (
	findingOpen     = ""         // cut and escalate: a person decides
	findingApplied  = "applied"  // the refiner applied it
	findingDeclined = "declined" // the refiner declined it, with a reason
	findingDecide   = "decide"   // an amend the refiner did not apply, for another reason: a person decides
)

// finding is one finding of the challenger.
type challengeFinding struct {
	N        int
	Kind     string
	Part     string
	IDs      []string
	Failure  string
	Proposed string
	// Status and Reason say what became of it in the round.
	Status string
	Reason string
}

func (f *challengeFinding) decide(reason string) { f.Status, f.Reason = findingDecide, reason }

var (
	findingsNone = regexp.MustCompile(`(?i)^\**FINDINGS:?\**:?\s*none\.?\s*$`)
	findingStart = regexp.MustCompile("^\\**F-(\\d+)\\**:?\\s+`?([A-Za-z]+)`?\\**\\s*$")
	findingField = regexp.MustCompile(`^\**(Part|IDs|Failure|Proposed)\**:\**\s*(.*)$`)
	// definedID is an ID a ticket defines: a list item that starts with it in bold.
	definedID = regexp.MustCompile(`(?m)^\s*[-*]\s+\*\*((?:FR|NFR|EC|AC|A)-\d+)\*\*`)
	idForm    = regexp.MustCompile(`^(?:FR|NFR|EC|AC|A)-\d+$`)
	// amendLine is one line of the FINDINGS: block of an amend report.
	amendLine = regexp.MustCompile(`(?i)^\s*(?:[-*]\s+)?\**F-(\d+)\**:?\s+\**(applied|declined)\**\b:?\s*(.*)$`)
)

// sectionNames are what a finding may name instead of an ID: the sections that hold none.
var sectionNames = []string{"Summary", "Context", "Out of scope"}

// ticketIDs is what a refined ticket defines, per container: the ticket itself and each part of its
// split, which reuse IDs such as FR-1 (EC-14).
type ticketIDs struct {
	ticket    map[string]bool
	parts     []subticket
	partIDs   []map[string]bool
	architect bool
}

// readIDs reads the IDs of a refined ticket, as the description holds it (without its design block).
func readIDs(refined string) ticketIDs {
	text := refined
	var out ticketIDs
	if start, end, ok := findSplit(text); ok {
		out.parts = parseSplit(text[start:end])
		out.architect = byArchitect(out.parts)
		text = text[:start] + text[end:]
	}
	out.ticket = idsIn(text)
	for _, p := range out.parts {
		out.partIDs = append(out.partIDs, idsIn(p.Body))
	}
	return out
}

func idsIn(text string) map[string]bool {
	out := map[string]bool{}
	for _, m := range definedID.FindAllStringSubmatch(text, -1) {
		out[m[1]] = true
	}
	return out
}

// part returns the index of the part a finding names, -1 for the ticket itself.
func (t ticketIDs) part(name string) (int, bool) {
	n := strings.Trim(strings.TrimSpace(name), "`\"*“”")
	if n == "" || strings.EqualFold(n, "ticket") {
		return -1, true
	}
	for i, p := range t.parts {
		if strings.EqualFold(strings.TrimSpace(p.Title), n) {
			return i, true
		}
	}
	return 0, false
}

// parseChallenge reads a challenger's report and checks it against the ticket (FR-15, FR-16). It
// returns the findings, and the problems that make the report unusable, as the agent should read them.
func parseChallenge(text string, ids ticketIDs) ([]*challengeFinding, []string) {
	var out []*challengeFinding
	var cur *challengeFinding
	var field *string
	none := false
	for _, line := range strings.Split(unwrapFence(text), "\n") {
		trimmed := strings.TrimSpace(line)
		switch m := findingStart.FindStringSubmatch(trimmed); {
		case findingsNone.MatchString(trimmed):
			none, cur, field = true, nil, nil
		case m != nil:
			n, _ := strconv.Atoi(m[1])
			cur = &challengeFinding{N: n, Kind: strings.ToLower(m[2])}
			out, field = append(out, cur), nil
		case cur == nil:
		default:
			if f := findingField.FindStringSubmatch(trimmed); f != nil {
				switch f[1] {
				case "Part":
					cur.Part, field = strings.TrimSpace(f[2]), nil
				case "IDs":
					for _, id := range strings.Split(f[2], ",") {
						if id = strings.Trim(strings.TrimSpace(id), "`*"); id != "" {
							cur.IDs = append(cur.IDs, id)
						}
					}
					field = nil
				case "Failure":
					cur.Failure, field = f[2], &cur.Failure
				case "Proposed":
					cur.Proposed, field = f[2], &cur.Proposed
				}
				continue
			}
			if field != nil {
				*field += "\n" + line
			}
		}
	}
	for _, f := range out {
		f.Failure, f.Proposed = strings.TrimSpace(f.Failure), strings.TrimSpace(f.Proposed)
	}
	var problems []string
	switch {
	case none && len(out) > 0:
		problems = append(problems, "Your report says `FINDINGS: none` and lists findings too: give one or the other.")
	case !none && len(out) == 0:
		problems = append(problems, "Your last message has neither the line `FINDINGS: none` nor a finding starting with `F-<n> <kind>`, so it is not a report.")
	case len(out) > MaxFindings:
		problems = append(problems, fmt.Sprintf("Your report has %d findings; at most %d are allowed: keep the ones whose failure costs most.", len(out), MaxFindings))
	}
	seen := map[int]bool{}
	for _, f := range out {
		problems = append(problems, f.problems(ids, seen)...)
	}
	return out, problems
}

// problems lists what is wrong with one finding.
func (f *challengeFinding) problems(ids ticketIDs, seen map[int]bool) []string {
	var out []string
	name := fmt.Sprintf("F-%d", f.N)
	if seen[f.N] {
		out = append(out, fmt.Sprintf("Two findings are numbered %s: number them F-1, F-2 and so on.", name))
	}
	seen[f.N] = true
	if !slices.Contains([]string{kindAmend, kindCut, kindEscalate}, f.Kind) {
		out = append(out, fmt.Sprintf("%s has the kind %q: the kind is amend, cut or escalate.", name, f.Kind))
	}
	for field, v := range map[string]string{"Failure": f.Failure, "Proposed": f.Proposed} {
		if v == "" {
			out = append(out, fmt.Sprintf("%s has no `%s:` line.", name, field))
		}
	}
	if len(f.IDs) == 0 {
		out = append(out, fmt.Sprintf("%s has no `IDs:` line: name the IDs it concerns, or Summary, Context or Out of scope.", name))
	}
	part, ok := ids.part(f.Part)
	if !ok {
		titles := make([]string, len(ids.parts))
		for i, p := range ids.parts {
			titles[i] = fmt.Sprintf("%q", p.Title)
		}
		return append(out, fmt.Sprintf("%s names the part %q, which the proposed split does not have (its parts: %s).", name, f.Part, orNothing(strings.Join(titles, ", "))))
	}
	defined := ids.ticket
	if part >= 0 {
		defined = ids.partIDs[part]
	}
	for _, id := range f.IDs {
		switch {
		case slices.ContainsFunc(sectionNames, func(s string) bool { return strings.EqualFold(s, id) }):
		case !idForm.MatchString(id):
			out = append(out, fmt.Sprintf("%s names %q, which is neither an ID (FR-n, NFR-n, EC-n, AC-n, A-n) nor a section (Summary, Context, Out of scope).", name, id))
		case !defined[id] && part >= 0:
			out = append(out, fmt.Sprintf("%s names %s, which the part %q does not define.", name, id, ids.parts[part].Title))
		case !defined[id]:
			out = append(out, fmt.Sprintf("%s names %s, which the ticket does not define.", name, id))
		case strings.TrimSpace(f.Part) == "" && slices.ContainsFunc(ids.partIDs, func(m map[string]bool) bool { return m[id] }):
			out = append(out, fmt.Sprintf("%s names %s without a `Part:` line, and parts of the proposed split define %s too: name the part, or write `Part: ticket` for the ticket itself.", name, id, id))
		}
	}
	return out
}

func orNothing(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// challengeRound is what a challenge did in a refinement round, held until the round's report.
type challengeRound struct {
	Outcome  string
	Reason   string // why the challenge was skipped, did not run or stopped
	Stopped  string // what the pause stopped, when the round stopped after the challenge
	Agent    agent.Agent
	Spent    agent.Result
	Ran      bool // the challenger was started: its footer goes in the report
	Findings []*challengeFinding
	// Question is what the refiner asked in its amend run, quoted in the report.
	Question string
	// err is what the challenger failed with, when the challenge failed: its record's cause.
	err error
	// budget is the last budget the run's checks found before the challenger started, which its
	// records hold; nil when no check settled the run's start (#512 TD-2).
	budget *float64
	// gate is the challenger's, which holds the memory of its run (#816); nil until it starts.
	gate *resumeGate
}

func (c *challengeRound) add(res agent.Result) { addResult(&c.Spent, res) }

// info is what the round's marker records (FR-29).
func (c *challengeRound) info() ChallengeInfo {
	out := ChallengeInfo{Outcome: c.Outcome}
	for _, f := range c.Findings {
		switch f.Kind {
		case kindAmend:
			out.Amend++
		case kindCut:
			out.Cut++
		case kindEscalate:
			out.Escalate++
		}
		switch f.Status {
		case findingApplied:
			out.Applied++
		case findingDeclined:
			out.Declined++
		}
	}
	return out
}

func (c *challengeRound) with(status string) []*challengeFinding {
	var out []*challengeFinding
	for _, f := range c.Findings {
		if f.Status == status || (status == findingDecide && f.Status == findingOpen) {
			out = append(out, f)
		}
	}
	return out
}

// questionError is an agent's reply that ends with a question.
type questionError struct{ q agentQuestion }

func (e *questionError) Error() string { return "the agent asked a question: " + firstLine(e.q.Text) }

// unusableError is the problems of an agent's last report, after its last attempt.
type unusableError struct{ problems []string }

func (e *unusableError) Error() string { return "no usable report: " + strings.Join(e.problems, " ") }

// attempts runs agent a on task until its reply is a report check accepts, with one more attempt
// (MaxAttempts) when it is not. check gets whether the attempt is the last. A reply that ends with
// NEEDS_INPUT: is a *questionError, or, when askIsProblem, a problem told to the agent like the
// others. add gets each run's figures. g is the gate of agent a. The retry resumes the latest call's
// session, and runs cold without one (TD-3, FR-4).
func (r *stateRun) attempts(ctx context.Context, a agent.Agent, g *resumeGate, t task, retry string, add func(agent.Result), askIsProblem bool, check func(text string, last bool) ([]string, error)) (string, error) {
	s := r.s
	session := ""
	for attempt := 1; ; attempt++ {
		resume := ""
		if attempt > 1 {
			resume = s.retrySession(r.is.Number, a.Name, session)
		}
		res, err := s.runAgent(ctx, r.is.Number, a, t, g, resume)
		add(res)
		session = res.SessionID
		if err != nil {
			return "", err
		}
		if err := r.checkStopped(ctx); err != nil {
			return "", err
		}
		var problems []string
		if q, ok := needsInput(res.Text); ok {
			if !askIsProblem {
				return "", &questionError{q: q}
			}
			problems = []string{"You asked a question. Do not ask: write your report, and make anything a person must decide an `escalate` finding."}
		} else if problems, err = check(res.Text, attempt == MaxAttempts); err != nil {
			return "", err
		}
		if len(problems) == 0 {
			return res.Text, nil
		}
		if attempt == MaxAttempts {
			return "", &unusableError{problems: problems}
		}
		t = fixedTask(followUpPart, strings.Join(problems, "\n")+"\n\n"+retry)
	}
}

// refineInput is what the refiner's first run of a round was given, which the amend run needs too.
type refineInput struct {
	base     string
	original string
	verdict  verdictTask
}

// challenged reports whether this round is challenged: the repository asks for it (on or risky) and
// the round was not started by `/ai fix`, where a person steers (FR-3, EC-4). Under risky, a challenged
// round whose ticket is not risky is skipped, with notRisky's reason.
func (r *stateRun) challenged() bool {
	return r.s.States.Project.Challenges() != project.ChallengeOff && !fromFix(r.comments, r.s.Bot, r.agent.Name, r.entry)
}

// notRisky is why refinement.challenge: risky skips the challenge of the refinement the round wrote,
// "" when the round is to be challenged (#334 FR-4, FR-7). A round is risky when the refiner's report
// for this round gives the design verdict required, or the written description holds a proposed split:
// the refiner's, or an architect split that is kept. The verdict a person left in the description
// does not count (EC-2).
func (r *stateRun) notRisky(w writtenRefinement) string {
	if r.s.States.Project.Challenges() != project.ChallengeRisky {
		return ""
	}
	rf := w.Refinement
	if w.KeepSplit || len(rf.Subtickets) > 0 || rf.Verdict != nil && rf.Verdict.required() {
		return ""
	}
	if rf.Verdict == nil {
		return fmt.Sprintf("the workflow version `%s` asks for no design verdict and the ticket proposes no split", r.w.Ref())
	}
	return "the design verdict is `not needed` and the ticket proposes no split"
}

// fromFix reports whether the round was started by `/ai fix`: an answer with the fix marker came after
// the agent's last run in this entry, as `due` reads it. A round that starts an entry was not started by
// `/ai fix`, even when one was left unanswered in an earlier stay (FR-4). It wins over a `/ai retry` in
// the same interval (A-5); an answer written before the marker existed reads as a retry (NFR-4).
func fromFix(comments []forge.Comment, bot, agentName string, entry int64) bool {
	runs := runRecords(comments, bot, agentName, entry)
	if len(runs) == 0 {
		return false
	}
	last := runs[len(runs)-1].comment.ID
	for _, c := range comments {
		if c.ID <= last || c.Author != bot || !strings.Contains(c.Body, retryMarker) {
			continue
		}
		if _, ok := ParseFixAck(c.Body); ok {
			return true
		}
	}
	return false
}

// lastChallenged reports whether the agent's latest report on the ticket was challenged to the end.
func lastChallenged(comments []forge.Comment, bot, agentName string) bool {
	runs := runRecords(comments, bot, agentName, -1)
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].question {
			continue
		}
		c, ok := ParseChallenge(runs[i].comment.Body)
		return ok && c.Challenged()
	}
	return false
}

// budgetAllows reports whether another run of the round may start: the spend on the ticket so far,
// this round's runs included, is below its budget (FR-25). why says otherwise, without the words of a
// failed run (EC-7).
func (r *stateRun) budgetAllows(roundExtra float64) (bool, string) {
	if r.budget <= 0 {
		return true, ""
	}
	spent := r.spentBefore + r.spent.CostUSD + roundExtra
	if spent < r.budget {
		return true, ""
	}
	return false, fmt.Sprintf("the agents have spent about $%.2f on this ticket, and its budget is $%.2f", spent, r.budget)
}

// editedSince reports whether the description is no longer the one the engine wrote: a person edited it.
// The next-actions block and the cost section are left out of the comparison; current is the
// description as it is now, both included, for a write that carries them on.
func (r *stateRun) editedSince(ctx context.Context, written string) (current string, edited bool, err error) {
	is, err := r.s.T.GetIssue(ctx, r.is.Number)
	if err != nil {
		return "", false, fmt.Errorf("get issue #%d: %w", r.is.Number, err)
	}
	norm := func(s string) string {
		return strings.TrimSpace(strings.ReplaceAll(nextactions.Strip(s), "\r\n", "\n"))
	}
	return is.Body, norm(is.Body) != norm(written), nil
}

// challenge runs the challenger on the refined ticket the round wrote, then the refiner once more with
// the amend findings, and returns what the round did and the description it ends with. It never fails:
// after the first write, the refinement stands whatever happens (NFR-3). The challenge is skipped,
// with no run, when the budget does not allow it, or else when the ticket is not risky under
// refinement.challenge: risky (notRisky); the budget's reason wins (#334 A-2).
func (r *stateRun) challenge(ctx context.Context, first writtenRefinement, in refineInput) (*challengeRound, writtenRefinement) {
	s, n := r.s, r.is.Number
	cr := &challengeRound{Agent: agent.Agent{Name: challengerAgent}, budget: r.usageContext().lastBudget()}
	r.cr = cr // the gates count the challenge's spend
	ok, why := r.budgetAllows(0)
	if ok {
		why = r.notRisky(first)
	}
	if why != "" {
		cr.Outcome, cr.Reason = ChallengeSkipped, why
		s.Log.Info("challenge skipped", "issue", n, "agent", challengerAgent, "reason", why)
		return cr, first
	}
	ch, err := s.agentNamed(challengerAgent, "", "")
	if err != nil {
		cr.Outcome, cr.Reason, cr.Ran, cr.err = ChallengeFailed, "the challenger cannot be loaded: "+oneLine(err.Error()), true, err
		s.Log.Error("challenge failed", "issue", n, "agent", challengerAgent, "reason", cr.Reason)
		return cr, first
	}
	cr.Agent, cr.Ran = ch, true
	refined, _ := splitBody(first.Body)
	view := withoutVerdict(withoutDesign(refined))
	ids := readIDs(view)
	t := ChallengeTask(s.Repo, r.is, r.comments, in.base, view, in.original, hasPrinciples(s.Dir))
	s.Log.Info("challenge started", "issue", n, "agent", ch.Name)
	var found []*challengeFinding
	cr.gate = r.newGate()
	_, err = r.attempts(ctx, ch, cr.gate, t, challengeRetry, cr.add, true, func(text string, _ bool) ([]string, error) {
		var problems []string
		found, problems = parseChallenge(text, ids)
		return problems, nil
	})
	s.logMemory(n, ch.Name, cr.gate)
	if err != nil {
		if errors.Is(err, errStopped) {
			cr.Outcome, cr.Reason, cr.Stopped = ChallengeStopped, "the ticket was paused", "the challenge"
		} else {
			cr.Outcome, cr.Reason, cr.err = ChallengeFailed, runFailure(err), err
		}
		s.Log.Warn("challenge did not run", "issue", n, "agent", ch.Name, "outcome", cr.Outcome, "reason", cr.Reason)
		return cr, first
	}
	cr.Outcome, cr.Findings = ChallengeDone, found
	info := cr.info()
	s.Log.Info("challenge done", "issue", n, "agent", ch.Name, "amend", info.Amend, "cut", info.Cut, "escalate", info.Escalate)
	return cr, r.amend(ctx, cr, first, in, ids)
}

// amend runs the refiner once more with the challenge's amend findings (FR-18), and returns the
// description the round ends with. Each amend finding ends applied, declined, or for a person.
func (r *stateRun) amend(ctx context.Context, cr *challengeRound, first writtenRefinement, in refineInput, ids ticketIDs) writtenRefinement {
	s, n := r.s, r.is.Number
	var amends []*challengeFinding
	for _, f := range cr.Findings {
		switch {
		case f.Kind != kindAmend:
		case ids.architect && strings.TrimSpace(f.Part) != "" && !strings.EqualFold(strings.TrimSpace(f.Part), "ticket"):
			f.decide("it concerns a part the architect wrote, which the refiner keeps as it is")
		default:
			amends = append(amends, f)
		}
	}
	if len(amends) == 0 {
		return first // FR-19
	}
	decideAll := func(reason string) writtenRefinement {
		for _, f := range amends {
			if f.Status == findingOpen {
				f.decide(reason)
			}
		}
		s.Log.Warn("amend run did not apply the findings", "issue", n, "agent", r.agent.Name, "amend", len(amends), "reason", reason)
		return first
	}
	if ok, why := r.budgetAllows(cr.Spent.CostUSD); !ok {
		return decideAll("the refiner did not run again: " + why) // EC-8
	}
	if _, edited, err := r.editedSince(ctx, first.Body); err != nil || edited {
		if err != nil {
			return decideAll("the refiner did not run again: " + runFailure(err))
		}
		return decideAll("the description was edited after the refinement, so the refiner did not run again and your edit is kept") // EC-11
	}
	refined, _ := splitBody(first.Body)
	view := withoutVerdict(withoutDesign(refined))
	verdict := in.verdict
	if verdict.Ask {
		verdict.Current, _ = verdictText(first.Body)
	}
	is := r.is
	is.Body = first.Body
	t := RefineTask(s.Repo, is, r.comments, in.base, view, in.original, nil, verdict).and(fixed(findingsPart, "", amendTask(amends)))
	retry := amendRetry(verdict.Ask)
	s.Log.Info("amend run started", "issue", n, "agent", r.agent.Name, "amend", len(amends))
	var amended refinement
	var mentions map[int]amendMention
	_, err := r.attempts(ctx, r.agent, r.resumeGate(), t, retry, r.add, false, func(text string, last bool) ([]string, error) {
		rf, ok := parseRefinement(text)
		if !ok {
			return []string{"Your last message has no `TICKET:` section, so it is not a report."}, nil
		}
		if !verdict.Ask {
			rf.Verdict, rf.VerdictProblem = nil, ""
		}
		rf.UX = first.Refinement.UX // the findings are not about the interface: its verdict stands
		problems := rf.problems(verdict.Ask)
		if !ids.architect && len(rf.Subtickets) > MaxSubtickets {
			problems = append(problems, fmt.Sprintf("The report proposes %d sub-tickets; at most %d are allowed.", len(rf.Subtickets), MaxSubtickets))
		}
		problems = append(problems, missingIDs(ids, rf)...)
		ms := parseAmendFindings(text)
		var silent []string
		for _, f := range amends {
			if _, ok := ms[f.N]; !ok {
				silent = append(silent, fmt.Sprintf("The `FINDINGS:` block says nothing of F-%d: write `F-%d applied` or `F-%d declined: <reason>`.", f.N, f.N, f.N))
			}
		}
		if len(problems) == 0 && (len(silent) == 0 || last) { // EC-10: on the last attempt, a silence is for a person
			amended, mentions = rf, ms
			return nil, nil
		}
		return append(problems, silent...), nil
	})
	if err != nil {
		var q *questionError
		switch {
		case errors.Is(err, errStopped):
			cr.Stopped = "the refiner's run with the findings"
			return decideAll("the ticket was paused before the refiner applied it")
		case errors.As(err, &q):
			cr.Question = q.q.Text
			return decideAll("the refiner asked a question instead of applying it") // EC-9
		}
		return decideAll("the refiner's run with the findings did not finish: " + runFailure(err))
	}
	// A person's edit during the run is kept: the amended ticket is not written over it.
	current, edited, err := r.editedSince(ctx, first.Body)
	if err != nil {
		return decideAll("the amended ticket was not written: " + runFailure(err))
	}
	if edited {
		return decideAll("the description was edited during the refiner's run, so the amended ticket was not written and your edit is kept")
	}
	// The current body carries the next-actions block as it is now, which may have changed in the round.
	second, err := r.writeRefinement(ctx, amended, in.original, current)
	if err != nil {
		return decideAll("the amended ticket was not written: " + runFailure(err))
	}
	applied, declined := 0, 0
	for _, f := range amends {
		switch m, ok := mentions[f.N]; {
		case !ok:
			f.decide("the refiner neither applied nor declined it")
		case m.applied:
			f.Status = findingApplied
			applied++
		default:
			f.Status, f.Reason = findingDeclined, m.reason
			declined++
		}
	}
	s.Log.Info("amend run done", "issue", n, "agent", r.agent.Name, "amend", len(amends), "applied", applied, "declined", declined)
	return second
}

// runFailure is why a run of the round did not finish, for the report and the log.
func runFailure(err error) string {
	var jd *jobDeadlineError
	var u *unusableError
	if lim, ok := agent.UsageLimit(err); ok {
		// The challenge is not deferred (A-9): the round ends without it, and the note gives the reset.
		return "the challenger reached the usage limit, which " + resetClause(lim)
	}
	switch {
	case errors.As(err, &jd):
		return "the job's time ran out"
	case errors.As(err, &u):
		return "its report was unusable twice: " + oneLine(strings.Join(u.problems, " "))
	}
	return oneLine(err.Error())
}

// amendMention is what an amend report says of one finding.
type amendMention struct {
	applied bool
	reason  string
}

// parseAmendFindings reads the FINDINGS: block of an amend report: the lines before TICKET: that
// say a finding was applied or declined.
func parseAmendFindings(text string) map[int]amendMention {
	out := map[int]amendMention{}
	for _, line := range strings.Split(unwrapFence(text), "\n") {
		if ticketLine.MatchString(strings.TrimSpace(line)) {
			break
		}
		m := amendLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		if strings.EqualFold(m[2], findingApplied) {
			out[n] = amendMention{applied: true}
			continue
		}
		reason := strings.TrimSpace(strings.TrimLeft(m[3], ":—- "))
		if reason == "" {
			reason = "no reason given"
		}
		out[n] = amendMention{reason: reason}
	}
	return out
}

// missingIDs lists the IDs of the first version that an amended report drops, per container (FR-22).
// An architect split is kept as it is, so only the ticket is checked then.
func missingIDs(first ticketIDs, rf refinement) []string {
	var out []string
	if miss := dropped(first.ticket, idsIn(rf.Ticket)); len(miss) > 0 {
		out = append(out, fmt.Sprintf("The ticket lost the IDs %s of the current version: keep every ID.", strings.Join(miss, ", ")))
	}
	if first.architect {
		return out
	}
	for i, p := range first.parts {
		j := slices.IndexFunc(rf.Subtickets, func(st subticket) bool {
			return strings.EqualFold(strings.TrimSpace(st.Title), strings.TrimSpace(p.Title))
		})
		if j < 0 {
			out = append(out, fmt.Sprintf("The part %q of the current version is missing: keep every part and its title.", p.Title))
			continue
		}
		if miss := dropped(first.partIDs[i], idsIn(rf.Subtickets[j].Body)); len(miss) > 0 {
			out = append(out, fmt.Sprintf("The part %q lost the IDs %s of the current version: keep every ID.", p.Title, strings.Join(miss, ", ")))
		}
	}
	return out
}

func dropped(before, after map[string]bool) []string {
	var out []string
	for id := range before {
		if !after[id] {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

const challengeRetry = "Finish with your report in the format of the task: the line `FINDINGS: none`, or 1 to 6 findings, each starting with `F-<n> <amend|cut|escalate>` and holding the `IDs:`, `Failure:` and `Proposed:` lines (and `Part:` for a finding on a part of the proposed split)."

func amendRetry(verdict bool) string {
	d := ""
	if verdict {
		d = " a `DESIGN:` line with your verdict and its reason, a `SIZE:` line with the ticket's size and its reason,"
	}
	return "Finish with the full report in the format of the task: a `SUMMARY:` line," + d + " a `FINDINGS:` block with one line per finding (`F-<n> applied` or `F-<n> declined: <reason>`), then `TICKET:` with every section of the template and every ID of the current version, then a `SUBTICKET: <title>` section per part of the split."
}

// amendTask is the part of the amend run's task that holds the findings to apply: only the amend
// findings, never a cut or an escalation (FR-20).
func amendTask(amends []*challengeFinding) string {
	var b strings.Builder
	b.WriteString("\n## Findings to apply\n\nA challenger read the current refined version above and made the findings below. Apply each one you agree with, and change nothing else but what that change makes necessary. Keep every ID. Decline a finding that removes or relaxes what the author asked for, or that overturns what a person decided in the discussion.\n\n")
	b.WriteString("In your report, put a `FINDINGS:` block between the `SUMMARY:` line (and the `DESIGN:` and `SIZE:` lines, if any) and `TICKET:`, with one line per finding: `F-<n> applied`, or `F-<n> declined: <one-line reason>`.\n")
	for _, f := range amends {
		fmt.Fprintf(&b, "\n### F-%d (%s)\n\n", f.N, strings.Join(f.IDs, ", "))
		if p := strings.TrimSpace(f.Part); p != "" && !strings.EqualFold(p, "ticket") {
			fmt.Fprintf(&b, "Part: %s\n\n", p)
		}
		fmt.Fprintf(&b, "Failure: %s\n\nProposed:\n\n%s\n", f.Failure, f.Proposed)
	}
	return b.String()
}

// hasPrinciples reports whether the checkout in dir holds a non-empty principles file (FR-12, EC-15).
func hasPrinciples(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, principlesFile))
	return err == nil && strings.TrimSpace(string(b)) != ""
}

// ChallengeTask is the challenger's prompt: the original request, the refined ticket with its split
// (without the design block), the discussion without the refiner's own notes, and the principles file
// when the repository has one (FR-11, FR-12). It never holds the refiner's session. The discussion,
// the refined ticket and the original request are cut in the order of A-1; the instructions and the
// report format never are.
func ChallengeTask(repo string, is forge.Issue, comments []forge.Comment, base, refined, original string, principles bool) task {
	t := task{
		fixed(instructionsPart, "", fmt.Sprintf("Challenge the refined ticket of issue #%d of the repository %s before a person reads it. The repository is checked out in the current directory, on the branch `%s`, which its pull request targets, for reading only.\n\n", is.Number, repo, base)),
		originalSection(fmt.Sprintf("## Issue #%d: %s\n\n### Original request\n\n", is.Number, is.Title), original),
		clipped(refinedPart, rankRefined, "\n### Refined ticket\n\n", refined, noLimit, "\n"),
	}
	if principles {
		t = append(t, fixed(instructionsPart, "", fmt.Sprintf("\n### Principles\n\nThe repository states its standing preferences in `%s`. Read it, and cite it in each finding that rests on it.\n", principlesFile)))
	}
	return append(t,
		discussionSection(challengeDiscussion(comments)),
		fixed(reportPart, "", "\n## Your report\n\nEnd with the line `FINDINGS: none`, or with 1 to 6 findings, each in this form:\n\n```\nF-<n> <amend|cut|escalate>\nPart: <title of the part>   (only for a finding on a part of the proposed split; `Part: ticket` for the ticket itself when it has a split)\nIDs: <ID, …>   (or Summary, Context, Out of scope)\nFailure: <the failure it prevents, with the code path or the sentence of the ticket that shows it>\nProposed: <the text to put in the ticket>\n```\n"),
	)
}

// challengeDiscussion is the comments of the ticket without what the refiner wrote before its
// questions ("What the agent found"): the challenger reads the ticket with a fresh eye (FR-11).
func challengeDiscussion(comments []forge.Comment) []forge.Comment {
	out := make([]forge.Comment, len(comments))
	for i, c := range comments {
		if strings.Contains(c.Body, questionMarker) {
			if start := strings.Index(c.Body, "\n\n**What the agent found:**"); start >= 0 {
				end := strings.Index(c.Body[start:], "\n\nReply in a comment;")
				if end < 0 {
					c.Body = c.Body[:start]
				} else {
					c.Body = c.Body[:start] + c.Body[start+end:]
				}
			}
		}
		out[i] = c
	}
	return out
}

// report is the part of the round's report after the refinement's: the lists of findings and the
// outcome line (FR-26). cut says how much of the proposed texts to keep, 0 for all; drop leaves the
// last findings of the lists out. It returns how many findings it left out.
func (c *challengeRound) report(cut, drop int) (string, int) {
	var b strings.Builder
	applied, decide, declined := c.with(findingApplied), c.with(findingDecide), c.with(findingDeclined)
	left := 0
	keep := func(list []*challengeFinding) []*challengeFinding {
		for drop > 0 && len(list) > 0 {
			list, drop, left = list[:len(list)-1], drop-1, left+1
		}
		return list
	}
	declined = keep(declined)
	decide = keep(decide)
	if len(applied) > 0 {
		b.WriteString("\n**Changed after the challenge**:\n\n")
		for _, f := range applied {
			fmt.Fprintf(&b, "- **F-%d** (%s): %s\n", f.N, f.where(), firstLine(f.Proposed))
		}
	}
	b.WriteString(decideText(decide, cut))
	if len(declined) > 0 {
		b.WriteString("\n**Declined** by the refiner:\n\n")
		for _, f := range declined {
			fmt.Fprintf(&b, "- **F-%d** %s (%s): %s\n", f.N, f.Kind, f.where(), cutText(oneLine(f.Reason), cut))
		}
	}
	if c.Question != "" {
		fmt.Fprintf(&b, "\nThe refiner asked, instead of applying the findings:\n\n%s\n", quote(cutText(c.Question, cut)))
	}
	if left > 0 {
		fmt.Fprintf(&b, "\n_To fit the size limit of a comment, %s left out and the proposed texts are cut._\n", plural(left, "finding is", "findings are"))
	} else if cut > 0 {
		b.WriteString("\n_To fit the size limit of a comment, the proposed texts are cut._\n")
	}
	b.WriteString("\n" + c.outcomeLine() + "\n")
	return b.String(), left
}

// decideBlock is the round's "For you to decide" findings, "" when there is none: it stays visible in a
// folded report (#602 FR-11).
func (c *challengeRound) decideBlock(cut int) string {
	return decideText(c.with(findingDecide), cut)
}

func decideText(decide []*challengeFinding, cut int) string {
	if len(decide) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n**For you to decide**: none of these is in the description. To apply one, comment `/ai fix` with what you want, for example `/ai fix apply F-n`.\n\n")
	for _, f := range decide {
		fmt.Fprintf(&b, "- **F-%d** %s (%s): %s\n", f.N, f.Kind, f.where(), cutText(oneLine(f.Failure), cut))
		if f.Reason != "" {
			fmt.Fprintf(&b, "  _Not applied: %s._\n", strings.TrimRight(f.Reason, ". "))
		}
		fmt.Fprintf(&b, "  Proposed, to apply with `/ai fix apply F-%d`:\n\n%s\n", f.N, quote(cutText(f.Proposed, cut)))
	}
	return b.String()
}

// outcomeLine says what the challenge did. It never holds the text of a failed run (usage.Failure),
// so the refiner's run is never read as failed (EC-7).
func (c *challengeRound) outcomeLine() string {
	var line string
	switch c.Outcome {
	case ChallengeSkipped:
		line = fmt.Sprintf("🔎 The challenge was skipped: %s.", c.Reason)
	case ChallengeFailed:
		line = fmt.Sprintf("🔎 The challenge did not run: %s. The refined ticket above stands.", c.Reason)
	case ChallengeStopped:
		line = "⏹️ The round stopped after the refinement: the ticket was paused (`ai/paused`) during the challenge. The description holds the refined ticket."
	default:
		info := c.info()
		if len(c.Findings) == 0 {
			line = fmt.Sprintf("🔎 The `%s` agent read the refined ticket and found nothing to change.", c.Agent.Name)
		} else {
			line = fmt.Sprintf("🔎 The `%s` agent read the refined ticket: %s (%d amend, %d cut, %d escalate); %d applied, %d declined.",
				c.Agent.Name, plural(info.Findings(), "finding", "findings"), info.Amend, info.Cut, info.Escalate, info.Applied, info.Declined)
		}
		if c.Stopped != "" {
			line += fmt.Sprintf("\n\n⏹️ The round stopped after the refinement: the ticket was paused (`ai/paused`) during %s. The description holds the last version the engine wrote.", c.Stopped)
		}
	}
	if usage.Failure(line) {
		line = "🔎 The challenge did not run to the end: see the run log."
	}
	return line
}

// where names what a finding concerns: its part, if any, and its IDs.
func (f *challengeFinding) where() string {
	ids := strings.Join(f.IDs, ", ")
	if p := strings.TrimSpace(f.Part); p != "" && !strings.EqualFold(p, "ticket") {
		return fmt.Sprintf("part “%s”: %s", p, ids)
	}
	return ids
}

func cutText(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	return truncate(s, n)
}

// quote writes s as a Markdown quote, indented under a list item.
func quote(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i, l := range lines {
		lines[i] = "  > " + l
	}
	return strings.Join(lines, "\n")
}

// closing ends a challenged round's report: the refiner's footer and record for both its runs, the
// challenger's when it ran, and the marker the digest reads (FR-27, FR-29).
func (c *challengeRound) closing(r *stateRun) string {
	out := r.reportClosing()
	if c.Ran {
		o := usage.OK
		u := r.usageContext().measuredBy(c.gate)
		if c.Outcome == ChallengeFailed {
			o, u = usage.Failed, u.failedWith(c.gate, c.err)
		}
		u.id += "-" + challengerAgent
		// The challenger's records hold the last budget the run's checks found before it started (TD-2).
		u.budget, u.segBudgets = c.budget, nil
		out += "\n\n" + r.s.closing(u, c.Agent, c.Spent, o)
	}
	return out + "\n" + challengeMarker(c.info())
}

// fitReport builds the round's report within challengeReportLimit (NFR-4, EC-19): it cuts the proposed
// texts first, then leaves findings out from the end, then cuts the refinement's own text.
func (c *challengeRound) fitReport(head, tail string) string {
	build := func(cut, drop int) (string, int) {
		mid, left := c.report(cut, drop)
		return head + mid + tail, left
	}
	out, _ := build(0, 0)
	if len(out) <= challengeReportLimit {
		return out
	}
	for drop := 0; drop <= len(c.Findings); drop++ {
		if out, left := build(300, drop); len(out) <= challengeReportLimit || left < drop {
			if len(out) <= challengeReportLimit {
				return out
			}
			break
		}
	}
	mid, _ := c.report(300, len(c.Findings))
	room := challengeReportLimit - len(mid) - len(tail) - 200
	return truncate(head, max(room, 0)) + "\n\n_The report is cut here to fit the size limit of a comment._\n" + mid + tail
}
