package gitea

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// Gitea sometimes answers the label POST with a 500 after storing the label: the labels are read
// again, and all of them being there is a success.
func TestAddIssueLabelsReadsTheLabelsAgainAfterAServerError(t *testing.T) {
	tests := []struct {
		name    string
		stored  bool // whether the label is recorded before the 500
		wantErr bool
	}{
		{name: "Gitea's 500 after storing the label", stored: true},
		{name: "a server error that stored nothing", stored: false, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			posted := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/o/r/labels":
					if r.URL.Query().Get("page") != "1" {
						_, _ = fmt.Fprint(w, `[]`)
						return
					}
					_, _ = fmt.Fprint(w, `[{"id":1,"name":"status/todo"},{"id":2,"name":"status/architecture"}]`)
				case r.Method == http.MethodPost && r.URL.Path == "/api/v1/repos/o/r/issues/5/labels":
					posted = true
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = fmt.Fprint(w, `{"message":""}`)
				case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/o/r/issues/5":
					if posted && tt.stored {
						_, _ = fmt.Fprint(w, `{"id":50,"number":5,"labels":[{"id":2,"name":"status/architecture"}]}`)
					} else {
						_, _ = fmt.Fprint(w, `{"id":50,"number":5,"labels":[{"id":1,"name":"status/todo"}]}`)
					}
				case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/o/r/issues/5/labels":
					if posted && tt.stored {
						_, _ = fmt.Fprint(w, `[{"id":2,"name":"status/architecture"}]`)
					} else {
						_, _ = fmt.Fprint(w, `[{"id":1,"name":"status/todo"}]`)
					}
				default:
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
			}))
			defer srv.Close()
			c, _ := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r", Exclusive: nil})

			err := c.AddIssueLabels(context.Background(), 5, []string{"status/architecture"})

			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}
