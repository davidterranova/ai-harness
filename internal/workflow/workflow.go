// Package workflow defines workflows (states, columns, transitions), their versioned references and
// the catalog that holds every published version.
package workflow

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	// StatusPrefix starts every status label (D2).
	StatusPrefix = "status/"
	// LabelPrefix starts every workflow label (D9).
	LabelPrefix = "workflow/"
	// AgentPrefix starts every agent-state label (D2).
	AgentPrefix = "ai/"
)

// ExclusiveScopes are the label scopes a ticket holds at most one label of: its status, its workflow
// and its agent state (D2, D9). The forge adapters are built with them and keep them exclusive.
var ExclusiveScopes = []string{
	strings.TrimSuffix(StatusPrefix, "/"),
	strings.TrimSuffix(LabelPrefix, "/"),
	strings.TrimSuffix(AgentPrefix, "/"),
}

// ErrInvalidRef is returned when a workflow reference cannot be parsed.
var ErrInvalidRef = errors.New("invalid workflow reference")

// State is one position of a ticket in a workflow.
type State struct {
	ID     string
	Label  string
	Column string
	// OnEnter is the agent run when a ticket enters the state, if any.
	OnEnter *Hook
}

// Hook names the agent a state runs, with optional overrides of its prompt file and model.
type Hook struct {
	Agent  string
	Prompt string
	Model  string
}

// Actors that can make a transition.
const (
	ActorHuman = "human"
)

// AgentActor is the actor name of an agent, for example agent:implementer.
func AgentActor(name string) string { return "agent:" + name }

// EventActor is the actor name of an event, for example event:pr_merged.
func EventActor(name string) string { return "event:" + name }

// EventSplitApproved is the event `/ai approve` raises when it moves a ticket to its workflow's
// split state.
const EventSplitApproved = "split_approved"

// EventPartsDone is the event the engine raises when the last part of a split ticket is done: it
// moves the ticket from its split state to the closed state.
const EventPartsDone = "parts_done"

// EventFixPartOpened is the event the engine raises when it opens a fix part for a ticket in review:
// it moves the ticket back to its split state until the part is done.
const EventFixPartOpened = "fix_part_opened"

// EventDesignRequired is the event `/ai approve` raises when it sends a refined ticket that the
// refiner judged to need a technical design to the state where the architect works.
const EventDesignRequired = "design_required"

// EventUXRequired is the event `/ai approve` raises when it sends a refined ticket whose UX verdict
// is `required` to the state where the designer works.
const EventUXRequired = "ux_required"

// EventAutoApproved is the event of an approval the engine makes itself under the `auto` involvement
// level, once a round ends cleanly: to where `/ai approve` would send the ticket (feature@10:
// Refinement and Architecture to Todo; feature@11 also Refinement to Architecture on a `required`
// design verdict; feature@13 also UX to Todo or Architecture, after a round that follows a person's
// answers; bug@2: Confirm to Fix). It is the one event that may lead out of a state to two
// targets, when one of them is the state's design_required target (Validate). No published move by it
// leads to the closed state or out of review.
const EventAutoApproved = "auto_approved"

// EventAutoStarted is the event of a start the engine makes itself, from Todo, under the `auto`
// involvement level, after the blocker check of `/ai start` (feature@10: Todo to In Progress). No
// published move by it leads to the closed state or out of review.
const EventAutoStarted = "auto_started"

// Allows reports whether the actor may move a ticket from one state to another. Staying in the
// same state is always allowed.
func (w Workflow) Allows(from, to, actor string) bool {
	if from == to {
		return true
	}
	for _, t := range w.Transitions {
		if t.From != from || t.To != to {
			continue
		}
		for _, b := range t.By {
			if b == actor {
				return true
			}
		}
	}
	return false
}

// PartsDoneState is the state the parts_done event moves a split ticket to: the one the workflow
// lets that event reach from its split state. False when the workflow has no split state or no such
// transition.
func (w Workflow) PartsDoneState() (State, bool) {
	if w.SplitState == "" {
		return State{}, false
	}
	for _, t := range w.Transitions {
		if t.From != w.SplitState || !slices.Contains(t.By, EventActor(EventPartsDone)) {
			continue
		}
		return w.StateByID(t.To)
	}
	return State{}, false
}

// FixPartTarget is the state the fix_part_opened event moves a ticket to from the given state: the one
// the workflow lets that event reach. False when the workflow has no such transition from there.
func (w Workflow) FixPartTarget(from State) (State, bool) {
	return w.eventTarget(from, EventFixPartOpened)
}

// DesignRequiredTarget is the state the design_required event moves a ticket to from the given
// state: the one the workflow lets that event reach. False when the workflow has no such transition
// from there, which turns the refiner's design verdict off (feature@8 and earlier).
func (w Workflow) DesignRequiredTarget(from State) (State, bool) {
	return w.eventTarget(from, EventDesignRequired)
}

// ReturnsToDesign is the design state that a ticket `/ai ux` sent from there to the given state goes back
// to once its interface is accepted, whatever its design verdict: design_required leads from the given
// state to it, and `/ai ux` leads back. False where the workflow has no such pair (feature@13 and earlier).
func (w Workflow) ReturnsToDesign(from State) (State, bool) {
	design, ok := w.DesignRequiredTarget(from)
	if !ok {
		return State{}, false
	}
	if m, ok := w.MoveFor(design, VerbUX); !ok || m.To.ID != from.ID {
		return State{}, false
	}
	return design, true
}

// ApprovedState is where `/ai approve` moves a ticket with no split: the state a human may move it to
// that comes after the current one in the workflow. Where there are several (Refinement may go to the
// optional Architecture, or on to Todo), the furthest one: approving skips the optional steps.
func (w Workflow) ApprovedState(from State) (State, bool) {
	var found []State
	after := false
	for _, st := range w.States {
		if st.ID == from.ID {
			after = true
			continue
		}
		if after && st.ID != w.ClosedState && w.Allows(from.ID, st.ID, ActorHuman) {
			found = append(found, st)
		}
	}
	if len(found) == 0 {
		return State{}, false
	}
	return found[len(found)-1], true
}

// EventTarget is the state the named event moves a ticket to from the given state, such as the
// engine's own moves under the `auto` involvement level (EventAutoApproved, EventAutoStarted).
func (w Workflow) EventTarget(from State, event string) (State, bool) {
	return w.eventTarget(from, event)
}

// UXRequiredTarget is the state the ux_required event moves a ticket to from the given state. False
// when the workflow has no such transition from there (feature@11 and earlier).
func (w Workflow) UXRequiredTarget(from State) (State, bool) {
	return w.eventTarget(from, EventUXRequired)
}

// EngineMove is a move the engine makes by itself under the `auto` involvement level: its event
// (EventAutoApproved or EventAutoStarted), the state it leads to, and whether that state is where
// the design_required event leads from the same state (the move a `required` design verdict selects).
type EngineMove struct {
	Event  string
	To     State
	Design bool
	// UX says that it is where the ux_required event leads from the same state.
	UX bool
	// FromUX says that the move leaves the state the ux_required event leads to: the engine makes it
	// only after a round that follows a person's answers.
	FromUX bool
}

// EngineMoves lists every move out of from that the auto_approved or auto_started event makes, in the
// workflow's order. Unlike EventTarget, it names each of them: Refinement may lead to Todo and, on a
// `required` verdict, to Architecture.
func (w Workflow) EngineMoves(from State) []EngineMove {
	design, gated := w.DesignRequiredTarget(from)
	ux, hasUX := w.UXRequiredTarget(from)
	fromUX := slices.ContainsFunc(w.Transitions, func(t Transition) bool {
		return t.To == from.ID && slices.Contains(t.By, EventActor(EventUXRequired))
	})
	var out []EngineMove
	for _, t := range w.Transitions {
		if t.From != from.ID {
			continue
		}
		for _, event := range []string{EventAutoApproved, EventAutoStarted} {
			if !slices.Contains(t.By, EventActor(event)) {
				continue
			}
			if to, ok := w.StateByID(t.To); ok {
				out = append(out, EngineMove{Event: event, To: to, Design: gated && to.ID == design.ID, UX: hasUX && to.ID == ux.ID, FromUX: fromUX})
			}
		}
	}
	return out
}

// eventTarget is the state the named event moves a ticket to from the given state.
func (w Workflow) eventTarget(from State, event string) (State, bool) {
	for _, t := range w.Transitions {
		if t.From != from.ID || !slices.Contains(t.By, EventActor(event)) {
			continue
		}
		return w.StateByID(t.To)
	}
	return State{}, false
}

// KeepsParentBranch reports whether a split ticket of this workflow gets a branch and a pull request
// of its own, onto which its parts merge. That is so when parts_done leads to a state other than the
// closed one: the whole feature is reviewed and merged by a human after its parts, rather than
// closed with the last part.
func (w Workflow) KeepsParentBranch() bool {
	to, ok := w.PartsDoneState()
	return ok && to.ID != w.ClosedState
}

// ReworkTarget is the state a human sends a ticket back to for more work: an earlier state of the
// workflow that runs an agent and that the workflow lets a human move the ticket to.
func (w Workflow) ReworkTarget(from State) (State, bool) {
	for _, st := range w.States {
		if st.ID == from.ID {
			break // only states before the current one count as "back"
		}
		if st.OnEnter != nil && w.Allows(from.ID, st.ID, ActorHuman) {
			return st, true
		}
	}
	return State{}, false
}

// HumanMoves lists the states a human may move a ticket to from a state, in the workflow's order.
func (w Workflow) HumanMoves(from State) []State {
	var out []State
	for _, st := range w.States {
		if st.ID != from.ID && w.Allows(from.ID, st.ID, ActorHuman) {
			out = append(out, st)
		}
	}
	return out
}

// Move is a move a human makes by commenting an `/ai` command.
type Move struct {
	// Verb is the command, without `/ai `.
	Verb string
	To   State
}

// Verbs of the move commands.
const (
	VerbStart     = "start"
	VerbDesign    = "design"
	VerbUX        = "ux"
	VerbRefine    = "refine"
	VerbReproduce = "reproduce"
	VerbApprove   = "approve"
	VerbBack      = "back"
)

// moveVerbs names, by the ids of the states it joins, the command that makes each human move that
// has one. It is the one place that maps transitions to commands; the skip moves and the moves into
// or out of Split have none.
var moveVerbs = map[[2]string]string{
	{"todo", "in-progress"}:        VerbStart,
	{"refinement", "architecture"}: VerbDesign,
	{"todo", "architecture"}:       VerbDesign,
	{"refinement", "ux"}:           VerbUX,
	{"todo", "ux"}:                 VerbUX,
	{"ux", "refinement"}:           VerbRefine,
	{"ux", "architecture"}:         VerbDesign,
	{"architecture", "ux"}:         VerbUX,
	{"todo", "refinement"}:         VerbRefine,
	{"architecture", "refinement"}: VerbRefine,
	{"triage", "reproduce"}:        VerbReproduce,
	{"confirm", "reproduce"}:       VerbReproduce,
	{"confirm", "in-progress"}:     VerbApprove,
	{"in-progress", "todo"}:        VerbBack,
	{"in-progress", "confirm"}:     VerbBack,
	{"reproduce", "triage"}:        VerbBack,
	{"backlog", "refinement"}:      VerbRefine,
	{"backlog", "architecture"}:    VerbDesign,
	{"todo", "backlog"}:            VerbBack,
}

// MoveCommands lists the moves a human may make from a state with a command, in the workflow's
// order. A move the workflow does not let the human actor make is not listed, whatever its name.
func (w Workflow) MoveCommands(from State) []Move {
	var out []Move
	for _, to := range w.HumanMoves(from) {
		if verb, ok := moveVerbs[[2]string{from.ID, to.ID}]; ok {
			out = append(out, Move{Verb: verb, To: to})
		}
	}
	return out
}

// MoveFor finds the move a command makes from a state.
func (w Workflow) MoveFor(from State, verb string) (Move, bool) {
	for _, m := range w.MoveCommands(from) {
		if m.Verb == verb {
			return m, true
		}
	}
	return Move{}, false
}

// MovesInto reports whether a command moves tickets of this workflow into the state, from some
// other state: a ticket already there has nothing left to do for it.
func (w Workflow) MovesInto(verb string, to State) bool {
	for pair, v := range moveVerbs {
		if v == verb && pair[1] == to.ID && w.Allows(pair[0], pair[1], ActorHuman) {
			return true
		}
	}
	return false
}

// Agents returns the agents the workflow's states run.
func (w Workflow) Agents() []string {
	var out []string
	for _, s := range w.States {
		if s.OnEnter != nil {
			out = append(out, s.OnEnter.Agent)
		}
	}
	return out
}

// Transition is a move between two states and who may make it.
type Transition struct {
	From string
	To   string
	By   []string
}

// Workflow is one published version of a workflow.
type Workflow struct {
	Name        string
	Version     int
	Board       string
	ClosedState string
	// SplitState is where a ticket stays, open, once `/ai approve` has split it into parts; empty
	// when the workflow closes a split ticket instead.
	SplitState  string
	States      []State
	Transitions []Transition
}

// Ref returns the versioned reference of the workflow.
func (w Workflow) Ref() Ref { return Ref{Name: w.Name, Version: w.Version} }

// FirstState is the state a new ticket starts in.
func (w Workflow) FirstState() State { return w.States[0] }

// EntryState is the state a new ticket enters: with skip set (the `auto` involvement level), the state
// `/ai refine` moves the first state to when the first state starts no agent; else the first state.
func (w Workflow) EntryState(skip bool) State {
	first := w.FirstState()
	if skip && first.OnEnter == nil {
		if m, ok := w.MoveFor(first, VerbRefine); ok {
			return m.To
		}
	}
	return first
}

// StateByLabel finds the state carried by a status label.
func (w Workflow) StateByLabel(label string) (State, bool) {
	for _, s := range w.States {
		if s.Label == label {
			return s, true
		}
	}
	return State{}, false
}

// StateByColumn finds the state shown in a board column.
func (w Workflow) StateByColumn(column string) (State, bool) {
	for _, s := range w.States {
		if s.Column == column {
			return s, true
		}
	}
	return State{}, false
}

// StateByID finds a state by its id.
func (w Workflow) StateByID(id string) (State, bool) {
	for _, s := range w.States {
		if s.ID == id {
			return s, true
		}
	}
	return State{}, false
}

var (
	namePattern = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	byPattern   = regexp.MustCompile(`^(human|agent:[a-z][a-z0-9-]*|event:[a-z][a-z0-9_]*)$`)
)

// Validate checks the internal consistency of a workflow.
func (w Workflow) Validate() error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if !namePattern.MatchString(w.Name) {
		add("name %q must match %s", w.Name, namePattern)
	}
	if w.Version < 1 {
		add("version must be 1 or more, got %d", w.Version)
	}
	if strings.TrimSpace(w.Board) == "" {
		add("board is required")
	}
	if len(w.States) == 0 {
		add("at least one state is required")
	}
	ids, labels, columns := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for i, s := range w.States {
		if !namePattern.MatchString(s.ID) {
			add("state %d: id %q must match %s", i, s.ID, namePattern)
		}
		if ids[s.ID] {
			add("state %q: duplicate id", s.ID)
		}
		ids[s.ID] = true
		if !strings.HasPrefix(s.Label, StatusPrefix) || len(s.Label) == len(StatusPrefix) {
			add("state %q: label %q must start with %q", s.ID, s.Label, StatusPrefix)
		}
		if labels[s.Label] {
			add("state %q: duplicate label %q", s.ID, s.Label)
		}
		labels[s.Label] = true
		if strings.TrimSpace(s.Column) == "" {
			add("state %q: column is required", s.ID)
		}
		if columns[s.Column] {
			add("state %q: duplicate column %q", s.ID, s.Column)
		}
		columns[s.Column] = true
		if s.OnEnter != nil && !namePattern.MatchString(s.OnEnter.Agent) {
			add("state %q: on_enter agent %q must match %s", s.ID, s.OnEnter.Agent, namePattern)
		}
	}
	if !ids[w.ClosedState] {
		add("closed_state %q is not a state", w.ClosedState)
	}
	if w.SplitState != "" && !ids[w.SplitState] {
		add("split_state %q is not a state", w.SplitState)
	}
	if w.SplitState != "" && w.SplitState == w.ClosedState {
		add("split_state must not be the closed_state")
	}
	for i, t := range w.Transitions {
		if !ids[t.From] {
			add("transition %d: from %q is not a state", i, t.From)
		}
		if !ids[t.To] {
			add("transition %d: to %q is not a state", i, t.To)
		}
		if len(t.By) == 0 {
			add("transition %d: by is required", i)
		}
		for _, b := range t.By {
			if !byPattern.MatchString(b) {
				add("transition %d: by %q must be human, agent:<name> or event:<name>", i, b)
			}
		}
	}
	for _, e := range w.ambiguousEvents() {
		add("event %q leads out of state %q to more than one state (%s)", e.event, e.from, strings.Join(e.targets, ", "))
	}
	if len(errs) > 0 {
		return fmt.Errorf("workflow %s: %w", w.Ref(), errors.Join(errs...))
	}
	return nil
}

// ambiguousEvent is an event that leads out of one state to several targets.
type ambiguousEvent struct {
	from, event string
	targets     []string
}

// ambiguousEvents lists the events that lead out of one state to more than one target, in the order
// of the transitions: the engine takes the first target of an event (eventTarget), so a second one
// would be silently ignored. The one exception is auto_approved with two targets, one of them the
// state's design_required target: the engine picks between them by the design verdict.
func (w Workflow) ambiguousEvents() []ambiguousEvent {
	type key struct{ from, event string }
	var order []key
	targets := map[key][]string{}
	for _, t := range w.Transitions {
		for _, b := range t.By {
			event, ok := strings.CutPrefix(b, "event:")
			if !ok {
				continue
			}
			k := key{t.From, event}
			if _, seen := targets[k]; !seen {
				order = append(order, k)
			}
			if !slices.Contains(targets[k], t.To) {
				targets[k] = append(targets[k], t.To)
			}
		}
	}
	var out []ambiguousEvent
	for _, k := range order {
		to := targets[k]
		if len(to) < 2 {
			continue
		}
		if k.event == EventAutoApproved && w.verdictsSelect(State{ID: k.from}, to) {
			continue
		}
		out = append(out, ambiguousEvent{from: k.from, event: k.event, targets: to})
	}
	return out
}

// verdictsSelect tells whether the engine can pick one of the targets by the refiner's verdicts: each
// but one is the design_required or the ux_required target of from.
func (w Workflow) verdictsSelect(from State, targets []string) bool {
	unselected := 0
	design, gated := w.DesignRequiredTarget(from)
	ux, hasUX := w.UXRequiredTarget(from)
	for _, to := range targets {
		isDesign, isUX := gated && to == design.ID, hasUX && to == ux.ID
		if !isDesign && !isUX {
			unselected++
		}
	}
	return (gated || hasUX) && unselected == 1
}

// Ref names one version of a workflow, written name@version.
type Ref struct {
	Name    string
	Version int
}

func (r Ref) String() string { return r.Name + "@" + strconv.Itoa(r.Version) }

// Label is the pinned workflow label of a ticket, for example workflow/feature@4.
func (r Ref) Label() string { return LabelPrefix + r.String() }

// ParseRef parses "name@version".
func ParseRef(s string) (Ref, error) {
	name, version, ok := strings.Cut(s, "@")
	if !ok || !namePattern.MatchString(name) {
		return Ref{}, fmt.Errorf("%w: %q", ErrInvalidRef, s)
	}
	v, err := strconv.Atoi(version)
	if err != nil || v < 1 {
		return Ref{}, fmt.Errorf("%w: %q", ErrInvalidRef, s)
	}
	return Ref{Name: name, Version: v}, nil
}

// ParseLabel reads a workflow label. It returns the workflow name and, when the label is pinned,
// its version (0 for a bare label such as workflow/bug set by an issue template).
func ParseLabel(label string) (name string, version int, ok bool) {
	rest, found := strings.CutPrefix(label, LabelPrefix)
	if !found {
		return "", 0, false
	}
	if !strings.Contains(rest, "@") {
		if !namePattern.MatchString(rest) {
			return "", 0, false
		}
		return rest, 0, true
	}
	ref, err := ParseRef(rest)
	if err != nil {
		return "", 0, false
	}
	return ref.Name, ref.Version, true
}

// BareLabel is the unpinned label an issue template sets, for example workflow/bug.
func BareLabel(name string) string { return LabelPrefix + name }
