package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// transcriptWriter turns the CLI's stream-json events into readable lines, one or more per step, as the
// events arrive. It never writes what a successful tool call returned, a thinking block's signature or a
// redacted block's data.
type transcriptWriter struct {
	out   io.Writer
	agent string
	buf   []byte
	// calls holds, per tool call id still running, the name and summary of its line, for the line of its end.
	calls map[string]string
	// subModels holds, per subagent (its parent tool call), the model of its last event that named one,
	// for the lines of its tool results.
	subModels map[string]string
	// watch, when set, is told of each event, each tool call and the command of each Bash call, a
	// subagent's included.
	watch *callWatch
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
	Type string `json:"type"`
	Text string `json:"text"`
	// Thinking is the text of a thinking block.
	Thinking string `json:"thinking"`
	// ID names a tool_use block; ToolUseID, on a tool_result block, is the ID of its call.
	ID        string          `json:"id"`
	ToolUseID string          `json:"tool_use_id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

func (w *transcriptWriter) line(raw []byte) {
	var ev streamEvent
	err := json.Unmarshal(raw, &ev)
	// A complete event has a type, even when another field has a form the transcript does not know: it ends
	// the silence all the same. A line that is no JSON, or a part of an event, leaves the type empty.
	if ev.Type != "" {
		w.watch.event()
	}
	if err != nil {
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
				call := b.Name + " " + toolSummary(b.Name, b.Input)
				w.started(b.ID, call)
				w.watch.started(b.ID, call)
				w.printf(who, "→ %s", call)
				if b.Name == GeneralBash {
					var in struct {
						Command string `json:"command"`
					}
					_ = json.Unmarshal(b.Input, &in) // an input of another form names no command
					w.watch.ran(in.Command)
				}
			case "thinking":
				w.text(who, "thinking", b.Thinking)
			case "text":
				w.text(who, "says", b.Text)
			}
		}
	case "user":
		for _, b := range blocks {
			if b.Type == "tool_result" {
				w.ended(who, b)
			}
		}
	case "result":
		w.printf(who, "result: %s, %d turns, ~$%.2f", ev.Subtype, ev.NumTurns, ev.CostUSD)
	}
}

// started remembers a tool call under its id until its result comes.
func (w *transcriptWriter) started(id, call string) {
	if id == "" {
		return
	}
	if w.calls == nil {
		w.calls = map[string]string{}
	}
	w.calls[id] = call
}

// ended writes the line of a tool result: the error, else the call that ended, without what it returned.
func (w *transcriptWriter) ended(who string, b contentBlock) {
	call := w.calls[b.ToolUseID]
	delete(w.calls, b.ToolUseID)
	w.watch.ended(b.ToolUseID)
	switch {
	case b.IsError:
		w.printf(who, "← tool error: %s", clip(string(b.Content), 300))
	case call == "":
		w.printf(who, "← done")
	default:
		w.printf(who, "← done: %s", call)
	}
}

// lineBreaks turns every kind of line break into a newline.
var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// text writes a thinking text or a message in full, each of its lines behind the prefix and the label, so
// that none of them can start with a CI workflow command such as ::error::. A blank text writes nothing.
func (w *transcriptWriter) text(who, label, s string) {
	if strings.TrimSpace(s) == "" {
		return
	}
	for line := range strings.SplitSeq(strings.TrimRight(lineBreaks.Replace(s), "\n"), "\n") {
		w.printf(who, "%s: %s", label, line)
	}
}

func (w *transcriptWriter) printf(who, format string, a ...any) {
	_, _ = fmt.Fprintf(w.out, "[%s] %s\n", who, fmt.Sprintf(format, a...))
}

// summaryLen is how much of a tool call a log line shows.
const summaryLen = 200

// toolSummary is the part of a tool call worth a log line: the command, the file or the pattern.
func toolSummary(name string, input json.RawMessage) string {
	var in map[string]any
	_ = json.Unmarshal(input, &in)
	for _, key := range []string{"command", "file_path", "pattern", "path", "url"} {
		if v, ok := in[key].(string); ok {
			return clip(v, summaryLen)
		}
	}
	return clip(string(input), summaryLen)
}

// clip is s on one line, cut to at most n bytes, never inside a character.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		return s[:n] + "…"
	}
	return s
}
