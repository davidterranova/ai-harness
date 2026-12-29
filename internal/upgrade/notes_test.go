package upgrade

import (
	"context"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func notesDir(md string) fs.FS { return fstest.MapFS{NotesFile: {Data: []byte(md)}} }

const releaseNotes = `# Release notes

## Unreleased

- **Waiting.** **Action:** optional. Not released.

## v0.18.0

- **Newer.** **Action:** optional. Beyond the target.

## v0.17.0

- **Choice (#17).** See [usage](usage.md#x), [the plan](../README.md), [above](#v0160) and [out](https://x.test/a). **Action:** optional. Set ` + "`x`" + `,
  as in #12.
- **Must.** **Action:** required. Act.
- **Quiet.** **Action:** none.

## v0.16.1

- **Old form.** **Action:** none required.
* **Second choice.** **Action:** optional. Set y.

## v0.16.0

- **Installed.** **Action:** optional. Already here.
`

// AC-11: the description lists the optional notes of the releases the upgrade brings, and only them:
// a note with no readable level counts as required (TD-5).
func TestUpgradeListsTheOptionalNotes(t *testing.T) {
	f := onboarded(t, "v0.16.0")
	opt := proposal("v0.17.0")
	opt.Harness = notesDir(releaseNotes)
	if _, err := Run(context.Background(), f, catalog(t), opt); err != nil {
		t.Fatal(err)
	}
	body := f.Pulls[0].Body
	want := "the repository keeps working if nobody acts on them.\n\n" +
		"### Optional in v0.17.0\n\n- **Choice ([#17](" + HarnessURL + "/issues/17)).** See [usage](" + HarnessURL + "/src/tag/v0.17.0/docs/usage.md#x), [the plan](" +
		HarnessURL + "/src/tag/v0.17.0/README.md), [above](" + HarnessURL + "/src/tag/v0.17.0/docs/releases.md#v0160) and [out](https://x.test/a). **Action:** optional. Set `x`,\n  as in [#12](" + HarnessURL + "/issues/12).\n\n" +
		"### Optional in v0.16.1\n\n* **Second choice.** **Action:** optional. Set y.\n\n## Hand edits"
	if !strings.Contains(body, want) {
		t.Errorf("body misses\n%s\nin\n%s", want, body)
	}
	for _, bad := range []string{"Waiting", "Newer", "Must", "Quiet", "Old form", "Installed", "could not be listed"} {
		if strings.Contains(body, bad) {
			t.Errorf("body holds %q:\n%s", bad, body)
		}
	}
	if !strings.Contains(body, "releases.md#v0170") {
		t.Errorf("body lost its link to the release notes:\n%s", body)
	}
}

func TestOptionalNotes(t *testing.T) {
	const optional = "- **A.** **Action:** optional. Look.\n"
	tests := []struct {
		name            string
		harness         fs.FS
		current, target string
		want            string // a part of the text; the empty text when empty
	}{
		{"none optional", notesDir("## v0.17.0\n\n- a. **Action:** none.\n"), "v0.16.0", "v0.17.0", ""},
		{"the same release brings none", nil, "v0.17.0", "v0.17.0", ""},
		{"installed from the runner image", notesDir("## v0.17.0\n\n" + optional), "v0.13.0-go", "v0.17.0", "### Optional in v0.17.0\n\n- **A.**"},
		// EC-14: the text says that the notes could not be listed, and why.
		{"no file", fstest.MapFS{}, "v0.16.0", "v0.17.0", "could not be listed (read the release notes of v0.17.0: open releases.md"},
		{"no harness directory", nil, "v0.16.0", "v0.17.0", "could not be listed (no harness directory"},
		{"no section for the target", notesDir("## v0.16.1\n\n" + optional), "v0.16.0", "v0.17.0", "could not be listed (the release notes have no section for v0.17.0)"},
		{"a section with no entry", notesDir("## v0.17.0\n\n" + optional + "\n## v0.16.1\n\nText.\n"), "v0.16.0", "v0.17.0", "could not be listed (the section of v0.16.1 has no entry)"},
		{"unknown installed release", notesDir("## v0.17.0\n\n" + optional), "", "v0.17.0", "could not be listed (the installed release is unknown)"},
		{"a build of main", notesDir("## v0.17.0\n\n" + optional), "main", "v0.17.0", "could not be listed (the installed release is unknown)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := optionalNotes(tt.harness, tt.current, tt.target)
			if (got == "") != (tt.want == "") || !strings.Contains(got, tt.want) {
				t.Errorf("optionalNotes = %q, want %q", got, tt.want)
			}
		})
	}
}

// The published release notes can be read over their whole range.
func TestThePublishedNotesCanBeRead(t *testing.T) {
	raw, err := os.ReadFile("../../docs/releases.md")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := notesBetween(notesDir(string(raw)), "v0.6.0", "v0.19.0"); err != nil || len(got) < 15 {
		t.Errorf("notesBetween = %d sections, %v", len(got), err)
	}
}
