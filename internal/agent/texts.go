package agent

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// TextDirPrefix names the directories of the full texts of a run's cut parts (#466). It must match
// none of the patterns of engineDenied, which refuse the engine's other files (ai-harness-*): a test
// holds that.
const TextDirPrefix = "harness-text-"

// TextDir is the directory that holds the full texts of the parts of a run's tasks that were cut or
// left out (#466, FR-4). It lies outside the checkout (InputDir), with mode 0700, and its files have
// mode 0600 (NFR-2). Its owner, the run, removes it when it ends, whatever the outcome (FR-7). A
// request names it in Request.Texts, which gives the agent's Read tool, and only Read, its files, and
// refuses Write and Edit there. It also holds the attachments of the tasks and the logs of the failed CI
// jobs (#658).
type TextDir struct{ path string }

// NewTextDir makes a new directory for full texts in the temporary directory tmp, or in /tmp when tmp
// lies inside the checkout (InputDir). Each call makes its own, so two runs never share one (EC-6).
func NewTextDir(tmp, checkout string) (TextDir, error) {
	dir, err := InputDir(tmp, checkout)
	if err != nil {
		return TextDir{}, err
	}
	path, err := os.MkdirTemp(dir, TextDirPrefix+"*") // mode 0700
	if err != nil {
		return TextDir{}, fmt.Errorf("make the directory of the full texts: %w", err)
	}
	return TextDir{path: path}, nil
}

// Path is the directory's absolute path.
func (d TextDir) Path() string { return d.path }

// Write writes text to the file name of the directory, mode 0600, and returns its absolute path. name
// is a plain file name; a write that fails leaves no file.
func (d TextDir) Write(name, text string) (string, error) {
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("write the full text: %q is not a plain file name", name)
	}
	path := filepath.Join(d.path, name)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("write the full text %s: %w", name, err)
	}
	_, werr := f.WriteString(text)
	if err := errors.Join(werr, f.Close()); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("write the full text %s: %w", name, err)
	}
	return path, nil
}

// Remove deletes the directory and its files.
func (d TextDir) Remove() error {
	if d.path == "" {
		return nil
	}
	if err := os.RemoveAll(d.path); err != nil {
		return fmt.Errorf("remove the full texts %s: %w", d.path, err)
	}
	return nil
}

// TextFile is a full text a call relies on (#548, TD-2): the part its task shows cut or left out, as
// the failure advice names it, and the absolute path of the file that holds its whole text.
type TextFile struct {
	Part, Path string
}

// CheckTextFile checks that the engine can read the full text at path (#548, FR-3): it exists, is a
// regular file, and its first byte can be read. An empty file passes.
func CheckTextFile(path string) error {
	// Stat first: opening a FIFO put at the path would block.
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Read(make([]byte, 1)); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

// SweepTextDirs removes the full-text directories of the temporary directory tmp (InputDir of
// checkout) last changed before cutoff: those a run left behind when its job was lost or killed before
// it could remove them. A run that is still going changed its own after cutoff, so it keeps it; a
// directory of another user is not ours to remove, and stays. It returns the directories it removed.
func SweepTextDirs(tmp, checkout string, cutoff time.Time) ([]string, error) {
	dir, err := InputDir(tmp, checkout)
	if err != nil {
		return nil, err
	}
	matches, err := filepath.Glob(filepath.Join(dir, TextDirPrefix+"*"))
	if err != nil {
		return nil, fmt.Errorf("list the full-text directories: %w", err)
	}
	var removed []string
	var errs []error
	for _, m := range matches {
		info, err := os.Lstat(m)
		if err != nil || !info.IsDir() || !info.ModTime().Before(cutoff) || !ownedByUs(info) {
			continue
		}
		if err := os.RemoveAll(m); err != nil {
			errs = append(errs, fmt.Errorf("remove the stale full texts %s: %w", m, err))
			continue
		}
		removed = append(removed, m)
	}
	return removed, errors.Join(errs...)
}

// ownedByUs reports whether the file info describes a file of the engine's own user.
func ownedByUs(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
