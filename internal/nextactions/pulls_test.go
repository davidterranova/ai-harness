package nextactions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

const ciPath = ".gitea/workflows/ci.yaml"

func patchFor(path, line string) string {
	return fmt.Sprintf("diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1 +1 @@\n+%s\n", path, path, path, path, line)
}

// handoff is a handoff section as the engine writes it, with the patch shown.
func handoff(patch string) string {
	return "### CI changes for you to apply\n\n<!-- ai-harness:ci-handoff [{\"path\":\"" + ciPath + "\"}] -->\n\n" +
		"Read it, then apply it yourself.\n\n" + cihandoff.DetailsOpen + "```diff\n" + patch + "```\n\n</details>\n"
}

func applied(text, patch string) string {
	return text + fmt.Sprintf(cihandoff.AppliedMarker, cihandoff.Digest(patch), "abc123") + "\n"
}

const tooLargeHandoff = "### CI changes for you to apply\n\n<!-- ai-harness:ci-handoff [{\"path\":\".github/workflows/big.yaml\"}] -->\n\nThe patch is 60 KB, too large to show here.\n"

func TestCurrentPatches(t *testing.T) {
	const g = ".github/workflows/x.yaml"
	p1, p2 := patchFor(ciPath, "a"), patchFor(g, "b")
	fg := patchFor(ciPath, "old") + patchFor(g, "old")
	d1, f2 := cihandoff.Digest(fg), patchFor(ciPath, "new")
	desc := func(body string) cihandoff.Text { return cihandoff.Text{Body: body, Where: "the description"} }
	comment := func(id int64, body string) cihandoff.Text {
		return cihandoff.Text{Body: body, CommentID: id, Where: fmt.Sprintf("[a comment](u#issuecomment-%d)", id)}
	}
	tests := []struct {
		name  string
		texts []cihandoff.Text
		want  []Patch
	}{
		{"none", []cihandoff.Text{desc("Closes #4\n\nA summary.")}, nil},
		{"one patch", []cihandoff.Text{desc("Closes #4\n\n" + handoff(p1))}, []Patch{{Digest: cihandoff.Digest(p1), Files: []string{ciPath}, Where: "the description"}}},
		{"an applied patch is left out", []cihandoff.Text{desc(applied(handoff(p1), p1))}, nil},
		{"a patch applied by hand stays", []cihandoff.Text{desc(handoff(p1) + "Merged by hand.\n")}, []Patch{{Digest: cihandoff.Digest(p1), Files: []string{ciPath}, Where: "the description"}}},
		{"too large to show", []cihandoff.Text{desc(tooLargeHandoff)}, []Patch{{Files: []string{".github/workflows/big.yaml"}, Where: "the description"}}},
		{"two patches in a text, newest first", []cihandoff.Text{desc(handoff(p1) + handoff(p2))}, []Patch{
			{Digest: cihandoff.Digest(p2), Files: []string{g}, Where: "the description"},
			{Digest: cihandoff.Digest(p1), Files: []string{ciPath}, Where: "the description"},
		}},
		// AC-10, AC-18: a round-2 comment replaces the description's patch wholly; no text was edited.
		{"a wholly replaced patch is left out", []cihandoff.Text{desc(handoff(p1)), comment(7, handoff(f2))},
			[]Patch{{Digest: cihandoff.Digest(f2), Files: []string{ciPath}, Where: "[a comment](u#issuecomment-7)"}}},
		// EC-7: the same patch twice is listed once, at the later place.
		{"the same patch twice", []cihandoff.Text{desc(handoff(p1)), comment(7, handoff(p1))},
			[]Patch{{Digest: cihandoff.Digest(p1), Files: []string{ciPath}, Where: "[a comment](u#issuecomment-7)"}}},
		// AC-11, AC-12: D2 first, then D1 with G current and F in D2.
		{"a partly replaced patch", []cihandoff.Text{desc(handoff(fg)), comment(7, handoff(f2))}, []Patch{
			{Digest: cihandoff.Digest(f2), Files: []string{ciPath}, Where: "[a comment](u#issuecomment-7)"},
			{Digest: d1, Files: []string{g}, Where: "the description", Replaced: []Replaced{{File: ciPath, Digest: cihandoff.Digest(f2), Where: "[a comment](u#issuecomment-7)"}}},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CurrentPatches(tt.texts)
			if fmt.Sprint(got) != fmt.Sprint(tt.want) {
				t.Errorf("CurrentPatches = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestBuildListsThePatchesToApply(t *testing.T) {
	open := Ticket{Number: 4, Open: true}
	tests := []struct {
		name    string
		t       Ticket
		want    []string
		unwants []string
	}{
		{"a patch with its command, files and place", withPatches(open, Patch{Digest: "d1d1d1d1d1d1", Files: []string{ciPath}, Where: "the description"}),
			[]string{"**CI changes to apply** (comment the command on this pull request, newest first)", "`/ai apply-ci d1d1d1d1d1d1`", "`" + ciPath + "`", "in the description"}, nil},
		{"two patches keep their order", withPatches(open, Patch{Digest: "aaaaaaaaaaaa", Where: "the description"}, Patch{Digest: "bbbbbbbbbbbb", Where: "[a comment](u#issuecomment-1)"}),
			[]string{"aaaaaaaaaaaa", "bbbbbbbbbbbb", "[a comment](u#issuecomment-1)"}, nil},
		{"a patch too large to show has no command", withPatches(open, Patch{Files: []string{"a.yaml", "b.yaml"}, Where: "the description"}),
			[]string{"`a.yaml`, `b.yaml`", "apply-by-hand-placeholder"}, []string{"/ai apply-ci"}},
		{"a partly replaced patch names its current files and what replaced the others (AC-12)", withPatches(open,
			Patch{Digest: "d1d1d1d1d1d1", Files: []string{"g.yaml"}, Where: "the description", Replaced: []Replaced{{File: "f.yaml", Digest: "d2d2d2d2d2d2"}}}),
			[]string{"- `/ai apply-ci d1d1d1d1d1d1`: apply the patch to `g.yaml` (`f.yaml` is in `d2d2d2d2d2d2`), in the description."}, nil},
		{"no patch, no section", open, nil, []string{"CI changes to apply"}},
		{"a closed ticket has no section", withPatches(Ticket{Number: 4}, Patch{Digest: "aaaaaaaaaaaa"}), []string{"is done"}, []string{"CI changes to apply", "/ai apply-ci"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Build(tt.t)
			for _, w := range tt.want {
				if w == "apply-by-hand-placeholder" {
					w = "Apply them by hand, or comment `/ai fix`"
				}
				if !strings.Contains(got, w) {
					t.Errorf("the block misses %q:\n%s", w, got)
				}
			}
			for _, u := range tt.unwants {
				if strings.Contains(got, u) {
					t.Errorf("the block holds %q:\n%s", u, got)
				}
			}
		})
	}
}

func withPatches(t Ticket, ps ...Patch) Ticket {
	t.Patches = ps
	return t
}

// pullsForge counts the writes and can fail the reads.
type pullsForge struct {
	*forge.Memory
	writes      int
	failList    bool
	failComment bool
	failFile    bool
	// commentReads counts the comment listings by number, fileReads the file reads.
	commentReads map[int64]int
	fileReads    int
	// afterRead runs once, after the first read of an issue: another writer edits it in between.
	afterRead func()
}

func (f *pullsForge) GetIssue(ctx context.Context, n int64) (forge.Issue, error) {
	is, err := f.Memory.GetIssue(ctx, n)
	if hook := f.afterRead; hook != nil {
		f.afterRead = nil
		hook()
	}
	return is, err
}

func (f *pullsForge) EditPullRequestBody(ctx context.Context, n int64, body string) error {
	f.writes++
	return f.Memory.EditPullRequestBody(ctx, n, body)
}

func (f *pullsForge) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	if f.failList {
		return nil, errors.New("forge unavailable")
	}
	return f.Memory.ListPullRequests(ctx)
}

func (f *pullsForge) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	if f.commentReads == nil {
		f.commentReads = map[int64]int{}
	}
	f.commentReads[n]++
	if f.failComment {
		return nil, errors.New("forge unavailable")
	}
	return f.Memory.ListComments(ctx, n)
}

func newPulls(t *testing.T) (*pullsForge, *bytes.Buffer) {
	t.Helper()
	return &pullsForge{Memory: forge.NewMemory(nil)}, &bytes.Buffer{}
}

func (f *pullsForge) open(t *testing.T, pr forge.PullRequest) forge.PullRequest {
	t.Helper()
	pr, err := f.CreatePullRequest(context.Background(), pr)
	if err != nil {
		t.Fatal(err)
	}
	return pr
}

func syncTicket(f *pullsForge, log *bytes.Buffer, open bool) {
	p := &Pulls{T: f, Bot: "ai-bot", Log: slog.New(slog.NewTextHandler(log, nil))}
	p.Sync(context.Background(), 4, Ticket{Open: open})
}

// The block of an open pull request, whole: a shown handoff, one that /ai apply-ci marked applied,
// and one too large to show in a comment (AC-34: the line-anchored applied marker leaves it as it was).
func TestOpenPullRequestBlockGolden(t *testing.T) {
	p1, p2 := patchFor(ciPath, "a"), patchFor(".github/workflows/x.yaml", "b")
	done := handoff(p2)
	done = cihandoff.AppliedText(done, strings.Index(done, cihandoff.DetailsOpen), cihandoff.Digest(p2), "abc123", "dev")
	f, log := newPulls(t)
	pr := f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4\n\n" + handoff(p1) + done})
	f.AddComment(pr.Number, "ai-bot", tooLargeHandoff)
	syncTicket(f, log, true)
	body := f.Pulls[0].Body
	got := body[strings.Index(body, Begin):]
	want := Begin + "\n---\n<details><summary>Next possible actions</summary>\n\n" +
		"Ticket #4 is in **** (``), workflow `@0`.\n\n" +
		emptyStateCommands +
		"**CI changes to apply** (comment the command on this pull request, newest first):\n\n" +
		"- `.github/workflows/big.yaml`, in [a comment](https://git/pulls/900#issuecomment-900001): too large to apply by command. Apply them by hand, or comment `/ai fix`.\n" +
		"- `/ai apply-ci 4e7f411c6032`: apply the patch to `.gitea/workflows/ci.yaml`, in the description.\n\n" +
		"</details>\n" + End + "\n"
	if got != want {
		t.Errorf("block:\n%s\nwant:\n%s", got, want)
	}
}

func TestPullsSync(t *testing.T) {
	p1, p2 := patchFor(ciPath, "a"), patchFor(".github/workflows/x.yaml", "b")
	t.Run("an open pull request of the ticket ends with its block", func(t *testing.T) {
		f, log := newPulls(t)
		pr := f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4\n\nSummary."})
		syncTicket(f, log, true)
		got := f.Pulls[0].Body
		if !strings.HasPrefix(got, "Closes #4\n\nSummary.\n\n"+Begin) || !strings.HasSuffix(got, End+"\n") || !strings.Contains(got, "Ticket #4 is in") {
			t.Errorf("description of #%d:\n%s", pr.Number, got)
		}
	})
	t.Run("an up to date block is not written again", func(t *testing.T) {
		f, log := newPulls(t)
		f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4"})
		syncTicket(f, log, true)
		syncTicket(f, log, true)
		if f.writes != 1 {
			t.Errorf("writes = %d, want 1", f.writes)
		}
	})
	t.Run("pull requests that are not the ticket's harness pull requests are left alone", func(t *testing.T) {
		f, log := newPulls(t)
		f.open(t, forge.PullRequest{Head: "fix", Body: "Closes #4", Author: "dev"})
		f.open(t, forge.PullRequest{Head: "ai-ci/4-0123456789ab", Body: "Refs #4\n\nThe CI changes."})
		f.open(t, forge.PullRequest{Head: "ai/5-y", Body: "Closes #5"})
		before := []string{f.Pulls[0].Body, f.Pulls[1].Body, f.Pulls[2].Body}
		syncTicket(f, log, true)
		for i, want := range before {
			if f.Pulls[i].Body != want {
				t.Errorf("pull request %d changed:\n%s", i, f.Pulls[i].Body)
			}
		}
	})
	t.Run("each of two pull requests gets the block with its own patches", func(t *testing.T) {
		f, log := newPulls(t)
		f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4\n\n" + handoff(p1)})
		f.open(t, forge.PullRequest{Head: "feature/4-x", Body: "Closes #4"})
		syncTicket(f, log, true)
		if !strings.Contains(f.Pulls[0].Body, "/ai apply-ci "+cihandoff.Digest(p1)) {
			t.Errorf("the first lacks its patch:\n%s", f.Pulls[0].Body)
		}
		if !strings.Contains(f.Pulls[1].Body, Begin) || strings.Contains(f.Pulls[1].Body, "/ai apply-ci") {
			t.Errorf("the second has the block and no patch:\n%s", f.Pulls[1].Body)
		}
	})
	t.Run("patches of the harness's comments come before the description's, a person's are left out", func(t *testing.T) {
		f, log := newPulls(t)
		pr := f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4\n\n" + handoff(p1)})
		f.AddComment(pr.Number, "ai-bot", "Round 2.\n\n"+handoff(p2))
		f.AddComment(pr.Number, "dev", handoff(patchFor(ciPath, "mine")))
		syncTicket(f, log, true)
		got := f.Pulls[0].Body
		d1, d2 := strings.Index(got, cihandoff.Digest(p1)), strings.Index(got, cihandoff.Digest(p2))
		if d2 < 0 || d1 < d2 || !strings.Contains(got, "[a comment]("+pr.URL+"#issuecomment-") {
			t.Errorf("want d2 then d1 with a link:\n%s", got)
		}
		if strings.Contains(got, cihandoff.Digest(patchFor(ciPath, "mine"))) {
			t.Errorf("a person's patch is listed:\n%s", got)
		}
	})
	// AC-10, AC-18: round 2 hands the same file over again in a comment, on texts written before the
	// replaced line existed; the block lists the round-2 patch only, and nothing else is edited.
	t.Run("a round-2 patch replaces the description's", func(t *testing.T) {
		f, log := newPulls(t)
		r2 := patchFor(ciPath, "round 2")
		pr := f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4\n\n" + handoff(p1)})
		f.AddComment(pr.Number, "ai-bot", "Round 2.\n\n"+handoff(r2))
		syncTicket(f, log, true)
		got := f.Pulls[0].Body
		if !strings.Contains(got, "/ai apply-ci "+cihandoff.Digest(r2)) || strings.Contains(got, "/ai apply-ci "+cihandoff.Digest(p1)) {
			t.Errorf("want the round-2 patch only:\n%s", got)
		}
		if !strings.HasPrefix(got, "Closes #4\n\n"+handoff(p1)) {
			t.Errorf("the description's handoff changed:\n%s", got)
		}
	})
	t.Run("an applied patch leaves the block", func(t *testing.T) {
		f, log := newPulls(t)
		f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4\n\n" + handoff(p1)})
		syncTicket(f, log, true)
		if err := f.EditPullRequestBody(context.Background(), f.Pulls[0].Number, applied(f.Pulls[0].Body, p1)); err != nil {
			t.Fatal(err)
		}
		syncTicket(f, log, true)
		if strings.Contains(f.Pulls[0].Body, "/ai apply-ci") {
			t.Errorf("the applied patch is still listed:\n%s", f.Pulls[0].Body)
		}
	})
	t.Run("a handoff too large to show is listed without a command", func(t *testing.T) {
		f, log := newPulls(t)
		f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4\n\n" + tooLargeHandoff})
		syncTicket(f, log, true)
		got := f.Pulls[0].Body
		if !strings.Contains(got, "`.github/workflows/big.yaml`") || strings.Contains(got, "/ai apply-ci") {
			t.Errorf("description:\n%s", got)
		}
	})
	t.Run("a person's edit outside the markers is kept, inside they are overwritten", func(t *testing.T) {
		f, log := newPulls(t)
		f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4"})
		syncTicket(f, log, true)
		edited := strings.Replace(f.Pulls[0].Body, "Closes #4", "Closes #4\n\nMy note.", 1)
		edited = strings.Replace(edited, "Ticket #4 is in", "Tampered with", 1)
		if err := f.EditPullRequestBody(context.Background(), f.Pulls[0].Number, edited); err != nil {
			t.Fatal(err)
		}
		syncTicket(f, log, true)
		got := f.Pulls[0].Body
		if !strings.Contains(got, "My note.") || strings.Contains(got, "Tampered with") || !strings.Contains(got, "Ticket #4 is in") {
			t.Errorf("description:\n%s", got)
		}
	})
	t.Run("unbalanced markers leave the description alone and log the pull request", func(t *testing.T) {
		f, log := newPulls(t)
		body := "Closes #4\n\n" + Begin + "\nhalf a block"
		pr := f.open(t, forge.PullRequest{Head: "ai/4-x", Body: body})
		syncTicket(f, log, true)
		if f.Pulls[0].Body != body {
			t.Errorf("description:\n%s", f.Pulls[0].Body)
		}
		if out := log.String(); !strings.Contains(out, "level=WARN") || !strings.Contains(out, fmt.Sprintf("pull=%d", pr.Number)) {
			t.Errorf("log:\n%s", out)
		}
	})
	t.Run("a closed ticket rewrites the block of its merged pull request, not of one closed unmerged", func(t *testing.T) {
		f, log := newPulls(t)
		f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4"})
		f.open(t, forge.PullRequest{Head: "ai/4-y", Body: "Closes #4"})
		syncTicket(f, log, true)
		unmerged := f.Pulls[1].Body
		f.Pulls[0].Open, f.Pulls[0].Merged = false, true
		f.Pulls[1].Open = false
		syncTicket(f, log, false)
		if got := f.Pulls[0].Body; !strings.Contains(got, "Ticket #4 is done") {
			t.Errorf("merged:\n%s", got)
		}
		if f.Pulls[1].Body != unmerged {
			t.Errorf("closed unmerged changed:\n%s", f.Pulls[1].Body)
		}
	})
	t.Run("a dismissal written after the sync read the description is kept (EC-21, AC-38)", func(t *testing.T) {
		f, log := newPulls(t)
		f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4\n\n" + handoff(p1)})
		f.Pulls[0].Open, f.Pulls[0].Merged = false, true
		f.afterRead = func() {
			body := f.Pulls[0].Body
			dismissed := cihandoff.DismissedText(body, strings.Index(body, cihandoff.DetailsOpen), cihandoff.Digest(p1), "dev")
			if err := f.Memory.EditPullRequestBody(context.Background(), f.Pulls[0].Number, dismissed); err != nil {
				t.Fatal(err)
			}
		}
		syncTicket(f, log, false)
		got := f.Pulls[0].Body
		if cihandoff.DismissedBy(got, cihandoff.Digest(p1)) != "dev" || !strings.Contains(got, "Ticket #4 is done") {
			t.Errorf("description:\n%s", got)
		}
		// The re-read works the handoffs out again from the dismissed text (D-4): the block keeps no
		// line for the handoff just dismissed.
		if strings.Contains(got, "never applied") || strings.Contains(got, "/ai dismiss-ci") {
			t.Errorf("the dismissed handoff is still listed:\n%s", got)
		}
		if f.writes != 1 {
			t.Errorf("writes = %d, want 1", f.writes)
		}
	})
	t.Run("a failed read changes nothing and is logged", func(t *testing.T) {
		for name, set := range map[string]func(*pullsForge){
			"the pull requests": func(f *pullsForge) { f.failList = true },
			"the comments":      func(f *pullsForge) { f.failComment = true },
		} {
			f, log := newPulls(t)
			f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4"})
			set(f)
			syncTicket(f, log, true)
			if f.Pulls[0].Body != "Closes #4" || f.writes != 0 {
				t.Errorf("%s: description %q, writes %d", name, f.Pulls[0].Body, f.writes)
			}
			if out := log.String(); !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "issue=4") || !strings.Contains(out, "error=") {
				t.Errorf("%s: log:\n%s", name, out)
			}
		}
	})
	t.Run("without the harness account nothing is written", func(t *testing.T) {
		f, log := newPulls(t)
		f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4"})
		(&Pulls{T: f, Log: slog.New(slog.NewTextHandler(log, nil))}).Sync(context.Background(), 4, Ticket{Open: true})
		if f.writes != 0 {
			t.Errorf("writes = %d", f.writes)
		}
	})
}

func TestLinkedIssue(t *testing.T) {
	tests := []struct {
		pr   forge.PullRequest
		want int64
		ok   bool
	}{
		{forge.PullRequest{Head: "ai/4-x"}, 4, true},
		{forge.PullRequest{Head: "ai/4"}, 4, true},
		{forge.PullRequest{Head: "feature/7-x", Body: "Closes #7"}, 7, true},
		{forge.PullRequest{Head: "ai-ci/4-0123456789ab", Body: "Refs #4"}, 0, false},
		{forge.PullRequest{Head: "fix"}, 0, false},
	}
	for _, tt := range tests {
		if n, ok := LinkedIssue(tt.pr); n != tt.want || ok != tt.ok {
			t.Errorf("LinkedIssue(%+v) = %d, %t", tt.pr, n, ok)
		}
	}
}

// emptyStateCommands is the command part of the block of a ticket with no workflow state: no step is
// expected, and only `/ai ask` is listed.
const emptyStateCommands = "**Expected next step:**\n\n" +
	"- No step is expected here: use one of the other commands, or wait.\n\n" +
	"**Other commands** (comment on the ticket):\n\n" +
	"- `/ai ask <question>`: ask the assistant about this ticket. **Then:** the ticket stays in ****, and no agent runs: the assistant answers in a comment, and nothing changes.\n\n" +
	costLine + "\n" + migrateLine + "\n"
