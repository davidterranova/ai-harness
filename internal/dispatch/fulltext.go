package dispatch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// staleTextAge is how old a full-text directory must be before a later run removes it as left behind
// by a job that was lost or killed before it could (NFR-3). A run's own directory is changed each time
// it writes a text, and few jobs run this long (the agents job stops at 55 minutes, unless the
// repository sets runners.agent.timeout), so a run never removes one still in use (EC-6). A job whose
// own limit is longer keeps its directory: see staleAge.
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
//
// sessions records the full texts each session relies on (#548, TD-2): a resumed call's task cuts
// nothing, so this record alone knows which files it needs.
type runTexts struct {
	s *Service

	mu       sync.Mutex
	d        agent.TextDir
	written  map[string]string
	sessions map[string][]agent.TextFile

	// attached is what became of each attachment of the run's tasks, by URL (withAttachments); attMu
	// guards it, held during a download, so two calls never fetch the same file.
	attMu    sync.Mutex
	attached map[string]attached
}

type textsKey struct{}

// openTexts returns ctx with a run scope of full texts, and the function that removes its directory,
// which the caller defers. Within a run that has one, it returns ctx as it is and a function that does
// nothing: the outer run owns the files.
func (s *Service) openTexts(ctx context.Context) (context.Context, func()) {
	if _, ok := ctx.Value(textsKey{}).(*runTexts); ok {
		return ctx, func() {}
	}
	rt := &runTexts{s: s, written: map[string]string{}, sessions: map[string][]agent.TextFile{}, attached: map[string]attached{}}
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

// write writes the texts that are not in the directory yet, and returns the file of each text, written
// now or before. A text that cannot be written is a *textWriteError naming its part: the agent must not
// start (A-4).
func (rt *runTexts) write(texts []fullText) ([]agent.TextFile, error) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	var files []agent.TextFile
	for _, t := range texts {
		path, ok := rt.written[t.name]
		if !ok {
			if rt.d.Path() == "" {
				return nil, &textWriteError{part: t.part, err: fmt.Errorf("the run has no directory of full texts")}
			}
			var err error
			if path, err = rt.d.Write(t.name, t.text); err != nil {
				return nil, &textWriteError{part: t.part, err: err}
			}
			rt.written[t.name] = path
		}
		files = append(files, agent.TextFile{Part: t.part, Path: path})
	}
	return files, nil
}

// writeFile writes data to the file name of the directory, which dir made, and returns its path.
func (rt *runTexts) writeFile(name string, data []byte) (string, error) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.d.Write(name, string(data))
}

// record keeps files as what session relies on, with what it relied on before (TD-2): a turn-limit
// resume goes on in the same session, which keeps the union. An empty session records nothing. Safe on
// a nil scope.
func (rt *runTexts) record(session string, files []agent.TextFile) {
	if rt == nil || session == "" || len(files) == 0 {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.sessions[session] = unionTexts(rt.sessions[session], files)
}

// of is the full texts session relies on; nothing for a session the scope does not know, or on a nil
// scope.
func (rt *runTexts) of(session string) []agent.TextFile {
	if rt == nil || session == "" {
		return nil
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return slices.Clone(rt.sessions[session])
}

// unionTexts is a followed by the files of b it lacks, by path.
func unionTexts(a, b []agent.TextFile) []agent.TextFile {
	out := slices.Clone(a)
	for _, f := range b {
		if !slices.ContainsFunc(out, func(g agent.TextFile) bool { return g.Path == f.Path }) {
			out = append(out, f)
		}
	}
	return out
}

// remove deletes the scope's directory and its files. A failure is logged: the files lie outside the
// checkout, readable by their owner only, and a later run sweeps them.
func (rt *runTexts) remove() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if err := rt.d.Remove(); err != nil {
		rt.s.Log.Warn("remove the full texts", "dir", rt.d.Path(), "error", err)
	}
	rt.d, rt.written, rt.sessions = agent.TextDir{}, map[string]string{}, map[string][]agent.TextFile{}
}

// fitIn fits t to taskLimit with the full texts of ctx's run scope, and writes the texts of its cut
// parts before it returns (FR-4); the result's files are those texts' files. Outside a run it fits with
// no file.
func fitIn(ctx context.Context, t task) (fitted, error) {
	rt := textsOf(ctx)
	if rt == nil {
		return t.fitWith(taskLimit, nil)
	}
	f, err := t.fitWith(taskLimit, rt)
	if err != nil {
		return f, err
	}
	f.files, err = rt.write(f.texts)
	return f, err
}

// checkTexts checks, before an agent call of req, that each full text in files can be read (#548,
// TD-3): by the engine at its path (FR-3), then, when the job has a sandbox, inside it (TextProbe,
// FR-4). With no file, nothing runs (NFR-3). A file that cannot be read is a *textReadError naming its
// part and path, logged once at error level (NFR-2).
func (s *Service) checkTexts(ctx context.Context, issue int64, req agent.Request, files []agent.TextFile) error {
	if len(files) == 0 {
		return nil
	}
	err := s.readTexts(ctx, req, files)
	var tr *textReadError
	if errors.As(err, &tr) {
		s.Log.Error("full text cannot be read; the agent does not start", "issue", issue, "agent", req.Agent.Name, "part", tr.part, "path", tr.path, "error", tr.err)
	}
	return err
}

// readTexts is checkTexts without the log.
func (s *Service) readTexts(ctx context.Context, req agent.Request, files []agent.TextFile) error {
	for _, f := range files {
		if err := agent.CheckTextFile(f.Path); err != nil {
			return &textReadError{part: f.Part, path: f.Path, err: err}
		}
	}
	if s.TextProbe == nil {
		return nil // the call runs without the job's sandbox (EC-5)
	}
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = f.Path
	}
	ctx, cancel := s.withDeadline(ctx)
	defer cancel()
	unreadable, err := s.TextProbe(ctx, req, paths)
	switch {
	case err != nil:
		return &textReadError{part: files[0].Part, path: files[0].Path, err: fmt.Errorf("the sandbox probe failed: %w", err)}
	case unreadable != "":
		i := slices.IndexFunc(files, func(g agent.TextFile) bool { return g.Path == unreadable })
		if i < 0 {
			return &textReadError{part: files[0].Part, path: files[0].Path, err: fmt.Errorf("the sandbox probe answered with %s, a path it was not asked about", unreadable)}
		}
		return &textReadError{part: files[i].Part, path: unreadable, err: errors.New("it cannot be read inside the job's sandbox")}
	}
	return nil
}
