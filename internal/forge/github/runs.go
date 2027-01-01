package github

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

// apiRun is an Actions run as the API gives it.
type apiRun struct {
	ID         int64  `json:"id"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HeadSHA    string `json:"head_sha"`
	Path       string `json:"path"`
	HTMLURL    string `json:"html_url"`
}

func (r apiRun) run() forge.Run {
	run := forge.Run{ID: r.ID, Status: forge.RunStatus(r.Status), Commit: r.HeadSHA, Workflow: forge.WorkflowName(r.Path), URL: r.HTMLURL}
	if run.Ended() {
		run.Conclusion = strings.ToLower(r.Conclusion)
	}
	return run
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
	job := forge.Job{
		ID: j.ID, RunID: j.RunID, Name: j.Name, Status: forge.RunStatus(j.Status), Conclusion: strings.ToLower(j.Conclusion),
		URL: j.HTMLURL, Started: j.StartedAt, Completed: j.CompletedAt,
	}
	for _, s := range j.Steps {
		job.Steps = append(job.Steps, forge.Step{
			Number: s.Number, Name: s.Name, Status: forge.RunStatus(s.Status), Conclusion: strings.ToLower(s.Conclusion),
			Started: s.StartedAt, Completed: s.CompletedAt,
		})
	}
	// GitHub gives a start time to every job. One that ended with no step never reached a runner.
	if job.Status == forge.RunCompleted && len(job.Steps) == 0 {
		job.Started = time.Time{}
	}
	return job
}

// Run reads an Actions run by its id (GITHUB_RUN_ID): GET /repos/{owner}/{repo}/actions/runs/{id}.
// The App needs the Actions: read permission; without it the call is forge.ErrForbidden.
func (c *Client) Run(ctx context.Context, id int64) (forge.Run, error) {
	var r apiRun
	if err := c.do(ctx, http.MethodGet, c.repoPath("/actions/runs/%d", id), nil, &r); err != nil {
		return forge.Run{}, fmt.Errorf("read run %d: %w", id, err)
	}
	r.ID = id
	return r.run(), nil
}

// CommitRuns lists the runs of a commit, every page: GET /repos/{owner}/{repo}/actions/runs?head_sha=.
// A run of another commit, should the filter be ignored, is left out.
func (c *Client) CommitRuns(ctx context.Context, sha string) ([]forge.Run, error) {
	var runs []forge.Run
	for page := 1; ; page++ {
		q := url.Values{"head_sha": {sha}, "per_page": {strconv.Itoa(pageSize)}, "page": {strconv.Itoa(page)}}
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

// activeStatuses are the values of the status filter for the runs that have not ended, the queued ones
// first.
var activeStatuses = []string{"queued", "requested", "waiting", "pending", "in_progress"}

// ActiveRuns lists the active runs of a workflow file, one list for each status:
// GET /repos/{owner}/{repo}/actions/runs?status=. The App needs the Actions: read permission; without it
// the call is forge.ErrForbidden.
func (c *Client) ActiveRuns(ctx context.Context, workflow string) ([]forge.Run, error) {
	return forge.ListActiveRuns(workflow, activeStatuses, func(status string, page int) ([]forge.Run, bool, error) {
		q := url.Values{"status": {status}, "per_page": {strconv.Itoa(pageSize)}, "page": {strconv.Itoa(page)}}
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

// RunJobs lists the jobs of a run's latest attempt: GET /repos/{owner}/{repo}/actions/runs/{id}/jobs.
func (c *Client) RunJobs(ctx context.Context, runID int64) ([]forge.Job, error) {
	var jobs []forge.Job
	for page := 1; ; page++ {
		q := url.Values{"filter": {"latest"}, "per_page": {strconv.Itoa(pageSize)}, "page": {strconv.Itoa(page)}}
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
			return jobs, nil
		}
	}
}

// RerunRun starts every job of a completed run again: POST /repos/{owner}/{repo}/actions/runs/{id}/rerun. The
// App needs the Actions: write permission; without it the call is forge.ErrForbidden.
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

// rerunRefused tells a refusal of this run from a missing right, an unknown run and a passing cause. GitHub
// answers 403 for a missing right and for a run it does not rerun (one that runs, or that is too old): only the
// message tells them apart.
func rerunRefused(e *APIError) bool {
	switch e.Status {
	case http.StatusNotFound, http.StatusGone, http.StatusRequestTimeout:
		return false
	case http.StatusForbidden:
		m := strings.ToLower(e.Message)
		return !rateLimited(e) && !strings.Contains(m, "resource not accessible") && !strings.Contains(m, "must have admin rights")
	}
	return e.Status >= 400 && e.Status < 500 && !rateLimited(e)
}

// JobLog reads a job's log: GET /repos/{owner}/{repo}/actions/jobs/{id}/logs answers with a redirect
// to a signed URL on another host. The client does not follow it with its credentials: it reads the
// signed URL with none, so the token never reaches that host (NFR-2). A log over forge.JobLogLimit is
// cut to its end.
func (c *Client) JobLog(ctx context.Context, jobID int64) (string, error) {
	log, err := c.jobLog(ctx, c.repoPath("/actions/jobs/%d/logs", jobID))
	if err != nil {
		return "", fmt.Errorf("read the log of job %d: %w", jobID, err)
	}
	return log, nil
}

func (c *Client) jobLog(ctx context.Context, path string) (string, error) {
	auth, err := c.authorization(ctx)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.api+path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	stay := *c.http
	stay.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := stay.Do(req)
	if err != nil {
		return "", fmt.Errorf("github: GET %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		loc, err := resp.Location()
		if err != nil {
			return "", fmt.Errorf("github: GET %s: redirect: %w", path, err)
		}
		return c.signedLog(ctx, loc.String())
	case resp.StatusCode >= 400:
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		return "", apiError(http.MethodGet, path, resp.StatusCode, raw)
	}
	return forge.ReadTail(resp.Body, forge.JobLogLimit)
}

// signedLog reads a log at the signed URL the API pointed to, with no Authorization header: the URL
// carries its own short-lived grant.
func (c *Client) signedLog(ctx context.Context, location string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, location, nil)
	if err != nil {
		return "", err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("github: GET the signed log URL: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("github: GET the signed log URL: HTTP %d", resp.StatusCode)
	}
	return forge.ReadTail(resp.Body, forge.JobLogLimit)
}
