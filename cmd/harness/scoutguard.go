package main

import (
	"errors"
	"fmt"
	"io"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// errScoutRefused is the scout guard's refusal: harness exits with status 2, which the CLI reads as a
// PreToolUse hook's block, and the reason on stderr reaches the scout.
var errScoutRefused = errors.New("refused by the scout guard")

// runScoutGuard is `harness scout-guard`, the PreToolUse hook of the scout's Bash (#468): it reads the
// hook input on stdin and refuses a command that would rewrite the checkout (agent.ScoutGuard). It
// gives no decision otherwise, so the session's rules still apply.
func runScoutGuard(stdin io.Reader, stderr io.Writer) error {
	reason, refused := agent.ScoutGuard(stdin)
	if !refused {
		return nil
	}
	if _, err := fmt.Fprintln(stderr, reason); err != nil {
		return fmt.Errorf("scout-guard: %w", err)
	}
	return errScoutRefused
}
