package makefile

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/handofftest"
)

// onTheMirror is the condition of every job of the Pages workflow: the GitHub mirror, and nowhere else.
const onTheMirror = "github.server_url == 'https://github.com' && github.repository == 'davidterranova/ai-harness'"

// cancelsUnlessRerun lets the run of a push cancel an older run, while a run started again waits for the one
// in progress, which may be of a newer commit (EC-3 of #766).
const cancelsUnlessRerun = "${{ github.run_attempt == 1 }}"

const (
	uploadAction = "actions/upload-pages-artifact@"
	deployAction = "actions/deploy-pages@"
)

// pagesProblems lists what keeps the workflow text from publishing the site as TD-13 of #757 says: on a
// push to main of the mirror only, the newest run and the tip of main winning, with no secret, the least
// rights, and no deployment after a failure.
func pagesProblems(text []byte) ([]string, error) {
	var wf struct {
		On          any `yaml:"on"`
		Concurrency struct {
			Group  string `yaml:"group"`
			Cancel any    `yaml:"cancel-in-progress"`
		} `yaml:"concurrency"`
		Defaults any               `yaml:"defaults"`
		Env      map[string]string `yaml:"env"`
		Jobs     map[string]ciJob  `yaml:"jobs"`
	}
	var doc yaml.Node
	if err := errors.Join(yaml.Unmarshal(text, &wf), yaml.Unmarshal(text, &doc)); err != nil {
		return nil, fmt.Errorf("parse the Pages workflow: %w", err)
	}
	var probs []string
	if want := map[string]any{"push": map[string]any{"branches": []any{"main"}}}; !reflect.DeepEqual(wf.On, want) {
		probs = append(probs, fmt.Sprintf("the workflow runs on %v, want a push to main only", wf.On))
	}
	if wf.Concurrency.Group == "" || strings.Contains(wf.Concurrency.Group, "${{") {
		probs = append(probs, "the runs do not share one concurrency group")
	}
	if wf.Concurrency.Cancel != cancelsUnlessRerun {
		probs = append(probs, fmt.Sprintf("cancel-in-progress is %v, want %s: a newer run cancels an older one, a run started again cancels none", wf.Concurrency.Cancel, cancelsUnlessRerun))
	}
	probs = append(probs, hidingProblems("the workflow", wf.Defaults, wf.Env)...)
	for _, s := range secretRefs(&doc) {
		probs = append(probs, fmt.Sprintf("the workflow reads a secret: %q", s))
	}
	names := slices.Sorted(maps.Keys(wf.Jobs))
	if !slices.Equal(names, []string{"build", "deploy"}) {
		return append(probs, fmt.Sprintf("the jobs are %q, want build and deploy", names)), nil
	}
	rights := map[string]any{
		"build":  map[string]any{"contents": "read"},
		"deploy": map[string]any{"pages": "write", "id-token": "write"},
	}
	for _, name := range names {
		job := wf.Jobs[name]
		// The exact condition: always() or failure() in it would run the job after a failure.
		if job.If != onTheMirror {
			probs = append(probs, fmt.Sprintf("the %s job runs if %q, want the mirror only", name, job.If))
		}
		if !reflect.DeepEqual(job.Permissions, rights[name]) {
			probs = append(probs, fmt.Sprintf("the %s job has the rights %v, want %v", name, job.Permissions, rights[name]))
		}
		if job.ContinueOnError != nil {
			probs = append(probs, fmt.Sprintf("the %s job continues on error", name))
		}
		probs = append(probs, hidingProblems("the "+name+" job", job.Defaults, job.Env)...)
		for _, s := range job.Steps {
			probs = append(probs, hidingProblems(fmt.Sprintf("the step %q", s.Name+s.Uses), nil, s.Env)...)
			if s.If != "" || s.ContinueOnError != nil || s.Shell != "" {
				probs = append(probs, fmt.Sprintf("the step %q can be skipped or hide a failure", s.Name+s.Uses))
			}
		}
	}

	build, deploy := wf.Jobs["build"].Steps, wf.Jobs["deploy"]
	step := func(steps []ciStep, match func(ciStep) bool) int { return slices.IndexFunc(steps, match) }
	uses := func(action string) func(ciStep) bool {
		return func(s ciStep) bool { return strings.HasPrefix(s.Uses, action) }
	}
	checkout := step(build, uses("actions/checkout@"))
	check := step(build, func(s ciStep) bool { return strings.TrimSpace(s.Run) == "make site-check" })
	upload := step(build, uses(uploadAction))
	if checkout < 0 || build[checkout].With["ref"] != "main" {
		probs = append(probs, "the build job does not check out the tip of main")
	}
	if check < checkout || check < 0 || upload < check {
		probs = append(probs, "the build job does not run make site-check, and only it, between the checkout and the upload")
	}
	if upload >= 0 && build[upload].With["path"] != "site/public" {
		probs = append(probs, "the build job does not upload site/public, what make site-check builds")
	}
	if deploy.Needs != "build" || step(build, uses(deployAction)) >= 0 || step(deploy.Steps, uses(deployAction)) < 0 {
		probs = append(probs, "the deployment is not in the deploy job alone, after the build job")
	}
	return probs, nil
}

// TestPagesProblems holds the checks of the Pages workflow on workflows of its own.
func TestPagesProblems(t *testing.T) {
	const good = `on:
  push:
    branches: [main]
concurrency:
  group: pages
  cancel-in-progress: ` + cancelsUnlessRerun + `
jobs:
  build:
    if: ` + onTheMirror + `
    permissions:
      contents: read
    steps:
      - uses: actions/checkout@v4
        with:
          ref: main
      - run: make site-check
      - uses: actions/upload-pages-artifact@v4
        with:
          path: site/public
  deploy:
    needs: build
    if: ` + onTheMirror + `
    permissions:
      pages: write
      id-token: write
    steps:
      - uses: actions/deploy-pages@v4
`
	tests := []struct {
		name, old, new string // the change to the good workflow
		want           string // a substring of the one problem; none when empty
	}{
		{"as it should be", "", "", ""},
		{"by hand too", "on:\n", "on:\n  workflow_dispatch:\n", "want a push to main only"},
		{"every branch", "    branches: [main]\n", "", "want a push to main only"},
		{"some pushes", "[main]\n", "[main]\n    paths: [docs/**]\n", "want a push to main only"},
		{"runs that wait", cancelsUnlessRerun, "false", "cancel-in-progress is false"},
		{"an old run started again that cancels a newer one", cancelsUnlessRerun, "true", "cancel-in-progress is true"},
		{"a group for each run", "group: pages", "group: ${{ github.run_id }}", "do not share one concurrency group"},
		{"any repository", " && github.repository == 'davidterranova/ai-harness'\n    permissions:\n      contents", "\n    permissions:\n      contents", "the build job runs if"},
		{"a deployment after a failure", "    needs: build\n    if: ", "    needs: build\n    if: always() && ", "the deploy job runs if"},
		{"a right too many", "contents: read", "contents: write", "the build job has the rights"},
		{"the default rights", "    permissions:\n      contents: read\n", "", "the build job has the rights"},
		{"a right of the deployment missing", "      id-token: write\n", "", "the deploy job has the rights"},
		{"a secret", "path: site/public", "path: site/public\n          token: ${{ secrets.PAGES }}", "reads a secret"},
		{"another job", "jobs:\n", "jobs:\n  other:\n    steps: []\n", "want build and deploy"},
		{"a job that continues", "    needs: build\n", "    needs: build\n    continue-on-error: true\n", "the deploy job continues on error"},
		{"a check that continues", "site-check\n", "site-check\n        continue-on-error: true\n", "can be skipped or hide"},
		{"a check that cannot fail", "make site-check", "make site-check || true", "does not run make site-check"},
		{"no check", "make site-check", "make site-build", "does not run make site-check"},
		{"options of make", "jobs:\n", "env:\n  MAKEFLAGS: -i\njobs:\n", "sets MAKEFLAGS"},
		{"the commit of the push", "          ref: main\n", "          fetch-depth: 1\n", "the tip of main"},
		{"another directory", "site/public", "site", "does not upload site/public"},
		{"a deployment that does not wait", "    needs: build\n", "", "after the build job"},
		{"no deployment", "actions/deploy-pages@v4", "actions/checkout@v4", "after the build job"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(good, tt.old) {
				t.Fatalf("the workflow has no %q", tt.old)
			}
			probs, err := pagesProblems([]byte(strings.Replace(good, tt.old, tt.new, 1)))
			if err != nil {
				t.Fatal(err)
			}
			if tt.want == "" {
				if len(probs) > 0 {
					t.Fatalf("problems %q, want none", probs)
				}
				return
			}
			if len(probs) != 1 || !strings.Contains(probs[0], tt.want) {
				t.Fatalf("problems %q, want one with %q", probs, tt.want)
			}
		})
	}
}

// pagesWorkflow is the text of the Pages workflow; without the file, the test waits for the CI handoff of
// #766 (handofftest).
func pagesWorkflow(t *testing.T) []byte {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "pages.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		handofftest.Missing(t, 766, "there is no .github/workflows/pages.yaml")
	}
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// AC-7, AC-8 of #766.
func TestPagesWorkflow(t *testing.T) {
	probs, err := pagesProblems(pagesWorkflow(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range probs {
		t.Error(p)
	}
}

// EC-3 of #766: the step before the deployment, run with a fake git, lets only the tip of main through:
// "Re-run failed jobs" on an old run deploys what that run built.
func TestPagesRefusesAnOlderSite(t *testing.T) {
	job, err := jobNamed(pagesWorkflow(t), "deploy")
	if err != nil {
		t.Fatal(err)
	}
	if job == nil || len(job.Steps) != 2 || job.Steps[0].Run == "" || !strings.HasPrefix(job.Steps[1].Uses, deployAction) {
		t.Fatal("the deploy job is not a script, then the deployment")
	}
	tests := []struct {
		name, git string // the script of the fake git
		log       string // what a refusal says; none when the step passes
	}{
		{"the tip of main", `printf 'new\trefs/heads/main\n'`, ""},
		{"main has moved", `printf 'newer\trefs/heads/main\n'`, "main is at newer"},
		{"main cannot be read", "exit 128", "cannot read the tip of main"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bin := t.TempDir()
			fake := "#!/bin/sh\n[ \"$*\" = 'ls-remote https://github.com/o/r refs/heads/main' ] || exit 2\n" + tt.git + "\n"
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte(fake), 0o755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("sh", "-e", "-c", job.Steps[0].Run)
			cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"GITHUB_SERVER_URL=https://github.com", "GITHUB_REPOSITORY=o/r", "BUILT=new")
			out, err := cmd.CombinedOutput()
			if (err != nil) != (tt.log != "") || !strings.Contains(string(out), tt.log) {
				t.Errorf("the step ended with %v and said %q, want %q", err, out, tt.log)
			}
		})
	}
}
