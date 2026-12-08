package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

var _ Runner = (*ClaudeCLI)(nil)

// ClaudeCLI runs agents with the Claude Code CLI in headless mode (`claude -p`).
type ClaudeCLI struct {
	// Bin is the claude executable; "claude" when empty.
	Bin string
	// Env is the environment of the child process; os.Environ() when nil.
	Env []string
}

// Args builds the command line for a request. Tools outside Allow are denied in headless mode.
// Each tool rule is its own argument: joined with commas, rules such as "Bash(git log:*)" are split
// on their spaces and never match.
func Args(req Request) []string {
	args := []string{
		"-p", req.Task,
		"--model", req.Agent.Model,
		"--max-turns", strconv.Itoa(req.Agent.MaxTurns),
		"--output-format", "json",
		"--append-system-prompt", req.Agent.Prompt,
		// Isolation: the run behaves the same on a runner and on a workstation. It reads the
		// repository's own settings, but no user settings, no MCP servers (an onboarded repo's
		// .mcp.json could otherwise give the agent tools nobody reviewed) and no skills or commands.
		"--setting-sources", "project",
		"--strict-mcp-config",
		"--disable-slash-commands",
		"--allowedTools",
	}
	args = append(args, req.Agent.Allow...)
	if len(req.Agent.Deny) > 0 {
		args = append(args, "--disallowedTools")
		args = append(args, req.Agent.Deny...)
	}
	return args
}

// CheckToken catches the usual mistakes with the Claude credential before a run: missing, or
// copied with a line break or spaces (claude setup-token prints a long token that terminals wrap).
// It never includes the value in its message.
func CheckToken(name, value string) error {
	switch {
	case value == "":
		return fmt.Errorf("the %s secret is not available to this repository (a user-level secret does not reach organisation repositories)", name)
	case strings.ContainsAny(value, " \t\r\n"):
		return fmt.Errorf("the %s secret contains spaces or line breaks (%d characters); re-enter it as one line", name, len(value))
	}
	return nil
}

// FailingRunner fails every run with the same error, used when runs cannot work at all.
type FailingRunner struct{ Err error }

func (f FailingRunner) Run(context.Context, Request) (Result, error) { return Result{}, f.Err }

// cliResult is the JSON document `claude -p --output-format json` prints (spike F9).
type cliResult struct {
	Result     string  `json:"result"`
	IsError    bool    `json:"is_error"`
	NumTurns   int     `json:"num_turns"`
	DurationMS int64   `json:"duration_ms"`
	CostUSD    float64 `json:"total_cost_usd"`
	Subtype    string  `json:"subtype"`
	Usage      struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

// ParseResult reads the CLI's JSON output.
func ParseResult(out []byte) (Result, error) {
	var r cliResult
	if err := json.Unmarshal(bytes.TrimSpace(out), &r); err != nil {
		return Result{}, fmt.Errorf("claude output is not JSON: %w", err)
	}
	res := Result{
		Text: r.Result, IsError: r.IsError, Turns: r.NumTurns, CostUSD: r.CostUSD,
		Duration:    time.Duration(r.DurationMS) * time.Millisecond,
		InputTokens: r.Usage.InputTokens, OutputTokens: r.Usage.OutputTokens,
	}
	if res.IsError && res.Text == "" {
		res.Text = r.Subtype
	}
	return res, nil
}

func (c *ClaudeCLI) Run(ctx context.Context, req Request) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, req.Agent.Timeout)
	defer cancel()
	bin := c.Bin
	if bin == "" {
		bin = "claude"
	}
	cmd := exec.CommandContext(ctx, bin, Args(req)...)
	cmd.Dir = req.Dir
	cmd.Env = c.Env
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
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
