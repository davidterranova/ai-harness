package agent

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// UsageLimitError is the error of a run that stopped on the usage limit of a Claude subscription
// (claude.auth oauth_token). It is distinct from every other run error, so the dispatcher can tell it
// apart with UsageLimit.
type UsageLimitError struct {
	// Agent is the name of the agent whose run stopped.
	Agent string
	// ResetAt is when the limit resets. When Unknown, it is a guess: the end of the run plus
	// unknownResetWait.
	ResetAt time.Time
	// Unknown reports that the reset time could not be read from the CLI's output.
	Unknown bool
	// Gated reports that the engine held the run back before it started, because the limit had not
	// reset yet; false for a run the CLI stopped.
	Gated bool
	// Raw is the CLI's result text, for the log when the reset time is unknown.
	Raw string
}

// Error names the agent and the reset time. It holds none of the failure texts of the usage package,
// so a comment can quote it without reading as a failed run.
func (e *UsageLimitError) Error() string {
	if e.Unknown {
		return fmt.Sprintf("the %s agent reached the usage limit, which resets at an unknown time", e.Agent)
	}
	return fmt.Sprintf("the %s agent reached the usage limit, which resets at %s", e.Agent, FormatReset(e.ResetAt))
}

// UsageLimit returns the UsageLimitError in err's chain, if any.
func UsageLimit(err error) (*UsageLimitError, bool) {
	var lim *UsageLimitError
	if errors.As(err, &lim) {
		return lim, true
	}
	return nil, false
}

// FormatReset gives a reset time as its date and time in UTC, never the time alone: a weekly limit
// can reset days later.
func FormatReset(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

// unknownResetWait is how long after the end of the run a limit whose reset time cannot be read is
// taken to reset.
const unknownResetWait = time.Hour

// rateLimitAllowed is the status of a rate_limit_event that lets the run go on.
const rateLimitAllowed = "allowed"

// rateLimitInfo is the payload of the stream's rate_limit_event:
// {"type":"rate_limit_event","rate_limit_info":{"status":"allowed","resetsAt":1797699600,"rateLimitType":"five_hour",…}}.
type rateLimitInfo struct {
	Status string `json:"status"`
	// ResetsAt is in Unix seconds.
	ResetsAt int64  `json:"resetsAt"`
	Type     string `json:"rateLimitType"`
}

// limitText matches a result text that names the usage limit, such as
// "You've hit your 5-hour limit · resets 4:50pm (UTC)".
var limitText = regexp.MustCompile(`(?i)\b(hit|reached) (your|the) [^.·]*\blimit\b|\busage limit reached\b`)

// usageLimit tells whether an error result is a stop on the usage limit, and when the limit resets.
// The result's subtype is never used: it was "success" on a real stop. A non-allowed rate_limit_event
// before the result, or a result text that names the limit, makes the stop one; the event's reset time
// wins over the text's.
func usageLimit(agent string, res Result, end time.Time) (*UsageLimitError, bool) {
	if !res.IsError || (res.rateLimit == nil && !limitText.MatchString(res.Text)) {
		return nil, false
	}
	lim := &UsageLimitError{Agent: agent, Raw: res.Text}
	if res.rateLimit != nil && res.rateLimit.ResetsAt > 0 {
		lim.ResetAt = time.Unix(res.rateLimit.ResetsAt, 0).UTC()
		return lim, true
	}
	at, known := parseReset(res.Text, end)
	lim.ResetAt, lim.Unknown = at, !known
	return lim, true
}

// resetText finds the reset time in a result text and the zone it names in parentheses:
// "resets 4:50pm (UTC)", "resets Jan 2 at 4pm (Europe/Paris)".
var resetText = regexp.MustCompile(`(?i)\bresets\s+(?:at\s+|on\s+)?([^()·]+?)\s*\(([^()\s]+)\)`)

// The layouts of a reset time, matched against the lowercased text: time.Parse reads month names in
// any case, but am and pm only in the case of the layout. The dated ones are guesses: the weekly text
// has never been seen.
var (
	clockLayouts = []string{"3:04pm", "3pm", "15:04"}
	datedLayouts = []string{
		"Jan 2, 3:04pm", "Jan 2, 3pm", "Jan 2 at 3:04pm", "Jan 2 at 3pm", "Jan 2 3:04pm", "Jan 2 3pm",
		"Jan 2, 2006, 3:04pm", "Jan 2, 2006 at 3:04pm", "Jan 2, 2006 3:04pm",
		"Jan 2, 2006, 3pm", "Jan 2, 2006 at 3pm", "Jan 2, 2006 3pm",
		"2006-01-02 15:04",
	}
)

// parseReset reads the reset time of a result text, given the end of the run. A time with no date is
// its next occurrence after end, in the zone the text names; a dated time is that instant, even when
// it is not after end. Anything else, an unknown zone included, gives end plus unknownResetWait with
// known false.
func parseReset(text string, end time.Time) (at time.Time, known bool) {
	fallback := end.Add(unknownResetWait)
	m := resetText.FindStringSubmatch(text)
	if m == nil {
		return fallback, false
	}
	loc, err := time.LoadLocation(m[2])
	if err != nil {
		return fallback, false
	}
	value := strings.ToLower(strings.Join(strings.Fields(m[1]), " "))
	local := end.In(loc)
	for _, layout := range clockLayouts {
		if t, err := time.Parse(layout, value); err == nil {
			at := time.Date(local.Year(), local.Month(), local.Day(), t.Hour(), t.Minute(), 0, 0, loc)
			if !at.After(end) {
				at = time.Date(local.Year(), local.Month(), local.Day()+1, t.Hour(), t.Minute(), 0, 0, loc)
			}
			return at, true
		}
	}
	for _, layout := range datedLayouts {
		if t, err := time.Parse(layout, value); err == nil {
			year := t.Year()
			if !strings.Contains(layout, "2006") {
				year = nearestYear(local, t.Month(), t.Day())
			}
			return time.Date(year, t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, loc), true
		}
	}
	return fallback, false
}

// nearestYear is the year of the date month/day closest to end: a reset named in early January at
// the end of December is the next year's.
func nearestYear(end time.Time, month time.Month, day int) int {
	year := end.Year()
	best := year
	bestGap := time.Duration(1<<63 - 1)
	for _, y := range []int{year - 1, year, year + 1} {
		gap := time.Date(y, month, day, 0, 0, 0, 0, end.Location()).Sub(end).Abs()
		if gap < bestGap {
			best, bestGap = y, gap
		}
	}
	return best
}
