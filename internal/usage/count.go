package usage

import (
	"log/slog"
	"strconv"
)

// Counter counts the runs that comments report, each once: a run reported in several comments (the
// ticket report and the CI handoff comment on its pull request) or read twice counts once.
type Counter struct {
	// Bot is the login of the harness account: only its comments report runs.
	Bot string
	// Log gets a warning for each malformed record.
	Log  *slog.Logger
	seen map[string]bool
}

// Add reads a comment on the given issue or pull request (0 when not known). It returns the runs the
// comment reports (ReadAll) that were not counted yet: none when the comment reports none, is not
// the bot's, or reports only runs already counted. A refinement report that was challenged reports
// two runs.
func (c *Counter) Add(issue, comment int64, author, body string) []Run {
	if author != c.Bot {
		return nil
	}
	runs, err := ReadAll(body)
	if err != nil && c.Log != nil {
		c.Log.Warn("reading the run from its footer: the usage record cannot be read", "issue", issue, "comment", comment, "error", err)
	}
	var out []Run
	for _, run := range runs {
		if run.Key == "" { // a run that failed before it reported has no footer: its comment is the run
			run.Key = "comment " + strconv.FormatInt(issue, 10) + "/" + strconv.FormatInt(comment, 10)
		}
		if c.seen == nil {
			c.seen = map[string]bool{}
		}
		if c.seen[run.Key] {
			continue
		}
		c.seen[run.Key] = true
		out = append(out, run)
	}
	return out
}
