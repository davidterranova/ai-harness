package nextactions

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/cihandoff"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

func TestBuildGate(t *testing.T) {
	shown := Patch{Digest: "0123456789ab", Files: []string{ciPath}, Where: "the description"}
	big := Patch{Files: []string{".github/workflows/big.yaml"}, Where: "[a comment](https://git/pulls/9#issuecomment-3)"}
	partly := Patch{Digest: "ba9876543210", Files: []string{"a.yaml"}, Where: "the description", Replaced: []Replaced{{File: "b.yaml", Digest: "0123456789ab"}}}
	cases := []struct {
		name    string
		patches []Patch
		want    []string // in this order
		absent  []string
	}{
		{name: "none pending gives no block", patches: nil},
		{name: "a shown handoff gives its files, digest and both commands", patches: []Patch{shown},
			want: []string{GateBegin + "\n⚠️ **Before merging**: this pull request waits for CI changes the harness may not push; it stays a draft until each one is applied or dismissed.",
				"- `" + ciPath + "` (digest `0123456789ab`): comment `/ai apply-ci 0123456789ab` to apply it, or `/ai dismiss-ci 0123456789ab` to drop it. The patch is in the description.", GateEnd}},
		{name: "a handoff too large to show gives the by-hand step and no digest", patches: []Patch{big},
			want:   []string{"- `.github/workflows/big.yaml`, in [a comment](https://git/pulls/9#issuecomment-3): too large to show; make the change by hand, then mark this pull request ready, or comment `/ai fix`."},
			absent: []string{"/ai apply-ci", "digest"}},
		{name: "several are listed in the given order", patches: []Patch{partly, big, shown},
			want: []string{"`a.yaml` (digest `ba9876543210`)", "big.yaml", "(digest `0123456789ab`)"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := BuildGate(c.patches)
			if len(c.patches) == 0 {
				if got != "" {
					t.Fatalf("BuildGate = %q, want empty", got)
				}
				return
			}
			if !strings.HasPrefix(got, GateBegin) || !strings.HasSuffix(got, GateEnd) {
				t.Errorf("not between its markers:\n%s", got)
			}
			at := 0
			for _, w := range c.want {
				i := strings.Index(got[at:], w)
				if i < 0 {
					t.Fatalf("lacks %q after offset %d:\n%s", w, at, got)
				}
				at += i + len(w)
			}
			for _, a := range c.absent {
				if strings.Contains(got, a) {
					t.Errorf("holds %q:\n%s", a, got)
				}
			}
		})
	}
}

// #749, TD-4: GateEntries reads back what BuildGate writes. The lines are spelled out too, since stuck
// blocks hold them: a new wording of BuildGate must not make them unreadable.
func TestGateEntriesReadsTheBlockBack(t *testing.T) {
	comment := "[a comment](https://git/pulls/9#issuecomment-3)"
	block := func(lines string) string { return GateBegin + "\n" + gateLead + "\n\n" + lines + GateEnd }
	digest := func(d string, files ...string) Patch { return Patch{Digest: d, Files: files, Where: "the description"} }
	for _, c := range []struct {
		name, text string
		want       []GateEntry
	}{
		{"no block", "Closes #4", nil},
		{"one digest", BuildGate([]Patch{digest("0123456789ab", "a.yaml")}), []GateEntry{{"0123456789ab", []string{"a.yaml"}}}},
		{"several, one too large, in a comment", "x\n\n" + BuildGate([]Patch{digest("0123456789ab", "a.yaml", "b.yaml"), {Files: []string{"c.yaml", "d.yaml"}, Where: comment}, {Digest: "ba9876543210", Files: []string{"e"}, Where: comment}}) + "\n\ny",
			[]GateEntry{{"0123456789ab", []string{"a.yaml", "b.yaml"}}, {"", []string{"c.yaml", "d.yaml"}}, {"ba9876543210", []string{"e"}}}},
		{"no files", BuildGate([]Patch{digest("0123456789ab"), {Where: comment}}), []GateEntry{{"0123456789ab", nil}, {"", nil}}},
		{"file names with a space, a comma and the words of a line", BuildGate([]Patch{digest("0123456789ab", "a b.yaml", "c, d.yaml"), {Files: []string{"e, in f.yaml"}, Where: comment}}),
			[]GateEntry{{"0123456789ab", []string{"a b.yaml", "c, d.yaml"}}, {"", []string{"e, in f.yaml"}}}},
		{"the lines since #580", block("- `a.yaml` (digest `3e9ac28398e4`): comment `/ai apply-ci 3e9ac28398e4` to apply it, or `/ai dismiss-ci 3e9ac28398e4` to drop it. The patch is in the description.\n- `b.yaml`, in the description: too large to show; make the change by hand, then mark this pull request ready, or comment `/ai fix`.\n"),
			[]GateEntry{{"3e9ac28398e4", []string{"a.yaml"}}, {"", []string{"b.yaml"}}}},
		{"a broken block", strings.Replace(BuildGate([]Patch{digest("0123456789ab", "a")}), GateEnd, "", 1), nil},
		{"a repeated block", strings.Repeat(BuildGate([]Patch{digest("0123456789ab", "a")})+"\n", 2), nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := GateEntries(c.text); !reflect.DeepEqual(got, c.want) {
				t.Errorf("GateEntries = %#v, want %#v", got, c.want)
			}
		})
	}
}

// #749, TD-2: broken markers in an agent's text no longer count, so the block can be written.
func TestBreakGateMarkers(t *testing.T) {
	block := BuildGate([]Patch{{Digest: "0123456789ab", Files: []string{ciPath}, Where: "the description"}})
	for name, text := range map[string]string{"a start marker": "a\n" + GateBegin + "\nb", "an end marker": "a\n" + GateEnd + "\nb", "a whole block": block + "\n\nb", "none": "b"} {
		t.Run(name, func(t *testing.T) {
			got := BreakGateMarkers(text)
			if GateBroken(got) || !strings.HasSuffix(got, "b") {
				t.Fatalf("text:\n%s", got)
			}
			if out, err := ApplyGate(got, block); err != nil || !strings.HasPrefix(out, block) || len(GateEntries(out)) != 1 {
				t.Errorf("ApplyGate = %v:\n%s", err, out)
			}
		})
	}
	if !GateBroken("a\n"+GateBegin) || GateBroken(block) {
		t.Error("GateBroken does not tell a broken block from a whole one")
	}
}

func TestApplyGate(t *testing.T) {
	block := BuildGate([]Patch{{Digest: "0123456789ab", Files: []string{ciPath}, Where: "the description"}})
	other := BuildGate([]Patch{{Files: []string{"x.yaml"}, Where: "the description"}})
	cases := []struct {
		name, body, block, want string
		err                     error
	}{
		{name: "adds the block first", body: "Closes #4\n\nSummary.\n", block: block, want: block + "\n\nCloses #4\n\nSummary.\n"},
		{name: "adds it to an empty description", body: "", block: block, want: block + "\n"},
		{name: "replaces the block in place", body: other + "\n\nCloses #4\n", block: block, want: block + "\n\nCloses #4\n"},
		{name: "keeps an up to date block as it is", body: block + "\n\nCloses #4\n", block: block, want: block + "\n\nCloses #4\n"},
		{name: "moves a block that is not first to the start", body: "Closes #4\n\n" + other + "\n\nMore.\n", block: block, want: block + "\n\nCloses #4\n\nMore.\n"},
		{name: "removes the block", body: block + "\n\nCloses #4\n", block: "", want: "Closes #4\n"},
		{name: "a description without a block is left as it is when none is due", body: "Closes #4\n", block: "", want: "Closes #4\n"},
		{name: "unbalanced markers are refused", body: GateBegin + "\nCloses #4\n", block: block, err: ErrGateMarkers},
		{name: "repeated blocks are refused", body: block + "\n" + block, block: "", err: ErrGateMarkers},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ApplyGate(c.body, c.block)
			if !errors.Is(err, c.err) {
				t.Fatalf("err = %v, want %v", err, c.err)
			}
			if got != c.want {
				t.Errorf("ApplyGate =\n%q\nwant\n%q", got, c.want)
			}
		})
	}
}

func TestStripAndCarryTheGate(t *testing.T) {
	gate := BuildGate([]Patch{{Digest: "0123456789ab", Files: []string{ciPath}, Where: "the description"}})
	next := Begin + "\nblock\n" + End
	body := gate + "\n\nCloses #4\n\nSummary.\n\n" + next + "\n"
	if got := Strip(body); got != "Closes #4\n\nSummary." {
		t.Errorf("Strip = %q", got)
	}
	got := Carry(body, "Closes #4\n\nNew summary.")
	if !strings.HasPrefix(got, gate+"\n\nCloses #4\n\nNew summary.") || !strings.HasSuffix(got, next+"\n") {
		t.Errorf("Carry =\n%s", got)
	}
	if got := Carry("Closes #4\n", "Closes #4\n\nNew."); got != "Closes #4\n\nNew." {
		t.Errorf("Carry without a block = %q", got)
	}
	if got, err := Apply(body, next); err != nil || got != body {
		// Apply touches only the next-actions block (TD-3).
		t.Errorf("Apply moved the gate:\n%s", got)
	}
}

// The block never changes what the readers of a description find in it (TD-3).
func TestTheGateLeavesTheReadersOfADescriptionAlone(t *testing.T) {
	p1 := patchFor(ciPath, "a")
	body := "Closes #4\n\nSummary.\n\n" + handoff(p1) + "\n" + tooLargeHandoff
	texts := func(b string) []cihandoff.Text { return []cihandoff.Text{{Body: b, Where: "the description"}} }
	gate := BuildGate(CurrentPatches(texts(body)))
	if gate == "" {
		t.Fatal("no block for two pending handoffs")
	}
	if strings.Contains(gate, "```") || cihandoff.HasMarker(gate) || closesAny(gate) {
		t.Fatalf("the block breaks its invariant:\n%s", gate)
	}
	with, err := ApplyGate(body, gate)
	if err != nil {
		t.Fatal(err)
	}
	// what each handoff is, apart from where it sits in the text
	content := func(hs []cihandoff.Handoff) []cihandoff.Handoff {
		for i := range hs {
			hs[i].Text, hs[i].Start, hs[i].MarkEnd = cihandoff.Text{}, 0, 0
		}
		return hs
	}
	if !reflect.DeepEqual(content(cihandoff.Read(texts(with))), content(cihandoff.Read(texts(body)))) {
		t.Error("cihandoff.Read reads the description differently with the block")
	}
	if cihandoff.HasMarker(with) != cihandoff.HasMarker(body) {
		t.Error("HasMarker differs with the block")
	}
	n1, ok1 := LinkedIssue(forge.PullRequest{Head: "x", Body: with})
	n2, ok2 := LinkedIssue(forge.PullRequest{Head: "x", Body: body})
	if n1 != n2 || ok1 != ok2 || n1 != 4 {
		t.Errorf("LinkedIssue = %d %v with the block, %d %v without", n1, ok1, n2, ok2)
	}
}

func closesAny(text string) bool {
	_, ok := LinkedIssue(forge.PullRequest{Head: "x", Body: text})
	return ok
}

// The next-actions sync keeps the block where it is, as it is (TD-1).
func TestPullsSyncKeepsTheGate(t *testing.T) {
	p1 := patchFor(ciPath, "a")
	f, log := newPulls(t)
	gate := BuildGate([]Patch{{Digest: cihandoff.Digest(p1), Files: []string{ciPath}, Where: "the description"}})
	f.open(t, forge.PullRequest{Head: "ai/4-x", Body: gate + "\n\nCloses #4\n\n" + handoff(p1)})
	syncTicket(f, log, true)
	if got := f.Pulls[0].Body; !strings.HasPrefix(got, gate+"\n\nCloses #4") || !strings.Contains(got, Begin) {
		t.Errorf("description after the sync:\n%s", got)
	}
	if bytes.Contains(log.Bytes(), []byte("level=ERROR")) {
		t.Errorf("log: %s", log)
	}
}
