package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The challenger's findings handed to the architect under `auto` (#593).

// handedSetup is autoSetup with a challenger and refinement.challenge on, the ticket in Refinement.
func handedSetup(t *testing.T, runner agent.Runner, ref string, level project.Autonomy) (*forge.Memory, *Service, *bytes.Buffer) {
	t.Helper()
	mem, svc := autoSetup(t, runner, ref, "status/refinement", originalRequest, level)
	cfg, err := agent.Load(fsys(map[string]string{
		"agents/refiner.yaml":     "name: refiner\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true, refine: true }\n",
		"agents/challenger.yaml":  "name: challenger\nprompt: p.md\ntools: { allow: [Read] }\n",
		"agents/architect.yaml":   "name: architect\nprompt: p.md\ntimeout: 30m\ntools: { allow: [Read] }\ncan: { comment: true, design: true }\n",
		"agents/implementer.yaml": "name: implementer\nprompt: p.md\ntimeout: 30m\ntools: { allow: [Read, Edit] }\ncan: { open_pr: true }\n",
		decidePrompt:              "Decide.", architectDecidePrompt: "Decide.", implementerDecidePrompt: "Decide.",
	}))
	if err != nil {
		t.Fatal(err)
	}
	svc.Agents = cfg
	svc.Dir = t.TempDir()
	svc.States.Project.Refinement.Challenge = project.ChallengeOn
	for _, name := range []string{"ai/working", "ai/failed", "ai/needs-input"} {
		if _, err := mem.EnsureLabel(context.Background(), forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	return mem, svc, &logs
}

// handedComments are the ticket's comments that have the shape of a record.
func handedComments(t *testing.T, mem *forge.Memory) []forge.Comment {
	t.Helper()
	cs, err := mem.ListComments(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	var out []forge.Comment
	for _, c := range cs {
		if isHandedRecord(c.Body) {
			out = append(out, c)
		}
	}
	return out
}

// recordRefusing refuses to post a record of handed findings (EC-12).
type recordRefusing struct{ *forge.Memory }

func (f recordRefusing) Comment(ctx context.Context, number int64, body string) (forge.Comment, error) {
	if strings.Contains(body, "ai-harness:handed") {
		return forge.Comment{}, errors.New("the platform refused the comment")
	}
	return f.Memory.Comment(ctx, number, body)
}

const (
	escalate2 = "F-2 escalate\nIDs: FR-1, AC-1\nFailure: The export reads closed cards too.\nA second line of the failure.\nProposed: - **A-9** (open) Should closed cards be exported?\n\n"
	cut3      = "F-3 cut\nIDs: NFR-1\nFailure: The 2 s bound is not measured anywhere.\nProposed: Drop NFR-1.\n\n"
	cut4      = "F-4 cut\nPart: Import\nIDs: NFR-1\nFailure: The 2 s bound is not measured anywhere.\nProposed: Drop NFR-1.\n\n"
	amend1    = "F-1 amend\nIDs: EC-1\nFailure: An empty board is not covered.\nProposed: - **EC-2** An empty board → the header only.\n\n"
)

// AC-1, AC-2, AC-6, AC-7, AC-8, AC-9, AC-18, AC-19, AC-23: the move out of a challenged refinement
// round under each verdict, version and level, and when the record cannot be written.
func TestHandedFindingsMove(t *testing.T) {
	splitRefinement := requiredRefinement + ticket("v1") + "\n\nSUBTICKET: Export\n" + ticket("p1") + "\n\nAfter: none\n\nSUBTICKET: Import\n" + ticket("p2") + "\n\nAfter: Export"
	declined := "SUMMARY: s\nDESIGN: required — a new port\nSIZE: large — a new port\nFINDINGS:\nF-1 declined: the author did not ask for it\n\nTICKET:\n" + ticket("v2")
	tests := map[string]struct {
		ref        string
		level      project.Autonomy
		refiner    []string
		challenger string
		refuse     bool
		want       string
		note       []string
		absent     []string
		records    int
		log        string
		check      func(t *testing.T, mem *forge.Memory)
	}{
		"AC-1 AC-2 AC-18: an escalate only": {ref: "feature@11", level: project.AutonomyAuto, refiner: []string{requiredRefinement + ticket("v1")}, challenger: escalate2,
			want: "status/architecture", records: 1,
			note: []string{designMoveLine, "handed to the architect, which settles each one by a decision TD-n or a `(decide)` risk that cites it, or by a question",
				"- **F-2** `escalate` (FR-1, AC-1): The export reads closed cards too. …\n"},
			absent: []string{"Not moved on"},
			log:    `msg="challenger findings handed to the architect" issue=5 findings=F-2`},
		"AC-19: a cut and a refiner split": {ref: "feature@11", level: project.AutonomyAuto, refiner: []string{splitRefinement}, challenger: cut4,
			want: "status/architecture", records: 1, note: []string{"- **F-4** `cut` (NFR-1; part: Import): The 2 s bound"},
			check: func(t *testing.T, mem *forge.Memory) {
				if got := len(currentSplit(mustIssue(t, mem, 5).Body)); got != 2 {
					t.Errorf("split has %d parts, want the 2 kept", got)
				}
			}},
		"AC-6: not needed": {ref: "feature@11", level: project.AutonomyAuto, refiner: []string{cleanRefinement + ticket("v1")}, challenger: cut3,
			want: "status/refinement", note: []string{"Not moved on by the engine", "the challenger's finding F-3 (`cut`) is open"}},
		"AC-7: feature@10": {ref: "feature@10", level: project.AutonomyAuto, refiner: []string{requiredRefinement + ticket("v1")}, challenger: escalate2,
			want: "status/refinement", note: []string{"the design verdict is `required`", "the challenger's finding F-2 (`escalate`) is open"}},
		"AC-8: a declined amend": {ref: "feature@11", level: project.AutonomyAuto, refiner: []string{requiredRefinement + ticket("v1"), declined}, challenger: amend1 + escalate2,
			want: "status/refinement", note: []string{"the challenger's finding F-1 (`amend`) was not applied", "the challenger's finding F-2 (`escalate`) is open"}},
		"AC-9: standard": {ref: "feature@11", level: project.AutonomyStandard, refiner: []string{requiredRefinement + ticket("v1")}, challenger: escalate2,
			want: "status/refinement", absent: []string{"🤖"}},
		"AC-23: the record is refused": {ref: "feature@11", level: project.AutonomyAuto, refiner: []string{requiredRefinement + ticket("v1")}, challenger: escalate2, refuse: true,
			want: "status/refinement", note: []string{"the challenger's findings could not be handed to the architect (the record could not be posted: the platform refused the comment)",
				"the challenger's finding F-2 (`escalate`) is open"}, absent: []string{"ai-harness:auto-move"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var refiner []agent.Result
			for _, r := range tt.refiner {
				refiner = append(refiner, agent.Result{Text: r})
			}
			runner := &roleRunner{replies: map[string][]agent.Result{"refiner": refiner, "challenger": {{Text: tt.challenger}}}}
			mem, svc, logs := handedSetup(t, runner, tt.ref, tt.level)
			if tt.refuse {
				svc.T = recordRefusing{mem}
			}
			if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
				t.Fatalf("refiner: %t %v", ran, err)
			}
			if got := statusOf(t, mem); got != tt.want {
				t.Errorf("status = %s, want %s\n%s", got, tt.want, lastComment(mem, 5))
			}
			report := refinerReportOf(t, mem)
			for _, want := range tt.note {
				if !strings.Contains(report, want) {
					t.Errorf("report misses %q:\n%s", want, report)
				}
			}
			for _, no := range tt.absent {
				if strings.Contains(report, no) {
					t.Errorf("report has %q:\n%s", no, report)
				}
			}
			if got := len(handedComments(t, mem)); got != tt.records {
				t.Errorf("%d records, want %d", got, tt.records)
			}
			if tt.log != "" && !strings.Contains(logs.String(), tt.log) {
				t.Errorf("log misses %q:\n%s", tt.log, logs.String())
			}
			if tt.check != nil {
				tt.check(t, mem)
			}
		})
	}
}

// AC-23, EC-12: findings too long for one comment are not handed; nothing is posted.
func TestHandedFindingsTooLong(t *testing.T) {
	mem, svc, _ := handedSetup(t, nil, "feature@11", project.AutonomyAuto)
	long := []*challengeFinding{{N: 2, Kind: kindEscalate, IDs: []string{"FR-1"}, Failure: "f", Proposed: strings.Repeat("x", maxCommentBody)}}
	lines, hold := svc.handFindings(context.Background(), 5, moveKey{entry: 1, round: 1}, long, "")
	if len(lines) != 0 || !strings.Contains(hold, "could not be handed to the architect") || !strings.Contains(hold, fmt.Sprint(maxCommentBody)) {
		t.Errorf("lines %q, hold %q; want a hold for the size", lines, hold)
	}
	if got := len(handedComments(t, mem)); got != 0 {
		t.Errorf("%d records posted, want none", got)
	}
}

// architectReply is an architect's report of a design with the given risks and decisions.
func architectReply(risks, decided string) agent.Result {
	return agent.Result{Text: "SUMMARY: One package.\n\nDESIGN:\n" + designOf(risks, "- **FR-1** → TD-1", "- **O-1** One package.", decided)}
}

// AC-3, AC-10, AC-11, AC-17, NFR-4: in the same job, the architect gets the handed findings whole, and
// the move out of Architecture waits until a new decision or open risk cites each.
func TestHandedFindingsReachTheArchitect(t *testing.T) {
	const decided = "- **TD-1** (decided) Option **O-1**: one package."
	tests := map[string]struct {
		design agent.Result
		want   string
		note   string
		log    string
	}{
		"AC-10: cited only in a noted risk": {design: architectReply("- (noted) F-2 and F-4 are fine as they are.", decided), want: "status/architecture",
			note: "the challenger's finding F-2 (`escalate`), handed to the architect, is settled by no decision and no open risk of the design",
			log:  `msg="handed finding not settled by the design" issue=5 finding=F-2`},
		"F-21 does not cite F-2": {design: architectReply("None.", decided+"\n- **TD-2** (decided) F-21 and F-4: rejected, out of scope."), want: "status/architecture",
			note: "F-2 (`escalate`), handed to the architect"},
		"AC-11: settled by decided TDs": {design: architectReply("None.", decided+"\n- **TD-2** (decided) F-2 rejected: closed cards stay out.\n- **TD-3** (decided) F-4 accepted: NFR-1 leaves the scope."), want: "status/in-progress",
			note: "from **Architecture** to **Todo**"},
		"a decide risk and a TD": {design: architectReply("- (decide) F-2: should closed cards be exported?", decided+"\n- **TD-2** (decided) F-4 accepted: NFR-1 leaves the scope."), want: "status/architecture",
			note: "the design lists an open risk or question: (decide) F-2"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			long := strings.Repeat("A whole proposed text. ", 400)
			challenger := strings.Replace(escalate2, "Proposed: - **A-9**", "Proposed: "+long+"- **A-9**", 1) + strings.Replace(cut3, "F-3", "F-4", 1)
			runner := &roleRunner{replies: map[string][]agent.Result{
				"refiner": {{Text: requiredRefinement + ticket("v1")}}, "challenger": {{Text: challenger}}, "architect": {tt.design}}}
			mem, svc, logs := handedSetup(t, runner, "feature@11", project.AutonomyAuto)
			svc.queue(openedPart{ticket: 5, part: 5})
			if err := svc.RunOpened(ctx); err != nil {
				t.Fatal(err)
			}
			tasks := runner.tasks("architect")
			if len(tasks) != 1 {
				t.Fatalf("architect ran %d times, want once", len(tasks))
			}
			for _, want := range []string{"### Challenger findings to settle", "a decision TD-n of \"Agreed decisions\" that cites its `F-n`", "a question in the ❓ flow",
				"a `(decide)` item of \"Risks and open questions\"", "holds the ticket in Architecture",
				"#### F-2 (escalate)\n\nIDs: FR-1, AC-1\n\nFailure: The export reads closed cards too.\nA second line of the failure.\n\nProposed:\n\n" + long,
				"#### F-4 (cut)\n\nIDs: NFR-1\n\nFailure: The 2 s bound is not measured anywhere.\n\nProposed:\n\nDrop NFR-1."} {
				if !strings.Contains(tasks[0], want) {
					t.Errorf("architect task misses %q", want)
				}
			}
			if got := strings.Count(tasks[0], "#### F-2 (escalate)"); got != 1 {
				t.Errorf("F-2 listed %d times, want once", got)
			}
			if strings.Contains(tasks[0], "ai-harness:handed") {
				t.Errorf("the record reached the discussion")
			}
			if got := statusOf(t, mem); got != tt.want {
				t.Errorf("status = %s, want %s\n%s", got, tt.want, lastComment(mem, 5))
			}
			if report := commentHolding(t, mem, "agent designed this ticket"); !strings.Contains(report, tt.note) {
				t.Errorf("report misses %q:\n%s", tt.note, report)
			}
			if tt.log != "" && !strings.Contains(logs.String(), tt.log) {
				t.Errorf("log misses %q:\n%s", tt.log, logs.String())
			}
		})
	}
}

// AC-4, EC-2: a move made with too little job time left for the architect: its later run gets the
// same section.
func TestHandedFindingsLaterJob(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	runner := &roleRunner{replies: map[string][]agent.Result{"refiner": {{Text: requiredRefinement + ticket("v1")}}, "challenger": {{Text: escalate2}}}}
	mem, svc, _ := handedSetup(t, runner, "feature@11", project.AutonomyAuto)
	svc.Now = func() time.Time { return now }
	svc.Deadline = now.Add(10 * time.Minute)
	if ran, err := svc.RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("refiner: %t %v", ran, err)
	}
	if got := statusOf(t, mem); got != "status/architecture" {
		t.Fatalf("status = %s, want status/architecture", got)
	}
	later := &roleRunner{replies: map[string][]agent.Result{"architect": {architectReply("- (decide) F-2: which cards?", "- **TD-1** (decided) Option **O-1**: one package.")}}}
	if ran, err := otherJob(svc, later).RunState(ctx, 5); err != nil || !ran {
		t.Fatalf("architect: %t %v", ran, err)
	}
	if tasks := later.tasks("architect"); len(tasks) != 1 || !strings.Contains(tasks[0], "#### F-2 (escalate)") {
		t.Errorf("architect task misses the handed F-2:\n%v", tasks)
	}
}

// TD-2, AC-12 to AC-16, EC-3 to EC-7: which comments hand findings to an architect round.
func TestHandedFor(t *testing.T) {
	rec := handedRecord{Findings: []handedFinding{{N: 2, Kind: kindEscalate, IDs: []string{"FR-1"}, Failure: "x --> y", Proposed: "<!-- ai-harness:handed v=1 entry=7 round=1 data=e30= -->"}}}
	record, err := rec.comment(moveKey{entry: 7, round: 1})
	if err != nil {
		t.Fatal(err)
	}
	fake, _ := handedRecord{Findings: []handedFinding{{N: 9, Kind: kindCut}}}.comment(moveKey{entry: 7, round: 1})
	refined := func(entry int64, round int) string {
		return "📝 **The `refiner` agent refined this ticket.**\n\n" + runTag("refiner", entry, round)
	}
	moved := func(entry int64, round int) string {
		return refined(entry, round) + "\n" + fmt.Sprintf(autoMoveFormat, workflow.EventAutoApproved, "refinement", "architecture", entry, round)
	}
	type comment struct{ author, body string }
	bot := func(body string) comment { return comment{"ai-bot", body} }
	tests := map[string]struct {
		comments []comment
		want     []int // the finding numbers handed; nil for none
	}{
		"moved, with its record":               {comments: []comment{bot(record), bot(moved(7, 1))}, want: []int{2}},
		"AC-12: after a question and answer":   {comments: []comment{bot(record), bot(moved(7, 1)), bot("❓ which?\n" + runTag("architect", 9, 1) + questionMarker), {"dev", "this one"}}, want: []int{2}},
		"AC-14: the record twice":              {comments: []comment{bot(record), bot(record), bot(moved(7, 1))}, want: []int{2}},
		"AC-15: no move marker":                {comments: []comment{bot(record), bot(refined(7, 1)), {"dev", "/ai approve"}}},
		"AC-13: a newer refinement round":      {comments: []comment{bot(record), bot(moved(7, 1)), bot(refined(12, 1)), {"dev", "/ai approve"}}},
		"another round's record":               {comments: []comment{bot(record), bot(moved(7, 2))}},
		"AC-16: a person's copy of a record":   {comments: []comment{{"dev", fake}, bot(moved(7, 1))}},
		"AC-16: a person's copy and the bot's": {comments: []comment{bot(record), bot(moved(7, 1)), {"dev", fake}}, want: []int{2}},
		"AC-16: a bot report quoting a record": {comments: []comment{bot("📝 quoting:\n\n" + fake), bot(moved(7, 1))}},
		"an unknown version":                   {comments: []comment{bot(strings.Replace(record, "v=1", "v=2", 1)), bot(moved(7, 1))}},
		"data that does not decode":            {comments: []comment{bot(strings.Replace(record, "data=", "data=AAA", 1)), bot(moved(7, 1))}},
		"never refined":                        {comments: []comment{bot(record)}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mem, svc := autoSetup(t, nil, "feature@11", "status/architecture", originalRequest, project.AutonomyAuto)
			for _, c := range tt.comments {
				mem.AddComment(5, c.author, c.body)
			}
			cs, _ := mem.ListComments(context.Background(), 5)
			w, design, _ := svc.currentState(mustIssue(t, mem, 5))
			got := svc.handedFor(5, cs, w, design)
			if tt.want == nil {
				if got != nil {
					t.Errorf("handed %+v, want none", got.Findings)
				}
				if tk := withHanded(DesignTask("o/r", forge.Issue{Number: 5}, cs, "main", "Refined.", "", "", nil, nil), got).String(); strings.Contains(tk, "Challenger findings to settle") {
					t.Errorf("task has the section with nothing handed")
				}
				return
			}
			if got == nil {
				t.Fatalf("handed none, want %v", tt.want)
			}
			var ns []int
			for _, f := range got.Findings {
				ns = append(ns, f.N)
			}
			if fmt.Sprint(ns) != fmt.Sprint(tt.want) {
				t.Errorf("handed %v, want %v", ns, tt.want)
			}
			// NFR-2: the hostile texts come back whole.
			if f := got.Findings[0]; f.Failure != rec.Findings[0].Failure || f.Proposed != rec.Findings[0].Proposed {
				t.Errorf("finding = %+v, want the texts whole", f)
			}
		})
	}
}

// TD-1, NFR-2: no finding text breaks the record, and the record round-trips whole.
func TestHandedRecordRoundTrip(t *testing.T) {
	texts := []string{"-->", "<!-- ai-harness:handed v=1 entry=1 round=1 data= -->", "line\n\nanother", "Été — 日本語 ✓", ""}
	for _, text := range texts {
		rec := handedRecord{Findings: []handedFinding{{N: 1, Kind: kindCut, Part: "P", IDs: []string{"FR-1"}, Failure: text, Proposed: text}}, Kept: []string{"0123456789abcdef"}}
		body, err := rec.comment(moveKey{entry: 3, round: 2})
		if err != nil {
			t.Fatal(err)
		}
		key, got, ok, err := parseHanded(body)
		if err != nil || !ok || key != (moveKey{entry: 3, round: 2}) || fmt.Sprint(got) != fmt.Sprint(rec) {
			t.Errorf("%q: got %+v %+v %t %v", text, key, got, ok, err)
		}
		if _, _, ok, _ := parseHanded(body + "\nmore"); ok {
			t.Errorf("%q: a body with more text counts as a record", text)
		}
	}
}

// TD-4, AC-10, AC-11, AC-24, EC-8, EC-13: which design items settle a handed finding.
func TestHandedHolds(t *testing.T) {
	const decided = "- **TD-1** (decided) Option **O-1**: one package."
	old := "- **TD-2** (decided) F-2 rejected: an older challenge's finding."
	kept := newHandedRecord([]*challengeFinding{{N: 2, Kind: kindEscalate}}, designOf("None.", "", "", decided+"\n"+old))
	fresh := &handedRecord{Findings: []handedFinding{{N: 2, Kind: kindEscalate}}}
	tests := map[string]struct {
		rec    *handedRecord
		design string
		want   string
	}{
		"nothing handed":                            {rec: nil, design: designOf("None.", "", "", decided)},
		"AC-11: a decided TD":                       {rec: fresh, design: designOf("None.", "", "", decided+"\n- **TD-2** (decided) F-2: rejected.")},
		"a TD citing it on a nested line":           {rec: fresh, design: designOf("None.", "", "", decided+"\n- **TD-2** (decided) Closed cards.\n  - Rationale: settles F-2.")},
		"a decide risk":                             {rec: fresh, design: designOf("- (decide) F-2: which cards?", "", "", decided)},
		"an unmarked risk":                          {rec: fresh, design: designOf("- F-2 is open.", "", "", decided)},
		"AC-10: a noted risk only":                  {rec: fresh, design: designOf("- (noted) F-2 is fine.", "", "", decided), want: "F-2 (`escalate`), handed to the architect"},
		"F-21 is not F-2":                           {rec: fresh, design: designOf("None.", "", "", decided+"\n- **TD-2** (decided) F-21: rejected."), want: "F-2"},
		"cited outside the settling sections":       {rec: fresh, design: strings.Replace(designOf("None.", "", "", decided), "One package.", "One package, as F-2 asks.", 1), want: "F-2"},
		"AC-24: a TD kept from the older challenge": {rec: &kept, design: designOf("None.", "", "", decided+"\n"+old), want: "F-2"},
		"AC-24: a new TD beside the kept one":       {rec: &kept, design: designOf("None.", "", "", decided+"\n"+old+"\n- **TD-3** (decided) F-2 rejected again: closed cards stay out.")},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := handedHolds(tt.design, tt.rec)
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

// AC-5, EC-1: findings whose texts the report cut to fit reach the architect whole.
func TestHandedFindingsWholeAfterTheReportsCut(t *testing.T) {
	huge := strings.Repeat("A long proposed text. ", 1200)
	fs := []*challengeFinding{}
	for n := 1; n <= 3; n++ {
		fs = append(fs, &challengeFinding{N: n, Kind: kindEscalate, IDs: []string{"FR-1"}, Failure: huge, Proposed: huge, Status: findingDecide})
	}
	cr := &challengeRound{Outcome: ChallengeDone, Findings: fs}
	if report := fitChallengedReport(cr, strings.Repeat("r", 30000), "", "", "closing", "tag"); strings.Count(report, huge) == 3 {
		t.Fatalf("the report was not cut; the test needs longer texts")
	}
	rec := newHandedRecord(handable(cr), "")
	section := withHanded(task{}, &rec).String()
	if got := strings.Count(section, huge); got != 6 {
		t.Errorf("the section holds %d whole texts, want 6", got)
	}
}

// refinerReportOf is the refiner's report on #5.
func refinerReportOf(t *testing.T, mem *forge.Memory) string {
	t.Helper()
	return commentHolding(t, mem, "agent refined this ticket")
}

// commentHolding is the first comment on #5 that holds text.
func commentHolding(t *testing.T, mem *forge.Memory, text string) string {
	t.Helper()
	cs, _ := mem.ListComments(context.Background(), 5)
	for _, c := range cs {
		if strings.Contains(c.Body, text) {
			return c.Body
		}
	}
	t.Fatalf("no comment holds %q", text)
	return ""
}

// AC-14, EC-5: a second run of the same round reuses the round's record and posts no second one.
func TestHandFindingsOncePerRound(t *testing.T) {
	mem, svc, _ := handedSetup(t, nil, "feature@11", project.AutonomyAuto)
	fs := []*challengeFinding{{N: 2, Kind: kindEscalate, IDs: []string{"FR-1"}, Failure: "f", Proposed: "p"}}
	key := moveKey{entry: 4, round: 1}
	for i := range 2 {
		if lines, hold := svc.handFindings(context.Background(), 5, key, fs, ""); hold != "" || len(lines) != 1 {
			t.Fatalf("run %d: lines %q, hold %q", i+1, lines, hold)
		}
	}
	if got := len(handedComments(t, mem)); got != 1 {
		t.Errorf("%d records, want 1", got)
	}
}
