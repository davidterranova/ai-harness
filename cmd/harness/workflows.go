package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge/gitea"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// pin is an open ticket pinned to a workflow version.
type pin struct {
	Repo   string
	Number int64
}

// runWorkflows reports the open tickets pinned to each workflow version, in ai-harness and every
// repository of the registry. With --base, it also fails when a workflow version removed since that
// revision still has open tickets: removing a version is safe only once none is pinned to it (D10).
func runWorkflows(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("workflows", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harnessDir := fs.String("harness", defaultHarnessDir(getenv), "harness directory")
	registry := fs.String("registry", "projects", "directory of the onboarded repositories' registry files")
	base := fs.String("base", "", "git revision: fail if a workflow version removed since then still has open tickets")
	if err := fs.Parse(args); err != nil {
		return err
	}
	repos, err := registryRepos(*registry)
	if err != nil {
		return err
	}
	repos = append([]string{getenv("GITEA_REPO")}, repos...)
	pins, unread, err := collectPins(ctx, repos, func(repo string) (lister, error) {
		return gitea.New(getenv("GITEA_URL"), getenv("GITEA_TOKEN"), repo, workflow.ExclusiveScopes)
	})
	if err != nil {
		return err
	}
	if _, err := io.WriteString(stdout, renderPins(pins, unread)); err != nil {
		return err
	}
	if *base == "" {
		return nil
	}
	dir := filepath.Join(*harnessDir, "workflows")
	removed, err := checkImmutable(ctx, *base, dir)
	if err != nil {
		return err
	}
	return checkRemoved(removed, dir, pins, unread)
}

type lister interface {
	ListIssues(ctx context.Context, f forge.ListFilter) ([]forge.Issue, error)
}

// collectPins reads the pinned workflow label of every open ticket. A repository that cannot be
// read is reported, not fatal: the report still covers the others.
func collectPins(ctx context.Context, repos []string, open func(string) (lister, error)) (map[workflow.Ref][]pin, map[string]error, error) {
	pins, unread := map[workflow.Ref][]pin{}, map[string]error{}
	seen := map[string]bool{}
	for _, repo := range repos {
		if seen[repo] {
			continue
		}
		seen[repo] = true
		c, err := open(repo)
		if err != nil {
			return nil, nil, err
		}
		issues, err := c.ListIssues(ctx, forge.ListFilter{Open: true})
		if err != nil {
			unread[repo] = err
			continue
		}
		for _, is := range issues {
			for _, l := range is.Labels {
				if name, v, ok := workflow.ParseLabel(l); ok && v > 0 {
					ref := workflow.Ref{Name: name, Version: v}
					pins[ref] = append(pins[ref], pin{Repo: repo, Number: is.Number})
				}
			}
		}
	}
	return pins, unread, nil
}

func renderPins(pins map[workflow.Ref][]pin, unread map[string]error) string {
	var b strings.Builder
	b.WriteString("| Workflow version | Open tickets |\n|---|---|\n")
	refs := make([]workflow.Ref, 0, len(pins))
	for r := range pins {
		refs = append(refs, r)
	}
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].Name != refs[j].Name {
			return refs[i].Name < refs[j].Name
		}
		return refs[i].Version < refs[j].Version
	})
	for _, r := range refs {
		var ts []string
		for _, p := range pins[r] {
			ts = append(ts, fmt.Sprintf("%s#%d", p.Repo, p.Number))
		}
		fmt.Fprintf(&b, "| %s | %d: %s |\n", r, len(ts), strings.Join(ts, ", "))
	}
	for _, repo := range sortedRepos(unread) {
		fmt.Fprintf(&b, "\n%s could not be read: %v\n", repo, unread[repo])
	}
	return b.String()
}

var versionFile = regexp.MustCompile(`^([a-z][a-z0-9-]*)/v([1-9][0-9]*)\.yaml$`)

// checkRemoved fails when a removed workflow version still has open tickets, or when a repository
// could not be read, since the removal then cannot be proved safe.
func checkRemoved(removed []string, dir string, pins map[workflow.Ref][]pin, unread map[string]error) error {
	var errs []error
	for _, p := range removed {
		rel, err := filepath.Rel(dir, p)
		m := versionFile.FindStringSubmatch(filepath.ToSlash(rel))
		if err != nil || m == nil {
			continue
		}
		v, _ := strconv.Atoi(m[2])
		ref := workflow.Ref{Name: m[1], Version: v}
		if n := len(pins[ref]); n > 0 {
			errs = append(errs, fmt.Errorf("%s: %d open ticket(s) are still pinned to %s; finish them or `/ai migrate` them first", p, n, ref))
			continue
		}
		if len(unread) > 0 {
			errs = append(errs, fmt.Errorf("%s: cannot prove that no ticket is pinned to %s: %d repository(ies) could not be read", p, ref, len(unread)))
		}
	}
	return errors.Join(errs...)
}

func sortedRepos(m map[string]error) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
