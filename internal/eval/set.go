package eval

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// SetPath is where the eval set sits in the harness directory.
const SetPath = "eval/set.yaml"

// The agents whose runs a set can name.
const (
	AgentReviewer    = "reviewer"
	AgentImplementer = "implementer"
	AgentRefiner     = "refiner"
)

// Set is the eval set: the closed tickets whose runs `harness eval` replays (harness/eval/set.yaml).
type Set struct {
	Version int      `yaml:"version"`
	Tickets []Ticket `yaml:"tickets"`
}

// Ticket is one ticket of the set. Designed says its description holds a design block (FR-14). Size
// is the ticket's size (agent.Sizes), empty when the set gives none: it picks the run's cell in the
// report's totals.
type Ticket struct {
	ID       int64  `yaml:"id"`
	Designed bool   `yaml:"designed"`
	Size     string `yaml:"size,omitempty"`
	Runs     []Run  `yaml:"runs"`
	Expect   string `yaml:"expect,omitempty"`
}

// Run is a run of a ticket to replay: its agent and round.
type Run struct {
	Agent string `yaml:"agent"`
	Round int    `yaml:"round"`
}

// LoadSet reads the set from the harness directory, and reports false when it has none: onboarded
// repositories have no set (NFR-6).
func LoadSet(fsys fs.FS) (Set, bool, error) {
	raw, err := fs.ReadFile(fsys, SetPath)
	if errors.Is(err, fs.ErrNotExist) {
		return Set{}, false, nil
	}
	if err != nil {
		return Set{}, false, fmt.Errorf("read %s: %w", SetPath, err)
	}
	s, err := DecodeSet(raw)
	if err != nil {
		return Set{}, false, fmt.Errorf("%s: %w", SetPath, err)
	}
	return s, true, nil
}

// DecodeSet parses and checks a set. Unknown keys are refused, and so are a duplicate ticket, a ticket
// without runs, a size not in agent.Sizes, an unknown agent, a round below 1, a refiner or implementer round other than 1 and a duplicate run
// (EC-10).
func DecodeSet(raw []byte) (Set, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	var s Set
	if err := dec.Decode(&s); err != nil {
		return Set{}, fmt.Errorf("parse: %w", err)
	}
	return s, s.Validate()
}

// Validate checks the set's rules, and reports every broken one.
func (s Set) Validate() error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	if s.Version != 1 {
		add("version %d: want 1", s.Version)
	}
	if len(s.Tickets) == 0 {
		add("no ticket")
	}
	seen := map[int64]bool{}
	for _, t := range s.Tickets {
		switch {
		case t.ID <= 0:
			add("ticket %d: the id must be greater than 0", t.ID)
		case seen[t.ID]:
			add("ticket #%d is listed twice", t.ID)
		}
		seen[t.ID] = true
		if len(t.Runs) == 0 {
			add("ticket #%d: no run", t.ID)
		}
		if t.Size != "" && !agent.IsSize(t.Size) {
			add("ticket #%d: size %q (want %s)", t.ID, t.Size, strings.Join(agent.Sizes, ", "))
		}
		runs := map[Run]bool{}
		for _, r := range t.Runs {
			switch r.Agent {
			case AgentReviewer, AgentImplementer, AgentRefiner:
			default:
				add("ticket #%d: unknown agent %q (want reviewer, implementer or refiner)", t.ID, r.Agent)
			}
			switch {
			case r.Round < 1:
				add("ticket #%d: %s round %d: the round must be 1 or more", t.ID, r.Agent, r.Round)
			case r.Agent == AgentRefiner && r.Round != 1:
				add("ticket #%d: refiner round %d: only the first refinement replays", t.ID, r.Round)
			case r.Agent == AgentImplementer && r.Round != 1:
				add("ticket #%d: implementer round %d: only the first implementer run replays (A-2)", t.ID, r.Round)
			}
			if runs[r] {
				add("ticket #%d: %s round %d is listed twice", t.ID, r.Agent, r.Round)
			}
			runs[r] = true
		}
	}
	return errors.Join(errs...)
}
