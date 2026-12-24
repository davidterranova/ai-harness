package dispatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// NFR-2, AC-6, AC-8, AC-29 of #603: the route the block names is where `/ai approve` takes the
// ticket, and the description's `/ai approve` line names it.
func TestApprovalRouteMatchesApprove(t *testing.T) {
	tests := []struct {
		name      string
		version   int
		verdict   string
		splitBy   string
		wantRoute nextactions.ApproveRoute
		wantLine  string
	}{
		{name: "required", version: 9, verdict: requiredLine, wantRoute: nextactions.ApproveDesign,
			wantLine: "- `/ai approve`: accept the ticket as written, with the `required` design verdict. **Then:** the ticket goes to **Architecture**, and the `architect` agent runs."},
		{name: "not needed", version: 9, verdict: notNeededLine, wantRoute: nextactions.ApproveTo,
			wantLine: "- `/ai approve`: accept the ticket as written, with the `not needed` design verdict. **Then:** the ticket goes to **Todo**, and no agent runs."},
		{name: "no verdict", version: 9, wantRoute: nextactions.ApproveTo,
			wantLine: "- `/ai approve`: accept the ticket as written, with no design verdict. **Then:** the ticket goes to **Todo**"},
		{name: "the refiner's split", version: 9, verdict: notNeededLine, splitBy: authorRefiner, wantRoute: nextactions.ApproveSplit,
			wantLine: "- `/ai approve`: accept the proposed split of 2 parts: each is created as a ticket in **Todo**. **Then:** the ticket goes to **Split**"},
		{name: "an architect's split in Refinement", version: 9, verdict: notNeededLine, splitBy: authorArchitect, wantRoute: nextactions.ApproveRefused},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, svc := verdictSetup(t, &scriptRunner{}, tt.version, verdictTicketBody(tt.verdict, tt.splitBy, false))
			is, err := mem.GetIssue(ctx, 5)
			if err != nil {
				t.Fatal(err)
			}
			route, err := svc.ApprovalRoute(ctx, is)
			if err != nil || route.Route != tt.wantRoute {
				t.Fatalf("ApprovalRoute = %+v, %v; want route %s", route, err, tt.wantRoute)
			}
			svc.syncNext(ctx, 5)
			body := mustBody(t, mem)
			if tt.wantLine != "" && !strings.Contains(body, tt.wantLine) {
				t.Errorf("description misses %q:\n%s", tt.wantLine, body)
			}
			if tt.wantLine == "" && strings.Contains(body, "- `/ai approve") {
				t.Errorf("a refused approval is listed:\n%s", body)
			}
			reply := command(t, mem, svc, "/ai approve")
			want := "status/refinement"
			if route.Route != nextactions.ApproveRefused {
				want = route.To.Label
			}
			if got := statusOf(t, mem); got != want {
				t.Errorf("status after /ai approve = %s, the route named %s; reply:\n%s", got, want, reply)
			}
		})
	}
}

func mustBody(t *testing.T, mem *forge.Memory) string {
	t.Helper()
	is, err := mem.GetIssue(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	return is.Body
}

// failingComments is a forge whose comments cannot be read.
type failingComments struct{ *forge.Memory }

func (failingComments) ListComments(context.Context, int64) ([]forge.Comment, error) {
	return nil, errors.New("comments unavailable")
}

// AC-9 of #603: when the approval cannot be routed, the block is still written with the fallback
// line, and the failure is logged.
func TestApprovalRouteFailureWritesTheFallback(t *testing.T) {
	ctx := context.Background()
	mem, svc := verdictSetup(t, &scriptRunner{}, 9, verdictTicketBody(requiredLine, "", false))
	var logs bytes.Buffer
	svc.Log = slog.New(slog.NewTextHandler(&logs, nil))
	svc.T = failingComments{mem}
	svc.syncNext(ctx, 5)
	body := mustBody(t, mem)
	if !strings.Contains(body, "- `/ai approve`: accept the ticket as written. **Then:** the ticket goes to **Todo**, and no agent runs. A `required` design verdict or a `/ai design` request sends it to **Architecture** instead") {
		t.Errorf("description:\n%s", body)
	}
	if l := logs.String(); !strings.Contains(l, "cannot route the approval") || !strings.Contains(l, "issue=5") || !strings.Contains(l, "comments unavailable") {
		t.Errorf("log:\n%s", l)
	}
}

// AC-23 of #603: an earlier comment of the engine keeps its block when a new one is posted.
func TestEarlierCommentKeepsItsBlock(t *testing.T) {
	mem, svc := verdictSetup(t, &scriptRunner{}, 9, verdictTicketBody(notNeededLine, "", false))
	command(t, mem, svc, "/ai approve")
	cs, err := mem.ListComments(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	before := cs[len(cs)-1]
	command(t, mem, svc, "/ai stop")
	cs, _ = mem.ListComments(context.Background(), 5)
	for _, c := range cs {
		if c.ID == before.ID && c.Body != before.Body {
			t.Errorf("earlier comment changed:\n%s\nwas:\n%s", c.Body, before.Body)
		}
	}
	if last := cs[len(cs)-1].Body; !strings.Contains(last, "This block describes the ticket in **Todo**") || !strings.Contains(last, "this ticket's description holds the current one") {
		t.Errorf("the new comment's block names no state:\n%s", last)
	}
}
