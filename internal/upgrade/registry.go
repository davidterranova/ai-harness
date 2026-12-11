package upgrade

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	topKey       = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*):`)
	registryNote = "# Written by `harness upgrade` (docs/onboarding.md). One file per onboarded repository.\n"
)

// NewRegistry is the registry file of a repository that has none, from what the upgrade read.
func NewRegistry(repo, image string, enabled map[string]int, pullURL string) string {
	var b strings.Builder
	b.WriteString(registryNote)
	fmt.Fprintf(&b, "repository: %s\nimage: %s\nworkflows:\n", repo, image)
	b.WriteString(workflowLines(enabled))
	fmt.Fprintf(&b, "upgrade_pull_request: %s\n", pullURL)
	return b.String()
}

// UpdateRegistry sets image and workflows and adds upgrade_pull_request in an existing registry
// file. Every other line, comments included, stays as it is.
func UpdateRegistry(existing, image string, enabled map[string]int, pullURL string) string {
	lines := strings.Split(strings.TrimSuffix(existing, "\n"), "\n")
	var out []string
	hadPR := false
	for i := 0; i < len(lines); i++ {
		m := topKey.FindStringSubmatch(lines[i])
		switch {
		case m == nil:
			out = append(out, lines[i])
		case m[1] == "image":
			out = append(out, "image: "+image)
		case m[1] == "upgrade_pull_request":
			out = append(out, "upgrade_pull_request: "+pullURL)
			hadPR = true
		case m[1] == "workflows":
			out = append(out, "workflows:")
			out = append(out, strings.Split(strings.TrimSuffix(workflowLines(enabled), "\n"), "\n")...)
			// The old versions are the indented lines that follow.
			for i+1 < len(lines) && strings.HasPrefix(lines[i+1], " ") {
				i++
			}
		default:
			out = append(out, lines[i])
		}
	}
	if !hadPR {
		out = append(out, "upgrade_pull_request: "+pullURL)
	}
	return strings.Join(out, "\n") + "\n"
}

func workflowLines(enabled map[string]int) string {
	names := make([]string, 0, len(enabled))
	for n := range enabled {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		fmt.Fprintf(&b, "  %s: %d\n", n, enabled[n])
	}
	return b.String()
}
