package release

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	harnessdigest "git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/digest"
)

// cutCounted reads the notes gathered and the entries carried from the cut's log line.
var cutCounted = regexp.MustCompile(`cutting v0\.13\.0 from v0\.12\.0: gathered (?:the release notes ((?:\S+ ?)+)|no release note); carried (\d+) entries`)

// cutRefused reads the file a refusing cut names.
var cutRefused = regexp.MustCompile(`docs/releases\.d/ holds "([^"]+)"|the release note (\S+) (?:holds no entry|is not one entry|has no readable action level)|no "(## Unreleased)" heading|the (?:entry|text) "([^"]+)" under`)

// TestTheDigestCountsAsTheCutGathers runs cut.sh and the digest's count (digest.CountPending) on the
// same trees, so that the two cannot drift (TD-6): the notes the cut gathers, in its order, and the
// entries it carries are what the digest counts, and what the cut refuses the digest names.
func TestTheDigestCountsAsTheCutGathers(t *testing.T) {
	needTools(t)
	const tail = "\n## v0.12.0\n\n- old.\n"
	cases := []struct {
		name     string
		releases string
		notes    map[string]string
		symlink  string // a note name made a symlink to the first note
		empty    bool   // nothing waits: the cut refuses to cut, the digest names nothing
	}{
		{name: "notes and carried entries", releases: "# Release notes\n\n## Unreleased\n\n" + cutPointer + "\n\n- **Old.**\n  more. **Action:** none.\n* **Older.** **Action:** optional. Look.\n" + tail,
			notes: map[string]string{"530.md": "- **A.** **Action:** none.\n", "530-b.md": "- **B.** **Action:** none.\n", "9.md": "\n- **Nine.** **Action:** none.\n\n", "1000-a2.md": "- **K.** **Action:** none.\n"}},
		{name: "carried only", releases: cutReleasesMD},
		{name: "notes only", releases: cutPointerMD, notes: map[string]string{"552.md": "- **A.** **Action:** none.\n", "553.md": "- **B.** **Action:** none.\n"}},
		{name: "a note with no level", releases: cutPointerMD, notes: map[string]string{"530.md": "- a.\n"}},
		{name: "a note with no list item", releases: cutPointerMD, notes: map[string]string{"530.md": "Text. **Action:** none.\n"}},
		{name: "a note with text above its entry", releases: cutPointerMD, notes: map[string]string{"530.md": "Text.\n\n- a. **Action:** none.\n"}},
		{name: "a note of two entries", releases: cutPointerMD, notes: map[string]string{"530.md": "- a. **Action:** none.\n- b. **Action:** none.\n"}},
		{name: "a carried entry with no level", releases: "# Release notes\n\n## Unreleased\n\n" + cutPointer + "\n\n- **Old.** **Action:** none.\n- **Older.**\n  more.\n" + tail},
		{name: "carried text in no entry", releases: "# Release notes\n\n## Unreleased\n\n" + cutPointer + "\nSome text.\n\n- **Old.** **Action:** none.\n" + tail},
		{name: "only the pointer", releases: cutPointerMD, empty: true},
		{name: "a bad name", releases: cutPointerMD, notes: map[string]string{"530.md": "- a.\n", "README.md": "about\n"}},
		{name: "an upper-case suffix", releases: cutPointerMD, notes: map[string]string{"530-B.md": "- a.\n"}},
		{name: "a subdirectory", releases: cutPointerMD, notes: map[string]string{"530.md": "- a.\n", "old/1.md": "- b.\n"}},
		{name: "a symlink", releases: cutPointerMD, notes: map[string]string{"530.md": "- a. **Action:** none.\n"}, symlink: "531.md"},
		{name: "an empty note", releases: cutPointerMD, notes: map[string]string{"530.md": "- a.\n", "540.md": " \n\t\n"}},
		{name: "no Unreleased heading", releases: "# Release notes\n" + tail, notes: map[string]string{"530.md": "- a.\n"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := newRepo(t, "v0.12.0", c.releases)
			if c.symlink != "" { // committed with the notes
				if err := os.MkdirAll(filepath.Join(dir, "docs", "releases.d"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("530.md", filepath.Join(dir, "docs", "releases.d", c.symlink)); err != nil {
					t.Fatal(err)
				}
			}
			addNotes(t, dir, c.notes)
			fake := fakeCurl(t)
			answer(t, fake, "GET_pulls_state_open_limit_50_page_1", 200, `[]`)
			answer(t, fake, "POST_contents", 201, `{}`)
			answer(t, fake, "POST_pulls", 201, `{"html_url":"http://forge/o/r/pulls/10"}`)
			// The cut logs its count before it calls the platform, so the count is read from its log
			// whether or not the rest of the run (jq, the fake platform) goes through.
			out, _ := runEnv(t, dir, fake, []string{"REF_NAME=main", "DEFAULT_BRANCH=main"}, "cut.sh", "v0.13.0")

			got, err := harnessdigest.CountPending(os.DirFS(dir))
			if err != nil {
				t.Fatalf("CountPending: %v", err)
			}
			if m := cutCounted.FindStringSubmatch(out); m != nil {
				carried, _ := strconv.Atoi(m[2])
				if gathered := strings.Join(got.Notes, " "); c.empty || gathered != m[1] || got.Carried != carried || len(got.Refused) != 0 {
					t.Errorf("digest counts %+v; the cut gathered %q and carried %d", got, m[1], carried)
				}
				return
			}
			if c.empty {
				if !strings.Contains(out, "no release note in docs/releases.d/ and no entry") || got.Waiting() != 0 || len(got.Refused) != 0 {
					t.Errorf("digest counts %+v, want nothing waiting; the cut said:\n%s", got, out)
				}
				return
			}
			m := cutRefused.FindStringSubmatch(out)
			if m == nil {
				t.Fatalf("the cut neither counted nor named what it refuses:\n%s", out)
			}
			named := m[1] + m[2] + m[3] + m[4]
			if refused := strings.Join(got.Refused, "\n"); !strings.Contains(refused, named) {
				t.Errorf("the cut refuses %q, the digest names only %q", named, refused)
			}
		})
	}
}
