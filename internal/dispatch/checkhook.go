package dispatch

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
)

// CheckTimeout bounds one project check, in the engine's check step and in the Stop hook.
const CheckTimeout = 15 * time.Minute

// hookMargin is how long before the call's end the Stop hook stops a check, or starts none, so that
// the agent's change reaches the engine's checks instead of being lost to the call's timeout (FR-12).
const hookMargin = time.Minute

// HookDecision is what `harness check-hook` answers the CLI: allow the stop, or block it with a reason
// the agent reads.
type HookDecision struct {
	Block  bool
	Reason string
}

// hookInput is the part of the Stop hook's input (stdin) the hook reads.
type hookInput struct {
	// LastAssistantMessage is the text of the agent's last message, when the CLI gives it.
	LastAssistantMessage *string `json:"last_assistant_message"`
	// TranscriptPath is the session's transcript (JSONL), read when the CLI gives no last message.
	TranscriptPath string `json:"transcript_path"`
}

// CheckHook decides a stop of a call with a Stop hook (#423), in this order:
//   - with MaxHookBlocks blocks in the state, it allows, running nothing (FR-9);
//   - a last message with a NEEDS_INPUT: line is allowed, running nothing (FR-8);
//   - from the call's end less a minute on, it allows, running nothing (FR-12);
//   - checks mode: it runs cfg's checks in cfg.Dir, in order, a failed one a second time by the rule of the
//     engine's own passes (checkRule, #847), and blocks at the first that fails with the retry task of the
//     engine (fixTaskFor) (FR-5, FR-6);
//   - test mode: it runs the `TEST:` line's command and allows only when it ran and failed; it blocks
//     with the engine's follow-up when there is no line, the command did not run, or it passes (FR-7).
//
// A check or a test the context, the per-check limit or the call's end stopped decides nothing: the
// stop is allowed. Each block adds one to the state, which also names the unstable checks for the engine
// (ReadStopHook). tree is a hash of the files that the engine would commit. An error (unreadable state,
// unparsable input) means the hook could not do its work: the caller allows the stop (FR-14).
func CheckHook(ctx context.Context, cfg agent.HookConfig, input []byte, run CheckRunner, tree func(context.Context) (string, error), now func() time.Time) (HookDecision, error) {
	st, err := agent.ReadHookState(cfg.State)
	if err != nil {
		return HookDecision{}, err
	}
	if st.Blocks >= agent.MaxHookBlocks {
		return HookDecision{}, nil
	}
	last, err := lastMessage(input)
	if err != nil {
		return HookDecision{}, err
	}
	if _, ok := needsInput(last); ok {
		return HookDecision{}, nil
	}
	if !cfg.CallEnd.IsZero() {
		end := cfg.CallEnd.Add(-hookMargin)
		if !now().Before(end) {
			return HookDecision{}, nil
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, end)
		defer cancel()
	}
	var reason, label string
	if cfg.Mode == agent.HookTest {
		reason, label = hookTest(ctx, cfg.Dir, last, run)
	} else if reason, label, err = hookChecks(ctx, cfg, &st, run, tree, now); err != nil {
		return HookDecision{}, err
	}
	if reason == "" {
		return HookDecision{}, nil
	}
	st.Blocks++
	st.Reasons = append(st.Reasons, label)
	if err := agent.WriteHookState(cfg.State, st); err != nil {
		return HookDecision{}, err
	}
	return HookDecision{Block: true, Reason: reason}, nil
}

// hookChecks runs the checks of cfg, each settled by checkRule, and returns the reason and the label of a
// block, both "" when every check passes or a run of one, the second included, was stopped before its
// verdict. It writes an unstable check to the state st before the next check, which the call's end may cut.
func hookChecks(ctx context.Context, cfg agent.HookConfig, st *agent.HookOutcome, run CheckRunner, tree func(context.Context) (string, error), now func() time.Time) (reason, label string, err error) {
	rule := checkRule{
		run: func(ctx context.Context, command string) (string, error) {
			out, stopped, err := runBounded(ctx, cfg.Dir, command, run)
			if stopped {
				return "", &jobDeadlineError{}
			}
			return neutralise(out), err
		},
		tree: tree,
		left: func() (time.Duration, bool) {
			return cfg.CallEnd.Add(-hookMargin).Sub(now()), !cfg.CallEnd.IsZero()
		},
		now: now,
		// The hook has no job log: the engine's `stop hook` entry names its unstable checks.
		log: slog.New(slog.DiscardHandler),
	}
	for _, c := range cfg.Checks {
		outcomes, _, cut := rule.settle(ctx, []string{c})
		if cut != nil {
			return "", "", nil
		}
		o := outcomes[0]
		if o.Unstable {
			st.AddUnstable(agent.UnstableCheck{Check: c, Output: endOfFailure(o)})
			if err := agent.WriteHookState(cfg.State, *st); err != nil {
				return "", "", err
			}
		}
		if o.Result != nextactions.CheckFailed {
			continue
		}
		label = fmt.Sprintf("check `%s` failed", c)
		switch {
		case o.Unconfirmed == nextactions.UnconfirmedCut, o.Unconfirmed == nextactions.UnconfirmedUnread && ctx.Err() != nil:
			return "", "", nil // the call's end cut the second run, or the look at the files before it
		case o.Unconfirmed != "":
			label += ", not confirmed"
		}
		return fixTaskFor(o, hookUnconfirmedReason(o.Unconfirmed)), label, nil
	}
	return "", "", nil
}

// hookUnconfirmedReason is nextactions.UnconfirmedReason for the Stop hook, whose time ends with the call, not
// with the job.
func hookUnconfirmedReason(code string) string {
	if code == nextactions.UnconfirmedNoTime {
		return "too little time was left before the end of this call to run it again"
	}
	return nextactions.UnconfirmedReason(code)
}

// endOfFailure is the end of the output of the failure of o, at most checkOutputLimit characters, with "…"
// first when it began earlier.
func endOfFailure(o checkOutcome) string {
	failure := strings.TrimSpace(o.failure())
	if _, cut := lastRunes(failure, checkOutputLimit); !cut {
		return failure
	}
	end, _ := lastRunes(failure, checkOutputLimit-1)
	return "…" + end
}

// ReadStopHook logs what the Stop hook of a call of agentName for the ticket issue did, h, and returns the
// unstable checks it found; nothing for a call without a hook. The state comes from outside the engine's
// process: only project checks count, and their outputs are neutralised. A state that could not be read gives
// a warning only, as it says nothing (#847, EC-9).
func (s *Service) ReadStopHook(issue int64, agentName string, h *agent.HookOutcome) []agent.UnstableCheck {
	if h == nil {
		return nil
	}
	if h.Unread != nil {
		s.Log.Warn("stop hook state not read: its blocks and its unstable checks are unknown", "issue", issue, "agent", agentName, "error", h.Unread)
		return nil
	}
	var found agent.HookOutcome
	var names []string
	for _, u := range h.Unstable {
		if s.States != nil && slices.Contains(s.States.Project.Checks, u.Check) {
			found.AddUnstable(agent.UnstableCheck{Check: u.Check, Output: neutralise(u.Output)})
		}
	}
	for _, u := range found.Unstable {
		names = append(names, u.Check)
	}
	s.Log.Info("stop hook", "issue", issue, "agent", agentName, "blocks", h.Blocks, "reasons", h.Reasons, "unstable", names)
	return found.Unstable
}

// hookTest runs the `TEST:` command of the last message and returns the reason and the label of a
// block, both "" when the command ran and failed, or was stopped before its verdict.
func hookTest(ctx context.Context, dir, last string, run CheckRunner) (reason, label string) {
	m := testLine.FindStringSubmatch(last)
	if m == nil {
		return noTestLineTask, "no `TEST:` line"
	}
	command := testCommand(m[1])
	out, stopped, err := runBounded(ctx, dir, command, run)
	switch {
	case stopped:
		return "", ""
	case err != nil && !didNotRun(err):
		return "", ""
	case err != nil:
		return testNotRunTask(command, err, out), fmt.Sprintf("test `%s` did not run", command)
	}
	return testPassesTask(command, out), fmt.Sprintf("test `%s` passes", command)
}

// runBounded runs one command within ctx and CheckTimeout; stopped tells that one of them ended it, so
// its outcome is no verdict.
func runBounded(ctx context.Context, dir, command string, run CheckRunner) (out string, stopped bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, CheckTimeout)
	defer cancel()
	if ctx.Err() != nil {
		return "", true, ctx.Err()
	}
	out, err = run(ctx, dir, command)
	return out, err != nil && ctx.Err() != nil, err
}

// lastMessage is the agent's last message: the input's last-message field when the CLI gives one, else
// the text of the last assistant entry of the transcript.
func lastMessage(input []byte) (string, error) {
	var in hookInput
	if err := json.Unmarshal(input, &in); err != nil {
		return "", fmt.Errorf("parse the stop hook's input: %w", err)
	}
	if in.LastAssistantMessage != nil {
		return *in.LastAssistantMessage, nil
	}
	if in.TranscriptPath == "" {
		return "", errors.New("the stop hook's input holds neither the last message nor a transcript")
	}
	return lastTranscriptText(in.TranscriptPath)
}

// transcriptEntry is the part of a transcript line the hook reads.
type transcriptEntry struct {
	Type    string `json:"type"`
	Message struct {
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

// lastTranscriptText is the text of the last assistant entry with text in a transcript (JSONL).
func lastTranscriptText(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("read the transcript: %w", err)
	}
	defer func() { _ = f.Close() }()
	var last string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 64*1024*1024)
	for sc.Scan() {
		var e transcriptEntry
		if json.Unmarshal(sc.Bytes(), &e) != nil || e.Type != "assistant" {
			continue
		}
		if text := contentText(e.Message.Content); text != "" {
			last = text
		}
	}
	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("read the transcript: %w", err)
	}
	return last, nil
}

// contentText joins the text blocks of a message's content, a string or a list of blocks.
func contentText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}
