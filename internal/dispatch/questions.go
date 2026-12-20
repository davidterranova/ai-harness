package dispatch

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The prompt files of the harness directory that carry the question policy (#373). The engine picks
// them from the project's setting alone, and puts them in the system prompt, never in the task.
const (
	// askFirstPrompt is the In Progress prompt of feature@4 to feature@9: ask every question first.
	askFirstPrompt = "prompts/implementer-ask-first.md"
	// implementerDecidePrompt replaces askFirstPrompt under questions: decide.
	implementerDecidePrompt = "prompts/implementer-decide.md"
	// architectDecidePrompt is appended to the architect under questions: decide.
	architectDecidePrompt = "prompts/architect-decide.md"
	// decidePrompt holds the refiner's rules under decide. It is appended after the refiner's own
	// prompt, past the part the refine-ticket skill shares, so the skill keeps asking.
	decidePrompt = "prompts/refiner-decide.md"
	// questionsPrompt is the layout of a question and how to read an `ok` reply, appended to the
	// architect and the implementer under either setting.
	questionsPrompt = "prompts/questions.md"
)

// okLine ends the question comment of the refiner, the architect and the implementer (FR-19).
const okLine = "Reply `ok` to take every recommendation."

// agentFor resolves a state's agent: its definition, then the repository's settings, then the
// state's own prompt and model overrides, which win, and a question policy: the ticket's
// (ticketPolicy), or the repository's for an agent that works on no ticket (repoPolicy).
func (s *Service) agentFor(hook *workflow.Hook, policy project.Policy) (agent.Agent, error) {
	return questionRules(s.Agents, hook, policy)
}

// questionRules resolves a hook's agent with the rules of a question policy: under decide, the
// implementer's ask-first prompt is swapped for the decide rules (feature@4..9 name it, and published
// versions are immutable). Then withQuestionRules adds what the agent's role needs, and withBashRules
// the rule on compound Bash commands.
func questionRules(agents agent.Config, hook *workflow.Hook, proj project.Policy) (agent.Agent, error) {
	prompt := hook.Prompt
	if proj.Decides && prompt == askFirstPrompt {
		prompt = implementerDecidePrompt
	}
	a, err := agents.WithOverrides(hook.Agent, prompt, hook.Model)
	if err != nil {
		return agent.Agent{}, err
	}
	if a, err = withQuestionRules(agents, a, proj); err != nil {
		return agent.Agent{}, err
	}
	return withBashRules(agents, a)
}

// withQuestionRules appends the question rules of an agent's role: the layout of a question to the
// architect and the implementer, and the decide rules to the architect (questions: decide) and to the
// refiner (refinement.questions or questions: decide). Other agents are unchanged.
func withQuestionRules(agents agent.Config, a agent.Agent, proj project.Policy) (agent.Agent, error) {
	var files []string
	switch {
	case a.CanDesign:
		files = append(files, questionsPrompt)
		if proj.Decides {
			files = append(files, architectDecidePrompt)
		}
	case a.CanRefine:
		if proj.RefinerDecides {
			files = append(files, decidePrompt)
		}
	case implementsWork(a):
		files = append(files, questionsPrompt)
	}
	for _, f := range files {
		var err error
		if a, err = agents.AppendPrompt(a, f); err != nil {
			return agent.Agent{}, fmt.Errorf("agent %s: question rules: %w", a.Name, err)
		}
	}
	return a, nil
}

// implementsWork reports whether an agent is the implementer: it opens pull requests and is not the
// reproducer.
func implementsWork(a agent.Agent) bool { return a.CanOpenPR && !a.CanReproduce }

// offersOK reports whether the agent's questions carry a recommendation, so that its question comment
// ends with okLine: the refiner's, the architect's and the implementer's (A-4).
func offersOK(a agent.Agent) bool { return a.CanRefine || a.CanDesign || implementsWork(a) }

// plainOK matches a reply that is only `ok`, in any case, with one trailing `.` or `!` (A-5).
var plainOK = regexp.MustCompile(`(?i)^\s*ok[.!]?\s*$`)

// tookEveryRecommendation reports whether a person's answer takes every recommendation of the question
// it answers (FR-20): the answer is a plain `ok`, the bot's last question before it ends with okLine,
// and no comment but the bot's follows the answer.
func tookEveryRecommendation(comments []forge.Comment, bot string, answer *forge.Comment) bool {
	if answer == nil || !plainOK.MatchString(answer.Body) {
		return false
	}
	var question *forge.Comment
	for i, c := range comments {
		if c.ID < answer.ID && c.Author == bot && strings.Contains(c.Body, questionMarker) && (question == nil || c.ID > question.ID) {
			question = &comments[i]
		}
		if c.ID > answer.ID && c.Author != bot {
			return false
		}
	}
	return question != nil && strings.Contains(question.Body, okLine)
}

// withOKNote is the answer as the agent reads it: as written, and, when it takes every
// recommendation, with a note that says so.
func withOKNote(comments []forge.Comment, bot string, answer *forge.Comment) *forge.Comment {
	if !tookEveryRecommendation(comments, bot, answer) {
		return answer
	}
	noted := *answer
	noted.Body = strings.TrimSpace(answer.Body) + fmt.Sprintf("\n\n@%s replied `ok`: take the recommendation of every question you asked.", answer.Author)
	return &noted
}

// designSwap is `/ai fix TD-n: O-m`, with any text after it.
var designSwap = regexp.MustCompile(`^\s*(TD-\d+)\s*:\s*(O-\d+)\b`)

// designSwapRefusal says why a `/ai fix TD-n: O-m` cannot change the design of a ticket's body (FR-12):
// there is no design, TD-n is not an agreed decision of it, or O-m is no option it names. It is empty
// when the command has another form, or when both IDs are the design's.
func designSwapRefusal(body, args string) string {
	m := designSwap.FindStringSubmatch(args)
	if m == nil {
		return ""
	}
	td, o := m[1], m[2]
	design, ok := currentDesign(body)
	if !ok {
		return "This ticket has no design yet, so there is no decision to change."
	}
	decisions := idSet(tdDefinition, designSection(design, "### Agreed decisions"))
	options := idSet(optionRef, design)
	var unknown []string
	if !decisions[td] {
		unknown = append(unknown, fmt.Sprintf("%s is not an agreed decision of the design", td))
	}
	if !options[o] {
		unknown = append(unknown, fmt.Sprintf("%s is not an option of the design", o))
	}
	if len(unknown) == 0 {
		return ""
	}
	return fmt.Sprintf("`/ai fix %s: %s` cannot apply: %s. The design defines the decisions %s, and the options %s.",
		td, o, strings.Join(unknown, ", and "), listIDs(decisions), listIDs(options))
}

// listIDs words a set of IDs in order, "none" when it is empty.
func listIDs(set map[string]bool) string {
	if len(set) == 0 {
		return "none"
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return idLess(ids[i], ids[j]) })
	return strings.Join(ids, ", ")
}
