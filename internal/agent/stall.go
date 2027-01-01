package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	// minSilenceLimit is how long a call may send no stream event before the engine stops it (#813).
	minSilenceLimit = 12 * time.Minute
	// silenceMargin is how much longer than the command limit that is at the least, so that a command the
	// shell prefix stops never looks like a stall.
	silenceMargin = 2 * time.Minute
)

// silenceLimit is the silence limit of a call whose commands have the limit command.
func silenceLimit(command time.Duration) time.Duration {
	return max(minSilenceLimit, command+silenceMargin)
}

// ToolCall is a tool call of a call's stream, a subagent's included.
type ToolCall struct {
	// Summary is the tool and its command, file or pattern, shortened as in the transcript. The agent wrote
	// it: break the engine's markers in it before posting it.
	Summary string
	// Ended tells that its result came.
	Ended bool
}

// Describe says what the last tool call of a call was; c is nil when none was started. The summary is
// inline code, so that nothing in it acts as Markdown where the text is posted.
func (c *ToolCall) Describe() string {
	if c == nil {
		return "no tool call was started"
	}
	state := "had not ended"
	if c.Ended {
		state = "had ended"
	}
	return fmt.Sprintf("the last tool call, `%s`, %s", strings.TrimSpace(strings.ReplaceAll(c.Summary, "`", "'")), state)
}

// StalledError is the error of a call the engine stopped because its CLI sent no stream event for the
// silence limit (#813).
type StalledError struct {
	// Agent is the name of the agent whose call stalled.
	Agent string
	// Silence is how long the CLI had sent nothing.
	Silence time.Duration
	// Last is the last tool call started, nil for none.
	Last *ToolCall
}

func (e *StalledError) Error() string {
	return fmt.Sprintf("agent %s stalled: %s", e.Agent, e.Detail())
}

// Detail says how long the silence was and what the last tool call was.
func (e *StalledError) Detail() string {
	return fmt.Sprintf("its CLI sent no event for %s, and %s", e.Silence.Round(time.Second), e.Last.Describe())
}

// silent is the cause a call's context is cancelled with at the silence limit.
type silent struct{ length time.Duration }

func (s silent) Error() string { return fmt.Sprintf("no stream event for %s", s.length) }

// silence counts how long the CLI of one call has sent no stream event. The time during which the call's
// Stop hook runs does not count: the hook holds lock (TD-4 of #808).
type silence struct {
	limit time.Duration
	// lock is the lock file of the call's Stop hook; empty for a call without one.
	lock string
	now  func() time.Time
	// inHook is whether the hook ran at the last look. Only over uses it.
	inHook bool

	mu    sync.Mutex
	since time.Time
}

// restart starts the count again: at the start of the call, and at each stream event.
func (s *silence) restart() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.since = s.now()
}

// over tells whether the silence has reached the limit, and its length. A lock that cannot be read counts
// as free, with the error: the limit then still applies.
func (s *silence) over() (length time.Duration, over bool, err error) {
	held := false
	if s.lock != "" {
		held, err = lockHeld(s.lock)
	}
	if held || s.inHook { // the look that finds the lock free starts the count
		s.restart()
	}
	s.inHook = held
	s.mu.Lock()
	defer s.mu.Unlock()
	length = s.now().Sub(s.since)
	return length, length >= s.limit, err
}

// hookLockFile is the name of the Stop hook's lock in the call's directory, beside its configuration.
const hookLockFile = "hook.lock"

// HoldHookLock takes the lock that tells the runner that the Stop hook of the configuration file config is
// running, so that the call's silence does not count. The caller holds it for as long as it runs; the
// kernel frees it however the process ends. The processes it starts do not inherit it.
func HoldHookLock(config string) (release func(), err error) {
	f, err := os.OpenFile(filepath.Join(filepath.Dir(config), hookLockFile), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the stop hook's lock: %w", err)
	}
	// It waits only for a look of the runner, which holds the lock for an instant.
	if err := flock(f, syscall.LOCK_EX); err != nil {
		return nil, errors.Join(fmt.Errorf("take the stop hook's lock: %w", err), f.Close())
	}
	return func() { _ = f.Close() }, nil // closing frees the lock; nothing was written
}

// lockHeld tells whether a process holds the lock file path. A file that does not exist is free.
func lockHeld(path string) (bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("open the stop hook's lock: %w", err)
	}
	defer func() { _ = f.Close() }() // read only
	err = flock(f, syscall.LOCK_SH|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the stop hook's lock: %w", err)
	}
	return false, nil
}

func flock(f *os.File, how int) error {
	for {
		if err := syscall.Flock(int(f.Fd()), how); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}
