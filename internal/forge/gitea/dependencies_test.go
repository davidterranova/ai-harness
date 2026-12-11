package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestAddBlockedBy(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		wantErr bool
	}{
		{name: "created", status: http.StatusCreated},
		{name: "already a dependency", status: http.StatusConflict},
		{name: "refused", status: http.StatusForbidden, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/repos/o/r/issues/5/dependencies" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				_ = json.NewDecoder(r.Body).Decode(&got)
				w.WriteHeader(tt.status)
				_, _ = fmt.Fprint(w, `{"message":"x"}`)
			}))
			defer srv.Close()
			c, _ := New(srv.URL, "secret", "o/r", nil)

			err := c.AddBlockedBy(context.Background(), 5, 8)

			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %t", err, tt.wantErr)
			}
			if got["index"] != float64(8) || got["owner"] != "o" || got["repo"] != "r" {
				t.Errorf("body = %v", got)
			}
		})
	}
}

func TestListBlockedBy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/o/r/issues/5/dependencies" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		_, _ = fmt.Fprint(w, `[{"number":8},{"number":9}]`)
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "secret", "o/r", nil)

	got, err := c.ListBlockedBy(context.Background(), 5)

	if err != nil || len(got) != 2 || got[0] != 8 || got[1] != 9 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestClosingABlockedIssueIsErrBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPreconditionFailed)
		_, _ = fmt.Fprint(w, `{"message":"cannot close this issue because it still has open dependencies"}`)
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "secret", "o/r", nil)

	if err := c.CloseIssue(context.Background(), 5); !errors.Is(err, forge.ErrBlocked) {
		t.Fatalf("got %v, want forge.ErrBlocked", err)
	}
}
