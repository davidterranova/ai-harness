package onboardreq

import (
	"regexp"
	"strings"
)

var topKey = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*):`)

// onboardedKey records the date of the first onboarding, which a merge keeps.
const onboardedKey = "onboarded"

// block is a top-level key of a registry file with the indented lines that follow it.
type block struct {
	key   string
	lines []string
}

// blocks reads the top-level keys of a registry file; comments and blank lines belong to none.
func blocks(content string) []block {
	var out []block
	for _, line := range strings.Split(strings.TrimSuffix(content, "\n"), "\n") {
		if m := topKey.FindStringSubmatch(line); m != nil {
			out = append(out, block{key: m[1], lines: []string{line}})
		} else if strings.HasPrefix(line, " ") && len(out) > 0 {
			out[len(out)-1].lines = append(out[len(out)-1].lines, line)
		}
	}
	return out
}

// MergeRegistry sets the values an onboarding wrote (onboarding, the content of Report.Registry) in
// the registry file that already exists, the way upgrade.UpdateRegistry does for an upgrade: each
// top-level key of the onboarding replaces the key's line and the indented lines that follow it;
// every other line, comments and upgrade_pull_request included, stays where it is; a key the file
// lacks is appended. The one exception is onboarded, the date of the first onboarding: an existing
// line is kept.
func MergeRegistry(existing, onboarding string) string {
	if strings.TrimSpace(existing) == "" {
		return onboarding
	}
	want := blocks(onboarding)
	byKey := map[string]block{}
	for _, b := range want {
		byKey[b.key] = b
	}
	lines := strings.Split(strings.TrimSuffix(existing, "\n"), "\n")
	seen := map[string]bool{}
	var out []string
	for i := 0; i < len(lines); i++ {
		m := topKey.FindStringSubmatch(lines[i])
		if m == nil {
			out = append(out, lines[i])
			continue
		}
		key := m[1]
		seen[key] = true
		b, ok := byKey[key]
		if !ok || key == onboardedKey {
			out = append(out, lines[i])
			continue
		}
		out = append(out, b.lines...)
		// The old value is the indented lines that follow.
		for i+1 < len(lines) && strings.HasPrefix(lines[i+1], " ") {
			i++
		}
	}
	for _, b := range want {
		if !seen[b.key] {
			out = append(out, b.lines...)
		}
	}
	return strings.Join(out, "\n") + "\n"
}
