// Package relnotes reads release notes: the sections of docs/releases.md, their entries, and the
// action level each entry gives. release/cut.sh applies the same rules before it publishes a note;
// a test in internal/release runs both on the same notes.
package relnotes

import "strings"

// Level is what a release note asks of an onboarded repository.
type Level string

const (
	// Unreadable is the level of an entry that gives none in the form LevelOf reads.
	Unreadable Level = ""
	// None: there is nothing to do.
	None Level = "none"
	// Optional: the repository keeps working if nobody acts.
	Optional Level = "optional"
	// Required: a person must act.
	Required Level = "required"
)

// marker comes before the level of an entry.
const marker = "**Action:**"

// blanks is the whitespace cut.sh collapses and trims around a level, and no other.
const blanks = " \t\r\n"

// Entry is one release note: a top-level list item.
type Entry struct {
	// Text is the item in Markdown, without the blank lines around it.
	Text  string
	Level Level
}

// Section is the part of docs/releases.md under one "## " heading.
type Section struct {
	// Name is the heading without its "## ", for example v0.20.0.
	Name    string
	Entries []Entry
}

// Sections splits docs/releases.md at its "## " headings, in the order of the file. Text outside
// the entries of a section is left out.
func Sections(md string) []Section {
	var out []Section
	var body []string
	flush := func() {
		if len(out) > 0 {
			_, out[len(out)-1].Entries = Entries(strings.Join(body, "\n"))
		}
		body = nil
	}
	for _, l := range strings.Split(md, "\n") {
		if name, ok := strings.CutPrefix(l, "## "); ok {
			flush()
			out = append(out, Section{Name: strings.TrimSpace(name)})
			continue
		}
		body = append(body, l)
	}
	flush()
	return out
}

// Entries splits the Markdown of a note, or of a section's body, into its entries: each starts at a
// line that starts with "- " or "* " and runs up to the next one. before is the text above the first
// entry, which belongs to none.
func Entries(md string) (before string, entries []Entry) {
	var items [][]string
	var lead []string
	for _, l := range strings.Split(md, "\n") {
		switch {
		case strings.HasPrefix(l, "- "), strings.HasPrefix(l, "* "):
			items = append(items, []string{l})
		case len(items) == 0:
			lead = append(lead, l)
		default:
			items[len(items)-1] = append(items[len(items)-1], l)
		}
	}
	for _, it := range items {
		text := strings.Trim(strings.Join(it, "\n"), blanks)
		entries = append(entries, Entry{Text: text, Level: LevelOf(text)})
	}
	return strings.Trim(strings.Join(lead, "\n"), blanks), entries
}

// LevelOf reads the level right after the last "**Action:**" of an entry, in any case: "none.",
// which ends the entry, or "optional." or "required.", followed by what to do. Anything else, such
// as "none required.", is Unreadable.
func LevelOf(entry string) Level {
	i := strings.LastIndex(entry, marker)
	if i < 0 {
		return Unreadable
	}
	words := strings.FieldsFunc(entry[i+len(marker):], func(r rune) bool { return strings.ContainsRune(blanks, r) })
	if len(words) == 0 {
		return Unreadable
	}
	switch more := len(words) > 1; strings.ToLower(words[0]) {
	case "none.":
		if !more {
			return None
		}
	case "optional.":
		if more {
			return Optional
		}
	case "required.":
		if more {
			return Required
		}
	}
	return Unreadable
}
