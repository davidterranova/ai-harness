package nextactions

import (
	"errors"
	"fmt"
	"strings"
)

// While a CI handoff of a harness pull request is pending (CurrentPatches), the engine keeps a
// "Before merging" block at the very start of its description, with the step each pending handoff
// waits for (TD-3 of #576). The dispatch package decides when it is written (the hold and release
// steps); this file builds it and puts it in place. The block never holds a code fence, a ci-handoff
// marker or a closing keyword, so every reader of a description reads it the same with or without it.

// The markers around the "Before merging" block. The engine overwrites what is between them.
const (
	GateBegin = "<!-- ai-harness:before-merging -->"
	GateEnd   = "<!-- /ai-harness:before-merging -->"
)

// ErrGateMarkers is returned when a text holds a "Before merging" start marker without its end
// marker, or more than one block: the engine cannot tell which part of the text is its own.
var ErrGateMarkers = errors.New("the before-merging markers are unbalanced or repeated")

// gateLead is the first line of the block.
const gateLead = "⚠️ **Before merging**: this pull request waits for CI changes the harness may not push; it stays a draft until each one is applied or dismissed."

// BuildGate returns the "Before merging" block for the pending handoffs of a pull request, newest
// first as CurrentPatches orders them, markers included; "" when none is pending.
func BuildGate(patches []Patch) string {
	if len(patches) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(GateBegin + "\n" + gateLead + "\n\n")
	for _, p := range patches {
		files := "the CI files it hands over"
		if len(p.Files) > 0 {
			files = quoteAll(p.Files)
		}
		if p.Digest == "" {
			fmt.Fprintf(&b, "- %s, in %s: too large to show; make the change by hand, then mark this pull request ready, or comment `/ai fix`.\n", files, p.Where)
			continue
		}
		fmt.Fprintf(&b, "- %s (digest `%s`): comment `/ai apply-ci %s` to apply it, or `/ai dismiss-ci %s` to drop it. The patch is in %s.\n", files, p.Digest, p.Digest, p.Digest, p.Where)
	}
	b.WriteString(GateEnd)
	return b.String()
}

// locateGate finds the one "Before merging" block of a text, as locate does the next-actions block.
func locateGate(text string) (start, end int, found bool, err error) {
	begins, ends := strings.Count(text, GateBegin), strings.Count(text, GateEnd)
	if begins == 0 && ends == 0 {
		return 0, 0, false, nil
	}
	start, stop := strings.Index(text, GateBegin), strings.Index(text, GateEnd)
	if begins != 1 || ends != 1 || stop < start {
		return 0, 0, false, ErrGateMarkers
	}
	return start, stop + len(GateEnd), true, nil
}

// ApplyGate puts the "Before merging" block at the very start of a description: it replaces the
// block the description has, moves one that is not first to the start, or adds one. An empty block
// removes the one the description has. Every byte outside the block stays as it is, apart from the
// blank lines that separate it from the rest. It returns ErrGateMarkers, and no text, when the
// markers are unbalanced or repeated.
func ApplyGate(body, block string) (string, error) {
	start, end, found, err := locateGate(body)
	if err != nil {
		return "", err
	}
	rest := body
	if found {
		if block != "" && strings.TrimSpace(body[:start]) == "" {
			return body[:start] + block + body[end:], nil // in place: only the block changes
		}
		rest = join(body[:start], body[end:])
	}
	if block == "" {
		return rest, nil
	}
	rest = strings.TrimLeft(rest, " \t\r\n")
	if rest == "" {
		return block + "\n", nil
	}
	return block + "\n\n" + rest, nil
}

// CurrentGate returns the "Before merging" block a text holds, markers included; false when it
// holds none or its markers are unbalanced.
func CurrentGate(text string) (string, bool) {
	start, end, found, err := locateGate(text)
	if err != nil || !found {
		return "", false
	}
	return text[start:end], true
}

// CarryGate puts the "Before merging" block that from holds at the start of to, for a description
// the engine rewrites from scratch. When from holds none (or its markers are unbalanced), or to's
// markers are unbalanced, to is returned as it is.
func CarryGate(from, to string) string {
	block, ok := CurrentGate(from)
	if !ok {
		return to
	}
	out, err := ApplyGate(to, block)
	if err != nil {
		return to
	}
	return out
}

// stripGate removes the "Before merging" block from a text. A text whose markers are not balanced
// is returned as it is.
func stripGate(text string) string {
	start, end, found, err := locateGate(text)
	if err != nil || !found {
		return text
	}
	return join(text[:start], text[end:])
}
