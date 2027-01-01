package forge

import (
	"cmp"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
)

// UnreadBlocker is how a blocker that the harness account may not read is written: the platform says that
// there is one, and neither which nor whether it is open.
const UnreadBlocker = "a blocker that the bot's token cannot read"

// Blocker is an issue that blocks another one, as the platform's dependency list gives it.
type Blocker struct {
	// Repo is the repository of the blocker as "owner/name", and "" for one of the same repository as
	// the issue it blocks.
	Repo string
	// Number is the number of the blocker in its repository, and 0 when the harness account may not read it.
	Number int64
	// Open is the state in the list, which may trail the latest writes: GetIssue has the current one of a
	// blocker of this repository. A blocker that may not be read counts as open.
	Open bool
}

// NewBlocker is the blocker an entry of the dependency list of an issue of own gives. repo is the entry's
// repository, "" when the entry names none; number is 0 when the platform hides the issue.
func NewBlocker(own, repo string, number int64, open bool) Blocker {
	if number == 0 {
		return Blocker{Open: true}
	}
	if strings.EqualFold(repo, own) {
		repo = ""
	}
	return Blocker{Repo: repo, Number: number, Open: open}
}

// Unread tells whether the harness account may not read the blocker.
func (b Blocker) Unread() bool { return b.Number == 0 }

// Local tells whether the blocker is an issue of the same repository as the issue it blocks.
func (b Blocker) Local() bool { return b.Repo == "" && !b.Unread() }

// String is "#3", "owner/name#3" for an issue of another repository, or UnreadBlocker.
func (b Blocker) String() string {
	if b.Unread() {
		return UnreadBlocker
	}
	return fmt.Sprintf("%s#%d", b.Repo, b.Number)
}

// Blockers are the blockers of one issue.
type Blockers []Blocker

// Sort orders the blockers: those of this repository by number, then those of others by repository and
// number, then those that cannot be read.
func (bs Blockers) Sort() {
	slices.SortFunc(bs, func(a, b Blocker) int {
		switch {
		case a.Unread() && b.Unread():
			return 0
		case a.Unread():
			return 1
		case b.Unread():
			return -1
		}
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Number, b.Number))
	})
}

// Local returns the numbers of the blockers of this repository.
func (bs Blockers) Local() []int64 {
	var out []int64
	for _, b := range bs {
		if b.Local() {
			out = append(out, b.Number)
		}
	}
	return out
}

// HasLocal tells whether the issue of this repository with the number is one of the blockers.
func (bs Blockers) HasLocal(number int64) bool { return slices.Contains(bs.Local(), number) }

// Elsewhere tells whether a blocker is not known to be of this repository.
func (bs Blockers) Elsewhere() bool {
	return slices.ContainsFunc(bs, func(b Blocker) bool { return !b.Local() })
}

// LogValue logs the blockers as the other lists of issues are, "[3 owner/name#4]".
func (bs Blockers) LogValue() slog.Value {
	refs := make([]string, len(bs))
	for i, b := range bs {
		refs[i] = b.String()
		if b.Local() {
			refs[i] = strconv.FormatInt(b.Number, 10)
		}
	}
	return slog.AnyValue(refs)
}

// String writes the blockers as "#3, owner/name#4".
func (bs Blockers) String() string {
	refs := make([]string, len(bs))
	for i, b := range bs {
		refs[i] = b.String()
	}
	return strings.Join(refs, ", ")
}
