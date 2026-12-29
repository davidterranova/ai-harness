package gitea

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// inTurn answers with each reply in turn, and the last one from then on.
func inTurn(replies ...func(http.ResponseWriter)) func(http.ResponseWriter) {
	i := 0
	return func(w http.ResponseWriter) {
		replies[min(i, len(replies)-1)](w)
		i++
	}
}

func TestMergePullRequest(t *testing.T) {
	const (
		clean   = `{"number":3,"title":"x","state":"open","mergeable":true,"head":{"sha":"c1"}}`
		moved   = `{"number":3,"title":"x","state":"open","mergeable":true,"head":{"sha":"c2"}}`
		busy    = `{"number":3,"title":"x","state":"open","mergeable":false,"head":{"sha":"c1"}}`
		wip     = `{"number":3,"title":"WIP: x","state":"open","mergeable":false,"head":{"sha":"c1"}}`
		closed  = `{"number":3,"title":"x","state":"closed","head":{"sha":"c1"}}`
		merged  = `{"number":3,"title":"x","state":"closed","merged":true,"head":{"sha":"c1"}}`
		noStyle = `{"message":"merge is not allowed an allowed merge style for this repository"}`
	)
	do := func(method string) string {
		return `POST /pulls/3/merge {"Do":"` + method + `","force_merge":false,"head_commit_id":"c1"}`
	}
	all := []string{do("merge"), do("squash"), do("rebase")}
	pulls := func(bodies ...string) func(http.ResponseWriter) {
		var replies []func(http.ResponseWriter)
		for _, b := range bodies {
			replies = append(replies, jsonReply(http.StatusOK, b))
		}
		return inTurn(replies...)
	}
	done := jsonReply(http.StatusOK, "")
	tests := []struct {
		name    string
		pull    func(http.ResponseWriter)
		merge   func(http.ResponseWriter)
		wantErr error
		message string // of the platform, in the error
		writes  []string
	}{
		{name: "merged", pull: pulls(clean), merge: done, writes: all[:1]},
		{name: "a merge commit is not allowed", pull: pulls(clean), merge: inTurn(jsonReply(405, noStyle), done), writes: all[:2]},
		{name: "already merged (EC-10)", pull: pulls(merged)},
		{name: "merged by another run meanwhile (EC-10)", pull: pulls(clean, merged), merge: jsonReply(405, ""), writes: all[:1]},
		{name: "the head moved before (EC-13)", pull: pulls(moved), wantErr: forge.ErrHeadMoved},
		{name: "the head moved meanwhile (AC-22)", pull: pulls(clean, moved), merge: jsonReply(409, `{"message":"head out of date"}`), wantErr: forge.ErrHeadMoved, writes: all[:1]},
		{name: "the head moved, not shown yet", pull: pulls(clean), merge: jsonReply(409, `{"message":"head out of date"}`), wantErr: forge.ErrHeadMoved, writes: all[:1]},
		{name: "conflict check running (EC-19)", pull: pulls(busy), wantErr: forge.ErrMergePending},
		{name: "conflict check started meanwhile", pull: pulls(clean, busy), merge: jsonReply(405, `{"message":"Please try again later"}`), wantErr: forge.ErrMergePending, writes: all[:1]},
		{name: "conflict check over again", pull: pulls(clean), merge: jsonReply(405, `{"message":"Please try again later"}`), wantErr: forge.ErrMergePending, writes: all[:1]},
		{name: "the base moved meanwhile", pull: pulls(clean), merge: jsonReply(409, `{"message":"merge push out of date"}`), wantErr: forge.ErrMergePending, writes: all[:1]},
		{name: "a conflict found by the merge", pull: pulls(clean), merge: jsonReply(409, `{"Style":"merge","StdErr":"CONFLICT"}`), wantErr: forge.ErrMergePending, writes: all[:1]},
		{name: "no right to merge (EC-5)", pull: pulls(clean), merge: jsonReply(405, `{"message":"User not allowed to merge PR"}`), wantErr: forge.ErrMergeRefused, message: "refused: User not allowed to merge PR", writes: all},
		{name: "a push refused by a hook", pull: pulls(clean), merge: jsonReply(409, `{"message":"PushRejected"}`), wantErr: forge.ErrMergeRefused, message: "PushRejected", writes: all[:1]},
		{name: "a token without the right", pull: pulls(clean), merge: jsonReply(403, `{"message":"token does not have the scope"}`), wantErr: forge.ErrMergeRefused, message: "does not have the scope", writes: all[:1]},
		{name: "an archived repository", pull: pulls(clean), merge: jsonReply(423, `{"message":"archived"}`), wantErr: forge.ErrMergeRefused, message: "archived", writes: all[:1]},
		{name: "work in progress", pull: pulls(wip), merge: jsonReply(405, `{"message":"Work in progress PRs cannot be merged"}`), wantErr: forge.ErrMergeRefused, message: "Work in progress", writes: all},
		{name: "unknown", pull: jsonReply(404, `{}`), wantErr: forge.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, f := newGiteaFake(t, map[string]func(http.ResponseWriter){"GET /pulls/3": tt.pull, "POST /pulls/3/merge": tt.merge})

			err := c.MergePullRequest(context.Background(), 3, "c1")

			if !errors.Is(err, tt.wantErr) || (err != nil && !strings.Contains(err.Error(), tt.message)) {
				t.Errorf("err = %v, want %v with %q", err, tt.wantErr, tt.message)
			}
			if !slices.Equal(f.writes, tt.writes) {
				t.Errorf("writes = %q, want %q", f.writes, tt.writes)
			}
		})
	}

	// Neither is a refusal of the merge: the error names none.
	for name, routes := range map[string]map[string]func(http.ResponseWriter){
		"closed":          {"GET /pulls/3": pulls(closed)},
		"a server error":  {"GET /pulls/3": pulls(clean), "POST /pulls/3/merge": jsonReply(500, `{"message":"boom"}`)},
		"a failed reread": {"GET /pulls/3": inTurn(jsonReply(200, clean), jsonReply(500, `{}`)), "POST /pulls/3/merge": jsonReply(405, noStyle)},
	} {
		t.Run(name, func(t *testing.T) {
			c, f := newGiteaFake(t, routes)
			err := c.MergePullRequest(context.Background(), 3, "c1")
			if err == nil || errors.Is(err, forge.ErrMergeRefused) || errors.Is(err, forge.ErrMergePending) || errors.Is(err, forge.ErrHeadMoved) {
				t.Errorf("err = %v, want an error that is none of the merge's", err)
			}
			if len(f.writes) > 1 {
				t.Errorf("writes = %q, want one at most", f.writes)
			}
		})
	}
}

func TestCommit(t *testing.T) {
	c, _ := newGiteaFake(t, map[string]func(http.ResponseWriter){
		"GET /git/commits/c1":   jsonReply(http.StatusOK, `{"sha":"c1","parents":[{"sha":"c0"}],"files":[{"filename":"a.txt","status":"added"},{"filename":"b.txt","status":"removed"}]}`),
		"GET /git/commits/main": jsonReply(http.StatusOK, `{"sha":"c1"}`),
	})
	got, err := c.Commit(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	if got.SHA != "c1" || !slices.Equal(got.Parents, []string{"c0"}) || !slices.Equal(got.Changed.Paths(), []string{"a.txt", "b.txt"}) || !got.Changed.Complete {
		t.Errorf("commit = %+v", got)
	}
	for _, ref := range []string{"main", "gone"} {
		if _, err := c.Commit(context.Background(), ref); !errors.Is(err, forge.ErrNotFound) {
			t.Errorf("commit %s: %v, want ErrNotFound", ref, err)
		}
	}
}
