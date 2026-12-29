package gitea

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// results are the errors of a merge that name a cause; a passing failure is none of them.
var results = []error{forge.ErrNotFound, forge.ErrAlreadyMerged, forge.ErrHeadMoved, forge.ErrMergeNotReady}

// Each answer of Gitea to a merge gives the result the port defines (AC-22).
func TestMergePullRequest(t *testing.T) {
	const (
		clean    = `{"mergeable":true,"head":{"sha":"c0"}}`
		conflict = `{"mergeable":false,"head":{"sha":"c0"}}`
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
		{name: "merged by this call", status: http.StatusOK, noRead: true},
		{name: "missing", status: http.StatusNotFound, body: `{"message":"not found"}`, want: forge.ErrNotFound},
		{name: "already merged", status: http.StatusMethodNotAllowed, pull: `{"merged":true,"head":{"sha":"c1"}}`, want: forge.ErrAlreadyMerged},
		{name: "head moved", status: http.StatusConflict, body: `{"message":"head out of date"}`, pull: `{"mergeable":true,"head":{"sha":"c1"}}`, want: forge.ErrHeadMoved},
		{name: "head moved, the read trails", status: http.StatusConflict, body: `{"message":"head out of date"}`, pull: clean, want: forge.ErrHeadMoved},
		{name: "conflict, or a check that runs", status: http.StatusMethodNotAllowed, body: `{"message":"Please try again later"}`, pull: conflict, want: forge.ErrMergeNotReady},
		{name: "the check ended since", status: http.StatusMethodNotAllowed, body: `{"message":"Please try again later"}`, pull: clean, want: forge.ErrMergeNotReady},
		{name: "the base moved during the merge", status: http.StatusConflict, body: `{"message":"merge push out of date"}`, pull: clean, want: forge.ErrMergeNotReady},
		{name: "work in progress", status: http.StatusMethodNotAllowed, body: `{"message":"Work in progress PRs cannot be merged"}`, pull: `{"title":"WIP: x","mergeable":false,"head":{"sha":"c0"}}`, want: forge.ErrMergeNotReady},
		{name: "refused", status: http.StatusMethodNotAllowed, body: `{"message":"User not allowed to merge PR"}`, pull: clean, refused: "User not allowed to merge PR"},
		{name: "refused without a message", status: http.StatusMethodNotAllowed, pull: clean, refused: "HTTP 405"},
		{name: "rate limit", status: http.StatusTooManyRequests, body: `{"message":"slow down"}`, plain: true, noRead: true},
		{name: "platform error", status: http.StatusBadGateway, body: "bad gateway", plain: true, noRead: true},
		{name: "the second read fails", status: http.StatusMethodNotAllowed, pull: `{}`, pullCode: http.StatusInternalServerError, plain: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reads := 0
			routes := map[string]func(http.ResponseWriter){"POST /pulls/3/merge": jsonReply(tt.status, tt.body)}
			if tt.pull != "" {
				code := tt.pullCode
				if code == 0 {
					code = http.StatusOK
				}
				routes["GET /pulls/3"] = func(w http.ResponseWriter) {
					reads++
					jsonReply(code, tt.pull)(w)
				}
			}
			c, f := newGiteaFake(t, routes)

			err := c.MergePullRequest(context.Background(), 3, "c0")

			checkMergeResult(t, err, tt.want, tt.refused, tt.plain)
			if want := []string{`POST /pulls/3/merge {"Do":"merge","delete_branch_after_merge":false,"head_commit_id":"c0"}`}; !slices.Equal(f.writes, want) {
				t.Errorf("writes = %q, want %q", f.writes, want)
			}
			if tt.noRead && reads != 0 {
				t.Errorf("the pull request was read %d times again, want none", reads)
			}
		})
	}
}

// checkMergeResult checks the error of a merge: want, a refusal with its reason, a passing failure
// that is none of the results, or none.
func checkMergeResult(t *testing.T, err, want error, reason string, plain bool) {
	t.Helper()
	var refused *forge.MergeRefusedError
	isRefusal := errors.As(err, &refused)
	switch {
	case plain:
		if err == nil || isRefusal || slices.ContainsFunc(results, func(r error) bool { return errors.Is(err, r) }) {
			t.Errorf("err = %v, want a plain error", err)
		}
	case reason != "":
		if !isRefusal || refused.Reason != reason {
			t.Errorf("err = %v, want a refusal: %s", err, reason)
		}
	case !errors.Is(err, want) || isRefusal:
		t.Errorf("err = %v, want %v", err, want)
	}
}

// Without an expected head Gitea would merge any: nothing is asked.
func TestMergePullRequestNeedsAHead(t *testing.T) {
	c, f := newGiteaFake(t, nil)
	if err := c.MergePullRequest(context.Background(), 3, ""); err == nil || len(f.writes) != 0 {
		t.Errorf("err = %v, writes = %q; want an error and no write", err, f.writes)
	}
}

// AC-9: Gitea uses the first of its two directories that the branch has, subdirectories included.
func TestWorkflowFiles(t *testing.T) {
	const branch = "GET /branches/b"
	head := jsonReply(http.StatusOK, `{"commit":{"id":"c0"}}`)
	tests := []struct {
		name    string
		routes  map[string]func(http.ResponseWriter)
		want    []forge.WorkflowFile
		wantErr error // errors.Is
		fails   bool
	}{
		{
			name: "the first directory, with a subdirectory",
			routes: map[string]func(http.ResponseWriter){
				"GET /contents/.gitea/workflows":             jsonReply(http.StatusOK, `[{"type":"dir","path":".gitea/workflows/sub"},{"type":"file","path":".gitea/workflows/ci.yaml"},{"type":"file","path":".gitea/workflows/README.md"}]`),
				"GET /contents/.gitea/workflows/sub":         jsonReply(http.StatusOK, `[{"type":"file","path":".gitea/workflows/sub/a.yml"}]`),
				"GET /contents/.gitea/workflows/ci.yaml":     fileReply("on: push\n", "s1"),
				"GET /contents/.gitea/workflows/sub/a.yml":   fileReply("on: pull_request\n", "s2"),
				"GET /contents/.github/workflows":            jsonReply(http.StatusOK, `[{"type":"file","path":".github/workflows/other.yaml"}]`),
				"GET /contents/.github/workflows/other.yaml": fileReply("on: push\n", "s3"),
			},
			want: []forge.WorkflowFile{{Name: "ci.yaml", Content: "on: push\n"}, {Name: "sub/a.yml", Content: "on: pull_request\n"}},
		},
		{
			name: "the second directory",
			routes: map[string]func(http.ResponseWriter){
				"GET /contents/.github/workflows":            jsonReply(http.StatusOK, `[{"type":"file","path":".github/workflows/other.yaml"}]`),
				"GET /contents/.github/workflows/other.yaml": fileReply("on: push\n", "s3"),
			},
			want: []forge.WorkflowFile{{Name: "other.yaml", Content: "on: push\n"}},
		},
		{name: "no directory", routes: map[string]func(http.ResponseWriter){branch: head}},
		{name: "a missing branch", wantErr: forge.ErrNotFound, fails: true},
		{
			name: "a directory that cannot be read",
			routes: map[string]func(http.ResponseWriter){
				"GET /contents/.gitea/workflows": jsonReply(http.StatusInternalServerError, `{}`), branch: head,
			},
			fails: true,
		},
		{
			name: "a file that cannot be read",
			routes: map[string]func(http.ResponseWriter){
				"GET /contents/.gitea/workflows":         jsonReply(http.StatusOK, `[{"type":"file","path":".gitea/workflows/ci.yaml"}]`),
				"GET /contents/.gitea/workflows/ci.yaml": jsonReply(http.StatusInternalServerError, `{}`), branch: head,
			},
			fails: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newGiteaFake(t, tt.routes)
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
