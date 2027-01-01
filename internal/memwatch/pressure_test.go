package memwatch

import (
	"errors"
	"testing"
	"time"
)

const mib = 1 << 20

var start = time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)

// at is a sample sec seconds after start, with used MiB of 1,850 in use and pages re-read so far.
func at(sec float64, used int64, pages uint64) Sample {
	return Sample{At: start.Add(time.Duration(sec * float64(time.Second))), Place: "/", Scope: ScopeJob, Used: used * mib, Limit: 1850 * mib, Refaults: &pages}
}

// every10 is n+1 samples 10 seconds apart, from sec and pages on, with rate pages re-read in each interval.
func every10(sec float64, n int, used int64, pages, rate uint64) []Sample {
	out := make([]Sample, 0, n+1)
	for i := range n + 1 {
		out = append(out, at(sec+float64(10*i), used, pages+uint64(i)*rate))
	}
	return out
}

func join(parts ...[]Sample) []Sample {
	var out []Sample
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// script is a source whose samples are added by hand: add below.
type script struct{}

func (script) Sample(Place) (Sample, error) { return Sample{}, errors.New("no sample") }

// window is a window of a new measure that no loop samples.
func window() *Window {
	m := New(script{}, 0)
	m.last = &Window{m: m}
	return m.last
}

// The rules of pressure on lists of samples (#816, TD-3). running are taken while the processes run, late
// after they have ended.
func TestPressure(t *testing.T) {
	const stalled, healthy = 1690, 900 // the use of the two measured runs, as the ticket estimates it
	noCount := func(s Sample) Sample { s.Refaults = nil; return s }
	tests := []struct {
		name          string
		running, late []Sample
		pressure      float64 // in seconds, -1 for none measured
		short         bool
		peak          int64
	}{
		{"the stalled run (AC-2)", every10(0, 12, stalled, 0, 8_000_000*10/15), nil, 120, true, stalled},
		{"the healthy run (AC-6)", every10(0, 12, healthy, 0, 280*10/15), nil, 0, false, healthy},
		{"full, with few re-read pages (EC-5)", every10(0, 12, 1849, 0, 200), nil, 0, false, 1849},
		{"many re-read pages far from the limit (AC-7)", every10(0, 12, healthy, 0, 6_000_000), nil, 0, false, healthy},
		{"the use at its threshold", every10(0, 6, 1480, 0, 30_000), nil, 60, true, 1480},
		{"the use just below its threshold", every10(0, 6, 1479, 0, 30_000), nil, 0, false, 1479},
		{"the rate at its threshold", every10(0, 6, stalled, 0, 30_000), nil, 60, true, stalled},
		{"the rate just below its threshold", every10(0, 6, stalled, 0, 29_999), nil, 0, false, stalled},
		{"just shorter than sustained (AC-8)", join(every10(0, 5, stalled, 0, 50_000), []Sample{at(59.9, stalled, 300_000)}), nil, 59.9, false, stalled},
		{"ended while the processes ran (AC-8)", join(every10(0, 8, stalled, 0, 50_000), []Sample{at(90, healthy, 400_010)}), nil, 80, false, stalled},
		{"broken by a healthy interval", join(every10(0, 4, stalled, 0, 50_000), every10(50, 4, stalled, 200_010, 50_000)), nil, 80, false, stalled},
		{"a low sample after the end (AC-22)", every10(0, 8, stalled, 0, 50_000), []Sample{at(90, 100, 400_010)}, 80, true, stalled},
		{"sustained only after the end", every10(0, 5, stalled, 0, 50_000), []Sample{at(65, 1700, 400_000)}, 65, false, 1700},
		{"a late sample covers the real time (AC-14)", []Sample{at(0, stalled, 0), at(10, stalled, 50_000), at(75, stalled, 400_000)}, nil, 75, true, stalled},
		{"no count of re-read pages (AC-13)", []Sample{noCount(at(0, stalled, 0)), noCount(at(70, 1700, 0))}, nil, -1, false, 1700},
		{"one sample", []Sample{at(0, stalled, 0)}, nil, -1, false, stalled},
		{"a count that goes back loses its sample", join(every10(0, 3, stalled, 1000, 50_000), []Sample{at(40, 1800, 5)}, []Sample{at(60, stalled, 400_000)}), nil, 60, true, stalled},
		{"a time that goes back loses its sample", join(every10(0, 6, stalled, 0, 50_000), []Sample{at(60, 1800, 400_000)}), nil, 60, true, stalled},
		{"a use that makes no sense loses its sample", join(every10(0, 6, stalled, 0, 50_000), []Sample{at(70, -1, 350_000)}), nil, 60, true, stalled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := window()
			for _, s := range tt.running {
				_ = w.add(s) // an error loses the sample, which the figures below show
			}
			w.End()
			for _, s := range tt.late {
				_ = w.add(s)
			}
			f := w.m.Figures()
			got := -1.0
			if f.Pressure != nil {
				got = f.Pressure.Seconds()
			}
			if got != tt.pressure || w.m.Short() != tt.short || f.Peak != tt.peak*mib || f.Limit != 1850*mib {
				t.Errorf("pressure %v, short %t, peak %d of %d; want %v, %t, %d MiB", got, w.m.Short(), f.Peak/mib, f.Limit/mib, tt.pressure, tt.short, tt.peak)
			}
		})
	}
}

// Each window starts afresh, and the run's figures add them up (EC-11).
func TestTheWindowsOfARunAddUp(t *testing.T) {
	w := window()
	kills := func(s Sample, n uint64) Sample { s.OOMKills = &n; return s }
	for _, s := range join(every10(0, 5, 1690, 0, 50_000), []Sample{kills(at(60, 1690, 300_000), 3)}) {
		if err := w.add(s); err != nil {
			t.Fatal(err)
		}
	}
	if !w.m.Short() {
		t.Error("the first window is not short of memory")
	}
	second := &Window{m: w.m}
	w.m.last = second
	for _, s := range join(every10(65, 3, 1700, 300_000, 50_000), []Sample{kills(at(105, 1600, 500_000), 5)}) {
		if err := second.add(s); err != nil {
			t.Fatal(err)
		}
	}
	f := w.m.Figures()
	if f.Peak != 1700*mib || *f.Pressure != 100*time.Second || !f.Sustained || w.m.Short() || f.OOMKills == nil || *f.OOMKills != 2 {
		t.Errorf("figures %+v, pressure %v, short %t; want 1700 MiB, 100 s, sustained once, not short at the end, 2 kills", f, *f.Pressure, w.m.Short())
	}
}
