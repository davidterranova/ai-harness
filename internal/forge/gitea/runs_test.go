package gitea

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		want    forge.Run
		wantErr error
	}{
		{name: "queued", body: `{"id":7,"status":"queued","conclusion":""}`, want: forge.Run{ID: 7, Status: forge.RunQueued}},
		{name: "waiting", body: `{"id":7,"status":"waiting"}`, want: forge.Run{ID: 7, Status: forge.RunQueued}},
		{name: "in progress", body: `{"id":7,"status":"in_progress","conclusion":""}`, want: forge.Run{ID: 7, Status: forge.RunInProgress}},
		{name: "running", body: `{"id":7,"status":"running"}`, want: forge.Run{ID: 7, Status: forge.RunInProgress}},
		{name: "success", body: `{"id":7,"status":"completed","conclusion":"success"}`, want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunSuccess}},
		{name: "failure", body: `{"id":7,"status":"completed","conclusion":"failure"}`, want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunFailure}},
		{name: "cancelled", body: `{"id":7,"status":"completed","conclusion":"cancelled"}`, want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunCancelled}},
		{name: "outcome as the status", body: `{"id":7,"status":"failure"}`, want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunFailure}},
		{name: "commit, workflow and link", body: `{"id":7,"status":"completed","conclusion":"failure","head_sha":"abc","path":"ci.yaml@refs/heads/main","html_url":"https://git/o/r/actions/runs/3"}`, want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: "abc", Workflow: "ci.yaml", URL: "https://git/o/r/actions/runs/3"}},
		{name: "forbidden", status: http.StatusForbidden, body: `{"message":"token does not have the scope"}`, wantErr: forge.ErrForbidden},
		{name: "unknown run", status: http.StatusNotFound, body: `{"message":"not found"}`, wantErr: forge.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var path string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				path = r.Method + " " + r.URL.Path
				if tt.status != 0 {
					w.WriteHeader(tt.status)
				}
				_, _ = fmt.Fprint(w, tt.body)
			}))
			defer srv.Close()
			c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
			if err != nil {
				t.Fatal(err)
			}
			got, err := c.Run(context.Background(), 7)
			if path != "GET /api/v1/repos/o/r/actions/runs/7" {
				t.Errorf("request = %s", path)
			}
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("Run = %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}

// fakeActions serves the Actions reads of o/r from routes, keyed by method and path with the query;
// it answers 401 to a request without the token.
func fakeActions(t *testing.T, routes map[string]func(http.ResponseWriter)) (*Client, *[]string) {
	t.Helper()
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/api/v1/repos/o/r")
		if r.URL.RawQuery != "" {
			key += "?" + r.URL.RawQuery
		}
		requests = append(requests, key)
		if r.Header.Get("Authorization") != "token secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if h, ok := routes[key]; ok {
			h(w)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"message":"not found"}`)
	}))
	t.Cleanup(srv.Close)
	c, err := New(forge.Config{URL: srv.URL, Token: "secret", Repo: "o/r"})
	if err != nil {
		t.Fatal(err)
	}
	return c, &requests
}

func answer(status int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, body)
	}
}

const sha = "abc123"

func TestCommitRuns(t *testing.T) {
	runsPage := "GET /actions/runs?head_sha=" + sha + "&limit=50&page=1"
	tests := []struct {
		name    string
		routes  map[string]func(http.ResponseWriter)
		want    []forge.Run
		wantErr error
	}{
		{
			name: "the commit's runs, newest first, the others left out",
			routes: map[string]func(http.ResponseWriter){runsPage: answer(http.StatusOK, `{"total_count":3,"workflow_runs":[
				{"id":4,"status":"completed","conclusion":"failure","head_sha":"abc123","path":"ci.yaml@refs/heads/feature","html_url":"https://git/o/r/actions/runs/4"},
				{"id":2,"status":"completed","conclusion":"success","head_sha":"other","path":"ci.yaml@refs/heads/main"},
				{"id":9,"status":"running","head_sha":"abc123","path":"agents.yaml@refs/heads/main","html_url":"https://git/o/r/actions/runs/9"}]}`)},
			want: []forge.Run{
				{ID: 9, Status: forge.RunInProgress, Commit: sha, Workflow: "agents.yaml", URL: "https://git/o/r/actions/runs/9"},
				{ID: 4, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: sha, Workflow: "ci.yaml", URL: "https://git/o/r/actions/runs/4"},
			},
		},
		{name: "no run", routes: map[string]func(http.ResponseWriter){runsPage: answer(http.StatusOK, `{"total_count":0,"workflow_runs":[]}`)}},
		{name: "a Gitea without the API", wantErr: forge.ErrNotFound},
		{name: "no Actions access", routes: map[string]func(http.ResponseWriter){runsPage: answer(http.StatusForbidden, `{"message":"forbidden"}`)}, wantErr: forge.ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := fakeActions(t, tt.routes)
			got, err := c.CommitRuns(context.Background(), sha)
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("CommitRuns = %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestCommitRunsReadsEveryPage(t *testing.T) {
	var page1 []string
	for i := range pageSize {
		page1 = append(page1, fmt.Sprintf(`{"id":%d,"status":"completed","conclusion":"success","head_sha":"abc123","path":"ci.yaml"}`, i+1))
	}
	c, requests := fakeActions(t, map[string]func(http.ResponseWriter){
		"GET /actions/runs?head_sha=abc123&limit=50&page=1": answer(http.StatusOK, `{"workflow_runs":[`+strings.Join(page1, ",")+`]}`),
		"GET /actions/runs?head_sha=abc123&limit=50&page=2": answer(http.StatusOK, `{"workflow_runs":[{"id":99,"status":"queued","head_sha":"abc123"}]}`),
	})
	got, err := c.CommitRuns(context.Background(), sha)
	if err != nil || len(got) != pageSize+1 || got[0].ID != 99 {
		t.Fatalf("CommitRuns = %d runs, first %+v, %v; want %d, 99 first (requests %q)", len(got), got[0], err, pageSize+1, *requests)
	}
}

func TestRunJobs(t *testing.T) {
	jobs := "GET /actions/runs/7/jobs?limit=50&page=1"
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		routes  map[string]func(http.ResponseWriter)
		want    []forge.Job
		wantErr error
	}{
		{
			name: "jobs and steps",
			routes: map[string]func(http.ResponseWriter){jobs: answer(http.StatusOK, `{"total_count":2,"jobs":[
				{"id":70,"run_id":7,"name":"test","status":"completed","conclusion":"Failure","html_url":"https://git/o/r/actions/runs/1/jobs/0",
				 "started_at":"2026-12-01T10:00:00Z","completed_at":"2026-12-01T10:00:05Z","steps":[
					{"number":1,"name":"checkout","status":"completed","conclusion":"success","started_at":"2026-12-01T10:00:00Z","completed_at":"2026-12-01T10:00:01Z"},
					{"number":2,"name":"go test","status":"completed","conclusion":"failure","started_at":"2026-12-01T10:00:02Z","completed_at":"2026-12-01T10:00:05Z"},
					{"number":3,"name":"upload","status":"skipped","started_at":"1970-01-01T00:00:00Z","completed_at":"1970-01-01T00:00:00Z"}]},
				{"id":71,"run_id":7,"name":"lint","status":"waiting","started_at":"1970-01-01T00:00:00Z"}]}`)},
			want: []forge.Job{
				{ID: 70, RunID: 7, Name: "test", Status: forge.RunCompleted, Conclusion: forge.RunFailure, URL: "https://git/o/r/actions/runs/1/jobs/0", Started: at, Completed: at.Add(5 * time.Second), Steps: []forge.Step{
					{Number: 1, Name: "checkout", Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Started: at, Completed: at.Add(time.Second)},
					{Number: 2, Name: "go test", Status: forge.RunCompleted, Conclusion: forge.RunFailure, Started: at.Add(2 * time.Second), Completed: at.Add(5 * time.Second)},
					{Number: 3, Name: "upload", Status: forge.RunCompleted, Conclusion: "skipped"},
				}},
				{ID: 71, RunID: 7, Name: "lint", Status: forge.RunQueued},
			},
		},
		{
			name:    "an unknown run listed with no job",
			routes:  map[string]func(http.ResponseWriter){jobs: answer(http.StatusOK, `{"total_count":0,"jobs":[]}`)},
			wantErr: forge.ErrNotFound,
		},
		{
			name: "a known run with no job",
			routes: map[string]func(http.ResponseWriter){
				jobs:                  answer(http.StatusOK, `{"jobs":[]}`),
				"GET /actions/runs/7": answer(http.StatusOK, `{"id":7,"status":"queued"}`),
			},
		},
		{name: "a Gitea without the API", wantErr: forge.ErrNotFound},
		{name: "no Actions access", routes: map[string]func(http.ResponseWriter){jobs: answer(http.StatusForbidden, `{"message":"forbidden"}`)}, wantErr: forge.ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := fakeActions(t, tt.routes)
			got, err := c.RunJobs(context.Background(), 7)
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("RunJobs = %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestJobLog(t *testing.T) {
	logPath := "GET /actions/jobs/70/logs"
	tests := []struct {
		name    string
		routes  map[string]func(http.ResponseWriter)
		want    string
		wantErr error
	}{
		{name: "plain text", routes: map[string]func(http.ResponseWriter){logPath: answer(http.StatusOK, "2026-12-01T10:00:02Z FAIL ***\n")}, want: "2026-12-01T10:00:02Z FAIL ***\n"},
		{name: "empty", routes: map[string]func(http.ResponseWriter){logPath: answer(http.StatusOK, "")}, want: ""},
		{name: "unknown job", wantErr: forge.ErrNotFound},
		{name: "no Actions access", routes: map[string]func(http.ResponseWriter){logPath: answer(http.StatusForbidden, `{"message":"forbidden"}`)}, wantErr: forge.ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := fakeActions(t, tt.routes)
			got, err := c.JobLog(context.Background(), 70)
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("JobLog = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestJobLogKeepsTheEndOfALongLog(t *testing.T) {
	long := strings.Repeat("x", forge.JobLogLimit) + "the end\n"
	c, _ := fakeActions(t, map[string]func(http.ResponseWriter){"GET /actions/jobs/70/logs": answer(http.StatusOK, long)})
	got, err := c.JobLog(context.Background(), 70)
	if err != nil || len(got) != forge.JobLogLimit || !strings.HasSuffix(got, "the end\n") {
		t.Errorf("JobLog = %d bytes ending %q, %v; want %d ending with the log's end", len(got), got[max(0, len(got)-8):], err, forge.JobLogLimit)
	}
}

func TestActiveRuns(t *testing.T) {
	list := func(status string, page int) string {
		return fmt.Sprintf("GET /actions/runs?limit=50&page=%d&status=%s", page, status)
	}
	none := answer(http.StatusOK, `{"workflow_runs":[]}`)
	full := make([]string, 50)
	for i := range full {
		full[i] = fmt.Sprintf(`{"id":%d,"status":"queued","path":"ci.yaml@refs/heads/main"}`, 100+i)
	}
	tests := []struct {
		name    string
		routes  map[string]func(http.ResponseWriter)
		want    []int64
		wantErr string
	}{
		{name: "none", routes: map[string]func(http.ResponseWriter){list("queued", 1): none, list("waiting", 1): none, list("in_progress", 1): none}},
		{
			name: "of the workflow, each once, newest first, over the pages and when the filter is ignored",
			routes: map[string]func(http.ResponseWriter){
				list("queued", 1):      answer(http.StatusOK, `{"workflow_runs":[`+strings.Join(full, ",")+`]}`),
				list("queued", 2):      answer(http.StatusOK, `{"workflow_runs":[{"id":3,"status":"queued","path":"agents.yaml@refs/heads/main"},{"id":4,"status":"completed","conclusion":"success","path":"agents.yaml@refs/heads/main"}]}`),
				list("waiting", 1):     none,
				list("in_progress", 1): answer(http.StatusOK, `{"workflow_runs":[{"id":3,"status":"running","path":"agents.yaml@refs/heads/main"},{"id":9,"status":"running","path":"agents.yaml@refs/heads/main"}]}`),
			},
			want: []int64{9, 3},
		},
		{
			name:    "a run without a workflow name",
			routes:  map[string]func(http.ResponseWriter){list("queued", 1): answer(http.StatusOK, `{"workflow_runs":[{"id":3,"status":"queued"}]}`)},
			wantErr: "run 3 has no workflow name",
		},
		{
			name:    "no permission",
			routes:  map[string]func(http.ResponseWriter){list("queued", 1): answer(http.StatusForbidden, `{"message":"forbidden"}`)},
			wantErr: forge.ErrForbidden.Error(),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := fakeActions(t, tt.routes)
			runs, err := c.ActiveRuns(context.Background(), "agents.yaml")
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			var ids []int64
			for _, r := range runs {
				ids = append(ids, r.ID)
			}
			if err != nil || !reflect.DeepEqual(ids, tt.want) {
				t.Errorf("ActiveRuns = %v, %v; want %v", ids, err, tt.want)
			}
		})
	}
}

// AC-19 of #822: the request of a rerun, and what each answer of Gitea means.
func TestRerunRun(t *testing.T) {
	tests := map[string]struct {
		status  int
		body    string
		want    error
		refused string
		passing bool
	}{
		"accepted":                       {status: http.StatusCreated, body: `{"id":7}`},
		"accepted, no body":              {status: http.StatusNoContent},
		"an unknown run, or no such API": {status: http.StatusNotFound, body: `{"message":"not found"}`, want: forge.ErrNotFound},
		"the token lacks the scope":      {status: http.StatusForbidden, body: `{"message":"token does not have at least one of required scope(s)"}`, want: forge.ErrForbidden},
		"the run has not ended":          {status: http.StatusBadRequest, body: `{"message":"this workflow run is not done"}`, refused: "this workflow run is not done"},
		"a refusal with no message":      {status: http.StatusConflict, refused: "HTTP 409"},
		"a platform error":               {status: http.StatusBadGateway, body: "bad gateway", passing: true},
		"a rate limit":                   {status: http.StatusTooManyRequests, passing: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			c, requests := fakeActions(t, map[string]func(http.ResponseWriter){"POST /actions/runs/7/rerun": answer(tt.status, tt.body)})
			err := c.RerunRun(context.Background(), 7)
			var refused *forge.RerunRefusedError
			isRefusal := errors.As(err, &refused)
			switch {
			case tt.passing:
				if err == nil || isRefusal || errors.Is(err, forge.ErrForbidden) || errors.Is(err, forge.ErrNotFound) {
					t.Errorf("err = %v, want a passing cause", err)
				}
			case tt.refused != "":
				if !isRefusal || refused.Reason != tt.refused {
					t.Errorf("err = %v, want a refusal: %s", err, tt.refused)
				}
			case isRefusal || !errors.Is(err, tt.want):
				t.Errorf("err = %v, want %v", err, tt.want)
			}
			if want := []string{"POST /actions/runs/7/rerun"}; !reflect.DeepEqual(*requests, want) {
				t.Errorf("requests = %q, want %q", *requests, want)
			}
		})
	}
}
