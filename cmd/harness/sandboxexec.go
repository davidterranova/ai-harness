package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/credproxy"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/jobmem"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/memwatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/preflight"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/sandbox"
)

// runSandboxExec is `harness sandbox-exec --socket <proxy socket> -- <command…>`, which bwrap runs
// inside the sandbox (TD-1). It makes itself non-dumpable, starts the bridge from sandbox.ProxyAddr to
// the egress proxy's socket, then runs the command under the seccomp filter (`--filtered`, a second
// sandbox-exec that execs the command) and exits with its status.
func runSandboxExec(ctx context.Context, args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("sandbox-exec", flag.ContinueOnError)
	fs.SetOutput(stderr)
	socket := fs.String("socket", "", "the egress proxy's Unix socket")
	filtered := fs.Bool("filtered", false, "internal: exec the command under the seccomp filter")
	config := fs.String("sandbox", "", "the call's sandbox configuration: run the command in a new sandbox (the shell prefix)")
	dir := fs.String("dir", "", "with --sandbox: the checkout")
	tmp := fs.String("tmp", "", "with --sandbox: the call's temporary directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	argv := fs.Args()
	if len(argv) == 0 {
		return errors.New("sandbox-exec: no command")
	}
	if *config != "" {
		err := runShellPrefix(ctx, *config, *dir, *tmp, argv, os.Stdin, os.Stdout, os.Stderr)
		if errors.As(err, new(*commandStopError)) {
			os.Exit(commandStopStatus) // the reason is on stderr already
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.ExitCode())
		}
		return err
	}
	if *filtered {
		path, err := exec.LookPath(argv[0])
		if err != nil {
			return fmt.Errorf("sandbox-exec: %w", err)
		}
		return fmt.Errorf("sandbox-exec: %w", sandbox.ExecFiltered(append([]string{path}, argv[1:]...), os.Environ()))
	}
	if err := sandbox.SetNotDumpable(); err != nil {
		return fmt.Errorf("sandbox-exec: %w", err)
	}
	ln, err := net.Listen("tcp", sandbox.ProxyAddr)
	if err != nil {
		return fmt.Errorf("sandbox-exec: start the bridge to the egress proxy: %w", err)
	}
	defer func() { _ = ln.Close() }()
	go bridge(ln, *socket)
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("sandbox-exec: %w", err)
	}
	cmd := exec.CommandContext(ctx, exe, append([]string{"sandbox-exec", "--filtered", "--"}, argv...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		os.Exit(exit.ExitCode())
	}
	return err
}

// runShellPrefix is the shell prefix of agent Bash (TD-1): the CLI runs `harness sandbox-exec --sandbox
// <file> --dir <checkout> --tmp <tmp> -- <command>`, the command as one shell string (FR-24), for the
// main agent's, the subagents' and the hooks' commands. It runs `bash -c <command>` in the job's sandbox
// and returns its error: an *exec.ExitError carries its status, which runSandboxExec exits with. A
// configuration it cannot read fails the command: nothing runs outside the sandbox (NFR-4).
//
// The one exception is the call's own Stop hook (TD-1's hook handling): a command equal, byte for
// byte, to the hook command the engine wrote in the configuration, which the sandbox cannot write,
// runs `harness check-hook` with that configuration in this process, not through a shell. check-hook
// needs the policy and the hook state the sandbox hides or keeps read-only, and runs its checks in the
// sandbox itself. The scout guard's hook command is the second exception. Any other command, a hook
// command with anything added included, runs in the sandbox.
//
// A command in the sandbox runs no longer than the configuration's CommandTimeout, and is stopped when the
// runner asks because it exhausts the job's memory (runLimited); the two hooks above have no such limit.
func runShellPrefix(ctx context.Context, config, dir, tmp string, argv []string, stdin io.Reader, stdout, stderr io.Writer) error {
	cfg, err := agent.ReadHookSandbox(config)
	if err != nil {
		return fmt.Errorf("sandbox-exec: %w", err)
	}
	command := strings.Join(argv, " ")
	if cfg.HookCommand != "" && cfg.HookConfig != "" && command == cfg.HookCommand {
		return runCheckHook(ctx, []string{"--config", cfg.HookConfig}, stdin, stdout, stderr)
	}
	// The scout guard's hook (#468), byte for byte, runs in this process too: it reads the hook input on
	// stdin only, and its refusal must reach the CLI as exit status 2.
	if cfg.GuardCommand != "" && command == cfg.GuardCommand {
		return runScoutGuard(stdin, stderr)
	}
	sb, err := hookJobSandbox(cfg)
	if err != nil {
		return fmt.Errorf("sandbox-exec: %w", err)
	}
	if sb == nil || dir == "" || tmp == "" {
		return errors.New("sandbox-exec: the sandbox configuration names no policy, checkout or temporary directory")
	}
	if cfg.CommandTimeout <= 0 {
		return errors.New("sandbox-exec: the sandbox configuration gives no time limit for a command")
	}
	texts, err := textsToBind(cfg)
	if err != nil {
		return fmt.Errorf("sandbox-exec: %w", err)
	}
	spec := sb.spec(dir, tmp, sb.Base, []string{"bash", "-c", command})
	if texts != "" {
		spec.ReadOnly = []string{texts}
	}
	callDir := filepath.Dir(config)
	var running *agent.RunningCommand
	if cfg.WatchMemory {
		if running, err = agent.RegisterCommand(callDir, os.Getpid()); err != nil {
			// The command still has its time limit.
			_, _ = fmt.Fprintf(stderr, "harness: this command will not be stopped if it exhausts the job's memory: %v\n", err)
		} else {
			defer running.Done()
		}
	}
	err = runLimited(ctx, cfg.CommandTimeout, running, func(ctx context.Context) *exec.Cmd {
		cmd := sandbox.Command(ctx, spec)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
		return cmd
	})
	var stop *commandStopError
	if errors.As(err, &stop) {
		// The record first: once the reason is out and this process has exited, the runner may end the call.
		record := stop.CommandStop
		record.Command = command
		if rerr := agent.WriteCommandStop(callDir, record); rerr != nil {
			_, _ = fmt.Fprintf(stderr, "\nharness: the job log will not show this stop: %v", rerr)
		}
		_, _ = fmt.Fprintf(stderr, "\nharness: %s\n", stop.Error())
	}
	if err != nil {
		return fmt.Errorf("sandbox-exec: %w", err)
	}
	return nil
}

// commandStopStatus is the exit status of a command the shell prefix stopped, as timeout(1) gives it.
const commandStopStatus = 124

// commandStopError says that the shell prefix stopped a command and why, in the words the agent reads. Its
// Command is empty.
type commandStopError struct{ agent.CommandStop }

func (e *commandStopError) Error() string {
	const stopped = "this command was stopped, with every process it had started: "
	if e.Reason == agent.StopReasonMemory {
		return stopped + fmt.Sprintf("the job's memory was exhausted. The whole job has %s, which `free` does not show. "+
			"The command's output up to then is above. Do not run it again as it is: run fewer parallel processes, so that together they fit in the memory.", jobmem.MiB(e.Memory.Limit))
	}
	return stopped + fmt.Sprintf("it ran for %s, the time limit of a command. "+
		"Its output up to then is above. Do not run it again as it is: run the checks separately, one per command, so that each ends within the limit.", e.Limit)
}

// stopRequestEvery is how often the shell prefix looks for a request to stop its command.
const stopRequestEvery = time.Second

// runLimited runs the command that build makes, bwrap, no longer than limit (#812, TD-1 of #808), nor than
// the runner's request to stop running, its registration (#815); nil has none. At the first of the two it
// kills bwrap, whose PID namespace takes every process of the sandbox with it, waits for it and returns a
// *commandStopError. A command that ends by itself keeps its own outcome, also right at the limit.
func runLimited(ctx context.Context, limit time.Duration, running *agent.RunningCommand, build func(context.Context) *exec.Cmd) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	// The first cause is the one the context keeps.
	timer := time.AfterFunc(limit, func() {
		cancel(&commandStopError{agent.CommandStop{Reason: agent.StopReasonTime, Limit: limit}})
	})
	defer timer.Stop()
	if running != nil {
		go awaitStopRequest(ctx, running, cancel)
	}
	cmd := build(ctx)
	err := cmd.Run()
	var stop *commandStopError
	// ProcessState is nil when bwrap did not start.
	if cmd.ProcessState == nil || !errors.As(context.Cause(ctx), &stop) {
		return err
	}
	switch {
	case !cmd.ProcessState.Exited():
		return stop
	case cmd.ProcessState.Success():
		return nil // os/exec gives the context's error to a command that ended as it was stopped
	}
	return err
}

// awaitStopRequest cancels the command running when the runner asks for its stop, until ctx ends.
func awaitStopRequest(ctx context.Context, running *agent.RunningCommand, cancel context.CancelCauseFunc) {
	tick := time.NewTicker(stopRequestEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		// A request that cannot be read, with the memory exhausted, is tried again at the next tick.
		if req, err := running.StopRequest(); err == nil && req != nil {
			cancel(&commandStopError{agent.CommandStop{Reason: agent.StopReasonMemory, Memory: *req}})
			return
		}
	}
}

// textsToBind is the run's directory of full texts the shell prefix binds read-only (#547, TD-1): the
// configuration's Texts, empty when it names none. Only such a directory passes: an absolute, clean
// path whose base name starts with agent.TextDirPrefix, neither the run directory nor inside it. Any
// other value is an error, and the command does not run (fail closed).
func textsToBind(cfg *agent.HookSandbox) (string, error) {
	t := cfg.Texts
	if t == "" {
		return "", nil
	}
	if !filepath.IsAbs(t) || filepath.Clean(t) != t || !strings.HasPrefix(filepath.Base(t), agent.TextDirPrefix) {
		return "", fmt.Errorf("the sandbox configuration's full texts %q are not a directory of full texts", t)
	}
	if run := cfg.RunDir; run != "" {
		rel, err := filepath.Rel(filepath.Clean(run), t)
		outside := err == nil && (rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)))
		if !outside {
			return "", fmt.Errorf("the sandbox configuration's full texts %q lie in the engine's run directory", t)
		}
	}
	return t, nil
}

// bridge forwards each connection on ln to the egress proxy's Unix socket. A socket that cannot be
// reached closes the connection: the command's request fails.
func bridge(ln net.Listener, socket string) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go func() {
			defer func() { _ = c.Close() }()
			if socket == "" {
				return
			}
			up, err := net.Dial("unix", socket)
			if err != nil {
				return
			}
			defer func() { _ = up.Close() }()
			done := make(chan struct{}, 2)
			go func() { _, _ = io.Copy(up, c); done <- struct{}{} }()
			go func() { _, _ = io.Copy(c, up); done <- struct{}{} }()
			<-done
		}()
	}
}

// jobSandbox is the sandbox of one job: its policy, settled once from the project.yaml the engine
// loaded (TD-8), the engine's run directory with the policy file and the proxy's socket, and the
// probe's outcome. Err set means the sandbox cannot start: no check runs, and no agent starts.
type jobSandbox struct {
	Policy     sandbox.Policy
	RunDir     string
	PolicyFile string
	Socket     string
	Bwrap      string
	Exe        string
	Caches     []string
	Home       string
	// HostTmp is the engine's temporary directory at the job's start, hidden in the sandbox.
	HostTmp string
	// Base is the run's base of a call's sandbox (the shell prefix, check-hook), from the call's files;
	// empty for the engine's own, whose checks take the base of their run (dispatch.RunBase).
	Base string
	// CommandTimeout is how long an agent's command may run, from the project.yaml the engine loaded
	// (#812). The engine's own checks have a limit of their own (checkTimeout).
	CommandTimeout time.Duration
	// Memory is the job's memory, which the runner watches during each call (#815); nil when its limit is
	// not known.
	Memory *jobmem.Memory
	Err    error
	// Cred is the job's credential proxy, started by sandboxedRunner (TD-3); nil before.
	Cred *credproxy.Proxy
}

// spec is the sandbox.Spec of one command in dir, with tmp as its temporary directory, and base the
// run's base: the command gets HARNESS_BASE for it, set by the engine over any inherited value.
func (sb *jobSandbox) spec(dir, tmp, base string, args []string) sandbox.Spec {
	return sandbox.Spec{
		Bwrap: sb.Bwrap, Exe: sb.Exe, Policy: sb.Policy, Env: os.Environ(), Set: sandbox.BaseEnv(base),
		Dir: dir, Tmp: tmp, Caches: sb.Caches, Socket: sb.Socket,
		Hidden: sandbox.HiddenPaths(sb.HostTmp, sb.RunDir, sb.Home), Args: args,
	}
}

// startSandbox sets the job's sandbox up from proj, the project.yaml the engine loaded: the run
// directory, the policy file, the egress proxy, and the probe (TD-9). It never fails: a sandbox that
// cannot start is returned with Err set, logged with the issue. stop ends the proxy and removes the run
// directory.
func startSandbox(ctx context.Context, proj project.Config, sys sandbox.System, issue int64, log *slog.Logger) (sb *jobSandbox, stop func()) {
	sb = &jobSandbox{Policy: sandbox.NewPolicy(proj.Sandbox.AllowDomains), CommandTimeout: proj.CommandLimit(), Home: os.Getenv("HOME"), HostTmp: os.TempDir()}
	stop = func() {}
	// The credential proxy sandboxedRunner starts ends with the job too.
	defer func() {
		s := stop
		stop = func() {
			if sb.Cred != nil {
				_ = sb.Cred.Close()
			}
			s()
		}
	}()
	fail := func(err error) (*jobSandbox, func()) {
		sb.Err = err
		// The run that fails on it logs the agent too ("state run failed").
		log.Error("the sandbox cannot start; no agent or check runs", "issue", issue, "error", err)
		return sb, stop
	}
	exe, err := os.Executable()
	if err != nil {
		return fail(&sandbox.Error{Cause: "the harness executable is not found: " + err.Error(), Fix: "Run harness from a path it can resolve."})
	}
	sb.Exe = exe
	dir, err := os.MkdirTemp("", agent.RunDirPrefix+"*") // mode 0700
	if err != nil {
		return fail(fmt.Errorf("make the engine's run directory: %w", err))
	}
	sb.RunDir = dir
	stop = func() { _ = os.RemoveAll(dir) }
	sb.PolicyFile = filepath.Join(dir, "policy.json")
	if err := sb.Policy.WriteFile(sb.PolicyFile); err != nil {
		return fail(err)
	}
	sb.Caches = toolchainCaches(ctx)
	probeTmp, err := os.MkdirTemp(dir, "probe-*")
	if err != nil {
		return fail(fmt.Errorf("make the probe's directory: %w", err))
	}
	cwd, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	if sb.Bwrap, err = sandbox.Probe(ctx, sys, sb.spec(cwd, probeTmp, "", nil)); err != nil {
		return fail(err)
	}
	proxy := &sandbox.Proxy{Policy: sb.Policy, Log: log}
	sb.Socket = filepath.Join(dir, "proxy.sock")
	if err := proxy.Listen(sb.Socket); err != nil {
		return fail(err)
	}
	stop = func() {
		_ = proxy.Close()
		_ = os.RemoveAll(dir)
	}
	return sb, stop
}

// toolchainCaches are the writable caches, resolved outside the sandbox: the Go build and module
// caches and the checksum database's state ($GOPATH/pkg/sumdb, FR-23) when go is installed, and the
// user cache directory. Each is created if missing.
func toolchainCaches(ctx context.Context) []string {
	var caches []string
	if out, err := exec.CommandContext(ctx, "go", "env", "GOCACHE", "GOMODCACHE", "GOPATH").Output(); err == nil {
		caches = append(caches, goCaches(strings.Split(strings.TrimSpace(string(out)), "\n"))...)
	}
	if d, err := os.UserCacheDir(); err == nil {
		caches = append(caches, d)
	}
	var out []string
	for _, c := range caches {
		if c != "" && os.MkdirAll(c, 0o700) == nil {
			out = append(out, c)
		}
	}
	return out
}

// goCaches are the writable Go paths of `go env GOCACHE GOMODCACHE GOPATH`, one per line: the two
// caches, and the sumdb directory under the first entry of GOPATH, where go keeps the checksum
// database's state.
func goCaches(lines []string) []string {
	var out []string
	for i, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if i == 2 {
			first, _, _ := strings.Cut(l, string(os.PathListSeparator))
			l = filepath.Join(first, "pkg", "sumdb")
		}
		out = append(out, l)
	}
	return out
}

// sandboxStartError is the error an agent run gets when the sandbox cannot start: a StartError, so
// the run fails before any turn, with the cause and the fix, and a retry does not loop (TD-9).
func sandboxStartError(err error) error {
	return &agent.StartError{Reason: "the sandbox cannot start", Err: err}
}

// sandboxedRunner is the runner of a job whose agents run checks (dispatch, eval): when the job's
// sandbox cannot start, every run fails before any turn with its cause and fix, and no agent process
// starts (TD-9). Otherwise the Stop hooks of runner's calls get the job's sandbox.
func sandboxedRunner(runner agent.Runner, sb *jobSandbox) agent.Runner {
	switch {
	case sb == nil:
		return agent.FailingRunner{Err: sandboxStartError(errors.New("no sandbox policy"))}
	case sb.Err != nil:
		return agent.FailingRunner{Err: sandboxStartError(sb.Err)}
	}
	if cli, ok := runner.(*agent.ClaudeCLI); ok {
		cli.HookSandbox = sb.hookSandbox()
		if sb.Memory != nil {
			cli.Memory = &agent.MemoryWatch{Job: sb.Memory}
		}
		if err := sb.proxyCredential(cli); err != nil {
			return agent.FailingRunner{Err: sandboxStartError(err)}
		}
	}
	return runner
}

// credUpstream is where the credential proxy forwards; a variable for tests.
var credUpstream = credproxy.DefaultUpstream

// proxyCredential starts the job's credential proxy with the credential of cli's mode, and gives cli
// the proxy's URL and nonce in its place (TD-3), in both auth modes. A runner whose environment holds
// no credential is left as it is: claudeRunner refused a missing one already.
func (sb *jobSandbox) proxyCredential(cli *agent.ClaudeCLI) error {
	env := cli.Env
	if env == nil {
		env = os.Environ()
	}
	cred := agent.Credential(env, cli.Auth)
	if cred == "" {
		return nil
	}
	if sb.Cred == nil {
		p, err := credproxy.Start(credUpstream, cred, cli.Auth == agent.AuthOAuthToken)
		if err != nil {
			return err
		}
		sb.Cred = p
	}
	cli.Proxy = &agent.ProxyCredential{BaseURL: sb.Cred.URL, Nonce: sb.Cred.Nonce}
	return nil
}

// newCheckRunner is the one check runner (FR-13): the engine's checks, the reviewer's check report,
// the reproducer's TEST: command, the eval's scoring and the Stop hook's checks run through it. Each
// command runs in the sandbox, with a temporary directory of its own; when the sandbox cannot start,
// it returns that error and runs nothing (NFR-4). The sandbox runs in a process group of its own,
// killed whole when the check is stopped.
func newCheckRunner(sb *jobSandbox) dispatch.CheckRunner {
	return func(ctx context.Context, dir, command string) (string, error) {
		if sb == nil {
			return "", sandboxStartError(errors.New("no sandbox policy"))
		}
		if sb.Err != nil {
			return "", sandboxStartError(sb.Err)
		}
		ctx, cancel := context.WithTimeout(ctx, checkTimeout)
		defer cancel()
		tmp, err := os.MkdirTemp(sb.RunDir, "check-*")
		if err != nil {
			return "", fmt.Errorf("make the check's temporary directory: %w", err)
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		abs, err := filepath.Abs(dir)
		if err != nil {
			return "", err
		}
		// The run's base (#461): the engine's checks take it from their run, the Stop hook's from the
		// call's files; never from a process environment, so an agent cannot change it (EC-6).
		base := dispatch.RunBase(ctx)
		if base == "" {
			base = sb.Base
		}
		cmd := sandbox.Command(ctx, sb.spec(abs, tmp, base, []string{"sh", "-c", command}))
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		// The end of the processes is signalled before the kill and once they have exited, for the memory
		// measurement (#816).
		cmd.Cancel = func() error {
			memwatch.ProcessesEnded(ctx)
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		// A child that outlives the killed sandbox must not hold the engine past the deadline.
		cmd.WaitDelay = 10 * time.Second
		out, err := cmd.CombinedOutput()
		memwatch.ProcessesEnded(ctx)
		// The command exited 0 but a leftover process kept the output open past the delay: the check
		// passed. A check stopped by its limit or the deadline has an ended context and stays an error.
		if errors.Is(err, exec.ErrWaitDelay) && ctx.Err() == nil {
			err = nil
		}
		return string(out), err
	}
}

// newPreflight is the gate's preflight of a dispatch job (#474): each run's checks, through the shell
// prefix a call of req gets in the job's sandbox, with the project's checks and the run's subagents. It
// never goes through the Claude runner: no Claude call, and no credential.
func newPreflight(sb *jobSandbox, checks []string) dispatch.Preflight {
	return func(ctx context.Context, req agent.Request) preflight.Report {
		var exe string
		if sb != nil {
			exe = sb.Exe
		}
		return runPreflight(ctx, sb, req, checks, req.Delegation.Subagents(req.Agent.Allow, req.Agent.Deny, exe))
	}
}

// runPreflight writes the files of a call of req in the job's sandbox, exactly as a real call's, and
// runs the preflight through their shell prefix (FR-3). When the sandbox cannot start, no command runs.
// The prefix gets the engine's environment without the platform's tokens and the Claude credentials.
func runPreflight(ctx context.Context, sb *jobSandbox, req agent.Request, checks []string, subagents []agent.Subagent) preflight.Report {
	in := preflight.Input{Base: req.Base, Checks: checks, Subagents: subagents}
	switch {
	case sb == nil:
		in.Sandbox = sandboxStartError(errors.New("no sandbox policy"))
	case sb.Err != nil:
		in.Sandbox = sandboxStartError(sb.Err)
	default:
		files, err := agent.WriteCallFiles(ctx, req, sb.Exe, sb.hookSandbox())
		if err != nil {
			in.Exec = func(context.Context, string) (string, error) { return "", err }
			break
		}
		defer files.Remove()
		env := envWithout(os.Environ(), append(slices.Clone(forge.TokenVars), agent.CredentialVars()...)...)
		in.Exec = files.ShellPrefix(env).Run
	}
	return preflight.Run(ctx, in)
}

// textUnreadable starts the line the text probe prints for the first full text it cannot read.
const textUnreadable = "harness-text-unreadable:"

// newTextProbe is the check, before a call that relies on full texts, that the call's Bash can read
// them in the job's sandbox (#548, FR-4): it writes the files of a call of req, as runPreflight does,
// so their configuration binds the run's full-text directory (#547), and runs one command through
// their shell prefix that tests each path. Nil when the job has no usable sandbox (EC-5): no call runs
// in one then. Nothing is cached: each call probes its own files.
func newTextProbe(sb *jobSandbox) func(ctx context.Context, req agent.Request, paths []string) (string, error) {
	if sb == nil || sb.Err != nil {
		return nil
	}
	return func(ctx context.Context, req agent.Request, paths []string) (string, error) {
		files, err := agent.WriteCallFiles(ctx, req, sb.Exe, sb.hookSandbox())
		if err != nil {
			return "", err
		}
		defer files.Remove()
		env := envWithout(os.Environ(), append(slices.Clone(forge.TokenVars), agent.CredentialVars()...)...)
		out, err := files.ShellPrefix(env).Run(ctx, textProbeCommand(paths))
		if err != nil {
			return "", fmt.Errorf("probe the full texts in the sandbox: %w", err)
		}
		for _, line := range strings.Split(out, "\n") {
			if p, ok := strings.CutPrefix(line, textUnreadable); ok {
				return p, nil
			}
		}
		return "", nil
	}
}

// textProbeCommand is the shell command that prints the first of paths that is not a readable regular
// file, after textUnreadable, and nothing when each is.
func textProbeCommand(paths []string) string {
	quoted := make([]string, len(paths))
	for i, p := range paths {
		quoted[i] = "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
	}
	return "for p in " + strings.Join(quoted, " ") + `; do if ! test -f "$p" || ! test -r "$p"; then printf '` + textUnreadable + `%s\n' "$p"; exit 0; fi; done`
}

// hookSandbox is what the hook configuration says of the job's sandbox.
func (sb *jobSandbox) hookSandbox() *agent.HookSandbox {
	if sb == nil || sb.Err != nil {
		return nil
	}
	return &agent.HookSandbox{Policy: sb.PolicyFile, Socket: sb.Socket, RunDir: sb.RunDir, Bwrap: sb.Bwrap, Caches: sb.Caches, HostTmp: sb.HostTmp, CommandTimeout: sb.CommandTimeout, WatchMemory: sb.Memory != nil}
}

// hookJobSandbox is the sandbox of `harness check-hook` and of the shell prefix, from its configuration
// only: never from .ai-harness/project.yaml in the checkout, nor from the process's TMPDIR. Nil when the
// configuration names no policy; an error when it names no host temporary directory to hide.
func hookJobSandbox(cfg *agent.HookSandbox) (*jobSandbox, error) {
	if cfg == nil || cfg.Policy == "" {
		return nil, nil
	}
	if cfg.HostTmp == "" {
		return nil, errors.New("the sandbox configuration names no host temporary directory to hide")
	}
	p, err := sandbox.ReadPolicy(cfg.Policy)
	if err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return &jobSandbox{
		Policy: p, RunDir: cfg.RunDir, PolicyFile: cfg.Policy, Socket: cfg.Socket, Bwrap: cfg.Bwrap,
		Exe: exe, Caches: cfg.Caches, Home: os.Getenv("HOME"), HostTmp: cfg.HostTmp, Base: cfg.Base,
	}, nil
}
