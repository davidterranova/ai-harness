package upgrade

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestReadRegistry(t *testing.T) {
	fsys := fstest.MapFS{
		"b__two.yaml":   {Data: []byte("# hand comment\nrepository: o/two\nextra: [1, 2]\nworkflows:\n  feature: 3\n")},
		"a__one.yaml":   {Data: []byte("repository: o/one\nimage: x\n")},
		"c__empty.yaml": {Data: []byte("image: x\n")},
		"d__bad.yaml":   {Data: []byte("repository: [\n")},
		"e__slash.yaml": {Data: []byte("repository: onlyname\n")},
		"notes.txt":     {Data: []byte("repository: o/ignored\n")},
	}
	entries, err := ReadRegistry(fsys)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		file, repo string
		failed     bool
	}{
		{"a__one.yaml", "o/one", false},
		{"b__two.yaml", "o/two", false},
		{"c__empty.yaml", "", true},
		{"d__bad.yaml", "", true},
		{"e__slash.yaml", "", true},
	}
	if len(entries) != len(want) {
		t.Fatalf("got %d entries: %+v", len(entries), entries)
	}
	for i, w := range want {
		e := entries[i]
		if e.File != w.file || e.Repo != w.repo || (e.Err != nil) != w.failed {
			t.Errorf("entry %d = %+v, want %+v", i, e, w)
		}
	}
}

func TestReadRegistryEmpty(t *testing.T) {
	entries, err := ReadRegistry(fstest.MapFS{})
	if err != nil || len(entries) != 0 {
		t.Fatalf("entries = %v, err = %v", entries, err)
	}
}

func TestOutcome(t *testing.T) {
	tests := []struct {
		name string
		rep  Report
		want string
	}{
		{"opened", Report{Opened: true, PullURL: "u"}, "pull request opened: u"},
		{"already open", Report{PullURL: "u"}, "pull request already open: u"},
		{"dry run", dryRunReport(), "would change (dry run)"},
		{"up to date", Report{}, "already up to date"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.rep.Outcome(); got != tt.want {
				t.Errorf("Outcome() = %q, want %q", got, tt.want)
			}
		})
	}
}

func dryRunReport() Report {
	var r Report
	r.add("files", "dry-run", "would change %s", strings.Join([]string{"a"}, ","))
	return r
}
