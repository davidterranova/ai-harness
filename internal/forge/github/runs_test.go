package github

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
		reply   func(http.ResponseWriter, string)
		want    forge.Run
		wantErr error
	}{
		{name: "queued", reply: ok(`{"id":7,"status":"queued","conclusion":null}`), want: forge.Run{ID: 7, Status: forge.RunQueued}},
		{name: "requested", reply: ok(`{"id":7,"status":"requested"}`), want: forge.Run{ID: 7, Status: forge.RunQueued}},
		{name: "waiting", reply: ok(`{"id":7,"status":"waiting"}`), want: forge.Run{ID: 7, Status: forge.RunQueued}},
		{name: "pending", reply: ok(`{"id":7,"status":"pending"}`), want: forge.Run{ID: 7, Status: forge.RunQueued}},
		{name: "in progress", reply: ok(`{"id":7,"status":"in_progress","conclusion":null}`), want: forge.Run{ID: 7, Status: forge.RunInProgress}},
		{name: "success", reply: ok(`{"id":7,"status":"completed","conclusion":"success"}`), want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunSuccess}},
		{name: "failure", reply: ok(`{"id":7,"status":"completed","conclusion":"failure"}`), want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunFailure}},
		{name: "cancelled", reply: ok(`{"id":7,"status":"completed","conclusion":"cancelled"}`), want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunCancelled}},
		{name: "timed out", reply: ok(`{"id":7,"status":"completed","conclusion":"TIMED_OUT"}`), want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: "timed_out"}},
		{name: "commit, workflow and link", reply: ok(`{"id":7,"status":"completed","conclusion":"failure","head_sha":"abc","path":".github/workflows/ci.yaml","html_url":"https://github.com/o/r/actions/runs/7"}`), want: forge.Run{ID: 7, Status: forge.RunCompleted, Conclusion: forge.RunFailure, Commit: "abc", Workflow: "ci.yaml", URL: "https://github.com/o/r/actions/runs/7"}},
		{name: "no Actions permission", reply: reply(http.StatusForbidden, `{"message":"Resource not accessible by integration"}`), wantErr: forge.ErrForbidden},
		{name: "unknown run", reply: reply(http.StatusNotFound, `{"message":"Not Found"}`), wantErr: forge.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := newFake(t, map[string]func(http.ResponseWriter, string){"GET /actions/runs/7": tt.reply})
			got, err := c.Run(context.Background(), 7)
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

// actionsServer serves the Actions reads of o/r from routes keyed by method, path and query, and
// records each request with the Authorization header it carried.
func actionsServer(t *testing.T, routes map[string]func(http.ResponseWriter, *http.Request)) (*Client, *[]string) {
	t.Helper()
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/repos/o/r")
		if r.URL.RawQuery != "" {
			key += "?" + r.URL.RawQuery
		}
		requests = append(requests, key+" auth="+r.Header.Get("Authorization"))
		if h, ok := routes[key]; ok {
			h(w, r)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
	}))
	t.Cleanup(srv.Close)
	c, err := New(forge.Config{URL: "https://github.com", Token: "secret", Repo: "o/r"})
	if err != nil {
		t.Fatal(err)
	}
	c.api = srv.URL
	return c, &requests
}

func send(status int, body string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, body)
	}
}

func TestCommitRuns(t *testing.T) {
	page := "GET /actions/runs?head_sha=abc&page=1&per_page=100"
	tests := []struct {
		name    string
		routes  map[string]func(http.ResponseWriter, *http.Request)
		want    []forge.Run
		wantErr error
	}{
		{
			name: "the commit's runs, newest first, the others left out",
			routes: map[string]func(http.ResponseWriter, *http.Request){page: send(http.StatusOK, `{"total_count":3,"workflow_runs":[
				{"id":4,"status":"completed","conclusion":"timed_out","head_sha":"abc","path":".github/workflows/ci.yaml","html_url":"https://github.com/o/r/actions/runs/4"},
				{"id":5,"status":"completed","conclusion":"success","head_sha":"other","path":".github/workflows/ci.yaml"},
				{"id":8,"status":"queued","conclusion":null,"head_sha":"abc","path":".github/workflows/agents.yaml","html_url":"https://github.com/o/r/actions/runs/8"}]}`)},
			want: []forge.Run{
				{ID: 8, Status: forge.RunQueued, Commit: "abc", Workflow: "agents.yaml", URL: "https://github.com/o/r/actions/runs/8"},
				{ID: 4, Status: forge.RunCompleted, Conclusion: forge.RunTimedOut, Commit: "abc", Workflow: "ci.yaml", URL: "https://github.com/o/r/actions/runs/4"},
			},
		},
		{name: "no run", routes: map[string]func(http.ResponseWriter, *http.Request){page: send(http.StatusOK, `{"total_count":0,"workflow_runs":[]}`)}},
		{name: "no Actions permission", routes: map[string]func(http.ResponseWriter, *http.Request){page: send(http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)}, wantErr: forge.ErrForbidden},
		{name: "no such API", wantErr: forge.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := actionsServer(t, tt.routes)
			got, err := c.CommitRuns(context.Background(), "abc")
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("CommitRuns = %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestRunJobsReadsTheLatestAttempt(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	c, _ := actionsServer(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /actions/runs/7/jobs?filter=latest&page=1&per_page=100": send(http.StatusOK, `{"total_count":2,"jobs":[
			{"id":70,"run_id":7,"name":"test","status":"completed","conclusion":"failure","html_url":"https://github.com/o/r/actions/runs/7/job/70",
			 "started_at":"2026-12-01T10:00:00Z","completed_at":"2026-12-01T10:00:05Z","steps":[
				{"number":1,"name":"Set up job","status":"completed","conclusion":"success","started_at":"2026-12-01T10:00:00Z","completed_at":"2026-12-01T10:00:01Z"},
				{"number":2,"name":"go test","status":"completed","conclusion":"failure","started_at":"2026-12-01T10:00:02Z","completed_at":"2026-12-01T10:00:05Z"},
				{"number":3,"name":"Post","status":"queued","conclusion":null,"started_at":null,"completed_at":null}]},
			{"id":71,"run_id":7,"name":"lint","status":"in_progress","conclusion":null,"html_url":null,"started_at":"2026-12-01T10:00:00Z","completed_at":null,"steps":[]}]}`),
	})
	got, err := c.RunJobs(context.Background(), 7)
	want := []forge.Job{
		{ID: 70, RunID: 7, Name: "test", Status: forge.RunCompleted, Conclusion: forge.RunFailure, URL: "https://github.com/o/r/actions/runs/7/job/70", Started: at, Completed: at.Add(5 * time.Second), Steps: []forge.Step{
			{Number: 1, Name: "Set up job", Status: forge.RunCompleted, Conclusion: forge.RunSuccess, Started: at, Completed: at.Add(time.Second)},
			{Number: 2, Name: "go test", Status: forge.RunCompleted, Conclusion: forge.RunFailure, Started: at.Add(2 * time.Second), Completed: at.Add(5 * time.Second)},
			{Number: 3, Name: "Post", Status: forge.RunQueued},
		}},
		{ID: 71, RunID: 7, Name: "lint", Status: forge.RunInProgress, Started: at},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("RunJobs = %+v, %v\nwant %+v", got, err, want)
	}
	if _, err := c.RunJobs(context.Background(), 8); !errors.Is(err, forge.ErrNotFound) {
		t.Errorf("jobs of an unknown run: err = %v, want ErrNotFound", err)
	}
}

// NFR-2: the API's redirect to the signed log URL is read without the token.
func TestJobLogFollowsTheRedirectWithoutTheToken(t *testing.T) {
	var signedAuth []string
	signed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signedAuth = append(signedAuth, r.Header.Get("Authorization"))
		if r.URL.Query().Get("sig") != "s1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = fmt.Fprint(w, "2026-12-01T10:00:02.1234567Z ##[error]Process completed with exit code 1.\n")
	}))
	t.Cleanup(signed.Close)
	c, requests := actionsServer(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /actions/jobs/70/logs": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, signed.URL+"/log?sig=s1", http.StatusFound)
		},
		"GET /actions/jobs/71/logs": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, signed.URL+"/log?sig=expired", http.StatusFound)
		},
	})
	got, err := c.JobLog(context.Background(), 70)
	if err != nil || got != "2026-12-01T10:00:02.1234567Z ##[error]Process completed with exit code 1.\n" {
		t.Fatalf("JobLog = %q, %v", got, err)
	}
	if len(*requests) != 1 || !strings.HasSuffix((*requests)[0], "auth=Bearer secret") {
		t.Errorf("API requests = %q, want one with the token", *requests)
	}
	if len(signedAuth) != 1 || signedAuth[0] != "" {
		t.Errorf("signed URL requests carried Authorization %q, want none", signedAuth)
	}
	if _, err := c.JobLog(context.Background(), 71); err == nil {
		t.Error("an expired signed URL read as a log")
	}
}

func TestJobLog(t *testing.T) {
	tests := []struct {
		name    string
		reply   func(http.ResponseWriter, *http.Request)
		want    string
		wantErr error
	}{
		{name: "the log itself, no redirect", reply: send(http.StatusOK, "line\n"), want: "line\n"},
		{name: "an unknown job", wantErr: forge.ErrNotFound},
		{name: "no Actions permission", reply: send(http.StatusForbidden, `{"message":"Must have admin rights to Repository."}`), wantErr: forge.ErrForbidden},
		{name: "a redirect with nowhere to go", reply: send(http.StatusFound, ""), wantErr: http.ErrNoLocation},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			routes := map[string]func(http.ResponseWriter, *http.Request){}
			if tt.reply != nil {
				routes["GET /actions/jobs/70/logs"] = tt.reply
			}
			c, _ := actionsServer(t, routes)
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

func TestActiveRuns(t *testing.T) {
	list := func(status string) string { return "GET /actions/runs?page=1&per_page=100&status=" + status }
	body := func(status int, s string) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = fmt.Fprint(w, s)
		}
	}
	routes := map[string]func(http.ResponseWriter, *http.Request){}
	for _, status := range activeStatuses {
		routes[list(status)] = body(http.StatusOK, `{"workflow_runs":[]}`)
	}
	routes[list("queued")] = body(http.StatusOK, `{"workflow_runs":[{"id":3,"status":"queued","path":".github/workflows/agents.yaml"},{"id":5,"status":"queued","path":".github/workflows/ci.yaml"}]}`)
	routes[list("in_progress")] = body(http.StatusOK, `{"workflow_runs":[{"id":9,"status":"in_progress","path":".github/workflows/agents.yaml"},{"id":3,"status":"in_progress","path":".github/workflows/agents.yaml"}]}`)
	c, _ := actionsServer(t, routes)
	runs, err := c.ActiveRuns(context.Background(), "agents.yaml")
	if err != nil || len(runs) != 2 || runs[0].ID != 9 || runs[1].ID != 3 {
		t.Errorf("ActiveRuns = %+v, %v; want 9 then 3", runs, err)
	}

	routes[list("queued")] = body(http.StatusForbidden, `{"message":"Resource not accessible by integration"}`)
	c, _ = actionsServer(t, routes)
	if _, err := c.ActiveRuns(context.Background(), "agents.yaml"); !errors.Is(err, forge.ErrForbidden) {
		t.Errorf("without the Actions permission: %v", err)
	}
}

// AC-19 of #822: the request of a rerun, and what each answer of GitHub means. Its 403 has several causes.
func TestRerunRun(t *testing.T) {
	tests := map[string]struct {
		status  int
		body    string
		want    error
		refused string
		passing bool
	}{
		"accepted":              {status: http.StatusCreated, body: `{}`},
		"an unknown run":        {status: http.StatusNotFound, body: `{"message":"Not Found"}`, want: forge.ErrNotFound},
		"no Actions permission": {status: http.StatusForbidden, body: `{"message":"Resource not accessible by integration"}`, want: forge.ErrForbidden},
		"a token without it":    {status: http.StatusForbidden, body: `{"message":"Resource not accessible by personal access token"}`, want: forge.ErrForbidden},
		"a user without it":     {status: http.StatusForbidden, body: `{"message":"Must have admin rights to Repository."}`, want: forge.ErrForbidden},
		"the run goes on":       {status: http.StatusForbidden, body: `{"message":"This workflow is already running"}`, refused: "This workflow is already running"},
		"the run is too old":    {status: http.StatusForbidden, body: `{"message":"Unable to retry this workflow run because it was created over a month ago"}`, refused: "Unable to retry this workflow run because it was created over a month ago"},
		"a conflict":            {status: http.StatusConflict, body: `{"message":"no","errors":["why"]}`, refused: "no; why"},
		"a rate limit":          {status: http.StatusForbidden, body: `{"message":"You have exceeded a secondary rate limit."}`, passing: true},
		"too many requests":     {status: http.StatusTooManyRequests, passing: true},
		"a platform error":      {status: http.StatusBadGateway, body: "bad gateway", passing: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			c, requests := actionsServer(t, map[string]func(http.ResponseWriter, *http.Request){"POST /actions/runs/7/rerun": send(tt.status, tt.body)})
			err := c.RerunRun(context.Background(), 7)
			var refused *forge.RerunRefusedError
			isRefusal := errors.As(err, &refused)
			switch {
			case tt.passing:
				if err == nil || isRefusal || errors.Is(err, forge.ErrForbidden) || errors.Is(err, forge.ErrNotFound) {
					t.Errorf("err = %v, want a passing cause", err)
				}
			case tt.refused != "":
				if !isRefusal || refused.Reason != tt.refused || errors.Is(err, forge.ErrForbidden) {
					t.Errorf("err = %v, want a refusal: %s", err, tt.refused)
				}
			case isRefusal || !errors.Is(err, tt.want):
				t.Errorf("err = %v, want %v", err, tt.want)
			}
			if want := []string{"POST /actions/runs/7/rerun auth=Bearer secret"}; !reflect.DeepEqual(*requests, want) {
				t.Errorf("requests = %q, want %q", *requests, want)
			}
		})
	}
}

// FR-4 of #822: GitHub gives a start time to a job that no runner took; it has no step.
func TestAJobNoRunnerTookHasNoStart(t *testing.T) {
	c, _ := actionsServer(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET /actions/runs/7/jobs?filter=latest&page=1&per_page=100": send(http.StatusOK, `{"jobs":[
			{"id":70,"name":"queued","status":"completed","conclusion":"cancelled","started_at":"2026-12-01T10:00:00Z","completed_at":"2026-12-01T10:00:05Z","steps":[]},
			{"id":71,"name":"ran","status":"completed","conclusion":"cancelled","started_at":"2026-12-01T10:00:00Z","completed_at":"2026-12-01T10:00:05Z",
			 "steps":[{"number":1,"name":"Set up job","status":"completed","conclusion":"success"}]}]}`),
	})
	jobs, err := c.RunJobs(context.Background(), 7)
	if err != nil || len(jobs) != 2 {
		t.Fatalf("jobs = %+v, %v", jobs, err)
	}
	if !jobs[0].Started.IsZero() || jobs[1].Started.IsZero() {
		t.Errorf("starts = %s and %s, want none for the first only", jobs[0].Started, jobs[1].Started)
	}
}
