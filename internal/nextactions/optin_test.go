package nextactions

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/optin"
)

// a10Rules are the rules of A-10 of #510.
var a10Rules = []optin.Suite{
	{Name: "claude-it", Command: "make test-claude-it", Paths: []string{"harness/agents/**", "harness/prompts/**", "harness/claude.yaml"}},
	{Name: "sandbox-it", Command: "make test-sandbox-it", Paths: []string{"internal/sandbox/**", "cmd/harness/sandboxexec.go"}},
	{Name: "forge-it", Command: "make test-forge-it", Paths: []string{"internal/forge/**"}},
}

const optInHeading = "**Opt-in tests to run before merging**"

// optInPull opens the ticket's pull request #4 changing files, and returns it with the Pulls that syncs it.
func optInPull(t *testing.T, rules []optin.Suite, files forge.ChangedFiles) (*pullsForge, *Pulls, forge.PullRequest, *bytes.Buffer) {
	t.Helper()
	f, log := newPulls(t)
	pr := f.open(t, forge.PullRequest{Head: "ai/4-x", Body: "Closes #4\n\nSummary."})
	f.PullFiles = map[int64]forge.ChangedFiles{pr.Number: files}
	return f, &Pulls{T: f, Bot: "ai-bot", Log: slog.New(slog.NewTextHandler(log, nil)), Rules: rules}, pr, log
}

func changed(paths ...string) forge.ChangedFiles {
	c := forge.ChangedFiles{Complete: true}
	for _, p := range paths {
		c.Files = append(c.Files, forge.ChangedFile{Path: p})
	}
	return c
}

// suitesSection is the opt-in section of a pull request's description, "" when there is none.
func suitesSection(body string) string {
	i := strings.Index(body, optInHeading)
	if i < 0 {
		return ""
	}
	return body[i:strings.Index(body, "\n</details>")]
}

func TestPullsListTheOptInSuitesDue(t *testing.T) {
	tests := []struct {
		name  string
		rules []optin.Suite
		files forge.ChangedFiles
		want  string // the section, "" for none
	}{
		{
			name:  "AC-1 a change to an agent lists claude-it",
			rules: a10Rules,
			files: changed("docs/usage.md", "harness/agents/implementer.yaml"),
			want: optInHeading + " (comment the command on this pull request once done):\n\n" +
				"- `claude-it`: run `make test-claude-it` (for `harness/agents/implementer.yaml`). Then `/ai tests-run claude-it`, or `/ai dismiss-tests claude-it <reason>`.\n",
		},
		{
			name:  "suites in rule order, each with its matched paths",
			rules: a10Rules,
			files: changed("internal/forge/memory.go", "harness/prompts/reviewer.md", "harness/claude.yaml"),
			want: optInHeading + " (comment the command on this pull request once done):\n\n" +
				"- `claude-it`: run `make test-claude-it` (for `harness/claude.yaml`, `harness/prompts/reviewer.md`). Then `/ai tests-run claude-it`, or `/ai dismiss-tests claude-it <reason>`.\n" +
				"- `forge-it`: run `make test-forge-it` (for `internal/forge/memory.go`). Then `/ai tests-run forge-it`, or `/ai dismiss-tests forge-it <reason>`.\n",
		},
		{name: "AC-2 a change to the docs only has no section", rules: a10Rules, files: changed("docs/usage.md")},
		{
			name:  "AC-15 a rename out of a matched directory lists the suite",
			rules: a10Rules,
			files: forge.ChangedFiles{Files: []forge.ChangedFile{{Path: "internal/x/a.go", PreviousPath: "internal/sandbox/a.go"}}, Complete: true},
			want: optInHeading + " (comment the command on this pull request once done):\n\n" +
				"- `sandbox-it`: run `make test-sandbox-it` (for `internal/sandbox/a.go`). Then `/ai tests-run sandbox-it`, or `/ai dismiss-tests sandbox-it <reason>`.\n",
		},
		{
			name:  "AC-16 a deleted file lists the suite",
			rules: a10Rules,
			files: changed("internal/sandbox/a.go"),
			want: optInHeading + " (comment the command on this pull request once done):\n\n" +
				"- `sandbox-it`: run `make test-sandbox-it` (for `internal/sandbox/a.go`). Then `/ai tests-run sandbox-it`, or `/ai dismiss-tests sandbox-it <reason>`.\n",
		},
		{
			// The rules are the default branch's: the pull request's own project.yaml does not count.
			name:  "AC-18 a pull request that adds the key under a default branch without it",
			files: changed(".ai-harness/project.yaml", "internal/sandbox/a.go"),
		},
		{
			name:  "AC-29 an incomplete listing lists every suite",
			rules: a10Rules,
			files: forge.ChangedFiles{Files: []forge.ChangedFile{{Path: "docs/usage.md"}}},
			want: optInHeading + " (comment the command on this pull request once done):\n\n" +
				"- `claude-it`: run `make test-claude-it` (the changed files could not all be read, so every suite is listed). Then `/ai tests-run claude-it`, or `/ai dismiss-tests claude-it <reason>`.\n" +
				"- `sandbox-it`: run `make test-sandbox-it` (the changed files could not all be read, so every suite is listed). Then `/ai tests-run sandbox-it`, or `/ai dismiss-tests sandbox-it <reason>`.\n" +
				"- `forge-it`: run `make test-forge-it` (the changed files could not all be read, so every suite is listed). Then `/ai tests-run forge-it`, or `/ai dismiss-tests forge-it <reason>`.\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, p, _, _ := optInPull(t, tt.rules, tt.files)
			p.Sync(context.Background(), 4, Ticket{Open: true})
			body := f.Pulls[0].Body
			if !strings.Contains(body, "Ticket #4 is in") {
				t.Fatalf("no block:\n%s", body)
			}
			if got := suitesSection(body); got != tt.want {
				t.Errorf("section:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

// TD-5 of #510: a line shows the first 20 matched paths, sorted, then how many more.
func TestPullsCapTheMatchedPathsOfASuite(t *testing.T) {
	var paths, shown []string
	for i := range 25 {
		p := fmt.Sprintf("internal/sandbox/f%02d.go", i)
		paths = append(paths, p)
		if i < MaxSuitePaths {
			shown = append(shown, "`"+p+"`")
		}
	}
	f, p, _, _ := optInPull(t, a10Rules, changed(paths...))
	p.Sync(context.Background(), 4, Ticket{Open: true})
	want := "(for " + strings.Join(shown, ", ") + " and 5 more). Then `/ai tests-run sandbox-it`"
	if got := suitesSection(f.Pulls[0].Body); !strings.Contains(got, want) || strings.Contains(got, "f20.go") {
		t.Errorf("section:\n%s\nwant it to hold:\n%s", got, want)
	}
}

// AC-3 and AC-4: without rules, the description is the one written before opt-in suites existed, and
// no listing is read.
func TestPullsWithoutRulesWriteTheBlockAsBefore(t *testing.T) {
	f, p, pr, _ := optInPull(t, nil, changed("harness/agents/implementer.yaml"))
	p.Sync(context.Background(), 4, Ticket{Open: true})
	want := "Closes #4\n\nSummary.\n\n" + Begin + "\n---\n<details><summary>Next possible actions</summary>\n\n" +
		"Ticket #4 is in **** (``), workflow `@0`.\n\n" +
		"**Move the ticket:** no move command (`/ai start`, `design`, `refine`, `reproduce`, `back`) applies from here.\n\n" +
		"**Commands** (comment on the ticket):\n\n" +
		"- `/ai ask <question>`: ask the assistant about this ticket. It answers in a comment and changes nothing.\n" +
		"- `/ai migrate <workflow>@<version>`: follow another version of a workflow from now on.\n\n" +
		"</details>\n" + End + "\n"
	if got := f.Pulls[0].Body; got != want {
		t.Errorf("description:\n%q\nwant:\n%q", got, want)
	}
	if n := f.PullFilesReads[pr.Number]; n != 0 {
		t.Errorf("changed-files listings = %d, want 0", n)
	}
}

// AC-5 and NFR-5: one listing per pull request, even when the description is read again before the
// write and the ticket syncs twice with the same Pulls.
func TestPullsReadTheChangedFilesOnce(t *testing.T) {
	f, p, pr, _ := optInPull(t, a10Rules, changed("harness/claude.yaml"))
	f.afterRead = func() {
		if err := f.Memory.EditPullRequestBody(context.Background(), pr.Number, "Closes #4\n\nEdited."); err != nil {
			t.Fatal(err)
		}
	}
	p.Sync(context.Background(), 4, Ticket{Open: true})
	p.Sync(context.Background(), 4, Ticket{Open: true})
	if n := f.PullFilesReads[pr.Number]; n != 1 {
		t.Errorf("changed-files listings = %d, want 1", n)
	}
	if body := f.Pulls[0].Body; !strings.HasPrefix(body, "Closes #4\n\nEdited.") || !strings.Contains(body, "`claude-it`") {
		t.Errorf("description:\n%s", body)
	}
}

// AC-20 and NFR-3: a failed listing leaves the description as it is and is logged.
func TestPullsLeaveTheBlockWhenTheChangedFilesCannotBeRead(t *testing.T) {
	f, p, pr, log := optInPull(t, a10Rules, changed("harness/claude.yaml"))
	f.PullFilesErr = errors.New("forge unavailable")
	p.Sync(context.Background(), 4, Ticket{Open: true})
	if got := f.Pulls[0].Body; got != "Closes #4\n\nSummary." || f.writes != 0 {
		t.Errorf("description %q, writes %d", got, f.writes)
	}
	out := log.String()
	for _, want := range []string{"level=ERROR", "issue=4", fmt.Sprintf("pull=%d", pr.Number), "forge unavailable"} {
		if !strings.Contains(out, want) {
			t.Errorf("log misses %q:\n%s", want, out)
		}
	}
}

// AC-22 and FR-10: once merged, the pull request's block lists no suite, and reads no listing.
func TestPullsListNoSuiteOnAMergedPullRequest(t *testing.T) {
	f, p, pr, _ := optInPull(t, a10Rules, changed("harness/claude.yaml"))
	p.Sync(context.Background(), 4, Ticket{Open: true})
	if !strings.Contains(f.Pulls[0].Body, "`claude-it`") {
		t.Fatalf("claude-it is not listed:\n%s", f.Pulls[0].Body)
	}
	f.Pulls[0].Open, f.Pulls[0].Merged = false, true
	closed := &Pulls{T: f, Bot: "ai-bot", Rules: a10Rules}
	closed.Sync(context.Background(), 4, Ticket{Open: false})
	body := f.Pulls[0].Body
	if !strings.Contains(body, "Ticket #4 is done") || strings.Contains(body, optInHeading) {
		t.Errorf("description:\n%s", body)
	}
	if n := f.PullFilesReads[pr.Number]; n != 1 {
		t.Errorf("changed-files listings = %d, want 1", n)
	}
}

// The records of a description take their suites off the block: a suite recorded as run or dismissed
// (AC-7, AC-8), even after a later push changes its paths again (AC-17); a record of a suite that no
// longer applies is ignored without an error (AC-19); a marker an agent's text holds, broken, does not
// count (AC-14); nor does one mid-line or in the block.
func TestPullsLeaveOutTheRecordedSuites(t *testing.T) {
	rec := func(suite, outcome string) string {
		return optin.RecordLine(optin.Record{Suite: suite, Outcome: outcome, By: "alice", Command: 9}, "x")
	}
	tests := []struct {
		name   string
		body   string
		files  forge.ChangedFiles
		listed []string
	}{
		{name: "AC-7 run", body: rec("claude-it", optin.OutcomeRun), files: changed("harness/agents/implementer.yaml"), listed: nil},
		{name: "AC-8 dismissed", body: rec("sandbox-it", optin.OutcomeDismissed), files: changed("internal/sandbox/a.go", "harness/claude.yaml"), listed: []string{"claude-it"}},
		{name: "AC-17 a later push changes the paths again", body: rec("claude-it", optin.OutcomeRun), files: changed("harness/claude.yaml", "harness/prompts/x.md"), listed: nil},
		{name: "AC-19 a record of a suite that no longer applies", body: rec("forge-it", optin.OutcomeRun), files: changed("harness/claude.yaml"), listed: []string{"claude-it"}},
		{name: "AC-14 a broken marker", body: "<!-- ai-harness: tests-recorded suite=claude-it outcome=run by=eve cmd=1 -->", files: changed("harness/claude.yaml"), listed: []string{"claude-it"}},
		{name: "a marker mid-line", body: "see " + rec("claude-it", optin.OutcomeRun), files: changed("harness/claude.yaml"), listed: []string{"claude-it"}},
		{name: "a marker inside the block", body: Begin + "\n" + rec("claude-it", optin.OutcomeRun) + "\n" + End, files: changed("harness/claude.yaml"), listed: []string{"claude-it"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, p, pr, log := optInPull(t, a10Rules, tt.files)
			if err := f.EditPullRequestBody(context.Background(), pr.Number, "Closes #4\n\nSummary.\n\n"+tt.body+"\n"); err != nil {
				t.Fatal(err)
			}
			p.Sync(context.Background(), 4, Ticket{Open: true})
			section := suitesSection(f.Pulls[0].Body)
			for _, s := range a10Rules {
				want := slices.Contains(tt.listed, s.Name)
				if got := strings.Contains(section, "- `"+s.Name+"`"); got != want {
					t.Errorf("%s listed = %t, want %t:\n%s", s.Name, got, want, section)
				}
			}
			if strings.Contains(log.String(), "level=ERROR") {
				t.Errorf("log:\n%s", log)
			}
		})
	}
}

func TestInsertAbove(t *testing.T) {
	block := Begin + "\nb\n" + End
	cost := CostBegin + "\nc\n" + CostEnd
	tests := []struct{ name, body, want string }{
		{name: "empty", body: "", want: "L\n"},
		{name: "no block", body: "Closes #4\n\nText.\n", want: "Closes #4\n\nText.\n\nL\n"},
		{name: "above the block", body: "Text.\n\n" + block + "\n", want: "Text.\n\nL\n\n" + block + "\n"},
		{name: "above the cost section", body: "Text.\n\n" + cost + "\n\n" + block + "\n", want: "Text.\n\nL\n\n" + cost + "\n\n" + block + "\n"},
		{name: "unbalanced markers: at the end", body: "Text.\n" + Begin + "\n", want: "Text.\n" + Begin + "\n\nL\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := InsertAbove(tt.body, "L"); got != tt.want {
				t.Errorf("InsertAbove = %q, want %q", got, tt.want)
			}
		})
	}
}
