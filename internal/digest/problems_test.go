package digest

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// TestTheDigestListsTheProblems holds AC-13 and AC-14: the Problems section lists each repository's
// groups with their counts and links, each text one code span; a repository that could not be read
// shows its error.
func TestTheDigestListsTheProblems(t *testing.T) {
	ctx := context.Background()
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mem.AddIssue(4, true, "status/in-progress")
	rec := func(id, agent string, problems ...string) string {
		return usage.Format(usage.Record{Version: usage.Version, RunID: id, Agent: agent, Model: "m", Outcome: usage.OK,
			End: time.Now(), Ticket: 4, Problems: problems})
	}
	mem.AddComment(4, "ai-bot", "✅ done\n\n"+rec("1-c1", "implementer", "go version is refused"))
	mem.AddComment(4, "ai-bot", "✅ done\n\n"+rec("2-c2", "reviewer", "go version is refused", "x` @someone <b>x</b> | `y"))
	from, to := period()
	r := collect(ctx, "homelab/cqrs", mem, "ai-bot", budgets{}, nil, from, to, discard)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	cs, err := mem.ListComments(ctx, 4)
	if err != nil {
		t.Fatal(err)
	}
	link := func(i int) string {
		return "[#4](https://git/homelab/cqrs/issues/4#issuecomment-" + strconv.FormatInt(cs[i].ID, 10) + ")"
	}
	out := renderAll([]Repo{r, {Name: "homelab/gone", Err: errors.New("404 not found")}}, from, to, "https://git/")
	for _, want := range []string{
		"## Problems",
		"| Repository | Problem | Runs | Agents | Recorded in |\n|---|---|---|---|---|\n",
		"| homelab/cqrs | `go version is refused` | 2 | implementer, reviewer | " + link(0) + " " + link(1) + " |",
		"| homelab/cqrs | ``x` @someone <b>x</b> \\| `y`` | 1 | reviewer | " + link(1) + " |",
		"| homelab/gone | could not be read: 404 not found | | | | | |\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
}

// TestTheDigestSaysWhenNoRunReportedAProblem holds FR-11 for the digest.
func TestTheDigestSaysWhenNoRunReportedAProblem(t *testing.T) {
	from, to := period()
	out := renderAll([]Repo{{Name: "homelab/cqrs", ByStatus: map[string]int{}, Runs: map[string]AgentRuns{}}}, from, to, "https://git")
	if !strings.Contains(out, "## Problems\n\n") || !strings.Contains(out, stats.NoProblems) {
		t.Errorf("digest misses the empty Problems section:\n%s", out)
	}
}
