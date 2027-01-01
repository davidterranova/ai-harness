package usage

import (
	"strings"
	"testing"
	"time"
)

// The memory of a record (#816): each value is written only when it was measured, a time under pressure of
// 0 included, and a record written before the fields existed reads as before (AC-15).
func TestTheMemoryOfARecord(t *testing.T) {
	base := Record{Version: Version, RunID: "7-c3", Agent: "implementer", Outcome: Failed, Cause: CauseMemory, End: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	peak, limit, none := int64(1772093440), int64(1939865600), 0.0
	measured := base
	measured.MemoryPeakBytes, measured.MemoryLimitBytes, measured.MemoryScope, measured.MemoryPressureS = &peak, &limit, "job", &none
	if got := Format(measured); !strings.Contains(got, `"memory_peak_bytes":1772093440,"memory_limit_bytes":1939865600,"memory_scope":"job","memory_pressure_s":0}`) {
		t.Errorf("record %s", got)
	}
	run, ok, err := Read(Format(measured))
	if !ok || err != nil || run.Cause != CauseMemory || *run.Record.MemoryPeakBytes != peak || *run.Record.MemoryPressureS != 0 {
		t.Errorf("Read = %+v, %t, %v", run, ok, err)
	}
	if got := Format(base); strings.Contains(got, "memory_") {
		t.Errorf("a run that was not measured has a memory: %s", got)
	}

	const old = `<!-- ai-harness:usage {"v":1,"run_id":"37580-c1","agent":"refiner","model":"m","turns":19,"duration_s":203.157,"input_tokens":14,"output_tokens":25516,"cache_read_tokens":1,"cache_write_tokens":2,"cost_usd":1.67,"outcome":"failed","end":"2027-01-01T15:59:57Z","ticket":816,"models":[],"cause":"timeout"} -->`
	run, ok, err = Read(old)
	if !ok || err != nil || !run.Failed || run.Cause != CauseTimeout || run.CostUSD != 1.67 || run.Record.MemoryPeakBytes != nil || run.Record.MemoryLimitBytes != nil || run.Record.MemoryPressureS != nil {
		t.Errorf("an old record reads %+v, %t, %v", run, ok, err)
	}
}
