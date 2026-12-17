package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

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
	// Transcript receives one line per agent step (tool calls, messages, tool errors) as the run
	// goes, for the job log; nil discards them.
	Transcript io.Writer
	// WaitDelay is how long Run waits, once the context ends, for the process's output to close
	// before it gives up on it: a child process that outlives the killed CLI may hold the pipes
	// open. DefaultWaitDelay when zero.
	WaitDelay time.Duration
}

// DefaultWaitDelay is the WaitDelay of a ClaudeCLI that sets none.
const DefaultWaitDelay = 10 * time.Second

// Args builds the command line for a request. Tools outside Allow are denied in headless mode.
// Each tool rule is its own argument: joined with commas, rules such as "Bash(git log:*)" are split
// on their spaces and never match.
func Args(req Request) []string {
	args := []string{
		"-p", req.Task,
		"--model", req.Agent.Model,
		"--max-turns", strconv.Itoa(req.Agent.MaxTurns),
		// stream-json prints each step as it happens (for the transcript) and ends with the same
		// result document as json; headless mode requires --verbose with it.
		"--output-format", "stream-json", "--verbose",
		"--append-system-prompt", req.Agent.Prompt,
		// Isolation: the run behaves the same on a runner and on a workstation. It reads the
		// repository's own settings, but no user settings, no MCP servers (an onboarded repo's
		// .mcp.json could otherwise give the agent tools nobody reviewed) and no skills or commands.
		"--setting-sources", "project",
		"--strict-mcp-config",
		"--disable-slash-commands",
	}
	// Subagents are the harness's own, defined here (never the repository's .claude/agents/, which
	// the allow rules below leave unreachable) and on tools the main agent has.
	agents, allowRules, denyRules := req.Delegation.subagentArgs(req.Agent.Allow, req.Agent.Deny)
	args = append(args, agents...)
	args = append(args, "--allowedTools")
	args = append(args, req.Agent.Allow...)
	args = append(args, allowRules...)
	if deny := append(slices.Clone(req.Agent.Deny), denyRules...); len(deny) > 0 {
		args = append(args, "--disallowedTools")
		args = append(args, deny...)
	}
	if req.Agent.Effort != "" {
		args = append(args, "--effort", req.Agent.Effort)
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
		return fmt.Errorf("the %s secret is not available to this repository (a user-level secret does not reach organisation repositories)", spec.secret)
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
	Usage      struct {
		InputTokens      int `json:"input_tokens"`
		OutputTokens     int `json:"output_tokens"`
		CacheReadTokens  int `json:"cache_read_input_tokens"`
		CacheWriteTokens int `json:"cache_creation_input_tokens"`
	} `json:"usage"`
	// ModelUsage is the usage per model id across the whole run, subagents' models included.
	ModelUsage map[string]struct {
		InputTokens      int     `json:"inputTokens"`
		OutputTokens     int     `json:"outputTokens"`
		CacheReadTokens  int     `json:"cacheReadInputTokens"`
		CacheWriteTokens int     `json:"cacheCreationInputTokens"`
		CostUSD          float64 `json:"costUSD"`
	} `json:"modelUsage"`
}

// ParseResult reads the CLI's output: the last result event of a stream, or a single JSON document.
func ParseResult(out []byte) (Result, error) {
	var r cliResult
	found := false
	for _, line := range bytes.Split(bytes.TrimSpace(out), []byte("\n")) {
		var ev cliResult
		if json.Unmarshal(line, &ev) == nil && (ev.Type == "result" || ev.Type == "") {
			r, found = ev, true
		}
	}
	if !found {
		return Result{}, errors.New("claude output has no result event")
	}
	res := Result{
		Text: r.Result, IsError: r.IsError, Turns: r.NumTurns, CostUSD: r.CostUSD,
		Duration:    time.Duration(r.DurationMS) * time.Millisecond,
		InputTokens: r.Usage.InputTokens, OutputTokens: r.Usage.OutputTokens,
		CacheReadTokens: r.Usage.CacheReadTokens, CacheWriteTokens: r.Usage.CacheWriteTokens,
	}
	addModelUsage(&res, r)
	if res.IsError && res.Text == "" {
		res.Text = r.Subtype
	}
	return res, nil
}

// addModelUsage names the models that worked in the run, keeps their usage, and makes the cost and
// the tokens cover all of them. The result's own totals may count the main agent only, so each figure
// is the larger of that total and the sum the CLI reports per model.
func addModelUsage(res *Result, r cliResult) {
	var sum usage.Usage
	for model, u := range r.ModelUsage {
		res.Models = append(res.Models, model)
		mu := usage.Usage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
			CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens, CostUSD: u.CostUSD}
		if res.ByModel == nil {
			res.ByModel = map[string]usage.Usage{}
		}
		res.ByModel[model] = mu
		sum = sum.Add(mu)
	}
	slices.Sort(res.Models)
	res.modelIn, res.modelCost = sum.InputTokens, sum.CostUSD
	res.InputTokens, res.OutputTokens = max(res.InputTokens, sum.InputTokens), max(res.OutputTokens, sum.OutputTokens)
	res.CacheReadTokens, res.CacheWriteTokens = max(res.CacheReadTokens, sum.CacheReadTokens), max(res.CacheWriteTokens, sum.CacheWriteTokens)
	res.CostUSD = max(res.CostUSD, sum.CostUSD)
}

func (c *ClaudeCLI) Run(ctx context.Context, req Request) (Result, error) {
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
	ctx, cancel := context.WithTimeout(ctx, req.Agent.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, Args(req)...)
	cmd.Dir = req.Dir
	cmd.WaitDelay = c.WaitDelay
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = DefaultWaitDelay
	}
	cmd.Env = c.Env
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = ChildEnv(cmd.Env, c.Auth)
	if c.Installer != nil {
		cmd.Env = append(slices.Clone(cmd.Env), quietCLI...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if c.Transcript != nil {
		tw := &transcriptWriter{out: c.Transcript, agent: req.Agent.Name}
		cmd.Stdout = io.MultiWriter(&stdout, tw)
		defer tw.flush()
	}
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return Result{}, fmt.Errorf("agent %s timed out after %s", req.Agent.Name, req.Agent.Timeout)
	}
	res, parseErr := ParseResult(stdout.Bytes())
	if parseErr != nil {
		if err != nil {
			return Result{}, fmt.Errorf("claude: %w: %s", err, tail(stderr.String(), 500))
		}
		return Result{}, parseErr
	}
	if res.IsError {
		return res, fmt.Errorf("agent %s stopped: %s", req.Agent.Name, res.Text)
	}
	return res, nil
}

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}
