package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// autoCatalog is feature@10's moves out of Refinement, Architecture and Todo (with the engine's
// `auto_*` events), feature@9 without them, feature@11 with the engine's move to Architecture, and
// bug@1 and bug@2.
func autoCatalog(t *testing.T) workflow.Catalog {
	t.Helper()
	states := []workflow.State{
		{ID: "refinement", Label: "status/refinement", Column: "Refinement", OnEnter: &workflow.Hook{Agent: "refiner"}},
		{ID: "architecture", Label: "status/architecture", Column: "Architecture", OnEnter: &workflow.Hook{Agent: "architect"}},
		{ID: "todo", Label: "status/todo", Column: "Todo"},
		{ID: "in-progress", Label: "status/in-progress", Column: "In Progress", OnEnter: &workflow.Hook{Agent: "implementer"}},
		{ID: "split", Label: "status/split", Column: "Split"},
		{ID: "done", Label: "status/done", Column: "Done"},
	}
	v9 := []workflow.Transition{
		{From: "refinement", To: "todo", By: []string{"human"}},
		{From: "refinement", To: "architecture", By: []string{"human"}},
		{From: "architecture", To: "todo", By: []string{"human"}},
		{From: "architecture", To: "refinement", By: []string{"human"}},
		{From: "todo", To: "in-progress", By: []string{"human"}},
		{From: "in-progress", To: "todo", By: []string{"human"}},
		{From: "refinement", To: "split", By: []string{"event:split_approved"}},
		{From: "architecture", To: "split", By: []string{"event:split_approved"}},
		{From: "split", To: "done", By: []string{"event:parts_done"}},
		{From: "refinement", To: "architecture", By: []string{"event:design_required"}},
	}
	// feature@10 starts in a Backlog with no agent, which `/ai refine` leaves for Refinement (FR-9) and
	// `/ai design` for Architecture.
	states10 := append([]workflow.State{{ID: "backlog", Label: "status/backlog", Column: "Backlog"}}, states...)
	v10 := append(slices.Clone(v9),
		workflow.Transition{From: "backlog", To: "refinement", By: []string{"human"}},
		workflow.Transition{From: "backlog", To: "architecture", By: []string{"human"}})
	for i, tr := range v10 {
		switch {
		case tr.To == "todo" && (tr.From == "refinement" || tr.From == "architecture"):
			v10[i].By = []string{"human", workflow.EventActor(workflow.EventAutoApproved)}
		case tr.From == "todo" && tr.To == "in-progress":
			v10[i].By = []string{"human", workflow.EventActor(workflow.EventAutoStarted)}
		}
	}
	// feature@11 is feature@10 plus Refinement → Architecture by `event:auto_approved` (#552), listed
	// last, as in the real file.
	v11 := append(slices.Clone(v10), workflow.Transition{From: "refinement", To: "architecture", By: []string{workflow.EventActor(workflow.EventAutoApproved)}})
	bugStates := []workflow.State{
		{ID: "triage", Label: "status/triage", Column: "Triage"},
		{ID: "reproduce", Label: "status/reproduce", Column: "Reproduce", OnEnter: &workflow.Hook{Agent: "reproducer"}},
		{ID: "confirm", Label: "status/confirm", Column: "Confirm"},
		{ID: "in-progress", Label: "status/in-progress", Column: "Fix", OnEnter: &workflow.Hook{Agent: "implementer"}},
		{ID: "done", Label: "status/done", Column: "Done"},
	}
	bug1 := []workflow.Transition{
		{From: "triage", To: "reproduce", By: []string{"human"}},
		{From: "reproduce", To: "confirm", By: []string{"agent:reproducer", "human"}},
		{From: "confirm", To: "in-progress", By: []string{"human"}},
		{From: "in-progress", To: "done", By: []string{"human"}},
	}
	bug2 := slices.Clone(bug1)
	bug2[2].By = []string{"human", workflow.EventActor(workflow.EventAutoApproved)}
	cat, err := workflow.NewCatalog(
		workflow.Workflow{Name: "feature", Version: 9, Board: "Feature", ClosedState: "done", SplitState: "split", States: states, Transitions: v9},
		workflow.Workflow{Name: "feature", Version: 10, Board: "Feature", ClosedState: "done", SplitState: "split", States: states10, Transitions: v10},
		workflow.Workflow{Name: "feature", Version: 11, Board: "Feature", ClosedState: "done", SplitState: "split", States: states10, Transitions: v11},
		workflow.Workflow{Name: "bug", Version: 1, Board: "Bugs", ClosedState: "done", States: bugStates, Transitions: bug1},
		workflow.Workflow{Name: "bug", Version: 2, Board: "Bugs", ClosedState: "done", States: bugStates, Transitions: bug2},
	)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

// autoSetup is ticket #5 on ref, in status, with the given body, under the repository level `level`.
// The refiner, the architect and the implementer (both timeout 30m) are defined.
func autoSetup(t *testing.T, runner agent.Runner, ref, status, body string, level project.Autonomy) (*forge.Memory, *Service) {
	t.Helper()
	mem, svc := setup(t, runner)
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/refiner.yaml":     "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
		"agents/architect.yaml":   "name: architect\nprompt: p.md\ntimeout: 30m\ntools: { allow: [Read] }\ncan: { comment: true, design: true }\n",
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntimeout: 30m\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
		// `auto` gives the agents the decide rules.
		decidePrompt: "Decide.", architectDecidePrompt: "Decide.", implementerDecidePrompt: "Decide.",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.AllowedUsers = []string{"dev"}
	svc.States = &StateRunner{Catalog: autoCatalog(t), Project: project.Config{Autonomy: level}, Work: &fakeWork{},
		Checks: func(context.Context, string, string) (string, error) { return "", nil }}
	ctx := context.Background()
	for _, name := range []string{"status/refinement", "status/architecture", "status/todo", "status/in-progress", "status/split", "status/done",
		"status/backlog", "status/triage", "status/reproduce", "status/confirm", "workflow/feature@9", "workflow/feature@10", "workflow/feature@11", "workflow/bug@1", "workflow/bug@2", labelPaused} {
		if _, err := mem.EnsureLabel(ctx, forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(5, true, "workflow/"+ref, status)
	if err := mem.EditIssueBody(ctx, 5, body); err != nil {
		t.Fatal(err)
	}
	return mem, svc
}

const cleanRefinement = "SUMMARY: Settled the format.\nDESIGN: not needed — one package changes\nSIZE: small — one package\nTICKET:\n"

// AC-8, AC-13, AC-20, AC-24, AC-34, FR-15: a refiner round under each level and version.
func TestRefinementMovesOnUnderAuto(t *testing.T) {
	tests := map[string]struct {
		ref    string
		level  project.Autonomy
		report string
		record bool // the ticket's record says `--autonomy guided`
		want   string
		note   string
	}{
		"auto, clean round":        {ref: "feature@10", level: project.AutonomyAuto, report: cleanRefinement + ticket("v1"), want: "status/in-progress", note: "Moved by the engine"},
		"standard":                 {ref: "feature@10", level: project.AutonomyStandard, report: cleanRefinement + ticket("v1"), want: "status/refinement"},
		"guided":                   {ref: "feature@10", level: project.AutonomyGuided, report: cleanRefinement + ticket("v1"), want: "status/refinement"},
		"auto, record says guided": {ref: "feature@10", level: project.AutonomyAuto, record: true, report: cleanRefinement + ticket("v1"), want: "status/refinement"},
		"auto on feature@9":        {ref: "feature@9", level: project.AutonomyAuto, report: cleanRefinement + ticket("v1"), want: "status/refinement"},
		"auto, verdict required": {ref: "feature@10", level: project.AutonomyAuto, want: "status/refinement", note: "the design verdict is `required`",
			report: "SUMMARY: s\nDESIGN: required — a new port\nSIZE: large — a new port\nTICKET:\n" + ticket("v1")},
		// A missing verdict and a split are held by refineHolds (TestRefineHolds).
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{{Text: tt.report}}}
			mem, svc := autoSetup(t, runner, tt.ref, "status/refinement", originalRequest, tt.level)
			if tt.record {
				mem.AddComment(5, "dev", "/ai refine --autonomy guided")
				mem.AddComment(5, "ai-bot", autonomyRecord{level: project.AutonomyGuided, cmd: lastCommentID(t, mem, 5), on: 5}.marker())
			}
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("refiner: %t %v", ran, err)
			}
			if got := statusOf(t, mem); got != tt.want {
				t.Errorf("status = %s, want %s", got, tt.want)
			}
			report := lastComment(mem, 5)
			if tt.note != "" && !strings.Contains(report, tt.note) {
				t.Errorf("report misses %q:\n%s", tt.note, report)
			}
			if tt.note == "" && strings.Contains(report, "🤖") {
				t.Errorf("report has an engine note:\n%s", report)
			}
			moved := tt.want == "status/in-progress"
			if got := len(svc.opened) == 1 && svc.opened[0].engine; got != moved {
				t.Errorf("queued = %v, want the implementer queued %t", svc.opened, moved)
			}
			if moved {
				for _, want := range []string{"from **Refinement** to **Todo**", "from **Todo** to **In Progress**", "`/ai stop`", "--autonomy guided", "ai-harness:auto-move event=auto_approved from=refinement to=todo", "ai-harness:auto-move event=auto_started from=todo to=in-progress"} {
					if !strings.Contains(report, want) {
						t.Errorf("report misses %q:\n%s", want, report)
					}
				}
			}
		})
	}
}

// refineHolds covers each condition of FR-10 (EC-8, EC-9, EC-19).
func TestRefineHolds(t *testing.T) {
	notNeeded := &designVerdict{Value: "not needed"}
	clean := writtenRefinement{Refinement: refinement{Verdict: notNeeded}}
	done := func(fs ...*challengeFinding) *challengeRound {
		return &challengeRound{Outcome: ChallengeDone, Findings: fs}
	}
	tests := map[string]struct {
		w    writtenRefinement
		cr   *challengeRound
		due  bool
		want string // a part of the one condition, "" for none
	}{
		"clean, challenge not due": {w: clean},
		"clean, challenge done":    {w: clean, cr: done(), due: true},
		"no verdict":               {w: writtenRefinement{}, want: "no design verdict"},
		"required":                 {w: writtenRefinement{Refinement: refinement{Verdict: &designVerdict{Value: "required"}}}, want: "`required`"},
		// AC-17 of #588 (FR-9): a split whose approval goes to Todo waits for a person.
		"refiner split":              {w: writtenRefinement{Refinement: refinement{Verdict: notNeeded, Subtickets: []subticket{{Title: "a"}}}}, want: "a split proposed at refinement waits for `/ai approve`"},
		"kept architect split":       {w: writtenRefinement{Refinement: refinement{Verdict: notNeeded}, KeepSplit: true}, want: "a split proposed at refinement waits for `/ai approve`"},
		"challenge failed":           {w: clean, cr: &challengeRound{Outcome: ChallengeFailed, Reason: "the run failed"}, due: true, want: "did not run to its end (the run failed)"},
		"challenge skipped (budget)": {w: clean, cr: &challengeRound{Outcome: ChallengeSkipped, Reason: "budget"}, due: true, want: "did not run to its end (budget)"},
		"challenge stopped":          {w: clean, cr: &challengeRound{Outcome: ChallengeStopped}, due: true, want: "did not run to its end"},
		"challenge failed, not due":  {w: clean, cr: &challengeRound{Outcome: ChallengeFailed}},
		"cut":                        {w: clean, cr: done(&challengeFinding{N: 1, Kind: kindCut}), due: true, want: "F-1 (`cut`) is open"},
		"escalate":                   {w: clean, cr: done(&challengeFinding{N: 2, Kind: kindEscalate}), due: true, want: "F-2 (`escalate`) is open"},
		"amend applied":              {w: clean, cr: done(&challengeFinding{N: 1, Kind: kindAmend, Status: findingApplied}), due: true},
		"amend declined":             {w: clean, cr: done(&challengeFinding{N: 3, Kind: kindAmend, Status: findingDeclined}), due: true, want: "F-3 (`amend`) was not applied"},
		"amend question":             {w: clean, cr: &challengeRound{Outcome: ChallengeDone, Question: "which?"}, due: true, want: "asked a question"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := refineHolds(tt.w, tt.cr, tt.due, false)
			if tt.want == "" {
				if len(got) != 0 {
					t.Errorf("holds = %q, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0], tt.want) {
				t.Errorf("holds = %q, want one with %q", got, tt.want)
			}
		})
	}
	// #552 (AC-8, AC-9, AC-11, FR-6): on a version with the engine's move to the design target
	// (designAuto), a `required` verdict holds nothing, nor does a split, which goes to the architect
	// with the ticket (FR-8 of #588); every other condition holds as before.
	for name, tt := range tests {
		t.Run("design move, "+name, func(t *testing.T) {
			w := tt.w
			if w.Refinement.Verdict != nil {
				w.Refinement.Verdict = &designVerdict{Value: "required"}
			}
			got := refineHolds(w, tt.cr, tt.due, true)
			want := tt.want
			if want == "`required`" || strings.Contains(want, "split") {
				want = ""
			}
			if want == "" {
				if len(got) != 0 {
					t.Errorf("holds = %q, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0], want) {
				t.Errorf("holds = %q, want one with %q", got, want)
			}
		})
	}
}

// designOf is a design with the given risks section, coverage line and options.
func designOf(risks, coverage, options, decisions string) string {
	return fmt.Sprintf("## Technical design\n\n### Options under discussion\n%s\n\n### Agreed decisions\n%s\n\n### Architecture\nOne package.\n\n### Data and migration\nNone.\n\n### Test strategy\nUnit tests.\n\n### Coverage\n%s\n\n### Risks and open questions\n%s\n", options, decisions, coverage, risks)
}

// designHolds covers each condition of FR-11 (EC-17, AC-39, AC-40, A-3, A-4).
func TestDesignHolds(t *testing.T) {
	const covered, decided = "- **FR-1** → TD-1", "- **TD-1** Option **O-1**: one package."
	const option = "- **O-1** One package."
	tests := map[string]struct {
		rep  designReport
		body string
		want string
	}{
		"clean, one line without an item": {rep: designReport{Design: designOf("None: the change is local.", covered, option, decided)}},
		"one risk item":                   {rep: designReport{Design: designOf("- The cache may go stale.", covered, option, decided)}, want: "open risk or question: The cache may go stale."},
		"not covered":                     {rep: designReport{Design: designOf("None.", "- **FR-1** → not covered yet", option, decided)}, want: "not covered yet"},
		"option open":                     {rep: designReport{Design: designOf("None.", covered, option+"\n- **O-2** Two packages.", decided)}, want: "option is left open: **O-2**"},
		// FR-3 of #588: a split of at most 5 parts holds nothing; a larger one names its count and the limit.
		"architect split":          {rep: designReport{Design: designOf("None.", covered, option, decided), Subtickets: []subticket{{Title: "a"}}}},
		"split in the description": {rep: designReport{Design: designOf("None.", covered, option, decided)}, body: verdictTicketBody(notNeededLine, authorRefiner, false)},
		"architect split of 5":     {rep: designReport{Design: designOf("None.", covered, option, decided), Subtickets: make([]subticket, 5)}},
		"architect split of 6": {rep: designReport{Design: designOf("None.", covered, option, decided), Subtickets: make([]subticket, 6)},
			want: "the split has 6 parts, more than the limit of 5"},
		"split of 6 in the description": {rep: designReport{Design: designOf("None.", covered, option, decided)}, body: sixPartBody(),
			want: "the split has 6 parts, more than the limit of 5"},
		// #587: only an item marked exactly `(noted)` holds nothing (FR-4, FR-5, A-1, NFR-3).
		"all noted":                {rep: designReport{Design: designOf("- (noted) The cache may go stale: it is rebuilt hourly.\n- (noted) Logs grow.", covered, option, decided)}},
		"noted with sub-items":     {rep: designReport{Design: designOf("- (noted) The cache may go stale.\n  - a detail\n  - (decide) not a top-level item", covered, option, decided)}},
		"noted, then decide":       {rep: designReport{Design: designOf("- (noted) Logs grow.\n- (decide) Which token reads the registry?", covered, option, decided)}, want: "open risk or question: (decide) Which token reads the registry?"},
		"capitalised mark":         {rep: designReport{Design: designOf("- (noted) Logs grow.\n- (Noted) The cache may go stale.", covered, option, decided)}, want: "open risk or question: (Noted) The cache may go stale."},
		"bold mark":                {rep: designReport{Design: designOf("- **(noted)** The cache may go stale.", covered, option, decided)}, want: "open risk or question: **(noted)** The cache may go stale."},
		"mark after other text":    {rep: designReport{Design: designOf("- The cache may go stale (noted).", covered, option, decided)}, want: "open risk or question: The cache may go stale (noted)."},
		"mark glued to the text":   {rep: designReport{Design: designOf("- (noted)Logs grow.", covered, option, decided)}, want: "open risk or question: (noted)Logs grow."},
		"mark in another language": {rep: designReport{Design: designOf("- (noté) Les journaux grossissent.", covered, option, decided)}, want: "open risk or question: (noté)"},
		"all noted, option open":   {rep: designReport{Design: designOf("- (noted) Logs grow.", covered, option+"\n- **O-2** Two packages.", decided)}, want: "option is left open: **O-2**"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := designHolds(tt.rep, tt.body, nil)
			if tt.want == "" {
				if len(got) != 0 {
					t.Errorf("holds = %q, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0], tt.want) {
				t.Errorf("holds = %q, want one with %q", got, tt.want)
			}
		})
	}
}

// TD-1, AC-42: the time gate of an agent's start after an engine-made move.
func TestStartsInJob(t *testing.T) {
	now := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	tests := map[string]struct {
		left    time.Duration // 0: no deadline
		timeout time.Duration
		want    bool
	}{
		"more time than the timeout": {left: 40 * time.Minute, timeout: 30 * time.Minute, want: true},
		"exactly the timeout":        {left: 30 * time.Minute, timeout: 30 * time.Minute, want: true},
		"less than the timeout":      {left: 29 * time.Minute, timeout: 30 * time.Minute},
		"no deadline":                {timeout: 30 * time.Minute, want: true},
		"no timeout, a deadline":     {left: 40 * time.Minute},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := &Service{Now: func() time.Time { return now }}
			if tt.left > 0 {
				s.Deadline = now.Add(tt.left)
			}
			if _, got := s.startsInJob(agent.Agent{Timeout: tt.timeout}); got != tt.want {
				t.Errorf("starts = %t, want %t", got, tt.want)
			}
		})
	}
}

// AC-29, AC-41, AC-42, NFR-4: after an engine-made move, the agent starts in the job only with its
// timeout left; the note words where it runs by the platform.
func TestEngineMoveTimeGate(t *testing.T) {
	now := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	tests := map[string]struct {
		left      time.Duration
		labelJobs bool
		queued    bool
		want      string
	}{
		"exactly the timeout":    {left: 30 * time.Minute, queued: true, want: "it starts in this job"},
		"short, GitHub":          {left: 10 * time.Minute, want: "Comment `/ai retry` to start it"},
		"short, Gitea":           {left: 10 * time.Minute, labelJobs: true, want: "The job that this label change starts runs it"},
		"short, wording in both": {left: 10 * time.Minute, want: "did not start in this job"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			runner := &scriptRunner{replies: []agent.Result{{Text: cleanRefinement + ticket("v1")}}}
			mem, svc := autoSetup(t, runner, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			svc.Now = func() time.Time { return now }
			svc.Deadline, svc.LabelJobs = now.Add(tt.left), tt.labelJobs
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("refiner: %t %v", ran, err)
			}
			if got := statusOf(t, mem); got != "status/in-progress" {
				t.Fatalf("status = %s: the move stands whatever the time", got)
			}
			if got := len(svc.opened) == 1; got != tt.queued {
				t.Errorf("queued = %v, want queued %t", svc.opened, tt.queued)
			}
			if report := lastComment(mem, 5); !strings.Contains(report, tt.want) {
				t.Errorf("report misses %q:\n%s", tt.want, report)
			}
			if !tt.queued && !strings.Contains(logs.String(), `msg="agent not started in this job" issue=5 agent=implementer`) {
				t.Errorf("log misses the agent not started:\n%s", logs.String())
			}
			// AC-36: one entry per move, with issue, from, to and event.
			if got := strings.Count(logs.String(), `msg="ticket moved by the engine" issue=5 from=refinement to=todo event=auto_approved`); got != 1 {
				t.Errorf("move logged %d times:\n%s", got, logs.String())
			}
		})
	}
}

// EC-5, EC-16, AC-21, AC-30, AC-35, NFR-3, AC-22: autoMove holds a paused ticket, a ticket moved
// meanwhile and a move made already, and reports a failed one.
func TestAutoMoveHolds(t *testing.T) {
	ctx := context.Background()
	tests := map[string]struct {
		prepare func(t *testing.T, mem *forge.Memory, svc *Service)
		want    string
	}{
		"paused": {prepare: func(t *testing.T, mem *forge.Memory, _ *Service) {
			if err := mem.AddLabelsByHand(5, "ai-bot", labelPaused); err != nil {
				t.Fatal(err)
			}
		}, want: "paused"},
		"moved by a person": {prepare: func(t *testing.T, mem *forge.Memory, svc *Service) {
			if err := svc.setStatus(ctx, 5, "status/architecture"); err != nil {
				t.Fatal(err)
			}
		}, want: "no longer in **Refinement**"},
		"made already": {prepare: func(_ *testing.T, mem *forge.Memory, _ *Service) {
			mem.AddComment(5, "ai-bot", fmt.Sprintf(autoMoveFormat, workflow.EventAutoApproved, "refinement", "todo", 7, 1))
		}, want: "another run made this move already"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mem, svc := autoSetup(t, nil, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
			tt.prepare(t, mem, svc)
			w, from, _ := svc.currentState(mustIssue(t, mem, 5))
			if name == "moved by a person" {
				from, _ = w.StateByID("refinement")
			}
			todo, _ := w.StateByID("todo")
			res := svc.autoMove(ctx, 5, w, from, todo, workflow.EventAutoApproved, moveKey{entry: 7, round: 1})
			if res.moved || !strings.Contains(res.held, tt.want) {
				t.Errorf("result = %+v, want held by %q", res, tt.want)
			}
			if got := statusOf(t, mem); got == "status/todo" {
				t.Errorf("the ticket moved")
			}
		})
	}
}

func mustIssue(t *testing.T, mem *forge.Memory, n int64) forge.Issue {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	return is
}

// AC-35: two runs of the same round make one move and one note: the second finds the marker.
func TestEngineMoveOncePerRound(t *testing.T) {
	ctx := context.Background()
	mem, svc := autoSetup(t, nil, "feature@10", "status/refinement", originalRequest, project.AutonomyAuto)
	w, from, _ := svc.currentState(mustIssue(t, mem, 5))
	key := moveKey{entry: 3, round: 1}
	todo, _ := w.StateByID("todo")
	first := svc.advance(ctx, 5, w, from, todo, key, nil)
	mem.AddComment(5, "ai-bot", first)                                 // the first run's report
	if err := svc.setStatus(ctx, 5, "status/refinement"); err != nil { // a second run that read the old state
		t.Fatal(err)
	}
	second := svc.advance(ctx, 5, w, from, todo, key, nil)
	if strings.Contains(second, "Moved by the engine") || statusOf(t, mem) != "status/refinement" {
		t.Errorf("second run moved the ticket again:\n%s", second)
	}
}

// AC-9, AC-31, AC-32, AC-39, AC-40: an architect round moves on only with nothing left open.
func TestDesignMovesOnUnderAuto(t *testing.T) {
	const covered, decided, option = "- **FR-1** → TD-1", "- **TD-1** Option **O-1**: one package.", "- **O-1** One package."
	const noted = "- (noted) The cache may go stale: it is rebuilt hourly.\n  - a sub-item\n- (noted) Logs grow: rotated daily."
	const notedHeading = "The design records these risks as `(noted)`"
	tests := map[string]struct {
		risks   string
		options string // "" for the one option
		level   project.Autonomy
		want    string
		note    []string // "" note: no 🤖 line at all
		absent  []string
	}{
		"one line, no item": {risks: "None: the change is local.", want: "status/in-progress", note: []string{"from **Architecture** to **Todo**"}, absent: []string{notedHeading}},
		"one risk item":     {risks: "- The cache may go stale.", want: "status/architecture", note: []string{"the design lists an open risk or question: The cache may go stale."}},
		// #587
		"AC-1, AC-2: all noted": {risks: noted, want: "status/in-progress",
			note:   []string{"from **Architecture** to **Todo**, as the round ended cleanly.\n\n" + notedHeading + ", accepted without a person's decision; read them before you merge:\n\n- The cache may go stale: it is rebuilt hourly.\n- Logs grow: rotated daily.\n\n🤖 **Moved by the engine** (`autonomy: auto`, `event:auto_started`)"},
			absent: []string{"a sub-item", "- (noted)"}},
		"AC-3: noted and decide": {risks: "- (noted) Logs grow: rotated daily.\n- (decide) Which token reads the registry?", want: "status/architecture",
			note: []string{"the design lists an open risk or question: (decide) Which token reads the registry?"}, absent: []string{"open risk or question: (noted)", notedHeading}},
		"AC-4: unmarked":         {risks: "- The cache may go stale.", want: "status/architecture", note: []string{"open risk or question: The cache may go stale."}},
		"AC-4: capitalised mark": {risks: "- (Noted) The cache may go stale.", want: "status/architecture", note: []string{"open risk or question: (Noted) The cache may go stale."}},
		"AC-4: bold mark":        {risks: "- **(noted)** The cache may go stale.", want: "status/architecture", note: []string{"open risk or question: **(noted)** The cache may go stale."}},
		"AC-5: all noted, an option open": {risks: noted, options: option + "\n- **O-2** Two packages.", want: "status/architecture",
			note: []string{"because:\n\n- an option is left open: **O-2** Two packages.\n\nComment"}, absent: []string{"open risk", notedHeading}},
		"AC-6: one line, no item": {risks: "None: the change is local.", want: "status/in-progress", note: []string{"from **Architecture** to **Todo**, as the round ended cleanly.\n\n🤖"}, absent: []string{notedHeading}},
		"AC-8: standard":          {risks: noted, level: project.AutonomyStandard, want: "status/architecture"},
		"AC-8: guided":            {risks: noted, level: project.AutonomyGuided, want: "status/architecture"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			options := tt.options
			if options == "" {
				options = option
			}
			level := tt.level
			if level == "" {
				level = project.AutonomyAuto
			}
			design := designOf(tt.risks, covered, options, decided)
			runner := &scriptRunner{replies: []agent.Result{{Text: "SUMMARY: One package.\n\nDESIGN:\n" + design}}}
			mem, svc := autoSetup(t, runner, "feature@10", "status/architecture", verdictTicketBody(notNeededLine, "", false), level)
			if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
				t.Fatalf("architect: %t %v", ran, err)
			}
			if got := statusOf(t, mem); got != tt.want {
				t.Errorf("status = %s, want %s\n%s", got, tt.want, lastComment(mem, 5))
			}
			report := lastComment(mem, 5)
			if !strings.Contains(report, "agent designed this ticket") {
				t.Fatalf("last comment is not the architect's report:\n%s", report)
			}
			if len(tt.note) == 0 && strings.Contains(report, "🤖") {
				t.Errorf("report has an engine note:\n%s", report)
			}
			for _, want := range tt.note {
				if !strings.Contains(report, want) {
					t.Errorf("report misses %q:\n%s", want, report)
				}
			}
			for _, unwanted := range tt.absent {
				if strings.Contains(report, unwanted) {
					t.Errorf("report has %q:\n%s", unwanted, report)
				}
			}
		})
	}
}

// AC-7, EC-7 of #587: a move out of Architecture that is not made lists no noted risks.
func TestNotedRisksOnlyAfterAMove(t *testing.T) {
	ctx := context.Background()
	tests := map[string]struct {
		prepare func(t *testing.T, mem *forge.Memory)
		want    string
	}{
		"paused": {prepare: func(t *testing.T, mem *forge.Memory) {
			if err := mem.AddLabelsByHand(5, "ai-bot", labelPaused); err != nil {
				t.Fatal(err)
			}
		}, want: "the ticket is paused"},
		"closed": {prepare: func(_ *testing.T, mem *forge.Memory) { mem.SetOpen(5, false) }, want: "the ticket is closed"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mem, svc := autoSetup(t, nil, "feature@10", "status/architecture", verdictTicketBody(notNeededLine, "", false), project.AutonomyAuto)
			w, from, _ := svc.currentState(mustIssue(t, mem, 5))
			to, _ := w.EventTarget(from, workflow.EventAutoApproved)
			tt.prepare(t, mem)
			note := svc.advancePast(ctx, 5, w, from, to, moveKey{entry: 7, round: 1}, func() []string { return nil }, []string{"Logs grow: rotated daily."})
			if !strings.Contains(note, tt.want) || strings.Contains(note, "Logs grow") || strings.Contains(note, "Moved by the engine") {
				t.Errorf("note = %q, want held by %q and no noted risk", note, tt.want)
			}
			if got := statusOf(t, mem); got != "status/architecture" {
				t.Errorf("status = %s, want status/architecture", got)
			}
		})
	}
}

// FR-12, EC-7, EC-12, AC-23: a person's approval to Todo starts the ticket under `auto`; the
// approval's handling makes the start, so a ticket sent back to Todo is not started again.
func TestApprovalStartsUnderAuto(t *testing.T) {
	tests := map[string]struct {
		level project.Autonomy
		want  string
	}{
		"auto":     {level: project.AutonomyAuto, want: "status/in-progress"},
		"standard": {level: project.AutonomyStandard, want: "status/todo"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := autoSetup(t, nil, "feature@10", "status/refinement", verdictTicketBody(notNeededLine, "", false), tt.level)
			mem.AddComment(5, "dev", "/ai approve")
			if err := svc.approve(ctx, 5, Command{CommentID: lastCommentID(t, mem, 5), Author: "dev", Verb: "approve"}); err != nil {
				t.Fatal(err)
			}
			if got := statusOf(t, mem); got != tt.want {
				t.Fatalf("status = %s, want %s\n%s", got, tt.want, lastComment(mem, 5))
			}
			if tt.level != project.AutonomyAuto {
				return
			}
			if reply := lastComment(mem, 5); !strings.Contains(reply, "event=auto_started") {
				t.Errorf("reply misses the marker:\n%s", reply)
			}
			// `/ai back` (or a person) sends it back to Todo: nothing starts it again.
			if err := svc.setStatus(ctx, 5, "status/todo"); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.RunState(ctx, 5); err != nil {
				t.Fatal(err)
			}
			if got := statusOf(t, mem); got != "status/todo" {
				t.Errorf("status = %s after a move back to Todo", got)
			}
		})
	}
}

// FR-14, AC-26, EC-11: a person's move to Confirm never passes through the reproduction's delivery,
// and bug@1 has no engine-made move.
func TestReproductionMoveNeedsBug2(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		ref, want string
	}{{"bug@2", "status/in-progress"}, {"bug@1", "status/confirm"}} {
		t.Run(tt.ref, func(t *testing.T) {
			mem, svc := autoSetup(t, nil, tt.ref, "status/confirm", "a bug", project.AutonomyAuto)
			w, confirm, _ := svc.currentState(mustIssue(t, mem, 5))
			fix, _ := w.EventTarget(confirm, workflow.EventAutoApproved)
			note := svc.advance(ctx, 5, w, confirm, fix, moveKey{entry: 1, round: 1}, nil)
			if got := statusOf(t, mem); got != tt.want {
				t.Errorf("status = %s, want %s\n%s", got, tt.want, note)
			}
			if moved := tt.want == "status/in-progress"; moved != strings.Contains(note, "from **Confirm** to **Fix**") || moved != (len(svc.opened) == 1) {
				t.Errorf("note:\n%s\nqueued: %v", note, svc.opened)
			}
		})
	}
	// A person's move to Confirm: Confirm has no agent, so no round ends there and nothing moves it.
	mem, svc := autoSetup(t, nil, "bug@2", "status/confirm", "a bug", project.AutonomyAuto)
	if ran, err := svc.RunState(ctx, 5); err != nil || ran {
		t.Fatalf("RunState in Confirm: %t %v", ran, err)
	}
	if got := statusOf(t, mem); got != "status/confirm" {
		t.Errorf("status = %s, want status/confirm", got)
	}
}
