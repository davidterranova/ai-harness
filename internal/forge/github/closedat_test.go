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

// TestOnlyAClosedIssueHasAClosingDate reads recorded answers (#756 AC-20): a closed_at left on an
// issue that is open again does not count.
func TestOnlyAClosedIssueHasAClosingDate(t *testing.T) {
	tests := []struct {
		name, issue string
		want        time.Time
	}{
		{"open", `{"id":1,"number":7,"state":"open","closed_at":null}`, time.Time{}},
		{"closed", `{"id":1,"number":7,"state":"closed","closed_at":"2026-12-20T09:30:00Z"}`, time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC)},
		{"reopened", `{"id":1,"number":7,"state":"open","state_reason":"reopened","closed_at":"2026-12-20T09:30:00Z"}`, time.Time{}},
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
			if err != nil || got.ClosedAt != tt.want {
				t.Errorf("GetIssue: closing date %s (%v), want %s", got.ClosedAt, err, tt.want)
			}
			list, err := c.ListIssues(context.Background(), forge.ListFilter{Open: got.Open})
			if err != nil || len(list) != 1 || list[0].ClosedAt != tt.want {
				t.Errorf("ListIssues = %+v (%v), want the closing date %s", list, err, tt.want)
			}
		})
	}
}
