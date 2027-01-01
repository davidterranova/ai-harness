package dispatch

import (
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflowfile"
)

// startsForPull tells whether the platform would start the workflow for a push to a pull request from
// branch head into branch base (#694, TD-5 of #688): it tells a head with no CI at all from one whose CI
// has not reported yet. A doubt always counts as "it starts": a wrong yes leaves a merge to a person, a
// wrong no would merge untested code. A file, or an `on` key, that cannot be read is an error (EC-5).
func startsForPull(w forge.WorkflowFile, head, base string) (bool, error) {
	start, err := workflowfile.StartsForPull(w.Content, head, base)
	if err != nil {
		return false, fmt.Errorf("read the triggers of the workflow %s: %w", w.Name, err)
	}
	return start.Answer != workflowfile.No, nil
}
