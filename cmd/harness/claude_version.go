package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// runClaudeVersion prints the Claude Code CLI version the catalog pins (claude.yaml, cli.version),
// for install.sh --claude and the runner image build. Only the version goes to stdout.
func runClaudeVersion(args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("claude-version", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harnessDir := fs.String("harness", defaultHarnessDir(getenv), "harness directory: claude.yaml")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("claude-version: unexpected argument %q", fs.Arg(0))
	}
	cfg, err := agent.Load(os.DirFS(*harnessDir))
	if err != nil {
		return fmt.Errorf("agents: %w", err)
	}
	v, err := cfg.CLIVersion()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, v)
	return err
}
