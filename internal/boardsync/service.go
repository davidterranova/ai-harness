package boardsync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Forge is what board sync needs of the repository: its issues, their comments and labels, the
// parts of split tickets (for what a blocked part waits for), and its boards when the platform has
// them.
type Forge interface {
	forge.Issues
	forge.Comments
	forge.Labels
	forge.PullRequests
	forge.Parts
	forge.Files
	Boards() (forge.Boards, bool)
}

// Service applies decisions through the forge. A Service is used for one run; it caches labels
// and the board snapshot for the run's duration.
type Service struct {
	t    Forge
	b    forge.Boards // nil when the platform has no boards: labels alone carry the state (G7)
	cat  workflow.Catalog
	proj project.Config
	log  *slog.Logger
	// Bot is the login of the harness account. Without it, a change made by hand cannot be told from
	// the harness's own, and none is reverted.
	Bot string
	// Plans tells whether an agent refines or designs tickets (agent.Config.Plans); the block uses it
	// to list `/ai approve` and `/ai fix`. Nil means no agent does.
	Plans func(agent string) bool
	// Autonomy reads a ticket's involvement level for the block (dispatch.Service.TicketAutonomy, which
	// cmd/harness gives it). Nil leaves the level out of the block.
	Autonomy func(ctx context.Context, ticket int64) (nextactions.Autonomy, error)
	// Approval routes `/ai approve` for the block (dispatch.Service.ApprovalRoute, which cmd/harness
	// gives it), so the block names the target the approval would choose. It is called only when the
	// block lists `/ai approve`; nil, or a failure (logged), leaves the route unknown.
	Approval func(ctx context.Context, is forge.Issue) (nextactions.Approval, error)
	// Facts answers what the rule of the label needs/you asks for (dispatch.Service.TurnFacts, which
	// cmd/harness gives it). Nil leaves the label of a ticket whose answer needs a fact as it is.
	Facts nextactions.Facts
	// Now is the clock that dates what holds a ticket in review, time.Now when nil.
	Now func() time.Time

	labels     map[string]forge.Label
	snap       *snapshot
	pullBlocks *nextactions.Pulls
}

// New returns a service for one run.
func New(t Forge, cat workflow.Catalog, proj project.Config, log *slog.Logger) *Service {
	s := &Service{t: t, cat: cat, proj: proj, log: log}
	if b, ok := t.Boards(); ok {
		s.b = b
	}
	return s
}

// HasBoards tells whether the platform has boards for the harness to keep in step.
func (s *Service) HasBoards() bool { return s.b != nil }

// Result describes what a sync did to one issue.
type Result struct {
	Number  int64
	Skipped bool
	Changes []string
}

// SyncLabels creates the managed labels that are missing and makes existing ones exclusive.
func (s *Service) SyncLabels(ctx context.Context) error {
	for _, spec := range LabelSpecs(s.cat, s.proj) {
		if _, err := s.ensureLabel(ctx, spec); err != nil {
			return err
		}
	}
	return nil
}

// EnsureVersionLabels creates the labels of one workflow version that the repository lacks, for
// `/ai migrate` to a version above the enabled one, whose labels SyncLabels leaves out. It never
// changes a label that exists: the next label sync would put its own description back.
func (s *Service) EnsureVersionLabels(ctx context.Context, ref workflow.Ref) error {
	if err := s.loadLabels(ctx); err != nil {
		return err
	}
	for _, spec := range versionLabelSpecs(s.cat, s.proj, ref) {
		if _, ok := s.labels[spec.Name]; ok {
			continue
		}
		if _, err := s.ensureLabel(ctx, spec); err != nil {
			return err
		}
	}
	return nil
}

// EnsureAgentLabel creates one agent label (`ai/…`) that the repository lacks, or makes it exclusive,
// before the queue pass of dispatch adds it: `sync-issue` creates only the labels it adds itself.
func (s *Service) EnsureAgentLabel(ctx context.Context, name string) error {
	for _, spec := range agentLabels {
		if spec.Name == name {
			_, err := s.ensureLabel(ctx, spec)
			return err
		}
	}
	return fmt.Errorf("%q is not an agent label", name)
}

func (s *Service) loadLabels(ctx context.Context) error {
	if s.labels != nil {
		return nil
	}
	all, err := s.t.ListLabels(ctx)
	if err != nil {
		return fmt.Errorf("list labels: %w", err)
	}
	s.labels = map[string]forge.Label{}
	for _, l := range all {
		s.labels[l.Name] = l
	}
	return nil
}

// ensureLabel creates a managed label that is missing, or brings an existing one in line: exclusive
// when its scope is (workflow.ExclusiveScopes), with the spec's description. It writes only when
// something differs, and logs what it changed.
func (s *Service) ensureLabel(ctx context.Context, spec forge.LabelSpec) (forge.Label, error) {
	if err := s.loadLabels(ctx); err != nil {
		return forge.Label{}, err
	}
	l, ok := s.labels[spec.Name]
	if !ok {
		created, err := s.t.EnsureLabel(ctx, spec)
		if err != nil {
			return forge.Label{}, fmt.Errorf("create label %q: %w", spec.Name, err)
		}
		s.labels[created.Name] = created
		s.log.Info("label created", "label", created.Name)
		return created, nil
	}
	makeExclusive := forge.InScopes(workflow.ExclusiveScopes, spec.Name) && !l.Exclusive
	describe := spec.Description != "" && l.Description != spec.Description
	if !makeExclusive && !describe {
		return l, nil
	}
	updated, err := s.t.EnsureLabel(ctx, spec)
	if err != nil {
		return forge.Label{}, fmt.Errorf("update label %q: %w", spec.Name, err)
	}
	s.labels[updated.Name] = updated
	if makeExclusive {
		s.log.Info("label made exclusive", "label", updated.Name)
	}
	if describe {
		s.log.Info("label description updated", "label", updated.Name, "description", updated.Description)
	}
	return updated, nil
}

func (s *Service) specFor(name string) forge.LabelSpec {
	for _, spec := range LabelSpecs(s.cat, s.proj) {
		if spec.Name == name {
			return spec
		}
	}
	// A pinned label of a workflow that is no longer enabled: still exclusive in its scope.
	return forge.LabelSpec{Name: name, Color: colorWorkflow}
}

// SyncBoards creates the boards and columns of the enabled workflows that are missing. Without
// boards on the platform it does nothing.
func (s *Service) SyncBoards(ctx context.Context) error {
	if s.b == nil {
		return nil
	}
	snap, err := s.snapshot(ctx)
	if err != nil {
		return err
	}
	for _, spec := range BoardSpecs(s.cat, s.proj) {
		b, err := s.ensureBoard(ctx, snap, spec)
		if err != nil {
			return err
		}
		if err := s.orderColumns(ctx, b, spec); err != nil {
			return err
		}
	}
	return nil
}

// orderColumns puts a board's columns in the order of its spec; columns the spec does not name
// keep their order, after it. Only SyncBoards orders columns: an issue sync may see the board of a
// workflow that is no longer enabled, whose order is not the board's.
func (s *Service) orderColumns(ctx context.Context, b *forge.Board, spec BoardSpec) error {
	ordered := make([]forge.Column, 0, len(b.Columns))
	for _, title := range spec.Columns {
		if c := b.Column(title); c != nil {
			ordered = append(ordered, *c)
		}
	}
	for _, c := range b.Columns {
		if !contains(spec.Columns, c.Title) {
			ordered = append(ordered, c)
		}
	}
	ids := make([]string, len(ordered))
	same := len(ordered) == len(b.Columns)
	for i, c := range ordered {
		ids[i] = c.ID
		same = same && b.Columns[i].ID == c.ID
	}
	if same {
		return nil
	}
	if err := s.b.MoveColumns(ctx, b.ID, ids); err != nil {
		return fmt.Errorf("order the columns of %q: %w", b.Title, err)
	}
	b.Columns = ordered
	s.log.Info("columns ordered", "board", b.Title, "columns", strings.Join(spec.Columns, ", "))
	return nil
}

func (s *Service) ensureBoard(ctx context.Context, snap *snapshot, spec BoardSpec) (*forge.Board, error) {
	b := snap.board(spec.Title)
	if b == nil {
		created, err := s.b.CreateBoard(ctx, spec.Title)
		if err != nil {
			return nil, fmt.Errorf("create board %q: %w", spec.Title, err)
		}
		snap.boards = append(snap.boards, created)
		b = &snap.boards[len(snap.boards)-1]
		s.log.Info("board created", "board", spec.Title)
	}
	for _, title := range spec.Columns {
		if b.Column(title) != nil {
			continue
		}
		col, err := s.b.CreateColumn(ctx, b.ID, title)
		if err != nil {
			return nil, fmt.Errorf("create column %q on %q: %w", title, spec.Title, err)
		}
		b.Columns = append(b.Columns, col)
		s.log.Info("column created", "board", spec.Title, "column", title)
	}
	return b, nil
}

// SyncIssue brings one issue in line with its workflow and moves its card. actor is who made the
// change that triggered the sync: when it is set and Bot is known, the label history is read and a
// person's change to a status or ai/paused is put back. An empty actor (a reconcile, or the bot's
// own follow-up) reads no history. When notify is set, the reasons for skipping an issue are
// explained in a comment; otherwise a comment is posted only when something was changed.
func (s *Service) SyncIssue(ctx context.Context, number int64, actor string, notify bool) (Result, error) {
	is, err := s.t.GetIssue(ctx, number)
	if err != nil {
		return Result{}, fmt.Errorf("get issue %d: %w", number, err)
	}
	return s.syncIssue(ctx, is, actor, notify, true)
}

// syncIssue is SyncIssue for an issue already read. needsYou brings the label needs/you up to date too: the
// reconcile leaves it to its last step, once every other step has run.
func (s *Service) syncIssue(ctx context.Context, is forge.Issue, actor string, notify, needsYou bool) (Result, error) {
	res := Result{Number: is.Number}
	snap, err := s.snapshot(ctx)
	if err != nil {
		return res, err
	}
	var h *History
	if actor != "" && s.Bot != "" {
		// A person's change to a status or ai/paused is put back, from the history rather than from
		// the card: the history says what the harness last accepted, with or without a board.
		events, err := s.t.LabelEvents(ctx, is.Number)
		if err != nil {
			return res, fmt.Errorf("label events of #%d: %w", is.Number, err)
		}
		hist := Analyse(events, s.Bot)
		h = &hist
	}
	d := decide(is, snap.locate(is.Number), h, s.cat, s.proj)
	if d.Skip {
		res.Skipped = true
		if notify && len(d.Notes) > 0 {
			_, err := s.t.Comment(ctx, is.Number, comment(d.Notes))
			return res, err
		}
		return res, nil
	}

	for _, name := range d.AddLabels {
		if _, err := s.ensureLabel(ctx, s.specFor(name)); err != nil {
			return res, err
		}
		res.Changes = append(res.Changes, "+"+name)
	}
	if len(d.AddLabels) > 0 {
		if err := s.t.AddIssueLabels(ctx, is.Number, d.AddLabels); err != nil {
			return res, fmt.Errorf("add labels to #%d: %w", is.Number, err)
		}
	}
	if err := s.loadLabels(ctx); err != nil {
		return res, err
	}
	for _, name := range d.RemoveLabels {
		if _, ok := s.labels[name]; !ok {
			continue
		}
		// Adding an exclusive label may already have removed it; a 404 is fine.
		if err := s.t.RemoveIssueLabel(ctx, is.Number, name); err != nil && !errors.Is(err, forge.ErrNotFound) {
			return res, fmt.Errorf("remove label %q from #%d: %w", name, is.Number, err)
		}
		res.Changes = append(res.Changes, "-"+name)
	}

	for _, r := range d.Reverts {
		s.log.Info("change by a person reverted", "issue", is.Number, "label", r.Label, "actor", r.Actor, "restored", r.Restored)
	}

	moved, err := s.placeCard(ctx, snap, is, d)
	if err != nil {
		return res, err
	}
	if moved != "" {
		res.Changes = append(res.Changes, moved)
	}
	if len(d.Notes) > 0 && (notify || len(res.Changes) > 0) {
		if _, err := s.t.Comment(ctx, is.Number, comment(d.Notes)); err != nil {
			return res, fmt.Errorf("comment on #%d: %w", is.Number, err)
		}
	}
	var answer *nextactions.Answer
	if needsYou {
		answer = s.settleNeedsYou(ctx, is.Number, d)
	}
	s.syncNextActions(ctx, is.Number, d, answer, !needsYou)
	return res, nil
}

// settleNeedsYou brings the label needs/you in line with the state the sync settled on. It reads the issue
// again, since the sync may have changed its labels. The label is not in Result.Changes, which can make the
// sync post a comment. It returns the answer it used, from which the block is built: an unread one when the
// issue cannot be read (EC-1 of #821).
func (s *Service) settleNeedsYou(ctx context.Context, number int64, d Decision) *nextactions.Answer {
	w, ok := s.cat.Get(d.Workflow)
	if !ok {
		return nil
	}
	is, err := s.t.GetIssue(ctx, number)
	if err != nil {
		s.log.Warn("cannot read the ticket for the label", "issue", number, "label", nextactions.LabelNeedsYou, "error", err)
		return &nextactions.Answer{Unread: fmt.Errorf("get issue #%d: %w", number, err)}
	}
	return nextactions.NeedsYou{T: s.t, Facts: s.Facts, Log: s.log}.Settle(ctx, is, w, d.State)
}

// syncNextActions brings the "Next possible actions" block of the description up to date with the
// state the sync settled on. It reads the issue right before writing, so a human's edit saved before
// that read is kept, and it writes only when the block changed. A problem with the description is
// logged and never fails the sync: the next sync or reconcile tries again. answer is the one the label
// needs/you follows. leaveReview leaves alone the block of a ticket in review that is built from that answer,
// which the last step of the reconcile writes, so that it is written once.
func (s *Service) syncNextActions(ctx context.Context, number int64, d Decision, answer *nextactions.Answer, leaveReview bool) {
	w, ok := s.cat.Get(d.Workflow)
	if !ok {
		return
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	var read *nextactions.Ticket
	wrote, err := nextactions.Update(ctx, s.t, number, func(is forge.Issue) (string, bool) {
		if leaveReview && nextactions.RestsInReview(is, w, d.State) {
			return "", false
		}
		t := nextactions.Ticket{Workflow: w, State: d.State, Newest: nextactions.Newest(s.cat, s.proj.Enabled, w), Open: is.Open, Labels: is.Labels, Plans: s.Plans}
		nextactions.FillBlocked(ctx, s.t, &t, number, s.log)
		if err := nextactions.FillReviewStop(ctx, s.t, &t, number, s.Bot); err != nil {
			s.log.Warn("cannot read the review stop for the next-actions block", "issue", number, "error", err)
		}
		if s.Autonomy != nil && is.Open {
			if a, err := s.Autonomy(ctx, number); err != nil {
				s.log.Warn("cannot read the involvement level for the next-actions block", "issue", number, "error", err)
			} else {
				t.Autonomy = &a
			}
		}
		if s.Approval != nil && t.ListsApprove() {
			if a, err := s.Approval(ctx, is); err != nil {
				s.log.Warn("cannot route the approval for the next-actions block", "issue", number, "error", err)
			} else {
				t.Approval = &a
			}
		}
		if !is.Open {
			// A closed ticket lists the CI changes its merged pull requests left waiting. When they
			// cannot be read, its block and theirs are left as they are (NFR-4 of #499).
			waiting, err := s.pulls().Waiting(ctx, number)
			if err != nil {
				s.log.Error("cannot read the CI handoffs for the next-actions block", "issue", number, "error", err)
				return "", false
			}
			t.Waiting = waiting
		}
		if answer != nil {
			dated := answer.Dated(is.Body, now)
			t.Answer = &dated
		}
		read = &t
		return nextactions.BuildDescription(t, is.Body), true
	})
	switch {
	case errors.Is(err, nextactions.ErrMarkers):
		s.log.Warn("the description has unbalanced or repeated next-actions markers; fix them by hand", "issue", number)
	case err != nil:
		s.log.Error("cannot update the next-actions block", "issue", number, "error", err)
	case wrote:
		s.log.Info("next actions updated", "issue", number, "state", d.State.ID)
	}
	if read != nil {
		s.pulls().Sync(ctx, number, *read)
	}
}

// pulls is the writer of the block of pull requests; one per run, so the reconcile lists the pull
// requests once.
func (s *Service) pulls() *nextactions.Pulls {
	if s.pullBlocks == nil {
		s.pullBlocks = &nextactions.Pulls{T: s.t, Bot: s.Bot, Log: s.log, Rules: s.proj.OptInTests}
	}
	return s.pullBlocks
}

func (s *Service) placeCard(ctx context.Context, snap *snapshot, is forge.Issue, d Decision) (string, error) {
	if s.b == nil {
		return "", nil
	}
	var spec BoardSpec
	for _, b := range BoardSpecs(s.cat, s.proj) {
		if b.Title == d.Board {
			spec = b
		}
	}
	if spec.Title == "" { // the board of a workflow that is no longer enabled
		w, _ := s.cat.Get(d.Workflow)
		spec = BoardSpec{Title: w.Board}
		for _, st := range w.States {
			spec.Columns = append(spec.Columns, st.Column)
		}
	}
	// A ticket migrated to a version newer than the enabled one may sit in a column the board's
	// spec does not have: create that column too.
	if !contains(spec.Columns, d.State.Column) {
		spec.Columns = append(append([]string(nil), spec.Columns...), d.State.Column)
	}
	board, err := s.ensureBoard(ctx, snap, spec)
	if err != nil {
		return "", err
	}
	target := board.Column(d.State.Column)
	if target == nil {
		return "", fmt.Errorf("board %q has no column %q", board.Title, d.State.Column)
	}
	cur, onBoard := snap.cards[is.Number]
	switch {
	case onBoard && cur.boardID == board.ID && cur.columnID == target.ID:
		return "", nil
	case onBoard && cur.boardID == board.ID:
		if err := s.b.MoveIssue(ctx, board.ID, is.Number, target.ID); err != nil {
			return "", fmt.Errorf("move #%d to %q: %w", is.Number, target.Title, err)
		}
	default:
		if onBoard {
			if err := s.b.RemoveFromColumn(ctx, cur.boardID, cur.columnID, is.Number); err != nil && !errors.Is(err, forge.ErrNotFound) {
				return "", fmt.Errorf("remove #%d from its old board: %w", is.Number, err)
			}
		}
		if err := s.b.AddToColumn(ctx, board.ID, target.ID, is.Number); err != nil {
			return "", fmt.Errorf("add #%d to %q: %w", is.Number, target.Title, err)
		}
	}
	snap.cards[is.Number] = card{boardID: board.ID, columnID: target.ID}
	return "card → " + board.Title + "/" + target.Title, nil
}

// Reconcile syncs labels, boards, every open issue and the issues closed since the given time. It
// repairs missed events and cards moved by hand. Errors on single issues are logged and counted.
func (s *Service) Reconcile(ctx context.Context, closedSince time.Time) (synced, failed int, err error) {
	if err := s.SyncLabels(ctx); err != nil {
		return 0, 0, err
	}
	if err := s.SyncBoards(ctx); err != nil {
		return 0, 0, err
	}
	open, err := s.t.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		return 0, 0, fmt.Errorf("list open issues: %w", err)
	}
	closed, err := s.t.ListIssues(ctx, forge.ListFilter{Open: false, Since: closedSince})
	if err != nil {
		return 0, 0, fmt.Errorf("list closed issues: %w", err)
	}
	for _, is := range append(open, closed...) {
		res, err := s.syncIssue(ctx, is, "", false, false)
		if err != nil {
			failed++
			s.log.Error("sync failed", "issue", is.Number, "error", err)
			continue
		}
		synced++
		if len(res.Changes) > 0 {
			s.log.Info("issue synced", "issue", is.Number, "changes", strings.Join(res.Changes, " "))
		}
	}
	return synced, failed, nil
}

func comment(notes []string) string {
	return "**ai-harness**\n\n- " + strings.Join(notes, "\n- ")
}

// --- board snapshot -------------------------------------------------------------------------

type card struct{ boardID, columnID string }

type snapshot struct {
	boards []forge.Board
	cards  map[int64]card // issue number -> position, on harness boards only
}

func (s *snapshot) board(title string) *forge.Board {
	for i := range s.boards {
		if s.boards[i].Title == title {
			return &s.boards[i]
		}
	}
	return nil
}

func (s *snapshot) locate(number int64) *Location {
	c, ok := s.cards[number]
	if !ok {
		return nil
	}
	for _, b := range s.boards {
		if b.ID != c.boardID {
			continue
		}
		for _, col := range b.Columns {
			if col.ID == c.columnID {
				return &Location{Board: b.Title, Column: col.Title}
			}
		}
	}
	return nil
}

// snapshot reads where the issues' cards are, once per run. Without boards it is empty.
func (s *Service) snapshot(ctx context.Context) (*snapshot, error) {
	if s.snap != nil {
		return s.snap, nil
	}
	if s.b == nil {
		s.snap = &snapshot{cards: map[int64]card{}}
		return s.snap, nil
	}
	boards, err := s.b.ListBoards(ctx)
	if err != nil {
		return nil, fmt.Errorf("list boards: %w", err)
	}
	managed := map[string]bool{}
	for _, w := range s.cat.All() {
		managed[w.Board] = true
	}
	snap := &snapshot{cards: map[int64]card{}}
	for _, b := range boards {
		if !managed[b.Title] {
			continue // never touch boards the harness does not own
		}
		snap.boards = append(snap.boards, b)
		for _, col := range b.Columns {
			ids, err := s.b.ColumnIssues(ctx, b.ID, col.ID)
			if err != nil {
				return nil, fmt.Errorf("list issues of %q/%q: %w", b.Title, col.Title, err)
			}
			for _, id := range ids {
				snap.cards[id] = card{boardID: b.ID, columnID: col.ID}
			}
		}
	}
	s.snap = snap
	return snap, nil
}
