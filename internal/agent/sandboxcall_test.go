package agent

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TD-4, EC-4, AC-20: a call is refused when the checkout's Claude settings hold a refused key, and the
// refusal names the file and the key; other settings pass.
func TestCheckRepoSettings(t *testing.T) {
	tests := []struct {
		name, file, content string
		wantKey             string
	}{
		{"no settings", "", "", ""},
		{"permissions only", "settings.json", `{"permissions":{"allow":["Bash(go test:*)"]}}`, ""},
		{"hooks", "settings.json", `{"hooks":{}}`, "hooks"},
		{"env", "settings.local.json", `{"env":{"A":"b"}}`, "env"},
		{"sandbox", "settings.json", `{"sandbox":{"enabled":false}}`, "sandbox"},
		{"statusLine", "settings.local.json", `{"statusLine":{}}`, "statusLine"},
		{"helper", "settings.json", `{"apiKeyHelper":"x"}`, "apiKeyHelper"},
		{"not an object", "settings.json", `[]`, "not a JSON object"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.file != "" {
				if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, ".claude", tt.file), []byte(tt.content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := CheckRepoSettings(dir)
			if tt.wantKey == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if err == nil || !CannotStart(err) || !strings.Contains(err.Error(), tt.wantKey) || !strings.Contains(err.Error(), tt.file) {
				t.Fatalf("err = %v, want a start error naming %s and %s", err, tt.file, tt.wantKey)
			}
		})
	}
}

// TD-1, FR-1, FR-24, FR-25: with the job's sandbox, every call gets a settings file whose shell prefix
// runs harness sandbox-exec, with or without a Stop hook, and a temporary directory for the CLI; the
// engine's files lie outside the checkout.
func TestCallFilesCarryTheShellPrefix(t *testing.T) {
	sb := &HookSandbox{Policy: "/run/p.json", Socket: "/run/s.sock", RunDir: "/run", Bwrap: "/usr/bin/bwrap", HostTmp: "/tmp"}
	for _, hook := range []*StopHook{nil, {Mode: HookChecks, Checks: []string{"make check"}}} {
		dir := t.TempDir()
		h, err := writeHookFiles(context.Background(), Request{Dir: dir, StopHook: hook}, "/opt/harness", sb)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(h.settingsPath())
		if err != nil {
			t.Fatal(err)
		}
		var settings struct {
			Env   map[string]string `json:"env"`
			Hooks struct {
				Stop []struct {
					Hooks []struct {
						Command string `json:"command"`
					} `json:"hooks"`
				} `json:"Stop"`
			} `json:"hooks"`
		}
		if err := json.Unmarshal(b, &settings); err != nil {
			t.Fatal(err)
		}
		prefix := settings.Env["CLAUDE_CODE_SHELL_PREFIX"]
		if prefix != filepath.Join(h.dir, ShellPrefixScript) {
			t.Errorf("prefix = %q, want the call's script", prefix)
		}
		if script, err := os.ReadFile(prefix); err != nil || !strings.Contains(string(script), "exec '/opt/harness' sandbox-exec --sandbox ") {
			t.Errorf("prefix script = %q, %v", script, err)
		}
		if (len(settings.Hooks.Stop) != 0) != (hook != nil) {
			t.Errorf("hooks = %+v with stop hook %v", settings.Hooks, hook)
		}
		if (h.outcome() != nil) != (hook != nil) {
			t.Errorf("outcome with stop hook %v: %v", hook, h.outcome())
		}
		got, err := ReadHookSandbox(filepath.Join(h.dir, SandboxPrefixConfig))
		if err != nil || got.Policy != sb.Policy || got.Socket != sb.Socket || got.HostTmp != sb.HostTmp {
			t.Errorf("sandbox configuration = %+v, %v", got, err)
		}
		// AC-12: the sandbox configuration names the exact hook command of the settings, and its
		// configuration, so the shell prefix runs that command, and only it, as check-hook.
		if hook == nil {
			if got.HookCommand != "" || got.HookConfig != "" {
				t.Errorf("a call without a Stop hook names one: %+v", got)
			}
		} else if cmd := settings.Hooks.Stop[0].Hooks[0].Command; got.HookCommand != cmd || got.HookConfig != filepath.Join(h.dir, "hook.json") {
			t.Errorf("sandbox configuration hook = %q, %q; settings hook %q", got.HookCommand, got.HookConfig, cmd)
		}
		if st, err := os.Stat(h.tmpDir()); err != nil || !st.IsDir() || strings.HasPrefix(h.tmpDir(), dir) {
			t.Errorf("tmp %q: %v", h.tmpDir(), err)
		}
		h.remove()
	}
}

// #461 FR-4: the call's sandbox configuration and its hook configuration carry the request's base, which
// the shell prefix and check-hook turn into HARNESS_BASE; the job's sandbox is left as it was.
func TestCallFilesCarryTheRunsBase(t *testing.T) {
	sb := &HookSandbox{Policy: "/run/p.json", Socket: "/run/s.sock", RunDir: "/run", Bwrap: "/usr/bin/bwrap", HostTmp: "/tmp"}
	for _, base := range []string{"feature/442-x", ""} {
		h, err := writeHookFiles(context.Background(), Request{Dir: t.TempDir(), Base: base, StopHook: &StopHook{Mode: HookChecks, Checks: []string{"make check"}}}, "/opt/harness", sb)
		if err != nil {
			t.Fatal(err)
		}
		prefix, err := ReadHookSandbox(filepath.Join(h.dir, SandboxPrefixConfig))
		if err != nil || prefix.Base != base {
			t.Errorf("sandbox configuration base = %+v, %v; want %q", prefix, err, base)
		}
		hook, err := ReadHookConfig(filepath.Join(h.dir, "hook.json"))
		if err != nil || hook.Sandbox == nil || hook.Sandbox.Base != base {
			t.Errorf("hook configuration sandbox = %+v, %v; want base %q", hook.Sandbox, err, base)
		}
		h.remove()
	}
	if sb.Base != "" {
		t.Errorf("the job's sandbox was changed: %+v", sb)
	}
}

// The CLI runs CLAUDE_CODE_SHELL_PREFIX as one program, with the command as its one argument (a
// prefix with arguments of its own made every Bash call fail with status 127). The prefix is an
// executable script that hands harness sandbox-exec its options and the command, unchanged, as the
// argument after `--`, whatever quotes or spaces the paths and the command hold.
func TestShellPrefixIsOneExecutable(t *testing.T) {
	bin := t.TempDir()
	out := filepath.Join(bin, "args")
	exe := filepath.Join(bin, "it's harness")
	fake := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > " + shellQuote(out) + "\n"
	if err := os.WriteFile(exe, []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "check out's")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	h, err := writeHookFiles(context.Background(), Request{Dir: dir}, exe, &HookSandbox{Policy: "/run/p.json"})
	if err != nil {
		t.Fatal(err)
	}
	defer h.remove()
	b, err := os.ReadFile(h.settingsPath())
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal(b, &settings); err != nil {
		t.Fatal(err)
	}
	prefix := settings.Env["CLAUDE_CODE_SHELL_PREFIX"]
	if st, err := os.Stat(prefix); err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Fatalf("prefix %q is not an executable file: %v", prefix, err)
	}
	command := `go test ./... && echo "it's done" | head -1`
	if err := exec.Command(prefix, command).Run(); err != nil {
		t.Fatalf("run the prefix: %v", err)
	}
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{"sandbox-exec", "--sandbox", filepath.Join(h.dir, SandboxPrefixConfig),
		"--dir", dir, "--tmp", h.tmpDir(), "--", command}, "\n") + "\n"
	if string(got) != want {
		t.Errorf("harness got\n%s\nwant\n%s", got, want)
	}
}

// A call with neither a Stop hook nor a sandbox gets no settings file; one with a sandbox and no
// executable cannot start.
func TestCallFilesWithoutSandbox(t *testing.T) {
	h, err := writeHookFiles(context.Background(), Request{Dir: t.TempDir()}, "", nil)
	if err != nil || h != nil {
		t.Fatalf("h = %v, err = %v", h, err)
	}
	if _, err := writeHookFiles(context.Background(), Request{Dir: t.TempDir()}, "", &HookSandbox{}); !CannotStart(err) {
		t.Fatalf("err = %v, want a start error", err)
	}
}

// TD-4, FR-5, FR-12, FR-20: the engine's deny rules cover the checkout's Claude settings, the Claude
// configuration of home, the engine's files and /proc, in code.
func TestEngineDeniedCoversTheCredential(t *testing.T) {
	for _, want := range []string{"Edit(.claude/**)", "Write(.claude/**)", "Read(~/.claude/**)", "Grep(~/.claude/**)",
		"Read(//tmp/ai-harness-*/**)", "Read(//proc/**)", "Grep(//proc/**)", "Write(.git/config)"} {
		if !slices.Contains(engineDenied, want) {
			t.Errorf("engineDenied lacks %s", want)
		}
	}
}

// TD-3, FR-3: the child gets the nonce and the proxy's URL, never the credential.
func TestProxiedEnv(t *testing.T) {
	for _, mode := range AuthModes {
		secret := SecretFor(mode)
		env := ProxiedEnv([]string{"PATH=/bin", secret + "=real", "ANTHROPIC_BASE_URL=https://x"}, mode, ProxyCredential{BaseURL: "http://127.0.0.1:1", Nonce: "n"})
		want := []string{"PATH=/bin", secret + "=n", "ANTHROPIC_BASE_URL=http://127.0.0.1:1"}
		if !slices.Equal(env, want) {
			t.Errorf("%s: env = %v, want %v", mode, env, want)
		}
		if got := Credential([]string{"A=b", secret + "=real"}, mode); got != "real" {
			t.Errorf("%s: Credential = %q", mode, got)
		}
	}
}
