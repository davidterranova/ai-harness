package nextactions

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// What holds a ticket in review (#821). The rule on who acts next (turn.go) chooses one hold, which the
// expected next step words; the dispatch package reads the holds (Facts.Holds). All the texts of a kind are
// in holdTexts, and nowhere else (TD-4 of #810).

// HoldKind is a row of the blockers of #821, whatever the job, the run or the person it names: two holds of
// one kind on one head are the same hold.
type HoldKind string

// The kinds of hold, in the order the engine checks them. The last three are only waited for.
const (
	HoldPaused       HoldKind = "paused"
	HoldIgnoredAbove HoldKind = "ignored-above"
	HoldNoParent     HoldKind = "no-parent"
	HoldNoPull       HoldKind = "no-pull"
	HoldNotOurs      HoldKind = "not-ours"
	HoldDraft        HoldKind = "draft"
	HoldChanges      HoldKind = "changes"
	HoldPatch        HoldKind = "ci-patch"
	HoldSuite        HoldKind = "opt-in-suite"
	HoldConflict     HoldKind = "conflict"
	HoldMergeUnknown HoldKind = "merge-unknown"
	// HoldConflictUnconfirmed is a conflict the platform reports and the engine's trial merge does not find.
	HoldConflictUnconfirmed HoldKind = "conflict-unconfirmed"
	HoldCIRunning           HoldKind = "ci-running"
	HoldCIFailed            HoldKind = "ci-failed"
	// HoldCILost is a CI that failed only because its jobs lost their runner or its Docker daemon (#823).
	HoldCILost       HoldKind = "ci-lost"
	HoldCICancelled  HoldKind = "ci-cancelled"
	HoldCIOther      HoldKind = "ci-other"
	HoldRunsRefused  HoldKind = "runs-refused"
	HoldNotApproved  HoldKind = "not-approved"
	HoldMergeRefused HoldKind = "merge-refused"
	HoldReviewer     HoldKind = "reviewer-due"
	HoldParentUpdate HoldKind = "parent-update"
	HoldMergeDue     HoldKind = "merge-due"
)

// Hold is what holds a ticket in review. Its texts go into the block as they are: the dispatch package makes
// every name and link safe first (TD-11 of #810).
type Hold struct {
	Kind HoldKind
	// Pull is the pull request and Head the commit it holds; 0 and "" when there is none, or none is read.
	Pull int64
	Head string
	// Since is when it began: the platform's time, else the zero time until Answer.Dated sets it.
	Since time.Time
	// Link leads to what holds the ticket, in Markdown; "" for none.
	Link string
	// Waits says that the engine, CI or the platform goes on without a person.
	Waits bool
	Names HoldNames
}

// HoldNames are the names a hold cites; the ones its kind does not use are empty.
type HoldNames struct {
	// Workflow, Job and Result are those of a CI run.
	Workflow, Job, Result string
	// Person is the account that requests changes, and Branch the recorded parent branch.
	Person, Branch string
	// Digest is the one of a CI patch, "" for a patch too large to apply by command, and Suite the opt-in suite.
	Digest, Suite string
	// Why is the engine's own word for the condition, where a kind has several.
	Why string
	// Stopped is what does not go on while HARNESS_PAUSED pauses the harness: the kind of the hold that would
	// be waited for otherwise.
	Stopped HoldKind
}

// ErrUnsettled marks a fact that was read and settles nothing, such as a merge state the platform has not
// computed: whose turn it is stays unknown, but what holds the ticket is known.
var ErrUnsettled = errors.New("not settled yet")

// holdText is the wording of a kind: what holds the ticket, as the start of a sentence in lower case, then
// what a person does, or what goes on without one. A kind that is never a person's has no action, and one
// that is never waited for no wait nor check: check is what a person does when the wait lasts (#824). keys are
// the commands of the block the action names.
type holdText struct {
	cause  func(HoldNames) string
	action func(HoldNames) string
	wait   string
	check  string
	keys   []string
}

func words(s string) func(HoldNames) string { return func(HoldNames) string { return s } }

// of names the workflow of a CI run, and the job when one is known.
func (n HoldNames) of() string {
	if n.Job == "" {
		return fmt.Sprintf("workflow `%s`", n.Workflow)
	}
	return fmt.Sprintf("workflow `%s`, job `%s`", n.Workflow, n.Job)
}

var holdTexts = map[HoldKind]holdText{
	HoldPaused: {
		cause: func(n HoldNames) string {
			what := "the engine does not merge the pull request"
			switch n.Stopped {
			case HoldReviewer:
				what = "the reviewer, which is due, does not start"
			case HoldConflict:
				what = "no run resolves the conflict of the pull request with its base"
			case HoldCIFailed:
				what = "no fix round starts for the CI that failed"
			case HoldCICancelled:
				what = "the engine does not rerun the CI that was cancelled"
			case HoldCILost:
				what = "the engine does not rerun the CI job that lost its runner or its Docker daemon: " + n.of()
			}
			return "`HARNESS_PAUSED` pauses the harness, so " + what
		},
		action: func(n HoldNames) string {
			how := "or merge the pull request by hand"
			switch n.Stopped {
			case HoldReviewer: // clearing the variable is no event that starts it
				how = "then comment `/ai retry`, or merge the pull request by hand"
			case HoldConflict:
				how = "or resolve the conflict by hand"
			case HoldCIFailed:
				how = "or fix the cause by hand"
			case HoldCICancelled, HoldCILost:
				how = "or rerun the job by hand"
			}
			return "ask a maintainer to clear the variable, " + how
		},
	},
	HoldIgnoredAbove: {
		cause:  words("a ticket above this one has `harness/ignore`, so the engine does not merge the pull request"),
		action: words("remove the label there, or merge the pull request by hand"),
	},
	HoldNoParent: {
		cause:  func(n HoldNames) string { return "the engine has no parent branch to merge into: " + n.Why },
		action: words("check the parent branch of the split ticket, or merge the pull request by hand"),
	},
	HoldNoPull: {
		cause:  words("the ticket has no open pull request"),
		action: words("comment `/ai retry`, or open one"),
		keys:   []string{"retry"},
	},
	HoldNotOurs: {
		cause: func(n HoldNames) string { return "the engine does not merge this pull request: " + n.Why },
		action: func(n HoldNames) string {
			return fmt.Sprintf("set the recorded parent branch `%s` as its base, or merge it by hand", n.Branch)
		},
	},
	HoldDraft: {
		cause:  words("the pull request is a draft"),
		action: words("finish the work it lists, then mark it ready"),
	},
	HoldChanges: {
		cause: func(n HoldNames) string { return fmt.Sprintf("`%s` requests changes", n.Person) },
		action: func(n HoldNames) string {
			return fmt.Sprintf("comment `/ai fix`, or have `%s` approve or dismiss the review", n.Person)
		},
		keys: []string{"fix"},
	},
	HoldPatch: {
		cause: words("a CI patch waits for a person"),
		action: func(n HoldNames) string {
			if n.Digest == "" {
				return "apply it by hand, since it is too large to apply by command, or comment `/ai fix`"
			}
			return fmt.Sprintf("comment `/ai apply-ci %s`, or `/ai dismiss-ci %s <reason>`, on the pull request", n.Digest, n.Digest)
		},
	},
	HoldSuite: {
		cause: func(n HoldNames) string { return fmt.Sprintf("the opt-in suite `%s` is due", n.Suite) },
		action: func(n HoldNames) string {
			return fmt.Sprintf("run it, then comment `/ai tests-run %s`, or `/ai dismiss-tests %s <reason>`, on the pull request", n.Suite, n.Suite)
		},
	},
	HoldConflict: {
		cause:  words("the pull request conflicts with its base"),
		action: words("comment `/ai resolve-conflicts`"),
		wait:   "🤖 Under `auto`, the engine has the conflict resolved by itself.",
		check:  "check that an agents job runs for the ticket and that a runner is online, or comment `/ai resolve-conflicts`",
		keys:   []string{"resolve"},
	},
	HoldMergeUnknown: {
		cause: words("the platform has not computed yet whether the pull request merges"),
		wait:  "The next sync reads it again.",
		check: "open the pull request and check what its merge box says, push to its branch, which makes the platform check again, or merge it by hand",
	},
	HoldConflictUnconfirmed: {
		cause: words("the platform reports a conflict that the engine's trial merge does not find"),
		wait:  "The platform has to check again. If this lasts, push to the part's branch, which makes it check again, or merge the pull request by hand.",
		check: "push to the part's branch, which makes the platform check again, or merge the pull request by hand",
	},
	HoldCIRunning: {
		cause: func(n HoldNames) string {
			if n.Workflow == "" {
				return "CI has not started on the pull request"
			}
			return "CI runs: " + n.of()
		},
		wait:  "The next step comes once CI has ended.",
		check: "check the run, or why none started, and that a runner is online",
	},
	HoldCIFailed: {
		cause:  func(n HoldNames) string { return "CI failed: " + n.of() },
		action: words("comment `/ai fix`"),
		wait:   "🤖 Under `auto`, the engine starts a fix round at the next reconcile.",
		check:  "read in the log of the last reconcile why no fix round started, or comment `/ai fix`",
		keys:   []string{"fix"},
	},
	HoldCILost: {
		cause:  func(n HoldNames) string { return "a CI job lost its runner or its Docker daemon: " + n.of() },
		action: words("check the runner and its Docker daemon, then rerun the job. When the change is at fault, comment `/ai fix`"),
		wait:   "🤖 Under `auto`, the engine reruns it, once for each head.",
		check:  "read in the log of the last reconcile why it was not rerun, check the runner and its Docker daemon, or rerun the job by hand",
		keys:   []string{"fix"},
	},
	HoldCICancelled: {
		cause:  func(n HoldNames) string { return "CI was cancelled: " + n.of() },
		action: words("check the runner, then rerun the job"),
		wait:   "🤖 Under `auto`, the engine reruns it, once for each head.",
		check:  "read in the log of the last reconcile why it was not rerun, check that a runner is online, or rerun the job by hand",
	},
	HoldCIOther: {
		cause: func(n HoldNames) string { return fmt.Sprintf("CI ended with `%s`: %s", n.Result, n.of()) },
		action: func(n HoldNames) string {
			switch n.Result {
			case "startup_failure":
				return "open the run, and correct the workflow file"
			case "action_required":
				return "open the run, and approve it"
			}
			return "open the run, read its message, and lift the cause"
		},
	},
	HoldRunsRefused: {
		cause:  words("the engine may not read the Actions runs, so it cannot tell whether CI passed"),
		action: words("grant the permission that the comment names, or merge the pull request by hand"),
	},
	HoldNotApproved: {
		cause:  words("no approval of the reviewer covers the head"),
		action: words("comment `/ai retry`, or merge the pull request by hand"),
		keys:   []string{"retry"},
	},
	HoldMergeRefused: {
		cause:  words("the platform refused the engine's merge"),
		action: words("give the harness account the right to merge into that branch, or merge the pull request by hand"),
	},
	HoldReviewer: {
		cause:  words("the reviewer is due"),
		action: words("no job starts it by itself: comment `/ai retry`"),
		wait:   "It starts by itself.",
		check:  "check that an agents job runs for the ticket and that a runner is online, or comment `/ai retry`",
		keys:   []string{"retry"},
	},
	HoldParentUpdate: {
		cause: words("the parent branch moved, and an update of the part's branch is due"),
		wait:  "🤖 Under `auto`, the engine makes it by itself.",
		check: "read in the log of the last reconcile why it was not made, or merge the parent branch into the part's branch by hand",
	},
	HoldMergeDue: {
		cause: words("the merge is due"),
		wait:  "🤖 Under `auto`, the engine merges the pull request by itself at the next reconcile, which checks its conditions again.",
		check: "read in the log of the last reconcile what holds the merge, or merge the pull request by hand",
	},
}

// sinceFormat is a time as the block writes it, in UTC. The block holds no elapsed time (NFR-1 of #821).
const sinceFormat = "2006-01-02 15:04 UTC"

// step is the hold as the expected next step: it starts with "Wait" only when it goes on without a person.
func (h Hold) step() string {
	if h.Waits {
		return "Wait: " + h.what() + ". " + holdTexts[h.Kind].wait
	}
	return h.toDo(h.Action())
}

// Alert is the hold as the alert on a ticket it holds for long tells it (#824): what holds it, since when, its
// link, and what a person does, which for a hold that is waited for is to check why it lasts.
func (h Hold) Alert() string {
	if h.Waits {
		return h.toDo(holdTexts[h.Kind].check)
	}
	return h.toDo(h.Action())
}

func (h Hold) toDo(action string) string {
	what := h.what()
	return strings.ToUpper(what[:1]) + what[1:] + ". **To do:** " + action + "."
}

// what is what holds the ticket, since when, and its link.
func (h Hold) what() string {
	what := holdTexts[h.Kind].cause(h.Names)
	if !h.Since.IsZero() {
		what += ", since " + h.Since.UTC().Format(sinceFormat)
	}
	if h.Link != "" {
		what += " (" + h.Link + ")"
	}
	return what
}

// Action is what a person does about the hold, for a comment that tells of it: one wording for both.
func (h Hold) Action() string { return holdTexts[h.Kind].action(h.Names) }

// holdLine is the hidden line of a ticket's description that keeps when its hold began (TD-3 of #810). It is
// inside the block, and never in a comment or a pull request.
const holdLine = "<!-- ai-harness:hold kind=%s head=%s since=%s -->\n"

var holdLineRe = regexp.MustCompile(`<!-- ai-harness:hold kind=(\S+) head=(\S+) since=(\S+) -->\n?`)

func headOrNone(head string) string {
	if head == "" {
		return "none"
	}
	return head
}

// heldSince is the time the block of a description keeps for the hold h; false when it keeps none, one for
// another hold, or one that cannot be read or is later than now.
func heldSince(body string, h Hold, now time.Time) (time.Time, bool) {
	block, _ := Current(body)
	m := holdLineRe.FindStringSubmatch(block)
	if m == nil || m[1] != string(h.Kind) || !strings.EqualFold(m[2], headOrNone(h.Head)) {
		return time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339, m[3])
	return at, err == nil && !at.After(now)
}

// Dated is the answer with the time its hold began: the platform's, else the one that the description body
// keeps for the same hold, else now.
func (a Answer) Dated(body string, now time.Time) Answer {
	if a.Hold == nil {
		return a
	}
	h := *a.Hold
	if h.Since.IsZero() || h.Since.After(now) {
		var kept bool
		if h.Since, kept = heldSince(body, h, now); !kept {
			h.Since = now
		}
	}
	h.Since = h.Since.UTC().Truncate(time.Second)
	a.Hold = &h
	return a
}

// BuildDescription is Build for the description of the ticket, whose text now is body: the block also keeps
// when the hold began. What is not known leaves the line of body as it is, and so does an ai/* label in review:
// the same hold may be there again once the label is gone (FR-4 of #821). In review, the block also keeps what the
// logs of a failed CI said (judged.go).
func BuildDescription(t Ticket, body string) string {
	block := Build(t)
	standing := standingOf(t.Open, t.Labels, t.Workflow, t.State)
	labelled := (standing == standAsked || standing == standRunning) && ReviewsWork(t.Workflow, t.State)
	if standing != standReview && !labelled {
		return block
	}
	line := ""
	switch {
	case labelled:
		line = keptLine(body)
	case t.Answer != nil && t.Answer.Hold != nil:
		h := t.Answer.Hold
		line = fmt.Sprintf(holdLine, h.Kind, headOrNone(h.Head), h.Since.UTC().Format(time.RFC3339))
	case t.Answer == nil || t.Answer.Unread != nil || t.Answer.Turn == TurnUnknown:
		line = keptLine(body)
	}
	return strings.TrimSuffix(block, End) + line + judgedLine(body) + End
}

// keptLine is the hidden line of the block that the description body holds now, "" without one.
func keptLine(body string) string {
	block, _ := Current(body)
	return holdLineRe.FindString(block)
}

// unreadStep is the step of a ticket in review whose state is not known.
const unreadStep = "The state of the pull request could not be read, so nothing is named here. It is checked again at the next sync, within 15 minutes."

// reviewSteps are the steps of a ticket in review with no ai/* label, and the keys of their commands, from
// the answer the label needs/you follows (TD-1 of #810). The CI patches and the opt-in suites that the block
// of a pull request lists keep their lines (AC-30 of #603), and a hold of one of these kinds adds none.
func (t Ticket) reviewSteps() (plain, keys []string) {
	a := t.Answer
	if a == nil {
		return []string{nothingToDoStep}, nil
	}
	if a.Turn == TurnPerson {
		plain = t.listedSteps()
	}
	switch {
	case a.Hold != nil:
		h := *a.Hold
		if (h.Kind == HoldPatch || h.Kind == HoldSuite) && len(plain) > 0 {
			return plain, nil
		}
		step := h.step()
		if h.Kind == HoldMergeDue {
			step = t.mergeStep(step)
		}
		if h.Waits {
			return append(plain, step), nil
		}
		return append(plain, step), holdTexts[h.Kind].keys
	case a.Unread != nil || a.Turn == TurnUnknown:
		return append(plain, unreadStep), nil
	case len(plain) > 0: // a patch or a suite holds the pull request the block is on
		return plain, nil
	case a.Turn == TurnPerson:
		return []string{t.mergeStep("Merge the pull request.")}, []string{"fix"}
	}
	return []string{nothingToDoStep}, nil
}

// RestsInReview tells whether the block of ticket is, in state st of w, is built from the answer on who acts
// next: an open ticket in review with no ai/* label, which the harness does not ignore.
func RestsInReview(is forge.Issue, w workflow.Workflow, st workflow.State) bool {
	return !untouched(is) && standingOf(is.Open, is.Labels, w, st) == standReview
}
