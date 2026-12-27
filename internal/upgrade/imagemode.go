package upgrade

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// RunnerImage is the repository of the runner image that releases up to v0.13.0 pinned in the
// generated workflows. It is a literal, not onboard.Image, because install mode no longer has an
// image and this package must still recognise the old workflows.
const RunnerImage = "git.cbx95.kitesize.fr/ai-bot/harness-runner"

// Names of the jobs whose runner the migration keeps: the agents' job of agents.yaml and the board
// sync of harness.yaml.
const (
	agentJob = "dispatch"
	syncJob  = "board-sync"
)

// versionEnv is the variable of an install-mode job that names the release it installs.
const versionEnv = "HARNESS_VERSION"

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
	var doc struct {
		Jobs map[string]struct {
			RunsOn    yaml.Node            `yaml:"runs-on"`
			Container yaml.Node            `yaml:"container"`
			Env       map[string]yaml.Node `yaml:"env"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return jobFacts{}, fmt.Errorf("%s: cannot parse the workflow: %w", path, err)
	}
	j, ok := doc.Jobs[job]
	if !ok {
		return jobFacts{}, nil
	}
	runsOn, err := labels(j.RunsOn)
	if err != nil {
		return jobFacts{}, fmt.Errorf("%s: runs-on of job %s: %w", path, job, err)
	}
	image, options, err := container(j.Container)
	if err != nil {
		return jobFacts{}, fmt.Errorf("%s: container of job %s: %w", path, job, err)
	}
	return jobFacts{Found: true, RunsOn: runsOn, Image: image, Options: options, Version: j.Env[versionEnv].Value}, nil
}

// labels reads a runs-on: one label, or a list of them. The group form of GitHub cannot be kept as
// labels, so it is refused rather than guessed.
func labels(n yaml.Node) ([]string, error) {
	switch n.Kind {
	case 0:
		return nil, nil
	case yaml.ScalarNode:
		return []string{n.Value}, nil
	case yaml.SequenceNode:
		out := make([]string, 0, len(n.Content))
		for _, c := range n.Content {
			if c.Kind != yaml.ScalarNode {
				return nil, fmt.Errorf("line %d: a label must be a string", c.Line)
			}
			out = append(out, c.Value)
		}
		return out, nil
	}
	return nil, fmt.Errorf("line %d: only a label or a list of labels can be moved to project.yaml; set runners by hand", n.Line)
}

// container reads a job's container, a bare image or a mapping with an image and options.
func container(n yaml.Node) (image, options string, err error) {
	switch n.Kind {
	case 0:
		return "", "", nil
	case yaml.ScalarNode:
		return n.Value, "", nil
	case yaml.MappingNode:
		_, img := entry(&n, "image")
		_, opts := entry(&n, "options")
		if img != nil {
			image = img.Value
		}
		if opts != nil {
			options = strings.TrimSpace(opts.Value)
		}
		return image, options, nil
	}
	return "", "", fmt.Errorf("line %d: expected an image or a mapping", n.Line)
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

// runnerTag is the tag of the harness runner image, for example v0.13.0-go, and false when the
// image is another one.
func runnerTag(image string) (string, bool) {
	rest, ok := strings.CutPrefix(image, RunnerImage+":")
	if !ok || rest == "" {
		return "", false
	}
	tag, _, _ := strings.Cut(rest, "@")
	return tag, tag != ""
}
