package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

type apiLabel struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Color       string `json:"color"`
	Description string `json:"description"`
}

// label is the port's view of a label: exclusive when its scope is one the domain named, since the
// adapter, not GitHub, keeps it so.
func (c *Client) label(l apiLabel) forge.Label {
	return forge.Label{Name: l.Name, Color: l.Color, Description: l.Description, Exclusive: forge.InScopes(c.exclusive, l.Name)}
}

// loadLabels lists the repository's labels into the cache, once, or again when refresh is set.
func (c *Client) loadLabels(ctx context.Context, refresh bool) (map[string]forge.Label, error) {
	c.mu.Lock()
	cached := c.labels
	c.mu.Unlock()
	if cached != nil && !refresh {
		return cached, nil
	}
	raw, err := pages[apiLabel](ctx, c, c.repoPath("/labels"), url.Values{})
	if err != nil {
		return nil, err
	}
	labels := make(map[string]forge.Label, len(raw))
	for _, l := range raw {
		labels[l.Name] = c.label(l)
	}
	c.mu.Lock()
	c.labels = labels
	c.mu.Unlock()
	return labels, nil
}

func (c *Client) ListLabels(ctx context.Context) ([]forge.Label, error) {
	labels, err := c.loadLabels(ctx, true)
	if err != nil {
		return nil, err
	}
	out := make([]forge.Label, 0, len(labels))
	for _, l := range labels {
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b forge.Label) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// requireLabels fails with ErrNotFound when a label does not exist, listing the labels again before
// it says so: GitHub creates a label it is asked to add, and the port never does.
func (c *Client) requireLabels(ctx context.Context, names []string) error {
	missing := func(labels map[string]forge.Label) string {
		for _, n := range names {
			if _, ok := labels[n]; !ok {
				return n
			}
		}
		return ""
	}
	if len(names) == 0 {
		return nil
	}
	labels, err := c.loadLabels(ctx, false)
	if err != nil {
		return err
	}
	if missing(labels) == "" {
		return nil
	}
	if labels, err = c.loadLabels(ctx, true); err != nil {
		return err
	}
	if m := missing(labels); m != "" {
		return fmt.Errorf("label %q: %w", m, forge.ErrNotFound)
	}
	return nil
}

// EnsureLabel creates the label, or updates its description. The colour is set at creation only.
func (c *Client) EnsureLabel(ctx context.Context, spec forge.LabelSpec) (forge.Label, error) {
	labels, err := c.loadLabels(ctx, true)
	if err != nil {
		return forge.Label{}, err
	}
	if l, ok := labels[spec.Name]; ok {
		if spec.Description == "" || spec.Description == l.Description {
			return l, nil
		}
		var patched apiLabel
		if err := c.do(ctx, http.MethodPatch, c.repoPath("/labels/%s", url.PathEscape(spec.Name)), map[string]string{"description": spec.Description}, &patched); err != nil {
			return forge.Label{}, err
		}
		return c.remember(patched), nil
	}
	color := strings.TrimPrefix(spec.Color, "#")
	if color == "" {
		color = "ededed"
	}
	var created apiLabel
	in := map[string]string{"name": spec.Name, "color": color, "description": spec.Description}
	if err := c.do(ctx, http.MethodPost, c.repoPath("/labels"), in, &created); err != nil {
		return forge.Label{}, err
	}
	return c.remember(created), nil
}

func (c *Client) remember(l apiLabel) forge.Label {
	out := c.label(l)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.labels != nil {
		c.labels[out.Name] = out
	}
	return out
}

// withLabels returns have with the labels added: each one replaces the labels of its scope when the
// scope is exclusive, and a label already there changes nothing.
func withLabels(have, add []string, exclusive []string) []string {
	out := slices.Clone(have)
	for _, name := range add {
		if slices.Contains(out, name) {
			continue
		}
		if forge.InScopes(exclusive, name) {
			out = slices.DeleteFunc(out, func(l string) bool { return forge.Scope(l) == forge.Scope(name) })
		}
		out = append(out, name)
	}
	return out
}

// AddIssueLabels writes the issue's whole label set in one call (Q1): it reads the labels the issue
// has, drops those of an exclusive scope a new label belongs to, and puts the result, so a reader
// never sees two labels of a scope. A label someone changes between the read and the write is lost.
func (c *Client) AddIssueLabels(ctx context.Context, number int64, labels []string) error {
	if err := c.requireLabels(ctx, labels); err != nil {
		return err
	}
	is, err := c.GetIssue(ctx, number)
	if err != nil {
		return err
	}
	next := withLabels(is.Labels, labels, c.exclusive)
	if sameSet(next, is.Labels) {
		return nil
	}
	return c.do(ctx, http.MethodPut, c.repoPath("/issues/%d/labels", number), map[string][]string{"labels": next}, nil)
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func (c *Client) RemoveIssueLabel(ctx context.Context, number int64, label string) error {
	if err := c.requireLabels(ctx, []string{label}); err != nil {
		return err
	}
	return c.do(ctx, http.MethodDelete, c.repoPath("/issues/%d/labels/%s", number, url.PathEscape(label)), nil, nil)
}

type apiEvent struct {
	ID        int64     `json:"id"`
	Event     string    `json:"event"`
	Actor     apiUser   `json:"actor"`
	CreatedAt time.Time `json:"created_at"`
	Label     *apiLabel `json:"label"`
}

// LabelEvents returns the labeled and unlabeled events of an issue, oldest first.
func (c *Client) LabelEvents(ctx context.Context, number int64) ([]forge.LabelEvent, error) {
	raw, err := pages[apiEvent](ctx, c, c.repoPath("/issues/%d/events", number), url.Values{})
	if err != nil {
		return nil, err
	}
	var out []forge.LabelEvent
	for _, e := range raw {
		if (e.Event != "labeled" && e.Event != "unlabeled") || e.Label == nil {
			continue
		}
		out = append(out, forge.LabelEvent{ID: e.ID, Label: e.Label.Name, Added: e.Event == "labeled", Actor: e.Actor.Login, CreatedAt: e.CreatedAt})
	}
	return out, nil
}
