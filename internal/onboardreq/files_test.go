package onboardreq

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// The onboard workflow and the issue template live under .gitea/, which the engine never pushes from
// an agent's branch: a maintainer applies them from the pull request's patch. Until then these tests
// have nothing to read and skip.

func repoFile(t *testing.T, rel string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(rel)))
	if os.IsNotExist(err) {
		t.Skipf("%s is not in the repository yet (a maintainer applies the patch of the pull request)", rel)
	}
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

type workflowFile struct {
	Jobs map[string]struct {
		If    string            `yaml:"if"`
		Env   map[string]string `yaml:"env"`
		Steps []struct {
			Run  string `yaml:"run"`
			Uses string `yaml:"uses"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func TestOnboardWorkflow(t *testing.T) {
	raw := repoFile(t, ".gitea/workflows/onboard.yaml")
	var wf workflowFile
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatal(err)
	}
	job, ok := wf.Jobs["onboard"]
	if len(wf.Jobs) != 1 || !ok {
		t.Fatalf("jobs = %v, want only onboard", wf.Jobs)
	}
	// FR-2, EC-6, EC-7: which events start it.
	contains(t, job.If, "github.event.sender.login != vars.HARNESS_BOT_LOGIN", "'harness/ignore'", "startsWith(github.event.comment.body, '/onboard')")
	// FR-3: no agent, no Claude token.
	notContains(t, string(raw), "CLAUDE_CODE_OAUTH_TOKEN: ", "harness dispatch")
	for k := range job.Env {
		if strings.Contains(k, "CLAUDE") {
			t.Errorf("the job sets %s", k)
		}
	}
	// NFR-2: no expression in a shell step.
	for _, s := range job.Steps {
		if strings.Contains(s.Run, "${{") {
			t.Errorf("a run step holds an expression:\n%s", s.Run)
		}
	}
	// NFR-3: ai-harness is written as the bot.
	if job.Env["GITEA_TOKEN"] != "${{ secrets.AI_BOT_TOKEN }}" {
		t.Errorf("GITEA_TOKEN = %q", job.Env["GITEA_TOKEN"])
	}
}

func TestOnlyTheOnboardWorkflowReadsTheOperatorCredentials(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", ".gitea", "workflows", "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("workflows = %v, %v", files, err)
	}
	for _, f := range files {
		if filepath.Base(f) == "onboard.yaml" {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "ONBOARD_") {
			t.Errorf("%s reads an ONBOARD_ credential", f)
		}
	}
}

func TestOnboardIssueTemplate(t *testing.T) {
	raw := string(repoFile(t, ".gitea/ISSUE_TEMPLATE/onboard.md"))
	front, body, ok := strings.Cut(strings.TrimPrefix(raw, "---\n"), "\n---\n")
	if !ok {
		t.Fatal("no front matter")
	}
	var meta struct {
		Name   string   `yaml:"name"`
		Labels []string `yaml:"labels"`
	}
	if err := yaml.Unmarshal([]byte(front), &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Name != "Onboard repository" || len(meta.Labels) != 1 || meta.Labels[0] != "harness/ignore" {
		t.Fatalf("front matter = %+v", meta)
	}
	// Left as it is, the template is a request that names the options it defines and no other.
	_, order := splitSections(body)
	want := []string{optPlatform, optRepository, optWorkflows, optCheck, optMaintainers, optAllowedUsers, optVersion, optClaudeAuth, optRunsOnAgent, optRunsOnSync, optAgentCont, optSetup}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("headings = %v, want %v", order, want)
	}
	_, problems, isRequest := Parse(body, testCatalog(t), "v0.14.0")
	if !isRequest || len(problems) != 2 {
		t.Fatalf("an empty template: request %t, problems %q (want the platform and the repository missing)", isRequest, problems)
	}
}
