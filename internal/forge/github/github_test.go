package github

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

// fakeGitHub answers routes ("METHOD /path", path relative to /repos/o/r and without the query) and
// records every request as "METHOD /path body" with the path as sent, escapes included.
type fakeGitHub struct {
	routes   map[string]func(w http.ResponseWriter, body string)
	requests []string
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	path := strings.TrimPrefix(r.URL.EscapedPath(), "/repos/o/r")
	f.requests = append(f.requests, strings.TrimSpace(r.Method+" "+path+" "+string(raw)))
	if r.Header.Get("Authorization") != "Bearer secret" || r.Header.Get("X-GitHub-Api-Version") != apiVersion {
		http.Error(w, `{"message":"bad headers"}`, http.StatusUnauthorized)
		return
	}
	if p := r.URL.Query().Get("page"); p != "" && p != "1" {
		_, _ = fmt.Fprint(w, "[]")
		return
	}
	if h, ok := f.routes[r.Method+" "+path]; ok {
		h(w, string(raw))
		return
	}
	http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
}

// writes are the requests that are not reads.
func (f *fakeGitHub) writes() []string {
	var out []string
	for _, r := range f.requests {
		if !strings.HasPrefix(r, "GET ") {
			out = append(out, r)
		}
	}
	return out
}

func reply(status int, body string) func(http.ResponseWriter, string) {
	return func(w http.ResponseWriter, _ string) {
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, body)
	}
}

func ok(body string) func(http.ResponseWriter, string) { return reply(http.StatusOK, body) }

func newFake(t *testing.T, routes map[string]func(http.ResponseWriter, string)) (*Client, *fakeGitHub) {
	t.Helper()
	f := &fakeGitHub{routes: routes}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	c, err := New(forge.Config{URL: "https://github.com", Token: "secret", Repo: "o/r", Exclusive: []string{"status", "ai"}})
	if err != nil {
		t.Fatal(err)
	}
	c.api, c.linkWait = srv.URL, 0
	return c, f
}

const labelsJSON = `[{"id":1,"name":"status/todo","color":"00aa00"},{"id":2,"name":"status/in-progress"},{"id":3,"name":"workflow/feature@6"},{"id":4,"name":"ai/working"},{"id":5,"name":"harness/ignore","description":"Not a ticket"}]`

func TestNewPicksTheAPI(t *testing.T) {
	tests := map[string]struct{ url, web, api string }{
		"github.com":           {"https://github.com/", "https://github.com", "https://api.github.com"},
		"www.github.com":       {"https://www.github.com", "https://github.com", "https://api.github.com"},
		"an enterprise server": {"https://ghe.example.com", "https://ghe.example.com", "https://ghe.example.com/api/v3"},
	}
	for name, tt := range tests {
		c, err := New(forge.Config{URL: tt.url, Token: "t", Repo: "o/r"})
		if err != nil || c.web != tt.web || c.api != tt.api {
			t.Errorf("%s: web %q, api %q, %v; want %q, %q", name, c.web, c.api, err, tt.web, tt.api)
		}
	}
	for _, bad := range []forge.Config{{Token: "t", Repo: "o/r"}, {URL: "https://github.com", Repo: "o/r"}, {URL: "https://github.com", Token: "t", Repo: "r"}} {
		if _, err := New(bad); err == nil {
			t.Errorf("New(%+v) accepted", bad)
		}
	}
}

// Q1: the whole label set goes in one PUT, with the other labels of an exclusive scope dropped.
func TestAddIssueLabelsWritesTheWholeSetOnce(t *testing.T) {
	tests := []struct {
		name       string
		has        string
		add        []string
		wantErr    error
		wantWrites []string
	}{
		{
			name:       "replaces the status, keeps the rest",
			has:        `[{"name":"status/todo"},{"name":"workflow/feature@6"},{"name":"bug"}]`,
			add:        []string{"status/in-progress"},
			wantWrites: []string{`PUT /issues/7/labels {"labels":["workflow/feature@6","bug","status/in-progress"]}`},
		},
		{
			name:       "a scope the domain did not name is not exclusive",
			has:        `[{"name":"workflow/feature@6"}]`,
			add:        []string{"workflow/feature@6", "harness/ignore"},
			wantWrites: []string{`PUT /issues/7/labels {"labels":["workflow/feature@6","harness/ignore"]}`},
		},
		{
			name: "nothing to change, nothing written",
			has:  `[{"name":"status/todo"},{"name":"ai/working"}]`,
			add:  []string{"ai/working"},
		},
		{
			name:    "an unknown label writes nothing (GitHub would create it)",
			has:     `[]`,
			add:     []string{"status/todo", "status/nope"},
			wantErr: forge.ErrNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, f := newFake(t, map[string]func(http.ResponseWriter, string){
				"GET /labels":          ok(labelsJSON),
				"GET /issues/7":        ok(`{"id":700,"number":7,"state":"open","labels":` + tt.has + `}`),
				"PUT /issues/7/labels": ok(`[]`),
			})
			err := c.AddIssueLabels(context.Background(), 7, tt.add)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got := f.writes(); !slices.Equal(got, tt.wantWrites) {
				t.Errorf("writes = %q, want %q", got, tt.wantWrites)
			}
		})
	}
}

func TestLabelNamesAreEscapedInPaths(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /labels":                          ok(labelsJSON),
		"DELETE /issues/7/labels/ai%2Fworking": reply(http.StatusOK, `[]`),
		"PATCH /labels/harness%2Fignore":       ok(`{"name":"harness/ignore","description":"Leave it"}`),
	})
	ctx := context.Background()
	if err := c.RemoveIssueLabel(ctx, 7, "ai/working"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.EnsureLabel(ctx, forge.LabelSpec{Name: "harness/ignore", Description: "Leave it"}); err != nil {
		t.Fatal(err)
	}
	want := []string{`DELETE /issues/7/labels/ai%2Fworking`, `PATCH /labels/harness%2Fignore {"description":"Leave it"}`}
	if got := f.writes(); !slices.Equal(got, want) {
		t.Errorf("writes = %q, want %q", got, want)
	}
	if err := c.RemoveIssueLabel(ctx, 7, "status/nope"); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("remove an unknown label: %v, want ErrNotFound", err)
	}
}

func TestEnsureLabel(t *testing.T) {
	tests := []struct {
		name       string
		spec       forge.LabelSpec
		want       forge.Label
		wantWrites []string
	}{
		{
			name:       "creates, colour without the #",
			spec:       forge.LabelSpec{Name: "ai/failed", Color: "#d73a4a", Description: "The last agent run failed"},
			want:       forge.Label{Name: "ai/failed", Color: "d73a4a", Description: "The last agent run failed", Exclusive: true},
			wantWrites: []string{`POST /labels {"color":"d73a4a","description":"The last agent run failed","name":"ai/failed"}`},
		},
		{
			name:       "creates with a default colour",
			spec:       forge.LabelSpec{Name: "bug"},
			want:       forge.Label{Name: "bug", Color: "ededed"},
			wantWrites: []string{`POST /labels {"color":"ededed","description":"","name":"bug"}`},
		},
		{
			name: "an existing label as specified: nothing written, colour kept",
			spec: forge.LabelSpec{Name: "status/todo", Color: "#ffffff"},
			want: forge.Label{Name: "status/todo", Color: "00aa00", Exclusive: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, f := newFake(t, map[string]func(http.ResponseWriter, string){
				"GET /labels": ok(labelsJSON),
				"POST /labels": func(w http.ResponseWriter, body string) {
					var in apiLabel
					_ = json.Unmarshal([]byte(body), &in)
					w.WriteHeader(http.StatusCreated)
					_ = json.NewEncoder(w).Encode(in)
				},
			})
			got, err := c.EnsureLabel(context.Background(), tt.spec)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("label = %+v, want %+v", got, tt.want)
			}
			if w := f.writes(); !slices.Equal(w, tt.wantWrites) {
				t.Errorf("writes = %q, want %q", w, tt.wantWrites)
			}
		})
	}
}

func TestCreateIssueKeepsOneLabelPerExclusiveScope(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /labels":  ok(labelsJSON),
		"POST /issues": reply(http.StatusCreated, `{"id":900,"number":9,"state":"open"}`),
	})
	if _, err := c.CreateIssue(context.Background(), "T", "b", []string{"status/todo", "workflow/feature@6", "status/in-progress"}); err != nil {
		t.Fatal(err)
	}
	want := []string{`POST /issues {"body":"b","labels":["workflow/feature@6","status/in-progress"],"title":"T"}`}
	if got := f.writes(); !slices.Equal(got, want) {
		t.Errorf("writes = %q, want %q", got, want)
	}
	f.requests = nil
	if _, err := c.CreateIssue(context.Background(), "T", "b", []string{"status/nope"}); !errors.Is(err, forge.ErrNotFound) || len(f.writes()) != 0 {
		t.Errorf("an unknown label: err %v, writes %q; want ErrNotFound and nothing created", err, f.writes())
	}
}

// Q5: GitHub closes a blocked issue; the adapter checks first.
func TestCloseIssueRefusesABlockedIssue(t *testing.T) {
	tests := []struct {
		name       string
		blocker    string
		wantErr    error
		wantWrites []string
	}{
		{name: "an open blocker", blocker: "open", wantErr: forge.ErrBlocked},
		{name: "a closed blocker", blocker: "closed", wantWrites: []string{`PATCH /issues/5 {"state":"closed"}`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, f := newFake(t, map[string]func(http.ResponseWriter, string){
				"GET /issues/5/dependencies/blocked_by": ok(`[{"id":600,"number":6,"state":"` + tt.blocker + `"}]`),
				"GET /issues/6":                         ok(`{"id":600,"number":6,"state":"` + tt.blocker + `"}`),
				"PATCH /issues/5":                       ok(`{}`),
			})
			if err := c.CloseIssue(context.Background(), 5); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got := f.writes(); !slices.Equal(got, tt.wantWrites) {
				t.Errorf("writes = %q, want %q", got, tt.wantWrites)
			}
		})
	}
}

func TestAddBlockedBy(t *testing.T) {
	tests := []struct {
		name          string
		before, after string
		status        int
		wantWrites    []string
		wantErr       bool
	}{
		{name: "already there: no post", before: `[{"id":800,"number":8}]`},
		{
			name: "posts the blocker's id, not its number", before: `[]`, after: `[{"id":800,"number":8}]`, status: http.StatusCreated,
			wantWrites: []string{`POST /issues/5/dependencies/blocked_by {"issue_id":800}`},
		},
		{
			name: "added meanwhile", before: `[]`, after: `[{"id":800,"number":8}]`, status: http.StatusUnprocessableEntity,
			wantWrites: []string{`POST /issues/5/dependencies/blocked_by {"issue_id":800}`},
		},
		{
			name: "refused", before: `[]`, after: `[]`, status: http.StatusForbidden, wantErr: true,
			wantWrites: []string{`POST /issues/5/dependencies/blocked_by {"issue_id":800}`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			posted := false
			c, f := newFake(t, map[string]func(http.ResponseWriter, string){
				"GET /issues/5/dependencies/blocked_by": func(w http.ResponseWriter, _ string) {
					if posted {
						_, _ = fmt.Fprint(w, tt.after)
						return
					}
					_, _ = fmt.Fprint(w, tt.before)
				},
				"GET /issues/8": ok(`{"id":800,"number":8,"state":"open"}`),
				"POST /issues/5/dependencies/blocked_by": func(w http.ResponseWriter, _ string) {
					posted = true
					w.WriteHeader(tt.status)
					_, _ = fmt.Fprint(w, `{"message":"x"}`)
				},
			})
			if err := c.AddBlockedBy(context.Background(), 5, 8); (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %t", err, tt.wantErr)
			}
			if got := f.writes(); !slices.Equal(got, tt.wantWrites) {
				t.Errorf("writes = %q, want %q", got, tt.wantWrites)
			}
		})
	}
}

// Q6: a part is linked as a sub-issue; one that cannot be linked is closed as not planned.
func TestCreatePart(t *testing.T) {
	link := `POST /issues/5/sub_issues {"sub_issue_id":1200}`
	closeIt := `PATCH /issues/12 {"state":"closed","state_reason":"not_planned"}`
	create := `POST /issues {"body":"Split from #5.","labels":["status/todo"],"title":"Part"}`
	tests := []struct {
		name       string
		linkFails  int // how many link attempts fail before one succeeds
		wantErr    bool
		wantWrites []string
	}{
		{name: "linked", wantWrites: []string{create, link}},
		{name: "linked on a retry", linkFails: 2, wantWrites: []string{create, link, link, link}},
		{name: "never linked: closed as not planned", linkFails: linkTries, wantErr: true, wantWrites: []string{create, link, link, link, closeIt}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tries := 0
			c, f := newFake(t, map[string]func(http.ResponseWriter, string){
				"GET /labels":      ok(labelsJSON),
				"GET /issues/5":    ok(`{"id":500,"number":5,"state":"open"}`),
				"POST /issues":     reply(http.StatusCreated, `{"id":1200,"number":12,"state":"open","labels":[{"name":"status/todo"}]}`),
				"PATCH /issues/12": ok(`{}`),
				"POST /issues/5/sub_issues": func(w http.ResponseWriter, _ string) {
					tries++
					if tries <= tt.linkFails {
						http.Error(w, `{"message":"Server Error"}`, http.StatusBadGateway)
						return
					}
					w.WriteHeader(http.StatusCreated)
				},
			})
			is, err := c.CreatePart(context.Background(), 5, "Part", "Split from #5.", []string{"status/todo"})
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %t", err, tt.wantErr)
			}
			if !tt.wantErr && is.Number != 12 {
				t.Errorf("part = %+v", is)
			}
			if got := f.writes(); !slices.Equal(got, tt.wantWrites) {
				t.Errorf("writes = %q, want %q", got, tt.wantWrites)
			}
		})
	}
}

func TestPartsAreSubIssues(t *testing.T) {
	c, _ := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /issues/5/sub_issues": ok(`[{"id":1300,"number":13,"state":"closed"},{"id":1200,"number":12,"state":"open"}]`),
		"GET /issues/12/parent":    ok(`{"id":500,"number":5,"state":"open"}`),
	})
	ctx := context.Background()
	parts, err := c.ListParts(ctx, 5)
	if err != nil || len(parts) != 2 || parts[0].Number != 12 || parts[1].Number != 13 || parts[1].Open {
		t.Fatalf("parts = %+v, %v; want #12 then the closed #13, by number", parts, err)
	}
	if n, err := c.PartOf(ctx, 12); err != nil || n != 5 {
		t.Errorf("part of #12 = %d, %v", n, err)
	}
	if _, err := c.PartOf(ctx, 5); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("part of an issue without a parent: %v, want ErrNotFound", err)
	}
}

func TestMarkPullRequestReady(t *testing.T) {
	tests := []struct {
		name       string
		pull       string
		graphql    func(http.ResponseWriter, string)
		wantWrites int
		wantErr    string
	}{
		{name: "a draft goes through GraphQL", pull: `{"number":3,"state":"open","draft":true,"node_id":"PR_x"}`, graphql: ok(`{"data":{}}`), wantWrites: 1},
		{name: "a ready one is left alone", pull: `{"number":3,"state":"open","draft":false,"node_id":"PR_x"}`},
		{name: "a closed one is an error", pull: `{"number":3,"state":"closed","draft":true,"node_id":"PR_x"}`, wantErr: "not open"},
		{name: "a GraphQL error is reported", pull: `{"number":3,"state":"open","draft":true,"node_id":"PR_x"}`, graphql: ok(`{"errors":[{"message":"nope"}]}`), wantWrites: 1, wantErr: "nope"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			routes := map[string]func(http.ResponseWriter, string){"GET /pulls/3": ok(tt.pull)}
			if tt.graphql != nil {
				routes["POST /graphql"] = tt.graphql
			}
			c, f := newFake(t, routes)

			err := c.MarkPullRequestReady(context.Background(), 3)

			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			writes := f.writes()
			if len(writes) != tt.wantWrites {
				t.Fatalf("writes = %q, want %d", writes, tt.wantWrites)
			}
			if tt.wantWrites > 0 && !strings.Contains(writes[0], `"id":"PR_x"`) {
				t.Errorf("write = %q, want the pull request's node id", writes[0])
			}
		})
	}
}

func TestMarkPullRequestReadyOfAnUnknownNumberIsNotFound(t *testing.T) {
	c, _ := newFake(t, nil)
	if err := c.MarkPullRequestReady(context.Background(), 99); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// The files of a pull request are read page after page, and the listing is incomplete when it holds
// fewer files than the pull request's changed_files, as past GitHub's cap of 3000 (NFR-7, EC-16).
func TestListPullRequestFiles(t *testing.T) {
	tests := []struct {
		name         string
		files        int // files the listing returns, over as many pages as it takes
		changedFiles int
		wantComplete bool
	}{
		{name: "one page", files: 3, changedFiles: 3, wantComplete: true},
		{name: "two pages", files: pageSize + 2, changedFiles: pageSize + 2, wantComplete: true},
		{name: "a full last page", files: pageSize, changedFiles: pageSize, wantComplete: true},
		{name: "capped", files: 2 * pageSize, changedFiles: 2*pageSize + 50},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pages := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repos/o/r/pulls/7":
					_, _ = fmt.Fprintf(w, `{"number":7,"changed_files":%d}`, tt.changedFiles)
				case "/repos/o/r/pulls/7/files":
					pages++
					if r.URL.Query().Get("per_page") != "100" {
						t.Errorf("query = %s", r.URL.RawQuery)
					}
					page, _ := strconv.Atoi(r.URL.Query().Get("page"))
					var batch []string
					for i := (page - 1) * pageSize; i < min(page*pageSize, tt.files); i++ {
						item := fmt.Sprintf(`{"filename":"f%d","status":"modified"}`, i)
						if i == 0 {
							item = `{"filename":"new","previous_filename":"old","status":"renamed"}`
						}
						batch = append(batch, item)
					}
					_, _ = fmt.Fprint(w, "["+strings.Join(batch, ",")+"]")
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			c, _ := New(forge.Config{URL: "https://github.com", Token: "secret", Repo: "o/r"})
			c.api = srv.URL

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

func TestListPullRequestFilesOfAnUnknownNumberIsNotFound(t *testing.T) {
	c, _ := newFake(t, nil)
	if _, err := c.ListPullRequestFiles(context.Background(), 99); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// GitHub's mergeable is null until it has computed it: that reads unknown (#570, AC-20, EC-14).
func TestPullRequestMergeState(t *testing.T) {
	tests := []struct {
		name, pull string
		want       forge.MergeState
	}{
		{"mergeable", `{"number":3,"mergeable":true}`, forge.MergeClean},
		{"not mergeable", `{"number":3,"mergeable":false}`, forge.MergeConflict},
		{"not computed yet", `{"number":3,"mergeable":null}`, forge.MergeUnknown},
		{"no field", `{"number":3}`, forge.MergeUnknown},
		{"a draft is computed as any other", `{"number":3,"draft":true,"mergeable":false}`, forge.MergeConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, f := newFake(t, map[string]func(http.ResponseWriter, string){"GET /pulls/3": ok(tt.pull)})

			got, err := c.PullRequestMergeState(context.Background(), 3)

			if err != nil || got != tt.want {
				t.Fatalf("got %s, %v; want %s", got, err, tt.want)
			}
			if len(f.requests) != 1 {
				t.Errorf("requests = %q, want one (NFR-1)", f.requests)
			}
		})
	}
}

func TestPullRequestMergeStateOfAnUnknownNumberIsNotFound(t *testing.T) {
	c, _ := newFake(t, nil)
	if _, err := c.PullRequestMergeState(context.Background(), 99); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// A pull request's head is in the repository, a fork, or a fork GitHub no longer returns (FR-14).
func TestPullRequestsTellAForkHead(t *testing.T) {
	c, _ := newFake(t, map[string]func(http.ResponseWriter, string){"GET /pulls": ok(`[
		{"number":3,"state":"open","head":{"ref":"docs/x","repo":{"id":9,"full_name":"someone/r"}},"base":{"ref":"main","repo":{"id":1,"full_name":"o/r"}}},
		{"number":4,"state":"open","head":{"ref":"docs/y","repo":null},"base":{"ref":"main","repo":{"id":1,"full_name":"o/r"}}},
		{"number":5,"state":"open","head":{"ref":"docs/x","repo":{"id":1,"full_name":"o/r"}},"base":{"ref":"main","repo":{"id":1,"full_name":"o/r"}}}]`)})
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
}

// #737: a merged pull request carries the commit its merge put on the base. The trial merge GitHub gives
// for one that is not merged is not one.
func TestTheMergeCommitOfAPullRequest(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	for _, tt := range []struct{ name, pull, want string }{
		{"merged", `{"number":3,"state":"closed","merged_at":"2026-12-29T10:00:00Z","merge_commit_sha":"` + sha + `"}`, sha},
		{"merged, with none given", `{"number":3,"state":"closed","merged_at":"2026-12-29T10:00:00Z","merge_commit_sha":null}`, ""},
		{"open, with a trial merge", `{"number":3,"state":"open","merged_at":null,"merge_commit_sha":"` + sha + `"}`, ""},
		{"closed unmerged, with a trial merge", `{"number":3,"state":"closed","merged_at":null,"merge_commit_sha":"` + sha + `"}`, ""},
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

func TestCreatePullRequestAsDraft(t *testing.T) {
	for _, draft := range []bool{true, false} {
		c, f := newFake(t, map[string]func(http.ResponseWriter, string){"POST /pulls": ok(fmt.Sprintf(`{"number":3,"draft":%v}`, draft))})
		pr, err := c.CreatePullRequest(context.Background(), forge.PullRequest{Head: "h", Base: "b", Title: "t", Draft: draft})
		if err != nil || pr.Draft != draft {
			t.Fatalf("draft %v: pr %+v, err %v", draft, pr, err)
		}
		if got := strings.Contains(f.writes()[0], `"draft":true`); got != draft {
			t.Errorf("draft %v: request %q", draft, f.writes()[0])
		}
	}
}

// A plan without drafts refuses the create with a 422 whose "errors" say so: that is ErrUnsupported
// (EC-1); any other refusal is not.
func TestCreateDraftPullRequestRefused(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		draft       bool
		unsupported bool
	}{
		{name: "drafts not supported", body: `{"message":"Validation Failed","errors":[{"resource":"PullRequest","code":"custom","message":"Draft pull requests are not supported in this repository."}]}`, draft: true, unsupported: true},
		{name: "detail as a plain string", body: `{"message":"Validation Failed","errors":["Draft pull requests are not supported in this repository."]}`, draft: true, unsupported: true},
		{name: "another validation error", body: `{"message":"Validation Failed","errors":[{"resource":"PullRequest","code":"custom","message":"A pull request already exists for o:h."}]}`, draft: true},
		{name: "not asked as a draft", body: `{"message":"Validation Failed","errors":[{"message":"Draft pull requests are not supported in this repository."}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newFake(t, map[string]func(http.ResponseWriter, string){"POST /pulls": reply(http.StatusUnprocessableEntity, tt.body)})
			_, err := c.CreatePullRequest(context.Background(), forge.PullRequest{Head: "h", Base: "b", Title: "t", Draft: tt.draft})
			if err == nil {
				t.Fatal("err = nil, want the refusal")
			}
			if got := errors.Is(err, forge.ErrUnsupported); got != tt.unsupported {
				t.Errorf("ErrUnsupported = %t, want %t: %v", got, tt.unsupported, err)
			}
		})
	}
}

func TestMarkPullRequestDraft(t *testing.T) {
	tests := []struct {
		name        string
		pull        string
		graphql     func(http.ResponseWriter, string)
		wantWrites  int
		wantErr     string
		unsupported bool
	}{
		{name: "a ready one goes through GraphQL", pull: `{"number":3,"state":"open","draft":false,"node_id":"PR_x"}`, graphql: ok(`{"data":{}}`), wantWrites: 1},
		{name: "a draft is left alone", pull: `{"number":3,"state":"open","draft":true,"node_id":"PR_x"}`},
		{name: "a closed one is an error", pull: `{"number":3,"state":"closed","draft":false,"node_id":"PR_x"}`, wantErr: "not open"},
		{name: "a GraphQL error is reported", pull: `{"number":3,"state":"open","draft":false,"node_id":"PR_x"}`, graphql: ok(`{"errors":[{"message":"nope"}]}`), wantWrites: 1, wantErr: "nope"},
		{name: "a plan without drafts is unsupported", pull: `{"number":3,"state":"open","draft":false,"node_id":"PR_x"}`, graphql: ok(`{"errors":[{"message":"Draft pull requests are not supported in this repository."}]}`), wantWrites: 1, wantErr: "not supported", unsupported: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			routes := map[string]func(http.ResponseWriter, string){"GET /pulls/3": ok(tt.pull)}
			if tt.graphql != nil {
				routes["POST /graphql"] = tt.graphql
			}
			c, f := newFake(t, routes)

			err := c.MarkPullRequestDraft(context.Background(), 3)

			if tt.wantErr == "" && err != nil || tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tt.wantErr)
			}
			if got := errors.Is(err, forge.ErrUnsupported); got != tt.unsupported {
				t.Errorf("ErrUnsupported = %t, want %t: %v", got, tt.unsupported, err)
			}
			writes := f.writes()
			if len(writes) != tt.wantWrites {
				t.Fatalf("writes = %q, want %d", writes, tt.wantWrites)
			}
			if tt.wantWrites > 0 && (!strings.Contains(writes[0], `"id":"PR_x"`) || !strings.Contains(writes[0], "convertPullRequestToDraft")) {
				t.Errorf("write = %q, want the conversion of the pull request's node id", writes[0])
			}
		})
	}
	c, _ := newFake(t, nil)
	if err := c.MarkPullRequestDraft(context.Background(), 99); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("unknown number: err = %v, want ErrNotFound", err)
	}
}

func TestGraphQLURL(t *testing.T) {
	for api, want := range map[string]string{
		"https://api.github.com":         "https://api.github.com/graphql",
		"https://ghe.example.com/api/v3": "https://ghe.example.com/api/graphql",
	} {
		if got := (&Client{api: api}).graphqlURL(); got != want {
			t.Errorf("graphqlURL(%s) = %s, want %s", api, got, want)
		}
	}
}

func TestReviewStates(t *testing.T) {
	c, f := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /pulls/3/reviews": ok(`[{"id":1,"state":"COMMENTED","html_url":"https://github.com/o/r/pull/3#pullrequestreview-1","commit_id":"c0ffee","user":{"login":"a"}},{"id":2,"state":"CHANGES_REQUESTED","user":{"login":"b"}},` +
			`{"id":3,"state":"APPROVED","user":{"login":"c"}},{"id":4,"state":"PENDING"},{"id":5,"state":"DISMISSED"}]`),
		"POST /pulls/3/reviews": ok(`{}`),
	})
	ctx := context.Background()
	reviews, err := c.ListReviews(ctx, 3)
	if err != nil {
		t.Fatal(err)
	}
	var states []string
	for _, r := range reviews {
		states = append(states, r.State)
	}
	if want := []string{forge.ReviewComment, forge.ReviewRequestChanges, forge.ReviewApproved}; !slices.Equal(states, want) {
		t.Errorf("states = %v, want %v (pending and dismissed left out)", states, want)
	}
	if reviews[0].URL != "https://github.com/o/r/pull/3#pullrequestreview-1" {
		t.Errorf("review URL = %q", reviews[0].URL)
	}
	if reviews[0].Commit != "c0ffee" || reviews[1].Commit != "" {
		t.Errorf("review commits = %q, %q; want c0ffee and none", reviews[0].Commit, reviews[1].Commit)
	}
	for _, s := range []string{forge.ReviewComment, forge.ReviewRequestChanges, forge.ReviewApproved} {
		if err := c.CreateReview(ctx, 3, s, "x"); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{`POST /pulls/3/reviews {"body":"x","event":"COMMENT"}`, `POST /pulls/3/reviews {"body":"x","event":"REQUEST_CHANGES"}`, `POST /pulls/3/reviews {"body":"x","event":"APPROVE"}`}
	if got := f.writes(); !slices.Equal(got, want) {
		t.Errorf("writes = %q, want %q", got, want)
	}
}

func TestListIssuesDropsPullRequestsAndPages(t *testing.T) {
	var page1 []string
	for i := 1; i <= pageSize; i++ {
		item := fmt.Sprintf(`{"id":%d,"number":%d,"state":"open"}`, 1000+i, i)
		if i == 2 {
			item = fmt.Sprintf(`{"id":%d,"number":%d,"state":"open","pull_request":{}}`, 1000+i, i)
		}
		page1 = append(page1, item)
	}
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != "open" || r.URL.Query().Get("per_page") != "100" {
			t.Errorf("query = %s", r.URL.RawQuery)
		}
		pages++
		if r.URL.Query().Get("page") == "1" {
			_, _ = fmt.Fprint(w, "["+strings.Join(page1, ",")+"]")
			return
		}
		_, _ = fmt.Fprint(w, `[{"id":2001,"number":101,"state":"open"}]`)
	}))
	defer srv.Close()
	c, _ := New(forge.Config{URL: "https://github.com", Token: "secret", Repo: "o/r"})
	c.api = srv.URL
	issues, err := c.ListIssues(context.Background(), forge.ListFilter{Open: true})
	if err != nil {
		t.Fatal(err)
	}
	if pages != 2 || len(issues) != pageSize {
		t.Fatalf("pages %d, issues %d; want 2 pages and %d issues (one pull request dropped)", pages, len(issues), pageSize)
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
		{name: "an issue without the label is dropped", label: "ai/missing", wantQuery: "ai/missing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var query string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				query = r.URL.Query().Get("labels")
				_, _ = fmt.Fprint(w, `[{"id":1001,"number":1,"state":"open","labels":[{"name":"ai/deferred"}]},{"id":1002,"number":2,"state":"open","labels":[]}]`)
			}))
			defer srv.Close()
			c, _ := New(forge.Config{URL: "https://github.com", Token: "secret", Repo: "o/r"})
			c.api = srv.URL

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

func TestErrorsMapToThePort(t *testing.T) {
	c, _ := newFake(t, map[string]func(http.ResponseWriter, string){
		"GET /issues/9":  reply(http.StatusGone, `{"message":"This issue was deleted"}`),
		"GET /issues/10": reply(http.StatusForbidden, `{"message":"Resource not accessible"}`),
		"GET /issues/12": reply(http.StatusForbidden, `{"message":"API rate limit exceeded for installation ID 1."}`),
	})
	ctx := context.Background()
	if _, err := c.GetIssue(ctx, 9); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("a deleted issue: %v, want ErrNotFound", err)
	}
	if _, err := c.GetIssue(ctx, 10); !errors.Is(err, forge.ErrForbidden) {
		t.Errorf("a forbidden issue: %v, want ErrForbidden", err)
	}
	if _, err := c.GetIssue(ctx, 11); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("a missing issue: %v, want ErrNotFound", err)
	}
	if _, err := c.GetIssue(ctx, 12); err == nil || errors.Is(err, forge.ErrForbidden) {
		t.Errorf("a rate limit: %v, want an error other than ErrForbidden", err)
	}
}

func TestPlatform(t *testing.T) {
	c, _ := newFake(t, map[string]func(http.ResponseWriter, string){})
	got := []string{c.Kind(), c.Repo(), c.RunURL("42"), c.CIDir(), c.CommitEmail("ai-bot")}
	want := []string{"github", "o/r", "https://github.com/o/r/actions/runs/42", ".github", "ai-bot@users.noreply.github.com"}
	if !slices.Equal(got, want) {
		t.Errorf("platform = %q, want %q", got, want)
	}
	c.login, c.userID = "ai-bot", 4242
	if e := c.CommitEmail("ai-bot"); e != "4242+ai-bot@users.noreply.github.com" {
		t.Errorf("commit e-mail of the token's owner = %q", e)
	}
}
