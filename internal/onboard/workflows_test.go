package onboard

import (
	"os"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// The onboarding template starts a dispatch run for the pull request when a line comment is
// created, and names the pull request in the run.
func TestAgentsWorkflowsStartOnALineComment(t *testing.T) {
	tmpl, err := os.ReadFile("templates/agents.yaml.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	// This repository's own .gitea/workflows/agents.yaml is not checked here: it does not run on line
	// comments. Its close triggers are checked in TestAgentsWorkflowRunsOnAClosedIssueAndPullRequest.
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

// The rendered agents workflow runs on a closed issue and a closed pull request, on Gitea and GitHub
// (AC-24), even when the bot closed or merged it. Its definition comes from the base branch
// (pull_request_target) and its checkout is the default branch's, never the closed pull request's
// head (AC-37).
func TestAgentsWorkflowRunsOnAClosedIssueAndPullRequest(t *testing.T) {
	cat := catalog(t)
	o := rendering()
	proj, err := projectConfig(cat, o)
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]struct {
		platform forge.Platform
		dir      string
	}{
		"gitea":  {forge.NewMemory(workflow.ExclusiveScopes), ".gitea"},
		"github": {githubLike{}, ".github"},
	} {
		t.Run(name, func(t *testing.T) {
			files, err := Render(p.platform, cat, proj, o, "main")
			if err != nil {
				t.Fatal(err)
			}
			src := files[p.dir+"/workflows/agents.yaml"]
			checkCloseTriggers(t, src)
			if !strings.Contains(src, `harness clone --depth 100 "$checkout"`) {
				t.Errorf("the checkout is not the default branch's clone:\n%s", src)
			}
			for _, head := range []string{"head_ref", "pull_request.head", "github.sha", "github.ref"} {
				if strings.Contains(src, head) {
					t.Errorf("the workflow names %s, the closed pull request's head:\n%s", head, src)
				}
			}
		})
	}
}

// This repository's own agents workflow runs on a closed issue and a closed pull request too
// (FR-20, AC-25), so its waiting parts start on their own. Its checkout is its own (git clone of the
// default branch), so only the triggers and the job condition are checked here.
func TestOwnAgentsWorkflowRunsOnAClosedIssueAndPullRequest(t *testing.T) {
	src, err := os.ReadFile("../../.gitea/workflows/agents.yaml")
	if err != nil {
		t.Fatal(err)
	}
	checkCloseTriggers(t, string(src))
}

// checkCloseTriggers checks that an agents workflow runs on a closed issue and, through
// pull_request_target only, on a closed pull request, and that its job does not skip the latter.
func checkCloseTriggers(t *testing.T, src string) {
	t.Helper()
	var doc struct {
		On map[string]struct {
			Types []string `yaml:"types"`
		} `yaml:"on"`
		Jobs map[string]struct {
			If string `yaml:"if"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal([]byte(src), &doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.On["issues"].Types; !slices.Contains(got, "closed") {
		t.Errorf("issues types = %v, want closed among them", got)
	}
	// pull_request_target: the platform reads the workflow from the base branch, so a pull
	// request that edits it cannot run its own copy with the secrets (AC-37).
	if got := doc.On["pull_request_target"].Types; !slices.Equal(got, []string{"closed"}) {
		t.Errorf("pull_request_target types = %v, want [closed]", got)
	}
	if _, ok := doc.On["pull_request"]; ok {
		t.Errorf("the workflow runs on pull_request, which reads it from the pull request's own version")
	}
	if cond := doc.Jobs["dispatch"].If; !strings.Contains(cond, "github.event_name == 'pull_request_target'") {
		t.Errorf("the job skips a pull request the bot merged: if: %s", cond)
	}
}

// The rendered harness workflow passes the kill switch to the sync of a ticket and to the reconcile, "false"
// when the variable is not set: without a value, the reconcile merges nothing (AC-21 of #696), and neither
// keeps ai/queued (#711), for which they also get the allowed users. This repository's own workflow gets the
// same lines through a CI handoff, so it is not checked here.
func TestBoardSyncPassesTheKillSwitchAndTheAllowedUsers(t *testing.T) {
	cat := catalog(t)
	o := rendering()
	proj, err := projectConfig(cat, o)
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]struct {
		platform forge.Platform
		dir      string
	}{
		"gitea":  {forge.NewMemory(workflow.ExclusiveScopes), ".gitea"},
		"github": {githubLike{}, ".github"},
	} {
		t.Run(name, func(t *testing.T) {
			files, err := Render(p.platform, cat, proj, o, "main")
			if err != nil {
				t.Fatal(err)
			}
			var doc struct {
				Jobs map[string]struct {
					Steps []struct {
						Run string            `yaml:"run"`
						Env map[string]string `yaml:"env"`
					} `yaml:"steps"`
				} `yaml:"jobs"`
			}
			if err := yaml.Unmarshal([]byte(files[p.dir+"/workflows/harness.yaml"]), &doc); err != nil {
				t.Fatal(err)
			}
			for _, cmd := range []string{"harness sync-issue", "harness reconcile"} {
				found := false
				for _, step := range doc.Jobs["board-sync"].Steps {
					if !strings.Contains(step.Run, cmd) {
						continue
					}
					found = true
					if got := step.Env["HARNESS_PAUSED"]; got != "${{ vars.HARNESS_PAUSED || 'false' }}" {
						t.Errorf("%s gets HARNESS_PAUSED = %q", cmd, got)
					}
					if got := step.Env["HARNESS_ALLOWED_USERS"]; got != "${{ vars.HARNESS_ALLOWED_USERS }}" {
						t.Errorf("%s gets HARNESS_ALLOWED_USERS = %q", cmd, got)
					}
				}
				if !found {
					t.Errorf("no step runs %s", cmd)
				}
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
