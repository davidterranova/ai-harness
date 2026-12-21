// Package preflight checks an agent run's environment before any Claude call (#474): the job's
// sandbox, the call's shell prefix, git in the checkout, the run's base, the first word of each project
// check and the run's subagents. It makes no Claude call and no network request. `harness doctor` and
// the gate before a job's first agent call (dispatch) share it.
package preflight

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// The checks, in the order they run.
const (
	CheckSandbox     = "sandbox"
	CheckShellPrefix = "shell-prefix"
	CheckGit         = "git"
	CheckBase        = "base"
	CheckChecks      = "checks"
	CheckSubagents   = "subagents"
)

// Checks are the names of the checks, in the order they run.
var Checks = []string{CheckSandbox, CheckShellPrefix, CheckGit, CheckBase, CheckChecks, CheckSubagents}

// Limit is how long the whole preflight may run (NFR-2, A-7).
const Limit = 10 * time.Second

// ExcerptLines is how many of the last lines of a failed check's output its error quotes (A-12).
const ExcerptLines = 20

// Status is the outcome of one check.
type Status string

// The outcomes of a check.
const (
	Passed  Status = "passed"
	Failed  Status = "failed"
	Skipped Status = "skipped"
)

// The commands the checks run through the shell prefix.
const (
	shellPrefixCommand = "true"
	gitCommand         = "git rev-parse --is-inside-work-tree && git log -1 --format=%H"
	baseCommand        = `git rev-parse --verify "$HARNESS_BASE"`
)

// Input is what the preflight checks.
type Input struct {
	// Sandbox is why the job's sandbox cannot start; nil when it started. When set, no command runs.
	Sandbox error
	// Exec runs one command through a call's shell prefix, in the job's sandbox, and returns its combined
	// output. Nil when the sandbox cannot start.
	Exec func(ctx context.Context, command string) (string, error)
	// Base is the run's base branch; empty when the run has none.
	Base string
	// Checks are the checks of the loaded project.yaml.
	Checks []string
	// Subagents are the subagents of the run's delegation plan; none when it does not delegate.
	Subagents []agent.Subagent
	// Limit bounds the whole preflight; Limit when zero.
	Limit time.Duration
}

// Result is the outcome of one check.
type Result struct {
	Check  string
	Status Status
	// Reason says why a check failed or was skipped, or what a check that passed did not check.
	Reason string
	// Output is what a failed check's command printed.
	Output string
}

// Report is the outcome of a preflight.
type Report struct {
	// Results holds one result per check, in the order of Checks.
	Results  []Result
	Duration time.Duration
	// sandbox is the sandbox error of the input, returned by Err as it is.
	sandbox error
}

// Failed is the failed check; nil when none failed.
func (r Report) Failed() *Result {
	for i := range r.Results {
		if r.Results[i].Status == Failed {
			return &r.Results[i]
		}
	}
	return nil
}

// Err is nil when no check failed. A sandbox that cannot start gives its own error, unchanged, so the
// failure says what it always said (EC-5); any other failure gives an *Error.
func (r Report) Err() error {
	f := r.Failed()
	switch {
	case f == nil:
		return nil
	case f.Check == CheckSandbox && r.sandbox != nil:
		return r.sandbox
	}
	return &Error{Check: f.Check, Reason: f.Reason, Excerpt: Excerpt(f.Output), Owner: Owner(f.Check)}
}

// Error is a failed preflight. It matches agent.ErrCannotStart: the agent cannot start, and a retry
// fails the same way until the cause is removed.
type Error struct {
	// Check is the check that failed.
	Check string
	// Reason says why, in one line, without the output.
	Reason string
	// Excerpt is the last ExcerptLines lines of the check's output.
	Excerpt string
	// Owner says who can fix it.
	Owner string
}

func (e *Error) Error() string {
	return fmt.Sprintf("the preflight check %s failed: %s", e.Check, e.Reason)
}

// Is matches agent.ErrCannotStart.
func (e *Error) Is(target error) bool { return target == agent.ErrCannotStart }

// Owner says who can fix a failed check (A-13): the repository for its checks and its base, the
// harness maintainers or the runner's administrator for the rest.
func Owner(check string) string {
	switch check {
	case CheckChecks:
		return "The repository can fix it: the `checks` of its `.ai-harness/project.yaml`, its `runners.agent.setup`, or its runner image."
	case CheckBase:
		return "The base branch was deleted or was not fetched: restore it, or give the work a base branch that exists."
	}
	return "The harness maintainers or the runner's administrator can fix it: report this to them."
}

// Excerpt is the last ExcerptLines lines of out, without its trailing blank lines.
func Excerpt(out string) string {
	lines := strings.Split(strings.TrimRight(out, "\n\r\t "), "\n")
	if len(lines) > ExcerptLines {
		lines = lines[len(lines)-ExcerptLines:]
	}
	return strings.Join(lines, "\n")
}

// Run runs the checks in the order of Checks and stops at the first failure: the later checks are
// skipped. It ends within in.Limit: a check still running then fails, named.
func Run(ctx context.Context, in Input) Report {
	start := time.Now()
	limit := in.Limit
	if limit <= 0 {
		limit = Limit
	}
	ctx, cancel := context.WithTimeoutCause(ctx, limit, errLimit)
	defer cancel()
	r := &runner{in: in, limit: limit}
	steps := []struct {
		name string
		run  func(context.Context) Result
	}{
		{CheckSandbox, r.sandbox},
		{CheckShellPrefix, r.shellPrefix},
		{CheckGit, r.git},
		{CheckBase, r.base},
		{CheckChecks, r.checks},
		{CheckSubagents, r.subagents},
	}
	rep := Report{sandbox: in.Sandbox}
	failed := ""
	for _, s := range steps {
		if failed != "" {
			rep.Results = append(rep.Results, Result{Check: s.name, Status: Skipped, Reason: skipAfter(failed)})
			continue
		}
		res := s.run(ctx)
		res.Check = s.name
		if res.Status == Failed {
			failed = s.name
		}
		rep.Results = append(rep.Results, res)
	}
	rep.Duration = time.Since(start)
	return rep
}

// errLimit is the cause of the preflight's own time limit, told apart from the end of the caller's
// context (the job's deadline).
var errLimit = errors.New("the preflight's time limit")

// skipAfter is why a check is skipped after the check failed failed.
func skipAfter(failed string) string {
	if failed == CheckSandbox {
		return "the sandbox cannot start"
	}
	return "the check " + failed + " failed"
}

type runner struct {
	in    Input
	limit time.Duration
}

func (r *runner) sandbox(context.Context) Result {
	switch {
	case r.in.Sandbox != nil:
		// The sandbox's own error, without the start error's wrapping, which only repeats it.
		cause := r.in.Sandbox
		if se := (*agent.StartError)(nil); errors.As(cause, &se) && se.Err != nil {
			cause = se.Err
		}
		return Result{Status: Failed, Reason: cause.Error()}
	case r.in.Exec == nil:
		return Result{Status: Failed, Reason: "no shell prefix to run commands in the sandbox"}
	}
	return Result{Status: Passed}
}

func (r *runner) shellPrefix(ctx context.Context) Result {
	out, err := r.exec(ctx, shellPrefixCommand)
	if err != nil {
		return r.failed(ctx, out, err, "the shell prefix cannot run `true`")
	}
	return Result{Status: Passed}
}

func (r *runner) git(ctx context.Context) Result {
	out, err := r.exec(ctx, gitCommand)
	if err != nil {
		return r.failed(ctx, out, err, "git does not work in the checkout")
	}
	return Result{Status: Passed}
}

func (r *runner) base(ctx context.Context) Result {
	if r.in.Base == "" {
		return Result{Status: Skipped, Reason: "the run has no base"}
	}
	out, err := r.exec(ctx, baseCommand)
	if err != nil {
		return r.failed(ctx, out, err, fmt.Sprintf("the run's base origin/%s does not resolve in the checkout", r.in.Base))
	}
	return Result{Status: Passed}
}

func (r *runner) checks(ctx context.Context) Result {
	if len(r.in.Checks) == 0 {
		return Result{Status: Skipped, Reason: "the project has no checks"}
	}
	var words []string
	byWord := map[string][]string{}
	var unchecked []string
	for _, c := range r.in.Checks {
		w, why := FirstWord(c)
		if why != "" {
			unchecked = append(unchecked, fmt.Sprintf("`%s` (%s)", c, why))
			continue
		}
		if _, ok := byWord[w]; !ok {
			words = append(words, w)
		}
		byWord[w] = append(byWord[w], c)
	}
	note := ""
	if len(unchecked) > 0 {
		note = "not checked: " + strings.Join(unchecked, ", ")
	}
	if len(words) == 0 {
		return Result{Status: Skipped, Reason: note}
	}
	out, err := r.exec(ctx, resolveCommand(words))
	if err == nil {
		return Result{Status: Passed, Reason: note}
	}
	var missing []string
	for _, line := range strings.Split(out, "\n") {
		if w, ok := strings.CutPrefix(line, notFound); ok {
			for _, c := range byWord[w] {
				missing = append(missing, fmt.Sprintf("`%s`: `%s` is not found in the sandbox", c, w))
			}
		}
	}
	if len(missing) == 0 || ctx.Err() != nil {
		return r.failed(ctx, out, err, "the first words of the project's checks could not be looked up")
	}
	return Result{Status: Failed, Reason: strings.Join(missing, "; "), Output: out}
}

// notFound starts each line of resolveCommand's output that names a word not found.
const notFound = "not found: "

// resolveCommand looks each word up with `command -v` in the sandbox's shell (A-15), prints a line for
// each word not found, and fails when one is not.
func resolveCommand(words []string) string {
	var b strings.Builder
	b.WriteString("m=0")
	for _, w := range words {
		fmt.Fprintf(&b, "; command -v %s >/dev/null 2>&1 || { echo %s; m=1; }", shellQuote(w), shellQuote(notFound+w))
	}
	b.WriteString("; exit $m")
	return b.String()
}

func (r *runner) subagents(context.Context) Result {
	if len(r.in.Subagents) == 0 {
		return Result{Status: Skipped, Reason: "the run does not delegate"}
	}
	var none []string
	for _, s := range r.in.Subagents {
		if !s.Resolves() {
			none = append(none, s.Name)
		}
	}
	if len(none) > 0 {
		return Result{Status: Failed, Reason: "the subagent " + strings.Join(none, ", ") + " resolves to no tool"}
	}
	return Result{Status: Passed}
}

// exec runs command through in.Exec, and returns when ctx ends even if Exec does not.
func (r *runner) exec(ctx context.Context, command string) (string, error) {
	type outcome struct {
		out string
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		out, err := r.in.Exec(ctx, command)
		done <- outcome{out, err}
	}()
	select {
	case o := <-done:
		return o.out, o.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// failed is the result of a check whose command failed with out and err: reason, or the time limit
// when the preflight ran out of time.
func (r *runner) failed(ctx context.Context, out string, err error, reason string) Result {
	switch {
	case errors.Is(context.Cause(ctx), errLimit):
		return Result{Status: Failed, Reason: fmt.Sprintf("the preflight did not end within %s; this check was still running", r.limit), Output: out}
	case ctx.Err() != nil:
		// The caller's context ended first: the job's time ran out, or the job was stopped.
		return Result{Status: Failed, Reason: "the job's time ran out during the preflight; this check was still running", Output: out}
	}
	if out == "" {
		out = err.Error()
	}
	return Result{Status: Failed, Reason: reason, Output: out}
}

// FirstWord is the word a check command runs, after its leading NAME=value assignments (EC-4), cut at
// the first shell operator; why is set when the command is not checked (EC-14): its word holds a `/`, a
// `$`, a quote or a backslash, starts with `(` or `{`, or there is none.
func FirstWord(command string) (word, why string) {
	fields := strings.Fields(command)
	i := 0
	for i < len(fields) && isAssignment(fields[i]) {
		i++
	}
	if i == len(fields) {
		return "", "no command after the assignments"
	}
	word = fields[i]
	if j := strings.IndexAny(word, ";|&<>"); j >= 0 {
		word = word[:j]
	}
	switch {
	case word == "":
		return "", "it starts with a shell operator"
	case strings.HasPrefix(word, "(") || strings.HasPrefix(word, "{"):
		return "", "it starts a subshell or a group"
	case strings.Contains(word, "/"):
		return "", "its first word is a path"
	case strings.ContainsAny(word, "$`"):
		return "", "its first word is expanded by the shell"
	case strings.ContainsAny(word, `'"\`):
		return "", "its first word is quoted"
	}
	return word, ""
}

// isAssignment reports whether a word is a NAME=value assignment.
func isAssignment(w string) bool {
	name, _, ok := strings.Cut(w, "=")
	if !ok || name == "" {
		return false
	}
	for i, c := range name {
		switch {
		case c == '_', c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case i > 0 && c >= '0' && c <= '9':
		default:
			return false
		}
	}
	return true
}

// shellQuote quotes s for sh.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
