package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/tracker"
)

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

func TestLocalNetworkHint(t *testing.T) {
	if h := localNetworkHint("192.168.0.132", timeoutErr{}); !strings.Contains(h, "docs/usage.md") {
		t.Errorf("private timeout: hint = %q", h)
	}
	if h := localNetworkHint("8.8.8.8", timeoutErr{}); h != "" {
		t.Errorf("public address: hint = %q", h)
	}
	if h := localNetworkHint("git.example.com", timeoutErr{}); h != "" {
		t.Errorf("hostname: hint = %q", h)
	}
	if h := localNetworkHint("192.168.0.132", errors.New("refused")); h != "" {
		t.Errorf("non-timeout: hint = %q", h)
	}
}

func TestListIssuesPaginatesAndDropsPullRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token secret" {
			http.Error(w, `{"message":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v1/repos/o/r/issues" || r.URL.Query().Get("type") != "issues" || r.URL.Query().Get("state") != "open" {
			t.Errorf("unexpected request %s", r.URL)
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		var batch []map[string]any
		n := pageSize
		if page == 2 {
			n = 3
		}
		for i := 0; i < n; i++ {
			num := (page-1)*pageSize + i + 1
			item := map[string]any{"id": 1000 + num, "number": num, "state": "open", "labels": []map[string]any{{"name": "status/todo"}}}
			if num == 2 {
				item["pull_request"] = map[string]any{}
			}
			batch = append(batch, item)
		}
		_ = json.NewEncoder(w).Encode(batch)
	}))
	defer srv.Close()

	c, err := New(srv.URL, "secret", "o/r")
	if err != nil {
		t.Fatal(err)
	}
	issues, err := c.ListIssues(context.Background(), tracker.ListFilter{Open: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != pageSize+3-1 {
		t.Fatalf("got %d issues, want %d", len(issues), pageSize+2)
	}
	if issues[0].ID != 1001 || !issues[0].Open || !issues[0].HasLabel("status/todo") {
		t.Fatalf("first issue = %+v", issues[0])
	}
}

func TestNotFoundMapsToTrackerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"message":"not found"}`)
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "secret", "o/r")
	_, err := c.GetIssue(context.Background(), 7)
	if !errors.Is(err, tracker.ErrNotFound) {
		t.Fatalf("got %v, want tracker.ErrNotFound", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		t.Fatalf("got %v, want an APIError", err)
	}
}

func TestMoveIssueSendsColumnID(t *testing.T) {
	var got map[string]int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/repos/o/r/projects/3/issues/42/move" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c, _ := New(srv.URL, "secret", "o/r")
	if err := c.MoveIssue(context.Background(), 3, 42, 9); err != nil {
		t.Fatal(err)
	}
	if got["column_id"] != 9 {
		t.Fatalf("body = %v", got)
	}
}

func TestNewRequiresSettings(t *testing.T) {
	if _, err := New("", "t", "o/r"); err == nil {
		t.Fatal("missing URL must fail")
	}
	if _, err := New("https://x", "t", "repo"); err == nil {
		t.Fatal("repo without owner must fail")
	}
}
