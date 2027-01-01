package dispatch

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// A CI that failed because its jobs lost their runner or its Docker daemon (#823): a fix round cannot mend it, so
// under `auto` the reconcile handles it as a cancelled one (cirerun.go). Only judgeCI reads logs, before the fix
// rounds, and the description keeps what they said (TD-9 of #810). Every other check reads that. No text of a log is
// logged or posted: a job gets a cause in the engine's own words (TD-11).

// lostMessage is a message of a job's log that shows that the job lost its runner or its Docker daemon.
type lostMessage struct {
	text string
	// cause says so of the job, in the engine's words.
	cause string
}

// lostMessages are the recognised messages, each proven by a log excerpt in TestEveryLostMessageHasAnExcerpt.
var lostMessages = []lostMessage{
	{text: "Cannot connect to the Docker daemon", cause: "its Docker daemon was lost"},
}

// lostUnknown is the cause of a job whose log an earlier reconcile read: only the result is kept.
const lostUnknown = "its runner or its Docker daemon was lost"

// lostCause is the cause of the first recognised message of a log, "" for none.
func lostCause(log string) string {
	for _, m := range lostMessages {
		if strings.Contains(log, m.text) {
			return m.cause
		}
	}
	return ""
}

// ciVerdictOf is what is known of why a run failed.
type ciVerdictOf int

const (
	// notJudged is a run whose logs were not read, or not for this result.
	notJudged ciVerdictOf = iota
	// lostRunner is a run of which every failed job lost its runner or its Docker daemon.
	lostRunner
	// failedOnCode is any other run that failed.
	failedOnCode
)

// ciJudged is what this job's own reading of the logs gave for a ticket: the judgement, and the cause of each
// recognised job.
type ciJudged struct {
	nextactions.CIJudgement
	causes map[int64]string
}

// judgedFor is what the logs of head sha said: as this job read them, else as the description of is keeps it.
func (s *Service) judgedFor(is forge.Issue, sha string) ciJudged {
	if j, ok := s.ciJudged[is.Number]; ok && strings.EqualFold(j.Head, sha) {
		return j
	}
	if j := nextactions.ReadCIJudgement(is.Body); strings.EqualFold(j.Head, sha) {
		return ciJudged{CIJudgement: j}
	}
	return ciJudged{}
}

// readFailed reads the jobs of the failed runs of head sha, and what is known of why each run failed. After the
// rerun of a run that lost its runner, rec, the old result may show for a while: it is still that one.
func (s *Service) readFailed(ctx context.Context, is forge.Issue, sha string, failed []forge.Run, rec ciRerunRecord) ([]rerunRun, error) {
	judged := s.judgedFor(is, sha)
	runs := make([]rerunRun, 0, len(failed))
	for _, run := range failed {
		jobs, err := s.T.RunJobs(ctx, run.ID)
		if err != nil {
			return nil, fmt.Errorf("list the jobs of run %d: %w", run.ID, err)
		}
		r := rerunRun{Run: run, jobs: jobs, causes: judged.causes}
		known, ok := judged.Runs[run.ID]
		switch {
		case rec.runs[run.ID].lostAndAsked() && r.shows(rec.runs[run.ID]):
			r.verdict = lostRunner
		case !ok || known.End != r.end():
		case known.Lost:
			r.verdict = lostRunner
		default:
			r.verdict = failedOnCode
		}
		runs = append(runs, r)
	}
	return runs, nil
}

func allLost(runs []rerunRun) bool {
	return !slices.ContainsFunc(runs, func(r rerunRun) bool { return r.verdict != lostRunner })
}

func anyNotJudged(runs []rerunRun) bool {
	return slices.ContainsFunc(runs, func(r rerunRun) bool { return r.verdict == notJudged })
}

// failedOnlyByLoss tells whether every failed run of head sha is known to have lost its runner. It reads the jobs
// only when a record may say so.
func (s *Service) failedOnlyByLoss(ctx context.Context, is forge.Issue, comments []forge.Comment, sha string, failed []forge.Run) (bool, error) {
	rec, _ := readCIRerun(comments, s.Bot, is.Number, sha)
	judged := s.judgedFor(is, sha)
	if len(failed) == 0 || slices.ContainsFunc(failed, func(r forge.Run) bool {
		return !judged.Runs[r.ID].Lost && !rec.runs[r.ID].lostAndAsked()
	}) {
		return false, nil
	}
	runs, err := s.readFailed(ctx, is, sha, failed, rec)
	return err == nil && allLost(runs), err
}

// failureSettled tells whether the logs of every failed run of head sha were judged for the result it shows now, and
// one failed on the code. A run can end, or fail again, after StartCIReruns checked the ticket: a fix round waits for
// the next reconcile to judge it (FR-1). A ticket that StartCIReruns does not judge is settled. Only the step that acts
// asks: ciFixCheck also answers jobs that read no log.
func (s *Service) failureSettled(ctx context.Context, is forge.Issue, sha string) (bool, error) {
	if s.Reruns == nil { // StartCIReruns judges nothing
		return true, nil
	}
	p, err := s.ciRerunCheck(ctx, is)
	if err != nil {
		return false, err
	}
	if p.sha == "" { // the check left the ticket out before it read its head
		return true, nil
	}
	return p.sha == sha && !anyNotJudged(p.failed) && !allLost(p.failed), nil
}

// judgeCI reads the logs of the failed runs of p that are not judged yet, one log at a time, and keeps what they
// said. A log that cannot be read or is empty is not recognised (EC-1).
func (s *Service) judgeCI(ctx context.Context, p ciRerun) {
	n := p.is.Number
	j := ciJudged{CIJudgement: nextactions.CIJudgement{Head: p.sha, Runs: map[int64]nextactions.JudgedRun{}}, causes: map[int64]string{}}
	for _, r := range p.failed {
		lost := r.verdict == lostRunner
		if r.verdict == notJudged {
			lost = s.judgeRun(ctx, p, r, j.causes)
		}
		j.Runs[r.ID] = nextactions.JudgedRun{End: r.end(), Lost: lost}
	}
	if s.ciJudged == nil {
		s.ciJudged = map[int64]ciJudged{}
	}
	s.ciJudged[n] = j
	if err := nextactions.RecordCIJudgement(ctx, s.T, n, j.CIJudgement); err != nil {
		s.Log.Warn("cannot keep what the logs of the failed CI said: the next reconcile reads them again", "issue", n, "head", p.sha, "error", err)
	}
}

// judgeRun tells whether every failed job of a run lost its runner, and puts the cause of each in causes.
func (s *Service) judgeRun(ctx context.Context, p ciRerun, r rerunRun, causes map[int64]string) bool {
	failed, lost := 0, 0
	for _, job := range r.jobs {
		if !failedConclusion(job.Conclusion) {
			continue
		}
		failed++
		raw, err := s.T.JobLog(ctx, job.ID)
		if err != nil {
			s.Log.Warn("cannot read the log of a failed CI job: it counts as failed on the code", "issue", p.is.Number, "head", p.sha, "job", job.ID, "error", err)
			continue
		}
		if cause := lostCause(raw); cause != "" {
			lost++
			causes[job.ID] = cause
			s.Log.Info("a failed CI job lost its runner or its Docker daemon", "issue", p.is.Number, "head", p.sha, "run", r.ID, "job", job.ID, "cause", cause)
		}
	}
	return failed > 0 && lost == failed
}
