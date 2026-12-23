// Package optin holds a repository's opt-in test suites: the suites a person runs by hand before
// merging, declared under opt_in_tests in .ai-harness/project.yaml, each with the command to run and
// the repository paths that make it due. The project package validates them when it loads the file;
// the block, the commands and the review read them through this package, so that they agree (Due). A
// leaf: it imports only forge, for the listing of a pull request's changed files.
package optin

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
)

// Key is the key of project.yaml that declares the suites, which names each of their errors.
const Key = "opt_in_tests"

// Suite is one opt-in test suite.
type Suite struct {
	// Name identifies the suite in commands and records; it matches NameRe.
	Name string
	// Command is what a person runs: one non-empty line, without a backtick.
	Command string
	// Paths are the patterns of repository paths that make the suite due (Match).
	Paths []string
}

// NameRe is the allowed form of a suite's name.
var NameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// problem is one fault of a suite: where in the entry it sits (".paths[1]" or ""), and what it is.
type problem struct {
	at  string
	err error
}

// problems lists the faults of the suite, in the order of its fields.
func (s Suite) problems() []problem {
	var ps []problem
	switch {
	case s.Name == "":
		ps = append(ps, problem{"", errors.New("no name")})
	case !NameRe.MatchString(s.Name):
		ps = append(ps, problem{"", fmt.Errorf("name %q must match %s", s.Name, NameRe)})
	}
	switch {
	case strings.TrimSpace(s.Command) == "":
		ps = append(ps, problem{"", errors.New("no command")})
	case strings.ContainsAny(s.Command, "\r\n"):
		ps = append(ps, problem{"", errors.New("the command must be one line")})
	case strings.Contains(s.Command, "`"):
		ps = append(ps, problem{"", errors.New("the command must not hold a backtick")})
	}
	if len(s.Paths) == 0 {
		ps = append(ps, problem{"", errors.New("no paths: give at least one pattern")})
	}
	for i, p := range s.Paths {
		if err := CheckPattern(p); err != nil {
			ps = append(ps, problem{fmt.Sprintf(".paths[%d]", i), err})
		}
	}
	return ps
}

// Validate checks one suite: a name of the allowed form, a command of one non-empty line without a
// backtick, and at least one pattern, each valid (CheckPattern).
func (s Suite) Validate() error {
	var errs []error
	for _, p := range s.problems() {
		if p.at == "" {
			errs = append(errs, p.err)
		} else {
			errs = append(errs, fmt.Errorf("%s: %w", strings.TrimPrefix(p.at, "."), p.err))
		}
	}
	return errors.Join(errs...)
}

// ValidateAll checks every suite (Suite.Validate) and that no two share a name. Each error names the
// key and the entry: `opt_in_tests[2] (claude-it): no command`, `opt_in_tests[3]: name "claude-it" is
// used twice`, `opt_in_tests[0] (x).paths[1]: invalid pattern "[": …`.
func ValidateAll(suites []Suite) error {
	var errs []error
	seen := map[string]bool{}
	for i, s := range suites {
		entry := fmt.Sprintf("%s[%d]", Key, i)
		named := entry
		if s.Name != "" && NameRe.MatchString(s.Name) {
			named = fmt.Sprintf("%s (%s)", entry, s.Name)
		}
		for _, p := range s.problems() {
			errs = append(errs, fmt.Errorf("%s%s: %w", named, p.at, p.err))
		}
		if s.Name == "" {
			continue
		}
		if seen[s.Name] {
			errs = append(errs, fmt.Errorf("%s: name %q is used twice", entry, s.Name))
		}
		seen[s.Name] = true
	}
	return errors.Join(errs...)
}

// CheckPattern checks a pattern of repository paths: relative to the repository root, with `/` between
// segments, no leading `/`, no empty, `.` or `..` segment, and every segment other than `**` valid
// path.Match syntax.
func CheckPattern(pattern string) error {
	if pattern == "" {
		return errors.New("empty pattern")
	}
	if strings.HasPrefix(pattern, "/") {
		return fmt.Errorf("invalid pattern %q: it is relative to the repository root, so it has no leading /", pattern)
	}
	for _, seg := range strings.Split(pattern, "/") {
		switch seg {
		case "":
			return fmt.Errorf("invalid pattern %q: empty segment", pattern)
		case ".", "..":
			return fmt.Errorf("invalid pattern %q: segment %q", pattern, seg)
		case "**":
			continue
		}
		if _, err := path.Match(seg, ""); err != nil {
			return fmt.Errorf("invalid pattern %q: %w", pattern, err)
		}
	}
	return nil
}
