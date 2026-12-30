package project

import (
	"strings"
	"testing"
	"time"
)

// TD-2 of #719: what runners.agent.timeout and runners.sync.timeout accept, and the limit in force.
func TestAgentJobTimeout(t *testing.T) {
	const (
		base     = "workflows: { default: feature, enabled: { feature: 1 } }\nrunners:\n"
		duration = "runners.agent.timeout: must be a duration such as 90m or 2h"
		minutes  = "runners.agent.timeout: must be a whole number of minutes"
		reserve  = "runners.agent.timeout: must be longer than the 5 minutes"
	)
	for name, tc := range map[string]struct {
		runners string
		set     time.Duration // what the file sets, 0 for nothing
		inForce time.Duration
		wantErr string
	}{
		"missing":              {"  agent: {runs_on: a}\n", 0, 55 * time.Minute, ""},
		"null":                 {"  agent: {timeout: }\n", 0, 55 * time.Minute, ""},
		"empty":                {"  agent: {timeout: \"\"}\n", 0, 55 * time.Minute, ""},
		"minutes":              {"  agent: {timeout: 90m}\n", 90 * time.Minute, 90 * time.Minute, ""},
		"hours":                {"  agent: {timeout: 1h30m}\n", 90 * time.Minute, 90 * time.Minute, ""},
		"seconds":              {"  agent: {timeout: 5400s}\n", 90 * time.Minute, 90 * time.Minute, ""},
		"the default, set":     {"  agent: {timeout: 55m}\n", 55 * time.Minute, 55 * time.Minute, ""},
		"just over":            {"  agent: {timeout: 6m}\n", 6 * time.Minute, 6 * time.Minute, ""},
		"no maximum":           {"  agent: {timeout: 48h}\n", 48 * time.Hour, 48 * time.Hour, ""},
		"no unit":              {"  agent: {timeout: 90}\n", 0, 0, duration},
		"a quoted number":      {"  agent: {timeout: \"90\"}\n", 0, 0, duration},
		"a word":               {"  agent: {timeout: long}\n", 0, 0, duration},
		"a list":               {"  agent: {timeout: [90m]}\n", 0, 0, duration},
		"a mapping":            {"  agent: {timeout: {minutes: 90}}\n", 0, 0, duration},
		"not whole minutes":    {"  agent: {timeout: 90s}\n", 0, 0, minutes},
		"minutes and a half":   {"  agent: {timeout: 90m30s}\n", 0, 0, minutes},
		"the reserve":          {"  agent: {timeout: 5m}\n", 0, 0, reserve},
		"zero":                 {"  agent: {timeout: 0m}\n", 0, 0, reserve},
		"negative":             {"  agent: {timeout: -1h}\n", 0, 0, reserve},
		"sync":                 {"  sync: {timeout: 20m}\n", 0, 0, "use runners.agent.timeout"},
		"sync, not a duration": {"  sync: {timeout: [1]}\n", 0, 0, "use runners.agent.timeout"},
		"sync, empty":          {"  sync: {timeout: \"\"}\n", 0, 55 * time.Minute, ""},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(base + tc.runners))
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Runners.Agent.Timeout; got != tc.set {
				t.Errorf("set = %s, want %s", got, tc.set)
			}
			if got := cfg.AgentJobTimeout(); got != tc.inForce {
				t.Errorf("in force = %s, want %s", got, tc.inForce)
			}
			if err := cfg.Runners.Validate(); err != nil {
				t.Errorf("Validate = %v", err)
			}
		})
	}
}

// A configuration built in code meets the same rules.
func TestValidateChecksTheTimeoutsOfRunnersBuiltInCode(t *testing.T) {
	for name, tc := range map[string]struct {
		runners Runners
		wantErr string
	}{
		"valid":             {Runners{Agent: Runner{Timeout: 90 * time.Minute}}, ""},
		"not whole minutes": {Runners{Agent: Runner{Timeout: 90 * time.Second}}, "runners.agent.timeout: must be a whole number of minutes"},
		"the reserve":       {Runners{Agent: Runner{Timeout: AgentJobReserve}}, "runners.agent.timeout: must be longer than"},
		"sync":              {Runners{Sync: Runner{Timeout: time.Hour}}, "use runners.agent.timeout"},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.runners.Validate()
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Errorf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
