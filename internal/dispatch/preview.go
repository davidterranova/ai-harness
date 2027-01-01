package dispatch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"image"
	_ "image/png" // image.DecodeConfig reads the pictures of the mock-ups
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The widths a mock-up is rendered at: a phone, shown in the comment, and a desktop, linked.
const (
	phoneWidth   = 390
	desktopWidth = 1280
)

// The box a comment shows a phone picture in, and how many such thumbnails make a row.
const (
	thumbnailWidth  = 200
	thumbnailHeight = 400
	thumbnailsInRow = 4
)

// mockupWidths are the widths the engine publishes, which the designer checks too (pictureRules).
var mockupWidths = []int{phoneWidth, desktopWidth}

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// preview renders one mock-up with the repository's command (mocks.render), in the sandbox of the
// project's checks, publishes the pictures and returns the cell of a comment that shows them: the
// thumbnail of the phone picture, then the name, linked to the page at pageURL, and the desktop link.
func (r *stateRun) preview(ctx context.Context, name, pageURL, source string) (string, error) {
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
	if err := root.WriteFile(page, []byte(source), 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", page, err)
	}
	urls, size := map[int]string{}, ""
	for _, width := range mockupWidths {
		picture := pictureName(name, width)
		command := renderCommand(s.States.Project.MocksRender, filepath.Base(dir), name, width)
		if out, err := s.runCheck(ctx, r.resumeGate(), command); err != nil {
			return "", fmt.Errorf("render at %d px: %w: %s", width, err, clip(out, 500))
		}
		data, err := readPicture(root, picture)
		if err != nil {
			return "", fmt.Errorf("picture at %d px: %w", width, err)
		}
		if width == phoneWidth {
			if size, err = thumbnailSize(data); err != nil {
				s.Log.Warn("mock-up picture size not read", "issue", r.is.Number, "file", picture, "error", err)
			}
		}
		if urls[width], err = s.Mocks.Publish(ctx, r.is.Number, r.round, picture, data); err != nil {
			return "", err
		}
	}
	thumbnail := fmt.Sprintf(`<img src="%s" alt="%s on a phone" %s>`, html.EscapeString(urls[phoneWidth]), name, size)
	return fmt.Sprintf("%s<br>%s · %s", newTabLink(urls[phoneWidth], thumbnail), newTabLink(pageURL, name), newTabLink(urls[desktopWidth], "desktop")), nil
}

// thumbnailSize is the display size of a phone picture as attributes of its image: inside the box of a
// thumbnail, with its proportions kept and never larger than the picture. A picture whose dimensions
// cannot be read gets the box's height alone, so its width follows in proportion, and the error.
func thumbnailSize(data []byte) (string, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Sprintf(`height="%d"`, thumbnailHeight), fmt.Errorf("read the dimensions of the picture: %w", err)
	}
	w, h := float64(cfg.Width), float64(cfg.Height)
	scale := min(1, thumbnailWidth/w, thumbnailHeight/h)
	side := func(px float64) int { return max(1, int(math.Round(px*scale))) }
	return fmt.Sprintf(`width="%d" height="%d"`, side(w), side(h)), nil
}

// newTabLink is a link of a comment that asks the browser for a new tab, which Markdown cannot say.
// content is markup.
func newTabLink(url, content string) string {
	return fmt.Sprintf(`<a href="%s" target="_blank">%s</a>`, html.EscapeString(url), content)
}

// thumbnailTable lays the cells of the previews side by side, in their order. It holds no blank line,
// which would end the HTML block in Markdown.
func thumbnailTable(cells []string) string {
	if len(cells) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("<table>\n")
	for row := range slices.Chunk(cells, thumbnailsInRow) {
		b.WriteString("<tr>\n")
		for _, cell := range row {
			b.WriteString(`<td align="center" valign="top">` + cell + "</td>\n")
		}
		b.WriteString("</tr>\n")
	}
	b.WriteString("</table>")
	return b.String()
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
