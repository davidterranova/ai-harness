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

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// Request is what the body of a request issue asks for.
type Request struct {
	Platform     string // forge.KindGitea or forge.KindGitHub
	Repo         string // owner/name
	Workflows    []string
	Checks       []string
	Toolchain    string // go, base or auto
	Maintainers  []string
	AllowedUsers []string
	ImageTag     string
}

// The options of the template, in the order it lists them. Each is a "### <name>" heading of the
// body, followed by its value.
const (
	optPlatform     = "platform"
	optRepository   = "repository"
	optWorkflows    = "workflows"
	optCheck        = "check"
	optToolchain    = "toolchain"
	optMaintainers  = "maintainers"
	optAllowedUsers = "allowed-users"
	optImageTag     = "image-tag"
)

var (
	heading    = regexp.MustCompile(`^###\s+(.+?)\s*$`)
	htmlNote   = regexp.MustCompile(`(?s)<!--.*?-->`)
	repoName   = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	toolchains = map[string]bool{"go": true, "base": true, "auto": true}
)

// Parse reads the body of an issue. isRequest says whether it is an onboarding request, which it is
// when it has the platform or the repository option; the digest and other harness/ignore issues are
// not. Problems lists everything wrong with a request, so one reply can name them all. Absent
// options take the defaults of `harness onboard`; imageTag is the default tag.
func Parse(body string, cat workflow.Catalog, imageTag string) (req Request, problems []string, isRequest bool) {
	sections, order := splitSections(body)
	_, hasPlatform := sections[optPlatform]
	_, hasRepo := sections[optRepository]
	if !hasPlatform && !hasRepo {
		return Request{}, nil, false
	}
	known := map[string]bool{optPlatform: true, optRepository: true, optWorkflows: true, optCheck: true,
		optToolchain: true, optMaintainers: true, optAllowedUsers: true, optImageTag: true}
	for _, name := range order {
		if !known[name] {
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
	req.Toolchain = strings.ToLower(oneLine(sections[optToolchain]))
	if req.Toolchain == "" {
		req.Toolchain = "auto"
	}
	if !toolchains[req.Toolchain] {
		bad("`toolchain` %q is not supported: write go, base or auto", req.Toolchain)
	}
	req.ImageTag = oneLine(sections[optImageTag])
	if req.ImageTag == "" {
		req.ImageTag = imageTag
	}
	if err := onboard.CheckImageTag(req.ImageTag); err != nil {
		bad("`image-tag`: %v", err)
	}
	req.Checks = lines(sections[optCheck])
	req.Maintainers = list(sections[optMaintainers])
	req.AllowedUsers = list(sections[optAllowedUsers])
	return req, problems, true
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
