package agent

import (
	"bytes"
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
		"[reviewer] says: Done. VERDICT: approve",
		"[reviewer] result: success, 3 turns, ~$0.03",
	}
	if got := strings.Split(strings.TrimSpace(out.String()), "\n"); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("transcript:\n%s", out.String())
	}
}
