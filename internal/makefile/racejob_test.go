package makefile

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/handofftest"
)

// ciStep is a step of a job of a workflow, as far as the checks of the race, site and Pages jobs read it.
type ciStep struct {
	With            map[string]any    `yaml:"with"`
	Name            string            `yaml:"name"`
	ID              string            `yaml:"id"`
	Uses            string            `yaml:"uses"`
	If              string            `yaml:"if"`
	Run             string            `yaml:"run"`
	Shell           string            `yaml:"shell"`
	Env             map[string]string `yaml:"env"`
	ContinueOnError any               `yaml:"continue-on-error"`
}

// ciJob is a job of a workflow: its decoded fields, and its node to look for any secret it reads.
type ciJob struct {
	Permissions     any               `yaml:"permissions"`
	RunsOn          any               `yaml:"runs-on"`
	If              string            `yaml:"if"`
	Needs           any               `yaml:"needs"`
	Defaults        any               `yaml:"defaults"`
	Env             map[string]string `yaml:"env"`
	ContinueOnError any               `yaml:"continue-on-error"`
	Steps           []ciStep          `yaml:"steps"`
	node            yaml.Node
}

// raceJob is the race job of the workflow text; nil when it has none.
func raceJob(text []byte) (*ciJob, error) { return jobNamed(text, "race") }

// jobNamed is the job of that name of the workflow text; nil when it has none.
func jobNamed(text []byte, name string) (*ciJob, error) {
	var wf struct {
		Jobs map[string]yaml.Node `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(text, &wf); err != nil {
		return nil, fmt.Errorf("parse the workflow: %w", err)
	}
	node, ok := wf.Jobs[name]
	if !ok {
		return nil, nil
	}
	job := &ciJob{node: node}
	if err := node.Decode(job); err != nil {
		return nil, fmt.Errorf("decode the %s job: %w", name, err)
	}
	return job, nil
}

// labels are the runner labels of runs-on, a string or a list.
func (j *ciJob) labels() []string {
	switch v := j.RunsOn.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, l := range v {
			out = append(out, fmt.Sprint(l))
		}
		return out
	}
	return nil
}

// secretRefs lists the scalars of the node that read a secret.
func secretRefs(n *yaml.Node) []string {
	var out []string
	if n.Kind == yaml.ScalarNode && strings.Contains(n.Value, "secrets.") {
		out = append(out, n.Value)
	}
	for _, c := range n.Content {
		out = append(out, secretRefs(c)...)
	}
	return out
}

// raceJobProblems lists what keeps the race job from standing for `make test-race`, whose command is
// cmd: it runs on amd64 only, runs cmd, never lets a failure pass, and reads no secret.
func raceJobProblems(job *ciJob, cmd string) []string {
	var probs []string
	labels := job.labels()
	if len(labels) != 1 || labels[0] != "amd64" {
		probs = append(probs, fmt.Sprintf("the race job runs on %q, want amd64 only (the race detector cannot run on the Pi)", strings.Join(labels, ", ")))
	}
	runs := false
	for _, s := range job.Steps {
		for _, l := range strings.Split(s.Run, "\n") {
			if strings.TrimSpace(l) == cmd {
				runs = true
			}
		}
		if s.ContinueOnError != nil && fmt.Sprint(s.ContinueOnError) != "false" {
			probs = append(probs, fmt.Sprintf("the step %q of the race job continues on error", s.Name))
		}
	}
	if !runs {
		probs = append(probs, fmt.Sprintf("no step of the race job runs %q, the command of make test-race", cmd))
	}
	if job.ContinueOnError != nil && fmt.Sprint(job.ContinueOnError) != "false" {
		probs = append(probs, "the race job continues on error")
	}
	for _, s := range secretRefs(&job.node) {
		probs = append(probs, fmt.Sprintf("the race job reads a secret: %q", s))
	}
	return probs
}

// TestRaceJobProblems holds the checks of the race job on workflows of its own (AC-10, AC-14 of #509).
func TestRaceJobProblems(t *testing.T) {
	const cmd = "go test -race ./..."
	tests := []struct {
		name string
		yaml string
		want []string // substrings of the problems; none when empty
	}{
		{"amd64 and the command", `
jobs:
  race:
    runs-on: amd64
    steps:
      - name: Race
        run: go test -race ./...
`, nil},
		{"ubuntu-latest", `
jobs:
  race:
    runs-on: ubuntu-latest
    steps:
      - run: go test -race ./...
`, []string{`runs on "ubuntu-latest"`}},
		{"amd64 among other labels", `
jobs:
  race:
    runs-on: [amd64, ubuntu-latest]
    steps:
      - run: go test -race ./...
`, []string{`runs on "amd64, ubuntu-latest"`}},
		{"another command", `
jobs:
  race:
    runs-on: amd64
    steps:
      - run: go test ./...
`, []string{`runs "go test -race ./..."`}},
		{"a failure that passes", `
jobs:
  race:
    runs-on: amd64
    steps:
      - name: Race
        continue-on-error: true
        run: go test -race ./...
`, []string{`"Race" of the race job continues on error`}},
		{"a secret", `
jobs:
  race:
    runs-on: amd64
    steps:
      - run: go test -race ./...
        env:
          TOKEN: ${{ secrets.AI_BOT_TOKEN }}
`, []string{"reads a secret"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job, err := raceJob([]byte(tt.yaml))
			if err != nil || job == nil {
				t.Fatalf("raceJob: %v, %v", job, err)
			}
			probs := raceJobProblems(job, cmd)
			if len(probs) != len(tt.want) {
				t.Fatalf("problems %q, want %d matching %q", probs, len(tt.want), tt.want)
			}
			for i, w := range tt.want {
				if !strings.Contains(probs[i], w) {
					t.Errorf("problem %q, want %q", probs[i], w)
				}
			}
		})
	}
	if job, err := raceJob([]byte("jobs:\n  test:\n    runs-on: ubuntu-latest\n")); err != nil || job != nil {
		t.Errorf("a workflow with no race job: %v, %v", job, err)
	}
}

// ciRaceJob is the race job of .gitea/workflows/ci.yaml; without one, the test waits for the CI handoff
// of #509 (handofftest).
func ciRaceJob(t *testing.T) *ciJob {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", ".gitea", "workflows", "ci.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	job, err := raceJob(b)
	if err != nil {
		t.Fatal(err)
	}
	if job == nil {
		handofftest.Missing(t, 509, "ci.yaml has no race job")
	}
	return job
}

// #509 FR-6, NFR-2: CI's race job runs the command of `make test-race`, on amd64, with no secret.
func TestCIRaceJobRunsTestRace(t *testing.T) {
	job := ciRaceJob(t)
	out, err := runMake(t, "-n", "test-race")
	if err != nil {
		t.Fatalf("make -n test-race: %v\n%s", err, out)
	}
	// The line of the command, without the "Entering directory" lines of a make run from make.
	var cmd string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "go test") {
			cmd = strings.TrimSpace(l)
		}
	}
	if cmd != "go test -race ./..." {
		t.Fatalf("make -n test-race runs %q:\n%s", cmd, out)
	}
	for _, p := range raceJobProblems(job, cmd) {
		t.Error(p)
	}
}

// #509 FR-3, NFR-3, EC-4: the race job's "Go changes" step, run in a scratch repository, runs the race
// test on a change to Go code or when it cannot diff with the base, skips it otherwise, and logs the
// base and why.
func TestCIRaceJobSkipsWithoutGoChanges(t *testing.T) {
	job := ciRaceJob(t)
	var script string
	for _, s := range job.Steps {
		if s.ID == "changes" {
			script = s.Run
		}
	}
	if script == "" {
		t.Fatal("the race job has no step with id changes")
	}
	for _, s := range job.Steps {
		if s.Run == "go test -race ./..." && s.If != "steps.changes.outputs.run == 'true'" {
			t.Errorf("the race step runs on %q, want the output of the changes step", s.If)
		}
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	tests := []struct {
		name    string
		event   string
		baseRef string
		files   []string // the files the last commit changes; none for a repository of one commit
		run     bool
		log     []string
	}{
		{"docs only", "pull_request", "main", []string{"docs/usage.md"}, false, []string{"skipped the race run", "no change to *.go", "base origin/main"}},
		{"YAML outside ci.yaml", "pull_request", "main", []string{"harness/claude.yaml", ".gitea/workflows/image.yaml"}, false, []string{"skipped"}},
		{"a Go file", "pull_request", "main", []string{"internal/x/x.go"}, true, []string{"Go code changed since origin/main"}},
		{"go.sum", "pull_request", "main", []string{"go.sum"}, true, []string{"running the race test"}},
		{"ci.yaml", "pull_request", "main", []string{".gitea/workflows/ci.yaml"}, true, []string{"running the race test"}},
		{"a name that only holds .go", "pull_request", "main", []string{"docs/x.go.md"}, false, []string{"skipped"}},
		{"a push that changes go.mod", "push", "", []string{"go.mod"}, true, []string{"base HEAD~1", "Go code changed since HEAD~1"}},
		{"a docs push", "push", "", []string{"README.md"}, false, []string{"since HEAD~1"}},
		{"an unknown base", "pull_request", "gone", []string{"docs/usage.md"}, true, []string{"cannot diff with origin/gone"}},
		{"the first commit", "push", "", nil, true, []string{"cannot diff with HEAD~1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			git := func(args ...string) {
				t.Helper()
				cmd := exec.Command("git", args...)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
					"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.org", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.org")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
				}
			}
			write := func(name string) {
				t.Helper()
				p := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(tt.name+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			git("init", "-q")
			write("base.txt")
			git("add", "-A")
			git("commit", "-q", "-m", "base")
			if len(tt.files) > 0 {
				git("update-ref", "refs/remotes/origin/main", "HEAD")
				for _, f := range tt.files {
					write(f)
				}
				git("add", "-A")
				git("commit", "-q", "-m", "change")
			}
			output := filepath.Join(t.TempDir(), "output")
			cmd := exec.Command("sh", "-e", "-c", script)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
				"GITHUB_OUTPUT="+output, "GITHUB_EVENT_NAME="+tt.event, "GITHUB_BASE_REF="+tt.baseRef, "RUNNER_NAME=thinkcentre")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("the changes step failed: %v\n%s", err, out)
			}
			got, err := os.ReadFile(output)
			if err != nil {
				t.Fatal(err)
			}
			if want := fmt.Sprintf("run=%t\n", tt.run); string(got) != want {
				t.Errorf("output %q, want %q; log:\n%s", got, want, out)
			}
			for _, w := range append([]string{"runner thinkcentre"}, tt.log...) {
				if !strings.Contains(string(out), w) {
					t.Errorf("the log misses %q:\n%s", w, out)
				}
			}
		})
	}
}
