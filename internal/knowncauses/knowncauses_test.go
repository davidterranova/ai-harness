package knowncauses

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// #755 AC-16, FR-11: each error names its entry, and a list with several reports them all.
func TestLoadRefusesABadList(t *testing.T) {
	tests := []struct {
		name string
		list string
		want []string
	}{
		{"an unknown key of an entry", "causes:\n  - {name: A, texts: [a]}\n  - {name: B, texts: [b], fixed: 4}\n", []string{`entry 2 ("B"): unknown key "fixed"`}},
		{"an unknown top-level key", "causes: []\nversion: 1\n", []string{`unknown key "version"`}},
		{"a repeated key", "causes:\n  - {name: A, texts: [a], fix: 1, fix: 2}\n", []string{`entry 1 ("A"): the key "fix" is repeated`}},
		{"no name", "causes:\n  - {texts: [a]}\n", []string{"entry 1: no name"}},
		{"an empty name", "causes:\n  - {name: '  ', texts: [a]}\n", []string{"entry 1: no name"}},
		{"a null name", "causes:\n  - {name: , texts: [a]}\n", []string{"entry 1: no name"}},
		{"a name that is a list", "causes:\n  - {name: [A], texts: [a]}\n", []string{"entry 1: name: want a text"}},
		{"a repeated name, in another case and spacing", "causes:\n  - {name: No shell, texts: [a]}\n  - {name: 'no  SHELL', texts: [b]}\n",
			[]string{`entry 2 ("no  SHELL"): the name is already used by entry 1`}},
		{"no texts", "causes:\n  - {name: A}\n", []string{`entry 1 ("A"): no identifying text`}},
		{"an empty list of texts", "causes:\n  - {name: A, texts: []}\n", []string{`entry 1 ("A"): no identifying text`}},
		{"texts that are one text", "causes:\n  - {name: A, texts: a}\n", []string{`entry 1 ("A"): texts: want a list`}},
		{"an empty text", "causes:\n  - {name: A, texts: [a, '']}\n", []string{`entry 1 ("A"): texts: text 2 is empty`}},
		{"a text of spaces only", "causes:\n  - {name: A, texts: [\" \\t \"]}\n", []string{`entry 1 ("A"): texts: text 1 is empty`}},
		{"a text that is a list", "causes:\n  - {name: A, texts: [[a]]}\n", []string{`entry 1 ("A"): texts: text 1: want a text`}},
		{"a fix of 0", "causes:\n  - {name: A, texts: [a], fix: 0}\n", []string{`entry 1 ("A"): fix:`, `got "0"`}},
		{"a negative fix", "causes:\n  - {name: A, texts: [a], fix: -3}\n", []string{`entry 1 ("A"): fix:`}},
		{"a fix that is a text", "causes:\n  - {name: A, texts: [a], fix: '#470'}\n", []string{`entry 1 ("A"): fix:`, `"#470"`}},
		{"a fix that is a fraction", "causes:\n  - {name: A, texts: [a], fix: 4.5}\n", []string{`entry 1 ("A"): fix:`}},
		{"a fix left empty", "causes:\n  - {name: A, texts: [a], fix: }\n", []string{`entry 1 ("A"): fix:`}},
		{"an entry that is a text", "causes:\n  - A\n", []string{"entry 1: want a mapping"}},
		{"several errors", "note: x\ncauses:\n  - {texts: [a]}\n  - {name: B, texts: [], fix: 0}\n",
			[]string{`unknown key "note"`, "entry 1: no name", `entry 2 ("B"): no identifying text`, `entry 2 ("B"): fix:`}},
		{"no causes", "{}\n", []string{"the key causes is missing"}},
		{"causes that are no list", "causes: {name: A}\n", []string{"causes: want a list"}},
		{"a list at the top", "- name: A\n", []string{"want a mapping with the keys: causes"}},
		{"an empty file", "# nothing\n", []string{"the file is empty"}},
		{"two documents", "causes: []\n---\ncauses: []\n", []string{"one YAML document"}},
		{"broken YAML", "causes: [\n", []string{"parse:"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(fstest.MapFS{File: {Data: []byte(tt.list)}})
			if err == nil {
				t.Fatal("Load accepts the list")
			}
			for _, want := range append(tt.want, File) {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q misses %q", err, want)
				}
			}
		})
	}
	if _, err := Load(fstest.MapFS{}); err == nil || !strings.Contains(err.Error(), File) {
		t.Errorf("a missing list: %v, want an error that names %s", err, File)
	}
}

// #755 AC-1, AC-3, FR-2: a text goes to the first entry with a text it contains, whatever the case and
// the spacing.
func TestMatch(t *testing.T) {
	list, err := Load(fstest.MapFS{File: {Data: []byte(`causes:
  - {name: Narrow, texts: ["go version  is Refused"], fix: 12}
  - {name: Broad, texts: [nothing, is refused]}
`)}})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		text, want string
		fix        int64
	}{
		{"go version is refused", "Narrow", 12},
		{"the harness says: GO\tversion \n is refused, again", "Narrow", 12},
		{"go env IS   refused", "Broad", 0},
		{"go version was refused", "", 0},
		{"", "", 0},
	}
	for _, tt := range tests {
		c, ok := list.Match(tt.text)
		if c.Name != tt.want || c.Fix != tt.fix || ok != (tt.want != "") {
			t.Errorf("Match(%q) = %+v, %t; want %q with fix %d", tt.text, c, ok, tt.want, tt.fix)
		}
	}
}

// #755 AC-17, TD-10: the shipped list holds the four causes of the ticket with their fixes. The samples
// are the descriptions of the ticket's request and of the improvement plan, since no line of #653 was at
// hand; the others share a symptom with a cause and must match nothing.
func TestTheShippedList(t *testing.T) {
	list, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	samples := map[string]int64{ // text -> fix of its cause, 0 for none
		"Unix sockets refused in the check sandbox":                                  470,
		"Unix sockets were refused in the check sandbox (2 runs, PR #470)":           470,
		"the `harness-scout` subagent starting with no tools":                        468,
		"The `harness-scout` subagent started with no tools in 12 runs":              468,
		"the harness-scout subagent with no tools":                                   468,
		"every Bash call failing with exit 127 on the sandbox shell prefix":          467,
		"The sandbox shell prefix made every Bash call fail with exit 127 in 8 runs": 467,
		"no Claude login or network in an agent run":                                 654,
		"the real-CLI tests need a Claude login":                                     654,
		"`make lint` ended with exit 127: golangci-lint is not installed":            0,
		"the sandbox refuses to write outside the checkout":                          0,
		"no network: the module proxy does not answer":                               0,
		"the `harness-scout` subagent ran out of turns":                              0,
		"`harness-patcher` has no tools":                                             0,
		"the harness refused `git log`":                                              0,
		"`make validate` has no `origin/main` to compare with":                       0,
		"the task was cut at 32 KB":                                                  0,
		"a test needs a Unix socket and the preflight says nothing of it":            0,
		"the shell prefix is not documented":                                         0,
	}
	for text, want := range samples {
		if c, ok := list.Match(text); c.Fix != want || ok != (want != 0) {
			t.Errorf("Match(%q) = %q with fix %d, want fix %d", text, c.Name, c.Fix, want)
		}
	}
	fixes := map[int64]bool{}
	for _, c := range list.Causes {
		fixes[c.Fix] = true
	}
	for _, want := range []int64{470, 468, 467, 654} {
		if !fixes[want] {
			t.Errorf("no cause names the fix #%d", want)
		}
	}
}
