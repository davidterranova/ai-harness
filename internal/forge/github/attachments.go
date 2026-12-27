package github

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

const (
	assetPath = `/user-attachments/assets/[0-9a-fA-F-]{36}`
	filePath  = `/user-attachments/files/[0-9]+/[^\s()<>"'\]?#]+`
)

// signedImage is an image GitHub rendered from a private attachment: a link that works for a few
// minutes, without a token.
var signedImage = regexp.MustCompile(`\bsrc="(https://private-user-images\.githubusercontent\.com/[^"]+)"`)

func (c *Client) attachmentLink() *regexp.Regexp {
	return regexp.MustCompile(`(` + regexp.QuoteMeta(c.web) + `(?:` + assetPath + `|` + filePath + `))`)
}

// FindAttachments finds GitHub's user attachments: images and videos (assets), and files.
func (c *Client) FindAttachments(text string) []forge.Attachment {
	return forge.FindLinked(text, c.attachmentLink(), func(link string) string { return link })
}

// ReadAttachment reads a user attachment. GitHub serves those of a private repository to a person's
// token, but answers an App's installation token with a 404. For an image, the Markdown API then
// renders it, in the repository's context, with a signed link the App can follow. Files have no such
// link: an App cannot read them, and they are forge.ErrNotFound.
func (c *Client) ReadAttachment(ctx context.Context, target string, limit int64) ([]byte, error) {
	if c.attachmentLink().FindString(target) != target {
		return nil, fmt.Errorf("github: %q is not a user attachment", target)
	}
	auth, err := c.authorization(ctx)
	if err != nil {
		return nil, err
	}
	data, err := forge.FetchAttachment(ctx, c.http, target, auth, target, limit)
	if !errors.Is(err, forge.ErrNotFound) || !strings.Contains(target, "/user-attachments/assets/") {
		return data, err
	}
	signed, serr := c.signImage(ctx, auth, target)
	if serr != nil {
		return nil, fmt.Errorf("attachment %s: %w", target, serr)
	}
	if signed == "" {
		return nil, err
	}
	return forge.FetchAttachment(ctx, c.http, signed, "", target, limit)
}

// signImage returns the signed link of an image attachment, "" when GitHub gives none.
func (c *Client) signImage(ctx context.Context, auth, target string) (string, error) {
	body := map[string]string{"text": "![](" + target + ")", "mode": "gfm", "context": c.repo}
	rendered, err := c.raw(ctx, auth, http.MethodPost, "/markdown", body)
	if err != nil {
		return "", err
	}
	m := signedImage.FindSubmatch(rendered)
	if m == nil {
		return "", nil
	}
	return html.UnescapeString(string(m[1])), nil
}
