package main

import (
	"strings"
	"testing"
	"time"
)

func TestJobDeadline(t *testing.T) {
	start := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		timeout time.Duration
		want    time.Duration // after the start
		wantErr bool
	}{
		{"the default leaves 50 minutes", defaultJobTimeout, 50 * time.Minute, false},
		{"30 minutes leave 25", 30 * time.Minute, 25 * time.Minute, false},
		{"just over the reserve", 6 * time.Minute, time.Minute, false},
		{"the reserve alone leaves no time", 5 * time.Minute, 0, true},
		{"zero", 0, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := jobDeadline(start, tt.timeout)
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "--job-timeout") {
					t.Fatalf("err = %v, want one naming --job-timeout", err)
				}
				return
			}
			if err != nil || !got.Equal(start.Add(tt.want)) {
				t.Fatalf("jobDeadline = %v, %v; want start + %s", got, err, tt.want)
			}
		})
	}
}

func TestDispatchRefusesABadJobTimeoutBeforeAnyWork(t *testing.T) {
	var out, errOut strings.Builder
	for _, v := range []string{"5m", "abc"} {
		err := run(t.Context(), []string{"dispatch", "--issue", "1", "--job-timeout", v}, &out, &errOut, func(string) string { return "" })
		if err == nil || !strings.Contains(err.Error()+errOut.String(), "job-timeout") {
			t.Errorf("--job-timeout %s: err = %v", v, err)
		}
	}
}
