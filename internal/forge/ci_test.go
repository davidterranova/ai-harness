package forge

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"
	"unicode/utf8"
)

func TestReadTail(t *testing.T) {
	tests := []struct {
		name  string
		in    string
		limit int
		want  string
	}{
		{name: "empty", in: "", limit: 8, want: ""},
		{name: "under the limit", in: "abc\n", limit: 8, want: "abc\n"},
		{name: "at the limit", in: "abcdefgh", limit: 8, want: "abcdefgh"},
		{name: "over the limit keeps the end", in: "0123456789abcdef", limit: 4, want: "cdef"},
		{name: "far over the limit, read in chunks", in: strings.Repeat("x", 100<<10) + "the end", limit: 7, want: "the end"},
		{name: "a cut inside a character moves past it", in: "aé€b", limit: 3, want: "b"},
		{name: "a cut on a character start keeps it", in: "a€b", limit: 4, want: "€b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ReadTail(iotest.HalfReader(strings.NewReader(tt.in)), tt.limit)
			if err != nil || got != tt.want {
				t.Errorf("ReadTail = %q, %v; want %q", got, err, tt.want)
			}
			if !utf8.ValidString(got) {
				t.Errorf("ReadTail = %q: not valid UTF-8", got)
			}
		})
	}
}

func TestReadTailReturnsTheReadError(t *testing.T) {
	boom := errors.New("boom")
	if _, err := ReadTail(iotest.ErrReader(boom), 8); !errors.Is(err, boom) {
		t.Errorf("err = %v, want %v", err, boom)
	}
}

func TestWorkflowName(t *testing.T) {
	tests := map[string]string{
		".github/workflows/agents.yaml":     "agents.yaml",
		"agents.yaml@refs/heads/main":       "agents.yaml",
		".gitea/workflows/ci.yml@refs/pull": "ci.yml",
		"ci.yaml":                           "ci.yaml",
		"":                                  "",
	}
	for in, want := range tests {
		if got := WorkflowName(in); got != want {
			t.Errorf("WorkflowName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSortRunsNewestFirst(t *testing.T) {
	runs := []Run{{ID: 3}, {ID: 9}, {ID: 5}}
	SortRunsNewestFirst(runs)
	if runs[0].ID != 9 || runs[1].ID != 5 || runs[2].ID != 3 {
		t.Errorf("runs = %+v, want 9, 5, 3", runs)
	}
}
