package advise

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
)

// ID identifies a check. The identifiers, the JSON field names and the values of Status are a contract
// with the callers (NFR-5 of #800): none is renamed, and one that is retired never gets another meaning.
type ID string

// The checks, in the order a result lists them.
const (
	RunnersShared          ID = "runners-shared"
	CIWorkflowsUnset       ID = "ci-workflows-unset"
	CIWorkflowsUnknown     ID = "ci-workflows-unknown"
	GeneratedFilesOutdated ID = "generated-files-outdated"
	HarnessEventMissing    ID = "harness-event-missing"
)

// Status sums a result up.
type Status string

const (
	// StatusImprovements: at least one improvement was found.
	StatusImprovements Status = "improvements"
	// StatusIncomplete: none was found, but a check could not be done.
	StatusIncomplete Status = "incomplete"
	// StatusNone: every check was done and none found anything.
	StatusNone Status = "none"
)

// Improvement is a change that would bring the setup closer to the documented one.
type Improvement struct {
	ID ID `json:"id"`
	// Found is what the setup has, Why why it matters, and Action what to do.
	Found  string `json:"found"`
	Why    string `json:"why"`
	Action string `json:"action"`
	// DocsURL is the section of the documentation, at the release of this engine.
	DocsURL string `json:"docs_url"`
	// MinRelease is the release to upgrade to before anything else; empty when none is needed.
	MinRelease string `json:"min_release,omitempty"`
}

// Unchecked is a check that could not be done.
type Unchecked struct {
	ID     ID     `json:"id"`
	Reason string `json:"reason"`
}

// Result is what the checks found. Each check is in one list at most.
type Result struct {
	Status       Status        `json:"status"`
	Improvements []Improvement `json:"improvements"`
	Unchecked    []Unchecked   `json:"unchecked"`
	// Note explains the result to a person, when the lists alone would surprise. It is in the text only.
	Note string `json:"-"`
}

// outcome is what one check gives: an improvement, else the reasons why it could not be done, else
// nothing. An improvement wins over the reasons, as a certain finding wins over a doubt.
type outcome struct {
	improvement *Improvement
	reasons     []string
}

// add puts the outcome of the check id in the list it belongs to.
func (r *Result) add(id ID, o outcome) {
	switch {
	case o.improvement != nil:
		i := *o.improvement
		i.ID = id
		r.Improvements = append(r.Improvements, i)
	case len(o.reasons) > 0:
		r.Unchecked = append(r.Unchecked, Unchecked{ID: id, Reason: strings.Join(o.reasons, "; ")})
	}
}

// settle sets the status, which follows from the two lists alone.
func (r *Result) settle() {
	switch {
	case len(r.Improvements) > 0:
		r.Status = StatusImprovements
	case len(r.Unchecked) > 0:
		r.Status = StatusIncomplete
	default:
		r.Status = StatusNone
	}
}

// The output formats.
const (
	FormatText = "text"
	FormatJSON = "json"
)

// Formats are the output formats, the default first.
var Formats = []string{FormatText, FormatJSON}

// CheckFormat refuses a format that is not one of Formats.
func CheckFormat(format string) error {
	if !slices.Contains(Formats, format) {
		return fmt.Errorf("unknown format %q; use one of %s", format, strings.Join(Formats, ", "))
	}
	return nil
}

// Write prints the result in a format (Formats), in one write, so that an error before it prints nothing.
func (r Result) Write(w io.Writer, format string) error {
	if err := CheckFormat(format); err != nil {
		return err
	}
	out := r.text()
	if format == FormatJSON {
		var err error
		if out, err = r.json(); err != nil {
			return fmt.Errorf("encode the result: %w", err)
		}
	}
	if _, err := w.Write(out); err != nil {
		return fmt.Errorf("write the result: %w", err)
	}
	return nil
}

func (r Result) json() ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	err := enc.Encode(r)
	return b.Bytes(), err
}

// headlines open the text output. Only StatusNone may say that there is nothing to improve.
var headlines = map[Status]string{
	StatusImprovements: "the setup can be improved.",
	StatusIncomplete:   "no improvement was found, but some checks could not be done.",
	StatusNone:         "there is nothing to improve.",
}

// text is the result for a person, with every field of the JSON and the note.
func (r Result) text() []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "Status: %s: %s\n", r.Status, headlines[r.Status])
	if r.Note != "" {
		fmt.Fprintf(&b, "%s\n", r.Note)
	}
	for _, i := range r.Improvements {
		fmt.Fprintf(&b, "\n%s\n", i.ID)
		fmt.Fprintf(&b, "  Found: %s\n", i.Found)
		fmt.Fprintf(&b, "  Why: %s\n", i.Why)
		fmt.Fprintf(&b, "  Action: %s\n", i.Action)
		if i.MinRelease != "" {
			fmt.Fprintf(&b, "  Minimum release: %s\n", i.MinRelease)
		}
		fmt.Fprintf(&b, "  Documentation: %s\n", i.DocsURL)
	}
	if len(r.Unchecked) > 0 {
		b.WriteString("\nChecks that could not be done:\n")
		for _, u := range r.Unchecked {
			fmt.Fprintf(&b, "  %s: %s\n", u.ID, u.Reason)
		}
	}
	return b.Bytes()
}
