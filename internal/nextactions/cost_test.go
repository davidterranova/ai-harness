package nextactions

import (
	"errors"
	"strings"
	"testing"
)

const (
	testSection = CostBegin + "\n<details><summary>Cost so far: $1.00</summary>\n\nnew\n\n</details>\n" + CostEnd
	oldSection  = CostBegin + "\n<details><summary>Cost so far: $0.50</summary>\n\nold\n\n</details>\n" + CostEnd
	testBlock   = Begin + "\n---\n<details><summary>Next possible actions</summary>\n\nx\n\n</details>\n" + End
)

func TestApplyCost(t *testing.T) {
	tests := []struct {
		name, body, want string
		err              error
	}{
		{"no block: at the end (AC-14)", "Text.", "Text.\n\n" + testSection + "\n", nil},
		{"no block, empty description", "", testSection + "\n", nil},
		{"directly above the block, the rest unchanged (AC-13, AC-44)",
			"Text.\n\n" + testBlock + "\n",
			"Text.\n\n" + testSection + "\n\n" + testBlock + "\n", nil},
		{"a section in place is replaced where it is (AC-29)",
			"Text.\n\n" + oldSection + "\n\n" + testBlock + "\n",
			"Text.\n\n" + testSection + "\n\n" + testBlock + "\n", nil},
		{"a last section with no block is replaced where it is",
			"Text.\n\n" + oldSection + "\n",
			"Text.\n\n" + testSection + "\n", nil},
		{"a person's text between the section and the block is kept, above it (AC-31, AC-48)",
			"Text.\n\n" + oldSection + "\n\nA note.\n\n" + testBlock + "\n",
			"Text.\n\nA note.\n\n" + testSection + "\n\n" + testBlock + "\n", nil},
		{"a section moved to the top goes back above the block (EC-7)",
			oldSection + "\n\nText.\n\n" + testBlock + "\n",
			"Text.\n\n" + testSection + "\n\n" + testBlock + "\n", nil},
		{"a section below the block goes back above it (EC-7, FR-11)",
			"Text.\n\n" + testBlock + "\n\n" + oldSection + "\n",
			"Text.\n\n" + testSection + "\n\n" + testBlock + "\n", nil},
		{"a section below the block, with no line break after it, goes back above it",
			"Text.\n\n" + testBlock + "\n\n" + oldSection,
			"Text.\n\n" + testSection + "\n\n" + testBlock + "\n", nil},
		{"a section with text after it and no block goes to the end",
			"Text.\n\n" + oldSection + "\n\nMore.",
			"Text.\n\nMore.\n\n" + testSection + "\n", nil},
		{"two begin markers (AC-28)", "Text.\n" + CostBegin + "\n" + oldSection, "", ErrCostMarkers},
		{"a begin marker alone", "Text.\n" + CostBegin, "", ErrCostMarkers},
		{"an end marker before its begin", CostEnd + "\n" + CostBegin, "", ErrCostMarkers},
		{"broken next-actions markers", "Text.\n" + Begin, "", ErrMarkers},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ApplyCost(tt.body, testSection)
			if !errors.Is(err, tt.err) || got != tt.want {
				t.Fatalf("ApplyCost = %q, %v; want %q, %v", got, err, tt.want, tt.err)
			}
			if err != nil {
				return
			}
			if again, err := ApplyCost(got, testSection); err != nil || again != got {
				t.Errorf("a second ApplyCost changes the text: %q, %v", again, err)
			}
		})
	}
}

// TestApplyKeepsTheCostSectionAboveTheBlock: the next-actions block, written after the section, keeps it directly above.
func TestApplyKeepsTheCostSectionAboveTheBlock(t *testing.T) {
	body, err := ApplyCost("Text.", testSection)
	if err != nil {
		t.Fatal(err)
	}
	if body, err = Apply(body, testBlock); err != nil {
		t.Fatal(err)
	}
	if want := "Text.\n\n" + testSection + "\n\n" + testBlock + "\n"; body != want {
		t.Errorf("got %q, want %q", body, want)
	}
}

func TestStripRemovesBothBlocks(t *testing.T) {
	tests := []struct{ name, text, want string }{
		{"both", "Text.\n\n" + testSection + "\n\n" + testBlock + "\n", "Text."},
		{"the section only", "Text.\n\n" + testSection + "\n\nMore.", "Text.\n\nMore."},
		{"neither", "Text.\n", "Text.\n"},
		{"broken section markers are kept", "Text.\n" + CostBegin + "\n\n" + testBlock, "Text.\n" + CostBegin},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Strip(tt.text); got != tt.want {
				t.Errorf("Strip = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCarryKeepsTheCostSection(t *testing.T) {
	tests := []struct{ name, from, to, want string }{
		{"both, onto a rewritten body (AC-15)",
			"Old.\n\n" + testSection + "\n\n" + testBlock + "\n", "New.\n",
			"New.\n\n" + testSection + "\n\n" + testBlock + "\n"},
		{"the section alone", "Old.\n\n" + testSection + "\n", "New.\n", "New.\n\n" + testSection + "\n"},
		{"neither", "Old.", "New.", "New."},
		{"onto a body that has a section already: exactly one (AC-51)",
			"Old.\n\n" + testSection + "\n\n" + testBlock + "\n", "New.\n\n" + oldSection + "\n",
			"New.\n\n" + testSection + "\n\n" + testBlock + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Carry(tt.from, tt.to)
			if got != tt.want {
				t.Errorf("Carry = %q, want %q", got, tt.want)
			}
			if strings.Count(got, CostBegin) > 1 {
				t.Errorf("more than one section: %q", got)
			}
		})
	}
}
