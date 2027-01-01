package workflowfile

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// RunnerImage is the repository of the runner image: the jobs of the harness's own repository run in it,
// and so do those that releases up to v0.13.0 generated. It is a literal, because install mode no longer
// has an image and these workflows must still be recognised.
const RunnerImage = "git.cbx95.kitesize.fr/ai-bot/harness-runner"

// RunnerTag is the tag of the harness runner image, for example v0.13.0-go, and false when the image is
// another one.
func RunnerTag(image string) (string, bool) {
	rest, ok := strings.CutPrefix(image, RunnerImage+":")
	if !ok || rest == "" {
		return "", false
	}
	tag, _, _ := strings.Cut(rest, "@")
	return tag, tag != ""
}

// Job is a job of a workflow file. Each of its methods reads one key, and fails for that key alone.
type Job struct {
	runsOn, container, timeout yaml.Node
	env                        map[string]yaml.Node
}

// Jobs reads the jobs of a workflow file, by id.
func Jobs(content string) (map[string]Job, error) {
	var file struct {
		Jobs map[string]struct {
			RunsOn    yaml.Node            `yaml:"runs-on"`
			Container yaml.Node            `yaml:"container"`
			Timeout   yaml.Node            `yaml:"timeout-minutes"`
			Env       map[string]yaml.Node `yaml:"env"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(content), &file); err != nil {
		return nil, err
	}
	jobs := make(map[string]Job, len(file.Jobs))
	for id, j := range file.Jobs {
		jobs[id] = Job{runsOn: *resolve(&j.RunsOn), container: *resolve(&j.Container), timeout: *resolve(&j.Timeout), env: j.Env}
	}
	return jobs, nil
}

// Env is the value of a variable of the job's env, as written; empty when it is not set there.
func (j Job) Env(name string) string {
	n := j.env[name]
	return resolve(&n).Value
}

// The keys of a job that Written shows.
const (
	KeyRunsOn    = "runs-on"
	KeyContainer = "container"
	KeyTimeout   = "timeout-minutes"
)

// Written is the value of a key of the job as YAML on one line, for a value that its reader refuses; empty
// when the job lacks the key.
func (j Job) Written(key string) string {
	n := map[string]yaml.Node{KeyRunsOn: j.runsOn, KeyContainer: j.container, KeyTimeout: j.timeout}[key]
	if n.Kind == 0 {
		return ""
	}
	out, err := yaml.Marshal(new(flowCopy).node(&n, false))
	if err != nil {
		return n.Value // empty but for a scalar
	}
	return strings.Join(strings.Fields(string(out)), " ")
}

// maxAliased is how many nodes the aliases of one value may add to its copy. Aliases of aliases grow it
// exponentially, so without a limit a file of a few hundred bytes takes all the memory.
const maxAliased = 100

// flowCopy copies one value in flow style, without its comments and with its aliases resolved.
type flowCopy struct {
	aliased int // the nodes copied through an alias so far, in the whole value
}

// node is the copy of a node; aliased tells whether an alias led to it, and within are the nodes that hold
// it. An alias of one of them has no end, so it stays as written, and so does each alias past maxAliased.
func (f *flowCopy) node(n *yaml.Node, aliased bool, within ...*yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		name := n.Value
		n = resolve(n)
		if f.aliased >= maxAliased || slices.Contains(within, n) {
			return &yaml.Node{Kind: yaml.ScalarNode, Value: "*" + name}
		}
		aliased = true
	}
	if aliased {
		f.aliased++
	}
	out := &yaml.Node{Kind: n.Kind, Tag: n.Tag, Value: n.Value, Style: n.Style | yaml.FlowStyle}
	within = append(slices.Clone(within), n)
	for _, c := range n.Content {
		out.Content = append(out.Content, f.node(c, aliased, within...))
	}
	return out
}

// RunsOn are the labels of runs-on, as written: one label, or a list of them. The form that names a group
// of runners has no labels to give, so it is an error rather than a guess.
func (j Job) RunsOn() ([]string, error) {
	n := j.runsOn
	switch n.Kind {
	case 0:
		return nil, nil
	case yaml.ScalarNode:
		return []string{n.Value}, nil
	case yaml.SequenceNode:
		out := make([]string, 0, len(n.Content))
		for _, c := range n.Content {
			if c = resolve(c); c.Kind != yaml.ScalarNode {
				return nil, fmt.Errorf("line %d: a label must be a string", c.Line)
			}
			out = append(out, c.Value)
		}
		return out, nil
	}
	return nil, fmt.Errorf("line %d: only a label or a list of labels can be moved to project.yaml; set runners by hand", n.Line)
}

// Container is the job's container, written as a bare image or as a mapping: its image, empty when the job
// runs on the runner itself, and its docker options.
func (j Job) Container() (image, options string, err error) {
	n := j.container
	switch n.Kind {
	case 0:
		return "", "", nil
	case yaml.ScalarNode:
		return n.Value, "", nil
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			switch value := resolve(n.Content[i+1]).Value; n.Content[i].Value {
			case "image":
				image = value
			case "options":
				options = strings.TrimSpace(value)
			}
		}
		return image, options, nil
	}
	return "", "", fmt.Errorf("line %d: expected an image or a mapping", n.Line)
}

// TimeoutMinutes is the job's time limit, 0 when it has none. One that is not a whole number, such as an
// expression, is an error.
func (j Job) TimeoutMinutes() (int, error) {
	n := j.timeout
	if n.Kind == 0 {
		return 0, nil
	}
	minutes, err := strconv.Atoi(n.Value)
	if err != nil {
		return 0, fmt.Errorf("line %d: the time limit %q is not a whole number of minutes", n.Line, n.Value)
	}
	return minutes, nil
}
