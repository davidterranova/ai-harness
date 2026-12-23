// Package cihandoff reads the CI handoffs the engine writes into pull requests and comments: the
// patch of an agent's change to a CI file, which agents may not push and a person applies. The
// dispatch package writes them and applies them (`/ai apply-ci`); the next-actions block reads them
// to list what is left to apply; the digest and the closing check list what merged pull requests
// never applied. All read the same text with the same rules, and the one rule for "applied"
// (rule.go), so they live here.
package cihandoff

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
)

const (
	// DetailsOpen opens the block that holds a patch.
	DetailsOpen = "<details><summary>Patch</summary>\n\n"
	// DigestLen is the length of a patch's digest, in hexadecimal characters.
	DigestLen = 12
	// TooLarge is in a handoff that shows no patch.
	TooLarge = "too large to show here"
)

var (
	// MarkerRe finds the handoff markers, which hold the handed-over paths as JSON.
	MarkerRe = regexp.MustCompile(`<!-- ai-harness:ci-handoff (\[.*?\]) -->`)
	diffPath = regexp.MustCompile(`(?m)^diff --git a/(.+) b/(.+)$`)
)

// Digest names a shown patch in `/ai apply-ci <digest>`: the first 12 hexadecimal characters of its
// SHA-256. The command applies only a patch whose digest it was given, so what a person read is what
// is applied.
func Digest(patch string) string {
	sum := sha256.Sum256([]byte(patch))
	return hex.EncodeToString(sum[:])[:DigestLen]
}

// Block is a patch shown in a text, with where its block starts.
type Block struct {
	Start int
	Patch string
}

// Blocks finds the patches a handoff shows in a text, in order.
func Blocks(text string) []Block {
	var out []Block
	for from := 0; ; {
		i := strings.Index(text[from:], DetailsOpen)
		if i < 0 {
			return out
		}
		start := from + i
		rest := text[start+len(DetailsOpen):]
		from = start + len(DetailsOpen)
		n := len(rest) - len(strings.TrimLeft(rest, "`"))
		if n < 3 || !strings.HasPrefix(rest[n:], "diff\n") {
			continue
		}
		body := rest[n+len("diff\n"):]
		end := strings.Index(body, rest[:n]+"\n\n</details>")
		if end < 0 {
			continue
		}
		out = append(out, Block{Start: start, Patch: body[:end]})
		from += n + len("diff\n") + end
	}
}

// Paths lists the files a patch changes, in order, each once.
func Paths(patch string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range diffPath.FindAllStringSubmatch(patch, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			out = append(out, m[1])
		}
	}
	return out
}

// MarkedPaths lists the paths the handoff markers of a text name, in order, each once.
func MarkedPaths(text string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range MarkerRe.FindAllStringSubmatch(text, -1) {
		var es []struct {
			Path string `json:"path"`
		}
		if json.Unmarshal([]byte(m[1]), &es) != nil {
			continue
		}
		for _, e := range es {
			if !seen[e.Path] {
				seen[e.Path] = true
				out = append(out, e.Path)
			}
		}
	}
	return out
}

// HasMarker tells whether a text holds a handoff.
func HasMarker(text string) bool { return strings.Contains(text, "ai-harness:ci-handoff") }

// HoldsTooLarge tells whether a text holds a handoff that shows no patch.
func HoldsTooLarge(text string) bool { return HasMarker(text) && strings.Contains(text, TooLarge) }

// ZeroBlob is "no file" in a handoff marker and a patch's index line: a new file before, a deleted
// one after.
const ZeroBlob = "0000000000000000000000000000000000000000"

// Entry is one handed-over path of a handoff marker, with the blobs before and after the agent's
// change.
type Entry struct {
	Path string `json:"path"`
	From string `json:"from"`
	To   string `json:"to"`
}

// Entries reads the handoff markers of a text, in order.
func Entries(text string) []Entry {
	var out []Entry
	for _, m := range MarkerRe.FindAllStringSubmatch(text, -1) {
		out = append(out, markerEntries(m[1])...)
	}
	return out
}

func markerEntries(raw string) []Entry {
	var es []Entry
	if json.Unmarshal([]byte(raw), &es) != nil {
		return nil
	}
	return es
}

// Text is a text the harness account wrote that may hold handoffs: the description of a pull request
// (CommentID 0) or a comment.
type Text struct {
	Body      string
	CommentID int64
	// Where says where the text is, in Markdown: "the description", or a link to the comment.
	Where string
}

// Handoff is one handoff of a text: its marker and, when it is shown, its patch.
type Handoff struct {
	Text Text
	// Start is where the patch's block starts in Text.Body; -1 for a handoff too large to show.
	Start int
	// MarkEnd is where its marker ends in Text.Body.
	MarkEnd int
	// Patch and Digest are empty for a handoff too large to show.
	Patch, Digest string
	// Entries are the blobs its marker names.
	Entries []Entry
	// Files are the files it hands over; Latest those of them that no later handoff names.
	Files, Latest []string
	// Replaced are the files of Files that are not in Latest, in the order of Files, each with the
	// handoff that holds its current change.
	Replaced []Replacement
	// AppliedIn is the commit an applied marker for Digest names; DismissedBy the login a dismissed
	// marker names. Only markers that start a line of Text.Body count.
	AppliedIn, DismissedBy string
}

// Read finds the handoffs of the texts, in order. The texts are the harness's, in thread order: the
// description first, then the comments. Each marker starts a handoff, which shows the first patch
// block between it and the next marker, or none when it is too large to show.
func Read(texts []Text) []Handoff {
	var out []Handoff
	for _, t := range texts {
		marks := MarkerRe.FindAllStringSubmatchIndex(t.Body, -1)
		blocks := Blocks(t.Body)
		for i, m := range marks {
			end := len(t.Body)
			if i+1 < len(marks) {
				end = marks[i+1][0]
			}
			h := Handoff{Text: t, Start: -1, MarkEnd: m[1], Entries: markerEntries(t.Body[m[2]:m[3]])}
			for _, b := range blocks {
				if b.Start >= m[1] && b.Start < end {
					h.Start, h.Patch = b.Start, b.Patch
					break
				}
			}
			if h.Start >= 0 {
				h.Digest = Digest(h.Patch)
				h.Files = Paths(h.Patch)
				h.AppliedIn = AppliedIn(t.Body, h.Digest)
				h.DismissedBy = DismissedBy(t.Body, h.Digest)
			} else {
				for _, e := range h.Entries {
					h.Files = append(h.Files, e.Path)
				}
			}
			out = append(out, h)
		}
	}
	for i := range out {
		for _, f := range out[i].Files {
			if by := lastNaming(out, i+1, f); by >= 0 {
				out[i].Replaced = append(out[i].Replaced, Replacement{File: f, By: by})
			} else {
				out[i].Latest = append(out[i].Latest, f)
			}
		}
	}
	return out
}

// Replacement is a file of a handoff that a later handoff names: By is the index, in the slice Read
// returns, of the last handoff that names it, which holds the file's current change.
type Replacement struct {
	File string
	By   int
}

// lastNaming is the index of the last handoff at or after from that names path, -1 when none does.
func lastNaming(hs []Handoff, from int, path string) int {
	for i := len(hs) - 1; i >= from; i-- {
		for _, f := range hs[i].Files {
			if f == path {
				return i
			}
		}
	}
	return -1
}

// Current keeps the handoffs that are left to apply: no applied or dismissed marker, and at least one
// file no later handoff names. They come newest first.
func Current(hs []Handoff) []Handoff {
	var out []Handoff
	for i := len(hs) - 1; i >= 0; i-- {
		if h := hs[i]; h.AppliedIn == "" && h.DismissedBy == "" && len(h.Latest) > 0 {
			out = append(out, h)
		}
	}
	return out
}

// Settled tells whether a person acted on the handoff: it is applied or dismissed.
func (h Handoff) Settled() bool { return h.AppliedIn != "" || h.DismissedBy != "" }
