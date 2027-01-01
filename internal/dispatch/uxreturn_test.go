package dispatch

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// `/ai ux` in Architecture and the return to it (feature@14, #838), on the published catalog.

// returnBody is a refined ticket with an interface design and, when asked, a technical design.
func returnBody(verdict, splitBy string, designed bool) string {
	return insertUX(verdictTicketBody(verdict, splitBy, designed), uxBegin+"\n## Interface design\nA button (agreed).\n"+uxEnd)
}

// returnEnv is ticket #5 in Architecture, with agents that answer by role.
func returnEnv(t *testing.T, version int, level project.Autonomy, body string) (*uxEnv, *roleRunner) {
	t.Helper()
	e := newUXEnv(t, version, level, body)
	runner := &roleRunner{replies: map[string][]agent.Result{}}
	e.svc.Runner = runner
	e.to("status/architecture")
	return e, runner
}

// to moves the ticket as the engine does.
func (e *uxEnv) to(status string) {
	e.t.Helper()
	if err := e.svc.setStatus(context.Background(), 5, status); err != nil {
		e.t.Fatal(err)
	}
}

// run runs the agent due in the ticket's state, and fails the test when none is.
func (e *uxEnv) run() {
	e.t.Helper()
	if ran, err := e.svc.RunState(context.Background(), 5); err != nil || !ran {
		e.t.Fatalf("RunState = %t, %v", ran, err)
	}
}

func (e *uxEnv) wantStatus(want string) {
	e.t.Helper()
	if got := statusOf(e.t, e.mem); got != want {
		e.t.Fatalf("status = %s, want %s:\n%s", got, want, lastComment(e.mem, 5))
	}
}

// statusAdds counts the times a status label was added to the ticket.
func (e *uxEnv) statusAdds() int {
	n := 0
	for _, ev := range e.mem.Events[5] {
		if ev.Added && strings.HasPrefix(ev.Label, "status/") {
			n++
		}
	}
	return n
}

func (e *uxEnv) block() string {
	e.t.Helper()
	e.svc.syncNext(context.Background(), 5)
	return rawBody(e.t, e.mem, 5)
}

// AC-2, AC-3, NFR-4: `/ai ux` moves the ticket and starts the designer, with the interface design and the
// command's own text in its task; the technical design stays as it is.
func TestUXFromArchitecture(t *testing.T) {
	for _, text := range []string{"/ai ux move the filter above the list", "/ai ux"} {
		t.Run(text, func(t *testing.T) {
			e, runner := returnEnv(t, 14, project.AutonomyStandard, returnBody(requiredLine, "", true))
			runner.replies["designer"] = []agent.Result{designerReply("moved")}
			before, _ := currentDesign(body(t, e.mem, 5))

			reply := command(t, e.mem, e.svc, text)

			wantAll(t, reply, "Moved from **Architecture** to **UX**", "The `designer` agent works in this state")
			wantAll(t, e.logs.String(), "ticket moved by command", "from=architecture", "to=ux", "author=dev")
			e.wantStatus("status/ux")
			e.run()
			wantAll(t, runner.tasks("designer")[0], "### Current interface design", "A button (agreed).", "**dev**: "+text)
			after := body(t, e.mem, 5)
			if got, ok := currentDesign(after); !ok || got != before {
				t.Errorf("the technical design changed:\n%s", got)
			}
			wantAll(t, after, "A button (moved).")
		})
	}
}

// AC-4, AC-5, AC-6: where `/ai ux` is offered, and where it is declined.
func TestUXFromArchitectureDeclined(t *testing.T) {
	tests := map[string]struct {
		version int
		label   string
		command string
		want    []string
		offered bool
	}{
		"AC-4: another command is refused":  {version: 14, command: "/ai back", want: []string{"`/ai ux`: move it to **UX**"}, offered: true},
		"AC-5: feature@13":                  {version: 13, command: "/ai ux", want: []string{"`/ai ux` does not move a ticket out of **Architecture**", "`/ai refine`: move it"}},
		"AC-6: an agent works on feature14": {version: 14, label: labelWorking, command: "/ai ux", want: []string{"An agent is working on this ticket", "`/ai stop`"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e, _ := returnEnv(t, tt.version, project.AutonomyStandard, returnBody(requiredLine, "", true))
			if tt.label != "" {
				addLabel(t, e.mem, 5, tt.label)
			}
			reply := command(t, e.mem, e.svc, tt.command)
			e.wantStatus("status/architecture")
			wantAll(t, reply, tt.want...)
			if got := strings.Contains(reply, "`/ai ux`: move it"); got != tt.offered {
				t.Errorf("the reply offers /ai ux: %t, want %t:\n%s", got, tt.offered, reply)
			}
			if got := strings.Contains(e.block(), "- `/ai ux`"); got != tt.offered {
				t.Errorf("the block offers /ai ux: %t, want %t", got, tt.offered)
			}
		})
	}
}

// AC-7: a paused ticket moves, and the designer starts only after `/ai resume`.
func TestUXFromArchitecturePaused(t *testing.T) {
	e, runner := returnEnv(t, 14, project.AutonomyStandard, returnBody(requiredLine, "", true))
	runner.replies["designer"] = []agent.Result{designerReply("v")}
	addLabel(t, e.mem, 5, labelPaused)
	wantAll(t, command(t, e.mem, e.svc, "/ai ux"), "The ticket is paused")
	e.wantStatus("status/ux")
	if ran, err := e.svc.RunState(context.Background(), 5); err != nil || ran {
		t.Fatalf("RunState while paused = %t, %v", ran, err)
	}
	command(t, e.mem, e.svc, "/ai resume")
	e.run()
	if n := runner.count("designer"); n != 1 {
		t.Errorf("%d designer runs, want 1", n)
	}
}

// AC-18: a second `/ai ux` moves nothing.
func TestUXTwice(t *testing.T) {
	e, _ := returnEnv(t, 14, project.AutonomyStandard, returnBody(requiredLine, "", true))
	command(t, e.mem, e.svc, "/ai ux")
	before := e.statusAdds()
	wantAll(t, command(t, e.mem, e.svc, "/ai ux"), "This ticket is already in **UX**")
	if got := e.statusAdds(); got != before {
		t.Errorf("%d status changes, want %d", got, before)
	}
}

const originReason = "`/ai ux` sent this ticket to **UX** from there"

// AC-8, AC-9, AC-10, AC-14, AC-15, AC-16, AC-20: where an approved interface goes, and that the block names
// the same destination.
func TestApproveReturnsToArchitecture(t *testing.T) {
	sent := func(e *uxEnv) { command(e.t, e.mem, e.svc, "/ai ux") }
	tests := map[string]struct {
		body    string
		path    func(e *uxEnv) // from Architecture to UX
		command string
		want    string
		reply   []string
		absent  []string
		line    string // what the block's `/ai approve` line says
	}{
		"required": {body: returnBody(requiredLine, "", true), path: sent, want: "status/architecture",
			reply: []string{"sent back to **Architecture**: the design verdict is `required`"}, absent: []string{"To skip", originReason}, line: "with the `required` design verdict. **Then:** the ticket goes to **Architecture**"},
		"not needed": {body: returnBody(notNeededLine, "", true), path: sent, want: "status/architecture",
			reply: []string{"sent back to **Architecture**", originReason}, absent: []string{"the refiner judged", "To skip"}, line: "as `/ai ux` sent it from there. **Then:** the ticket goes to **Architecture**"},
		"no verdict": {body: returnBody("", "", true), path: sent, want: "status/architecture", reply: []string{originReason}, line: "as `/ai ux` sent it from there."},
		"AC-10: the architect's split": {body: returnBody(notNeededLine, authorArchitect, true), path: sent, want: "status/architecture",
			reply: []string{originReason, "The proposed split stays in the description"}, line: "as `/ai ux` sent it from there."},
		"AC-14: no technical design": {body: returnBody(notNeededLine, "", false), path: sent, want: "status/architecture", reply: []string{originReason}, line: "as `/ai ux` sent it from there."},
		"AC-15: --start": {body: returnBody(notNeededLine, "", true), path: sent, command: "/ai approve --start", want: "status/architecture",
			reply: []string{originReason, "Not started (`--start`): the ticket goes to **Architecture** first"}, line: "as `/ai ux` sent it from there."},
		"AC-16: by Refinement": {body: returnBody(notNeededLine, "", true), want: "status/todo", absent: []string{"`/ai ux` sent"}, line: "with the `not needed` design verdict. **Then:** the ticket goes to **Todo**",
			path: func(e *uxEnv) {
				for _, c := range []string{"/ai ux", "/ai refine", "/ai ux"} {
					command(e.t, e.mem, e.svc, c)
				}
			}},
		"AC-20: no reply to the move": {body: returnBody(notNeededLine, "", true), want: "status/architecture", reply: []string{originReason}, line: "as `/ai ux` sent it from there.",
			path: func(e *uxEnv) {
				e.to("status/ux") // the job stopped here
				before := e.statusAdds()
				wantAll(e.t, command(e.t, e.mem, e.svc, "/ai ux"), "already in **UX**")
				if got := e.statusAdds(); got != before {
					e.t.Errorf("the command run again moved the ticket: %d status changes, want %d", got, before)
				}
			}},
		"a person's label, reverted": {body: returnBody(notNeededLine, "", true), want: "status/architecture", reply: []string{originReason}, line: "as `/ai ux` sent it from there.",
			path: func(e *uxEnv) {
				sent(e)
				e.mem.Actor = "dev"
				e.to("status/todo")
				e.mem.Actor = ""
				e.to("status/ux")
			}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e, runner := returnEnv(t, 14, project.AutonomyStandard, tt.body)
			runner.replies["designer"] = []agent.Result{designerReply("v")}
			runner.replies["architect"] = []agent.Result{designReply("x", designDoc("v2", noOptions, oneDecision, allCovered))}
			tt.path(e)
			e.wantStatus("status/ux")
			e.run()
			split := currentSplit(body(t, e.mem, 5))
			wantAll(t, e.block(), "- `/ai approve`: accept the ticket as written, ", tt.line)
			if tt.command == "" {
				tt.command = "/ai approve"
			}

			reply := command(t, e.mem, e.svc, tt.command)

			e.wantStatus(tt.want)
			head := nextactions.Strip(reply)
			wantAll(t, head, tt.reply...)
			wantNone(t, head, tt.absent...)
			if got := currentSplit(body(t, e.mem, 5)); !slices.Equal(got, split) {
				t.Errorf("split = %+v, want %+v", got, split)
			}
			if created := parts(t, e.mem); len(created) != 0 {
				t.Errorf("parts created: %v", created)
			}
			if tt.want != "status/architecture" {
				return
			}
			wantAll(t, e.logs.String(), "ticket moved by command", "from=ux", "to=architecture", "event=design_required")
			e.run()
			tasks := runner.tasks("architect")
			if len(tasks) != 1 {
				t.Fatalf("%d architect runs, want 1", len(tasks))
			}
			if _, designed := currentDesign(tt.body); !designed {
				wantNone(t, tasks[0], "### Current design", interfaceChanged)
			}
		})
	}
}

// AC-11, AC-12: under `auto`, the engine sends such a ticket back whatever its verdict or its split, by
// the other conditions of its move out of UX.
func TestEngineReturnsToArchitecture(t *testing.T) {
	const origin = "and `/ai ux` sent the ticket here from **Architecture**: it returns there whatever its design verdict"
	tests := map[string]struct {
		verdict string
		asks    bool
		want    string
		report  []string
		absent  []string
	}{
		"not needed": {verdict: notNeededLine, asks: true, want: "status/architecture", report: []string{"from **UX** to **Architecture**", origin}, absent: []string{"is `required`"}},
		"no verdict": {asks: true, want: "status/architecture", report: []string{"from **UX** to **Architecture**", origin}},
		"required":   {verdict: requiredLine, asks: true, want: "status/architecture", report: []string{"and the design verdict is `required`"}, absent: []string{origin}},
		"AC-12: no question in this stay": {verdict: notNeededLine, want: "status/ux",
			report: []string{uxHeld, "the round asked no question"}, absent: []string{"proposed split"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e, runner := returnEnv(t, 14, project.AutonomyAuto, returnBody(tt.verdict, authorArchitect, true))
			split := currentSplit(body(t, e.mem, 5))
			command(t, e.mem, e.svc, "/ai ux move the filter")
			if tt.asks {
				runner.replies["designer"] = []agent.Result{uxAsk.res}
				e.run()
				e.say("dev", "Tiles.")
			}
			runner.replies["designer"] = append(runner.replies["designer"], designerReply("v"))
			e.run()

			e.wantStatus(tt.want)
			report := e.lastDesigner()
			wantAll(t, report, tt.report...)
			wantNone(t, report, tt.absent...)
			if got := currentSplit(body(t, e.mem, 5)); !slices.Equal(got, split) || len(split) == 0 {
				t.Errorf("split = %+v, want %+v", got, split)
			}
			if created := parts(t, e.mem); len(created) != 0 {
				t.Errorf("parts created: %v", created)
			}
			if tt.want == "status/architecture" {
				wantAll(t, e.logs.String(), "ticket moved by the engine", "from=ux", "to=architecture", "event=auto_approved")
			}
		})
	}
}

// noEvents is a forge whose label events cannot be read.
type noEvents struct{ *forge.Memory }

func (noEvents) LabelEvents(context.Context, int64) ([]forge.LabelEvent, error) {
	return nil, errors.New("timeline unavailable")
}

// AC-17: a ticket whose origin cannot be read stays in UX, and the ticket says why.
func TestUnreadableOriginHoldsTheTicket(t *testing.T) {
	faults := map[string]struct {
		spoil func(e *uxEnv)
		cause string
	}{
		"the events cannot be read": {func(e *uxEnv) { e.svc.T = noEvents{e.mem} }, "timeline unavailable"},
		"the events lack the stay": {func(e *uxEnv) {
			e.mem.Events[5] = slices.DeleteFunc(e.mem.Events[5], func(ev forge.LabelEvent) bool { return ev.Label == "status/ux" })
		}, "do not show its current stay in UX"},
	}
	for name, tt := range faults {
		t.Run("approve, "+name, func(t *testing.T) {
			e, _ := returnEnv(t, 14, project.AutonomyStandard, returnBody(notNeededLine, "", true))
			command(t, e.mem, e.svc, "/ai ux")
			tt.spoil(e)
			reply := command(t, e.mem, e.svc, "/ai approve")
			e.wantStatus("status/ux")
			wantAll(t, reply, "Not approved", tt.cause, "comment `/ai approve` again", refusedTag)
			wantAll(t, e.logs.String(), "approval refused", "issue=5")
			wantAll(t, e.block(), "A ticket that `/ai ux` sent from **Architecture** returns there.")
		})
		t.Run("auto, "+name, func(t *testing.T) {
			e, runner := returnEnv(t, 14, project.AutonomyAuto, returnBody(notNeededLine, "", true))
			command(t, e.mem, e.svc, "/ai ux")
			runner.replies["designer"] = []agent.Result{uxAsk.res, designerReply("v")}
			e.run()
			e.say("dev", "Tiles.")
			runner.hook = func(string, int) { tt.spoil(e) } // once the round has started
			e.run()
			e.wantStatus("status/ux")
			wantAll(t, e.lastDesigner(), uxHeld, "could not tell where this stay in **UX** began", tt.cause)
		})
	}
	t.Run("feature@13 reads no origin", func(t *testing.T) {
		e, _ := returnEnv(t, 13, project.AutonomyStandard, returnBody(requiredLine, "", true))
		e.to("status/ux")
		w, state, _ := e.svc.currentState(mustIssue(t, e.mem, 5))
		e.svc.T = noEvents{e.mem}
		if _, returns, err := e.svc.returnsToDesign(context.Background(), 5, w, state); returns || err != nil {
			t.Errorf("returnsToDesign = %t, %v", returns, err)
		}
	})
}

// AC-13: each architect round of the stay that follows the return is told to revise its design, until one
// delivers.
func TestArchitectRevisesForTheInterface(t *testing.T) {
	ask := reply("NEEDS_INPUT:\nWhich port?", 0.1)
	design := designReply("Revised.", designDoc("v2", twoOptions, noDecisions, uncovered))
	returns := map[string]func(e *uxEnv, runner *roleRunner){
		"approve": func(e *uxEnv, runner *roleRunner) {
			runner.replies["designer"] = []agent.Result{designerReply("changed")}
			e.run()
			command(e.t, e.mem, e.svc, "/ai approve --autonomy standard")
		},
		"design": func(e *uxEnv, runner *roleRunner) {
			runner.replies["designer"] = []agent.Result{designerReply("changed")}
			e.run()
			command(e.t, e.mem, e.svc, "/ai design")
		},
		"the engine": func(e *uxEnv, runner *roleRunner) {
			runner.replies["designer"] = []agent.Result{uxAsk.res, designerReply("changed")}
			e.run()
			e.say("dev", "Tiles.")
			e.run()
		},
	}
	for name, back := range returns {
		t.Run(name, func(t *testing.T) {
			e, runner := returnEnv(t, 14, project.AutonomyAuto, returnBody(notNeededLine, "", true))
			command(t, e.mem, e.svc, "/ai ux")
			back(e, runner)
			e.wantStatus("status/architecture")
			// A question, then a failed run, then a design, then a round that follows it.
			runner.replies["architect"] = []agent.Result{ask, {}, {}, design, design}
			e.run()
			e.say("dev", "The new one.")
			e.run()
			for range 2 {
				command(t, e.mem, e.svc, "/ai retry")
				e.run()
			}
			tasks := runner.tasks("architect")
			last := len(tasks) - 1
			if last < 3 {
				t.Fatalf("%d architect calls, want 4 or more", len(tasks))
			}
			for i, task := range tasks[:last] {
				if i > 0 && !strings.Contains(task, "### Refined ticket") {
					continue // the same round asks again for a report
				}
				wantAll(t, task, "### Current design", "Components (v1).", "A button (changed).", interfaceChanged)
			}
			wantAll(t, tasks[last], "### Current design", "Components (v2).")
			wantNone(t, tasks[last], interfaceChanged)
		})
	}
}

// AC-13: a design that the architect delivered before `/ai ux` does not count as the revision.
func TestArchitectRevisesItsEarlierDesign(t *testing.T) {
	e, runner := returnEnv(t, 14, project.AutonomyStandard, returnBody(notNeededLine, "", false))
	runner.replies["architect"] = []agent.Result{
		designReply("First.", designDoc("v2", twoOptions, noDecisions, uncovered)),
		designReply("Revised.", designDoc("v3", twoOptions, noDecisions, uncovered)),
	}
	runner.replies["designer"] = []agent.Result{designerReply("changed")}
	e.run()
	command(t, e.mem, e.svc, "/ai ux")
	e.run()
	command(t, e.mem, e.svc, "/ai approve")
	e.wantStatus("status/architecture")
	e.run()

	tasks := runner.tasks("architect")
	if len(tasks) != 2 {
		t.Fatalf("%d architect calls, want 2", len(tasks))
	}
	wantNone(t, tasks[0], interfaceChanged)
	wantAll(t, tasks[1], "### Current design", "Components (v2).", "A button (changed).", interfaceChanged)
}

// D-1 of #838: with no interface design to approve yet, the block still names Architecture as the
// destination after the designer's round.
func TestBlockNamesTheReturnBeforeAnInterface(t *testing.T) {
	e, _ := returnEnv(t, 14, project.AutonomyAuto, verdictTicketBody(notNeededLine, "", true))
	command(t, e.mem, e.svc, "/ai ux")
	e.wantStatus("status/ux")
	wantAll(t, e.block(), "to **Architecture** (the `architect` agent runs), where `/ai ux` sent it from")
}

// A ticket that did not come back from such a stay gets no revision instruction.
func TestNoRevisionWithoutAReturn(t *testing.T) {
	for name, path := range map[string][]string{
		"never in UX":               nil,
		"to UX by Refinement":       {"/ai refine", "/ai ux", "/ai design"},
		"back, then refined since":  {"/ai ux", "/ai design", "/ai refine", "/ai design"},
		"to Refinement in between":  {"/ai ux", "/ai refine", "/ai design"},
		"to Refinement, not to UX ": {"/ai refine", "/ai design"},
	} {
		t.Run(name, func(t *testing.T) {
			e, runner := returnEnv(t, 14, project.AutonomyStandard, returnBody(notNeededLine, "", true))
			runner.replies["architect"] = []agent.Result{designReply("x", designDoc("v2", twoOptions, noDecisions, uncovered))}
			for _, c := range path {
				command(t, e.mem, e.svc, c)
			}
			e.wantStatus("status/architecture")
			e.run()
			wantNone(t, runner.tasks("architect")[0], interfaceChanged)
		})
	}
}

// TD-1: the stays of a ticket, from its label events.
func TestStaysOf(t *testing.T) {
	add := func(id int64, label, actor string) forge.LabelEvent {
		return forge.LabelEvent{ID: id, Label: "status/" + label, Added: true, Actor: actor}
	}
	tests := map[string]struct {
		events []forge.LabelEvent
		want   []string // label@id
	}{
		"no history": {},
		"a direct move": {[]forge.LabelEvent{add(1, "architecture", "ai-bot"), {ID: 2, Label: "status/architecture", Actor: "ai-bot"}, add(3, "ux", "ai-bot")},
			[]string{"status/architecture@1", "status/ux@3"}},
		"by Refinement": {[]forge.LabelEvent{add(1, "architecture", "ai-bot"), add(2, "ux", "ai-bot"), add(3, "refinement", "ai-bot"), add(4, "ux", "ai-bot")},
			[]string{"status/architecture@1", "status/ux@2", "status/refinement@3", "status/ux@4"}},
		"a person's change, reverted": {[]forge.LabelEvent{add(1, "architecture", "ai-bot"), add(2, "ux", "ai-bot"), add(3, "todo", "dev"), add(4, "ux", "ai-bot")},
			[]string{"status/architecture@1", "status/ux@2"}},
		"two adds of the same label": {[]forge.LabelEvent{add(1, "ux", "ai-bot"), add(2, "ux", "ai-bot")}, []string{"status/ux@1"}},
		"unattributed, and the bot in another case": {[]forge.LabelEvent{add(1, "architecture", ""), add(2, "ux", "AI-Bot")},
			[]string{"status/architecture@1", "status/ux@2"}},
		"unordered": {[]forge.LabelEvent{add(3, "ux", "ai-bot"), add(1, "architecture", "ai-bot")}, []string{"status/architecture@1", "status/ux@3"}},
		"other labels": {[]forge.LabelEvent{add(1, "architecture", "ai-bot"), {ID: 2, Label: "ai/working", Added: true, Actor: "ai-bot"}, add(3, "ux", "ai-bot")},
			[]string{"status/architecture@1", "status/ux@3"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, s := range staysOf(tt.events, "ai-bot") {
				got = append(got, fmt.Sprintf("%s@%d", s.label, s.since))
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("stays = %v, want %v", got, tt.want)
			}
		})
	}
}
