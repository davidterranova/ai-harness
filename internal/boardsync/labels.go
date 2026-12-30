package boardsync

import (
	"context"
	"maps"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/nextactions"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const (
	colorStatus   = "#1d76db"
	colorWorkflow = "#5319e7"
	colorAgent    = "#fbca04"
	colorFailed   = "#d73a4a"
	colorIgnore   = "#cccccc"
)

// IgnoreLabel keeps an issue out of the harness: no workflow, no board, no agent. The weekly
// digest issue and the issue of a refused upgrade carry it; people can use it for issues that are not
// tickets.
const IgnoreLabel = "harness/ignore"

var ignoreSpec = forge.LabelSpec{Name: IgnoreLabel, Color: colorIgnore, Description: "Not a ticket: the harness leaves this issue alone"}

// LabelStore is what EnsureIgnoreLabel needs of a forge.
type LabelStore interface {
	ListLabels(ctx context.Context) ([]forge.Label, error)
	EnsureLabel(ctx context.Context, spec forge.LabelSpec) (forge.Label, error)
}

// EnsureIgnoreLabel creates IgnoreLabel when it is missing, and leaves an existing one as it is.
func EnsureIgnoreLabel(ctx context.Context, f LabelStore) error {
	labels, err := f.ListLabels(ctx)
	if err != nil {
		return err
	}
	for _, l := range labels {
		if l.Name == IgnoreLabel {
			return nil
		}
	}
	_, err = f.EnsureLabel(ctx, ignoreSpec)
	return err
}

// agentLabels are the agent-state labels (D2): one exclusive scope (workflow.ExclusiveScopes).
var agentLabels = []forge.LabelSpec{
	{Name: "ai/queued", Color: colorAgent, Description: "An agent run is due and waits for a runner"},
	{Name: "ai/working", Color: colorAgent, Description: "An agent is working on this ticket"},
	{Name: "ai/needs-input", Color: colorAgent, Description: "An agent is waiting for an answer"},
	{Name: "ai/failed", Color: colorFailed, Description: "The last agent run failed"},
	{Name: "ai/paused", Color: colorAgent, Description: "Agents are paused on this ticket"},
	{Name: "ai/deferred", Color: colorAgent, Description: "An agent run waits for the usage limit to reset"},
}

// LabelSpecs lists every label the harness manages in a repository: the status labels of every
// version up to the enabled one of every enabled workflow, the pinned and bare workflow labels, and
// the agent labels, needs/you and harness/ignore. A version above the enabled one adds no label.
func LabelSpecs(cat workflow.Catalog, proj project.Config) []forge.LabelSpec {
	var out []forge.LabelSpec
	seen := map[string]bool{}
	add := func(l forge.LabelSpec) {
		if !seen[l.Name] {
			seen[l.Name] = true
			out = append(out, l)
		}
	}
	// Status labels can be shared by several columns of several workflows: collect the uses first.
	var statusOrder []string
	uses := map[string][]statusUse{}
	for _, name := range proj.EnabledNames() {
		add(forge.LabelSpec{Name: workflow.BareLabel(name), Color: colorWorkflow, Description: "Workflow " + name + " (the harness pins the version)"})
		for _, w := range cat.Versions(name) {
			if w.Version > proj.Enabled[name] {
				continue // a newer version brings its labels once it is enabled (NFR-4)
			}
			add(forge.LabelSpec{Name: w.Ref().Label(), Color: colorWorkflow, Description: "Workflow " + w.Ref().String()})
			for _, s := range w.States {
				if _, ok := uses[s.Label]; !ok {
					statusOrder = append(statusOrder, s.Label)
				}
				u := statusUse{column: s.Column, workflow: name}
				if !containsUse(uses[s.Label], u) {
					uses[s.Label] = append(uses[s.Label], u)
				}
			}
		}
	}
	for _, label := range statusOrder {
		add(forge.LabelSpec{Name: label, Color: colorStatus, Description: statusDescription(uses[label])})
	}
	for _, l := range agentLabels {
		add(l)
	}
	add(nextactions.NeedsYouSpec)
	add(ignoreSpec)
	return out
}

// versionLabelSpecs lists the labels a ticket on one workflow version needs, its pinned label and the
// status label of each of its states, as LabelSpecs would define them if the project enabled that
// version. It lists none for a version the catalog lacks.
func versionLabelSpecs(cat workflow.Catalog, proj project.Config, ref workflow.Ref) []forge.LabelSpec {
	w, ok := cat.Get(ref)
	if !ok {
		return nil
	}
	enabled := maps.Clone(proj.Enabled)
	if enabled == nil {
		enabled = map[string]int{}
	}
	enabled[ref.Name] = max(enabled[ref.Name], ref.Version)
	proj.Enabled = enabled
	var out []forge.LabelSpec
	for _, spec := range LabelSpecs(cat, proj) {
		if _, status := w.StateByLabel(spec.Name); status || spec.Name == ref.Label() {
			out = append(out, spec)
		}
	}
	return out
}

type statusUse struct{ column, workflow string }

func containsUse(list []statusUse, u statusUse) bool {
	for _, x := range list {
		if x == u {
			return true
		}
	}
	return false
}

// statusDescription names every column that uses a status label. A label used by one column reads
// "Status: In Progress"; a shared one names the workflows: "Status: In Progress (feature), Fix (bug)".
func statusDescription(uses []statusUse) string {
	if len(uses) == 1 {
		return "Status: " + uses[0].column
	}
	parts := make([]string, len(uses))
	for i, u := range uses {
		parts[i] = u.column + " (" + u.workflow + ")"
	}
	return "Status: " + strings.Join(parts, ", ")
}

// BoardSpec is a board and its columns, in order.
type BoardSpec struct {
	Title   string
	Columns []string
}

// BoardSpecs lists the boards of the enabled workflows. The versions up to the enabled one that
// share a board contribute their columns (D11): the enabled version's, in its order, then the
// columns only older versions have. So a column a new version adds in front (Refinement in
// feature@5) shows in front, and a repository that has not enabled that version yet does not get
// its columns.
func BoardSpecs(cat workflow.Catalog, proj project.Config) []BoardSpec {
	var out []BoardSpec
	index := map[string]int{}
	for _, name := range proj.EnabledNames() {
		versions := cat.Versions(name)
		for k := len(versions) - 1; k >= 0; k-- {
			w := versions[k]
			if w.Version > proj.Enabled[name] {
				continue
			}
			i, ok := index[w.Board]
			if !ok {
				i = len(out)
				index[w.Board] = i
				out = append(out, BoardSpec{Title: w.Board})
			}
			for _, s := range w.States {
				if !contains(out[i].Columns, s.Column) {
					out[i].Columns = append(out[i].Columns, s.Column)
				}
			}
		}
	}
	return out
}
