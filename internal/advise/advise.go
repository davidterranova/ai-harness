// Package advise compares the setup of an onboarded repository with the documented one and lists the
// improvements available (`harness advise`, #800). It judges files the caller puts on the disk: it
// reaches no platform, starts no agent and writes nothing. A fact the caller did not give is never
// guessed: a check that depends on it is listed as not done, with the reason.
package advise

import (
	"io/fs"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
)

// The flags of `harness advise` that a reason or an error names.
const (
	FlagPlatform      = "platform"
	FlagDefaultBranch = "default-branch"
	FlagUnreadable    = "unreadable"
)

// Input is what the files do not tell.
type Input struct {
	// Platform is the kind of the repository's platform (forge.Kinds); empty when not given.
	Platform string
	// DefaultBranch is the repository's default branch; empty when not given.
	DefaultBranch string
	// Private says that the repository is private.
	Private bool
	// Unreadable are the paths that the caller could not read, as clean slash-separated paths relative to
	// the directory. A directory covers everything under it.
	Unreadable []string
}

// checks are the checks, in the order a result lists them.
var checks = []struct {
	id  ID
	run func(setup) outcome
}{
	{RunnersShared, runnersShared},
	{CIWorkflowsUnset, ciWorkflowsUnset},
	{CIWorkflowsUnknown, ciWorkflowsUnknown},
	{GeneratedFilesOutdated, generatedFilesOutdated},
	{HarnessEventMissing, harnessEventMissing},
}

// ownSetup explains the result for the repository of the harness itself.
const ownSetup = "This is the setup of ai-harness itself: its workflows are written by hand and run the runner image of its main branch, so no check applies."

// Run judges the setup in fsys, laid out as in the repository. It fails only when there is no setup to
// judge.
func Run(fsys fs.FS, in Input) (Result, error) {
	s, err := readSetup(fsys, in)
	if err != nil {
		return Result{}, err
	}
	// Both lists are always present in the JSON.
	r := Result{Improvements: []Improvement{}, Unchecked: []Unchecked{}}
	if s.workflows.runMainImage() {
		r.Note = ownSetup
	} else {
		for _, c := range checks {
			r.add(c.id, c.run(s))
		}
	}
	r.settle()
	return r, nil
}

// docsURL is the address of a page and section of this repository, at the release of this engine.
func docsURL(section string) string {
	return version.RepoURL + "/src/tag/" + version.Version + "/" + section
}
