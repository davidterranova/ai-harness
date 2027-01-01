package advise

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflowfile"
)

// The keys of project.yaml whose values the generated workflows copy.
const (
	keyCIWorkflows = "ci_workflows"
	keyTimeout     = "runners.agent.timeout"
)

// difference is a value of a generated workflow that is not the one project.yaml asks for.
type difference struct {
	// text says what the file has and what project.yaml asks for.
	text string
	// key is the key of project.yaml that holds the value; empty when the file has no value to keep.
	key string
	// held says that project.yaml can hold the value of the file.
	held bool
}

// comparison collects the differences of the generated workflows, and what could not be compared.
type comparison struct {
	differences []difference
	doubts      []string
}

// generatedFilesOutdated reports the values of the generated workflows that differ from project.yaml, and
// the keys of project.yaml that the installed release refuses.
func generatedFilesOutdated(s setup) outcome {
	installed, reasons := s.workflows.comparedRelease()
	if s.projectDoubt != "" {
		reasons = slices.Concat([]string{s.projectDoubt}, reasons)
	}
	if len(reasons) > 0 {
		return outcome{reasons: reasons}
	}
	var c comparison
	refused := refusedKeys(s.project, installed)
	c.compareTrigger(s, slices.Contains(refused, keyCIWorkflows))
	for _, want := range written {
		if f, ok := s.workflows.find(want.name); ok && want.after.in(installed) {
			c.compareJobs(f, want, s.project, installed)
		}
	}

	var found []string
	if len(refused) > 0 {
		found = append(found, fmt.Sprintf("%s sets %s, which the installed release %s refuses", ProjectFile, strings.Join(refused, " and "), installed))
	}
	for _, d := range c.differences {
		found = append(found, d.text)
	}
	if len(found) == 0 {
		return outcome{reasons: c.doubts}
	}
	why := "The jobs run with the values of the generated workflows, so a change of " + ProjectFile + " has no effect until these files are written again, and the next upgrade overwrites a value set in them by hand."
	if len(refused) > 0 {
		why = "A release that refuses a key of " + ProjectFile + " fails every harness job of the repository. " + why
	}
	i := Improvement{
		Found:   strings.Join(found, "; ") + notCompared(c.doubts),
		Why:     why,
		DocsURL: docsURL(generatedDocs),
	}
	release := s.keysRelease()
	if c.holds(keyCIWorkflows) {
		release = onboard.FirstWithCIWorkflows // its action may set the key
	}
	if !s.needsUpgrade(release) {
		i.Action = c.action()
		return outcome{improvement: &i}
	}
	i.MinRelease = release
	i.Action = c.actionInUpgrade(release)
	return outcome{improvement: &i}
}

// refusedKeys are the keys that project.yaml sets and that the release refuses.
func refusedKeys(p project.Config, release version.Parsed) []string {
	var out []string
	if len(p.CIWorkflows) > 0 && !since(onboard.LastWithoutCIWorkflows).in(release) {
		out = append(out, keyCIWorkflows)
	}
	if p.Runners.Agent.Timeout != 0 && !since(onboard.LastWithoutTimeout).in(release) {
		out = append(out, keyTimeout)
	}
	return out
}

// compareTrigger compares the names of the workflow_run trigger with ci_workflows. refused says that the
// installed release refuses the key, and so cannot have written the trigger.
func (c *comparison) compareTrigger(s setup, refused bool) {
	f, ok := s.workflows.find(harnessFile)
	if !ok {
		return
	}
	names, present, doubt := s.workflows.runTrigger()
	want := s.project.CIWorkflows
	switch {
	case doubt != "":
		c.doubts = append(c.doubts, doubt)
	case !present && len(want) > 0 && !refused:
		c.differences = append(c.differences, difference{
			text: fmt.Sprintf("%s has no workflow_run trigger, but %s asks for one on %s", printable(f.path), keyCIWorkflows, labelText(want))})
	case !present, len(want) > 0 && sameSet(names, want):
	case len(want) == 0 && ciWorkflowsUnset(s).improvement != nil: // which mentions the trigger
	default:
		held := len(names) > 0 && !slices.ContainsFunc(names, func(n string) bool { return project.CheckCIWorkflowName(n) != nil })
		asked := "asks for " + labelText(want)
		if len(want) == 0 {
			asked = "is not set, which asks for no trigger"
		}
		c.differences = append(c.differences, difference{
			text: fmt.Sprintf("the workflow_run trigger of %s names %s, but %s %s", printable(f.path), orNone(labelText(names), "no workflow"), keyCIWorkflows, asked),
			key:  keyCIWorkflows, held: held})
	}
}

// compareJobs compares the jobs of a generated file with the runners of project.yaml.
func (c *comparison) compareJobs(f workflowFile, want writtenFile, p project.Config, installed version.Parsed) {
	if f.doubt != "" {
		if !slices.Contains(c.doubts, f.doubt) {
			c.doubts = append(c.doubts, f.doubt)
		}
		return
	}
	jobs, err := workflowfile.Jobs(string(f.content))
	if err != nil {
		c.doubts = append(c.doubts, sectionDoubt("jobs", f.path, err))
		return
	}
	for _, w := range want.jobs {
		if !w.after.in(installed) {
			continue
		}
		job, ok := jobs[w.id]
		if !ok {
			c.differences = append(c.differences, difference{text: fmt.Sprintf("%s has no job %s, which %s writes", printable(f.path), w.id, installed)})
			continue
		}
		of := fmt.Sprintf("of the job %s in %s", w.id, printable(f.path))
		if !w.agent {
			c.compareRunner(of, "runners.sync", job, p.Runners.Sync, p.SyncRunner())
			continue
		}
		c.compareRunner(of, "runners.agent", job, p.Runners.Agent, p.AgentRunner())
		if since(onboard.LastWithoutTimeout).in(installed) {
			c.compareTimeout(of, job, p)
		}
	}
}

// compareRunner compares the labels, as sets, and the container image of a job with a runner of
// project.yaml: set as written there, and want with the defaults applied.
func (c *comparison) compareRunner(of, key string, job workflowfile.Job, set, want project.Runner) {
	labels, err := job.RunsOn()
	if err != nil || !sameSet(labels, want.RunsOn) {
		has := labelText(labels)
		if err != nil {
			has = printable(job.Written(workflowfile.KeyRunsOn))
		}
		c.differences = append(c.differences, difference{
			text: fmt.Sprintf("runs-on %s is %s, but %s asks for %s", of, orNone(has, "not set"), key, runnerText(set, want.RunsOn)),
			key:  key + ".runs_on",
			held: err == nil && len(labels) > 0 && holdable(project.Runner{RunsOn: labels}, labels...)})
	}
	image, _, err := job.Container()
	if err != nil || image != want.Container {
		has := printable(image)
		if err != nil {
			has = printable(job.Written(workflowfile.KeyContainer))
		}
		c.differences = append(c.differences, difference{
			text: fmt.Sprintf("the container image %s is %s, but %s asks for %s", of, orNone(has, "not set"), key, orNone(printable(want.Container), "no container")),
			key:  key + ".container",
			held: err == nil && holdable(project.Runner{Container: image}, image)})
	}
}

// compareTimeout compares the time limit of the agents job with the one in force.
func (c *comparison) compareTimeout(of string, job workflowfile.Job, p project.Config) {
	want := int(p.AgentJobTimeout() / time.Minute)
	minutes, err := job.TimeoutMinutes()
	if err == nil && minutes == want {
		return
	}
	asked := fmt.Sprintf("%d minutes", want)
	if p.Runners.Agent.Timeout == 0 {
		asked += ", the default"
	}
	has := printable(job.Written(workflowfile.KeyTimeout))
	if err == nil && has != "" {
		has = fmt.Sprintf("%d minutes", minutes)
	}
	c.differences = append(c.differences, difference{
		text: fmt.Sprintf("the time limit %s is %s, but %s asks for %s", of, orNone(has, "not set"), keyTimeout, asked),
		key:  keyTimeout,
		held: err == nil && minutes > 0 && holdable(project.Runner{Timeout: time.Duration(minutes) * time.Minute})})
}

// holdable tells whether project.yaml can hold a runner with these values of a workflow file: it refuses
// some, and it would copy an expression without the platform having evaluated it.
func holdable(r project.Runner, values ...string) bool {
	return project.Runners{Agent: r}.Validate() == nil &&
		!slices.ContainsFunc(values, func(v string) bool { return strings.Contains(v, "${{") })
}

// orNone is the text, or what stands for an empty one.
func orNone(text, none string) string {
	if text == "" {
		return none
	}
	return text
}

// holds tells whether the value of the file for the key is one that project.yaml can hold.
func (c comparison) holds(key string) bool {
	return slices.Contains(c.keys(true), key)
}

// keys are the keys of project.yaml, each once, whose value in a file it can hold, or cannot.
func (c comparison) keys(held bool) []string {
	var out []string
	for _, d := range c.differences {
		if d.key != "" && d.held == held && !slices.Contains(out, d.key) {
			out = append(out, d.key)
		}
	}
	return out
}

// action says how to make the files and project.yaml agree at the installed release.
func (c comparison) action() string {
	steps := c.notHeld()
	run := "Run"
	if keys := c.keys(true); len(keys) > 0 {
		steps = append(steps, fmt.Sprintf("When the value in the file is the wanted one, first set it in %s (%s; leave a key out for a value that is not set).", ProjectFile, strings.Join(keys, ", ")))
		run = "Then run"
	}
	return strings.Join(append(steps, run+" `harness upgrade`, which overwrites these files with the values of "+ProjectFile+", and merge its pull request."), " ")
}

// actionInUpgrade says the same when the upgrade to a release comes first: what an older release refuses
// must not be in project.yaml before, so a wanted value goes into both files in the upgrade pull request.
func (c comparison) actionInUpgrade(release string) string {
	steps := []string{fmt.Sprintf("First upgrade the harness to %s or later, with `harness upgrade` of that release: an older one refuses a key that this needs. The upgrade overwrites the generated files with the values of %s.", release, ProjectFile)}
	if keys := c.keys(true); len(keys) > 0 {
		steps = append(steps, fmt.Sprintf("When the value in the file is the wanted one, set it in %s (%s; leave a key out for a value that is not set) and in the generated file, in the upgrade pull request, before merging it.", ProjectFile, strings.Join(keys, ", ")))
	}
	return strings.Join(append(steps, c.notHeld()...), " ")
}

// notHeld warns about the values of the files that project.yaml cannot hold.
func (c comparison) notHeld() []string {
	keys := c.keys(false)
	if len(keys) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("%s cannot hold the value that the file has for %s: check that the one it asks for is wanted.", ProjectFile, strings.Join(keys, ", "))}
}
