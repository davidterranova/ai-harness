// Package usage writes and reads the usage record of an agent run: a hidden `ai-harness:usage` HTML
// comment the engine puts next to the human footer of every comment, review and reply that reports a
// run. It holds the run's unrounded cost, its tokens (cache included) and their split by model. The
// package also reads comments written before the record existed, from their footer, and counts each
// run once. It is a leaf: it imports no domain package.
package usage

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Version is the format version of the records this package writes. A record of another version is
// read as missing.
const Version = 1

// Outcome says whether a run did its job.
type Outcome string

const (
	OK     Outcome = "ok"
	Failed Outcome = "failed"
)

// Usage is what a run, or one model in it, used and cost.
type Usage struct {
	InputTokens      int     `json:"input_tokens"`
	OutputTokens     int     `json:"output_tokens"`
	CacheReadTokens  int     `json:"cache_read_tokens"`
	CacheWriteTokens int     `json:"cache_write_tokens"`
	CostUSD          float64 `json:"cost_usd"`
}

// Add returns the sum of u and v.
func (u Usage) Add(v Usage) Usage {
	return Usage{
		InputTokens: u.InputTokens + v.InputTokens, OutputTokens: u.OutputTokens + v.OutputTokens,
		CacheReadTokens: u.CacheReadTokens + v.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens + v.CacheWriteTokens,
		CostUSD: u.CostUSD + v.CostUSD,
	}
}

// costEpsilon is below any cost the CLI reports: a smaller remainder is rounding noise.
const costEpsilon = 1e-9

// Over returns what u has beyond v, field by field, never below 0.
func (u Usage) Over(v Usage) Usage {
	cost := u.CostUSD - v.CostUSD
	if cost < costEpsilon {
		cost = 0
	}
	return Usage{
		InputTokens: max(u.InputTokens-v.InputTokens, 0), OutputTokens: max(u.OutputTokens-v.OutputTokens, 0),
		CacheReadTokens: max(u.CacheReadTokens-v.CacheReadTokens, 0), CacheWriteTokens: max(u.CacheWriteTokens-v.CacheWriteTokens, 0),
		CostUSD: cost,
	}
}

// Model is one model's share of a run.
type Model struct {
	Model string `json:"model"`
	Usage
}

// Record is the usage record of one run.
type Record struct {
	Version int    `json:"v"`
	RunID   string `json:"run_id"`
	Agent   string `json:"agent"`
	Model   string `json:"model"`
	Effort  string `json:"effort,omitempty"`
	Turns   int    `json:"turns"`
	// DurationS is the time the agent worked, in seconds.
	DurationS float64 `json:"duration_s"`
	Usage
	Outcome Outcome `json:"outcome"`
	// End is when the run ended, in UTC, to the second.
	End time.Time `json:"end"`
	// Ticket is the ticket the run was for, and Workflow and WorkflowVersion its workflow; zero when
	// not known.
	Ticket          int64   `json:"ticket,omitempty"`
	Workflow        string  `json:"workflow,omitempty"`
	WorkflowVersion int     `json:"workflow_version,omitempty"`
	Models          []Model `json:"models"`
	// DeferredUntil is set on the record of a run the usage limit stopped and that runs again after
	// it resets: when it resets. Its outcome stays failed, so that a reader of version 1 that does
	// not know the field counts the run as failed; Read reads it as deferred.
	DeferredUntil time.Time `json:"deferred_until,omitzero"`
	// Resume is set on the record of a resumed segment of a run, whose run id is the run's with a
	// "-r<n>" suffix: why the segment resumed ("turn_limit" or "check_retry"). The record holds only
	// that segment's figures; the run's own record holds the rest.
	Resume string `json:"resume,omitempty"`
	// Cause is why a failed run failed, one of the causes Causes lists; empty on a run that did its
	// job, a deferred run, and a record written before the field existed. Every record of a resumed run
	// carries the run's cause. A reader counts a value it does not know as not recorded (KnownCause).
	Cause Cause `json:"cause,omitempty"`
	// Problems are the harness problems the run's agent reported on `PROBLEM:` lines, distinct, at
	// most five of at most 300 characters each; only on the run's own record, whatever its outcome,
	// and absent from a run without any and from a record written before the field existed.
	Problems []string `json:"problems,omitempty"`
	// Size is the size of the ticket of an implementer or reviewer run ("small", "medium" or
	// "large"), as its verdict block gave it when the run started; Designed is whether the ticket had a
	// design, and SizeCell whether the cell of the agent's `model_by_size` chose the run's model. All
	// three are absent when the ticket had no size, and from a record written before they existed.
	Size     string `json:"size,omitempty"`
	Designed *bool  `json:"designed,omitempty"`
	SizeCell *bool  `json:"size_cell,omitempty"`
	// BudgetUSD is the ticket's budget the budget check settled for the record's segment, in USD, 0
	// for no limit: the run's start for its own record (and a check-retry segment), the check found
	// again at a turn-limit resume for that segment. Absent from a run whose start no budget check
	// settled (an `/ai ask`, a line thread, a command's run) and from a record written before it existed.
	BudgetUSD *float64 `json:"budget_usd,omitempty"`
	// The memory of the run, over all its calls and checks; only on the run's own record, whatever its
	// outcome, and each absent when it was not measured and from a record written before they existed.
	// MemoryPeakBytes is the highest use without the file cache that can be reclaimed, MemoryLimitBytes
	// the limit at that time, and MemoryScope whether both are the job's ("job") or those of the whole
	// machine ("machine"). MemoryPressureS is the time under pressure in seconds, 0 only when the run was
	// measured and met none.
	MemoryPeakBytes  *int64   `json:"memory_peak_bytes,omitempty"`
	MemoryLimitBytes *int64   `json:"memory_limit_bytes,omitempty"`
	MemoryScope      string   `json:"memory_scope,omitempty"`
	MemoryPressureS  *float64 `json:"memory_pressure_s,omitempty"`
	// UnstableChecks are the commands of the project checks that failed, then passed on the same files, in
	// the run, each once; only on the run's own record, whatever its outcome, and absent from a run without
	// any and from a record written before the field existed.
	UnstableChecks []string `json:"unstable_checks,omitempty"`
}

// segmentID reads the run id of a resumed segment: "<run>-r<n>", n from 1.
var segmentID = regexp.MustCompile(`^(.+)-r[1-9][0-9]*$`)

// SegmentOf returns the run a resumed segment's run id belongs to, with its one trailing "-r<n>"
// removed, and true; for any other run id, the id itself and false.
func SegmentOf(runID string) (run string, ok bool) {
	if m := segmentID.FindStringSubmatch(runID); m != nil {
		return m[1], true
	}
	return runID, false
}

// DeferredMarker starts the marker of a comment whose run waits for the usage limit to reset. Read
// reads a comment that holds it, and whose record cannot be read, as a deferred run from its footer.
const DeferredMarker = "<!-- ai-harness:deferred "

// marker names the record. Agent text never holds it once Neutralise has run, except in the patch of
// a CI handoff, which stays byte-exact for `/ai apply-ci`.
const marker = "ai-harness:usage"

// A record counts only where its marker starts a line: the engine always writes it on its own line
// after the footer, and every line of a diff starts with "+", "-" or a space, so a record an agent put
// in a CI file never parses from the patch of a handoff.
var (
	recordLine  = regexp.MustCompile(`(?m)^<!-- ` + marker + ` (\{.*?\}) -->`)
	recordStart = regexp.MustCompile(`(?m)^<!-- ` + marker)
	anyMarker   = regexp.MustCompile(`(?i)ai-harness:usage`)
)

// Format writes the record as the HTML comment that goes next to a run's footer. The JSON escapes
// `<` and `>`, so the comment cannot end early.
func Format(r Record) string {
	r.End = r.End.UTC().Truncate(time.Second)
	if !r.DeferredUntil.IsZero() {
		r.DeferredUntil = r.DeferredUntil.UTC().Truncate(time.Second)
	}
	b, err := json.Marshal(r)
	if err != nil { // a Record has only plain fields: this cannot fail
		panic(fmt.Sprintf("usage: marshal a record: %v", err))
	}
	return "<!-- " + marker + " " + string(b) + " -->"
}

// HasRecord reports whether a text holds a usage record that starts a line, readable or not: the
// text reports a run's cost.
func HasRecord(text string) bool { return recordStart.MatchString(text) }

// Neutralise breaks every usage marker in text an agent wrote, so that only the engine's record of a
// comment can be read. It keeps the text readable: "ai-harness:usage" becomes "ai-harness: usage".
func Neutralise(text string) string {
	return anyMarker.ReplaceAllStringFunc(text, func(m string) string {
		return m[:len("ai-harness:")] + " " + m[len("ai-harness:"):]
	})
}

// Split is the record's per-model entries: the CLI's figures for each model, with whatever the totals
// have beyond their sum given to own, the agent's model, so that the entries add up to the totals.
// With no per-model figures, the whole run goes to own. The entries are sorted by model.
func Split(own string, total Usage, byModel map[string]Usage) []Model {
	var sum Usage
	merged := make(map[string]Usage, len(byModel)+1)
	for m, u := range byModel {
		sum = sum.Add(u)
		merged[m] = u
	}
	if rest := total.Over(sum); rest != (Usage{}) || len(merged) == 0 {
		merged[own] = merged[own].Add(rest)
	}
	out := make([]Model, 0, len(merged))
	for m, u := range merged {
		out = append(out, Model{Model: m, Usage: u})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Model < out[j].Model })
	return out
}

// Run is a run that a comment reports.
type Run struct {
	// Key tells runs apart: the run id of a record, else the footer line, else the comment.
	Key string
	// Group is the run a record belongs to: Key without the "-r<n>" suffix of a resumed segment's run
	// id, else Key. Every segment of a run, and its own record, share it.
	Group string
	// Continues is set by Counter on a record whose Group it has returned already: a segment of a run
	// already counted, or the run's own record met after a segment of it. Its cost counts, but it is
	// not another run.
	Continues bool
	Agent     string
	CostUSD   float64
	// Failed is set for a run that did not do its job, Deferred for one the usage limit stopped and
	// that runs again after it resets, and Refused for one refused before it started because the
	// ticket had spent its budget (read from its "Ticket budget reached" text); at most one of them.
	// A refused run is not a run: no agent ran.
	Failed   bool
	Deferred bool
	Refused  bool
	// Cause is why a failed run failed, when the comment tells it; empty otherwise.
	Cause Cause
	// Engine is the engine version the comment's last run footer names (Engine), "" without one.
	Engine string
	// NeverReported is set for a failed run read from the sweep's "This run never reported" notice,
	// which has no record and no footer, whatever engine wrote it.
	NeverReported bool
	// Record is the run's record; nil when the comment has none that can be read.
	Record *Record
	// Budget is the ticket's budget the run's record holds (Record.BudgetUSD), or, for a refused run,
	// the budget its "Ticket budget reached" text names; nil otherwise. A comment with a readable
	// record never gives a refusal's budget.
	Budget *float64
}

// Segment tells whether the run is a resumed segment of another: its record's run id has the "-r<n>"
// suffix.
func (r Run) Segment() bool { return r.Group != "" && r.Group != r.Key }

// ErrMalformed is returned, wrapped, by Read when a comment's record cannot be read: its run is read
// from the footer instead.
var ErrMalformed = errors.New("malformed usage record")

// Read reads the run a comment reports: from its last usage record that starts a line and is not a
// resumed segment's (the first record when all are), else from its last run footer
// (comments written before the record existed), else from the text of a run that failed before it
// reported (a refusal, a run that never reported). ok is false for any other comment, such as a
// placeholder. A non-nil error says the comment's record is malformed or of an unknown version; the
// run returned is then the footer's.
func Read(body string) (run Run, ok bool, err error) {
	if ms := recordLine.FindAllStringSubmatch(body, -1); len(ms) > 0 {
		for i := len(ms) - 1; i >= 0; i-- {
			rec, perr := parse(ms[i][1])
			if perr != nil {
				err = perr
				break
			}
			if _, segment := SegmentOf(rec.RunID); segment && i > 0 {
				continue
			}
			run = recordRun(rec)
			run.Engine = Engine(body)
			return run, true, nil
		}
	} else if recordStart.MatchString(body) {
		err = fmt.Errorf("%w: no JSON object", ErrMalformed)
	}
	run, ok = fallback(body)
	return run, ok, err
}

// Engine is the engine version the last run footer of a comment names (`v0.14.1`), as written; "" when
// the comment has no footer or its footer names no version (written before 0.14).
func Engine(body string) string {
	ms := footerLine.FindAllStringSubmatch(body, -1)
	if len(ms) == 0 {
		return ""
	}
	return ms[len(ms)-1][3]
}

// BeforeFooter is the text of a comment before its last run footer: what the comment says, without the
// footer and the usage record after it. Without a footer it is the text before the first usage record
// that starts a line, and without either the whole text.
func BeforeFooter(body string) string {
	if locs := footerLine.FindAllStringIndex(body, -1); len(locs) > 0 {
		return body[:locs[len(locs)-1][0]]
	}
	if loc := recordStart.FindStringIndex(body); loc != nil {
		return body[:loc[0]]
	}
	return body
}

// ReadAll reads every run a comment reports: one per usage record that starts a line, in their
// order, else the one run Read reads (comments without a readable record: the last footer, or the
// run that failed before it reported). A refinement report that the challenger read reports two
// runs, the refiner's and the challenger's, each with its record; a resumed run reports one more
// record per resumed segment, in the same Group. It returns no run for any other
// comment. A non-nil error says a record is malformed or of an unknown version; the comment's other
// records still count, and when none can be read its run is read as Read does.
func ReadAll(body string) ([]Run, error) {
	var runs []Run
	var err error
	for _, m := range recordLine.FindAllStringSubmatch(body, -1) {
		rec, perr := parse(m[1])
		if perr != nil {
			err = perr
			continue
		}
		run := recordRun(rec)
		run.Engine = Engine(body)
		runs = append(runs, run)
	}
	if len(runs) > 0 {
		return runs, err
	}
	if err == nil && recordStart.MatchString(body) {
		err = fmt.Errorf("%w: no JSON object", ErrMalformed)
	}
	// Without a record, exactly as Read: the last footer, as before records existed.
	if run, ok := fallback(body); ok {
		runs = append(runs, run)
	}
	return runs, err
}

// recordRun is the run a readable record reports. A record with a reset time is deferred, whatever
// its outcome, and then not failed.
func recordRun(rec Record) Run {
	deferred := !rec.DeferredUntil.IsZero()
	group, _ := SegmentOf(rec.RunID)
	run := Run{Key: "run " + rec.RunID, Group: "run " + group, Agent: rec.Agent, CostUSD: rec.CostUSD,
		Failed: rec.Outcome == Failed && !deferred, Deferred: deferred, Record: &rec}
	if rec.BudgetUSD != nil {
		b := *rec.BudgetUSD
		run.Budget = &b
	}
	if run.Failed && KnownCause(rec.Cause) {
		run.Cause = rec.Cause
	}
	return run
}

func parse(doc string) (Record, error) {
	var rec Record
	if err := json.Unmarshal([]byte(doc), &rec); err != nil {
		return Record{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	switch {
	case rec.Version != Version:
		return Record{}, fmt.Errorf("%w: unknown version %d", ErrMalformed, rec.Version)
	case rec.RunID == "":
		return Record{}, fmt.Errorf("%w: no run id", ErrMalformed)
	case rec.Outcome != OK && rec.Outcome != Failed:
		return Record{}, fmt.Errorf("%w: unknown outcome %q", ErrMalformed, rec.Outcome)
	case math.IsNaN(rec.CostUSD) || rec.CostUSD < 0:
		return Record{}, fmt.Errorf("%w: cost %v", ErrMalformed, rec.CostUSD)
	}
	return rec, nil
}

// footerLine is a run footer, as the engine writes it before and next to a record: the agent first, the
// estimated cost, the version (since 0.14) and the run link last. It reads comments without a record.
var footerLine = regexp.MustCompile(`<sub>([a-z][a-z0-9-]*) · .*· ~\$(\d+(?:\.\d+)?)(?: · (v\S+))? · \[run\](?:\([^)\s]*\))?(?:</sub>)?`)

// runTagAgent reads the agent of a run tag (`<!-- ai-harness:run agent=… -->`), which names the agent
// of a run that failed before it reported.
var runTagAgent = regexp.MustCompile(`<!-- ai-harness:run agent=([a-z][a-z0-9-]*) `)

// failureTexts start the comments of runs that did not do their job.
var failureTexts = []string{"agent stopped:", "could not answer:", neverReportedText, budgetText,
	"agent was stopped: the job's time ran out", jobDeadlineText}

// Cause is why a run failed.
type Cause string

// The causes the engine writes in the record of a failed run.
const (
	// CauseTurnLimit: the agent's call stopped at its turn limit, after any resume.
	CauseTurnLimit Cause = "turn_limit"
	// CauseTimeout: the agent's call ran out of its own time (the agent's timeout).
	CauseTimeout Cause = "timeout"
	// CauseJobDeadline: the job's time ran out, during the run or before it started.
	CauseJobDeadline Cause = "job_deadline"
	// CauseChecks: a project check still failed after the last attempt.
	CauseChecks Cause = "checks"
	// CauseReport: the agent's report could not be used (a missing `COMMIT:`, `VERDICT:` or `TEST:`
	// line, an unusable report, or a run that changed nothing and asked nothing).
	CauseReport Cause = "report"
	// CauseCannotStart: the agent could not start (a missing CLI, login or tool).
	CauseCannotStart Cause = "cannot_start"
	// CauseOther: any other failure.
	CauseOther Cause = "other"
	// CauseMemory: the call or the check that made the run fail ended while the job had been short of
	// memory for a while, whatever stopped it but a stall.
	CauseMemory Cause = "memory"
	// CauseStalled: the agent's call was stopped, as its CLI had sent nothing for the silence limit.
	CauseStalled Cause = "stalled"
)

// Causes are the causes a failed run can have, in the order readers show them. A run refused at the
// ticket's budget is not a failed run (Run.Refused), so it has no cause.
var Causes = []Cause{CauseTurnLimit, CauseTimeout, CauseJobDeadline, CauseChecks, CauseReport, CauseCannotStart, CauseOther, CauseMemory, CauseStalled}

// KnownCause tells whether c is one of Causes.
func KnownCause(c Cause) bool {
	for _, k := range Causes {
		if c == k {
			return true
		}
	}
	return false
}

// budgetText is the failure text of a run refused at the ticket's budget, and jobDeadlineText that of
// a run refused because the job's time ran out before it started.
const (
	budgetText      = "Ticket budget reached"
	jobDeadlineText = "The job ran out of time"
	// neverReportedText is the sweep's notice of a lost run that is not run again (lostFailBody,
	// failClaim in dispatch): the one failed run today's engine reports with no record and no footer.
	neverReportedText = "This run never reported"
)

// refusedBudget reads the budget a refusal at the ticket's budget names: its first "its budget is
// $X.XX".
var refusedBudget = regexp.MustCompile(`its budget is \$(\d+(?:\.\d+)?)`)

// Failure reports whether a comment's text is that of a run that did not do its job. A record's
// outcome is failed exactly for these comments.
func Failure(body string) bool {
	for _, t := range failureTexts {
		if strings.Contains(body, t) {
			return true
		}
	}
	return false
}

// fallback reads a comment without a readable record: its last footer, and its failure text. A run
// without a footer has no key: the caller keys it by its comment. A run whose comment holds the
// deferral marker is deferred, not failed. A run whose comment holds "Ticket budget reached" and no
// deferral marker is refused, not failed, and has no cause: replies written before Run.Refused
// existed read the same way.
func fallback(body string) (Run, bool) {
	var run Run
	found := false
	if ms := footerLine.FindAllStringSubmatch(body, -1); len(ms) > 0 {
		m := ms[len(ms)-1]
		run.Key, run.Agent = "footer "+m[0], m[1]
		run.CostUSD, _ = strconv.ParseFloat(m[2], 64)
		found = true
	}
	if Failure(body) {
		found = true
		switch {
		case strings.Contains(body, budgetText):
			run.Refused = true
			if m := refusedBudget.FindStringSubmatch(body); m != nil {
				if b, err := strconv.ParseFloat(m[1], 64); err == nil {
					run.Budget = &b
				}
			}
		case strings.Contains(body, jobDeadlineText):
			run.Failed, run.Cause = true, CauseJobDeadline
		default:
			run.Failed = true
		}
	}
	if found && strings.Contains(body, DeferredMarker) {
		run.Failed, run.Refused, run.Deferred, run.Cause, run.Budget = false, false, true, "", nil
	}
	run.NeverReported = run.Failed && strings.Contains(body, neverReportedText)
	if found {
		run.Engine = Engine(body)
	}
	if run.Agent == "" {
		if m := runTagAgent.FindStringSubmatch(body); m != nil {
			run.Agent = m[1]
		}
	}
	return run, found
}
