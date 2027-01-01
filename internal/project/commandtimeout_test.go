package project

import (
	"strings"
	"testing"
	"time"
)

// #812 FR-5, FR-6, EC-1, EC-2: what limits.command_timeout accepts, and the limit in force.
func TestCommandTimeout(t *testing.T) {
	const base = "workflows: { default: feature, enabled: { feature: 1 } }\n"
	for name, tc := range map[string]struct {
		limits string
		want   time.Duration // 0 for a refusal
		found  string        // what the refusal quotes
	}{
		"no limits":       {"", 10 * time.Minute, ""},
		"missing":         {"limits: { review_rounds: 2 }\n", 10 * time.Minute, ""},
		"null":            {"limits: { command_timeout: }\n", 10 * time.Minute, ""},
		"empty":           {"limits: { command_timeout: \"\" }\n", 10 * time.Minute, ""},
		"minutes":         {"limits: { command_timeout: 15m }\n", 15 * time.Minute, ""},
		"seconds":         {"limits: { command_timeout: 90s }\n", 90 * time.Second, ""},
		"zero":            {"limits: { command_timeout: 0s }\n", 0, `"0s"`},
		"negative":        {"limits: { command_timeout: -5m }\n", 0, `"-5m"`},
		"no unit":         {"limits: { command_timeout: 10 }\n", 0, `"10"`},
		"a quoted number": {"limits: { command_timeout: \"10\" }\n", 0, `"10"`},
		"a word":          {"limits: { command_timeout: long }\n", 0, `"long"`},
		"a list":          {"limits: { command_timeout: [10m] }\n", 0, "a list"},
		"a mapping":       {"limits: { command_timeout: { minutes: 10 } }\n", 0, "a mapping"},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := Decode([]byte(base + tc.limits))
			if tc.want == 0 {
				if err == nil || !strings.Contains(err.Error(), "limits.command_timeout: must be a duration of more than 0") || !strings.Contains(err.Error(), "not "+tc.found) {
					t.Errorf("err = %v, want a refusal naming the key and %s", err, tc.found)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.CommandLimit(); got != tc.want {
				t.Errorf("limit = %s, want %s", got, tc.want)
			}
		})
	}
	// A repository with no project.yaml has the default too.
	if got := (Config{}).CommandLimit(); got != 10*time.Minute {
		t.Errorf("limit of no configuration = %s", got)
	}
}
