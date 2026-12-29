package gitops

import (
	"context"
	"strings"
	"testing"
)

func TestFileConflicts(t *testing.T) {
	const ancestor = "one\ntwo\nthree\nfour\nfive\nsix\nseven\n"
	edit := func(from, to string) string { return strings.Replace(ancestor, from, to, 1) }
	tests := []struct {
		name                   string
		ancestor, ours, theirs string
		want                   bool
	}{
		{"nobody changed it", ancestor, ancestor, ancestor, false},
		{"one side changed it", ancestor, ancestor, edit("two", "2"), false},
		{"far apart", ancestor, edit("one", "1"), edit("seven", "7"), false},
		{"the same change", ancestor, edit("two", "2"), edit("two", "2"), false},
		{"the same line, differently", ancestor, edit("two", "2"), edit("two", "II"), true},
		{"several conflicts", ancestor, strings.NewReplacer("one", "1", "seven", "7").Replace(ancestor), strings.NewReplacer("one", "I", "seven", "VII").Replace(ancestor), true},
		{"added on both sides, differently", "", "a\n", "b\n", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := FileConflicts(context.Background(), tt.ancestor, tt.ours, tt.theirs)
			if err != nil || got != tt.want {
				t.Errorf("FileConflicts = %t, %v; want %t", got, err, tt.want)
			}
		})
	}
}

// A merge git cannot try is an error, never "no conflict" nor a conflict.
func TestFileConflictsFails(t *testing.T) {
	if got, err := FileConflicts(context.Background(), "a\n", "\x00b\n", "c\n"); err == nil || got {
		t.Errorf("a binary file: FileConflicts = %t, %v; want an error", got, err)
	}
}
