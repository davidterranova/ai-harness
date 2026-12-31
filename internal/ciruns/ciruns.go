// Package ciruns selects the Actions runs that say what the CI of a commit is worth, for the CI rounds
// of internal/dispatch and the merge of internal/upgrade. A leaf: it imports only forge.
package ciruns

import (
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// Latest returns the latest run of each workflow among the runs of a commit, newest first. The engine's
// own workflows are left out: their runs never count as CI.
func Latest(runs []forge.Run) []forge.Run {
	latest := map[string]forge.Run{}
	for _, r := range runs {
		if IsEngineWorkflow(r.Workflow) {
			continue
		}
		if l, ok := latest[r.Workflow]; !ok || r.ID > l.ID {
			latest[r.Workflow] = r
		}
	}
	out := make([]forge.Run, 0, len(latest))
	for _, r := range latest {
		out = append(out, r)
	}
	forge.SortRunsNewestFirst(out)
	return out
}

// IsEngineWorkflow reports whether a workflow file is one of the engine's own that can run on a pull
// request's head: agents.yaml, which runs `harness dispatch`, and harness.yaml, which runs `harness
// reconcile`, also when CI ends (#794).
func IsEngineWorkflow(file string) bool {
	switch file {
	case "agents.yaml", "agents.yml", "harness.yaml", "harness.yml":
		return true
	}
	return false
}
