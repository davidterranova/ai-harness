package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	_ "time/tzdata" // the zones of the reset texts, whatever the machine has

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

func utc(s string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestParseReset(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]struct {
		text      string
		end       time.Time
		want      time.Time
		wantKnown bool
	}{
		// AC-3, FR-3
		"a time later the same day": {text: "You've hit your 5-hour limit · resets 4:50pm (UTC)", end: utc("2026-12-19 14:00"), want: utc("2026-12-19 16:50"), wantKnown: true},
		// AC-4, EC-1
		"a time earlier in the day is the next day's":  {text: "You've hit your 5-hour limit · resets 4:50pm (UTC)", end: utc("2026-12-19 17:00"), want: utc("2026-12-20 16:50"), wantKnown: true},
		"the time of the end itself is the next day's": {text: "resets 4:50pm (UTC)", end: utc("2026-12-19 16:50"), want: utc("2026-12-20 16:50"), wantKnown: true},
		"an hour alone":        {text: "resets 4pm (UTC)", end: utc("2026-12-19 14:00"), want: utc("2026-12-19 16:00"), wantKnown: true},
		"a 24-hour clock":      {text: "resets 16:50 (UTC)", end: utc("2026-12-19 14:00"), want: utc("2026-12-19 16:50"), wantKnown: true},
		"upper-case PM":        {text: "resets at 4:50PM (UTC)", end: utc("2026-12-19 14:00"), want: utc("2026-12-19 16:50"), wantKnown: true},
		"in the zone it names": {text: "resets 4:50pm (Europe/Paris)", end: utc("2026-12-19 14:00"), want: time.Date(2026, 12, 19, 16, 50, 0, 0, paris), wantKnown: true},
		// 23:30 UTC is already 00:30 on Dec 20 in Paris.
		"the next day in the zone it names":       {text: "resets 12:15am (Europe/Paris)", end: utc("2026-12-19 23:30"), want: time.Date(2026, 12, 21, 0, 15, 0, 0, paris), wantKnown: true},
		"later the same day in the zone it names": {text: "resets 1am (Europe/Paris)", end: utc("2026-12-19 23:30"), want: time.Date(2026, 12, 20, 1, 0, 0, 0, paris), wantKnown: true},
		// AC-5, FR-4
		"a date and a time":      {text: "You've hit your weekly limit · resets Dec 24, 4pm (UTC)", end: utc("2026-12-19 14:00"), want: utc("2026-12-24 16:00"), wantKnown: true},
		"a date at a time":       {text: "resets Dec 24 at 4:30pm (UTC)", end: utc("2026-12-19 14:00"), want: utc("2026-12-24 16:30"), wantKnown: true},
		"a date with its year":   {text: "resets Jan 2, 2027 at 4pm (UTC)", end: utc("2026-12-19 14:00"), want: utc("2027-01-02 16:00"), wantKnown: true},
		"a date early next year": {text: "resets Jan 2, 4pm (UTC)", end: utc("2026-12-30 14:00"), want: utc("2027-01-02 16:00"), wantKnown: true},
		// EC-3
		"a date not after the end stays in the past": {text: "resets Dec 18, 4pm (UTC)", end: utc("2026-12-19 14:00"), want: utc("2026-12-18 16:00"), wantKnown: true},
		// AC-7, FR-5, EC-2
		"no reset in the text": {text: "You've hit your 5-hour limit", end: utc("2026-12-19 14:00"), want: utc("2026-12-19 15:00")},
		"no readable time":     {text: "resets soon (UTC)", end: utc("2026-12-19 14:00"), want: utc("2026-12-19 15:00")},
		"no zone":              {text: "resets 4:50pm", end: utc("2026-12-19 14:00"), want: utc("2026-12-19 15:00")},
		"an unknown zone":      {text: "resets 4:50pm (Mars/Olympus)", end: utc("2026-12-19 14:00"), want: utc("2026-12-19 15:00")},
		"an impossible time":   {text: "resets 13:50pm (UTC)", end: utc("2026-12-19 14:00"), want: utc("2026-12-19 15:00")},
		"an empty text":        {text: "", end: utc("2026-12-19 14:00"), want: utc("2026-12-19 15:00")},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			at, known := parseReset(tc.text, tc.end)
			if !at.Equal(tc.want) || known != tc.wantKnown {
				t.Errorf("parseReset(%q, %s) = %s, %v; want %s, %v", tc.text, tc.end, at.UTC(), known, tc.want.UTC(), tc.wantKnown)
			}
		})
	}
}

func TestFormatReset(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	// TD-7: the date and the time, in UTC.
	if got := FormatReset(time.Date(2026, 12, 24, 17, 0, 0, 0, paris)); got != "2026-12-24 16:00 UTC" {
		t.Errorf("FormatReset = %q, want 2026-12-24 16:00 UTC", got)
	}
}

func TestUsageLimitError(t *testing.T) {
	tests := map[string]struct {
		err  *UsageLimitError
		want string
	}{
		"a known reset":    {err: &UsageLimitError{Agent: "implementer", ResetAt: utc("2026-12-24 16:00")}, want: "the implementer agent reached the usage limit, which resets at 2026-12-24 16:00 UTC"},
		"an unknown reset": {err: &UsageLimitError{Agent: "implementer", ResetAt: utc("2026-12-24 16:00"), Unknown: true}, want: "the implementer agent reached the usage limit, which resets at an unknown time"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := tc.err.Error(); got != tc.want {
				t.Errorf("Error() = %q, want %q", got, tc.want)
			}
			// Part 4 quotes it in the deferral comment, which must not read as a failed run.
			if usage.Failure(tc.err.Error()) {
				t.Errorf("Error() %q holds a failure text of the usage package", tc.err.Error())
			}
			got, ok := UsageLimit(fmt.Errorf("run: %w", tc.err))
			if !ok || got != tc.err {
				t.Errorf("UsageLimit of the wrapped error = %v, %v; want the error itself", got, ok)
			}
		})
	}
	if _, ok := UsageLimit(errors.New("agent x stopped: boom")); ok {
		t.Error("UsageLimit recognised another error")
	}
	if _, ok := UsageLimit(nil); ok {
		t.Error("UsageLimit recognised nil")
	}
}

// fixtureLines is the stream of testdata/usage-limit.jsonl without the lines that hold any of drop.
func fixtureLines(t *testing.T, drop ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "usage-limit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	for line := range strings.SplitSeq(string(b), "\n") {
		if !containsAny(line, drop) {
			keep = append(keep, line)
		}
	}
	return strings.Join(keep, "\n")
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func TestClaudeCLIRecognisesTheUsageLimit(t *testing.T) {
	const rejected = `"status":"rejected"`
	end := utc("2026-12-19 14:00")
	tests := map[string]struct {
		stream string
		auth   string
		// want is the reset time of the UsageLimitError; zero when the error is the generic one.
		want        time.Time
		wantUnknown bool
		wantErr     string
	}{
		// AC-1, AC-2: the event at the limit wins over the text.
		"the saved stream": {stream: fixtureLines(t), auth: AuthOAuthToken, want: utc("2026-12-19 18:00")},
		// The real #307 stop: subtype success, is_error true, and only an allowed event before it.
		"the text alone": {stream: fixtureLines(t, rejected), auth: AuthOAuthToken, want: utc("2026-12-19 16:50")},
		"an event at the limit and a text with no reset": {
			stream: `{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1797703200}}` + "\n" +
				`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"API Error"}`,
			auth: AuthOAuthToken, want: utc("2026-12-19 18:00"),
		},
		"an event at the limit with no reset time": {
			stream: `{"type":"rate_limit_event","rate_limit_info":{"status":"rejected"}}` + "\n" +
				`{"type":"result","is_error":true,"result":"You've hit your 5-hour limit · resets 4:50pm (UTC)"}`,
			auth: AuthOAuthToken, want: utc("2026-12-19 16:50"),
		},
		// AC-7
		"an unreadable reset": {
			stream: `{"type":"result","subtype":"success","is_error":true,"result":"You've hit your 5-hour limit · resets whenever"}`,
			auth:   AuthOAuthToken, want: utc("2026-12-19 15:00"), wantUnknown: true,
		},
		"an event at the limit after the result": {
			stream: `{"type":"result","is_error":true,"result":"API Error"}` + "\n" +
				`{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1797703200}}`,
			auth: AuthOAuthToken, wantErr: "agent x stopped: API Error",
		},
		// AC-46, EC-19: with an API key, a rate-limit error fails as today.
		"an API key":   {stream: fixtureLines(t), auth: AuthAPIKey, wantErr: "agent x stopped: You've hit your 5-hour limit · resets 4:50pm (UTC)"},
		"no auth mode": {stream: fixtureLines(t), wantErr: "agent x stopped: You've hit your 5-hour limit · resets 4:50pm (UTC)"},
		"another error": {
			stream: fixtureLines(t, rejected, "You've hit") + "\n" + `{"type":"result","subtype":"error_max_turns","is_error":true,"result":""}`,
			auth:   AuthOAuthToken, wantErr: "agent x stopped: error_max_turns",
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			stream := filepath.Join(dir, "stream.jsonl")
			if err := os.WriteFile(stream, []byte(tc.stream), 0o644); err != nil {
				t.Fatal(err)
			}
			bin := fakeClaude(t, t.TempDir(), fmt.Sprintf("cat '%s'", stream))
			cli := &ClaudeCLI{Bin: bin, Auth: tc.auth, Env: []string{"PATH=" + os.Getenv("PATH")}, Now: func() time.Time { return end }}
			res, err := cli.Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Dir: t.TempDir()})
			if !res.IsError {
				t.Errorf("result = %+v, want the error result", res)
			}
			lim, ok := UsageLimit(err)
			if tc.wantErr != "" {
				if ok || err == nil || err.Error() != tc.wantErr {
					t.Fatalf("Run error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if !ok {
				t.Fatalf("Run error = %v, want a UsageLimitError", err)
			}
			if lim.Agent != "x" || !lim.ResetAt.Equal(tc.want) || lim.Unknown != tc.wantUnknown || lim.Gated || lim.Raw != res.Text {
				t.Errorf("UsageLimitError = %+v, want agent x, reset %s, unknown %v, raw %q", lim, tc.want, tc.wantUnknown, res.Text)
			}
		})
	}
}

// A run that ends well is no usage-limit stop, whatever the events before it say.
func TestClaudeCLIIgnoresTheLimitOfASuccessfulRun(t *testing.T) {
	bin := fakeClaude(t, t.TempDir(), `printf '%s\n%s\n' '{"type":"rate_limit_event","rate_limit_info":{"status":"rejected","resetsAt":1797703200}}' '{"type":"result","result":"You hit the limit of the tests"}'`)
	res, err := (&ClaudeCLI{Bin: bin, Auth: AuthOAuthToken, Env: []string{"PATH=" + os.Getenv("PATH")}}).Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Dir: t.TempDir()})
	if err != nil || res.IsError {
		t.Fatalf("Run = %+v, %v; want the result and no error", res, err)
	}
}

// subscriptionEnv is env for a call that needs a subscription login (#612, EC-9): with a subscription
// token, env without the API key, which the CLI would prefer; with neither, env as it is, for the local
// login. skip says why there is no such call: an API key alone.
func subscriptionEnv(env []string) (child []string, skip string) {
	if Credential(env, AuthOAuthToken) != "" {
		return ChildEnv(env, AuthOAuthToken), ""
	}
	if Credential(env, AuthAPIKey) != "" {
		return nil, "set CLAUDE_CODE_OAUTH_TOKEN to run this test: it needs a subscription, and with ANTHROPIC_API_KEY alone the CLI emits no rate_limit_event"
	}
	return env, ""
}

// AC-20, EC-9.
func TestSubscriptionEnv(t *testing.T) {
	const token, key, other = "CLAUDE_CODE_OAUTH_TOKEN=a", "ANTHROPIC_API_KEY=b", "PATH=/bin"
	tests := map[string]struct {
		env, want []string
		wantSkip  bool
	}{
		"both variables": {env: []string{token, key, other}, want: []string{token, other}},
		"the token only": {env: []string{token, other}, want: []string{token, other}},
		"the key only":   {env: []string{key, other}, wantSkip: true},
		"a local login":  {env: []string{other}, want: []string{other}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, skip := subscriptionEnv(tc.env)
			if !slices.Equal(got, tc.want) {
				t.Errorf("env = %q, want %q", got, tc.want)
			}
			if tc.wantSkip != strings.Contains(skip, "CLAUDE_CODE_OAUTH_TOKEN") {
				t.Errorf("skip = %q, want one that names CLAUDE_CODE_OAUTH_TOKEN: %t", skip, tc.wantSkip)
			}
		})
	}
}

// The field names of the rate_limit_event every run emits (TD-6). It runs the real claude CLI (opt in
// with HARNESS_CLAUDE_IT=1) and needs a subscription login: with an API key there is no such event.
func TestRateLimitEventFieldsIntegration(t *testing.T) {
	if os.Getenv("HARNESS_CLAUDE_IT") != "1" {
		t.Skip("set HARNESS_CLAUDE_IT=1 to run against the real claude CLI")
	}
	env, skip := subscriptionEnv(os.Environ())
	if skip != "" {
		t.Skip(skip)
	}
	cmd := exec.Command("claude", "-p", "--output-format", "stream-json", "--verbose", "--max-turns", "1", "Reply with the word ok.")
	cmd.Dir, cmd.Env = t.TempDir(), env
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("claude: %v\n%s", err, out)
	}
	var seen bool
	for line := range strings.SplitSeq(string(out), "\n") {
		var ev struct {
			Type string         `json:"type"`
			Info map[string]any `json:"rate_limit_info"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil || ev.Type != "rate_limit_event" {
			continue
		}
		seen = true
		for _, field := range []string{"status", "resetsAt", "rateLimitType"} {
			if _, ok := ev.Info[field]; !ok {
				t.Errorf("rate_limit_info has no %s: %s", field, line)
			}
		}
		if _, ok := ev.Info["resetsAt"].(float64); !ok {
			t.Errorf("resetsAt is not a number of seconds: %s", line)
		}
	}
	if !seen {
		t.Fatalf("no rate_limit_event in the stream (is the CLI logged in with a subscription?):\n%s", out)
	}
	res, err := ParseResult(out)
	if err != nil || res.IsError || res.rateLimit != nil {
		t.Errorf("ParseResult = %+v, %v; want a result with no event at the limit", res, err)
	}
}
