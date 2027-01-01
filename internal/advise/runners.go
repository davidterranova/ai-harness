package advise

import (
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// runnersShared reports light jobs that every runner of the agent job accepts: a runner takes a job when
// it has all its labels, so this is when each label of runners.sync is one of runners.agent. A hosted
// runner is a new machine for each job, so nothing is shared.
func runnersShared(s setup) outcome {
	if s.projectDoubt != "" {
		return outcome{reasons: []string{s.projectDoubt}}
	}
	agent, light := s.project.AgentRunner().RunsOn, s.project.SyncRunner().RunsOn
	for _, label := range light {
		if !slices.Contains(agent, label) {
			return outcome{}
		}
	}
	if s.in.Platform == "" && slices.ContainsFunc(forge.Kinds, func(kind string) bool { return onboard.HostedRunner(kind, light) }) {
		return outcome{reasons: []string{fmt.Sprintf("whether %s is a hosted runner depends on the platform: give --%s", labelText(light), FlagPlatform)}}
	}
	if onboard.HostedRunner(s.in.Platform, light) {
		return outcome{}
	}
	return outcome{improvement: s.upgradeFirst(s.keysRelease(), Improvement{
		Found: fmt.Sprintf("in %s, every label of runners.sync (%s) is also a label of runners.agent (%s)",
			ProjectFile, runnerText(s.project.Runners.Sync, light), runnerText(s.project.Runners.Agent, agent)),
		Why: "Every runner that takes the agent job also accepts the light jobs, such as the board sync and the decision before each agent job. " +
			"A light job can then take the place of an agent, or wait behind one.",
		Action: fmt.Sprintf("Set runners.sync.runs_on in %s to other runners, with at least one label that the agent runners do not have, then run `harness upgrade`, which renders the workflows again. "+
			"Keep one of these runners available: no agent starts without it.", ProjectFile),
		DocsURL: docsURL("docs/usage/configuration.md#runners"),
	})}
}

// runnerText names the labels of a job, and says when they are the default.
func runnerText(r project.Runner, labels []string) string {
	if len(r.RunsOn) == 0 {
		return labelText(labels) + ", the default"
	}
	return labelText(labels)
}

func labelText(labels []string) string {
	out := make([]string, len(labels))
	for i, l := range labels {
		out[i] = printable(l)
	}
	return strings.Join(out, ", ")
}
