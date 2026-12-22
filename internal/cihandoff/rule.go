package cihandoff

import (
	"context"
	"regexp"
	"strings"
)

// The rule for "applied": the default branch holds the agent's change to a file, whatever else
// changed in it since. A hunk's context lines are never compared, so later changes around the
// change do not matter; a change a person adapted is not recognised and stays unapplied (the
// handoff stays listed, and a person dismisses it).

// File is a file of the default branch; Found is false when the branch has no such file.
type File struct {
	Content, SHA string
	Found        bool
}

// Tree is the default branch, read through a function the caller supplies, which maps a missing file
// to Found: false. It reads each path at most once in its life.
type Tree struct {
	read  func(ctx context.Context, path string) (File, error)
	files map[string]File
	errs  map[string]error
}

// NewTree reads the default branch through read.
func NewTree(read func(ctx context.Context, path string) (File, error)) *Tree {
	return &Tree{read: read, files: map[string]File{}, errs: map[string]error{}}
}

// File reads a path, once.
func (t *Tree) File(ctx context.Context, path string) (File, error) {
	if f, ok := t.files[path]; ok {
		return f, nil
	}
	if err, ok := t.errs[path]; ok {
		return File{}, err
	}
	f, err := t.read(ctx, path)
	if err != nil {
		t.errs[path] = err
		return File{}, err
	}
	t.files[path] = f
	return f, nil
}

// Unapplied lists the files of h.Latest that the default branch does not hold the change to, in
// order. A shown patch is matched line by line (Holds); a handoff too large to show has only its
// marker's blobs: a file counts as applied once it differs from what the agent started from, or is
// gone when the agent deleted it.
func (t *Tree) Unapplied(ctx context.Context, h Handoff) ([]string, error) {
	var sections map[string]string
	if h.Start >= 0 {
		sections = splitPatch(h.Patch)
	}
	var out []string
	for _, p := range h.Latest {
		f, err := t.File(ctx, p)
		if err != nil {
			return nil, err
		}
		applied := true
		if h.Start >= 0 {
			applied = Holds(sections[p], f)
		} else if e, ok := entryFor(h.Entries, p); ok {
			applied = (e.To == ZeroBlob && !f.Found) || (e.To != ZeroBlob && f.Found && f.SHA != e.From)
		}
		if !applied {
			out = append(out, p)
		}
	}
	return out, nil
}

func entryFor(es []Entry, path string) (Entry, bool) {
	for _, e := range es {
		if e.Path == path {
			return e, true
		}
	}
	return Entry{}, false
}

// Pending is a handoff that waits for a human, with the files the default branch lacks.
type Pending struct {
	Handoff
	Unapplied []string
}

// Waiting keeps the handoffs that wait for a human: no applied or dismissed marker, at least one file
// no later handoff names, and at least one of those not applied.
func Waiting(ctx context.Context, hs []Handoff, tree *Tree) ([]Pending, error) {
	var out []Pending
	for _, h := range hs {
		if h.AppliedIn != "" || h.DismissedBy != "" || len(h.Latest) == 0 {
			continue
		}
		missing, err := tree.Unapplied(ctx, h)
		if err != nil {
			return nil, err
		}
		if len(missing) > 0 {
			out = append(out, Pending{Handoff: h, Unapplied: missing})
		}
	}
	return out, nil
}

// splitPatch splits a patch into the section of each path, its header included.
func splitPatch(patch string) map[string]string {
	out := map[string]string{}
	idx := diffPath.FindAllStringSubmatchIndex(patch, -1)
	for i, m := range idx {
		end := len(patch)
		if i+1 < len(idx) {
			end = idx[i+1][0]
		}
		out[patch[m[2]:m[3]]] = patch[m[0]:end]
	}
	return out
}

var afterBlob = regexp.MustCompile(`(?m)^index [0-9a-f]+\.\.([0-9a-f]+)`)

// Holds tells whether a file holds the change one path's section of a patch makes:
//   - a deleted file: the file is gone;
//   - a binary file: its blob is the patch's "after" blob;
//   - a change of mode only: always (there is no content to look for);
//   - otherwise each change group (a run of removed lines R and added lines A in a hunk), in order:
//     A occurs at or after the end of the previous group's match, and R is not right before or right
//     after it; a group with no added line has R nowhere between the previous match and the next
//     group's. Context lines are never compared.
func Holds(section string, f File) bool {
	lines := strings.Split(section, "\n")
	var hunks bool
header: // only the header says what kind of change it is: a hunk's lines are content
	for _, l := range lines {
		switch {
		case strings.HasPrefix(l, "deleted file mode"), l == "+++ /dev/null":
			return !f.Found
		case strings.HasPrefix(l, "GIT binary patch"), strings.HasPrefix(l, "Binary files"):
			m := afterBlob.FindStringSubmatch(section)
			return m != nil && f.Found && f.SHA == m[1]
		case strings.HasPrefix(l, "@@"):
			hunks = true
			break header
		}
	}
	if !hunks {
		return true
	}
	if !f.Found {
		return false
	}
	return matchGroups(changeGroups(lines), splitLines(f.Content))
}

// group is a change group: the lines a hunk removes and adds together.
type group struct{ removed, added []string }

// changeGroups reads the change groups of a path's section, in order. A context line or a new hunk
// ends a group; a "\ No newline" line does not.
func changeGroups(lines []string) []group {
	var out []group
	var cur *group
	inHunk := false
	flush := func() {
		if cur != nil {
			out = append(out, *cur)
			cur = nil
		}
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "@@") {
			flush()
			inHunk = true
			continue
		}
		if !inHunk {
			continue
		}
		switch {
		case strings.HasPrefix(l, `\`):
		case strings.HasPrefix(l, "-"), strings.HasPrefix(l, "+"):
			if cur == nil {
				cur = &group{}
			}
			text := strings.TrimSuffix(l[1:], "\r")
			if l[0] == '-' {
				cur.removed = append(cur.removed, text)
			} else {
				cur.added = append(cur.added, text)
			}
		default:
			flush()
		}
	}
	flush()
	return out
}

// splitLines splits a file into lines, without their trailing carriage return.
func splitLines(content string) []string {
	lines := strings.Split(content, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}

func matchGroups(groups []group, file []string) bool {
	cursor := 0
	for i, g := range groups {
		if len(g.added) == 0 {
			end := len(file)
			if next, ok := nextAdded(groups[i+1:], file, cursor); ok {
				end = next
			}
			if find(file[:end], g.removed, cursor) >= 0 {
				return false
			}
			continue
		}
		at := find(file, g.added, cursor)
		if at < 0 {
			return false
		}
		if len(g.removed) > 0 && (equalAt(file, g.removed, at-len(g.removed)) || equalAt(file, g.removed, at+len(g.added))) {
			return false
		}
		cursor = at + len(g.added)
	}
	return true
}

// nextAdded is where the first of groups with added lines occurs at or after from.
func nextAdded(groups []group, file []string, from int) (int, bool) {
	for _, g := range groups {
		if len(g.added) > 0 {
			at := find(file, g.added, from)
			return at, at >= 0
		}
	}
	return 0, false
}

// find is the first index at or after from where want occurs as consecutive lines of file, -1 when it
// does not.
func find(file, want []string, from int) int {
	for i := max(from, 0); i+len(want) <= len(file); i++ {
		if equalAt(file, want, i) {
			return i
		}
	}
	return -1
}

func equalAt(file, want []string, at int) bool {
	if at < 0 || at+len(want) > len(file) {
		return false
	}
	for j, w := range want {
		if file[at+j] != w {
			return false
		}
	}
	return true
}
