package github

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestBranchHead(t *testing.T) {
	c, _ := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /git/ref/heads/feature/5-x": ok(`{"object":{"sha":"c0"}}`),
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
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /git/ref/heads/feature/5-x":         ok(`{"object":{"sha":"c0"}}`),
		"GET /compare/feature/7-y...feature/5-x": ok(`{"status":"behind","ahead_by":0,"behind_by":3}`),
		"GET /compare/feature/8-z...feature/5-x": ok(`{"status":"diverged","ahead_by":2,"behind_by":1}`),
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
	if w := f.writes(); len(w) != 0 {
		t.Errorf("writes %q, want none", w)
	}
}

func TestCreateBranchWritesOneCommitThenTheRef(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /git/ref/heads/main":        ok(`{"object":{"sha":"c0"}}`),
		"GET /git/commits/c0":            ok(`{"tree":{"sha":"t0"}}`),
		"GET /contents/.ai-harness/p.md": reply(http.StatusNotFound, `{"message":"Not Found"}`),
		"POST /git/trees":                reply(http.StatusCreated, `{"sha":"t1"}`),
		"POST /git/commits":              reply(http.StatusCreated, `{"sha":"c1"}`),
		"POST /git/refs":                 reply(http.StatusCreated, `{}`),
	})
	err := c.CreateBranch(context.Background(), "main", "feature/5-x", "chore: plan", map[string]string{".ai-harness/p.md": "plan\n"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		`POST /git/trees {"base_tree":"t0","tree":[{"content":"plan\n","mode":"100644","path":".ai-harness/p.md","type":"blob"}]}`,
		`POST /git/commits {"message":"chore: plan","parents":["c0"],"tree":"t1"}`,
		`POST /git/refs {"ref":"refs/heads/feature/5-x","sha":"c1"}`,
	}
	if got := f.writes(); !slices.Equal(got, want) {
		t.Errorf("writes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCreateBranchThatExists(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /git/ref/heads/feature/5-x": ok(`{"object":{"sha":"c9"}}`),
	})
	err := c.CreateBranch(context.Background(), "main", "feature/5-x", "m", map[string]string{"a": "b"})
	if !errors.Is(err, forge.ErrExists) || len(f.writes()) != 0 {
		t.Errorf("err = %v, writes %q: want ErrExists and nothing written", err, f.writes())
	}
}

func TestCreateBranchLosingTheRaceIsErrExists(t *testing.T) {
	c, _ := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /git/ref/heads/main": ok(`{"object":{"sha":"c0"}}`),
		"GET /git/commits/c0":     ok(`{"tree":{"sha":"t0"}}`),
		"POST /git/trees":         reply(http.StatusCreated, `{"sha":"t1"}`),
		"POST /git/commits":       reply(http.StatusCreated, `{"sha":"c1"}`),
		"POST /git/refs":          reply(http.StatusUnprocessableEntity, `{"message":"Reference already exists"}`),
	})
	err := c.CreateBranch(context.Background(), "main", "b", "m", map[string]string{"a": "b"})
	if !errors.Is(err, forge.ErrExists) {
		t.Errorf("err = %v, want ErrExists", err)
	}
}

func TestCommitToBranchWritesAndDeletesInOneCommit(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /git/ref/heads/feature/5-x":    ok(`{"object":{"sha":"c0"}}`),
		"GET /git/commits/c0":               ok(`{"tree":{"sha":"t0"}}`),
		"GET /contents/old.md":              ok(`{"type":"file","encoding":"base64","sha":"s1","content":"` + b64("old\n") + `"}`),
		"GET /contents/gone.md":             reply(http.StatusNotFound, `{"message":"Not Found"}`),
		"POST /git/trees":                   reply(http.StatusCreated, `{"sha":"t1"}`),
		"POST /git/commits":                 reply(http.StatusCreated, `{"sha":"c1"}`),
		"PATCH /git/refs/heads/feature/5-x": ok(`{}`),
	})
	changed, err := c.CommitToBranch(context.Background(), "feature/5-x", "chore: drop", nil, []string{"old.md", "gone.md"})
	if err != nil || !changed {
		t.Fatalf("changed %t, err %v", changed, err)
	}
	want := []string{
		`POST /git/trees {"base_tree":"t0","tree":[{"mode":"100644","path":"old.md","sha":null,"type":"blob"}]}`,
		`POST /git/commits {"message":"chore: drop","parents":["c0"],"tree":"t1"}`,
		`PATCH /git/refs/heads/feature/5-x {"force":false,"sha":"c1"}`,
	}
	if got := f.writes(); !slices.Equal(got, want) {
		t.Errorf("writes:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestCommitToBranchWithNothingToChange(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /git/ref/heads/b":  ok(`{"object":{"sha":"c0"}}`),
		"GET /contents/old.md":  reply(http.StatusNotFound, `{"message":"Not Found"}`),
		"GET /contents/same.md": ok(`{"type":"file","content":"` + b64("x") + `"}`),
	})
	changed, err := c.CommitToBranch(context.Background(), "b", "m", map[string]string{"same.md": "x"}, []string{"old.md"})
	if err != nil || changed || len(f.writes()) != 0 {
		t.Errorf("changed %t, err %v, writes %q: want nothing", changed, err, f.writes())
	}
}

// Another job deletes the file and moves the branch between the lookup and the update of the ref:
// GitHub refuses the update as not a fast-forward.
func TestCommitToBranchWhenTheRemovalWasAlreadyDone(t *testing.T) {
	tests := []struct {
		name          string
		write         map[string]string
		deletedByElse bool // the branch has moved to a commit without the file once the update is refused
		wantChanged   bool
		wantErr       bool
	}{
		{name: "only the removal", deletedByElse: true},
		{name: "the writes are kept", write: map[string]string{"new.md": "new\n"}, deletedByElse: true, wantChanged: true},
		{name: "the file is still there", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			routes := map[string]func(http.ResponseWriter, string){
				"GET /git/ref/heads/feature/5-x": ok(`{"object":{"sha":"c0"}}`),
				"GET /git/commits/c0":            ok(`{"tree":{"sha":"t0"}}`),
				"GET /git/commits/c2":            ok(`{"tree":{"sha":"t2"}}`),
				"GET /contents/docs/plans/x.md":  ok(`{"type":"file","encoding":"base64","sha":"s1","content":"` + b64("plan\n") + `"}`),
				"POST /git/trees":                reply(http.StatusCreated, `{"sha":"t1"}`),
				"POST /git/commits":              reply(http.StatusCreated, `{"sha":"c1"}`),
			}
			c, f := newFake(t, routes)
			refused, moved := false, 0
			routes["PATCH /git/refs/heads/feature/5-x"] = func(w http.ResponseWriter, body string) {
				if refused && tt.deletedByElse {
					moved++
					ok(`{}`)(w, body)
					return
				}
				refused = true
				if tt.deletedByElse {
					routes["GET /git/ref/heads/feature/5-x"] = ok(`{"object":{"sha":"c2"}}`)
					delete(routes, "GET /contents/docs/plans/x.md")
				}
				reply(http.StatusUnprocessableEntity, `{"message":"Update is not a fast forward"}`)(w, body)
			}
			changed, err := c.CommitToBranch(context.Background(), "feature/5-x", "chore: drop", tt.write, []string{"docs/plans/x.md"})
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, want an error: %t", err, tt.wantErr)
			}
			if changed != tt.wantChanged {
				t.Errorf("changed = %t, want %t", changed, tt.wantChanged)
			}
			if tt.wantChanged && (moved != 1 || !strings.Contains(strings.Join(f.writes(), "\n"), `"path":"new.md"`)) {
				t.Errorf("writes = %q, want new.md on the branch", f.writes())
			}
		})
	}
}

// GitHub answers the update of the ref with a 500: the removal counts as done only when the file is gone.
func TestCommitToBranchLooksAgainAfterAServerError(t *testing.T) {
	tests := []struct {
		name     string
		fileGone bool // the file is gone once the update has failed
		wantErr  bool
	}{
		{name: "the file is gone", fileGone: true},
		{name: "the file is still there", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			routes := map[string]func(http.ResponseWriter, string){
				"GET /git/ref/heads/b": ok(`{"object":{"sha":"c0"}}`),
				"GET /git/commits/c0":  ok(`{"tree":{"sha":"t0"}}`),
				"GET /contents/x.md":   ok(`{"type":"file","encoding":"base64","sha":"s1","content":"` + b64("plan\n") + `"}`),
				"POST /git/trees":      reply(http.StatusCreated, `{"sha":"t1"}`),
				"POST /git/commits":    reply(http.StatusCreated, `{"sha":"c1"}`),
			}
			c, _ := newFake(t, routes)
			updates := 0
			routes["PATCH /git/refs/heads/b"] = func(w http.ResponseWriter, body string) {
				updates++
				if tt.fileGone {
					routes["GET /git/ref/heads/b"] = ok(`{"object":{"sha":"c2"}}`)
					delete(routes, "GET /contents/x.md")
				}
				reply(http.StatusInternalServerError, `{"message":"update failed"}`)(w, body)
			}
			changed, err := c.CommitToBranch(context.Background(), "b", "m", nil, []string{"x.md"})
			if changed || (err != nil) != tt.wantErr {
				t.Errorf("changed %t, err %v, want no change and an error: %t", changed, err, tt.wantErr)
			}
			if tt.wantErr && (err == nil || !strings.Contains(err.Error(), "update failed")) {
				t.Errorf("err = %v, want GitHub's own message", err)
			}
			if updates != 1 {
				t.Errorf("%d updates of the ref, want one try", updates)
			}
		})
	}
}

// The branch moves right after its head was read, and the new commit lacks the file: the files are read
// at the head the commit is built on, so the refused update is seen as a removal already done, and the
// write is made on the new head.
func TestCommitToBranchReadsTheFilesAtTheHead(t *testing.T) {
	head := "c0"
	var parents []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/o/r/git/ref/heads/b", func(w http.ResponseWriter, r *http.Request) {
		ok(`{"object":{"sha":"`+head+`"}}`)(w, "")
		head = "c2"
	})
	mux.HandleFunc("GET /repos/o/r/contents/{path}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("path") == "x.md" && r.URL.Query().Get("ref") == "c0" {
			ok(`{"type":"file","encoding":"base64","sha":"s1","content":"`+b64("plan\n")+`"}`)(w, "")
			return
		}
		reply(http.StatusNotFound, `{"message":"Not Found"}`)(w, "")
	})
	mux.HandleFunc("GET /repos/o/r/git/commits/{sha}", func(w http.ResponseWriter, r *http.Request) {
		parents = append(parents, r.PathValue("sha"))
		ok(`{"tree":{"sha":"t"}}`)(w, "")
	})
	mux.HandleFunc("POST /repos/o/r/git/trees", func(w http.ResponseWriter, _ *http.Request) {
		reply(http.StatusCreated, `{"sha":"t1"}`)(w, "")
	})
	mux.HandleFunc("POST /repos/o/r/git/commits", func(w http.ResponseWriter, _ *http.Request) {
		reply(http.StatusCreated, `{"sha":"c3"}`)(w, "")
	})
	mux.HandleFunc("PATCH /repos/o/r/git/refs/heads/b", func(w http.ResponseWriter, _ *http.Request) {
		if parents[len(parents)-1] != "c2" {
			reply(http.StatusUnprocessableEntity, `{"message":"Update is not a fast forward"}`)(w, "")
			return
		}
		ok(`{}`)(w, "")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c, _ := newFake(t, nil)
	c.api = srv.URL

	changed, err := c.CommitToBranch(context.Background(), "b", "m", map[string]string{"new.md": "new\n"}, []string{"x.md"})
	if err != nil || !changed {
		t.Fatalf("changed %t, err %v, want the write committed", changed, err)
	}
	if !slices.Equal(parents, []string{"c0", "c2"}) {
		t.Errorf("commits were built on %q, want c0 then c2", parents)
	}
}

func TestCommitToMissingBranch(t *testing.T) {
	c, _ := newFake(t, nil)
	if _, err := c.CommitToBranch(context.Background(), "gone", "m", map[string]string{"a": "b"}, nil); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestClosePullRequest(t *testing.T) {
	tests := map[string]struct {
		state  string
		status int
		want   []string
		err    error
	}{
		"open":    {state: "open", status: http.StatusOK, want: []string{`PATCH /pulls/9 {"state":"closed"}`}},
		"closed":  {state: "closed", status: http.StatusOK},
		"unknown": {status: http.StatusNotFound, err: forge.ErrNotFound},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			body := `{"number":9,"state":"` + tt.state + `"}`
			if tt.status != http.StatusOK {
				body = `{"message":"Not Found"}`
			}
			c, f := newFake(t, map[string]func(http.ResponseWriter, string){
				"GET /pulls/9":   reply(tt.status, body),
				"PATCH /pulls/9": ok(`{}`),
			})
			err := c.ClosePullRequest(context.Background(), 9)
			if !errors.Is(err, tt.err) || (tt.err == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tt.err)
			}
			if got := f.writes(); !slices.Equal(got, tt.want) {
				t.Errorf("writes = %q, want %q", got, tt.want)
			}
		})
	}
}
