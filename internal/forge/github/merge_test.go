package github

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// results are the errors of a merge that name a cause; a passing failure is none of them.
var results = []error{forge.ErrNotFound, forge.ErrAlreadyMerged, forge.ErrHeadMoved, forge.ErrMergeNotReady}

// Each answer of GitHub to a merge gives the result the port defines (AC-22).
func TestMergeWithCommit(t *testing.T) {
	const (
		clean     = `{"mergeable":true,"head":{"sha":"c0"}}`
		notMerged = `{"message":"Pull Request is not mergeable"}`
	)
	tests := []struct {
		name     string
		status   int
		body     string
		pull     string // the pull request as read again; "" answers 404
		pullCode int    // the status of that read, 200 when 0
		want     error
		refused  string
		plain    bool // a passing failure: none of the results
		noRead   bool // the pull request is not read again
	}{
		{name: "merged by this call", status: http.StatusOK, body: `{"merged":true,"sha":"m0"}`, noRead: true},
		{name: "missing", status: http.StatusNotFound, body: `{"message":"Not Found"}`, want: forge.ErrNotFound},
		{name: "already merged", status: http.StatusMethodNotAllowed, body: notMerged, pull: `{"merged":true,"merged_at":"2026-12-29T10:00:00Z","mergeable":null,"head":{"sha":"c1"}}`, want: forge.ErrAlreadyMerged},
		{name: "head moved", status: http.StatusConflict, body: `{"message":"Head branch was modified. Review and try the merge again."}`, pull: `{"mergeable":null,"head":{"sha":"c1"}}`, want: forge.ErrHeadMoved},
		{name: "head moved, the read trails", status: http.StatusConflict, body: `{"message":"Head branch was modified. Review and try the merge again."}`, pull: clean, want: forge.ErrHeadMoved},
		{name: "state not computed", status: http.StatusMethodNotAllowed, body: notMerged, pull: `{"mergeable":null,"head":{"sha":"c0"}}`, want: forge.ErrMergeNotReady},
		{name: "state computed since", status: http.StatusMethodNotAllowed, body: notMerged, pull: clean, want: forge.ErrMergeNotReady},
		{name: "conflict", status: http.StatusMethodNotAllowed, body: notMerged, pull: `{"mergeable":false,"head":{"sha":"c0"}}`, want: forge.ErrMergeNotReady},
		{name: "the base moved during the merge", status: http.StatusMethodNotAllowed, body: `{"message":"Base branch was modified. Review and try the merge again."}`, pull: clean, want: forge.ErrMergeNotReady},
		{name: "refused by a rule", status: http.StatusMethodNotAllowed, body: `{"message":"Repository rule violations found","errors":["Cannot update this protected ref."]}`, pull: clean, refused: "Repository rule violations found; Cannot update this protected ref."},
		{name: "refused for a missing right", status: http.StatusForbidden, body: `{"message":"Resource not accessible by integration"}`, pull: clean, refused: "Resource not accessible by integration"},
		{name: "rate limit", status: http.StatusForbidden, body: `{"message":"You have exceeded a secondary rate limit."}`, plain: true, noRead: true},
		{name: "rate limit, by its status", status: http.StatusTooManyRequests, body: `{"message":"slow down"}`, plain: true, noRead: true},
		{name: "platform error", status: http.StatusBadGateway, body: "bad gateway", plain: true, noRead: true},
		{name: "the second read fails", status: http.StatusMethodNotAllowed, body: notMerged, pull: `{}`, pullCode: http.StatusInternalServerError, plain: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			routes := map[string]func(http.ResponseWriter, string){"PUT /pulls/3/merge": reply(tt.status, tt.body)}
			if tt.pull != "" {
				code := tt.pullCode
				if code == 0 {
					code = http.StatusOK
				}
				routes["GET /pulls/3"] = reply(code, tt.pull)
			}
			c, f := newFake(t, routes)

			err := c.MergeWithCommit(context.Background(), 3, "c0")

			var refused *forge.MergeRefusedError
			isRefusal := errors.As(err, &refused)
			switch {
			case tt.plain:
				if err == nil || isRefusal || slices.ContainsFunc(results, func(r error) bool { return errors.Is(err, r) }) {
					t.Errorf("err = %v, want a plain error", err)
				}
			case tt.refused != "":
				if !isRefusal || refused.Reason != tt.refused {
					t.Errorf("err = %v, want a refusal: %s", err, tt.refused)
				}
			case !errors.Is(err, tt.want) || isRefusal:
				t.Errorf("err = %v, want %v", err, tt.want)
			}
			if want := []string{`PUT /pulls/3/merge {"merge_method":"merge","sha":"c0"}`}; !slices.Equal(f.writes(), want) {
				t.Errorf("writes = %q, want %q", f.writes(), want)
			}
			if tt.noRead && slices.Contains(f.requests, "GET /pulls/3") {
				t.Error("the pull request was read again, want no read")
			}
		})
	}
}

// Without an expected head GitHub would merge any: nothing is asked.
func TestMergeWithCommitNeedsAHead(t *testing.T) {
	c, f := newFake(t, nil)
	if err := c.MergeWithCommit(context.Background(), 3, ""); err == nil || len(f.requests) != 0 {
		t.Errorf("err = %v, requests = %q; want an error and no request", err, f.requests)
	}
}

// AC-9: GitHub uses the files directly in .github/workflows.
func TestWorkflowFiles(t *testing.T) {
	const dir, ref = "GET /contents/.github/workflows", "GET /git/ref/heads/b"
	head := ok(`{"object":{"sha":"c0"}}`)
	file := func(content string) func(http.ResponseWriter, string) {
		return ok(fmt.Sprintf(`{"type":"file","encoding":"base64","content":%q}`, base64.StdEncoding.EncodeToString([]byte(content))))
	}
	tests := []struct {
		name    string
		routes  map[string]func(http.ResponseWriter, string)
		want    []forge.WorkflowFile
		wantErr error // errors.Is
		fails   bool
	}{
		{
			name: "the files of the directory only",
			routes: map[string]func(http.ResponseWriter, string){
				dir:              ok(`[{"type":"file","name":"lint.yml"},{"type":"file","name":"ci.yaml"},{"type":"file","name":"README.md"},{"type":"dir","name":"old.yaml"}]`),
				dir + "/ci.yaml": file("on: push\n"), dir + "/lint.yml": file("on: pull_request\n"),
			},
			want: []forge.WorkflowFile{{Name: "ci.yaml", Content: "on: push\n"}, {Name: "lint.yml", Content: "on: pull_request\n"}},
		},
		{name: "no directory", routes: map[string]func(http.ResponseWriter, string){ref: head}},
		{name: "a missing branch", wantErr: forge.ErrNotFound, fails: true},
		{name: "a directory that cannot be read", routes: map[string]func(http.ResponseWriter, string){dir: reply(http.StatusInternalServerError, `{}`), ref: head}, fails: true},
		{
			name: "a file that cannot be read",
			routes: map[string]func(http.ResponseWriter, string){
				dir: ok(`[{"type":"file","name":"ci.yaml"}]`), dir + "/ci.yaml": reply(http.StatusInternalServerError, `{}`), ref: head,
			},
			fails: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newFake(t, tt.routes)
			got, err := c.WorkflowFiles(context.Background(), "b")
			if (err != nil) != tt.fails || (tt.wantErr != nil && !errors.Is(err, tt.wantErr)) {
				t.Fatalf("err = %v, want failure %t, %v", err, tt.fails, tt.wantErr)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("workflow files = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// inTurn answers with each reply in turn, and the last one from then on.
func inTurn(replies ...func(http.ResponseWriter, string)) func(http.ResponseWriter, string) {
	i := 0
	return func(w http.ResponseWriter, body string) {
		replies[min(i, len(replies)-1)](w, body)
		i++
	}
}

func TestMergePullRequest(t *testing.T) {
	const (
		clean    = `{"number":3,"state":"open","mergeable":true,"head":{"sha":"c1"}}`
		moved    = `{"number":3,"state":"open","mergeable":null,"head":{"sha":"c2"}}`
		busy     = `{"number":3,"state":"open","mergeable":null,"head":{"sha":"c1"}}`
		conflict = `{"number":3,"state":"open","mergeable":false,"head":{"sha":"c1"}}`
		draft    = `{"number":3,"state":"open","draft":true,"mergeable":null,"head":{"sha":"c1"}}`
		closed   = `{"number":3,"state":"closed","head":{"sha":"c1"}}`
		merged   = `{"number":3,"state":"closed","merged_at":"2026-12-29T10:00:00Z","head":{"sha":"c1"}}`
		noMerge  = `{"message":"Merge commits are not allowed on this repository."}`
		noSquash = `{"message":"Squash merges are not allowed on this repository."}`
	)
	put := func(method string) string {
		return `PUT /pulls/3/merge {"merge_method":"` + method + `","sha":"c1"}`
	}
	all := []string{put("merge"), put("squash"), put("rebase")}
	pulls := func(bodies ...string) func(http.ResponseWriter, string) {
		var replies []func(http.ResponseWriter, string)
		for _, b := range bodies {
			replies = append(replies, ok(b))
		}
		return inTurn(replies...)
	}
	done := ok(`{"merged":true}`)
	tests := []struct {
		name    string
		pull    func(http.ResponseWriter, string)
		merge   func(http.ResponseWriter, string)
		wantErr error
		message string // of the platform, in the error
		writes  []string
	}{
		{name: "merged", pull: pulls(clean), merge: done, writes: all[:1]},
		{name: "only a rebase is allowed", pull: pulls(clean), merge: inTurn(reply(405, noMerge), reply(405, noSquash), done), writes: all},
		{name: "already merged (EC-10)", pull: pulls(merged)},
		{name: "merged by another run meanwhile (EC-10)", pull: pulls(clean, merged), merge: reply(405, `{"message":"Pull Request is not mergeable"}`), writes: all[:1]},
		{name: "the head moved before (EC-13)", pull: pulls(moved), wantErr: forge.ErrHeadMoved},
		{name: "the head moved meanwhile (AC-22)", pull: pulls(clean, moved), merge: reply(409, `{"message":"Head branch was modified. Review and try the merge again."}`), wantErr: forge.ErrHeadMoved, writes: all[:1]},
		{name: "the head moved, not shown yet", pull: pulls(clean), merge: reply(409, `{"message":"Head branch was modified. Review and try the merge again."}`), wantErr: forge.ErrHeadMoved, writes: all[:1]},
		{name: "conflict check running (EC-19)", pull: pulls(busy), wantErr: forge.ErrMergePending},
		{name: "a conflict", pull: pulls(conflict), wantErr: forge.ErrMergePending},
		{name: "a conflict since", pull: pulls(clean, conflict), merge: reply(405, `{"message":"Pull Request is not mergeable"}`), wantErr: forge.ErrMergePending, writes: all[:1]},
		{name: "the base moved meanwhile", pull: pulls(clean), merge: reply(405, `{"message":"Base branch was modified. Review and try the merge again."}`), wantErr: forge.ErrMergePending, writes: all[:1]},
		{name: "another merge runs", pull: pulls(clean), merge: reply(409, `{"message":"Merge already in progress"}`), wantErr: forge.ErrMergePending, writes: all[:1]},
		{name: "a branch protection (EC-5)", pull: pulls(clean), merge: reply(405, `{"message":"At least 1 approving review is required by reviewers with write access."}`), wantErr: forge.ErrMergeRefused, message: "refused: At least 1 approving review is required", writes: all},
		{name: "a protection, and no merge commits", pull: pulls(clean), merge: inTurn(reply(405, noMerge), reply(405, `{"message":"Changes must be made through a pull request."}`)), wantErr: forge.ErrMergeRefused, message: "Merge commits are not allowed on this repository.; Changes must be made through a pull request.", writes: all},
		{name: "a missing permission", pull: pulls(clean), merge: reply(403, `{"message":"Resource not accessible by integration"}`), wantErr: forge.ErrMergeRefused, message: "not accessible by integration", writes: all[:1]},
		{name: "a refusal with details", pull: pulls(clean), merge: reply(422, `{"message":"Validation Failed","errors":["nope"]}`), wantErr: forge.ErrMergeRefused, message: "Validation Failed: nope", writes: all[:1]},
		{name: "a draft", pull: pulls(draft), merge: reply(405, `{"message":"Pull Request is still a draft"}`), wantErr: forge.ErrMergeRefused, message: "still a draft", writes: all},
		{name: "unknown", pull: reply(404, `{}`), wantErr: forge.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, f := newFake(t, map[string]func(http.ResponseWriter, string){"GET /pulls/3": tt.pull, "PUT /pulls/3/merge": tt.merge})

			err := c.MergePullRequest(context.Background(), 3, "c1")

			if !errors.Is(err, tt.wantErr) || (err != nil && !strings.Contains(err.Error(), tt.message)) {
				t.Errorf("err = %v, want %v with %q", err, tt.wantErr, tt.message)
			}
			if got := f.writes(); !slices.Equal(got, tt.writes) {
				t.Errorf("writes = %q, want %q", got, tt.writes)
			}
		})
	}

	// Neither is a refusal of the merge: the error names none.
	for name, routes := range map[string]map[string]func(http.ResponseWriter, string){
		"closed":         {"GET /pulls/3": pulls(closed)},
		"a server error": {"GET /pulls/3": pulls(clean), "PUT /pulls/3/merge": reply(502, `{"message":"boom"}`)},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := newFake(t, routes)
			err := c.MergePullRequest(context.Background(), 3, "c1")
			if err == nil || errors.Is(err, forge.ErrMergeRefused) || errors.Is(err, forge.ErrMergePending) || errors.Is(err, forge.ErrHeadMoved) {
				t.Errorf("err = %v, want an error that is none of the merge's", err)
			}
		})
	}
}

func TestCommit(t *testing.T) {
	c, _ := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /commits/c1":   ok(`{"sha":"c1","parents":[{"sha":"c0"}],"files":[{"filename":"new","previous_filename":"old"}]}`),
		"GET /commits/main": ok(`{"sha":"c1"}`),
		"GET /commits/gone": reply(http.StatusUnprocessableEntity, `{"message":"No commit found for SHA: gone"}`),
	})
	got, err := c.Commit(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	if got.SHA != "c1" || !slices.Equal(got.Parents, []string{"c0"}) || !slices.Equal(got.Changed.Paths(), []string{"new", "old"}) || !got.Changed.Complete {
		t.Errorf("commit = %+v", got)
	}
	for _, ref := range []string{"main", "gone"} {
		if _, err := c.Commit(context.Background(), ref); !errors.Is(err, forge.ErrNotFound) {
			t.Errorf("commit %s: %v, want ErrNotFound", ref, err)
		}
	}
}

// GitHub gives a commit's files page after page, and stops at 3000.
func TestCommitReadsEveryPageOfFiles(t *testing.T) {
	for _, tt := range []struct {
		files    int
		complete bool
	}{{pageSize + 1, true}, {commitFilesLimit, false}} {
		t.Run(fmt.Sprintf("%d files", tt.files), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var page int
				_, _ = fmt.Sscan(r.URL.Query().Get("page"), &page)
				var files []string
				for i := (page - 1) * pageSize; i < min(page*pageSize, tt.files); i++ {
					files = append(files, fmt.Sprintf(`{"filename":"f%d"}`, i))
				}
				_, _ = fmt.Fprintf(w, `{"sha":"c1","parents":[{"sha":"c0"}],"files":[%s]}`, strings.Join(files, ","))
			}))
			defer srv.Close()
			c, _ := newFake(t, nil)
			c.api = srv.URL

			got, err := c.Commit(context.Background(), "c1")

			if err != nil || len(got.Changed.Files) != tt.files || got.Changed.Complete != tt.complete || len(got.Parents) != 1 {
				t.Errorf("%d files, complete %t, parents %q, %v; want %d, %t, one parent", len(got.Changed.Files), got.Changed.Complete, got.Parents, err, tt.files, tt.complete)
			}
		})
	}
}
