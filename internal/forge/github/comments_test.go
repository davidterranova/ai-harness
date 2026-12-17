package github

import (
	"context"
	"net/http"
	"reflect"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestCommentsSinceNamesTheIssueOrPullRequest(t *testing.T) {
	created := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name    string
		items   string
		want    []forge.Comment
		wantErr bool
	}{
		{
			// GitHub links a pull request's conversation comments to it as an issue.
			name: "on an issue and on a pull request",
			items: `[{"id":1,"body":"on an issue","user":{"login":"dev"},"issue_url":"https://api.github.com/repos/o/r/issues/12","created_at":"2026-12-01T11:00:00+01:00","updated_at":"2026-12-02T10:00:00Z"},
				{"id":2,"body":"on a pull request","user":{"login":"dev"},"issue_url":"https://api.github.com/repos/o/r/issues/5","created_at":"2026-12-01T10:00:00Z"}]`,
			want: []forge.Comment{
				{ID: 1, Author: "dev", Body: "on an issue", Number: 12, CreatedAt: created},
				{ID: 2, Author: "dev", Body: "on a pull request", Number: 5, CreatedAt: created},
			},
		},
		{
			name:    "without a link",
			items:   `[{"id":3,"body":"lost","user":{"login":"dev"},"created_at":"2026-12-01T10:00:00Z"}]`,
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newFake(t, map[string]func(http.ResponseWriter, string){"GET /issues/comments": ok(tc.items)})

			got, err := c.CommentsSince(context.Background(), created)

			if tc.wantErr {
				if err == nil {
					t.Fatalf("got %+v, want an error", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("comments:\n got %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestCommentAndListCommentsNameTheIssue(t *testing.T) {
	const item = `{"id":7,"body":"hi","user":{"login":"ai-bot"},"issue_url":"https://api.github.com/repos/o/r/issues/12","created_at":"2026-12-01T10:00:00Z"}`
	c, _ := newFake(t, map[string]func(http.ResponseWriter, string){
		"POST /issues/12/comments": ok(item),
		"GET /issues/12/comments":  ok("[" + item + "]"),
	})
	ctx := context.Background()
	want := forge.Comment{ID: 7, Author: "ai-bot", Body: "hi", Number: 12, CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}

	made, err := c.Comment(ctx, 12, "hi")
	if err != nil {
		t.Fatal(err)
	}
	list, err := c.ListComments(ctx, 12)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(made, want) {
		t.Errorf("Comment = %+v, want %+v", made, want)
	}
	if !reflect.DeepEqual(list, []forge.Comment{want}) {
		t.Errorf("ListComments = %+v, want [%+v]", list, want)
	}
}
