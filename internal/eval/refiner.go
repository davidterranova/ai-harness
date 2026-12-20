package eval

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/dispatch"
)

// Refiner scores a replayed first refinement by its questions (#403): how many the candidate asked,
// next to the original round's number (FR-3), and which of the original's it matches (FR-4).
type Refiner struct{}

// QuestionScore is the question score of a replayed refinement.
type QuestionScore struct {
	Original  int `json:"original"`
	Candidate int `json:"candidate"`
	// Matched are the numbers, from 1, of the original questions a candidate question matches, in order.
	Matched []int `json:"matched"`
	// Questions are the original round's questions, for the report to name the matched ones.
	Questions []string `json:"-"`
}

func (Refiner) Agent() string { return AgentRefiner }

// Originals reads the ticket's first refinement: the first refiner run that asked questions or
// refined, the original round whose questions the candidate's are scored against. A refinement that
// refined without asking asked none.
func (Refiner) Originals(ctx context.Context, src Source, t Ticket) ([]Original, map[string]int, error) {
	var out []Original
	for _, run := range t.Runs {
		if run.Agent != AgentRefiner {
			continue
		}
		f, err := src.FirstRefinement(ctx, t.ID, AgentRefiner)
		if err != nil {
			return nil, nil, err
		}
		o := Original{Ticket: t.ID, Round: run.Round, Designed: t.Designed, HasDesign: dispatch.HasDesign(f.Ticket.Body),
			Spec: dispatch.ReplaySpec{Ticket: t.ID, Agent: AgentRefiner, Round: run.Round}}
		if !f.Found {
			o.Skip = "no refinement that asked or refined"
			out = append(out, o)
			continue
		}
		o.Cutoff = f.Comment.CreatedAt
		readRuns(&o, f.Runs, AgentRefiner)
		o.Checkout = CheckoutSpec{Base: f.DefaultBranch, Started: o.Cutoff}
		o.Truth = f.Questions
		out = append(out, o)
	}
	return out, map[string]int{}, nil
}

// Score counts the questions the candidate asked and matches them with the original's (A-2). The
// match is n/a (Den 0) when either side asked none (EC-2). A failed run asked nothing it could
// deliver: it keeps the original's denominator and matches nothing.
func (Refiner) Score(o Original, res agent.Result, runErr error) Score {
	orig, _ := o.Truth.([]string)
	qs := &QuestionScore{Original: len(orig), Questions: orig, Matched: []int{}}
	s := Score{Questions: qs}
	if runErr != nil {
		s.Den = len(orig)
		return s
	}
	cand := dispatch.AskedQuestions(res.Text)
	qs.Candidate = len(cand)
	if len(orig) == 0 || len(cand) == 0 {
		return s
	}
	qs.Matched = matchQuestions(orig, cand)
	s.Num, s.Den = len(qs.Matched), len(orig)
	return s
}

// matchQuestions returns the numbers, from 1, of the original questions a candidate question matches
// (A-2): the same cited ID, else a Jaccard index of their content words of at least 0.5. Each original
// question matches at most one candidate question, and each candidate question one original.
func matchQuestions(orig, cand []string) []int {
	used := make([]bool, len(cand))
	out := []int{}
	for i, q := range orig {
		for j, c := range cand {
			if !used[j] && sameQuestion(q, c) {
				used[j] = true
				out = append(out, i+1)
				break
			}
		}
	}
	return out
}

// citedID is an ID a ticket defines: a requirement, an edge case, a criterion, an assumption, an
// option or a decision.
var citedID = regexp.MustCompile(`\b(?:FR|NFR|EC|AC|A|O|TD)-\d+\b`)

// jaccardMin is the share of content words two questions need in common to match (A-2).
const jaccardMin = 0.5

// sameQuestion tells whether two questions ask the same thing (A-2).
func sameQuestion(a, b string) bool {
	ids := citedID.FindAllString(b, -1)
	if slices.ContainsFunc(citedID.FindAllString(a, -1), func(id string) bool { return slices.Contains(ids, id) }) {
		return true
	}
	return jaccard(contentWords(a), contentWords(b)) >= jaccardMin
}

// stopWords are the words left out of a question's content words.
var stopWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`a an the and or but of to in on at by for with from as into about
		is are was were be been being do does did should shall would will can could may must
		it its this that these those there here what which who whom whose how when where why whether if
		we i you he she they them our your their my me us not no yes than then so such any each all`) {
		m[w] = true
	}
	return m
}()

// contentWords are the lowercased words of s, without the stop words.
func contentWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if !stopWords[w] {
			out[w] = true
		}
	}
	return out
}

// jaccard is the size of the intersection of a and b over that of their union, 0 when both are empty.
func jaccard(a, b map[string]bool) float64 {
	union := len(a)
	inter := 0
	for w := range b {
		if a[w] {
			inter++
		} else {
			union++
		}
	}
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}
