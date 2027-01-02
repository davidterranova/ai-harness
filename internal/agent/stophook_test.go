package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// #423 AC-11: --settings is on the command line exactly when the call has a hook, a resume included.
func TestArgsPassTheStopHookSettings(t *testing.T) {
	req := Request{Agent: Agent{Name: "x", Model: "m", MaxTurns: 10}}
	in := InputFiles{Prompt: "/tmp/p"}
	if slices.Contains(Args(req, in), "--settings") {
		t.Error("a call without a hook has --settings")
	}
	in.Settings = "/tmp/ai-harness-hook-1/settings.json"
	for _, resume := range []string{"", "6f1d2c3b-0a4e-4b8f-9c7d-1e2f3a4b5c6d"} {
		req.Resume = resume
		args := Args(req, in)
		i := slices.Index(args, "--settings")
		if i < 0 || i+1 >= len(args) || args[i+1] != in.Settings {
			t.Errorf("resume %q: args %q, want --settings %s", resume, args, in.Settings)
		}
	}
}

// hookClaude is a fake claude that records the stop hook's files as the call sees them, then sets the
// hook's state to blocks (as the hook would) and prints a result.
func hookClaude(t *testing.T, rec, blocks, tail string) string {
	t.Helper()
	return fakeClaude(t, rec, `settings=$(sed -n '/^--settings$/{n;p;}' "$rec/argv")
dir=$(dirname "$settings")
printf '%s' "$dir" > "$rec/hookdir"
ls -ld "$dir" > "$rec/hookdir.ls"
for f in settings hook state; do
  cp "$dir/$f.json" "$rec/$f.json"
  ls -l "$dir/$f.json" > "$rec/$f.ls"
done
printf '{"blocks":`+blocks+`,"reasons":["check `+"`a`"+` failed"]}' > "$dir/state.json"
`+tail)
}

// #423 FR-3, FR-4, FR-12, AC-12: each call writes the settings, the configuration and a new state, in
// a 0700 directory outside the checkout, with 0600 files, removes them after the call whatever its
// outcome, and reads the state back into the result.
func TestClaudeCLIWritesTheStopHookFiles(t *testing.T) {
	tests := map[string]struct {
		tail     string
		tmpInDir bool
		fails    bool
	}{
		"a run that succeeds":    {tail: printResult},
		"a run that fails":       {tail: "exit 1", fails: true},
		"TMPDIR in the checkout": {tail: printResult, tmpInDir: true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dir, rec := t.TempDir(), t.TempDir()
			if tc.tmpInDir {
				t.Setenv("TMPDIR", filepath.Join(dir, "tmp"))
			}
			bin := hookClaude(t, rec, "1", tc.tail)
			exe := "/opt/harness it's/harness"
			sb := &HookSandbox{Policy: "/run/policy.json", Socket: "/run/proxy.sock", RunDir: "/run", Bwrap: "/usr/bin/bwrap"}
			cli := &ClaudeCLI{Bin: bin, HookExe: exe, HookSandbox: sb}
			// The job deadline ends before the agent's timeout: it is the call's end.
			end := time.Now().Add(30 * time.Second)
			ctx, cancel := context.WithDeadline(context.Background(), end)
			defer cancel()
			req := Request{Agent: Agent{Name: "implementer", Timeout: time.Minute}, Task: "t", Dir: dir,
				StopHook: &StopHook{Mode: HookChecks, Checks: []string{"go vet ./...", "go test ./..."}}}
			res, err := cli.Run(ctx, req)
			if (err != nil) != tc.fails {
				t.Fatalf("Run: %v, want failure %t", err, tc.fails)
			}
			if !tc.fails && (res.StopHook == nil || res.StopHook.Blocks != 1 || len(res.StopHook.Reasons) != 1) {
				t.Errorf("result stop hook = %+v, want the state the hook left", res.StopHook)
			}

			hookDir := readRec(t, rec, "hookdir")
			if ls := readRec(t, rec, "hookdir.ls"); !strings.HasPrefix(ls, "drwx------") {
				t.Errorf("hook directory: %q, want mode 0700", ls)
			}
			if strings.HasPrefix(hookDir, dir+string(filepath.Separator)) {
				t.Errorf("hook directory %s lies in the checkout %s", hookDir, dir)
			}
			if tc.tmpInDir && filepath.Dir(hookDir) != "/tmp" {
				t.Errorf("hook directory %s, want it in /tmp", hookDir)
			}
			for _, f := range []string{"settings", "hook", "state"} {
				if ls := readRec(t, rec, f+".ls"); !strings.HasPrefix(ls, "-rw-------") {
					t.Errorf("%s file: %q, want mode 0600", f, ls)
				}
			}
			if _, err := os.Stat(hookDir); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("hook directory after the run: %v, want it removed", err)
			}

			var settings struct {
				Hooks struct {
					Stop []struct {
						Hooks []struct {
							Type    string `json:"type"`
							Command string `json:"command"`
							Timeout int    `json:"timeout"`
						} `json:"hooks"`
					} `json:"Stop"`
				} `json:"hooks"`
			}
			if err := json.Unmarshal([]byte(readRec(t, rec, "settings.json")), &settings); err != nil || len(settings.Hooks.Stop) != 1 || len(settings.Hooks.Stop[0].Hooks) != 1 {
				t.Fatalf("settings = %+v, %v; want one Stop hook", settings, err)
			}
			h := settings.Hooks.Stop[0].Hooks[0]
			wantCmd := `'/opt/harness it'\''s/harness' check-hook --config '` + filepath.Join(hookDir, "hook.json") + `'`
			if h.Type != "command" || h.Command != wantCmd || h.Timeout != 60 {
				t.Errorf("hook = %+v, want command %s with the call's timeout", h, wantCmd)
			}

			var cfg HookConfig
			if err := json.Unmarshal([]byte(readRec(t, rec, "hook.json")), &cfg); err != nil {
				t.Fatal(err)
			}
			if cfg.V != 2 || cfg.Mode != HookChecks || !slices.Equal(cfg.Checks, req.StopHook.Checks) || cfg.Dir != dir ||
				cfg.State != filepath.Join(hookDir, "state.json") || !cfg.CallEnd.Equal(end) || cfg.Sandbox == nil || cfg.Sandbox.Policy != sb.Policy || cfg.Sandbox.Socket != sb.Socket || cfg.Sandbox.Bwrap != sb.Bwrap {
				t.Errorf("hook config = %+v, want the request's checks, the checkout, the state, the job's sandbox and the call's end %s", cfg, end)
			}
			if got := readRec(t, rec, "state.json"); got != `{"blocks":0,"reasons":[]}` {
				t.Errorf("state at the start of the call = %s, want 0 blocks", got)
			}
		})
	}
}

// #468: a delegating call's sandbox configuration names the scout guard's command, byte for byte the
// one of the hook in the --agents file, so the shell prefix runs it outside the sandbox; a call that does
// not delegate names none.
func TestTheScoutGuardCommandMatchesTheSandboxConfiguration(t *testing.T) {
	exe := "/opt/harness it's/harness"
	sb := &HookSandbox{Policy: "/run/policy.json", Socket: "/run/proxy.sock", RunDir: "/run", Bwrap: "/usr/bin/bwrap", HostTmp: "/tmp"}
	for name, d := range map[string]Delegation{"on": delegatingRequest(20).Delegation, "off": {Off: ReasonCatalog}} {
		t.Run(name, func(t *testing.T) {
			req := delegatingRequest(20)
			req.Delegation = d
			req.Dir = t.TempDir()
			h, err := writeHookFiles(context.Background(), req, exe, sb)
			if err != nil {
				t.Fatal(err)
			}
			defer h.remove()
			cfg, err := ReadHookSandbox(filepath.Join(h.dir, SandboxPrefixConfig))
			if err != nil {
				t.Fatal(err)
			}
			in, remove, err := writeInputFiles(req, scoutGuard(exe))
			if err != nil {
				t.Fatal(err)
			}
			defer remove()
			if !d.On {
				if cfg.GuardCommand != "" || in.Agents != "" {
					t.Errorf("guard command %q, agents file %q; want none without delegation", cfg.GuardCommand, in.Agents)
				}
				return
			}
			b, err := os.ReadFile(in.Agents)
			if err != nil {
				t.Fatal(err)
			}
			var defs map[string]subagentDef
			if err := json.Unmarshal(b, &defs); err != nil {
				t.Fatal(err)
			}
			hooks := defs[SubagentScout].Hooks["PreToolUse"]
			if len(hooks) != 1 || len(hooks[0].Hooks) != 1 {
				t.Fatalf("scout hooks = %+v, want one", defs[SubagentScout].Hooks)
			}
			want := `'/opt/harness it'\''s/harness' scout-guard`
			if got := hooks[0].Hooks[0].Command; got != want || cfg.GuardCommand != want {
				t.Errorf("hook command %q, sandbox guard command %q; want both %q", got, cfg.GuardCommand, want)
			}
		})
	}
}

// #547 TD-1: a call's full-text directory reaches its shell prefix's sandbox configuration only, never
// the Stop hook's configuration, whose checks bind nothing; a call without one names none.
func TestTheFullTextsReachTheShellPrefixOnly(t *testing.T) {
	sb := &HookSandbox{Policy: "/run/policy.json", Socket: "/run/proxy.sock", RunDir: "/run", Bwrap: "/usr/bin/bwrap", HostTmp: "/tmp"}
	for name, texts := range map[string]string{"with full texts": "/tmp/harness-text-1", "without": ""} {
		t.Run(name, func(t *testing.T) {
			req := Request{Agent: Agent{Name: "implementer"}, Dir: t.TempDir(), Texts: texts, StopHook: &StopHook{Mode: HookChecks, Checks: []string{"true"}}}
			h, err := writeHookFiles(context.Background(), req, "/usr/bin/harness", sb)
			if err != nil {
				t.Fatal(err)
			}
			defer h.remove()
			call, err := ReadHookSandbox(filepath.Join(h.dir, SandboxPrefixConfig))
			if err != nil {
				t.Fatal(err)
			}
			if call.Texts != texts {
				t.Errorf("sandbox.json texts = %q, want %q", call.Texts, texts)
			}
			hook, err := ReadHookConfig(filepath.Join(h.dir, "hook.json"))
			if err != nil {
				t.Fatal(err)
			}
			if hook.Sandbox == nil || hook.Sandbox.Texts != "" {
				t.Errorf("hook.json sandbox = %+v, want the job's sandbox with no full texts", hook.Sandbox)
			}
			if sb.Texts != "" {
				t.Errorf("the job's sandbox was changed: texts %q", sb.Texts)
			}
		})
	}
}

// #423 FR-4: every call starts with a new state of 0 blocks, whatever the previous call's hook did.
func TestEachCallGetsANewHookState(t *testing.T) {
	rec := t.TempDir()
	bin := hookClaude(t, rec, "2", printResult)
	cli := &ClaudeCLI{Bin: bin, HookExe: "/usr/bin/harness"}
	req := Request{Agent: Agent{Name: "reproducer", Timeout: time.Minute}, Task: "t", Dir: t.TempDir(), StopHook: &StopHook{Mode: HookTest}}
	for i := range 2 {
		if i == 1 {
			req.Resume = "6f1d2c3b-0a4e-4b8f-9c7d-1e2f3a4b5c6d"
		}
		res, err := cli.Run(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if got := readRec(t, rec, "state.json"); got != `{"blocks":0,"reasons":[]}` {
			t.Errorf("call %d: state at the start = %s, want 0 blocks", i+1, got)
		}
		if res.StopHook == nil || res.StopHook.Blocks != 2 {
			t.Errorf("call %d: result stop hook = %+v, want 2 blocks", i+1, res.StopHook)
		}
	}
}

// #847 TD-9, EC-9: the state keeps the unstable checks, is replaced with nothing left beside it, and one
// that cannot be read is told apart from an empty one.
func TestTheHookStateTellsUnreadFromEmpty(t *testing.T) {
	dir := t.TempDir()
	h := &hookFiles{state: filepath.Join(dir, "state.json"), hook: true}
	if o := h.outcome(); o == nil || o.Unread == nil {
		t.Errorf("outcome of a missing state = %+v, want why it was not read", o)
	}
	var st HookOutcome
	for _, want := range [][]UnstableCheck{nil, {{"a", "old"}}, {{"a", "new"}}, {{"a", "new"}, {"b", "x"}}} {
		if len(want) > 0 {
			st.AddUnstable(want[len(want)-1])
		}
		if err := WriteHookState(h.state, st); err != nil {
			t.Fatal(err)
		}
		if o := h.outcome(); o == nil || o.Unread != nil || !slices.Equal(o.Unstable, want) {
			t.Errorf("outcome = %+v, want the unstable checks %+v", o, want)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("the directory holds %v, %v; want the state alone", entries, err)
	}
	if err := os.WriteFile(h.state, []byte(`{"blocks":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if o := h.outcome(); o == nil || o.Unread == nil {
		t.Errorf("outcome of a state cut short = %+v, want why it was not read", o)
	}
}

// A call without a hook passes no --settings and reports no hook outcome; a hook without the harness
// executable starts nothing.
func TestClaudeCLIWithoutAStopHook(t *testing.T) {
	rec := t.TempDir()
	bin := fakeClaude(t, rec, printResult)
	res, err := (&ClaudeCLI{Bin: bin, HookExe: "/usr/bin/harness"}).Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Task: "t", Dir: t.TempDir()})
	if err != nil || res.StopHook != nil || strings.Contains(readRec(t, rec, "argv"), "--settings") {
		t.Errorf("res %+v, err %v, argv %q; want no hook", res.StopHook, err, readRec(t, rec, "argv"))
	}

	rec = t.TempDir()
	bin = fakeClaude(t, rec, `touch "$rec/started"`+"\n"+printResult)
	_, err = (&ClaudeCLI{Bin: bin}).Run(context.Background(), Request{Agent: Agent{Name: "x", Timeout: time.Minute}, Task: "t", Dir: t.TempDir(), StopHook: &StopHook{Mode: HookTest}})
	var se *StartError
	if !errors.As(err, &se) {
		t.Errorf("err = %v, want a *StartError", err)
	}
	if _, err := os.Stat(filepath.Join(rec, "started")); !errors.Is(err, os.ErrNotExist) {
		t.Error("the CLI started without the harness executable for its hook")
	}
}

// #423 FR-14: the hook's configuration is checked when it is read.
func TestReadHookConfig(t *testing.T) {
	dir := t.TempDir()
	tests := map[string]struct {
		content string
		want    string
	}{
		"valid":                  {`{"v":2,"mode":"test","dir":"/w","state":"/s"}`, ""},
		"valid, with a sandbox":  {`{"v":2,"mode":"test","dir":"/w","state":"/s","sandbox":{"policy":"/r/p.json","socket":"/r/s"}}`, ""},
		"not JSON":               {`{`, "parse the hook configuration"},
		"#448: version 1 before": {`{"v":1,"mode":"test","dir":"/w","state":"/s"}`, "version 1"},
		"other version":          {`{"v":3,"mode":"test","dir":"/w","state":"/s"}`, "version 3"},
		"unknown mode":           {`{"v":2,"mode":"lint","dir":"/w","state":"/s"}`, `unknown mode "lint"`},
		"no state":               {`{"v":2,"mode":"checks","dir":"/w"}`, "no dir or no state"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, strings.ReplaceAll(name, " ", "-")+".json")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := ReadHookConfig(path)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
	if _, err := ReadHookConfig(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("a missing configuration reads")
	}
}
