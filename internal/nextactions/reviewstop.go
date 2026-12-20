package nextactions

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// RunTagPrefix starts the hidden tag of a run's comment (`<!-- ai-harness:run agent=… entry=… round=… -->`):
// the dispatch package writes the tag, and the block finds a ticket's run comments by it.
const RunTagPrefix = "<!-- ai-harness:run "

var (
	runAgent = regexp.MustCompile(`<!-- ai-harness:run agent=([a-z][a-z0-9-]*) `)
	// reviewStopMarker is in the reviewer's run comment of a stop at the review round cap. budget is a
	// whole number of dollars, 0 when the command needs no `--budget`, or raise.
	reviewStopMarker = regexp.MustCompile(`<!-- ai-harness:review-stop #(\d+) entry=(\d+) rounds=([1-9][0-9]{0,2}) budget=(0|[1-9][0-9]{0,8}|raise) -->`)
)

// ReviewStop is what the engine suggests on a ticket stopped at the review round cap: the rounds to
// grant and, when the ticket is close to its budget, the budget to give it.
type ReviewStop struct {
	// Rounds is the n of `/ai retry --rounds <n>`.
	Rounds int
	// BudgetUSD is the `--budget` to add, in whole dollars; 0 for none.
	BudgetUSD int
	// RaiseCeiling says the ticket has spent the most a command may give it: a higher budget needs a
	// higher `limits.max_ticket_budget_usd` first.
	RaiseCeiling bool
}

// Command is the command the stop suggests, such as `/ai retry --rounds 2 --budget 13`.
func (r ReviewStop) Command() string {
	cmd := fmt.Sprintf("/ai retry --rounds %d", r.Rounds)
	if r.BudgetUSD > 0 && !r.RaiseCeiling {
		cmd += fmt.Sprintf(" --budget %d", r.BudgetUSD)
	}
	return cmd
}

// RaiseCeilingAdvice is what the stop says when the ticket has spent the most a command may give it.
const RaiseCeilingAdvice = "Agents have already spent the most a command may give this ticket here: to give it more, raise `limits.max_ticket_budget_usd` in `.ai-harness/project.yaml`, then add `--budget <usd>` to the command."

// Effect says what the suggested command does, after the command.
func (r ReviewStop) Effect() string {
	rounds := "rounds"
	if r.Rounds == 1 {
		rounds = "round"
	}
	return fmt.Sprintf("the implementer fixes the last review's findings without a new review, then the reviewer and the implementer go on for up to %d more %s.", r.Rounds, rounds)
}

// reviewStopLine is the block's line for the command a stop at the cap suggests.
func reviewStopLine(r ReviewStop) string {
	line := fmt.Sprintf("- `%s`: %s", r.Command(), r.Effect())
	if r.RaiseCeiling {
		line += " " + RaiseCeilingAdvice
	}
	return line + "\n"
}

// Marker is the hidden record of the stop, for the reviewer's run comment of ticket in the stay in
// review entry.
func (r ReviewStop) Marker(ticket, entry int64) string {
	budget := strconv.Itoa(r.BudgetUSD)
	if r.RaiseCeiling {
		budget = "raise"
	}
	return fmt.Sprintf("<!-- ai-harness:review-stop #%d entry=%d rounds=%d budget=%s -->", ticket, entry, r.Rounds, budget)
}

// ReviewStopIn is the stop that the newest run comment of a ticket records, nil when it records none.
// Only the bot's comments count, and only the newest that holds a run tag of agent: a later run (a
// plain `/ai retry`, the implementer's next round) hides an older stop. A marker for another ticket
// does not count.
func ReviewStopIn(comments []forge.Comment, bot string, ticket int64, agent string) *ReviewStop {
	var newest *forge.Comment
	for i := range comments {
		c := &comments[i]
		if strings.EqualFold(c.Author, bot) && strings.Contains(c.Body, RunTagPrefix) && (newest == nil || c.ID > newest.ID) {
			newest = c
		}
	}
	if newest == nil {
		return nil
	}
	if m := runAgent.FindStringSubmatch(newest.Body); m == nil || m[1] != agent {
		return nil
	}
	stop, ok := ParseReviewStop(newest.Body, ticket)
	if !ok {
		return nil
	}
	return &stop
}

// ParseReviewStop reads the stop at the review round cap that a run comment records for ticket; ok is
// false when the comment records none for that ticket. It does not check the comment's author: the
// caller counts only the bot's comments.
func ParseReviewStop(body string, ticket int64) (stop ReviewStop, ok bool) {
	m := reviewStopMarker.FindStringSubmatch(body)
	if m == nil {
		return ReviewStop{}, false
	}
	if n, _ := strconv.ParseInt(m[1], 10, 64); n != ticket {
		return ReviewStop{}, false
	}
	stop.Rounds, _ = strconv.Atoi(m[3])
	if m[4] == "raise" {
		stop.RaiseCeiling = true
	} else {
		stop.BudgetUSD, _ = strconv.Atoi(m[4])
	}
	return stop, true
}

// RunAgent is the agent a run comment's tag names, "" when it has none.
func RunAgent(body string) string {
	if m := runAgent.FindStringSubmatch(body); m != nil {
		return m[1]
	}
	return ""
}

// FillReviewStop sets t.ReviewStop from the comments of ticket number, as the newest run comment of
// the state's agent records it. It reads the comments only when the ticket can be stopped at the cap:
// open, with ai/needs-input, in a state with an agent. A read error leaves the stop out and is
// returned, for the caller to log.
func FillReviewStop(ctx context.Context, c forge.Comments, t *Ticket, number int64, bot string) error {
	t.ReviewStop = nil
	if !t.Open || !t.has(LabelNeedsInput) || t.State.OnEnter == nil || bot == "" {
		return nil
	}
	comments, err := c.ListComments(ctx, number)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", number, err)
	}
	t.ReviewStop = ReviewStopIn(comments, bot, number, t.State.OnEnter.Agent)
	return nil
}
