package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// transcriptWriter turns the CLI's stream-json events into one readable line per step.
type transcriptWriter struct {
	out   io.Writer
	agent string
	buf   []byte
	// subModels holds, per subagent (its parent tool call), the model of its last event that named one,
	// for the lines of its tool results.
	subModels map[string]string
}

func (w *transcriptWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		w.line(w.buf[:i])
		w.buf = w.buf[i+1:]
	}
}

func (w *transcriptWriter) flush() {
	if len(bytes.TrimSpace(w.buf)) > 0 {
		w.line(w.buf)
	}
	w.buf = nil
}

type streamEvent struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	// ParentToolUseID is set on the events of a subagent: the call of the main agent that started it.
	ParentToolUseID string `json:"parent_tool_use_id"`
	Message         struct {
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
	NumTurns int     `json:"num_turns"`
	CostUSD  float64 `json:"total_cost_usd"`
	IsError  bool    `json:"is_error"`
}

type contentBlock struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Name    string          `json:"name"`
	Input   json.RawMessage `json:"input"`
	IsError bool            `json:"is_error"`
	Content json.RawMessage `json:"content"`
}

func (w *transcriptWriter) line(raw []byte) {
	var ev streamEvent
	if json.Unmarshal(raw, &ev) != nil {
		return
	}
	var blocks []contentBlock
	_ = json.Unmarshal(ev.Message.Content, &blocks)
	who := w.agent
	if ev.ParentToolUseID != "" {
		// A subagent's step: marked, with its model when the event names one (a tool result does not).
		who += " ↳ subagent"
		if ev.Message.Model != "" {
			who += " " + ev.Message.Model
			if w.subModels == nil {
				w.subModels = map[string]string{}
			}
			w.subModels[ev.ParentToolUseID] = ev.Message.Model
		} else if m := w.subModels[ev.ParentToolUseID]; m != "" {
			who += " " + m
		}
	}
	switch ev.Type {
	case "assistant":
		for _, b := range blocks {
			switch b.Type {
			case "tool_use":
				w.printf(who, "→ %s %s", b.Name, toolSummary(b.Name, b.Input))
			case "text":
				w.printf(who, "says: %s", clip(b.Text, 300))
			}
		}
	case "user":
		for _, b := range blocks {
			if b.Type == "tool_result" && b.IsError {
				w.printf(who, "← tool error: %s", clip(string(b.Content), 300))
			}
		}
	case "result":
		w.printf(who, "result: %s, %d turns, ~$%.2f", ev.Subtype, ev.NumTurns, ev.CostUSD)
	}
}

func (w *transcriptWriter) printf(who, format string, a ...any) {
	_, _ = fmt.Fprintf(w.out, "[%s] %s\n", who, fmt.Sprintf(format, a...))
}

// toolSummary is the part of a tool call worth a log line: the command, the file or the pattern.
func toolSummary(name string, input json.RawMessage) string {
	var in map[string]any
	_ = json.Unmarshal(input, &in)
	for _, key := range []string{"command", "file_path", "pattern", "path", "url"} {
		if v, ok := in[key].(string); ok {
			return clip(v, 200)
		}
	}
	return clip(string(input), 200)
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
