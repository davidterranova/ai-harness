package gitea

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

const attachmentID = `/attachments/[0-9a-fA-F-]{36}`

// FindAttachments finds this instance's attachments. Gitea links them by path (/attachments/<uuid>), or
// by URL, both with or without the repository before it; a path that ends another site's URL is not one.
func (c *Client) FindAttachments(text string) []forge.Attachment {
	link := regexp.MustCompile(`(?:^|[\s("'<=])((?:` + regexp.QuoteMeta(c.web) + `)?(?:/` + regexp.QuoteMeta(c.repo) + `)?` + attachmentID + `)`)
	return forge.FindLinked(text, link, func(l string) string {
		return c.web + l[strings.LastIndex(l, "/attachments/"):]
	})
}

// ReadAttachment reads an attachment with the token, which Gitea takes on this web route.
func (c *Client) ReadAttachment(ctx context.Context, target string, limit int64) ([]byte, error) {
	if ok, _ := regexp.MatchString(`^`+regexp.QuoteMeta(c.web)+attachmentID+`$`, target); !ok {
		return nil, fmt.Errorf("gitea: %q is not an attachment of %s", target, c.web)
	}
	return forge.FetchAttachment(ctx, c.http, target, "token "+c.token, target, limit)
}
