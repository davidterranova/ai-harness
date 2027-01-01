package dispatch

import (
	"context"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// The blockers of these tests are issues of another repository (#801). #20 is also a closed issue here.
var (
	openElsewhere   = forge.Blocker{Repo: "o/other", Number: 20, Open: true}
	closedElsewhere = forge.Blocker{Repo: "o/other", Number: 20}
)

const noMergeSeen = "<!-- ai-harness:unmerged-blocker #"

func TestStartWaitsForABlockerElsewhere(t *testing.T) {
	later := "A comment here says when they are all closed: comment `/ai start` then"
	access := "give the bot read access to its repository, or remove the dependency"
	tests := map[string]struct {
		from, cmd string
		blocker   forge.Blocker
		want      []string
	}{
		"/ai start": {from: "todo", cmd: "/ai start --effort max", blocker: openElsewhere,
			want: []string{"⏳ This ticket waits for o/other#20, the open issues that block it", later, "No agent starts from this command"}},
		"/ai approve --start": {from: "refinement", cmd: "/ai approve --start", blocker: openElsewhere,
			want: []string{"⏳ Not started: this ticket waits for o/other#20", later}},
		"one that cannot be read": {from: "todo", cmd: "/ai start", blocker: forge.Blocker{Open: true},
			want: []string{"⏳ This ticket waits for a blocker that the bot's token cannot read", later, access}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mem, svc, _ := approveStartSetup(t, "feature@9", tt.from, refinedBody(refinement{Ticket: ticket("v1")}, originalRequest))
			mem.AddIssue(20, false)
			mem.SetBlockedElsewhere(5, tt.blocker)

			reply := command(t, mem, svc, tt.cmd)

			if got := statusOf(t, mem); got != "status/todo" {
				t.Errorf("ticket is in %s, want status/todo", got)
			}
			for _, w := range append(tt.want, waitingMarker(5)) {
				if !strings.Contains(reply, w) {
					t.Errorf("reply misses %q:\n%s", w, reply)
				}
			}
			if !tt.blocker.Unread() && strings.Contains(reply, access) {
				t.Errorf("reply asks for access to a blocker that can be read:\n%s", reply)
			}
			if strings.Contains(reply, "on its own") {
				t.Errorf("reply promises a start on its own:\n%s", reply)
			}
		})
	}
}

// The engine's own move is held too, and its note names the blocker.
func TestTheEngineStartWaitsForABlockerElsewhere(t *testing.T) {
	tests := map[string]struct {
		blocker forge.Blocker
		want    string
	}{
		"named":                   {openElsewhere, "it waits for o/other#20, the open issues that block it; a comment says when they are all closed"},
		"one that cannot be read": {forge.Blocker{Open: true}, "a comment says when they are all closed, which needs the bot to have read access"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newUXEnv(t, 13, project.AutonomyAuto, notNeededBody())
			e.mem.AddIssue(20, false)
			e.mem.SetBlockedElsewhere(5, tt.blocker)
			e.answered("ok")

			report := e.round(uxDesign)

			if got := statusOf(t, e.mem); got != "status/todo" {
				t.Errorf("status = %s, want status/todo", got)
			}
			wantAll(t, report, tt.want, waitingMarker(5))
		})
	}
}

// The close of a blocker elsewhere starts no job here: the reconcile says so, once, and starts nothing.
func TestTheReconcileTellsThatABlockerElsewhereClosed(t *testing.T) {
	ctx := context.Background()
	tests := map[string]struct {
		blockers []forge.Blocker
		local    bool // #20 of this repository blocks the ticket too, and closed without a merge
		back     bool // the ticket started since, and a person moved it back
		want     string
	}{
		"closed":                     {blockers: []forge.Blocker{closedElsewhere}, want: "this ticket waited for o/other#20, now closed"},
		"with a local one":           {blockers: []forge.Blocker{closedElsewhere}, local: true, want: "this ticket waited for #20, o/other#20, now closed"},
		"still open":                 {blockers: []forge.Blocker{openElsewhere}},
		"one of two open":            {blockers: []forge.Blocker{closedElsewhere, {Repo: "o/third", Number: 1, Open: true}}},
		"moved back since":           {blockers: []forge.Blocker{closedElsewhere}, back: true},
		"none elsewhere, left alone": {local: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			mem, svc, runner := moveSetup(t, "feature@6", "todo")
			mem.AddIssue(20, false)
			mem.SetBlockedElsewhere(5, openElsewhere)
			command(t, mem, svc, "/ai start")
			if tt.local {
				markBlockedBy(t, mem, 5, 20)
			}
			if tt.back {
				comments := mustComments(t, mem, 5)
				mem.SetCreated(5, len(comments)-1, mem.Events[5][0].CreatedAt)
				addLabel(t, mem, 5, "status/in-progress")
				addLabel(t, mem, 5, "status/todo")
			}
			mem.SetBlockedElsewhere(5, tt.blockers...)

			for range 2 {
				if err := svc.StartWaitingParts(ctx); err != nil {
					t.Fatal(err)
				}
			}

			want := 0
			if tt.want != "" {
				want = 1
			}
			if got := countMarked(t, mem, 5, noMergeSeen); got != want || !someComment(mem, 5, tt.want) {
				t.Errorf("%d comments on the close, want %d with %q:\n%s", got, want, tt.want, joinBodies(mustComments(t, mem, 5)))
			}
			if got := statusOf(t, mem); got != "status/todo" || len(runner.tasks) != 0 {
				t.Errorf("ticket is in %s after %d agent runs, want status/todo and none", got, len(runner.tasks))
			}
		})
	}
}

// A part recorded as waiting on its split ticket is told too.
func TestTheReconcileTellsAPartThatABlockerElsewhereClosed(t *testing.T) {
	e := newMergeEnv(t)
	e.waiting(8)
	e.mem.SetBlockedElsewhere(8, openElsewhere)
	e.mustReconcile(true)
	if n := countWith(e.mem, 8, noMergeSeen); n != 0 {
		t.Errorf("%d comments while the blocker is open", n)
	}
	e.mem.SetBlockedElsewhere(8, closedElsewhere)
	for range 2 {
		e.mustReconcile(true)
	}
	e.wantStatus(8, "status/todo")
	if n := countWith(e.mem, 8, noMergeSeen); n != 1 || !someComment(e.mem, 8, "this part waited for o/other#20, now closed") {
		t.Errorf("%d comments on the close:\n%s", n, joinBodies(mustComments(t, e.mem, 8)))
	}
}

// The close of the local issue with the number of a blocker elsewhere does not concern the ticket.
func TestTheCloseOfALocalIssueIsNotThatOfABlockerElsewhere(t *testing.T) {
	for name, now := range map[string]forge.Blocker{"still open": openElsewhere, "closed too": closedElsewhere} {
		t.Run(name, func(t *testing.T) {
			mem, svc, runner := moveSetup(t, "feature@6", "todo")
			mem.AddIssue(20, true)
			mem.SetBlockedElsewhere(5, openElsewhere)
			command(t, mem, svc, "/ai start")
			svc.opened, svc.waited = nil, nil
			mem.SetBlockedElsewhere(5, now)
			closeMergedPull(t, mem, 20, "main")
			mem.SetOpen(20, false)
			before := len(mustComments(t, mem, 5))

			agentsJob(t, svc, 20)

			if got := statusOf(t, mem); got != "status/todo" || len(runner.tasks) != 0 {
				t.Errorf("ticket is in %s after %d agent runs, want status/todo and none", got, len(runner.tasks))
			}
			if got := mustComments(t, mem, 5); len(got) != before {
				t.Errorf("the close posted a comment:\n%s", joinBodies(got[before:]))
			}
		})
	}
}

// The same for a part recorded as waiting on its split ticket.
func TestTheCloseOfALocalIssueIsNotThatOfAPartsBlockerElsewhere(t *testing.T) {
	e := newMergeEnv(t)
	e.waiting(8)
	e.mem.SetBlockedElsewhere(8, closedElsewhere)
	e.mem.AddIssue(20, false)
	before := len(mustComments(t, e.mem, 8))

	agentsJob(t, e.svc, 20)

	e.wantStatus(8, "status/todo")
	if got := mustComments(t, e.mem, 8); len(got) != before {
		t.Errorf("the close posted a comment:\n%s", joinBodies(got[before:]))
	}
}
