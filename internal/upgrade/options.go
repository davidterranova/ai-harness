package upgrade

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// handOptions are the options somebody added by hand to the agent job's container, which rendering
// the workflow again would drop: those of agents.yaml that neither project.yaml nor the templates
// give. Empty when there are none.
func handOptions(kind string, d Detection, proj project.Config) (string, error) {
	r := proj.AgentRunner()
	if d.ImageMode || d.AgentOptions == "" || r.Container == "" || r.Options != "" {
		return "", nil
	}
	rendered, err := onboard.ContainerOptions(kind, r)
	if err != nil || rendered == d.AgentOptions {
		return "", err
	}
	return d.AgentOptions, nil
}

// withOptions adds runners.agent.options to the text of project.yaml, on a line after the container,
// and nothing else.
func withOptions(raw, options string) (string, error) {
	byHand := fmt.Errorf("%s: cannot keep the options %q of the agent job's container by editing the file: write runners.agent as a block, one key per line, then run the upgrade again", ProjectFile, options)
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return "", fmt.Errorf("%s: %w", ProjectFile, err)
	}
	if len(doc.Content) == 0 {
		return "", byHand
	}
	_, runners := entry(doc.Content[0], "runners")
	_, agent := entry(runners, "agent")
	key, _ := entry(agent, "container")
	if key == nil || agent.Style&yaml.FlowStyle != 0 || runners.Style&yaml.FlowStyle != 0 {
		return "", byHand
	}
	line := strings.Repeat(" ", key.Column-1) + "options: " + strconv.Quote(options) + "   # the docker options of the container"
	out := strings.Join(slices.Insert(strings.Split(raw, "\n"), key.Line, line), "\n")
	if got, err := project.Decode([]byte(out)); err != nil || got.Runners.Agent.Options != options {
		return "", byHand
	}
	return out, nil
}
