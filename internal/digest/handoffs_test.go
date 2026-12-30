package digest

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const digestWorkflow = ".gitea/workflows/digest.yaml"

// change is a patch of path that replaces the line old with new.
func change(path, old, new string) string {
	return "diff --git a/" + path + " b/" + path + "\nindex 1111111111111111111111111111111111111111..2222222222222222222222222222222222222222 100644\n--- a/" + path + "\n+++ b/" + path + "\n@@ -1,3 +1,3 @@\n # head\n-" + old + "\n+" + new + "\n # tail\n"
}

// deletion is a patch that deletes path, whose content was one line.
func deletion(path string) string {
	return "diff --git a/" + path + " b/" + path + "\ndeleted file mode 100644\nindex 1111111111111111111111111111111111111111.." + cihandoff.ZeroBlob + "\n--- a/" + path + "\n+++ /dev/null\n@@ -1 +0,0 @@\n-on: push\n"
}

func marker(paths ...string) string {
	return markerFrom("1111111111111111111111111111111111111111", paths...)
}

// markerFrom is a handoff marker whose paths the agent changed from the blob from.
func markerFrom(from string, paths ...string) string {
	var es []string
	for _, p := range paths {
		es = append(es, `{"path":"`+p+`","from":"`+from+`","to":"2222222222222222222222222222222222222222"}`)
	}
	return "<!-- ai-harness:ci-handoff [" + strings.Join(es, ",") + "] -->"
}

// shown is the engine's handoff section with patch.
func shown(patch string) string {
	return "### CI changes for you to apply\n\n" + marker(cihandoff.Paths(patch)...) + "\n\n" + cihandoff.ApplyLead + " on the branch: save it as `ci.patch`. To apply it as is, comment `/ai apply-ci " + cihandoff.Digest(patch) + "`.\n\n" + cihandoff.DetailsOpen + "```diff\n" + patch + "```\n\n</details>\n"
}

// tooLarge is the engine's section of a handoff too large to show, of a change the agent made to the
// file whose content was from.
func tooLarge(from string, paths ...string) string {
	return "### CI changes for you to apply\n\n" + markerFrom(forge.BlobSHA(from), paths...) + "\n\nThe patch is 300 KB, " + cihandoff.TooLarge + ".\n"
}

// mergedPull adds a pull request, merged, opened by author into base, with body.
func mergedPull(mem *forge.Memory, author, base, title, body string) forge.PullRequest {
	if _, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: "ai/1-x", Base: base, Title: title, Body: "Closes #1\n\n" + body}); err != nil {
		panic(err) // the in-memory forge never fails it
	}
	i := len(mem.Pulls) - 1
	mem.Pulls[i].Open, mem.Pulls[i].Merged, mem.Pulls[i].Author = false, true, author
	return mem.Pulls[i]
}

func collectRepo(t *testing.T, src dispatch.Forge) Repo {
	t.Helper()
	from, to := period()
	r := collect(context.Background(), "homelab/h", src, "ai-bot", budgets{}, nil, from, to, discard)
	if r.Err != nil {
		t.Fatal(r.Err)
	}
	return r
}

func render(r Repo) string {
	from, to := period()
	return renderAll([]Repo{r}, from, to, "https://git/")
}

func TestDigestListsWaitingHandoffs(t *testing.T) {
	agentsWorkflow := ".gitea/workflows/agents.yaml"
	tests := []struct {
		name  string
		setup func(mem *forge.Memory) string // returns the line to find, "" for no handoff list
	}{
		{"a description's handoff, the file as the agent started (AC-3)", func(mem *forge.Memory) string {
			p := change(digestWorkflow, "old", "new")
			pr := mergedPull(mem, "ai-bot", "main", "Digest job", shown(p))
			mem.SetFile("main", digestWorkflow, "# head\nold\n# tail\n")
			return "- [homelab/h#" + num(pr) + "](" + pr.URL + ") Digest job: `" + digestWorkflow + "`, in the description (digest `" + cihandoff.Digest(p) + "`)"
		}},
		{"other lines changed since, the change never applied (AC-4)", func(mem *forge.Memory) string {
			p := change(agentsWorkflow, "timeout: 55", "timeout: 60")
			pr := mergedPull(mem, "ai-bot", "main", "Agents", shown(p))
			mem.SetFile("main", agentsWorkflow, "# a rewritten head\ntimeout: 55\n# a rewritten tail\n")
			return "[homelab/h#" + num(pr) + "]"
		}},
		{"applied, its context lines changed since (AC-5)", func(mem *forge.Memory) string {
			mergedPull(mem, "ai-bot", "main", "Agents", shown(change(agentsWorkflow, "timeout: 55", "timeout: 60")))
			mem.SetFile("main", agentsWorkflow, "# a rewritten head\ntimeout: 60\n# a rewritten tail\n")
			return ""
		}},
		{"a deleted file still there (AC-6)", func(mem *forge.Memory) string {
			pr := mergedPull(mem, "ai-bot", "main", "Drop", shown(deletion(digestWorkflow)))
			mem.SetFile("main", digestWorkflow, "on: push\n")
			return "[homelab/h#" + num(pr) + "]"
		}},
		{"a deleted file gone", func(mem *forge.Memory) string {
			mergedPull(mem, "ai-bot", "main", "Drop", shown(deletion(digestWorkflow)))
			return ""
		}},
		{"marked applied by /ai apply-ci (AC-7)", func(mem *forge.Memory) string {
			p := change(digestWorkflow, "old", "new")
			body := shown(p)
			mergedPull(mem, "ai-bot", "main", "Digest job", cihandoff.AppliedText(body, strings.Index(body, cihandoff.DetailsOpen), cihandoff.Digest(p), "abc123", "dev"))
			mem.SetFile("main", digestWorkflow, "# head\nold\n# tail\n")
			return ""
		}},
		{"an adapted change (AC-10)", func(mem *forge.Memory) string {
			pr := mergedPull(mem, "ai-bot", "main", "Digest job", shown(change(digestWorkflow, "old", "new")))
			mem.SetFile("main", digestWorkflow, "# head\nnewer\n# tail\n")
			return "[homelab/h#" + num(pr) + "]"
		}},
		{"too large to show (AC-11)", func(mem *forge.Memory) string {
			pr := mergedPull(mem, "ai-bot", "main", "Big", tooLarge("on: push\n", digestWorkflow))
			mem.SetFile("main", digestWorkflow, "on: push\n") // what the agent started from
			return "- [homelab/h#" + num(pr) + "](" + pr.URL + ") Big: `" + digestWorkflow + "`, in the description (too large to show)"
		}},
		{"merged into another branch (AC-13)", func(mem *forge.Memory) string {
			pr := mergedPull(mem, "ai-bot", "release", "Digest job", shown(change(digestWorkflow, "old", "new")))
			mem.SetFile("release", digestWorkflow, "# head\nnew\n# tail\n")
			mem.SetFile("main", digestWorkflow, "# head\nold\n# tail\n")
			return "[homelab/h#" + num(pr) + "]"
		}},
		{"closed without merging (AC-14)", func(mem *forge.Memory) string {
			mergedPull(mem, "ai-bot", "main", "Digest job", shown(change(digestWorkflow, "old", "new")))
			mem.Pulls[len(mem.Pulls)-1].Merged = false
			return ""
		}},
		{"a person's pull request with a harness comment (AC-15)", func(mem *forge.Memory) string {
			p := change(digestWorkflow, "old", "new")
			pr := mergedPull(mem, "dev", "main", "By hand", "my change")
			mem.AddComment(pr.Number, "ai-bot", shown(p))
			id := commentID(t, mem, pr.Number)
			return "- [homelab/h#" + num(pr) + "](" + pr.URL + ") By hand: `" + digestWorkflow + "`, in [a comment](" + pr.URL + "#issuecomment-" + id + ") (digest `" + cihandoff.Digest(p) + "`)"
		}},
		{"a person's handoff text does not count", func(mem *forge.Memory) string {
			pr := mergedPull(mem, "dev", "main", "By hand", shown(change(digestWorkflow, "old", "new")))
			mem.AddComment(pr.Number, "dev", shown(change(digestWorkflow, "old", "new")))
			return ""
		}},
		{"an applied marker in the agent's report and a patch line (AC-16)", func(mem *forge.Memory) string {
			// A line of one patch names the other handoff's digest; the agent's report, mid-line, the
			// patch's own.
			other := change(".gitea/workflows/a.yaml", "old", "new")
			p := change(digestWorkflow, "old", "new") + "+<!-- ai-harness:ci-applied digest=" + cihandoff.Digest(other) + " commit=abc -->\n"
			report := "Done: <!-- ai-harness:ci-applied digest=" + cihandoff.Digest(p) + " commit=abc -->\n\n"
			mergedPull(mem, "ai-bot", "main", "Digest job", report+shown(other)+"\n"+shown(p))
			mem.SetFile("main", digestWorkflow, "# head\nold\n# tail\n")
			mem.SetFile("main", ".gitea/workflows/a.yaml", "# head\nold\n# tail\n")
			return "(digest `" + cihandoff.Digest(other) + "`)\n- [homelab/h#900](https://git/pulls/900) Digest job: `" + digestWorkflow + "`, in the description (digest `" + cihandoff.Digest(p) + "`)"
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem := forge.NewMemory(workflow.ExclusiveScopes)
			mem.AddIssue(1, false)
			want := tt.setup(mem)
			out := render(collectRepo(t, mem))
			if want == "" {
				if strings.Contains(out, "CI changes never applied") {
					t.Errorf("a handoff is listed:\n%s", out)
				}
				if !strings.Contains(out, "Nothing: no open ticket") {
					t.Errorf("no Nothing line:\n%s", out)
				}
				return
			}
			if !strings.Contains(out, "**CI changes never applied**") || !strings.Contains(out, want) {
				t.Errorf("digest misses %q:\n%s", want, out)
			}
			if strings.Contains(out, "Nothing: no open ticket") {
				t.Errorf("the Nothing line shows with a waiting handoff:\n%s", out)
			}
		})
	}
}

func num(pr forge.PullRequest) string { return itoa(pr.Number) }

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func commentID(t *testing.T, mem *forge.Memory, number int64) string {
	t.Helper()
	cs, err := mem.ListComments(context.Background(), number)
	if err != nil || len(cs) == 0 {
		t.Fatalf("comments of #%d: %v %v", number, cs, err)
	}
	return itoa(cs[len(cs)-1].ID)
}

// A too-large handoff leaves the list once its file differs from the agent's starting version (EC-6).
func TestDigestTooLargeHandoffLeavesOnceChanged(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mergedPull(mem, "ai-bot", "main", "Big", tooLarge("on: push\n", digestWorkflow))
	mem.SetFile("main", digestWorkflow, "on: [push]\n")
	if out := render(collectRepo(t, mem)); strings.Contains(out, "CI changes never applied") {
		t.Errorf("listed:\n%s", out)
	}
}

// Only the latest handoff of a path is listed: a later harness comment replaces the description's (AC-12).
func TestDigestListsTheLatestHandoffOfAPath(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	first, second := change(digestWorkflow, "old", "new"), change(digestWorkflow, "old", "newer")
	pr := mergedPull(mem, "ai-bot", "main", "Digest job", shown(first))
	mem.AddComment(pr.Number, "ai-bot", shown(second))
	mem.SetFile("main", digestWorkflow, "# head\nold\n# tail\n")
	r := collectRepo(t, mem)
	if len(r.Handoffs) != 1 || r.Handoffs[0].Digest != cihandoff.Digest(second) || !strings.HasPrefix(r.Handoffs[0].Where, "[a comment](") {
		t.Fatalf("handoffs = %+v", r.Handoffs)
	}
}

// Handoffs are ordered by pull request number, oldest first within one; no ticket waits, so the
// Nothing line is absent (AC-9).
func TestDigestOrdersHandoffs(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	a, b, c := ".gitea/workflows/a.yaml", ".gitea/workflows/b.yaml", ".gitea/workflows/c.yaml"
	low := mergedPull(mem, "ai-bot", "main", "Low", shown(change(a, "old", "new")))
	high := mergedPull(mem, "ai-bot", "main", "High", shown(change(b, "old", "new")))
	mem.AddComment(low.Number, "ai-bot", shown(change(c, "old", "new")))
	// The platform lists the newer pull request first.
	mem.Pulls[0], mem.Pulls[1] = mem.Pulls[1], mem.Pulls[0]
	for _, p := range []string{a, b, c} {
		mem.SetFile("main", p, "# head\nold\n# tail\n")
	}
	r := collectRepo(t, mem)
	var got []string
	for _, h := range r.Handoffs {
		got = append(got, itoa(h.Number)+":"+h.Files[0])
	}
	want := []string{itoa(low.Number) + ":" + a, itoa(low.Number) + ":" + c, itoa(high.Number) + ":" + b}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("order = %v, want %v", got, want)
	}
	out := render(r)
	if strings.Contains(out, "Nothing: no open ticket") || strings.Index(out, "#"+itoa(low.Number)+"]") > strings.Index(out, "#"+itoa(high.Number)+"]") {
		t.Errorf("digest:\n%s", out)
	}
}

// The Nothing line shows when no ticket and no handoff waits (AC-8), and not when only a ticket waits.
func TestDigestNothingLine(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	if out := render(collectRepo(t, mem)); !strings.Contains(out, "Nothing: no open ticket") || strings.Contains(out, "CI changes never applied") {
		t.Errorf("digest:\n%s", out)
	}
	mem.AddIssue(3, true, "ai/failed")
	if out := render(collectRepo(t, mem)); strings.Contains(out, "Nothing: no open ticket") {
		t.Errorf("digest:\n%s", out)
	}
}

// failingPullComments fails the comments of one pull request.
type failingPullComments struct {
	*forge.Memory
	number int64
}

func (f failingPullComments) ListComments(ctx context.Context, number int64) ([]forge.Comment, error) {
	if number == f.number {
		return nil, errors.New("HTTP 502")
	}
	return f.Memory.ListComments(ctx, number)
}

// A pull request whose comments cannot be read is named with the error, and the digest still lists
// the others (AC-17).
func TestDigestNamesAnUnreadablePullRequest(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	broken := mergedPull(mem, "ai-bot", "main", "Broken", shown(change(digestWorkflow, "old", "new")))
	fine := mergedPull(mem, "ai-bot", "main", "Fine", shown(change(".gitea/workflows/b.yaml", "old", "new")))
	mem.SetFile("main", ".gitea/workflows/b.yaml", "# head\nold\n# tail\n")
	from, to := period()
	r := collect(context.Background(), "homelab/h", failingPullComments{mem, broken.Number}, "ai-bot", budgets{}, nil, from, to, discard)
	out := render(r)
	for _, want := range []string{
		"- [homelab/h#" + num(broken) + "](" + broken.URL + ") Broken: could not be read: list comments of #" + num(broken) + ": HTTP 502",
		"[homelab/h#" + num(fine) + "](" + fine.URL + ") Fine:",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
}

// failingFile fails the read of one path on the default branch.
type failingFile struct {
	*forge.Memory
	path string
}

func (f failingFile) FileContent(ctx context.Context, branch, path string) (string, string, error) {
	if path == f.path {
		return "", "", errors.New("HTTP 502")
	}
	return f.Memory.FileContent(ctx, branch, path)
}

// failingDefaultBranch fails the read of the default branch.
type failingDefaultBranch struct{ *forge.Memory }

func (failingDefaultBranch) DefaultBranch(context.Context) (string, error) {
	return "", errors.New("HTTP 502")
}

// A file of the default branch that cannot be read names each pull request that hands it over, with
// the error, and the digest still lists the others (EC-12, NFR-4).
func TestDigestNamesAPullRequestWithAnUnreadableFile(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	one := mergedPull(mem, "ai-bot", "main", "One", shown(change(digestWorkflow, "old", "new")))
	two := mergedPull(mem, "ai-bot", "main", "Two", shown(change(digestWorkflow, "old", "newer")))
	fine := mergedPull(mem, "ai-bot", "main", "Fine", shown(change(".gitea/workflows/b.yaml", "old", "new")))
	mem.SetFile("main", ".gitea/workflows/b.yaml", "# head\nold\n# tail\n")
	r := collectRepo(t, failingFile{mem, digestWorkflow})
	out := render(r)
	for _, want := range []string{
		"- [homelab/h#" + num(one) + "](" + one.URL + ") One: could not be read: read " + digestWorkflow + " on main: HTTP 502\n",
		"- [homelab/h#" + num(two) + "](" + two.URL + ") Two: could not be read: read " + digestWorkflow + " on main: HTTP 502\n",
		"- [homelab/h#" + num(fine) + "](" + fine.URL + ") Fine: `.gitea/workflows/b.yaml`, in the description",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("digest misses %q:\n%s", want, out)
		}
	}
}

// When the default branch cannot be read, the digest is still collected, and its list names the
// repository with the error (NFR-4, D-5).
func TestDigestNamesAnUnreadableDefaultBranch(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	mergedPull(mem, "ai-bot", "main", "One", shown(change(digestWorkflow, "old", "new")))
	out := render(collectRepo(t, failingDefaultBranch{mem}))
	if want := "- homelab/h: could not be read: read the default branch: HTTP 502\n"; !strings.Contains(out, want) {
		t.Errorf("digest misses %q:\n%s", want, out)
	}
}

// counting counts the reads of the source.
type counting struct {
	*forge.Memory
	merged   int
	comments map[int64]int
	files    map[string]int
}

func (c *counting) ListMergedPullRequests(ctx context.Context) ([]forge.PullRequest, error) {
	c.merged++
	return c.Memory.ListMergedPullRequests(ctx)
}

func (c *counting) ListComments(ctx context.Context, number int64) ([]forge.Comment, error) {
	c.comments[number]++
	return c.Memory.ListComments(ctx, number)
}

func (c *counting) FileContent(ctx context.Context, branch, path string) (string, string, error) {
	c.files[path]++
	return c.Memory.FileContent(ctx, branch, path)
}

// One digest run lists the merged pull requests once, each one's comments once, and reads a path
// once, however many handoffs name it (AC-18).
func TestDigestReadsOnce(t *testing.T) {
	mem := forge.NewMemory(workflow.ExclusiveScopes)
	var prs []forge.PullRequest
	for _, title := range []string{"One", "Two", "Three"} {
		prs = append(prs, mergedPull(mem, "ai-bot", "main", title, shown(change(digestWorkflow, "old", "new "+title))))
	}
	mem.SetFile("main", digestWorkflow, "# head\nold\n# tail\n")
	src := &counting{Memory: mem, comments: map[int64]int{}, files: map[string]int{}}
	r := collectRepo(t, src)
	if len(r.Handoffs) != 3 {
		t.Fatalf("handoffs = %+v", r.Handoffs)
	}
	if src.merged != 1 || src.files[digestWorkflow] != 1 {
		t.Errorf("merged listed %d times, %s read %d times", src.merged, digestWorkflow, src.files[digestWorkflow])
	}
	for _, pr := range prs {
		if src.comments[pr.Number] != 1 {
			t.Errorf("comments of #%d listed %d times", pr.Number, src.comments[pr.Number])
		}
	}
}
