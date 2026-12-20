package gitea

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		want    forge.Run
		wantErr error
	}{
		{name: "queued", body: `{"id":7,"status":"queued","conclusion":""}`, want: forge.Run{ID: 7, Status: forge.RunQueued}},
		{name: "waiting", body: `{"id":7,"status":"waiting"}`, want: forge.Run{ID: 7, Status: forge.RunQueued}},
		{name: "in progress", body: `{"id":7,"status":"in_progress","conclusion":""}`, want: forge.Run{ID: 7, Status: forge.RunInProgress}},
		{name: "running", body: `{"id":7,"status":"running"}`, want: forge.Run{ID: 7, Status: forge.RunInProgress}},
		{name: "success", body: `{"id":7,"status":"completed","conclusion":"success"}`, want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunSuccess}},
		{name: "failure", body: `{"id":7,"status":"completed","conclusion":"failure"}`, want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunFailure}},
		{name: "cancelled", body: `{"id":7,"status":"completed","conclusion":"cancelled"}`, want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunCancelled}},
		{name: "outcome as the status", body: `{"id":7,"status":"failure"}`, want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunFailure}},
		{name: "forbidden", status: http.StatusForbidden, body: `{"message":"token does not have the scope"}`, wantErr: forge.ErrForbidden},
		{name: "unknown run", status: http.StatusNotFound, body: `{"message":"not found"}`, wantErr: forge.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var path string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path = r.Method + " " + r.URL.Path
				if tt.status != 0 {
					w.WriteHeader(tt.status)
				}
				_, _ = fmt.Fprint(w, tt.body)
			}))
			defer srv.Close()
			c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.Run(context.Background(), 7)
			if path != "GET /api/v1/repos/o/r/actions/runs/7" {
				t.Errorf("request = %s", path)
			}
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("Run = %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}
