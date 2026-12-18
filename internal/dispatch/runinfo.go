package dispatch

import (
	"regexp"
	"strconv"
	"strings"
)

// RunInfo is what one of the bot's comments says about an agent run, for reports.
type RunInfo struct {
	Agent   string
	CostUSD float64
	Failed  bool
}

// footerLine reads the agent and the cost of a run footer (see footer).
var footerLine = regexp.MustCompile(`<sub>([a-z][a-z0-9-]*) · .*· ~\$(\d+(?:\.\d+)?)(?: · v\S+)? · \[run\]`)

// failureTexts start the comments of runs that did not do their job.
var failureTexts = []string{"agent stopped:", "could not answer:", "This run never reported", "Ticket budget reached",
	"agent was stopped: the job's time ran out", "The job ran out of time"}

// ParseRun reads a bot comment: a run report or failure, or nothing (ok false) for other comments
// and placeholders of runs still going.
func ParseRun(body string) (RunInfo, bool) {
	var info RunInfo
	found := false
	if m := footerLine.FindStringSubmatch(body); m != nil {
		info.Agent = m[1]
		info.CostUSD, _ = strconv.ParseFloat(m[2], 64)
		found = true
	}
	for _, t := range failureTexts {
		if strings.Contains(body, t) {
			info.Failed, found = true, true
		}
	}
	if info.Agent == "" {
		if m := runMarker.FindStringSubmatch(body); m != nil {
			info.Agent = m[1]
		}
	}
	return info, found
}

// QuestionInfo is what one of the bot's question comments (see ask) says: the agent that asked
// and the number of questions it holds.
type QuestionInfo struct {
	Agent     string
	Questions int
}

// numberedItem starts a top-level numbered Markdown list item, as the refiner lays out its questions.
var numberedItem = regexp.MustCompile(`^ {0,3}\d+[.)][ \t]`)

// questionEnds start what follows the question in a question comment (see ask).
var questionEnds = []string{"\n\n**What the agent found:**", "\n\nReply in a comment; the agent resumes"}

// ParseQuestion reads a bot comment: a question round of an agent, or nothing (ok false) for other
// comments. A question holds as many questions as top-level numbered items, and at least one.
func ParseQuestion(body string) (QuestionInfo, bool) {
	if !strings.Contains(body, questionMarker) {
		return QuestionInfo{}, false
	}
	var info QuestionInfo
	if m := runMarker.FindStringSubmatch(body); m != nil {
		info.Agent = m[1]
	}
	question := body
	for _, end := range questionEnds {
		if i := strings.Index(question, end); i >= 0 {
			question = question[:i]
		}
	}
	fence := false
	for _, line := range strings.Split(question, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fence = !fence
			continue
		}
		if !fence && numberedItem.MatchString(line) {
			info.Questions++
		}
	}
	info.Questions = max(info.Questions, 1)
	return info, true
}

// refineAgainLine is the engine's answer to `/ai fix` on a ticket in refinement (see planAgain).
var refineAgainLine = regexp.MustCompile(`🔁 The ([a-z][a-z0-9-]*) refines this ticket again with your instructions\.`)

// ParseRefineAgain reads a bot comment: the answer to an `/ai fix` that sent a ticket in refinement
// back to its agent, whose name it returns, or nothing (ok false) for other comments.
func ParseRefineAgain(body string) (agent string, ok bool) {
	if !strings.Contains(body, retryMarker) {
		return "", false
	}
	m := refineAgainLine.FindStringSubmatch(body)
	if m == nil {
		return "", false
	}
	return m[1], true
}
