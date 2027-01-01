package agent

import (
	"cmp"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/jobmem"
)

// DefaultCommandTimeout is how long an agent's Bash command may run in a repository that sets no
// limits.command_timeout (#812).
const DefaultCommandTimeout = 10 * time.Minute

const (
	// cliBashMaxTimeout is the CLI's own maximum for a foreground command.
	cliBashMaxTimeout = 10 * time.Minute
	// bashMaxTimeoutVar raises it, in milliseconds.
	bashMaxTimeoutVar = "BASH_MAX_TIMEOUT_MS"
	// commandStopMargin is how much longer than the command limit the CLI waits at the least, so that the
	// engine's stop, and the reason it gives, come first.
	commandStopMargin = time.Minute
)

// bashMaxTimeout is the CLI's maximum for a foreground command in a call whose commands have limit.
func bashMaxTimeout(limit time.Duration) time.Duration {
	return max(cliBashMaxTimeout, limit+commandStopMargin)
}

const (
	// StopReasonTime is the reason of a command stopped at the command time limit.
	StopReasonTime = "time"
	// StopReasonMemory is the reason of a command stopped because the job's memory was exhausted (#815).
	StopReasonMemory = "memory"
)

// CommandStop is the record a shell prefix leaves of a command it stopped (#812), for the runner to log:
// the prefix's own output goes to the agent, and it does not know the ticket.
type CommandStop struct {
	// Command is the command as the CLI passed it to the prefix.
	Command string `json:"command"`
	// Reason is why it was stopped (StopReasonTime, StopReasonMemory).
	Reason string `json:"reason"`
	// Limit is the time limit it reached, with StopReasonTime.
	Limit time.Duration `json:"limit,omitempty"`
	// Memory is the job's memory limit and the memory in use, with StopReasonMemory.
	Memory MemoryStopRequest `json:"memory,omitzero"`
}

// The name of a stop record in the call's directory is stopRecordPrefix, a random part, stopRecordSuffix.
const (
	stopRecordPrefix = "command-stop-"
	stopRecordSuffix = ".json"
)

// WriteCommandStop leaves the record s in dir, the call's directory, which the sandbox cannot write.
func WriteCommandStop(dir string, s CommandStop) error {
	if err := writeWhole(filepath.Join(dir, stopRecordPrefix+rand.Text()+stopRecordSuffix), s); err != nil {
		return fmt.Errorf("write the record of a stopped command: %w", err)
	}
	return nil
}

// writeWhole writes v to the new file path, which gets its name once it is whole: what the runner and a
// shell prefix leave for each other is never read in part.
func writeWhole(path string, v any) error {
	tmp := path + ".tmp"
	err := writeJSON(tmp, v)
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// watchEvery is how often a call's watch looks for new stop records.
const watchEvery = time.Second

// callWatch follows a call in the job's sandbox while its CLI runs, and logs each command a shell prefix
// stopped (TD-3 of #808). It also follows the job's memory (memoryWatch). A nil watch does nothing: a call
// without a sandbox has no prefix.
type callWatch struct {
	dir string
	log *slog.Logger
	// memory is nil when the job's memory limit is not known; it is read every memoryEvery.
	memory      *memoryWatch
	memoryEvery time.Duration
	// seen are the records already logged. Only logStops uses it, never at the same time as another.
	seen map[string]bool

	mu sync.Mutex
	// commands are the Bash commands of the stream, as the agent wrote them. Those of ended calls stay: a
	// background command's call ends at once, and a stopped one's may end before its record is read.
	commands []string
}

// newCallWatch is the watch of the call whose files are h, nil when the call has no shell prefix. mem is
// nil when the job's memory is not watched. log carries the issue and the agent; nil discards.
func newCallWatch(h *hookFiles, mem *MemoryWatch, log *slog.Logger) *callWatch {
	if h == nil || h.prefix == "" {
		return nil
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	w := &callWatch{dir: h.dir, log: log, seen: map[string]bool{}}
	if w.memory = newMemoryWatch(mem, h.dir, log); w.memory != nil {
		w.memoryEvery = cmp.Or(mem.Every, DefaultMemorySample)
	}
	return w
}

// start logs new records every watchEvery, and reads the job's memory every memoryEvery, until stop is
// called, which logs the last records once the CLI has exited.
func (w *callWatch) start() (stop func()) {
	if w == nil {
		return func() {}
	}
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(watchEvery)
		defer tick.Stop()
		var memory <-chan time.Time // nil, so never ready, when the memory is not watched
		if w.memory != nil {
			t := time.NewTicker(w.memoryEvery)
			defer t.Stop()
			memory = t.C
		}
		for {
			select {
			case <-quit:
				return
			case <-tick.C:
				w.logStops()
			case <-memory:
				w.memory.sample(time.Now())
			}
		}
	}()
	return func() {
		close(quit)
		<-done
		w.logStops()
	}
}

// ran notes a Bash command of the stream.
func (w *callWatch) ran(command string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.commands = append(w.commands, command)
}

// logStops writes one log entry for each stop record not logged yet.
func (w *callWatch) logStops() {
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		w.log.Warn("the records of stopped commands cannot be read", "error", err)
		return
	}
	for _, e := range entries {
		name := e.Name()
		if w.seen[name] || !strings.HasPrefix(name, stopRecordPrefix) || !strings.HasSuffix(name, stopRecordSuffix) {
			continue
		}
		w.seen[name] = true
		s, err := readCommandStop(filepath.Join(w.dir, name))
		if err != nil {
			w.log.Warn("the record of a stopped command cannot be read", "error", err)
			continue
		}
		limit := []any{"limit", s.Limit.String()}
		if s.Reason == StopReasonMemory {
			limit = []any{"limit", jobmem.MiB(s.Memory.Limit), "used", jobmem.MiB(s.Memory.Used)}
		}
		w.log.With("reason", s.Reason).With(limit...).Warn("agent command stopped", "command", clip(w.asWritten(s.Command), summaryLen))
	}
}

func readCommandStop(path string) (CommandStop, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return CommandStop{}, err
	}
	var s CommandStop
	if err := json.Unmarshal(b, &s); err != nil {
		return CommandStop{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return s, nil
}

// asWritten is the command of the stream that received holds, the longest one when several match: the CLI
// wraps the agent's command, quoted, in one of its own before the prefix gets it. Without a match, it is
// received itself.
func (w *callWatch) asWritten(received string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	in, best, size := unquoted(received), received, 0
	for _, c := range w.commands {
		if u := unquoted(c); len(u) > size && strings.Contains(in, u) {
			best, size = c, len(u)
		}
	}
	return best
}

// unquoted is s without quotes, backslashes and white space, so that a command compares equal however a
// shell quoted it.
func unquoted(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune("'\"\\ \t\r\n", r) {
			return -1
		}
		return r
	}, s)
}
