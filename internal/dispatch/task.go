package dispatch

import (
	"fmt"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// section is one part of an agent's task. A fixed section is never cut.
type section struct {
	// name is the part as the failure advice shows it ("the answer").
	name string
	// shorten tells a person how to shorten the part ("edit your answer comment"). It is empty when
	// no person can: the engine wrote the part.
	shorten string
	text    string
}

// fixed is a section that is never cut.
func fixed(name, shorten, text string) section {
	return section{name: name, shorten: shorten, text: text}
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
		b.WriteString(s.text)
	}
	return b.String()
}

// fit renders the task within limit bytes. cut says whether a part was shortened to fit. A task whose
// fixed sections exceed limit on their own is a *taskTooLargeError, naming the largest of them: it is
// not run.
func (t task) fit(limit int) (text string, cut bool, err error) {
	text = t.String()
	if len(text) <= limit {
		return text, false, nil
	}
	largest := section{}
	for _, s := range t {
		if len(s.text) > len(largest.text) {
			largest = s
		}
	}
	return "", false, &taskTooLargeError{part: largest.name, shorten: largest.shorten, size: len(text), limit: limit}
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

// The parts a task is refused for while its builder returns it as one fixed section.
const (
	// ticketPart is the task of a state's agent, built from the ticket.
	ticketPart    = "the ticket (its description, its discussion and the answer to the agent's question)"
	ticketShorten = "shorten the ticket's description or your answer to the agent's question"
	// askPart is the task of `/ai ask`, on a ticket, a pull request or a line.
	askPart    = "your question and what it is asked on"
	askShorten = "shorten your question"
	// followUpPart is what the engine tells the agent after an attempt: a failed check, a missing
	// report line, the files still in conflict.
	followUpPart = "the engine's follow-up"
	// ciKeptPart is the note on the CI changes the engine took out of the working tree.
	ciKeptPart = "the note on the kept CI changes"
)

// ticketTaskOf wraps the task of a state's agent, built from the ticket, as one fixed section.
func ticketTaskOf(text string) task {
	return task{fixed(ticketPart, ticketShorten, text)}
}
