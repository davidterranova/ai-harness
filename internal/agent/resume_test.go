package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	session      = "0b6c4f4e-6d3a-4f43-9a51-2f4f0e7d9c11"
	otherSession = "7f1e2d3c-4b5a-4c6d-8e7f-0a1b2c3d4e5f"
)

func TestValidSessionID(t *testing.T) {
	tests := map[string]bool{
		session:                                  true,
		strings.ToUpper(session):                 true,
		"":                                       false,
		"s":                                      false,
		session + "\n":                           false,
		"x" + session:                            false,
		"--max-turns":                            false,
		"0b6c4f4e6d3a4f439a512f4f0e7d9c11":       false,
		"0b6c4f4e-6d3a-4f43-9a51-2f4f0e7d9c1g":   false,
		"../../0b6c4f4e-6d3a-4f43-9a51-2f4f0e7d": false,
	}
	for id, want := range tests {
		if got := ValidSessionID(id); got != want {
			t.Errorf("ValidSessionID(%q) = %t, want %t", id, got, want)
		}
	}
}

// The session id comes from the result event, else from the system/init event, and only when it is
// a UUID (FR-1, AC-1, AC-2, AC-38, EC-9, EC-11).
func TestParseResultReadsTheSessionID(t *testing.T) {
	initEvent := func(id string) string {
		return fmt.Sprintf(`{"type":"system","subtype":"init","session_id":%q}`, id)
	}
	result := func(id string) string {
		if id == "" {
			return `{"type":"result","subtype":"success","result":"ok","num_turns":1}`
		}
		return fmt.Sprintf(`{"type":"result","subtype":"success","result":"ok","num_turns":1,"session_id":%q}`, id)
	}
	tests := map[string]struct {
		stream []string
		want   string
	}{
		"in the result":              {[]string{result(session)}, session},
		"in the init event only":     {[]string{initEvent(session), result("")}, session},
		"in both, the result wins":   {[]string{initEvent(otherSession), result(session)}, session},
		"nowhere":                    {[]string{result("")}, ""},
		"not a UUID in the result":   {[]string{result("s")}, ""},
		"not a UUID in the init":     {[]string{initEvent("../etc/passwd"), result("")}, ""},
		"in another system event":    {[]string{`{"type":"system","subtype":"status","session_id":"` + session + `"}`, result("")}, ""},
		"in the TD-5 turn-limit end": {[]string{initEvent(session), `{"type":"result","subtype":"error_max_turns","is_error":true,"result":null,"num_turns":2,"session_id":"` + session + `"}`}, session},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			res, err := ParseResult([]byte(strings.Join(tc.stream, "\n")))
			if err != nil {
				t.Fatal(err)
			}
			if res.SessionID != tc.want {
				t.Errorf("SessionID = %q, want %q", res.SessionID, tc.want)
			}
		})
	}
}

func TestArgsOfAResume(t *testing.T) {
	req := delegatingRequest(true, 20)
	req.Agent.Effort = "high"
	in := InputFiles{Prompt: "/tmp/p", Agents: "/tmp/a"}
	first := Args(req, in)
	tests := map[string]struct {
		resume   string
		maxTurns int
		want     []string
	}{
		"the agent's own turns": {"", 0, first},
		"a turn limit alone":    {"", 3, withTurns(first, "3")},
		"a resume":              {session, 0, append(slices.Clone(first), "--resume", session)},
		"a resume with turns":   {session, 3, append(withTurns(first, "3"), "--resume", session)},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			r := req
			r.Resume, r.MaxTurns = tc.resume, tc.maxTurns
			if got := Args(r, in); !slices.Equal(got, tc.want) {
				t.Errorf("Args =\n%q\nwant\n%q", got, tc.want)
			}
		})
	}
}

// withTurns is args with the value of --max-turns replaced.
func withTurns(args []string, turns string) []string {
	out := slices.Clone(args)
	out[slices.Index(out, "--max-turns")+1] = turns
	return out
}

// A resume runs the first call's command line, plus --resume and with its own --max-turns, with the
// same input files, the task on stdin and the same working directory (FR-2, NFR-1, AC-3).
func TestClaudeCLIResumesWithTheFirstCallsArguments(t *testing.T) {
	dir := t.TempDir()
	run := func(resume string, maxTurns int, task string) (rec string) {
		t.Helper()
		rec = t.TempDir()
		bin := fakeClaude(t, rec, `cat > "$rec/stdin"`+"\n"+printResult)
		req := delegatingRequest(true, 20)
		req.Agent.Prompt, req.Agent.Timeout, req.Agent.Effort, req.Dir = "Be brief.", time.Minute, "high", dir
		req.Task, req.Resume, req.MaxTurns = task, resume, maxTurns
		if _, err := (&ClaudeCLI{Bin: bin}).Run(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		return rec
	}
	first := run("", 0, "do it")
	resumed := run(session, 3, "go on")

	// The paths of the input files differ from run to run: compare them by content.
	argv := func(rec string) []string {
		lines := strings.Split(strings.TrimSuffix(readRec(t, rec, "argv"), "\n"), "\n")
		for i, l := range lines {
			switch l {
			case readRec(t, rec, "prompt.path"):
				lines[i] = "<prompt>"
			case readRec(t, rec, "agents.path"):
				lines[i] = "<agents>"
			}
		}
		return lines
	}
	want := append(withTurns(argv(first), "3"), "--resume", session)
	if got := argv(resumed); !slices.Equal(got, want) {
		t.Errorf("resume argv =\n%q\nwant\n%q", got, want)
	}
	for _, f := range []string{"prompt", "agents", "cwd"} {
		if a, b := readRec(t, first, f), readRec(t, resumed, f); a != b {
			t.Errorf("%s: resume %q, first call %q", f, b, a)
		}
	}
	if got := readRec(t, resumed, "stdin"); got != "go on" {
		t.Errorf("stdin = %q, want the resume's task", got)
	}
}

// A Resume that is not a UUID is refused before anything starts, and the error does not quote it
// (NFR-2, AC-38).
func TestClaudeCLIRefusesAResumeThatIsNotAUUID(t *testing.T) {
	for _, id := range []string{"session-42", "--dangerously-skip-permissions", session + " x"} {
		t.Run(id, func(t *testing.T) {
			rec := t.TempDir()
			bin := fakeClaude(t, rec, `touch "$rec/started"`+"\n"+printResult)
			_, err := (&ClaudeCLI{Bin: bin}).Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Task: "t", Dir: t.TempDir(), Resume: id})
			var re *ResumeError
			if !errors.As(err, &re) || re.Agent != "x" {
				t.Fatalf("Run: %v, want a ResumeError", err)
			}
			if strings.Contains(err.Error(), id) {
				t.Errorf("the error %q holds the session id", err)
			}
			if _, err := os.Stat(filepath.Join(rec, "started")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the process started: %v", err)
			}
		})
	}
}

// How each end of a call is reported: the turn limit, a failed resume and the usage limit get their
// typed errors; every other failure keeps today's text (NFR-4, EC-2, EC-10).
func TestClaudeCLIRunErrors(t *testing.T) {
	const (
		maxTurns    = `{"type":"result","subtype":"error_max_turns","is_error":true,"result":null,"num_turns":4,"duration_ms":900,"total_cost_usd":0.4,"session_id":"` + session + `"}`
		unknown     = `{"type":"result","subtype":"error_during_execution","is_error":true,"num_turns":0,"duration_ms":120,"total_cost_usd":0,"session_id":"` + otherSession + `"}`
		noSession   = "No conversation found with session ID: " + session
		limitStream = `{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1797703200}}` + "\n" +
			`{"type":"result","subtype":"success","is_error":true,"num_turns":0,"result":"You've hit your 5-hour limit"}`
	)
	type want int
	const (
		ok want = iota
		turnLimit
		resumeErr
		usageLimit
		plain
	)
	tests := map[string]struct {
		stream, stderr string
		exit           int
		resume         string
		auth           string
		want           want
		// text is the error's text; checked when set.
		text      string
		wantTurns int
		wantCost  float64
		wantDur   time.Duration
	}{
		"a turn-limit stop": {
			stream: maxTurns, exit: 1, want: turnLimit, text: "agent x stopped: error_max_turns",
			wantTurns: 4, wantCost: 0.4, wantDur: 900 * time.Millisecond,
		},
		"a turn-limit stop with a text": {
			stream: `{"type":"result","subtype":"error_max_turns","is_error":true,"result":"half done","num_turns":4}`,
			exit:   1, want: turnLimit, text: "agent x stopped: error_max_turns", wantTurns: 4,
		},
		"a resumed call at its turn limit": {
			stream: maxTurns, exit: 1, resume: session, want: turnLimit, text: "agent x stopped: error_max_turns",
			wantTurns: 4, wantCost: 0.4, wantDur: 900 * time.Millisecond,
		},
		// TD-5: a resume of an unknown session.
		"a resume of an unknown session": {
			stream: unknown, stderr: noSession, exit: 1, resume: session, want: resumeErr, wantDur: 120 * time.Millisecond,
		},
		"a resume with no result event": {
			stderr: noSession, exit: 1, resume: session, want: resumeErr,
		},
		"a resume that prints nothing and exits 0": {
			resume: session, want: resumeErr,
		},
		"a resume with an error after some turns": {
			stream: `{"type":"result","subtype":"error_during_execution","is_error":true,"num_turns":2,"total_cost_usd":0.1}`,
			exit:   1, resume: session, want: plain, text: "agent x stopped: error_during_execution", wantTurns: 2, wantCost: 0.1,
		},
		// EC-2: the usage limit is checked first.
		"a resume stopped by the usage limit": {
			stream: limitStream, exit: 1, resume: session, auth: AuthOAuthToken, want: usageLimit,
		},
		"a fresh call with an error and no turn": {
			stream: unknown, stderr: noSession, exit: 1, want: plain, text: "agent x stopped: error_during_execution",
			wantDur: 120 * time.Millisecond,
		},
		"a fresh call with no result event": {
			stderr: "boom", exit: 1, want: plain, text: "claude: exit status 1: boom",
		},
		"a resume that works": {
			stream: `{"type":"result","subtype":"success","result":"done","num_turns":2,"total_cost_usd":0.2,"session_id":"` + session + `"}`,
			resume: session, want: ok, wantTurns: 2, wantCost: 0.2,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			stream := filepath.Join(dir, "stream.jsonl")
			if err := os.WriteFile(stream, []byte(tc.stream), 0o644); err != nil {
				t.Fatal(err)
			}
			bin := fakeClaude(t, t.TempDir(), fmt.Sprintf("cat '%s'\nprintf '%%s\\n' '%s' >&2\nexit %d", stream, tc.stderr, tc.exit))
			cli := &ClaudeCLI{Bin: bin, Auth: tc.auth, Env: []string{"PATH=" + os.Getenv("PATH")}, Now: func() time.Time { return utc("2026-12-19 14:00") }}
			res, err := cli.Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Task: "t", Dir: t.TempDir(), Resume: tc.resume})
			var tl *TurnLimitError
			var re *ResumeError
			_, isLimit := UsageLimit(err)
			got := plain
			switch {
			case err == nil:
				got = ok
			case errors.As(err, &tl):
				got = turnLimit
			case errors.As(err, &re):
				got = resumeErr
			case isLimit:
				got = usageLimit
			}
			if got != tc.want {
				t.Fatalf("Run error = %v (%T), want kind %d", err, err, tc.want)
			}
			if tc.text != "" && err.Error() != tc.text {
				t.Errorf("error text = %q, want %q", err, tc.text)
			}
			if err != nil && (strings.Contains(err.Error(), session) || strings.Contains(err.Error(), otherSession)) {
				t.Errorf("the error %q holds a session id", err)
			}
			if res.Turns != tc.wantTurns || res.CostUSD != tc.wantCost || res.Duration != tc.wantDur {
				t.Errorf("result figures = %d turns, $%v, %s; want %d, $%v, %s", res.Turns, res.CostUSD, res.Duration, tc.wantTurns, tc.wantCost, tc.wantDur)
			}
			if tl != nil && (tl.Agent != "x" || tl.Result.Turns != res.Turns || tl.Result.SessionID != res.SessionID) {
				t.Errorf("TurnLimitError = %+v, want agent x and the call's result", tl)
			}
			if re != nil && re.Agent != "x" {
				t.Errorf("ResumeError = %+v, want agent x", re)
			}
		})
	}
}

// The reason of a ResumeError quotes the end of stderr with the session id masked, even where the cut
// to its last 500 bytes falls inside the id.
func TestResumeReasonMasksTheSessionID(t *testing.T) {
	stderr := "No conversation found with session ID: " + session + strings.Repeat("x", 490)
	got := resumeReason("no result event", session, errors.New("exit status 1"), stderr)
	if strings.Contains(got, session[len(session)-10:]) || !strings.HasPrefix(got, "no result event: exit status 1: ") {
		t.Errorf("resumeReason = %q", got)
	}
}
