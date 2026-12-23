package dispatch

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
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

const ciOther = ".github/workflows/g.yaml"

// replacedEnv is a pull request of ticket #4 whose round 1 handed over a CI patch in its description;
// a later round posts its handoff in a comment, and markReplaced runs as the delivery does.
type replacedEnv struct {
	*applyEnv
	log *bytes.Buffer
	pr  forge.PullRequest
}

// handoffOf is the handoff of a round that changed each path to after.
func handoffOf(after string, paths ...string) (string, string) {
	c := ciChanges{}
	for _, p := range paths {
		c[p] = patchFor(p, ciBefore, after)
	}
	return ciSection(c, ciNotInDiff, "on the branch"), patchDigest(c.patch())
}

func newReplacedEnv(t *testing.T, description string) *replacedEnv {
	t.Helper()
	e := &replacedEnv{applyEnv: newApplyEnv(t), log: &bytes.Buffer{}}
	e.svc.Log = slog.New(slog.NewTextHandler(e.log, nil))
	e.pr = e.botPull(t, "Closes #4\n\n"+description)
	return e
}

// post posts a later round's handoff as the bot and marks what it replaces.
func (e *replacedEnv) post(t *testing.T, handoff string) forge.Comment {
	t.Helper()
	c, err := e.mem.Comment(context.Background(), e.pr.Number, handoff)
	if err != nil {
		t.Fatal(err)
	}
	e.svc.markReplaced(context.Background(), 4, e.pr, c)
	return c
}

func (e *replacedEnv) description() string { return e.mem.Pulls[0].Body }

// writeCountForge counts the writes of texts and can refuse them, or write in between.
type writeCountForge struct {
	*forge.Memory
	writes     int
	refuse     error
	afterRead  func(n int64) // after each GetIssue
	afterWrite func(n int64, body string)
}

func (f *writeCountForge) GetIssue(ctx context.Context, n int64) (forge.Issue, error) {
	is, err := f.Memory.GetIssue(ctx, n)
	if err == nil && f.afterRead != nil {
		f.afterRead(n)
	}
	return is, err
}

func (f *writeCountForge) EditPullRequestBody(ctx context.Context, n int64, body string) error {
	if f.refuse != nil {
		return f.refuse
	}
	f.writes++
	if err := f.Memory.EditPullRequestBody(ctx, n, body); err != nil {
		return err
	}
	if f.afterWrite != nil {
		f.afterWrite(n, body)
	}
	return nil
}

func (f *writeCountForge) EditComment(ctx context.Context, id int64, body string) error {
	f.writes++
	return f.Memory.EditComment(ctx, id, body)
}

func TestARoundMarksTheHandoffsItReplaces(t *testing.T) {
	d1Text, d1 := handoffOf("v1\n", ciFile)
	d1FG, d1fg := handoffOf("v1\n", ciFile, ciOther)
	d2Text, d2 := handoffOf("v2\n", ciFile)

	t.Run("wholly replaced: the apply line gives way to the replaced line (AC-5, AC-6)", func(t *testing.T) {
		e := newReplacedEnv(t, d1Text)
		c := e.post(t, d2Text)
		got := e.description()
		if strings.Contains(got, "`/ai apply-ci "+d1+"`") {
			t.Errorf("the apply line of D1 stays:\n%s", got)
		}
		if !strings.Contains(got, cihandoff.ReplacedLead) || !strings.Contains(got, "`"+d2+"`") || !strings.Contains(got, "#issuecomment-") {
			t.Errorf("the line does not name D2 and its comment:\n%s", got)
		}
		_ = c
		hs := cihandoff.Read([]cihandoff.Text{{Body: got}})
		if len(hs) != 1 || hs[0].Digest != d1 || !strings.Contains(got, cihandoff.Entries(d1Text)[0].From) {
			t.Errorf("the patch or the marker changed: %+v", hs)
		}
		if !strings.Contains(e.log.String(), "marked a CI handoff as replaced") || !strings.Contains(e.log.String(), "digest="+d1) {
			t.Errorf("log:\n%s", e.log.String())
		}
	})
	t.Run("partly replaced: the apply line stays, after the replaced line (AC-7)", func(t *testing.T) {
		e := newReplacedEnv(t, d1FG)
		e.post(t, d2Text)
		got := e.description()
		want := "applying `" + d1fg + "` applies its change to `" + ciOther + "` only; `" + ciFile + "`'s change is in `" + d2 + "`"
		if !strings.Contains(got, want) || !strings.Contains(got, "`/ai apply-ci "+d1fg+"`") {
			t.Errorf("description:\n%s", got)
		}
		if strings.Index(got, cihandoff.ReplacedLead) > strings.Index(got, cihandoff.ApplyLead) {
			t.Errorf("the line is not before the apply paragraph:\n%s", got)
		}
	})
	t.Run("replaced again for the other file: one line, the apply line goes (AC-20)", func(t *testing.T) {
		e := newReplacedEnv(t, d1FG)
		e.post(t, d2Text)
		d3Text, d3 := handoffOf("v3\n", ciOther)
		e.post(t, d3Text)
		got := e.description()
		if strings.Count(got, cihandoff.ReplacedLead) != 1 || !strings.Contains(got, "`"+d2+"`") || !strings.Contains(got, "`"+d3+"`") || strings.Contains(got, "`/ai apply-ci "+d1fg+"`") {
			t.Errorf("description:\n%s", got)
		}
	})
	t.Run("a too-large handoff gets the line after its marker (AC-13)", func(t *testing.T) {
		big := "### CI changes for you to apply\n\n" + handoffMarker(ciChanges{ciFile: patchFor(ciFile, ciBefore, "big\n")}) + "\n\nThe patch is 60 KB, " + cihandoff.TooLarge + ".\n"
		e := newReplacedEnv(t, big)
		e.post(t, d2Text)
		if !strings.Contains(e.description(), "-->\n\n"+cihandoff.ReplacedLead) {
			t.Errorf("description:\n%s", e.description())
		}
	})
	t.Run("a comment of an earlier round is marked too (AC-8)", func(t *testing.T) {
		e := newReplacedEnv(t, "Summary.")
		c2 := e.post(t, d2Text)
		d3Text, d3 := handoffOf("v3\n", ciFile)
		e.post(t, d3Text)
		var body string
		for _, c := range listComments(t, e.mem, e.pr.Number) {
			if c.ID == c2.ID {
				body = c.Body
			}
		}
		if !strings.Contains(body, cihandoff.ReplacedLead) || !strings.Contains(body, "`"+d3+"`") {
			t.Errorf("comment of D2:\n%s", body)
		}
	})
	t.Run("a person's description is never edited (AC-9)", func(t *testing.T) {
		e := newReplacedEnv(t, d1Text)
		e.mem.Pulls[0].Author = "dev"
		e.pr.Author = "dev"
		before := e.description()
		e.post(t, d2Text)
		if e.description() != before {
			t.Errorf("description:\n%s", e.description())
		}
	})
	t.Run("an applied handoff is not edited (AC-14)", func(t *testing.T) {
		applied := cihandoff.AppliedText(d1Text, strings.Index(d1Text, cihandoff.DetailsOpen), d1, "abc123", "dev")
		e := newReplacedEnv(t, applied)
		before := e.description()
		e.post(t, d2Text)
		if e.description() != before {
			t.Errorf("description:\n%s", e.description())
		}
	})
	t.Run("a rerun writes nothing again (AC-19)", func(t *testing.T) {
		e := newReplacedEnv(t, d1Text)
		c := e.post(t, d2Text)
		f := &writeCountForge{Memory: e.mem}
		e.svc.T = f
		e.svc.markReplaced(context.Background(), 4, e.pr, c)
		if f.writes != 0 {
			t.Errorf("%d writes on a rerun", f.writes)
		}
	})
	t.Run("a refused edit logs a warning and goes on (AC-15)", func(t *testing.T) {
		e := newReplacedEnv(t, d1Text)
		e.svc.T = &writeCountForge{Memory: e.mem, refuse: errors.New("forbidden")}
		e.post(t, d2Text)
		log := e.log.String()
		for _, w := range []string{"level=WARN", "issue=4", fmt.Sprintf("pull=%d", e.pr.Number), "error=", "forbidden", "digest=" + d1, "replaced_by="} {
			if !strings.Contains(log, w) {
				t.Errorf("the log lacks %q:\n%s", w, log)
			}
		}
	})
	t.Run("a change made after the delivery read the pull request stays (AC-16)", func(t *testing.T) {
		e := newReplacedEnv(t, d1Text)
		once := true
		e.svc.T = &writeCountForge{Memory: e.mem, afterRead: func(n int64) {
			if once {
				once = false
				_ = e.mem.EditPullRequestBody(context.Background(), n, e.mem.Pulls[0].Body+"\nA person's note.\n")
			}
		}}
		e.post(t, d2Text)
		if got := e.description(); !strings.Contains(got, "A person's note.") || !strings.Contains(got, cihandoff.ReplacedLead) {
			t.Errorf("description:\n%s", got)
		}
	})
}

// AC-22: the replaced line, built from a read made before `/ai apply-ci D1` wrote its marker, lands
// right after that write; the command reads its text back and writes the marker again.
func TestTheAppliedMarkerSurvivesAConcurrentReplacedLine(t *testing.T) {
	d1Text, d1 := handoffOf("v1\n", ciFile, ciOther)
	d2Text, _ := handoffOf("v2\n", ciFile)
	e := newReplacedEnv(t, d1Text)
	c, err := e.mem.Comment(context.Background(), e.pr.Number, d2Text)
	if err != nil {
		t.Fatal(err)
	}
	stale := e.description()
	once := true
	e.svc.T = &writeCountForge{Memory: e.mem, afterWrite: func(n int64, _ string) {
		if once {
			once = false
			hs := cihandoff.Read([]cihandoff.Text{{Body: stale}, {Body: d2Text, CommentID: c.ID, Where: "[a comment](u)"}})
			_ = e.mem.EditPullRequestBody(context.Background(), n, cihandoff.ReplacedText(stale, hs[0], cihandoff.ReplacedLine(hs[0], hs)))
		}
	}}
	h := ciHandoff{ciSource: ciSource{text: stale, number: e.pr.Number, pull: true}, start: strings.Index(stale, cihandoff.DetailsOpen)}
	if err := e.svc.markApplied(context.Background(), h, d1, "abc123", "dev"); err != nil {
		t.Fatal(err)
	}
	got := e.description()
	if cihandoff.AppliedIn(got, d1) != "abc123" {
		t.Errorf("the applied marker is gone:\n%s", got)
	}
	pr := e.mem.Pulls[0]
	for _, p := range nextactions.CurrentPatches(nextactions.BotTexts(pr, listComments(t, e.mem, pr.Number), "ai-bot")) {
		if p.Digest == d1 {
			t.Errorf("the block lists D1: %+v", p)
		}
	}
}

// A round of a pull request whose description holds a round-1 handoff of the same file: a refused
// handoff comment edits nothing (AC-17); a refused edit of the description leaves the round delivered,
// with a warning (AC-15).
func TestARoundThatCannotMarkStillDelivers(t *testing.T) {
	earlier := ciSection(ciChanges{ciOnlyPath: "diff --git a/" + ciOnlyPath + " b/" + ciOnlyPath + "\n+round 1\n"}, ciNotInDiff, "on the branch")
	boom := errors.New("forge down")
	tests := []struct {
		name                string
		commentErr, editErr error
		failed              bool
	}{
		{"the handoff comment is refused (AC-17)", boom, nil, true},
		{"the edit of the description is refused (AC-15)", nil, boom, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, _, svc, pr := ciRoundSetup(t, "COMMIT: ci: x (#4)\n\nDone.")
			body := "Closes #4\n\n" + earlier
			if err := mem.EditPullRequestBody(context.Background(), pr.Number, body); err != nil {
				t.Fatal(err)
			}
			var log bytes.Buffer
			svc.Log = slog.New(slog.NewTextHandler(&log, nil))
			svc.T = &pullFailingForge{Memory: mem, pull: pr.Number, commentErr: tt.commentErr, editErr: tt.editErr}
			runState(t, svc)
			if !strings.HasPrefix(mem.Pulls[0].Body, body) || strings.Contains(mem.Pulls[0].Body, cihandoff.ReplacedLead) {
				t.Errorf("description:\n%s", mem.Pulls[0].Body)
			}
			if is := ticket4(t, mem); is.HasLabel("ai/failed") != tt.failed {
				t.Errorf("labels = %v", is.Labels)
			}
			if !tt.failed {
				for _, w := range []string{"level=WARN", "cannot mark a CI handoff as replaced", "issue=4", fmt.Sprintf("pull=%d", pr.Number), "error="} {
					if !strings.Contains(log.String(), w) {
						t.Errorf("the log lacks %q:\n%s", w, log.String())
					}
				}
			}
		})
	}
}
