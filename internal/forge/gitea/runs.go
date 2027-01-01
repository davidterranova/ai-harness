package gitea

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// apiRun is an Actions run as the API gives it. Gitea's path is the workflow file with its ref,
// "ci.yaml@refs/heads/main".
type apiRun struct {
	ID         int64  `json:"id"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HeadSHA    string `json:"head_sha"`
	Path       string `json:"path"`
	HTMLURL    string `json:"html_url"`
}

func (r apiRun) run() forge.Run {
	status, conclusion := outcome(r.Status, r.Conclusion)
	return forge.Run{ID: r.ID, Status: status, Conclusion: conclusion, Commit: r.HeadSHA, Workflow: forge.WorkflowName(r.Path), URL: r.HTMLURL}
}

// outcome normalises a status and a conclusion: the conclusion is kept, lowercased, once the status is
// completed, and an older Gitea that gives the outcome as the status has it as the conclusion too.
func outcome(status, conclusion string) (string, string) {
	s := forge.RunStatus(status)
	if s != forge.RunCompleted {
		return s, ""
	}
	if conclusion == "" {
		conclusion = status
	}
	return s, strings.ToLower(conclusion)
}

// apiJob is a job of an Actions run as the API gives it.
type apiJob struct {
	ID          int64     `json:"id"`
	RunID       int64     `json:"run_id"`
	Name        string    `json:"name"`
	Status      string    `json:"status"`
	Conclusion  string    `json:"conclusion"`
	HTMLURL     string    `json:"html_url"`
	StartedAt   time.Time `json:"started_at"`
	CompletedAt time.Time `json:"completed_at"`
	Steps       []struct {
		Number      int       `json:"number"`
		Name        string    `json:"name"`
		Status      string    `json:"status"`
		Conclusion  string    `json:"conclusion"`
		StartedAt   time.Time `json:"started_at"`
		CompletedAt time.Time `json:"completed_at"`
	} `json:"steps"`
}

func (j apiJob) job() forge.Job {
	status, conclusion := outcome(j.Status, j.Conclusion)
	job := forge.Job{
		ID: j.ID, RunID: j.RunID, Name: j.Name, Status: status, Conclusion: conclusion, URL: j.HTMLURL,
		Started: unset(j.StartedAt), Completed: unset(j.CompletedAt),
	}
	for _, s := range j.Steps {
		status, conclusion := outcome(s.Status, s.Conclusion)
		job.Steps = append(job.Steps, forge.Step{
			Number: s.Number, Name: s.Name, Status: status, Conclusion: conclusion,
			Started: unset(s.StartedAt), Completed: unset(s.CompletedAt),
		})
	}
	return job
}

// unset is the zero time for Gitea's "not yet" times, which it gives as the Unix epoch.
func unset(t time.Time) time.Time {
	if t.Unix() <= 0 {
		return time.Time{}
	}
	return t
}

// Run reads an Actions run by its id (GITHUB_RUN_ID): GET /repos/{owner}/{repo}/actions/runs/{id}.
func (c *Client) Run(ctx context.Context, id int64) (forge.Run, error) {
	var r apiRun
	if err := c.do(ctx, http.MethodGet, c.repoPath("/actions/runs/%d", id), nil, &r); err != nil {
		return forge.Run{}, fmt.Errorf("read run %d: %w", id, err)
	}
	r.ID = id
	return r.run(), nil
}

// CommitRuns lists the runs of a commit, every page: GET /repos/{owner}/{repo}/actions/runs?head_sha=.
// A Gitea that ignores the filter lists every run, so the runs of other commits are left out here.
func (c *Client) CommitRuns(ctx context.Context, sha string) ([]forge.Run, error) {
	var runs []forge.Run
	for page := 1; ; page++ {
		q := url.Values{"head_sha": {sha}, "limit": {strconv.Itoa(pageSize)}, "page": {strconv.Itoa(page)}}
		var r struct {
			Runs []apiRun `json:"workflow_runs"`
		}
		if err := c.do(ctx, http.MethodGet, c.repoPath("/actions/runs?%s", q.Encode()), nil, &r); err != nil {
			return nil, fmt.Errorf("list the runs of %s: %w", sha, err)
		}
		for _, run := range r.Runs {
			if run.HeadSHA == sha {
				runs = append(runs, run.run())
			}
		}
		if len(r.Runs) < pageSize {
			break
		}
	}
	forge.SortRunsNewestFirst(runs)
	return runs, nil
}

// activeStatuses are the values of Gitea's status filter for the runs that have not ended, the queued
// ones first. The filter takes GitHub's words: a run waiting for a runner is "queued", a blocked one
// "waiting", a running one "in_progress".
var activeStatuses = []string{"queued", "waiting", "in_progress"}

// ActiveRuns lists the active runs of a workflow file, one list for each status:
// GET /repos/{owner}/{repo}/actions/runs?status=.
func (c *Client) ActiveRuns(ctx context.Context, workflow string) ([]forge.Run, error) {
	return forge.ListActiveRuns(workflow, activeStatuses, func(status string, page int) ([]forge.Run, bool, error) {
		q := url.Values{"status": {status}, "limit": {strconv.Itoa(pageSize)}, "page": {strconv.Itoa(page)}}
		var r struct {
			Runs []apiRun `json:"workflow_runs"`
		}
		if err := c.do(ctx, http.MethodGet, c.repoPath("/actions/runs?%s", q.Encode()), nil, &r); err != nil {
			return nil, false, err
		}
		runs := make([]forge.Run, len(r.Runs))
		for i, run := range r.Runs {
			runs[i] = run.run()
		}
		return runs, len(runs) < pageSize, nil
	})
}

// RunJobs lists the jobs of a run: GET /repos/{owner}/{repo}/actions/runs/{id}/jobs. Gitea reruns a
// job in place, so these are its latest attempt.
func (c *Client) RunJobs(ctx context.Context, runID int64) ([]forge.Job, error) {
	var jobs []forge.Job
	for page := 1; ; page++ {
		q := url.Values{"limit": {strconv.Itoa(pageSize)}, "page": {strconv.Itoa(page)}}
		var r struct {
			Jobs []apiJob `json:"jobs"`
		}
		if err := c.do(ctx, http.MethodGet, c.repoPath("/actions/runs/%d/jobs?%s", runID, q.Encode()), nil, &r); err != nil {
			return nil, fmt.Errorf("list the jobs of run %d: %w", runID, err)
		}
		for _, j := range r.Jobs {
			jobs = append(jobs, j.job())
		}
		if len(r.Jobs) < pageSize {
			break
		}
	}
	if len(jobs) == 0 { // a run has a job; a Gitea may list none for a run that does not exist
		if _, err := c.Run(ctx, runID); err != nil {
			return nil, fmt.Errorf("list the jobs of run %d: %w", runID, err)
		}
	}
	return jobs, nil
}

// RerunRun starts every job of a completed run again: POST /repos/{owner}/{repo}/actions/runs/{id}/rerun. A
// Gitea without this operation answers 404, as for an unknown run. Its 403 is always a missing right: of the
// user on the repository, or of the token's scope.
func (c *Client) RerunRun(ctx context.Context, runID int64) error {
	err := c.do(ctx, http.MethodPost, c.repoPath("/actions/runs/%d/rerun", runID), nil, nil)
	if err == nil {
		return nil
	}
	var api *APIError
	if errors.As(err, &api) && rerunRefused(api) {
		err = &forge.RerunRefusedError{Reason: mergeReason(api)}
	}
	return fmt.Errorf("rerun run %d: %w", runID, err)
}

// rerunRefused tells a refusal of this run from a missing right, an unknown run and a passing cause.
func rerunRefused(e *APIError) bool {
	switch e.Status {
	case http.StatusForbidden, http.StatusNotFound, http.StatusRequestTimeout, http.StatusTooManyRequests:
		return false
	}
	return e.Status >= 400 && e.Status < 500
}

// JobLog reads a job's log, plain text: GET /repos/{owner}/{repo}/actions/jobs/{id}/logs. A log over
// forge.JobLogLimit is cut to its end.
func (c *Client) JobLog(ctx context.Context, jobID int64) (string, error) {
	log, err := c.text(ctx, c.repoPath("/actions/jobs/%d/logs", jobID))
	if err != nil {
		return "", fmt.Errorf("read the log of job %d: %w", jobID, err)
	}
	return log, nil
}

// text GETs a plain-text answer, as do authenticates and maps errors, and keeps its last
// forge.JobLogLimit bytes.
func (c *Client) text(ctx context.Context, path string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "token "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("gitea: GET %s: %w%s", path, err, localNetworkHint(req.URL.Hostname(), err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return "", apiError(http.MethodGet, path, resp.StatusCode, raw)
	}
	return forge.ReadTail(resp.Body, forge.JobLogLimit)
}
