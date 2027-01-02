package digest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/stats"
)

// LearnReposVar is the variable that lists the sources: the other repositories the retro learns from, as
// owner/name, separated by commas (#840). The list is the operator's: nothing in this repository holds it.
const LearnReposVar = "HARNESS_LEARN_REPOS"

// LearnRepo is an entry of LearnReposVar. One that is not Valid, of the form owner/name, is never opened:
// the adapters write the name into the address of their requests as it is.
type LearnRepo struct {
	Name  string
	Valid bool
}

var learnRepoRe = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

// ParseLearnRepos reads the value of LearnReposVar: each repository once, as first written, whatever the
// letter case, without own, the repository the digest runs in. set tells that the value lists an entry,
// own included.
func ParseLearnRepos(value, own string) (repos []LearnRepo, set bool) {
	seen := map[string]bool{strings.ToLower(own): true}
	for _, entry := range strings.Split(value, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		set = true
		key := strings.ToLower(entry)
		if seen[key] {
			continue
		}
		seen[key] = true
		repos = append(repos, LearnRepo{Name: entry, Valid: validRepo(entry)})
	}
	return repos, set
}

func validRepo(name string) bool {
	if !learnRepoRe.MatchString(name) {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if part == "." || part == ".." {
			return false
		}
	}
	return true
}

// The reasons of a source not read that no platform gives.
var (
	errLearnRepoForm = errors.New("not of the form owner/name")
	errReadingTime   = errors.New("the time to read it ran out")
)

// SourceReader reads the evidence of the sources, one after the other (#840). It never writes: a source
// is a stats.Source, which only reads (TD-1).
type SourceReader struct {
	// Open gives a source by its name. It is called only when there is time to read it.
	Open func(repo string) (stats.Source, error)
	// Causes group the problem lines, and Fixes is the repository the digest runs in, where the state of
	// their fixes is read.
	Causes         KnownCauses
	Fixes          stats.Source
	Bot, ServerURL string
	From, To       time.Time // the digest's period
	End            time.Time // when the reading stops, for all the sources
	Now            func() time.Time
	Log            *slog.Logger
}

// Read reads the sources in the order of the list. Each has an equal share of the time left among the
// valid ones not yet read (A-6), so that a slow one leaves time for the next. One that cannot be read
// whole gives no evidence: it is logged, and listed with the reason (EC-4).
func (r SourceReader) Read(ctx context.Context, repos []LearnRepo) *dispatch.RetroSources {
	waiting := 0
	for _, repo := range repos {
		if repo.Valid {
			waiting++
		}
	}
	out := &dispatch.RetroSources{}
	for _, repo := range repos {
		var src dispatch.RetroSource
		err := errLearnRepoForm
		if repo.Valid {
			src, err = r.share(ctx, repo.Name, r.End.Sub(r.Now())/time.Duration(waiting))
			waiting--
		}
		if err != nil {
			r.Log.Warn("source repository not read: the retro does without it", "repository", repo.Name, "error", err)
			out.Unread = append(out.Unread, dispatch.RetroUnread{Name: repo.Name, Reason: err.Error()})
			continue
		}
		out.Read = append(out.Read, src)
	}
	return out
}

// share reads a source within the time it has; without any, it sends no request.
func (r SourceReader) share(ctx context.Context, name string, has time.Duration) (dispatch.RetroSource, error) {
	if has <= 0 {
		return dispatch.RetroSource{}, errReadingTime
	}
	sctx, cancel := context.WithTimeout(ctx, has)
	defer cancel()
	src, err := r.evidence(sctx, name)
	// The context tells, not the error: the platform's client has a timeout of its own, which looks the same.
	if err != nil && sctx.Err() != nil && ctx.Err() == nil {
		err = fmt.Errorf("%w (it had %s)", errReadingTime, has.Round(time.Second))
	}
	return src, err
}

// evidence reads the evidence of a source by the rules of the digest's own (Collect).
func (r SourceReader) evidence(ctx context.Context, name string) (dispatch.RetroSource, error) {
	opened, err := r.Open(name)
	if err != nil {
		return dispatch.RetroSource{}, err
	}
	src := &commentsOnce{Source: opened, since: map[int64][]forge.Comment{}}
	log := r.Log.With("repository", name)
	tickets, err := stats.Collect(ctx, src, r.Bot, nil, r.From, log)
	if err != nil {
		return dispatch.RetroSource{}, err
	}
	comments, err := src.CommentsSince(ctx, r.From)
	if err != nil {
		return dispatch.RetroSource{}, fmt.Errorf("list comments since %s: %w", r.From.UTC().Format(time.RFC3339), err)
	}
	return retroSource(name, failures(tickets, comments, r.From, r.To), fixComments(comments, r.Bot, r.From, r.To),
		collectProblems(ctx, r.Fixes, tickets, r.Causes, r.From, r.To, log), r.ServerURL), nil
}

// commentsOnce is a source whose comments of the period, which the runs and the `/ai fix` comments are
// both read from, are listed once. Cache does more, but takes a repository that can be written to.
type commentsOnce struct {
	stats.Source
	since map[int64][]forge.Comment
}

func (c *commentsOnce) CommentsSince(ctx context.Context, since time.Time) ([]forge.Comment, error) {
	return once(c.since, since.UnixNano(), func() ([]forge.Comment, error) { return c.Source.CommentsSince(ctx, since) })
}
