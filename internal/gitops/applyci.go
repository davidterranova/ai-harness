package gitops

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// ErrPatch is returned by ApplyCI when the patch does not apply, or leaves a path other than the
// blob it was made for. Nothing is committed then, and the working tree is back as it was.
var ErrPatch = errors.New("the patch does not apply as handed over")

// ZeroBlob is git's name for "no file", in an index line and in PathBlob.
const ZeroBlob = "0000000000000000000000000000000000000000"

// PathBlob is a path and the blob it must hold; ZeroBlob means the file must be absent.
type PathBlob struct {
	Path, Blob string
}

// ApplyCI applies a handed-over CI patch to the clean working tree and commits it, and nothing else,
// as the engine's account; it returns the short hash. It is the one way the engine writes a change
// under a protected prefix, and only `/ai apply-ci` calls it, after a person asked for exactly that
// patch (D13): agent runs never do. After the apply, each path of want must hold its blob, or the
// change is undone and the error is ErrPatch. The commit stays local: Push sends it, never forced.
//
// include, when not empty, limits the apply to the sections of those paths (a handoff a later one
// partly replaced): any other staged path is refused with ErrPatch, so a glob character in a path
// cannot widen the apply.
func (r Repo) ApplyCI(ctx context.Context, patch, message string, want []PathBlob, include []string) (string, error) {
	if out, err := r.git(ctx, "status", "--porcelain"); err != nil {
		return "", err
	} else if strings.TrimSpace(out) != "" {
		return "", errors.New("apply the CI patch: the working tree is not clean")
	}
	args := []string{"apply", "--index", "--whitespace=nowarn"}
	for _, p := range include {
		args = append(args, "--include="+p)
	}
	if _, err := r.gitIn(ctx, patch, append(args, "-")...); err != nil {
		return "", fmt.Errorf("%w: %v", ErrPatch, err)
	}
	// Whatever the patch said, it may change protected paths only: that is all a handoff holds.
	staged, err := r.git(ctx, "diff", "--cached", "--name-only", "-z", "--no-renames")
	if err != nil {
		return "", r.undo(ctx, err)
	}
	var changed []string
	for _, p := range strings.Split(staged, "\x00") {
		if p != "" {
			changed = append(changed, p)
		}
	}
	if outside := len(changed) - len(Protected(changed)); outside > 0 {
		return "", r.undo(ctx, fmt.Errorf("%w: it changes %d path(s) outside %s", ErrPatch, outside, strings.Join(ProtectedPrefixes, " and ")))
	}
	if len(include) > 0 {
		for _, p := range changed {
			if !slices.Contains(include, p) {
				return "", r.undo(ctx, fmt.Errorf("%w: it changes %s, which is not among the files to apply", ErrPatch, p))
			}
		}
	}
	for _, w := range want {
		got, err := r.indexBlob(ctx, w.Path)
		if err != nil {
			return "", r.undo(ctx, err)
		}
		if got != w.Blob {
			return "", r.undo(ctx, fmt.Errorf("%w: %s is at %s, not %s", ErrPatch, w.Path, got, w.Blob))
		}
	}
	if _, err := r.git(ctx, "-c", "user.name="+r.AuthorName, "-c", "user.email="+r.AuthorEmail, "commit", "--quiet", "-m", message); err != nil {
		return "", r.undo(ctx, err)
	}
	out, err := r.git(ctx, "rev-parse", "--short=12", "HEAD")
	return strings.TrimSpace(out), err
}

// indexBlob is the blob a path has in the index, ZeroBlob when it has none.
func (r Repo) indexBlob(ctx context.Context, path string) (string, error) {
	out, err := r.git(ctx, "ls-files", "--stage", "--", path)
	if err != nil {
		return "", err
	}
	fields := strings.Fields(out) // mode blob stage path
	if len(fields) < 2 {
		return ZeroBlob, nil
	}
	return fields[1], nil
}

// undo drops the applied patch and returns cause.
func (r Repo) undo(ctx context.Context, cause error) error {
	if err := r.Discard(ctx); err != nil {
		return fmt.Errorf("%w (and the working tree could not be cleaned: %v)", cause, err)
	}
	return cause
}
