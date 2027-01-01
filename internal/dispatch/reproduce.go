package dispatch

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// testLine names the command that runs the reproducing test.
var testLine = regexp.MustCompile(`(?m)^TEST:\s*(.+)$`)

// reproduce runs an agent that writes a test failing because of the bug. The engine runs the test
// the agent names, requires it to fail, then commits and pushes it on the ticket's branch. No pull
// request yet: a human confirms the reproduction, and the fix continues on the same branch.
func (r *stateRun) reproduce(ctx context.Context) error {
	s, number := r.s, r.is.Number
	// A part's reproducer starts from its parent branch, as its fix does (#461).
	base, err := s.workBase(ctx, r.is, r.w)
	if err != nil {
		return err
	}
	branch := BranchName(number, r.is.Title)
	resumed, err := s.States.Work.PrepareBranch(ctx, branch, base)
	if err != nil {
		return err
	}
	ctx = WithBase(ctx, base)
	r.readUnfinished(branch, resumed)
	merge, err := r.bringUpToDate(ctx, branch, base, resumed)
	if err != nil {
		return err
	}
	r.work = &runWork{branch: branch, base: base, mergedFrom: base, merge: merge}
	t := ReproduceTask(s.Repo, r.is, r.comments, branch, resumed, r.answer).and(fixed(mergePart, "", mergeTask(base, merge)))
	next := "" // names the further call, for a refusal
	for attempt := 1; ; attempt++ {
		if attempt > 1 {
			if err := s.refuseFurther(number, r.agent, r.resumeGate(), next, nil); err != nil {
				return err
			}
		}
		res, err := s.runAgent(ctx, number, r.agent, t, r.resumeGate(), "") // no session resume on its retries (out of scope)
		r.add(res)
		if err != nil {
			return err
		}
		r.work.answered(res.Text)
		if err := r.checkStopped(ctx); err != nil {
			return err
		}
		if q, ok := needsInput(res.Text); ok {
			return r.ask(ctx, q)
		}
		changed, err := r.changes(ctx)
		if err != nil {
			return err
		}
		if len(changed) == 0 && !r.continues { // the branch of a stopped run may hold the whole test
			return &reportError{"the agent finished without writing a test and without asking a question"}
		}
		if left := s.States.Work.WithMarkers(merge.Conflicts); len(left) > 0 {
			if attempt == MaxAttempts {
				return ofWork(fmt.Errorf("the merge conflicts in %s are not resolved after %d attempts", quoteAll(left), attempt))
			}
			t = fixedTask(followUpPart, fmt.Sprintf("These files still hold conflict markers (`<<<<<<<` or `>>>>>>>`): %s. Resolve the conflicts in them, keeping the intent of both sides, then finish with the same report format as before, including `TEST:`.", quoteAll(left)))
			next = callMarkers
			continue
		}
		m := testLine.FindStringSubmatch(res.Text)
		if m == nil {
			if attempt == MaxAttempts {
				return &reportError{"the agent did not name the command that runs its test (a `TEST:` line)"}
			}
			t = fixedTask(followUpPart, noTestLineTask)
			next = callTestLine
			continue
		}
		command := testCommand(m[1])
		start := s.now()
		out, runErr := s.runCheck(ctx, r.resumeGate(), command)
		var jd *jobDeadlineError
		if errors.As(runErr, &jd) {
			return runErr // the job's time ran out: no verdict on the test
		}
		r.resumeGate().measured(s.now().Sub(start), runErr == nil || !didNotRun(runErr))
		next = callTest
		switch {
		case runErr != nil && !didNotRun(runErr): // the test ran and fails: the bug is reproduced
			return r.deliverReproduction(ctx, branch, res.Text, command, out)
		case attempt == MaxAttempts && runErr != nil:
			return ofWork(fmt.Errorf("the test command `%s` did not run (%v), so it proves nothing", command, runErr))
		case attempt == MaxAttempts:
			return ofWork(fmt.Errorf("the test `%s` passes after %d attempts, so it does not reproduce the bug", command, attempt))
		case runErr != nil:
			t = fixedTask(followUpPart, testNotRunTask(command, runErr, out))
		default:
			t = fixedTask(followUpPart, testPassesTask(command, out))
		}
	}
}

// noTestLineTask is the follow-up of a reproducer's report with no `TEST:` line.
const noTestLineTask = "Your report has no `TEST:` line. Finish with the same report, including `TEST: <the command that runs only the new test>`."

// testNotRunTask is the follow-up of a `TEST:` command that did not run (didNotRun).
func testNotRunTask(command string, runErr error, out string) string {
	return fmt.Sprintf("The test command `%s` did not run (%v):\n\n```\n%s\n```\n\nThe `TEST:` line must hold the bare command, runnable by `sh -c`: no backticks, no quotes around it. Fix it, then finish with the same report.", command, runErr, tail(out, 3000))
}

// testPassesTask is the follow-up of a `TEST:` command that passes.
func testPassesTask(command, out string) string {
	return fmt.Sprintf("The test command `%s` passes:\n\n```\n%s\n```\n\nIt must fail because of the bug the ticket describes, not because of a compile error or a typo. Change the test, then finish with the same report.", command, tail(out, 3000))
}

// testCommand reads the command of a `TEST:` line. Agents write it as Markdown code; run as is,
// the backticks are a command substitution, and the shell then runs the test's output (homelab
// ai-harness#31: "sh: 1: ---: not found").
func testCommand(line string) string {
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(line), "`"))
}

// didNotRun tells a command the shell could not run (126: not executable, 127: not found) or that
// was killed (a timeout) from one that ran and failed: only the second proves a bug.
func didNotRun(err error) bool {
	var exit interface{ ExitCode() int }
	if errors.As(err, &exit) {
		code := exit.ExitCode()
		return code == 126 || code == 127 || code < 0
	}
	msg := err.Error()
	return strings.HasSuffix(msg, "exit status 126") || strings.HasSuffix(msg, "exit status 127")
}

// deliverReproduction commits and pushes the failing test, and hands the ticket to a human.
func (r *stateRun) deliverReproduction(ctx context.Context, branch, report, command, output string) error {
	s, number := r.s, r.is.Number
	subject := fmt.Sprintf("test: reproduce #%d", number)
	_, text := parseTLDR(unwrapFence(report)) // the TLDR is for the comment, not the commit (#602)
	if m := commitLine.FindStringSubmatch(text); m != nil {
		subject = strings.TrimSpace(m[1])
	}
	summary := unwrapFence(testLine.ReplaceAllString(commitLine.ReplaceAllString(text, ""), ""))
	if _, err := s.States.Work.Commit(ctx, subject+"\n\n"+summary+fmt.Sprintf("\n\nRefs #%d", number)); err != nil {
		return err
	}
	if err := s.States.Work.Push(ctx, branch); err != nil {
		return err
	}
	stat := r.diffstat(ctx)
	next := r.nextState()
	if next != nil {
		if err := s.setStatus(ctx, number, next.Label); err != nil {
			return err
		}
	}
	s.setAgentLabel(ctx, number, "")
	pull, notes := r.settleReproduction(ctx, branch, summary)
	var b strings.Builder
	fmt.Fprintf(&b, "🐞 **The `%s` agent reproduced the bug** with a failing test on `%s`.\n\n%s\n\n**Test:** `%s` fails:\n\n```\n%s\n```\n", r.agent.Name, branch, summary, command, tail(output, 1500))
	if len(r.ci) > 0 { // a reproduction has no pull request to hand CI changes over in
		fmt.Fprintf(&b, "\n> ⚠️ Reverted the agent's changes to %s: agents may not change CI workflows.\n", quoteAll(r.ci.paths()))
	}
	for _, n := range notes {
		fmt.Fprintf(&b, "\n> ⚠️ %s\n", n)
	}
	if stat != "" {
		fmt.Fprintf(&b, "\n<details><summary>Files changed</summary>\n\n```\n%s\n```\n</details>\n", stat)
	}
	if next != nil {
		fmt.Fprintf(&b, "\nThe ticket moves to **%s**: check that the test fails for the reason the ticket describes, then move it on to have it fixed.\n", next.Column)
		// FR-14: under `auto`, the engine saw the test fail, so it moves the bug on to be fixed.
		to, _ := r.w.EventTarget(*next, workflow.EventAutoApproved)
		b.WriteString(s.advance(ctx, number, r.w, *next, to, moveKey{entry: r.entry, round: r.round}, nil))
	}
	return s.finishRun(ctx, number, r.claim.ID, r.foldRun(report, b.String(), "", fmt.Sprintf("\n%s\n\n%s", r.reportClosing(), r.tag)+r.settledRecord(ctx, pull)))
}

// ReproduceTask is the prompt of a reproduction round, cut like the implementer's (ticketTask).
func ReproduceTask(repo string, is forge.Issue, comments []forge.Comment, branch string, resumed bool, answer *forge.Comment) task {
	return ticketTask("Reproduce the bug of", repo, is, comments, branch, resumed, answer)
}
