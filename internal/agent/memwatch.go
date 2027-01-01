package agent

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/jobmem"
)

const (
	// DefaultMemorySample is how often the job's memory is read during a call (#815).
	DefaultMemorySample = 5 * time.Second
	// DefaultMemoryStop is how long the job's memory is exhausted before a command is stopped.
	DefaultMemoryStop = time.Minute
)

// MemoryWatch has the runner stop an agent's command that exhausts the job's memory (#815).
type MemoryWatch struct {
	// Job is the job's memory, with its limit.
	Job *jobmem.Memory
	// Every is the time between two readings; DefaultMemorySample when zero.
	Every time.Duration
	// After is how long the memory is exhausted, in every reading, before a stop; DefaultMemoryStop when
	// zero.
	After time.Duration
}

// The files of a running command in the call's directory, which the sandbox cannot write: a registration,
// whose name is runningPrefix, a random part and runningSuffix, and the request to stop it, with
// requestSuffix in its place.
const (
	runningPrefix = "command-run-"
	runningSuffix = ".json"
	requestSuffix = ".stop"
)

// RunningCommand is the registration of a command a shell prefix runs, by which the runner finds it and asks
// for its stop (TD-11 of #808).
type RunningCommand struct {
	path string
	// PID is the process of the shell prefix: the command's processes are below it.
	PID int `json:"pid"`
}

// MemoryStopRequest asks a shell prefix to stop its command: the job's memory is exhausted.
type MemoryStopRequest struct {
	// Limit is the job's memory limit, and Used the memory in use, in bytes.
	Limit int64 `json:"limit"`
	Used  int64 `json:"used"`
}

// RegisterCommand registers in dir, the call's directory, the command that the shell prefix pid runs.
func RegisterCommand(dir string, pid int) (*RunningCommand, error) {
	r := &RunningCommand{PID: pid, path: filepath.Join(dir, runningPrefix+rand.Text()+runningSuffix)}
	if err := writeWhole(r.path, r); err != nil {
		return nil, fmt.Errorf("register a command: %w", err)
	}
	return r, nil
}

// request is the path of the request to stop the command.
func (r *RunningCommand) request() string {
	return strings.TrimSuffix(r.path, runningSuffix) + requestSuffix
}

// StopRequest is the runner's request to stop the command, nil when there is none.
func (r *RunningCommand) StopRequest() (*MemoryStopRequest, error) {
	b, err := os.ReadFile(r.request())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the request to stop a command: %w", err)
	}
	var req MemoryStopRequest
	if err := json.Unmarshal(b, &req); err != nil {
		return nil, fmt.Errorf("parse the request to stop a command: %w", err)
	}
	return &req, nil
}

// Done ends the registration: the command has ended. What it cannot remove goes with the call's directory.
func (r *RunningCommand) Done() {
	_ = os.Remove(r.path)
	_ = os.Remove(r.request())
}

// runningCommands are the commands registered in dir. A registration that cannot be read is logged and
// passed over: it must not keep the other commands from being stopped.
func runningCommands(dir string, log *slog.Logger) ([]*RunningCommand, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []*RunningCommand
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), runningPrefix) || !strings.HasSuffix(e.Name(), runningSuffix) {
			continue
		}
		r := &RunningCommand{path: filepath.Join(dir, e.Name())}
		b, err := os.ReadFile(r.path)
		if errors.Is(err, fs.ErrNotExist) {
			continue // it has ended since
		}
		if err == nil {
			err = json.Unmarshal(b, r)
		}
		if err != nil {
			log.Warn("a registered command cannot be read: it is not stopped for the job's memory", "file", e.Name(), "error", err)
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// memoryWatch follows the job's memory during one call and, once it has been exhausted for after, asks for
// the stop of the command of the call that holds the most (TD-10 and TD-11 of #808).
type memoryWatch struct {
	job   *jobmem.Memory
	after time.Duration
	dir   string
	log   *slog.Logger

	// last is the latest reading, at lastAt; lastAt is zero without one.
	last   jobmem.Reading
	lastAt time.Time
	// since is when the exhaustion started; zero when the latest reading shows none.
	since time.Time
	// unread is set while the memory cannot be read, so that it is logged once.
	unread bool
}

// newMemoryWatch is the watch of the call whose files are in dir, nil when the job's limit is not known.
func newMemoryWatch(w *MemoryWatch, dir string, log *slog.Logger) *memoryWatch {
	if w == nil || w.Job == nil {
		return nil
	}
	return &memoryWatch{job: w.Job, after: cmp.Or(w.After, DefaultMemoryStop), dir: dir, log: log}
}

// sample reads the memory at now, and asks for a stop when it is due. One reading without exhaustion, or
// none, starts the count again, and so does a stop.
func (m *memoryWatch) sample(now time.Time) {
	cur, err := m.job.Read()
	if err != nil {
		if !m.unread {
			m.log.Warn("the job's memory cannot be read", "error", err)
		}
		m.unread, m.lastAt, m.since = true, time.Time{}, time.Time{}
		return
	}
	m.unread = false
	last, lastAt := m.last, m.lastAt
	m.last, m.lastAt = cur, now
	switch {
	case lastAt.IsZero() || !m.job.Exhausted(last, cur, now.Sub(lastAt)):
		m.since = time.Time{}
	case m.since.IsZero():
		m.since = now
	case now.Sub(m.since) >= m.after:
		if err := m.stopLargest(cur.Used); err != nil {
			m.log.Warn("no command could be asked to stop, though the job's memory is exhausted", "error", err)
			return // the next reading tries again
		}
		m.since = now // also with no command: one that starts now is not stopped for what came before it
	}
}

// stopLargest asks for the stop of the running command that holds the most memory. A command already asked,
// or whose prefix is gone, is passed over.
func (m *memoryWatch) stopLargest(used int64) error {
	commands, err := runningCommands(m.dir, m.log)
	if err != nil {
		return err
	}
	held := heldBelow(commands)
	var largest *RunningCommand
	for _, c := range commands {
		n, alive := held[c.PID]
		if !alive || (largest != nil && n <= held[largest.PID]) {
			continue
		}
		if _, err := os.Stat(c.request()); err == nil {
			continue
		}
		largest = c
	}
	if largest == nil {
		return nil
	}
	return writeWhole(largest.request(), MemoryStopRequest{Limit: m.job.Limit, Used: used})
}
