package agent

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/jobmem"
)

// #812 NFR-4, TD-3: the entry of a stopped command shows it as the transcript does when the stream holds
// it, however the CLI wrapped and quoted it, else as the prefix received it; both are shortened alike.
func TestCallWatchShowsTheCommandAsTheAgentWroteIt(t *testing.T) {
	long := "go test ./... " + strings.Repeat("x", 300)
	for name, tc := range map[string]struct {
		stream         []string
		received, want string
	}{
		"as it is":               {[]string{"make check"}, "make check", "make check"},
		"wrapped and quoted":     {[]string{`echo "it's" && make`}, `source /s.sh && eval 'echo "it'"'"'s" && make' \< /dev/null && pwd -P >| /tmp/cwd`, `echo "it's" && make`},
		"backslash quoting":      {[]string{`echo 'a b'`}, `eval 'echo '\''a b'\'''`, `echo 'a b'`},
		"the longest match":      {[]string{"go test", "go test ./... -count=1", "go test ./..."}, "eval 'go test ./... -count=1' < /dev/null", "go test ./... -count=1"},
		"several lines":          {[]string{"make\n  check"}, "eval 'make\n  check'", "make check"},
		"no match":               {[]string{"make check", ""}, "eval 'go vet'", "eval 'go vet'"},
		"a long one, matched":    {[]string{long}, "eval '" + long + "'", long[:200] + "…"},
		"a long one, no match":   {nil, long, long[:200] + "…"},
		"nothing in the stream":  {nil, "true", "true"},
		"an empty stream record": {[]string{""}, "true", "true"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			var logs bytes.Buffer
			w := newCallWatch(&hookFiles{dir: dir, prefix: "p"}, nil, slog.New(slog.NewJSONHandler(&logs, nil)), time.Hour, time.Now)
			for _, c := range tc.stream {
				w.ran(c)
			}
			if err := WriteCommandStop(dir, CommandStop{Command: tc.received, Reason: StopReasonTime, Limit: 10 * time.Minute}); err != nil {
				t.Fatal(err)
			}
			w.logStops()
			w.logStops() // a record is logged once
			var e struct{ Level, Msg, Reason, Limit, Command string }
			if err := json.Unmarshal(logs.Bytes(), &e); err != nil {
				t.Fatalf("log %q: %v, want one entry", logs.String(), err)
			}
			if e.Level != "WARN" || e.Msg != "agent command stopped" || e.Reason != "time" || e.Limit != "10m0s" || e.Command != tc.want {
				t.Errorf("entry = %+v, want the command %q", e, tc.want)
			}
		})
	}
}

// #812: a record that cannot be read is reported once, and the others are still logged; a record being
// written and the call's other files are left alone.
func TestCallWatchGoesOnAfterABadRecord(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"command-stop-1.json": "{", "command-stop-2.tmp": "{", "state.json": "{}"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := WriteCommandStop(dir, CommandStop{Command: "make", Reason: StopReasonTime, Limit: time.Minute}); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	stop := newCallWatch(&hookFiles{dir: dir, prefix: "p"}, nil, slog.New(slog.NewTextHandler(&logs, nil)), time.Hour, time.Now).start(nil)
	stop()
	if got := logs.String(); strings.Count(got, "\n") != 2 || !strings.Contains(got, "cannot be read") || !strings.Contains(got, "command=make") {
		t.Errorf("log = %q, want the bad record and the good one", got)
	}
}

// #812: a call with no files or no shell prefix has no record to read, and one with no logger discards.
func TestCallWatchWithoutASandboxOrALogger(t *testing.T) {
	for _, h := range []*hookFiles{nil, {dir: filepath.Join(t.TempDir(), "gone")}} {
		var logs bytes.Buffer
		w := newCallWatch(h, &MemoryWatch{Job: &jobmem.Memory{}}, slog.New(slog.NewTextHandler(&logs, nil)), time.Hour, time.Now)
		if w.memory != nil {
			t.Error("the memory is watched in a call without a shell prefix")
		}
		w.ran("x")
		w.start(nil)()
		if logs.Len() != 0 {
			t.Errorf("log = %q, want none", logs.String())
		}
	}

	dir := t.TempDir()
	if err := WriteCommandStop(dir, CommandStop{Command: "x"}); err != nil {
		t.Fatal(err)
	}
	newCallWatch(&hookFiles{dir: dir, prefix: "p"}, nil, nil, time.Hour, time.Now).start(nil)()
}

// #812: a record that cannot be written is an error, and leaves nothing behind.
func TestWriteCommandStopFails(t *testing.T) {
	if err := WriteCommandStop(filepath.Join(t.TempDir(), "gone"), CommandStop{}); err == nil {
		t.Error("wrote a record in a directory that does not exist")
	}
}

// #812 EC-3, TD-2: the CLI's own maximum is its 10 minutes, or the limit plus 1 minute when that is longer.
func TestBashMaxTimeout(t *testing.T) {
	for limit, want := range map[time.Duration]time.Duration{
		time.Minute: 10 * time.Minute, 9 * time.Minute: 10 * time.Minute, 9*time.Minute + time.Second: 10*time.Minute + time.Second,
		10 * time.Minute: 11 * time.Minute, time.Hour: 61 * time.Minute,
	} {
		if got := bashMaxTimeout(limit); got != want {
			t.Errorf("limit %s: maximum %s, want %s", limit, got, want)
		}
	}
}
