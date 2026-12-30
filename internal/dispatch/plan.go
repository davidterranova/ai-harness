package dispatch

import (
	"context"
	"errors"
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// `harness dispatch --plan` tells whether a dispatch of an issue would do anything, without doing it
// (#712). It runs the steps of the dispatch themselves, on a Service whose ports are a guard (this file
// and planports.go): a read reaches the platform, and the first operation that would write, or use a
// working copy, an agent or a check, is refused and makes the answer "due". Every step claims its work in
// a comment, or changes a label, before it acts, so "would it write?" is the same question as "is work
// due?", and the rules (who may command, the kill switch, labels, deferrals, claims) are those of the
// dispatch.

// The steps of a dispatch, as a Service names them to Service.Step.
const (
	stepCommands = "commands"
	stepClose    = "after a close"
	stepRework   = "rework"
	stepConflict = "resolve a conflict"
	stepState    = "state agent"
	stepMerge    = "merge a ready part"
	stepNone     = "none"
)

// errPlanned is what the guard answers from the first refused operation on.
var errPlanned = errors.New("not done: --plan only tells whether work is due")

// Plan records the first operation that a guarded Service was refused, and the step it came from.
type Plan struct {
	current   string // the step the service is in
	due       bool
	step      string
	operation string
}

// NewPlan returns a copy of s that writes nothing, and the Plan that tells, once the steps of a dispatch
// ran on the copy, whether one of them is due. s itself is left as it is.
func NewPlan(s *Service) (*Plan, *Service) {
	p := &Plan{current: stepNone}
	guarded := *s
	guarded.holds, guarded.released, guarded.heldCommands, guarded.heldLogged = nil, nil, nil, nil // s keeps its own
	guarded.T = planForge{p: p, f: s.T}
	guarded.Runner = planRunner{p}
	guarded.Work = planWork{p}
	guarded.Copy = func(context.Context) (MergeCopy, func(), error) { return nil, nil, p.refuse("working copy: clone") }
	guarded.Step = func(name string) { p.current = name }
	if s.Merges != nil {
		guarded.Merges = planMerges{p}
	}
	if s.EnsureVersionLabels != nil {
		guarded.EnsureVersionLabels = func(context.Context, workflow.Ref) error { return p.refuse("EnsureVersionLabels") }
	}
	if s.States != nil {
		states := *s.States
		states.Work = planWork{p}
		states.Checks = func(context.Context, string, string) (string, error) { return planRefuse[string](p, "project check") }
		guarded.States = &states
	}
	// Used only after a claim, which is refused.
	guarded.Mocks, guarded.Preflight, guarded.TextProbe = nil, nil, nil
	return p, &guarded
}

// Due tells whether an operation was refused, so that work is due, with the step it came from ("none"
// when nothing is due) and the operation.
func (p *Plan) Due() (due bool, step, operation string) {
	if !p.due {
		return false, stepNone, ""
	}
	return true, p.step, p.operation
}

// refuse refuses an operation, and records it when it is the first one.
func (p *Plan) refuse(operation string) error {
	if !p.due {
		p.due, p.step, p.operation = true, p.current, operation
	}
	return fmt.Errorf("%s: %w", operation, errPlanned)
}

// planRefuse is refuse for an operation that returns a value too.
func planRefuse[T any](p *Plan, operation string) (T, error) {
	var zero T
	return zero, p.refuse(operation)
}

// planRead makes a read until an operation is refused: the answer is known then, and the remaining steps
// end at their next call.
func planRead[T any](p *Plan, read func() (T, error)) (T, error) {
	if p.due {
		var zero T
		return zero, errPlanned
	}
	return read()
}

// enter names the step the service starts to Service.Step.
func (s *Service) enter(step string) {
	if s.Step != nil {
		s.Step(step)
	}
}

// planRunner refuses every agent call.
type planRunner struct{ p *Plan }

var _ agent.Runner = planRunner{}

func (r planRunner) Run(context.Context, agent.Request) (agent.Result, error) {
	return planRefuse[agent.Result](r.p, "agent run")
}

// planMerges refuses the merge. It is apart from planForge, as the role is from Forge.
type planMerges struct{ p *Plan }

var _ forge.Merges = planMerges{}

func (m planMerges) MergeWithCommit(context.Context, int64, string) error {
	return m.p.refuse("MergeWithCommit")
}
