package github

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestListLineComments(t *testing.T) {
	c, _ := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /pulls/3/comments": ok(`[
			{"id":10,"user":{"login":"dev"},"body":"/ai ask why?","path":"a.go","line":12,"diff_hunk":"@@ -1 +1 @@","html_url":"https://github.com/o/r/pull/3#discussion_r10","created_at":"2026-12-01T10:00:00Z"},
			{"id":11,"user":{"login":"ai-bot"},"body":"because","path":"a.go","line":12,"in_reply_to_id":10},
			{"id":12,"user":{"login":"dev"},"body":"range","path":"b.go","line":9,"start_line":5},
			{"id":13,"user":{"login":"dev"},"body":"outdated","path":"c.go","line":null,"original_line":4,"original_start_line":4},
			{"id":14,"user":{"login":"dev"},"body":"whole file","path":"d.go","subject_type":"file"}]`),
	})
	got, err := c.ListLineComments(context.Background(), 3)
	if err != nil {
		t.Fatal(err)
	}
	want := []forge.LineComment{
		{ID: 10, Author: "dev", Body: "/ai ask why?", Path: "a.go", Line: 12, DiffHunk: "@@ -1 +1 @@", ThreadID: 10, URL: "https://github.com/o/r/pull/3#discussion_r10", CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)},
		{ID: 11, Author: "ai-bot", Body: "because", Path: "a.go", Line: 12, ThreadID: 10},
		{ID: 12, Author: "dev", Body: "range", Path: "b.go", Line: 9, StartLine: 5, ThreadID: 12},
		{ID: 13, Author: "dev", Body: "outdated", Path: "c.go", Line: 4, ThreadID: 13, Outdated: true},
		{ID: 14, Author: "dev", Body: "whole file", Path: "d.go", ThreadID: 14},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("line comments:\n got %+v\nwant %+v", got, want)
	}
}

func TestReplyEditAndDeleteInAThread(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"POST /pulls/3/comments/10/replies": ok(`{"id":20,"user":{"login":"ai-bot"},"body":"hi","path":"a.go","line":12,"in_reply_to_id":10}`),
		"PATCH /pulls/comments/20":          ok(`{}`),
		"DELETE /pulls/comments/20":         reply(http.StatusNoContent, ""),
	})
	ctx := context.Background()
	if !c.CanReplyInThread() {
		t.Error("CanReplyInThread = false, want true")
	}
	got, err := c.ReplyInThread(ctx, 3, 10, "hi")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 20 || got.ThreadID != 10 {
		t.Errorf("reply = %+v, want id 20 in thread 10", got)
	}
	if err := c.EditLineComment(ctx, 20, "edited"); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteLineComment(ctx, 20); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`POST /pulls/3/comments/10/replies {"body":"hi"}`,
		`PATCH /pulls/comments/20 {"body":"edited"}`,
		`DELETE /pulls/comments/20`,
	}
	if got := f.writes(); !slices.Equal(got, want) {
		t.Errorf("writes = %q, want %q", got, want)
	}
}

func TestReplyInAnUnknownThreadIsNotFound(t *testing.T) {
	c, _ := newFake(t, nil)
	if _, err := c.ReplyInThread(context.Background(), 3, 99, "hi"); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("reply in an unknown thread: got %v, want ErrNotFound", err)
	}
}
