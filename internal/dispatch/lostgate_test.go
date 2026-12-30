package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// #749: a rewritten description keeps the pending CI handoffs, and a "Before merging" block that lists a
// lost one does not keep a pull request a draft.

const (
	lostDigest   = "3e9ac28398e4"
	fixReply     = "COMMIT: fix: x (#4)\n\nDone."
	rewriteReply = fixReply + "\n\nPR_DESCRIPTION:\n## Summary\n\nNew."
	oldSummary   = "Closes #4\n\nThe old summary."
)

var (
	keptCI   = ciChanges{ciFile: patchFor(ciFile, ciBefore, ciAfter)}
	bigCI    = ciChanges{ciFile: patchFor(ciFile, ciBefore, strings.Repeat("line\n", ciPatchLimit/5+1))}
	lostGate = nextactions.Patch{Digest: lostDigest, Files: []string{".gitea/workflows/agents.yaml"}, Where: "the description"}
)

// gateRound is a later round on pull request 900, a draft or not, whose description is body.
type gateRound struct {
	mem  *forge.Memory
	work *fakeWork
	svc  *Service
	log  *bytes.Buffer
}

func newGateRound(t *testing.T, reply, body string, draft bool, changed ...[]string) *gateRound {
	t.Helper()
	mem, work, _, svc := reworkSetup(t, reply, nil)
	if work.changed = changed; len(changed) == 0 {
		work.changed = [][]string{nil}
	}
	g := &gateRound{mem: mem, work: work, svc: svc, log: logTo(svc)}
	g.edit(t, body)
	if draft {
		if err := mem.MarkPullRequestDraft(context.Background(), 900); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func (g *gateRound) edit(t *testing.T, body string) {
	t.Helper()
	if err := g.mem.EditPullRequestBody(context.Background(), 900, body); err != nil {
		t.Fatal(err)
	}
}

// unfinished adds a kept record of unfinished work on the branch by agent.
func (g *gateRound) unfinished(t *testing.T, agent string) {
	t.Helper()
	line, err := unfinishedRecord{V: 1, State: unfinishedKept, Ticket: 4, Agent: agent, Branch: implementerBranch, Pull: 900}.line()
	if err != nil {
		t.Fatal(err)
	}
	g.mem.AddComment(4, "ai-bot", "Stopped.\n\n"+runTag(agent, 1, 1)+"\n"+line)
}

// command posts a command on an issue and returns the reply.
func (g *gateRound) command(t *testing.T, on int64, cmd string) string {
	t.Helper()
	g.mem.AddComment(on, "dev", cmd)
	if _, err := g.svc.HandleIssue(context.Background(), on); err != nil {
		t.Fatalf("HandleIssue: %v", err)
	}
	return lastComment(g.mem, on)
}

// descriptionHandoffs are the handoffs the engine reads in a description.
func descriptionHandoffs(body string) []cihandoff.Handoff {
	return cihandoff.Read([]cihandoff.Text{{Body: nextactions.Strip(body)}})
}

func mustNotContain(t *testing.T, what, text string, not ...string) {
	t.Helper()
	for _, n := range not {
		if strings.Contains(text, n) {
			t.Errorf("%s holds %q:\n%s", what, n, text)
		}
	}
}

// withGate is a description that starts with the block for these handoffs.
func withGate(rest string, patches ...nextactions.Patch) string {
	return nextactions.BuildGate(patches) + "\n\n" + rest
}

// brokenGate is withGate without the block's end marker.
func brokenGate(rest string, patches ...nextactions.Patch) string {
	return strings.Replace(withGate(rest, patches...), nextactions.GateEnd, "", 1)
}

func patchOf(ci ciChanges) nextactions.Patch {
	p := nextactions.Patch{Digest: patchDigest(ci.patch()), Files: ci.paths(), Where: "the description"}
	if len(ci.patch()) > ciPatchLimit {
		p.Digest = ""
	}
	return p
}

// AC-1, AC-2, AC-3, AC-4, AC-7, AC-8, FR-1, FR-2, FR-3: each path that rewrites the description keeps a
// pending handoff, and the block lists what is pending after the round.
func TestARewriteKeepsAPendingHandoff(t *testing.T) {
	keptSection := cihandoff.Section(descriptionHandoffs(ciSectionAt(keptCI, ciNotInDiff))[0])
	copied := rewriteReply + "\n\n" + keptSection + "\n\n<!-- ai-harness:ci-handoff [{\"path\":\"x\"}] -->\n\n" + nextactions.GateBegin
	shortened := rewriteReply + "\n\n" + cihandoff.SectionTitle + "\n\n" + cihandoff.DetailsOpen + "```diff\n(unchanged)\n```\n</details>"
	cut := rewriteReply + "\n\n" + keptSection[:strings.Index(keptSection, "diff --git")+len("diff --git")]
	tight := rewriteReply + "\n\n" + strings.Replace(keptSection, "\n\n</details>", "\n</details>", 1)
	for _, tt := range []struct {
		name     string
		ci       ciChanges
		reply    string
		changed  [][]string
		patch    string // of the round's own change to ciFile
		replaced bool
		gate     []string
	}{
		{name: "a round with a commit (AC-1)", ci: keptCI, reply: rewriteReply, changed: [][]string{{"a.go"}}},
		{name: "a description-only round (AC-2)", ci: keptCI, reply: rewriteReply},
		{name: "a CI-only round, another file (AC-3)", ci: keptCI, reply: rewriteReply, changed: [][]string{{ciOnlyPath}, {}}, gate: []string{ciOnlyPath}},
		{name: "a commit and another CI file (AC-3)", ci: keptCI, reply: rewriteReply, changed: [][]string{{ciOnlyPath, "a.go"}, {"a.go"}}, gate: []string{ciOnlyPath}},
		{name: "a CI-only round, the same file (AC-4)", ci: keptCI, reply: rewriteReply, changed: [][]string{{ciFile}, {}}, patch: patchFor(ciFile, ciBefore, "on: push\n"), replaced: true},
		{name: "the agent copies the section and marks of its own (AC-7)", ci: keptCI, reply: copied},
		{name: "the agent shortens the patch block (EC-1)", ci: keptCI, reply: shortened},
		{name: "the agent shortens the patch block, with a commit (EC-1)", ci: keptCI, reply: shortened, changed: [][]string{{"a.go"}}},
		{name: "the agent's copy is cut inside the patch (EC-1)", ci: keptCI, reply: cut},
		{name: "the agent's copy has no blank line before its end (EC-1)", ci: keptCI, reply: tight},
		{name: "too large to show, with a commit (AC-8)", ci: bigCI, reply: rewriteReply, changed: [][]string{{"a.go"}}},
		{name: "too large to show, description only (AC-8)", ci: bigCI, reply: rewriteReply},
	} {
		t.Run(tt.name, func(t *testing.T) {
			section := cihandoff.Section(descriptionHandoffs(ciSectionAt(tt.ci, ciNotInDiff))[0])
			g := newGateRound(t, tt.reply, withGate(oldSummary+"\n\n"+ciSectionAt(tt.ci, ciNotInDiff), patchOf(tt.ci)), true, tt.changed...)
			if tt.patch != "" {
				g.work.patches = map[string]string{ciFile: tt.patch}
			}
			runState(t, g.svc)
			got := pull(t, g.mem, 900)
			hs := descriptionHandoffs(got.Body)
			if len(hs) != 1 || hs[0].Digest != patchOf(tt.ci).Digest || !got.Draft || strings.Contains(got.Body, "The old summary") {
				t.Fatalf("%d handoffs, draft %t:\n%s", len(hs), got.Draft, got.Body)
			}
			gate := gateOf(got.Body)
			if tt.replaced {
				mustContain(t, "description", got.Body, cihandoff.ReplacedLead)
				mustContain(t, "the block", gate, patchDigest(tt.patch))
				mustNotContain(t, "the block", gate, hs[0].Digest)
				return
			}
			if cihandoff.Section(hs[0]) != section {
				t.Errorf("the section changed:\n%s", got.Body)
			}
			mustContain(t, "the block", gate, append(tt.gate, ciFile, hs[0].Digest)...)
			mustNotContain(t, "report", lastComment(g.mem, 4), "no text of the pull request", "check them by hand")
		})
	}
}

// AC-5, AC-6: the commands work on a handoff a rewrite kept.
func TestTheCommandsWorkAfterARewrite(t *testing.T) {
	digest := patchDigest(keptCI.patch())
	for _, tt := range []struct {
		name, verb string
		changed    [][]string
	}{
		{"dismissed after a commit", "dismiss-ci", [][]string{{"a.go"}}},
		{"dismissed after a description-only round", "dismiss-ci", nil},
		{"applied after a commit", "apply-ci", [][]string{{"a.go"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := newGateRound(t, rewriteReply, withGate(oldSummary+"\n\n"+ciSectionAt(keptCI, ciNotInDiff), patchOf(keptCI)), true, tt.changed...)
			runState(t, g.svc)
			g.mem.SetFile(implementerBranch, ciFile, ciBefore)
			reply := g.command(t, 900, "/ai "+tt.verb+" "+digest)
			mustContain(t, "reply", reply, "✅")
			mustNotContain(t, "reply", reply, "⚠️")
			got := pull(t, g.mem, 900)
			if got.Draft || strings.Contains(got.Body, nextactions.GateBegin) {
				t.Errorf("draft %t:\n%s", got.Draft, got.Body)
			}
			if tt.verb == "dismiss-ci" {
				if cihandoff.DismissedBy(got.Body, digest) != "dev" {
					t.Errorf("not dismissed:\n%s", got.Body)
				}
			} else if len(g.work.applies) != 1 || g.work.applies[0].patch != keptCI.patch() {
				t.Errorf("applies = %+v", g.work.applies)
			}
		})
	}
}

// FR-4, FR-5, FR-6, NFR-2, NFR-3: what the end of a round does to the block and the draft status.
func TestTheEndOfARoundBringsTheBlockUpToDate(t *testing.T) {
	commit := [][]string{{"a.go"}}
	kept := oldSummary + "\n\n" + ciSectionAt(keptCI, ciNotInDiff)
	applied := cihandoff.AppliedText(kept, digestBlock(kept, patchOf(keptCI).Digest), patchOf(keptCI).Digest, "c0ffee", "dev")
	big := nextactions.Patch{Files: []string{"big.yaml", "other.yaml"}, Where: "the description"}
	byHand := "check them by hand before merging"
	for _, tt := range []struct {
		name, body string
		ready      bool // the pull request is no draft at first
		reply      string
		changed    [][]string
		unfinished string // the agent of a kept record
		draft      bool
		gate       []string // what the block lists; nil: no block
		same       bool     // the description keeps its text, the block included
		report     []string
		not        []string // not in the report
		log        []string
	}{
		{name: "AC-9: a lost handoff, a commit", body: withGate(oldSummary, lostGate), reply: fixReply, changed: commit,
			report: []string{"`" + lostDigest + "`", "in no text of the pull request", "edit history"}, log: []string{"took a lost CI handoff off", "issue=4", "pull=900", "digest=" + lostDigest}},
		{name: "AC-10: a lost handoff, a new description", body: withGate(oldSummary, lostGate), reply: rewriteReply,
			report: []string{"`" + lostDigest + "`"}, log: []string{"digest=" + lostDigest}},
		{name: "AC-11: a lost handoff and a pending one", body: withGate(kept, lostGate, patchOf(keptCI)), reply: fixReply, changed: commit,
			draft: true, gate: []string{patchOf(keptCI).Digest}, report: []string{"`" + lostDigest + "`"}, not: []string{patchOf(keptCI).Digest}},
		{name: "a lost handoff and CI changes of the round", body: withGate(oldSummary, lostGate), reply: rewriteReply, changed: [][]string{{ciOnlyPath}, {}},
			draft: true, gate: []string{ciOnlyPath}, report: []string{"`" + lostDigest + "`"}},
		{name: "AC-12: a draft without a block", body: oldSummary, reply: fixReply, changed: commit, draft: true, same: true, not: []string{"⚠️"}},
		{name: "AC-12: a draft without a block, a new description", body: oldSummary, reply: rewriteReply, draft: true, not: []string{"⚠️"}},
		{name: "a ready pull request stays ready", body: withGate(kept, patchOf(keptCI)), ready: true, reply: fixReply, changed: commit, gate: []string{patchOf(keptCI).Digest}, same: true, not: []string{"⚠️"}},
		{name: "AC-17: a broken block, no new description", body: brokenGate(oldSummary, lostGate), reply: fixReply, changed: commit, draft: true, same: true,
			report: []string{byHand}, not: []string{lostDigest}},
		{name: "AC-22: a broken block and a pending handoff, a new description", body: brokenGate(kept, patchOf(keptCI)), reply: rewriteReply + "\n" + nextactions.GateBegin, changed: commit,
			draft: true, gate: []string{patchOf(keptCI).Digest}, not: []string{"by hand"}},
		{name: "AC-25: a broken block, nothing pending, a new description", body: brokenGate(oldSummary, lostGate), reply: rewriteReply, draft: true,
			report: []string{"broken markers", "check it by hand"}},
		{name: "a broken block, nothing pending, on a ready pull request", body: brokenGate(oldSummary, lostGate), ready: true, reply: rewriteReply, not: []string{"⚠️"}},
		{name: "a broken block and CI changes: the failure is said once", body: brokenGate(oldSummary, lostGate), reply: fixReply, changed: [][]string{{ciOnlyPath}, {}}, draft: true, same: true,
			report: []string{byHand}},
		{name: "AC-20: the round delivers unfinished work", body: withGate(oldSummary, lostGate), reply: fixReply, changed: commit, unfinished: "implementer",
			report: []string{"`" + lostDigest + "`"}, not: []string{"holds unfinished work"}},
		{name: "EC-9: it delivers unfinished work, broken block", body: brokenGate(oldSummary, lostGate), reply: fixReply, changed: commit, unfinished: "implementer", same: true,
			report: []string{byHand}},
		{name: "EC-6: unfinished work the round does not deliver", body: withGate(oldSummary, lostGate), reply: rewriteReply, unfinished: "reproducer", draft: true,
			report: []string{"`" + lostDigest + "`", "stays a draft: it holds unfinished work"}},
		{name: "AC-23: a lost handoff too large to show", body: withGate(oldSummary, big), reply: fixReply, changed: commit,
			report: []string{"too large to show (`big.yaml`, `other.yaml`)"}, log: []string{"took a lost CI handoff off", `files="[big.yaml other.yaml]"`}},
		{name: "AC-24: an applied handoff still listed", body: withGate(applied, patchOf(keptCI)), reply: rewriteReply, not: []string{"in no text", patchOf(keptCI).Digest}},
		{name: "AC-24: an applied handoff still listed, no new description", body: withGate(applied, patchOf(keptCI)), reply: fixReply, changed: commit, not: []string{"in no text"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := newGateRound(t, tt.reply, tt.body, !tt.ready, tt.changed...)
			if tt.unfinished != "" {
				g.unfinished(t, tt.unfinished)
			}
			runState(t, g.svc)
			got := pull(t, g.mem, 900)
			if got.Draft != tt.draft {
				t.Errorf("draft = %t, want %t", got.Draft, tt.draft)
			}
			if tt.gate != nil {
				mustContain(t, "the block", gateOf(got.Body), tt.gate...)
			}
			if n := strings.Count(got.Body, "ai-harness:before-merging"); !tt.same && (n != 0) != (tt.gate != nil) || !tt.same && n%2 != 0 {
				t.Errorf("%d marks of the block:\n%s", n, got.Body)
			}
			mustNotContain(t, "the block", gateOf(got.Body), lostDigest)
			if tt.same && !strings.HasPrefix(got.Body, strings.TrimSpace(tt.body)) {
				t.Errorf("description:\n%s\nwant it to start with:\n%s", got.Body, tt.body)
			}
			is := ticket4(t, g.mem)
			if !is.HasLabel("status/in-review") || is.HasLabel("ai/failed") {
				t.Errorf("labels = %v", is.Labels)
			}
			// The rest of the report is the next-actions block and the footer.
			report, _, _ := strings.Cut(lastComment(g.mem, 4), "<!-- ai-harness:next")
			mustContain(t, "report", report, tt.report...)
			mustNotContain(t, "report", report, tt.not...)
			for _, once := range append([]string{"in no text"}, tt.report...) {
				if n := strings.Count(report, once); n > 1 {
					t.Errorf("the report says %q %d times:\n%s", once, n, report)
				}
			}
			mustContain(t, "log", g.log.String(), tt.log...)
			if n := strings.Count(g.log.String(), "took a lost CI handoff off"); n > 1 {
				t.Errorf("logged %d times:\n%s", n, g.log.String())
			}
		})
	}
}

// readyFailsFor fails the first calls that mark a pull request ready.
type readyFailsFor struct {
	*forge.Memory
	calls int
}

func (f *readyFailsFor) MarkPullRequestReady(ctx context.Context, n int64) error {
	if f.calls > 0 {
		f.calls--
		return errors.New("the platform said no")
	}
	return f.Memory.MarkPullRequestReady(ctx, n)
}

// A round that delivers unfinished work tries twice to mark the pull request ready when the description has
// a block: the report gives a failure once, and only when it still holds.
func TestARefusedReadyMarkIsReportedOnce(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		calls      int
		lines      int
	}{
		{"the second try succeeds", withGate(oldSummary, lostGate), 1, 0},
		{"both fail", withGate(oldSummary, lostGate), 2, 1},
		{"no block, so there is one try", oldSummary, 1, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g := newGateRound(t, fixReply, tt.body, true, []string{"a.go"})
			g.unfinished(t, "implementer")
			g.svc.T = &readyFailsFor{Memory: g.mem, calls: tt.calls}
			runState(t, g.svc)
			if got := pull(t, g.mem, 900); got.Draft != (tt.lines > 0) {
				t.Errorf("draft = %t", got.Draft)
			}
			report := lastComment(g.mem, 4)
			if n := strings.Count(report, "could not be marked ready"); n != tt.lines {
				t.Errorf("the report gives the failure %d times, want %d:\n%s", n, tt.lines, report)
			}
		})
	}
}

// firstReadFails fails the first read of the comments of pull request 900 once armed.
type firstReadFails struct {
	*forge.Memory
	fail bool
}

func (f *firstReadFails) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	if f.fail && n == 900 {
		f.fail = false
		return nil, errors.New("the platform is away")
	}
	return f.Memory.ListComments(ctx, n)
}

// TD-4: when the read before the round's first write fails, nothing is named as lost, and the report
// says that it could not be checked; the block and the draft status follow the texts all the same.
func TestALostHandoffThatCannotBeChecked(t *testing.T) {
	g := newGateRound(t, fixReply, withGate(oldSummary, lostGate), true, []string{"a.go"})
	f := &firstReadFails{Memory: g.mem}
	g.svc.T = f
	pr := pull(t, g.mem, 900)
	f.fail = true
	round := g.svc.readGate(context.Background(), 4, pr)
	o := g.svc.endGate(context.Background(), 4, pr, round)
	if len(o.lost) != 0 || !o.unchecked || !o.ready || pull(t, g.mem, 900).Draft {
		t.Errorf("outcome = %+v", o)
	}
	mustContain(t, "lines", strings.Join(o.lines(), "\n"), "could not check")
	mustNotContain(t, "log", g.log.String(), "took a lost CI handoff off")
}

// AC-19, EC-10, TD-5: a refused description fails only the round that has nothing else to deliver; in
// each case the current one stays whole.
func TestARefusedDescription(t *testing.T) {
	refused := errors.New("body is too long")
	for _, tt := range []struct {
		name    string
		changed [][]string
		handoff bool
		fails   bool
	}{
		{name: "a description-only round", fails: true},
		{name: "a round with a commit", changed: [][]string{{"a.go"}}},
		{name: "a round with a commit and CI changes", changed: [][]string{{ciOnlyPath, "a.go"}, {"a.go"}}, handoff: true},
		{name: "a CI-only round", changed: [][]string{{ciOnlyPath}, {}}, handoff: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			body := withGate(oldSummary+"\n\n"+ciSectionAt(keptCI, ciNotInDiff), patchOf(keptCI))
			g := newGateRound(t, rewriteReply, body, true, tt.changed...)
			g.svc.T = &pullFailingForge{Memory: g.mem, pull: 900, editErr: refused}
			_, _ = g.svc.RunState(context.Background(), 4) // the failure is in the report and the labels
			if got := pull(t, g.mem, 900); got.Body != body || !got.Draft {
				t.Errorf("draft %t, description:\n%s", got.Draft, got.Body)
			}
			is, report := ticket4(t, g.mem), lastComment(g.mem, 4)
			mustContain(t, "report", report, "body is too long")
			mustNotContain(t, "report", report, "It also rewrote", "agent rewrote")
			if is.HasLabel("ai/failed") != tt.fails || is.HasLabel("status/in-review") == tt.fails {
				t.Errorf("labels = %v, report:\n%s", is.Labels, report)
			}
			if !tt.fails {
				mustContain(t, "report", report, "was not changed")
			}
			if tt.handoff {
				mustContain(t, "comment", lastComment(g.mem, 900), cihandoff.SectionTitle, ciOnlyPath)
			}
		})
	}
}

// AC-13, AC-14, AC-15, AC-16, AC-18, FR-7, FR-8: `/ai dismiss-ci` with a digest only the block lists.
func TestDismissCIOfALostHandoff(t *testing.T) {
	const noText = "No handoff written by the harness has the digest"
	other := nextactions.Patch{Digest: "0123456789ab", Files: []string{"b.yaml"}, Where: "the description"}
	kept := oldSummary + "\n\n" + ciSectionAt(keptCI, ciNotInDiff)
	for _, tt := range []struct {
		name, body string
		on         int64
		arrange    func(t *testing.T, g *gateRound)
		refused    string // the refusal: nothing is written
		draft      bool
		want       []string
	}{
		{name: "on the pull request (AC-13)", on: 900, want: []string{"The pull request is ready."}},
		{name: "on the ticket (AC-13)", on: 4, want: []string{"The pull request is ready."}},
		{name: "an agent works on the ticket (AC-15)", on: 900, refused: "An agent is working on ticket #4", draft: true, arrange: func(t *testing.T, g *gateRound) {
			if err := g.mem.AddIssueLabels(context.Background(), 4, []string{labelWorking}); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "it holds unfinished work (AC-16)", on: 900, draft: true, want: []string{"stays a draft: it holds unfinished work"}, arrange: func(t *testing.T, g *gateRound) {
			g.unfinished(t, "implementer")
		}},
		{name: "a broken block (AC-18)", on: 900, body: brokenGate(oldSummary, lostGate), refused: noText, draft: true},
		{name: "another lost one leaves with it", on: 900, body: withGate(oldSummary, other, lostGate), want: []string{"The pull request is ready.", "`0123456789ab` (`b.yaml`)"}},
		{name: "another one is pending", on: 900, body: withGate(kept, patchOf(keptCI), lostGate), draft: true, want: []string{"stays a draft: other CI changes still wait"}},
		{name: "the ready mark is refused", on: 900, draft: true, want: []string{"could not be marked ready"}, arrange: func(_ *testing.T, g *gateRound) {
			g.svc.T = readyFailingForge{g.mem}
		}},
		{name: "a split ticket's parent pull request", on: 900, refused: noText, draft: true, arrange: func(_ *testing.T, g *gateRound) {
			g.mem.AddComment(4, "ai-bot", fmt.Sprintf(parentBranchMarker, 4, implementerBranch))
		}},
		{name: "a person's pull request with a copied block", on: 900, refused: noText, draft: true, arrange: func(_ *testing.T, g *gateRound) {
			g.mem.Pulls[0].Author = "dev"
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.body == "" {
				tt.body = withGate(oldSummary, lostGate)
			}
			g := newGateRound(t, fixReply, tt.body, true)
			if tt.arrange != nil {
				tt.arrange(t, g)
			}
			reply := g.command(t, tt.on, "/ai dismiss-ci "+lostDigest)
			got := pull(t, g.mem, 900)
			if got.Draft != tt.draft {
				t.Errorf("draft = %t, want %t", got.Draft, tt.draft)
			}
			if tt.refused != "" {
				mustContain(t, "reply", reply, "❌", tt.refused, "Nothing was written.")
				if got.Body != tt.body {
					t.Errorf("the description changed:\n%s", got.Body)
				}
				return
			}
			mustContain(t, "reply", reply, append(tt.want, "is in no text of [#900]", "Nothing was applied")...)
			mustNotContain(t, "the block", gateOf(got.Body), lostDigest)
			mustNotContain(t, "description", got.Body, "ci-dismissed")
			mustContain(t, "log", g.log.String(), "took a lost CI handoff off", "digest="+lostDigest, "issue=4", "pull=900")

			// AC-14: the same command again.
			again := g.command(t, tt.on, "/ai dismiss-ci "+lostDigest)
			mustContain(t, "second reply", again, "❌", noText, "Nothing was written.")
			if after := pull(t, g.mem, 900); after.Body != got.Body || after.Draft != got.Draft {
				t.Errorf("the second command wrote:\n%s", after.Body)
			}
		})
	}
}

// TD-6: when the blocks of several open pull requests of the ticket list the digest, the newest counts.
func TestDismissCIOfALostHandoffTakesTheNewestPullRequest(t *testing.T) {
	body := withGate(oldSummary, lostGate)
	g := newGateRound(t, fixReply, body, true)
	newer, err := g.mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: "ai/4-again", Base: "main", Title: "fix: x (#4)", Body: body, Draft: true})
	if err != nil {
		t.Fatal(err)
	}
	reply := g.command(t, 4, "/ai dismiss-ci "+lostDigest)
	mustContain(t, "reply", reply, fmt.Sprintf("is in no text of [#%d]", newer.Number), "The pull request is ready.")
	if got := pull(t, g.mem, newer.Number); got.Draft || strings.Contains(got.Body, nextactions.GateBegin) {
		t.Errorf("the newest: draft %t:\n%s", got.Draft, got.Body)
	}
	if got := pull(t, g.mem, 900); !got.Draft || !strings.HasPrefix(got.Body, body) { // the sync adds its block after
		t.Errorf("the older one changed: draft %t:\n%s", got.Draft, got.Body)
	}
}

// TD-6: a block that cannot be written keeps the digest, and the reply says what to do.
func TestDismissCIOfALostHandoffWhenTheBlockCannotBeWritten(t *testing.T) {
	g := newGateRound(t, fixReply, withGate(oldSummary, lostGate), true)
	g.svc.T = &pullFailingForge{Memory: g.mem, pull: 900, editErr: errors.New("the platform said no")}
	reply := g.command(t, 900, "/ai dismiss-ci "+lostDigest)
	mustContain(t, "reply", reply, "❌", "Nothing was applied", "the platform said no", "check them by hand", "post the command again")
	if got := pull(t, g.mem, 900); !got.Draft || !strings.Contains(gateOf(got.Body), lostDigest) {
		t.Errorf("draft %t:\n%s", got.Draft, got.Body)
	}
}

// TD-4: the entry of a handoff too large to show is held by one whose files include all of its files.
func TestLostEntries(t *testing.T) {
	hs := []cihandoff.Handoff{{Digest: "0123456789ab", Files: []string{"a"}}, {Files: []string{"b", "c"}}}
	entry := func(digest string, files ...string) nextactions.GateEntry {
		return nextactions.GateEntry{Digest: digest, Files: files}
	}
	for _, tt := range []struct {
		name string
		e    nextactions.GateEntry
		lost bool
	}{
		{"its digest is held", entry("0123456789ab", "z"), false},
		{"another digest", entry(lostDigest, "a"), true},
		{"too large, some of its files are still current", entry("", "c"), false},
		{"too large, a file of no such handoff", entry("", "b", "d"), true},
		{"too large, the file of a shown handoff", entry("", "a"), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := lostEntries([]nextactions.GateEntry{tt.e, tt.e}, hs); (len(got) == 1) != tt.lost || len(got) > 1 {
				t.Errorf("lost = %+v, want %t, once", got, tt.lost)
			}
		})
	}
}

// TD-7: the task says to leave the handoff section out only when the description holds one.
func TestTheTaskSaysTheEngineKeepsTheHandoffs(t *testing.T) {
	const line = `Leave any section "CI changes for you to apply" out`
	texts := func(body string) string {
		s := descriptionTask(forge.PullRequest{Number: 900, Head: implementerBranch, Body: body})
		return s.tail
	}
	mustContain(t, "task", texts(oldSummary+"\n\n"+ciSectionAt(keptCI, ciNotInDiff)), line)
	without := texts(withGate(oldSummary, lostGate))
	mustNotContain(t, "task", without, line)
	if !strings.HasSuffix(without, "Without that line, the description stays as it is.\n") {
		t.Errorf("tail:\n%s", without)
	}
}
