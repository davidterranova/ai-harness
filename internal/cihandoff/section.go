package cihandoff

import "strings"

// SectionTitle is the heading that starts the section of a handoff in a text of the harness.
const SectionTitle = "### CI changes for you to apply"

// markerLead starts a handoff marker (MarkerRe).
const markerLead = "<!-- ai-harness:ci-handoff "

// Section is the whole section of h, a handoff Read found, byte for byte: from its heading (from its
// marker when it has none) to the end of its patch block, or of the sentence that says the patch is too
// large to show. The engine copies it into a description it writes again, where Read finds the same
// marker, patch and digest.
func Section(h Handoff) string {
	text := h.Text.Body
	mark := strings.LastIndex(text[:h.MarkEnd], markerLead)
	start := mark
	if t := strings.LastIndex(text[:mark], SectionTitle); t >= 0 && !MarkerRe.MatchString(text[t:mark]) {
		start = t
	}
	return strings.TrimRight(text[start:sectionEnd(h)], "\r\n")
}

// sectionEnd is where the section of h ends in its text: at the next marker or the text's end when
// neither a patch block nor the sentence follows its marker.
func sectionEnd(h Handoff) int {
	text, end := h.Text.Body, regionEnd(h.Text.Body, h.MarkEnd)
	from, closing := h.MarkEnd, TooLarge
	if h.Start >= 0 {
		// Past the patch, which may hold any text.
		from, closing = h.Start+len(DetailsOpen)+strings.Index(text[h.Start+len(DetailsOpen):], h.Patch)+len(h.Patch), "</details>"
	}
	i := strings.Index(text[from:end], closing)
	if i < 0 {
		return end
	}
	at := from + i + len(closing)
	if h.Start < 0 {
		if eol := strings.IndexByte(text[at:end], '\n'); eol >= 0 {
			return at + eol
		}
		return end
	}
	return at
}

// BreakMarkers breaks the handoff markers and the openers of a patch block in a text an agent wrote, so
// that Read finds no handoff in it, and no block that starts there runs into a handoff put after it: the
// text stays readable. An opener is broken without the blank line it needs, which may come from the text
// put after.
func BreakMarkers(text string) string {
	opener := strings.TrimSpace(DetailsOpen)
	text = strings.ReplaceAll(text, opener, strings.Replace(opener, "</summary>", " </summary>", 1))
	return strings.ReplaceAll(text, "ai-harness:ci-handoff", "ai-harness: ci-handoff")
}
