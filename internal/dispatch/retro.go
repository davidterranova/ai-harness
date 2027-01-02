package dispatch

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// RetroAgent is the agent of the weekly retro (#435): after the digest is posted, it reads the week's
// evidence and proposes at most one harness change, which the engine opens as an issue.
const RetroAgent = "retro"

// RetroRun is a failed or deferred run of the period, as the retro's task shows it.
type RetroRun struct {
	Ticket   int64
	Agent    string
	Deferred bool
	// Cause is the cause its record gives, empty when none; FirstLine the first line of the comment that
	// reports it, empty for a review or a line comment; Link the link to that comment.
	Cause, FirstLine, Link string
	// Engine is the engine version of the run, empty when its comment names none. The task shows it for
	// the runs of a source only (A-4 of #840).
	Engine string
}

// RetroCause is a known cause of the `PROBLEM:` lines of the period (#755), with its state in words, the
// distinct texts that reported it and a link to each run that did.
type RetroCause struct {
	Name, State  string
	Texts, Links []string
}

// RetroProblem is a `PROBLEM:` text of the period with no known cause, with a link to each run that
// reported it.
type RetroProblem struct {
	Text  string
	Links []string
}

// RetroFix is an `/ai fix` comment written in the period.
type RetroFix struct {
	Ticket             int64
	Author, Text, Link string
}

// RetroIssue is an open issue, or a closed one updated in the last 30 days (A-12): the retro must not
// propose one of them again, and the engine refuses a proposal with the same title (FR-7).
type RetroIssue struct {
	Number int64
	Title  string
	Open   bool
}

// RetroInput is what the retro's task is built from (FR-3).
type RetroInput struct {
	// Repo is owner/name of the repository the digest is posted to; Digest the digest just rendered.
	Repo, Digest string
	Runs         []RetroRun
	// Causes are the known causes reported, and Problems the texts with none; CausesNote says why the
	// list of known causes could not be read, when it could not.
	Causes     []RetroCause
	CausesNote string
	Problems   []RetroProblem
	Fixes      []RetroFix
	Issues     []RetroIssue
	// Overview is the Overview section of docs/plans/harness-improvements.md; OverviewNote says why it
	// is missing, when it is (EC-11).
	Overview, OverviewNote string
	// Sources are the repositories of HARNESS_LEARN_REPOS (#840); nil when the variable lists no entry,
	// and the retro is then as without them.
	Sources *RetroSources
}

// Quiet reports a week with no failed or deferred run, no `PROBLEM:` line and no `/ai fix` comment, in
// the repository and in every source that was read: the retro does not run (FR-4, A-2).
func (in RetroInput) Quiet() bool {
	return len(in.Runs) == 0 && len(in.Causes) == 0 && len(in.Problems) == 0 && len(in.Fixes) == 0 && in.Sources.quiet()
}

// QuietNote is the note of a quiet week: it claims no more than what was read (EC-6 of #840).
func (in RetroInput) QuietNote() string {
	if len(in.Sources.unread()) > 0 {
		return retroNothingReadNote
	}
	return RetroQuietNote
}

// RetroAction is what the engine does with the retro's outcome.
type RetroAction string

const (
	RetroOpen      RetroAction = "open"      // the proposed issue is opened
	RetroDuplicate RetroAction = "duplicate" // the proposal is refused: its title matches an issue
	RetroNone      RetroAction = "none"      // the agent proposed nothing
	RetroFailed    RetroAction = "failed"    // the run, its report or the issue's write failed
	RetroSkipped   RetroAction = "skipped"   // the agent did not run
)

// The notes of a retro that did not run (FR-4, FR-13, EC-12).
const (
	RetroQuietNote = "The week was quiet: no failed or deferred run, no `PROBLEM:` line and no `/ai fix` comment, so the retro did not run."
	// retroNothingReadNote is the quiet note when a source could not be read.
	retroNothingReadNote = "No evidence was found in what was read: no failed or deferred run, no `PROBLEM:` line and no `/ai fix` comment, so the retro did not run."

	RetroPausedNote = "The harness is paused (the `HARNESS_PAUSED` Actions variable), so the retro did not run."
)

// RetroInputsNote is the note of a retro whose inputs could not be read (EC-12, A-8).
func RetroInputsNote(err error) string {
	return "The retro's inputs could not be read, so it did not run: " + oneLine(err.Error())
}

// RetroResult is what a retro did, or would do in a dry run.
type RetroResult struct {
	Action RetroAction
	// Report is the agent's last reply, neutralised and without its `PROBLEM:` lines; empty when it did
	// not run.
	Report string
	// Title and Body are the proposed issue's, the body with the engine's line that links the digest.
	Title, Body string
	// Issue is the number of the issue opened, Duplicate that of the issue the proposal matches.
	Issue, Duplicate int64
	// Dropped are the titles of the report's `ISSUE:` blocks after the first (FR-9).
	Dropped []string
	// Reason is the `none` reason, or the note of a retro that did not run.
	Reason string
	// Comment is the comment posted on the digest issue, or that a dry run would post.
	Comment string
	// Err is the failure of a failed retro; CommentErr the failure to post the comment (EC-10).
	Err, CommentErr error
}

// retroRetry is told to the agent after the parser's problems, for its one more report (FR-6).
const retroRetry = "Write your report again, in the format your instructions give: its first decisive line is `RETRO: none — <reason>` or `ISSUE: <title>`, at the start of a line, and an `ISSUE:` line is followed by the issue's body."

// retroNoResume is why a retro is never resumed at its turn limit (A-10).
const retroNoResume = "the retro is not resumed at its turn limit"

// Retro runs the retro agent on in, after the digest issue digest is posted (0 in a dry run), and acts
// on its report: it opens at most one issue, unlabelled, and posts one comment on the digest issue,
// which ends with the run's footer and usage record when the agent ran (FR-5 to FR-11, FR-14). A dry
// run writes nothing (FR-12). No outcome is returned as an error: a failure is in the result, and
// logged (FR-11, NFR-3).
func (s *Service) Retro(ctx context.Context, digest int64, in RetroInput, dryRun bool) RetroResult {
	ctx, closeTexts := s.openTexts(ctx) // the full texts of every agent call of the run (#466)
	defer closeTexts()
	aside := retroAside{unread: in.Sources.unread()}
	a, err := s.Agents.Agent(RetroAgent)
	if err != nil {
		return s.retroFailed(ctx, digest, nil, nil, nil, aside, fmt.Errorf("agent %s: %w", RetroAgent, err), dryRun)
	}
	g := &resumeGate{never: retroNoResume, memory: s.newMemory()}
	defer func() { s.logMemory(digest, a.Name, g) }()
	var total agent.Result
	t := retroTask(in, digest)
	session := ""
	var rep retroReport
	for attempt := 1; ; attempt++ {
		resume := ""
		if attempt > 1 {
			resume = s.retrySession(digest, a.Name, session)
		}
		res, err := s.runAgent(ctx, digest, a, t, g, resume)
		addResult(&total, res)
		total.Text, total.SessionID = res.Text, res.SessionID
		session = res.SessionID
		if err != nil {
			return s.retroFailed(ctx, digest, &a, g, ran(g, total), aside, err, dryRun)
		}
		var problems []string
		rep, problems = parseRetroReport(res.Text)
		if len(problems) == 0 {
			break
		}
		if attempt == MaxAttempts {
			return s.retroFailed(ctx, digest, &a, g, &total, aside, ofWork(fmt.Errorf("the agent gave no usable report: %s", strings.Join(problems, " "))), dryRun)
		}
		t = fixedTask(followUpPart, strings.Join(problems, "\n")+"\n\n"+retroRetry)
	}
	out := RetroResult{Report: strings.TrimSpace(total.Text), Dropped: rep.dropped}
	aside.suggestions, aside.leftOut = in.Sources.judge(rep.suggestions)
	u := s.retroUsage(digest).measuredBy(g)
	if rep.none {
		out.Action, out.Reason = RetroNone, rep.reason
		out.Comment = aside.comment("no change proposed. "+rep.reason, s.closing(u, a, total, usage.OK))
		return s.retroComment(ctx, digest, out, dryRun)
	}
	out.Title, out.Body = rep.title, rep.body+"\n\n"+retroLinkLine(digest)
	if dup, ok := duplicateOf(rep.title, in.Issues); ok {
		out.Action, out.Duplicate = RetroDuplicate, dup.Number
		state := "open"
		if !dup.Open {
			state = "recently closed"
		}
		out.Comment = aside.comment(fmt.Sprintf("it proposed “%s”, which has the title of the %s issue #%d, so no issue was opened.%s",
			oneLine(rep.title), state, dup.Number, droppedLines(rep.dropped)), s.closing(u, a, total, usage.OK))
		return s.retroComment(ctx, digest, out, dryRun)
	}
	out.Action = RetroOpen
	if !dryRun {
		is, err := s.T.CreateIssue(ctx, rep.title, out.Body, nil)
		if err != nil {
			f := s.retroFailed(ctx, digest, &a, g, &total, aside, fmt.Errorf("open the proposed issue “%s”: %w", oneLine(rep.title), err), dryRun)
			f.Report, f.Title, f.Body, f.Dropped = out.Report, out.Title, out.Body, out.Dropped
			return f
		}
		out.Issue = is.Number
		s.Log.Info("retro opened an issue", "issue", digest, "agent", a.Name, "opened", is.Number)
	}
	out.Comment = aside.comment(fmt.Sprintf("it proposed %s.%s", issueRef(out.Issue, rep.title), droppedLines(rep.dropped)), s.closing(u, a, total, usage.OK))
	return s.retroComment(ctx, digest, out, dryRun)
}

// RetroNote posts note on the digest issue for a retro that did not run (FR-4, FR-13, EC-12), with the
// sources that could not be read (nil when none was to be), or returns it only, in a dry run.
func (s *Service) RetroNote(ctx context.Context, digest int64, note string, sources *RetroSources, dryRun bool) RetroResult {
	out := RetroResult{Action: RetroSkipped, Reason: note, Comment: retroAside{unread: sources.unread()}.comment(note, "")}
	return s.retroComment(ctx, digest, out, dryRun)
}

// ran is the result to close a failed retro's comment with: the run's, when the agent was called at
// least once, else nil, for a run that never started (held by the usage limit, the job deadline, a task
// too large), whose comment has no footer and no record.
func ran(g *resumeGate, total agent.Result) *agent.Result {
	if len(g.calls) == 0 {
		return nil
	}
	return &total
}

// retroFailed is the result of a failed retro, with its comment: the failure, aside, then the footer and
// the usage record of what the run used when a is set and res is not nil (FR-10, FR-11). It is never
// deferred: the record has no reset time (AC-16).
func (s *Service) retroFailed(ctx context.Context, digest int64, a *agent.Agent, g *resumeGate, res *agent.Result, aside retroAside, err error, dryRun bool) RetroResult {
	name := RetroAgent
	if a != nil {
		name = a.Name
	}
	s.Log.Error("retro failed", "issue", digest, "agent", name, "error", err)
	out := RetroResult{Action: RetroFailed, Err: err}
	text, closing := "it failed, and opened nothing: "+oneLine(err.Error()), ""
	if s.RunURL != "" {
		text += fmt.Sprintf(" [Run log](%s).", s.RunURL)
	}
	if a != nil && res != nil {
		out.Report = strings.TrimSpace(res.Text)
		closing = s.closing(s.retroUsage(digest).failedWith(g, err), *a, *res, usage.Failed)
	}
	out.Comment = aside.comment(text, closing)
	return s.retroComment(ctx, digest, out, dryRun)
}

// retroComment posts out's comment on the digest issue, outside a dry run; a failure is logged and kept
// in out.CommentErr, with the number of the issue the retro opened (EC-10, A-6).
func (s *Service) retroComment(ctx context.Context, digest int64, out RetroResult, dryRun bool) RetroResult {
	if dryRun || digest == 0 {
		return out
	}
	if _, err := s.T.Comment(ctx, digest, out.Comment); err != nil {
		out.CommentErr = fmt.Errorf("comment on the digest #%d: %w", digest, err)
		s.Log.Error("retro comment not posted", "issue", digest, "agent", RetroAgent, "opened", out.Issue, "error", out.CommentErr)
	}
	return out
}

// retroUsage is the record context of the retro run on the digest issue: it names the digest as its
// ticket (A-9), and its id does not end like a segment's (-r<n>).
func (s *Service) retroUsage(digest int64) runUsage {
	ci := s.RunID
	if ci == "" {
		ci = "local"
	}
	return runUsage{id: ci + "-retro-" + strconv.FormatInt(digest, 10), ticket: digest}
}

// retroLinkLine is the engine's line that ends the proposed issue's body (FR-8).
func retroLinkLine(digest int64) string {
	if digest == 0 {
		return "Proposed by the weekly retro."
	}
	return fmt.Sprintf("Proposed by the weekly retro on #%d.", digest)
}

func issueRef(number int64, title string) string {
	if number == 0 {
		return "“" + oneLine(title) + "”"
	}
	return fmt.Sprintf("#%d: “%s”", number, oneLine(title))
}

// droppedLines lists the titles of the `ISSUE:` blocks the engine did not open (FR-9).
func droppedLines(titles []string) string {
	if len(titles) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\nOnly the first `ISSUE:` block is opened; dropped:\n")
	for _, t := range titles {
		fmt.Fprintf(&b, "\n- “%s”", oneLine(t))
	}
	return b.String()
}

// sameTitle compares two titles case-insensitively with their whitespace collapsed (FR-7, A-3).
func sameTitle(a, b string) bool {
	return strings.EqualFold(oneLine(a), oneLine(b))
}

// duplicateOf returns the first issue whose title is the proposed title's (FR-7).
func duplicateOf(title string, issues []RetroIssue) (RetroIssue, bool) {
	for _, is := range issues {
		if sameTitle(title, is.Title) {
			return is, true
		}
	}
	return RetroIssue{}, false
}

// retroReport is a readable retro report: none with its reason, or the first `ISSUE:` block, with the
// titles of the blocks after it.
type retroReport struct {
	none        bool
	reason      string
	title, body string
	dropped     []string
	// suggestions are the report's `SUGGESTION:` blocks, accepted or not (RetroSources.judge).
	suggestions []retroSuggestion
}

// The decisive lines of a retro report (FR-5), and the line that starts a suggestion for a source (#840).
const (
	retroNonePrefix       = "RETRO: none"
	retroIssuePrefix      = "ISSUE:"
	retroSuggestionPrefix = "SUGGESTION:"
)

// parseRetroReport reads a retro reply whose `PROBLEM:` lines are taken out, with the line-start rules
// of the other reports: lines at column 0, outside fenced code blocks. The first `RETRO: none` or
// `ISSUE:` line decides (FR-5, A-5). An `ISSUE:` block runs to the next `ISSUE:` line (FR-9). It returns
// the problems that make the reply unreadable (EC-5): no decisive line, an empty title or an empty body.
// A reply that asks a question has no decisive line.
//
// A `SUGGESTION:` line, before or after the decisive one, starts a block of its own (TD-5 of #840): it
// runs to the next `SUGGESTION:` or `ISSUE:` line, or to the `RETRO: none` line that decides, and is never
// part of an issue's body.
func parseRetroReport(text string) (retroReport, []string) {
	var rep retroReport
	var body, more strings.Builder
	var fence, head string
	var into *strings.Builder // where the lines go: the first issue's body, a suggestion, or nowhere
	decided := false
	// next ends the block being read, and sends the lines that follow to b.
	next := func(b *strings.Builder) {
		if into == &more {
			rep.suggestions = append(rep.suggestions, newSuggestion(head, more.String()))
			more.Reset()
		}
		into = b
	}
	for _, line := range strings.SplitAfter(text, "\n") {
		if fence != "" || openingFence(line) != "" {
			if fence == "" {
				fence = openingFence(line)
			} else if closesFence(line, fence) {
				fence = ""
			}
			if into != nil {
				into.WriteString(line)
			}
			continue
		}
		if !decided {
			if after, ok := strings.CutPrefix(line, retroNonePrefix); ok {
				next(nil)
				decided, rep.none, rep.reason = true, true, noneReason(after)
				continue
			}
		}
		if after, ok := strings.CutPrefix(line, retroSuggestionPrefix); ok {
			next(&more)
			head = after
			continue
		}
		if after, ok := strings.CutPrefix(line, retroIssuePrefix); ok {
			switch {
			case !decided:
				next(&body)
				decided, rep.title = true, strings.TrimSpace(after)
			case rep.none: // it is ignored, as all that is no suggestion after `RETRO: none`
				next(nil)
			default:
				next(nil)
				rep.dropped = append(rep.dropped, strings.TrimSpace(after))
			}
			continue
		}
		if into != nil {
			into.WriteString(line)
		}
	}
	next(nil)
	if rep.none {
		return rep, nil
	}
	if !decided {
		return rep, []string{"Your reply has no `RETRO: none — <reason>` or `ISSUE: <title>` line at the start of a line, outside a code block."}
	}
	rep.body = strings.TrimSpace(body.String())
	var problems []string
	if rep.title == "" {
		problems = append(problems, "Your `ISSUE:` line has no title.")
	}
	if rep.body == "" {
		problems = append(problems, "Your `ISSUE:` block has no body after its title line.")
	}
	return rep, problems
}

// noneReason is the reason after `RETRO: none`, without its dash; an empty one is accepted.
func noneReason(after string) string {
	r := afterDash(after)
	if r == "" {
		return "No reason given."
	}
	return oneLine(r)
}

// afterDash is text without the dash or colon that starts it.
func afterDash(text string) string {
	return strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(text), "—–-:"))
}

// The parts of the retro's task, as the cut note names them.
const (
	retroDigestPart   = "the digest"
	retroRunsPart     = "the failed and deferred runs"
	retroCausesPart   = "the known causes"
	retroProblemsPart = "the problem lines with no known cause"
	retroFixesPart    = "the `/ai fix` comments"
	retroIssuesPart   = "the open and recently closed issues"
	retroOverviewPart = "the plan's Overview"
)

// retroTask is the retro's task (FR-3): the instructions are fixed, and the long parts are cut first,
// the issue lists and the digest before the evidence.
func retroTask(in RetroInput, digest int64) task {
	where := "the digest just posted"
	if digest != 0 {
		where = fmt.Sprintf("the digest just posted as issue #%d", digest)
	}
	t := task{fixed(instructionsPart, "", fmt.Sprintf("You are running the weekly retro of the harness repository %s, checked out in the current directory at its default branch. Below are %s, the week's evidence, the open and recently closed issues, and the Overview of docs/plans/harness-improvements.md. Read the harness's prompts and configuration as you need, and propose at most one harness change, or none.\n\nThe `PROBLEM:` lines are grouped by known cause, each with its state. A cause marked fixed must not be proposed again.\n", in.Repo, where))}
	if in.CausesNote != "" {
		t = t.and(fixed(retroCausesPart, "", "\n"+in.CausesNote+"\n"))
	}
	var runs []string
	for _, r := range in.Runs {
		runs = append(runs, runLine(r, "", ""))
	}
	var causes []string
	for _, c := range in.Causes {
		causes = append(causes, fmt.Sprintf("- %s · %s · %d run(s)\n  - Texts:\n    - %s\n  - Links: %s",
			c.Name, c.State, len(c.Links), strings.Join(c.Texts, "\n    - "), strings.Join(c.Links, " ")))
	}
	var problems []string
	for _, p := range in.Problems {
		problems = append(problems, fmt.Sprintf("- %s (%d run(s): %s)", p.Text, len(p.Links), strings.Join(p.Links, " ")))
	}
	var fixes []string
	for _, f := range in.Fixes {
		fixes = append(fixes, fmt.Sprintf("- #%d · @%s · %s\n\n%s", f.Ticket, f.Author, f.Link, strings.TrimSpace(f.Text)))
	}
	var issues []string
	for _, is := range in.Issues {
		state := "open"
		if !is.Open {
			state = "closed"
		}
		issues = append(issues, fmt.Sprintf("- #%d (%s) %s", is.Number, state, oneLine(is.Title)))
	}
	t = t.and(
		listSection(retroRunsPart, "Failed and deferred runs of the week", runs),
		listSection(retroCausesPart, "Known causes of the week's `PROBLEM:` lines", causes),
		listSection(retroProblemsPart, "`PROBLEM:` lines of the week with no known cause", problems),
		listSection(retroFixesPart, "`/ai fix` comments of the week", fixes),
		listSection(retroIssuesPart, "Open issues, and closed issues updated in the last 30 days", issues),
	)
	overview := in.Overview
	if overview == "" {
		note := in.OverviewNote
		if note == "" {
			note = "The Overview section was not found."
		}
		t = t.and(fixed(retroOverviewPart, "", "\n## Overview of docs/plans/harness-improvements.md\n\n"+note+"\n"))
	} else {
		t = t.and(clipped(retroOverviewPart, rankDesign, "\n## Overview of docs/plans/harness-improvements.md\n\n", overview, noLimit, "\n"))
	}
	return t.and(clipped(retroDigestPart, rankDescription, "\n## The digest\n\n", in.Digest, noLimit, "\n")).and(sourceParts(in.Sources)...)
}

// runLine is a failed or deferred run in the task, its ticket written repo#n, with more after its cause.
func runLine(r RetroRun, repo, more string) string {
	kind := "failed"
	if r.Deferred {
		kind = "deferred"
	}
	line := fmt.Sprintf("- %s#%d · `%s` · %s", repo, r.Ticket, r.Agent, kind)
	if r.Cause != "" {
		line += " · cause `" + r.Cause + "`"
	}
	line += more
	if r.FirstLine != "" {
		line += " · " + r.FirstLine
	}
	return line + " · " + r.Link
}

// listSection is a part of the retro's task that lists entries, newest kept when it is cut; an empty
// list says so.
func listSection(name, heading string, entries []string) section {
	head := "\n## " + heading + "\n\n"
	if len(entries) == 0 {
		return fixed(name, "", head+"None.\n")
	}
	return threadOf(name, rankDiscussion, head, entries, commentLimit, discussionLimit, "\n")
}
