package onboardreq

import (
	"fmt"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
)

// steps lists the steps of a report, one bullet each with its status and detail.
func steps(rep onboard.Report) string {
	if len(rep.Steps) == 0 {
		return "_No step ran._"
	}
	var b strings.Builder
	for _, s := range rep.Steps {
		fmt.Fprintf(&b, "- `[%s]` **%s**: %s\n", s.Status, s.Name, s.Detail)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// section is a report under a heading, with the onboarding pull request it links.
func section(title string, rep onboard.Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### %s\n\n%s", title, steps(rep))
	if rep.PullURL != "" {
		fmt.Fprintf(&b, "\n\nOnboarding pull request: %s", rep.PullURL)
	}
	return b.String()
}

// todo lists the steps that still need the operator, each with its detail; empty when none does.
func todo(rep onboard.Report) string {
	var b strings.Builder
	for _, s := range rep.Steps {
		if s.Status == "todo" {
			fmt.Fprintf(&b, "- **%s**: %s\n", s.Name, s.Detail)
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "### Still to do\n\n" + strings.TrimSuffix(b.String(), "\n") +
		"\n\nFix them, then post `/onboard apply` again: it continues where it stopped and opens no second pull request."
}

// redact hides the secrets in a text, and each of their lines (a PEM key may be quoted by line).
func redact(text string, secrets ...string) string {
	for _, s := range secrets {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		text = strings.ReplaceAll(text, s, "[redacted]")
		for _, line := range strings.Split(s, "\n") {
			if line = strings.TrimSpace(line); len(line) >= 16 {
				text = strings.ReplaceAll(text, line, "[redacted]")
			}
		}
	}
	return text
}
