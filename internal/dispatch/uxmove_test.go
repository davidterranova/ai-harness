package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The engine's approval of a UX round that follows a person's answers (#664), on the published catalog.

// uxStep is one run of the designer: what it returns, and what happens on the ticket while it works.
type uxStep struct {
	res    agent.Result
	err    error
	during func()
}

// uxEnv is ticket #5 in UX, with a designer that answers each run with the next step.
type uxEnv struct {
	t     *testing.T
	mem   *forge.Memory
	svc   *Service
	steps []uxStep
	runs  int
	logs  *bytes.Buffer
}

func (e *uxEnv) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	if req.Agent.Name != "designer" || e.runs >= len(e.steps) {
		return agent.Result{}, errors.New("unexpected run of " + req.Agent.Name)
	}
	s := e.steps[e.runs]
	e.runs++
	if s.during != nil {
		s.during()
	}
	return s.res, s.err
}

func newUXEnv(t *testing.T, version int, level project.Autonomy, body string) *uxEnv {
	t.Helper()
	e := &uxEnv{t: t, logs: &bytes.Buffer{}}
	e.mem, e.svc = uxSetup(t, e, level)
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/refiner.yaml":     "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
		"agents/designer.yaml":    "name: designer\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, ux: true }\n",
		"agents/architect.yaml":   "name: architect\nprompt: p.md\ntimeout: 30m\ntools: { allow: [Read] }\ncan: { comment: true, design: true }\n",
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntimeout: 30m\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
		decidePrompt:              "decide", architectDecidePrompt: "decide", implementerDecidePrompt: "decide",
		"prompts/questions.md": "ask", "prompts/implementer-ask-first.md": "ask",
	}))
	if err != nil {
		t.Fatal(err)
	}
	e.svc.Agents = cfg
	e.svc.Log = slog.New(slog.NewTextHandler(e.logs, nil))
	ctx := context.Background()
	pin := fmt.Sprintf("workflow/feature@%d", version)
	if _, err := e.mem.EnsureLabel(ctx, forge.LabelSpec{Name: pin}); err != nil {
		t.Fatal(err)
	}
	if err := e.mem.AddIssueLabels(ctx, 5, []string{pin, "status/ux"}); err != nil {
		t.Fatal(err)
	}
	if err := e.mem.EditIssueBody(ctx, 5, body); err != nil {
		t.Fatal(err)
	}
	return e
}

// round runs the designer once and returns the ticket's last comment, without the next-actions block.
func (e *uxEnv) round(s uxStep) string {
	e.t.Helper()
	e.steps = append(e.steps, s)
	before := e.runs
	if ran, err := e.svc.RunState(context.Background(), 5); err != nil || !ran || e.runs != before+1 {
		e.t.Fatalf("RunState = %t, %v after %d designer runs, want one more than %d", ran, err, e.runs, before)
	}
	return e.lastDesigner()
}

// lastDesigner is the comment of the designer's last run, without the next-actions block.
func (e *uxEnv) lastDesigner() string {
	e.t.Helper()
	comments, err := e.mem.ListComments(context.Background(), 5)
	if err != nil {
		e.t.Fatal(err)
	}
	runs := runRecords(comments, e.svc.Bot, "designer", -1)
	if len(runs) == 0 {
		e.t.Fatal("no designer run")
	}
	return nextactions.Strip(runs[len(runs)-1].comment.Body)
}

func (e *uxEnv) say(who, text string) { e.mem.AddComment(5, who, text) }

// entry is the ticket's current stay in UX.
func (e *uxEnv) entry() int64 {
	e.t.Helper()
	events, err := e.mem.LabelEvents(context.Background(), 5)
	if err != nil {
		e.t.Fatal(err)
	}
	return entryID(events, "status/ux")
}

// answered brings the ticket to the point where the next round follows a person's answer.
func (e *uxEnv) answered(answer string) {
	e.t.Helper()
	if got := e.round(uxAsk); !strings.Contains(got, questionMarker) {
		e.t.Fatalf("no question:\n%s", got)
	}
	e.say("dev", answer)
}

func wantAll(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(text, w) {
			t.Errorf("text misses %q:\n%s", w, text)
		}
	}
}

func wantNone(t *testing.T, text string, absent ...string) {
	t.Helper()
	for _, a := range absent {
		if strings.Contains(text, a) {
			t.Errorf("text holds %q:\n%s", a, text)
		}
	}
}

var (
	uxAsk    = uxStep{res: reply("NEEDS_INPUT:\n1. **Which layout?**\n\n   - (a) Tiles.\n   - (b) A list.\n\n   Recommendation: (a).", 0.1)}
	uxDesign = uxStep{res: designerReply("v")}
)

const (
	uxHeld       = "🤖 **Not moved on by the engine**"
	uxInvitation = "or `/ai approve` to accept it"
)

// uxDesignOpen is a design whose "Open questions" section holds text.
func uxDesignOpen(text string) uxStep {
	return uxStep{res: reply(strings.TrimSuffix(designerReply("v").Text, "None.")+text, 0.1)}
}

func notNeededBody() string { return verdictTicketBody(notNeededLine, "", false) }

// AC-3, AC-7 to AC-14, AC-22: which rounds follow a person's answers. Each case ends with a clean design.
func TestUXRoundFollowsAnswers(t *testing.T) {
	fail := uxStep{err: errors.New("the CLI crashed")}
	tests := map[string]struct {
		play func(e *uxEnv)
		held string // the reason the report gives; "" when the engine moves the ticket
	}{
		"AC-3: answered by ok": {play: func(e *uxEnv) { e.answered("ok") }},
		"AC-7: no question":    {play: func(*uxEnv) {}, held: "the round asked no question"},
		"AC-8: a fix after a design": {play: func(e *uxEnv) {
			e.round(uxDesign)
			command(e.t, e.mem, e.svc, "/ai fix larger buttons")
		}, held: "the round follows `/ai fix`"},
		"AC-8: a fix after an open question": {play: func(e *uxEnv) {
			e.round(uxAsk)
			command(e.t, e.mem, e.svc, "/ai fix tiles, and larger")
		}, held: "the round follows `/ai fix`"},
		"EC-4: a fix after an answer": {play: func(e *uxEnv) {
			e.answered("tiles")
			command(e.t, e.mem, e.svc, "/ai fix larger buttons")
		}, held: "the round follows `/ai fix`"},
		"AC-9: a failed fix round, retried": {play: func(e *uxEnv) {
			e.answered("tiles")
			command(e.t, e.mem, e.svc, "/ai fix larger buttons")
			e.round(fail)
			command(e.t, e.mem, e.svc, "/ai retry")
		}, held: "the round follows `/ai fix`"},
		"AC-10: a fix round that asked, answered": {play: func(e *uxEnv) {
			e.round(uxDesign)
			command(e.t, e.mem, e.svc, "/ai fix larger buttons")
			e.answered("48 pixels")
		}},
		"AC-11: two answered questions": {play: func(e *uxEnv) {
			e.answered("tiles")
			e.answered("three columns")
		}},
		"AC-12: the next round failed": {play: func(e *uxEnv) {
			e.answered("tiles")
			e.round(fail)
			command(e.t, e.mem, e.svc, "/ai retry")
		}},
		"AC-12: the next round was lost": {play: func(e *uxEnv) {
			e.answered("tiles")
			e.say("ai-bot", "🔌 The runner went away.\n\n"+runTag("designer", e.entry(), 2)+"\n<!-- ai-harness:lost run=7 -->")
		}},
		"AC-12: the next round was deferred": {play: func(e *uxEnv) {
			e.answered("tiles")
			now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
			e.svc.Now = func() time.Time { return now }
			e.round(uxStep{err: &agent.UsageLimitError{Agent: "designer", ResetAt: now.Add(time.Hour)}})
			now = now.Add(2 * time.Hour)
		}},
		"AC-12: the next round was stopped": {play: func(e *uxEnv) {
			e.answered("tiles")
			e.round(uxStep{res: designerReply("dropped"), during: func() { command(e.t, e.mem, e.svc, "/ai stop") }})
			command(e.t, e.mem, e.svc, "/ai resume")
			command(e.t, e.mem, e.svc, "/ai retry") // resuming lifts the pause; the retry runs the round again
		}},
		"AC-13: an unanswered question, retried": {play: func(e *uxEnv) {
			e.round(uxAsk)
			command(e.t, e.mem, e.svc, "/ai retry")
		}, held: "the designer's last question has no answer"},
		"EC-3: only someone who may not command agents answered": {play: func(e *uxEnv) {
			e.round(uxAsk)
			e.say("stranger", "tiles")
			command(e.t, e.mem, e.svc, "/ai retry")
		}, held: "the designer's last question has no answer"},
		"AC-13: a design delivered since the answer": {play: func(e *uxEnv) {
			e.answered("tiles")
			e.round(uxDesignOpen("Which colour?"))
			command(e.t, e.mem, e.svc, "/ai retry")
		}, held: "a design was already delivered"},
		"AC-14: a question of an earlier stay": {play: func(e *uxEnv) {
			e.answered("tiles")
			command(e.t, e.mem, e.svc, "/ai refine")
			command(e.t, e.mem, e.svc, "/ai ux")
		}, held: "the round asked no question"},
	}
	for name, tt := range tests {
		for _, version := range []int{12, 13} {
			t.Run(fmt.Sprintf("feature@%d, %s", version, name), func(t *testing.T) {
				e := newUXEnv(t, version, project.AutonomyAuto, notNeededBody())
				tt.play(e)
				if got := statusOf(t, e.mem); got != "status/ux" {
					t.Fatalf("before the last round: %s", got)
				}
				report := e.round(uxDesign)
				want := "status/ux"
				switch {
				case version == 12: // AC-22
					wantAll(t, report, uxInvitation)
					wantNone(t, report, "🤖")
				case tt.held == "":
					want = "status/in-progress"
					wantAll(t, report, "🤖 **Moved by the engine**")
				default:
					wantAll(t, report, uxHeld, "stays in **UX**", tt.held, uxInvitation, "Comment `/ai approve` to move it on")
					if n := strings.Count(report, "\n- "); n != 1 {
						t.Errorf("%d reasons, want one:\n%s", n, report)
					}
				}
				if got := statusOf(t, e.mem); got != want {
					t.Errorf("status = %s, want %s:\n%s", got, want, report)
				}
				if !strings.Contains(body(t, e.mem, 5), "A button (v).") {
					t.Error("the description lacks the interface design")
				}
			})
		}
	}
}

// AC-4, AC-5, AC-6: the target follows the verdict in the description, a split goes along untouched, and
// the report of a moved round names the move and invites no approval.
func TestUXMoveTargets(t *testing.T) {
	const verdictReason = ", and the design verdict is `required`"
	tests := map[string]struct {
		verdict, split string
		want           []string
		status         string
	}{
		"not needed": {verdict: notNeededLine, status: "status/in-progress", want: []string{
			"from **UX** to **Todo**, as the round ended cleanly and follows the person's answers to the designer's questions.",
			"from **Todo** to **In Progress**", "The `implementer` agent works in this state; it starts in this job"}},
		"required": {verdict: "**Design:** Required, says dev", status: "status/architecture", want: []string{
			"from **UX** to **Architecture**, as the round ended cleanly and follows the person's answers to the designer's questions" + verdictReason,
			"The `architect` agent works in this state; it starts in this job"}},
		"required, with a split": {verdict: requiredLine, split: authorRefiner, status: "status/architecture", want: []string{"from **UX** to **Architecture**"}},
	}
	for name, tt := range tests {
		for _, folded := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, folded %t", name, folded), func(t *testing.T) {
				before := verdictTicketBody(tt.verdict, tt.split, false)
				e := newUXEnv(t, 13, project.AutonomyAuto, before)
				e.answered("Tiles, please.")
				step := uxDesign
				step.res.Text = "TLDR:\n- ✅ The button is settled.\n- 👉 Comment `/ai approve` to go on.\n\n" + step.res.Text
				if folded {
					step.res.Text = strings.Replace(step.res.Text, "SUMMARY: ", "SUMMARY: "+strings.Repeat("long ", commentThreshold/4), 1)
				}
				report := e.round(step)

				if got := statusOf(t, e.mem); got != tt.status {
					t.Errorf("status = %s, want %s", got, tt.status)
				}
				wantAll(t, report, append(tt.want, steerLine, "its UX-n decisions bind the agents that build and review", "ai-harness:auto-move event=auto_approved from=ux")...)
				wantNone(t, report, uxInvitation, "👉 Comment `/ai approve`")
				if got := strings.Contains(report, fullReportOpen); got != folded {
					t.Errorf("folded = %t, want %t", got, folded)
				}
				if folded {
					wantAll(t, report, "✅ The button is settled.")
				}
				if !deliveredUX(report, "designer") {
					t.Errorf("the report does not read as a delivered design:\n%s", report)
				}
				if got, want := currentSplit(body(t, e.mem, 5)), currentSplit(before); !slices.Equal(got, want) {
					t.Errorf("split = %+v, want %+v", got, want)
				}
				if created := parts(t, e.mem); len(created) != 0 {
					t.Errorf("parts created: %v", created)
				}
				if tt.split != "" && len(currentSplit(before)) == 0 {
					t.Error("the case has no split to keep")
				}
			})
		}
	}
}

// AC-6: the designer's own invitation, in its summary or its TLDR, is left out of the report of a round
// the engine moved, and kept in the report of a round that waits.
func TestUXMoveLeavesOutTheDesignersInvitation(t *testing.T) {
	const invite = "Comment `/ai approve` to accept the interface."
	long := strings.TrimSpace(strings.Repeat("long ", commentThreshold/4))
	tests := map[string]struct {
		tldr, summary, questions string
		want                     string
		held                     bool
	}{
		"summary, no TLDR":                  {summary: invite, questions: "None."},
		"summary and TLDR":                  {tldr: "- 👉 " + invite, summary: invite, questions: "None."},
		"TLDR only, the summary takes over": {tldr: "- 👉 " + invite, summary: long, questions: "None.", want: tldrBegin + "\n" + long + "\n" + tldrEnd},
		"summary of a held round":           {summary: invite, questions: "Which colour?", want: "designed the interface.** " + invite, held: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newUXEnv(t, 13, project.AutonomyAuto, notNeededBody())
			e.answered("Tiles, please.")
			step := uxDesignOpen(tt.questions)
			step.res.Text = strings.Replace(step.res.Text, "SUMMARY: the export button", "SUMMARY: "+tt.summary, 1)
			if tt.tldr != "" {
				step.res.Text = "TLDR:\n" + tt.tldr + "\n\n" + step.res.Text
			}
			report := e.round(step)

			status := "status/in-progress"
			if tt.held {
				status = "status/ux"
			} else {
				wantNone(t, report, "/ai approve` to accept")
			}
			if got := statusOf(t, e.mem); got != status {
				t.Errorf("status = %s, want %s", got, status)
			}
			wantAll(t, report, tt.want)
			if !deliveredUX(report, "designer") {
				t.Errorf("the report does not read as a delivered design:\n%s", report)
			}
		})
	}
}

// AC-15, AC-26, AC-28: each condition that holds a round which follows answers, and comments that do not.
func TestUXHolds(t *testing.T) {
	const noDepends, unread = "a `Depends on` line is wrong", "the designer did not read it"
	noVerdict := verdictTicketBody("", "", false)
	split := verdictTicketBody(notNeededLine, authorRefiner, false)
	badDepends := strings.Replace(notNeededBody(), "## Context\n", "## Context\nDepends on #5: itself.\n\n", 1)
	badDependsRequired := strings.Replace(badDepends, notNeededLine, requiredLine, 1)
	type comment struct{ who, text string }
	tests := map[string]struct {
		body   string
		step   uxStep
		during []comment
		want   []string // the reasons, nil when the engine moves the ticket
	}{
		"an open question":                         {step: uxDesignOpen("Which colour?"), want: []string{"\"Open questions\" section is not `None`"}},
		"a question under a heading":               {step: uxDesignOpen("#### Colours\nWhich one?"), want: []string{"\"Open questions\" section is not `None`"}},
		"none, lower case, no period":              {step: uxDesignOpen("none")},
		"an empty section":                         {step: uxDesignOpen("")},
		"no design verdict":                        {body: noVerdict, want: []string{"the description holds no design verdict"}},
		"a split, not required":                    {body: split, want: []string{"holds a proposed split and the design verdict is not `required`"}},
		"a wrong Depends on line":                  {body: badDepends, want: []string{noDepends}},
		"a wrong Depends on line, to Architecture": {body: badDependsRequired},
		"two conditions": {body: noVerdict, step: uxDesignOpen("Which colour?"),
			want: []string{"\"Open questions\" section is not `None`", "the description holds no design verdict"}},
		"a plain comment during the round":  {during: []comment{{"dev", "And make it blue."}}, want: []string{"a comment by @dev came during the round, and " + unread}},
		"a refused fix during the round":    {during: []comment{{"dev", "/ai fix make it blue"}}, want: []string{"a comment by @dev came during the round, and " + unread}},
		"a stranger's, then dev's":          {during: []comment{{"stranger", "+1"}, {"dev", "Blue."}}, want: []string{"a comment by @dev"}},
		"another command during the round":  {during: []comment{{"dev", "/ai ask where is the list?"}}},
		"a stranger's comment (AC-28)":      {during: []comment{{"stranger", "Make it blue."}, {"stranger", "/ai fix blue"}}},
		"the engine's own comment, no hold": {during: []comment{{"ai-bot", "A note."}}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if tt.body == "" {
				tt.body = notNeededBody()
			}
			if tt.step.res.Text == "" {
				tt.step = uxDesign
			}
			e := newUXEnv(t, 13, project.AutonomyAuto, tt.body)
			e.answered("ok")
			tt.step.during = func() {
				for _, c := range tt.during {
					e.say(c.who, c.text)
				}
			}
			report := e.round(tt.step)
			if tt.want == nil {
				if got := statusOf(t, e.mem); got == "status/ux" {
					t.Errorf("the ticket did not move:\n%s", report)
				}
				return
			}
			if got := statusOf(t, e.mem); got != "status/ux" {
				t.Errorf("status = %s, want status/ux", got)
			}
			wantAll(t, report, append(tt.want, uxHeld, uxInvitation)...)
			if n := strings.Count(report, "\n- "); n != len(tt.want) {
				t.Errorf("%d reasons, want %d:\n%s", n, len(tt.want), report)
			}
			wantAll(t, e.logs.String(), "engine move not made", "issue=5", "from=ux", "event=auto_approved")
		})
	}
}

// TD-2, TD-5: what the engine cannot read holds the ticket, and the reason says so.
func TestUXHoldsWhatItCannotRead(t *testing.T) {
	e := newUXEnv(t, 13, project.AutonomyAuto, notNeededBody())
	e.answered("ok")
	report := e.round(uxStep{res: uxDesign.res, during: func() {
		e.say("stranger", "Make it blue.")
		e.mem.PermissionErr = errors.New("the platform is down")
	}})
	wantAll(t, report, uxHeld, "could not tell whether a comment came during the round (", "the platform is down")
	if got := statusOf(t, e.mem); got != "status/ux" {
		t.Errorf("status = %s", got)
	}

	question := forge.Comment{ID: 1, Author: "ai-bot", Body: runTag("designer", 3, 1) + questionMarker}
	answer := forge.Comment{ID: 2, Author: "stranger", Body: "tiles"}
	if got := e.svc.notAfterAnswers(context.Background(), []forge.Comment{question, answer}, "designer", 3); !strings.Contains(got, "could not tell whether the designer's question was answered") {
		t.Errorf("reason = %q", got)
	}
}

// uxMocks publishes every mock-up and runs a hook first, once the agent has ended and before the move.
type uxMocks struct {
	hook func()
	err  error
}

func (m uxMocks) Publish(_ context.Context, _ int64, _ int, file string, _ []byte) (string, error) {
	if m.hook != nil {
		m.hook()
	}
	return "https://mocks.example/k/" + file, m.err
}

func uxDesignWithMockup() uxStep {
	s := uxDesign
	s.res.Text += "\n\nMOCKUP: list.html\n<!DOCTYPE html>\n<p>a</p>\n"
	return s
}

// AC-16: a ticket paused, closed or moved before the round ends is not moved.
func TestUXMoveLeavesAChangedTicket(t *testing.T) {
	ctx := context.Background()
	tests := map[string]struct {
		change func(t *testing.T, e *uxEnv)
		status string
		note   string
	}{
		"paused": {status: "status/ux", note: "the ticket is paused", change: func(t *testing.T, e *uxEnv) {
			if err := e.mem.AddLabelsByHand(5, "ai-bot", labelPaused); err != nil {
				t.Fatal(err)
			}
		}},
		"closed": {status: "status/ux", note: "the ticket is closed", change: func(_ *testing.T, e *uxEnv) { e.mem.SetOpen(5, false) }},
		"moved": {status: "status/refinement", note: "no longer in **UX**", change: func(t *testing.T, e *uxEnv) {
			if err := e.svc.setStatus(ctx, 5, "status/refinement"); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newUXEnv(t, 13, project.AutonomyAuto, notNeededBody())
			e.answered("ok")
			e.svc.Mocks = uxMocks{hook: func() { tt.change(t, e) }}
			report := e.round(uxDesignWithMockup())
			if got := statusOf(t, e.mem); got != tt.status {
				t.Errorf("status = %s, want %s", got, tt.status)
			}
			wantAll(t, report, uxHeld, tt.note)
		})
	}
}

// AC-17: neither a published mock-up, whose links follow "Open questions" in the description, nor one
// that could not be published holds the ticket.
func TestUXMoveWithMockups(t *testing.T) {
	for name, tt := range map[string]struct {
		err  error
		want string
	}{
		"published":     {want: `<a href="https://mocks.example/k/list.html" target="_blank">list</a>`},
		"not published": {err: errors.New("down"), want: "⚠️ Not published (see the run log): `list.html`"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newUXEnv(t, 13, project.AutonomyAuto, notNeededBody())
			e.answered("ok")
			e.svc.Mocks = uxMocks{err: tt.err}
			report := e.round(uxDesignWithMockup())
			wantAll(t, report, tt.want, "🤖 **Moved by the engine**")
			if got := statusOf(t, e.mem); got != "status/in-progress" {
				t.Errorf("status = %s", got)
			}
		})
	}
}

// AC-18, EC-10: an open blocker leaves the approved ticket in Todo, named in the report.
func TestUXMoveWaitsForABlocker(t *testing.T) {
	e := newUXEnv(t, 13, project.AutonomyAuto, notNeededBody())
	e.mem.AddIssue(8, true)
	if err := e.mem.AddBlockedBy(context.Background(), 5, 8); err != nil {
		t.Fatal(err)
	}
	e.answered("ok")
	report := e.round(uxDesign)
	if got := statusOf(t, e.mem); got != "status/todo" {
		t.Errorf("status = %s, want status/todo", got)
	}
	wantAll(t, report, "from **UX** to **Todo**", "it waits for #8", waitingMarker(5))
}

// AC-19, EC-11: a refused status change keeps the design and the ticket in UX.
func TestUXMoveRefusedByThePlatform(t *testing.T) {
	e := newUXEnv(t, 13, project.AutonomyAuto, notNeededBody())
	e.answered("ok")
	e.svc.T = refusingForge{Memory: e.mem, label: "status/todo"}
	report := e.round(uxDesign)
	if got := statusOf(t, e.mem); got != "status/ux" {
		t.Errorf("status = %s, want status/ux", got)
	}
	if !strings.Contains(body(t, e.mem, 5), "A button (v).") {
		t.Error("the interface design was not kept")
	}
	wantAll(t, report, "The engine's move out of UX failed", "Comment `/ai approve` to make the move", uxInvitation)
	wantAll(t, e.logs.String(), "engine move failed")
	if mustIssue(t, e.mem, 5).HasLabel(labelWorking) {
		t.Error("the ticket still says that an agent works")
	}
}

// AC-20, EC-12: a job short of the architect's timeout moves the ticket and starts nothing.
func TestUXMoveInAShortJob(t *testing.T) {
	e := newUXEnv(t, 13, project.AutonomyAuto, verdictTicketBody(requiredLine, "", false))
	e.answered("ok")
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	e.svc.Now, e.svc.Deadline = func() time.Time { return now }, now.Add(20*time.Minute)
	report := e.round(uxDesign)
	if got := statusOf(t, e.mem); got != "status/architecture" {
		t.Errorf("status = %s, want status/architecture", got)
	}
	wantAll(t, report, "The `architect` agent did not start in this job")
	if len(e.svc.opened) != 0 {
		t.Errorf("queued: %v", e.svc.opened)
	}
}

// AC-21, NFR-1: a round whose move is recorded already moves nothing.
func TestUXMoveOncePerRound(t *testing.T) {
	e := newUXEnv(t, 13, project.AutonomyAuto, notNeededBody())
	e.answered("ok")
	e.say("ai-bot", fmt.Sprintf(autoMoveFormat, workflow.EventAutoApproved, "ux", "todo", e.entry(), 2))
	report := e.round(uxDesign)
	if got := statusOf(t, e.mem); got != "status/ux" {
		t.Errorf("status = %s, want status/ux:\n%s", got, report)
	}
	wantAll(t, e.logs.String(), "engine move not made", "condition=\"another run made this move already\"")
}

// AC-23, NFR-3, EC-8: below `auto`, set by the repository or by the latest command, the ticket waits and
// the report is the one of feature@12.
func TestUXRoundBelowAuto(t *testing.T) {
	report := func(t *testing.T, version int, repo, command project.Autonomy) string {
		e := newUXEnv(t, version, repo, notNeededBody())
		e.answered("ok")
		step := uxDesign
		if command != "" {
			step.during = func() {
				e.say("dev", "/ai approve --autonomy "+string(command))
				e.say("ai-bot", autonomyRecord{level: command, cmd: lastCommentID(t, e.mem, 5), on: 5}.marker())
			}
		}
		out := e.round(step)
		if got := statusOf(t, e.mem); got != "status/ux" {
			t.Errorf("status = %s, want status/ux", got)
		}
		return htmlComment.ReplaceAllString(out, "")
	}
	for name, tt := range map[string]struct{ repo, command project.Autonomy }{
		"repository guided":   {repo: project.AutonomyGuided},
		"repository standard": {repo: project.AutonomyStandard},
		"command guided":      {repo: project.AutonomyAuto, command: project.AutonomyGuided},
		"command standard":    {repo: project.AutonomyAuto, command: project.AutonomyStandard},
	} {
		t.Run(name, func(t *testing.T) {
			before, now := report(t, 12, tt.repo, tt.command), report(t, 13, tt.repo, tt.command)
			if now != before {
				t.Errorf("feature@13:\n%s\nfeature@12:\n%s", now, before)
			}
			wantAll(t, now, uxInvitation)
			wantNone(t, now, "🤖")
		})
	}
}

// TD-6: the TLDR of a moved round loses the lines that name `/ai approve`.
func TestWithoutApprove(t *testing.T) {
	for in, want := range map[string]string{
		"- ✅ Done.\n- 👉 Comment `/ai approve`.\n- ⚠️ Slow.": "- ✅ Done.\n- ⚠️ Slow.",
		"👉 `/ai approve` it.": "",
		"":                    "",
	} {
		if got := withoutApprove(in); got != want {
			t.Errorf("withoutApprove(%q) = %q, want %q", in, got, want)
		}
	}
}
