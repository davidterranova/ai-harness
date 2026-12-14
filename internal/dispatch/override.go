package dispatch

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Override is a human's model and effort for the next run of one agent, given as flags before a
// command's arguments: `/ai fix --effort max <feedback>`, `/ai retry --model strong`. It wins over
// the agent's definition, the repository's settings and the workflow state's.
type Override struct {
	Model  string // model id, resolved from an alias; empty keeps the agent's
	Effort string // effort level (agent.Efforts); empty keeps the agent's
}

var (
	// overrideFlag reads one flag and its value at the start of a command's arguments.
	overrideFlag = regexp.MustCompile(`^--([a-z][a-z-]*)(?:=|\s+)(\S+)(?:\s+|$)`)
	// flagStart is an argument that looks like a flag but is not one overrideFlag reads.
	flagStart = regexp.MustCompile(`^--[a-z]`)
	// overrideMarker is on the bot's comment that records an override, on the ticket: the next run
	// of the agent uses it (pendingOverride).
	overrideMarker = regexp.MustCompile(`<!-- ai-harness:override agent=([a-z][a-z0-9-]*) cmd=(\d+) model=(\S*) effort=(\S*) -->`)
)

// overridable are the commands that can start an agent run, so the ones that take the flags.
var overridable = map[string]bool{
	"ask": true, "fix": true, "retry": true, "approve": true,
	workflow.VerbStart: true, workflow.VerbDesign: true, workflow.VerbRefine: true, workflow.VerbReproduce: true, workflow.VerbBack: true,
}

func (o Override) empty() bool { return o.Model == "" && o.Effort == "" }

// apply returns the agent with the override's model and effort in place of its own.
func (o Override) apply(a agent.Agent) agent.Agent {
	if o.Model != "" {
		a.Model = o.Model
	}
	if o.Effort != "" {
		a.Effort = o.Effort
	}
	return a
}

func (o Override) describe() string {
	var parts []string
	if o.Model != "" {
		parts = append(parts, "model `"+o.Model+"`")
	}
	if o.Effort != "" {
		parts = append(parts, "effort `"+o.Effort+"`")
	}
	return strings.Join(parts, " and ")
}

// note is what a comment says to record the override of a command for the next run of an agent:
// a line for humans and the marker. It is empty without an override.
func (o Override) note(agentName string, cmd Command) string {
	if o.empty() {
		return ""
	}
	return fmt.Sprintf("\n\n🎛️ The next `%s` run uses %s, as @%s asked.\n\n<!-- ai-harness:override agent=%s cmd=%d model=%s effort=%s -->",
		agentName, o.describe(), cmd.Author, agentName, cmd.CommentID, o.Model, o.Effort)
}

// flagsHelp lists the flags, for the reply to a command that has wrong ones.
func flagsHelp(aliases map[string]string) string {
	names := make([]string, 0, len(aliases))
	for n := range aliases {
		names = append(names, "`"+n+"`")
	}
	slices.Sort(names)
	return fmt.Sprintf("Put the flags before the rest of the command: `--model <model>` takes %s or a `claude-*` model id, and `--effort <level>` takes `%s`. For example `/ai fix --effort max <what to change>`.",
		strings.Join(names, ", "), strings.Join(agent.Efforts, "`, `"))
}

// parseOverride reads the flags at the start of a command's arguments, and returns the override and
// the rest of the arguments.
func (s *Service) parseOverride(args string) (Override, string, error) {
	var o Override
	rest := args
	for {
		m := overrideFlag.FindStringSubmatch(rest)
		if m == nil {
			if flagStart.MatchString(rest) {
				return Override{}, "", fmt.Errorf("`%s` needs a value", strings.Fields(rest)[0])
			}
			return o, rest, nil
		}
		switch m[1] {
		case "model":
			id, err := s.Agents.ResolveModel(m[2])
			if err != nil {
				return Override{}, "", fmt.Errorf("`--model`: %w", err)
			}
			o.Model = id
		case "effort":
			if err := agent.CheckEffort(m[2]); err != nil {
				return Override{}, "", fmt.Errorf("`--effort`: %w", err)
			}
			o.Effort = m[2]
		default:
			return Override{}, "", fmt.Errorf("`--%s` is not a flag", m[1])
		}
		rest = rest[len(m[0]):]
	}
}

// pendingOverride returns the override recorded for the next run of an agent: the newest one the
// bot wrote on the ticket since the agent's last run. A run uses it up, failed or not.
func pendingOverride(comments []forge.Comment, bot, agentName string) (Override, bool) {
	var since int64
	if runs := runRecords(comments, bot, agentName, -1); len(runs) > 0 {
		since = runs[len(runs)-1].comment.ID
	}
	var found Override
	ok := false
	for _, c := range comments {
		if c.Author != bot || c.ID <= since {
			continue
		}
		for _, m := range overrideMarker.FindAllStringSubmatch(c.Body, -1) {
			if m[1] == agentName {
				found, ok = Override{Model: m[3], Effort: m[4]}, true
			}
		}
	}
	return found, ok
}

// announceOverride records a command's override on the ticket for the next run of an agent, before
// the command changes the ticket's state: the label change starts a dispatch of its own, which may
// run the agent before the command's reply is posted. It returns the comment it posted, 0 when it
// posted none, for withdrawOverride. A second run of the same command posts nothing new.
func (s *Service) announceOverride(ctx context.Context, ticket int64, cmd Command, agentName string) (int64, error) {
	if cmd.Override.empty() {
		return 0, nil
	}
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return 0, fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	for _, c := range comments {
		if c.Author != s.Bot {
			continue
		}
		for _, m := range overrideMarker.FindAllStringSubmatch(c.Body, -1) {
			if m[1] == agentName && m[2] == strconv.FormatInt(cmd.CommentID, 10) {
				return 0, nil
			}
		}
	}
	posted, err := s.T.Comment(ctx, ticket, strings.TrimSpace(cmd.Override.note(agentName, cmd)))
	if err != nil {
		return 0, fmt.Errorf("record the model and effort for #%d: %w", ticket, err)
	}
	return posted.ID, nil
}

// withdrawOverride deletes an override announceOverride posted, when the command then failed: no
// later run should take it up.
func (s *Service) withdrawOverride(ctx context.Context, id int64) {
	if id == 0 {
		return
	}
	if err := s.T.DeleteComment(ctx, id); err != nil {
		s.Log.Warn("cannot withdraw the model and effort override", "comment", id, "error", err)
	}
}

// ignoredOverride is what a reply adds when its command was given flags but starts no agent run.
func ignoredOverride(cmd Command) string {
	if cmd.Override.empty() {
		return ""
	}
	return "\n\nNo agent starts from this command, so `--model` and `--effort` change nothing."
}
