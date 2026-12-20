package gitea

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// Run reads an Actions run by its id (GITHUB_RUN_ID): GET /repos/{owner}/{repo}/actions/runs/{id}.
func (c *Client) Run(ctx context.Context, id int64) (forge.Run, error) {
	var r struct {
		ID         int64  `json:"id"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
	}
	if err := c.do(ctx, http.MethodGet, c.repoPath("/actions/runs/%d", id), nil, &r); err != nil {
		return forge.Run{}, fmt.Errorf("read run %d: %w", id, err)
	}
	run := forge.Run{ID: id, Status: forge.RunStatus(r.Status)}
	if run.Ended() {
		run.Conclusion = strings.ToLower(r.Conclusion)
		if run.Conclusion == "" { // an older Gitea gives the outcome as the status
			run.Conclusion = strings.ToLower(r.Status)
		}
	}
	return run, nil
}
