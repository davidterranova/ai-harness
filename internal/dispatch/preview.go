package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// The widths a mock-up is rendered at: a phone, shown in the comment, and a desktop, linked.
const (
	phoneWidth   = 390
	desktopWidth = 1280
)

// mockupWidths are the widths the engine publishes, which the designer checks too (pictureRules).
var mockupWidths = []int{phoneWidth, desktopWidth}

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// preview renders one mock-up with the repository's command (mocks.render), in the sandbox of the
// project's checks, publishes the pictures and returns the Markdown that shows them.
func (r *stateRun) preview(ctx context.Context, name, html string) (string, error) {
	s := r.s
	dir, err := os.MkdirTemp(s.Dir, ".harness-mocks-")
	if err != nil {
		return "", fmt.Errorf("preview directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	// Opened before the command runs: it cannot redirect what the engine reads, by replacing the
	// directory or by leaving a link that leaves it, and have the engine publish another file.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("preview directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	page := name + ".html"
	if err := root.WriteFile(page, []byte(html), 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", page, err)
	}
	urls := map[int]string{}
	for _, width := range mockupWidths {
		picture := pictureName(name, width)
		command := renderCommand(s.States.Project.MocksRender, filepath.Base(dir), name, width)
		if out, err := s.runCheck(ctx, command); err != nil {
			return "", fmt.Errorf("render at %d px: %w: %s", width, err, clip(out, 500))
		}
		data, err := readPicture(root, picture)
		if err != nil {
			return "", fmt.Errorf("picture at %d px: %w", width, err)
		}
		if urls[width], err = s.Mocks.Publish(ctx, r.is.Number, r.round, picture, data); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("**%s** ([desktop](%s))\n\n![%s on a phone](%s)", name, urls[desktopWidth], name, urls[phoneWidth]), nil
}

// readPicture reads a rendered picture: a regular PNG file inside root, within the size limit.
func readPicture(root *os.Root, name string) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxMockupBytes+1))
	switch {
	case err != nil:
		return nil, err
	case len(data) > maxMockupBytes:
		return nil, errors.New("larger than 2 MB")
	case !bytes.HasPrefix(data, pngMagic):
		return nil, errors.New("not a PNG")
	}
	return data, nil
}
