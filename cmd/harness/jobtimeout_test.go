package main

import (
	"bytes"
	"flag"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

const timeoutProject = "workflows:\n  default: feature\n  enabled:\n    feature: 8\n"

// AC-9, AC-10 of #719: a passed --stale-after is used as given, 0 included; else the limit follows
// runners.agent.timeout.
func TestStaleLimit(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		set  time.Duration
		want time.Duration
	}{
		"nothing passed, nothing set": {nil, 0, 70 * time.Minute},
		"a short job":                 {nil, 30 * time.Minute, 70 * time.Minute},
		"a long job":                  {nil, 90 * time.Minute, 105 * time.Minute},
		"passed":                      {[]string{"--stale-after", "70m"}, 90 * time.Minute, 70 * time.Minute},
		"zero passed":                 {[]string{"--stale-after", "0"}, 90 * time.Minute, 0},
	} {
		t.Run(name, func(t *testing.T) {
			fs := flag.NewFlagSet("reconcile", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			passed := fs.Duration(staleAfterFlag, 70*time.Minute, "")
			if err := fs.Parse(tc.args); err != nil {
				t.Fatal(err)
			}
			proj := project.Config{Runners: project.Runners{Agent: project.Runner{Timeout: tc.set}}}
			if got := staleLimit(fs, *passed, proj); got != tc.want {
				t.Errorf("staleLimit = %s, want %s", got, tc.want)
			}
		})
	}
}

// AC-11 of #719: a dispatch without --job-timeout keeps the 55 minutes of a workflow not rendered again,
// whatever project.yaml says. The run ends at the missing forge settings, which are read after the file.
func TestDispatchDoesNotTakeItsLimitFromTheProjectConfig(t *testing.T) {
	file := filepath.Join(t.TempDir(), "project.yaml")
	put(t, file, timeoutProject+"runners:\n  agent:\n    timeout: 90m\n")
	conf, err := loadDispatch(options{harnessDir: "../../harness", projectFile: file})
	if err != nil || conf.proj.AgentJobTimeout() != 90*time.Minute {
		t.Fatalf("the project's limit = %s, %v", conf.proj.AgentJobTimeout(), err)
	}

	var out, errOut strings.Builder
	noEnv := func(string) string { return "" }
	args := []string{"dispatch", "--issue", "1", "--harness", "../../harness", "--project", file}
	if err := run(t.Context(), args, &out, &errOut, noEnv); err == nil {
		t.Fatal("a dispatch with no forge settings succeeded")
	}
	if n := strings.Count(errOut.String(), "job_timeout="); n != 1 || !strings.Contains(errOut.String(), "job_timeout=55m0s") {
		t.Errorf("the log names %d limits, want 55m0s once:\n%s", n, errOut.String())
	}

	start := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	var logged bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	opt := options{harnessDir: "../../harness", projectFile: file}
	if err := runDispatch(t.Context(), opt, 1, defaultJobTimeout, false, start, io.Discard, log, noEnv); err == nil {
		t.Fatal("a dispatch with no forge settings succeeded")
	}
	if !strings.Contains(logged.String(), "deadline=2026-01-02T10:50:00Z") {
		t.Errorf("the deadline is not 50 minutes after the start:\n%s", logged.String())
	}
}

// AC-4, AC-5 of #719: `harness validate` refuses a wrong limit with its key.
func TestValidateChecksTheAgentsJobTimeout(t *testing.T) {
	for runners, want := range map[string]string{
		"agent: {timeout: 90m}":   "",
		"agent: {timeout: 90}":    "runners.agent.timeout: must be a duration",
		"agent: {timeout: 90s}":   "runners.agent.timeout: must be a whole number of minutes",
		"agent: {timeout: 5m}":    "runners.agent.timeout: must be longer",
		"agent: {timeout: -1h}":   "runners.agent.timeout: must be longer",
		"agent: {timeout: [90m]}": "runners.agent.timeout: must be a duration",
		"sync: {timeout: 20m}":    "use runners.agent.timeout",
	} {
		t.Run(runners, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "project.yaml")
			put(t, file, timeoutProject+"runners:\n  "+runners+"\n")
			err := run(t.Context(), []string{"validate", "--harness", "../../harness", "--project", file}, io.Discard, io.Discard, func(string) string { return "" })
			if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Errorf("validate = %v, want %q", err, want)
			}
		})
	}
}
