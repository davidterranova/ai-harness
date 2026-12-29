package forge

import (
	"strings"
	"testing"
)

// A platform that ignores the status filter would list its whole history: the read stops with an error
// rather than leave a run out.
func TestListActiveRunsRefusesAListTooLongToRead(t *testing.T) {
	pages := 0
	_, err := ListActiveRuns("agents.yaml", []string{RunQueued}, func(string, int) ([]Run, bool, error) {
		pages++
		return []Run{{ID: int64(pages), Status: RunCompleted, Workflow: "agents.yaml"}}, false, nil
	})
	if err == nil || !strings.Contains(err.Error(), "over 10 pages") || pages != maxActivePages {
		t.Errorf("read %d pages, err = %v", pages, err)
	}
}
