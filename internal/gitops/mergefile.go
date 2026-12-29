package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// mergeFileConflicts is the highest exit code git merge-file gives for a number of conflicts; above it
// are its errors.
const mergeFileConflicts = 127

// FileConflicts reports whether the changes that ours and theirs each make to the ancestor's content
// conflict, by a three-way merge of the contents in a temporary directory, without a checkout.
func FileConflicts(ctx context.Context, ancestor, ours, theirs string) (conflict bool, err error) {
	dir, err := os.MkdirTemp("", "harness-merge-")
	if err != nil {
		return false, fmt.Errorf("make a directory for a trial merge: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	for name, content := range map[string]string{"ours": ours, "ancestor": ancestor, "theirs": theirs} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			return false, fmt.Errorf("write a file of a trial merge: %w", err)
		}
	}
	_, err = Repo{Dir: dir}.git(ctx, "merge-file", "--stdout", "--quiet", "ours", "ancestor", "theirs")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() <= mergeFileConflicts {
		return true, nil
	}
	return false, err
}
