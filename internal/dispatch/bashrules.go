package dispatch

import (
	"fmt"
	"slices"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// bashPrompt holds the rule on compound Bash commands, the one copy under harness/prompts (#388). The
// engine appends it to the agents of bashRuleAgents, on every path that resolves them.
const bashPrompt = "prompts/bash.md"

// bashRuleAgents are the agents that get bashPrompt: the six whose prompts carried the rule before it
// moved into one file. The assistant never carried it.
var bashRuleAgents = []string{"architect", challengerAgent, "implementer", "refiner", "reproducer", "reviewer"}

// withBashRules appends bashPrompt to an agent of bashRuleAgents, after its own prompt, any prompt
// override and its question rules. Other agents are unchanged.
func withBashRules(agents agent.Config, a agent.Agent) (agent.Agent, error) {
	if !slices.Contains(bashRuleAgents, a.Name) {
		return a, nil
	}
	withRules, err := agents.AppendPrompt(a, bashPrompt)
	if err != nil {
		return agent.Agent{}, fmt.Errorf("agent %s: bash rules: %w", a.Name, err)
	}
	return withRules, nil
}
