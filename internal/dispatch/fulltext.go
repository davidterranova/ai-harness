package dispatch

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// staleTextAge is how old a full-text directory must be before a later run removes it as left behind
// by a job that was lost or killed before it could (NFR-3). A run's own directory is changed each time
// it writes a text, and no job runs this long (the agents job stops at 55 minutes), so a run never
// removes one still in use (EC-6). A job whose own limit is longer keeps its directory: see staleAge.
const staleTextAge = 24 * time.Hour

// staleAge is the age past which sweep removes a full-text directory: staleTextAge, or the job's own
// time limit when that is longer, so that no live job's directory is ever old enough to go (EC-6).
func (s *Service) staleAge() time.Duration {
	return max(staleTextAge, s.JobTimeout)
}

// runTexts is the run scope of the full texts of the cut parts of its tasks (#466, A-6): one directory
// for every call of the run, made on the first text it needs, and removed once when the run returns,
// whatever the outcome (FR-7). A text already written keeps its file and its path, so a resumed
// session's notes stay true (EC-5). The challenger may run inside a state run, hence the mutex.
type runTexts struct {
	s *Service

	mu      sync.Mutex
	d       agent.TextDir
	written map[string]string
}

type textsKey struct{}

// openTexts returns ctx with a run scope of full texts, and the function that removes its directory,
// which the caller defers. Within a run that has one, it returns ctx as it is and a function that does
// nothing: the outer run owns the files.
func (s *Service) openTexts(ctx context.Context) (context.Context, func()) {
	if _, ok := ctx.Value(textsKey{}).(*runTexts); ok {
		return ctx, func() {}
	}
	rt := &runTexts{s: s, written: map[string]string{}}
	return context.WithValue(ctx, textsKey{}, rt), rt.remove
}

// OpenTexts is openTexts for a caller outside the package that runs a request built here once
// ReplayRequest has returned (the eval): it defers the function after the run.
func (s *Service) OpenTexts(ctx context.Context) (context.Context, func()) {
	return s.openTexts(ctx)
}

// textsOf is the run scope of ctx; nil outside a run.
func textsOf(ctx context.Context) *runTexts {
	rt, _ := ctx.Value(textsKey{}).(*runTexts)
	return rt
}

// tempDir is where the run's full texts go: Service.TempDir, else the system's temporary directory.
func (s *Service) tempDir() string {
	if s.TempDir != "" {
		return s.TempDir
	}
	return os.TempDir()
}

// dir is the scope's directory, made on first use. Before making it, it removes the directories that
// runs of lost jobs left behind (sweep).
func (rt *runTexts) dir() (string, error) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rt.d.Path() != "" {
		return rt.d.Path(), nil
	}
	rt.sweep()
	d, err := agent.NewTextDir(rt.s.tempDir(), rt.s.Dir)
	if err != nil {
		return "", err
	}
	rt.d = d
	return d.Path(), nil
}

// sweep removes the full-text directories older than staleAge: what a job that was lost or killed
// before its run returned left behind. A failure is logged: it does not stop this run.
func (rt *runTexts) sweep() {
	removed, err := agent.SweepTextDirs(rt.s.tempDir(), rt.s.Dir, rt.s.now().Add(-rt.s.staleAge()))
	for _, d := range removed {
		rt.s.Log.Info("removed stale full texts", "dir", d)
	}
	if err != nil {
		rt.s.Log.Warn("remove stale full texts", "error", err)
	}
}

// path is the scope's directory, empty when no text was written yet.
func (rt *runTexts) path() string {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.d.Path()
}

// write writes the texts that are not in the directory yet. A text that cannot be written is a
// *textWriteError naming its part: the agent must not start (A-4).
func (rt *runTexts) write(texts []fullText) error {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	for _, t := range texts {
		if _, ok := rt.written[t.name]; ok {
			continue
		}
		if rt.d.Path() == "" {
			return &textWriteError{part: t.part, err: fmt.Errorf("the run has no directory of full texts")}
		}
		path, err := rt.d.Write(t.name, t.text)
		if err != nil {
			return &textWriteError{part: t.part, err: err}
		}
		rt.written[t.name] = path
	}
	return nil
}

// remove deletes the scope's directory and its files. A failure is logged: the files lie outside the
// checkout, readable by their owner only, and a later run sweeps them.
func (rt *runTexts) remove() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if err := rt.d.Remove(); err != nil {
		rt.s.Log.Warn("remove the full texts", "dir", rt.d.Path(), "error", err)
	}
	rt.d, rt.written = agent.TextDir{}, map[string]string{}
}

// fitIn fits t to taskLimit with the full texts of ctx's run scope, and writes the texts of its cut
// parts before it returns (FR-4). Outside a run it fits with no file.
func fitIn(ctx context.Context, t task) (fitted, error) {
	rt := textsOf(ctx)
	if rt == nil {
		return t.fitWith(taskLimit, nil)
	}
	f, err := t.fitWith(taskLimit, rt)
	if err != nil {
		return f, err
	}
	return f, rt.write(f.texts)
}
