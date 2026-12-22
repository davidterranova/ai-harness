package nextactions

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestBuildListsTheWaitingHandoffs(t *testing.T) {
	shown := Waiting{Pull: 900, Digest: "abcdefabcdef", Files: []string{"a.yaml", "b.yaml"}, Where: "the description of #900"}
	large := Waiting{Pull: 901, Files: []string{"big.yaml"}, Where: "[a comment](u#issuecomment-1) on #901"}
	got := Build(Ticket{Waiting: []Waiting{shown, large}})
	want := "**Commands** (comment on the ticket):\n\n" + askLine + "\n" +
		"**CI changes never applied** (the pull request merged without them):\n\n" +
		"- `a.yaml`, `b.yaml`, in the description of #900 (digest `abcdefabcdef`): apply the change in a pull request of your own, or comment `/ai dismiss-ci abcdefabcdef`.\n" +
		"- `big.yaml`, in [a comment](u#issuecomment-1) on #901: too large to show; apply it by hand in a pull request of your own.\n\n</details>"
	if !strings.Contains(got, want) {
		t.Errorf("block:\n%s\nwant it to hold:\n%s", got, want)
	}
	if got := Build(Ticket{}); strings.Contains(got, "never applied") {
		t.Errorf("a ticket with nothing waiting has the section:\n%s", got)
	}
	if got := Build(Ticket{Open: true, Waiting: []Waiting{shown}}); strings.Contains(got, "never applied") {
		t.Errorf("an open ticket has the section:\n%s", got)
	}
}

// mergedPull opens the harness's pull request of ticket 4 with body, and merges it.
func (f *pullsForge) mergedPull(t *testing.T, head, author, body string) forge.PullRequest {
	t.Helper()
	pr := f.open(t, forge.PullRequest{Head: head, Author: author, Body: body})
	for i := range f.Pulls {
		if f.Pulls[i].Number == pr.Number {
			f.Pulls[i].Open, f.Pulls[i].Merged = false, true
		}
	}
	return pr
}

// closedSync syncs closed ticket 4 as its builders do: the ticket's waiting handoffs, then its pull
// requests' blocks, through one Pulls. ok is false when the handoffs could not be read.
func closedSync(f *pullsForge, log *strings.Builder) (ticket []Waiting, ok bool) {
	p := &Pulls{T: f, Bot: "ai-bot", Log: slog.New(slog.NewTextHandler(log, nil))}
	ws, err := p.Waiting(context.Background(), 4)
	p.Sync(context.Background(), 4, Ticket{Waiting: ws})
	return ws, err == nil
}

func TestWaitingAfterTheMerge(t *testing.T) {
	p1, p2 := patchFor(ciPath, "a"), patchFor(".github/workflows/x.yaml", "b")
	d1, d2 := cihandoff.Digest(p1), cihandoff.Digest(p2)
	line := func(where, digest, file string) string {
		return "- `" + file + "`, in " + where + " (digest `" + digest + "`): apply the change in a pull request of your own, or comment `/ai dismiss-ci " + digest + "`.\n"
	}

	t.Run("the merged pull request and the ticket keep the line (AC-31, AC-32)", func(t *testing.T) {
		f, _ := newPulls(t)
		pr := f.mergedPull(t, "ai/4-x", "", "Closes #4\n\n"+handoff(p1))
		var log strings.Builder
		ws, ok := closedSync(f, &log)
		if !ok {
			t.Fatalf("Waiting failed:\n%s", log.String())
		}
		got := f.Pulls[0].Body
		if !strings.Contains(got, "Ticket #4 is done") || !strings.Contains(got, "**CI changes never applied**") || strings.Count(got, "/ai dismiss-ci") != 1 ||
			!strings.Contains(got, line("the description", d1, ciPath)) {
			t.Errorf("pull request block:\n%s", got)
		}
		ticket := Build(Ticket{Waiting: ws})
		if strings.Count(ticket, "/ai dismiss-ci") != 1 || !strings.Contains(ticket, line("the description of #"+itoa(pr.Number), d1, ciPath)) {
			t.Errorf("ticket block:\n%s", ticket)
		}
	})

	t.Run("each merged pull request keeps its own, the ticket lists them all", func(t *testing.T) {
		f, _ := newPulls(t)
		a := f.mergedPull(t, "ai/4-x", "", "Closes #4\n\n"+handoff(p1))
		b := f.mergedPull(t, "feature/4-y", "dev", "Closes #4")
		f.AddComment(b.Number, "ai-bot", "Round 2.\n\n"+handoff(p2))
		f.AddComment(b.Number, "dev", handoff(patchFor(ciPath, "mine")))
		f.mergedPull(t, "ai/5-z", "", "Closes #5\n\n"+handoff(patchFor(ciPath, "other")))
		var log strings.Builder
		ws, _ := closedSync(f, &log)
		if got := f.Pulls[0].Body; !strings.Contains(got, d1) || strings.Contains(got, d2) {
			t.Errorf("#%d block:\n%s", a.Number, got)
		}
		if f.Pulls[1].Body != "Closes #4" {
			t.Errorf("a person's pull request was written:\n%s", f.Pulls[1].Body)
		}
		ticket := Build(Ticket{Waiting: ws})
		cs, err := f.Memory.ListComments(context.Background(), b.Number)
		if err != nil {
			t.Fatal(err)
		}
		c := cs[0]
		if !strings.Contains(ticket, line("the description of #"+itoa(a.Number), d1, ciPath)) ||
			!strings.Contains(ticket, line("[a comment]("+b.URL+"#issuecomment-"+itoa(c.ID)+") on #"+itoa(b.Number), d2, ".github/workflows/x.yaml")) ||
			strings.Count(ticket, "/ai dismiss-ci") != 2 {
			t.Errorf("ticket block:\n%s", ticket)
		}
	})

	t.Run("a dismissed or applied handoff leaves both blocks (AC-33)", func(t *testing.T) {
		for name, act := range map[string]func(*pullsForge){
			"dismissed": func(f *pullsForge) {
				body := f.Pulls[0].Body
				dismissed := cihandoff.DismissedText(body, strings.Index(body, cihandoff.DetailsOpen), d1, "dev")
				if err := f.Memory.EditPullRequestBody(context.Background(), f.Pulls[0].Number, dismissed); err != nil {
					t.Fatal(err)
				}
			},
			"applied by a person's commit": func(f *pullsForge) { f.SetFile("main", ciPath, "a\n") },
		} {
			f, _ := newPulls(t)
			f.mergedPull(t, "ai/4-x", "", "Closes #4\n\n"+handoff(p1))
			var log strings.Builder
			closedSync(f, &log)
			if !strings.Contains(f.Pulls[0].Body, "/ai dismiss-ci") {
				t.Fatalf("%s: no line before:\n%s", name, f.Pulls[0].Body)
			}
			act(f)
			ws, _ := closedSync(f, &log)
			if got := f.Pulls[0].Body; strings.Contains(got, "never applied") || !strings.Contains(got, "Ticket #4 is done") {
				t.Errorf("%s: pull request block:\n%s", name, got)
			}
			if len(ws) != 0 {
				t.Errorf("%s: ticket waits for %+v", name, ws)
			}
		}
	})

	t.Run("a dismissal during the sync drops the line from the pull request and from the ticket read after it (TD-7, D-4)", func(t *testing.T) {
		f, _ := newPulls(t)
		f.mergedPull(t, "ai/4-x", "", "Closes #4\n\n"+handoff(p1))
		p := &Pulls{T: f, Bot: "ai-bot", Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		before, err := p.Waiting(context.Background(), 4)
		if err != nil || len(before) != 1 {
			t.Fatalf("before the dismissal: %+v, %v", before, err)
		}
		f.afterRead = func() {
			body := f.Pulls[0].Body
			dismissed := cihandoff.DismissedText(body, strings.Index(body, cihandoff.DetailsOpen), d1, "dev")
			if err := f.Memory.EditPullRequestBody(context.Background(), f.Pulls[0].Number, dismissed); err != nil {
				t.Fatal(err)
			}
		}
		p.Sync(context.Background(), 4, Ticket{Waiting: before})
		if got := f.Pulls[0].Body; cihandoff.DismissedBy(got, d1) != "dev" || strings.Contains(got, "never applied") || strings.Contains(got, "/ai dismiss-ci") {
			t.Errorf("pull request block:\n%s", got)
		}
		if after, err := p.Waiting(context.Background(), 4); err != nil || len(after) != 0 {
			t.Errorf("the ticket still waits for %+v (%v)", after, err)
		}
	})

	t.Run("a handoff too large to show names its files, without a command (AC-36)", func(t *testing.T) {
		f, _ := newPulls(t)
		pr := f.mergedPull(t, "ai/4-x", "", "Closes #4\n\n"+tooLargeHandoff)
		var log strings.Builder
		ws, _ := closedSync(f, &log)
		want := "- `.github/workflows/big.yaml`, in %s: too large to show; apply it by hand in a pull request of your own.\n"
		if got := f.Pulls[0].Body; !strings.Contains(got, strings.Replace(want, "%s", "the description", 1)) || strings.Contains(got, "/ai dismiss-ci") {
			t.Errorf("pull request block:\n%s", got)
		}
		if got := Build(Ticket{Waiting: ws}); !strings.Contains(got, strings.Replace(want, "%s", "the description of #"+itoa(pr.Number), 1)) || strings.Contains(got, "/ai dismiss-ci") {
			t.Errorf("ticket block:\n%s", got)
		}
	})

	t.Run("an unreadable default branch leaves the block as it was (AC-37)", func(t *testing.T) {
		for name, set := range map[string]func(*pullsForge){
			"a file":       func(f *pullsForge) { f.failFile = true },
			"the comments": func(f *pullsForge) { f.failComment = true },
		} {
			f, _ := newPulls(t)
			f.mergedPull(t, "ai/4-x", "", "Closes #4\n\n"+handoff(p1))
			var log strings.Builder
			closedSync(f, &log)
			before := f.Pulls[0].Body
			f.SetFile("main", ciPath, "a\n")
			set(f)
			if _, ok := closedSync(f, &log); ok {
				t.Errorf("%s: Waiting did not fail", name)
			}
			if f.Pulls[0].Body != before || f.writes != 1 {
				t.Errorf("%s: writes %d, block:\n%s", name, f.writes, f.Pulls[0].Body)
			}
			if out := log.String(); !strings.Contains(out, "level=ERROR") || !strings.Contains(out, "issue=4") {
				t.Errorf("%s: log:\n%s", name, out)
			}
		}
	})

	t.Run("the handoffs are read once per ticket", func(t *testing.T) {
		f, _ := newPulls(t)
		pr := f.mergedPull(t, "ai/4-x", "", "Closes #4\n\n"+handoff(p1))
		p := &Pulls{T: f, Bot: "ai-bot"}
		for i := 0; i < 2; i++ {
			if _, err := p.Waiting(context.Background(), 4); err != nil {
				t.Fatal(err)
			}
		}
		p.Sync(context.Background(), 4, Ticket{})
		if f.commentReads[pr.Number] != 1 || f.fileReads != 1 {
			t.Errorf("comment reads %d, file reads %d, want 1 and 1", f.commentReads[pr.Number], f.fileReads)
		}
	})
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func (f *pullsForge) FileContent(ctx context.Context, branch, path string) (string, string, error) {
	f.fileReads++
	if f.failFile {
		return "", "", errors.New("forge unavailable")
	}
	return f.Memory.FileContent(ctx, branch, path)
}
