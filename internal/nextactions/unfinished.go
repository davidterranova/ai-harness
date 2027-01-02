package nextactions

import (
	"errors"
	"fmt"
	"strings"
)

// While a pull request holds the unfinished work of a stopped run, its description starts with a
// statement that says so (#724, TD-8), above the "Before merging" block. The statement is for people: no
// decision reads it, the engine's own record is in the run's report on the ticket (dispatch). It holds no
// code fence, closing keyword or marker of the engine, so every reader of a description reads it the same
// with or without it.

// The markers around the statement. The engine overwrites what is between them.
const (
	UnfinishedBegin = "<!-- ai-harness:unfinished-work -->"
	UnfinishedEnd   = "<!-- /ai-harness:unfinished-work -->"
)

// ErrUnfinishedMarkers is returned when a text holds a start marker of the statement without its end
// marker, or more than one statement.
var ErrUnfinishedMarkers = errors.New("the unfinished-work markers are unbalanced or repeated")

// The results of a project check on unfinished work.
const (
	CheckPassed       = "passed"
	CheckFailed       = "failed"
	CheckNotCompleted = "not_completed" // cut by the job's time, or never run
)

// Why a failure of a project check is not confirmed: no second run settled it. The record of unfinished work
// holds these codes.
const (
	UnconfirmedNoTime  = "no_time"          // too little time was left for a second run
	UnconfirmedCut     = "cut"              // the job deadline cut the second run
	UnconfirmedChanged = "files_changed"    // the files were no longer those of the first run
	UnconfirmedUnread  = "files_unreadable" // whether the files changed could not be read
)

// CheckResult is the result of one project check on the commit that holds the unfinished work.
type CheckResult struct {
	Command string `json:"command"`
	Result  string `json:"result"`
	// Unstable is set for a check that passed at its second run, on the same files, after it had failed.
	Unstable bool `json:"unstable,omitempty"`
	// Unconfirmed is why a failure is not confirmed (UnconfirmedNoTime…), "" for a confirmed one.
	Unconfirmed string `json:"unconfirmed,omitempty"`
}

// UnconfirmedReason says in words why a failure is not confirmed. A code it does not know, from a newer
// engine, gets a text that claims nothing.
func UnconfirmedReason(code string) string {
	switch code {
	case UnconfirmedNoTime:
		return "too little time was left before the job deadline to run it again"
	case UnconfirmedCut:
		return "the job deadline cut its second run"
	case UnconfirmedChanged:
		return "the files changed after its first run started, so it was not run again"
	case UnconfirmedUnread:
		return "the files could not be compared, so it was not run again"
	}
	return "it was not run again"
}

// Text is the result in words, for a person or an agent.
func (c CheckResult) Text() string {
	switch {
	case c.Result == CheckPassed && c.Unstable:
		return "passed, unstable"
	case c.Result == CheckFailed && c.Unconfirmed != "":
		return "failed, not confirmed (" + UnconfirmedReason(c.Unconfirmed) + ")"
	case c.Result == CheckPassed, c.Result == CheckFailed:
		return c.Result
	}
	return "not completed"
}

// Unfinished is what the statement says.
type Unfinished struct {
	Agent string
	// Stop is the engine's sentence on what stopped the run.
	Stop   string
	Checks []CheckResult
}

// checkCommandLimit is the longest check command the statement shows, in characters.
const checkCommandLimit = 200

// BuildUnfinished returns the statement, markers included.
func BuildUnfinished(u Unfinished) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n🚧 **Unfinished work**: the `%s` agent was stopped before it finished, so do not merge this pull request. The agent's next run continues from it: the report on the ticket says whether the engine starts that run by itself; if not, comment `/ai retry` there.\n\n**What stopped it:** %s\n\n",
		UnfinishedBegin, u.Agent, plainLine(u.Stop))
	if len(u.Checks) == 0 {
		b.WriteString("**Project checks:** the repository has none.\n")
	} else {
		b.WriteString("**Project checks** on this work:\n\n")
	}
	for _, c := range u.Checks {
		mark := "⏳"
		switch c.Result {
		case CheckPassed:
			mark = "✅"
		case CheckFailed:
			mark = "❌"
		}
		cmd := []rune(strings.ReplaceAll(plainLine(c.Command), "`", "'"))
		if len(cmd) > checkCommandLimit {
			cmd = append(cmd[:checkCommandLimit], '…')
		}
		fmt.Fprintf(&b, "- %s `%s`: %s\n", mark, string(cmd), c.Text())
	}
	b.WriteString(UnfinishedEnd)
	return b.String()
}

// plainLine is s on one line, with what a reader of descriptions looks for broken: a code fence, a marker
// of the engine and a closing keyword.
func plainLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	s = strings.ReplaceAll(s, "```", "'''")
	s = strings.ReplaceAll(s, "ai-harness:", "ai-harness: ")
	return ClosesIssue.ReplaceAllStringFunc(s, func(m string) string { return strings.Replace(m, "#", "# ", 1) })
}

var unfinishedBlock = topBlock{begin: UnfinishedBegin, end: UnfinishedEnd, err: ErrUnfinishedMarkers}

// ApplyUnfinished puts the statement at the very start of a description, in place of the one it has; an
// empty statement removes it. The rest stays as it is, as with ApplyGate. It returns
// ErrUnfinishedMarkers, and no text, when the markers are unbalanced or repeated.
func ApplyUnfinished(body, statement string) (string, error) {
	return unfinishedBlock.apply(body, statement)
}

// CarryUnfinished puts the statement that from holds at the start of to, as CarryGate does its block.
func CarryUnfinished(from, to string) string {
	statement, ok := unfinishedBlock.current(from)
	if !ok {
		return to
	}
	out, err := ApplyUnfinished(to, statement)
	if err != nil {
		return to
	}
	return out
}
