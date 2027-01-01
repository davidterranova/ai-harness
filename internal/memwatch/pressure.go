package memwatch

import "time"

// The thresholds of pressure (#816, TD-3), from two runs measured in a container of 1,850 MiB: one that
// stalled until its timeout, and a healthy one. Memory use alone does not tell them apart.
const (
	// nearLimitPercent is how near its limit the use is under pressure, in percent: the stalled run was
	// at about 91% without reclaimable cache, the healthy one at about 48%.
	nearLimitPercent = 80
	// refaultRate is the rate of re-read file pages under pressure, in pages per second: near the geometric
	// middle of the healthy run (19) and the stalled one (over 500,000). At 4 KiB a page it is about 12 MiB
	// per second, which a slow disk can still reach.
	refaultRate = 3000
	// sustainedAfter is how long pressure lasts without a break to be sustained: a short peak of a build or
	// a test passes, and a stall lasts for many minutes. No duration was measured.
	sustainedAfter = 60 * time.Second
)

// pressure follows the samples of one window.
type pressure struct {
	// prev is the last valid sample with a count of re-read pages, and streak how long the pressure in
	// progress has lasted.
	prev   *Sample
	streak time.Duration
}

// add takes the next valid sample and returns the time under pressure since the one before it: the whole
// real time between the two, or 0; nil when the sample ends no interval that can be measured. A sample
// that cannot follow the one before is an error, and changes nothing.
func (p *pressure) add(s Sample) (*time.Duration, error) {
	if s.Refaults == nil {
		return nil, nil
	}
	if p.prev == nil {
		p.prev = &s
		return nil, nil
	}
	d := s.At.Sub(p.prev.At)
	if d <= 0 || *s.Refaults < *p.prev.Refaults {
		return nil, errOrder
	}
	rate := float64(*s.Refaults-*p.prev.Refaults) / d.Seconds()
	p.prev = &s
	if float64(s.Used)*100 < float64(s.Limit)*nearLimitPercent || rate < refaultRate {
		p.streak = 0
		return new(time.Duration), nil
	}
	p.streak += d
	return &d, nil
}

// sustained tells whether the pressure in progress has lasted long enough.
func (p *pressure) sustained() bool { return p.streak >= sustainedAfter }
