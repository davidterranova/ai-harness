package advise

import (
	"fmt"
	"slices"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflowfile"
)

// since says from which release on something is written: the last release that does not write it. Empty
// means every release that is compared.
type since string

// in tells whether the release writes it.
func (s since) in(release version.Parsed) bool {
	last, ok := version.Parse(string(s))
	return !ok || release.Compare(last) > 0
}

// writtenFile is a workflow file that onboarding and the upgrade generate.
type writtenFile struct {
	// name is the file's name without its extension.
	name   string
	after  since
	events []writtenEvent
	jobs   []writtenJob
}

// writtenEvent is an event the file listens to, with its activity types; without any, the event alone
// counts.
type writtenEvent struct {
	name  string
	types []string
	after since
}

// writtenJob is a job of the file: the agents job, or a light one.
type writtenJob struct {
	id    string
	agent bool
	after since
}

// oldestCompared is the first release whose generated files this table describes.
const oldestCompared = "v0.15.0"

// written is what each release from oldestCompared on writes. A release has only its own templates, so
// this table is the one place that says from which release on an event is expected: a new event or job of a
// template of internal/onboard needs its row here, and a test fails until it has one. The workflow_run
// trigger is not in it, as it follows ci_workflows.
var written = []writtenFile{
	{
		name: harnessFile,
		events: []writtenEvent{
			{name: "issues", types: []string{"opened", "reopened", "closed", "labeled", "unlabeled"}},
			{name: "pull_request", types: []string{"closed"}},
			{name: "push"},
			{name: "schedule"},
			{name: "workflow_dispatch"},
		},
		jobs: []writtenJob{{id: "board-sync"}},
	},
	{
		name: agentsFile,
		events: []writtenEvent{
			{name: "issue_comment", types: []string{"created"}},
			{name: "issues", types: []string{"opened", "reopened", "closed", "labeled", "unlabeled"}},
			{name: "pull_request_target", types: []string{"closed"}},
			{name: "pull_request_review", types: []string{"submitted"}},
			{name: "pull_request_review_comment", types: []string{"created"}},
		},
		jobs: []writtenJob{{id: "plan", after: onboard.LastWithoutPlan}, {id: "dispatch", agent: true}},
	},
	{
		name:   upgradeFile,
		after:  onboard.LastWithoutProposals,
		events: []writtenEvent{{name: "schedule"}, {name: "workflow_dispatch"}},
		jobs:   []writtenJob{{id: "propose"}},
	},
}

// generatedDocs is the section about the upgrade that writes the generated files again.
const generatedDocs = "docs/onboarding.md#by-hand"

// comparedRelease is the installed release, when the generated files can be compared with what it writes, else
// the reasons why not.
func (w workflowSet) comparedRelease() (version.Parsed, []string) {
	if w.unlisted != "" {
		return version.Parsed{}, []string{w.unlisted}
	}
	values := w.releases()
	switch len(values) {
	case 0:
		reasons := []string{fmt.Sprintf("the installed release is not known: no generated workflow that could be read in %s gives it (%s)", w.dirText(), onboard.VersionEnv)}
		for _, f := range w.files {
			if f.doubt != "" && f.generated() {
				reasons = append(reasons, f.doubt)
			} else if _, err := workflowfile.Jobs(string(f.content)); err != nil && f.generated() {
				reasons = append(reasons, sectionDoubt("jobs", f.path, err))
			}
		}
		return version.Parsed{}, reasons
	case 1:
	default:
		return version.Parsed{}, []string{"the installed release is not known: the generated workflows give different ones: " + labelText(values)}
	}
	installed, ok := w.installed()
	if !ok {
		return version.Parsed{}, []string{fmt.Sprintf("the installed release is not known: %s is not a release", printable(values[0]))}
	}
	if oldest, _ := version.Parse(oldestCompared); installed.Compare(oldest) < 0 {
		return version.Parsed{}, []string{fmt.Sprintf("the installed release %s is older than %s, the first one whose files are compared", values[0], oldestCompared)}
	}
	if own, _ := version.Parse(version.Version); installed.Compare(own) > 0 {
		return version.Parsed{}, []string{fmt.Sprintf("the installed release %s is newer than this command, which is of %s: use the harness binary of %s or a later one", values[0], version.Version, values[0])}
	}
	return installed, nil
}

// dirText names the workflow directory in use.
func (w workflowSet) dirText() string {
	if w.dir == "" {
		return "the workflow directory"
	}
	return w.dir
}

// find is the generated file of the name. When both extensions are there, it is the one that the harness
// writes.
func (w workflowSet) find(name string) (workflowFile, bool) {
	var found workflowFile
	for _, f := range w.files {
		if f.is(name) && (found.path == "" || f.name == name+generatedExt) {
			found = f
		}
	}
	return found, found.path != ""
}

// generatedExt is the extension of the files that the harness writes.
const generatedExt = ".yaml"

// harnessEventMissing reports the events and activity types that the installed release writes into a
// generated workflow, and that the file does not listen to.
func harnessEventMissing(s setup) outcome {
	installed, reasons := s.workflows.comparedRelease()
	if len(reasons) > 0 {
		return outcome{reasons: reasons}
	}
	var missing, doubts []string
	for _, want := range written {
		if !want.after.in(installed) {
			continue
		}
		f, ok := s.workflows.find(want.name)
		if !ok {
			missing = append(missing, fmt.Sprintf("the file %s/%s%s is missing", s.workflows.dirText(), want.name, generatedExt))
			continue
		}
		if f.doubt != "" {
			doubts = append(doubts, f.doubt)
			continue
		}
		events, err := workflowfile.Events(string(f.content))
		if err != nil {
			doubts = append(doubts, sectionDoubt("triggers", f.path, err))
			continue
		}
		lacks, unsure := missingEvents(want, installed, events)
		if len(lacks) > 0 {
			missing = append(missing, fmt.Sprintf("%s does not listen to %s", printable(f.path), strings.Join(lacks, ", ")))
		}
		for _, u := range unsure {
			doubts = append(doubts, fmt.Sprintf("whether %s listens to %s", printable(f.path), u))
		}
	}
	if len(missing) == 0 {
		return outcome{reasons: doubts}
	}
	return outcome{improvement: s.upgradeFirst(s.keysRelease(), Improvement{
		Found: fmt.Sprintf("the generated workflows lack what %s writes: %s%s", installed, strings.Join(missing, "; "), notCompared(doubts)),
		Why: "The platform starts no run for an event that the workflow does not listen to. What the harness does on that event then comes late, with the next scheduled run, or never. " +
			"A missing file does none of its work.",
		Action:  "Run `harness upgrade`, which writes these files again, and merge its pull request. It overwrites any edit made by hand in them: restore there what you want to keep.",
		DocsURL: docsURL(generatedDocs),
	})}
}

// missingEvents are the events and types of the file that a release writes and that events lack, and those
// that are not certain, each with its cause.
func missingEvents(want writtenFile, installed version.Parsed, events map[string]workflowfile.Event) (lacks, unsure []string) {
	for _, e := range want.events {
		if !e.after.in(installed) {
			continue
		}
		event, ok := events[e.name]
		if !ok {
			lacks = append(lacks, "the event "+e.name)
			continue
		}
		var types []string
		for _, activity := range e.types {
			switch start := event.Listens(activity); start.Answer {
			case workflowfile.No:
				types = append(types, activity)
			case workflowfile.Maybe:
				for _, d := range start.Doubts {
					unsure = append(unsure, fmt.Sprintf("the type %s of %s is not known: its filter %s.%s (%s) cannot be evaluated", activity, e.name, d.Event, d.Filter, labelText(d.Patterns)))
				}
			}
		}
		switch len(types) {
		case 0:
		case 1:
			lacks = append(lacks, fmt.Sprintf("the type %s of %s", types[0], e.name))
		default:
			lacks = append(lacks, fmt.Sprintf("the types %s of %s", strings.Join(types, ", "), e.name))
		}
	}
	return lacks, unsure
}

// notCompared ends what was found with what could not be compared.
func notCompared(doubts []string) string {
	if len(doubts) == 0 {
		return ""
	}
	return ". Not compared: " + strings.Join(doubts, "; ")
}

// runTrigger is the workflow_run trigger of harness.yaml: the names it holds, and whether there is one. A
// file that cannot be read gives a doubt, and a missing one nothing.
func (w workflowSet) runTrigger() (names []string, present bool, doubt string) {
	f, ok := w.find(harnessFile)
	if !ok {
		return nil, false, ""
	}
	if f.doubt != "" {
		return nil, false, f.doubt
	}
	events, err := workflowfile.Events(string(f.content))
	if err != nil {
		return nil, false, sectionDoubt("triggers", f.path, err)
	}
	e, present := events[workflowfile.EventWorkflowRun]
	return e.Workflows, present, ""
}

// sameSet tells whether two lists hold the same values, in any order.
func sameSet(a, b []string) bool {
	in := func(list []string) func(string) bool {
		return func(v string) bool { return !slices.Contains(list, v) }
	}
	return !slices.ContainsFunc(a, in(b)) && !slices.ContainsFunc(b, in(a))
}
