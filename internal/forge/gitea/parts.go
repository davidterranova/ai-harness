package gitea

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// Gitea has no sub-issues (28.4 has only dependencies), so a part carries a marker naming its parent
// at the end of its body. The marker is the one dispatch wrote before Inc 9: tickets split earlier
// are found and closed the same way (G8, C10).
const splitFromMarker = "<!-- ai-harness:split-from #%d -->"

var splitFromPattern = regexp.MustCompile(`<!-- ai-harness:split-from #(\d+) -->`)

// parentIn returns the parent a part's body names.
func parentIn(body string) (int64, bool) {
	m := splitFromPattern.FindStringSubmatch(body)
	if m == nil {
		return 0, false
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	return n, err == nil
}

// CreatePart creates the issue with the marker after the body, in one call: a part is never
// created unlinked.
func (c *Client) CreatePart(ctx context.Context, parent int64, title, body string, labels []string) (forge.Issue, error) {
	marked := strings.TrimRight(body, "\n") + "\n\n" + fmt.Sprintf(splitFromMarker, parent) + "\n"
	return c.CreateIssue(ctx, title, marked, labels)
}

// ListParts reads every issue, open and closed, and keeps those whose body names the parent.
func (c *Client) ListParts(ctx context.Context, parent int64) ([]forge.Issue, error) {
	marker := fmt.Sprintf(splitFromMarker, parent)
	var out []forge.Issue
	for _, open := range []bool{true, false} {
		issues, err := c.ListIssues(ctx, forge.ListFilter{Open: open})
		if err != nil {
			return nil, fmt.Errorf("list issues: %w", err)
		}
		for _, is := range issues {
			if strings.Contains(is.Body, marker) {
				out = append(out, is)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

func (c *Client) PartOf(ctx context.Context, child int64) (int64, error) {
	is, err := c.GetIssue(ctx, child)
	if err != nil {
		return 0, err
	}
	parent, ok := parentIn(is.Body)
	if !ok {
		return 0, fmt.Errorf("issue #%d is no part: %w", child, forge.ErrNotFound)
	}
	return parent, nil
}
