package agent

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// PicturesDir is the directory, at the root of the checkout, where the designer renders the pictures of
// its mock-ups and opens them with Read (#665). It lies in the checkout because the call's own temporary
// directory is under the ai-harness-* names engineDenied refuses, and here no rule has to change: a test
// holds that no deny rule of the shipped designer matches it.
const PicturesDir = ".harness-pictures"

// MakePicturesDir makes sure that PicturesDir is a real directory of checkout, mode 0700. It keeps a real
// directory with its content, and replaces anything else, a link included, without following it.
func MakePicturesDir(checkout string) error {
	path := filepath.Join(checkout, PicturesDir)
	info, err := os.Lstat(path)
	switch {
	case err == nil && info.IsDir():
		if err := os.Chmod(path, 0o700); err != nil {
			return fmt.Errorf("make the pictures directory: %w", err)
		}
		return nil
	case err == nil:
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("replace what is in the place of the pictures directory: %w", err)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("make the pictures directory: %w", err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		return fmt.Errorf("make the pictures directory: %w", err)
	}
	return nil
}

// RemovePicturesDir removes PicturesDir of checkout and what it holds. A link there is removed, never
// its target; a missing path is no error.
func RemovePicturesDir(checkout string) error {
	if err := os.RemoveAll(filepath.Join(checkout, PicturesDir)); err != nil {
		return fmt.Errorf("remove the pictures directory: %w", err)
	}
	return nil
}
