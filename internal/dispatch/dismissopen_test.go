package dispatch

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// heldPull is the bot's open pull request of ticket #4 with the handoff in its description, held by
// the engine: a draft whose description starts with the block.
func (e *dismissEnv) heldPull(t *testing.T) forge.PullRequest {
	t.Helper()
	pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
	if note := e.svc.holdPull(context.Background(), 4, pr); note != "" {
		t.Fatalf("hold: %s", note)
	}
	if got := pull(t, e.mem, pr.Number); !got.Draft || gateOf(got.Body) == "" {
		t.Fatalf("draft %t, description:\n%s", got.Draft, got.Body)
	}
	return pr
}

// statusForge counts the calls that change the draft status of a pull request.
type statusForge struct {
	*forge.Memory
	mu    sync.Mutex
	calls []string
}

func (f *statusForge) MarkPullRequestDraft(ctx context.Context, n int64) error {
	f.mu.Lock()
	f.calls = append(f.calls, fmt.Sprintf("draft #%d", n))
	f.mu.Unlock()
	return f.Memory.MarkPullRequestDraft(ctx, n)
}

func (f *statusForge) MarkPullRequestReady(ctx context.Context, n int64) error {
	f.mu.Lock()
	f.calls = append(f.calls, fmt.Sprintf("ready #%d", n))
	f.mu.Unlock()
	return f.Memory.MarkPullRequestReady(ctx, n)
}

// AC-8, AC-32, FR-5, FR-3, NFR-1, TD-6: `/ai dismiss-ci` of a pending handoff of an open harness pull
// request writes the dismissed marker, writes to no branch, and marks the pull request ready once no
// handoff is pending.
func TestDismissCIOnAnOpenPullRequest(t *testing.T) {
	ctx := context.Background()
	big := ciChanges{".github/workflows/big.yaml": patchFor(".github/workflows/big.yaml", "a\n", strings.Repeat("line\n", ciPatchLimit/5+1))}
	for _, tt := range []struct {
		name string
		// arrange builds the pull request and returns the number the command goes on.
		arrange   func(t *testing.T, e *dismissEnv) (on int64, pr forge.PullRequest)
		wantDraft bool
		wantGate  []string // what the block lists after the command; nil: no block
	}{
		{
			name: "the one pending handoff, command on the pull request (AC-8)",
			arrange: func(t *testing.T, e *dismissEnv) (int64, forge.PullRequest) {
				pr := e.heldPull(t)
				return pr.Number, pr
			},
		},
		{
			name: "the one pending handoff, command on the ticket (AC-8)",
			arrange: func(t *testing.T, e *dismissEnv) (int64, forge.PullRequest) {
				return 4, e.heldPull(t)
			},
		},
		{
			name: "its change is already on the default branch (AC-32)",
			arrange: func(t *testing.T, e *dismissEnv) (int64, forge.PullRequest) {
				e.mem.SetFile("main", ciFile, ciAfter)
				pr := e.heldPull(t)
				return pr.Number, pr
			},
		},
		{
			name: "a handoff too large to show stays pending: the pull request stays a draft",
			arrange: func(t *testing.T, e *dismissEnv) (int64, forge.PullRequest) {
				pr := e.heldPull(t)
				e.mem.AddComment(pr.Number, "ai-bot", ciSection(big, ciNotInDiff, "on the branch"))
				return pr.Number, pr
			},
			wantDraft: true,
			wantGate:  []string{".github/workflows/big.yaml", "make the change by hand"},
		},
		{
			name: "the parent pull request of a split ticket keeps the draft status a person gave it (TD-4)",
			arrange: func(t *testing.T, e *dismissEnv) (int64, forge.PullRequest) {
				e.mem.AddComment(4, "ai-bot", fmt.Sprintf(parentBranchMarker, 4, ciHead))
				pr := e.botPull(t, "Closes #4\n\n"+ciSectionAt(e.ci, ciNotInDiff))
				if err := e.mem.MarkPullRequestDraft(ctx, pr.Number); err != nil {
					t.Fatal(err)
				}
				return pr.Number, pr
			},
			wantDraft: true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newDismissEnv(t)
			on, pr := tt.arrange(t, e)
			_, branchBefore, err := e.mem.FileContent(ctx, ciHead, ciFile)
			if err != nil {
				t.Fatal(err)
			}

			e.dismiss(t, on, "dev", e.digest)

			got := pull(t, e.mem, pr.Number)
			if by := cihandoff.DismissedBy(got.Body, e.digest); by != "dev" {
				t.Errorf("dismissed by %q:\n%s", by, got.Body)
			}
			if got.Draft != tt.wantDraft {
				t.Errorf("draft = %t, want %t", got.Draft, tt.wantDraft)
			}
			gate := gateOf(got.Body)
			if tt.wantGate == nil && strings.Contains(got.Body, nextactions.GateBegin) {
				t.Errorf("the block is left:\n%s", got.Body)
			}
			if tt.wantGate != nil {
				mustContain(t, "the block", gate, tt.wantGate...)
				if strings.Contains(gate, e.digest) {
					t.Errorf("the block still lists the dismissed handoff:\n%s", gate)
				}
			}
			// NFR-1: no branch was written.
			if len(e.work.applies) != 0 || len(e.work.pushed) != 0 || len(e.mem.Commits) != 0 {
				t.Errorf("written: %s, commits %v", e.written(), e.mem.Commits)
			}
			if _, after, err := e.mem.FileContent(ctx, ciHead, ciFile); err != nil || after != branchBefore {
				t.Errorf("the branch moved: %s, %v", after, err)
			}
			reply := lastComment(e.mem, on)
			mustContain(t, "reply", reply, "✅ Dismissed the CI handoff `"+e.digest+"`")
			if strings.Contains(reply, "ai-harness:refused") || strings.Contains(reply, "⚠️") {
				t.Errorf("reply:\n%s", reply)
			}
			if !tt.wantDraft {
				mustContain(t, "log", e.log.String(), "marked the pull request ready", "issue=4", fmt.Sprintf("pull=%d", pr.Number))
			}
		})
	}
}

// AC-13, NFR-2: a pull request that cannot be marked ready after a dismissal leaves the reply saying so.
func TestDismissCIWhenTheReadyMarkFails(t *testing.T) {
	e := newDismissEnv(t)
	pr := e.heldPull(t)
	e.svc.T = readyFailingForge{e.mem}
	e.dismiss(t, pr.Number, "dev", e.digest)
	got := pull(t, e.mem, pr.Number)
	if !got.Draft || strings.Contains(got.Body, nextactions.GateBegin) || cihandoff.DismissedBy(got.Body, e.digest) != "dev" {
		t.Errorf("draft %t, description:\n%s", got.Draft, got.Body)
	}
	mustContain(t, "reply", lastComment(e.mem, pr.Number), "✅ Dismissed the CI handoff", "could not be marked ready", "mark it ready by hand")
	mustContain(t, "log", e.log.String(), "level=WARN", "cannot mark the pull request ready", "error=")
}

// AC-27, EC-13: a waiting handoff of a merged harness pull request is dismissed as before, with no
// call that changes a draft status.
func TestDismissCIOnAMergedPullRequestLeavesTheDraftStatus(t *testing.T) {
	e := newDismissEnv(t)
	pr := e.mergedPull(t)
	f := &statusForge{Memory: e.mem}
	e.svc.T = f
	e.dismiss(t, pr.Number, "dev", e.digest)
	if by := cihandoff.DismissedBy(pull(t, e.mem, pr.Number).Body, e.digest); by != "dev" {
		t.Errorf("dismissed by %q", by)
	}
	mustContain(t, "reply", lastComment(e.mem, pr.Number), "✅ Dismissed the CI handoff")
	if len(f.calls) != 0 {
		t.Errorf("draft status calls: %v", f.calls)
	}
}

// hookForge runs before once, right before the first write of a description: between the read and
// the write of the release step that follows a command's marker.
type hookForge struct {
	*forge.Memory
	before func()
}

func (f *hookForge) EditPullRequestBody(ctx context.Context, n int64, body string) error {
	if hook := f.before; hook != nil {
		f.before = nil
		hook()
	}
	return f.Memory.EditPullRequestBody(ctx, n, body)
}

// AC-16, EC-7, TD-5: `/ai apply-ci` of one pending handoff and `/ai dismiss-ci` of the other run at the
// same time, the other command's marker and release landing between this command's read and write of
// the block: the pull request ends ready, with no block, whichever command finishes first.
func TestApplyAndDismissAtTheSameTimeEndReady(t *testing.T) {
	ctx := context.Background()
	other := ciChanges{".github/workflows/other.yaml": patchFor(".github/workflows/other.yaml", "a\n", "b\n")}
	otherDigest := patchDigest(other.patch())
	for _, outer := range []string{"apply-ci", "dismiss-ci"} {
		t.Run(outer+" finishes last", func(t *testing.T) {
			e := newDismissEnv(t)
			pr := e.botPull(t, "Closes #4")
			e.mem.AddComment(pr.Number, "ai-bot", ciSection(e.ci, ciNotInDiff, "on the branch"))
			e.mem.AddComment(pr.Number, "ai-bot", ciSection(other, ciNotInDiff, "on the branch"))
			if note := e.svc.holdPull(ctx, 4, pr); note != "" {
				t.Fatalf("hold: %s", note)
			}
			if got := pull(t, e.mem, pr.Number); !got.Draft {
				t.Fatal("not held")
			}

			// inner runs the other command to its end, on a service that writes without the hook.
			inner := func(verb, digest string) func() {
				return func() {
					svc := *e.svc
					svc.T = e.mem
					e.mem.AddComment(pr.Number, "dev", "/ai "+verb+" "+digest)
					var cmd Command
					for _, c := range Pending(listComments(t, e.mem, pr.Number), "ai-bot") {
						if c.Verb == verb {
							cmd = c
						}
					}
					cmd.Number = pr.Number
					run := svc.applyCI
					if verb == "dismiss-ci" {
						run = svc.dismissCI
					}
					if err := run(ctx, pr.Number, cmd); err != nil {
						t.Errorf("%s: %v", verb, err)
					}
				}
			}
			if outer == "apply-ci" {
				e.svc.T = &hookForge{Memory: e.mem, before: inner("dismiss-ci", otherDigest)}
				e.mem.AddComment(pr.Number, "dev", "/ai apply-ci "+e.digest)
			} else {
				e.svc.T = &hookForge{Memory: e.mem, before: inner("apply-ci", e.digest)}
				e.mem.AddComment(pr.Number, "dev", "/ai dismiss-ci "+otherDigest)
			}
			if _, err := e.svc.HandleIssue(ctx, pr.Number); err != nil {
				t.Fatalf("HandleIssue: %v", err)
			}

			got := pull(t, e.mem, pr.Number)
			if got.Draft || strings.Contains(got.Body, nextactions.GateBegin) {
				t.Errorf("draft %t, description:\n%s", got.Draft, got.Body)
			}
			comments := strings.Join(e.mem.Comments[pr.Number], "\n")
			if !strings.Contains(comments, "ci-dismissed digest="+otherDigest) || cihandoff.AppliedIn(comments, e.digest) == "" {
				t.Errorf("the markers are not both there:\n%s", comments)
			}
			if n := strings.Count(comments, "✅"); n != 2 {
				t.Errorf("%d successful replies:\n%s", n, comments)
			}
		})
	}
}
