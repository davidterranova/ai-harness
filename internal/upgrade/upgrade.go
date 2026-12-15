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
	// ImageTag is the target release, for example v0.14.0. (It names the image of the releases
	// before install mode; iteration 5 renames it Version, with the --version flag.)
	ImageTag string
	// Sums reads the checksum of the target release, which the re-rendered workflows pin.
	Sums onboard.ReleaseSums
	// LatestWorkflows raises each enabled workflow to its latest version in the catalog.
	LatestWorkflows bool
	DryRun          bool
	// EngineVersion is the release of the engine running the upgrade, whose catalog is checked
	// against the repository's open tickets; empty skips the note when it differs from ImageTag.
	EngineVersion string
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
	if err := onboard.CheckVersion(opt.ImageTag); err != nil {
		return rep, err
	}
	info, err := f.RepoInfo(ctx)
	if err != nil {
		return rep, fmt.Errorf("read the repository: %w", err)
	}
	rep.Repo = info
	base := info.DefaultBranch

	proj, err := readProject(ctx, f, cat, base)
	if err != nil {
		return rep, err
	}
	raised := map[string]int(nil)
	var raises []Raised
	if opt.LatestWorkflows {
		proj, raises = raise(cat, proj)
		raised = map[string]int{}
		for _, r := range raises {
			raised[r.Name] = r.To
		}
	}

	current, err := currentVersion(ctx, f, base)
	if err != nil {
		return rep, err
	}
	if err := checkNotDowngrade(current, opt.ImageTag); err != nil {
		return rep, err
	}
	sum, err := onboard.PinSums(ctx, opt.Sums, opt.ImageTag)
	if err != nil {
		return rep, err
	}
	// The runners come from the repository's project.yaml (read above), defaults where it has none.
	// iteration 5: an image-mode repository has none, and the migration writes them from its old workflows.
	ropt := onboard.Options{Bot: opt.Bot, Version: opt.ImageTag, SumsSHA256: sum}

	files, err := onboard.Render(f, cat, proj, ropt, base)
	if err != nil {
		return rep, err
	}
	// The repository's project.yaml is its own; the template's one is never written.
	delete(files, ProjectFile)
	if len(raises) > 0 {
		edited, err := raiseVersions(ctx, f, base, proj, raised)
		if err != nil {
			return rep, err
		}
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

	branch := BranchPrefix + opt.ImageTag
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
	title := "ci: upgrade the ai-harness to " + opt.ImageTag
	didChange, err := f.CommitFiles(ctx, base, branch, title, toWrite)
	if err != nil {
		return rep, fmt.Errorf("commit the upgrade to %s: %w", branch, err)
	}
	if !didChange {
		rep.add("upgrade", "ok", "already up to date: %s matches the %s templates", base, ropt.Version)
		return rep, nil
	}
	pr, err := f.CreatePullRequest(ctx, forge.PullRequest{
		Head: branch, Base: base, Title: title, Body: body(current, ropt, changed, raises),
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

func readProject(ctx context.Context, f forge.Admin, cat workflow.Catalog, base string) (project.Config, error) {
	raw, _, err := f.FileContent(ctx, base, ProjectFile)
	if errors.Is(err, forge.ErrNotFound) {
		return project.Config{}, fmt.Errorf("%s is not on %s: this repository is not onboarded, run `harness onboard` first", ProjectFile, base)
	}
	if err != nil {
		return project.Config{}, fmt.Errorf("read %s: %w", ProjectFile, err)
	}
	proj, err := project.Decode([]byte(raw))
	if err != nil {
		return project.Config{}, fmt.Errorf("%s: %w", ProjectFile, err)
	}
	if err := proj.Validate(cat); err != nil {
		return project.Config{}, fmt.Errorf("%s: %w", ProjectFile, err)
	}
	return proj, nil
}

// raise returns the configuration with every enabled workflow at its latest version, and the
// versions that changed.
func raise(cat workflow.Catalog, proj project.Config) (project.Config, []Raised) {
	out := proj
	out.Enabled = map[string]int{}
	var raises []Raised
	for _, name := range proj.EnabledNames() {
		from := proj.Enabled[name]
		to := from
		if vs := cat.Versions(name); len(vs) > 0 {
			to = vs[len(vs)-1].Version
		}
		out.Enabled[name] = to
		if to != from {
			raises = append(raises, Raised{Name: name, From: from, To: to})
		}
	}
	return out, raises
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
func raiseVersions(ctx context.Context, f forge.Admin, base string, want project.Config, raised map[string]int) (string, error) {
	raw, _, err := f.FileContent(ctx, base, ProjectFile)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", ProjectFile, err)
	}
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

// legacyImage is the runner image the workflows of the releases before install mode name. It is
// only read, to tell which release an image-mode repository runs.
const legacyImage = "git.cbx95.kitesize.fr/ai-bot/harness-runner"

var (
	agentsImage   = regexp.MustCompile(`(?m)^\s*image:\s*` + regexp.QuoteMeta(legacyImage) + `:(\S+)`)
	agentsVersion = regexp.MustCompile(`(?m)^\s*HARNESS_VERSION:\s*(v\S+)`)
)

// currentVersion returns the release the repository's agents.yaml runs: the version it installs, or,
// for an image-mode repository, the tag of its runner image ("-go" suffix included). It is empty when
// the file or the setting is missing.
func currentVersion(ctx context.Context, f forge.Admin, base string) (string, error) {
	path := f.CIDir() + "/workflows/agents.yaml"
	raw, _, err := f.FileContent(ctx, base, path)
	switch {
	case err == nil:
		if m := agentsVersion.FindStringSubmatch(raw); m != nil {
			return m[1], nil
		}
		if m := agentsImage.FindStringSubmatch(raw); m != nil {
			return m[1], nil
		}
	case !errors.Is(err, forge.ErrNotFound):
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return "", nil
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

func body(current string, opt onboard.Options, files []string, raises []Raised) string {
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
