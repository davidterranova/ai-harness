package agent

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/memwatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/usage"
)

var _ Runner = (*ClaudeCLI)(nil)

// ClaudeCLI runs agents with the Claude Code CLI in headless mode (`claude -p`).
type ClaudeCLI struct {
	// Bin is the claude executable; "claude" when empty.
	Bin string
	// Installer, when set, provides the executable instead of Bin, installing it when the machine
	// has none of the pinned version.
	Installer *ClaudeInstaller
	// Env is the environment of the child process; os.Environ() when nil.
	Env []string
	// Auth is the credential mode of the run. The child gets only that mode's credential (ChildEnv);
	// empty leaves Env as it is.
	Auth string
	// Transcript receives the lines of each agent step (thinking, messages, tool calls and their
	// ends) as the run goes, for the job log; nil discards them.
	Transcript io.Writer
	// WaitDelay is how long Run waits, once the context ends, for the process's output to close
	// before it gives up on it: a child process that outlives the killed CLI may hold the pipes
	// open. DefaultWaitDelay when zero.
	WaitDelay time.Duration
	// Now gives the end of a run, from which a usage limit's reset time is read, and the time the silence of
	// a call is counted in (#813); time.Now when nil.
	Now func() time.Time
	// HookExe is the absolute path of the harness executable a call's Stop hook runs (`check-hook`);
	// a request with a StopHook fails to start without it.
	HookExe string
	// HookSandbox is the job's sandbox, written into each Stop hook's configuration; without it, the
	// hook runs no check (#448).
	HookSandbox *HookSandbox
	// Memory has a call in the sandbox stop the command that exhausts the job's memory (#815); nil when
	// the job's memory limit is not known.
	Memory *MemoryWatch
	// Proxy, when set, is the credential proxy of the job (TD-3): the child gets its URL as
	// ANTHROPIC_BASE_URL and its nonce in place of the credential, never the credential itself.
	Proxy *ProxyCredential

	// sessions holds, by session id, what each session had used after its latest call, so that a resumed
	// call counts only what it added (#717). mu guards it.
	mu       sync.Mutex
	sessions map[string]sessionUsage
}

// ProxyCredential is what the claude process gets of the credential proxy.
type ProxyCredential struct {
	// BaseURL is the proxy's URL, on loopback in the engine's network namespace.
	BaseURL string
	// Nonce is the per-run value the proxy swaps for the credential.
	Nonce string
}

// DefaultWaitDelay is the WaitDelay of a ClaudeCLI that sets none.
const DefaultWaitDelay = 10 * time.Second

// MaxArgLen is the longest single argument Linux accepts on a kernel with 4 KiB pages
// (MAX_ARG_STRLEN, which is 32 pages): a longer one makes exec fail with E2BIG there. It is the
// lowest limit Linux uses; kernels with larger pages (16 KiB on the Pi 5) accept more. Run refuses
// a command line with a longer argument before it starts anything, so the check is conservative,
// never too lax.
const MaxArgLen = 131072

// InputFiles are the paths of the temporary files that hold what would otherwise grow the command
// line with the agent's definition.
type InputFiles struct {
	// Prompt holds the agent's prompt, for --append-system-prompt-file.
	Prompt string
	// Agents holds the subagent definitions (JSON), for --agents; used only when the run delegates.
	Agents string
	// Settings holds the call's Stop hook (#423), for --settings; empty when the call has none.
	Settings string
	// Tmp is the temporary directory the files lie in (InputDir): Args refuses the file tools its
	// ai-harness-* files and directories, on top of /tmp's (engineDenied). Empty adds no rule.
	Tmp string
}

// engineDenied are the tools the engine refuses to every run, the main agent's and each subagent's,
// whatever the agent's definition and the repository's tool rules say: a deny rule wins over an
// allow rule. A pending wakeup or cron job keeps the CLI alive after the agent's report, until it
// fires, and the engine reads the output only once the CLI exits; nothing resumes an agent on a
// schedule anyway. The checkout's Claude settings are not the agent's to write (TD-4), and the file
// tools never read the Claude configuration of home, which may hold the credential, nor the engine's
// files of a call, which are ai-harness-* files and directories of the temporary directory (FR-5,
// FR-12). Those rules name /tmp; Args adds the same for the temporary directory a call actually uses
// (engineTempDenied), when it is another one (#466, F-4).
// The engine commits and pushes, so git commit and git push are refused, also inside a compound call;
// the network tools get a clear refusal, though the sandbox is the boundary (#445, FR-3, FR-4).
var engineDenied = append([]string{
	"ScheduleWakeup", "CronCreate",
	"Bash(git push:*)", "Bash(git commit:*)", "Bash(curl:*)", "Bash(wget:*)", "WebFetch", "WebSearch",
	"Edit(.claude/**)", "Write(.claude/**)",
	// The engine's git reads the forge's URL from .git/config and must not run the checkout's hooks (TD-7).
	"Edit(.git/config)", "Write(.git/config)", "Edit(.git/hooks/**)", "Write(.git/hooks/**)",
	"Read(~/.claude/**)", "Grep(~/.claude/**)", "Glob(~/.claude/**)",
	"Read(~/.config/claude/**)", "Grep(~/.config/claude/**)", "Glob(~/.config/claude/**)",
	"Read(//proc/**)", "Grep(//proc/**)",
}, tempDenied("/tmp")...)

// engineFilePrefix names every file and directory the engine writes for one call in the temporary
// directory: the prompt, the subagent definitions, the hook's directory with its settings and sandbox
// configuration. engineDenied refuses them to the file tools; TextDirPrefix must not match it.
const engineFilePrefix = "ai-harness-"

// What engineFilePrefix names in the temporary directory. Each has a prefix of its own, since the write
// rules of tempDenied leave a part of the call's directory to the agent.
const (
	// inputFilePrefix names the prompt and the subagent definitions of a call.
	inputFilePrefix = engineFilePrefix + "input-"
	// callDirPrefix names the directory of a call (hookFiles).
	callDirPrefix = engineFilePrefix + "hook-"
	// RunDirPrefix names the engine's run directory of a job, which holds the sandbox policy.
	RunDirPrefix = engineFilePrefix + "run-"
)

// tempDenied refuses the file tools the engine's files of a call in the temporary directory tmp, an
// absolute path: each file and each directory, with what it holds. Write and Edit run outside the sandbox
// that keeps Bash out of these files, by which the engine limits and stops the agent's commands (#831), so
// they are refused too, but for the call's own temporary directory, which the agent may use: no write rule
// matches the call's directory itself, since a rule that matches a directory holds for all it contains.
func tempDenied(tmp string) []string {
	var rules []string
	add := func(tools, patterns []string) {
		for _, tool := range tools {
			for _, pattern := range patterns {
				rules = append(rules, fmt.Sprintf("%s(/%s)", tool, path.Join(tmp, pattern)))
			}
		}
	}
	add([]string{"Read", "Grep", "Glob"}, []string{engineFilePrefix + "*/**", engineFilePrefix + "*"})
	written := []string{inputFilePrefix + "*", RunDirPrefix + "*/**"}
	for _, name := range callFiles {
		written = append(written, callDirPrefix+"*/"+name)
	}
	add([]string{"Write", "Edit"}, written)
	return rules
}

// engineTempDenied is engineDenied with the rules of tempDenied for the temporary directory tmp a call
// writes its files in, as given and with its links resolved, when it is not /tmp, whose rules
// engineDenied holds. An empty tmp adds nothing.
func engineTempDenied(tmp string) []string {
	rules := slices.Clone(engineDenied)
	for _, dir := range resolvedDirs(tmp) {
		if dir != "/tmp" {
			rules = append(rules, tempDenied(dir)...)
		}
	}
	return rules
}

// resolvedDirs is the absolute directory dir, and its target when a link leads to another one (macOS's
// /var/folders is /private/var/folders): the CLI may match a rule on either. Empty for an empty dir.
func resolvedDirs(dir string) []string {
	if dir == "" {
		return nil
	}
	dirs := []string{filepath.Clean(dir)}
	if real, err := filepath.EvalSymlinks(dir); err == nil && real != dirs[0] {
		dirs = append(dirs, real)
	}
	return dirs
}

// textAllowed are the allow rules of a call whose full texts lie in dir (Request.Texts): Read of the
// directory's files, and nothing else. Empty without a directory.
func textAllowed(dir string) []string {
	var rules []string
	for _, d := range resolvedDirs(dir) {
		rules = append(rules, fmt.Sprintf("Read(/%s/**)", d))
	}
	return rules
}

// textDenied are the deny rules of a call whose full texts lie in dir (Request.Texts): no file tool
// writes there (#658), whatever Write and Edit rules the agent has, since a deny rule wins. The engine
// writes these files itself, and the sandbox's read-only bind holds Bash. Empty without a directory.
func textDenied(dir string) []string {
	var rules []string
	for _, d := range resolvedDirs(dir) {
		rules = append(rules, fmt.Sprintf("Write(/%s/**)", d), fmt.Sprintf("Edit(/%s/**)", d))
	}
	return rules
}

// allowed is the call's allow list: the agent's, then Read of its full texts (#466, FR-6).
func (req Request) allowed() []string {
	return append(slices.Clone(req.Agent.Allow), textAllowed(req.Texts)...)
}

// refusedSettingsFiles are the checkout's Claude settings the engine reads before each call (TD-4).
var refusedSettingsFiles = []string{".claude/settings.json", ".claude/settings.local.json"}

// CheckRepoSettings refuses a call whose checkout's Claude settings hold a key that could run a
// command outside the sandbox, pass it an environment or change it (TD-4, EC-4): hooks, statusLine,
// a key ending in Helper, env or sandbox. The refusal names the file and the key. A file that is
// missing is fine; one that is not a JSON object is refused too, since the CLI would read it.
func CheckRepoSettings(dir string) error {
	for _, name := range refusedSettingsFiles {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return &StartError{Reason: "read the checkout's Claude settings " + name, Err: err}
		}
		var keys map[string]json.RawMessage
		if err := json.Unmarshal(b, &keys); err != nil {
			return &StartError{Reason: fmt.Sprintf("the checkout's Claude settings %s are not a JSON object", name)}
		}
		var refused []string
		for k := range keys {
			if k == "hooks" || k == "statusLine" || k == "env" || k == "sandbox" || strings.HasSuffix(k, "Helper") {
				refused = append(refused, k)
			}
		}
		if len(refused) > 0 {
			slices.Sort(refused)
			return &StartError{Reason: fmt.Sprintf("the checkout's Claude settings %s set %s, which the engine refuses: remove it from the repository", name, strings.Join(refused, ", "))}
		}
	}
	return nil
}

// Args builds the command line for a request. The task is not on it: Run sends it on stdin, which
// `claude -p` reads when it has no prompt argument. The prompt and the subagent definitions are in
// the files of in. Tools outside Allow ask for a permission no one gives in headless mode, but not
// every tool asks (ScheduleWakeup did not), so the tools of engineDenied get explicit deny rules,
// always, on top of the agent's own. Each tool rule is its own
// argument: joined with commas, rules such as "Bash(git log:*)" are split on their spaces and never
// match. A resume (req.Resume) adds only --resume and takes its --max-turns from req.MaxTurns when it
// is set: every other argument is the first call's, so a resume never widens what the agent may do.
func Args(req Request, in InputFiles) []string {
	maxTurns := req.Agent.MaxTurns
	if req.MaxTurns > 0 {
		maxTurns = req.MaxTurns
	}
	args := []string{
		"-p",
		"--model", req.Agent.Model,
		"--max-turns", strconv.Itoa(maxTurns),
		// stream-json prints each step as it happens (for the transcript) and ends with the same
		// result document as json; headless mode requires --verbose with it.
		"--output-format", "stream-json", "--verbose",
		// For the transcript: without it the CLI's thinking blocks hold no text (#660).
		"--thinking-display", "summarized",
		"--append-system-prompt-file", in.Prompt,
		// Isolation: the run behaves the same on a runner and on a workstation. It reads the
		// repository's own settings, but no user settings, no MCP servers (an onboarded repo's
		// .mcp.json could otherwise give the agent tools nobody reviewed) and no skills or commands.
		"--setting-sources", "project",
		"--strict-mcp-config",
		"--disable-slash-commands",
	}
	// Subagents are the harness's own, defined here (never the repository's .claude/agents/, which
	// the allow rules below leave unreachable) and on tools the main agent has. With --print, --agents
	// takes the path of a file that holds the definitions.
	// The rules do not depend on the scout's guard, which only its definition, in the file, carries. The
	// deny rules below reach the scout's calls too: they hold the pattern rules its definition cannot (#468).
	denied := append(engineTempDenied(in.Tmp), textDenied(req.Texts)...)
	defs, allowRules, denyRules := req.Delegation.subagentArgs(req.allowed(), req.Agent.Deny, "")
	if defs != "" {
		args = append(args, "--agents", in.Agents)
	}
	args = append(args, "--allowedTools")
	args = append(args, req.allowed()...)
	args = append(args, allowRules...)
	args = append(args, "--disallowedTools")
	args = append(args, req.Agent.Deny...)
	args = append(args, denyRules...)
	args = append(args, denied...)
	if req.Agent.Effort != "" {
		args = append(args, "--effort", req.Agent.Effort)
	}
	// The Stop hook's settings come from a file the engine wrote outside the checkout, on top of the
	// repository's own settings (#423).
	if in.Settings != "" {
		args = append(args, "--settings", in.Settings)
	}
	if req.Resume != "" {
		args = append(args, "--resume", req.Resume)
	}
	return args
}

// CheckToken catches the usual mistakes with the Claude credential of an auth mode before a run:
// missing, copied with a line break or spaces (claude setup-token prints a long token that
// terminals wrap), or the other mode's kind. It never includes the value in its message.
func CheckToken(mode, value string) error {
	spec, ok := authModes[mode]
	if !ok {
		return CheckAuthMode(mode)
	}
	switch {
	case value == "":
		// The engine only sees an empty variable: say so, and name both causes in the order to check them.
		return fmt.Errorf("the %[1]s variable is empty in this job: either the workflow does not pass the %[1]s secret to the job, "+
			"or the secret does not reach this repository (for example a user-level secret, which does not reach organisation repositories); "+
			"see docs/onboarding.md", spec.secret)
	case strings.ContainsAny(value, " \t\r\n"):
		return fmt.Errorf("the %s secret contains spaces or line breaks (%d characters); re-enter it as one line", spec.secret, len(value))
	case !strings.HasPrefix(value, spec.prefix):
		return fmt.Errorf("the %s secret does not start with %s, as a credential of claude.auth %s does%s", spec.secret, spec.prefix, mode, otherKind(mode, value))
	}
	return nil
}

// otherKind says which mode a credential belongs to when it is another one's, to point at the
// likely mix-up between the secret and claude.auth.
func otherKind(mode, value string) string {
	for _, m := range AuthModes {
		if m != mode && strings.HasPrefix(value, authModes[m].prefix) {
			return fmt.Sprintf(": it looks like an %s credential, so set claude.auth to %s in .ai-harness/project.yaml or store the right secret", m, m)
		}
	}
	return ""
}

// FailingRunner fails every run with the same error, used when runs cannot work at all.
type FailingRunner struct{ Err error }

func (f FailingRunner) Run(context.Context, Request) (Result, error) { return Result{}, f.Err }

// cliResult is the result event of `claude -p --output-format stream-json`, the same document
// `--output-format json` prints (spike F9).
type cliResult struct {
	Type       string  `json:"type"`
	Result     string  `json:"result"`
	IsError    bool    `json:"is_error"`
	NumTurns   int     `json:"num_turns"`
	DurationMS int64   `json:"duration_ms"`
	CostUSD    float64 `json:"total_cost_usd"`
	Subtype    string  `json:"subtype"`
	// SessionID is the CLI's session, on the result event and on the system/init event.
	SessionID string `json:"session_id"`
	Usage     struct {
		InputTokens      int `json:"input_tokens"`
		OutputTokens     int `json:"output_tokens"`
		CacheReadTokens  int `json:"cache_read_input_tokens"`
		CacheWriteTokens int `json:"cache_creation_input_tokens"`
	} `json:"usage"`
	// ModelUsage is the usage per model id, subagents' models included. Like CostUSD, it covers the whole
	// session when the call resumed one; NumTurns, DurationMS and Usage cover the call (callUsage).
	ModelUsage map[string]struct {
		InputTokens      int     `json:"inputTokens"`
		OutputTokens     int     `json:"outputTokens"`
		CacheReadTokens  int     `json:"cacheReadInputTokens"`
		CacheWriteTokens int     `json:"cacheCreationInputTokens"`
		CostUSD          float64 `json:"costUSD"`
	} `json:"modelUsage"`
	// RateLimit is the payload of a rate_limit_event.
	RateLimit *rateLimitInfo `json:"rate_limit_info"`
}

// tokens are the event's own token totals.
func (r cliResult) tokens() usage.Usage {
	return usage.Usage{InputTokens: r.Usage.InputTokens, OutputTokens: r.Usage.OutputTokens,
		CacheReadTokens: r.Usage.CacheReadTokens, CacheWriteTokens: r.Usage.CacheWriteTokens}
}

// perModel is the event's usage per model id; nil when it reports none.
func (r cliResult) perModel() map[string]usage.Usage {
	var out map[string]usage.Usage
	for model, u := range r.ModelUsage {
		if out == nil {
			out = map[string]usage.Usage{}
		}
		out[model] = usage.Usage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
			CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens, CostUSD: u.CostUSD}
	}
	return out
}

// ParseResult reads the CLI's output: the last result event of a stream, or a single JSON document.
// It keeps the last rate_limit_event before that result whose status is not "allowed", and the
// session id of the result, else of the system/init event, when it is a UUID. Lines that are not JSON
// are skipped. The figures are the event's: Run corrects those of a resumed call.
func ParseResult(out []byte) (Result, error) {
	res, _, err := parseResult(out, nil)
	return res, err
}

// parseResult is ParseResult for a call whose session's earlier calls had used before, nil for a fresh
// call: the result counts only what the call added (callUsage). It also returns what the session has used
// after the call.
func parseResult(out []byte, before *sessionUsage) (Result, sessionUsage, error) {
	var r cliResult
	var limit, limitAtResult *rateLimitInfo
	var initSession string
	found := false
	for _, line := range bytes.Split(bytes.TrimSpace(out), []byte("\n")) {
		var ev cliResult
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		switch ev.Type {
		case "rate_limit_event":
			if ev.RateLimit != nil && ev.RateLimit.Status != rateLimitAllowed {
				limit = ev.RateLimit
			}
		case "system":
			if ev.Subtype == "init" {
				initSession = ev.SessionID
			}
		case "result", "":
			r, found, limitAtResult = ev, true, limit
		}
	}
	if !found {
		return Result{}, sessionUsage{}, errors.New("claude output has no result event")
	}
	session := r.SessionID
	if session == "" {
		session = initSession
	}
	if !ValidSessionID(session) {
		session = ""
	}
	call, after := callUsage(r, before)
	res := Result{
		Text: r.Result, IsError: r.IsError, Turns: r.NumTurns, CostUSD: call.costUSD,
		Duration:    time.Duration(r.DurationMS) * time.Millisecond,
		InputTokens: r.Usage.InputTokens, OutputTokens: r.Usage.OutputTokens,
		CacheReadTokens: r.Usage.CacheReadTokens, CacheWriteTokens: r.Usage.CacheWriteTokens,
		SessionID: session, subtype: r.Subtype, rateLimit: limitAtResult,
	}
	addModelUsage(&res, call.byModel)
	if res.IsError && res.Text == "" {
		res.Text = r.Subtype
	}
	return res, after, nil
}

// addModelUsage names the models that worked in the call, keeps their usage byModel, and makes the cost
// and the tokens cover all of them. The result's own totals may count the main agent only, so each figure
// is the larger of that total and the sum per model.
func addModelUsage(res *Result, byModel map[string]usage.Usage) {
	for model := range byModel {
		res.Models = append(res.Models, model)
	}
	slices.Sort(res.Models)
	res.ByModel = maps.Clone(byModel) // the runner keeps byModel for a resume of the session
	sum := sumOf(byModel)
	res.modelIn, res.modelCost = sum.InputTokens, sum.CostUSD
	res.InputTokens, res.OutputTokens = max(res.InputTokens, sum.InputTokens), max(res.OutputTokens, sum.OutputTokens)
	res.CacheReadTokens, res.CacheWriteTokens = max(res.CacheReadTokens, sum.CacheReadTokens), max(res.CacheWriteTokens, sum.CacheWriteTokens)
	res.CostUSD = max(res.CostUSD, sum.CostUSD)
}

func (c *ClaudeCLI) Run(ctx context.Context, req Request) (Result, error) {
	if req.Resume != "" && !ValidSessionID(req.Resume) {
		return Result{}, &ResumeError{Agent: req.Agent.Name, Reason: "the session id is not a UUID"}
	}
	bin := c.Bin
	if bin == "" {
		bin = "claude"
	}
	if c.Installer != nil {
		// Before the agent's own time limit starts: an install is no part of its work.
		var err error
		if bin, err = c.Installer.Ensure(ctx); err != nil {
			return Result{}, err
		}
	}
	// Before each call, a resume included: a call never runs with settings that escape the sandbox (TD-4).
	if err := CheckRepoSettings(req.Dir); err != nil {
		return Result{}, err
	}
	if err := c.checkGeneralBash(req); err != nil {
		return Result{}, err
	}
	in, remove, err := writeInputFiles(req, scoutGuard(c.HookExe))
	if err != nil {
		return Result{}, err
	}
	defer remove()
	ctx, cancel := context.WithTimeout(ctx, req.Agent.Timeout)
	defer cancel()
	// Each call gets its own hook files, a resume included, so its count of blocks starts at 0 (FR-4),
	// and the shell prefix of the job's sandbox (TD-1).
	hook, err := writeHookFiles(ctx, req, c.HookExe, c.HookSandbox)
	if err != nil {
		return Result{}, err
	}
	defer hook.remove()
	in.Settings = hook.settingsPath()
	watch := newCallWatch(hook, c.Memory, req.Log, c.silenceLimit(), c.now)
	// A context keeps its first cause, so the limit that is due first gives the error (TD-5 of #808).
	ctx, stall := context.WithCancelCause(ctx)
	defer stall(nil)
	stop := watch.start(func(length time.Duration) { stall(silent{length}) })
	res, err := c.run(ctx, bin, req, in, hook.tmpDir(), watch)
	stop()
	res.StopHook, res.LastTool = hook.outcome(), watch.lastTool()
	return res, err
}

// silenceLimit is the silence limit of the runner's calls.
func (c *ClaudeCLI) silenceLimit() time.Duration {
	if c.HookSandbox == nil { // no shell prefix, so no command limit
		return silenceLimit(0)
	}
	return silenceLimit(c.HookSandbox.CommandTimeout)
}

func (c *ClaudeCLI) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// GeneralBash is the allow rule that gives an agent every Bash command (#445).
const GeneralBash = "Bash"

// checkGeneralBash refuses to start a call whose agent has general Bash when the runner has no job
// sandbox: every Bash command then runs through the sandbox's shell prefix, a call with
// dangerouslyDisableSandbox included, so general Bash never runs outside it (NFR-1, EC-11). It fails
// closed, on a workstation as on a runner.
func (c *ClaudeCLI) checkGeneralBash(req Request) error {
	if c.HookSandbox == nil && slices.Contains(req.Agent.Allow, GeneralBash) {
		return &StartError{Reason: fmt.Sprintf("agent %s has general Bash, which runs only in the job's sandbox, and this runner has none", req.Agent.Name)}
	}
	return nil
}

// run runs the CLI once with the input files in, within ctx, the call's own context, whose cause
// is a silent when the silence limit ended it. watch is told what the stream says.
func (c *ClaudeCLI) run(ctx context.Context, bin string, req Request, in InputFiles, tmp string, watch *callWatch) (Result, error) {
	args := Args(req, in)
	if err := checkArgs(args); err != nil {
		return Result{}, err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = req.Dir
	// A process that exits before it reads all of its input is no failure of its own: os/exec ignores
	// the broken pipe, and the outcome comes from the output and the context as for any run.
	cmd.Stdin = strings.NewReader(req.Task)
	cmd.WaitDelay = c.WaitDelay
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = DefaultWaitDelay
	}
	cmd.Env = c.Env
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = ChildEnv(cmd.Env, c.Auth)
	if c.Proxy != nil {
		cmd.Env = ProxiedEnv(cmd.Env, c.Auth, *c.Proxy)
	}
	if tmp != "" {
		// The CLI's own temporary directory is the sandbox's, so the working-directory file each
		// command writes lands where the CLI reads it (FR-25).
		cmd.Env = append(slices.Clone(cmd.Env), "TMPDIR="+tmp, "CLAUDE_CODE_TMPDIR="+tmp)
	}
	if c.Installer != nil {
		cmd.Env = append(slices.Clone(cmd.Env), quietCLI...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	tw := &transcriptWriter{out: c.Transcript, agent: req.Agent.Name, watch: watch}
	if tw.out == nil {
		tw.out = io.Discard
	}
	cmd.Stdout = io.MultiWriter(&stdout, tw)
	err := runAndReap(ctx, cmd)
	tw.flush()
	if errors.Is(err, syscall.E2BIG) {
		// The arguments and the environment together are too large, though no argument is alone.
		return Result{}, &StartError{Reason: "the command line and the environment of claude are too large", Err: err}
	}
	// Before the output is read: a resumed call that stalled is no failed resume.
	var quiet silent
	if errors.As(context.Cause(ctx), &quiet) {
		return Result{}, watch.stalled(req.Agent.Name, quiet.length)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return Result{}, &TimeoutError{Agent: req.Agent.Name, Timeout: req.Agent.Timeout}
	}
	var before *sessionUsage
	if req.Resume != "" {
		before = c.session(req.Resume)
	}
	res, after, parseErr := parseResult(stdout.Bytes(), before)
	if parseErr != nil {
		if req.Resume != "" {
			return Result{}, &ResumeError{Agent: req.Agent.Name, Reason: resumeReason("no result event", req.Resume, err, stderr.String())}
		}
		if err != nil {
			return Result{}, fmt.Errorf("claude: %w: %s", err, tail(stderr.String(), 500))
		}
		return Result{}, parseErr
	}
	c.setSession(cmp.Or(res.SessionID, req.Resume), after)
	if res.IsError {
		return res, c.runError(req, res, stderr.String())
	}
	return res, nil
}

// runAndReap runs cmd in a process group of its own and, once it has exited on any outcome, a timeout
// included, kills every process it left alive (reap), so nothing the call started writes to the
// checkout after Run returns: not before the engine discards, hands off or commits, nor during the next
// call (#445, FR-12). A stopped context kills the whole group, not the CLI alone. While the CLI runs,
// the orphans that have exited are collected (collect), and that ends before the reap starts (#697).
// Before each kill, and once the CLI has exited, it signals the end of the processes to ctx, for the
// memory measurement (#816).
func runAndReap(ctx context.Context, cmd *exec.Cmd) error {
	startOwnGroup(cmd)
	cmd.Cancel = func() error {
		memwatch.ProcessesEnded(ctx)
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	before := strays()
	stop := collect(before)
	if err := start(cmd); err != nil {
		stop()
		return err
	}
	pid := cmd.Process.Pid
	err := cmd.Wait()
	memwatch.ProcessesEnded(ctx)
	stop()
	untrack(pid)
	reap(pid, before)
	return err
}

// runError is the error of a result that reports one, checked in this order:
//   - a *UsageLimitError for a stop on the usage limit of a subscription (claude.auth oauth_token
//     only; with an API key the CLI retries rate-limit errors itself);
//   - a *TurnLimitError for a stop at the turn limit;
//   - a *ResumeError for a resume whose call did no turn (an unknown session, for one);
//   - else "agent <name> stopped: <text>".
func (c *ClaudeCLI) runError(req Request, res Result, stderr string) error {
	name := req.Agent.Name
	if c.Auth == AuthOAuthToken {
		if lim, ok := usageLimit(name, res, c.now()); ok {
			return lim
		}
	}
	if res.subtype == subtypeMaxTurns {
		return &TurnLimitError{Agent: name, Result: res}
	}
	if req.Resume != "" && res.Turns == 0 {
		return &ResumeError{Agent: name, Reason: resumeReason(res.Text, req.Resume, nil, stderr)}
	}
	return fmt.Errorf("agent %s stopped: %s", name, res.Text)
}

// checkArgs refuses a command line with an argument over MaxArgLen, which exec would refuse with
// E2BIG. The task, the prompt and the subagent definitions are not arguments, so this is a safety net
// for what is left (tool rules, for one). It names the argument by its position, never its content.
func checkArgs(args []string) error {
	for i, a := range args {
		if len(a) > MaxArgLen {
			return &StartError{Reason: fmt.Sprintf("argument %d of the claude command line is %d bytes, over the limit of %d", i+1, len(a), MaxArgLen)}
		}
	}
	return nil
}

// scoutGuard is the command of the scout guard's hook, run by the harness executable exe; "" without one.
func scoutGuard(exe string) string {
	if exe == "" {
		return ""
	}
	return scoutGuardCommand(exe)
}

// writeInputFiles writes the agent's prompt and, when the run delegates, the subagent definitions,
// each to a new temporary file outside the checkout. os.CreateTemp makes them with mode 0600. remove
// deletes them: the caller defers it, whatever the outcome. guard is the scout guard's command.
func writeInputFiles(req Request, guard string) (in InputFiles, remove func(), err error) {
	var paths []string
	remove = func() {
		for _, p := range paths {
			// A file left behind lies in the temporary directory, outside the checkout, readable by
			// its owner only; the run's outcome does not depend on it.
			_ = os.Remove(p)
		}
	}
	dir, err := InputDir(os.TempDir(), req.Dir)
	if err != nil {
		return InputFiles{}, remove, err
	}
	in.Tmp = dir
	if in.Prompt, err = writeTemp(dir, req.Agent.SystemPrompt()); err != nil {
		return InputFiles{}, remove, fmt.Errorf("write the prompt of agent %s to a temporary file: %w", req.Agent.Name, err)
	}
	paths = append(paths, in.Prompt)
	if defs, _, _ := req.Delegation.subagentArgs(req.allowed(), req.Agent.Deny, guard); defs != "" {
		if in.Agents, err = writeTemp(dir, defs); err != nil {
			remove()
			return InputFiles{}, func() {}, fmt.Errorf("write the subagents of agent %s to a temporary file: %w", req.Agent.Name, err)
		}
		paths = append(paths, in.Agents)
	}
	return in, remove, nil
}

// InputDir is where the engine's files of a call go, and the full texts of a run (TextDir): the
// temporary directory tmp, or /tmp when tmp is the checkout dir or lies under it (a runner may set
// TMPDIR inside the checkout).
func InputDir(tmp, dir string) (string, error) {
	tmp, err := filepath.Abs(tmp)
	if err != nil {
		return "", fmt.Errorf("locate the temporary directory: %w", err)
	}
	checkout, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("locate the checkout: %w", err)
	}
	rel, err := filepath.Rel(checkout, tmp)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "/tmp", nil
	}
	return tmp, nil
}

// writeTemp writes content to a new file in dir and returns its path; on failure, no file is left.
func writeTemp(dir, content string) (string, error) {
	f, err := os.CreateTemp(dir, inputFilePrefix+"*")
	if err != nil {
		return "", err
	}
	_, werr := f.WriteString(content)
	if err := errors.Join(werr, f.Close()); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}
