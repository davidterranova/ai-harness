package dispatch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

const unstableTitle = "⚠️ **Unstable checks.**"

// withOpenPull gives ticket #4 an open pull request from an earlier round.
func (e *reserveEnv) withOpenPull(t *testing.T) forge.PullRequest {
	t.Helper()
	e.work.resumed = true
	pr, err := e.mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: "ai/4-issue-4", Base: "main", Title: "feat: x (#4)", Body: "Closes #4\n\nThe old summary."})
	if err != nil {
		t.Fatal(err)
	}
	return pr
}

// namesFlaky holds that a comment on the pull request names the check `flaky` once, with its output, before a
// footer and the record of the run that the ticket's report holds too.
func namesFlaky(t *testing.T, comment, report string) {
	t.Helper()
	oneSection(t, comment)
	mustContain(t, "pull request comment", comment, "FLAKY OUTPUT")
	got, want := usageRecordsOf(t, comment)[0], usageRecordsOf(t, report)[0]
	if got.RunID != want.RunID || !slices.Equal(got.UnstableChecks, []string{"flaky"}) || !slices.Equal(want.UnstableChecks, []string{"flaky"}) {
		t.Errorf("records %+v and %+v, want one run with the unstable check", got, want)
	}
}

// #846 AC-3, FR-6, TD-8: every way to deliver to an open pull request names the unstable check in one comment
// of its own there, and leaves the description alone.
func TestADeliveryToAnOpenPullRequestNamesTheUnstableChecks(t *testing.T) {
	done := finished(implementerReport, sess1, 3, 1)
	described := finished(implementerReport+"\n\nPR_DESCRIPTION:\nA new summary.", sess1, 1, 1)
	// The second attempt takes back the change that `b` fails on.
	failing := []play{{0, "FLAKY OUTPUT", errCheck}, {0, "", nil}, {0, "b", errCheck}, {0, "b", errCheck}}
	for name, tt := range map[string]struct {
		changed  [][]string
		plays    []play
		steps    []runStep
		comments int
		want     string
	}{
		"a new commit":           {[][]string{{"x.go"}}, failing[:2], []runStep{done}, 1, "agent opened"},
		"a commit and a handoff": {[][]string{{ciOnlyPath, "x.go"}, {"x.go"}}, failing[:2], []runStep{done}, 2, "agent opened"},
		"a new description":      {[][]string{{"x.go"}, {}}, failing, []runStep{done, described}, 1, "rewrote the description of"},
		"handed-over CI changes": {[][]string{{"x.go"}, {ciOnlyPath}, {}}, failing, []runStep{done, done}, 2, "handed CI changes over"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"flaky", "b"})
			pr := e.withOpenPull(t)
			e.work.changed = tt.changed
			e.plays(tt.plays...)
			report := e.run(t, tt.steps...)
			mustContain(t, "report", report, tt.want)
			lacks(t, "report", report, "does not name the unstable checks")
			if got := e.mem.Comments[pr.Number]; len(got) != tt.comments {
				t.Fatalf("%d comments on the pull request, want %d: %q", len(got), tt.comments, got)
			}
			namesFlaky(t, lastComment(e.mem, pr.Number), report)
			lacks(t, "description", pull(t, e.mem, pr.Number).Body, unstableTitle)
		})
	}
}

// #846 AC-4, EC-10: a comment that cannot be posted leaves the delivery as it is, and the closing comment says so.
func TestAnUnstableCheckThatThePullRequestCannotName(t *testing.T) {
	e := newReserveEnv(t, []string{"flaky"})
	pr := e.withOpenPull(t)
	e.svc.T = &pullFailingForge{Memory: e.mem, pull: pr.Number, commentErr: errors.New("the platform said no")}
	e.plays(play{0, "FLAKY OUTPUT", errCheck})
	report := e.run(t, finished(implementerReport, sess1, 3, 1))
	mustContain(t, "report", report, "agent opened", "> ⚠️ "+pr.URL+" does not name the unstable checks of this run", "the platform said no", "moves to **In Review**")
	oneSection(t, report)
	if len(e.work.pushed) != 1 || ticket4(t, e.mem).HasLabel(labelFailed) || recordOf(t, report).Outcome != usage.OK {
		t.Errorf("pushed %v, labels %v: the delivery does not stand", e.work.pushed, ticket4(t, e.mem).Labels)
	}
	mustContain(t, "log", e.logs.String(), `level=WARN msg="cannot name the unstable checks on the pull request" issue=4`)
}

// #846 FR-6, TD-8: `/ai resolve-conflicts` names the unstable check on the ticket's pull request, and only once
// where its report is on the pull request itself.
func TestAResolvedMergeNamesTheUnstableChecksOnThePullRequest(t *testing.T) {
	for name, tt := range map[string]struct {
		own  bool
		fail error
	}{"a ticket's": {}, "its own": {own: true}, "a comment that fails": {fail: errors.New("the platform said no")}} {
		t.Run(name, func(t *testing.T) {
			e := newResolveEnv(t, "status/in-review", &fakeWork{merges: conflictIn("a.go"), changed: [][]string{{"a.go"}}}, agent.Result{Text: resolution})
			e.svc.States.Project.Checks = []string{"flaky"}
			ran := 0
			e.svc.States.Checks = func(context.Context, string, string) (string, error) {
				if ran++; ran == 1 {
					return "FLAKY OUTPUT", errCheck
				}
				return "ok", nil
			}
			on, pr := int64(5), e.pr.Number
			if tt.own {
				pr = e.ownPull(t)
				on = pr
			}
			if tt.fail != nil {
				e.svc.T = &pullFailingForge{Memory: e.mem, pull: pr, commentErr: tt.fail}
			}
			cmd := e.command(t, on, "")
			report := e.replies(on, cmd)[0]
			mustContain(t, "report", report, "✅ **Merged")
			oneSection(t, report)
			var named []string
			for _, c := range e.mem.Comments[pr] {
				if strings.Contains(c, unstableTitle) {
					named = append(named, c)
				}
			}
			if tt.fail != nil {
				mustContain(t, "report", report, "does not name the unstable checks of this run")
				return
			}
			lacks(t, "report", report, "does not name the unstable checks")
			if len(named) != 1 {
				t.Fatalf("%d comments on the pull request name the check, want 1: %q", len(named), named)
			}
			namesFlaky(t, named[0], report)
		})
	}
}

// #846 AC-25, NFR-2: whatever a check prints, it has no effect in a description or a comment of the pull request.
func TestAnOutputHasNoEffectOnThePullRequest(t *testing.T) {
	// A handoff too large to show has no patch of its own, and the output tries to pass for it.
	output := hostile + "\n" + cihandoff.DetailsOpen + "```diff\ndiff --git a/x b/x\n```\n\n</details>"
	big := patchFor(ciOnlyPath, "a\n", strings.Repeat("line\n", ciPatchLimit/5+1))
	for name, open := range map[string]bool{"a description": false, "a comment": true} {
		t.Run(name, func(t *testing.T) {
			e := newReserveEnv(t, []string{"a"})
			e.work.changed = [][]string{{ciOnlyPath, "x.go"}, {"x.go"}}
			e.work.patches = map[string]string{ciOnlyPath: big}
			if open {
				e.withOpenPull(t)
			}
			e.plays(play{0, output, errCheck})
			report := e.run(t, finished(implementerReport, sess1, 3, 1))
			pr := e.mem.Pulls[0]
			if n, ok := LinkedIssue(pr); !ok || n != 4 {
				t.Errorf("the pull request is linked to #%d, %t", n, ok)
			}
			text, runs := pr.Body, 0
			if open {
				text, runs = lastComment(e.mem, pr.Number), 1
			}
			mustContain(t, "the text", text, unstableTitle)
			if got, err := usage.ReadAll(text); err != nil || len(got) != runs {
				t.Errorf("%d runs read, %v; want %d", len(got), err, runs)
			}
			if open && nextactions.ClosesIssue.MatchString(text) {
				t.Errorf("the comment closes an issue:\n%s", text)
			}
			if n := len(nextactions.ClosesIssue.FindAllString(pr.Body, -1)); n != 1 {
				t.Errorf("the description closes %d issues, want its ticket only:\n%s", n, pr.Body)
			}
			if !open {
				for _, h := range cihandoff.Read([]cihandoff.Text{{Body: text}}) {
					if h.Patch != "" {
						t.Errorf("the output reads as the patch of the handoff: %q", h.Patch)
					}
				}
			}
			noRecord(t, e.svc, e.mem, 4)
			recordOf(t, report)
		})
	}
}

// #846 AC-26, EC-12, TD-7: a description that would be too long is opened within the limit: the outputs yield
// first, then the agent's text; the names and the CI patch never do.
func TestADescriptionWithUnstableChecksFits(t *testing.T) {
	var names []string
	var runs []play
	for i := range 5 {
		names = append(names, fmt.Sprintf("check-%d", i))
		runs = append(runs, play{0, strings.Repeat("x", checkOutputLimit), errCheck}, play{0, "", nil})
	}
	patch := patchFor(ciOnlyPath, "a\n", strings.Repeat("line\n", 8250)) // about 50,000 characters, one more for each line
	for name, tt := range map[string]struct {
		summary      string
		shorter, cut bool
	}{
		"everything fits but for the patch": {"Done.", true, false},
		"a summary of 5,000 characters":     {strings.Repeat("word ", 1000), true, false},
		"a summary of 20,000 characters":    {strings.Repeat("word ", 4000), true, true},
	} {
		t.Run(name, func(t *testing.T) {
			e := newReserveEnv(t, names)
			e.work.changed = [][]string{{ciOnlyPath, "x.go"}, {"x.go"}}
			e.work.patches = map[string]string{ciOnlyPath: patch}
			e.plays(runs...)
			report := e.run(t, finished("COMMIT: feat: x (#4)\n\n"+tt.summary, sess1, 3, 1))
			if len(e.mem.Pulls) != 1 || recordOf(t, report).Outcome != usage.OK {
				t.Fatalf("nothing was delivered:\n%.2000s", report)
			}
			pr := e.mem.Pulls[0]
			if len(pr.Body) > maxCommentBody || !pr.Draft || gateOf(pr.Body) == "" {
				t.Errorf("the description is %d bytes, or has no block", len(pr.Body))
			}
			for _, n := range names {
				if strings.Count(pr.Body, "- `"+n+"`\n") != 1 {
					t.Errorf("%s is not named once", n)
				}
			}
			if said := strings.Contains(pr.Body, "outputs are shortened"); said != tt.shorter {
				t.Errorf("the description says the outputs are shortened: %t, want %t", said, tt.shorter)
			}
			if cut := strings.Contains(pr.Body, strings.TrimSpace(cutNote)); cut != tt.cut {
				t.Errorf("the summary is cut: %t, want %t", cut, tt.cut)
			}
			if b := cihandoff.Blocks(pr.Body); len(b) != 1 || b[0].Patch != patch {
				t.Error("the patch is not whole")
			}
			mustContain(t, "commit message", e.work.commits[0], tt.summary[:5])
		})
	}
}
