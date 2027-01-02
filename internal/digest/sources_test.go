package digest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/knowncauses"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// #840 FR-1, EC-1, EC-2: the list as the operator may write it.
func TestParseLearnRepos(t *testing.T) {
	tests := []struct {
		value string
		want  string // the entries, an invalid one marked with !
		set   bool
	}{
		{"", "", false},
		{" , ,, ", "", false},
		{" acme/shop , acme/billing,", "acme/shop acme/billing", true},
		{"acme/shop,ACME/Shop", "acme/shop", true},
		{"Homelab/AI-harness", "", true},
		{"not-a-repo,acme/shop", "!not-a-repo acme/shop", true},
		{"../x,acme/..,./x,a/b/c,/x,a/,a b/c,a/b?c,a/%2e", "!../x !acme/.. !./x !a/b/c !/x !a/ !a b/c !a/b?c !a/%2e", true},
		{"acme/.github", "acme/.github", true},
	}
	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			repos, set := ParseLearnRepos(tt.value, "homelab/ai-harness")
			var got []string
			for _, r := range repos {
				if !r.Valid {
					r.Name = "!" + r.Name
				}
				got = append(got, r.Name)
			}
			if strings.Join(got, " ") != tt.want || set != tt.set {
				t.Errorf("ParseLearnRepos = %q, %t; want %q, %t", got, set, tt.want, tt.set)
			}
		})
	}
}

// #840 NFR-2, TD-1: what a source is read through has these methods, all reads, and no other.
func TestASourceOnlyReads(t *testing.T) {
	typ := reflect.TypeFor[stats.Source]()
	var got []string
	for i := range typ.NumMethod() {
		got = append(got, typ.Method(i).Name)
	}
	want := []string{"CommentsSince", "GetIssue", "ListComments", "ListLineComments", "ListMergedPullRequests", "ListPullRequests", "ListReviews"}
	if !slices.Equal(got, want) {
		t.Errorf("stats.Source has %q, want %q", got, want)
	}
}

// shaky is a source whose comments of one issue cannot be read, or never come until the reader gives up.
type shaky struct {
	stats.Source
	fail  int64
	hangs bool // from the first read
}

func (s shaky) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	if s.hangs {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return s.Source.ListPullRequests(ctx)
}

func (s shaky) ListComments(ctx context.Context, n int64) ([]forge.Comment, error) {
	if n == s.fail {
		return nil, errors.New("HTTP 502")
	}
	return s.Source.ListComments(ctx, n)
}

// sourceRun adds to issue number a comment that reports a run which ended at end, its footer naming
// engine unless it is empty.
func sourceRun(mem *forge.Memory, number int64, id string, outcome usage.Outcome, end time.Time, engine string, problems ...string) {
	if engine != "" {
		engine = " · " + engine
	}
	rec := usage.Record{Version: usage.Version, RunID: id, Agent: "implementer", Model: "m", Outcome: outcome, End: end, Ticket: number, Problems: problems}
	mem.AddComment(number, "ai-bot", "run "+id+"\n\n<sub>implementer · m · 3 turns · ~$0.10"+engine+" · [run](https://git/run/1)</sub>\n"+usage.Format(rec))
}

// reader reads the sources of repos, each by its name, for ten minutes, with the fixes in home.
func reader(home *forge.Memory, causes KnownCauses, repos map[string]stats.Source) (SourceReader, *bytes.Buffer, *[]string) {
	from, to := period()
	var logs bytes.Buffer
	var opened []string
	return SourceReader{
		Open: func(repo string) (stats.Source, error) {
			opened = append(opened, repo)
			if src, ok := repos[repo]; ok {
				return src, nil
			}
			return nil, fmt.Errorf("open %s: %w", repo, forge.ErrNotFound)
		},
		Causes: causes, Fixes: NewCache(home), Bot: "ai-bot", ServerURL: "https://git/", From: from, To: to,
		End: time.Now().Add(10 * time.Minute), Now: time.Now, Log: slog.New(slog.NewTextHandler(&logs, nil)),
	}, &logs, &opened
}

func list(t *testing.T, value string) []LearnRepo {
	t.Helper()
	repos, _ := ParseLearnRepos(value, "homelab/ai-harness")
	return repos
}

// #840 AC-3, AC-4, AC-5, AC-6: the evidence of the period only, each item with its link and version, and
// the state of a fix as it is in ai-harness, not in the source.
func TestTheEvidenceOfASource(t *testing.T) {
	now := time.Now()
	old := now.Add(-48 * time.Hour)
	src := forge.NewMemory(workflow.ExclusiveScopes)
	src.AddIssue(4, true)
	src.AddIssue(468, true) // the number of the fix, open here
	sourceRun(src, 4, "1", usage.Failed, now, "v0.27.0", "no shell here", "the shell is missing")
	sourceRun(src, 4, "2", usage.Failed, old, "v0.26.0")
	sourceRun(src, 4, "3", usage.OK, now, "", "no shell here", "odd thing")
	src.AddComment(4, "dev", "/ai fix use the cache")
	src.AddComment(4, "dev", "/ai fix too old")
	src.SetCreated(4, 4, old)
	deferred := usage.Record{Version: usage.Version, RunID: "5", Agent: "refiner", Model: "m", Outcome: usage.Failed, End: now, Ticket: 4, DeferredUntil: now.Add(time.Hour)}
	src.AddComment(4, "ai-bot", "deferred\n\n"+usage.Format(deferred))
	deferred.RunID, deferred.End = "6", old
	src.AddComment(4, "ai-bot", "deferred before\n\n"+usage.Format(deferred))

	home := forge.NewMemory(workflow.ExclusiveScopes)
	home.AddIssue(468, false)
	causes := ownCauses(knowncauses.Cause{Name: "No shell", Texts: []string{"no shell", "shell is missing"}, Fix: 468})
	link := func(i int) string { return fmt.Sprintf("https://git/acme/shop/issues/4#issuecomment-%d", 4000+i) }

	r, _, _ := reader(home, causes, map[string]stats.Source{"acme/shop": src})
	got := r.Read(t.Context(), list(t, "acme/shop"))
	if len(got.Unread) != 0 || len(got.Read) != 1 {
		t.Fatalf("read %+v", got)
	}
	s := got.Read[0]
	var runs []string
	for _, run := range s.Runs {
		runs = append(runs, fmt.Sprintf("%s %t %s %q", run.Agent, run.Deferred, run.Link, run.Engine))
	}
	if want := []string{"implementer false " + link(1) + ` "v0.27.0"`, "refiner true " + link(6) + ` ""`}; !slices.Equal(runs, want) {
		t.Errorf("runs %q, want %q", runs, want)
	}
	if len(s.Fixes) != 1 || s.Fixes[0].Text != "use the cache" || s.Fixes[0].Link != link(4) {
		t.Errorf("fixes %+v", s.Fixes)
	}
	if len(s.Problems) != 2 {
		t.Fatalf("problems %+v", s.Problems)
	}
	var lines []string
	for _, p := range s.Problems {
		for _, l := range p.Lines {
			lines = append(lines, fmt.Sprintf("%s|%s|%s|%s", p.Cause, l.Text, l.Link, l.Engine))
		}
	}
	slices.Sort(lines)
	want := []string{
		"No shell|no shell here|" + link(1) + "|v0.27.0", "No shell|no shell here|" + link(3) + "|", "No shell|the shell is missing|" + link(1) + "|v0.27.0",
		"|odd thing|" + link(3) + "|",
	}
	if !slices.Equal(lines, want) {
		t.Errorf("lines\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	for _, p := range s.Problems {
		if p.Cause != "" && !strings.HasPrefix(p.State, "fixed by [#468]("+fixesURL) {
			t.Errorf("the state of the cause is %q, want the one in ai-harness", p.State)
		}
	}

	// A list that cannot be read groups by exact text; the note is the one of ai-harness's own lines.
	r, _, _ = reader(home, KnownCauses{Err: errors.New("bad list")}, map[string]stats.Source{"acme/shop": src})
	for _, p := range r.Read(t.Context(), list(t, "acme/shop")).Read[0].Problems {
		if p.Cause != "" || len(p.Lines) == 0 {
			t.Errorf("a problem without a list of causes: %+v", p)
		}
	}
	if in := RetroInput(Repo{CausesErr: errors.New("bad list")}, "", nil, "", "", ""); !strings.Contains(in.CausesNote, "bad list") {
		t.Errorf("note %q", in.CausesNote)
	}

	// The fix cannot be read: the source still counts as read (EC-8).
	r, _, _ = reader(forge.NewMemory(nil), causes, map[string]stats.Source{"acme/shop": src})
	got = r.Read(t.Context(), list(t, "acme/shop"))
	if len(got.Read) != 1 || !slices.ContainsFunc(got.Read[0].Problems, func(p dispatch.RetroSourceProblem) bool { return strings.HasPrefix(p.State, "not checked") }) {
		t.Errorf("with an unreadable fix: %+v", got)
	}
}

// #840 AC-7, AC-8, AC-9, AC-11: a source that fails, also midway, gives no evidence, is named and logged,
// and stops no other; one that never ran the harness is read.
func TestASourceThatCannotBeRead(t *testing.T) {
	now := time.Now()
	good, calm := forge.NewMemory(nil), forge.NewMemory(nil)
	for _, n := range []int64{1, 2} {
		good.AddIssue(n, true)
		sourceRun(good, n, fmt.Sprint(n), usage.Failed, now, "v0.27.0")
	}
	r, logs, opened := reader(forge.NewMemory(nil), KnownCauses{}, map[string]stats.Source{
		"acme/good": good, "acme/calm": calm, "acme/midway": shaky{Source: good, fail: 2},
	})
	got := r.Read(t.Context(), list(t, "acme/midway,not-a-repo,acme/lost,acme/good,Acme/GOOD,acme/calm,homelab/ai-harness"))
	var unread []string
	for _, u := range got.Unread {
		unread = append(unread, u.Name+": "+u.Reason)
	}
	if len(unread) != 3 || !strings.HasPrefix(unread[0], "acme/midway: ") || !strings.Contains(unread[0], "HTTP 502") ||
		unread[1] != "not-a-repo: not of the form owner/name" || !strings.HasPrefix(unread[2], "acme/lost: open acme/lost") {
		t.Errorf("unread %q", unread)
	}
	if len(got.Read) != 2 || got.Read[0].Name != "acme/good" || len(got.Read[0].Runs) != 2 || got.Read[1].Name != "acme/calm" || len(got.Read[1].Runs) != 0 {
		t.Errorf("read %+v", got.Read)
	}
	if want := []string{"acme/midway", "acme/lost", "acme/good", "acme/calm"}; !slices.Equal(*opened, want) {
		t.Errorf("opened %q, want %q", *opened, want)
	}
	for _, name := range []string{"acme/midway", "not-a-repo", "acme/lost"} {
		if !strings.Contains(logs.String(), "level=WARN msg=\"source repository not read: the retro does without it\" repository="+name+" error=") {
			t.Errorf("no warning for %s:\n%s", name, logs)
		}
	}
}

// #840 AC-25, EC-12, TD-2: a source that does not answer is stopped at its share, and the next is read. An
// invalid entry takes no share; without time, nothing is opened.
func TestEachSourceHasItsShareOfTheTime(t *testing.T) {
	good := forge.NewMemory(nil)
	good.AddIssue(1, true)
	sourceRun(good, 1, "1", usage.Failed, time.Now(), "")
	r, _, opened := reader(forge.NewMemory(nil), KnownCauses{}, map[string]stats.Source{"acme/slow": shaky{Source: good, hangs: true}, "acme/good": good})
	// The first source finds 40 ms before the end, half of them its own; the second, by a clock set back,
	// has all the time it needs whatever the machine.
	now := time.Now()
	clock := []time.Time{now, now.Add(-time.Hour)}
	r.Now = func() time.Time { at := clock[0]; clock = clock[1:]; return at }
	r.End = now.Add(40 * time.Millisecond)
	got := r.Read(t.Context(), list(t, "not-a-repo,acme/slow,acme/good"))
	if len(got.Unread) != 2 || got.Unread[1].Name != "acme/slow" || !strings.HasPrefix(got.Unread[1].Reason, "the time to read it ran out") {
		t.Errorf("unread %+v", got.Unread)
	}
	if len(got.Read) != 1 || len(got.Read[0].Runs) != 1 {
		t.Errorf("read %+v", got.Read)
	}

	*opened, r.End, r.Now = nil, now, func() time.Time { return now }
	got = r.Read(t.Context(), list(t, "acme/slow,acme/good"))
	if len(got.Unread) != 2 || got.Unread[0].Reason != "the time to read it ran out" || len(*opened) != 0 {
		t.Errorf("without time: %+v, opened %q", got, *opened)
	}
}
