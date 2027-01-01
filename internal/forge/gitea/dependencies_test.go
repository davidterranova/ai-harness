package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestAddBlockedBy(t *testing.T) {
	tests := []struct {
		name string
		// before is what the first read of the blockers shows; after, what a read after the post shows.
		before, after string
		status        int // the post's answer
		wantPost      bool
		wantErr       bool
	}{
		{name: "created", before: `[]`, after: `[{"number":8}]`, status: http.StatusCreated, wantPost: true},
		{name: "already a dependency: no post", before: `[{"number":3},{"number":8}]`},
		{
			name: "one of another repository with its number is not it (#801)", status: http.StatusCreated, wantPost: true,
			before: `[{"number":8,"repository":{"full_name":"o/other"}}]`, after: `[{"number":8},{"number":8,"repository":{"full_name":"o/other"}}]`,
		},
		{
			// Gitea 28.4 answers a duplicate with a 500; here another run added it after the first read.
			name: "added meanwhile, Gitea 28.4's 500", before: `[]`, after: `[{"number":8}]`,
			status: http.StatusInternalServerError, wantPost: true,
		},
		{name: "added meanwhile, a 409", before: `[]`, after: `[{"number":8}]`, status: http.StatusConflict, wantPost: true},
		{name: "refused", before: `[]`, after: `[]`, status: http.StatusForbidden, wantPost: true, wantErr: true},
		{name: "a server error that added nothing", before: `[]`, after: `[]`, status: http.StatusInternalServerError, wantPost: true, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got map[string]any
			posted := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/repos/o/r/issues/5/dependencies" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				switch r.Method {
				case http.MethodGet:
					if r.URL.Query().Get("page") != "1" {
						_, _ = fmt.Fprint(w, `[]`)
						return
					}
					if posted {
						_, _ = fmt.Fprint(w, tt.after)
					} else {
						_, _ = fmt.Fprint(w, tt.before)
					}
				case http.MethodPost:
					posted = true
					_ = json.NewDecoder(r.Body).Decode(&got)
					w.WriteHeader(tt.status)
					_, _ = fmt.Fprint(w, `{"message":"x"}`)
				}
			}))
			defer srv.Close()
			c, _ := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r", Exclusive: nil})

			err := c.AddBlockedBy(context.Background(), 5, 8)

			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %t", err, tt.wantErr)
			}
			if posted != tt.wantPost {
				t.Fatalf("posted = %t, want %t", posted, tt.wantPost)
			}
			if posted && (got["index"] != float64(8) || got["owner"] != "o" || got["repo"] != "r") {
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
		_, _ = fmt.Fprint(w, `[{"number":9},{"number":8}]`)
	}))
	defer srv.Close()
	c, _ := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r", Exclusive: nil})

	got, err := c.ListBlockedBy(context.Background(), 5)

	if err != nil || len(got) != 2 || got[0].Number != 8 || got[1].Number != 9 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestClosingABlockedIssueIsErrBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPreconditionFailed)
		_, _ = fmt.Fprint(w, `{"message":"cannot close this issue because it still has open dependencies"}`)
	}))
	defer srv.Close()
	c, _ := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r", Exclusive: nil})

	if err := c.CloseIssue(context.Background(), 5); !errors.Is(err, forge.ErrBlocked) {
		t.Fatalf("got %v, want forge.ErrBlocked", err)
	}
}

// #801: a blocker of another repository comes with it and its state; one that Gitea hides is told too.
func TestListBlockedByOfOtherRepositories(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `[{"id":0,"number":0,"title":"HIDDEN","state":"open","repository":null},
			{"number":8,"state":"open","repository":{"full_name":"o/other"}},
			{"number":8,"state":"closed","repository":{"full_name":"O/R"}},
			{"number":4,"state":"closed","repository":{"full_name":"o/other"}}]`)
	}))
	defer srv.Close()
	c, _ := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r", Exclusive: nil})

	got, err := c.ListBlockedBy(context.Background(), 5)

	want := forge.Blockers{{Number: 8}, {Repo: "o/other", Number: 4}, {Repo: "o/other", Number: 8, Open: true}, {Open: true}}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %+v, %v; want %+v", got, err, want)
	}
}
