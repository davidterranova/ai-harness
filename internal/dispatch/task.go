package dispatch

import (
	"fmt"
	"math"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// The cut ranks of the sections that may be shortened, in the order of A-1: fit shortens the lowest
// rank first, and goes on to the next only once a section of that rank is left out. A fixed section
// has no rank (0). rankRefined, rankSplit and rankOriginal have no section in the implementer's round:
// the refiner's, the challenger's and the architect's tasks use them.
const (
	rankDiscussion = iota + 1
	rankReviewFeedback
	rankDescription
	rankDesign
	rankPreviousReview
	rankRefined
	rankSplit
	rankOriginal
	rankTicketBody
)

// noLimit is the limit of a section with none of its own: only fit lowers it.
const noLimit = math.MaxInt

// section is one part of an agent's task. A fixed section (rank 0) is text that is never cut. A
// clipped section renders as head + clip(body, limit) + tail, and a thread section as head + the
// entries that fitThread keeps within total + tail, or as nothing when it keeps none.
type section struct {
	// name is the part as the failure advice and the cut note show it ("the answer").
	name string
	// shorten tells a person how to shorten the part ("edit your answer comment"). It is empty when
	// no person can: the engine wrote the part.
	shorten string
	// text is the whole of a fixed section.
	text string
	// rank is the cut rank of a clipped or thread section (rankDiscussion…), 0 for a fixed one.
	rank int
	// head and tail frame the body or the entries; they are never cut.
	head, tail string
	// body is a clipped section's text, cut to limit; wrap, when set, frames the cut body (a fence).
	body string
	wrap func(string) string
	// entries are a thread's entries, oldest first, each cut to perEntry; limit is their total.
	entries  []string
	perEntry int
	thread   bool
	limit    int
	// cut and out record what fit did: the part was shortened, or left out whole.
	cut, out bool
}

// fixed is a section that is never cut.
func fixed(name, shorten, text string) section {
	return section{name: name, shorten: shorten, text: text}
}

// clipped is a section whose body is cut to limit bytes, and further by fit at its rank.
func clipped(name string, rank int, head, body string, limit int, tail string) section {
	return section{name: name, rank: rank, head: head, body: body, limit: limit, tail: tail}
}

// threadOf is a section of entries, oldest first, each cut to perEntry, the newest kept within total;
// fit lowers total at its rank, so the oldest entries go first.
func threadOf(name string, rank int, head string, entries []string, perEntry, total int, tail string) section {
	return section{name: name, rank: rank, head: head, entries: entries, perEntry: perEntry, limit: total, tail: tail, thread: true}
}

// render writes the section at its current limit.
func (s section) render() string {
	switch {
	case s.rank == 0:
		return s.text
	case s.out:
		return s.head + fmt.Sprintf("_(Left out to fit the task: %s.)_\n", s.name) + s.tail
	case s.thread:
		kept, note := fitThread(s.entries, s.perEntry, s.limit)
		if len(kept) == 0 {
			return ""
		}
		return s.head + note + strings.Join(kept, "\n\n") + s.tail
	}
	body := clip(s.body, s.limit)
	if s.wrap != nil {
		body = s.wrap(body)
	}
	return s.head + body + s.tail
}

// content is how many bytes of its body or entries the section holds at its current limit: what fit
// can still cut.
func (s section) content() int {
	switch {
	case s.rank == 0 || s.out:
		return 0
	case s.thread:
		kept, _ := fitThread(s.entries, s.perEntry, s.limit)
		n := 0
		for _, e := range kept {
			n += len(e)
		}
		return n
	}
	return min(len(s.body), s.limit)
}

// lower shortens the section by at least excess bytes of content, and leaves it out once none is left.
func (s *section) lower(excess int) {
	s.limit = s.content() - excess
	s.cut = true
	if s.limit <= 0 || s.content() == 0 { // a thread whose newest entry no longer fits keeps none
		s.out = true
	}
}

// task is an agent's task: its sections, in order. Service.runAgent fits it to taskLimit (fit).
type task []section

// fixedTask wraps one string the engine wrote as a task of one fixed section, which no person can
// shorten: a follow-up such as a failed check's output.
func fixedTask(name, text string) task {
	return task{fixed(name, "", text)}
}

// and returns t with the sections after it, leaving t as it is.
func (t task) and(s ...section) task {
	out := make(task, 0, len(t)+len(s))
	return append(append(out, t...), s...)
}

// String renders every section at its own limit: the task as built, uncut.
func (t task) String() string {
	var b strings.Builder
	for _, s := range t {
		b.WriteString(s.render())
	}
	return b.String()
}

// fit renders the task within limit bytes. cut says whether a part was shortened to fit: the parts
// that may be are shortened in the order of their rank (A-1), each down to nothing before the next,
// and a note at the top of the task says which were cut or left out. A task still over limit once
// every such part is left out is a *taskTooLargeError, naming its largest fixed section: it is not
// run.
func (t task) fit(limit int) (text string, cut bool, err error) {
	text = t.String()
	if len(text) <= limit {
		return text, false, nil
	}
	size := len(text)
	t = t.and() // a copy: fit lowers the limits of its sections
	for {
		text = t.cutNote(limit) + t.String()
		excess := len(text) - limit
		if excess <= 0 {
			return text, true, nil
		}
		i := t.nextCut()
		if i < 0 {
			largest := t.largestFixed()
			return "", false, &taskTooLargeError{part: largest.name, shorten: largest.shorten, size: size, limit: limit}
		}
		t[i].lower(excess)
	}
}

// nextCut is the index of the section fit shortens next: the first of the lowest rank that still
// holds content, -1 when none does.
func (t task) nextCut() int {
	next := -1
	for i, s := range t {
		if s.rank == 0 || s.content() == 0 {
			continue
		}
		if next < 0 || s.rank < t[next].rank {
			next = i
		}
	}
	return next
}

// largestFixed is the largest section fit cannot cut.
func (t task) largestFixed() section {
	largest := section{}
	for _, s := range t {
		if s.rank == 0 && len(s.text) > len(largest.text) {
			largest = s
		}
	}
	return largest
}

// cutNote is the note at the top of a cut task: the parts that were cut and those left out (FR-4).
// It is empty when nothing was.
func (t task) cutNote(limit int) string {
	var cut, out []string
	for _, s := range t {
		switch {
		case s.out:
			out = append(out, s.name)
		case s.cut:
			cut = append(cut, s.name)
		}
	}
	if len(cut) == 0 && len(out) == 0 {
		return ""
	}
	var parts []string
	if len(cut) > 0 {
		parts = append(parts, "cut: "+strings.Join(cut, ", "))
	}
	if len(out) > 0 {
		parts = append(parts, "left out: "+strings.Join(out, ", "))
	}
	return fmt.Sprintf("_Note: this task was shortened to fit the limit of %d bytes (%s)._\n\n", limit, strings.Join(parts, "; "))
}

// taskTooLargeError is a task over the limit once every part that can be cut is: the agent cannot
// start with it, and a retry fails the same way until part is shortened (it matches
// agent.ErrCannotStart).
type taskTooLargeError struct {
	part, shorten string
	size, limit   int
}

func (e *taskTooLargeError) Error() string {
	return fmt.Sprintf("the task is too large: %d bytes, over the limit of %d, and its largest part, %s, cannot be cut", e.size, e.limit, e.part)
}

func (e *taskTooLargeError) Is(target error) bool { return target == agent.ErrCannotStart }

// The parts of a task, as the failure advice and the cut note name them.
const (
	// The parts of the task of `/ai ask`, on a ticket, a pull request or a line.
	questionPart         = "your question"
	questionShorten      = "shorten your question"
	earlierCommentsPart  = "the earlier comments"
	linkedTicketBodyPart = "the linked ticket's description"
	linkedDiscussionPart = "the discussion of the linked ticket"
	commentedLinePart    = "the commented line and its diff hunk"
	lineThreadPart       = "the earlier comments of the line's thread"
	// followUpPart is what the engine tells the agent after an attempt: a failed check, a missing
	// report line, the files still in conflict.
	followUpPart = "the engine's follow-up"
	// ciKeptPart is the note on the CI changes the engine took out of the working tree.
	ciKeptPart = "the note on the kept CI changes"
	// limitsPart is the call's turn limit and time, which runAgent adds at the end of every task.
	limitsPart = "the limits of this run"
	// The parts of the implementer's round.
	instructionsPart   = "the instructions"
	ticketBodyPart     = "the ticket's description"
	discussionPart     = "the discussion"
	answerPart         = "the answer to the agent's question"
	answerShorten      = "edit your answer to the agent's question"
	decisionsPart      = "the binding decisions"
	designPart         = "the technical design"
	reviewFeedbackPart = "the review feedback"
	descriptionPart    = "the description of the pull request"
	mergePart          = "the merge section"
	// The parts of the other state agents' tasks.
	refinedPart      = "the refined ticket"
	splitPart        = "the split"
	originalPart     = "the original request"
	verdictPart      = "the design verdict"
	verdictShorten   = "shorten the design verdict in the ticket's description"
	reportPart       = "the report format"
	checksPart       = "the checks report"
	findingsPart     = "the challenge's findings"
	wholeFeaturePart = "the note on the whole feature"
	// previousReviewPart is the previous review in a later review round.
	previousReviewPart = "the previous review"
)

// answerSection is the answer to the agent's last question, a fixed section a person shortens by
// editing it; nothing when there is no answer.
func answerSection(answer *forge.Comment) task {
	if answer == nil {
		return nil
	}
	return task{fixed(answerPart, answerShorten, fmt.Sprintf("\n## Answer to your question, from @%s\n\n%s\n", answer.Author, answer.Body))}
}
