package advise

import (
	"fmt"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
)

// keysRelease is the release that `harness upgrade` needs because of a key of project.yaml that an older
// one refuses; empty when project.yaml holds no such key.
func (s setup) keysRelease() string {
	switch {
	case len(s.project.CIWorkflows) > 0:
		return onboard.FirstWithCIWorkflows // the later of the two
	case s.project.Runners.Agent.Timeout != 0:
		return onboard.FirstWithTimeout
	}
	return ""
}

// needsUpgrade tells whether the installed release is older than the one needed (none when empty), or
// cannot be told.
func (s setup) needsUpgrade(release string) bool {
	need, ok := version.Parse(release)
	if !ok {
		return false
	}
	installed, known := s.workflows.installed()
	return !known || installed.Compare(need) < 0
}

// upgradeFirst makes an improvement that needs a release (none when empty) start with the upgrade to it,
// when the installed release is older or cannot be told.
func (s setup) upgradeFirst(release string, i Improvement) *Improvement {
	if !s.needsUpgrade(release) {
		return &i
	}
	i.MinRelease = release
	i.Action = fmt.Sprintf("First upgrade the harness to %s or later, and merge that upgrade, before any change of %s: an older release refuses a key that this needs. %s", release, ProjectFile, i.Action)
	return &i
}
