package release

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	harnessdigest "git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/digest"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/relnotes"
)

// TestTheCutReadsTheActionLevel runs cut.sh and relnotes.LevelOf on the same notes, so that the two
// readings cannot drift: the cut refuses, by its name, a note whose level relnotes cannot read
// (AC-3), and takes for a request for action the levels optional and required.
func TestTheCutReadsTheActionLevel(t *testing.T) {
	needTools(t)
	cases := []struct {
		name, note string
		want       relnotes.Level
	}{
		{"none", "- a. **Action:** none.\n", relnotes.None},
		{"any case", "- a. **Action:** None.\n", relnotes.None},
		{"on the next line, with tabs", "- a. **Action:**\n\t none.\t\n", relnotes.None},
		{"CRLF", "- a. **Action:** none.\r\n", relnotes.None},
		{"no space after the marker", "- a. **Action:**none.\n", relnotes.None},
		{"optional", "- a. **Action:** optional. Set `x`.\n", relnotes.Optional},
		{"optional, over lines", "- a. **Action:** OPTIONAL.\n  Set `x`.\n", relnotes.Optional},
		{"required", "- a. **Action:** required. Set `x`.\n", relnotes.Required},
		{"required, a nested list", "- a.\n\n  **Action:** required.\n  - Set `x`.\n", relnotes.Required},
		{"the last marker counts", "- a. **Action:** none. **Action:** required. Set `x`.\n", relnotes.Required},
		{"no marker", "- a. none.\n", relnotes.Unreadable},
		{"nothing after the marker", "- a. **Action:**\n", relnotes.Unreadable},
		{"no change needed", "- a. **Action:** no change needed.\n", relnotes.Unreadable},
		{"none required", "- a. **Action:** none required.\n", relnotes.Unreadable},
		{"none with a condition", "- a. **Action:** none. Unless you set `x`.\n", relnotes.Unreadable},
		{"none without its full stop", "- a. **Action:** none\n", relnotes.Unreadable},
		{"optional without what to do", "- a. **Action:** optional.\n", relnotes.Unreadable},
		{"required without what to do", "- a. **Action:** required.\n", relnotes.Unreadable},
		{"optional without its full stop", "- a. **Action:** optional: set `x`.\n", relnotes.Unreadable},
		{"a word that starts like a level", "- a. **Action:** optional.x y.\n", relnotes.Unreadable},
		{"another case of the marker", "- a. **action:** none.\n", relnotes.Unreadable},
		{"a no-break space", "- a. **Action:**\u00a0none.\n", relnotes.Unreadable},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := relnotes.LevelOf(c.note); got != c.want {
				t.Errorf("LevelOf = %q, want %q", got, c.want)
			}
			dir := newRepo(t, "v0.12.0", cutPointerMD)
			addNotes(t, dir, map[string]string{"530.md": c.note})
			fake := fakeCurl(t)
			// The scheduled cut logs the version it picks from the levels before it needs jq to send the
			// commit; without jq it fails while it lists the pull requests, after it read the levels.
			answer(t, fake, "GET_pulls_state_open_limit_50_page_1", 200, `[]`)
			out, _ := runEnv(t, dir, fake, []string{"REF_NAME=main", "DEFAULT_BRANCH=main"}, "cut.sh")
			refused := strings.Contains(out, "the release note docs/releases.d/530.md has no readable action level")
			if refused != (c.want == relnotes.Unreadable) {
				t.Errorf("refused = %v, want the level %q:\n%s", refused, c.want, out)
			}
			if refused && calls(t, fake) != "" {
				t.Errorf("a refused cut called the platform:\n%s", calls(t, fake))
			}
			if picked := map[relnotes.Level]string{relnotes.None: "a patch release", relnotes.Optional: "a minor release", relnotes.Required: "a minor release"}[c.want]; hasTool("jq") && !strings.Contains(out, picked) {
				t.Errorf("want %s:\n%s", picked, out)
			}
		})
	}
}

// TestEveryPendingNoteHasALevel reads the release notes of this repository, so that CI refuses what
// the cut would (AC-28).
func TestEveryPendingNoteHasALevel(t *testing.T) {
	root := repoRoot(t)
	p, err := harnessdigest.CountPending(os.DirFS(root))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range p.Refused {
		t.Errorf("%s: the cut will refuse it (docs/releases.md says how to write a note)", r)
	}
	for _, n := range p.Notes {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(n)))
		if err != nil {
			t.Fatal(err)
		}
		if relnotes.LevelOf(string(raw)) == relnotes.Unreadable {
			t.Errorf("%s has no readable action level", n)
		}
	}
}
