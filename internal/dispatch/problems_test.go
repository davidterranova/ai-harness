package dispatch

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestExtractProblems(t *testing.T) {
	long := strings.Repeat("é", 299) + "€tail"
	tests := []struct {
		name     string
		in       string
		rest     string
		problems []string
	}{
		{"no problem line", "COMMIT: x\n\nbody\n", "COMMIT: x\n\nbody\n", nil},
		{"AC-1: a problem and a report", "PROBLEM: go version is refused\nCOMMIT: feat: x\n\nbody", "COMMIT: feat: x\n\nbody", []string{"go version is refused"}},
		{"the last line, without a newline", "COMMIT: x\nPROBLEM:  y  ", "COMMIT: x\n", []string{"y"}},
		{"CRLF line endings", "a\r\nPROBLEM: y\r\nb\r\n", "a\r\nb\r\n", []string{"y"}},
		{"AC-7: what does not count", "PROBLEM:\n PROBLEM: x\nsee PROBLEM: x\n- PROBLEM: x\n**PROBLEM:** x\n```\nPROBLEM: y\n```\n",
			" PROBLEM: x\nsee PROBLEM: x\n- PROBLEM: x\n**PROBLEM:** x\n```\nPROBLEM: y\n```\n", nil},
		{"a tilde fence", "~~~md\nPROBLEM: y\n~~~\nPROBLEM: z\n", "~~~md\nPROBLEM: y\n~~~\n", []string{"z"}},
		{"a longer closing fence", "````\nPROBLEM: y\n`````\nPROBLEM: z\n", "````\nPROBLEM: y\n`````\n", []string{"z"}},
		{"a shorter fence does not close", "````\n```\nPROBLEM: y\n````\n", "````\n```\nPROBLEM: y\n````\n", nil},
		{"another character does not close", "```\n~~~\nPROBLEM: y\n```\n", "```\n~~~\nPROBLEM: y\n```\n", nil},
		{"an unclosed fence runs to the end", "x\n```go\nPROBLEM: y\n", "x\n```go\nPROBLEM: y\n", nil},
		{"a fence indented four spaces opens none", "    ```\nPROBLEM: y\n", "    ```\n", []string{"y"}},
		{"EC-6: repeats count once", "PROBLEM: a\nPROBLEM: a\nPROBLEM: b\n", "", []string{"a", "b"}},
		{"AC-5: seven problems, a long one among the first five", "PROBLEM: 1\nPROBLEM: 2\nPROBLEM: " + strings.Repeat("x", 400) + "\nPROBLEM: 4\nPROBLEM: 5\nPROBLEM: 6\nPROBLEM: 7\nrest\n",
			"rest\n", []string{"1", "2", strings.Repeat("x", 300), "4", "5"}},
		{"EC-5: the cut never splits a character", "PROBLEM: " + long, "", []string{strings.Repeat("é", 299) + "€"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rest, problems := ExtractProblems(tt.in)
			if rest != tt.rest {
				t.Errorf("rest = %q, want %q", rest, tt.rest)
			}
			if strings.Join(problems, "\x00") != strings.Join(tt.problems, "\x00") || len(problems) != len(tt.problems) {
				t.Errorf("problems = %q, want %q", problems, tt.problems)
			}
			for _, p := range problems {
				if !utf8.ValidString(p) || utf8.RuneCountInString(p) > maxProblemRunes {
					t.Errorf("problem %q is not valid UTF-8 of at most %d code points", p, maxProblemRunes)
				}
			}
		})
	}
}

func TestMergeProblems(t *testing.T) {
	tests := []struct {
		name          string
		dst, src, out []string
	}{
		{"nothing", nil, nil, nil},
		{"AC-19: across calls, in order", []string{"a"}, []string{"b"}, []string{"a", "b"}},
		{"AC-6: a repeat after a resume", []string{"a"}, []string{"a"}, []string{"a"}},
		{"EC-4: at most five", []string{"1", "2", "3", "4"}, []string{"4", "5", "6"}, []string{"1", "2", "3", "4", "5"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := mergeProblems(tt.dst, tt.src); strings.Join(got, ",") != strings.Join(tt.out, ",") {
				t.Errorf("mergeProblems = %q, want %q", got, tt.out)
			}
		})
	}
}
