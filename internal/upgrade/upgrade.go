// Package upgrade brings an onboarded repository to a newer harness release: it re-renders the
// generated files from the templates of this engine and opens one pull request, which a human reviews
// and merges, or the bot itself under `upgrades: auto` (merge.go). It keeps the repository's own settings in .ai-harness/project.yaml, except
// that the workflow versions onboarding once wrote there as numbers move to latest.
package upgrade

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/version"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// ProjectFile is the repository's own configuration, which an upgrade keeps.
const ProjectFile = ".ai-harness/project.yaml"

// BranchPrefix starts the name of the branch that carries an upgrade; the target tag follows.
const BranchPrefix = "harness/upgrade-"

// HarnessURL is the repository of the harness.
const HarnessURL = version.RepoURL

// IsHarness tells whether repo (owner/name) of the platform at serverURL is the harness's own
// repository: its address is HarnessURL, whatever the case and a trailing slash.
func IsHarness(serverURL, repo string) bool {
	return strings.EqualFold(strings.TrimRight(serverURL, "/")+"/"+strings.TrimRight(repo, "/"), HarnessURL)
}

// ReleaseNotesURL is where the release notes of the harness live.
const ReleaseNotesURL = HarnessURL + "/src/branch/main/docs/releases.md"

// Options are the choices of one upgrade.
type Options struct {
	Bot string
	// Version is the target release, for example v0.14.0.
	Version string
	// Sums reads the checksum of the target release, which the re-rendered workflows pin.
	Sums onboard.ReleaseSums
	// LatestWorkflows makes every enabled workflow follow its latest version, a pinned one too. An
	// upgrade from a release up to onboard.LastNumbered does it without being asked, once.
	LatestWorkflows bool
	// Propose is the run of the repository's own job: it opens nothing when project.yaml says
	// upgrades: off or when a person closed the pull request to Version without merging it, makes the
	// bot's own again when it went stale, and closes the bot's pull requests to older releases once the
	// one to Version is open. When project.yaml says upgrades: auto, it also merges that one, if nothing
	// holds it. No other run merges anything.
	Propose bool
	DryRun  bool
	// EngineVersion is the release of the engine running the upgrade, whose catalog is checked
	// against the repository's open tickets; empty skips the note when it differs from Version.
	EngineVersion string
	// Agents are the agents of the target harness: the model references of the repository's
	// project.yaml must resolve against its aliases. Nil skips the check.
	Agents *agent.Config
	// Harness is the harness directory of the target release, whose NotesFile gives the optional notes
	// the pull request lists, and the required ones that keep the bot from merging it. Without it, or
	// without the file, the pull request says they could not be listed, and the bot does not merge it.
	Harness fs.FS
}

// Raised is a workflow an upgrade moves from a version number to latest, To in the target release.
type Raised struct {
	Name     string
	From, To int
}

// Report is what an upgrade did.
type Report struct {
	Repo  forge.RepoInfo
	Steps []onboard.Step
	// PullURL is the upgrade pull request, opened now or already open.
	PullURL string
	// Opened is set when this run opened the pull request.
	Opened bool
	// Refused is why the repository's own job is blocked, and RefusedIssue the open issue that says so.
	Refused      *Refusal
	RefusedIssue int64
	// Outcome is how a run of the repository's own job ends when it is not refused.
	Outcome Outcome
}

func (r *Report) add(name, status, format string, args ...any) {
	r.Steps = append(r.Steps, onboard.Step{Name: name, Status: status, Detail: fmt.Sprintf(format, args...)})
}

// stop reports why there is no pull request to open. status is the outcome of the repository's own job.
func (r *Report) stop(opt Options, status, format string, args ...any) {
	r.add("upgrade", "ok", format, args...)
	if opt.Propose {
		r.Outcome = Outcome{status, fmt.Sprintf(format, args...)}
	}
}

// Run upgrades the repository the forge points at. A refusal is a *Refusal error; with Propose, it is
// reported in an open issue of the repository instead, and Run fails only when it cannot be.
func Run(ctx context.Context, f forge.Admin, cat workflow.Catalog, opt Options) (Report, error) {
	rep, err := run(ctx, f, cat, opt)
	var refused *Refusal
	if !opt.Propose || opt.DryRun || !errors.As(err, &refused) {
		return rep, err
	}
	number, did, reportErr := reportRefusal(ctx, f, refused, opt.Version)
	if reportErr != nil {
		return rep, fmt.Errorf("the upgrade is refused: %w\nand no issue could report it: %w", err, reportErr)
	}
	rep.Refused, rep.RefusedIssue = refused, number
	rep.add("upgrade", "blocked", "%s: reported in issue #%d (%s)", refused.Cause, number, did)
	return rep, nil
}

func run(ctx context.Context, f forge.Admin, cat workflow.Catalog, opt Options) (Report, error) {
	var rep Report
	if err := onboard.CheckVersion(opt.Version); err != nil {
		return rep, err
	}
	info, err := f.RepoInfo(ctx)
	if err != nil {
		return rep, fmt.Errorf("read the repository: %w", err)
	}
	rep.Repo = info
	base := info.DefaultBranch

	raw, err := readProjectFile(ctx, f, base)
	if err != nil {
		return rep, err
	}
	proj, err := project.Decode([]byte(raw))
	if err != nil {
		return rep, &Refusal{CauseProjectConfig, fmt.Errorf("%s: %w", ProjectFile, err)}
	}
	if opt.Propose {
		if stop, err := declined(ctx, f, proj, opt, &rep); stop || err != nil {
			return rep, err
		}
		if proj.UpgradesAuto && proj.UpgradesMinAge > 0 {
			if stop, err := newerWaits(ctx, f, proj.UpgradesMinAge, opt, &rep); stop || err != nil {
				return rep, err
			}
		}
	}
	if opt.Agents != nil {
		// An alias the target harness no longer has would fail every job of the repository after the
		// upgrade, so it stops the upgrade before any branch or pull request.
		if _, err := opt.Agents.ForRepo(proj.Repo()); err != nil {
			cause := CauseProjectConfig
			if errors.Is(err, agent.ErrUnknownModel) {
				cause = CauseModelAlias
			}
			return rep, &Refusal{cause, fmt.Errorf("%s: %w", ProjectFile, err)}
		}
	}

	// What the generated workflows say about how the repository runs now: a repository still in
	// image mode is moved to install mode, with its runners, in the same pull request.
	detected, err := Detect(ctx, f, base)
	if err != nil {
		return rep, err
	}
	current := detected.Version
	if err := checkNotDowngrade(current, opt.Version); err != nil {
		return rep, err
	}

	edited := raw
	var raises []Raised
	switch {
	case opt.LatestWorkflows && !onboard.ReadsLatest(opt.Version):
		return rep, fmt.Errorf("%s does not know latest in workflows.enabled: use --latest-workflows with a release after %s", opt.Version, onboard.LastNumbered)
	case opt.LatestWorkflows, onboard.ReadsLatest(opt.Version) && !onboard.ReadsLatest(strings.TrimSuffix(current, "-go")):
		if edited, raises, err = followLatest(raw, proj); err != nil {
			return rep, &Refusal{CauseProjectConfig, err}
		}
	}
	// Resolved once the numbers are gone, so a number the target release retired stops only a pin.
	if proj, err = decodeProject(edited, cat); err != nil {
		return rep, err
	}
	for i := range raises {
		raises[i].To = proj.Enabled[raises[i].Name]
	}
	sum, err := onboard.PinSums(ctx, opt.Sums, opt.Version)
	if err != nil {
		return rep, err
	}
	var migration []string
	if detected.ImageMode {
		runnersSet := HasRunners(raw, proj)
		m := PlanMigration(detected, proj.Claude.Auth, runnersSet)
		if edited, err = withMigration(edited, proj, m, runnersSet); err != nil {
			return rep, &Refusal{CauseProjectConfig, err}
		}
		migration = m.Notes
		status := "done"
		if opt.DryRun {
			status = "dry-run"
		}
		rep.add("install mode", status, "moved from the runner image %s to install mode of %s", current, opt.Version)
		for _, n := range m.Notes {
			rep.add("migration", status, "%s", n)
		}
	}
	carried, err := handOptions(f.Kind(), detected, proj)
	if err != nil {
		return rep, err
	}
	if carried != "" {
		if !onboard.Newer(opt.Version, onboard.LastWithoutOptions) {
			return rep, fmt.Errorf("the agent job's container has the options %q, added by hand, which an upgrade to %s would drop: upgrade to a release after %s, which keeps them in %s", carried, opt.Version, onboard.LastWithoutOptions, ProjectFile)
		}
		if edited, err = withOptions(edited, carried); err != nil {
			return rep, &Refusal{CauseProjectConfig, err}
		}
		status := "done"
		if opt.DryRun {
			status = "dry-run"
		}
		rep.add("container options", status, "kept %s as runners.agent.options of %s", carried, ProjectFile)
	}
	if edited != raw {
		// The workflows are rendered from the file as it will be written, so the two agree.
		if proj, err = decodeProject(edited, cat); err != nil {
			return rep, err
		}
	}
	ropt := onboard.Options{Bot: opt.Bot, Version: opt.Version, SumsSHA256: sum}

	files, err := onboard.Render(f, cat, proj, ropt, base)
	if err != nil {
		return rep, err
	}
	// The repository's project.yaml is its own; the template's one is never written.
	delete(files, ProjectFile)
	if edited != raw {
		files[ProjectFile] = edited
	}
	changed, err := changedFiles(ctx, f, base, files)
	if err != nil {
		return rep, err
	}
	if len(changed) == 0 {
		rep.stop(opt, OutcomeNothing, "already up to date: %s matches the %s templates", base, ropt.Version)
		return rep, nil
	}
	toWrite := map[string]string{}
	for _, p := range changed {
		toWrite[p] = files[p]
	}
	if err := checkPinned(ctx, f, cat, info.FullName, opt, &rep); err != nil {
		return rep, err
	}

	branch := BranchPrefix + opt.Version
	var withdrawn *forge.PullRequest
	if pr, err := f.FindPullRequest(ctx, branch); err == nil {
		check, again, err := reviewOpen(ctx, f, opt, pr, base, files, &rep)
		if err != nil {
			return rep, err
		}
		if !again {
			err := finish(ctx, f, opt, proj.UpgradesAuto, openProposal{pr: pr, check: check, base: base, current: current, files: files}, &rep)
			return rep, err
		}
		withdrawn = &pr
	} else if !errors.Is(err, forge.ErrNotFound) {
		return rep, fmt.Errorf("find the pull request of %s: %w", branch, err)
	}
	if opt.Propose {
		// Read as late as possible: the port cannot delete a branch on the condition of its head.
		why, err := keepBranch(ctx, f, branch, base, files, withdrawn)
		if err != nil {
			return rep, err
		}
		if why != "" {
			rep.stop(opt, OutcomeBlocked, "not proposed: the branch %s is left alone, %s; delete it to have %s proposed again", branch, why, opt.Version)
			return rep, nil
		}
	}

	if opt.DryRun {
		return dryRun(ctx, f, rep, base, branch, changed, raises)
	}
	if err := deleteLeftover(ctx, f, &rep, branch); err != nil {
		return rep, err
	}
	title := "ci: upgrade the ai-harness to " + opt.Version
	didChange, err := f.CommitFiles(ctx, base, branch, title, toWrite)
	if err != nil {
		return rep, fmt.Errorf("commit the upgrade to %s: %w", branch, err)
	}
	if !didChange {
		rep.stop(opt, OutcomeNothing, "already up to date: %s matches the %s templates", base, ropt.Version)
		return rep, nil
	}
	optional := optionalNotes(opt.Harness, current, opt.Version)
	whoMerges := ""
	if opt.Propose {
		whoMerges = choice(proj.UpgradesAuto)
	}
	text := body(current, ropt, changed, raises, latestLines(proj), migration, carried, optional, whoMerges)
	if opt.Propose {
		head, err := f.BranchHead(ctx, branch)
		if err != nil {
			return rep, fmt.Errorf("read the head of %s: %w", branch, err)
		}
		text += "\n\n" + headMarker(head)
	}
	pr, err := f.CreatePullRequest(ctx, forge.PullRequest{Head: branch, Base: base, Title: title, Body: text})
	if err != nil {
		return rep, fmt.Errorf("open the pull request: %w", err)
	}
	rep.PullURL, rep.Opened = pr.URL, true
	rep.add("upgrade pull request", "done", "%s", pr.URL)
	p := openProposal{pr: pr, opened: true, base: base, current: current, files: files}
	if proj.UpgradesAuto && opt.Propose {
		if p.check, err = checkProposal(ctx, f, pr, base, files); err != nil {
			return rep, err
		}
	}
	err = finish(ctx, f, opt, proj.UpgradesAuto, p, &rep)
	return rep, err
}

// finish ends a run whose pull request p is open. The repository's own job then closes the proposals of
// older releases and settles p.
func finish(ctx context.Context, f forge.Admin, opt Options, auto bool, p openProposal, rep *Report) error {
	if !opt.Propose {
		return nil
	}
	if err := supersede(ctx, f, opt, p.pr, rep); err != nil {
		return err
	}
	return settle(ctx, f, opt, auto, p, rep)
}

// reviewOpen looks at the open pull request of the target release and reports what it found, and whether
// to make it again. Only the repository's own job does: it then closes the pull request, whose branch
// the caller makes again from base. files is what the target release renders for the repository now.
func reviewOpen(ctx context.Context, f forge.Admin, opt Options, pr forge.PullRequest, base string, files map[string]string, rep *Report) (check proposalCheck, again bool, err error) {
	const step = "upgrade pull request"
	rep.PullURL = pr.URL
	if !opt.Propose {
		rep.add(step, "ok", "already open: %s", pr.URL)
		return check, false, nil
	}
	if check, err = checkProposal(ctx, f, pr, base, files); err != nil {
		return check, false, err
	}
	if check.state == proposalStale && opt.DryRun {
		rep.add("stale proposal", "dry-run", "would close %s to make it again from %s: %s", pr.URL, base, check.why)
		return check, true, nil
	}
	if check.state == proposalStale {
		done, err := withdraw(ctx, f, pr, check, base)
		if err != nil {
			return check, false, err
		}
		if done {
			rep.PullURL = ""
			rep.add("stale proposal", "done", "closed %s to make it again from %s: %s", pr.URL, base, check.why)
			return check, true, nil
		}
		check.state, check.why = proposalWaits, "its branch has just moved"
	}
	if !opt.DryRun {
		// A run that could not close it left its marker: a person's close must decline the release.
		retracted, err := retractReplaced(ctx, f, pr.Number)
		if err != nil {
			return check, false, err
		}
		if retracted {
			rep.add("stale proposal", "ok", "%s stays open after all: closing it declines %s", pr.URL, opt.Version)
		}
	}
	detail := "already open: " + pr.URL
	if check.why != "" {
		detail += ", left alone: " + check.why
	}
	rep.add(step, "ok", "%s", detail)
	return check, false, nil
}

// declined reports whether the repository wants no pull request to the release: its proposals are off,
// or its owner closed that pull request; one the system closed itself declines nothing. It also refuses
// early when the bot may not push workflows.
func declined(ctx context.Context, f forge.Admin, proj project.Config, opt Options, rep *Report) (bool, error) {
	if proj.UpgradesOff {
		rep.stop(opt, OutcomeNothing, "not proposed: %s says upgrades: off", ProjectFile)
		return true, nil
	}
	pr, err := f.FindClosedPullRequest(ctx, BranchPrefix+opt.Version)
	switch {
	case err == nil:
		replaced, err := replacedByBot(ctx, f, pr.Number)
		if err != nil {
			return false, err
		}
		if !replaced {
			rep.stop(opt, OutcomeNothing, "not proposed: %s was closed, which declines %s", pr.URL, opt.Version)
			return true, nil
		}
	case !errors.Is(err, forge.ErrNotFound):
		return false, fmt.Errorf("look for a declined upgrade to %s: %w", opt.Version, err)
	}
	can, err := f.CanPushWorkflows(ctx)
	switch {
	case errors.Is(err, forge.ErrUnsupported): // cannot tell: the commit will
	case err != nil:
		return false, fmt.Errorf("check that the bot may push workflow files: %w", err)
	case !can:
		return false, &Refusal{CauseWorkflowsPermission, fmt.Errorf("the bot may not change %s/workflows: grant it the Workflows permission (read and write), or set upgrades: off in %s", f.CIDir(), ProjectFile)}
	}
	return false, nil
}

// newerWaits reports whether the bot has an open proposal to a release newer than the target, which is
// the newest one that has reached the minimum age: the proposal was opened before the age was set, or
// before it was raised. It waits for its own age, and no second proposal is opened beside it.
func newerWaits(ctx context.Context, f forge.Admin, minAge time.Duration, opt Options, rep *Report) (bool, error) {
	open, err := botProposals(ctx, f)
	if err != nil {
		return false, err
	}
	for _, pr := range open {
		tag := strings.TrimPrefix(pr.Head, BranchPrefix)
		if onboard.Newer(tag, opt.Version) {
			rep.PullURL = pr.URL
			rep.stop(opt, OutcomeWaits, "%s moves the repository to %s, which waits to be %s old (upgrades_min_age); %s is not proposed beside it", pr.URL, tag, minAge, opt.Version)
			return true, nil
		}
	}
	return false, nil
}

// botProposals lists the open upgrade pull requests of the bot, to any release.
func botProposals(ctx context.Context, f forge.Admin) ([]forge.PullRequest, error) {
	bot, err := f.Login(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the bot's login: %w", err)
	}
	open, err := f.ListPullRequests(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the open pull requests: %w", err)
	}
	var own []forge.PullRequest
	for _, pr := range open {
		if strings.HasPrefix(pr.Head, BranchPrefix) && !pr.Fork && strings.EqualFold(pr.Author, bot) {
			own = append(own, pr)
		}
	}
	return own, nil
}

// supersede closes the bot's open pull requests to releases older than the one of pr, each with a
// comment that links pr. Their branches stay, with what a person may have pushed there.
func supersede(ctx context.Context, f forge.Admin, opt Options, pr forge.PullRequest, rep *Report) error {
	open, err := botProposals(ctx, f)
	if err != nil {
		return err
	}
	for _, old := range open {
		if !onboard.Newer(opt.Version, strings.TrimPrefix(old.Head, BranchPrefix)) {
			continue
		}
		if err := closeReplaced(ctx, f, old, fmt.Sprintf("Replaced by %s, which moves this repository to `%s`. The branch `%s` is kept.", pr.URL, opt.Version, old.Head)); err != nil {
			return err
		}
		rep.add("older proposal", "done", "closed %s", old.URL)
	}
	return nil
}

func dryRun(ctx context.Context, f forge.Admin, rep Report, base, branch string, changed []string, raises []Raised) (Report, error) {
	rep.add("files", "dry-run", "would change %s", strings.Join(changed, ", "))
	if len(raises) > 0 {
		rep.add("workflow versions", "dry-run", "would move %s", strings.Join(raisedLines(raises), ", "))
	}
	// A leftover branch holds the files of the default branch it was made from, so project.yaml
	// tells whether it exists.
	_, _, err := f.FileContent(ctx, branch, ProjectFile)
	switch {
	case err == nil:
		rep.add("branch "+branch, "dry-run", "would delete the leftover branch and create it again from %s", base)
	case errors.Is(err, forge.ErrNotFound):
		rep.add("branch "+branch, "dry-run", "would create it from %s", base)
	default:
		return rep, fmt.Errorf("look for the branch %s: %w", branch, err)
	}
	rep.add("upgrade pull request", "dry-run", "would open a pull request from %s to %s", branch, base)
	return rep, nil
}

// deleteLeftover removes the branch a failed run or a closed pull request left behind, so that the
// new pull request holds this upgrade only. A branch that is already gone is fine.
func deleteLeftover(ctx context.Context, f forge.Admin, rep *Report, branch string) error {
	err := f.DeleteBranch(ctx, branch)
	switch {
	case err == nil:
		rep.add("branch "+branch, "done", "deleted the leftover branch")
	case errors.Is(err, forge.ErrNotFound):
		rep.add("branch "+branch, "ok", "no leftover branch")
	default:
		return fmt.Errorf("delete the leftover branch %s: %w", branch, err)
	}
	return nil
}

// readProjectFile returns the text of the repository's project.yaml.
func readProjectFile(ctx context.Context, f forge.Admin, base string) (string, error) {
	raw, _, err := f.FileContent(ctx, base, ProjectFile)
	if errors.Is(err, forge.ErrNotFound) {
		return "", fmt.Errorf("%s is not on %s: this repository is not onboarded, run `harness onboard` first", ProjectFile, base)
	}
	if err != nil {
		return "", fmt.Errorf("read %s: %w", ProjectFile, err)
	}
	return raw, nil
}

// decodeProject parses, resolves and validates the text of a project.yaml. Its error is a *Refusal.
func decodeProject(raw string, cat workflow.Catalog) (project.Config, error) {
	proj, err := project.Decode([]byte(raw))
	if err != nil {
		return project.Config{}, &Refusal{CauseProjectConfig, fmt.Errorf("%s: %w", ProjectFile, err)}
	}
	if proj, err = proj.Resolve(cat); err != nil {
		return project.Config{}, &Refusal{CauseProjectConfig, fmt.Errorf("%s: %w", ProjectFile, err)}
	}
	return proj, nil
}

// followLatest rewrites the version numbers under workflows.enabled as latest and nothing else, so
// the file's comments, checks, agents and limits stay as they are.
func followLatest(raw string, proj project.Config) (string, []Raised, error) {
	var doc struct {
		Workflows struct {
			Enabled map[string]yaml.Node `yaml:"enabled"`
		} `yaml:"workflows"`
	}
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return "", nil, fmt.Errorf("%s: %w", ProjectFile, err)
	}
	var raises []Raised
	var numbers []yaml.Node
	for _, name := range proj.EnabledNames() {
		if v := proj.Enabled[name]; v != project.LatestVersion {
			raises = append(raises, Raised{Name: name, From: v})
			numbers = append(numbers, doc.Workflows.Enabled[name])
		}
	}
	// From the end, so that a replacement does not move the numbers still to replace on its line.
	slices.SortFunc(numbers, func(a, b yaml.Node) int {
		return cmp.Or(cmp.Compare(b.Line, a.Line), cmp.Compare(b.Column, a.Column))
	})
	lines := strings.Split(raw, "\n")
	for _, n := range numbers {
		if n.Line < 1 || n.Line > len(lines) {
			continue // the check below reports it
		}
		line, at := []rune(lines[n.Line-1]), n.Column-1
		if end := at + len([]rune(n.Value)); at >= 0 && end <= len(line) && string(line[at:end]) == n.Value {
			lines[n.Line-1] = string(line[:at]) + "latest" + string(line[end:])
		}
	}
	out := strings.Join(lines, "\n")
	got, err := project.Decode([]byte(out))
	if err != nil {
		return "", nil, fmt.Errorf("%s after moving the workflows to latest: %w", ProjectFile, err)
	}
	for _, r := range raises {
		if v, ok := got.Enabled[r.Name]; !ok || v != project.LatestVersion {
			return "", nil, fmt.Errorf("%s: cannot set workflows.enabled.%s to latest by editing the file: set it by hand", ProjectFile, r.Name)
		}
	}
	return out, raises, nil
}

func raisedLines(raises []Raised) []string {
	out := make([]string, len(raises))
	for i, r := range raises {
		out[i] = fmt.Sprintf("%s: %d → latest (%d in this release)", r.Name, r.From, r.To)
	}
	return out
}

// latestLines says which version each workflow that follows the latest one gets in this release.
func latestLines(proj project.Config) []string {
	var out []string
	for _, name := range proj.EnabledNames() {
		if proj.Latest[name] {
			out = append(out, fmt.Sprintf("%s: latest (%d in this release)", name, proj.Enabled[name]))
		}
	}
	return out
}

// changedFiles lists, sorted, the files whose content differs at ref, a branch or a commit, or that are
// missing there.
func changedFiles(ctx context.Context, f forge.Admin, ref string, files map[string]string) ([]string, error) {
	var changed []string
	for p, want := range files {
		have, _, err := f.FileContent(ctx, ref, p)
		switch {
		case errors.Is(err, forge.ErrNotFound):
			changed = append(changed, p)
		case err != nil:
			return nil, fmt.Errorf("read %s: %w", p, err)
		case have != want:
			changed = append(changed, p)
		}
	}
	sort.Strings(changed)
	return changed, nil
}

// release parses a tag such as v0.9.0 or v0.9.0-go. Other tags (main, dev-x) are not releases.
func release(tag string) (v [3]int, ok bool) {
	tag = strings.TrimSuffix(tag, "-go")
	n, _ := fmt.Sscanf(tag, "v%d.%d.%d", &v[0], &v[1], &v[2])
	return v, n == 3 && tag == fmt.Sprintf("v%d.%d.%d", v[0], v[1], v[2])
}

func checkNotDowngrade(current, target string) error {
	cur, ok1 := release(current)
	tgt, ok2 := release(target)
	if !ok1 || !ok2 {
		return nil
	}
	for i := range cur {
		if tgt[i] < cur[i] {
			return fmt.Errorf("%s is older than %s, which the repository runs: refusing to downgrade", target, strings.TrimSuffix(current, "-go"))
		}
		if tgt[i] > cur[i] {
			return nil
		}
	}
	return nil
}

func body(current string, opt onboard.Options, files []string, raises []Raised, latest, migration []string, carried, optional, whoMerges string) string {
	from := current
	if from == "" {
		from = "unknown"
	}
	to := opt.Version
	var b strings.Builder
	fmt.Fprintf(&b, "Upgrades this repository's harness from `%s` to `%s`.\n\n", from, to)
	if whoMerges != "" {
		b.WriteString(whoMerges + "\n\n")
	}
	b.WriteString("## Files\n\n")
	for _, p := range files {
		fmt.Fprintf(&b, "- `%s`\n", p)
	}
	if len(migration) > 0 {
		b.WriteString("\n## Moved from the runner image to install mode\n\n")
		b.WriteString("This repository ran its jobs in the `harness-runner` image. They now install the release on the runner, in the container and with the setup that `.ai-harness/project.yaml` names, and the image is no longer used. What moved:\n\n")
		for _, n := range migration {
			fmt.Fprintf(&b, "- %s\n", n)
		}
		b.WriteString("\nBefore merging, check the `runners` block and `claude.auth` of `.ai-harness/project.yaml`, that the runner has what the checks need, and that the secret of `claude.auth` (CLAUDE_CODE_OAUTH_TOKEN for `oauth_token`) is set. Moving back is a revert of this pull request.\n")
	}
	if carried != "" {
		fmt.Fprintf(&b, "\n## Container options kept\n\nThe agent job's container had the options `%s`, added by hand. They are now `runners.agent.options` in `%s`, so this upgrade and the next ones keep them.\n", carried, ProjectFile)
	}
	if len(raises) > 0 {
		b.WriteString("\n## Workflows moved to their latest version\n\n")
		for _, l := range raisedLines(raises) {
			fmt.Fprintf(&b, "- %s\n", l)
		}
		b.WriteString("\nNew tickets follow the newest version of each release from now on; open tickets keep theirs. To keep one version, write its number in `workflows.enabled` of `.ai-harness/project.yaml` in this pull request: later upgrades keep it.\n")
	} else if len(latest) > 0 {
		b.WriteString("\n## Workflow versions of new tickets\n\n")
		for _, l := range latest {
			fmt.Fprintf(&b, "- %s\n", l)
		}
	}
	b.WriteString("\n## Release notes\n\nApply every entry between the two releases before merging: ")
	b.WriteString(releaseLinks(current, opt.Version))
	b.WriteString(optional)
	b.WriteString("\n\n## Hand edits\n\n**Hand edits in the generated files are overwritten.** If you changed a workflow file or an issue template by hand, restore that change in this pull request before merging.\n\n")
	b.WriteString("Generated by `harness upgrade`.")
	return b.String()
}

// releaseLinks links the release notes: the entries of the current and the target release, and the
// whole file for those in between.
func releaseLinks(current, target string) string {
	anchor := func(tag string) string {
		if _, ok := release(tag); !ok {
			return ReleaseNotesURL // not a release: its notes are under the unreleased heading
		}
		return ReleaseNotesURL + "#" + strings.ReplaceAll(strings.TrimSuffix(tag, "-go"), ".", "")
	}
	if current == "" {
		return fmt.Sprintf("[%s](%s), and the entries before it in [the release notes](%s).", target, anchor(target), ReleaseNotesURL)
	}
	return fmt.Sprintf("after [%s](%s) up to [%s](%s), in [the release notes](%s).", strings.TrimSuffix(current, "-go"), anchor(current), strings.TrimSuffix(target, "-go"), anchor(target), ReleaseNotesURL)
}
