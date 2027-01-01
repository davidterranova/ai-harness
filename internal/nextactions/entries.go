package nextactions

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// ApproveRoute is where `/ai approve` takes a ticket, as the engine's routing decides it (TD-2 of #603).
type ApproveRoute string

// The routes of `/ai approve`.
const (
	// ApproveTo moves the ticket to its approved state, with no split.
	ApproveTo ApproveRoute = "to"
	// ApproveDesign sends the ticket to its design state: a `/ai design` request or a `required` verdict.
	ApproveDesign ApproveRoute = "design"
	// ApproveSplit creates the parts of the proposed split.
	ApproveSplit ApproveRoute = "split"
	// ApproveRefused is a ticket `/ai approve` would refuse, which the block does not offer it on.
	ApproveRefused ApproveRoute = "refused"
)

// Approval is what `/ai approve` would do with the ticket as it is now. The dispatch package routes it
// (Service.ApprovalRoute), with the rule `/ai approve` itself follows; the block only words it.
type Approval struct {
	Route ApproveRoute
	// To is the state the ticket goes to. For a split, the split state, or empty when the ticket closes.
	To workflow.State
	// PartsIn is the state the parts of a split are created in, and Parts how many there are.
	PartsIn workflow.State
	Parts   int
	// Verdict is the design verdict read from the description: "required", "not needed" or empty.
	Verdict string
	// Requested says that a `/ai design` request sends the ticket to its design state.
	Requested bool
	// UX says that ApproveDesign leads to the state where the interface is designed.
	UX bool
	// Returns says that `/ai ux` sent the ticket here from its design state: it goes back there once its
	// interface is accepted, whatever its design verdict. It is also set on a refused approval.
	Returns bool
	// Refusal says why `/ai approve` would refuse, for ApproveRefused.
	Refusal string
}

// ListsApprove reports whether the block lists `/ai approve`: the state's agent refines or designs,
// and no agent works. The builders read the approval's route only then (NFR-3 of #603).
func (t Ticket) ListsApprove() bool {
	return t.Open && t.plans() && !t.has(LabelWorking)
}

// entry is one command line of the block: the command, what it does, and its outcome (FR-5 of #603).
type entry struct {
	key, cmd, does, then string
	// label is the ai/* label whose step the line is, in the expected section; empty elsewhere.
	label string
}

func (e entry) line() string {
	line := fmt.Sprintf("- `%s`: %s **Then:** %s", e.cmd, e.does, e.then)
	if e.label != "" {
		line += fmt.Sprintf(" (`%s`)", e.label)
	}
	return line + "\n"
}

// agentPhrase says which agent runs in a state, or that none does. On a paused ticket, an agent
// starts only after `/ai resume` (EC-8).
func (t Ticket) agentPhrase(st workflow.State) string {
	if st.OnEnter == nil {
		return "no agent runs"
	}
	if t.has(LabelPaused) {
		return fmt.Sprintf("the `%s` agent starts only after `/ai resume`", st.OnEnter.Agent)
	}
	return fmt.Sprintf("the `%s` agent runs", st.OnEnter.Agent)
}

// goesTo is the outcome of a command that moves the ticket to st, with the engine's next move from
// there under `auto` (FR-6).
func (t Ticket) goesTo(st workflow.State) string {
	if st.ID == t.State.ID {
		return t.staysWith(st.OnEnter)
	}
	return fmt.Sprintf("the ticket goes to **%s**, and %s.%s", st.Column, t.agentPhrase(st), t.engineMoves(st))
}

// staysWith is the outcome of a command that leaves the ticket in its state, where hook's agent runs
// (none for nil).
func (t Ticket) staysWith(hook *workflow.Hook) string {
	out := t.stays(hook)
	if hook != nil {
		out += t.engineMoves(t.State)
	}
	return out
}

// stays is staysWith with no word on the engine's own moves.
func (t Ticket) stays(hook *workflow.Hook) string {
	st := t.State
	st.OnEnter = hook
	return fmt.Sprintf("the ticket stays in **%s**, and %s.", t.State.Column, t.agentPhrase(st))
}

// fixOutcome is the outcome of `/ai fix` where hook's agent plans: the engine never approves the round
// that follows it in the UX state, so none is promised there.
func (t Ticket) fixOutcome(hook *workflow.Hook) string {
	if slices.ContainsFunc(t.Workflow.EngineMoves(t.State), func(m workflow.EngineMove) bool { return m.FromUX }) {
		return t.stays(hook)
	}
	return t.staysWith(hook)
}

// engine reports whether the block names the engine's own moves: under `auto`, on a ticket that is
// not paused (TD-3 of #603).
func (t Ticket) engine() bool {
	return t.Autonomy != nil && t.Autonomy.Level == "auto" && !t.has(LabelPaused)
}

// engineMoves words the moves the engine makes by itself out of st, the next one only (A-3). A ticket
// that waits for open blockers is promised no start (EC-9).
func (t Ticket) engineMoves(st workflow.State) string {
	if !t.engine() {
		return ""
	}
	byEvent := map[string][]workflow.EngineMove{}
	for _, m := range t.Workflow.EngineMoves(st) {
		if m.Event == workflow.EventAutoStarted && t.startHeld() {
			continue
		}
		byEvent[m.Event] = append(byEvent[m.Event], m)
	}
	var out string
	if ms := byEvent[workflow.EventAutoApproved]; len(ms) > 0 {
		sort.SliceStable(ms, func(i, j int) bool {
			rank := func(m workflow.EngineMove) int {
				switch {
				case m.UX:
					return 0
				case m.Design:
					return 1
				}
				return 2
			}
			return rank(ms[i]) < rank(ms[j])
		})
		back := t.returnFrom(st)
		if back == returnSure {
			ms = slices.DeleteFunc(ms, func(m workflow.EngineMove) bool { return !m.Design })
		}
		var to []string
		for _, m := range ms {
			target := fmt.Sprintf("to **%s** (%s)", m.To.Column, t.agentPhrase(m.To))
			switch {
			case m.UX:
				target += " on a `required` UX verdict"
			case m.Design && back == returnSure && st.ID == t.State.ID:
				target += ", where `/ai ux` sent it from"
			case m.Design && back == returnSure:
				target += ", where `/ai ux` sends it from"
			case m.Design && back == returnUnknown:
				target += " on a `required` design verdict, or when `/ai ux` sent the ticket from there"
			case m.Design:
				target += " on a `required` design verdict"
			case len(ms) > 1:
				target = "otherwise " + target
			}
			to = append(to, target)
		}
		round := "after a clean round"
		if ms[0].FromUX {
			round += " that follows your answers to the designer's questions"
		}
		out += fmt.Sprintf(" 🤖 Under `auto`, %s, the engine moves the ticket by itself %s.", round, strings.Join(to, ", "))
	}
	for _, m := range byEvent[workflow.EventAutoStarted] {
		out += fmt.Sprintf(" 🤖 Under `auto`, when no open issue blocks it, the engine starts the ticket by itself: it goes to **%s** (%s).", m.To.Column, t.agentPhrase(m.To))
	}
	return out
}

// designReturn is what the block knows of a return to the design state out of a state (returnFrom).
type designReturn int

const (
	returnNone    designReturn = iota // the ticket leaves the state by its verdicts
	returnSure                        // `/ai ux` sends, or sent, it from its design state: it goes back there
	returnUnknown                     // the block has no route that tells
)

// returnFrom tells whether the ticket goes back to its design state once it leaves st (TD-4 of #838). A
// move from the design state to st is a `/ai ux`; of a ticket already in st, only the approval's route
// knows where it came from.
func (t Ticket) returnFrom(st workflow.State) designReturn {
	design, ok := t.Workflow.ReturnsToDesign(st)
	switch {
	case !ok:
		return returnNone
	case t.State.ID == design.ID, t.State.ID == st.ID && t.Approval != nil && t.Approval.Returns:
		return returnSure
	case t.State.ID == st.ID && (t.Approval == nil || t.Approval.Route == ApproveRefused):
		return returnUnknown
	}
	return returnNone
}

// startHeld tells whether open blockers keep `/ai start` from moving the ticket out of its state.
func (t Ticket) startHeld() bool {
	_, starts := t.Workflow.MoveFor(t.State, workflow.VerbStart)
	return starts && len(t.Blocked.By) > 0
}

// waitsForBlockers tells whether the ticket's next step is the close of its blockers, by the predicate the
// label needs/you follows (blockersSettle).
func (t Ticket) waitsForBlockers() bool {
	return len(t.Blocked.By) > 0 && BlockersShow(t.Workflow, t.State) && blockersSettle(t.Open, t.Labels, t.Workflow, t.State)
}

// say is the wording for one blocker or for several; a "%s" in it stands for the blockers.
func (b Blocked) say(one, several string) string {
	if len(b.By) == 1 {
		several = one
	}
	return strings.ReplaceAll(several, "%s", b.By.String())
}

func (b Blocked) closed() string { return b.say("%s is closed", "%s are closed") }

func (b Blocked) merged() string { return b.say("%s closes with a merge", "%s close with a merge") }

// lifted says that the ticket's blockers are gone, whichever way.
func (b Blocked) lifted() string {
	return b.closed() + b.say(" or the dependency is removed", " or the dependencies are removed")
}

// byCommand tells whether only `/ai start` starts the ticket once its blockers are closed: a part, and a
// ticket with a blocker elsewhere, of which the engine cannot see whether it closed with a merge (#801).
func (b Blocked) byCommand() bool { return b.Part || b.By.Elsewhere() }

// startsLater says when a ticket whose start its blockers hold starts once `/ai start` or `/ai approve
// --start` was commented, as the replies to these commands do: by itself, except byCommand (FR-9 of #744).
func (b Blocked) startsLater() string {
	if b.byCommand() {
		return fmt.Sprintf("Comment `/ai start` once %s.", b.lifted())
	}
	return fmt.Sprintf("It starts by itself once %s. ", b.merged()) +
		b.say("If the dependency is removed or %s closes without a merge, comment `/ai start`.",
			"If the dependencies are removed or one of them closes without a merge, comment `/ai start`.")
}

// blockedStep is the step of a ticket that waits for its blockers (TD-4 of #744).
func (t Ticket) blockedStep() string {
	step := fmt.Sprintf("Nothing is required until %s.", t.Blocked.lifted())
	for _, m := range t.Blocked.Mutual {
		step += fmt.Sprintf(" #%d and this ticket block each other: remove one of the two dependencies.", m)
	}
	if slices.ContainsFunc(t.Blocked.By, forge.Blocker.Unread) {
		step += " The harness follows the blocker it cannot read once the bot has read access to its repository."
	}
	switch {
	case !t.startHeld():
	case t.Blocked.byCommand():
		step += fmt.Sprintf(" `/ai start` works once %s.", t.Blocked.closed())
	default:
		step += fmt.Sprintf(" To have this ticket start by itself once %s, comment `/ai start` now, if not done yet.", t.Blocked.merged())
	}
	return step
}

// startMove is the move `/ai start` makes in the workflow: from the first state it moves a ticket out
// of, which is where the parts of a split wait.
func startMove(w workflow.Workflow) (workflow.State, workflow.Move, bool) {
	for _, st := range w.States {
		if m, ok := w.MoveFor(st, workflow.VerbStart); ok {
			return st, m, true
		}
	}
	return workflow.State{}, workflow.Move{}, false
}

func (t Ticket) split() bool {
	return t.Workflow.SplitState != "" && t.State.ID == t.Workflow.SplitState
}

// askEntry is `/ai ask`, listed on every block (FR-10).
func (t Ticket) askEntry() entry {
	where := fmt.Sprintf("the ticket stays in **%s**", t.State.Column)
	if !t.Open {
		where = "the ticket stays done"
	}
	return entry{key: "ask", cmd: "/ai ask <question>", does: "ask the assistant about this ticket.",
		then: where + ", and no agent runs: the assistant answers in a comment, and nothing changes."}
}

// accepted lists the commands the engine accepts for the open ticket in its state and with its
// labels (see the dispatch package for the rules); the ones it would decline are left out.
func (t Ticket) accepted() []entry {
	working, paused := t.has(LabelWorking), t.has(LabelPaused)
	hook := t.State.OnEnter
	out := []entry{t.askEntry()}
	if t.ListsApprove() {
		out = append(out, t.approveEntries()...)
	}
	if from, m, ok := startMove(t.Workflow); ok && t.split() {
		out = append(out, entry{key: "start-split", cmd: "/ai start",
			does: fmt.Sprintf("start every part still in **%s** that no open issue blocks: each moves to **%s**, as `/ai start` on the part would, and %s there. A blocked part waits until its blockers are closed or the dependency is removed.", from.Column, m.To.Column, t.agentPhrase(m.To)),
			then: t.staysWith(nil)})
	}
	back, canBack := t.Workflow.ReworkTarget(t.State)
	switch {
	case t.plans() && !working && !paused: // planAgain refuses a paused or working ticket
		then := t.fixOutcome(hook)
		then = strings.Replace(then, " runs.", " runs again and posts a new report.", 1)
		out = append(out, entry{key: "fix", cmd: "/ai fix <what to change>",
			does: fmt.Sprintf("the `%s` agent runs again with your feedback.", hook.Agent), then: then})
	case !t.plans() && hook != nil && canBack: // a state with no agent has no work to send back
		out = append(out, entry{key: "fix", cmd: "/ai fix <what to change>",
			does: "send the ticket back with your instructions.", then: t.goesTo(back)})
	}
	if ReviewsWork(t.Workflow, t.State) && !working && !paused {
		out = append(out, entry{key: "resolve", cmd: "/ai resolve-conflicts [guidance]",
			does: "when the pull request conflicts with its base, merge the base into its branch and have the implementer resolve the conflicts. No review round is counted.",
			then: t.staysWith(back.OnEnter)})
	}
	if hook != nil && !paused && !working {
		out = append(out, entry{key: "retry", cmd: "/ai retry", does: fmt.Sprintf("run the `%s` agent again.", hook.Agent), then: t.staysWith(hook)})
		if stop := t.ReviewStop; stop != nil {
			does := stop.Effect()
			if stop.RaiseCeiling {
				does += " " + RaiseCeilingAdvice
			}
			then := t.staysWith(hook)
			if canBack {
				then = t.goesTo(back)
			}
			out = append(out, entry{key: "rounds", cmd: stop.Command(), does: does, then: then})
		}
	}
	switch {
	case t.has(LabelQueued): // the stop waits for a runner too, behind the commands posted before it
		out = append(out, entry{key: "stop", cmd: "/ai stop",
			does: "pause the agents on this ticket (adds `ai/paused`). It takes effect once a runner is free, before the state's agent starts. To cancel a waiting command, delete its comment.",
			then: fmt.Sprintf("the ticket stays in **%s**, and its agent does not start until `/ai resume`.", t.State.Column)})
	case working || (hook != nil && !paused):
		out = append(out, entry{key: "stop", cmd: "/ai stop", does: "pause the agents on this ticket (adds `ai/paused`).",
			then: fmt.Sprintf("the ticket stays in **%s**, and no agent runs until `/ai resume`.", t.State.Column)})
	}
	if paused {
		st := t.State
		t2 := t
		t2.Labels = without(t.Labels, LabelPaused)
		out = append(out, entry{key: "resume", cmd: "/ai resume", does: "remove `ai/paused`.", then: t2.goesTo(st)})
	}
	if !working {
		out = append(out, t.moveEntries()...)
	}
	return out
}

func without(labels []string, label string) []string {
	var out []string
	for _, l := range labels {
		if l != label {
			out = append(out, l)
		}
	}
	return out
}

// moveEntries are the moves a command makes (workflow.MoveCommands).
func (t Ticket) moveEntries() []entry {
	var out []entry
	for _, m := range t.Workflow.MoveCommands(t.State) {
		e := entry{key: "move:" + m.Verb, cmd: "/ai " + m.Verb, does: fmt.Sprintf("move the ticket to **%s**.", m.To.Column), then: t.goesTo(m.To)}
		if m.Verb == workflow.VerbStart && t.startHeld() {
			e.then = fmt.Sprintf("the ticket stays in **%s**, and no agent runs: %s. %s", t.State.Column, t.Blocked.say("%s blocks it", "%s block it"), t.Blocked.startsLater())
		}
		out = append(out, e)
	}
	return out
}

// verdictSource says what a route to the approved state was routed from (EC-14).
func (t Ticket) verdictSource(a Approval) string {
	if _, gated := t.Workflow.DesignRequiredTarget(t.State); !gated {
		return ""
	}
	if a.Verdict == "" {
		return ", with no design verdict"
	}
	return fmt.Sprintf(", with the `%s` design verdict", a.Verdict)
}

// approveEntries are `/ai approve` and `/ai approve --start`, as the approval's route words them
// (TD-6 of #603). An unknown route names the approved state and the design diversion (EC-4).
func (t Ticket) approveEntries() []entry {
	next, ok := t.Workflow.ApprovedState(t.State)
	a := t.Approval
	var approve entry
	start := ok
	switch {
	case a == nil:
		if !ok {
			return nil
		}
		approve = entry{key: "approve", cmd: "/ai approve", does: "accept the ticket as written.", then: t.goesTo(next)}
		if design, gated := t.Workflow.DesignRequiredTarget(t.State); gated {
			approve.then += fmt.Sprintf(" A `required` design verdict or a `/ai design` request sends it to **%s** instead (%s).", design.Column, t.agentPhrase(design))
			if t.returnFrom(t.State) == returnUnknown {
				approve.then += fmt.Sprintf(" A ticket that `/ai ux` sent from **%s** returns there.", design.Column)
			}
		}
	case a.Route == ApproveRefused:
		return nil
	case a.Route == ApproveDesign:
		from := "with the `required` design verdict"
		if a.Requested {
			from = "on the `/ai design` request"
		}
		if a.UX {
			from = "with the `required` UX verdict"
		}
		if a.Returns && a.Verdict != "required" {
			from = fmt.Sprintf("which returns to **%s** whatever its design verdict, as `/ai ux` sent it from there", a.To.Column)
		}
		approve = entry{key: "approve", cmd: "/ai approve", does: fmt.Sprintf("accept the ticket as written, %s.", from), then: t.goesTo(a.To)}
		start = false
	case a.Route == ApproveSplit:
		parts := "parts"
		if a.Parts == 1 {
			parts = "part"
		}
		then := "the ticket closes, and no agent runs on it."
		if a.To.ID != "" {
			then = fmt.Sprintf("the ticket goes to **%s**, and no agent runs on it: it waits for its parts.", a.To.Column)
		}
		approve = entry{key: "approve", cmd: "/ai approve",
			does: fmt.Sprintf("accept the proposed split of %d %s: each is created as a ticket in **%s**.", a.Parts, parts, a.PartsIn.Column), then: then}
		next = a.PartsIn
	default:
		approve = entry{key: "approve", cmd: "/ai approve", does: fmt.Sprintf("accept the ticket as written%s.", t.verdictSource(*a)), then: t.goesTo(a.To)}
		next = a.To
	}
	out := []entry{approve}
	if !start {
		return out
	}
	m, ok := t.Workflow.MoveFor(next, workflow.VerbStart)
	if !ok {
		return out
	}
	e := entry{key: "approve-start", cmd: "/ai approve --start",
		does: fmt.Sprintf("approve the ticket and start it at once: it moves to **%s**, then to **%s**, as `/ai start` would.", next.Column, m.To.Column), then: t.goesTo(m.To)}
	if len(t.Blocked.By) > 0 {
		e.does = fmt.Sprintf("approve the ticket, whose start waits: %s.", t.Blocked.say("%s blocks it", "%s block it"))
		e.then = fmt.Sprintf("the ticket goes to **%s** and stays there, and no agent runs. %s", next.Column, t.Blocked.startsLater())
	}
	if a != nil && a.Route == ApproveSplit {
		e.does = fmt.Sprintf("approve the split and start its parts at once: each part that no open issue blocks moves to **%s**, and %s there.", m.To.Column, t.agentPhrase(m.To))
		e.then = approve.then
	} else if a == nil {
		e.does += " A split starts every part that no open issue blocks."
		if design, gated := t.Workflow.DesignRequiredTarget(t.State); gated {
			e.then += fmt.Sprintf(" A `required` design verdict sends the ticket to **%s** instead, unstarted.", design.Column)
			if t.returnFrom(t.State) == returnUnknown {
				e.then += fmt.Sprintf(" So does the return of a ticket that `/ai ux` sent from **%s**.", design.Column)
			}
		}
	}
	return append(out, e)
}

// labelRule is a step an ai/* label asks for (rules 1 to 5 of FR-2 of #603), in that order.
var labelRules = []struct {
	label, advice string
	keys          []string
}{
	{LabelWorking, "an agent is working. Wait for its report in a comment, or stop it.", []string{"stop"}},
	{LabelPaused, "agents are paused on this ticket.", []string{"resume"}},
	{LabelDeferred, "the agent waits for the usage limit to reset, and runs again by itself after it. Wait, or run it now.", []string{"retry"}},
	{LabelQueued, "an agent run waits for a free runner and starts by itself. There is nothing to do for now. If this lasts, check the `agents` runs in the **Actions** tab, and that a runner is online.", []string{"stop"}},
	{LabelFailed, "the last run failed. Read the failure comment, then run it again.", []string{"retry"}},
	{LabelNeedsInput, "the agent asked a question. Answer in a plain comment (no `/ai`), or give instructions.", []string{"fix"}},
}

// reviewStopAdvice is what ai/needs-input asks of the user on a ticket stopped at the review round
// cap, in place of an answer to a question (EC-13).
const reviewStopAdvice = "the review round cap was reached. Grant more rounds, merge the pull request, fix it by hand, or give instructions."

// expected is the step the ticket's labels and state call for: plain lines, and the keys of its
// commands, by the first rule of FR-2 of #603 that applies. Whose turn it is comes from the rule
// the label needs/you follows (standingOf): an ai/* label that waits for a person comes before the others.
// Where that takes a fact the block has not, a state with an agent follows the label itself, which the rule
// set with the facts (TD-6 of #715), and review follows the rule's whole answer (TD-1 of #810). Before the
// work starts, open blockers come before the state (TD-4 of #744).
func (t Ticket) expected(acc map[string]entry) (plain []string, keys []string, label string) {
	stand := standingOf(t.Open, t.Labels, t.Workflow, t.State)
	for _, r := range labelRules {
		if !t.has(r.label) || (stand == standAsked && !slices.Contains(personLabels, r.label)) {
			continue
		}
		advice, keys := r.advice, r.keys
		if r.label == LabelNeedsInput && t.ReviewStop != nil {
			advice, keys = reviewStopAdvice, []string{"rounds", "fix"}
		}
		line := fmt.Sprintf("`%s`: %s", r.label, advice)
		var others []string
		for _, o := range labelRules {
			if o.label != r.label && t.has(o.label) {
				others = append(others, "`"+o.label+"`")
			}
		}
		if len(others) > 0 {
			line += " Also on the ticket: " + strings.Join(others, ", ") + "."
		}
		return []string{line}, keys, r.label
	}
	switch {
	case t.waitsForBlockers():
		return []string{t.blockedStep()}, nil, ""
	case stand == standReview:
		plain, keys = t.reviewSteps()
		return plain, keys, ""
	case stand == standAgent && !t.has(LabelNeedsYou):
		return []string{nothingToDoStep}, nil, ""
	case stand == standAgent && t.plans():
		if _, ok := acc["approve"]; ok {
			return nil, []string{"approve", "fix"}, ""
		}
		if _, ok := acc["move:"+workflow.VerbDesign]; ok {
			return nil, []string{"move:" + workflow.VerbDesign, "fix"}, ""
		}
		return nil, []string{"fix", "retry"}, ""
	case stand == standSplit:
		return []string{"Wait for the parts: the ticket closes, or moves on, by itself once they are done."}, []string{"start-split"}, ""
	}
	if _, ok := t.Workflow.MoveFor(t.State, workflow.VerbStart); ok {
		return nil, []string{"move:" + workflow.VerbStart}, ""
	}
	if t.State.OnEnter != nil {
		return nil, []string{"retry"}, ""
	}
	for _, m := range t.Workflow.MoveCommands(t.State) {
		keys = append(keys, "move:"+m.Verb)
	}
	return nil, keys, ""
}

// nothingToDoStep is the step of a ticket in a state with an agent that does not wait for a person.
const nothingToDoStep = "Wait: there is nothing for you to do for now. When your turn comes, the ticket gets the label `needs/you`, and this section names your step."

// mergeStep is a step that ends with the merge of the pull request, with its outcome.
func (t Ticket) mergeStep(step string) string {
	if done, ok := t.Workflow.EventTarget(t.State, "pr_merged"); ok {
		step += fmt.Sprintf(" **Then:** the ticket goes to **%s**, and no agent runs.", done.Column)
	}
	return step
}

// listedSteps are the steps for the CI patches and the opt-in suites the block lists, which come before the
// merge (AC-30 of #603); their commands keep their own sections below (A-10).
func (t Ticket) listedSteps() []string {
	var out []string
	for _, p := range t.Patches {
		if p.Digest != "" {
			out = append(out, fmt.Sprintf("Apply the CI patch first: `/ai apply-ci %s`, or `/ai dismiss-ci %s <reason>` (see below).", p.Digest, p.Digest))
		}
	}
	for _, s := range t.Suites {
		out = append(out, fmt.Sprintf("Run the opt-in suite `%s` first: then `/ai tests-run %s`, or `/ai dismiss-tests %s <reason>` (see below).", s.Name, s.Name, s.Name))
	}
	return out
}

// migrateLine names `/ai migrate`, which is rare, once, without listing it (FR-11 of #603).
// It is the whole line when the block names no version: on a closed ticket, or with no Ticket.Newest.
const migrateLine = "`/ai migrate`, to follow another version of a workflow, is described under \"Comment commands\" in `docs/usage.md`.\n"

// Newest is the version the `/ai migrate` line of a ticket on w names: the newest one of w's name in
// the catalog, whatever version enabled (the project's workflows.enabled) sets, since `/ai migrate`
// accepts it. It is the zero Ref when the workflow is not enabled, where the engine refuses the move.
// Every builder of the block calls it, so they all write the same line (TD-1 of #670).
func Newest(cat workflow.Catalog, enabled map[string]int, w workflow.Workflow) workflow.Ref {
	if _, ok := enabled[w.Name]; !ok {
		return workflow.Ref{}
	}
	versions := cat.Versions(w.Name)
	if len(versions) == 0 {
		return workflow.Ref{}
	}
	return versions[len(versions)-1].Ref()
}

// migrate is the `/ai migrate` line of an open ticket: the command that moves it to the newest version
// of its workflow, or that it follows that version already (TD-3 of #670).
func (t Ticket) migrate() string {
	switch t.Newest {
	case workflow.Ref{}:
		return migrateLine
	case t.Workflow.Ref():
		return fmt.Sprintf("The ticket follows `%s`, the newest version of its workflow. %s", t.Newest, migrateLine)
	}
	when := ""
	if t.has(LabelWorking) { // the engine refuses the move until then
		when = ", but only once the agent is done"
	}
	return fmt.Sprintf("The newest version of the ticket's workflow is `%s`: `/ai migrate %s` moves the ticket to it%s. Moves to other versions and workflows are described under \"Comment commands\" in `docs/usage.md`.\n", t.Newest, t.Newest, when)
}

// costLine says once what a run costs (FR-12 of #603).
const costLine = "A command whose outcome runs an agent costs a run, counted against the ticket's budget.\n"

// writeCommands writes the expected step and the other commands of an open ticket (TD-4 of #603).
func writeCommands(b *strings.Builder, t Ticket) {
	acc := t.accepted()
	byKey := map[string]entry{}
	for _, e := range acc {
		byKey[e.key] = e
	}
	plain, keys, label := t.expected(byKey)
	listed := map[string]bool{}
	b.WriteString("\n**Expected next step:**\n\n")
	n := 0
	for _, p := range plain {
		b.WriteString("- " + p + "\n")
		n++
	}
	for _, k := range keys {
		e, ok := byKey[k]
		if !ok || listed[k] {
			continue
		}
		e.label = label
		b.WriteString(e.line())
		listed[k] = true
		n++
	}
	if n == 0 {
		b.WriteString("- No step is expected here: use one of the other commands, or wait.\n")
	}
	b.WriteString("\n**Other commands** (comment on the ticket):\n\n")
	for _, e := range acc {
		if !listed[e.key] {
			b.WriteString(e.line())
		}
	}
	b.WriteString("\n" + costLine + "\n" + t.migrate())
}

// writeStateLine says, in a comment's block, which state it was built for (FR-13 of #603).
func writeStateLine(b *strings.Builder, t Ticket) {
	if !t.InComment {
		return
	}
	state := fmt.Sprintf("in **%s**", t.State.Column)
	if !t.Open {
		state = "as done"
	}
	desc := "this ticket's description"
	if t.Number > 0 {
		desc = fmt.Sprintf("the description of #%d", t.Number)
	}
	fmt.Fprintf(b, "\n🕰️ This block describes the ticket %s, when this comment was written; %s holds the current one.\n", state, desc)
}
