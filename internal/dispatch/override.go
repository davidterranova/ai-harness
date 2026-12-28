package dispatch

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Override is what a human asks of the next run of one agent, given as flags before a command's
// arguments: `/ai fix --effort max <feedback>`, `/ai retry --model strong --budget 10`. The model and
// effort win over the agent's definition, the repository's settings and the workflow state's, for
// that run. The budget is the ticket's new cap, for every run after it (ticketBudget).
type Override struct {
	Model  string // model id, resolved from an alias; empty keeps the agent's
	Effort string // effort level (agent.Efforts); empty keeps the agent's
	// Budget is the ticket's new budget in US dollars; 0 keeps the current one.
	Budget float64
	// Rounds is the review rounds `/ai retry --rounds <n>` grants a ticket stopped at the review round
	// cap; 0 grants none. The grant is a review count record of its own (grant.go), so the override's
	// note, empty and forRun leave it out.
	Rounds int
	// Start is `/ai approve --start`: once approved, the ticket is started as `/ai start` would start
	// it (approve.go). It takes no value, and the override's note, empty and forRun leave it out.
	Start bool
	// Autonomy is the involvement level `--autonomy` sets on the ticket, on `/ai refine`, `/ai approve`
	// and `/ai start` (autonomy.go); empty keeps the ticket's. The override's note, empty and forRun
	// leave it out: handle records it before the command acts.
	Autonomy project.Autonomy
}

var (
	// overrideFlag reads one flag and its value at the start of a command's arguments.
	overrideFlag = regexp.MustCompile(`^--([a-z][a-z-]*)(?:=|\s+)(\S+)(?:\s+|$)`)
	// flagStart is an argument that looks like a flag but is not one overrideFlag reads.
	flagStart = regexp.MustCompile(`^--[a-z]`)
	// bareFlag is a flag as written, with or without a value after `=`, for the scan of flagsIn.
	bareFlag = regexp.MustCompile(`^--([a-z][a-z-]*)(?:=(\S*))?(?:\s+|$)`)
	// startFlag is `--start`, the one flag without a value; a value after `=` is refused by readFlags.
	startFlag = regexp.MustCompile(`^--start(=\S*)?(?:\s+|$)`)
	// overrideMarker is on the bot's comment that records an override, on the ticket: the next run
	// of the agent uses it (pendingOverride).
	overrideMarker = regexp.MustCompile(`<!-- ai-harness:override agent=([a-z][a-z0-9-]*) cmd=(\d+) model=(\S*) effort=(\S*) -->`)
	// budgetMarker is on the bot's comment that records a new budget for the ticket: the command
	// comment that asked for it, and the issue or pull request it is on (ticketBudget checks it).
	budgetMarker = regexp.MustCompile(`<!-- ai-harness:budget usd=(\d+\.\d{2}) cmd=(\d+) on=(\d+) -->`)
	// budgetValue is a value of `--budget`: dollars, with at most two decimals and an optional `$`.
	budgetValue = regexp.MustCompile(`^\$?(\d{1,6}(?:\.\d{1,2})?)$`)
	// roundsValue is a value of `--rounds`: a positive whole number.
	roundsValue = regexp.MustCompile(`^[1-9][0-9]{0,2}$`)
	// partOverrideStart is where the engine's own markers start in a fix part's body: an override
	// written after it is the engine's, not text quoted from a review.
	partOverrideStart = "<!-- ai-harness:fix-part #"
	// fixPartTag is the part's own marker, which names its parent and the parent's stay in review.
	fixPartTag = regexp.MustCompile(`\A<!-- ai-harness:fix-part #(\d+) entry=(\d+) -->`)
	// partOverrideTag is the override a grant of review rounds writes in a fix part's body: the
	// command comment that asked for it, and the issue or pull request it is on (partOverride checks it).
	partOverrideTag = regexp.MustCompile(`<!-- ai-harness:override agent=([a-z][a-z0-9-]*) cmd=(\d+) on=(\d+) model=(\S*) effort=(\S*) -->`)
)

// errRoundsRetryOnly declines `--rounds` on any command but `/ai retry`.
var errRoundsRetryOnly = errors.New("only `/ai retry` takes `--rounds`: it grants a ticket stopped at the review round cap more rounds")

// errStartApproveOnly declines `--start` on any command but `/ai approve`.
var errStartApproveOnly = errors.New("only `/ai approve` takes `--start`: it starts the ticket once it is approved")

// overridable are the commands that can start an agent run, so the ones that take the flags.
var overridable = map[string]bool{
	"ask": true, "fix": true, "retry": true, "approve": true, "resolve-conflicts": true,
	workflow.VerbStart: true, workflow.VerbDesign: true, workflow.VerbUX: true, workflow.VerbRefine: true, workflow.VerbReproduce: true, workflow.VerbBack: true,
}

func (o Override) empty() bool { return o.Model == "" && o.Effort == "" && o.Budget == 0 }

// forRun tells whether the override changes the next run itself, not only the ticket's budget.
func (o Override) forRun() bool { return o.Model != "" || o.Effort != "" }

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

// note is what a comment on the ticket says to record the override of a command: for the next run
// of an agent, its model and effort; for the ticket, its new budget. A line for humans and a marker
// for each. It is empty without an override.
func (o Override) note(agentName string, cmd Command) string {
	return o.noteFor(agentName, cmd, "ticket")
}

// noteFor is note on what noun names: "ticket", or "pull request" for a command that runs in a pull
// request's own context, whose replies name no ticket (FR-9 of #420). The markers do not change.
func (o Override) noteFor(agentName string, cmd Command, noun string) string {
	var b strings.Builder
	if o.forRun() {
		fmt.Fprintf(&b, "\n\n🎛️ The next `%s` run uses %s, as @%s asked.\n\n<!-- ai-harness:override agent=%s cmd=%d model=%s effort=%s -->",
			agentName, o.describe(), cmd.Author, agentName, cmd.CommentID, o.Model, o.Effort)
	}
	if o.Budget > 0 {
		fmt.Fprintf(&b, "\n\n💸 The budget of this %s is now $%.2f, as @%s asked. Agents stop on it once their estimated cost here reaches that.\n\n<!-- ai-harness:budget usd=%.2f cmd=%d on=%d -->",
			noun, o.Budget, cmd.Author, o.Budget, cmd.CommentID, cmd.Number)
	}
	return b.String()
}

// flagsHelp lists the flags, for the reply to a command that has wrong ones.
func flagsHelp(aliases map[string]string) string {
	names := make([]string, 0, len(aliases))
	for n := range aliases {
		names = append(names, "`"+n+"`")
	}
	slices.Sort(names)
	return fmt.Sprintf("Put the flags before the rest of the command: `--model <model>` takes %s or a `claude-*` model id, `--effort <level>` takes `%s`, `--budget <usd>` sets a new budget for the ticket, in dollars, `--rounds <n>`, on `/ai retry` only, grants a ticket stopped at the review round cap n more review rounds, and `--start`, with no value and on `/ai approve` only, starts the ticket once it is approved, and `--autonomy <level>`, on `/ai refine`, `/ai approve` and `/ai start` only, sets the ticket's involvement level: `%s`. For example `/ai fix --effort max <what to change>`, `/ai retry --budget 10`, `/ai retry --rounds 2`, `/ai approve --start` or `/ai refine --autonomy guided`.",
		strings.Join(names, ", "), strings.Join(agent.Efforts, "`, `"), autonomyHelp())
}

// parseOverride reads the flags at the start of a command's arguments, and returns the override, its
// `--model` resolved to a model id, and the rest of the arguments.
func (s *Service) parseOverride(args string) (Override, string, error) {
	o, rest, err := readFlags(args)
	if err != nil || o.Model == "" {
		return o, rest, err
	}
	if o.Model, err = s.Agents.ResolveModel(o.Model); err != nil {
		return Override{}, "", fmt.Errorf("`--model`: %w", err)
	}
	return o, rest, nil
}

// readFlags reads the flags at the start of a command's arguments as parseOverride does, but leaves
// `--model` as written: an alias or a model id.
func readFlags(args string) (Override, string, error) {
	var o Override
	rest := args
	for {
		// `--start` comes first: overrideFlag would take the flag after it as its value.
		if m := startFlag.FindStringSubmatch(rest); m != nil {
			if m[1] != "" {
				return Override{}, "", errors.New("`--start` takes no value")
			}
			o.Start = true
			rest = rest[len(m[0]):]
			continue
		}
		m := overrideFlag.FindStringSubmatch(rest)
		if m != nil && strings.HasPrefix(m[2], "--") {
			return Override{}, "", fmt.Errorf("`--%s` needs a value", m[1]) // `--effort --start`
		}
		if m == nil {
			if flagStart.MatchString(rest) {
				return Override{}, "", fmt.Errorf("`%s` needs a value", strings.Fields(rest)[0])
			}
			return o, rest, nil
		}
		switch m[1] {
		case "model":
			o.Model = m[2]
		case "effort":
			if err := agent.CheckEffort(m[2]); err != nil {
				return Override{}, "", fmt.Errorf("`--effort`: %w", err)
			}
			o.Effort = m[2]
		case "budget":
			usd, err := parseBudget(m[2])
			if err != nil {
				return Override{}, "", fmt.Errorf("`--budget`: %w", err)
			}
			o.Budget = usd
		case "rounds":
			if !roundsValue.MatchString(m[2]) {
				return Override{}, "", fmt.Errorf("`--rounds`: %q is not a positive whole number of rounds, such as `2`", m[2])
			}
			o.Rounds, _ = strconv.Atoi(m[2])
		case "autonomy":
			level, err := project.ParseAutonomy(m[2])
			if err != nil {
				return Override{}, "", fmt.Errorf("`--autonomy`: %w", err)
			}
			o.Autonomy = level
		default:
			return Override{}, "", fmt.Errorf("`--%s` is not a flag", m[1])
		}
		rest = rest[len(m[0]):]
	}
}

// roundsFlagIn returns the value of a `--rounds` among the flags at the start of a command's
// arguments, and whether they have one, for the commands that take no flags.
func roundsFlagIn(args string) (string, bool) {
	v, ok := flagsIn(args)["rounds"]
	return v, ok
}

// startFlagIn tells whether the flags at the start of a command's arguments hold a `--start`, for
// the commands that do not take it.
func startFlagIn(args string) bool {
	_, ok := flagsIn(args)["start"]
	return ok
}

// flagsIn returns the flags at the start of a command's arguments, by name, with their values as
// written: "" for `--start` and for a flag with no value. It reads them as readFlags does, without
// checking their names or values, so a wrong flag does not hide the ones after it.
func flagsIn(args string) map[string]string {
	out := map[string]string{}
	rest := args
	for {
		if m := startFlag.FindStringSubmatch(rest); m != nil {
			out["start"] = ""
			rest = rest[len(m[0]):]
			continue
		}
		if m := overrideFlag.FindStringSubmatch(rest); m != nil && !strings.HasPrefix(m[2], "--") {
			out[m[1]] = m[2]
			rest = rest[len(m[0]):]
			continue
		}
		m := bareFlag.FindStringSubmatch(rest)
		if m == nil {
			return out
		}
		out[m[1]] = m[2]
		rest = rest[len(m[0]):]
	}
}

// parseBudget reads a value of `--budget`: a positive amount of dollars, such as `10`, `7.50` or `$12`.
func parseBudget(v string) (float64, error) {
	m := budgetValue.FindStringSubmatch(v)
	if m == nil {
		return 0, fmt.Errorf("%q is not an amount of dollars, such as `10` or `7.50`", v)
	}
	usd, _ := strconv.ParseFloat(m[1], 64)
	if usd <= 0 {
		return 0, errors.New("the budget must be more than $0")
	}
	return usd, nil
}

// pendingOverride returns the override recorded for the next run of an agent on issue is: the newest
// one the bot wrote on it since the agent's last run. A run uses it up, failed or not. Before the
// agent's first run on the issue, a fix part's body also counts, as the oldest record: a grant of
// review rounds puts its `--model` and `--effort` there (partOverride).
func (s *Service) pendingOverride(ctx context.Context, is forge.Issue, comments []forge.Comment, agentName string) (Override, bool, error) {
	var since int64
	if runs := runRecords(comments, s.Bot, agentName, -1); len(runs) > 0 {
		since = runs[len(runs)-1].comment.ID
	}
	var found Override
	ok := false
	for _, c := range comments {
		if c.Author != s.Bot || c.ID <= since {
			continue
		}
		for _, m := range overrideMarker.FindAllStringSubmatch(c.Body, -1) {
			if m[1] == agentName {
				found, ok = Override{Model: m[3], Effort: m[4]}, true
			}
		}
	}
	if ok || since != 0 {
		return found, ok, nil
	}
	return s.partOverride(ctx, is, agentName)
}

// lastFixPartMarker reads the last fix-part marker of an issue's body, the engine's own in a fix part:
// it follows every text the body quotes. tail is the body from that marker on.
func lastFixPartMarker(body string) (parent, entry int64, tail string, ok bool) {
	i := strings.LastIndex(body, partOverrideStart)
	if i < 0 {
		return 0, 0, "", false
	}
	tail = body[i:]
	m := fixPartTag.FindStringSubmatch(tail)
	if m == nil {
		return 0, 0, "", false
	}
	parent, _ = strconv.ParseInt(m[1], 10, 64)
	entry, _ = strconv.ParseInt(m[2], 10, 64)
	return parent, entry, tail, true
}

// isFixPart reports whether issue number is the fix part a marker names: the parent's part for that stay
// in review. A parent that is gone has none.
func (s *Service) isFixPart(ctx context.Context, number, parent, entry int64) (bool, error) {
	found, ok, err := s.findFixPart(ctx, parent, entry)
	if err != nil && !errors.Is(err, forge.ErrNotFound) {
		return false, fmt.Errorf("the fix part of #%d: %w", parent, err)
	}
	return ok && found.Number == number, nil
}

// partOverride reads the override the engine wrote in a fix part's body for an agent. Anyone who can
// write an issue body can write the marker, so it counts only when all of these hold (NFR-2):
//   - it follows the part's own marker, which follows every text the body quotes from a review;
//   - the issue is the fix part that marker names: the parent's part for that stay in review;
//   - the parent's grant record of the command it names holds the same model id and effort: the ones
//     the engine resolved when it read the command, whatever the aliases are now (grantFlagsMatch);
//   - the command is `/ai retry --rounds` with the same effort and a `--model` if and only if the
//     record has a model, by a person who may command agents (askedFor).
//
// A grant record of an engine that did not record the flags falls back to resolving the command's
// `--model` again, which must give the body's model id.
func (s *Service) partOverride(ctx context.Context, is forge.Issue, agentName string) (Override, bool, error) {
	parent, entry, tail, marked := lastFixPartMarker(is.Body)
	var m []string
	for _, x := range partOverrideTag.FindAllStringSubmatch(tail, -1) {
		if x[1] == agentName {
			m = x
		}
	}
	if !marked || m == nil {
		return Override{}, false, nil
	}
	cmd, _ := strconv.ParseInt(m[2], 10, 64)
	on, _ := strconv.ParseInt(m[3], 10, 64)
	o := Override{Model: m[4], Effort: m[5]}
	trusted, err := s.isFixPart(ctx, is.Number, parent, entry)
	if err != nil {
		return Override{}, false, err
	}
	if trusted {
		recorded, has, err := s.grantFlags(ctx, parent, cmd, on)
		if err != nil {
			return Override{}, false, err
		}
		match := func(verb string, a Override) bool {
			if verb != "retry" || a.Rounds < 1 || a.Effort != o.Effort {
				return false
			}
			if has { // the record holds the id the engine resolved when it read the command
				return recorded == o && (a.Model != "") == (o.Model != "")
			}
			if a.Model == "" {
				return o.Model == ""
			}
			id, err := s.Agents.ResolveModel(a.Model)
			return err == nil && id == o.Model
		}
		// on is the parent or its pull request, never the part, so askedFor reads its comments.
		if trusted, err = s.askedFor(ctx, is.Number, nil, on, cmd, match); err != nil {
			return Override{}, false, err
		}
	}
	if !trusted {
		s.Log.Warn("ignoring a model and effort in an issue body that no grant asked for", "issue", is.Number, "agent", agentName, "command", cmd, "on", on)
		return Override{}, false, nil
	}
	return o, true, nil
}

// grantFlags returns the model and effort the parent's grant record of command cmd, on issue or pull
// request on, holds: the first such record of the engine. has is false when there is none, or when an
// engine that did not record them wrote it.
func (s *Service) grantFlags(ctx context.Context, parent, cmd, on int64) (Override, bool, error) {
	comments, err := s.T.ListComments(ctx, parent)
	if err != nil {
		if errors.Is(err, forge.ErrNotFound) {
			return Override{}, false, nil
		}
		return Override{}, false, fmt.Errorf("list comments of #%d: %w", parent, err)
	}
	for _, c := range comments {
		if e, ok := reviewRecord(c, s.Bot, parent); ok && e.Kind == reviewEventGrant && e.Cmd == cmd && e.On == on {
			return Override{Model: e.Model, Effort: e.Effort}, e.Flags, nil
		}
	}
	return Override{}, false, nil
}

// partOverrideMarker is the override a fix part's body carries for the first run of its agent, ""
// when the command gave no `--model` or `--effort`. on is the issue or pull request the command is on.
func partOverrideMarker(cmd Command, on int64, agentName string) string {
	o := cmd.Override
	if !o.forRun() {
		return ""
	}
	return fmt.Sprintf("<!-- ai-harness:override agent=%s cmd=%d on=%d model=%s effort=%s -->", agentName, cmd.CommentID, on, o.Model, o.Effort)
}

// announceOverride records a command's override on the ticket for the next run of an agent, before
// the command changes the ticket's state: the label change starts a dispatch of its own, which may
// run the agent before the command's reply is posted. It returns the comment it posted, 0 when it
// posted none, for withdrawOverride. A second run of the same command posts nothing new.
func (s *Service) announceOverride(ctx context.Context, ticket int64, cmd Command, agentName string) (int64, error) {
	return s.announceOverrideFor(ctx, ticket, cmd, agentName, "ticket")
}

// announceOverrideFor is announceOverride with the note's noun (noteFor).
func (s *Service) announceOverrideFor(ctx context.Context, ticket int64, cmd Command, agentName, noun string) (int64, error) {
	if cmd.Override.empty() {
		return 0, nil
	}
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return 0, fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	id := strconv.FormatInt(cmd.CommentID, 10)
	for _, c := range comments {
		if c.Author != s.Bot {
			continue
		}
		for _, m := range overrideMarker.FindAllStringSubmatch(c.Body, -1) {
			if m[1] == agentName && m[2] == id {
				return 0, nil
			}
		}
		for _, m := range budgetMarker.FindAllStringSubmatch(c.Body, -1) {
			if m[2] == id {
				return 0, nil
			}
		}
	}
	posted, err := s.T.Comment(ctx, ticket, strings.TrimSpace(cmd.Override.noteFor(agentName, cmd, noun)))
	if err != nil {
		return 0, fmt.Errorf("record the flags of the command for #%d: %w", ticket, err)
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
		s.Log.Warn("cannot withdraw the flags of a failed command", "comment", id, "error", err)
	}
}

// ignoredOverride is what a reply adds when its command was given flags but starts no agent run.
func ignoredOverride(cmd Command) string {
	if cmd.Override.empty() {
		return ""
	}
	return "\n\nNo agent starts from this command, so its flags (`--model`, `--effort`, `--budget`) change nothing."
}
