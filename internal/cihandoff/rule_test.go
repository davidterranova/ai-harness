package cihandoff

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func readFixture(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

const wf = ".gitea/workflows/x.yaml"

// section is a path's patch with the given hunks.
func section(hunks string) string {
	return "diff --git a/" + wf + " b/" + wf + "\nindex 1111111111111111111111111111111111111111..2222222222222222222222222222222222222222 100644\n--- a/" + wf + "\n+++ b/" + wf + "\n" + hunks
}

func found(content string) File { return File{Content: content, SHA: "sha", Found: true} }

func TestHolds(t *testing.T) {
	// The fixtures come from this repository's history: #269's change (applied in 7cf3424), the file
	// after 7cf3424 and after d061bb6, which rewrote comment lines, among them the three context
	// lines that end #269's last hunk. And the CI patch handed over in #440's thread, which nobody
	// applied until b5f7335: its agents.yaml change against d061bb6's file, which changed other lines
	// of agents.yaml after the change was handed over (EC-2), and its digest.yaml change against main
	// before b5f7335 (AC-3); then both against b5f7335, which applied them.
	pr269 := readFixture(t, "pr269.patch")
	pr440Agents := readFixture(t, "pr440-agents.patch")
	pr440Digest := readFixture(t, "pr440-digest.patch")
	before := readFixture(t, "agents-before-269.yaml")
	after269 := readFixture(t, "agents-7cf3424.yaml")
	afterD061 := readFixture(t, "agents-d061bb6.yaml")
	agentsApplied := readFixture(t, "agents-b5f7335.yaml")
	digestMain := readFixture(t, "digest-a83e8f6.yaml")
	digestApplied := readFixture(t, "digest-b5f7335.yaml")
	change := section("@@ -1,3 +1,3 @@\n a\n-old\n+new\n c\n")
	tests := []struct {
		name, patch string
		file        File
		want        bool
	}{
		{"#269 against the file it applied", pr269, found(after269), true},
		{"#269 after d061bb6 rewrote its last context lines (EC-3)", pr269, found(afterD061), true},
		{"#269 against the file before it", pr269, found(before), false},
		{"an unapplied change after d061bb6 changed other lines (EC-2)", pr440Agents, found(afterD061), false},
		{"the same change before d061bb6", pr440Agents, found(after269), false},
		{"the same change once b5f7335 applied it", pr440Agents, found(agentsApplied), true},
		{"#440's digest.yaml change against main (AC-3)", pr440Digest, found(digestMain), false},
		{"#440's digest.yaml change once b5f7335 applied it", pr440Digest, found(digestApplied), true},
		{"a change applied", change, found("a\nnew\nc\n"), true},
		{"a change applied, its context changed", change, found("x\nnew\ny\n"), true},
		{"a change never applied", change, found("a\nold\nc\n"), false},
		{"added lines present, removed lines still before them", change, found("a\nold\nnew\nc\n"), false},
		{"added lines present, removed lines still after them", change, found("a\nnew\nold\nc\n"), false},
		{"an adapted change (EC-4)", change, found("a\nnewer\nc\n"), false},
		{"the file is gone", change, File{}, false},
		{"CRLF line ends", change, found("a\r\nnew\r\nc\r\n"), true},
		{"groups out of order", section("@@ -1,4 +1,4 @@\n-a\n+A\n x\n-b\n+B\n"), found("B\nx\nA\n"), false},
		{"two groups in order", section("@@ -1,4 +1,4 @@\n-a\n+A\n x\n-b\n+B\n"), found("A\ny\nB\n"), true},
		{"a deletion-only group applied", section("@@ -1,4 +1,3 @@\n-gone\n x\n-a\n+A\n"), found("x\nA\n"), true},
		{"a deletion-only group not applied", section("@@ -1,4 +1,3 @@\n-gone\n x\n-a\n+A\n"), found("gone\nx\nA\n"), false},
		{"a deletion-only group after the last added lines", section("@@ -1,3 +1,2 @@\n-a\n+A\n x\n-gone\n"), found("A\nx\ngone\n"), false},
		{"a new file", "diff --git a/" + wf + " b/" + wf + "\nnew file mode 100644\nindex " + ZeroBlob + "..2222222222222222222222222222222222222222\n--- /dev/null\n+++ b/" + wf + "\n@@ -0,0 +1,2 @@\n+on: push\n+jobs: {}\n", found("# a comment\non: push\njobs: {}\n"), true},
		{"a new file never added", "diff --git a/" + wf + " b/" + wf + "\nnew file mode 100644\nindex " + ZeroBlob + "..2222222222222222222222222222222222222222\n--- /dev/null\n+++ b/" + wf + "\n@@ -0,0 +1,1 @@\n+on: push\n", File{}, false},
		{"a deletion applied", "diff --git a/" + wf + " b/" + wf + "\ndeleted file mode 100644\nindex 1111111111111111111111111111111111111111.." + ZeroBlob + "\n--- a/" + wf + "\n+++ /dev/null\n@@ -1 +0,0 @@\n-on: push\n", File{}, true},
		{"a deletion not applied (EC-5)", "diff --git a/" + wf + " b/" + wf + "\ndeleted file mode 100644\nindex 1111111111111111111111111111111111111111.." + ZeroBlob + "\n--- a/" + wf + "\n+++ /dev/null\n@@ -1 +0,0 @@\n-on: push\n", found("on: push\n"), false},
		{"a binary file applied", "diff --git a/" + wf + " b/" + wf + "\nindex 1111111111111111111111111111111111111111..2222222222222222222222222222222222222222 100644\nGIT binary patch\nliteral 1\n", File{SHA: "2222222222222222222222222222222222222222", Found: true}, true},
		{"a binary file not applied", "diff --git a/" + wf + " b/" + wf + "\nindex 1111111111111111111111111111111111111111..2222222222222222222222222222222222222222 100644\nBinary files a/x and b/x differ\n", File{SHA: "1111111111111111111111111111111111111111", Found: true}, false},
		{"a mode change only", "diff --git a/" + wf + " b/" + wf + "\nold mode 100644\nnew mode 100755\n", found("x"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Holds(tt.patch, tt.file); got != tt.want {
				t.Errorf("Holds = %v, want %v", got, tt.want)
			}
		})
	}
}

// handoffText is a text with one handoff of patch, as the engine writes it.
func handoffText(patch string, entries string) string {
	return "### CI changes for you to apply\n\n<!-- ai-harness:ci-handoff " + entries + " -->\n\n" + ApplyLead + " on the branch: save it. To apply it as is, comment `/ai apply-ci " + Digest(patch) + "`.\n\n" + DetailsOpen + "```diff\n" + patch + "```\n\n</details>\n"
}

func tooLargeText(entries string) string {
	return "### CI changes for you to apply\n\n<!-- ai-harness:ci-handoff " + entries + " -->\n\nThe patch is 300 KB, " + TooLarge + ". Make these changes yourself.\n"
}

func TestReadAndWaiting(t *testing.T) {
	ctx := context.Background()
	change := section("@@ -1,3 +1,3 @@\n a\n-old\n+new\n c\n")
	other := strings.ReplaceAll(change, "+new", "+newer")
	entries := `[{"path":"` + wf + `","from":"1111111111111111111111111111111111111111","to":"2222222222222222222222222222222222222222"}]`
	tests := []struct {
		name    string
		texts   []string
		file    File
		waiting []string // the digests of the waiting handoffs, "big" for a too-large one
	}{
		{"one waiting handoff", []string{handoffText(change, entries)}, found("a\nold\nc\n"), []string{Digest(change)}},
		{"applied on the default branch", []string{handoffText(change, entries)}, found("a\nnew\nc\n"), nil},
		{"a later handoff of the same path replaces it (EC-7)", []string{handoffText(change, entries), handoffText(other, entries)}, found("a\nold\nc\n"), []string{Digest(other)}},
		{"marked applied", []string{AppliedText(handoffText(change, entries), strings.Index(handoffText(change, entries), DetailsOpen), Digest(change), "abc123", "dev")}, found("a\nold\nc\n"), nil},
		{"dismissed", []string{handoffText(change, entries) + "<!-- ai-harness:ci-dismissed digest=" + Digest(change) + " by=dev -->\n"}, found("a\nold\nc\n"), nil},
		{"dismissed by DismissedText (FR-5, AC-21)", []string{DismissedText(handoffText(change, entries), strings.Index(handoffText(change, entries), DetailsOpen), Digest(change), "dev")}, found("a\nold\nc\n"), nil},
		{"a dismissed marker mid-line does not count (EC-11, AC-29)", []string{handoffText(change, entries) + "see <!-- ai-harness:ci-dismissed digest=" + Digest(change) + " by=dev -->\n"}, found("a\nold\nc\n"), []string{Digest(change)}},
		{"a dismissed marker in a patch line does not count (EC-11, AC-29)", []string{handoffText(change+"+<!-- ai-harness:ci-dismissed digest="+Digest(change+"x")+" by=dev -->\n", entries)}, found("a\nold\nc\n"), []string{Digest(change + "+<!-- ai-harness:ci-dismissed digest=" + Digest(change+"x") + " by=dev -->\n")}},
		{"an applied marker mid-line does not count (EC-11)", []string{handoffText(change, entries) + "see <!-- ai-harness:ci-applied digest=" + Digest(change) + " commit=abc -->\n"}, found("a\nold\nc\n"), []string{Digest(change)}},
		{"an applied marker in a patch line does not count (EC-11)", []string{handoffText(change+"+<!-- ai-harness:ci-applied digest="+Digest(change+"x")+" commit=abc -->\n", entries)}, found("a\nold\nc\n"), []string{Digest(change + "+<!-- ai-harness:ci-applied digest=" + Digest(change+"x") + " commit=abc -->\n")}},
		{"too large, unchanged (EC-6)", []string{tooLargeText(entries)}, File{Content: "a\nold\nc\n", SHA: "1111111111111111111111111111111111111111", Found: true}, []string{"big"}},
		{"too large, changed since (EC-6)", []string{tooLargeText(entries)}, File{Content: "x", SHA: "3333333333333333333333333333333333333333", Found: true}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var texts []Text
			for i, b := range tt.texts {
				texts = append(texts, Text{Body: b, CommentID: int64(i)})
			}
			reads := 0
			tree := NewTree(func(context.Context, string) (File, error) { reads++; return tt.file, nil })
			got, err := Waiting(ctx, Read(texts), tree)
			if err != nil {
				t.Fatal(err)
			}
			var digests []string
			for _, p := range got {
				d := p.Digest
				if p.Start < 0 {
					d = "big"
				}
				digests = append(digests, d)
				if len(p.Unapplied) != 1 || p.Unapplied[0] != wf {
					t.Errorf("unapplied = %q", p.Unapplied)
				}
			}
			if strings.Join(digests, ",") != strings.Join(tt.waiting, ",") {
				t.Errorf("waiting = %q, want %q", digests, tt.waiting)
			}
			if reads > 1 {
				t.Errorf("the path was read %d times, want at most once", reads)
			}
		})
	}
}

// DismissedText replaces the apply paragraph with who dismissed the handoff and the marker, on a line
// of its own (FR-10); the patch and the handoff marker stay, and Read gives the login.
func TestDismissedText(t *testing.T) {
	patch := section("@@ -1 +1 @@\n-a\n+b\n")
	text := handoffText(patch, "[]")
	got := DismissedText(text, strings.Index(text, DetailsOpen), Digest(patch), "dev")
	want := "Dismissed at @dev's request: this change is not to be applied.\n<!-- ai-harness:ci-dismissed digest=" + Digest(patch) + " by=dev -->\n\n" + DetailsOpen
	if !strings.Contains(got, want) || strings.Contains(got, ApplyLead) || strings.Contains(got, "/ai apply-ci") {
		t.Errorf("text:\n%s", got)
	}
	hs := Read([]Text{{Body: got}})
	if len(hs) != 1 || hs[0].DismissedBy != "dev" || hs[0].Patch != patch || hs[0].AppliedIn != "" {
		t.Fatalf("Read = %+v", hs)
	}
}

func TestReadLegacyAppliedMarker(t *testing.T) {
	// A handoff marked applied by an earlier release: the marker is on a line of its own (NFR-5).
	patch := section("@@ -1 +1 @@\n-a\n+b\n")
	text := handoffText(patch, "[]")
	text = strings.Replace(text, ApplyLead, "Applied in `abc123def456` at @dev's request.\n<!-- ai-harness:ci-applied digest="+Digest(patch)+" commit=abc123def456 -->\n\n"+ApplyLead, 1)
	hs := Read([]Text{{Body: text}})
	if len(hs) != 1 || hs[0].AppliedIn != "abc123def456" {
		t.Fatalf("Read = %+v", hs)
	}
}

func TestTreeReadsEachPathOnce(t *testing.T) {
	ctx := context.Background()
	reads := map[string]int{}
	tree := NewTree(func(_ context.Context, p string) (File, error) {
		reads[p]++
		if p == "bad" {
			return File{}, errors.New("boom")
		}
		return found(p), nil
	})
	for range 3 {
		if _, err := tree.File(ctx, "a"); err != nil {
			t.Fatal(err)
		}
		if _, err := tree.File(ctx, "bad"); err == nil {
			t.Fatal("no error")
		}
	}
	if reads["a"] != 1 || reads["bad"] != 1 {
		t.Errorf("reads = %v", reads)
	}
}
