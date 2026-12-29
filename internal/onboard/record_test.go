package onboard

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

func TestRenderRecordsTheGeneratedFiles(t *testing.T) {
	for name, p := range map[string]forge.Platform{"gitea": forge.NewMemory(workflow.ExclusiveScopes), "github": githubLike{}} {
		t.Run(name, func(t *testing.T) {
			files := renderVersion(t, p, project.Runners{}, "v0.21.0")
			raw := files[RecordFile]
			digests, err := ParseRecord(raw)
			if err != nil {
				t.Fatal(err)
			}
			want := map[string]string{}
			for path, content := range files {
				if path != RecordFile && path != ".ai-harness/project.yaml" {
					want[path] = Digest(content)
				}
			}
			if !maps.Equal(digests, want) {
				t.Errorf("record:\n%s\nwant the digests %v", raw, want)
			}
			var paths []string
			for _, l := range strings.Split(strings.TrimSuffix(raw, "\n"), "\n") {
				paths = append(paths, l[len(testSums)+2:])
			}
			if !slices.IsSorted(paths) {
				t.Errorf("the lines are not sorted by path:\n%s", raw)
			}
		})
	}
}

// A release that does not know the record is rendered without it, and with the same other files (NFR-5).
func TestRenderWritesNoRecordForAnOlderRelease(t *testing.T) {
	p := forge.NewMemory(workflow.ExclusiveScopes)
	old := renderVersion(t, p, project.Runners{}, LastWithoutRecord)
	for _, tag := range []string{LastWithoutRecord, "v0.20.0"} { // v0.20.0 was published without the record
		if _, ok := renderVersion(t, p, project.Runners{}, tag)[RecordFile]; ok {
			t.Errorf("%s does not know %s", tag, RecordFile)
		}
	}
	next := renderVersion(t, p, project.Runners{}, "v0.21.0")
	delete(next, RecordFile)
	if got, want := sortedKeys(next), sortedKeys(old); !slices.Equal(got, want) {
		t.Errorf("the record must be the one added file: %v, want %v", got, want)
	}
}

func TestDigestIsTheOneOfSha256sum(t *testing.T) {
	// printf 'abc' | sha256sum
	if got := Digest("abc"); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("Digest = %s", got)
	}
}

func TestParseRecordRefusesWhatItCannotRead(t *testing.T) {
	line := testSums + "  a.yaml\n"
	for name, raw := range map[string]string{
		"empty":             "",
		"a short digest":    "abc  a.yaml\n",
		"one space":         testSums + " a.yaml\n",
		"no path":           testSums + "  \n",
		"a blank line":      line + "\n" + testSums + "  b.yaml\n",
		"a path twice":      line + line,
		"a conflict marker": "<<<<<<< HEAD\n" + line,
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := ParseRecord(raw); err == nil || !strings.Contains(err.Error(), RecordFile) {
				t.Errorf("ParseRecord = %v, %v, want an error naming the file", got, err)
			}
		})
	}
}
