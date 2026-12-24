package dispatch

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// dismissEnv is ticket #4 whose bot pull request handed over a change to ciFile that the default
// branch does not hold, with a logger the test reads.
type dismissEnv struct {
	*applyEnv
	log *bytes.Buffer
}

func newDismissEnv(t *testing.T) *dismissEnv {
	t.Helper()
	e := &dismissEnv{applyEnv: newApplyEnv(t), log: &bytes.Buffer{}}
	e.svc.Log = slog.New(slog.NewTextHandler(e.log, nil))
	e.mem.SetFile("main", ciFile, ciBefore)
	return e
}

// merge marks a pull request merged.
func (e *dismissEnv) merge(t *testing.T, number int64) {
	t.Helper()
	if err := e.mem.ClosePullRequest(context.Background(), number); err != nil {
		t.Fatal(err)
	}
	for i := range e.mem.Pulls {
		if e.mem.Pulls[i].Number == number {
			e.mem.Pulls[i].Merged = true
		}
	}
}

// mergedPull is the bot's merged pull request of the ticket, with the handoff in its description.
func (e *dismissEnv) mergedPull(t *testing.T) forge.PullRequest {
	t.Helper()
	pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
	e.merge(t, pr.Number)
	return pr
}

// dismiss posts `/ai dismiss-ci <args>` by author on an issue and handles it.
func (e *dismissEnv) dismiss(t *testing.T, number int64, author, args string) {
	t.Helper()
	e.mem.AddComment(number, author, "/ai dismiss-ci "+args)
	if _, err := e.svc.HandleIssue(context.Background(), number); err != nil {
		t.Fatalf("HandleIssue: %v", err)
	}
}

// texts are every text of the forge: the descriptions, without their next-actions block, which the
// sync after a dismissal rewrites, and the comments.
func (e *dismissEnv) texts() string {
	var b strings.Builder
	for _, pr := range e.mem.Pulls {
		b.WriteString(strings.TrimSpace(nextactions.Strip(pr.Body)))
	}
	for n, cs := range e.mem.Comments {
		for i, c := range cs {
			if !strings.Contains(c, "/ai dismiss-ci") { // the commands and the replies change
				fmt.Fprintf(&b, "%d/%d:%s", n, i, c)
			}
		}
	}
	return b.String()
}

// waitingOn lists the digests of the waiting handoffs of a pull request, as the digest reads them.
func (e *dismissEnv) waitingOn(t *testing.T, number int64) []string {
	t.Helper()
	ctx := context.Background()
	var pr forge.PullRequest
	for _, p := range e.mem.Pulls {
		if p.Number == number {
			pr = p
		}
	}
	comments := listComments(t, e.mem, number)
	ws, err := cihandoff.Waiting(ctx, cihandoff.Read(nextactions.BotTexts(pr, comments, "ai-bot")), nextactions.DefaultTree(e.mem, "main"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, w := range ws {
		out = append(out, w.Digest)
	}
	return out
}

func TestDismissCIDismisses(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		// arrange builds the thread and returns the number the command goes on, the pull request that
		// holds the handoff and the text that holds it.
		arrange func(t *testing.T, e *dismissEnv) (on int64, pr forge.PullRequest, text func() string)
	}{
		{
			name: "description of a merged pull request, command on it (AC-20)",
			arrange: func(t *testing.T, e *dismissEnv) (int64, forge.PullRequest, func() string) {
				pr := e.mergedPull(t)
				return pr.Number, pr, func() string { return e.mem.Pulls[0].Body }
			},
		},
		{
			name: "bot comment on a merged pull request, command on the open ticket",
			arrange: func(t *testing.T, e *dismissEnv) (int64, forge.PullRequest, func() string) {
				pr := e.botPull(t, "Closes #4\n\nfirst run")
				if _, err := e.mem.Comment(ctx, pr.Number, ciSectionAt(e.ci, ciNotInDiff)); err != nil {
					t.Fatal(err)
				}
				e.merge(t, pr.Number)
				return 4, pr, func() string { return e.mem.Comments[pr.Number][0] }
			},
		},
		{
			name: "closed ticket with two merged pull requests, the second shows the digest (AC-23)",
			arrange: func(t *testing.T, e *dismissEnv) (int64, forge.PullRequest, func() string) {
				other := ciChanges{ciFile: patchFor(ciFile, ciBefore, "on: pull_request\n")}
				first, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai/4-first", Base: "main", Body: "Closes #4\n\n" + ciSectionAt(other, ciNotInDiff)})
				if err != nil {
					t.Fatal(err)
				}
				e.merge(t, first.Number)
				second := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
				e.merge(t, second.Number)
				if err := e.mem.CloseIssue(ctx, 4); err != nil {
					t.Fatal(err)
				}
				return 4, second, func() string { return e.mem.Pulls[1].Body }
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newDismissEnv(t)
			on, pr, text := tt.arrange(t, e)
			others := strings.ReplaceAll(e.texts(), strings.TrimSpace(nextactions.Strip(text())), "")
			if got := e.waitingOn(t, pr.Number); len(got) != 1 || got[0] != e.digest {
				t.Fatalf("waiting before = %q", got)
			}

			e.dismiss(t, on, "dev", e.digest)

			got := text()
			for _, want := range []string{"Dismissed at @dev's request: this change is not to be applied.\n<!-- ai-harness:ci-dismissed digest=" + e.digest + " by=dev -->\n", "ai-harness:ci-handoff", "diff --git a/" + ciFile} {
				if !strings.Contains(got, want) {
					t.Errorf("the handoff lacks %q:\n%s", want, got)
				}
			}
			if strings.Contains(got, cihandoff.ApplyLead) || strings.Contains(got, "/ai apply-ci") {
				t.Errorf("the apply instructions stay:\n%s", got)
			}
			if after := strings.ReplaceAll(e.texts(), strings.TrimSpace(nextactions.Strip(text())), ""); after != others {
				t.Errorf("another text changed:\n%s\nwas:\n%s", after, others)
			}
			// The digest no longer lists it (AC-21).
			if w := e.waitingOn(t, pr.Number); len(w) != 0 {
				t.Errorf("still waiting: %q", w)
			}
			// The reply names the pull request and the files, and nothing went to a branch (AC-22).
			reply := lastComment(e.mem, on)
			for _, want := range []string{fmt.Sprintf("[#%d](%s)", pr.Number, pr.URL), "`" + ciFile + "`", "✅ Dismissed"} {
				if !strings.Contains(reply, want) {
					t.Errorf("reply lacks %q:\n%s", want, reply)
				}
			}
			if strings.Contains(reply, "ai-harness:refused") {
				t.Errorf("the reply is a refusal:\n%s", reply)
			}
			if len(e.work.applies) != 0 || len(e.work.pushed) != 0 || len(e.mem.Commits) != 0 {
				t.Errorf("written: %s, commits %v", e.written(), e.mem.Commits)
			}
			// The dismissal is logged (NFR-6).
			if out := e.log.String(); !strings.Contains(out, `msg="dismissed a CI handoff"`) || !strings.Contains(out, fmt.Sprintf("issue=%d", on)) ||
				!strings.Contains(out, "digest="+e.digest) || !strings.Contains(out, "author=dev") {
				t.Errorf("log:\n%s", out)
			}

			// The same command again: already dismissed, naming the person, and nothing is written (AC-25).
			before := e.texts()
			e.dismiss(t, on, "dev", e.digest)
			if reply := lastComment(e.mem, on); !strings.Contains(reply, "already dismissed by @dev") || !strings.Contains(reply, "ai-harness:refused") {
				t.Errorf("second reply = %q", reply)
			}
			if e.texts() != before {
				t.Errorf("the second command wrote")
			}
		})
	}
}

func TestDismissCIRefuses(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		// arrange builds the thread and returns the number the command goes on.
		arrange func(t *testing.T, e *dismissEnv) int64
		args    func(e *dismissEnv) string
		want    []string
		reason  string
	}{
		{
			name:    "no 12-character digest (AC-24)",
			arrange: func(t *testing.T, e *dismissEnv) int64 { return e.mergedPull(t).Number },
			args:    func(*dismissEnv) string { return "12345" },
			want:    []string{"`/ai dismiss-ci 0123456789ab`"},
			reason:  "no digest",
		},
		{
			name:    "a digest no harness text shows (AC-24)",
			arrange: func(t *testing.T, e *dismissEnv) int64 { return e.mergedPull(t).Number },
			args:    func(*dismissEnv) string { return "0123456789ab" },
			want:    []string{"No handoff written by the harness has the digest `0123456789ab`"},
			reason:  "No handoff",
		},
		{
			name: "a person's handoff does not count (NFR-2)",
			arrange: func(t *testing.T, e *dismissEnv) int64 {
				pr := e.mergedPull(t)
				e.mem.Pulls[0].Body = "Closes #4"
				e.mem.AddComment(pr.Number, "dev", ciSectionAt(e.ci, ciNotInDiff))
				return pr.Number
			},
			want:   []string{"No handoff written by the harness"},
			reason: "No handoff",
		},
		{
			name: "a person's open pull request with a harness handoff in a comment (AC-19, EC-9)",
			arrange: func(t *testing.T, e *dismissEnv) int64 {
				pr, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: ciHead, Base: "main", Body: "Closes #4", Author: "dev"})
				if err != nil {
					t.Fatal(err)
				}
				e.mem.AddComment(pr.Number, "ai-bot", ciSectionAt(e.ci, ciNotInDiff))
				return pr.Number
			},
			want:   []string{"was not opened by the harness"},
			reason: "not opened by the harness",
		},
		{
			name: "an open harness pull request linked to no ticket",
			arrange: func(t *testing.T, e *dismissEnv) int64 {
				pr, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "chore/x", Base: "main", Body: ciSectionAt(e.ci, ciNotInDiff)})
				if err != nil {
					t.Fatal(err)
				}
				return pr.Number
			},
			want:   []string{"was not opened by the harness for a ticket"},
			reason: "not opened by the harness",
		},
		{
			name: "an open harness pull request whose ticket has ai/working (AC-31)",
			arrange: func(t *testing.T, e *dismissEnv) int64 {
				pr := e.heldPull(t)
				if err := e.mem.AddIssueLabels(ctx, 4, []string{labelWorking}); err != nil {
					t.Fatal(err)
				}
				return pr.Number
			},
			want:   []string{"An agent is working on ticket #4. Post the command again once the run ends."},
			reason: "An agent is working",
		},
		{
			name: "an open harness pull request, command on the ticket with ai/working (AC-31)",
			arrange: func(t *testing.T, e *dismissEnv) int64 {
				e.heldPull(t)
				if err := e.mem.AddIssueLabels(ctx, 4, []string{labelWorking}); err != nil {
					t.Fatal(err)
				}
				return 4
			},
			want:   []string{"An agent is working on ticket #4."},
			reason: "An agent is working",
		},
		{
			name: "an open harness pull request whose handoff a later one wholly replaced",
			arrange: func(t *testing.T, e *dismissEnv) int64 {
				pr := e.heldPull(t)
				later := ciChanges{ciFile: patchFor(ciFile, ciBefore, "on: pull_request\n")}
				e.mem.AddComment(pr.Number, "ai-bot", ciSection(later, ciNotInDiff, "on the branch"))
				return pr.Number
			},
			want:   []string{"A later handoff of pull request"},
			reason: "later handoff",
		},
		{
			name: "an open harness pull request whose handoff is already dismissed",
			arrange: func(t *testing.T, e *dismissEnv) int64 {
				pr := e.heldPull(t)
				body := e.mem.Pulls[0].Body
				e.mem.Pulls[0].Body = cihandoff.DismissedText(body, strings.Index(body, cihandoff.DetailsOpen), e.digest, "owner")
				return pr.Number
			},
			want:   []string{"already dismissed by @owner"},
			reason: "already dismissed",
		},
		{
			name: "an applied handoff names the commit (AC-25)",
			arrange: func(t *testing.T, e *dismissEnv) int64 {
				pr := e.mergedPull(t)
				body := e.mem.Pulls[0].Body
				e.mem.Pulls[0].Body = cihandoff.AppliedText(body, strings.Index(body, cihandoff.DetailsOpen), e.digest, commitSHA, "dev")
				return pr.Number
			},
			want:   []string{"applied in `" + commitSHA + "`"},
			reason: "applied",
		},
		{
			name: "a later handoff replaced it",
			arrange: func(t *testing.T, e *dismissEnv) int64 {
				pr := e.mergedPull(t)
				later := ciChanges{ciFile: patchFor(ciFile, ciBefore, "on: pull_request\n")}
				if _, err := e.mem.Comment(ctx, pr.Number, ciSectionAt(later, ciNotInDiff)); err != nil {
					t.Fatal(err)
				}
				return pr.Number
			},
			want:   []string{"A later handoff of pull request"},
			reason: "later handoff",
		},
		{
			name: "its change is on the default branch",
			arrange: func(t *testing.T, e *dismissEnv) int64 {
				e.mem.SetFile("main", ciFile, ciAfter)
				return e.mergedPull(t).Number
			},
			want:   []string{"is already on `main`"},
			reason: "already on",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newDismissEnv(t)
			on := tt.arrange(t, e)
			before := e.texts()
			pulls := fmt.Sprintf("%+v", e.mem.Pulls) // the descriptions with their blocks, and the draft status
			args := e.digest
			if tt.args != nil {
				args = tt.args(e)
			}
			e.dismiss(t, on, "dev", args)
			reply := lastComment(e.mem, on)
			for _, want := range append(tt.want, "ai-harness:refused") {
				if !strings.Contains(reply, want) {
					t.Errorf("reply lacks %q:\n%s", want, reply)
				}
			}
			if e.texts() != before {
				t.Errorf("a text changed:\n%s\nwas:\n%s", e.texts(), before)
			}
			if after := fmt.Sprintf("%+v", e.mem.Pulls); after != pulls {
				t.Errorf("a pull request changed:\n%s\nwas:\n%s", after, pulls)
			}
			if len(e.work.applies) != 0 || len(e.work.pushed) != 0 || len(e.mem.Commits) != 0 {
				t.Errorf("written: %s, commits %v", e.written(), e.mem.Commits)
			}
			if out := e.log.String(); !strings.Contains(out, `msg="refused to dismiss a CI handoff"`) || !strings.Contains(out, "author=dev") ||
				!strings.Contains(out, "digest=") || !strings.Contains(out, "reason=") || !strings.Contains(out, tt.reason) {
				t.Errorf("log:\n%s", out)
			}
		})
	}
}

// A user who may not command agents gets no reply, and nothing is written (AC-27).
func TestDismissCIIgnoresAUserWhoMayNotCommand(t *testing.T) {
	e := newDismissEnv(t)
	pr := e.mergedPull(t)
	before := e.texts()
	e.mem.AddComment(pr.Number, "stranger", "/ai dismiss-ci "+e.digest)
	if n, err := e.svc.HandleIssue(context.Background(), pr.Number); err != nil || n != 0 {
		t.Fatalf("HandleIssue = %d, %v", n, err)
	}
	if len(e.mem.Comments[pr.Number]) != 1 || e.texts() != before {
		t.Errorf("comments %q", e.mem.Comments[pr.Number])
	}
}

// Two runs handling one command: the older claim goes on, the younger writes nothing; and a second
// service that handles the thread afterwards finds the command answered (AC-28).
func TestDismissCITwoRunsWriteOnce(t *testing.T) {
	ctx := context.Background()
	e := newDismissEnv(t)
	pr := e.mergedPull(t)
	e.mem.AddComment(pr.Number, "dev", "/ai dismiss-ci "+e.digest)
	cmd := Pending(listComments(t, e.mem, pr.Number), "ai-bot")[0]
	cmd.Number = pr.Number
	e.mem.AddComment(pr.Number, "ai-bot", "⏳ older claim "+cmd.marker())
	if err := e.svc.dismissCI(ctx, pr.Number, cmd); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(e.mem.Pulls[0].Body, "ci-dismissed") {
		t.Errorf("the younger run wrote:\n%s", e.mem.Pulls[0].Body)
	}

	e2 := newDismissEnv(t)
	pr2 := e2.mergedPull(t)
	e2.dismiss(t, pr2.Number, "dev", e2.digest)
	other := *e2.svc
	if _, err := other.HandleIssue(ctx, pr2.Number); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(e2.mem.Pulls[0].Body, "<!-- ai-harness:ci-dismissed"); n != 1 {
		t.Errorf("%d dismissed markers:\n%s", n, e2.mem.Pulls[0].Body)
	}
}

// dismissRaceForge lets another writer edit a description right after the command's write.
type dismissRaceForge struct {
	*forge.Memory
	after func(number int64, body string)
}

func (f *dismissRaceForge) EditPullRequestBody(ctx context.Context, n int64, body string) error {
	if err := f.Memory.EditPullRequestBody(ctx, n, body); err != nil {
		return err
	}
	if f.after != nil {
		f.after(n, body)
	}
	return nil
}

func TestDismissCIVerifiesItsWrite(t *testing.T) {
	ctx := context.Background()
	t.Run("another dismissal lands in between: already dismissed (EC-18)", func(t *testing.T) {
		e := newDismissEnv(t)
		pr := e.mergedPull(t)
		stale := e.mem.Pulls[0].Body
		e.svc.T = &dismissRaceForge{Memory: e.mem, after: func(n int64, _ string) {
			_ = e.mem.EditPullRequestBody(ctx, n, cihandoff.DismissedText(stale, strings.Index(stale, cihandoff.DetailsOpen), e.digest, "owner"))
		}}
		e.dismiss(t, pr.Number, "dev", e.digest)
		if reply := lastComment(e.mem, pr.Number); !strings.Contains(reply, "already dismissed by @owner") || !strings.Contains(reply, "ai-harness:refused") {
			t.Errorf("reply = %q", reply)
		}
		if n := strings.Count(e.mem.Pulls[0].Body, "<!-- ai-harness:ci-dismissed"); n != 1 {
			t.Errorf("%d markers:\n%s", n, e.mem.Pulls[0].Body)
		}
	})
	t.Run("a stale sync drops the marker once: it is written again (EC-21)", func(t *testing.T) {
		e := newDismissEnv(t)
		pr := e.mergedPull(t)
		stale := e.mem.Pulls[0].Body + "\nblock"
		drops := 1
		e.svc.T = &dismissRaceForge{Memory: e.mem, after: func(n int64, _ string) {
			if drops > 0 {
				drops--
				_ = e.mem.EditPullRequestBody(ctx, n, stale)
			}
		}}
		e.dismiss(t, pr.Number, "dev", e.digest)
		got := e.mem.Pulls[0].Body
		if cihandoff.DismissedBy(got, e.digest) != "dev" || !strings.HasSuffix(got, "\nblock") {
			t.Errorf("description:\n%s", got)
		}
		if !strings.Contains(lastComment(e.mem, pr.Number), "✅ Dismissed") {
			t.Errorf("reply = %q", lastComment(e.mem, pr.Number))
		}
	})
	t.Run("a marker always dropped fails the command and leaves it pending (EC-21)", func(t *testing.T) {
		e := newDismissEnv(t)
		pr := e.mergedPull(t)
		stale := e.mem.Pulls[0].Body
		e.svc.T = &dismissRaceForge{Memory: e.mem, after: func(n int64, _ string) { _ = e.mem.EditPullRequestBody(ctx, n, stale) }}
		e.mem.AddComment(pr.Number, "dev", "/ai dismiss-ci "+e.digest)
		if _, err := e.svc.HandleIssue(ctx, pr.Number); err == nil || !strings.Contains(err.Error(), "overwritten") {
			t.Fatalf("HandleIssue = %v", err)
		}
		if got := Pending(listComments(t, e.mem, pr.Number), "ai-bot"); len(got) != 1 {
			t.Errorf("pending after the failure = %+v", got)
		}
	})
}

// The help of an unknown command lists `/ai dismiss-ci <digest>`, and its verb is counted (AC-30).
func TestDismissCIInTheHelp(t *testing.T) {
	e := newDismissEnv(t)
	e.mem.AddComment(4, "dev", "/ai nonsense")
	if _, err := e.svc.HandleIssue(context.Background(), 4); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lastComment(e.mem, 4), "`/ai dismiss-ci <digest>`") {
		t.Errorf("help = %q", lastComment(e.mem, 4))
	}
	known := false
	for _, v := range commandVerbs {
		known = known || v == "dismiss-ci"
	}
	if !known {
		t.Errorf("commandVerbs = %q", commandVerbs)
	}
}

// noDefaultFiles is a forge whose default branch cannot be read.
type noDefaultFiles struct{ *forge.Memory }

func (noDefaultFiles) FileContent(context.Context, string, string) (string, string, error) {
	return "", "", fmt.Errorf("boom")
}

// The block of a closed ticket and of its merged pull request keeps a line for a waiting handoff
// until `/ai dismiss-ci` dismisses it (AC-31, AC-32, AC-33, AC-37 of #499).
func TestTheBlocksAfterTheMergeKeepALineUntilTheDismissal(t *testing.T) {
	ctx := context.Background()
	e := newDismissEnv(t)
	pr := e.mergedPull(t)
	if err := e.mem.CloseIssue(ctx, 4); err != nil {
		t.Fatal(err)
	}
	n, _ := e.svc.next()
	is, err := e.mem.GetIssue(ctx, 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := n.Block(ctx, noDefaultFiles{e.mem}, is, 0, false); ok {
		t.Error("a block is built while the default branch cannot be read (AC-37)")
	}
	if !strings.Contains(e.log.String(), "cannot read the CI handoffs") {
		t.Errorf("log:\n%s", e.log.String())
	}

	e.svc.syncNext(ctx, 4)
	command := fmt.Sprintf("(digest `%s`): apply the change in a pull request of your own, or comment `/ai dismiss-ci %s`.", e.digest, e.digest)
	ticket := descriptionBlock(t, e.mem, 4)
	if !strings.Contains(ticket, fmt.Sprintf("- `%s`, in the description of #%d %s", ciFile, pr.Number, command)) {
		t.Errorf("ticket block (AC-32):\n%s", ticket)
	}
	if got := e.mem.Pulls[0].Body; !strings.Contains(got, fmt.Sprintf("- `%s`, in the description %s", ciFile, command)) {
		t.Errorf("pull request block (AC-31):\n%s", got)
	}
	if block, _ := n.Block(ctx, e.mem, is, 0, false); !strings.Contains(block, command) {
		t.Errorf("reply block:\n%s", block)
	}

	e.dismiss(t, 4, "dev", e.digest)
	if got := descriptionBlock(t, e.mem, 4); strings.Contains(got, "never applied") {
		t.Errorf("ticket block after the dismissal (AC-33):\n%s", got)
	}
	if got := e.mem.Pulls[0].Body; strings.Contains(got, "never applied") {
		t.Errorf("pull request block after the dismissal (AC-33):\n%s", got)
	}
}
