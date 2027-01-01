package main

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// An open blocker in another repository holds a ticket and is named with that repository, whatever
// the local issue of the same number is (#801). It runs the real adapters against a fake platform.
func TestABlockerOfAnotherRepositoryHoldsTheTicket(t *testing.T) {
	// The ticket is o/r#5, and o/other#22, which is open, blocks it.
	const (
		ticket  = `{"id":105,"number":5,"state":"open","title":"t","body":"b"}`
		foreign = `{"id":922,"number":22,"state":"open","title":"elsewhere",`
	)
	platforms := map[string]struct {
		prefix, blockers, repository string
	}{
		forge.KindGitea: {
			prefix: "/api/v1", blockers: "/repos/o/r/issues/5/dependencies",
			repository: `"repository":{"id":9,"name":"other","owner":"o","full_name":"o/other"}}`,
		},
		forge.KindGitHub: {
			prefix: "/api/v3", blockers: "/repos/o/r/issues/5/dependencies/blocked_by",
			repository: `"repository_url":"%s/repos/o/other","repository":{"id":9,"name":"other","owner":{"login":"o"},"full_name":"o/other"}}`,
		},
	}
	locals := map[string]string{
		"no local issue has the number": "",
		"a closed local issue has it":   `{"id":122,"number":22,"state":"closed","title":"local","body":""}`,
	}
	for kind, p := range platforms {
		for name, local := range locals {
			t.Run(kind+", "+name, func(t *testing.T) {
				var srv *httptest.Server
				srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					blocker := foreign + p.repository
					if strings.Contains(blocker, "%s") {
						blocker = fmt.Sprintf(blocker, srv.URL+p.prefix)
					}
					path := strings.TrimPrefix(r.URL.Path, p.prefix)
					switch {
					case path == p.blockers && (r.URL.Query().Get("page") == "" || r.URL.Query().Get("page") == "1"):
						_, _ = io.WriteString(w, "["+blocker+"]")
					case path == p.blockers:
						_, _ = io.WriteString(w, `[]`)
					case path == "/repos/o/r/issues/5":
						_, _ = io.WriteString(w, ticket)
					case path == "/repos/o/other/issues/22":
						_, _ = io.WriteString(w, blocker)
					case path == "/repos/o/r/issues/22" && local != "":
						_, _ = io.WriteString(w, local)
					default:
						w.WriteHeader(http.StatusNotFound)
						_, _ = io.WriteString(w, `{"message":"not found"}`)
					}
				}))
				defer srv.Close()
				client, err := openForge(forge.Config{Kind: kind, URL: srv.URL, Token: "t", Repo: "o/r"})
				if err != nil {
					t.Fatal(err)
				}
				cat, _, _ := blockFixture(t)
				wf, ok := cat.Get(workflow.Ref{Name: "feature", Version: 11})
				if !ok {
					t.Fatal("no feature@11")
				}
				todo, ok := wf.StateByID("todo")
				if !ok {
					t.Fatal("no state todo")
				}
				is, err := client.GetIssue(t.Context(), 5)
				if err != nil {
					t.Fatal(err)
				}

				_, open, err := nextactions.WaitsFor(t.Context(), client, is, wf, todo)
				if err != nil {
					t.Fatal(err)
				}
				if len(open) != 1 {
					t.Errorf("`/ai start` waits for %d blockers, want 1: o/other#22 is open", len(open))
				}

				tk := nextactions.Ticket{Workflow: wf, State: todo, Open: true}
				nextactions.FillBlocked(t.Context(), client, &tk, 5, slog.New(slog.NewTextHandler(io.Discard, nil)))
				if block := nextactions.Build(tk); !strings.Contains(block, "o/other#22") {
					t.Errorf("the block does not name o/other#22:\n%s", block)
				}
			})
		}
	}
}
