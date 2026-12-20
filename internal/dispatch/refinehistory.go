package dispatch

import (
	"context"
	"fmt"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// The first refinement of a ticket is what `harness eval --agent refiner` replays and scores the
// candidate's questions against (#403). It only reads.

// FirstRefinement is the first run of the refiner on a ticket that asked questions or refined it.
type FirstRefinement struct {
	Ticket forge.Issue
	// DefaultBranch is the branch the refiner reads, checked out as it was at the run.
	DefaultBranch string
	// Found is false when no run of the agent asked or refined: every one failed, was deferred or
	// stopped, or none ran.
	Found bool
	// Comment is the run's comment: posted when the run started (its CreatedAt), then replaced by its
	// report.
	Comment forge.Comment
	// Asked is set when the run asked questions instead of refining, and Questions are those questions
	// (Questions), in their order.
	Asked     bool
	Questions []string
	// Runs are the runs the comment reports (usage.ReadAll): the refiner's record, its resumed segments
	// and, on a challenged refinement, the challenger's.
	Runs []usage.Run
}

// FirstRefinement reads the first run of the agent on the ticket whose comment is a question round or
// a refinement report. Runs before it that failed, were deferred or were stopped did not change the
// description, so it still started from the author's request.
func (s *Service) FirstRefinement(ctx context.Context, ticket int64, agentName string) (FirstRefinement, error) {
	is, err := s.T.GetIssue(ctx, ticket)
	if err != nil {
		return FirstRefinement{}, fmt.Errorf("get issue #%d: %w", ticket, err)
	}
	base, err := s.T.DefaultBranch(ctx)
	if err != nil {
		return FirstRefinement{}, fmt.Errorf("default branch: %w", err)
	}
	comments, err := s.T.ListComments(ctx, ticket)
	if err != nil {
		return FirstRefinement{}, fmt.Errorf("list comments of #%d: %w", ticket, err)
	}
	out := FirstRefinement{Ticket: is, DefaultBranch: base}
	for _, rec := range runRecords(comments, s.Bot, agentName, -1) {
		if !rec.question && !strings.Contains(rec.comment.Body, refinedHeading(agentName)) {
			continue
		}
		out.Found, out.Comment, out.Asked = true, rec.comment, rec.question
		if rec.question {
			out.Questions = QuestionsOf(rec.comment.Body)
		}
		out.Runs, _ = usage.ReadAll(rec.comment.Body) // a malformed record leaves the runs it could read
		return out, nil
	}
	return out, nil
}

// refinedHeading starts the report of a delivered refinement (refinementReport).
func refinedHeading(agentName string) string {
	return fmt.Sprintf("📝 **The `%s` agent refined this ticket.**", agentName)
}

// questionHeading starts the bot's question comment (ask).
const questionHeading = "❓ **The `"

// QuestionsOf returns the questions of one of the bot's question comments (see ask): the question
// text, without its heading and what follows it, read by Questions.
func QuestionsOf(body string) []string {
	return Questions(questionText(body))
}

// questionText is the question of a question comment: what follows its heading, up to what the agent
// found or the reply instruction.
func questionText(body string) string {
	for _, end := range questionEnds {
		if i := strings.Index(body, end); i >= 0 {
			body = body[:i]
		}
	}
	body = strings.TrimSpace(body)
	if strings.HasPrefix(body, questionHeading) {
		_, rest, _ := strings.Cut(body, "\n\n")
		body = rest
	}
	return body
}

// Questions returns the questions of an agent's question text (what follows NEEDS_INPUT:, or a question
// comment's question): the first line of each top-level numbered item outside code fences, as the
// question layout puts the bold question there, or the whole text as one question when it numbers
// none. A text that is empty asks none.
func Questions(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if items := questionItems(text); len(items) > 0 {
		return items
	}
	return []string{strings.Join(strings.Fields(text), " ")}
}

// AskedQuestions returns the questions an agent's reply asks after its NEEDS_INPUT: line, none when it
// asks nothing.
func AskedQuestions(reply string) []string {
	q, ok := needsInput(reply)
	if !ok {
		return nil
	}
	return Questions(q.Text)
}

// questionItems is the first line of each top-level numbered item of text, outside code fences.
func questionItems(text string) []string {
	var out []string
	fence := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fence = !fence
			continue
		}
		if !fence && numberedItem.MatchString(line) {
			out = append(out, strings.TrimSpace(numberedItem.ReplaceAllString(line, "")))
		}
	}
	return out
}
