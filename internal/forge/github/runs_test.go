package github

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name    string
		reply   func(http.ResponseWriter, string)
		want    forge.Run
		wantErr error
	}{
		{name: "queued", reply: ok(`{"id":7,"status":"queued","conclusion":null}`), want: forge.Run{ID: 7, Status: forge.RunQueued}},
		{name: "requested", reply: ok(`{"id":7,"status":"requested"}`), want: forge.Run{ID: 7, Status: forge.RunQueued}},
		{name: "waiting", reply: ok(`{"id":7,"status":"waiting"}`), want: forge.Run{ID: 7, Status: forge.RunQueued}},
		{name: "pending", reply: ok(`{"id":7,"status":"pending"}`), want: forge.Run{ID: 7, Status: forge.RunQueued}},
		{name: "in progress", reply: ok(`{"id":7,"status":"in_progress","conclusion":null}`), want: forge.Run{ID: 7, Status: forge.RunInProgress}},
		{name: "success", reply: ok(`{"id":7,"status":"completed","conclusion":"success"}`), want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunSuccess}},
		{name: "failure", reply: ok(`{"id":7,"status":"completed","conclusion":"failure"}`), want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunFailure}},
		{name: "cancelled", reply: ok(`{"id":7,"status":"completed","conclusion":"cancelled"}`), want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunCancelled}},
		{name: "timed out", reply: ok(`{"id":7,"status":"completed","conclusion":"TIMED_OUT"}`), want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: "timed_out"}},
		{name: "no Actions permission", reply: reply(http.StatusForbidden, `{"message":"Resource not accessible by integration"}`), wantErr: forge.ErrForbidden},
		{name: "unknown run", reply: reply(http.StatusNotFound, `{"message":"Not Found"}`), wantErr: forge.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newFake(t, map[string]func(http.ResponseWriter, string){"GET /actions/runs/7": tt.reply})
			got, err := c.Run(context.Background(), 7)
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
