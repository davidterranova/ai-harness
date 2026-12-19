package dispatch

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// RunInfo is what one of the bot's comments says about an agent run, for reports.
type RunInfo struct {
	Agent   string
	CostUSD float64
	Failed  bool
	// Segment is set for the record of a resumed segment of a run ("<run>-r<n>"): its cost is the
	// segment's, but it is not another run.
	Segment bool
}

// ParseRun reads a bot comment: a run report or failure, or nothing (ok false) for other comments
// and placeholders of runs still going. It reads the comment's usage record, else its last footer
// (usage.Read).
//
// It reads one comment and does not check its author or whether another comment reports the
// same run: to count runs, use usage.Counter, which does both.
//
// The budget check and the digest's run totals read runs with usage.Counter; the digest's
// Refinement table uses it to tell the refiner's reports from other comments.
func ParseRun(body string) (RunInfo, bool) {
	run, ok, _ := usage.Read(body)
	if !ok {
		return RunInfo{}, false
	}
	return RunInfo{Agent: run.Agent, CostUSD: run.CostUSD, Failed: run.Failed}, true
}

// ParseRuns reads every run a bot comment reports (usage.ReadAll): one per usage record, else the one
// run ParseRun reads, so that a challenged refinement report gives the refiner's run and the
// challenger's (FR-28), and a resumed run one more per segment, marked Segment. A record says
// whether its run failed; for a report with a challenge marker whose record cannot be read, the marker says it (the refiner never, the challenger when the
// challenge failed), because its text quotes findings and is not scanned for failures.
func ParseRuns(body string) []RunInfo {
	runs, _ := usage.ReadAll(body)
	ch, challenged := ParseChallenge(body)
	out := make([]RunInfo, 0, len(runs))
	for _, run := range runs {
		info := RunInfo{Agent: run.Agent, CostUSD: run.CostUSD, Failed: run.Failed, Segment: run.Segment()}
		if challenged && run.Record == nil {
			info.Failed = run.Agent == "challenger" && ch.Outcome == ChallengeFailed
		}
		out = append(out, info)
	}
	return out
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

// The outcomes of a challenge, as its marker records them (FR-29).
const (
	// ChallengeDone: the challenger ran and gave a usable report.
	ChallengeDone = "done"
	// ChallengeSkipped: the challenge did not start, for the ticket's budget, or because the ticket is
	// not risky under refinement.challenge: risky. It is not a run.
	ChallengeSkipped = "skipped"
	// ChallengeFailed: the challenger failed, timed out or was unusable twice: one failed run.
	ChallengeFailed = "failed"
	// ChallengeStopped: a person paused the ticket during the round: a run that did not fail.
	ChallengeStopped = "stopped"
)

// ChallengeInfo is what the challenge marker of a refinement report says: the challenge's outcome,
// its findings by kind, and how many the refiner applied and declined.
type ChallengeInfo struct {
	Outcome              string
	Amend, Cut, Escalate int
	Applied, Declined    int
}

// Findings is the number of findings of every kind.
func (c ChallengeInfo) Findings() int { return c.Amend + c.Cut + c.Escalate }

// challengeMarkerRe reads the marker challengeMarker writes. It must start a line, as the engine
// writes it, so that an agent's quoted text never counts.
var challengeMarkerRe = regexp.MustCompile(`(?m)^<!-- ai-harness:challenge outcome=(done|skipped|failed|stopped) amend=(\d+) cut=(\d+) escalate=(\d+) applied=(\d+) declined=(\d+) -->`)

// challengeMarker is the hidden line a challenged refinement report carries (FR-29).
func challengeMarker(c ChallengeInfo) string {
	return fmt.Sprintf("<!-- ai-harness:challenge outcome=%s amend=%d cut=%d escalate=%d applied=%d declined=%d -->",
		c.Outcome, c.Amend, c.Cut, c.Escalate, c.Applied, c.Declined)
}

// ParseChallenge reads the challenge marker of a bot comment, or nothing (ok false) for a comment
// without one, such as a refinement report of a round that was not challenged.
func ParseChallenge(body string) (ChallengeInfo, bool) {
	m := challengeMarkerRe.FindStringSubmatch(body)
	if m == nil {
		return ChallengeInfo{}, false
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	return ChallengeInfo{Outcome: m[1], Amend: n(2), Cut: n(3), Escalate: n(4), Applied: n(5), Declined: n(6)}, true
}

// Challenged reports whether the challenger ran to the end on the refinement (outcome done).
func (c ChallengeInfo) Challenged() bool { return c.Outcome == ChallengeDone }

// fixMarkerRe reads the marker fixMarker writes on the answer to `/ai fix` in Refinement.
var fixMarkerRe = regexp.MustCompile(`(?m)^<!-- ai-harness:fix challenged=(yes|no) -->`)

// fixMarker is the hidden line of the answer to `/ai fix` when the refiner refines again (FR-6): it
// tells that round from a `/ai retry` one, and records whether the latest refinement report of the
// ticket was challenged (FR-29).
func fixMarker(challenged bool) string {
	v := "no"
	if challenged {
		v = "yes"
	}
	return "<!-- ai-harness:fix challenged=" + v + " -->"
}

// ParseFixAck reads the answer to an `/ai fix` in Refinement: ok is false for any other comment,
// including an answer posted before the marker existed (it reads as a retry, NFR-4).
func ParseFixAck(body string) (challenged, ok bool) {
	m := fixMarkerRe.FindStringSubmatch(body)
	if m == nil {
		return false, false
	}
	return m[1] == "yes", true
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
