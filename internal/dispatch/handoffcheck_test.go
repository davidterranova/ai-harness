package dispatch

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

const workflowPath = ".github/workflows/release.yaml"

// patchFor is a --full-index patch of path, from before to after in one hunk that replaces every
// line; "" is no file.
func patchFor(path, before, after string) string {
	blob := func(content string) string {
		if content == "" {
			return cihandoff.ZeroBlob
		}
		return forge.BlobSHA(content)
	}
	lines := func(content, prefix string) (string, int) {
		if content == "" {
			return "", 0
		}
		ls := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
		return prefix + strings.Join(ls, "\n"+prefix) + "\n", len(ls)
	}
	removed, nr := lines(before, "-")
	added, na := lines(after, "+")
	header, from, to := "", "--- a/"+path, "+++ b/"+path
	switch {
	case before == "":
		header, from = "new file mode 100644\n", "--- /dev/null"
	case after == "":
		header, to = "deleted file mode 100644\n", "+++ /dev/null"
	}
	return "diff --git a/" + path + " b/" + path + "\n" + header + "index " + blob(before) + ".." + blob(after) + "\n" + from + "\n" + to + "\n" +
		fmt.Sprintf("@@ -1,%d +1,%d @@\n", nr, na) + removed + added
}

// mergedHandoff is ticket #4, closed by the merged bot pull request #900 whose description hands
// over the given CI changes.
func mergedHandoff(t *testing.T, ci ciChanges) (*forge.Memory, HandoffCheck, forge.PullRequest) {
	t.Helper()
	mem := forge.NewMemory(nil)
	mem.AddIssue(4, false)
	body := "Closes #4\n\nDone.\n\n" + ciSection(ci, ciNotInDiff, "on the branch `ai/4-x`, before you merge")
	pr, err := mem.CreatePullRequest(context.Background(), forge.PullRequest{Head: "ai/4-x", Base: "main", Title: "ci: x", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	mem.Pulls[len(mem.Pulls)-1].Open, mem.Pulls[len(mem.Pulls)-1].Merged = false, true
	return mem, HandoffCheck{T: mem, Bot: mem.Bot, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}, pr
}

func TestHandoffCheck(t *testing.T) {
	tests := []struct {
		name    string
		ci      ciChanges
		onMain  map[string]string // files on the default branch after the merge
		warning bool
	}{
		{name: "new workflow never applied", ci: ciChanges{workflowPath: patchFor(workflowPath, "", "on: push\n")}, warning: true},
		{name: "new workflow applied", ci: ciChanges{workflowPath: patchFor(workflowPath, "", "on: push\n")}, onMain: map[string]string{workflowPath: "on: push\n"}},
		// A change a person adapted is not recognised: the warning stays (FR-8, EC-4).
		{name: "new workflow applied with a human's edit", ci: ciChanges{workflowPath: patchFor(workflowPath, "", "on: push\n")}, onMain: map[string]string{workflowPath: "on: [push]\n"}, warning: true},
		{name: "new workflow applied, other lines added since", ci: ciChanges{workflowPath: patchFor(workflowPath, "", "on: push\n")}, onMain: map[string]string{workflowPath: "# CI\non: push\njobs: {}\n"}},
		{name: "change never applied", ci: ciChanges{workflowPath: patchFor(workflowPath, "old\n", "new\n")}, onMain: map[string]string{workflowPath: "old\n"}, warning: true},
		// The file changed since the agent started, but only in lines the patch does not change (AC-19).
		{name: "change never applied, other lines changed since", ci: ciChanges{workflowPath: patchFor(workflowPath, "old\n", "new\n")}, onMain: map[string]string{workflowPath: "# a comment\nold\n"}, warning: true},
		{name: "change applied", ci: ciChanges{workflowPath: patchFor(workflowPath, "old\n", "new\n")}, onMain: map[string]string{workflowPath: "new\n"}},
		{name: "deletion never applied", ci: ciChanges{workflowPath: patchFor(workflowPath, "old\n", "")}, onMain: map[string]string{workflowPath: "old\n"}, warning: true},
		{name: "deletion applied", ci: ciChanges{workflowPath: patchFor(workflowPath, "old\n", "")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			mem, check, pr := mergedHandoff(t, tt.ci)
			for p, c := range tt.onMain {
				mem.SetFile("main", p, c)
			}
			if err := check.AfterClose(ctx, 4); err != nil {
				t.Fatal(err)
			}
			got := mem.Comments[4]
			if !tt.warning {
				if len(got) != 0 {
					t.Fatalf("comments = %q, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0], "CI changes not applied") || !strings.Contains(got[0], "`"+workflowPath+"`") || !strings.Contains(got[0], pr.URL) {
				t.Fatalf("comments = %q", got)
			}
			// The check runs again on every event of the closed ticket: it says it once.
			if err := check.AfterClose(ctx, 4); err != nil {
				t.Fatal(err)
			}
			if len(mem.Comments[4]) != 1 {
				t.Fatalf("a second run commented again: %q", mem.Comments[4])
			}
		})
	}
}

// A later handoff, in the bot's comment on the pull request, replaces the description's.
func TestHandoffCheckReadsTheLatestHandoff(t *testing.T) {
	ctx := context.Background()
	mem, check, pr := mergedHandoff(t, ciChanges{workflowPath: patchFor(workflowPath, "", "first\n")})
	if _, err := mem.Comment(ctx, pr.Number, ciSection(ciChanges{workflowPath: patchFor(workflowPath, "old\n", "")}, ciNotInDiff, "here")); err != nil {
		t.Fatal(err)
	}
	// The later handoff deletes the file, and main has none: applied.
	if err := check.AfterClose(ctx, 4); err != nil {
		t.Fatal(err)
	}
	if len(mem.Comments[4]) != 0 {
		t.Fatalf("comments = %q, want none", mem.Comments[4])
	}
}

func TestHandoffCheckIgnores(t *testing.T) {
	ci := ciChanges{workflowPath: patchFor(workflowPath, "", "on: push\n")}
	tests := []struct {
		name  string
		setup func(mem *forge.Memory)
	}{
		{name: "an open ticket", setup: func(mem *forge.Memory) { mem.AddIssue(4, true) }},
		{name: "a person's pull request", setup: func(mem *forge.Memory) { mem.Pulls[0].Author = "someone" }},
		{name: "a pull request still open", setup: func(mem *forge.Memory) { mem.Pulls[0].Open, mem.Pulls[0].Merged = true, false }},
		{name: "a handoff from someone else's comment", setup: func(mem *forge.Memory) {
			mem.Pulls[0].Body = "Closes #4"
			mem.Comments[900] = append(mem.Comments[900], ciSection(ci, ciNotInDiff, "here"))
			mem.Authors[900] = append(mem.Authors[900], "someone")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mem, check, _ := mergedHandoff(t, ci)
			tt.setup(mem)
			if err := check.AfterClose(context.Background(), 4); err != nil {
				t.Fatal(err)
			}
			if len(mem.Comments[4]) != 0 {
				t.Fatalf("comments = %q, want none", mem.Comments[4])
			}
		})
	}
}

func TestHandoffMarkerRoundTrips(t *testing.T) {
	ci := ciChanges{
		workflowPath:                 patchFor(workflowPath, "", "on: push\n"),
		".github/workflows/x-->.yml": patchFor(".github/workflows/x-->.yml", "a\n", "b\n"),
		".gitea/mode-only":           "diff --git a/.gitea/mode-only b/.gitea/mode-only\nold mode 100644\nnew mode 100755\n",
	}
	got := cihandoff.Entries(ciSection(ci, ciNotInDiff, "here"))
	if len(got) != 2 {
		t.Fatalf("entries = %+v, want the two paths with blobs", got)
	}
	for _, e := range got {
		if len(e.From) != 40 || len(e.To) != 40 {
			t.Errorf("entry %+v: want full blob names", e)
		}
	}
	if got[0].Path != ".github/workflows/release.yaml" && got[1].Path != ".github/workflows/release.yaml" {
		t.Errorf("entries = %+v", got)
	}
}
