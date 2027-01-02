package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The modes of a Stop hook (#423).
const (
	// HookChecks runs the project's checks at each stop.
	HookChecks = "checks"
	// HookTest runs the command of the agent's `TEST:` line at each stop.
	HookTest = "test"
)

// MaxHookBlocks is how often the Stop hook of one call may block a stop (#423, FR-9).
const MaxHookBlocks = 2

// HookConfigVersion is the version of the hook configuration format: the same binary writes and reads it.
const HookConfigVersion = 2

// HookSandbox is the job's sandbox as the engine settled it at the job's start (#448): the policy
// file and the egress proxy's socket in the engine's run directory, bwrap, and the toolchain caches.
// `harness check-hook` builds its check runner from it, never from the checkout's project.yaml.
type HookSandbox struct {
	Policy string   `json:"policy"`
	Socket string   `json:"socket"`
	RunDir string   `json:"run_dir"`
	Bwrap  string   `json:"bwrap"`
	Caches []string `json:"caches,omitempty"`
	// HostTmp is the engine's temporary directory at the job's start, hidden in the sandbox: a process
	// the CLI starts has TMPDIR set to the call's own directory, so it cannot find the host's itself.
	HostTmp string `json:"host_tmp"`
	// CommandTimeout is how long a command of the agent may run before the shell prefix stops it (#812):
	// the limit of the project.yaml loaded at the job's start, never of the checkout's. The prefix runs no
	// command without a positive one. It does not apply to the hooks.
	CommandTimeout time.Duration `json:"command_timeout"`
	// WatchMemory says that the job's memory is watched (ClaudeCLI.Memory): the shell prefix then
	// registers each command, and stops it when the runner asks (#815).
	WatchMemory bool `json:"watch_memory,omitempty"`
	// HookCommand and HookConfig are set in a call's sandbox configuration only, when the call has a
	// Stop hook: the exact command the engine wrote for the hook in the call's settings, and its
	// configuration file. The shell prefix runs that command, and only that one, as `harness check-hook`
	// outside the sandbox, which then runs its checks in the sandbox (TD-1).
	HookCommand string `json:"hook_command,omitempty"`
	HookConfig  string `json:"hook_config,omitempty"`
	// GuardCommand is set in a call's sandbox configuration only, when the call delegates: the exact
	// command of the scout guard's hook in the --agents file (#468). The shell prefix runs that command,
	// and only that one, as `harness scout-guard` outside the sandbox, with the hook input on stdin: the
	// guard reads nothing else, and its exit status must reach the CLI.
	GuardCommand string `json:"guard_command,omitempty"`
	// Base is set in a call's files only: the branch the run's pull request targets (Request.Base). The
	// shell prefix and the Stop hook's checks give their commands HARNESS_BASE=origin/<Base> (#461).
	Base string `json:"base,omitempty"`
	// Texts is set in a call's sandbox configuration only, never in the Stop hook's: the run's
	// directory of full texts (Request.Texts, #466). The shell prefix binds it read-only at its own path,
	// so the agent's Bash, and its subagents', can read the files its task names (#547).
	Texts string `json:"texts,omitempty"`
}

// StopHook is the Stop hook of a call: its mode and, in checks mode, the checks it runs. The engine
// fills it from its own loaded configuration, never from the checkout.
type StopHook struct {
	Mode   string
	Checks []string
}

// HookConfig is the configuration `harness check-hook --config` reads: what the engine wrote for one
// call, in a file outside the checkout.
type HookConfig struct {
	V      int      `json:"v"`
	Mode   string   `json:"mode"`
	Checks []string `json:"checks,omitempty"`
	// Dir is the checkout the checks run in.
	Dir string `json:"dir"`
	// CallEnd is when the call ends: the deadline of its context, the smaller of the agent's timeout
	// and the time left before the job deadline. Zero when the context has none.
	CallEnd time.Time `json:"call_end,omitzero"`
	// State is the path of the hook's state file (a HookOutcome).
	State string `json:"state"`
	// Sandbox is the job's sandbox; without it, the hook runs no check, and the engine's own check
	// step decides.
	Sandbox *HookSandbox `json:"sandbox,omitempty"`
}

// HookOutcome is the state of a call's Stop hook: how often it blocked a stop, and the first line of
// each reason (the check or the test outcome that caused it).
type HookOutcome struct {
	Blocks  int      `json:"blocks"`
	Reasons []string `json:"reasons"`
	// Unstable are the project checks that failed, then passed when the hook ran them again, each once
	// (#847).
	Unstable []UnstableCheck `json:"unstable,omitempty"`
	// Unread is why the state could not be read after the call, which says nothing then; nil when it was
	// read.
	Unread error `json:"-"`
}

// UnstableCheck is a check that a Stop hook found unstable, by its command, with the end of the output of its
// latest failure.
type UnstableCheck struct {
	Check  string `json:"check"`
	Output string `json:"output"`
}

// AddUnstable notes the unstable check c, in the place of an earlier failure of the same check.
func (o *HookOutcome) AddUnstable(c UnstableCheck) {
	if i := slices.IndexFunc(o.Unstable, func(u UnstableCheck) bool { return u.Check == c.Check }); i >= 0 {
		o.Unstable[i] = c
		return
	}
	o.Unstable = append(o.Unstable, c)
}

// ReadHookConfig reads a hook configuration file and checks its version and mode.
func ReadHookConfig(path string) (HookConfig, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return HookConfig{}, fmt.Errorf("read the hook configuration: %w", err)
	}
	var cfg HookConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		return HookConfig{}, fmt.Errorf("parse the hook configuration %s: %w", path, err)
	}
	if cfg.V != HookConfigVersion {
		return HookConfig{}, fmt.Errorf("hook configuration %s: version %d, want %d", path, cfg.V, HookConfigVersion)
	}
	if cfg.Mode != HookChecks && cfg.Mode != HookTest {
		return HookConfig{}, fmt.Errorf("hook configuration %s: unknown mode %q", path, cfg.Mode)
	}
	if cfg.Dir == "" || cfg.State == "" {
		return HookConfig{}, fmt.Errorf("hook configuration %s: no dir or no state", path)
	}
	return cfg, nil
}

// ReadHookSandbox reads the sandbox configuration of a call's shell prefix.
func ReadHookSandbox(path string) (*HookSandbox, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the sandbox configuration: %w", err)
	}
	var sb HookSandbox
	if err := json.Unmarshal(b, &sb); err != nil {
		return nil, fmt.Errorf("parse the sandbox configuration %s: %w", path, err)
	}
	return &sb, nil
}

// ReadHookState reads a hook's state file.
func ReadHookState(path string) (HookOutcome, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return HookOutcome{}, fmt.Errorf("read the hook state: %w", err)
	}
	var st HookOutcome
	if err := json.Unmarshal(b, &st); err != nil {
		return HookOutcome{}, fmt.Errorf("parse the hook state %s: %w", path, err)
	}
	return st, nil
}

// WriteHookState replaces a hook's state file, readable by its owner only, in one step: a hook that is
// killed leaves the state before or the new one, never a part.
func WriteHookState(path string, st HookOutcome) error {
	if st.Reasons == nil {
		st.Reasons = []string{}
	}
	if err := writeWhole(path, st); err != nil {
		return fmt.Errorf("write the hook state: %w", err)
	}
	return nil
}

// The names of the settings, of the Stop hook's configuration and of its state in the call's directory.
const (
	hookSettingsFile = "settings.json"
	hookConfigFile   = "hook.json"
	hookStateFile    = "state.json"
)

// callFiles are the engine's files in the call's directory, as patterns: all it holds but the CLI's
// temporary directory. No Write or Edit of the agent may change them (tempDenied), so a new file of the
// engine there needs its name here.
var callFiles = []string{hookSettingsFile, hookConfigFile, hookStateFile, hookStateFile + wholeSuffix, hookLockFile, SandboxPrefixConfig, ShellPrefixScript,
	runningPrefix + "*", stopRecordPrefix + "*"}

// hookFiles are the per-call files of the engine, in a directory of their own outside the checkout: the
// --settings file, and with a Stop hook its configuration and state, with the job's sandbox the
// sandbox configuration of the shell prefix and the CLI's temporary directory.
type hookFiles struct {
	dir, settings, state string
	// tmp is the CLI's temporary directory, also the sandbox's: the working-directory file the CLI
	// has each command write lands where it reads it (FR-25). Empty without a sandbox.
	tmp string
	// prefix is the shell prefix script, CLAUDE_CODE_SHELL_PREFIX; empty without a sandbox.
	prefix string
	// hook tells whether the call has a Stop hook.
	hook bool
}

// writeHookFiles writes the per-call files of a call that has a StopHook or runs in the job's sandbox
// sb, in a new 0700 directory outside the checkout, each file 0600: the settings file, the hook
// configuration and a new state (0 blocks), and the sandbox configuration of the shell prefix. ctx is
// the call's own context: its deadline is the call's end. It returns nil with neither. exe is the
// harness executable the hook and the shell prefix run.
func writeHookFiles(ctx context.Context, req Request, exe string, sb *HookSandbox) (*hookFiles, error) {
	if req.StopHook == nil && sb == nil {
		return nil, nil
	}
	if exe == "" {
		return nil, &StartError{Reason: "the call has a stop hook or a sandbox, but the runner knows no harness executable to run it"}
	}
	tmp, err := InputDir(os.TempDir(), req.Dir)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(tmp, callDirPrefix+"*") // mode 0700
	if err != nil {
		return nil, fmt.Errorf("make the stop hook's directory of agent %s: %w", req.Agent.Name, err)
	}
	h := &hookFiles{dir: dir, settings: filepath.Join(dir, hookSettingsFile), state: filepath.Join(dir, hookStateFile), hook: req.StopHook != nil}
	if err := h.write(ctx, req, exe, sb); err != nil {
		h.remove()
		return nil, fmt.Errorf("write the stop hook of agent %s: %w", req.Agent.Name, err)
	}
	return h, nil
}

func (h *hookFiles) write(ctx context.Context, req Request, exe string, sb *HookSandbox) error {
	checkoutDir, err := filepath.Abs(req.Dir)
	if err != nil {
		return err
	}
	settings := map[string]any{}
	hookConfig := filepath.Join(h.dir, hookConfigFile)
	if sb != nil {
		withBase := *sb
		withBase.Base = req.Base
		sb = &withBase
		call := *sb
		// The full texts reach the shell prefix only: sb, which the Stop hook's checks get, binds none.
		call.Texts = req.Texts
		if req.StopHook != nil {
			call.HookConfig = hookConfig
			call.HookCommand = hookCommand(exe, hookConfig)
		}
		if req.Delegation.On {
			call.GuardCommand = scoutGuardCommand(exe)
		}
		prefix, err := h.writeSandbox(exe, checkoutDir, &call)
		if err != nil {
			return err
		}
		h.prefix = prefix
		settings["env"] = map[string]any{
			"CLAUDE_CODE_SHELL_PREFIX": prefix,
			bashMaxTimeoutVar:          strconv.FormatInt(bashMaxTimeout(sb.CommandTimeout).Milliseconds(), 10),
		}
	}
	if req.StopHook != nil {
		hook, err := h.writeHook(ctx, req, exe, checkoutDir, hookConfig, sb)
		if err != nil {
			return err
		}
		settings["hooks"] = map[string]any{"Stop": []any{map[string]any{"hooks": []any{hook}}}}
	}
	return writeJSON(h.settings, settings)
}

// hookCommand is the Stop hook's command in the settings: `harness check-hook --config <file>`.
func hookCommand(exe, config string) string {
	return shellQuote(exe) + " check-hook --config " + shellQuote(config)
}

// SandboxPrefixConfig is the file name of the sandbox configuration the shell prefix reads.
const SandboxPrefixConfig = "sandbox.json"

// ShellPrefixScript is the file name of the call's shell prefix, the script CLAUDE_CODE_SHELL_PREFIX names.
const ShellPrefixScript = "shell-prefix"

// writeSandbox writes the sandbox configuration of the call and the shell prefix script, makes the
// CLI's temporary directory, and returns the script's path, the shell prefix (TD-1). The script runs
// `harness sandbox-exec --sandbox <file> --dir <checkout> --tmp <tmp> -- <command>`, the command being
// what the CLI passes it: each command, its hooks' included, as one string (FR-24).
func (h *hookFiles) writeSandbox(exe, checkoutDir string, sb *HookSandbox) (string, error) {
	h.tmp = filepath.Join(h.dir, "tmp")
	if err := os.Mkdir(h.tmp, 0o700); err != nil {
		return "", err
	}
	config := filepath.Join(h.dir, SandboxPrefixConfig)
	if err := writeJSON(config, sb); err != nil {
		return "", err
	}
	// The CLI runs CLAUDE_CODE_SHELL_PREFIX as one program, quoted as a whole, with the command as its
	// one argument: a prefix with arguments of its own is a file that does not exist, and every Bash
	// call fails with status 127. So the prefix is a script of the call's own, which passes the command on.
	script := filepath.Join(h.dir, ShellPrefixScript)
	body := "#!/bin/sh\nexec " + shellQuote(exe) + " sandbox-exec --sandbox " + shellQuote(config) +
		" --dir " + shellQuote(checkoutDir) + " --tmp " + shellQuote(h.tmp) + " -- \"$@\"\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		return "", err
	}
	return script, nil
}

// writeHook writes the Stop hook's configuration and state, and returns the hook of the settings.
func (h *hookFiles) writeHook(ctx context.Context, req Request, exe, checkoutDir, config string, sb *HookSandbox) (map[string]any, error) {
	cfg := HookConfig{V: HookConfigVersion, Mode: req.StopHook.Mode, Checks: req.StopHook.Checks, Dir: checkoutDir, State: h.state, Sandbox: sb}
	if end, ok := ctx.Deadline(); ok {
		cfg.CallEnd = end.UTC()
	}
	if err := writeJSON(config, cfg); err != nil {
		return nil, err
	}
	if err := WriteHookState(h.state, HookOutcome{}); err != nil {
		return nil, err
	}
	hook := map[string]any{
		"type":    "command",
		"command": hookCommand(exe, config),
	}
	// The CLI never cuts the hook sooner than the call would end (A-11): the hook bounds its checks by
	// the call's end itself.
	if secs := int(req.Agent.Timeout / time.Second); secs > 0 {
		hook["timeout"] = secs
	}
	return hook, nil
}

// outcome reads the state the hook left; nil without a hook. A state that cannot be read gives an
// outcome that says so (Unread): the engine's checks decide anyway.
func (h *hookFiles) outcome() *HookOutcome {
	if h == nil || !h.hook {
		return nil
	}
	st, err := ReadHookState(h.state)
	if err != nil {
		return &HookOutcome{Unread: err}
	}
	return &st
}

// settingsPath is the --settings file; "" without a hook.
func (h *hookFiles) settingsPath() string {
	if h == nil {
		return ""
	}
	return h.settings
}

// tmpDir is the CLI's temporary directory, shared with the sandbox; "" without a sandbox.
func (h *hookFiles) tmpDir() string {
	if h == nil {
		return ""
	}
	return h.tmp
}

// remove deletes the hook's directory. A directory left behind lies outside the checkout, readable by
// its owner only; the run's outcome does not depend on it.
func (h *hookFiles) remove() {
	if h != nil {
		_ = os.RemoveAll(h.dir)
	}
}

// writeJSON writes v to a new file, readable by its owner only.
func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	return errors.Join(werr, f.Close())
}

// shellQuote quotes s for sh, which runs the hook's command.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
