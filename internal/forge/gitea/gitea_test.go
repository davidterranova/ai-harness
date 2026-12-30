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
	"strconv"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

func TestLocalNetworkHint(t *testing.T) {
	if h := localNetworkHint("192.168.1.10", timeoutErr{}); !strings.Contains(h, "docs/usage.md") {
		t.Errorf("private timeout: hint = %q", h)
	}
	if h := localNetworkHint("8.8.8.8", timeoutErr{}); h != "" {
		t.Errorf("public address: hint = %q", h)
	}
	if h := localNetworkHint("git.example.com", timeoutErr{}); h != "" {
		t.Errorf("hostname: hint = %q", h)
	}
	if h := localNetworkHint("192.168.1.10", errors.New("refused")); h != "" {
		t.Errorf("non-timeout: hint = %q", h)
	}
}

func TestDraftPullRequestsAreWIPTitles(t *testing.T) {
	tests := []struct {
		name, title, wantTitle string
		draft                  bool
	}{
		{"plain", "feat: x", "feat: x", false},
		{"WIP colon", "WIP: feat: x", "feat: x", true},
		{"lower case", "wip: feat: x", "feat: x", true},
		{"brackets", "[WIP] feat: x", "feat: x", true},
		{"WIP inside", "feat: WIP x", "feat: WIP x", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			title, draft := splitWIP(tt.title)
			if title != tt.wantTitle || draft != tt.draft {
				t.Errorf("splitWIP(%q) = %q, %v; want %q, %v", tt.title, title, draft, tt.wantTitle, tt.draft)
			}
		})
	}
}

func TestMarkPullRequestReady(t *testing.T) {
	tests := []struct {
		name, pull string
		wantPatch  string
		wantErr    string
	}{
		{name: "a draft loses its prefix", pull: `{"number":3,"state":"open","title":"WIP: feat: x"}`, wantPatch: `{"title":"feat: x"}`},
		{name: "a ready one is left alone", pull: `{"number":3,"state":"open","title":"feat: x"}`},
		{name: "a closed one is an error", pull: `{"number":3,"state":"closed","title":"WIP: x"}`, wantErr: "not open"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var patch string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/repos/o/r/pulls/3" {
					http.NotFound(w, r)
					return
				}
				if r.Method == http.MethodPatch {
					raw, _ := io.ReadAll(r.Body)
					patch = strings.TrimSpace(string(raw))
				}
				_, _ = fmt.Fprint(w, tt.pull)
			}))
			defer srv.Close()
			c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
			if err != nil {
				t.Fatal(err)
			}

			err = c.MarkPullRequestReady(context.Background(), 3)

			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if patch != tt.wantPatch {
				t.Errorf("patch = %q, want %q", patch, tt.wantPatch)
			}
			if err := c.MarkPullRequestReady(context.Background(), 99); !errors.Is(err, forge.ErrNotFound) {
				t.Errorf("unknown number: err = %v, want ErrNotFound", err)
			}
		})
	}
}

func TestMarkPullRequestDraft(t *testing.T) {
	tests := []struct {
		name, pull string
		wantPatch  string
		wantErr    string
	}{
		{name: "a ready one gets the prefix", pull: `{"number":3,"state":"open","title":"feat: x"}`, wantPatch: `{"title":"WIP: feat: x"}`},
		{name: "a draft is left alone", pull: `{"number":3,"state":"open","title":"[WIP] feat: x"}`},
		{name: "a closed one is an error", pull: `{"number":3,"state":"closed","title":"feat: x"}`, wantErr: "not open"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var patch string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/repos/o/r/pulls/3" {
					http.NotFound(w, r)
					return
				}
				if r.Method == http.MethodPatch {
					raw, _ := io.ReadAll(r.Body)
					patch = strings.TrimSpace(string(raw))
				}
				_, _ = fmt.Fprint(w, tt.pull)
			}))
			defer srv.Close()
			c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
			if err != nil {
				t.Fatal(err)
			}

			err = c.MarkPullRequestDraft(context.Background(), 3)

			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if patch != tt.wantPatch {
				t.Errorf("patch = %q, want %q", patch, tt.wantPatch)
			}
			if err := c.MarkPullRequestDraft(context.Background(), 99); !errors.Is(err, forge.ErrNotFound) {
				t.Errorf("unknown number: err = %v, want ErrNotFound", err)
			}
		})
	}
}

func TestCreateDraftPullRequestPrefixesTheTitle(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		got = string(raw)
		_, _ = fmt.Fprint(w, `{"number":3,"state":"open","title":"WIP: feat: x"}`)
	}))
	defer srv.Close()
	c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
	if err != nil {
		t.Fatal(err)
	}

	pr, err := c.CreatePullRequest(context.Background(), forge.PullRequest{Head: "h", Base: "b", Title: "feat: x", Draft: true})

	if err != nil || !pr.Draft || pr.Title != "feat: x" {
		t.Fatalf("pr %+v, err %v", pr, err)
	}
	if !strings.Contains(got, `"title":"WIP: feat: x"`) {
		t.Errorf("request = %s, want the WIP prefix", got)
	}
}

// A closed pull request is found by its branch, deleted since or not; a merged one, a fork's and
// another branch's are not it.
func TestFindClosedPullRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != "closed" {
			t.Errorf("read %s", r.URL)
		}
		_, _ = fmt.Fprint(w, `[
			{"number":3,"state":"closed","head":{"label":"up-1","ref":"up-1","repo_id":1,"repo":{"full_name":"o/r"}},"base":{"ref":"main","repo_id":1}},
			{"number":7,"state":"closed","head":{"label":"up-1","ref":"refs/pull/7/head","repo_id":1,"repo":{"full_name":"o/r"}},"base":{"ref":"main","repo_id":1}},
			{"number":8,"state":"closed","merged":true,"head":{"label":"up-2","ref":"up-2","repo_id":1,"repo":{"full_name":"o/r"}},"base":{"ref":"main","repo_id":1}},
			{"number":9,"state":"closed","head":{"label":"up-2","ref":"up-2","repo_id":2,"repo":{"full_name":"x/r"}},"base":{"ref":"main","repo_id":1}}]`)
	}))
	defer srv.Close()
	c, err := New(forge.Config{URL: srv.URL, Token: "t", Repo: "o/r"})
	if err != nil {
		t.Fatal(err)
	}
	if pr, err := c.FindClosedPullRequest(context.Background(), "up-1"); err != nil || pr.Number != 7 {
		t.Errorf("up-1: got #%d, %v; want the latest, #7", pr.Number, err)
	}
	if pr, err := c.FindClosedPullRequest(context.Background(), "up-2"); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("up-2: got #%d, %v; want ErrNotFound", pr.Number, err)
	}
}

func TestListMergedPullRequestsKeepsOnlyMergedOnes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/repos/o/r/pulls" || r.URL.Query().Get("state") != "closed" {
			t.Errorf("unexpected request %s", r.URL)
		}
		_, _ = fmt.Fprint(w, `[{"number":3,"state":"closed","merged":true,"head":{"ref":"ai/1-x"}},{"number":4,"state":"closed","merged":false,"head":{"ref":"ai/2-y"}}]`)
	}))
	defer srv.Close()
	c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r", Exclusive: nil})
	if err != nil {
		t.Fatal(err)
	}

	prs, err := c.ListMergedPullRequests(context.Background())

	if err != nil {
		t.Fatal(err)
	}
	if len(prs) != 1 || prs[0].Number != 3 || !prs[0].Merged || prs[0].Open || prs[0].Head != "ai/1-x" {
		t.Fatalf("prs = %+v, want only #3, merged", prs)
	}
}

// #737: a merged pull request carries the commit its merge put on the base, and one that is not merged
// carries none.
func TestTheMergeCommitOfAPullRequest(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	for _, tt := range []struct{ name, pull, want string }{
		{"merged", `{"number":3,"state":"closed","merged":true,"merge_commit_sha":"` + sha + `"}`, sha},
		{"merged, with none given", `{"number":3,"state":"closed","merged":true,"merge_commit_sha":null}`, ""},
		{"open", `{"number":3,"state":"open","merged":false,"merge_commit_sha":null}`, ""},
		{"closed unmerged", `{"number":3,"state":"closed","merged":false,"merge_commit_sha":"` + sha + `"}`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var p apiPull
			if err := json.Unmarshal([]byte(tt.pull), &p); err != nil {
				t.Fatal(err)
			}
			if got := p.toDomain().MergeCommit; got != tt.want {
				t.Errorf("merge commit %q, want %q", got, tt.want)
			}
		})
	}
}

// #623: once the head branch is deleted, Gitea names it only in the head's label; the pull request keeps
// its branch's name, and is still one of the repository.
func TestAMergedPullRequestKeepsTheNameOfItsDeletedBranch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `[
			{"number":3,"state":"closed","merged":true,"head":{"label":"feature/1-x","ref":"refs/pull/3/head","repo_id":1,"repo":{"full_name":"o/r"}},"base":{"ref":"main","repo_id":1}},
			{"number":4,"state":"closed","merged":true,"head":{"label":"feature/2-y","ref":"feature/2-y","repo_id":1,"repo":{"full_name":"o/r"}},"base":{"ref":"main","repo_id":1}},
			{"number":5,"state":"closed","merged":true,"head":{"label":"","ref":"refs/pull/5/head","repo_id":1,"repo":{"full_name":"o/r"}},"base":{"ref":"main","repo_id":1}}]`)
	}))
	defer srv.Close()
	c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
	if err != nil {
		t.Fatal(err)
	}
	prs, err := c.ListMergedPullRequests(context.Background())
	if err != nil || len(prs) != 3 {
		t.Fatalf("prs = %+v, %v", prs, err)
	}
	for i, want := range []string{"feature/1-x", "feature/2-y", "refs/pull/5/head"} {
		if prs[i].Head != want || prs[i].Fork {
			t.Errorf("#%d: head %q, fork %v; want %q of the repository", prs[i].Number, prs[i].Head, prs[i].Fork, want)
		}
	}
}

// A pull request's head is in the repository, a fork, or a fork Gitea no longer returns (FR-14), and
// FindPullRequest never returns a fork's branch of the same name.
func TestPullRequestsTellAForkHead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `[
			{"number":3,"state":"open","head":{"ref":"docs/x","repo_id":9,"repo":{"full_name":"someone/r"}},"base":{"ref":"main","repo_id":1}},
			{"number":4,"state":"open","head":{"ref":"docs/y","repo_id":8,"repo":null},"base":{"ref":"main","repo_id":1}},
			{"number":5,"state":"open","head":{"ref":"docs/x","repo_id":1,"repo":{"full_name":"o/r"}},"base":{"ref":"main","repo_id":1}}]`)
	}))
	defer srv.Close()
	c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	prs, err := c.ListPullRequests(ctx)
	if err != nil || len(prs) != 3 {
		t.Fatalf("prs = %+v, %v", prs, err)
	}
	want := []struct {
		fork bool
		repo string
	}{{true, "someone/r"}, {true, ""}, {false, ""}}
	for i, w := range want {
		if prs[i].Fork != w.fork || prs[i].HeadRepo != w.repo {
			t.Errorf("#%d: fork %v, head repository %q; want %v, %q", prs[i].Number, prs[i].Fork, prs[i].HeadRepo, w.fork, w.repo)
		}
	}
	if found, err := c.FindPullRequest(ctx, "docs/x"); err != nil || found.Number != 5 {
		t.Errorf("FindPullRequest(docs/x) = #%d, %v; want the repository's #5", found.Number, err)
	}
	if _, err := c.FindPullRequest(ctx, "docs/y"); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("FindPullRequest(docs/y) = %v, want ErrNotFound: only a fork has it", err)
	}
}

func TestListIssuesPaginatesAndDropsPullRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "token secret" {
			http.Error(w, `{"message":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v1/repos/o/r/issues" || r.URL.Query().Get("type") != "issues" || r.URL.Query().Get("state") != "open" {
			t.Errorf("unexpected request %s", r.URL)
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		var batch []map[string]any
		n := pageSize
		if page == 2 {
			n = 3
		}
		for i := 0; i < n; i++ {
			num := (page-1)*pageSize + i + 1
			item := map[string]any{"id": 1000 + num, "number": num, "state": "open", "labels": []map[string]any{{"name": "status/todo"}}}
			if num == 2 {
				item["pull_request"] = map[string]any{}
			}
			batch = append(batch, item)
		}
		_ = json.NewEncoder(w).Encode(batch)
	}))
	defer srv.Close()

	c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r", Exclusive: nil})
	if err != nil {
		t.Fatal(err)
	}
	issues, err := c.ListIssues(context.Background(), forge.ListFilter{Open: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != pageSize+3-1 {
		t.Fatalf("got %d issues, want %d", len(issues), pageSize+2)
	}
	if issues[0].Number != 1 || !issues[0].Open || !issues[0].HasLabel("status/todo") {
		t.Fatalf("first issue = %+v", issues[0])
	}
}

func TestListIssuesFiltersByLabel(t *testing.T) {
	tests := []struct {
		name      string
		label     string
		wantQuery string
		want      []int64
	}{
		{name: "no label filters nothing", want: []int64{1, 2}},
		{name: "a label with a slash is asked as is", label: "ai/deferred", wantQuery: "ai/deferred", want: []int64{1}},
		// Gitea discards a label it does not know, and answers with every issue.
		{name: "an unknown label lists nothing", label: "ai/missing", wantQuery: "ai/missing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var query string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				query = r.URL.Query().Get("labels")
				_, _ = fmt.Fprint(w, `[{"id":1001,"number":1,"state":"open","labels":[{"name":"ai/deferred"}]},{"id":1002,"number":2,"state":"open","labels":[]}]`)
			}))
			defer srv.Close()
			c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
			if err != nil {
				t.Fatal(err)
			}

			issues, err := c.ListIssues(context.Background(), forge.ListFilter{Open: true, Label: tt.label})

			if err != nil {
				t.Fatal(err)
			}
			if query != tt.wantQuery {
				t.Errorf("labels query = %q, want %q", query, tt.wantQuery)
			}
			var got []int64
			for _, is := range issues {
				got = append(got, is.Number)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("issues = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNotFoundMapsToTrackerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"message":"not found"}`)
	}))
	defer srv.Close()
	c, _ := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r", Exclusive: nil})
	_, err := c.GetIssue(context.Background(), 7)
	if !errors.Is(err, forge.ErrNotFound) {
		t.Fatalf("got %v, want forge.ErrNotFound", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound {
		t.Fatalf("got %v, want an APIError", err)
	}
}

// The files of a pull request are read page after page, and the listing is incomplete when it holds
// fewer files than the X-Total-Count header says; without the header it is taken as complete (NFR-7,
// EC-16).
func TestListPullRequestFiles(t *testing.T) {
	tests := []struct {
		name         string
		files        int    // files the listing returns, over as many pages as it takes
		total        string // the X-Total-Count header; empty leaves it out
		wantComplete bool
	}{
		{name: "one page", files: 3, total: "3", wantComplete: true},
		{name: "two pages", files: pageSize + 2, total: strconv.Itoa(pageSize + 2), wantComplete: true},
		{name: "fewer than the total", files: pageSize, total: strconv.Itoa(pageSize + 10)},
		{name: "no total", files: 2, wantComplete: true},
		{name: "a total that is no number", files: 2, total: "many", wantComplete: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pages := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/repos/o/r/pulls/7/files" || r.URL.Query().Get("limit") != strconv.Itoa(pageSize) {
					http.NotFound(w, r)
					return
				}
				pages++
				page, _ := strconv.Atoi(r.URL.Query().Get("page"))
				var batch []map[string]any
				for i := (page - 1) * pageSize; i < min(page*pageSize, tt.files); i++ {
					item := map[string]any{"filename": fmt.Sprintf("f%d", i), "status": "changed"}
					if i == 0 {
						item = map[string]any{"filename": "new", "previous_filename": "old", "status": "renamed"}
					}
					batch = append(batch, item)
				}
				if tt.total != "" {
					w.Header().Set("X-Total-Count", tt.total)
				}
				_ = json.NewEncoder(w).Encode(batch)
			}))
			defer srv.Close()
			c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
			if err != nil {
				t.Fatal(err)
			}

			got, err := c.ListPullRequestFiles(context.Background(), 7)
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Files) != tt.files || got.Complete != tt.wantComplete {
				t.Fatalf("got %d files, complete %v; want %d, %v", len(got.Files), got.Complete, tt.files, tt.wantComplete)
			}
			if want := tt.files/pageSize + 1; pages != want {
				t.Errorf("read %d pages, want %d", pages, want)
			}
			if got.Files[0] != (forge.ChangedFile{Path: "new", PreviousPath: "old"}) {
				t.Errorf("rename = %+v", got.Files[0])
			}
		})
	}
}

// Gitea's mergeable is false for a conflict, a running or failed check and work in progress: only
// the last reads as a draft (#570, AC-20, EC-14).
func TestPullRequestMergeState(t *testing.T) {
	tests := []struct {
		name, pull string
		want       forge.MergeState
	}{
		{"mergeable", `{"number":3,"title":"feat: x","mergeable":true}`, forge.MergeClean},
		{"not mergeable", `{"number":3,"title":"feat: x","mergeable":false}`, forge.MergeConflict},
		{"no field", `{"number":3,"title":"feat: x"}`, forge.MergeConflict},
		{"work in progress", `{"number":3,"title":"WIP: feat: x","mergeable":false}`, forge.MergeDraft},
		{"work in progress in brackets", `{"number":3,"title":"[wip] feat: x","mergeable":false}`, forge.MergeDraft},
		{"mergeable work in progress", `{"number":3,"title":"WIP: feat: x","mergeable":true}`, forge.MergeClean},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reads int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/repos/o/r/pulls/3" {
					http.NotFound(w, r)
					return
				}
				reads++
				_, _ = fmt.Fprint(w, tt.pull)
			}))
			defer srv.Close()
			c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
			if err != nil {
				t.Fatal(err)
			}

			got, err := c.PullRequestMergeState(context.Background(), 3)

			if err != nil || got != tt.want {
				t.Fatalf("got %s, %v; want %s", got, err, tt.want)
			}
			if reads != 1 {
				t.Errorf("reads = %d, want one request (NFR-1)", reads)
			}
			if _, err := c.PullRequestMergeState(context.Background(), 99); !errors.Is(err, forge.ErrNotFound) {
				t.Errorf("unknown number: err = %v, want ErrNotFound", err)
			}
		})
	}
}

func TestListPullRequestFilesOfAnUnknownNumberIsNotFound(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	c, _ := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
	if _, err := c.ListPullRequestFiles(context.Background(), 7); !errors.Is(err, forge.ErrNotFound) {
		t.Fatalf("got %v, want forge.ErrNotFound", err)
	}
}

func TestDeleteBranch(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		wantErr error
	}{
		{"deleted", http.StatusNoContent, nil},
		{"missing", http.StatusNotFound, forge.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var method, path string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				method, path = r.Method, r.URL.EscapedPath()
				w.WriteHeader(tt.status)
			}))
			defer srv.Close()
			c, _ := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
			err := c.DeleteBranch(context.Background(), "harness/upgrade-v0.10.0")
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if method != http.MethodDelete || path != "/api/v1/repos/o/r/branches/harness/upgrade-v0.10.0" {
				t.Errorf("request = %s %s", method, path)
			}
		})
	}
}

func TestMoveIssueSendsColumnID(t *testing.T) {
	var got map[string]int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/repos/o/r/projects/3/issues/42/move" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c, _ := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r", Exclusive: nil})
	c.issueIDs[7] = 42 // issue #7's global id, as a GetIssue would have found it
	if err := c.MoveIssue(context.Background(), "3", 7, "9"); err != nil {
		t.Fatal(err)
	}
	if got["column_id"] != 9 {
		t.Fatalf("body = %v", got)
	}
}

func TestIssueWrites(t *testing.T) {
	tests := []struct {
		name       string
		call       func(c *Client) error
		wantMethod string
		wantPath   string
		wantBody   string
		reply      string
	}{
		{
			name: "create an issue with labels",
			call: func(c *Client) error {
				is, err := c.CreateIssue(context.Background(), "Part 1", "body", []string{"status/todo", "workflow/feature@6"})
				if err == nil && (is.Number != 12 || !is.Open || !is.HasLabel("status/todo")) {
					err = fmt.Errorf("created issue = %+v", is)
				}
				return err
			},
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/repos/o/r/issues",
			wantBody:   `{"title":"Part 1","body":"body","labels":[4,9]}`,
			reply:      `{"id":512,"number":12,"title":"Part 1","state":"open","labels":[{"id":4,"name":"status/todo"}]}`,
		},
		{
			name:       "create an issue without labels",
			call:       func(c *Client) error { _, err := c.CreateIssue(context.Background(), "T", "", nil); return err },
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/repos/o/r/issues",
			wantBody:   `{"title":"T","body":""}`,
			reply:      `{"id":1,"number":1,"state":"open"}`,
		},
		{
			name:       "edit the body",
			call:       func(c *Client) error { return c.EditIssueBody(context.Background(), 7, "## Summary") },
			wantMethod: http.MethodPatch,
			wantPath:   "/api/v1/repos/o/r/issues/7",
			wantBody:   `{"body":"## Summary"}`,
			reply:      `{"id":1,"number":7}`,
		},
		{
			name:       "order the columns of a board",
			call:       func(c *Client) error { return c.MoveColumns(context.Background(), "3", []string{"12", "7", "8"}) },
			wantMethod: http.MethodPost,
			wantPath:   "/api/v1/repos/o/r/projects/3/columns/move",
			wantBody:   `{"column_ids":[12,7,8]}`,
		},
		{
			name:       "close",
			call:       func(c *Client) error { return c.CloseIssue(context.Background(), 7) },
			wantMethod: http.MethodPatch,
			wantPath:   "/api/v1/repos/o/r/issues/7",
			wantBody:   `{"state":"closed"}`,
			reply:      `{"id":1,"number":7,"state":"closed"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var method, path, body string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				method, path, body = r.Method, r.URL.Path, string(raw)
				w.WriteHeader(http.StatusCreated)
				_, _ = fmt.Fprint(w, tt.reply)
			}))
			defer srv.Close()
			c, _ := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r", Exclusive: nil})
			c.labelIDs["status/todo"], c.labelIDs["workflow/feature@6"] = 4, 9

			if err := tt.call(c); err != nil {
				t.Fatal(err)
			}
			if method != tt.wantMethod || path != tt.wantPath {
				t.Errorf("request = %s %s, want %s %s", method, path, tt.wantMethod, tt.wantPath)
			}
			if body != tt.wantBody {
				t.Errorf("body = %s, want %s", body, tt.wantBody)
			}
		})
	}
}

func TestNewRequiresSettings(t *testing.T) {
	if _, err := New(forge.Config{URL: "", Token: "t", Repo: "o/r", Exclusive: nil}); err == nil {
		t.Fatal("missing URL must fail")
	}
	if _, err := New(forge.Config{URL: "https://x", Token: "t", Repo: "repo", Exclusive: nil}); err == nil {
		t.Fatal("repo without owner must fail")
	}
}

func TestListBoardsOrdersColumnsBySorting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/repos/o/r/projects" && r.URL.Query().Get("page") == "1":
			_, _ = fmt.Fprint(w, `[{"id":3,"title":"Feature"}]`)
		case r.URL.Path == "/api/v1/repos/o/r/projects/3/columns" && r.URL.Query().Get("page") == "1":
			_, _ = fmt.Fprint(w, `[{"id":7,"title":"Todo","sorting":1},{"id":12,"title":"Refinement","sorting":0},{"id":10,"title":"Done","sorting":2}]`)
		default:
			_, _ = fmt.Fprint(w, `[]`)
		}
	}))
	defer srv.Close()
	c, _ := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r", Exclusive: nil})
	boards, err := c.ListBoards(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, col := range boards[0].Columns {
		got = append(got, col.Title)
	}
	if strings.Join(got, ",") != "Refinement,Todo,Done" {
		t.Fatalf("columns = %v", got)
	}
}

func TestPlatform(t *testing.T) {
	c, err := New(forge.Config{URL: "https://git.example.com/", Token: "t", Repo: "homelab/cqrs"})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{c.Kind(), c.Repo(), c.RunURL("2331"), c.CommitEmail("ai-bot"), c.CIDir()}
	want := []string{"gitea", "homelab/cqrs", "https://git.example.com/homelab/cqrs/actions/runs/2331", "ai-bot@noreply.git.example.com", ".gitea"}
	if !slices.Equal(got, want) {
		t.Errorf("platform = %q, want %q", got, want)
	}
}
