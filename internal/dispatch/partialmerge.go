package dispatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// When a time limit stops a `/ai resolve-conflicts` (the agent's timeout, a stall, the job deadline, a
// call refused for lack of time), the engine keeps its partial merge (#814): one merge commit of the base
// into the pull request's head, pushed untested to a branch of its own, never to the pull request's. The
// report ends with a hidden record of it and of the stop. The next run of the command on the pull request
// continues from the kept work when its fresh merge conflicts and git's history still allows it
// (gitops.Repo.ContinueMerge), and its agent is told what stopped the earlier run. Nothing is written once
// the work is used: a head that contains the recorded base commit has settled the record (TD-9 of #808).

// partialVersion is the version of the record this engine writes, and the only one it reads.
const partialVersion = 1

var (
	// anyPartialMerge finds the record, which only the engine writes (neutralise).
	anyPartialMerge = regexp.MustCompile(`(?i)ai-harness:partial-merge`)
	// partialRe is the record, on a line of its own.
	partialRe = regexp.MustCompile(`(?m)^<!-- ai-harness:partial-merge (\{.*\}) -->$`)
	// resolveMarkerRe finds what ends the text of a report of the command (Command.marker): the engine puts
	// nothing an agent or a person wrote after it.
	resolveMarkerRe = regexp.MustCompile(`<!-- ai-harness:(?:reply-to=\d+|auto-resolve pull=\d+ base=\S+ tip=\S+|deferred-resume deferral=\d+) -->`)
)

// partialRecord is what a stopped run leaves for the next one (TD-8 of #808).
type partialRecord struct {
	V    int   `json:"v"`
	Pull int64 `json:"pull"`
	// Head and Base are the commits the kept work merged, or the run's own when none was kept.
	Head string `json:"head"`
	Base string `json:"base"`
	// Cause and Stop say what stopped the run: the usage cause, and the engine's sentence.
	Cause string `json:"cause"`
	Stop  string `json:"stop"`
	// Tool is the last tool call of the run's agent, "" when it is not known.
	Tool      string `json:"tool"`
	ToolEnded bool   `json:"tool_ended"`
	// Branch and SHA hold the kept work; both are empty when nothing was kept.
	Branch string `json:"branch"`
	SHA    string `json:"sha"`
	// Unresolved are the files whose conflict is still open.
	Unresolved []string `json:"unresolved"`
}

// line is the record as a report holds it. The JSON encoding escapes < and >, so nothing in it closes the
// comment.
func (p partialRecord) line() (string, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("encode the record of a partial merge: %w", err)
	}
	return "<!-- ai-harness:partial-merge " + string(b) + " -->", nil
}

// kept is the kept work of the record, for git.
func (p partialRecord) kept() gitops.KeptMerge {
	return gitops.KeptMerge{Branch: p.Branch, SHA: p.SHA, Head: p.Head, Base: p.Base, Unresolved: p.Unresolved}
}

// lastTool is the sentence on the last tool call, with a space before it; "" when it is not known.
func (p partialRecord) lastTool() string {
	if p.Tool == "" {
		return ""
	}
	said := (&agent.ToolCall{Summary: p.Tool, Ended: p.ToolEnded}).Describe()
	return " " + strings.ToUpper(said[:1]) + said[1:] + "."
}

// open is the sentence on the files still unresolved.
func (p partialRecord) open() string {
	if len(p.Unresolved) == 0 {
		return "No conflict is left unresolved in it."
	}
	return "Still unresolved: " + quoteAll(p.Unresolved) + "."
}

// valid tells whether the record is one this engine can act on, for pull request pr.
func (p partialRecord) valid(pr forge.PullRequest) bool {
	return p.V == partialVersion && p.Pull == pr.Number && gitops.IsCommitHash(p.Head) && gitops.IsCommitHash(p.Base) &&
		(p.Branch == "" && p.SHA == "" || strings.HasPrefix(p.Branch, keptBranch(pr.Head, "")) && gitops.IsCommitHash(p.SHA))
}

// latestPartial is the newest record of pull request pr among the comments; nil when there is none. Only a
// comment of the harness account counts, and only a record after the comment's last reply marker.
func (s *Service) latestPartial(comments []forge.Comment, pr forge.PullRequest) *partialRecord {
	var (
		newest *partialRecord
		id     int64
	)
	for _, c := range comments {
		if !s.isBot(c.Author) || c.ID < id {
			continue
		}
		body := strings.ReplaceAll(c.Body, "\r\n", "\n")
		marks := resolveMarkerRe.FindAllStringIndex(body, -1)
		if len(marks) == 0 {
			continue
		}
		m := partialRe.FindStringSubmatch(body[marks[len(marks)-1][1]:])
		if m == nil {
			continue
		}
		var p partialRecord
		if err := json.Unmarshal([]byte(m[1]), &p); err != nil {
			s.Log.Warn("ignoring a record of a partial merge that cannot be read", "pull", pr.Number, "comment", c.ID, "error", err)
			continue
		}
		if p.valid(pr) {
			newest, id = &p, c.ID
		}
	}
	return newest
}

// readEarlier reads what an earlier stopped run of the pull request left, once its branch is checked out.
func (rr *resolveRun) readEarlier(ctx context.Context) error {
	r, s := rr.run, rr.run.s
	rr.earlier, rr.settled = s.latestPartial(r.comments, rr.pr), false
	if rr.earlier == nil {
		return nil
	}
	a, err := s.States.Work.Ancestry(ctx, rr.pr.Head, rr.pr.Base, rr.earlier.Base)
	if err != nil {
		return fmt.Errorf("compare %s with the base commit of the kept merge: %w", rr.pr.Head, err)
	}
	rr.settled = a == gitops.Ancestor
	return nil
}

// continueKept goes on from the kept work of the earlier run, when there is any and it can be used. It
// returns the files the agent must resolve.
func (rr *resolveRun) continueKept(ctx context.Context) (open []string, err error) {
	r, s, work := rr.run, rr.run.s, rr.run.s.States.Work
	open = rr.conflicts
	if p := rr.earlier; p != nil && p.Branch != "" {
		m, why, err := work.ContinueMerge(ctx, rr.pr.Base, p.kept(), rr.merging)
		if err != nil {
			return nil, fmt.Errorf("continue from the partial merge kept on %s: %w", p.Branch, err)
		}
		if why != "" {
			rr.unused = why
			s.Log.Info("partial merge not continued", rr.logAttrs("kept", p.Branch, "reason", why)...)
		} else {
			rr.continued, rr.merging, rr.conflicts = true, m, m.Conflicts
		}
	}
	r.work = &runWork{branch: rr.pr.Head, base: rr.pr.Base, mergedFrom: rr.pr.Base, merge: rr.merging}
	if rr.continued {
		open = r.work.unresolved(work)
		rr.taken = slices.DeleteFunc(slices.Clone(rr.conflicts), func(f string) bool { return slices.Contains(open, f) })
		s.Log.Info("continuing from a kept partial merge", rr.logAttrs("kept", rr.earlier.Branch, "unresolved", open)...)
	}
	if rr.before, err = work.WorkTree(ctx); err != nil {
		return nil, fmt.Errorf("read the working tree before the agent's call: %w", err)
	}
	return open, nil
}

// earlierTask is the section of the agent's task on the earlier stopped run; "" when there is none, or
// when the pull request has settled it since. open are the files still to resolve.
func (rr *resolveRun) earlierTask(open []string) string {
	p := rr.earlier
	if p == nil || rr.settled {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n## The earlier attempt\n\nAn earlier run of this same task was stopped before it finished. %s%s If a command took that run's time, do not run it again the same way: run less of it, or give it a time limit.\n", p.Stop, p.lastTool())
	if !rr.continued {
		b.WriteString("\nIts work is not in the working tree: start from the merge above.\n")
		return b.String()
	}
	b.WriteString("\nThe working tree holds its partial merge, with what both branches gained since merged in. No check has run on it.\n\n")
	if len(rr.taken) > 0 {
		fmt.Fprintf(&b, "- Already resolved, untested: %s.\n", quoteAll(rr.taken))
	}
	if len(open) > 0 {
		fmt.Fprintf(&b, "- Still unresolved: %s.\n", quoteAll(open))
	}
	if len(rr.merging.Unmarked) > 0 {
		fmt.Fprintf(&b, "- Git left no marker in %s (a file deleted on one side, or a binary one): decide what becomes of each.\n", quoteAll(rr.merging.Unmarked))
	}
	return b.String()
}

// keepPartial keeps the partial merge of a run that cause, a time limit, stopped, and sets the record of
// the stop (rr.partial). The returned error is errStopped or errLost when the ticket was paused or the run
// marked lost meanwhile: nothing is kept then. It ends at most saveLimit after the job deadline.
func (rr *resolveRun) keepPartial(ctx context.Context, cause error) error {
	r, s := rr.run, rr.run.s
	if !s.Deadline.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.Deadline.Add(saveLimit).Sub(s.now()))
		defer cancel()
	}
	p := &partialRecord{V: partialVersion, Pull: rr.pr.Number, Head: rr.conflicted, Base: rr.merging.Base,
		Cause: string(r.causeOf(cause)), Stop: commitStop(stopSentence(s, cause), cause), Unresolved: []string{}}
	last := r.spent.LastTool
	var quiet *agent.StalledError
	if errors.As(cause, &quiet) && quiet.Last != nil {
		last = quiet.Last
	}
	if last != nil {
		p.Tool, p.ToolEnded = last.Summary, last.Ended
	}
	var (
		lost string
		err  error
	)
	if r.kept != nil { // the whole merge, kept by push: the branch moved
		p.Branch, p.SHA = r.kept.kept, rr.commit
	} else {
		lost, err = rr.savePartial(ctx, cause, p)
	}
	log := rr.logAttrs("agent", r.agent.Name, "cause", p.Cause)
	switch {
	case errors.Is(err, errStopped), errors.Is(err, errLost):
		return err
	case err != nil:
		rr.lost = "Its partial merge could not be kept, and is lost: " + neutralise(oneLine(err.Error())) + "."
		s.Log.Error("partial merge not kept", append(log, "error", err)...)
	case lost != "":
		rr.lost = lost
		s.Log.Warn("partial merge not kept", append(log, "reason", lost)...)
	default:
		s.Log.Warn("partial merge kept", append(log, "branch", p.Branch, "sha", p.SHA, "unresolved", p.Unresolved)...)
	}
	if e := rr.earlier; p.Branch == "" && rr.continued {
		p.Head, p.Base, p.Branch, p.SHA, p.Unresolved = e.Head, e.Base, e.Branch, e.SHA, e.Unresolved
	}
	rr.partial = p
	return nil
}

// savePartial commits the merge in progress as it is and pushes it to a branch of its own, which it notes
// in p with the files still unresolved. lost says why there was nothing to keep. The agent's changes to CI
// files are taken out first and handed over, as always (D13). No check runs (A-2).
func (rr *resolveRun) savePartial(ctx context.Context, cause error, p *partialRecord) (lost string, err error) {
	r, work := rr.run, rr.run.s.States.Work
	if r.work.committed { // stopped in push, whose keep failed too: cause says so
		return "", cause
	}
	p.Unresolved = append(p.Unresolved, r.work.unresolved(work)...) // before changes puts a CI file back
	if err := r.checkStopped(ctx); err != nil {
		return "", err
	}
	if _, err := r.changes(ctx); err != nil {
		return "", fmt.Errorf("list what the run changed: %w", err)
	}
	for _, f := range p.Unresolved {
		delete(r.ci, f) // a half-merged CI file is no change to hand over
	}
	tree, err := work.WorkTree(ctx)
	if err != nil {
		return "", err
	}
	if tree == rr.before {
		if len(r.ci) > 0 {
			return "It had changed only CI files, which agents may not push, so no branch was pushed.", nil
		}
		return "It had changed no file, so there was no new work to keep.", nil
	}
	if p.Head == "" {
		if p.Head, err = work.HeadCommit(ctx); err != nil {
			return "", err
		}
	}
	short, err := work.Commit(ctx, fmt.Sprintf("Partial merge of %s into %s\n\nKept untested by the engine. %s\n\nRefs #%d", rr.pr.Base, rr.pr.Head, p.Stop, r.is.Number))
	if err != nil {
		return "", fmt.Errorf("commit it: %w", err)
	}
	sha, err := work.HeadCommit(ctx)
	if err != nil {
		return "", err
	}
	if err := r.checkStopped(ctx); err != nil {
		return "", err
	}
	kept := keptBranch(rr.pr.Head, short)
	if err := work.Push(ctx, kept); err != nil {
		return "", fmt.Errorf("push it to %s: %w", kept, err)
	}
	p.Branch, p.SHA = kept, sha
	return "", nil
}

// stoppedText is the report of a run a time limit stopped, with what became of its partial merge.
func (rr *resolveRun) stoppedText(err error) string {
	r, s, p := rr.run, rr.run.s, rr.partial
	var (
		b  strings.Builder
		jd *jobDeadlineError
	)
	if errors.As(err, &jd) {
		s.logJobStop("resolve-conflicts stopped: the job's time ran out", r.is.Number, r.agent.Name)
		fmt.Fprintf(&b, "⏱️ **The job ran out of time** (job timeout %s): the `%s` agent was stopped.", s.JobTimeout, r.agent.Name)
		if detail := jobStopDetail(err); detail != "" {
			b.WriteString(" " + detail)
		}
	} else {
		fmt.Fprintf(&b, "❌ **`/ai resolve-conflicts` failed:** the `%s` agent was stopped. %s", r.agent.Name, p.Stop)
	}
	b.WriteString(p.lastTool() + "\n\n")
	next := "to continue from the kept work"
	switch {
	case p.Branch == "":
		next = "to start again"
		b.WriteString(rr.lost)
		if len(p.Unresolved) > 0 {
			b.WriteString(" " + p.open())
		}
	case rr.lost != "":
		fmt.Fprintf(&b, "%s The partial merge an earlier run kept on the branch `%s` stands, **untested**. %s", rr.lost, p.Branch, p.open())
	default:
		fmt.Fprintf(&b, "🚧 The partial merge of `%s` into `%s` is kept on the branch `%s`. It is **untested**: no project check ran on it. %s", rr.pr.Base, rr.pr.Head, p.Branch, p.open())
	}
	fmt.Fprintf(&b, "\n\n`%s` is as it was: nothing was pushed to it. Post `/ai resolve-conflicts` again %s; the agent is then told what stopped this run. [Run log](%s).", rr.pr.Head, next, s.RunURL)
	return b.String()
}

// earlierNote is the line of a report on the work an earlier run kept: whether this one used it, and once
// the pull request is up to date, that its branch can be deleted. "" when there is nothing to say.
func (rr *resolveRun) earlierNote(outcome string) string {
	p := rr.earlier
	if p == nil || p.Branch == "" {
		return ""
	}
	var said string
	switch {
	case rr.continued:
		said = fmt.Sprintf("This run continued from the partial merge that an earlier run kept on the branch `%s`.", p.Branch)
	case rr.unused != "":
		said = fmt.Sprintf("This run did not continue from the partial merge that an earlier run kept on the branch `%s`: %s.", p.Branch, rr.unused)
	case outcome == resolveClean && !rr.settled:
		said = fmt.Sprintf("The partial merge that an earlier run kept on the branch `%s` was not needed.", p.Branch)
	default:
		return ""
	}
	if outcome == resolveResolved || outcome == resolveClean {
		said += " That branch can be deleted."
	}
	return said
}
