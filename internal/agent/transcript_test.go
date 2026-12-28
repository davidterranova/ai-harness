package agent

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// stream is what `claude -p --output-format stream-json --verbose` prints, shortened.
const stream = `{"type":"system","subtype":"init","session_id":"s"}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}}]}}
{"type":"rate_limit_event"}
{"type":"user","message":{"content":[{"type":"tool_result","is_error":true,"content":"permission denied: rm"}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"/w/main.go"}},{"type":"text","text":"Done.\nVERDICT: approve"}]}}
{"type":"result","subtype":"success","is_error":false,"num_turns":3,"duration_ms":4200,"result":"Done.","total_cost_usd":0.031,"usage":{"input_tokens":12,"output_tokens":7}}
`

func TestParseResultReadsTheStreamsResult(t *testing.T) {
	res, err := ParseResult([]byte(stream))
	if err != nil || res.Text != "Done." || res.Turns != 3 || res.CostUSD != 0.031 || res.OutputTokens != 7 {
		t.Fatalf("ParseResult = %+v, %v", res, err)
	}
	if _, err := ParseResult([]byte(`{"type":"system","subtype":"init"}`)); err == nil {
		t.Fatal("a stream without a result event is an error")
	}
}

func TestTranscriptHasOneLinePerStep(t *testing.T) {
	var out bytes.Buffer
	w := &transcriptWriter{out: &out, agent: "reviewer"}
	// Written in odd chunks, as a pipe delivers it.
	for i := 0; i < len(stream); i += 37 {
		end := min(i+37, len(stream))
		if _, err := w.Write([]byte(stream[i:end])); err != nil {
			t.Fatal(err)
		}
	}
	w.flush()
	want := []string{
		"[reviewer] → Bash go test ./...",
		"[reviewer] ← tool error: \"permission denied: rm\"",
		"[reviewer] → Read /w/main.go",
		"[reviewer] says: Done.",
		"[reviewer] says: VERDICT: approve",
		"[reviewer] result: success, 3 turns, ~$0.03",
	}
	if got := strings.Split(strings.TrimSpace(out.String()), "\n"); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("transcript:\n%s", out.String())
	}
}

// assistantEvent is the stream line of an assistant step that holds blocks.
func assistantEvent(t *testing.T, blocks ...map[string]any) string {
	t.Helper()
	return event(t, "assistant", blocks)
}

// event is a stream line of type typ whose message holds blocks.
func event(t *testing.T, typ string, blocks []map[string]any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"type": typ, "message": map[string]any{"content": blocks}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

func TestTranscriptLines(t *testing.T) {
	thinking := func(s string) map[string]any {
		return map[string]any{"type": "thinking", "thinking": s, "signature": "MARKER-signature"}
	}
	message := func(s string) map[string]any { return map[string]any{"type": "text", "text": s} }
	use := func(id, name, key, value string) map[string]any {
		return map[string]any{"type": "tool_use", "id": id, "name": name, "input": map[string]any{key: value}}
	}
	result := func(id, content string) map[string]any {
		return map[string]any{"type": "tool_result", "tool_use_id": id, "content": content}
	}
	redacted := map[string]any{"type": "redacted_thinking", "data": "MARKER-redacted"}
	long := strings.Repeat("a long line of a message ", 20)

	tests := map[string]struct {
		stream string
		want   []string
	}{
		"a thinking block keeps its lines, each with the prefix": {
			stream: assistantEvent(t, thinking("first\n::error::second\nthird\n")),
			want: []string{
				"[reviewer] thinking: first",
				"[reviewer] thinking: ::error::second",
				"[reviewer] thinking: third",
			},
		},
		"blank lines and carriage returns": {
			stream: assistantEvent(t, thinking("a\r\n\r\nb\r::error::c"), message("d\r::warning::e")),
			want: []string{
				"[reviewer] thinking: a",
				"[reviewer] thinking: ",
				"[reviewer] thinking: b",
				"[reviewer] thinking: ::error::c",
				"[reviewer] says: d",
				"[reviewer] says: ::warning::e",
			},
		},
		"a long message is written whole": {
			stream: assistantEvent(t, message(long+"\n\n"+long)),
			want:   []string{"[reviewer] says: " + long, "[reviewer] says: ", "[reviewer] says: " + long},
		},
		"a subagent's text has its mark on every line": {
			stream: `{"type":"assistant","parent_tool_use_id":"toolu_1","message":{"model":"haiku","content":[{"type":"text","text":"a\nb"}]}}` + "\n",
			want:   []string{"[reviewer ↳ subagent haiku] says: a", "[reviewer ↳ subagent haiku] says: b"},
		},
		"parallel calls end in reverse order, and a result of an unknown call": {
			stream: assistantEvent(t, use("t1", "Bash", "command", "go test ./..."), use("t2", "Read", "file_path", "/w/main.go")) +
				event(t, "user", []map[string]any{result("t2", "x")}) +
				event(t, "user", []map[string]any{result("t1", "y"), result("t9", "z")}),
			want: []string{
				"[reviewer] → Bash go test ./...",
				"[reviewer] → Read /w/main.go",
				"[reviewer] ← done: Read /w/main.go",
				"[reviewer] ← done: Bash go test ./...",
				"[reviewer] ← done",
			},
		},
		"no result content, signature or redacted data": {
			stream: assistantEvent(t, thinking("why"), redacted, use("t1", "Read", "file_path", "f")) +
				event(t, "user", []map[string]any{result("t1", "MARKER-result")}) +
				`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2","content":[{"type":"text","text":"MARKER-blocks"}]}]},"tool_use_result":{"stdout":"MARKER-extra"}}` + "\n",
			want: []string{
				"[reviewer] thinking: why",
				"[reviewer] → Read f",
				"[reviewer] ← done: Read f",
				"[reviewer] ← done",
			},
		},
		"empty and redacted thinking write nothing, and the later steps follow": {
			stream: assistantEvent(t, thinking(""), thinking(" \n"), redacted) +
				assistantEvent(t, message(""), use("t1", "Grep", "pattern", "foo")) +
				assistantEvent(t, message("found")),
			want: []string{"[reviewer] → Grep foo", "[reviewer] says: found"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			w := &transcriptWriter{out: &out, agent: "reviewer"}
			if _, err := w.Write([]byte(tc.stream)); err != nil {
				t.Fatal(err)
			}
			w.flush()
			if want := strings.Join(tc.want, "\n") + "\n"; out.String() != want {
				t.Errorf("transcript:\n%q\nwant\n%q", out.String(), want)
			}
			if strings.Contains(out.String(), "MARKER") {
				t.Errorf("the transcript holds what it must not:\n%s", out.String())
			}
		})
	}
}
