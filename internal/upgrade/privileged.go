package upgrade

import (
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// lastWithoutPrivileged is the last release whose engine refuses runners.agent.privileged. Its
// repositories that need the option added it to agents.yaml by hand, and each upgrade dropped it.
const lastWithoutPrivileged = "v0.16.0"

// withPrivileged returns the text of project.yaml with runners.agent.privileged set, under the
// container it is for, and nothing else changed; false when the file already has the key, whatever its
// value, or names no container.
func withPrivileged(raw string) (string, bool, error) {
	var doc struct {
		Runners struct {
			Agent yaml.Node `yaml:"agent"`
		} `yaml:"runners"`
	}
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return "", false, fmt.Errorf("%s: %w", ProjectFile, err)
	}
	var container *yaml.Node // the key's node
	agent := doc.Runners.Agent
	for i := 0; i+1 < len(agent.Content); i += 2 {
		switch agent.Content[i].Value {
		case "privileged":
			return raw, false, nil
		case "container":
			if agent.Content[i+1].Value != "" {
				container = agent.Content[i]
			}
		}
	}
	if container == nil {
		return raw, false, nil
	}
	lines := strings.Split(raw, "\n")
	indent := strings.Repeat(" ", container.Column-1)
	out := strings.Join(slices.Insert(lines, container.Line, indent+"privileged: true   # the sandbox does not start in the container without it"), "\n")

	got, err := project.Decode([]byte(out))
	if err != nil || !got.Runners.Agent.Privileged {
		return "", false, fmt.Errorf("%s: the agent job's container runs with --privileged, and the upgrade cannot add it by editing the file: set runners.agent.privileged: true by hand", ProjectFile)
	}
	return out, true, nil
}

// isPrivileged reports whether docker options hold --privileged.
func isPrivileged(options string) bool {
	return slices.ContainsFunc(strings.Fields(options), func(o string) bool {
		return o == "--privileged" || o == "--privileged=true"
	})
}
