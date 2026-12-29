package dispatch

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// ciLoggedJobs is how many failed jobs get log output in a task's CI section; the jobs after them are
// only named, with the file of their log (A-3, EC-1).
const ciLoggedJobs = 3

const (
	// ciReviewAsk is the sentence the reviewer's CI section ends with (FR-7, A-7).
	ciReviewAsk = "Say in your review that CI failed on the reviewed commit, and do not approve without addressing it."
	// ciEarlierReviewAsk ends the reviewer's section on an earlier commit instead (#658, TD-5): that
	// failure does not prove that the reviewed commit fails.
	ciEarlierReviewAsk = "Check whether the reviewed commit fixes this failure, and say so in your review."
)

// failedJob is a failed job of a commit's CI, as its task section shows it.
type failedJob struct {
	workflow string
	job      forge.Job
	// runURL links the run, for a job the platform gives no link of its own.
	runURL string
	// step is the name of the first failed step, empty when the job has none.
	step string
	// logged is set for the jobs that get log output (the first ciLoggedJobs); the rest are named only.
	logged bool
	// unreadable, empty: the log could not be read, or is empty. Otherwise out is the end of the
	// failed step's output, or of the whole log when found is false.
	unreadable, empty, found bool
	out                      string
	// path is the file that holds the whole log, empty when there is none: it could not be saved
	// (unsaved), or the task is built outside a run. cut is set when the log's start may be missing,
	// since it reaches the most the platform's log is read for (forge.JobLogLimit).
	path         string
	unsaved, cut bool
}

// isEngineWorkflow reports whether a workflow file is the engine's own (agents.yaml, the one that runs
// `harness dispatch`): its runs never count as CI (FR-2, EC-11).
func isEngineWorkflow(file string) bool {
	return file == "agents.yaml" || file == "agents.yml"
}

// failedConclusion reports whether a run's or a job's conclusion counts as failed (A-6).
func failedConclusion(c string) bool {
	return c == forge.RunFailure || c == forge.RunTimedOut
}

// passedConclusion reports whether an ended run's conclusion counts as passed (#694). Any other one,
// known or not, is no pass.
func passedConclusion(c string) bool {
	return c == forge.RunSuccess || c == forge.RunSkipped || c == forge.RunNeutral
}

// firstFailedStep is the failed step with the lowest number, nil when the job has none.
func firstFailedStep(job forge.Job) *forge.Step {
	var first *forge.Step
	for i, st := range job.Steps {
		if st.Conclusion == forge.RunFailure && (first == nil || st.Number < first.Number) {
			first = &job.Steps[i]
		}
	}
	return first
}

// ciFailures returns the failed jobs of the failed runs of a commit. The log of each is saved to a file of
// its own (saveLog, #658), and the first ciLoggedJobs also get the end of their failed step's output. The
// logs are read one after the other, so one is held at a time. A read that fails is logged and never
// returned (NFR-3): a failed list of jobs leaves that run out, and a failed log read leaves the job named
// with its log unreadable (FR-9). The log text is never logged (NFR-2).
func (s *Service) ciFailures(ctx context.Context, issue int64, runs []forge.Run) []failedJob {
	var jobs []failedJob
	for _, run := range runs {
		list, err := s.T.RunJobs(ctx, run.ID)
		if err != nil {
			s.Log.Warn("cannot list the jobs of a failed CI run", "issue", issue, "run", run.ID, "error", err)
			continue
		}
		for _, j := range list {
			if !failedConclusion(j.Conclusion) {
				continue
			}
			fj := failedJob{workflow: run.Workflow, job: j, runURL: run.URL}
			if st := firstFailedStep(j); st != nil {
				fj.step = st.Name
			}
			jobs = append(jobs, fj)
		}
	}
	budget := ciLogLimit
	logged := min(len(jobs), ciLoggedJobs)
	for i := range jobs {
		fj := &jobs[i]
		raw, err := s.T.JobLog(ctx, fj.job.ID)
		if err != nil {
			s.Log.Warn("cannot read the log of a failed CI job", "issue", issue, "job", fj.job.ID, "error", err)
			fj.unreadable = true
			continue
		}
		if strings.TrimSpace(strings.TrimPrefix(raw, bom)) == "" {
			fj.empty = true
			continue
		}
		s.saveLog(ctx, issue, fj, raw)
		if i >= logged {
			continue
		}
		fj.logged = true
		out, found := stepOutput(raw, firstFailedStep(fj.job))
		fj.found = found
		fj.out = tailLines(out, budget/(logged-i)) // a share of what is left: unused bytes pass on (TD-7)
		budget -= len(fj.out)
	}
	return jobs
}

// saveLog writes the job's log, as the platform gave it, to a file of the run's directory of full texts,
// where the agent may read it and not write (#658, TD-1). The job's id makes the name unique, and slug
// keeps the job's name from leaving the directory. The file is not one the call relies on (fitted.files):
// an agent runs without it (NFR-3). A log that cannot be saved is logged without its text; outside a run
// there is no directory, and nothing is saved.
func (s *Service) saveLog(ctx context.Context, issue int64, fj *failedJob, raw string) {
	rt := textsOf(ctx)
	if rt == nil {
		return
	}
	_, err := rt.dir()
	if err == nil {
		name := strings.TrimSuffix(fmt.Sprintf("ci-log-%d-%s", fj.job.ID, slug(fj.job.Name)), "-") + ".log"
		fj.path, err = rt.writeFile(name, []byte(raw))
	}
	if err != nil {
		s.Log.Warn("cannot save the log of a failed CI job", "issue", issue, "job", fj.job.ID, "error", err)
		fj.unsaved = true
		return
	}
	fj.cut = len(raw) >= forge.JobLogLimit-(utf8.UTFMax-1)
}

// bom is the byte-order mark a platform may put at the start of a log.
const bom = "\xef\xbb\xbf"

// stampedLine is a log line without its leading timestamp, and that timestamp: the line's own, or the
// one of the line before it when it has none (TD-3).
type stampedLine struct {
	at   time.Time
	text string
}

// stripStamps splits a log into its lines and removes the leading RFC 3339 timestamp, and a
// byte-order mark, from each (FR-5).
func stripStamps(log string) []stampedLine {
	log = strings.TrimSuffix(log, "\n")
	var lines []stampedLine
	var at time.Time
	for _, l := range strings.Split(log, "\n") {
		l = strings.TrimPrefix(strings.TrimSuffix(l, "\r"), bom)
		stamp, rest, _ := strings.Cut(l, " ")
		if t, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
			at, l = t, rest
		}
		lines = append(lines, stampedLine{at: at, text: l})
	}
	return lines
}

// stepOutput is the output of step in a job's raw log, without timestamps: the lines whose timestamp,
// cut to the second, lies within the step's start and end (TD-3). found is false when there is no
// step, the step has no times, or no line falls in its window; out is then the whole log (EC-2).
func stepOutput(log string, step *forge.Step) (out string, found bool) {
	lines := stripStamps(log)
	var kept []string
	if step != nil && !step.Started.IsZero() && !step.Completed.IsZero() {
		from, to := step.Started.Truncate(time.Second), step.Completed
		for _, l := range lines {
			if at := l.at.Truncate(time.Second); !l.at.IsZero() && !at.Before(from) && !at.After(to) {
				kept = append(kept, l.text)
			}
		}
	}
	if len(kept) > 0 {
		return strings.Join(kept, "\n"), true
	}
	all := make([]string, len(lines))
	for i, l := range lines {
		all[i] = l.text
	}
	return strings.Join(all, "\n"), false
}

// tailLines keeps the last n bytes of s at most: the cut moves forward to the next UTF-8 character
// boundary, then to the start of the next line when one starts after it (TD-3, EC-9).
func tailLines(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 0 {
		return ""
	}
	cut := len(s) - n
	for cut < len(s) && !utf8.RuneStart(s[cut]) {
		cut++
	}
	if i := strings.IndexByte(s[cut:], '\n'); i >= 0 && cut+i+1 < len(s) {
		cut += i + 1
	}
	return s[cut:]
}

// ciSubject is whose commit a CI section is about, with the words of the section that depend on it.
type ciSubject struct {
	where string // ends the heading
	of    string // follows the commit
	note  string // follows the count of failed jobs
	ask   string // ends the section
	pull  int64  // the parent pull request of a fix part, for the log; 0 for the others
}

var (
	// ciOfHead is the head of the ticket's own pull request, for the implementer.
	ciOfHead = ciSubject{where: "the pull request's head"}
	// ciOfReview is the commit under review: the review is asked to say that CI failed (FR-7).
	ciOfReview = ciSubject{where: "the reviewed commit", ask: ciReviewAsk}
)

// ciOfParent is the commit of the parent pull request a fix was asked on, for a fix part that has no
// pull request yet (FR-6 of #628).
func ciOfParent(pull int64) ciSubject {
	return ciSubject{
		where: fmt.Sprintf("the parent pull request #%d", pull),
		of:    fmt.Sprintf(" of the parent pull request #%d, the commit this fix was asked on", pull),
		note:  " This part has no pull request yet. Its branch may hold later commits of the parent branch, so the failure may already be fixed there.",
		pull:  pull,
	}
}

// earlier is the subject of the section when on's commit, newer, has no CI result and an earlier commit of
// the pull request failed (#658, TD-5).
func (on ciSubject) earlier(newer string) ciSubject {
	e := ciSubject{
		where: "an earlier commit of the pull request",
		note:  fmt.Sprintf(" It is an earlier commit of the pull request: the CI of %s, `%s`, has no result yet, and later commits may already fix this failure.", on.where, newer),
	}
	if on.ask != "" {
		e.ask = ciEarlierReviewAsk
	}
	return e
}

// ciFailureSection is the task section on the failed jobs of commit sha (FR-4), and false when no job
// failed (FR-8).
func ciFailureSection(sha string, jobs []failedJob, on ciSubject) (section, bool) {
	if len(jobs) == 0 {
		return section{}, false
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n## CI failed on %s\n\n", on.where)
	fmt.Fprintf(&b, "CI failed on commit `%s`%s: %s.%s Below is the end of each failed step's output, as the platform masks it.\n",
		sha, on.of, plural(len(jobs), "failed job", "failed jobs"), on.note)
	if slices.ContainsFunc(jobs, func(j failedJob) bool { return j.path != "" }) {
		b.WriteString("\nThe full log of a job is in the file named next to it, outside the repository and read-only: when the end is not enough, search the file (`Grep`, or `grep -n` in Bash), then `Read` it around the match with `offset` and `limit`.\n")
	}
	for _, j := range jobs {
		b.WriteString(failedJobText(j))
	}
	if len(jobs) > ciLoggedJobs {
		fmt.Fprintf(&b, "\n_Only the first %d failed jobs show the end of their log._\n", ciLoggedJobs)
	}
	if on.ask != "" {
		b.WriteString("\n" + on.ask + "\n")
	}
	return fixed(ciFailurePart, "", b.String()), true
}

// failedJobText is one failed job of the CI section: its names, its link and the end of its output.
func failedJobText(j failedJob) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n### Workflow `%s`, job `%s`\n\n", j.workflow, j.job.Name)
	step := "unknown"
	if j.step != "" {
		step = "`" + j.step + "`"
	}
	fmt.Fprintf(&b, "- Failed step: %s\n", step)
	if link := cmp.Or(j.job.URL, j.runURL); link != "" {
		fmt.Fprintf(&b, "- Link: %s\n", link)
	}
	switch {
	case j.unsaved:
		b.WriteString("- Full log: it could not be saved\n")
	case j.cut:
		fmt.Fprintf(&b, "- Full log: `%s`; its start may be missing, as only the last %d MiB of a log are read\n", j.path, forge.JobLogLimit>>20)
	case j.path != "":
		fmt.Fprintf(&b, "- Full log: `%s`\n", j.path)
	}
	switch {
	case j.unreadable:
		b.WriteString("\nIts log could not be read.\n")
		return b.String()
	case j.empty:
		b.WriteString("\nIts log is empty.\n")
		return b.String()
	case !j.logged:
		return b.String()
	case !j.found && j.step == "":
		b.WriteString("\nThe failed step is unknown, so this is the end of the job's whole log.\n")
	case !j.found:
		b.WriteString("\nThe failed step's lines were not found in the log, so this is the end of the job's whole log.\n")
	}
	fence := codeFence(j.out)
	fmt.Fprintf(&b, "\n%s\n%s\n%s\n", fence, j.out, fence)
	return b.String()
}

// ciFailureTask is the CI section of a round on commit sha, nothing when no job failed there or the
// CI cannot be read. When sha has no CI result yet, the section is about the nearest earlier commit of
// the pull request search that has one, if it failed (#658, TD-4); a nil search looks at sha only. It logs
// the section it adds (NFR-5).
func (s *Service) ciFailureTask(ctx context.Context, issue int64, sha string, on ciSubject, search *forge.PullRequest) task {
	runs, err := s.T.CommitRuns(ctx, sha)
	if err != nil {
		s.Log.Warn("cannot list the CI runs of the commit", "issue", issue, "commit", sha, "error", err)
		return nil
	}
	v, about := ciVerdict(runs), sha
	if v.result == ciNone && search != nil && !search.Fork {
		about, v = s.earlierCIResult(ctx, issue, *search, sha)
		on = on.earlier(sha)
	}
	jobs := s.ciFailures(ctx, issue, v.failed)
	sec, ok := ciFailureSection(about, jobs, on)
	if !ok {
		return nil
	}
	log := s.Log
	if on.pull != 0 {
		log = log.With("parent_pull", on.pull)
	}
	log.Info("CI failure added to the task", "issue", issue, "commit", about, "round_commit", sha, "earlier", about != sha, "failed_jobs", len(jobs))
	return task{sec}
}

// earlierCIResult is the nearest commit of pull request pr below sha whose CI has a result, and that
// result, read one commit at a time from the history of the round's checkout (TD-4, NFR-4). It is
// ciNone when no commit has one, or when the commits or the runs of one cannot be read: the search then
// stops, and why is logged (EC-10).
func (s *Service) earlierCIResult(ctx context.Context, issue int64, pr forge.PullRequest, sha string) (string, ciOutcome) {
	commits, err := s.States.Work.EarlierCommits(ctx, pr.Head, pr.Base, sha)
	if err != nil {
		s.Log.Warn("cannot list the earlier commits of the pull request for their CI", "issue", issue, "commit", sha, "error", err)
		return "", ciOutcome{}
	}
	for _, c := range commits {
		runs, err := s.T.CommitRuns(ctx, c)
		if err != nil {
			s.Log.Warn("cannot list the CI runs of an earlier commit", "issue", issue, "commit", c, "round_commit", sha, "error", err)
			return "", ciOutcome{}
		}
		if v := ciVerdict(runs); v.result != ciNone {
			return c, v
		}
	}
	return "", ciOutcome{}
}

// prCIFailureTask is the CI section of an implementer round on a ticket with pull request pr: about the
// pull request's head as the platform reports it, never the engine's local merge of the base (TD-1).
// A pull request from a fork gives none, and so does a head that cannot be read (it is logged).
func (s *Service) prCIFailureTask(ctx context.Context, issue int64, pr forge.PullRequest) task {
	if pr.Fork {
		return nil
	}
	sha, err := s.T.BranchHead(ctx, pr.Head)
	if err != nil {
		s.Log.Warn("cannot read the head of the pull request for its CI", "issue", issue, "branch", pr.Head, "error", err)
		return nil
	}
	return s.ciFailureTask(ctx, issue, sha, ciOfHead, &pr)
}

// fixPartCIFailureTask is the CI section of an implementer round on a fix part that has no pull request
// yet: about the commit of the parent pull request the fix was asked on, as the round's claim records it
// (#628). An issue that is no fix part gives none, and so does an unknown commit (it is logged).
func (s *Service) fixPartCIFailureTask(ctx context.Context, is forge.Issue) task {
	parent, entry, _, ok := lastFixPartMarker(is.Body)
	if !ok {
		return nil
	}
	commit, err := s.requestCommit(ctx, is.Number, parent, entry)
	if err != nil {
		s.Log.Warn("the commit of the fix request is unknown: no CI section", "issue", is.Number, "parent", parent, "error", err)
		return nil
	}
	return s.ciFailureTask(ctx, is.Number, commit.SHA, ciOfParent(commit.Pull), nil) // no search: A-4 of #658
}
