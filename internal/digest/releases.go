package digest

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/relnotes"
)

// The release files of a checkout, as release/cut.sh names them.
const (
	ReleasesFile = "docs/releases.md"
	NotesDir     = "docs/releases.d"
	// pointer is the one line under "## Unreleased" that is no entry.
	pointer = "Pending release notes are in `docs/releases.d/`, one file per change: the release gathers them into its section below."
)

// ReleaseSource reads the tags of the repository the digest covers (forge.Files).
type ReleaseSource interface {
	Tags(ctx context.Context) ([]string, error)
	TagCommitDate(ctx context.Context, name string) (time.Time, error)
}

// noteName is the name of a release note, and semverTag that of a release tag (release/lib.sh).
var (
	noteName  = regexp.MustCompile(`^[1-9][0-9]*(-[a-z0-9-]+)?\.md$`)
	semverTag = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
)

// Pending is what waits for the next release in a checkout, counted as release/cut.sh counts it: the
// release notes it would gather and the entries it would carry from under "## Unreleased".
type Pending struct {
	// Notes are the paths of the release notes, in the cut's order: by descending issue number, then
	// by name (<issue>.md first).
	Notes []string
	// Carried counts the entries (relnotes.Entries) under the first "## Unreleased" heading, up to the
	// next "## " heading. The pointer line is none.
	Carried int
	// Refused says, one sentence each, what the cut would refuse; none of it is counted.
	Refused []string
}

// Waiting is the number of entries that wait for a release.
func (p Pending) Waiting() int { return len(p.Notes) + p.Carried }

// CountPending reads docs/releases.md and docs/releases.d/ of a checkout by the rules of
// release/cut.sh. It fails, with fs.ErrNotExist, when the checkout has no docs/releases.md.
func CountPending(checkout fs.FS) (Pending, error) {
	raw, err := fs.ReadFile(checkout, ReleasesFile)
	if err != nil {
		return Pending{}, fmt.Errorf("read %s: %w", ReleasesFile, err)
	}
	p, err := pendingNotes(checkout)
	if err != nil {
		return Pending{}, err
	}
	carried, ok := unreleased(string(raw))
	if !ok {
		p.Refused = append(p.Refused, fmt.Sprintf("`%s` has no `## Unreleased` heading", ReleasesFile))
	}
	before, entries := relnotes.Entries(carried)
	if before != "" {
		p.Refused = append(p.Refused, fmt.Sprintf("the text %q under the `## Unreleased` heading of `%s` is in no entry", firstLine(before), ReleasesFile))
	}
	for _, e := range entries {
		if e.Level == relnotes.Unreadable {
			p.Refused = append(p.Refused, fmt.Sprintf("the entry %q under the `## Unreleased` heading of `%s` has no readable action level", firstLine(e.Text), ReleasesFile))
			continue
		}
		p.Carried++
	}
	return p, nil
}

// pendingNotes reads the notes of docs/releases.d/; a missing folder holds none.
func pendingNotes(checkout fs.FS) (Pending, error) {
	var p Pending
	entries, err := fs.ReadDir(checkout, NotesDir)
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, fmt.Errorf("list %s/: %w", NotesDir, err)
	}
	var notes []string
	for _, e := range entries {
		name, file := e.Name(), path.Join(NotesDir, e.Name())
		if !e.Type().IsRegular() || !noteName.MatchString(name) {
			p.Refused = append(p.Refused, fmt.Sprintf("`%s` is not a release note (`<issue>.md` or `<issue>-<suffix>.md`)", file))
			continue
		}
		raw, err := fs.ReadFile(checkout, file)
		if err != nil {
			return p, fmt.Errorf("read %s: %w", file, err)
		}
		if !hasText(string(raw)) {
			p.Refused = append(p.Refused, fmt.Sprintf("the release note `%s` holds no entry", file))
			continue
		}
		before, entries := relnotes.Entries(string(raw))
		if before != "" || len(entries) != 1 {
			p.Refused = append(p.Refused, fmt.Sprintf("the release note `%s` is not one entry", file))
			continue
		}
		if entries[0].Level == relnotes.Unreadable {
			p.Refused = append(p.Refused, fmt.Sprintf("the release note `%s` has no readable action level", file))
			continue
		}
		notes = append(notes, name)
	}
	sort.Slice(notes, func(i, j int) bool { return noteBefore(notes[i], notes[j]) })
	for _, n := range notes {
		p.Notes = append(p.Notes, path.Join(NotesDir, n))
	}
	return p, nil
}

// hasText reports whether a note holds a line with something other than blanks and tabs, as the
// cut's trim_blank (awk's NF) sees it.
func hasText(s string) bool {
	for _, line := range strings.Split(s, "\n") {
		if strings.Trim(line, " \t") != "" {
			return true
		}
	}
	return false
}

// noteBefore orders two note names as the cut does: by descending issue number, then by the suffix,
// "<issue>.md" first.
func noteBefore(a, b string) bool {
	ia, sa := splitNote(a)
	ib, sb := splitNote(b)
	if ia != ib {
		// Neither has a leading zero, so the longer number is the larger one.
		if len(ia) != len(ib) {
			return len(ia) > len(ib)
		}
		return ia > ib
	}
	return sa < sb
}

// splitNote splits a note name into its issue number and its suffix key, "." then the suffix.
func splitNote(name string) (issue, suffix string) {
	stem := strings.TrimSuffix(name, ".md")
	issue, rest, _ := strings.Cut(stem, "-")
	return issue, "." + rest
}

// unreleased is the text under the first "## Unreleased" heading, up to the next "## " heading and
// without the pointer line. It reports false when there is no such heading.
func unreleased(releases string) (string, bool) {
	lines := strings.Split(releases, "\n")
	start := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "## Unreleased") {
			start = i
			break
		}
	}
	if start < 0 {
		return "", false
	}
	var body []string
	for _, l := range lines[start+1:] {
		if strings.HasPrefix(l, "## ") {
			break
		}
		if l != pointer {
			body = append(body, l)
		}
	}
	return strings.Join(body, "\n"), true
}

// Releases is the digest's release section: what waits for a release in the checkout the digest
// runs in, and the last release of the repository.
type Releases struct {
	Pending
	// CountErr is why the checkout could not be read; Pending is then empty.
	CountErr error
	// Last is the highest vMAJOR.MINOR.PATCH tag, empty when there is none, and LastDate the committer
	// date of its commit, in UTC.
	Last     string
	LastDate time.Time
	// Err is why the last release could not be read.
	Err error
}

// ReadReleases reads the release section: the count from the checkout, the last release from src. It
// is nil when the checkout has no docs/releases.md (a repository other than ai-harness). A read that
// fails is logged and kept in the section, never returned, so that the digest is still posted.
func ReadReleases(ctx context.Context, checkout fs.FS, src ReleaseSource, log *slog.Logger) *Releases {
	p, err := CountPending(checkout)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	r := &Releases{Pending: p, CountErr: err}
	if err != nil {
		log.Warn("release entries not counted", "error", err)
	}
	r.Last, r.LastDate, r.Err = lastRelease(ctx, src)
	if r.Err != nil {
		log.Warn("last release not read", "error", r.Err)
	}
	return r
}

// lastRelease is the highest vMAJOR.MINOR.PATCH tag and its commit's date; "" when there is none.
func lastRelease(ctx context.Context, src ReleaseSource) (string, time.Time, error) {
	tags, err := src.Tags(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	last := HighestRelease(tags)
	if last == "" {
		return "", time.Time{}, nil
	}
	at, err := src.TagCommitDate(ctx, last)
	if err != nil {
		return last, time.Time{}, err
	}
	return last, at.UTC(), nil
}

// HighestRelease is the highest of the tags that are vMAJOR.MINOR.PATCH, by the order of
// release/lib.sh's semver_tags; "" when none is.
func HighestRelease(tags []string) string {
	var best string
	var bestParts [3]string
	for _, t := range tags {
		m := semverTag.FindStringSubmatch(t)
		if m == nil {
			continue
		}
		parts := [3]string{m[1], m[2], m[3]}
		if best == "" || numbersAbove(parts, bestParts) {
			best, bestParts = t, parts
		}
	}
	return best
}

// numbersAbove compares two versions part by part; the parts have no leading zeros.
func numbersAbove(a, b [3]string) bool {
	for i := range a {
		if len(a[i]) != len(b[i]) {
			return len(a[i]) > len(b[i])
		}
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// renderReleases writes the release section of each repository that has one; nothing when none has.
func renderReleases(b *strings.Builder, repos []Repo) {
	var with []Repo
	for _, r := range repos {
		if r.Releases != nil {
			with = append(with, r)
		}
	}
	if len(with) == 0 {
		return
	}
	b.WriteString("\n## Releases\n\n")
	for _, r := range with {
		prefix := ""
		if len(with) > 1 {
			prefix = r.Name + ": "
		}
		b.WriteString(prefix + r.Releases.summary() + "\n")
		for _, refused := range r.Releases.Refused {
			fmt.Fprintf(b, "- %s: the cut will refuse it.\n", refused)
		}
	}
}

// summary is the line that gives the waiting entries and the last release.
func (r *Releases) summary() string {
	if r.CountErr != nil {
		return "The entries that wait for a release could not be counted: " + oneLine(r.CountErr.Error()) + ". " + r.lastText()
	}
	n := r.Waiting()
	switch {
	case n == 0:
		return "Nothing waits for a release. " + r.lastText()
	case r.Err != nil:
		return fmt.Sprintf("%s for a release; the last release could not be read: %s.", entries(n), oneLine(r.Err.Error()))
	case r.Last == "":
		return fmt.Sprintf("%s for a release; there is no release yet.", entries(n))
	}
	return fmt.Sprintf("%s for a release since %s (%s).", entries(n), r.Last, r.LastDate.UTC().Format("2006-01-02"))
}

// lastText names the last release, for a line that does not count from it.
func (r *Releases) lastText() string {
	switch {
	case r.Err != nil:
		return "The last release could not be read: " + oneLine(r.Err.Error()) + "."
	case r.Last == "":
		return "There is no release yet."
	}
	return fmt.Sprintf("The last release is %s (%s).", r.Last, r.LastDate.UTC().Format("2006-01-02"))
}

func entries(n int) string {
	if n == 1 {
		return "1 entry waits"
	}
	return fmt.Sprintf("%d entries wait", n)
}
