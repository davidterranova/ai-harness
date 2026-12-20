package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// autonomyNote is a bot record of a level.
func autonomyNote(level string, cmd, on int64) string {
	return fmt.Sprintf("🎚️ level\n\n<!-- ai-harness:autonomy level=%s cmd=%d on=%d -->", level, cmd, on)
}

// TestTicketAutonomyTrustsOnlyRecordsAPersonAskedFor holds FR-5, FR-6, NFR-1 and EC-1, EC-2 of #430
// (AC-4, AC-17, AC-18): a level counts only from the bot's record of a command, on the ticket, by a
// person who may command agents, with the same level; else the repository's level is used, and the
// ignored record is logged with the command it names.
func TestTicketAutonomyTrustsOnlyRecordsAPersonAskedFor(t *testing.T) {
	type step struct {
		on     int64 // where the comment goes
		author string
		body   string // %d is the id of the previous comment
	}
	tests := map[string]struct {
		steps       []step
		body        string // the ticket's description
		want        string
		wantCommand bool
		logs        bool // a record is ignored and logged
	}{
		"no record: the repository's": {want: "standard"},
		"a command and its record (AC-4)": {steps: []step{
			{5, "dev", "/ai refine --autonomy auto"},
			{5, "ai-bot", "record auto %d 5"},
		}, want: "auto", wantCommand: true},
		"the newest valid record wins": {steps: []step{
			{5, "dev", "/ai refine --autonomy auto"},
			{5, "ai-bot", "record auto %d 5"},
			{5, "dev", "/ai start --autonomy guided"},
			{5, "ai-bot", "record guided %d 5"},
		}, want: "guided", wantCommand: true},
		"a bot comment that repeats an older record (AC-17)": {steps: []step{
			{5, "dev", "/ai refine --autonomy auto"},
			{5, "ai-bot", "record auto %d 5"},
			{5, "dev", "/ai start --autonomy guided"},
			{5, "ai-bot", "record guided %d 5"},
			{5, "ai-bot", "record auto {first} 5"}, // an agent's report copying the first record
		}, want: "guided", wantCommand: true},
		"a marker in a person's comment (AC-17)": {steps: []step{
			{5, "dev", "/ai refine --autonomy auto"},
			{5, "dev", "record auto %d 5"},
		}, want: "standard"},
		"a marker in the description (AC-17)": {body: autonomyNote("auto", 1, 5), want: "standard"},
		"a marker in an agent's report, naming no command (AC-17)": {steps: []step{
			{5, "dev", "please go"},
			{5, "ai-bot", "record auto %d 5"},
		}, want: "standard", logs: true},
		"a command by a user who may not command agents (AC-18)": {steps: []step{
			{5, "stranger", "/ai refine --autonomy auto"},
			{5, "ai-bot", "record auto %d 5"},
		}, want: "standard", logs: true},
		"a command with another level (EC-2)": {steps: []step{
			{5, "dev", "/ai refine --autonomy guided"},
			{5, "ai-bot", "record auto %d 5"},
		}, want: "standard", logs: true},
		"a command on another ticket (EC-2)": {steps: []step{
			{7, "dev", "/ai refine --autonomy auto"},
			{5, "ai-bot", "record auto %d 7"},
		}, want: "standard", logs: true},
		"a command that does not take the flag": {steps: []step{
			{5, "dev", "/ai retry --budget 5"},
			{5, "ai-bot", "record auto %d 5"},
		}, want: "standard", logs: true},
		"a record that is no level": {steps: []step{
			{5, "dev", "/ai refine --autonomy auto"},
			{5, "ai-bot", "record max %d 5"},
		}, want: "standard", logs: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := designSetup(t, &scriptRunner{}, "status/refinement")
			var logs bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
			if tc.body != "" {
				if err := mem.EditIssueBody(ctx, 5, tc.body); err != nil {
					t.Fatal(err)
				}
			}
			var prev, first int64
			for _, s := range tc.steps {
				body := strings.ReplaceAll(s.body, "{first}", fmt.Sprint(first))
				if strings.Contains(body, "%d") {
					body = fmt.Sprintf(body, prev)
				}
				var level string
				var cmd, on int64
				if n, _ := fmt.Sscanf(body, "record %s %d %d", &level, &cmd, &on); n == 3 {
					body = autonomyNote(level, cmd, on)
				}
				mem.AddComment(s.on, s.author, body)
				prev = lastCommentID(t, mem, s.on)
				if first == 0 {
					first = prev
				}
			}
			got, err := svc.TicketAutonomy(ctx, 5)
			if err != nil || got.Level != tc.want || (got.Command != 0) != tc.wantCommand {
				t.Fatalf("TicketAutonomy = %+v, %v; want %s, from a command: %t", got, err, tc.want, tc.wantCommand)
			}
			ignored := strings.Contains(logs.String(), "ignoring an involvement level")
			if ignored != tc.logs {
				t.Errorf("logged an ignored record: %t, want %t:\n%s", ignored, tc.logs, logs.String())
			}
			if tc.logs && !strings.Contains(logs.String(), "issue=5") {
				t.Errorf("the log does not name the issue:\n%s", logs.String())
			}
		})
	}
}

// TestTheRepositoryLevelIsTheDefault holds FR-6 of #430: with no record, the level is the
// repository's autonomy.
func TestTheRepositoryLevelIsTheDefault(t *testing.T) {
	_, svc := designSetup(t, &scriptRunner{}, "status/refinement")
	svc.States.Project.Autonomy = project.AutonomyAuto
	got, err := svc.TicketAutonomy(context.Background(), 5)
	if err != nil || got != (nextactions.Autonomy{Level: "auto"}) {
		t.Fatalf("TicketAutonomy = %+v, %v; want the repository's auto", got, err)
	}
}

// TestTheArchitectFollowsTheTicketsLevel holds FR-8 and EC-10 of #430 (AC-6): a ticket set to guided
// in a repository with questions: decide gets an architect without the decide rules, and a repository
// at auto gives the architect the decide rules under questions: ask.
func TestTheArchitectFollowsTheTicketsLevel(t *testing.T) {
	tests := map[string]struct {
		proj    project.Config
		command string // a command that sets the ticket's level, with its record
		decide  bool
	}{
		"guided ticket under questions: decide (AC-6)": {decideForAll, "guided", false},
		"standard under questions: decide":             {decideForAll, "", true},
		"auto repository under ask":                    {project.Config{Autonomy: project.AutonomyAuto}, "", true},
		"auto ticket under ask":                        {askAll, "auto", true},
		"guided repository":                            {project.Config{Autonomy: project.AutonomyGuided}, "", false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			runner := &scriptRunner{replies: []agent.Result{designReply("Options.", designDoc("v1", twoOptions, noDecisions, uncovered))}}
			mem, svc := designSetup(t, runner, "status/architecture")
			svc.States.Project = tc.proj
			if tc.command != "" {
				mem.AddComment(5, "dev", "/ai approve --autonomy "+tc.command)
				mem.AddComment(5, "ai-bot", autonomyNote(tc.command, lastCommentID(t, mem, 5), 5))
			}
			if ran, err := svc.RunState(context.Background(), 5); err != nil || !ran {
				t.Fatalf("architect: %t %v", ran, err)
			}
			if p := runner.agents[0].Prompt; strings.Contains(p, architectDecideRules) != tc.decide {
				t.Errorf("system prompt = %q, want the decide rules: %t", p, tc.decide)
			}
		})
	}
}

// TestAutonomyFlag holds FR-4, FR-19 and EC-3 of #430 (AC-4, AC-16, AC-19): `--autonomy` is recorded
// on `/ai refine`, `/ai approve` and `/ai start`, and refused, with nothing done, on another command
// or with a value that is not a level.
func TestAutonomyFlag(t *testing.T) {
	tests := map[string]struct {
		command string
		want    string // the ticket's level after the command
		refused bool
	}{
		"refine (AC-4)":         {"/ai refine --autonomy auto", "auto", false},
		"approve":               {"/ai approve --autonomy guided", "guided", false},
		"start, with --effort":  {"/ai start --effort high --autonomy auto", "auto", false},
		"fix (AC-16)":           {"/ai fix --autonomy auto make it faster", "standard", true},
		"retry":                 {"/ai retry --autonomy auto", "standard", true},
		"stop, takes no flags":  {"/ai stop --autonomy auto", "standard", true},
		"not a level (AC-19)":   {"/ai start --autonomy max", "standard", true},
		"no value":              {"/ai refine --autonomy", "standard", true},
		"ask, which takes some": {"/ai ask --autonomy auto why?", "standard", true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := designSetup(t, &scriptRunner{}, "status/todo")
			mem.AddComment(5, "dev", tc.command)
			if _, err := svc.HandleIssue(ctx, 5); err != nil {
				t.Fatal(err)
			}
			got, err := svc.TicketAutonomy(ctx, 5)
			if err != nil || got.Level != tc.want {
				t.Fatalf("TicketAutonomy = %+v, %v; want %s", got, err, tc.want)
			}
			cs, _ := mem.ListComments(ctx, 5)
			reply := cs[len(cs)-1].Body
			if refused := strings.Contains(reply, "nothing was done"); refused != tc.refused {
				t.Errorf("refused = %t, want %t:\n%s", refused, tc.refused, reply)
			}
			is, _ := mem.GetIssue(ctx, 5)
			if tc.refused && !is.HasLabel("status/todo") {
				t.Errorf("a refused command moved the ticket: %v", is.Labels)
			}
		})
	}
}

// TestAutonomyFlagIsRecordedOnce: the same command handled twice posts one record.
func TestAutonomyFlagIsRecordedOnce(t *testing.T) {
	ctx := context.Background()
	mem, svc := designSetup(t, &scriptRunner{}, "status/todo")
	mem.AddComment(5, "dev", "/ai refine --autonomy auto")
	cmd := Command{CommentID: lastCommentID(t, mem, 5), Author: "dev", Verb: "refine", Override: Override{Autonomy: project.AutonomyAuto}}
	for range 2 {
		if err := svc.recordAutonomy(ctx, 5, cmd); err != nil {
			t.Fatal(err)
		}
	}
	cs, _ := mem.ListComments(ctx, 5)
	if n := len(svc.autonomyRecords(cs)); n != 1 {
		t.Errorf("%d records, want 1", n)
	}
}

// TestAPartGetsItsParentsLevel holds FR-7 of #430 (AC-5): a part created from a ticket set to auto by
// a command gets a record of that command, and its level is auto; a part of a ticket at the
// repository's level gets no record, and reads the repository's level.
func TestAPartGetsItsParentsLevel(t *testing.T) {
	tests := map[string]struct {
		parentLevel string // set by a command; empty keeps the repository's
		want        string
		records     int
	}{
		"set by a command (AC-5)": {"auto", "auto", 1},
		"the repository's":        {"", "standard", 0},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := designSetup(t, &scriptRunner{}, "status/refinement")
			if tc.parentLevel != "" {
				mem.AddComment(5, "dev", "/ai approve --autonomy "+tc.parentLevel)
				mem.AddComment(5, "ai-bot", autonomyNote(tc.parentLevel, lastCommentID(t, mem, 5), 5))
			}
			parent, _ := mem.GetIssue(ctx, 5)
			w, _ := svc.States.Catalog.Get(workflow.Ref{Name: "feature", Version: 6})
			todo, _ := w.StateByID("todo")
			parts, err := svc.createParts(ctx, parent, w, todo, []subticket{{Title: "A", Body: "a"}, {Title: "B", Body: "b"}}, "")
			if err != nil || len(parts) != 2 {
				t.Fatalf("createParts = %v, %v", parts, err)
			}
			for _, p := range parts {
				got, err := svc.TicketAutonomy(ctx, p.Number)
				if err != nil || got.Level != tc.want {
					t.Errorf("level of the part #%d = %+v, %v; want %s", p.Number, got, err, tc.want)
				}
				cs, _ := mem.ListComments(ctx, p.Number)
				if n := len(svc.autonomyRecords(cs)); n != tc.records {
					t.Errorf("the part #%d has %d records, want %d", p.Number, n, tc.records)
				}
			}
		})
	}
}

// TestARecordOnAnotherIssueIsNotAParent: a record that names a command on an issue the ticket is no
// part of is ignored, even when the command is valid there.
func TestARecordOnAnotherIssueIsNotAParent(t *testing.T) {
	ctx := context.Background()
	mem, svc := designSetup(t, &scriptRunner{}, "status/refinement")
	mem.AddIssue(9, true)
	mem.AddComment(9, "dev", "/ai approve --autonomy auto")
	mem.AddComment(5, "ai-bot", autonomyNote("auto", lastCommentID(t, mem, 9), 9))
	if got, err := svc.TicketAutonomy(ctx, 5); err != nil || got.Level != "standard" {
		t.Fatalf("TicketAutonomy = %+v, %v; want standard", got, err)
	}
}
