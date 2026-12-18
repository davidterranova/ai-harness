package stats

import (
	"fmt"
	"strconv"
)

// Challenges adds up what the challenger found in refined tickets (#268), next to the refiner's
// baseline: a person's `/ai fix` after a challenged refinement is what the challenger missed. The
// counts are read from the markers of the bot's comments by digest.CountChallenges: this package
// does not read the engine's comments.
type Challenges struct {
	Challenged int // refinement reports whose challenge ran to the end
	Amend      int // findings of each kind in those reports
	Cut        int
	Escalate   int
	Declined   int // findings the refiner declined
	// FixesAfter counts the `/ai fix` comments in Refinement that followed a challenged refinement.
	FixesAfter int
}

// Add returns the sum of c and o.
func (c Challenges) Add(o Challenges) Challenges {
	return Challenges{Challenged: c.Challenged + o.Challenged, Amend: c.Amend + o.Amend, Cut: c.Cut + o.Cut,
		Escalate: c.Escalate + o.Escalate, Declined: c.Declined + o.Declined, FixesAfter: c.FixesAfter + o.FixesAfter}
}

// ChallengeColumns are the Markdown column titles of the counts, in the order of Cells.
const ChallengeColumns = "Challenged refinements | Amend | Cut | Escalate | Declined | `/ai fix` after a challenge"

// Cells are the counts as Markdown table cells, in the order of ChallengeColumns.
func (c Challenges) Cells() string {
	return fmt.Sprintf("%d | %d | %d | %d | %d | %d", c.Challenged, c.Amend, c.Cut, c.Escalate, c.Declined, c.FixesAfter)
}

// challengesJSON is the counts in JSON.
type challengesJSON struct {
	Challenged int `json:"challenged"`
	Amend      int `json:"amend"`
	Cut        int `json:"cut"`
	Escalate   int `json:"escalate"`
	Declined   int `json:"declined"`
	FixesAfter int `json:"fixes_after_challenge"`
}

func (c Challenges) json() *challengesJSON {
	j := challengesJSON(c)
	return &j
}

// csv is the counts as a CSV block, under its header row.
func (c Challenges) csv() [][]string {
	return [][]string{
		{"table", "challenged", "amend", "cut", "escalate", "declined", "fixes_after_challenge"},
		{"challenges", strconv.Itoa(c.Challenged), strconv.Itoa(c.Amend), strconv.Itoa(c.Cut), strconv.Itoa(c.Escalate), strconv.Itoa(c.Declined), strconv.Itoa(c.FixesAfter)},
	}
}
