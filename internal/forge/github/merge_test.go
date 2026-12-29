package github

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// results are the errors of a merge that name a cause; a passing failure is none of them.
var results = []error{forge.ErrNotFound, forge.ErrAlreadyMerged, forge.ErrHeadMoved, forge.ErrMergeNotReady}

// Each answer of GitHub to a merge gives the result the port defines (AC-22).
func TestMergePullRequest(t *testing.T) {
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
		{name: "already merged", status: http.StatusMethodNotAllowed, body: notMerged, pull: `{"merged":true,"mergeable":null,"head":{"sha":"c1"}}`, want: forge.ErrAlreadyMerged},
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

			err := c.MergePullRequest(context.Background(), 3, "c0")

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
func TestMergePullRequestNeedsAHead(t *testing.T) {
	c, f := newFake(t, nil)
	if err := c.MergePullRequest(context.Background(), 3, ""); err == nil || len(f.requests) != 0 {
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
