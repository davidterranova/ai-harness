package dispatch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf8"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func TestParseCommand(t *testing.T) {
	tests := []struct {
		body, verb, args string
		ok               bool
	}{
		{"/ai ask where is the catalog?", "ask", "where is the catalog?", true},
		{"  /ai ask\nmulti\nline", "ask", "multi\nline", true},
		{"/ai ask", "ask", "", true},
		{"/ai fix-it now", "fix-it", "now", true},
		{"please /ai ask x", "", "", false},
		{"/aiask x", "", "", false},
		{"/ai", "", "", false},
	}
	for _, tc := range tests {
		verb, args, ok := ParseCommand(tc.body)
		if verb != tc.verb || args != tc.args || ok != tc.ok {
			t.Errorf("ParseCommand(%q) = %q %q %t", tc.body, verb, args, ok)
		}
	}
}

func TestPending(t *testing.T) {
	comments := []forge.Comment{
		{ID: 1, Author: "dev", Body: "/ai ask one"},
		{ID: 2, Author: "ai-bot", Body: "answer " + Marker(1)},
		{ID: 3, Author: "dev", Body: "just talking"},
		{ID: 4, Author: "dev", Body: "/ai ask two"},
		{ID: 5, Author: "ai-bot", Body: "/ai ask bots never command"},
		{ID: 6, Author: "dev", Body: "quoting " + Marker(4)}, // a human copying a marker does not count
	}
	got := Pending(comments, "ai-bot")
	if len(got) != 1 || got[0].CommentID != 4 || got[0].Args != "two" {
		t.Fatalf("Pending = %+v", got)
	}
}

type fakeRunner struct {
	calls []agent.Request
	res   agent.Result
	err   error
}

func (f *fakeRunner) Run(_ context.Context, req agent.Request) (agent.Result, error) {
	f.calls = append(f.calls, req)
	return f.res, f.err
}

func setup(t *testing.T, runner agent.Runner) (*forge.Memory, *Service) {
	t.Helper()
	cfg, err := agent.Load(fstest.MapFS{
		"claude.yaml":           {Data: []byte("auth: { mode: oauth_token }\nmodels: { default: claude-sonnet-5-5 }\ndefaults: { model: default, max_turns: 5, timeout: 1m }\n")},
		"agents/assistant.yaml": {Data: []byte("name: assistant\nprompt: p.md\ntools: { allow: [Read] }\ncan: { comment: true }\n")},
		"p.md":                  {Data: []byte("prompt")},
	})
	if err != nil {
		t.Fatal(err)
	}
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.Permissions["dev"] = forge.PermissionWrite
	mem.Permissions["owner"] = forge.PermissionOwner
	for _, name := range []string{"ai/working", "ai/failed", "ai/needs-input", "ai/paused", "ai/deferred"} {
		if _, err := mem.EnsureLabel(context.Background(), forge.LabelSpec{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	mem.AddIssue(7, true)
	return mem, &Service{T: mem, Agents: cfg, Runner: runner, Bot: "ai-bot", Repo: "o/r", Dir: "/w", RunURL: "https://git/run/1",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestAskIsAnsweredOnce(t *testing.T) {
	ctx := context.Background()
	runner := &fakeRunner{res: agent.Result{Text: "It is in internal/workflow/catalog.go:96.", Turns: 2}}
	mem, svc := setup(t, runner)
	mem.AddComment(7, "dev", "/ai ask where is the catalog loaded?")

	n, err := svc.HandleIssue(ctx, 7)
	if err != nil || n != 1 {
		t.Fatalf("HandleIssue = %d, %v", n, err)
	}
	if len(runner.calls) != 1 || !strings.Contains(runner.calls[0].Task, "where is the catalog loaded?") || runner.calls[0].Dir != "/w" {
		t.Fatalf("runner calls = %+v", runner.calls)
	}
	reply := mem.Comments[7][1]
	for _, want := range []string{"internal/workflow/catalog.go:96", Marker(7001), "assistant · claude-sonnet-5-5 · delegation off (no rank) · 2 turns", "https://git/run/1"} {
		if !strings.Contains(reply, want) {
			t.Errorf("reply %q misses %q", reply, want)
		}
	}
	is, _ := mem.GetIssue(ctx, 7)
	if is.HasLabel("ai/working") || is.HasLabel("ai/failed") {
		t.Errorf("labels after success = %v", is.Labels)
	}

	// The next run (another event on the issue) finds nothing pending.
	if n, err := svc.HandleIssue(ctx, 7); err != nil || n != 0 || len(runner.calls) != 1 {
		t.Fatalf("second run answered %d (calls %d), %v", n, len(runner.calls), err)
	}
}

func TestAskKeepsTheAgentState(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before string
		fail   bool
		want   string
	}{
		{"failed stays", "ai/failed", false, "ai/failed"},
		{"needs-input stays", "ai/needs-input", false, "ai/needs-input"},
		{"no label stays none", "", false, ""},
		{"failed run keeps needs-input", "ai/needs-input", true, "ai/needs-input"},
		{"failed run keeps failed", "ai/failed", true, "ai/failed"},
		{"failed run on unlabelled ticket fails it", "", true, "ai/failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			runner := &fakeRunner{res: agent.Result{Text: "answer"}}
			if tc.fail {
				runner.err = errors.New("boom")
			}
			mem, svc := setup(t, runner)
			if tc.before != "" {
				svc.setAgentLabel(ctx, 7, tc.before)
			}
			mem.AddComment(7, "dev", "/ai ask what is left?")
			if _, err := svc.HandleIssue(ctx, 7); err != nil {
				t.Fatal(err)
			}
			is, _ := mem.GetIssue(ctx, 7)
			var got []string
			for _, l := range is.Labels {
				if strings.HasPrefix(l, "ai/") {
					got = append(got, l)
				}
			}
			if tc.want == "" && len(got) != 0 || tc.want != "" && (len(got) != 1 || got[0] != tc.want) {
				t.Errorf("ai labels = %v, want %q", got, tc.want)
			}
		})
	}
}

func TestCommandsFromReadersAreIgnored(t *testing.T) {
	runner := &fakeRunner{}
	mem, svc := setup(t, runner)
	mem.AddComment(7, "visitor", "/ai ask can I?")
	n, err := svc.HandleIssue(context.Background(), 7)
	if err != nil || n != 0 || len(runner.calls) != 0 || len(mem.Comments[7]) != 1 {
		t.Fatalf("HandleIssue = %d, %v; calls %d; comments %v", n, err, len(runner.calls), mem.Comments[7])
	}
}

// An onboarding request is a harness/ignore issue and its /onboard commands are not /ai commands:
// dispatch posts nothing and changes no label (the onboard workflow answers them).
func TestOnboardingRequestIsLeftAlone(t *testing.T) {
	runner := &fakeRunner{}
	mem, svc := setup(t, runner)
	mem.AddIssue(8, true, "harness/ignore")
	mem.AddComment(8, "owner", "/onboard apply")
	before, err := mem.LabelEvents(context.Background(), 8)
	if err != nil {
		t.Fatal(err)
	}
	n, err := svc.HandleIssue(context.Background(), 8)
	if err != nil || n != 0 || len(runner.calls) != 0 || len(mem.Comments[8]) != 1 {
		t.Fatalf("HandleIssue = %d, %v; calls %d; comments %v", n, err, len(runner.calls), mem.Comments[8])
	}
	after, _ := mem.LabelEvents(context.Background(), 8)
	if len(after) != len(before) {
		t.Fatalf("labels changed: %v -> %v", before, after)
	}
}

func TestAuthorizationWhenTheBotCannotLookUpPermissions(t *testing.T) {
	ctx := context.Background()
	runner := &fakeRunner{res: agent.Result{Text: "ok"}}
	mem, svc := setup(t, runner)
	mem.PermissionErr = fmt.Errorf("HTTP 403: %w", forge.ErrForbidden) // Gitea, bot with write access only
	svc.Repo = "owner/r"
	svc.AllowedUsers = []string{" Teammate "}
	mem.AddComment(7, "owner", "/ai ask from the repository owner")
	mem.AddComment(7, "teammate", "/ai ask from an allowed user")
	mem.AddComment(7, "dev", "/ai ask from a collaborator nobody listed")
	n, err := svc.HandleIssue(ctx, 7)
	if err != nil {
		t.Fatalf("a 403 on the lookup must not fail the run: %v", err)
	}
	if n != 2 || len(runner.calls) != 2 {
		t.Fatalf("answered %d (agent runs %d), want the owner and the allowed user only", n, len(runner.calls))
	}
}

func TestFailedRunIsReportedAndLabelled(t *testing.T) {
	ctx := context.Background()
	runner := &fakeRunner{err: errors.New("agent assistant timed out after 10m")}
	mem, svc := setup(t, runner)
	mem.AddComment(7, "owner", "/ai ask slow question")
	if _, err := svc.HandleIssue(ctx, 7); err != nil {
		t.Fatal(err)
	}
	reply := mem.Comments[7][1]
	if !strings.Contains(reply, "could not answer: agent assistant timed out") || !strings.Contains(reply, "[Run log](https://git/run/1)") || !strings.Contains(reply, Marker(7001)) {
		t.Fatalf("reply = %q", reply)
	}
	if is, _ := mem.GetIssue(ctx, 7); !is.HasLabel("ai/failed") {
		t.Fatalf("labels = %v", is.Labels)
	}
	// A failed command is answered: it is not retried on every event.
	if n, _ := svc.HandleIssue(ctx, 7); n != 0 {
		t.Fatalf("failed command retried automatically")
	}
}

func TestUnknownVerbAndEmptyQuestionGetHelp(t *testing.T) {
	runner := &fakeRunner{}
	mem, svc := setup(t, runner)
	mem.AddComment(7, "dev", "/ai deploy prod")
	mem.AddComment(7, "dev", "/ai ask")
	if n, err := svc.HandleIssue(context.Background(), 7); err != nil || n != 2 {
		t.Fatalf("HandleIssue = %d, %v", n, err)
	}
	if len(runner.calls) != 0 {
		t.Fatal("no agent should run")
	}
	if !strings.Contains(mem.Comments[7][2], "`/ai deploy` is not a command. Available") || !strings.Contains(mem.Comments[7][3], "Ask a question after the command") {
		t.Fatalf("replies = %q", mem.Comments[7][2:])
	}
}

func TestSecondClaimBacksOff(t *testing.T) {
	ctx := context.Background()
	runner := &fakeRunner{res: agent.Result{Text: "ok"}}
	mem, svc := setup(t, runner)
	mem.AddComment(7, "dev", "/ai ask race")
	// Another run already claimed the command (its claim is older than ours will be).
	if _, err := mem.Comment(ctx, 7, "⏳ claimed elsewhere "+Marker(7001)); err != nil {
		t.Fatal(err)
	}
	cmd := Command{CommentID: 7001, Author: "dev", Verb: "ask", Args: "race"}
	if err := svc.ask(ctx, 7, cmd); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 0 {
		t.Fatal("the run that lost the claim must not run the agent")
	}
	comments, _ := mem.ListComments(ctx, 7)
	if len(comments) != 2 {
		t.Fatalf("the losing claim must be deleted, comments = %+v", comments)
	}
}

func TestAtMostMaxPerRun(t *testing.T) {
	runner := &fakeRunner{res: agent.Result{Text: "ok"}}
	mem, svc := setup(t, runner)
	for i := 0; i < MaxPerRun+2; i++ {
		mem.AddComment(7, "dev", "/ai ask q")
	}
	if n, _ := svc.HandleIssue(context.Background(), 7); n != MaxPerRun {
		t.Fatalf("answered %d, want %d", n, MaxPerRun)
	}
	if n, _ := svc.HandleIssue(context.Background(), 7); n != 2 {
		t.Fatalf("second run answered %d, want 2", n)
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		name string
		s    string
		n    int
		want string
	}{
		{"short", "abc", 5, "abc"},
		{"exact", "abcde", 5, "abcde"},
		{"ascii", "abcdef", 3, "abc …"},
		{"on a rune boundary", "a→b", 4, "a→ …"},
		{"inside a rune", "a→b", 2, "a …"},
		{"inside the first rune", "→b", 1, " …"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := truncate(tt.s, tt.n)
			if got != tt.want {
				t.Errorf("truncate(%q, %d) = %q, want %q", tt.s, tt.n, got, tt.want)
			}
			if !utf8.ValidString(got) {
				t.Errorf("truncate(%q, %d) = %q is not valid UTF-8", tt.s, tt.n, got)
			}
		})
	}
}
