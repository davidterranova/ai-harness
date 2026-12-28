package mockstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// Removed replaces a link to a mock-up in a description once the mock-up is deleted.
const Removed = "mock-up removed"

// Tickets is what the cleanup needs of the repository.
type Tickets interface {
	GetIssue(ctx context.Context, number int64) (forge.Issue, error)
	EditIssueBody(ctx context.Context, number int64, body string) error
}

// Cleaner removes the mock-ups of a repository's closed tickets.
type Cleaner struct {
	Store   *Store
	Tickets Tickets
	Repo    string
	Log     *slog.Logger
}

// Ticket removes the mock-ups of one ticket when it is closed, and marks its links as removed.
func (c Cleaner) Ticket(ctx context.Context, number int64) error {
	keys, err := c.Store.List(ctx, TicketPrefix(c.Repo, number))
	if err != nil || len(keys) == 0 {
		return err
	}
	return c.remove(ctx, number, keys)
}

// Sweep removes the mock-ups of every closed ticket that still has some, so a close event that was
// missed heals at the next run. A ticket that fails does not keep the others from it.
func (c Cleaner) Sweep(ctx context.Context) error {
	prefix := RepoPrefix(c.Repo)
	keys, err := c.Store.List(ctx, prefix)
	if err != nil {
		return err
	}
	byTicket := map[int64][]string{}
	for _, key := range keys {
		dir, _, ok := strings.Cut(strings.TrimPrefix(key, prefix), "/")
		n, err := strconv.ParseInt(dir, 10, 64)
		if !ok || err != nil || n <= 0 {
			continue // not a mock-up of a ticket: leave it
		}
		byTicket[n] = append(byTicket[n], key)
	}
	tickets := make([]int64, 0, len(byTicket))
	for n := range byTicket {
		tickets = append(tickets, n)
	}
	slices.Sort(tickets)
	var errs []error
	for _, n := range tickets {
		if err := c.remove(ctx, n, byTicket[n]); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// remove deletes keys, the mock-ups of a ticket, unless the ticket is open. A ticket that no longer
// exists has nobody left to look at them. The links are marked first: once the objects are gone,
// nothing would bring a later run back to the ticket.
func (c Cleaner) remove(ctx context.Context, number int64, keys []string) error {
	is, err := c.Tickets.GetIssue(ctx, number)
	switch {
	case errors.Is(err, forge.ErrNotFound):
	case err != nil:
		return fmt.Errorf("mock-ups of #%d: %w", number, err)
	case is.Open:
		return nil
	default:
		if body := unlink(is.Body, c.Store.URL(TicketPrefix(c.Repo, number))); body != is.Body {
			if err := c.Tickets.EditIssueBody(ctx, number, body); err != nil {
				return fmt.Errorf("mark the mock-ups of #%d as removed: %w", number, err)
			}
		}
	}
	for _, key := range keys {
		if err := c.Store.Delete(ctx, key); err != nil {
			return fmt.Errorf("mock-ups of #%d: %w", number, err)
		}
	}
	c.Log.Info("mock-ups removed", "issue", number, "objects", len(keys))
	return nil
}

// unlink replaces every link of body to a URL under base: a Markdown link or image keeps its text.
func unlink(body, base string) string {
	target := regexp.QuoteMeta(base) + `[^\s)>\]"']*`
	linked := regexp.MustCompile(`!?\[([^\]\n]*)\]\(<?` + target + `>?\)`)
	body = linked.ReplaceAllString(body, "$1 ("+Removed+")")
	return regexp.MustCompile(`<?`+target+`>?`).ReplaceAllString(body, Removed)
}
