package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// beforeInc9 is the body dispatch gave a part before Inc 9: the marker it wrote is the one the
// adapter now writes and reads, so tickets split earlier still close (C10).
const beforeInc9 = "Split from #5.\n\nExport the open cards.\n\nTechnical design: #5\n\n<!-- ai-harness:split-from #5 -->\n"

func TestCreatePartWritesTheBodyDispatchWrote(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprint(w, `{"id":700,"number":12,"state":"open"}`)
	}))
	defer srv.Close()
	c, _ := New(forge.Config{URL: srv.URL, Token: "t", Repo: "o/r"})
	c.labelIDs["status/todo"] = 4

	is, err := c.CreatePart(context.Background(), 5, "Export", "Split from #5.\n\nExport the open cards.\n\nTechnical design: #5", []string{"status/todo"})

	if err != nil || is.Number != 12 {
		t.Fatalf("part = %+v, %v", is, err)
	}
	if got["body"] != beforeInc9 || got["title"] != "Export" {
		t.Errorf("body = %q, want the body dispatch wrote before Inc 9, %q", got["body"], beforeInc9)
	}
}

// issuesServer answers the issue list (open or closed) and single issues from a fixed set.
func issuesServer(t *testing.T, issues []apiIssue) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var n int64
		if _, err := fmt.Sscanf(r.URL.Path, "/api/v1/repos/o/r/issues/%d", &n); err == nil {
			for _, is := range issues {
				if is.Number == n {
					_ = json.NewEncoder(w).Encode(is)
					return
				}
			}
			http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("page") != "1" {
			_, _ = fmt.Fprint(w, "[]")
			return
		}
		var out []apiIssue
		for _, is := range issues {
			if is.State == r.URL.Query().Get("state") {
				out = append(out, is)
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	c, _ := New(forge.Config{URL: srv.URL, Token: "t", Repo: "o/r"})
	return c
}

func TestPartsAreFoundByTheirMarker(t *testing.T) {
	c := issuesServer(t, []apiIssue{
		{ID: 1, Number: 5, State: "open", Body: "the parent"},
		{ID: 2, Number: 9, State: "open", Body: beforeInc9},
		{ID: 3, Number: 7, State: "closed", Body: beforeInc9},
		{ID: 4, Number: 8, State: "open", Body: "Split from #6.\n\n<!-- ai-harness:split-from #6 -->\n"},
		{ID: 5, Number: 10, State: "open", Body: "mentions #5 but is no part"},
	})
	ctx := context.Background()

	parts, err := c.ListParts(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	var numbers []int64
	for _, p := range parts {
		numbers = append(numbers, p.Number)
	}
	if !slices.Equal(numbers, []int64{7, 9}) {
		t.Errorf("parts of #5 = %v, want [7 9]: closed ones too, by number", numbers)
	}

	tests := []struct {
		child   int64
		want    int64
		wantErr error
	}{
		{child: 9, want: 5},
		{child: 7, want: 5},
		{child: 8, want: 6},
		{child: 10, wantErr: forge.ErrNotFound},
		{child: 99, wantErr: forge.ErrNotFound},
	}
	for _, tt := range tests {
		got, err := c.PartOf(ctx, tt.child)
		if !errors.Is(err, tt.wantErr) || got != tt.want {
			t.Errorf("part of #%d = %d, %v; want %d, %v", tt.child, got, err, tt.want, tt.wantErr)
		}
	}
}
