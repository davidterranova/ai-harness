package github

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// TestEveryIssueHasItsOpeningDate reads recorded answers (#798 AC-21): the opening date is created_at in
// UTC, whatever the state of the issue, and the zero time only without one.
func TestEveryIssueHasItsOpeningDate(t *testing.T) {
	opened := time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC)
	tests := []struct {
		name, issue string
		want        time.Time
	}{
		{"open", `{"id":1,"number":7,"state":"open","created_at":"2026-12-20T09:30:00Z","closed_at":null}`, opened},
		{"closed", `{"id":1,"number":7,"state":"closed","created_at":"2026-12-20T09:30:00Z","closed_at":"2026-12-21T09:30:00Z"}`, opened},
		{"reopened", `{"id":1,"number":7,"state":"open","state_reason":"reopened","created_at":"2026-12-20T09:30:00Z","closed_at":"2026-12-21T09:30:00Z"}`, opened},
		{"a pull request", `{"id":1,"number":7,"state":"open","pull_request":{},"created_at":"2026-12-20T09:30:00Z"}`, opened},
		{"no date", `{"id":1,"number":7,"state":"open","created_at":null}`, time.Time{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/repos/o/r/issues/7":
					_, _ = fmt.Fprint(w, tt.issue)
				case r.URL.Path == "/repos/o/r/issues" && r.URL.Query().Get("page") == "1":
					_, _ = fmt.Fprint(w, "["+tt.issue+"]")
				default:
					_, _ = fmt.Fprint(w, "[]")
				}
			}))
			defer srv.Close()
			c, err := New(forge.Config{URL: "https://github.com", Token: "secret", Repo: "o/r"})
			if err != nil {
				t.Fatal(err)
			}
			c.api = srv.URL
			got, err := c.GetIssue(context.Background(), 7)
			if err != nil || got.OpenedAt != tt.want {
				t.Errorf("GetIssue: opening date %s (%v), want %s", got.OpenedAt, err, tt.want)
			}
			if got.IsPull { // the list of issues leaves pull requests out
				return
			}
			list, err := c.ListIssues(context.Background(), forge.ListFilter{Open: got.Open})
			if err != nil || len(list) != 1 || list[0].OpenedAt != tt.want {
				t.Errorf("ListIssues = %+v (%v), want the opening date %s", list, err, tt.want)
			}
		})
	}
}
