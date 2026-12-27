package forge

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// ErrTooLarge is returned when an attachment is larger than the caller accepts.
var ErrTooLarge = errors.New("too large")

// Attachment is a file a person attached to an issue, a pull request or a comment: the platform stores
// it, and the text only links it.
type Attachment struct {
	// Name is what the text calls the file: an image's alternative text or a link's text; else the last
	// part of the URL. It is a person's text, not a safe file name.
	Name string
	// URL is the attachment's absolute URL on the platform, which ReadAttachment takes.
	URL string
}

// Attachments reads the files people attach to issues, pull requests and comments.
type Attachments interface {
	// FindAttachments returns the attachments of this platform that text links, each URL once, in the
	// order of the text. A link to any other site is not an attachment.
	FindAttachments(text string) []Attachment
	// ReadAttachment returns the content of the attachment at url, a URL FindAttachments returned: any
	// other URL is refused and nothing is requested, so a text cannot make the engine fetch a site of its
	// choice. A file over limit bytes is ErrTooLarge; one that is gone, or that the platform does not
	// serve to the harness account, is ErrNotFound. No error holds a signed URL.
	ReadAttachment(ctx context.Context, url string, limit int64) ([]byte, error)
}

var (
	// named is what gives an attachment a name: a Markdown link or image, or an <img> tag.
	named   = regexp.MustCompile(`\[([^\]\n]*)\]\(\s*<?([^\s)>]+)|(?i:<img\b[^>]*>)`)
	srcAttr = regexp.MustCompile(`(?i)\bsrc\s*=\s*["']?([^"'\s>]+)`)
	altAttr = regexp.MustCompile(`(?i)\balt\s*=\s*(?:"([^"]*)"|'([^']*)')`)
)

// FindLinked is FindAttachments for an adapter: link matches an attachment's link in a text, its first
// group being the link itself, and canonical turns that link into the attachment's absolute URL.
func FindLinked(text string, link *regexp.Regexp, canonical func(string) string) []Attachment {
	names := map[string]string{} // link -> the first name the text gives it
	note := func(target, name string) {
		if name = strings.TrimSpace(html.UnescapeString(name)); name != "" && names[target] == "" {
			names[target] = name
		}
	}
	for _, m := range named.FindAllStringSubmatch(text, -1) {
		if m[2] != "" {
			note(m[2], m[1])
			continue
		}
		src, alt := srcAttr.FindStringSubmatch(m[0]), altAttr.FindStringSubmatch(m[0])
		if src != nil && alt != nil {
			note(src[1], alt[1]+alt[2])
		}
	}
	var found []Attachment
	seen := map[string]int{}
	for _, m := range link.FindAllStringSubmatch(text, -1) {
		target := canonical(m[1])
		if i, ok := seen[target]; ok {
			if found[i].Name == path.Base(target) && names[m[1]] != "" {
				found[i].Name = names[m[1]]
			}
			continue
		}
		name := names[m[1]]
		if name == "" {
			name = path.Base(target)
		}
		seen[target] = len(found)
		found = append(found, Attachment{Name: name, URL: target})
	}
	return found
}

// FetchAttachment gets target with client, for an adapter, sending auth as the Authorization header when
// it is not empty (the http package drops it on a redirect to another domain). what names the
// attachment in errors: target may be a signed URL, which grants access and must reach no log.
func FetchAttachment(ctx context.Context, client *http.Client, target, auth, what string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, fmt.Errorf("attachment %s: its address is not a URL", what)
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error // its message quotes the URL
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("attachment %s: %w", what, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone,
		strings.HasSuffix(resp.Request.URL.Path, "/login"): // sent to the sign-in page
		return nil, fmt.Errorf("attachment %s: %w", what, ErrNotFound)
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("attachment %s: %w", what, ErrForbidden)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("attachment %s: HTTP %d", what, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("attachment %s: %w", what, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("attachment %s: %w", what, ErrTooLarge)
	}
	return data, nil
}
