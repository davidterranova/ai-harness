package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/gitops"
)

// runCheckHook is `harness check-hook --config <file>`, the Stop hook the engine gives the implementer
// and the reproducer (#423). It reads the Stop event on stdin and the configuration the engine wrote for
// the call, outside the checkout. It allows the stop with no output, or blocks it with the CLI's JSON
// decision on stdout, exiting 0 either way. When it cannot do its work, it returns the reason, which
// main prints to stderr with exit 1: the CLI reads that as a non-blocking error and lets the agent stop
// (FR-14), and the engine's own checks decide. It never exits 2, which would block.
func runCheckHook(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("check-hook", flag.ContinueOnError)
	fs.SetOutput(stderr)
	config := fs.String("config", "", "the hook configuration the engine wrote for the call")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *config == "" {
		return errors.New("check-hook: no --config: it runs only as the Stop hook of an agent call, with the configuration the engine writes")
	}
	// The call's silence does not count while this lock is held (#813). Without it, no check runs: long
	// checks would pass for a stall, and the engine's own check step decides anyway.
	release, err := agent.HoldHookLock(*config)
	if err != nil {
		return fmt.Errorf("check-hook: %w", err)
	}
	defer release()
	cfg, err := agent.ReadHookConfig(*config)
	if err != nil {
		return fmt.Errorf("check-hook: %w", err)
	}
	input, err := io.ReadAll(stdin)
	if err != nil {
		return fmt.Errorf("check-hook: read the stop event: %w", err)
	}
	// The checks run in the sandbox the engine settled at the job's start, which the configuration
	// names, never with a policy read from the checkout (FR-13). Without one, no check runs: the agent
	// stops, and the engine's own check step decides.
	sb, err := hookJobSandbox(cfg.Sandbox)
	if err != nil {
		return fmt.Errorf("check-hook: %w", err)
	}
	if sb == nil {
		return errors.New("check-hook: the hook configuration names no sandbox policy, so no check runs; the engine's check step decides")
	}
	// The comparison of the files before a second run (#847) writes a copy of the index to TMPDIR, which the
	// CLI sets to the call's own directory: the agent can write there from its sandbox, and git runs outside
	// it. So it goes to the engine's run directory, which the sandbox hides, as the checks' own do.
	restore, err := setTempDir(sb.RunDir)
	if err != nil {
		return fmt.Errorf("check-hook: %w", err)
	}
	defer restore()
	// The checkout's directory only: no credentials.
	d, err := dispatch.CheckHook(ctx, cfg, input, newCheckRunner(sb), gitops.Repo{Dir: cfg.Dir}.WorkTree, time.Now)
	if err != nil {
		return fmt.Errorf("check-hook: %w", err)
	}
	if !d.Block {
		return nil
	}
	return json.NewEncoder(stdout).Encode(struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}{"block", d.Reason})
}

// setTempDir makes dir the temporary directory of this process, until restore.
func setTempDir(dir string) (restore func(), err error) {
	before, was := os.LookupEnv("TMPDIR")
	if err := os.Setenv("TMPDIR", dir); err != nil {
		return nil, fmt.Errorf("set the temporary directory: %w", err)
	}
	return func() {
		if was {
			_ = os.Setenv("TMPDIR", before)
			return
		}
		_ = os.Unsetenv("TMPDIR")
	}, nil
}
