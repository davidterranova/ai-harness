package dispatch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

const (
	ciFile     = ".gitea/workflows/ci.yaml"
	ciBefore   = "on: push\n"
	ciAfter    = "on: [push, pull_request]\n"
	ciHead     = "ai/4-issue-4"
	commitSHA  = "c0ffee123456"
	otherFiles = "somebody else's version\n"
)

// applyEnv is ticket #4 of an onboarded repository whose agent handed over a change to ciFile.
type applyEnv struct {
	mem    *forge.Memory
	svc    *Service
	work   *fakeWork
	ci     ciChanges
	digest string
}

func newApplyEnv(t *testing.T) *applyEnv {
	t.Helper()
	work := &fakeWork{}
	mem, svc := workSetup(t, &scriptRunner{}, work, nil)
	ci := ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)}
	return &applyEnv{mem: mem, svc: svc, work: work, ci: ci, digest: patchDigest(ci.patch())}
}

// botPull is the bot's open pull request of the ticket, on a branch that holds the old file.
func (e *applyEnv) botPull(t *testing.T, body string) forge.PullRequest {
	t.Helper()
	pr, err := e.mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: ciHead, Base: "main", Title: "feat: x", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	e.mem.SetFile(ciHead, ciFile, ciBefore)
	return pr
}

// command posts `/ai apply-ci <args>` by dev on an issue and handles it.
func (e *applyEnv) command(t *testing.T, number int64, args string) {
	t.Helper()
	e.mem.AddComment(number, "dev", "/ai apply-ci "+args)
	if _, err := e.svc.HandleIssue(context.Background(), number); err != nil {
		t.Fatalf("HandleIssue: %v", err)
	}
}

// written lists what a command wrote besides its reply: commits, pushes, pull requests.
func (e *applyEnv) written() string {
	return fmt.Sprintf("%d applies, %d pushes, %d pulls", len(e.work.applies), len(e.work.pushed), len(e.mem.Pulls))
}

func ciSectionAt(ci ciChanges, status string) string {
	return ciSection(ci, status, "somewhere")
}

func TestCISectionOffersTheCommand(t *testing.T) {
	ci := ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)}
	digest := patchDigest(ci.patch())
	if !digestArg.MatchString(digest) {
		t.Fatalf("digest %q is not 12 hexadecimal characters", digest)
	}
	for _, status := range []string{ciNotInDiff, ciRunStopped, ciNotInBranch} {
		if got := ciSectionAt(ci, status); !strings.Contains(got, "To apply it as is, comment `/ai apply-ci "+digest+"`") {
			t.Errorf("%s: no command line:\n%s", status, got)
		}
	}
	big := ciChanges{ciFile: strings.Repeat("+line\n", ciPatchLimit/6+1)}
	if got := ciSectionAt(big, ciNotInDiff); strings.Contains(got, "/ai apply-ci") || !strings.Contains(got, "Make these changes yourself") {
		t.Errorf("a patch over the limit shows a command or no hand instructions:\n%s", got[:300])
	}
}

func TestApplyCIApplies(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		// arrange builds the thread and returns the number the command goes on, the texts' holder
		// (checked for the edit) and the branch the commit must go to.
		arrange func(t *testing.T, e *applyEnv) (on int64, edited func() string)
		branch  string
		newPull bool
	}{
		{
			name: "PR description, command on the PR",
			arrange: func(t *testing.T, e *applyEnv) (int64, func() string) {
				pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
				return pr.Number, func() string { return e.mem.Pulls[0].Body }
			},
			branch: ciHead,
		},
		{
			name: "bot comment on the PR",
			arrange: func(t *testing.T, e *applyEnv) (int64, func() string) {
				pr := e.botPull(t, "Closes #4\n\nfirst run")
				if _, err := e.mem.Comment(ctx, pr.Number, ciSectionAt(e.ci, ciNotInDiff)); err != nil {
					t.Fatal(err)
				}
				return pr.Number, func() string { return e.mem.Comments[pr.Number][0] }
			},
			branch: ciHead,
		},
		{
			name: "stopped run on the ticket, which has an open bot PR",
			arrange: func(t *testing.T, e *applyEnv) (int64, func() string) {
				e.botPull(t, "Closes #4")
				if _, err := e.mem.Comment(ctx, 4, "❓ question\n\n"+ciSectionAt(e.ci, ciRunStopped)); err != nil {
					t.Fatal(err)
				}
				return 4, func() string { return e.mem.Comments[4][0] }
			},
			branch: ciHead,
		},
		{
			name: "stopped run on the ticket, command on its PR",
			arrange: func(t *testing.T, e *applyEnv) (int64, func() string) {
				pr := e.botPull(t, "Closes #4")
				if _, err := e.mem.Comment(ctx, 4, "❓ question\n\n"+ciSectionAt(e.ci, ciRunStopped)); err != nil {
					t.Fatal(err)
				}
				return pr.Number, func() string { return e.mem.Comments[4][0] }
			},
			branch: ciHead,
		},
		{
			name: "CI-only run on the ticket, which has an open bot PR",
			arrange: func(t *testing.T, e *applyEnv) (int64, func() string) {
				e.botPull(t, "Closes #4")
				if _, err := e.mem.Comment(ctx, 4, "❌ failed\n\n"+ciSectionAt(e.ci, ciNotInBranch)); err != nil {
					t.Fatal(err)
				}
				return 4, func() string { return e.mem.Comments[4][0] }
			},
			branch: ciHead,
		},
		{
			name: "CI-only run on the ticket, command on its PR",
			arrange: func(t *testing.T, e *applyEnv) (int64, func() string) {
				pr := e.botPull(t, "Closes #4")
				if _, err := e.mem.Comment(ctx, 4, "❌ failed\n\n"+ciSectionAt(e.ci, ciNotInBranch)); err != nil {
					t.Fatal(err)
				}
				return pr.Number, func() string { return e.mem.Comments[4][0] }
			},
			branch: ciHead,
		},
		{
			name: "CI-only run on a ticket with no open PR",
			arrange: func(t *testing.T, e *applyEnv) (int64, func() string) {
				e.mem.SetFile("main", ciFile, ciBefore)
				if _, err := e.mem.Comment(ctx, 4, "❌ failed\n\n"+ciSectionAt(e.ci, ciNotInBranch)); err != nil {
					t.Fatal(err)
				}
				return 4, func() string { return e.mem.Comments[4][0] }
			},
			newPull: true,
		},
		{
			name: "stopped run on a ticket with no open PR",
			arrange: func(t *testing.T, e *applyEnv) (int64, func() string) {
				e.mem.SetFile("main", ciFile, ciBefore)
				if _, err := e.mem.Comment(ctx, 4, "❓ question\n\n"+ciSectionAt(e.ci, ciRunStopped)); err != nil {
					t.Fatal(err)
				}
				return 4, func() string { return e.mem.Comments[4][0] }
			},
			newPull: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newApplyEnv(t)
			on, edited := tt.arrange(t, e)
			pulls := len(e.mem.Pulls)
			branch := tt.branch
			if tt.newPull {
				branch = "ai-ci/4-" + e.digest
			}

			e.command(t, on, e.digest)

			if len(e.work.applies) != 1 || len(e.work.pushed) != 1 || e.work.pushed[0] != branch {
				t.Fatalf("applies %d, pushed %v, want one commit pushed to %s", len(e.work.applies), e.work.pushed, branch)
			}
			call := e.work.applies[0]
			if call.patch != e.ci.patch() || call.branch != branch {
				t.Errorf("applied %q on %s", call.patch, call.branch)
			}
			if len(call.want) != 1 || call.want[0] != (gitops.PathBlob{Path: ciFile, Blob: forge.BlobSHA(ciAfter)}) {
				t.Errorf("blobs checked = %v", call.want)
			}
			for _, want := range []string{"ci: apply the CI changes handed over in #", "Requested by @dev", "Refs #4"} {
				if !strings.Contains(call.message, want) {
					t.Errorf("commit message lacks %q: %q", want, call.message)
				}
			}
			reply := lastApplyReply(e.mem, on)
			if !strings.Contains(reply, commitSHA) {
				t.Errorf("reply lacks the commit:\n%s", reply)
			}
			// #694: the pushed commit gets a head record, on the ticket wherever the command was.
			if got := applyCICommits(listComments(t, e.mem, 4), "ai-bot", 4); len(got) != 1 || got[0] != defaultHead {
				t.Errorf("commits recorded for /ai apply-ci = %v, want %s", got, defaultHead)
			}
			if tt.newPull {
				if len(e.mem.Pulls) != pulls+1 {
					t.Fatalf("pulls = %+v", e.mem.Pulls)
				}
				pr := e.mem.Pulls[len(e.mem.Pulls)-1]
				if pr.Head != branch || pr.Base != "main" || pr.Author != "ai-bot" || !strings.Contains(pr.Body, "Refs #4") || strings.Contains(strings.ToLower(pr.Body), "closes") ||
					!strings.Contains(pr.Body, "A human reviews and merges") {
					t.Errorf("pull request = %+v", pr)
				}
				if n, linked := LinkedIssue(pr); linked {
					t.Errorf("the CI pull request is linked to ticket #%d", n)
				}
				if !strings.Contains(reply, pr.URL) {
					t.Errorf("reply lacks the pull request's link:\n%s", reply)
				}
				if e.work.base != "main" {
					t.Errorf("branch made from %q", e.work.base)
				}
			} else {
				if len(e.mem.Pulls) != pulls {
					t.Errorf("a pull request was opened: %+v", e.mem.Pulls)
				}
				pr := e.mem.Pulls[0]
				if !strings.Contains(reply, fmt.Sprintf("pull request #%d, %s", pr.Number, pr.URL)) || !strings.Contains(reply, "`"+branch+"`") {
					t.Errorf("reply does not name pull request #%d (%s) and its branch:\n%s", pr.Number, pr.URL, reply)
				}
			}

			text := edited()
			for _, want := range []string{"Applied in `" + commitSHA + "` at @dev's request", "ai-harness:ci-handoff", "diff --git a/" + ciFile, "digest=" + e.digest + " commit=" + commitSHA} {
				if !strings.Contains(text, want) {
					t.Errorf("the handoff lacks %q after the apply:\n%s", want, text)
				}
			}
			if strings.Contains(text, "Read it, then apply it yourself") || strings.Contains(text, "/ai apply-ci") {
				t.Errorf("the apply instructions stay after the apply:\n%s", text)
			}

			// The same command, posted again: the handoff says it is applied, and nothing is written.
			before := e.written()
			e.command(t, on, e.digest)
			if got := e.written(); got != before {
				t.Errorf("a second command wrote: %s, then %s", before, got)
			}
			if !strings.Contains(lastComment(e.mem, on), "were applied in `"+commitSHA+"`") {
				t.Errorf("second reply = %q", lastComment(e.mem, on))
			}
		})
	}
}

// lastApplyReply is the last comment that is not the head record of an apply.
func lastApplyReply(mem *forge.Memory, n int64) string {
	c := mem.Comments[n]
	for i := len(c) - 1; i >= 0; i-- {
		if !headRecordRe.MatchString(c[i]) {
			return c[i]
		}
	}
	return ""
}

// recordOrder notes whether the handoff was already marked applied when the head record was posted.
type recordOrder struct {
	*forge.Memory
	recorded, appliedFirst bool
	fail                   error
}

func (f *recordOrder) Comment(ctx context.Context, n int64, body string) (forge.Comment, error) {
	if headRecordRe.MatchString(body) {
		f.recorded, f.appliedFirst = true, strings.Contains(f.Pulls[0].Body, "Applied in `")
		if f.fail != nil {
			return forge.Comment{}, f.fail
		}
	}
	return f.Memory.Comment(ctx, n, body)
}

// TD-4 of #688: the record comes after the push and before the handoff is marked applied. A commit that
// was already there, a head that cannot be read and a failed write leave none, and the command still ends.
func TestApplyCIRecordsItsCommit(t *testing.T) {
	tests := map[string]struct {
		arrange  func(e *applyEnv, f *recordOrder)
		tried    bool
		recorded int
	}{
		"pushed": {func(*applyEnv, *recordOrder) {}, true, 1},
		"AC-6 the files were already on the branch": {func(e *applyEnv, _ *recordOrder) { e.mem.SetFile(ciHead, ciFile, ciAfter) }, false, 0},
		"the pushed head cannot be read":            {func(e *applyEnv, _ *recordOrder) { e.work.headErr = errors.New("rev-parse: refused") }, false, 0},
		"the record cannot be written":              {func(_ *applyEnv, f *recordOrder) { f.fail = errors.New("comment: refused") }, true, 0},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			e := newApplyEnv(t)
			f := &recordOrder{Memory: e.mem}
			e.svc.T = f
			pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
			tt.arrange(e, f)
			e.command(t, pr.Number, e.digest)
			if f.recorded != tt.tried || f.appliedFirst {
				t.Errorf("record posted: %t, after the applied marker: %t; want %t, false", f.recorded, f.appliedFirst, tt.tried)
			}
			if got := applyCICommits(listComments(t, e.mem, 4), "ai-bot", 4); len(got) != tt.recorded {
				t.Errorf("recorded commits = %v, want %d", got, tt.recorded)
			}
			if !strings.Contains(e.mem.Pulls[0].Body, "Applied in `") {
				t.Errorf("the handoff is not marked applied:\n%s", e.mem.Pulls[0].Body)
			}
		})
	}
}

func TestApplyCIRefuses(t *testing.T) {
	ctx := context.Background()
	big := ciChanges{ciFile: strings.Repeat("+line\n", ciPatchLimit/6+1)}
	tests := []struct {
		name string
		// arrange builds a thread and returns the number to comment on, and the arguments.
		arrange func(t *testing.T, e *applyEnv) (on int64, args string)
		want    string
	}{
		{"no digest", func(t *testing.T, e *applyEnv) (int64, string) { return 4, "" }, "Name the handoff by its digest"},
		{"not a digest", func(t *testing.T, e *applyEnv) (int64, string) { return 4, "xyz" }, "Name the handoff by its digest"},
		{"too short a digest", func(t *testing.T, e *applyEnv) (int64, string) { return 4, "0123456789a" }, "Name the handoff by its digest"},
		{"a digest no handoff has", func(t *testing.T, e *applyEnv) (int64, string) {
			e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
			return 4, "0123456789ab"
		}, "No handoff written by the harness has the digest"},
		{"the text was edited after it was read", func(t *testing.T, e *applyEnv) (int64, string) {
			e.botPull(t, "Closes #4\n\n"+strings.Replace(ciSectionAt(e.ci, ciNotInDiff), "+++ b/"+ciFile+"\n", "+++ b/"+ciFile+"\n+edited\n", 1))
			return 4, e.digest
		}, "No handoff written by the harness has the digest"},
		{"a patch written by a person", func(t *testing.T, e *applyEnv) (int64, string) {
			e.botPull(t, "Closes #4")
			e.mem.AddComment(4, "dev", ciSectionAt(e.ci, ciRunStopped))
			return 4, e.digest
		}, "No handoff written by the harness has the digest"},
		{"the description of a PR a person opened", func(t *testing.T, e *applyEnv) (int64, string) {
			pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
			e.mem.Pulls[0].Author = "dev"
			return pr.Number, e.digest
		}, "No handoff written by the harness has the digest"},
		{"a handoff too large to show", func(t *testing.T, e *applyEnv) (int64, string) {
			if _, err := e.mem.Comment(ctx, 4, ciSectionAt(big, ciNotInBranch)); err != nil {
				t.Fatal(err)
			}
			return 4, e.digest
		}, "apply it by hand"},
		{"a closed pull request", func(t *testing.T, e *applyEnv) (int64, string) {
			pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
			if err := e.mem.ClosePullRequest(ctx, pr.Number); err != nil {
				t.Fatal(err)
			}
			return pr.Number, e.digest
		}, "is closed"},
		{"a merged pull request", func(t *testing.T, e *applyEnv) (int64, string) {
			pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
			e.mem.Pulls[0].Open, e.mem.Pulls[0].Merged = false, true
			return pr.Number, e.digest
		}, "is not open"},
		{"a closed ticket", func(t *testing.T, e *applyEnv) (int64, string) {
			e.mem.SetFile("main", ciFile, ciBefore)
			if _, err := e.mem.Comment(ctx, 4, ciSectionAt(e.ci, ciNotInBranch)); err != nil {
				t.Fatal(err)
			}
			e.mem.SetOpen(4, false)
			return 4, e.digest
		}, "is closed"},
		{"a pull request opened by a person", func(t *testing.T, e *applyEnv) (int64, string) {
			pr := e.botPull(t, "Closes #4")
			e.mem.Pulls[0].Author = "dev"
			if _, err := e.mem.Comment(ctx, pr.Number, ciSectionAt(e.ci, ciNotInDiff)); err != nil {
				t.Fatal(err)
			}
			return pr.Number, e.digest
		}, "was not opened by the harness account"},
		{"a ticket with an agent at work", func(t *testing.T, e *applyEnv) (int64, string) {
			e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
			if err := e.mem.AddIssueLabels(ctx, 4, []string{"ai/working"}); err != nil {
				t.Fatal(err)
			}
			return 4, e.digest
		}, "Post the command again once the run ends"},
		{"a path that is not what the agent started from", func(t *testing.T, e *applyEnv) (int64, string) {
			pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
			e.mem.SetFile(ciHead, ciFile, otherFiles)
			return pr.Number, e.digest
		}, "`" + ciFile + "` on `" + ciHead + "` no longer match"},
		{"a path outside the protected prefixes", func(t *testing.T, e *applyEnv) (int64, string) {
			e.ci = ciChanges{"main.go": patchFor("main.go", "a\n", "b\n")}
			e.digest = patchDigest(e.ci.patch())
			pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
			return pr.Number, e.digest
		}, "not under"},
		{"a path that climbs out of the protected prefix", func(t *testing.T, e *applyEnv) (int64, string) {
			p := ".gitea/../main.go"
			e.ci = ciChanges{p: patchFor(p, "a\n", "b\n")}
			e.digest = patchDigest(e.ci.patch())
			pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
			return pr.Number, e.digest
		}, "not under"},
		{"a renamed path", func(t *testing.T, e *applyEnv) (int64, string) {
			e.ci = ciChanges{ciFile: "diff --git a/" + ciFile + " b/" + ciFile + "\nsimilarity index 90%\nrename from README.md\nrename to " + ciFile + "\n"}
			e.digest = patchDigest(e.ci.patch())
			pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
			return pr.Number, e.digest
		}, "renamed or copied"},
		{"a CI-only report on a ticket whose PR a person opened", func(t *testing.T, e *applyEnv) (int64, string) {
			e.mem.SetFile("main", ciFile, ciBefore)
			e.botPull(t, "Closes #4")
			e.mem.Pulls[0].Author = "dev"
			if _, err := e.mem.Comment(ctx, 4, ciSectionAt(e.ci, ciNotInBranch)); err != nil {
				t.Fatal(err)
			}
			return 4, e.digest
		}, "was not opened by the harness account"},
		{"a CI-only report on a ticket whose PR changed the file", func(t *testing.T, e *applyEnv) (int64, string) {
			e.botPull(t, "Closes #4")
			e.mem.SetFile(ciHead, ciFile, otherFiles)
			if _, err := e.mem.Comment(ctx, 4, ciSectionAt(e.ci, ciNotInBranch)); err != nil {
				t.Fatal(err)
			}
			return 4, e.digest
		}, "`" + ciFile + "` on `" + ciHead + "` no longer match"},
		{"a CI-only report on a ticket with an agent at work", func(t *testing.T, e *applyEnv) (int64, string) {
			e.botPull(t, "Closes #4")
			if _, err := e.mem.Comment(ctx, 4, ciSectionAt(e.ci, ciNotInBranch)); err != nil {
				t.Fatal(err)
			}
			if err := e.mem.AddIssueLabels(ctx, 4, []string{"ai/working"}); err != nil {
				t.Fatal(err)
			}
			return 4, e.digest
		}, "Post the command again once the run ends"},
		{"a new branch that does not hold the patch", func(t *testing.T, e *applyEnv) (int64, string) {
			e.mem.SetFile("main", ciFile, ciBefore)
			e.mem.SetFile("ai-ci/4-"+e.digest, ciFile, otherFiles)
			if _, err := e.mem.Comment(ctx, 4, ciSectionAt(e.ci, ciNotInBranch)); err != nil {
				t.Fatal(err)
			}
			return 4, e.digest
		}, "The branch `ai-ci/4-"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newApplyEnv(t)
			on, args := tt.arrange(t, e)
			pulls := len(e.mem.Pulls)
			var bodies []string
			for _, p := range e.mem.Pulls {
				bodies = append(bodies, p.Body)
			}
			handoffs := fmt.Sprint(e.mem.Comments[4])

			e.command(t, on, args)

			if e.written() != fmt.Sprintf("0 applies, 0 pushes, %d pulls", pulls) {
				t.Errorf("written: %s", e.written())
			}
			reply := lastComment(e.mem, on)
			if !strings.Contains(reply, tt.want) {
				t.Errorf("reply lacks %q:\n%s", tt.want, reply)
			}
			for i, p := range e.mem.Pulls[:pulls] {
				if p.Body != bodies[i] {
					t.Errorf("pull request #%d was edited", p.Number)
				}
			}
			if on != 4 && fmt.Sprint(e.mem.Comments[4]) != handoffs {
				t.Error("the ticket's text was edited")
			}
		})
	}
}

func TestApplyCIFailsOnTheWay(t *testing.T) {
	tests := []struct {
		name     string
		applyErr error
		pushErr  error
		want     string
	}{
		{"git apply fails", fmt.Errorf("%w: error: patch failed", gitops.ErrPatch), nil, "does not apply as it shows"},
		{"a path is not at its blob", fmt.Errorf("%w: x is at 1, not 2", gitops.ErrPatch), nil, "does not apply as it shows"},
		{"the branch moved", nil, errors.New("git push: exit status 1: ! [rejected] HEAD -> ai/4-issue-4 (non-fast-forward)"), "Post the command again"},
		{"the App lacks the Workflows permission", nil, errors.New("git push: exit status 1: refusing to allow a GitHub App to create or update workflow `.github/workflows/ci.yaml` without `workflows` permission"), "**Workflows** permission (read and write)"},
	}
	// The handoff is the PR's description, or a CI-only run's report on the ticket, which goes to the
	// same PR (#543).
	for _, onTicket := range []bool{false, true} {
		for _, tt := range tests {
			t.Run(fmt.Sprintf("%s, handoff on the ticket %t", tt.name, onTicket), func(t *testing.T) {
				e := newApplyEnv(t)
				on := int64(4)
				if onTicket {
					e.botPull(t, "Closes #4")
					if _, err := e.mem.Comment(context.Background(), 4, ciSectionAt(e.ci, ciNotInBranch)); err != nil {
						t.Fatal(err)
					}
				} else {
					on = e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff)).Number
				}
				e.work.applyErr, e.work.pushErr = tt.applyErr, tt.pushErr
				e.command(t, on, e.digest)

				reply := lastComment(e.mem, on)
				if !strings.Contains(reply, tt.want) || !strings.Contains(reply, "Nothing was written.") {
					t.Errorf("reply = %q", reply)
				}
				if len(e.work.pushed) != 0 || len(e.mem.Pulls) != 1 || strings.Contains(e.mem.Pulls[0].Body, "Applied in") ||
					strings.Contains(fmt.Sprint(e.mem.Comments[4]), "Applied in") {
					t.Errorf("something was written: pushed %v, pulls %+v", e.work.pushed, e.mem.Pulls)
				}
				if tt.pushErr != nil && strings.Contains(tt.pushErr.Error(), "workflows") && !strings.Contains(reply, "docs/onboarding.md") {
					t.Errorf("the reply does not point to the docs: %q", reply)
				}
			})
		}
	}
}

// A rerun after a push that was not followed through makes no second commit and completes the edit,
// and, for a new pull request, opens the pull request.
func TestApplyCICompletesAnAppliedChange(t *testing.T) {
	ctx := context.Background()
	t.Run("a PR head already at the new blob", func(t *testing.T) {
		e := newApplyEnv(t)
		pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
		e.mem.SetFile(ciHead, ciFile, ciAfter)
		e.command(t, pr.Number, e.digest)
		if len(e.work.applies) != 0 || len(e.work.pushed) != 0 {
			t.Fatalf("a commit was made: %s", e.written())
		}
		if !strings.Contains(lastComment(e.mem, pr.Number), "already there") || !strings.Contains(e.mem.Pulls[0].Body, "Applied in `") {
			t.Errorf("reply %q, body %q", lastComment(e.mem, pr.Number), e.mem.Pulls[0].Body)
		}
	})
	t.Run("a CI-only report whose ticket's PR head already holds it", func(t *testing.T) {
		e := newApplyEnv(t)
		pr := e.botPull(t, "Closes #4")
		e.mem.SetFile(ciHead, ciFile, ciAfter)
		if _, err := e.mem.Comment(ctx, 4, ciSectionAt(e.ci, ciNotInBranch)); err != nil {
			t.Fatal(err)
		}
		e.command(t, 4, e.digest)
		if e.written() != "0 applies, 0 pushes, 1 pulls" {
			t.Fatalf("written: %s", e.written())
		}
		reply := lastComment(e.mem, 4)
		if !strings.Contains(reply, "already there") || !strings.Contains(reply, fmt.Sprintf("pull request #%d, %s", pr.Number, pr.URL)) || !strings.Contains(reply, "`"+ciHead+"`") {
			t.Errorf("reply = %q", reply)
		}
		if !strings.Contains(e.mem.Comments[4][0], "Applied in `") {
			t.Errorf("handoff = %q", e.mem.Comments[4][0])
		}
	})
	t.Run("a new branch without its pull request", func(t *testing.T) {
		e := newApplyEnv(t)
		e.mem.SetFile("ai-ci/4-"+e.digest, ciFile, ciAfter)
		if _, err := e.mem.Comment(ctx, 4, ciSectionAt(e.ci, ciNotInBranch)); err != nil {
			t.Fatal(err)
		}
		e.command(t, 4, e.digest)
		if len(e.work.applies) != 0 || len(e.mem.Pulls) != 1 || e.mem.Pulls[0].Head != "ai-ci/4-"+e.digest {
			t.Fatalf("applies %d, pulls %+v", len(e.work.applies), e.mem.Pulls)
		}
		if !strings.Contains(lastComment(e.mem, 4), e.mem.Pulls[0].URL) || !strings.Contains(e.mem.Comments[4][0], "Applied in `") {
			t.Errorf("reply %q, handoff %q", lastComment(e.mem, 4), e.mem.Comments[4][0])
		}
	})
	t.Run("a new branch whose pull request is open", func(t *testing.T) {
		e := newApplyEnv(t)
		e.mem.SetFile("ai-ci/4-"+e.digest, ciFile, ciAfter)
		if _, err := e.mem.CreatePullRequest(ctx, forge.PullRequest{Head: "ai-ci/4-" + e.digest, Base: "main", Title: "ci"}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.mem.Comment(ctx, 4, ciSectionAt(e.ci, ciNotInBranch)); err != nil {
			t.Fatal(err)
		}
		e.command(t, 4, e.digest)
		if len(e.mem.Pulls) != 1 || len(e.work.applies) != 0 {
			t.Fatalf("applies %d, pulls %+v", len(e.work.applies), e.mem.Pulls)
		}
	})
}

// A path that changes only its mode has no index line: the blob checks skip it, and git decides.
func TestApplyCISkipsTheBlobChecksOfAModeOnlyPath(t *testing.T) {
	e := newApplyEnv(t)
	const script = ".gitea/scripts/run.sh"
	e.ci = ciChanges{
		ciFile: patchFor(ciFile, ciBefore, ciAfter),
		script: "diff --git a/" + script + " b/" + script + "\nold mode 100644\nnew mode 100755\n",
	}
	e.digest = patchDigest(e.ci.patch())
	pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
	e.command(t, pr.Number, e.digest)
	if len(e.work.applies) != 1 || len(e.work.applies[0].want) != 1 || e.work.applies[0].want[0].Path != ciFile {
		t.Fatalf("applies = %+v", e.work.applies)
	}
}

// The newest handoff with the digest is the one applied and marked.
func TestApplyCIUsesTheNewestHandoffWithTheDigest(t *testing.T) {
	ctx := context.Background()
	e := newApplyEnv(t)
	e.botPull(t, "Closes #4")
	// An older report of a stopped run and a newer one of a CI-only run: both go to the ticket's PR.
	for _, status := range []string{ciRunStopped, ciNotInBranch} {
		if _, err := e.mem.Comment(ctx, 4, ciSectionAt(e.ci, status)); err != nil {
			t.Fatal(err)
		}
	}
	e.command(t, 4, e.digest)
	if len(e.work.pushed) != 1 || e.work.pushed[0] != ciHead {
		t.Fatalf("pushed %v", e.work.pushed)
	}
	if !strings.Contains(e.mem.Comments[4][1], "Applied in `") || strings.Contains(e.mem.Comments[4][0], "Applied in `") {
		t.Errorf("the wrong handoff was edited:\n%q\n%q", e.mem.Comments[4][0], e.mem.Comments[4][1])
	}
}

// Two runs handling one command: the older claim goes on, the younger gives up.
func TestApplyCITwoRunsWriteOnce(t *testing.T) {
	ctx := context.Background()
	e := newApplyEnv(t)
	pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
	cmd := Command{CommentID: 55, Author: "dev", Verb: "apply-ci", Args: e.digest, Number: pr.Number}
	e.mem.AddComment(pr.Number, "ai-bot", "⏳ older claim "+cmd.marker())
	if err := e.svc.applyCI(ctx, pr.Number, cmd); err != nil {
		t.Fatal(err)
	}
	if e.written() != "0 applies, 0 pushes, 1 pulls" {
		t.Errorf("the younger run wrote: %s", e.written())
	}
	if n := len(e.mem.Comments[pr.Number]); n != 2 || e.mem.Authors[pr.Number][1] != "" {
		t.Errorf("the younger claim stays: %q", e.mem.Comments[pr.Number])
	}
}

// A forge that fails midway leaves the command pending: the claim is withdrawn, so a rerun does it.
func TestApplyCIFailureLeavesTheCommandPending(t *testing.T) {
	e := newApplyEnv(t)
	pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
	e.work.pushErr = errors.New("git push: exit status 128: the remote hung up")
	e.mem.AddComment(pr.Number, "dev", "/ai apply-ci "+e.digest)
	if _, err := e.svc.HandleIssue(context.Background(), pr.Number); err == nil || !strings.Contains(err.Error(), "remote hung up") {
		t.Fatalf("HandleIssue = %v", err)
	}
	if got := Pending(listComments(t, e.mem, pr.Number), "ai-bot"); len(got) != 1 {
		t.Fatalf("pending after the failure = %+v", got)
	}
	e.work.pushErr = nil
	if _, err := e.svc.HandleIssue(context.Background(), pr.Number); err != nil {
		t.Fatal(err)
	}
	if len(e.work.pushed) != 1 {
		t.Fatalf("the rerun pushed %v", e.work.pushed)
	}
}

func listComments(t *testing.T, mem *forge.Memory, n int64) []forge.Comment {
	t.Helper()
	cs, err := mem.ListComments(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func TestApplyCICommandGates(t *testing.T) {
	ctx := context.Background()
	t.Run("a commenter without write access is ignored", func(t *testing.T) {
		e := newApplyEnv(t)
		pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
		e.mem.AddComment(pr.Number, "stranger", "/ai apply-ci "+e.digest)
		n, err := e.svc.HandleIssue(ctx, pr.Number)
		if err != nil || n != 0 {
			t.Fatalf("HandleIssue = %d, %v", n, err)
		}
		if e.written() != "0 applies, 0 pushes, 1 pulls" || len(e.mem.Comments[pr.Number]) != 1 {
			t.Errorf("written %s, comments %q", e.written(), e.mem.Comments[pr.Number])
		}
	})
	t.Run("a paused harness declines it", func(t *testing.T) {
		e := newApplyEnv(t)
		pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
		e.svc.Paused = true
		e.command(t, pr.Number, e.digest)
		if e.written() != "0 applies, 0 pushes, 1 pulls" || !strings.Contains(lastComment(e.mem, pr.Number), "The harness is paused") {
			t.Errorf("written %s, reply %q", e.written(), lastComment(e.mem, pr.Number))
		}
	})
	t.Run("a line comment says only ask works", func(t *testing.T) {
		e := newApplyEnv(t)
		pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
		e.mem.AddLineComment(pr.Number, forge.LineComment{Author: "dev", Body: "/ai apply-ci " + e.digest, Path: "main.go", Line: 1})
		if _, err := e.svc.HandleIssue(ctx, pr.Number); err != nil {
			t.Fatal(err)
		}
		if e.written() != "0 applies, 0 pushes, 1 pulls" {
			t.Errorf("written %s", e.written())
		}
		var said bool
		for _, c := range e.mem.Comments[pr.Number] {
			said = said || strings.Contains(c, "Only `/ai ask <question>` works in a line comment")
		}
		for _, l := range e.mem.Lines[pr.Number] {
			said = said || strings.Contains(l.Body, "Only `/ai ask <question>` works in a line comment")
		}
		if !said {
			t.Errorf("no reply says it: %q, %+v", e.mem.Comments[pr.Number], e.mem.Lines[pr.Number])
		}
	})
	t.Run("the help of an unknown command lists it", func(t *testing.T) {
		e := newApplyEnv(t)
		e.command(t, 4, "") // a known verb: usage
		e.mem.AddComment(4, "dev", "/ai nonsense")
		if _, err := e.svc.HandleIssue(ctx, 4); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(lastComment(e.mem, 4), "`/ai apply-ci <digest>`") {
			t.Errorf("help = %q", lastComment(e.mem, 4))
		}
	})
}

// An agent run still reverts the CI changes and hands them over; it never applies them (D13).
func TestAgentRunsNeverApplyCIChanges(t *testing.T) {
	ctx := context.Background()
	runner := &scriptRunner{replies: []agent.Result{{Text: "COMMIT: build: x (#4)\n\ny"}}}
	work := &fakeWork{changed: [][]string{{".gitea/workflows/ci.yaml", ".github/workflows/release.yaml", "Makefile"}, {"Makefile"}}}
	mem, svc := workSetup(t, runner, work, nil)
	if _, err := svc.RunState(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(work.restored) != 2 || len(work.applies) != 0 {
		t.Fatalf("restored %v, applies %d", work.restored, len(work.applies))
	}
	pr, err := mem.FindPullRequest(ctx, work.branch)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"diff --git a/.gitea/workflows/ci.yaml", "diff --git a/.github/workflows/release.yaml", "/ai apply-ci "} {
		if !strings.Contains(pr.Body, want) {
			t.Errorf("the handoff lacks %q:\n%s", want, pr.Body)
		}
	}
	if len(work.pushed) != 1 {
		t.Errorf("pushed %v", work.pushed)
	}

	// `/ai resolve-conflicts` runs the implementer the same way: its CI changes are handed over too.
	rwork := &fakeWork{merges: conflictIn(".gitea/workflows/ci.yaml", "Makefile"),
		changed: [][]string{{".gitea/workflows/ci.yaml", ".github/workflows/release.yaml", "Makefile"}, {"Makefile"}}}
	e := newResolveEnv(t, "status/in-review", rwork, agent.Result{Text: "Makefile: kept both targets"})
	e.command(t, 5, "")
	if len(rwork.restored) != 2 || len(rwork.applies) != 0 || len(rwork.pushed) != 1 {
		t.Fatalf("resolve-conflicts: restored %v, applies %d, pushed %v", rwork.restored, len(rwork.applies), rwork.pushed)
	}
	if !someComment(e.mem, e.pr.Number, "diff --git a/.github/workflows/release.yaml") {
		t.Errorf("resolve-conflicts: no handoff on the pull request: %q", e.mem.Comments[e.pr.Number])
	}
}

func TestPatchBlocksReadBackWhatCISectionWrote(t *testing.T) {
	for _, patch := range []string{
		patchFor(ciFile, ciBefore, ciAfter),
		patchFor(ciFile, "", "run: |\n  ```\n  ````\n") + "+````\n",
	} {
		text := "intro\n\n" + ciSection(ciChanges{ciFile: patch}, ciNotInDiff, "here") + "\nmore\n"
		blocks := cihandoff.Blocks(text)
		if len(blocks) != 1 || blocks[0].Patch != patch {
			t.Errorf("patchBlocks = %+v, want %q", blocks, patch)
		}
	}
}

// A handoff a later handoff of its pull request replaced: in part, `/ai apply-ci` applies its current
// files only and names the skipped ones (TD-2); wholly, it applies its whole patch (A-3).
func TestApplyCIOnAReplacedHandoff(t *testing.T) {
	const otherFile = ".gitea/workflows/other.yaml"
	ctx := context.Background()
	tests := []struct {
		name        string
		round1      ciChanges
		wantInclude []string
		wantBlobs   []gitops.PathBlob
		skipped     bool
	}{
		{
			name:        "partly replaced: the other file only",
			round1:      ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter), otherFile: patchFor(otherFile, ciBefore, ciAfter)},
			wantInclude: []string{otherFile},
			wantBlobs:   []gitops.PathBlob{{Path: otherFile, Blob: forge.BlobSHA(ciAfter)}},
			skipped:     true,
		},
		{
			name:      "wholly replaced: the whole patch",
			round1:    ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)},
			wantBlobs: []gitops.PathBlob{{Path: ciFile, Blob: forge.BlobSHA(ciAfter)}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newApplyEnv(t)
			pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(tt.round1, ciNotInDiff))
			e.mem.SetFile(ciHead, otherFile, ciBefore)
			round2 := ciChanges{ciFile: patchFor(ciFile, ciBefore, "on: [pull_request]\n")}
			c, err := e.mem.Comment(ctx, pr.Number, ciSectionAt(round2, ciNotInDiff))
			if err != nil {
				t.Fatal(err)
			}
			d1, d2 := patchDigest(tt.round1.patch()), patchDigest(round2.patch())
			e.command(t, pr.Number, d1)
			if len(e.work.applies) != 1 {
				t.Fatalf("applies = %+v, reply %q", e.work.applies, lastComment(e.mem, pr.Number))
			}
			call := e.work.applies[0]
			if call.patch != tt.round1.patch() {
				t.Errorf("applied %q, not the whole digested patch", call.patch)
			}
			if fmt.Sprint(call.include) != fmt.Sprint(tt.wantInclude) || fmt.Sprint(call.want) != fmt.Sprint(tt.wantBlobs) {
				t.Errorf("include = %v, blobs = %v", call.include, call.want)
			}
			reply := lastComment(e.mem, pr.Number)
			skip := fmt.Sprintf("Skipped `%s`: its current change is in `%s`, in [a comment](%s#issuecomment-%d)", ciFile, d2, pr.URL, c.ID)
			for what, text := range map[string]string{"reply": reply, "commit message": call.message} {
				if strings.Contains(text, skip) != tt.skipped {
					t.Errorf("the %s names the skipped file: %t, want %t:\n%s", what, !tt.skipped, tt.skipped, text)
				}
			}
			if !strings.Contains(e.mem.Pulls[0].Body, "digest="+d1+" commit="+commitSHA) {
				t.Errorf("the applied marker is missing:\n%s", e.mem.Pulls[0].Body)
			}
		})
	}
}
