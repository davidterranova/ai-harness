// Package memwatch measures the memory of the job while an agent call or one of the engine's checks runs
// (#816): how a sample is read (Files), when the memory is under pressure (pressure.go), and the sampling
// (Measure, Window). A Measure covers one run, and has one Window per call or check. It is a leaf: it
// imports no other package of the engine. Nothing in it fails, stops or delays the run it measures.
package memwatch

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Scope says what the figures of a sample cover.
type Scope string

const (
	// ScopeJob: a cgroup with a memory limit, the job's own or a parent of it.
	ScopeJob Scope = "job"
	// ScopeMachine: the whole machine, whatever else runs on it.
	ScopeMachine Scope = "machine"
)

// Place is where a source reads its values. The empty Place asks the source to find it.
type Place string

// Sample is the memory at one time.
type Sample struct {
	// At is when the values were read.
	At time.Time
	// Place is where the values come from, for the next samples of the run.
	Place Place
	Scope Scope
	// Used is the memory in use without the file cache that can be reclaimed, Limit its limit, in bytes.
	Used, Limit int64
	// Refaults counts the file pages read again after they were dropped, and OOMKills the processes killed
	// for lack of memory, both since the place exists; nil when they cannot be read.
	Refaults, OOMKills *uint64
}

// Source reads a sample at place, or finds the place when it is empty. Files is the real one.
type Source interface {
	Sample(place Place) (Sample, error)
}

const (
	// Every is the time between two samples of a window.
	Every = 10 * time.Second
	// closeWait is the longest time the end of a window waits for its last sample.
	closeWait = time.Second
)

// Figures is what a run's samples add up to. The zero value is a run that was not measured.
type Figures struct {
	// Measured is set once a sample was valid: Peak, Limit and Scope are then those of the highest use.
	Measured    bool
	Peak, Limit int64
	Scope       Scope
	// Pressure is the time under pressure, over every window; nil when no interval could be measured.
	Pressure *time.Duration
	// Sustained is set when the run met sustained pressure at any time.
	Sustained bool
	// OOMKills are the kills counted during the run; nil when they cannot be read.
	OOMKills *uint64
}

// Measure is the memory of one run. A nil one measures nothing. It is safe for concurrent use.
type Measure struct {
	src       Source
	every     time.Duration
	closeWait time.Duration

	mu       sync.Mutex
	place    Place
	fig      Figures
	firstOOM *uint64
	last     *Window
	err      error
}

// New is the measure of a run that samples src at each interval every (Every when 0); nil without a source.
func New(src Source, every time.Duration) *Measure {
	if src == nil {
		return nil
	}
	if every <= 0 {
		every = Every
	}
	return &Measure{src: src, every: every, closeWait: closeWait}
}

// Figures are the run's figures so far.
func (m *Measure) Figures() Figures {
	if m == nil {
		return Figures{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	f := m.fig
	if f.Pressure != nil { // the samples go on changing the measure's own
		d := *f.Pressure
		f.Pressure = &d
	}
	return f
}

// Short tells whether sustained pressure was in progress at the last valid sample taken while the
// processes of the latest window ran.
func (m *Measure) Short() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.last != nil && m.last.short
}

// Err is why the latest sample that failed did, nil when none failed.
func (m *Measure) Err() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.err
}

// Window samples the memory while one agent call or check runs: at its start, at each interval, and at its
// end. A nil one does nothing.
type Window struct {
	m          *Measure
	stop, done chan struct{}

	// All below are guarded by m.mu.
	pressure pressure
	// ended is set once the processes have ended, and closed once the window takes no more sample.
	ended, closed bool
	// short is whether sustained pressure was in progress at the last valid sample before ended.
	short bool
}

// Open starts a window. The sampling runs beside the caller, which Open never makes wait for a read.
func (m *Measure) Open() *Window {
	if m == nil {
		return nil
	}
	w := &Window{m: m, stop: make(chan struct{}), done: make(chan struct{})}
	m.mu.Lock()
	m.last = w
	m.mu.Unlock()
	go w.loop()
	return w
}

func (w *Window) loop() {
	defer close(w.done)
	tick := time.NewTicker(w.m.every)
	defer tick.Stop()
	for {
		w.sample()
		select {
		case <-w.stop:
			w.sample()
			return
		case <-tick.C:
		}
	}
}

// End notes that the processes of the call or check have ended, or are about to be killed: no later sample
// ends the pressure. Only the first call counts.
func (w *Window) End() {
	if w == nil {
		return
	}
	w.m.mu.Lock()
	defer w.m.mu.Unlock()
	w.ended = true
}

// Close ends the window with a last sample, which it drops when it takes too long. Call it once.
func (w *Window) Close() {
	if w == nil {
		return
	}
	w.End()
	close(w.stop)
	late := time.NewTimer(w.m.closeWait)
	defer late.Stop()
	select {
	case <-w.done:
	case <-late.C:
	}
	w.m.mu.Lock()
	defer w.m.mu.Unlock()
	w.closed = true
}

// sample takes one sample. A failed read, a value that makes no sense and a panic lose this sample only.
func (w *Window) sample() {
	m := w.m
	m.mu.Lock()
	place := m.place
	m.mu.Unlock()
	s, err := read(m.src, place) // without the lock: a read may block
	m.mu.Lock()
	defer m.mu.Unlock()
	if w.closed {
		return
	}
	if err == nil {
		err = w.add(s)
	}
	if err != nil {
		m.err = err
	}
}

// read is the source's sample, with a panic as an error.
func read(src Source, place Place) (s Sample, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic in the memory sampling: %v", p)
		}
	}()
	return src.Sample(place)
}

// add counts a sample in the window and in the run's figures. m.mu is held.
func (w *Window) add(s Sample) error {
	if s.Used < 0 || s.Limit <= 0 {
		return fmt.Errorf("memory use %d of a limit of %d makes no sense", s.Used, s.Limit)
	}
	d, err := w.pressure.add(s)
	if err != nil {
		return err
	}
	m := w.m
	m.place = s.Place
	f := &m.fig
	if !f.Measured || s.Used > f.Peak {
		f.Measured, f.Peak, f.Limit, f.Scope = true, s.Used, s.Limit, s.Scope
	}
	if d != nil {
		if f.Pressure == nil {
			f.Pressure = new(time.Duration)
		}
		*f.Pressure += *d
	}
	f.Sustained = f.Sustained || w.pressure.sustained()
	if !w.ended {
		w.short = w.pressure.sustained()
	}
	if s.OOMKills != nil {
		if m.firstOOM == nil {
			m.firstOOM = s.OOMKills
		}
		if *s.OOMKills >= *m.firstOOM {
			kills := *s.OOMKills - *m.firstOOM
			f.OOMKills = &kills
		}
	}
	return nil
}

// errOrder is a sample that cannot follow the one before it.
var errOrder = errors.New("the sample's time or its count of re-read pages goes back")

type endKey struct{}

// OnProcessesEnd gives ctx, the context of an agent call or a check, the function its runner calls when
// its processes end: the End of its window.
func OnProcessesEnd(ctx context.Context, end func()) context.Context {
	return context.WithValue(ctx, endKey{}, end)
}

// ProcessesEnded tells whoever gave ctx to a runner that the processes of its call or check end. The
// runner calls it just before it kills them, and once they have exited. Without a listener it does nothing.
func ProcessesEnded(ctx context.Context) {
	if end, ok := ctx.Value(endKey{}).(func()); ok {
		end()
	}
}
