package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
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

// StopReasonTime is the reason of a command stopped at the command time limit.
const StopReasonTime = "time"

// CommandStop is the record a shell prefix leaves of a command it stopped (#812), for the runner to log:
// the prefix's own output goes to the agent, and it does not know the ticket.
type CommandStop struct {
	// Command is the command as the CLI passed it to the prefix.
	Command string `json:"command"`
	// Reason is why it was stopped (StopReasonTime).
	Reason string `json:"reason"`
	// Limit is the limit it reached.
	Limit time.Duration `json:"limit"`
}

// The name of a stop record in the call's directory is stopRecordPrefix, a random part, stopRecordSuffix.
const (
	stopRecordPrefix = "command-stop-"
	stopRecordSuffix = ".json"
)

// WriteCommandStop leaves the record s in dir, the call's directory, which the sandbox cannot write. The
// record gets its final name once it is whole, so the runner never reads a part of one.
func WriteCommandStop(dir string, s CommandStop) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, stopRecordPrefix+"*.tmp") // mode 0600
	if err != nil {
		return fmt.Errorf("write the record of a stopped command: %w", err)
	}
	_, werr := f.Write(b)
	err = errors.Join(werr, f.Close())
	if err == nil {
		err = os.Rename(f.Name(), strings.TrimSuffix(f.Name(), ".tmp")+stopRecordSuffix)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("write the record of a stopped command: %w", err)
	}
	return nil
}

// watchEvery is how often a call's watch looks for new stop records and at the silence.
const watchEvery = time.Second

// callWatch follows a call while its CLI runs: it logs each command a shell prefix stopped (TD-3 of #808),
// counts the silence of the stream (TD-4) and keeps the last tool call (TD-5). A nil watch notes nothing of
// the stream.
type callWatch struct {
	// dir is the call's directory, which holds the stop records; empty for a call without a shell prefix.
	dir     string
	log     *slog.Logger
	silence silence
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
// limit on the clock now. log carries the issue and the agent; nil discards.
func newCallWatch(h *hookFiles, log *slog.Logger, limit time.Duration, now func() time.Time) *callWatch {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	w := &callWatch{log: log, seen: map[string]bool{}, silence: silence{limit: limit, now: now}}
	if h != nil && h.prefix != "" {
		w.dir = h.dir
	}
	if h != nil && h.hook {
		w.silence.lock = filepath.Join(h.dir, hookLockFile)
	}
	return w
}

// start follows the call until stop is called, which logs the last records once the CLI has exited. At the
// silence limit it calls stall, once, with the length of the silence.
func (w *callWatch) start(stall func(length time.Duration)) (stop func()) {
	w.silence.restart()
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(watchEvery)
		defer tick.Stop()
		for {
			select {
			case <-quit:
				return
			case <-tick.C:
				w.logStops()
				if stall != nil && w.checkSilence(stall) {
					stall = nil
				}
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
		w.log.Warn("agent command stopped", "reason", s.Reason, "limit", s.Limit.String(), "command", clip(w.asWritten(s.Command), summaryLen))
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
