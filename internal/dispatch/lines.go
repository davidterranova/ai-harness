package dispatch

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// A command in a line comment of a pull request's diff. Only `/ai ask` works there: the state logic
// of the other commands reads the conversation. The answer is a reply in the line's thread, or, on
// a platform whose threads take no reply from the harness, a comment in the conversation that
// quotes the file and line.

var lineReplyMarker = regexp.MustCompile(`<!-- ai-harness:reply-to=line:(\d+) -->`)

// LineMarker tags a harness comment as the reply to a command in a line comment. It differs from
// Marker's, because a line comment's id may equal a conversation comment's (GitHub numbers them
// apart).
func LineMarker(lineCommentID int64) string {
	return "<!-- ai-harness:reply-to=line:" + strconv.FormatInt(lineCommentID, 10) + " -->"
}

// stripMarkers removes the reply markers, of conversation and of line commands, from a comment.
func stripMarkers(s string) string {
	return strings.TrimSpace(lineReplyMarker.ReplaceAllString(replyMarker.ReplaceAllString(stripRefused(s), ""), ""))
}

const (
	linesOnlyAskReply = "Only `/ai ask <question>` works in a line comment. Write `/ai %s` in the pull request's conversation instead."
	linesClosedReply  = "Line questions are answered on open pull requests only, and this one is not open. Ask in the conversation of the ticket instead."
)

// PendingLines returns the commands in line comments that have no reply yet, oldest first. A reply
// is a comment of the bot that carries the command's line marker: in the thread, or, where the bot
// cannot reply there, in the conversation.
func PendingLines(lines []forge.LineComment, conversation []forge.Comment, bot string) []Command {
	answered := map[int64]bool{}
	mark := func(body string) {
		for _, m := range lineReplyMarker.FindAllStringSubmatch(body, -1) {
			id, _ := strconv.ParseInt(m[1], 10, 64)
			answered[id] = true
		}
	}
	for _, c := range conversation {
		if c.Author == bot {
			mark(c.Body)
		}
	}
	for _, l := range lines {
		if l.Author == bot {
			mark(l.Body)
		}
	}
	var out []Command
	for _, l := range lines {
		if l.Author == bot || answered[l.ID] {
			continue
		}
		if verb, args, ok := ParseCommand(l.Body); ok {
			l := l
			out = append(out, Command{CommentID: l.ID, Author: l.Author, Verb: verb, Args: args, Line: &l})
		}
	}
	return out
}

// pendingLines reads the line comments of a pull request. Anything else has none.
func (s *Service) pendingLines(ctx context.Context, number int64, conversation []forge.Comment) ([]Command, error) {
	is, err := s.T.GetIssue(ctx, number)
	if errors.Is(err, forge.ErrNotFound) || err == nil && !is.IsPull {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get issue #%d: %w", number, err)
	}
	lines, err := s.T.ListLineComments(ctx, number)
	if err != nil {
		return nil, fmt.Errorf("list line comments of #%d: %w", number, err)
	}
	return PendingLines(lines, conversation, s.Bot), nil
}

// handleLine answers one command written in a line comment.
func (s *Service) handleLine(ctx context.Context, number int64, cmd Command) error {
	l := *cmd.Line
	s.Log.Info("handling a line command", "issue", number, "comment", l.ID, "file", l.Path, "line", l.Line, "verb", cmd.Verb)
	if s.Paused {
		return s.refuseLine(ctx, number, cmd, pausedReply)
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", number, err)
	}
	pr, open, err := s.openPull(ctx, is)
	if err != nil {
		return err
	}
	if !open {
		return s.refuseLine(ctx, number, cmd, linesClosedReply)
	}
	if cmd.Verb != "ask" {
		return s.refuseLine(ctx, number, cmd, fmt.Sprintf(linesOnlyAskReply, cmd.Verb))
	}
	if rounds, ok := roundsFlagIn(cmd.Args); ok {
		// Only /ai retry takes it, whatever its value (FR-8).
		s.Log.Info("review rounds refused", "issue", number, "rounds", rounds, "author", cmd.Author, "reason", errRoundsRetryOnly.Error())
		return s.refuseLine(ctx, number, cmd, fmt.Sprintf("%s, so nothing was done. %s", errRoundsRetryOnly, flagsHelp(s.Agents.Claude.Models)))
	}
	if startFlagIn(cmd.Args) {
		s.Log.Info("start flag refused", "issue", number, "verb", cmd.Verb, "author", cmd.Author)
		return s.refuseLine(ctx, number, cmd, fmt.Sprintf("%s, so nothing was done. %s", errStartApproveOnly, flagsHelp(s.Agents.Claude.Models)))
	}
	if autonomyFlagIn(cmd.Args) {
		s.Log.Info("involvement level refused", "issue", number, "verb", cmd.Verb, "author", cmd.Author)
		return s.refuseLine(ctx, number, cmd, fmt.Sprintf("%s, so nothing was done. %s", errAutonomyVerbs, flagsHelp(s.Agents.Claude.Models)))
	}
	o, rest, err := s.parseOverride(cmd.Args)
	switch {
	case err != nil:
	case o.Budget > 0:
		err = errAskBudget
	}
	if err != nil {
		return s.refuseLine(ctx, number, cmd, fmt.Sprintf("%s, so nothing was done. %s", err, flagsHelp(s.Agents.Claude.Models)))
	}
	cmd.Args, cmd.Override = rest, o
	if cmd.Args == "" {
		return s.refuseLine(ctx, number, cmd, "Ask a question after the command, for example `/ai ask why is this line needed?`")
	}
	return s.askLine(ctx, number, cmd, pr)
}

// lineReply is a reply the harness posted for a line command, and where.
type lineReply struct {
	ID     int64
	thread bool
}

// lineBody is the body of a reply to a line command. In the conversation it says which line it is
// about and links the comment, since nothing else ties it to the line.
func lineBody(cmd Command, body string, thread bool) string {
	out := replyBody(cmd, body)
	if thread {
		return out
	}
	where := "💬 On " + lineLocation(*cmd.Line)
	if cmd.Line.URL != "" {
		where += " ([line comment](" + cmd.Line.URL + "))"
	}
	return where + "\n\n" + out
}

// lineLocation names the file, and the line or range, of a line comment.
func lineLocation(l forge.LineComment) string {
	switch {
	case l.Line == 0:
		return fmt.Sprintf("`%s`", l.Path)
	case l.StartLine != 0:
		return fmt.Sprintf("`%s` lines %d to %d", l.Path, l.StartLine, l.Line)
	}
	return fmt.Sprintf("`%s` line %d", l.Path, l.Line)
}

// postLine posts a reply to a line command: in the thread when the platform takes one, otherwise in
// the conversation.
func (s *Service) postLine(ctx context.Context, number int64, cmd Command, body string) (lineReply, error) {
	thread := s.T.CanReplyInThread()
	way := "conversation"
	if thread {
		way = "thread"
	}
	var id int64
	if thread {
		c, err := s.T.ReplyInThread(ctx, number, cmd.Line.ThreadID, lineBody(cmd, body, true))
		if err != nil {
			return lineReply{}, fmt.Errorf("reply in the thread of line comment %d: %w", cmd.CommentID, err)
		}
		id = c.ID
	} else {
		c, err := s.T.Comment(ctx, number, lineBody(cmd, body, false))
		if err != nil {
			return lineReply{}, fmt.Errorf("answer line comment %d in the conversation: %w", cmd.CommentID, err)
		}
		id = c.ID
	}
	s.Log.Info("posted the reply to a line command", "issue", number, "comment", cmd.CommentID, "file", cmd.Line.Path, "line", cmd.Line.Line, "way", way)
	return lineReply{ID: id, thread: thread}, nil
}

func (s *Service) editLine(ctx context.Context, r lineReply, cmd Command, body string) error {
	if r.thread {
		return s.T.EditLineComment(ctx, r.ID, lineBody(cmd, body, true))
	}
	return s.T.EditComment(ctx, r.ID, lineBody(cmd, body, false))
}

func (s *Service) deleteLine(ctx context.Context, r lineReply) error {
	if r.thread {
		return s.T.DeleteLineComment(ctx, r.ID)
	}
	return s.T.DeleteComment(ctx, r.ID)
}

// finishLine replaces the placeholder with the final text. When that fails the placeholder would
// keep the command from being answered again, so it is deleted and the command stays pending for
// the next run.
func (s *Service) finishLine(ctx context.Context, number int64, r lineReply, cmd Command, body string) error {
	err := s.editLine(ctx, r, cmd, body)
	if err == nil {
		return nil
	}
	if derr := s.deleteLine(ctx, r); derr != nil {
		s.Log.Error("cannot delete the placeholder of a line command", "issue", number, "comment", cmd.CommentID, "error", derr)
	}
	return fmt.Errorf("edit the reply to line comment %d: %w", cmd.CommentID, err)
}

// claimLine is claim for a line command: it posts the placeholder, and keeps going only if no older
// reply to the command exists in the place the replies go.
func (s *Service) claimLine(ctx context.Context, number int64, cmd Command, a agent.Agent) (lineReply, bool, error) {
	mine, err := s.postLine(ctx, number, cmd, fmt.Sprintf("⏳ The `%s` agent is on it. This comment will be replaced by the answer. [Run log](%s)\n\n%s", a.Name, s.RunURL, s.claimDetails(a, commandAfterCancel(cmd.Verb))))
	if err != nil {
		return lineReply{}, false, err
	}
	var older bool
	if mine.thread {
		older, err = s.olderLineReply(ctx, number, cmd, mine.ID)
	} else {
		older, err = s.olderReply(ctx, number, cmd, mine.ID)
	}
	if err != nil {
		return lineReply{}, false, err
	}
	if older {
		s.Log.Info("another run claimed the line command first", "issue", number, "comment", cmd.CommentID)
		return mine, false, s.deleteLine(ctx, mine)
	}
	return mine, true, nil
}

// olderLineReply reports whether the line comments hold a reply of the bot to the command that is
// older than the one with the given id.
func (s *Service) olderLineReply(ctx context.Context, number int64, cmd Command, id int64) (bool, error) {
	lines, err := s.T.ListLineComments(ctx, number)
	if err != nil {
		return false, fmt.Errorf("list line comments of #%d: %w", number, err)
	}
	marker := cmd.marker()
	for _, l := range lines {
		if l.Author == s.Bot && l.ID < id && strings.Contains(l.Body, marker) {
			return true, nil
		}
	}
	return false, nil
}

// askLine answers an `/ai ask` in a line comment with the assistant.
func (s *Service) askLine(ctx context.Context, number int64, cmd Command, pr forge.PullRequest) error {
	a, err := s.Agents.Agent("assistant")
	if err != nil {
		return err
	}
	a = cmd.Override.apply(a)
	entries, err := s.threadEntries(ctx, number, cmd)
	if err != nil {
		return err
	}
	claim, won, err := s.claimLine(ctx, number, cmd, a)
	if err != nil || !won {
		return err
	}
	if s.jobOver() {
		s.logJobStop("command not started: the job's time ran out", number, a.Name)
		return s.finishLine(ctx, number, claim, cmd, refusal(s.jobRefuseMessage(a.Name)))
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", number, err)
	}
	keep := ""
	for _, l := range []string{labelFailed, labelNeedsInput} {
		if nextactions.BeforeQueue(is).HasLabel(l) {
			keep = l
			break
		}
	}
	// Beside the run of another job, the answer changes no label (FR-8 of #743).
	mine := s.setAgentLabel(ctx, number, labelWorking)
	if mine {
		s.hold(is, nil, 0, false)
	}
	g := s.commandGate(func(ctx context.Context) int64 { return s.askUsage(ctx, is, pr, claim.ID, claim.thread).ticket })
	ctx = WithBase(ctx, pr.Base)
	res, runErr := s.runAgent(ctx, number, a, AskLineTask(s.Repo, s.pullContext(ctx, pr), cmd, entries), g, "")
	s.logMemory(number, a.Name, g)
	s.discardPull(ctx, number)
	if runErr != nil {
		body := ""
		if lim, ok := agent.UsageLimit(runErr); ok {
			// A line's question is not deferred: the person posts it again after the reset (FR-22).
			s.Log.Warn("line command stopped by the usage limit", "issue", number, "agent", a.Name, "until", lim.ResetAt.UTC().Format(time.RFC3339), "gated", lim.Gated)
			body = limitReply(a.Name, cmd.Verb, lim, false)
			if limitSpent(lim, res) {
				body += "\n\n" + s.closing(s.askUsage(ctx, is, pr, claim.ID, claim.thread).failedWith(g, runErr), a, res, usage.Failed)
			}
		} else {
			s.Log.Error("agent run failed", "issue", number, "agent", a.Name, "error", runErr)
			if keep == "" {
				keep = labelFailed
			}
			body = fmt.Sprintf("**ai-harness**: the `%s` agent could not answer: %s\n\n%s\n\n%s",
				a.Name, oneLine(runErr.Error()), askRetryLine(runErr, s.RunURL), s.closing(s.askUsage(ctx, is, pr, claim.ID, claim.thread).failedWith(g, runErr), a, res, usage.Failed))
		}
		if mine {
			s.setAgentLabel(ctx, number, keep)
		}
		if err := s.finishLine(ctx, number, claim, cmd, body); err != nil {
			return err
		}
		s.afterReport(ctx, number, body)
		return nil
	}
	if mine {
		s.setAgentLabel(ctx, number, keep)
	}
	body := fmt.Sprintf("%s\n\n%s", strings.TrimSpace(res.Text), s.closing(s.askUsage(ctx, is, pr, claim.ID, claim.thread).measuredBy(g), a, res, usage.OK))
	if err := s.finishLine(ctx, number, claim, cmd, body); err != nil {
		return err
	}
	s.afterReport(ctx, number, body)
	s.Log.Info("answered a line command", "issue", number, "comment", cmd.CommentID, "file", cmd.Line.Path, "line", cmd.Line.Line, "agent", a.Name)
	return nil
}

// threadEntries is the thread of the command's line, before the command: each comment, and the
// bot's answer to it when that is in the conversation (where it goes if threads take no reply).
func (s *Service) threadEntries(ctx context.Context, number int64, cmd Command) ([]string, error) {
	lines, err := s.T.ListLineComments(ctx, number)
	if err != nil {
		return nil, fmt.Errorf("list line comments of #%d: %w", number, err)
	}
	conversation, err := s.T.ListComments(ctx, number)
	if err != nil {
		return nil, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	answers := map[int64]string{}
	for _, c := range conversation {
		if c.Author != s.Bot {
			continue
		}
		for _, m := range lineReplyMarker.FindAllStringSubmatch(c.Body, -1) {
			id, _ := strconv.ParseInt(m[1], 10, 64)
			answers[id] = stripMarkers(nextactions.Strip(c.Body))
		}
	}
	var entries []string
	for _, l := range lines {
		if l.ThreadID != cmd.Line.ThreadID || l.ID >= cmd.Line.ID {
			continue
		}
		entries = append(entries, fmt.Sprintf("**%s**: %s", l.Author, stripMarkers(nextactions.Strip(l.Body))))
		if a, ok := answers[l.ID]; ok {
			entries = append(entries, fmt.Sprintf("**%s**: %s", s.Bot, a))
		}
	}
	return entries, nil
}

// AskLineTask is the prompt the assistant receives for a question in a line comment: the change
// and its ticket as for a question in the conversation, then the file, line and diff hunk of the
// comment and the earlier comments of its thread, then the question. Over the task limit, the thread
// is cut first, with the discussions, then the pull request's description, then the linked ticket's
// body (A-1); the question and the diff hunk are never cut (TD-4).
func AskLineTask(repo string, pa pullAsk, cmd Command, thread []string) task {
	t := task{fixed(instructionsPart, "", fmt.Sprintf("You are answering a question asked in a line comment on the diff of pull request #%d of the repository %s.\n\n", pa.PR.Number, repo))}
	return append(t.and(pullSections(pa)...),
		fixed(commentedLinePart, "", commentedLine(*cmd.Line)),
		threadOf(lineThreadPart, rankDiscussion, "\n## Earlier comments of this thread\n\n", thread, commentLimit, discussionLimit, "\n"),
		questionSection(cmd))
}

// commentedLine is the part of a line question that says where the comment is, with its diff hunk:
// a fixed section (TD-4), at most commentLimit of hunk.
func commentedLine(l forge.LineComment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n## The commented line\n\nThe comment is on %s", lineLocation(l))
	if l.Line == 0 {
		b.WriteString(" (the whole file, no line)")
	}
	b.WriteString(".\n")
	if l.Outdated {
		b.WriteString("\nThe diff has changed since the comment was made, so the line may have changed on the branch since: check the file in the checkout, and say so when the code no longer matches the hunk.\n")
	}
	if l.DiffHunk != "" {
		hunk := clip(l.DiffHunk, commentLimit)
		fence := codeFence(hunk)
		fmt.Fprintf(&b, "\nThe diff hunk recorded with the comment:\n\n%sdiff\n%s\n%s\n", fence, hunk, fence)
	}
	return b.String()
}
