package gitea

import (
	"context"
	"encoding/base64"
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

// giteaFake answers "METHOD /path" (relative to /api/v1/repos/o/r, query dropped) and records the
// requests that write, as "METHOD /path body".
type giteaFake struct {
	routes map[string]func(w http.ResponseWriter)
	writes []string
}

func newGiteaFake(t *testing.T, routes map[string]func(w http.ResponseWriter)) (*Client, *giteaFake) {
	t.Helper()
	f := &giteaFake{routes: routes}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.EscapedPath(), "/api/v1/repos/o/r")
		raw, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodGet {
			f.writes = append(f.writes, r.Method+" "+path+" "+string(raw))
		}
		if h, ok := f.routes[r.Method+" "+path]; ok {
			h(w)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"message":"not found"}`)
	}))
	t.Cleanup(srv.Close)
	c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
	if err != nil {
		t.Fatal(err)
	}
	return c, f
}

func jsonReply(status int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, body)
	}
}

func fileReply(content, sha string) func(http.ResponseWriter) {
	return jsonReply(http.StatusOK, fmt.Sprintf(`{"type":"file","sha":%q,"content":%q}`, sha, base64.StdEncoding.EncodeToString([]byte(content))))
}

func TestBranchHead(t *testing.T) {
	c, _ := newGiteaFake(t, map[string]func(http.ResponseWriter){
		"GET /branches/feature/5-x": jsonReply(http.StatusOK, `{"commit":{"id":"c0"}}`),
	})
	if got, err := c.BranchHead(context.Background(), "feature/5-x"); err != nil || got != "c0" {
		t.Errorf("head = %q, %v", got, err)
	}
	if _, err := c.BranchHead(context.Background(), "gone"); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("missing branch: %v, want ErrNotFound", err)
	}
}

func TestBranchContains(t *testing.T) {
	tests := []struct {
		name          string
		branch, other string
		want          bool
		wantErr       error
	}{
		{name: "holds the tip", branch: "feature/7-y", other: "feature/5-x", want: true},
		{name: "behind", branch: "feature/8-z", other: "feature/5-x"},
		{name: "itself", branch: "feature/5-x", other: "feature/5-x", want: true},
		{name: "a missing branch", branch: "gone", other: "feature/5-x", wantErr: forge.ErrNotFound},
		{name: "itself, missing", branch: "gone", other: "gone", wantErr: forge.ErrNotFound},
	}
	c, f := newGiteaFake(t, map[string]func(http.ResponseWriter){
		"GET /branches/feature/5-x":              jsonReply(http.StatusOK, `{"commit":{"id":"c0"}}`),
		"GET /compare/feature/7-y...feature/5-x": jsonReply(http.StatusOK, `{"total_commits":0,"commits":[]}`),
		"GET /compare/feature/8-z...feature/5-x": jsonReply(http.StatusOK, `{"total_commits":2,"commits":[{},{}]}`),
	})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := c.BranchContains(context.Background(), tt.branch, tt.other)
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("contains = %t, want %t", got, tt.want)
			}
		})
	}
	if len(f.writes) != 0 {
		t.Errorf("writes %q, want none", f.writes)
	}
}

func TestCreateBranchCommitsOnANewBranch(t *testing.T) {
	c, f := newGiteaFake(t, map[string]func(http.ResponseWriter){
		"POST /contents": jsonReply(http.StatusCreated, `{}`),
	})
	err := c.CreateBranch(context.Background(), "main", "feature/5-x", "chore: plan", map[string]string{"p.md": "plan\n"})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Branch, NewBranch, Message string
		Files                      []fileOp
	}
	body := strings.TrimPrefix(f.writes[0], "POST /contents ")
	if err := json.Unmarshal([]byte(strings.NewReplacer(`"new_branch"`, `"newbranch"`).Replace(body)), &got); err != nil {
		t.Fatal(err)
	}
	if got.Branch != "main" || got.NewBranch != "feature/5-x" || got.Message != "chore: plan" ||
		len(got.Files) != 1 || got.Files[0].Operation != "create" || got.Files[0].Path != "p.md" {
		t.Errorf("request = %s", f.writes[0])
	}
}

func TestCreateBranchThatExists(t *testing.T) {
	c, f := newGiteaFake(t, map[string]func(http.ResponseWriter){
		"GET /branches/feature/5-x": jsonReply(http.StatusOK, `{"commit":{"id":"c9"}}`),
	})
	err := c.CreateBranch(context.Background(), "main", "feature/5-x", "m", map[string]string{"a": "b"})
	if !errors.Is(err, forge.ErrExists) || len(f.writes) != 0 {
		t.Errorf("err = %v, writes %q: want ErrExists and nothing written", err, f.writes)
	}
}

func TestCommitToBranchWritesAndDeletes(t *testing.T) {
	c, f := newGiteaFake(t, map[string]func(http.ResponseWriter){
		"GET /branches/feature/5-x": jsonReply(http.StatusOK, `{"commit":{"id":"c0"}}`),
		"GET /contents/old.md":      fileReply("old\n", "s1"),
		"POST /contents":            jsonReply(http.StatusCreated, `{}`),
	})
	changed, err := c.CommitToBranch(context.Background(), "feature/5-x", "chore: drop", nil, []string{"old.md", "gone.md"})
	if err != nil || !changed {
		t.Fatalf("changed %t, err %v", changed, err)
	}
	want := `POST /contents {"branch":"feature/5-x","files":[{"operation":"delete","path":"old.md","sha":"s1"}],"message":"chore: drop"}`
	if !slices.Equal(f.writes, []string{want}) {
		t.Errorf("writes:\n%s\nwant:\n%s", strings.Join(f.writes, "\n"), want)
	}
}

func TestCommitToBranchWithNothingToChange(t *testing.T) {
	c, f := newGiteaFake(t, map[string]func(http.ResponseWriter){
		"GET /branches/b":       jsonReply(http.StatusOK, `{"commit":{"id":"c0"}}`),
		"GET /contents/same.md": fileReply("x", "s"),
	})
	changed, err := c.CommitToBranch(context.Background(), "b", "m", map[string]string{"same.md": "x"}, []string{"old.md"})
	if err != nil || changed || len(f.writes) != 0 {
		t.Errorf("changed %t, err %v, writes %q: want nothing", changed, err, f.writes)
	}
}

// Another job deletes the file between the lookup and the commit: Gitea refuses the commit with a
// 404, and from then on the file is not found.
func TestCommitToBranchWhenTheRemovalWasAlreadyDone(t *testing.T) {
	tests := []struct {
		name          string
		write         map[string]string
		deletedByElse bool // the file is gone once the commit is refused
		branchGone    bool // the branch is gone once the commit is refused
		wantChanged   bool
		wantErr       bool
		wantNotFound  bool
	}{
		{name: "only the removal", deletedByElse: true},
		{name: "the writes are kept", write: map[string]string{"new.md": "new\n"}, deletedByElse: true, wantChanged: true},
		{name: "the file is still there", wantErr: true},
		{name: "the branch is gone", deletedByElse: true, branchGone: true, wantErr: true, wantNotFound: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			routes := map[string]func(http.ResponseWriter){
				"GET /branches/feature/5-x":     jsonReply(http.StatusOK, `{"commit":{"id":"c0"}}`),
				"GET /contents/docs/plans/x.md": fileReply("plan\n", "s1"),
			}
			c, f := newGiteaFake(t, routes)
			var committed []string // the bodies of the accepted commits
			routes["POST /contents"] = func(w http.ResponseWriter) {
				body := f.writes[len(f.writes)-1]
				if !strings.Contains(body, `"operation":"delete"`) {
					committed = append(committed, body)
					jsonReply(http.StatusCreated, `{}`)(w)
					return
				}
				if tt.deletedByElse {
					delete(routes, "GET /contents/docs/plans/x.md")
				}
				if tt.branchGone {
					delete(routes, "GET /branches/feature/5-x")
				}
				jsonReply(http.StatusNotFound, `{"message":"object does not exist [id: , rel_path: plans]"}`)(w)
			}
			changed, err := c.CommitToBranch(context.Background(), "feature/5-x", "chore: drop", tt.write, []string{"docs/plans/x.md"})
			if (err != nil) != tt.wantErr || (tt.wantNotFound && !errors.Is(err, forge.ErrNotFound)) {
				t.Fatalf("err = %v, want an error: %t (ErrNotFound: %t)", err, tt.wantErr, tt.wantNotFound)
			}
			if changed != tt.wantChanged {
				t.Errorf("changed = %t, want %t", changed, tt.wantChanged)
			}
			if tt.wantChanged && (len(committed) != 1 || !strings.Contains(committed[0], `"path":"new.md"`)) {
				t.Errorf("accepted commits = %q, want one that writes new.md", committed)
			}
		})
	}
}

// Gitea answers the commit with a 500: the removal counts as done only when the file is gone.
func TestCommitToBranchLooksAgainAfterAServerError(t *testing.T) {
	tests := []struct {
		name     string
		fileGone bool // the file is gone once the commit has failed
		wantErr  bool
	}{
		{name: "the file is gone", fileGone: true},
		{name: "the file is still there", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			routes := map[string]func(http.ResponseWriter){
				"GET /branches/b":    jsonReply(http.StatusOK, `{"commit":{"id":"c0"}}`),
				"GET /contents/x.md": fileReply("plan\n", "s1"),
			}
			c, f := newGiteaFake(t, routes)
			routes["POST /contents"] = func(w http.ResponseWriter) {
				if tt.fileGone {
					delete(routes, "GET /contents/x.md")
				}
				jsonReply(http.StatusInternalServerError, `{"message":"push failed"}`)(w)
			}
			changed, err := c.CommitToBranch(context.Background(), "b", "m", nil, []string{"x.md"})
			if changed || (err != nil) != tt.wantErr {
				t.Errorf("changed %t, err %v, want no change and an error: %t", changed, err, tt.wantErr)
			}
			if tt.wantErr && (err == nil || !strings.Contains(err.Error(), "push failed")) {
				t.Errorf("err = %v, want Gitea's own message", err)
			}
			if len(f.writes) != 1 {
				t.Errorf("writes = %q, want one try", f.writes)
			}
		})
	}
}

// Another job deletes one of two files between the lookup and the commit: the other one is still
// deleted, and a refusal of that second commit is an error.
func TestCommitToBranchDeletesWhatIsLeft(t *testing.T) {
	tests := []struct {
		name    string
		second  int // the status of the second commit
		changed bool
	}{
		{name: "the second commit is accepted", second: http.StatusCreated, changed: true},
		{name: "the second commit is refused", second: http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			routes := map[string]func(http.ResponseWriter){
				"GET /branches/b":    jsonReply(http.StatusOK, `{"commit":{"id":"c0"}}`),
				"GET /contents/a.md": fileReply("a\n", "s1"),
				"GET /contents/b.md": fileReply("b\n", "s2"),
			}
			c, f := newGiteaFake(t, routes)
			routes["POST /contents"] = func(w http.ResponseWriter) {
				delete(routes, "GET /contents/a.md")
				routes["POST /contents"] = jsonReply(tt.second, `{"message":"second"}`)
				jsonReply(http.StatusNotFound, `{"message":"object does not exist [id: , rel_path: a.md]"}`)(w)
			}
			changed, err := c.CommitToBranch(context.Background(), "b", "m", nil, []string{"a.md", "b.md"})
			if changed != tt.changed || (err == nil) != tt.changed {
				t.Errorf("changed %t, err %v, want changed %t", changed, err, tt.changed)
			}
			want := `POST /contents {"branch":"b","files":[{"operation":"delete","path":"b.md","sha":"s2"}],"message":"m"}`
			if len(f.writes) != 2 || f.writes[1] != want {
				t.Errorf("writes = %q, want a second one: %s", f.writes, want)
			}
		})
	}
}

func TestCommitToMissingBranch(t *testing.T) {
	c, _ := newGiteaFake(t, nil)
	if _, err := c.CommitToBranch(context.Background(), "gone", "m", map[string]string{"a": "b"}, nil); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestClosePullRequest(t *testing.T) {
	tests := map[string]struct {
		get  func(http.ResponseWriter)
		want []string
		err  error
	}{
		"open":    {get: jsonReply(http.StatusOK, `{"number":9,"state":"open"}`), want: []string{`PATCH /pulls/9 {"state":"closed"}`}},
		"closed":  {get: jsonReply(http.StatusOK, `{"number":9,"state":"closed"}`)},
		"unknown": {get: jsonReply(http.StatusNotFound, `{"message":"not found"}`), err: forge.ErrNotFound},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			c, f := newGiteaFake(t, map[string]func(http.ResponseWriter){
				"GET /pulls/9":   tt.get,
				"PATCH /pulls/9": jsonReply(http.StatusCreated, `{}`),
			})
			err := c.ClosePullRequest(context.Background(), 9)
			if !errors.Is(err, tt.err) || (tt.err == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tt.err)
			}
			if !slices.Equal(f.writes, tt.want) {
				t.Errorf("writes = %q, want %q", f.writes, tt.want)
			}
		})
	}
}
