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

// wholeSuffix ends the name of a file that writeWhole has not finished.
const wholeSuffix = ".tmp"

// writeWhole writes v to the file path, which gets its name, in the place of an earlier file, once it is
// whole: what the runner, a shell prefix and a Stop hook leave for each other is never read in part.
func writeWhole(path string, v any) error {
	tmp := path + wholeSuffix
	err := writeJSON(tmp, v)
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// watchEvery is how often a call's watch looks for new stop records and at the silence.
const watchEvery = time.Second

// callWatch follows a call while its CLI runs: it logs each command a shell prefix stopped (TD-3 of #808),
// counts the silence of the stream (TD-4), keeps the last tool call (TD-5) and follows the job's memory
// (memoryWatch). A nil watch notes nothing of the stream.
type callWatch struct {
	// dir is the call's directory, which holds the stop records; empty for a call without a shell prefix.
	dir     string
	log     *slog.Logger
	silence silence
	// memory is nil when the job's memory limit is not known, and for a call without a shell prefix; it is
	// read every memoryEvery.
	memory      *memoryWatch
	memoryEvery time.Duration
	// seen are the records already logged. Only logStops uses it, never at the same time as another.
	seen map[string]bool
	// lockWarned is whether the log says that the Stop hook's lock cannot be read: once per call, not at
	// every look. Only checkSilence uses it.
	lockWarned bool

	mu sync.Mutex
	// commands are the Bash commands of the stream, as the agent wrote them. Those of ended calls stay: a
	// background command's call ends at once, and a stopped one's may end before its record is read.
	commands []string
	// last is the last tool call started, nil before one, and lastID its id.
	last   *ToolCall
	lastID string
}

// newCallWatch is the watch of the call whose files are h, nil when it has none, with the silence limit
// limit on the clock now. mem is nil when the job's memory is not watched. log carries the issue and the
// agent; nil discards.
func newCallWatch(h *hookFiles, mem *MemoryWatch, log *slog.Logger, limit time.Duration, now func() time.Time) *callWatch {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	w := &callWatch{log: log, seen: map[string]bool{}, silence: silence{limit: limit, now: now}}
	if h != nil && h.prefix != "" {
		w.dir = h.dir
		if w.memory = newMemoryWatch(mem, h.dir, log); w.memory != nil {
			w.memoryEvery = cmp.Or(mem.Every, DefaultMemorySample)
		}
	}
	if h != nil && h.hook {
		w.silence.lock = filepath.Join(h.dir, hookLockFile)
	}
	return w
}

// start follows the call until stop is called, which logs the last records once the CLI has exited: it
// looks for new records and at the silence every watchEvery, and reads the job's memory every memoryEvery.
// At the silence limit it calls stall, once, with the length of the silence.
func (w *callWatch) start(stall func(length time.Duration)) (stop func()) {
	w.silence.restart()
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
				if stall != nil && w.checkSilence(stall) {
					stall = nil
				}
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

// checkSilence calls stall when the silence has reached the limit, and tells whether it did.
func (w *callWatch) checkSilence(stall func(length time.Duration)) bool {
	length, over, err := w.silence.over()
	if err != nil && !w.lockWarned {
		w.lockWarned = true
		w.log.Warn("the stop hook's lock cannot be read: its time counts as silence", "error", err)
	}
	if over {
		stall(length)
	}
	return over
}

// event notes an event of the stream, which ends the silence.
func (w *callWatch) event() {
	if w != nil {
		w.silence.restart()
	}
}

// started notes that the tool call id of the stream started; call is its summary.
func (w *callWatch) started(id, call string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.last, w.lastID = &ToolCall{Summary: call}, id
}

// ended notes that the result of the tool call id came.
func (w *callWatch) ended(id string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.last != nil && id != "" && id == w.lastID {
		w.last.Ended = true
	}
}

// lastTool is the last tool call started, nil for none.
func (w *callWatch) lastTool() *ToolCall {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.last == nil {
		return nil
	}
	last := *w.last
	return &last
}

// stalled logs that the silence of this length ended the call of agent name, and returns its error.
func (w *callWatch) stalled(name string, length time.Duration) *StalledError {
	err := &StalledError{Agent: name, Silence: length, Last: w.lastTool()}
	call, ended := "none", false
	if err.Last != nil {
		call, ended = err.Last.Summary, err.Last.Ended
	}
	w.log.Warn("agent call stalled", "silence", length.Round(time.Second).String(), "limit", w.silence.limit.String(),
		"last_tool", call, "last_tool_ended", ended)
	return err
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
	if w.dir == "" {
		return
	}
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
