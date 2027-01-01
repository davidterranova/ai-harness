package upgrade

import (
	"fmt"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflowfile"
)

// RunnerImage is the repository of the runner image that releases up to v0.13.0 pinned in the
// generated workflows.
const RunnerImage = workflowfile.RunnerImage

// Names of the jobs whose runner the migration keeps: the agents' job of agents.yaml and the board
// sync of harness.yaml.
const (
	agentJob = "dispatch"
	syncJob  = "board-sync"
)

// jobFacts is what a generated workflow says about one job.
type jobFacts struct {
	// Found is false when the file has no such job.
	Found bool
	// RunsOn are the labels of runs-on, as written.
	RunsOn []string
	// Image is the job's container image, empty when it runs on the runner itself.
	Image string
	// Options are the docker options of that container.
	Options string
	// Version is the HARNESS_VERSION of the job's env, which install-mode workflows set.
	Version string
}

// parseJob reads the job of a workflow file. The path only names the file in errors.
func parseJob(path, raw, job string) (jobFacts, error) {
	jobs, err := workflowfile.Jobs(raw)
	if err != nil {
		return jobFacts{}, fmt.Errorf("%s: cannot parse the workflow: %w", path, err)
	}
	j, ok := jobs[job]
	if !ok {
		return jobFacts{}, nil
	}
	runsOn, err := j.RunsOn()
	if err != nil {
		return jobFacts{}, fmt.Errorf("%s: runs-on of job %s: %w", path, job, err)
	}
	image, options, err := j.Container()
	if err != nil {
		return jobFacts{}, fmt.Errorf("%s: container of job %s: %w", path, job, err)
	}
	return jobFacts{Found: true, RunsOn: runsOn, Image: image, Options: options, Version: j.Env(onboard.VersionEnv)}, nil
}

// entry is the key and the value of a mapping's entry, nil when it has none.
func entry(n *yaml.Node, key string) (k, v *yaml.Node) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i], n.Content[i+1]
		}
	}
	return nil, nil
}
