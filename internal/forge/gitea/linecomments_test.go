package gitea

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

const (
	reviewsJSON = `[{"id":1,"state":"COMMENT","user":{"login":"dev"}},{"id":2,"state":"PENDING","user":{"login":"dev"}},{"id":3,"state":"COMMENT","user":{"login":"dev"}}]`
	review1JSON = `[{"id":30,"body":"/ai ask why?","path":"a.go","position":12,"diff_hunk":"@@ -1 +1 @@","user":{"login":"dev"},"html_url":"http://g/o/r/pulls/3#issuecomment-30","created_at":"2026-12-01T10:00:00Z"},
		{"id":31,"body":"old side","path":"b.go","position":-4,"user":{"login":"dev"}}]`
	review3JSON = `[{"id":32,"body":"again","path":"a.go","position":12,"user":{"login":"dev"}},
		{"id":33,"body":"moved","path":"c.go","position":0,"original_position":7,"commit_id":"bbb","original_commit_id":"aaa","user":{"login":"dev"}}]`
)

// lineServer answers the review endpoints of pull request 3 and records the writes.
func lineServer(t *testing.T, writes *[]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/repos/o/r")
		if r.Method != http.MethodGet {
			*writes = append(*writes, strings.TrimSpace(r.Method+" "+path+" "+string(raw)))
		}
		if p := r.URL.Query().Get("page"); p != "" && p != "1" {
			_, _ = fmt.Fprint(w, "[]")
			return
		}
		switch r.Method + " " + path {
		case "GET /pulls/3/reviews":
			_, _ = fmt.Fprint(w, reviewsJSON)
		case "GET /pulls/3/reviews/1/comments":
			_, _ = fmt.Fprint(w, review1JSON)
		case "GET /pulls/3/reviews/3/comments":
			_, _ = fmt.Fprint(w, review3JSON)
		case "GET /pulls/3/reviews/4/comments":
			_, _ = fmt.Fprint(w, `[{"id":40,"body":"reply","path":"a.go","position":12,"user":{"login":"ai-bot"}}]`)
		case "POST /pulls/3/reviews":
			_, _ = fmt.Fprint(w, `{"id":4,"state":"COMMENT"}`)
		case "PATCH /issues/comments/40", "DELETE /issues/comments/40":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestListLineComments(t *testing.T) {
	var writes []string
	c := lineServer(t, &writes)
	got, err := c.ListLineComments(context.Background(), 3)
	if err != nil {
		t.Fatal(err)
	}
	want := []forge.LineComment{
		{ID: 30, Author: "dev", Body: "/ai ask why?", Path: "a.go", Line: 12, DiffHunk: "@@ -1 +1 @@", ThreadID: 30, URL: "http://g/o/r/pulls/3#issuecomment-30", CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)},
		{ID: 31, Author: "dev", Body: "old side", Path: "b.go", Line: 4, ThreadID: 31},
		{ID: 32, Author: "dev", Body: "again", Path: "a.go", Line: 12, ThreadID: 30},
		{ID: 33, Author: "dev", Body: "moved", Path: "c.go", Line: 7, ThreadID: 33, Outdated: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("line comments (the pending review left out, same file and line one thread):\n got %+v\nwant %+v", got, want)
	}
}

func TestGiteaAnswersInTheConversationUntilTheSpikeSaysOtherwise(t *testing.T) {
	var writes []string
	c := lineServer(t, &writes)
	if c.CanReplyInThread() {
		t.Error("CanReplyInThread = true, want false until the live suite shows thread replies work")
	}
}

func TestReplyInThreadCommentsOnTheLineOfTheThread(t *testing.T) {
	var writes []string
	c := lineServer(t, &writes)
	ctx := context.Background()
	got, err := c.ReplyInThread(ctx, 3, 30, "answer")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 40 {
		t.Errorf("reply = %+v, want id 40", got)
	}
	want := []string{`POST /pulls/3/reviews {"comments":[{"body":"answer","new_position":12,"path":"a.go"}],"event":"COMMENT"}`}
	if !reflect.DeepEqual(writes, want) {
		t.Errorf("writes = %q, want %q", writes, want)
	}

	if err := c.EditLineComment(ctx, 40, "edited"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteLineComment(ctx, 40); err != nil {
		t.Fatal(err)
	}
	if _, err := c.ReplyInThread(ctx, 3, 99, "x"); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("reply in an unknown thread: got %v, want ErrNotFound", err)
	}
}
