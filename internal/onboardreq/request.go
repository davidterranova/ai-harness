// Package onboardreq onboards a repository on request: an issue of ai-harness, opened from the
// "Onboard repository" template, names the target and the options; `/onboard dry-run` reports what
// would change and `/onboard apply` does it, then opens a pull request that registers the repository
// in ai-harness. The operator's credentials reach the target only; every write to ai-harness is the
// bot's. It runs no agent.
package onboardreq

import (
	"fmt"
	"regexp"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Request is what the body of a request issue asks for.
type Request struct {
	Platform     string // forge.KindGitea or forge.KindGitHub
	Repo         string // owner/name
	Workflows    []string
	Checks       []string
	Maintainers  []string
	AllowedUsers []string
	Version      string
	// ClaudeAuth is oauth_token or api_key; empty takes the default of `harness onboard`.
	ClaudeAuth string
	Runners    project.Runners
	// Notes are things the reply tells the author that are not a problem, such as an old name.
	Notes []string
}

// The options of the template, in the order it lists them. Each is a "### <name>" heading of the
// body, followed by its value.
const (
	optPlatform     = "platform"
	optRepository   = "repository"
	optWorkflows    = "workflows"
	optCheck        = "check"
	optMaintainers  = "maintainers"
	optAllowedUsers = "allowed-users"
	optVersion      = "version"
	optClaudeAuth   = "claude-auth"
	optRunsOnAgent  = "runs-on-agent"
	optRunsOnSync   = "runs-on-sync"
	optAgentCont    = "agent-container"
	optSetup        = "setup"

	// optImageTag is the old name of optVersion, still accepted.
	optImageTag = "image-tag"
	// optToolchain was removed: the toolchain is the repository's own.
	optToolchain = "toolchain"
)

var (
	heading  = regexp.MustCompile(`^###\s+(.+?)\s*$`)
	htmlNote = regexp.MustCompile(`(?s)<!--.*?-->`)
	repoName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
)

// Parse reads the body of an issue. isRequest says whether it is an onboarding request, which it is
// when it has the platform or the repository option; the digest and other harness/ignore issues are
// not. Problems lists everything wrong with a request, so one reply can name them all. Absent
// options take the defaults of `harness onboard`; imageTag is the default tag.
func Parse(body string, cat workflow.Catalog, version string) (req Request, problems []string, isRequest bool) {
	sections, order := splitSections(body)
	_, hasPlatform := sections[optPlatform]
	_, hasRepo := sections[optRepository]
	if !hasPlatform && !hasRepo {
		return Request{}, nil, false
	}
	known := map[string]bool{optPlatform: true, optRepository: true, optWorkflows: true, optCheck: true,
		optMaintainers: true, optAllowedUsers: true, optVersion: true, optImageTag: true,
		optClaudeAuth: true, optRunsOnAgent: true, optRunsOnSync: true, optAgentCont: true, optSetup: true}
	for _, name := range order {
		switch {
		case name == optToolchain:
			problems = append(problems, "`toolchain` was removed: there is no runner image any more, so the toolchain is the repository's own. Use `agent-container` or `setup` (see docs/onboarding.md)")
		case !known[name]:
			problems = append(problems, fmt.Sprintf("`%s` is not an option of the template", name))
		}
	}
	bad := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	req.Platform = strings.ToLower(oneLine(sections[optPlatform]))
	switch {
	case req.Platform == "":
		bad("`platform` is missing: write %s", strings.Join(forge.Kinds, " or "))
	case !validKind(req.Platform):
		bad("`platform` %q is not supported: write %s", req.Platform, strings.Join(forge.Kinds, " or "))
	}
	req.Repo = oneLine(sections[optRepository])
	switch {
	case req.Repo == "":
		bad("`repository` is missing: write <owner>/<repo>")
	case !repoName.MatchString(req.Repo):
		bad("`repository` %q is not in <owner>/<repo> form", req.Repo)
	}

	req.Workflows = list(sections[optWorkflows])
	if len(req.Workflows) == 0 {
		req.Workflows = []string{"feature"}
	}
	for _, name := range req.Workflows {
		if len(cat.Versions(name)) == 0 {
			bad("`workflows`: %q is not in the catalog", name)
		}
	}
	req.Version, req.Notes = releaseOption(sections, version, bad)
	if err := onboard.CheckVersion(req.Version); err != nil {
		bad("`version`: %v", err)
	}
	req.ClaudeAuth = strings.ToLower(oneLine(sections[optClaudeAuth]))
	if req.ClaudeAuth != "" {
		if err := agent.CheckAuthMode(req.ClaudeAuth); err != nil {
			bad("`claude-auth`: %v", err)
		}
	}
	req.Runners = project.Runners{
		Agent: project.Runner{RunsOn: list(sections[optRunsOnAgent]), Container: oneLine(sections[optAgentCont]), Setup: lines(sections[optSetup])},
		Sync:  project.Runner{RunsOn: list(sections[optRunsOnSync])},
	}
	if err := req.Runners.Validate(); err != nil {
		for _, msg := range strings.Split(err.Error(), "\n") {
			bad("%s", msg)
		}
	}
	req.Checks = lines(sections[optCheck])
	req.Maintainers = list(sections[optMaintainers])
	req.AllowedUsers = list(sections[optAllowedUsers])
	return req, problems, true
}

// releaseOption is the release the request installs: `version`, or its old name `image-tag`, which
// is accepted with a note; the default when it names none.
func releaseOption(sections map[string]string, def string, bad func(string, ...any)) (version string, notes []string) {
	version, old := oneLine(sections[optVersion]), oneLine(sections[optImageTag])
	switch {
	case old != "" && version != "" && old != version:
		bad("`image-tag` (%s) and `version` (%s) differ: `image-tag` is the old name of `version`, write `version` only", old, version)
	case old != "":
		notes = append(notes, "`image-tag` is the old name of `version`: this request used it, write `version` next time.")
		if version == "" {
			version = old
		}
	}
	if version == "" {
		version = def
	}
	return version, notes
}

func validKind(k string) bool {
	for _, kind := range forge.Kinds {
		if k == kind {
			return true
		}
	}
	return false
}

// splitSections splits a body at its "### name" headings. Names are lower-cased, with spaces as
// dashes; order lists them as they appear. A name written twice keeps the last value.
func splitSections(body string) (map[string]string, []string) {
	body = htmlNote.ReplaceAllString(strings.ReplaceAll(body, "\r\n", "\n"), "")
	out := map[string]string{}
	var order []string
	cur := ""
	var buf []string
	flush := func() {
		if cur != "" {
			out[cur] = strings.Join(buf, "\n")
		}
		buf = nil
	}
	for _, line := range strings.Split(body, "\n") {
		if m := heading.FindStringSubmatch(line); m != nil {
			flush()
			cur = strings.ReplaceAll(strings.ToLower(m[1]), " ", "-")
			order = append(order, cur)
			continue
		}
		if t := strings.TrimSpace(line); cur != "" && t != "" && t != "_No response_" {
			buf = append(buf, t)
		}
	}
	flush()
	return out, order
}

// oneLine is the first line of a value.
func oneLine(v string) string {
	first, _, _ := strings.Cut(v, "\n")
	return strings.TrimSpace(first)
}

// lines is one entry per line of a value.
func lines(v string) []string {
	if v == "" {
		return nil
	}
	return strings.Split(v, "\n")
}

// list is the comma or space separated entries of a value.
func list(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' })
}

// ParseCommand reads a `/onboard <subcommand>` comment: ok is false for any other comment, and the
// subcommand is empty for a bare `/onboard`.
func ParseCommand(body string) (sub string, ok bool) {
	t := strings.TrimSpace(body)
	rest, found := strings.CutPrefix(t, "/onboard")
	if !found || (rest != "" && !strings.ContainsAny(rest[:1], " \t\r\n")) {
		return "", false
	}
	fields := strings.Fields(oneLine(rest))
	if len(fields) == 0 {
		return "", true
	}
	return fields[0], true
}
