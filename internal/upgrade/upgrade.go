// Package upgrade brings an onboarded repository to a newer harness release: it re-renders the
// generated files from the templates of this engine and opens one pull request for a human to
// review and merge. It keeps the repository's own settings in .ai-harness/project.yaml and raises
// workflow versions only when asked.
package upgrade

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// ProjectFile is the repository's own configuration, which an upgrade keeps.
const ProjectFile = ".ai-harness/project.yaml"

// BranchPrefix starts the name of the branch that carries an upgrade; the target tag follows.
const BranchPrefix = "harness/upgrade-"

// ReleaseNotesURL is where the release notes of the harness live.
const ReleaseNotesURL = "https://git.cbx95.kitesize.fr/homelab/ai-harness/src/branch/main/docs/releases.md"

// Options are the choices of one upgrade.
type Options struct {
	Bot string
	// Version is the target release, for example v0.14.0.
	Version string
	// Sums reads the checksum of the target release, which the re-rendered workflows pin.
	Sums onboard.ReleaseSums
	// LatestWorkflows raises each enabled workflow to its latest version in the catalog.
	LatestWorkflows bool
	DryRun          bool
	// EngineVersion is the release of the engine running the upgrade, whose catalog is checked
	// against the repository's open tickets; empty skips the note when it differs from Version.
	EngineVersion string
	// Agents are the agents of the target harness: the model references of the repository's
	// project.yaml must resolve against its aliases. Nil skips the check.
	Agents *agent.Config
}

// Raised is a workflow version an upgrade raises.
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
}

func (r *Report) add(name, status, format string, args ...any) {
	r.Steps = append(r.Steps, onboard.Step{Name: name, Status: status, Detail: fmt.Sprintf(format, args...)})
}

// Run upgrades the repository the forge points at.
func Run(ctx context.Context, f forge.Admin, cat workflow.Catalog, opt Options) (Report, error) {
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
	proj, err := decodeProject(raw, cat)
	if err != nil {
		return rep, err
	}
	if opt.Agents != nil {
		// An alias the target harness no longer has would fail every job of the repository after the
		// upgrade, so it stops the upgrade before any branch or pull request.
		if _, err := opt.Agents.ForRepo(proj.Repo()); err != nil {
			return rep, fmt.Errorf("%s: %w", ProjectFile, err)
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
	sum, err := onboard.PinSums(ctx, opt.Sums, opt.Version)
	if err != nil {
		return rep, err
	}

	edited := raw
	var raises []Raised
	if opt.LatestWorkflows {
		var raised map[string]int
		proj, raises, raised = raise(cat, proj)
		if len(raises) > 0 {
			if edited, err = raiseVersions(edited, proj, raised); err != nil {
				return rep, err
			}
		}
	}
	var migration []string
	if detected.ImageMode {
		runnersSet := HasRunners(raw, proj)
		m := PlanMigration(detected, proj.Claude.Auth, runnersSet)
		if edited, err = withMigration(edited, proj, m, runnersSet); err != nil {
			return rep, err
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
		rep.add("upgrade", "ok", "already up to date: %s matches the %s templates", base, ropt.Version)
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
	if pr, err := f.FindPullRequest(ctx, branch); err == nil {
		rep.PullURL = pr.URL
		rep.add("upgrade pull request", "ok", "already open: %s", pr.URL)
		return rep, nil
	} else if !errors.Is(err, forge.ErrNotFound) {
		return rep, fmt.Errorf("find the pull request of %s: %w", branch, err)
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
		rep.add("upgrade", "ok", "already up to date: %s matches the %s templates", base, ropt.Version)
		return rep, nil
	}
	pr, err := f.CreatePullRequest(ctx, forge.PullRequest{
		Head: branch, Base: base, Title: title, Body: body(current, ropt, changed, raises, migration),
	})
	if err != nil {
		return rep, fmt.Errorf("open the pull request: %w", err)
	}
	rep.PullURL, rep.Opened = pr.URL, true
	rep.add("upgrade pull request", "done", "%s", pr.URL)
	return rep, nil
}

func dryRun(ctx context.Context, f forge.Admin, rep Report, base, branch string, changed []string, raises []Raised) (Report, error) {
	rep.add("files", "dry-run", "would change %s", strings.Join(changed, ", "))
	if len(raises) > 0 {
		rep.add("workflow versions", "dry-run", "would raise %s", strings.Join(raisedLines(raises), ", "))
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

// decodeProject parses and validates the text of a project.yaml.
func decodeProject(raw string, cat workflow.Catalog) (project.Config, error) {
	proj, err := project.Decode([]byte(raw))
	if err != nil {
		return project.Config{}, fmt.Errorf("%s: %w", ProjectFile, err)
	}
	if err := proj.Validate(cat); err != nil {
		return project.Config{}, fmt.Errorf("%s: %w", ProjectFile, err)
	}
	return proj, nil
}

// raise returns the configuration with every enabled workflow at its latest version, the
// versions that changed, and the new version of each.
func raise(cat workflow.Catalog, proj project.Config) (project.Config, []Raised, map[string]int) {
	out := proj
	out.Enabled = map[string]int{}
	var raises []Raised
	raised := map[string]int{}
	for _, name := range proj.EnabledNames() {
		from := proj.Enabled[name]
		to := from
		if vs := cat.Versions(name); len(vs) > 0 {
			to = vs[len(vs)-1].Version
		}
		out.Enabled[name] = to
		if to != from {
			raises = append(raises, Raised{Name: name, From: from, To: to})
			raised[name] = to
		}
	}
	return out, raises, raised
}

func raisedLines(raises []Raised) []string {
	out := make([]string, len(raises))
	for i, r := range raises {
		out[i] = fmt.Sprintf("%s: %d → %d", r.Name, r.From, r.To)
	}
	return out
}

var (
	enabledKey = regexp.MustCompile(`^(\s*)enabled:`)
	versionRow = regexp.MustCompile(`^(\s+)([A-Za-z0-9_-]+)(:\s*)(\d+)(.*)$`)
)

// raiseVersions rewrites the version numbers under workflows.enabled in the repository's
// project.yaml and nothing else, so its comments, checks, agents and limits stay as they are.
func raiseVersions(raw string, want project.Config, raised map[string]int) (string, error) {
	lines := strings.Split(raw, "\n")
	inEnabled, indent := false, 0
	for i, line := range lines {
		if !inEnabled {
			if m := enabledKey.FindStringSubmatch(line); m != nil {
				inEnabled, indent = true, len(m[1])
			}
			continue
		}
		if t := strings.TrimSpace(line); t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if len(line)-len(strings.TrimLeft(line, " \t")) <= indent {
			break
		}
		if m := versionRow.FindStringSubmatch(line); m != nil {
			if v, ok := raised[m[2]]; ok {
				lines[i] = m[1] + m[2] + m[3] + strconv.Itoa(v) + m[5]
			}
		}
	}
	out := strings.Join(lines, "\n")
	got, err := project.Decode([]byte(out))
	if err != nil {
		return "", fmt.Errorf("%s after raising the versions: %w", ProjectFile, err)
	}
	for name, v := range want.Enabled {
		if got.Enabled[name] != v {
			return "", fmt.Errorf("%s: cannot raise %s to %d by editing the file (is workflows.enabled written as a block?): raise it by hand", ProjectFile, name, v)
		}
	}
	return out, nil
}

// changedFiles lists, sorted, the files whose content differs from the default branch or that are
// missing there.
func changedFiles(ctx context.Context, f forge.Admin, base string, files map[string]string) ([]string, error) {
	var changed []string
	for p, want := range files {
		have, _, err := f.FileContent(ctx, base, p)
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

func body(current string, opt onboard.Options, files []string, raises []Raised, migration []string) string {
	from := current
	if from == "" {
		from = "unknown"
	}
	to := opt.Version
	var b strings.Builder
	fmt.Fprintf(&b, "Upgrades this repository's harness from `%s` to `%s`.\n\n## Files\n\n", from, to)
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
	if len(raises) > 0 {
		b.WriteString("\n## Workflow versions raised\n\n")
		for _, l := range raisedLines(raises) {
			fmt.Fprintf(&b, "- %s\n", l)
		}
	}
	b.WriteString("\n## Release notes\n\nApply every entry between the two releases before merging: ")
	b.WriteString(releaseLinks(current, opt.Version))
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
