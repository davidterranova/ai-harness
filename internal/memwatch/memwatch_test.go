package memwatch

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// source is a function as a Source.
type source func(Place) (Sample, error)

func (f source) Sample(p Place) (Sample, error) { return f(p) }

// A window samples at its start, at each interval and at its end, and stays at the place of its first
// valid sample.
func TestAWindowSamplesUntilItsEnd(t *testing.T) {
	var n atomic.Uint64
	third := make(chan struct{})
	m := New(source(func(p Place) (Sample, error) {
		i := n.Add(1)
		switch {
		case i == 1:
			return Sample{}, errors.New("the first read fails")
		case i == 2 && p != "", i > 2 && p != "/":
			t.Errorf("sample %d read at %q", i, p)
		}
		if i == 3 {
			close(third)
		}
		return at(float64(10*i), int64(100*i), 0), nil
	}), time.Millisecond)
	w := m.Open()
	<-third
	w.Close()
	total := n.Load()
	if f := m.Figures(); !f.Measured || f.Peak != int64(100*total)*mib || f.Pressure == nil || *f.Pressure != 0 {
		t.Errorf("figures %+v after %d samples, want the last one's use as the peak", f, total)
	}
	if m.Err() == nil {
		t.Error("the failed sample left no error")
	}
}

// Nothing of the sampling fails the run or holds it longer than the wait for the last sample (NFR-1).
func TestABadSourceNeverHoldsTheRun(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	for name, src := range map[string]source{
		"fails":  func(Place) (Sample, error) { return Sample{}, errors.New("no file") },
		"panics": func(Place) (Sample, error) { panic("boom") },
		"blocks": func(Place) (Sample, error) { <-release; return at(0, 1000, 0), nil },
	} {
		t.Run(name, func(t *testing.T) {
			m := New(src, time.Millisecond)
			m.closeWait = time.Millisecond
			m.Open().Close()
			if f := m.Figures(); f.Measured || m.Short() {
				t.Errorf("figures %+v, want none", f)
			}
		})
	}
}

// Without a source nothing is measured, and every step is a no-op.
func TestNoSourceMeasuresNothing(t *testing.T) {
	m := New(nil, 0)
	w := m.Open()
	ProcessesEnded(OnProcessesEnd(context.Background(), w.End))
	ProcessesEnded(context.Background())
	w.Close()
	if m != nil || m.Figures().Measured || m.Short() || m.Err() != nil {
		t.Errorf("measure %+v", m)
	}
}
