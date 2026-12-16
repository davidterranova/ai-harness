package dispatch

import (
	"testing"
	"time"
)

func TestParseRunCountsJobDeadlineReportsAsFailed(t *testing.T) {
	s := &Service{JobTimeout: 55 * time.Minute, RunURL: "https://ci.example/run/1"}
	tests := []struct {
		name string
		body string
	}{
		{"stopped by the deadline", s.jobStopMessage("implementer")},
		{"refused after the deadline", "⏱️ **The job ran out of time**: the `implementer` agent did not start (job timeout 55m0s). Comment `/ai retry` to start it."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info, ok := ParseRun(tt.body)
			if !ok || !info.Failed {
				t.Errorf("ParseRun(%q) = %+v, %t; want a failed run", tt.body, info, ok)
			}
		})
	}
}
