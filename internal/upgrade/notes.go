package upgrade

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/relnotes"
)

// NotesFile is where a release archive keeps the release notes, in its harness directory: a copy of
// docs/releases.md at the tag (release/package.sh).
const NotesFile = "releases.md"

// notesBetween returns the sections of the releases an upgrade from current to target brings, newest
// first, from the harness directory of the target release. It fails when one of them cannot be read,
// so that no note is missed in silence.
func notesBetween(harness fs.FS, current, target string) ([]relnotes.Section, error) {
	current = strings.TrimSuffix(current, "-go")
	if _, ok := release(current); !ok {
		return nil, errors.New("the installed release is unknown")
	}
	if !onboard.Newer(target, current) {
		return nil, nil // the files are rendered again at the same release: it brings no notes
	}
	if harness == nil {
		return nil, errors.New("no harness directory to read them from")
	}
	raw, err := fs.ReadFile(harness, NotesFile)
	if err != nil {
		return nil, fmt.Errorf("read the release notes of %s: %w", target, err)
	}
	var out []relnotes.Section
	found := false
	for _, s := range relnotes.Sections(string(raw)) {
		if !onboard.Newer(s.Name, current) || onboard.Newer(s.Name, target) {
			continue
		}
		if len(s.Entries) == 0 {
			return nil, fmt.Errorf("the section of %s has no entry", s.Name)
		}
		found = found || s.Name == target
		out = append(out, s)
	}
	if !found {
		return nil, fmt.Errorf("the release notes have no section for %s", target)
	}
	return out, nil
}

// optionalNotes is the part of the description that lists the optional notes of the releases the
// upgrade brings, or says why it cannot; empty when there are none.
func optionalNotes(harness fs.FS, current, target string) string {
	sections, err := notesBetween(harness, current, target)
	if err != nil {
		return fmt.Sprintf("\n\nThe optional notes of these releases could not be listed (%v): look for them in the release notes.", err)
	}
	var b strings.Builder
	for _, s := range sections {
		var notes []string
		for _, e := range s.Entries {
			if e.Level == relnotes.Optional {
				notes = append(notes, absoluteLinks(e.Text, target))
			}
		}
		if len(notes) > 0 {
			fmt.Fprintf(&b, "\n\n### Optional in %s\n\n%s", s.Name, strings.Join(notes, "\n"))
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n\nThe optional ones are below: the repository keeps working if nobody acts on them." + b.String()
}

// blockingNotes gives one reason not to merge by itself for each note of the releases the upgrade
// brings that asks for a person, or one when the notes cannot be read. A note with no readable level
// counts as required.
func blockingNotes(harness fs.FS, current, target string) []string {
	sections, err := notesBetween(harness, current, target)
	if err != nil {
		return []string{fmt.Sprintf("The release notes of the releases it brings cannot be read, so one may ask for a person: %s.", oneLine(err.Error()))}
	}
	var out []string
	for _, s := range sections {
		for _, e := range s.Entries {
			switch e.Level {
			case relnotes.Required:
				out = append(out, fmt.Sprintf("Release %s asks for a person: %s. Do what its `required` note says, then merge by hand.", s.Name, noteTitle(e, target)))
			case relnotes.Unreadable:
				out = append(out, fmt.Sprintf("Release %s has a note with no readable action level, which counts as `required`: %s. Read it, then merge by hand.", s.Name, noteTitle(e, target)))
			}
		}
	}
	return out
}

// noteLead is the bold text a note starts with, which names it.
var noteLead = regexp.MustCompile(`(?s)^[-*] +\*\*(.+?)\*\*`)

// maxNoteTitle is the most characters noteTitle takes of a note that has no bold start.
const maxNoteTitle = 120

// noteTitle names a note in a sentence: its bold start, else the start of its text.
func noteTitle(e relnotes.Entry, target string) string {
	if m := noteLead.FindStringSubmatch(e.Text); m != nil {
		return fmt.Sprintf("“%s”", absoluteLinks(oneLine(m[1]), target))
	}
	title := []rune(oneLine(e.Text[1:]))
	if len(title) > maxNoteTitle {
		title = append(title[:maxNoteTitle], '…')
	}
	return fmt.Sprintf("“%s”", absoluteLinks(string(title), target))
}

var (
	docLink  = regexp.MustCompile(`\]\(([^)#:/ ][^):]*)\)`)
	issueRef = regexp.MustCompile(`(^|\s|[^\]]\()#([0-9]+)\b`)
)

// absoluteLinks points the links of a note, written as from docs/ of ai-harness, at that repository
// at the tag, as release/notes.sh does, and its issue numbers at the issues there: in the upgraded
// repository, a bare #N is another issue.
func absoluteLinks(note, tag string) string {
	base := HarnessURL + "/src/tag/" + tag
	note = strings.ReplaceAll(note, "](../", "]("+base+"/")
	note = strings.ReplaceAll(note, "](#", "]("+base+"/docs/releases.md#")
	note = docLink.ReplaceAllString(note, "]("+base+"/docs/${1})")
	return issueRef.ReplaceAllString(note, "${1}[#${2}]("+HarnessURL+"/issues/${2})")
}
