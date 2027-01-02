package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/digest"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const problemLine = "the library's source is not in the sandbox"

// reportedRun is the bot's comment of a run that ended now, by engine v0.27.0, and reported a problem.
func reportedRun(ticket int64) string {
	return "done\n\n<sub>architect · m · 3 turns · ~$0.10 · v0.27.0 · [run](https://git/run/1)</sub>\n" + usage.Format(usage.Record{
		Version: usage.Version, RunID: "1", Agent: "architect", Model: "m", Outcome: usage.OK, End: time.Now(), Ticket: ticket, Problems: []string{problemLine}})
}

// busySource is a repository where a run reported a problem on ticket 46.
func busySource() *forge.Memory {
	mem := forge.NewMemory(nil)
	mem.AddIssue(46, true)
	mem.AddComment(46, "ai-bot", reportedRun(46))
	return mem
}

// learnJob is a digest of an empty repository o/r whose retro learns from sources.
type learnJob struct {
	home    forge.Forge
	vars    map[string]string
	sources map[string]stats.Source
	open    func(string) (stats.Source, error) // in place of sources
	noRetro bool
	start   time.Time
	reply   string
	runErr  error

	opened []string
	runner retroScript
}

// run runs the digest, which must not fail, and returns the digest issue, the retro's comment ("" for
// none) and the log.
func (l *learnJob) run(t *testing.T) (is forge.Issue, comment, logs string) {
	t.Helper()
	if l.home == nil {
		l.home = forge.NewMemory(workflow.ExclusiveScopes)
	}
	if l.start.IsZero() {
		l.start = time.Now()
	}
	if l.open == nil {
		l.open = func(repo string) (stats.Source, error) {
			if src, ok := l.sources[repo]; ok {
				return readOnly{src}, nil
			}
			return nil, fmt.Errorf("open %s: %w", repo, forge.ErrNotFound)
		}
	}
	l.runner = retroScript{text: l.reply, err: l.runErr}
	var out, log strings.Builder
	err := digestJob{
		start: l.start, client: l.home, bot: "ai-bot", repo: "o/r", serverURL: "https://git", harnessDir: "../../harness", days: 7, noRetro: l.noRetro,
		openSource: func(repo string) (stats.Source, error) {
			l.opened = append(l.opened, repo)
			return l.open(repo)
		},
		runner: func(agent.Config, project.Config) agent.Runner { return &l.runner },
		stdout: &out, getenv: func(name string) string { return l.vars[name] }, log: slog.New(slog.NewTextHandler(&log, nil)),
	}.run(t.Context())
	if err != nil {
		t.Fatalf("digest = %v\n%s", err, log.String())
	}
	var number int64
	if _, err := fmt.Sscanf(out.String(), "posted #%d", &number); err != nil {
		t.Fatalf("stdout = %q, want the posted digest", out.String())
	}
	if is, err = l.home.GetIssue(t.Context(), number); err != nil {
		t.Fatal(err)
	}
	comments, err := l.home.ListComments(t.Context(), number)
	if err != nil || len(comments) > 1 {
		t.Fatalf("%d comments on the digest (%v), want one at most", len(comments), err)
	}
	if len(comments) == 1 {
		comment = comments[0].Body
	}
	return is, comment, log.String()
}

func learnFrom(list string) map[string]string { return map[string]string{digest.LearnReposVar: list} }

const quietReport = "RETRO: none — nothing recurred\n"

// #840 AC-1, AC-7, AC-9, AC-10, AC-11, AC-15: what runs, and what the comment says of the sources.
func TestTheRetroLearnsFromTheSources(t *testing.T) {
	tests := []struct {
		name, list string
		runErr     error
		calls      int
		opened     []string
		task       []string
		want, not  []string // of the comment
		warned     []string
	}{
		{name: "AC-1: a quiet ai-harness and a source with a problem", list: "acme/shop", calls: 1, opened: []string{"acme/shop"},
			task: []string{"### acme/shop: `PROBLEM:` lines", "- " + problemLine + " · engine v0.27.0 · https://git/acme/shop/issues/46#issuecomment-46001\n"},
			want: []string{"no change proposed"}, not: []string{"could not be read"}},
		{name: "AC-7: one of two cannot be read", list: "acme/lost,acme/shop", calls: 1, opened: []string{"acme/lost", "acme/shop"},
			task: []string{problemLine}, want: []string{"no change proposed", "- `acme/lost`: open acme/lost"}, warned: []string{"acme/lost"}},
		{name: "AC-9: every source is quiet", list: "acme/calm", opened: []string{"acme/calm"}, want: []string{"The week was quiet"}, not: []string{"acme"}},
		{name: "AC-10: nothing found, one not read", list: "acme/calm,acme/lost", opened: []string{"acme/calm", "acme/lost"},
			want: []string{"No evidence was found in what was read", "- `acme/lost`: "}, not: []string{"acme/calm"}, warned: []string{"acme/lost"}},
		{name: "AC-11: the entries", list: "acme/shop, ACME/Shop, O/R, not-a-repo", calls: 1, opened: []string{"acme/shop"},
			want: []string{"- `not-a-repo`: not of the form owner/name"}, not: []string{"ACME", "O/R"}, warned: []string{"not-a-repo"}},
		{name: "AC-15: the retro fails", list: "acme/lost,acme/shop", runErr: errors.New("not logged in"), calls: 1, opened: []string{"acme/lost", "acme/shop"},
			want: []string{"it failed", "not logged in", "- `acme/lost`: "}, warned: []string{"acme/lost"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := &learnJob{vars: learnFrom(tt.list), reply: quietReport, runErr: tt.runErr,
				sources: map[string]stats.Source{"acme/shop": busySource(), "acme/calm": forge.NewMemory(nil)}}
			_, comment, logs := l.run(t)
			if len(l.runner.tasks) != tt.calls {
				t.Fatalf("%d agent calls, want %d\n%s", len(l.runner.tasks), tt.calls, comment)
			}
			if !slices.Equal(l.opened, tt.opened) {
				t.Errorf("opened %q, want %q", l.opened, tt.opened)
			}
			for _, want := range tt.task {
				if !strings.Contains(l.runner.tasks[0], want) {
					t.Errorf("the task misses %q:\n%s", want, l.runner.tasks[0])
				}
			}
			for _, want := range tt.want {
				if !strings.Contains(comment, want) {
					t.Errorf("the comment misses %q:\n%s", want, comment)
				}
			}
			for _, not := range tt.not {
				if strings.Contains(comment, not) {
					t.Errorf("the comment holds %q:\n%s", not, comment)
				}
			}
			for _, name := range tt.warned {
				if !strings.Contains(logs, "level=WARN msg=\"source repository not read: the retro does without it\" repository="+name) {
					t.Errorf("no warning for %s:\n%s", name, logs)
				}
			}
		})
	}
}

// #840 AC-2: with no entry in the list, the sources change nothing and none is opened.
func TestTheRetroWithoutSources(t *testing.T) {
	for _, list := range []string{"", " , ,"} {
		quiet := &learnJob{vars: learnFrom(list)}
		if _, comment, _ := quiet.run(t); comment != "🔁 **Weekly retro**: "+dispatch.RetroQuietNote || len(quiet.runner.tasks) != 0 {
			t.Errorf("list %q: %d calls, comment %q", list, len(quiet.runner.tasks), comment)
		}
		busy := &learnJob{vars: learnFrom(list), home: busySource(), reply: quietReport + "SUGGESTION: acme/shop — raise it\n"}
		_, comment, _ := busy.run(t)
		if len(busy.runner.tasks) != 1 || strings.Contains(busy.runner.tasks[0], "other repositories") {
			t.Errorf("list %q: tasks %q", list, busy.runner.tasks)
		}
		if strings.Contains(comment, "acme") || strings.Contains(comment, "uggestion") || len(quiet.opened)+len(busy.opened) != 0 {
			t.Errorf("list %q: opened %q, comment:\n%s", list, busy.opened, comment)
		}
	}
}

// #840 AC-18, TD-3: whatever stops the retro today also keeps the sources from being opened.
func TestNoSourceIsReadWhenTheRetroDoesNotRun(t *testing.T) {
	unreadable := twoWeeks(t)
	unreadable.failComments = recentTicket
	tests := []struct {
		name, comment string
		job           learnJob
	}{
		{"--no-retro", "", learnJob{noRetro: true}},
		{"paused", "paused", learnJob{vars: map[string]string{"HARNESS_PAUSED": "true"}}},
		{"ai-harness cannot be read", "inputs could not be read", learnJob{home: unreadable}},
		{"its closed issues cannot be read", "inputs could not be read", learnJob{home: &watched{Memory: forge.NewMemory(workflow.ExclusiveScopes), comments: map[int64]int{}, failClosed: true}}},
		{"the settings of the retro cannot be loaded", "The retro could not start", learnJob{home: badSettings()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := &tt.job
			if l.vars == nil {
				l.vars = map[string]string{}
			}
			l.vars[digest.LearnReposVar] = "acme/shop,not-a-repo"
			l.sources = map[string]stats.Source{"acme/shop": busySource()}
			_, comment, _ := l.run(t)
			if len(l.opened) != 0 || len(l.runner.tasks) != 0 {
				t.Errorf("opened %q, %d calls", l.opened, len(l.runner.tasks))
			}
			if !strings.Contains(comment, tt.comment) || (tt.comment == "") != (comment == "") || strings.Contains(comment, "not-a-repo") {
				t.Errorf("comment %q, want one with %q", comment, tt.comment)
			}
		})
	}
}

// badSettings is a repository whose project.yaml names a model the catalog lacks for the retro.
func badSettings() *forge.Memory {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.SetFile("main", stats.ProjectFile, "agents:\n  retro:\n    model: nobody\n")
	return mem
}

// postLog notes when the digest is posted, and a source of it when it is first read.
type postLog struct {
	*forge.Memory
	events *[]string
}

func (p postLog) CreateIssue(ctx context.Context, title, body string, labels []string) (forge.Issue, error) {
	*p.events = append(*p.events, "post")
	return p.Memory.CreateIssue(ctx, title, body, labels)
}

func (p postLog) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	*p.events = append(*p.events, "read")
	return p.Memory.ListPullRequests(ctx)
}

// #840 AC-17: a source is first read once the digest is posted, and the digest does not name it.
func TestTheSourcesAreReadAfterTheDigestIsPosted(t *testing.T) {
	var events, ignored []string
	l := &learnJob{
		home: postLog{forge.NewMemory(workflow.ExclusiveScopes), &events}, vars: learnFrom("acme/shop"), reply: quietReport,
		sources: map[string]stats.Source{"acme/shop": postLog{busySource(), &ignored}},
	}
	l.open = func(string) (stats.Source, error) {
		events = append(events, "source")
		return l.sources["acme/shop"], nil
	}
	is, _, _ := l.run(t)
	if post, source := slices.Index(events, "post"), slices.Index(events, "source"); post < 0 || source < post || len(ignored) == 0 {
		t.Errorf("events %q, the source's reads %q", events, ignored)
	}
	if strings.Contains(is.Body, "acme") || strings.Contains(is.Title, "acme") || strings.Contains(is.Body, problemLine) {
		t.Errorf("the digest holds the source:\n%s", is.Body)
	}
}

// hanging is a source that answers nothing until the reader gives up.
type hanging struct{ stats.Source }

func (hanging) ListPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// #840 AC-20, NFR-1: the reading stops while the retro still has its whole timeout before the job deadline.
// The engine writes "the call's timeout" only when the job's deadline is not the shorter limit.
func TestTheSourcesLeaveTheRetroItsTimeout(t *testing.T) {
	agents, err := retroAgents("../../harness", project.Config{})
	if err != nil {
		t.Fatal(err)
	}
	a, err := agents.Agent(dispatch.RetroAgent)
	if err != nil {
		t.Fatal(err)
	}
	// The job started so long ago that its time for the sources ends in half a second.
	window := defaultJobTimeout - dispatch.JobReserve - a.Timeout - learnMargin
	l := &learnJob{home: busySource(), vars: learnFrom("acme/slow"), reply: quietReport, start: time.Now().Add(500*time.Millisecond - window),
		sources: map[string]stats.Source{"acme/slow": hanging{busySource()}}}
	_, comment, _ := l.run(t)
	if !strings.Contains(comment, "- `acme/slow`: the time to read it ran out") {
		t.Errorf("the comment does not name the source:\n%s", comment)
	}
	if want := fmt.Sprintf("- Time: %d min, the call's timeout.", int(a.Timeout.Minutes())); len(l.runner.tasks) != 1 || !strings.Contains(l.runner.tasks[0], want) {
		t.Errorf("the retro's task misses %q: %q", want, l.runner.tasks)
	}
}

// giteaSource serves acme/shop, where a run reported a problem on ticket 46, as Gitea does, and keeps the
// method and path of every request.
func giteaSource(t *testing.T) (url string, requests func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	// Written once, before the digest starts: a run stamped at each request could end after the digest's period.
	comment := map[string]any{"id": 5, "body": reportedRun(46), "user": map[string]any{"login": "ai-bot"}, "issue_url": "https://git/acme/shop/issues/46", "created_at": time.Now()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		var out any
		switch strings.TrimPrefix(r.URL.Path, "/api/v1/repos/acme/shop") {
		case "/pulls":
			out = []any{}
		case "/issues/comments", "/issues/46/comments":
			out = []any{comment}
		case "/issues/46":
			out = map[string]any{"id": 1, "number": 46, "title": "x", "state": "open"}
		default:
			http.NotFound(w, r)
			return
		}
		if err := json.NewEncoder(w).Encode(out); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(seen)
	}
}

// #840 AC-16, NFR-2, NFR-6: a whole run, to an issue and a suggestion, sends the source reads only, through
// the real adapter; and what it opens cannot be turned back into a client that writes.
func TestNoWriteReachesASource(t *testing.T) {
	const token = "s3cret-token"
	url, requests := giteaSource(t)
	cfg := forge.Config{Kind: forge.KindGitea, URL: url, Token: token, Repo: "o/r"}
	l := &learnJob{vars: learnFrom("acme/shop,acme/lost"), reply: "ISSUE: Ship the sources\nbody\nSUGGESTION: acme/shop — vendor the library\n",
		open: func(repo string) (stats.Source, error) { return openSource(cfg, repo) }}
	_, comment, logs := l.run(t)
	if !strings.Contains(comment, "it proposed #") || !strings.Contains(comment, "- **acme/shop**: vendor the library") || !strings.Contains(comment, "- `acme/lost`: ") {
		t.Errorf("comment:\n%s", comment)
	}
	if len(l.runner.tasks) != 1 || !strings.Contains(l.runner.tasks[0], problemLine) {
		t.Errorf("tasks %q", l.runner.tasks)
	}
	got := requests()
	if len(got) == 0 {
		t.Fatal("no request reached the source")
	}
	for _, r := range got {
		if !strings.HasPrefix(r, "GET ") {
			t.Errorf("a source got %q", r)
		}
	}
	if strings.Contains(logs, token) || strings.Contains(comment, token) || strings.Contains(l.runner.tasks[0], token) {
		t.Error("the token is in the log, the comment or the task")
	}

	src, err := openSource(cfg, "acme/shop")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := src.(dispatch.Forge); ok {
		t.Error("an opened source is a dispatch.Forge")
	}
	if _, ok := src.(interface {
		Comment(context.Context, int64, string) (forge.Comment, error)
	}); ok {
		t.Error("an opened source can write a comment")
	}
	if _, err := openSource(forge.Config{Kind: "other"}, "acme/shop"); err == nil {
		t.Error("an unknown platform opened a source")
	}
}
