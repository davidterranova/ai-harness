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
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// fakeGitea answers the label, issue and board reads the adapter makes to turn names and numbers
// into Gitea ids, and records every request.
type fakeGitea struct {
	labels   []apiLabel
	issues   map[int64]int64 // number -> global id
	column   []apiIssue      // what a column holds
	requests []string        // "METHOD path body"
	t        *testing.T
}

func (f *fakeGitea) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/repos/o/r")
	f.requests = append(f.requests, strings.TrimSpace(r.Method+" "+path+" "+string(raw)))
	var number int64
	switch {
	case r.Method == http.MethodGet && path == "/labels":
		if r.URL.Query().Get("page") != "1" && r.URL.Query().Get("page") != "" {
			_, _ = fmt.Fprint(w, "[]")
			return
		}
		_ = json.NewEncoder(w).Encode(f.labels)
	case r.Method == http.MethodPost && path == "/labels":
		var in apiLabel
		_ = json.Unmarshal(raw, &in)
		in.ID = int64(100 + len(f.labels))
		f.labels = append(f.labels, in)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(in)
	case r.Method == http.MethodPatch && strings.HasPrefix(path, "/labels/"):
		var id int64
		_, _ = fmt.Sscanf(path, "/labels/%d", &id)
		i := slices.IndexFunc(f.labels, func(l apiLabel) bool { return l.ID == id })
		var patch map[string]any
		_ = json.Unmarshal(raw, &patch)
		if d, ok := patch["description"].(string); ok {
			f.labels[i].Description = d
		}
		if e, ok := patch["exclusive"].(bool); ok {
			f.labels[i].Exclusive = e
		}
		_ = json.NewEncoder(w).Encode(f.labels[i])
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/projects/") && strings.HasSuffix(path, "/issues"):
		if r.URL.Query().Get("page") != "1" {
			_, _ = fmt.Fprint(w, "[]")
			return
		}
		_ = json.NewEncoder(w).Encode(f.column)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "/issues/"):
		_, _ = fmt.Sscanf(path, "/issues/%d", &number)
		id, ok := f.issues[number]
		if !ok {
			http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(apiIssue{ID: id, Number: number, State: "open"})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (f *fakeGitea) writes() []string {
	var out []string
	for _, r := range f.requests {
		if !strings.HasPrefix(r, "GET ") {
			out = append(out, r)
		}
	}
	return out
}

func newFake(t *testing.T, f *fakeGitea) *Client {
	t.Helper()
	f.t = t
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r", Exclusive: []string{"status", "ai"}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestLabelNamesResolveToIDs(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name       string
		call       func(c *Client) error
		wantErr    error
		wantWrites []string
	}{
		{
			name:       "add labels by name",
			call:       func(c *Client) error { return c.AddIssueLabels(ctx, 7, []string{"status/todo", "ai/working"}) },
			wantWrites: []string{`POST /issues/7/labels {"labels":[4,5]}`},
		},
		{
			name:       "remove a label by name",
			call:       func(c *Client) error { return c.RemoveIssueLabel(ctx, 7, "ai/working") },
			wantWrites: []string{`DELETE /issues/7/labels/5`},
		},
		{
			name: "create an issue with labels by name",
			call: func(c *Client) error {
				_, err := c.CreateIssue(ctx, "T", "", []string{"status/todo"})
				return err
			},
			wantWrites: []string{`POST /issues {"title":"T","body":"","labels":[4]}`},
		},
		{
			name:    "an unknown label writes nothing",
			call:    func(c *Client) error { return c.AddIssueLabels(ctx, 7, []string{"status/todo", "status/nope"}) },
			wantErr: forge.ErrNotFound,
		},
		{
			name:    "removing an unknown label writes nothing",
			call:    func(c *Client) error { return c.RemoveIssueLabel(ctx, 7, "status/nope") },
			wantErr: forge.ErrNotFound,
		},
		{
			name: "creating an issue with an unknown label creates nothing",
			call: func(c *Client) error {
				_, err := c.CreateIssue(ctx, "T", "", []string{"status/nope"})
				return err
			},
			wantErr: forge.ErrNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeGitea{labels: []apiLabel{{ID: 4, Name: "status/todo"}, {ID: 5, Name: "ai/working"}}}
			c := newFake(t, f)

			err := tt.call(c)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got := f.writes(); !slices.Equal(got, tt.wantWrites) {
				t.Errorf("writes = %q, want %q", got, tt.wantWrites)
			}
		})
	}
}

func TestLabelIDsAreListedOnce(t *testing.T) {
	f := &fakeGitea{labels: []apiLabel{{ID: 4, Name: "status/todo"}}}
	c := newFake(t, f)
	for range 3 {
		if err := c.AddIssueLabels(context.Background(), 7, []string{"status/todo"}); err != nil {
			t.Fatal(err)
		}
	}
	lists := 0
	for _, r := range f.requests {
		if strings.HasPrefix(r, "GET /labels") {
			lists++
		}
	}
	if lists != 1 {
		t.Errorf("listed the labels %d times for three adds, want once: %q", lists, f.requests)
	}
}

func TestEnsureLabel(t *testing.T) {
	tests := []struct {
		name       string
		existing   []apiLabel
		spec       forge.LabelSpec
		want       forge.Label
		wantWrites []string
	}{
		{
			name:       "creates a label of an exclusive scope as exclusive",
			spec:       forge.LabelSpec{Name: "status/todo", Color: "#00aa00", Description: "Status: Todo"},
			want:       forge.Label{Name: "status/todo", Color: "#00aa00", Description: "Status: Todo", Exclusive: true},
			wantWrites: []string{`POST /labels {"id":0,"name":"status/todo","color":"#00aa00","description":"Status: Todo","exclusive":true}`},
		},
		{
			name:       "creates a label outside the scopes as not exclusive",
			spec:       forge.LabelSpec{Name: "harness/ignore", Color: "#cccccc"},
			want:       forge.Label{Name: "harness/ignore", Color: "#cccccc"},
			wantWrites: []string{`POST /labels {"id":0,"name":"harness/ignore","color":"#cccccc","description":"","exclusive":false}`},
		},
		{
			name:       "makes an existing label of an exclusive scope exclusive",
			existing:   []apiLabel{{ID: 4, Name: "status/todo", Color: "00aa00", Description: "Status: Todo"}},
			spec:       forge.LabelSpec{Name: "status/todo", Color: "#00aa00", Description: "Status: Todo"},
			want:       forge.Label{Name: "status/todo", Color: "00aa00", Description: "Status: Todo", Exclusive: true},
			wantWrites: []string{`PATCH /labels/4 {"exclusive":true}`},
		},
		{
			name:       "updates the description, never the colour",
			existing:   []apiLabel{{ID: 4, Name: "status/todo", Color: "ff0000", Description: "old", Exclusive: true}},
			spec:       forge.LabelSpec{Name: "status/todo", Color: "#00aa00", Description: "Status: Todo"},
			want:       forge.Label{Name: "status/todo", Color: "ff0000", Description: "Status: Todo", Exclusive: true},
			wantWrites: []string{`PATCH /labels/4 {"description":"Status: Todo"}`},
		},
		{
			name:     "writes nothing when the label is as specified",
			existing: []apiLabel{{ID: 4, Name: "status/todo", Color: "00aa00", Description: "Status: Todo", Exclusive: true}},
			spec:     forge.LabelSpec{Name: "status/todo", Color: "#00aa00", Description: "Status: Todo"},
			want:     forge.Label{Name: "status/todo", Color: "00aa00", Description: "Status: Todo", Exclusive: true},
		},
		{
			name:     "an empty description leaves the existing one",
			existing: []apiLabel{{ID: 4, Name: "harness/ignore", Color: "cccccc", Description: "Not a ticket"}},
			spec:     forge.LabelSpec{Name: "harness/ignore"},
			want:     forge.Label{Name: "harness/ignore", Color: "cccccc", Description: "Not a ticket"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeGitea{labels: tt.existing}
			c := newFake(t, f)

			got, err := c.EnsureLabel(context.Background(), tt.spec)

			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("label = %+v, want %+v", got, tt.want)
			}
			if writes := f.writes(); !slices.Equal(writes, tt.wantWrites) {
				t.Errorf("writes = %q, want %q", writes, tt.wantWrites)
			}
		})
	}
}

func TestEnsuredLabelIsKnownByName(t *testing.T) {
	f := &fakeGitea{}
	c := newFake(t, f)
	ctx := context.Background()
	if _, err := c.EnsureLabel(ctx, forge.LabelSpec{Name: "status/todo"}); err != nil {
		t.Fatal(err)
	}
	f.requests = nil
	if err := c.AddIssueLabels(ctx, 7, []string{"status/todo"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{`POST /issues/7/labels {"labels":[100]}`}; !slices.Equal(f.requests, want) {
		t.Errorf("requests = %q, want only %q", f.requests, want)
	}
}

func TestBoardsTakeIssueNumbers(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name       string
		call       func(c *Client) error
		wantWrites []string
	}{
		{
			name:       "add an issue to a column",
			call:       func(c *Client) error { return c.AddToColumn(ctx, "3", "9", 7) },
			wantWrites: []string{`POST /projects/3/columns/9/issues/512`},
		},
		{
			name:       "move an issue",
			call:       func(c *Client) error { return c.MoveIssue(ctx, "3", 7, "9") },
			wantWrites: []string{`POST /projects/3/issues/512/move {"column_id":9}`},
		},
		{
			name:       "remove an issue from a column",
			call:       func(c *Client) error { return c.RemoveFromColumn(ctx, "3", "9", 7) },
			wantWrites: []string{`DELETE /projects/3/columns/9/issues/512`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeGitea{issues: map[int64]int64{7: 512}}
			c := newFake(t, f)

			if err := tt.call(c); err != nil {
				t.Fatal(err)
			}
			if got := f.writes(); !slices.Equal(got, tt.wantWrites) {
				t.Errorf("writes = %q, want %q", got, tt.wantWrites)
			}
		})
	}
}

func TestColumnIssuesAreNumbersAndTheirIDsAreKept(t *testing.T) {
	f := &fakeGitea{column: []apiIssue{{ID: 512, Number: 7}, {ID: 640, Number: 9}}}
	c := newFake(t, f)
	ctx := context.Background()

	got, err := c.ColumnIssues(ctx, "3", "9")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []int64{7, 9}) {
		t.Fatalf("column issues = %v, want the numbers [7 9]", got)
	}
	f.requests = nil
	if err := c.MoveIssue(ctx, "3", 9, "10"); err != nil {
		t.Fatal(err)
	}
	if want := []string{`POST /projects/3/issues/640/move {"column_id":10}`}; !slices.Equal(f.requests, want) {
		t.Errorf("requests = %q, want the move alone, with the id the column listing gave", f.requests)
	}
}

func TestBoardCallsRefuseIDsThatAreNotGiteas(t *testing.T) {
	c := newFake(t, &fakeGitea{issues: map[int64]int64{7: 512}})
	ctx := context.Background()
	for name, err := range map[string]error{
		"board":  c.AddToColumn(ctx, "PVT_kwHO", "9", 7),
		"column": c.MoveIssue(ctx, "3", 7, "PVTSSF_x"),
	} {
		if !errors.Is(err, forge.ErrNotFound) {
			t.Errorf("%s id from another platform: got %v, want ErrNotFound", name, err)
		}
	}
}
