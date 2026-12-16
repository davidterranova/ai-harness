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
