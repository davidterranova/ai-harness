package onboard

import (
	"os"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The onboarding template starts a dispatch run for the pull request when a line comment is
// created, and names the pull request in the run.
func TestAgentsWorkflowsStartOnALineComment(t *testing.T) {
	tmpl, err := os.ReadFile("templates/agents.yaml.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	// This repository's own .gitea/workflows/agents.yaml is not checked here: the engine never
	// pushes a CI file, so a human applies that change from the pull request's patch.
	for name, src := range map[string]string{"the onboarding template": string(tmpl)} {
		t.Run(name, func(t *testing.T) {
			// The template's [[ ]] actions sit on their own lines or in values, so a render with empty
			// values is not needed to read the triggers: drop them.
			var doc struct {
				On map[string]struct {
					Types []string `yaml:"types"`
				} `yaml:"on"`
			}
			if err := yaml.Unmarshal([]byte(stripActions(src)), &doc); err != nil {
				t.Fatal(err)
			}
			if got := doc.On["pull_request_review_comment"].Types; !slices.Equal(got, []string{"created"}) {
				t.Errorf("pull_request_review_comment types = %v, want [created]", got)
			}
			if !strings.Contains(src, "github.event.pull_request.number") {
				t.Error("the dispatch step does not name the pull request of a review comment event")
			}
			if !strings.Contains(src, "github.event.sender.login != vars.HARNESS_BOT_LOGIN") {
				t.Error("the bot's own comments are not left out")
			}
		})
	}
}

// stripActions blanks the template actions, which are not YAML.
func stripActions(s string) string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "[[") {
			continue
		}
		for {
			i := strings.Index(line, "[[")
			j := strings.Index(line, "]]")
			if i < 0 || j < i {
				break
			}
			line = line[:i] + "x" + line[j+2:]
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
