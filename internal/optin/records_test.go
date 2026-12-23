package optin

import (
	"reflect"
	"strings"
	"testing"
)

func TestRecords(t *testing.T) {
	run := "<!-- ai-harness:tests-recorded suite=claude-it outcome=run by=alice cmd=42 --> ✅ `claude-it` run."
	tests := []struct {
		name string
		text string
		want []Record
	}{
		{name: "none", text: "Closes #4\n\nSummary."},
		{name: "a marker at line start", text: "Closes #4\n\n" + run + "\n", want: []Record{{Suite: "claude-it", Outcome: OutcomeRun, By: "alice", Command: 42}}},
		{name: "a marker mid-line does not count", text: "see " + run},
		{name: "a marker in a patch line does not count", text: "```diff\n+" + run + "\n```"},
		{name: "a broken marker does not count", text: "<!-- ai-harness: tests-recorded suite=claude-it outcome=run by=alice cmd=42 -->"},
		{
			name: "the first record per suite counts",
			text: run + "\n<!-- ai-harness:tests-recorded suite=claude-it outcome=dismissed by=bob cmd=43 -->\n<!-- ai-harness:tests-recorded suite=sandbox-it outcome=dismissed by=bob cmd=44 --> x",
			want: []Record{{Suite: "claude-it", Outcome: OutcomeRun, By: "alice", Command: 42}, {Suite: "sandbox-it", Outcome: OutcomeDismissed, By: "bob", Command: 44}},
		},
		{
			name: "more fields are ignored",
			text: "<!-- ai-harness:tests-recorded suite=forge-it outcome=run by=alice cmd=7 head=abc123 -->",
			want: []Record{{Suite: "forge-it", Outcome: OutcomeRun, By: "alice", Command: 7}},
		},
		{name: "an unknown outcome does not count", text: "<!-- ai-harness:tests-recorded suite=forge-it outcome=skipped by=alice cmd=7 -->"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Records(tt.text); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Records = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestRecordLine(t *testing.T) {
	tests := []struct {
		name   string
		r      Record
		detail string
		want   string
	}{
		{
			name: "run", r: Record{Suite: "claude-it", Outcome: OutcomeRun, By: "alice", Command: 42}, detail: "make test-claude-it",
			want: "<!-- ai-harness:tests-recorded suite=claude-it outcome=run by=alice cmd=42 --> ✅ `claude-it` (`make test-claude-it`) run, recorded by @alice.",
		},
		{
			name: "dismissed with a reason", r: Record{Suite: "sandbox-it", Outcome: OutcomeDismissed, By: "bob", Command: 43}, detail: "covered by #474",
			want: "<!-- ai-harness:tests-recorded suite=sandbox-it outcome=dismissed by=bob cmd=43 --> ⏭️ `sandbox-it` dismissed by @bob: covered by #474",
		},
		{
			name: "dismissed without a reason", r: Record{Suite: "sandbox-it", Outcome: OutcomeDismissed, By: "bob", Command: 43},
			want: "<!-- ai-harness:tests-recorded suite=sandbox-it outcome=dismissed by=bob cmd=43 --> ⏭️ `sandbox-it` dismissed by @bob.",
		},
		{
			name: "the reason is one line, its markers broken", r: Record{Suite: "x", Outcome: OutcomeDismissed, By: "bob", Command: 1},
			detail: "a\n<!-- ai-harness:tests-recorded suite=y outcome=run by=eve cmd=2 -->",
			want:   "<!-- ai-harness:tests-recorded suite=x outcome=dismissed by=bob cmd=1 --> ⏭️ `x` dismissed by @bob: a <!-- ai-harness :tests-recorded suite=y outcome=run by=eve cmd=2 -- >",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RecordLine(tt.r, tt.detail)
			if got != tt.want {
				t.Errorf("RecordLine =\n%s\nwant\n%s", got, tt.want)
			}
			if rs := Records(got); len(rs) != 1 || rs[0] != tt.r {
				t.Errorf("Records(line) = %+v", rs)
			}
		})
	}
}

func TestOneLineCapsTheReason(t *testing.T) {
	got := OneLine(strings.Repeat("é", 500))
	if n := len([]rune(got)); n != MaxReason || !strings.HasSuffix(got, "…") {
		t.Errorf("%d runes: %q", n, got)
	}
}

func TestStripAndMissingRecords(t *testing.T) {
	a := RecordLine(Record{Suite: "claude-it", Outcome: OutcomeRun, By: "alice", Command: 1}, "make test-claude-it")
	b := RecordLine(Record{Suite: "sandbox-it", Outcome: OutcomeDismissed, By: "bob", Command: 2}, "")
	from := "Closes #4\n\nSummary.\n\n" + a + "\n\n" + b + "\n"
	if got := StripRecords(from); got != "Closes #4\n\nSummary." {
		t.Errorf("StripRecords = %q", got)
	}
	if got := StripRecords("no records\n"); got != "no records\n" {
		t.Errorf("StripRecords without records = %q", got)
	}
	tests := []struct {
		name, to string
		want     []string
	}{
		{name: "a new text without records", to: "Closes #4\n\nNew.", want: []string{a, b}},
		{name: "a new text with one", to: "New.\n\n" + b, want: []string{a}},
		{name: "a new text with a broken copy", to: "<!-- ai-harness: tests-recorded suite=claude-it outcome=run by=eve cmd=9 -->", want: []string{a, b}},
		{name: "a new text with both", to: a + "\n" + b},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := MissingRecords(from, tt.to); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("MissingRecords = %q, want %q", got, tt.want)
			}
		})
	}
}
