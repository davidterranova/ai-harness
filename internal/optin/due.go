package optin

import (
	"slices"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// The outcomes of a Record.
const (
	OutcomeRun       = "run"
	OutcomeDismissed = "dismissed"
)

// Record says that a person ran or dismissed a suite on a pull request, by the command comment
// Command.
type Record struct {
	Suite, Outcome, By string
	Command            int64
}

// Pending is a suite that applies to a pull request and has no record.
type Pending struct {
	Suite
	// Matched are the changed paths that match the suite's patterns, sorted; empty when Incomplete.
	Matched []string
	// Incomplete is set when the listing of the changed files was incomplete, so the suite is listed
	// whatever it matched.
	Incomplete bool
}

// Due lists the suites of rules that apply to a pull request whose changed files are files and that
// have no record, in the order of rules. A suite applies when one of its patterns matches one of the
// changed paths (both paths of a rename count); when the listing is incomplete, every suite applies.
// A record for a suite that does not apply is ignored.
func Due(rules []Suite, files forge.ChangedFiles, records []Record) []Pending {
	if len(rules) == 0 {
		return nil
	}
	recorded := map[string]bool{}
	for _, r := range records {
		recorded[r.Suite] = true
	}
	paths := files.Paths()
	var out []Pending
	for _, s := range rules {
		if recorded[s.Name] {
			continue
		}
		if !files.Complete {
			out = append(out, Pending{Suite: s, Incomplete: true})
			continue
		}
		if matched := s.matching(paths); len(matched) > 0 {
			out = append(out, Pending{Suite: s, Matched: matched})
		}
	}
	return out
}

// matching returns the paths, sorted, that one of the suite's patterns matches.
func (s Suite) matching(paths []string) []string {
	var out []string
	for _, p := range paths {
		if slices.ContainsFunc(s.Paths, func(pattern string) bool { return Match(pattern, p) }) {
			out = append(out, p)
		}
	}
	return out
}
