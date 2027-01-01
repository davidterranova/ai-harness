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

// watchEvery is how often a call's watch looks for new stop records.
const watchEvery = time.Second

// callWatch follows a call in the job's sandbox while its CLI runs, and logs each command a shell prefix
// stopped (TD-3 of #808). A nil watch does nothing: a call without a sandbox has no prefix.
type callWatch struct {
	dir string
	log *slog.Logger
	// seen are the records already logged. Only logStops uses it, never at the same time as another.
	seen map[string]bool

	mu sync.Mutex
	// commands are the Bash commands of the stream, as the agent wrote them. Those of ended calls stay: a
	// background command's call ends at once, and a stopped one's may end before its record is read.
	commands []string
}

// newCallWatch is the watch of the call whose files are h, nil when the call has no shell prefix. log
// carries the issue and the agent; nil discards.
func newCallWatch(h *hookFiles, log *slog.Logger) *callWatch {
	if h == nil || h.prefix == "" {
		return nil
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &callWatch{dir: h.dir, log: log, seen: map[string]bool{}}
}

// start logs new records every watchEvery until stop is called, which logs the last ones once the CLI
// has exited.
func (w *callWatch) start() (stop func()) {
	if w == nil {
		return func() {}
	}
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
