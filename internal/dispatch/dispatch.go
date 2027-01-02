// Package dispatch handles `/ai` commands written in issue comments. A run looks at the issue's
// whole comment thread and answers every command that has no reply yet (spike F1: events
// coalesce, so the triggering event alone is not enough). Only collaborators with write access can
// command agents (spike F3).
package dispatch

import (
	"context"
	"errors"
	"fmt"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/memwatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/preflight"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// MaxPerRun bounds the commands one run answers, so a burst cannot hold a runner for long.
const MaxPerRun = 3

const (
	labelWorking = "ai/working"
	labelFailed  = "ai/failed"
	agentPrefix  = "ai/"
)

var (
	commandLine = regexp.MustCompile(`^/ai\s+([a-z][a-z-]*)\b\s*([\s\S]*)$`)
	replyMarker = regexp.MustCompile(`<!-- ai-harness:reply-to=(\d+) -->`)
)

// Command is an `/ai <verb> <args>` comment.
type Command struct {
	CommentID int64
	Author    string
	Verb      string
	Args      string
	// Override is the model, effort and budget the command's flags ask for; handle reads them off Args.
	Override Override
	// Number is the issue or pull request the command is on; handle sets it.
	Number int64
	// Line is the line comment the command was written in; nil for a command in the conversation.
	// CommentID is then the line comment's id, which is in a sequence of its own.
	Line *forge.LineComment
	// resume is the tag of the claim of a deferred command run again (resumeTagFmt), "" otherwise. The
	// replies of that run carry it after the command's marker, so it stays through their edits.
	resume string
	// auto is set when the engine, not a person, asked for the run (#569): the automatic
	// `/ai resolve-conflicts` under `auto`. Author and CommentID are then empty.
	auto *autoTrigger
}

// marker tags the replies to this command: a line comment's id may equal a conversation comment's,
// so the two have different markers. A deferred command run again adds its resume tag. An automatic
// run's first claim carries its record (TD-4 of #569), and a resumed one only its resume tag: the
// record stays in the deferral comment.
func (c Command) marker() string {
	if c.auto != nil {
		if c.resume != "" {
			return c.resume
		}
		return c.auto.record()
	}
	m := Marker(c.CommentID)
	if c.Line != nil {
		m = LineMarker(c.CommentID)
	}
	if c.resume != "" {
		m += "\n" + c.resume
	}
	return m
}

// ParseCommand reads a comment body. Only comments that start with `/ai` are commands.
func ParseCommand(body string) (verb, args string, ok bool) {
	m := commandLine.FindStringSubmatch(strings.TrimSpace(body))
	if m == nil {
		return "", "", false
	}
	return m[1], strings.TrimSpace(m[2]), true
}

// Marker tags a harness comment as the reply to a command comment.
func Marker(commentID int64) string {
	return "<!-- ai-harness:reply-to=" + strconv.FormatInt(commentID, 10) + " -->"
}

// Forge is what dispatch needs of the repository: everything but its boards, which board sync
// keeps.
type Forge interface {
	forge.Issues
	forge.Comments
	forge.Labels
	forge.PullRequests
	forge.LineComments
	forge.Access
	forge.Parts
	forge.Files
	forge.Attachments
	forge.Branches
	forge.Runs
	forge.CI
}

// Service answers commands on one repository.
type Service struct {
	T      Forge
	Agents agent.Config
	Runner agent.Runner
	// Bot is the login of the harness account; its comments are replies, never commands.
	Bot string
	// Mocks publishes interface mock-ups; nil when no store is configured.
	Mocks Mocks
	// Repo is owner/name, Dir the checkout the agent works in, RunURL the link to this run's log.
	Repo, Dir, RunURL string
	// RunID is the id of the CI run (GITHUB_RUN_ID), which the run ids of usage records start with.
	RunID string
	// AllowedUsers may command agents in addition to the repository owner. Set it from an Actions
	// variable, which only repository admins can change.
	AllowedUsers []string
	// States runs the agents of workflow states; nil in repositories that are not onboarded.
	States *StateRunner
	// Work is the checkout `/ai ask` fetches a pull request's branch into. Unlike States it is set
	// in every repository; when nil, States.Work is used if there is one.
	Work Workspace
	// Merges merges a part's pull request into its parent branch under `auto` (MergeReady, #695). It is
	// kept apart from T, so that nothing else can merge; only cmd/harness sets it, and without it nothing
	// merges.
	Merges forge.Merges
	// Reruns starts a CI that was cancelled or lost its runner again under `auto` (StartCIReruns, #822, #823).
	// It is kept apart from T, so that no agent job can ask for a rerun: only the reconcile's wiring in
	// cmd/harness sets it. It also tells the facts that the job is the reconcile, where a kill switch that is not
	// known holds the rerun (planRerun).
	Reruns forge.Reruns
	// Copy gets a working copy of its own, apart from the agents' checkout, for MergeReady: to read what
	// an approval covers, and to merge the parent branch into the other parts.
	Copy OpenCopy
	// Paused is the global kill switch (the HARNESS_PAUSED Actions variable, set on the repository
	// or its organisation): no agent starts, and commands other than `/ai stop` are declined.
	Paused bool
	// KillSwitch is what this job knows of the same variable, for the expected next step of a ticket, which
	// names it only when it is on (holds.go). It holds nothing by itself.
	KillSwitch KillSwitch
	Log        *slog.Logger
	// TempDir is where a run writes the full texts of its tasks' cut parts (#466), or /tmp when it lies
	// inside Dir; the system's temporary directory when empty.
	TempDir string
	// Deadline is when the agents job's time is out (the zero time: no limit): no agent call or check
	// runs past it, and none starts after it. JobTimeout is the job's own limit, named in reports. Now
	// is the clock, time.Now when nil.
	Deadline   time.Time
	JobTimeout time.Duration
	Now        func() time.Time
	// MemoryLimit is the job's memory limit in bytes, which the whole job shares (#815); 0 when it has
	// none or it is not known.
	MemoryLimit int64
	// Wait waits for d or until ctx is done: between two reads of a pull request's unknown merge state
	// (#571). A timer when nil.
	Wait func(ctx context.Context, d time.Duration) error
	// LabelJobs tells whether the platform starts a job for the bot's label changes (Gitea does,
	// GitHub does not). It words the note of an agent that an engine-made move did not start in this job
	// (TD-1, A-16): that job runs it, or a person comments `/ai retry`. It also decides which job resolves
	// a conflict or starts a waiting part after the engine's merge of a part.
	LabelJobs bool
	// NoAgentsJob says that this job is no agents job, such as the reconcile: an agent that is due starts
	// only in another one (TurnFacts).
	NoAgentsJob bool
	// Preflight checks a run's environment before its first agent call, with no Claude call (#474); nil
	// skips the gate. cmd/harness fills it from the job's sandbox and the loaded project.yaml.
	Preflight Preflight
	// TextProbe checks, before an agent call that relies on full texts, that each of paths is readable
	// inside the job's sandbox, through the shell prefix a call of req gets (#548, FR-4). It returns the
	// first path that is not, or an error when the probe itself could not run. Nil when the job's calls
	// run without a sandbox (EC-5); its outcome is never cached.
	TextProbe func(ctx context.Context, req agent.Request, paths []string) (unreadable string, err error)
	// Memory is where the memory of the job is read while an agent call or a check runs (#816); nil measures
	// nothing. memoryEvery is the time between two samples, memwatch.Every when 0 (a test's).
	Memory      memwatch.Source
	memoryEvery time.Duration
	// EnsureVersionLabels creates the labels of a workflow version that the repository lacks, before
	// `/ai migrate` moves a ticket to it (boardsync.Service.EnsureVersionLabels, which cmd/harness gives
	// it). Nil creates none, and a move to a version without its labels then fails.
	EnsureVersionLabels func(ctx context.Context, ref workflow.Ref) error
	// EnsureAgentLabel creates an `ai/…` label the repository lacks, before the queue pass adds it
	// (boardsync.Service.EnsureAgentLabel). Nil creates none.
	EnsureAgentLabel func(ctx context.Context, name string) error
	// queueHook, when set, is called before some steps of the queue pass (a test's hook).
	queueHook func(step string)
	// Step is told the name of each step of a dispatch as it starts; nil tells nobody. NewPlan sets it,
	// to say which step is due.
	Step func(name string)

	// preflights holds the preflight outcomes of this job, by run base and subagent definitions (FR-12).
	preflights map[preflightKey]preflight.Report
	// opened holds the parts this job opened (fix parts) or moved (`/ai start` on a split ticket);
	// RunOpened runs their state agents (TD-2).
	opened []openedPart
	// ran holds the tickets whose agent ran in this job since MergeReady last checked them (mergeRan).
	ran []int64
	// mergedNow holds the parts whose pull request MergeReadyParts found merged in this pass, and noAgents
	// tells that this job runs no agent: the reconcile (StartWaitingParts).
	mergedNow []int64
	noAgents  bool
	// waited holds the tickets that are not parts that a start of this job left waiting for open
	// blockers; RunOpened reads their blockers again (recheckWaiting, NFR-1 of #490).
	waited []int64
	// gateRead is set once the gate has read the repository's deferred tickets, and gateUntil is the
	// latest pending reset time it knows of: no agent starts before it (gate).
	gateRead  bool
	gateUntil time.Time
	// undeferred holds the tickets this job took ai/deferred off (setAgentLabel), whose deferral the
	// gate's listing may miss: held reads each one's comments once, and no other ticket's (NFR-2).
	undeferred map[int64]bool
	// retried holds the tickets whose deferred run `/ai retry` asked for in this job: their runs pass
	// the gate (FR-11), and a deferred command of theirs runs now (resumeCommands).
	retried map[int64]bool
	// changedTickets holds the tickets whose state, ai/* label or block this job wrote (SettleTickets).
	changedTickets map[int64]bool
	// answers holds the answer on who acts next of the last sync of each ticket, for the block of the comment
	// that follows it (NextActions.Answers). A change of the ticket takes its answer out.
	answers map[int64]nextactions.Answer
	// holds are the tickets whose ai/working this job's run set. released holds those it took the label off
	// where no job starts for that, and heldCommands those with a deferred command due: RunOpened starts what
	// they held (release). heldLogged are the held runs logged so far (logHeld).
	holds        map[int64]*workHold
	released     map[int64]bool
	heldCommands []int64
	heldLogged   map[string]bool
	// handedOver holds the tickets whose run the job deadline stopped in this job and the next job continues
	// (handToNextJob): this job starts no agent of their state.
	handedOver map[int64]bool
	// trials holds whether each trial merge of this job conflicted, by the pull request and the tip of its
	// base (autoTrigger.record).
	trials map[string]bool
	// ciJudged is what the logs that this job read said of the failed CI of a ticket, and ciUnread the tickets
	// whose CI StartCIReruns could not read: no fix round starts there before the next reconcile (#823).
	ciJudged map[int64]ciJudged
	ciUnread map[int64]bool
}

// errAskBudget declines `--budget` on `/ai ask`: answers never stop at the ticket budget.
var errAskBudget = errors.New("`--budget` sets the budget a ticket's agents stop at, and `/ai ask` does not stop at it")

// pausedReply declines a command while the harness is paused.
const pausedReply = "⏸️ The harness is paused (the `HARNESS_PAUSED` Actions variable), so no agent starts. Post the command again once it is resumed."

// mayCommand decides whether a user may command agents: the repository owner and the allowed
// users always may. Anyone else needs write access, which only a bot with admin rights can look up
// (Gitea answers 403 otherwise); a lookup the bot is not allowed to make means no.
func (s *Service) mayCommand(ctx context.Context, user string) (bool, error) {
	for _, u := range s.AllowedUsers {
		if strings.EqualFold(strings.TrimSpace(u), user) {
			return true, nil
		}
	}
	return s.mayWrite(ctx, user)
}

// mayWrite tells whether a user has write access to the repository: its owner does; anyone else as
// the platform says, and a lookup the bot is not allowed to make means no.
func (s *Service) mayWrite(ctx context.Context, user string) (bool, error) {
	if owner, _, _ := strings.Cut(s.Repo, "/"); strings.EqualFold(user, owner) {
		return true, nil
	}
	p, err := s.T.Permission(ctx, user)
	if errors.Is(err, forge.ErrForbidden) {
		s.Log.Info("cannot look up the permission; add the user to HARNESS_ALLOWED_USERS to let them command agents", "user", user)
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("permission of %s: %w", user, err)
	}
	return forge.CanWrite(p), nil
}

// Pending returns the commands on an issue that have no reply yet, oldest first.
func Pending(comments []forge.Comment, bot string) []Command {
	answered := repliedTo(comments, bot)
	var out []Command
	for _, c := range comments {
		if c.Author == bot || answered[c.ID] {
			continue
		}
		if verb, args, ok := ParseCommand(c.Body); ok {
			out = append(out, Command{CommentID: c.ID, Author: c.Author, Verb: verb, Args: args})
		}
	}
	return out
}

// repliedTo returns the ids of the comments the bot replied to among comments.
func repliedTo(comments []forge.Comment, bot string) map[int64]bool {
	out := map[int64]bool{}
	for _, c := range comments {
		if c.Author != bot {
			continue
		}
		for _, m := range replyMarker.FindAllStringSubmatch(c.Body, -1) {
			id, _ := strconv.ParseInt(m[1], 10, 64)
			out[id] = true
		}
	}
	return out
}

// HandleIssue answers the pending commands of an issue, then runs again the deferred command that is
// due on it, or on a ticket `/ai retry` asked for (resumeCommands). It returns how many commands it
// answered.
func (s *Service) HandleIssue(ctx context.Context, number int64) (int, error) {
	s.enter(stepCommands)
	ctx, closeTexts := s.openTexts(ctx) // the full texts of every agent call it makes (#466)
	defer closeTexts()
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return 0, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	perms := map[string]bool{}
	handled := 0
	lines, err := s.pendingLines(ctx, number, comments)
	if err != nil {
		return 0, err
	}
	// The conversation's commands come first, then the line comments' ones, each oldest first: the
	// two have ids in different sequences on GitHub, so they have no common order.
	for _, cmd := range append(Pending(comments, s.Bot), lines...) {
		if handled == MaxPerRun {
			s.Log.Info("command limit reached; the rest waits for the next run", "issue", number)
			break
		}
		allowed, ok := perms[cmd.Author]
		if !ok {
			var err error
			if allowed, err = s.mayCommand(ctx, cmd.Author); err != nil {
				return handled, err
			}
			perms[cmd.Author] = allowed
		}
		if !allowed {
			s.Log.Info("ignoring command from a user without write access", "issue", number, "author", cmd.Author)
			continue
		}
		handle := s.handle
		if cmd.Line != nil {
			handle = s.handleLine
		} else if s.Paused && cmd.Verb != "stop" {
			handle = func(ctx context.Context, number int64, cmd Command) error {
				return s.refuse(ctx, number, cmd, pausedReply)
			}
		}
		if cmd.Line == nil {
			if answered, err := s.answeredSince(ctx, number, cmd); err != nil {
				return handled, err
			} else if answered {
				s.Log.Info("command not run: it has a reply since", "issue", number, "command", cmd.CommentID, "verb", cmd.Verb)
				continue
			}
		}
		if err := handle(ctx, number, cmd); err != nil {
			return handled, err
		}
		handled++
	}
	return handled, s.resumeCommands(ctx, number, comments)
}

func (s *Service) handle(ctx context.Context, number int64, cmd Command) error {
	cmd.Number = number
	if rounds, ok := roundsFlagIn(cmd.Args); ok && cmd.Verb != "retry" {
		// Only /ai retry takes it, whatever its value (FR-8): the commands that take no flags would
		// ignore it and act, and the others would refuse its value with another reason.
		s.Log.Info("review rounds refused", "issue", number, "rounds", rounds, "author", cmd.Author, "reason", errRoundsRetryOnly.Error())
		return s.refuse(ctx, number, cmd, fmt.Sprintf("%s, so nothing was done. %s", errRoundsRetryOnly, flagsHelp(s.Agents.Claude.Models)))
	}
	if startFlagIn(cmd.Args) && cmd.Verb != "approve" {
		// Likewise for `--start`, which only /ai approve takes (A-3 of #428).
		s.Log.Info("start flag refused", "issue", number, "verb", cmd.Verb, "author", cmd.Author)
		return s.refuse(ctx, number, cmd, fmt.Sprintf("%s, so nothing was done. %s", errStartApproveOnly, flagsHelp(s.Agents.Claude.Models)))
	}
	if autonomyFlagIn(cmd.Args) && !autonomyVerbs[cmd.Verb] {
		// Likewise for `--autonomy` (FR-19 of #430).
		s.Log.Info("involvement level refused", "issue", number, "verb", cmd.Verb, "author", cmd.Author)
		return s.refuse(ctx, number, cmd, fmt.Sprintf("%s, so nothing was done. %s", errAutonomyVerbs, flagsHelp(s.Agents.Claude.Models)))
	}
	if overridable[cmd.Verb] {
		o, rest, err := s.parseOverride(cmd.Args)
		switch {
		case err != nil:
		case o.Rounds > s.grantCeiling():
			err = fmt.Errorf("`--rounds`: %d is above %d, the most review rounds a command may grant here (`limits.max_review_rounds` in `.ai-harness/project.yaml`)", o.Rounds, s.grantCeiling())
		case o.Budget == 0:
		case cmd.Verb == "ask":
			err = errAskBudget
		default:
			err = s.checkBudget(o.Budget)
		}
		if err != nil {
			if o.Rounds > 0 {
				s.Log.Info("review rounds refused", "issue", number, "rounds", o.Rounds, "author", cmd.Author, "reason", err.Error())
			} else if rounds, ok := roundsFlagIn(cmd.Args); ok {
				// The flag parser refused the command, so only the raw value is known (NFR-6).
				s.Log.Info("review rounds refused", "issue", number, "rounds", rounds, "author", cmd.Author, "reason", err.Error())
			}
			return s.refuse(ctx, number, cmd, fmt.Sprintf("%s, so nothing was done. %s", err, flagsHelp(s.Agents.Claude.Models)))
		}
		cmd.Args, cmd.Override = rest, o
	}
	if cmd.Override.Autonomy != "" {
		if refused, err := s.setAutonomy(ctx, number, cmd); err != nil || refused {
			return err
		}
	}
	switch cmd.Verb {
	case "ask":
		if cmd.Args == "" {
			return s.refuse(ctx, number, cmd, "Ask a question after the command, for example `/ai ask where are workflows loaded?`")
		}
		return s.ask(ctx, number, cmd)
	case "fix":
		return s.fix(ctx, number, cmd)
	case "approve":
		return s.approve(ctx, number, cmd)
	case workflow.VerbStart, workflow.VerbDesign, workflow.VerbUX, workflow.VerbRefine, workflow.VerbReproduce, workflow.VerbBack:
		return s.move(ctx, number, cmd)
	case "resume":
		return s.resume(ctx, number, cmd)
	case "stop":
		return s.stop(ctx, number, cmd)
	case "retry":
		return s.retry(ctx, number, cmd)
	case "migrate":
		return s.migrate(ctx, number, cmd)
	case "apply-ci":
		return s.applyCI(ctx, number, cmd)
	case "dismiss-ci":
		return s.dismissCI(ctx, number, cmd)
	case verbTestsRun, verbDismissTests:
		return s.recordTests(ctx, number, cmd)
	case "resolve-conflicts":
		return s.resolveConflicts(ctx, number, cmd)
	default:
		return s.refuse(ctx, number, cmd, fmt.Sprintf("`/ai %s` is not a command. Available: %s.", cmd.Verb, commandList))
	}
}

// commandList is the help line of unknown commands.
const commandList = "`/ai ask <question>`, `/ai fix <what to change>`, `/ai approve`, `/ai start`, `/ai design`, `/ai ux`, `/ai refine`, `/ai reproduce`, `/ai back`, `/ai retry`, `/ai stop`, `/ai resume`, `/ai migrate <workflow>@<version>`, `/ai apply-ci <digest>`, `/ai dismiss-ci <digest>`, `/ai tests-run <suite>`, `/ai dismiss-tests <suite> [reason]`, `/ai resolve-conflicts [guidance]`"

// commandVerbs are the verbs of the commands, as commandList names them.
var commandVerbs = []string{"ask", "fix", "approve", workflow.VerbStart, workflow.VerbDesign, workflow.VerbUX, workflow.VerbRefine, workflow.VerbReproduce, workflow.VerbBack,
	"retry", "stop", "resume", "migrate", "apply-ci", "dismiss-ci", verbTestsRun, verbDismissTests, "resolve-conflicts"}

// stop pauses the agents of a ticket: no agent starts while it has ai/paused, and a run already
// going stops before it pushes or posts (stateRun.checkStopped). On a pull request it pauses the
// ticket the pull request implements.
func (s *Service) stop(ctx context.Context, number int64, cmd Command) error {
	ticket, err := s.Ticket(ctx, number)
	if err != nil {
		ticket = number
	}
	s.setAgentLabel(ctx, ticket, labelPaused)
	where := "this ticket"
	if ticket != number {
		where = fmt.Sprintf("ticket #%d", ticket)
	}
	return s.replyNext(ctx, number, cmd, fmt.Sprintf("⏸️ Paused %s (`ai/paused`): no agent starts on it, and a run already going stops before it pushes or posts. Comment `/ai resume` to resume.", where), ticket, false)
}

func (s *Service) ask(ctx context.Context, number int64, cmd Command) error {
	a, err := s.Agents.Agent("assistant")
	if err != nil {
		return err
	}
	a = cmd.Override.apply(a)
	claim, won, err := s.claim(ctx, number, cmd, a)
	if err != nil || !won {
		return err
	}
	return s.answer(ctx, number, cmd, a, claim, nil)
}

// answer runs agent a on the `/ai ask` cmd on issue or pull request number, whose claim is posted, and
// replaces the claim with the answer. The issue's ai/* label is put back: restore when it is set (a
// deferred command run again, FR-29), else the failed or needs-input label the issue has now.
func (s *Service) answer(ctx context.Context, number int64, cmd Command, a agent.Agent, claim forge.Comment, restore *string) error {
	if s.jobOver() {
		s.logJobStop("command not started: the job's time ran out", number, a.Name)
		if restore != nil {
			// A deferred question run again: its claim used up the deferral, and the wake took ai/deferred
			// off the issue, so the command ends here and puts back its label (FR-29).
			s.setAgentLabel(ctx, number, *restore)
		}
		return s.T.EditComment(ctx, claim.ID, replyBody(cmd, refusal(s.jobRefuseMessage(a.Name))))
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		return fmt.Errorf("get issue #%d: %w", number, err)
	}
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return fmt.Errorf("list comments of #%d: %w", number, err)
	}
	// An answer leaves the ticket's agent state as it found it: failed, needs-input and deferred stay.
	keep := keptLabel(is)
	if restore != nil {
		keep = *restore
	}
	pr, onPull, err := s.openPull(ctx, is)
	if err != nil {
		return err
	}
	other, err := s.otherWorks(ctx, is, claim.ID)
	if err != nil {
		return err
	}
	// Beside the run of another job, the answer changes no label (FR-8 of #743), even when that run ends first.
	mine := !other && s.setAgentLabel(ctx, number, labelWorking)
	if mine {
		s.hold(is, comments, claim.ID, false)
	}
	t := AskTask(s.Repo, is, comments, cmd)
	if onPull {
		ctx = WithBase(ctx, pr.Base)
		t = AskPullTask(s.Repo, s.pullContext(ctx, pr), comments, cmd)
	}
	g := s.commandGate(func(ctx context.Context) int64 { return s.askUsage(ctx, is, pr, claim.ID, false).ticket })
	res, runErr := s.runAgent(ctx, number, a, t, g, "")
	s.logMemory(number, a.Name, g)
	if onPull {
		s.discardPull(ctx, number)
	}
	if lim, ok := agent.UsageLimit(runErr); ok {
		if !mine { // what the other run left, when it ended since
			if is, err = s.T.GetIssue(ctx, number); err != nil {
				return fmt.Errorf("get issue #%d: %w", number, err)
			}
			keep = keptLabel(is)
		}
		return s.askLimited(ctx, is, pr, cmd, a, claim.ID, g, res, lim, runErr, keep)
	}
	if runErr != nil {
		s.Log.Error("agent run failed", "issue", number, "agent", a.Name, "error", runErr)
		if keep == "" {
			keep = labelFailed
		}
		if mine {
			s.setAgentLabel(ctx, number, keep)
		}
		body := fmt.Sprintf("**ai-harness**: the `%s` agent could not answer: %s\n\n%s\n\n%s",
			a.Name, oneLine(runErr.Error()), askRetryLine(runErr, s.RunURL), s.closing(s.askUsage(ctx, is, pr, claim.ID, false).failedWith(g, runErr), a, res, usage.Failed))
		return s.postAnswer(ctx, number, claim.ID, replyBody(cmd, body))
	}
	if mine {
		s.setAgentLabel(ctx, number, keep)
	}
	return s.postAnswer(ctx, number, claim.ID, replyBody(cmd, fmt.Sprintf("%s\n\n%s", strings.TrimSpace(res.Text), s.closing(s.askUsage(ctx, is, pr, claim.ID, false).measuredBy(g), a, res, usage.OK))))
}

// keptLabel is the ai/* label a question on is puts back once it is answered, "" for none.
func keptLabel(is forge.Issue) string {
	for _, l := range []string{labelFailed, labelNeedsInput, labelDeferred} {
		if nextactions.BeforeQueue(is).HasLabel(l) {
			return l
		}
	}
	return ""
}

// askLimited ends an `/ai ask` the usage limit stopped, or the gate held, and puts back the label keep.
// On an issue with no pending deferral it is deferred (FR-6): the issue gets ai/deferred, and the
// reply carries the deferral marker, so the question is answered once the limit resets. On a pull
// request, or an issue that already waits for a reset (TD-2), the reply gives the reset time and asks
// to post the question again after it (FR-22). Only the deferral records the reset time (TD-3).
func (s *Service) askLimited(ctx context.Context, is forge.Issue, pr forge.PullRequest, cmd Command, a agent.Agent, claim int64, g *resumeGate, res agent.Result, lim *agent.UsageLimitError, runErr error, keep string) error {
	number := is.Number
	u := s.askUsage(ctx, is, pr, claim, false).measuredBy(g)
	waiting := false
	if !is.IsPull {
		entry, ok, w := s.commandDeferral(ctx, is)
		waiting = w
		if ok {
			body := s.deferralBody(a.Name, lim)
			if limitSpent(lim, res) {
				body += "\n\n" + s.closingUntil(u, a, res, usage.Failed, lim.ResetAt)
			}
			s.deferTicket(ctx, number, lim)
			return s.postAnswer(ctx, number, claim, replyBody(cmd, body)+"\n"+commandDeferralMarker(lim, cmd, entry, keep))
		}
	}
	s.Log.Warn("command stopped by the usage limit", "issue", number, "agent", a.Name, "until", lim.ResetAt.UTC().Format(time.RFC3339), "gated", lim.Gated)
	s.setAgentLabel(ctx, number, keep)
	body := limitReply(a.Name, cmd.Verb, lim, waiting)
	if limitSpent(lim, res) {
		body += "\n\n" + s.closing(u.failedWith(g, runErr), a, res, usage.Failed)
	}
	return s.postAnswer(ctx, number, claim, replyBody(cmd, body))
}

// postAnswer replaces the claim of an `/ai ask` on issue or pull request number with its answer,
// then refreshes the cost section of the ticket it counts for.
func (s *Service) postAnswer(ctx context.Context, number, claim int64, body string) error {
	if err := s.T.EditComment(ctx, claim, body); err != nil {
		return err
	}
	s.settleNeedsYou(ctx, number) // the answer cleared ai/working
	s.afterReport(ctx, number, body)
	return nil
}

// claim posts the placeholder reply that the answer later replaces. Two runs may see the same
// command pending; after posting, a run re-reads the thread and keeps going only if its claim is
// the oldest one for that command. Otherwise it deletes its claim and leaves the command to the
// other run.
func (s *Service) claim(ctx context.Context, number int64, cmd Command, a agent.Agent) (forge.Comment, bool, error) {
	return s.claimReply(ctx, number, cmd, replyBody(cmd, fmt.Sprintf("⏳ The `%s` agent is on it. This comment will be replaced by the answer. [Run log](%s)\n\n%s", a.Name, s.RunURL, s.claimDetails(a, commandAfterCancel(cmd.Verb)))))
}

// claimReply posts body, which must carry the command's marker, as the command's placeholder reply,
// and keeps it only if it is the oldest reply to the command (see claim).
func (s *Service) claimReply(ctx context.Context, number int64, cmd Command, body string) (forge.Comment, bool, error) {
	mine, err := s.T.Comment(ctx, number, body)
	if err != nil {
		return forge.Comment{}, false, fmt.Errorf("claim command %d: %w", cmd.CommentID, err)
	}
	older, err := s.olderReply(ctx, number, cmd, mine.ID)
	if err != nil {
		return forge.Comment{}, false, err
	}
	if older {
		s.Log.Info("another run claimed the command first", "issue", number, "command", cmd.CommentID)
		return mine, false, s.T.DeleteComment(ctx, mine.ID)
	}
	return mine, true, nil
}

// olderReply reports whether the thread holds a reply to the command that is older than the one
// with the given id.
func (s *Service) olderReply(ctx context.Context, number int64, cmd Command, id int64) (bool, error) {
	comments, err := s.T.ListComments(ctx, number)
	if err != nil {
		return false, fmt.Errorf("list comments of #%d: %w", number, err)
	}
	marker := cmd.marker()
	for _, c := range comments {
		if c.Author == s.Bot && c.ID < id && strings.Contains(c.Body, marker) {
			return true, nil
		}
	}
	return false, nil
}

func replyBody(cmd Command, body string) string {
	if cmd.auto != nil {
		return cmd.auto.line() + "\n\n" + body + "\n\n" + cmd.marker()
	}
	quote := "> @" + cmd.Author + ": " + neutralise(firstLine("/ai "+cmd.Verb+" "+cmd.Args))
	return quote + "\n\n" + body + "\n\n" + cmd.marker()
}

// setAgentLabel puts one ai/* label on the issue, or clears them when name is empty. The ai/*
// labels are one exclusive scope, so it leaves a paused issue alone: only a human unpauses. Label
// problems are logged and never fail the run: the answer matters more than the badge. A label that settles
// who has to act brings needs/you in line at once; clearing the label does not, since the engine may still
// move the ticket.
//
// ai/working of another job's run stays until that run ends: only `/ai stop` replaces it here. Any label but
// ai/working ends this job's own hold of the ticket (release). For ai/working, mine tells whether this job's
// run holds it now: not when another run does, when the ticket is paused, or when it could not be set.
func (s *Service) setAgentLabel(ctx context.Context, number int64, name string) (mine bool) {
	labels, err := s.T.ListLabels(ctx)
	if err != nil {
		s.Log.Warn("cannot list labels", "error", err)
		return false
	}
	is, err := s.T.GetIssue(ctx, number)
	if err != nil {
		s.Log.Warn("cannot read issue labels", "error", err)
		return false
	}
	if !is.HasLabel(labelWorking) {
		delete(s.holds, number) // `/ai stop` or the sweep took it off
	}
	if is.HasLabel(labelPaused) && name != labelPaused {
		return false
	}
	if name != labelPaused {
		if err := s.checkHold(ctx, is); err != nil {
			s.Log.Warn("ai/* label left alone: cannot tell whose ai/working is on", "issue", number, "label", name, "error", err)
			return false
		}
		if s.heldByOther(is) {
			s.Log.Debug("ai/* label left alone: another run works on the ticket", "issue", number, "label", name)
			return false
		}
	}
	var since int64 // the last add of ai/working before this run's
	if name == labelWorking && !is.HasLabel(labelWorking) {
		events, err := s.T.LabelEvents(ctx, number)
		if err != nil {
			s.Log.Warn("cannot add label: the label history cannot be read", "issue", number, "label", name, "error", err)
			return false
		}
		_, since = workingAdds(events, 0)
	}
	if name != labelWorking {
		defer s.release(is)
	}
	s.changed(number)
	for _, l := range labels {
		switch {
		case l.Name == name && !is.HasLabel(name):
			if err := s.T.AddIssueLabels(ctx, number, []string{l.Name}); err != nil {
				s.Log.Warn("cannot add label", "label", name, "error", err)
				continue
			}
			if name == labelWorking {
				s.hold(is, nil, 0, false) // the caller refines it with what it knows of its run
				s.holds[number].since = since
			}
			s.labelled(ctx, is, name)
		case l.Name != name && strings.HasPrefix(l.Name, agentPrefix) && is.HasLabel(l.Name):
			if err := s.T.RemoveIssueLabel(ctx, number, l.Name); err != nil {
				s.Log.Warn("cannot remove label", "label", l.Name, "error", err)
			} else if l.Name == labelDeferred {
				s.noteUndeferred(number)
			}
		}
	}
	return name == labelWorking && s.holds[number] != nil
}

// AskTask is the prompt the assistant receives: the ticket for context, then the question. Over the
// task limit, the earlier comments are cut first, then the ticket's body (A-1); the question is never
// cut.
func AskTask(repo string, is forge.Issue, comments []forge.Comment, cmd Command) task {
	return task{
		fixed(instructionsPart, "", fmt.Sprintf("You are answering a question asked on issue #%d of the repository %s. The repository is checked out in the current directory.\n\n", is.Number, repo)),
		clipped(ticketBodyPart, rankTicketBody, fmt.Sprintf("## Issue #%d: %s\n\n", is.Number, is.Title), taskDescription(is.Body), noLimit, "\n"),
		earlierComments(comments, cmd, "Earlier comments"),
		questionSection(cmd),
	}
}

// earlierComments is the part of an ask task that holds the comments before the command, as many as
// fit: a thread section, which fit shortens first (A-1). It renders as nothing when there are none.
func earlierComments(comments []forge.Comment, cmd Command, heading string) section {
	var entries []string
	for _, c := range comments {
		if c.ID == cmd.CommentID {
			break
		}
		entries = append(entries, fmt.Sprintf("**%s**: %s", c.Author, strings.TrimSpace(stripMarkers(nextactions.Strip(c.Body)))))
	}
	return threadOf(earlierCommentsPart, rankDiscussion, fmt.Sprintf("\n## %s\n\n", heading), entries, commentLimit, discussionLimit, "\n")
}

// questionSection is the question of an `/ai ask`, which is never cut (FR-5): a question too large
// for the task is refused, and the reply says to ask a shorter one (EC-3).
func questionSection(cmd Command) section {
	return fixed(questionPart, questionShorten, fmt.Sprintf("\n## Question from @%s\n\n%s\n", cmd.Author, cmd.Args))
}

// modelEffort words the model and effort of a run the same way in the placeholder and the footer.
func modelEffort(a agent.Agent) string {
	if a.Effort == "" {
		return a.Model
	}
	return a.Model + " · effort " + a.Effort
}

// placeholderLine is the line of a placeholder that names the run's agent, model and effort. It
// holds no cost, no run link in the footer's form and no usage record, so ParseRun and spentOn
// ignore it.
// It also says whether the run delegates, and to which model.
func (s *Service) placeholderLine(a agent.Agent) string {
	d := s.delegationFor(a)
	line := fmt.Sprintf("%s · %s · %s", a.Name, modelEffort(a), d)
	if d.On {
		line += fmt.Sprintf(" (M-2 %s)", d.M2)
	}
	return "<sub>" + line + "</sub>"
}

// modelsUsed names the models that did work in the run: the agent's own first, then the others the
// CLI reported (its subagents').
func modelsUsed(a agent.Agent, r agent.Result) string {
	models := []string{a.Model}
	for _, m := range r.Models {
		if !slices.Contains(models, m) {
			models = append(models, m)
		}
	}
	return strings.Join(models, ", ")
}

// footer closes a run's comment with what the run used and cost: the models that worked, whether it
// delegated, whether the repository's guidelines were in its prompt, how many times it resumed, and the
// cost and tokens of the whole run, every segment and subagent included. The usage records follow it
// (closing). Comments without a record are read from it (usage.Read), which depends on its start (the
// agent) and its end (the cost, the version and the run link): keep it as it is.
func footer(a agent.Agent, r agent.Result, runURL string) string {
	return footerNoted(a, r, runURL, "")
}

// footerNoted is footer with a note after the models and the effort, such as the size that chose the
// model (sizing.note); an empty note adds nothing.
func footerNoted(a agent.Agent, r agent.Result, runURL, note string) string {
	models := modelEffort(a)
	if used := modelsUsed(a, r); used != a.Model {
		models = strings.Replace(models, a.Model, used, 1)
	}
	if note != "" {
		models += " " + note
	}
	parts := []string{a.Name, models}
	if d := r.Delegation.String(); d != "" {
		parts = append(parts, d)
	}
	if a.Guidelines != "" {
		parts = append(parts, "repository guidelines")
	}
	if n := len(r.Segments); n > 0 {
		parts = append(parts, fmt.Sprintf("resumed ×%d", n))
	}
	parts = append(parts, fmt.Sprintf("%d turns", r.Turns), r.Duration.Round(1e9).String(),
		fmt.Sprintf("%d in / %d out tokens", r.InputTokens, r.OutputTokens), fmt.Sprintf("~$%.2f", r.CostUSD), version.Build(),
		fmt.Sprintf("[run](%s)", runURL))
	return "<sub>" + strings.Join(parts, " · ") + "</sub>"
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i] + " …"
	}
	return truncate(s, 200)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// truncate cuts s to at most n bytes, on a rune boundary, and marks the cut.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + " …"
}
