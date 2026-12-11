package forge

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

var _ Forge = (*Memory)(nil)

// Memory is an in-memory Forge for tests. Like Gitea, it keeps at most one exclusive label per
// scope on an issue, and an issue sits in at most one column of a board.
type Memory struct {
	mu       sync.Mutex
	nextID   int64
	issues   map[int64]*memIssue // by number
	labels   map[int64]Label
	boards   []*memBoard
	Comments map[int64][]string // by issue number
	// Authors maps a comment index to its author, per issue; comments added through Comment are
	// written by Bot.
	Authors     map[int64][]string
	Bot         string
	Permissions map[string]string
	// PermissionErr, when set, is returned by every Permission call (a bot without admin rights).
	PermissionErr error
	Events        map[int64][]LabelEvent // by issue number
	// Actor is who the label changes made through the Forge methods are attributed to; empty means
	// Bot. A test sets it to a person to simulate a change made by hand.
	Actor    string
	Pulls    []PullRequest
	Reviews  map[int64][]Review // by pull request number
	clock    time.Time
	blockers map[int64][]int64 // issue number -> numbers of the issues that block it
	// commented holds when each comment was last written, by issue number and comment index. A
	// comment a test appended to Comments directly has no time, and CommentsSince never returns it.
	commented map[int64][]time.Time
}

// now is a strictly increasing clock, so events made one after the other in a test are ordered.
func (m *Memory) now() time.Time {
	if m.clock.IsZero() {
		m.clock = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	}
	m.clock = m.clock.Add(time.Second)
	return m.clock
}

type memIssue struct {
	Issue
	updated time.Time
}

type memBoard struct {
	Board
	cards map[int64]int64 // issue id -> column id
}

// NewMemory returns an empty tracker.
func NewMemory() *Memory {
	return &Memory{
		nextID: 100, issues: map[int64]*memIssue{}, labels: map[int64]Label{},
		Comments: map[int64][]string{}, Authors: map[int64][]string{}, Bot: "ai-bot", Permissions: map[string]string{},
		Events: map[int64][]LabelEvent{}, Reviews: map[int64][]Review{},
		blockers: map[int64][]int64{}, commented: map[int64][]time.Time{},
	}
}

func (m *Memory) id() int64 { m.nextID++; return m.nextID }

// actor is who a label change is attributed to. The caller holds m.mu.
func (m *Memory) actor() string {
	if m.Actor != "" {
		return m.Actor
	}
	return m.Bot
}

// AddIssue creates an issue with the given labels (created on the fly, not exclusive unless they
// already exist as such) and returns it.
func (m *Memory) AddIssue(number int64, open bool, labels ...string) Issue {
	m.mu.Lock()
	defer m.mu.Unlock()
	is := &memIssue{Issue: Issue{ID: m.id(), Number: number, Title: fmt.Sprintf("issue %d", number), Open: open}, updated: time.Now()}
	for _, name := range labels {
		if _, ok := m.labelByName(name); !ok {
			l := Label{ID: m.id(), Name: name}
			m.labels[l.ID] = l
		}
		is.Labels = append(is.Labels, name)
		m.Events[number] = append(m.Events[number], LabelEvent{ID: m.id(), Label: name, Added: true, CreatedAt: m.now()})
	}
	m.issues[number] = is
	return is.Issue
}

// SetOpen opens or closes an issue.
func (m *Memory) SetOpen(number int64, open bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.issues[number].Open = open
	m.issues[number].updated = time.Now()
}

// Card returns the board title and column title holding an issue, or empty strings.
func (m *Memory) Card(issueID int64) (board, column string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.boards {
		if col, ok := b.cards[issueID]; ok {
			for _, c := range b.Columns {
				if c.ID == col {
					return b.Title, c.Title
				}
			}
		}
	}
	return "", ""
}

func (m *Memory) labelByName(name string) (Label, bool) {
	for _, l := range m.labels {
		if l.Name == name {
			return l, true
		}
	}
	return Label{}, false
}

func scope(name string) string {
	i := strings.LastIndex(name, "/")
	if i <= 0 {
		return ""
	}
	return name[:i]
}

func (m *Memory) GetIssue(_ context.Context, number int64) (Issue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	is, ok := m.issues[number]
	if !ok {
		return Issue{}, fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	out := is.Issue
	out.Labels = append([]string(nil), is.Labels...)
	return out, nil
}

// ListIssues, like Gitea's, never returns pull requests.
func (m *Memory) ListIssues(_ context.Context, f ListFilter) ([]Issue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Issue
	for _, is := range m.issues {
		if is.IsPull || is.Open != f.Open || (!f.Since.IsZero() && is.updated.Before(f.Since)) {
			continue
		}
		c := is.Issue
		c.Labels = append([]string(nil), is.Labels...)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out, nil
}

// SetTitle renames an issue.
func (m *Memory) SetTitle(number int64, title string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if is, ok := m.issues[number]; ok {
		is.Title = title
	}
}

// CreateIssue numbers the issue after the highest issue or pull request, as Gitea numbers both in
// one sequence. An unknown label fails the call before anything is created.
func (m *Memory) CreateIssue(_ context.Context, title, body string, labelIDs []int64) (Issue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range labelIDs {
		if _, ok := m.labels[id]; !ok {
			return Issue{}, fmt.Errorf("label %d: %w", id, ErrNotFound)
		}
	}
	var number int64
	for n := range m.issues {
		number = max(number, n)
	}
	for _, pr := range m.Pulls {
		number = max(number, pr.Number)
	}
	number++
	is := &memIssue{Issue: Issue{ID: m.id(), Number: number, Title: title, Body: body, Open: true}, updated: time.Now()}
	m.issues[number] = is
	if err := m.addLabels(is, labelIDs); err != nil {
		return Issue{}, err
	}
	out := is.Issue
	out.Labels = append([]string(nil), is.Labels...)
	return out, nil
}

func (m *Memory) EditIssueBody(_ context.Context, number int64, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	is, ok := m.issues[number]
	if !ok {
		return fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	is.Body = body
	is.updated = time.Now()
	return nil
}

func (m *Memory) CloseIssue(_ context.Context, number int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	is, ok := m.issues[number]
	if !ok {
		return fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	for _, b := range m.blockers[number] {
		if m.issues[b].Open {
			return fmt.Errorf("close issue %d: blocked by #%d: %w", number, b, ErrBlocked)
		}
	}
	is.Open = false
	is.updated = time.Now()
	return nil
}

// AddBlockedBy records that blocker blocks the issue; a second call for the same pair changes nothing.
func (m *Memory) AddBlockedBy(_ context.Context, number, blocker int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range []int64{number, blocker} {
		if _, ok := m.issues[n]; !ok {
			return fmt.Errorf("issue %d: %w", n, ErrNotFound)
		}
	}
	if number == blocker {
		return fmt.Errorf("issue %d cannot block itself", number)
	}
	for _, b := range m.blockers[number] {
		if b == blocker {
			return nil
		}
	}
	m.blockers[number] = append(m.blockers[number], blocker)
	return nil
}

func (m *Memory) ListBlockedBy(_ context.Context, number int64) ([]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.issues[number]; !ok {
		return nil, fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	return append([]int64(nil), m.blockers[number]...), nil
}

func (m *Memory) AddIssueLabels(_ context.Context, number int64, ids []int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	is, ok := m.issues[number]
	if !ok {
		return fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	return m.addLabels(is, ids)
}

// addLabels adds labels to an issue, dropping the other exclusive labels of their scope. The
// caller holds m.mu.
func (m *Memory) addLabels(is *memIssue, ids []int64) error {
	number := is.Number
	for _, id := range ids {
		l, ok := m.labels[id]
		if !ok {
			return fmt.Errorf("label %d: %w", id, ErrNotFound)
		}
		if is.HasLabel(l.Name) {
			continue
		}
		if l.Exclusive {
			kept := is.Labels[:0]
			for _, name := range is.Labels {
				other, _ := m.labelByName(name)
				if !other.Exclusive || scope(name) != scope(l.Name) {
					kept = append(kept, name)
				} else {
					m.Events[number] = append(m.Events[number], LabelEvent{ID: m.id(), Label: name, Actor: m.actor(), CreatedAt: m.now()})
				}
			}
			is.Labels = kept
		}
		is.Labels = append(is.Labels, l.Name)
		m.Events[number] = append(m.Events[number], LabelEvent{ID: m.id(), Label: l.Name, Added: true, Actor: m.actor(), CreatedAt: m.now()})
	}
	is.updated = time.Now()
	return nil
}

func (m *Memory) RemoveIssueLabel(_ context.Context, number, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	is, ok := m.issues[number]
	if !ok {
		return fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	l := m.labels[id]
	kept := is.Labels[:0]
	for _, name := range is.Labels {
		if name != l.Name {
			kept = append(kept, name)
		}
	}
	if len(kept) != len(is.Labels) {
		m.Events[number] = append(m.Events[number], LabelEvent{ID: m.id(), Label: l.Name, Actor: m.actor(), CreatedAt: m.now()})
	}
	is.Labels = kept
	return nil
}

func (m *Memory) LabelEvents(_ context.Context, number int64) ([]LabelEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]LabelEvent(nil), m.Events[number]...), nil
}

func (m *Memory) DefaultBranch(context.Context) (string, error) { return "main", nil }

func (m *Memory) FindPullRequest(_ context.Context, head string) (PullRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, pr := range m.Pulls {
		if pr.Head == head && pr.Open {
			return pr, nil
		}
	}
	return PullRequest{}, fmt.Errorf("pull request from %s: %w", head, ErrNotFound)
}

func (m *Memory) CreatePullRequest(_ context.Context, pr PullRequest) (PullRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	pr.Number = int64(900 + len(m.Pulls))
	pr.Open = true
	if pr.Author == "" {
		pr.Author = m.Bot
	}
	pr.URL = fmt.Sprintf("https://git/pulls/%d", pr.Number)
	m.Pulls = append(m.Pulls, pr)
	// A pull request is also an issue with the same number, as in Gitea.
	m.issues[pr.Number] = &memIssue{Issue: Issue{ID: m.id(), Number: pr.Number, Title: pr.Title, Body: pr.Body, Open: true, IsPull: true}, updated: time.Now()}
	return pr, nil
}

func (m *Memory) ListPullRequests(context.Context) ([]PullRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []PullRequest
	for _, pr := range m.Pulls {
		if pr.Open {
			out = append(out, pr)
		}
	}
	return out, nil
}

// ListMergedPullRequests returns the pull requests marked Merged, in the order they were added.
func (m *Memory) ListMergedPullRequests(context.Context) ([]PullRequest, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []PullRequest
	for _, pr := range m.Pulls {
		if pr.Merged && !pr.Open {
			out = append(out, pr)
		}
	}
	return out, nil
}

func (m *Memory) ListReviews(_ context.Context, number int64) ([]Review, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Review(nil), m.Reviews[number]...), nil
}

// CreateReview refuses, as Gitea does, a review other than a comment on the bot's own pull request.
func (m *Memory) CreateReview(_ context.Context, number int64, state, body string) error {
	m.mu.Lock()
	for _, pr := range m.Pulls {
		if pr.Number == number && pr.Author == m.Bot && state != ReviewComment {
			m.mu.Unlock()
			return fmt.Errorf("review #%d: HTTP 422: reject your own pull is not allowed", number)
		}
	}
	m.mu.Unlock()
	m.AddReview(number, m.Bot, state, body)
	return nil
}

// AddReview submits a review as the given author.
func (m *Memory) AddReview(number int64, author, state, body string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Reviews[number] = append(m.Reviews[number], Review{ID: m.id(), Author: author, State: state, Body: body, SubmittedAt: m.now()})
}

func (m *Memory) Comment(_ context.Context, number int64, body string) (Comment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Comments[number] = append(m.Comments[number], body)
	m.Authors[number] = append(m.Authors[number], m.Bot)
	m.touchComment(number, len(m.Comments[number])-1)
	return Comment{ID: number*1000 + int64(len(m.Comments[number])), Author: m.Bot, Body: body}, nil
}

// commentRef finds a comment by the id ListComments gives it.
func (m *Memory) commentRef(id int64) (number int64, index int, err error) {
	number, index = id/1000, int(id%1000)-1
	if index < 0 || index >= len(m.Comments[number]) {
		return 0, 0, fmt.Errorf("comment %d: %w", id, ErrNotFound)
	}
	return number, index, nil
}

func (m *Memory) EditComment(_ context.Context, id int64, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	number, i, err := m.commentRef(id)
	if err != nil {
		return err
	}
	m.Comments[number][i] = body
	m.touchComment(number, i)
	return nil
}

// DeleteComment blanks the comment and its author, keeping the other comments' ids stable.
func (m *Memory) DeleteComment(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	number, i, err := m.commentRef(id)
	if err != nil {
		return err
	}
	m.Comments[number][i], m.Authors[number][i] = "", ""
	return nil
}

// AddComment adds a comment written by a given author.
func (m *Memory) AddComment(number int64, author, body string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Comments[number] = append(m.Comments[number], body)
	m.Authors[number] = append(m.Authors[number], author)
	m.touchComment(number, len(m.Comments[number])-1)
}

// touchComment records that a comment was written now. Comment times use the real clock, like a
// platform's, so CommentsSince answers for times a caller takes from time.Now. The caller holds m.mu.
func (m *Memory) touchComment(number int64, index int) {
	times := m.commented[number]
	for len(times) <= index {
		times = append(times, time.Time{})
	}
	times[index] = time.Now()
	m.commented[number] = times
}

// CommentsSince returns the comments of every issue written or edited at or after since, by issue
// number and then oldest first.
func (m *Memory) CommentsSince(_ context.Context, since time.Time) ([]Comment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	numbers := make([]int64, 0, len(m.Comments))
	for n := range m.Comments {
		numbers = append(numbers, n)
	}
	sort.Slice(numbers, func(i, j int) bool { return numbers[i] < numbers[j] })
	var out []Comment
	for _, n := range numbers {
		for i, body := range m.Comments[n] {
			if i >= len(m.commented[n]) || m.commented[n][i].IsZero() || m.commented[n][i].Before(since) || m.Authors[n][i] == "" {
				continue
			}
			out = append(out, Comment{ID: n*1000 + int64(i) + 1, Author: m.Authors[n][i], Body: body})
		}
	}
	return out, nil
}

func (m *Memory) ListComments(_ context.Context, number int64) ([]Comment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.issues[number]; !ok {
		return nil, fmt.Errorf("issue %d: %w", number, ErrNotFound)
	}
	out := make([]Comment, 0, len(m.Comments[number]))
	for i, body := range m.Comments[number] {
		if m.Authors[number][i] == "" { // deleted
			continue
		}
		out = append(out, Comment{ID: number*1000 + int64(i) + 1, Author: m.Authors[number][i], Body: body})
	}
	return out, nil
}

func (m *Memory) Permission(_ context.Context, user string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.PermissionErr != nil {
		return "", m.PermissionErr
	}
	if p, ok := m.Permissions[user]; ok {
		return p, nil
	}
	return PermissionNone, nil
}

func (m *Memory) ListLabels(context.Context) ([]Label, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Label, 0, len(m.labels))
	for _, l := range m.labels {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (m *Memory) CreateLabel(_ context.Context, l Label) (Label, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.labelByName(l.Name); ok {
		return Label{}, fmt.Errorf("label %q already exists", l.Name)
	}
	l.ID = m.id()
	m.labels[l.ID] = l
	return l, nil
}

func (m *Memory) SetLabelExclusive(_ context.Context, id int64, exclusive bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.labels[id]
	if !ok {
		return fmt.Errorf("label %d: %w", id, ErrNotFound)
	}
	l.Exclusive = exclusive
	m.labels[id] = l
	return nil
}

func (m *Memory) SetLabelDescription(_ context.Context, id int64, description string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.labels[id]
	if !ok {
		return fmt.Errorf("label %d: %w", id, ErrNotFound)
	}
	l.Description = description
	m.labels[id] = l
	return nil
}

func (m *Memory) ListBoards(context.Context) ([]Board, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Board, 0, len(m.boards))
	for _, b := range m.boards {
		c := b.Board
		c.Columns = append([]Column(nil), b.Columns...)
		out = append(out, c)
	}
	return out, nil
}

func (m *Memory) CreateBoard(_ context.Context, title string) (Board, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := &memBoard{Board: Board{ID: m.id(), Title: title}, cards: map[int64]int64{}}
	m.boards = append(m.boards, b)
	return b.Board, nil
}

func (m *Memory) board(id int64) (*memBoard, error) {
	for _, b := range m.boards {
		if b.ID == id {
			return b, nil
		}
	}
	return nil, fmt.Errorf("board %d: %w", id, ErrNotFound)
}

func (m *Memory) CreateColumn(_ context.Context, boardID int64, title string) (Column, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.board(boardID)
	if err != nil {
		return Column{}, err
	}
	c := Column{ID: m.id(), Title: title}
	b.Columns = append(b.Columns, c)
	return c, nil
}

// MoveColumns, like Gitea, wants every column of the board, each once.
func (m *Memory) MoveColumns(_ context.Context, boardID int64, columnIDs []int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.board(boardID)
	if err != nil {
		return err
	}
	byID := map[int64]Column{}
	for _, c := range b.Columns {
		byID[c.ID] = c
	}
	if len(columnIDs) != len(b.Columns) {
		return fmt.Errorf("move columns of board %d: %d ids for %d columns", boardID, len(columnIDs), len(b.Columns))
	}
	ordered := make([]Column, 0, len(columnIDs))
	for _, id := range columnIDs {
		c, ok := byID[id]
		if !ok {
			return fmt.Errorf("column %d of board %d: %w", id, boardID, ErrNotFound)
		}
		delete(byID, id)
		ordered = append(ordered, c)
	}
	b.Columns = ordered
	return nil
}

func (m *Memory) ColumnIssues(_ context.Context, boardID, columnID int64) ([]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.board(boardID)
	if err != nil {
		return nil, err
	}
	var out []int64
	for issue, col := range b.cards {
		if col == columnID {
			out = append(out, issue)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}

func (m *Memory) AddToColumn(_ context.Context, boardID, columnID, issueID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.board(boardID)
	if err != nil {
		return err
	}
	b.cards[issueID] = columnID
	return nil
}

func (m *Memory) MoveIssue(_ context.Context, boardID, issueID, columnID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.board(boardID)
	if err != nil {
		return err
	}
	if _, ok := b.cards[issueID]; !ok {
		return fmt.Errorf("issue %d on board %d: %w", issueID, boardID, ErrNotFound)
	}
	b.cards[issueID] = columnID
	return nil
}

func (m *Memory) RemoveFromColumn(_ context.Context, boardID, _, issueID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.board(boardID)
	if err != nil {
		return err
	}
	delete(b.cards, issueID)
	return nil
}
