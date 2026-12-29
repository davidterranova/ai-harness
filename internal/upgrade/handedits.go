package upgrade

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
)

// ErrNoRecord is returned by HandEdits when the branch has no onboard.RecordFile, so a hand edit
// cannot be told from a rendered file. Merging one upgrade by hand creates the record.
var ErrNoRecord = errors.New("no record of the generated files")

// HandEdits lists, sorted, the generated files that a person edited on the branch: those that an
// upgrade would write (files, by path) and whose state on the branch is neither what the branch's
// record says nor already what the upgrade would write. The record says what was rendered last, so a
// project.yaml that is not rendered yet makes no file edited. A file that is gone although the record
// lists it is edited, and so is one that is there although the record does not list it. A record that
// cannot be parsed was itself edited, and is then the only file listed.
func HandEdits(ctx context.Context, f forge.Files, branch string, files map[string]string) ([]string, error) {
	raw, _, err := f.FileContent(ctx, branch, onboard.RecordFile)
	if errors.Is(err, forge.ErrNotFound) {
		return nil, fmt.Errorf("%w: %s is not on %s", ErrNoRecord, onboard.RecordFile, branch)
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", onboard.RecordFile, err)
	}
	digests, err := onboard.ParseRecord(raw)
	if err != nil {
		// Not a failure of the check: the finding is that the record is not the one the harness wrote.
		return []string{onboard.RecordFile}, nil
	}
	var edited []string
	for p, want := range files {
		if p == ProjectFile || p == onboard.RecordFile {
			continue
		}
		recorded, listed := digests[p]
		have, _, err := f.FileContent(ctx, branch, p)
		switch {
		case errors.Is(err, forge.ErrNotFound):
			if listed {
				edited = append(edited, p)
			}
		case err != nil:
			return nil, fmt.Errorf("read %s: %w", p, err)
		case have != want && (!listed || onboard.Digest(have) != recorded):
			edited = append(edited, p)
		}
	}
	sort.Strings(edited)
	return edited, nil
}
