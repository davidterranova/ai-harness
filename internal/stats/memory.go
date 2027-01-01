package stats

import (
	"strconv"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

// Memory is the memory of a run, as its record holds it, or of the measured runs of a row (#816). Each
// field is nil, or empty, when no run tells it.
type Memory struct {
	// PeakBytes is the highest peak of the runs, LimitBytes the limit of the run that had it, the first one
	// read on a tie, and Scope whether both are the job's or the whole machine's.
	PeakBytes, LimitBytes *int64
	Scope                 string
	// PressureS is the time under pressure of the runs that measured it, in seconds.
	PressureS *float64
}

// memoryOf is what a record holds.
func memoryOf(r usage.Record) Memory {
	return Memory{PeakBytes: r.MemoryPeakBytes, LimitBytes: r.MemoryLimitBytes, Scope: r.MemoryScope, PressureS: r.MemoryPressureS}
}

// with is m with the memory of one more run.
func (m Memory) with(run Memory) Memory {
	if run.PeakBytes != nil && (m.PeakBytes == nil || *run.PeakBytes > *m.PeakBytes) {
		m.PeakBytes, m.LimitBytes, m.Scope = run.PeakBytes, run.LimitBytes, run.Scope
	}
	if run.PressureS != nil {
		sum := *run.PressureS
		if m.PressureS != nil {
			sum += *m.PressureS
		}
		m.PressureS = &sum
	}
	return m
}

// memoryJSON is the memory of a row, null where no run of the row tells it.
type memoryJSON struct {
	MemoryPeakBytes  *int64   `json:"memory_peak_bytes"`
	MemoryLimitBytes *int64   `json:"memory_limit_bytes"`
	MemoryScope      *string  `json:"memory_scope"`
	MemoryPressureS  *float64 `json:"memory_pressure_s"`
}

func (m Memory) json() memoryJSON {
	out := memoryJSON{MemoryPeakBytes: m.PeakBytes, MemoryLimitBytes: m.LimitBytes, MemoryPressureS: m.PressureS}
	if m.Scope != "" {
		out.MemoryScope = &m.Scope
	}
	return out
}

// memoryColumns are the CSV columns of a row's memory, and cells their values, empty where no run tells it.
var memoryColumns = []string{"memory_peak_bytes", "memory_limit_bytes", "memory_scope", "memory_pressure_s"}

func (m Memory) cells() []string {
	size := func(n *int64) string {
		if n == nil {
			return ""
		}
		return strconv.FormatInt(*n, 10)
	}
	pressure := ""
	if m.PressureS != nil {
		pressure = number(*m.PressureS)
	}
	return []string{size(m.PeakBytes), size(m.LimitBytes), m.Scope, pressure}
}
