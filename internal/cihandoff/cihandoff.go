// Package cihandoff reads the CI handoffs the engine writes into pull requests and comments: the
// patch of an agent's change to a CI file, which agents may not push and a person applies. The
// dispatch package writes them and applies them (`/ai apply-ci`); the next-actions block reads them
// to list what is left to apply. Both read the same text with the same rules, so they live here.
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
	// AppliedMarker is hidden in a handoff once it is applied, so a rerun finds the commit.
	AppliedMarker = "<!-- ai-harness:ci-applied digest=%s commit=%s -->"
	// AppliedRe finds the applied markers of a text: the digest and the commit.
	AppliedRe = regexp.MustCompile(`<!-- ai-harness:ci-applied digest=([0-9a-f]{12}) commit=([0-9a-f]+) -->`)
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

// Applied lists the digests a text marks as applied.
func Applied(text string) map[string]bool {
	out := map[string]bool{}
	for _, m := range AppliedRe.FindAllStringSubmatch(text, -1) {
		out[m[1]] = true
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
