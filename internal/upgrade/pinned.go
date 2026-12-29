package upgrade

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// stranded is an open ticket pinned to a workflow version the target catalog does not have.
type stranded struct {
	Number int64
	Ref    workflow.Ref
}

// checkPinned refuses the upgrade when an open ticket of the repository is pinned to a workflow
// version the catalog lacks: after the upgrade, the engine would no longer know the ticket's
// workflow, and the ticket would stop moving (D10, N3). The catalog is the one of the engine
// running the upgrade; when the target tag is another release, the step says so.
func checkPinned(ctx context.Context, f forge.Issues, cat workflow.Catalog, repo string, opt Options, rep *Report) error {
	issues, err := f.ListIssues(ctx, forge.ListFilter{Open: true})
	if err != nil {
		rep.add("pinned versions", "failed", "cannot read the open tickets: %v", err)
		return fmt.Errorf("read the open tickets of %s: %w", repo, err)
	}
	found := map[workflow.Ref]bool{}
	var missing []stranded
	for _, is := range issues {
		for _, l := range is.Labels {
			name, v, ok := workflow.ParseLabel(l)
			if !ok || v <= 0 {
				continue
			}
			ref := workflow.Ref{Name: name, Version: v}
			found[ref] = true
			if _, ok := cat.Get(ref); !ok {
				missing = append(missing, stranded{Number: is.Number, Ref: ref})
			}
		}
	}
	note := ""
	if opt.EngineVersion != "" && strings.TrimSuffix(opt.Version, "-go") != opt.EngineVersion {
		note = fmt.Sprintf(" (checked against the catalog of engine %s, not of %s: run the engine of %s to be sure)", opt.EngineVersion, opt.Version, opt.Version)
	}
	if len(missing) == 0 {
		rep.add("pinned versions", "done", "every open ticket's workflow version is in the catalog: %s%s", refList(found), note)
		return nil
	}
	sort.Slice(missing, func(i, j int) bool { return missing[i].Number < missing[j].Number })
	lines := make([]string, len(missing))
	for i, m := range missing {
		lines[i] = fmt.Sprintf("%s#%d (%s)", repo, m.Number, m.Ref.Label())
	}
	rep.add("pinned versions", "failed", "%d open ticket(s) pinned to a version %s drops: %s%s", len(missing), opt.Version, strings.Join(lines, ", "), note)
	return &Refusal{CauseWorkflowVersion, fmt.Errorf("%s drops a workflow version that open tickets are pinned to%s:\n  %s\n"+
		"Finish or close them, or move each with `/ai migrate <workflow>@<version>` to a version %s keeps, then run the upgrade again",
		opt.Version, note, strings.Join(lines, "\n  "), opt.Version)}
}

// refList is the sorted versions found, or "none" when no open ticket is pinned.
func refList(refs map[workflow.Ref]bool) string {
	if len(refs) == 0 {
		return "no open ticket is pinned"
	}
	out := make([]string, 0, len(refs))
	for r := range refs {
		out = append(out, r.String())
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}
