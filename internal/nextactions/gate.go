package nextactions

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// While a CI handoff of a harness pull request is pending (CurrentPatches), the engine keeps a
// "Before merging" block at the very start of its description, with the step each pending handoff
// waits for (TD-3 of #576). The dispatch package decides when it is written (the hold and release
// steps, and the end of a round); this file builds it, puts it in place and reads it back. The block never holds a code fence, a ci-handoff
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

// GateEntry is a handoff the "Before merging" block lists.
type GateEntry struct {
	// Digest is empty for a handoff too large to show.
	Digest string
	// Files are the files its line names; none when the line names none.
	Files []string
}

// The lines BuildGate writes, as GateEntries reads them. Blocks already in descriptions hold the wording
// of today: a change of BuildGate's wording must keep these lines readable.
var (
	gateDigestLine   = regexp.MustCompile(`^- (.*) \(digest \x60([0-9a-f]{12})\x60\): `)
	gateTooLargeLine = regexp.MustCompile(`^- (.*), in .*: too large to show`)
)

// GateEntries reads back the handoffs the "Before merging" block of a text lists, in its order; none
// when the text holds no block or its markers are unbalanced or repeated.
func GateEntries(text string) []GateEntry {
	block, ok := CurrentGate(text)
	if !ok {
		return nil
	}
	var out []GateEntry
	for _, line := range strings.Split(block, "\n") {
		if m := gateDigestLine.FindStringSubmatch(line); m != nil {
			out = append(out, GateEntry{Digest: m[2], Files: unquoteAll(m[1])})
		} else if m := gateTooLargeLine.FindStringSubmatch(line); m != nil {
			out = append(out, GateEntry{Files: unquoteAll(m[1])})
		}
	}
	return out
}

// unquoteAll reads back a list quoteAll wrote; nil for any other text.
func unquoteAll(list string) []string {
	if len(list) < 2 || !strings.HasPrefix(list, "`") || !strings.HasSuffix(list, "`") {
		return nil
	}
	return strings.Split(list[1:len(list)-1], "`, `")
}

// GateBroken tells whether the "Before merging" markers of a text are unbalanced or repeated.
func GateBroken(text string) bool {
	_, _, _, err := gateBlock.locate(text)
	return err != nil
}

// BreakGateMarkers breaks the "Before merging" markers of a text an agent wrote, so that it holds no
// block nor a part of one: the text stays readable.
func BreakGateMarkers(text string) string {
	return strings.ReplaceAll(text, "ai-harness:before-merging", "ai-harness: before-merging")
}

// topBlock is a block the engine keeps at the start of a description, between its own markers: the
// "Before merging" block and the statement of unfinished work.
type topBlock struct {
	begin, end string
	err        error // the markers are unbalanced or repeated
}

// locate finds the one block of a text, as the function locate does the next-actions block.
func (t topBlock) locate(text string) (start, end int, found bool, err error) {
	begins, ends := strings.Count(text, t.begin), strings.Count(text, t.end)
	if begins == 0 && ends == 0 {
		return 0, 0, false, nil
	}
	start, stop := strings.Index(text, t.begin), strings.Index(text, t.end)
	if begins != 1 || ends != 1 || stop < start {
		return 0, 0, false, t.err
	}
	return start, stop + len(t.end), true, nil
}

// apply puts block at the very start of body: in place of the one body has, moved to the start when it
// is not first, or added. An empty block removes it. Every byte outside the block stays as it is, apart
// from the blank lines that separate it from the rest.
func (t topBlock) apply(body, block string) (string, error) {
	start, end, found, err := t.locate(body)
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

// current returns the block a text holds, markers included; false when it holds none or its markers are
// unbalanced.
func (t topBlock) current(text string) (string, bool) {
	start, end, found, err := t.locate(text)
	if err != nil || !found {
		return "", false
	}
	return text[start:end], true
}

// strip removes the block from a text. A text whose markers are not balanced is returned as it is.
func (t topBlock) strip(text string) string {
	start, end, found, err := t.locate(text)
	if err != nil || !found {
		return text
	}
	return join(text[:start], text[end:])
}

var gateBlock = topBlock{begin: GateBegin, end: GateEnd, err: ErrGateMarkers}

// ApplyGate puts the "Before merging" block at the very start of a description, below the statement of
// unfinished work when it has one (TD-8 of #724): it replaces the block the description has, moves one
// that is not first to the start, or adds one. An empty block removes the one the description has. Every
// byte outside the block stays as it is, apart from the blank lines that separate it from the rest. It
// returns ErrGateMarkers, and no text, when the markers are unbalanced or repeated.
func ApplyGate(body, block string) (string, error) {
	statement, ok := unfinishedBlock.current(body)
	if !ok {
		return gateBlock.apply(body, block)
	}
	out, err := gateBlock.apply(unfinishedBlock.strip(body), block)
	if err != nil {
		return "", err
	}
	return ApplyUnfinished(out, statement)
}

// CurrentGate returns the "Before merging" block a text holds, markers included; false when it
// holds none or its markers are unbalanced.
func CurrentGate(text string) (string, bool) { return gateBlock.current(text) }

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
