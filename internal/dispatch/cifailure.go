package dispatch

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// ciLoggedJobs is how many failed jobs get log output in a task's CI section; the jobs after them are
// only named (A-3, EC-1).
const ciLoggedJobs = 3

// ciReviewAsk is the sentence the reviewer's CI section ends with (FR-7, A-7).
const ciReviewAsk = "Say in your review that CI failed on the reviewed commit, and do not approve without addressing it."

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

// failedCIRuns are the runs of a commit's CI that failed: the latest run of each workflow, the engine's
// own left out, when it completed with a failed conclusion (TD-4). Newest first. It is ciVerdict's
// rule, whether or not the other runs have ended.
func failedCIRuns(runs []forge.Run) []forge.Run {
	failed, _ := ciVerdict(runs)
	return failed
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

// ciFailures reads the CI of commit sha and returns its failed jobs, the first ciLoggedJobs with the
// end of their failed step's output. A read that fails is logged and never returned (NFR-3): a failed
// list of runs gives no job (A-5), a failed list of jobs leaves that run out, and a failed log read
// leaves the job named with its log unreadable (FR-9). The log text is never logged (NFR-2).
func (s *Service) ciFailures(ctx context.Context, issue int64, sha string) []failedJob {
	runs, err := s.T.CommitRuns(ctx, sha)
	if err != nil {
		s.Log.Warn("cannot list the CI runs of the commit", "issue", issue, "commit", sha, "error", err)
		return nil
	}
	var jobs []failedJob
	for _, run := range failedCIRuns(runs) {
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
	for i := range logged {
		fj := &jobs[i]
		fj.logged = true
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
		out, found := stepOutput(raw, firstFailedStep(fj.job))
		fj.found = found
		fj.out = tailLines(out, budget/(logged-i)) // a share of what is left: unused bytes pass on (TD-7)
		budget -= len(fj.out)
	}
	return jobs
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
	for _, j := range jobs {
		b.WriteString(failedJobText(j))
	}
	if len(jobs) > ciLoggedJobs {
		fmt.Fprintf(&b, "\n_Only the first %d failed jobs show their log._\n", ciLoggedJobs)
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
	case !j.logged:
		return b.String()
	case j.unreadable:
		b.WriteString("\nIts log could not be read.\n")
		return b.String()
	case j.empty:
		b.WriteString("\nIts log is empty.\n")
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
// CI cannot be read; it logs the section it adds (NFR-5).
func (s *Service) ciFailureTask(ctx context.Context, issue int64, sha string, on ciSubject) task {
	jobs := s.ciFailures(ctx, issue, sha)
	sec, ok := ciFailureSection(sha, jobs, on)
	if !ok {
		return nil
	}
	log := s.Log
	if on.pull != 0 {
		log = log.With("parent_pull", on.pull)
	}
	log.Info("CI failure added to the task", "issue", issue, "commit", sha, "failed_jobs", len(jobs))
	return task{sec}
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
	return s.ciFailureTask(ctx, issue, sha, ciOfHead)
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
	return s.ciFailureTask(ctx, is.Number, commit.SHA, ciOfParent(commit.Pull))
}
