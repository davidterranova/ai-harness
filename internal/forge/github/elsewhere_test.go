package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// elsewhere is o/other#8 in the list of an issue of o/r, where #8 is another issue, with the id 800.
func elsewhere(state string) string {
	return fmt.Sprintf(`{"id":999,"number":8,"state":%q,"repository_url":"https://api.github.com/repos/o/other"}`, state)
}

// #801: the state of a blocker of another repository comes from the list, never from the local issue.
func TestABlockerOfAnotherRepository(t *testing.T) {
	tests := map[string]struct {
		state, local string
		wantErr      error
		wantWrites   []string
	}{
		"open, the local issue closed": {state: "open", local: "closed", wantErr: forge.ErrBlocked},
		"closed, the local issue open": {state: "closed", local: "open", wantWrites: []string{`PATCH /issues/5 {"state":"closed"}`}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			c, f := newFake(t, map[string]func(http.ResponseWriter, string){
				"GET /issues/5/dependencies/blocked_by": ok("[" + elsewhere(tt.state) + "]"),
				"GET /issues/8":                         ok(fmt.Sprintf(`{"id":800,"number":8,"state":%q}`, tt.local)),
				"PATCH /issues/5":                       ok(`{}`),
			})
			got, err := c.ListBlockedBy(context.Background(), 5)
			if want := (forge.Blockers{{Repo: "o/other", Number: 8, Open: tt.state == "open"}}); err != nil || !slices.Equal(got, want) {
				t.Fatalf("blockers = %+v, %v; want %+v", got, err, want)
			}
			if err := c.CloseIssue(context.Background(), 5); !errors.Is(err, tt.wantErr) {
				t.Errorf("close: %v, want %v", err, tt.wantErr)
			}
			if got := f.writes(); !slices.Equal(got, tt.wantWrites) {
				t.Errorf("writes = %q, want %q", got, tt.wantWrites)
			}
		})
	}
}

// #801: the local issue with the number of a blocker elsewhere is added all the same, by its own id.
func TestAddBlockedByBesideOneOfAnotherRepository(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /issues/5/dependencies/blocked_by":  ok("[" + elsewhere("open") + "]"),
		"GET /issues/8":                          ok(`{"id":800,"number":8,"state":"open"}`),
		"POST /issues/5/dependencies/blocked_by": reply(http.StatusCreated, `{}`),
	})
	if err := c.AddBlockedBy(context.Background(), 5, 8); err != nil {
		t.Fatal(err)
	}
	if got, want := f.writes(), []string{`POST /issues/5/dependencies/blocked_by {"issue_id":800}`}; !slices.Equal(got, want) {
		t.Errorf("writes = %q, want %q", got, want)
	}
}
