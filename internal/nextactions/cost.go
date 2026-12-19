package nextactions

import (
	"errors"
	"strings"
)

// The markers around the cost section of a ticket's description: what agents have spent on the
// ticket so far (the dispatch package builds it). The engine overwrites what is between them, and
// keeps the section directly above the next-actions block.
const (
	CostBegin = "<!-- ai-harness:cost -->"
	CostEnd   = "<!-- /ai-harness:cost -->"
)

// ErrCostMarkers is returned when a text holds a cost-section start marker without its end marker,
// or more than one section: the engine cannot tell which part of the text is its own.
var ErrCostMarkers = errors.New("the cost-section markers are unbalanced or repeated")

// locateCost finds the one cost section of a text, as locate does the block.
func locateCost(text string) (start, end int, found bool, err error) {
	begins, ends := strings.Count(text, CostBegin), strings.Count(text, CostEnd)
	if begins == 0 && ends == 0 {
		return 0, 0, false, nil
	}
	start, stop := strings.Index(text, CostBegin), strings.Index(text, CostEnd)
	if begins != 1 || ends != 1 || stop < start {
		return 0, 0, false, ErrCostMarkers
	}
	return start, stop + len(CostEnd), true, nil
}

// ApplyCost puts the cost section directly above the next-actions block of a description, or at its
// end when it has no block. A section already in place is replaced where it is, so every byte
// outside it stays as it is. A section elsewhere (a person moved it, or wrote between it and the
// block) is taken out, with the blank line after it, and put back above the block. It returns
// ErrCostMarkers, or ErrMarkers for the block's markers, and no text, when markers are unbalanced or
// repeated.
func ApplyCost(body, section string) (string, error) {
	start, end, found, err := locateCost(body)
	if err != nil {
		return "", err
	}
	if _, _, _, err := locate(body); err != nil {
		return "", err
	}
	if found {
		rest := body[end:]
		if inPlace(body[:start], rest) {
			return body[:start] + section + rest, nil
		}
		if strings.TrimLeft(rest, " \t\r\n") == "" {
			// the section was last, below the block: the block becomes last again
			body = strings.TrimRight(body[:start], " \t\r\n") + "\n"
		} else {
			body = body[:start] + trimOneBlank(rest)
		}
	}
	next, _, hasNext, _ := locate(body)
	if !hasNext {
		return appendBlock(body, section), nil
	}
	return body[:next] + section + "\n\n" + body[next:], nil
}

// inPlace reports whether a cost section, with the text before and after it, is where it belongs:
// directly above the next-actions block, or last when the description has no block. A section last
// in a description whose block comes before it is not in place.
func inPlace(before, rest string) bool {
	after := strings.TrimLeft(rest, " \t\r\n")
	if strings.HasPrefix(after, Begin) {
		return true
	}
	if after != "" {
		return false
	}
	_, _, blockBefore, _ := locate(before)
	return !blockBefore
}

// trimOneBlank removes the line break and the blank line ApplyCost puts after a section.
func trimOneBlank(text string) string {
	for range 2 {
		text = strings.TrimPrefix(strings.TrimPrefix(text, "\r"), "\n")
	}
	return text
}

// CurrentCost returns the cost section a text holds, markers included; false when it holds none or
// its markers are unbalanced.
func CurrentCost(text string) (string, bool) {
	start, end, found, err := locateCost(text)
	if err != nil || !found {
		return "", false
	}
	return text[start:end], true
}

// stripCost removes the cost section from a text. A text whose markers are not balanced is returned
// as it is.
func stripCost(text string) string {
	start, end, found, err := locateCost(text)
	if err != nil || !found {
		return text
	}
	return join(text[:start], text[end:])
}

// join puts the text before and after a removed section together, one blank line apart.
func join(before, after string) string {
	before, after = strings.TrimRight(before, " \t\r\n"), strings.TrimLeft(after, " \t\r\n")
	switch {
	case after == "":
		return before
	case before == "":
		return after
	}
	return before + "\n\n" + after
}
