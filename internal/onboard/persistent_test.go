package onboard

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

// fakeHarness stands in for the engine: `clone` refuses a directory that is not empty, as git does,
// and every other command needs the project config in its working directory. `--plan` answers.
const fakeHarness = `#!/bin/sh
set -e
if [ "$1" = clone ]; then
  for dir in "$@"; do :; done
  if [ -n "$(ls -A "$dir" 2>/dev/null)" ]; then echo "$dir is not empty" >&2; exit 128; fi
  mkdir -p "$dir/.ai-harness"
  echo "workflows: {}" > "$dir/.ai-harness/project.yaml"
  exit 0
fi
test -f .ai-harness/project.yaml
echo "$1" >> "$CALLS"
if [ "$2" = --plan ]; then echo due=true; fi
`

var expression = regexp.MustCompile(`\$\{\{[^}]*\}\}`)

// TestWorkflowsRunOnARunnerThatKeepsItsFiles runs the steps after the install twice on the same
// machine, in a workspace an earlier job left unusable, as a self-hosted runner without a container
// does.
func TestWorkflowsRunOnARunnerThatKeepsItsFiles(t *testing.T) {
	tests := []struct {
		name, file string
		want       string // the engine commands of one run
	}{
		{"agents", "agents.yaml", "dispatch\n"},
		{"board sync", "harness.yaml", "sync-issue\nsync-pull\nreconcile\n"},
	}
	for _, p := range []forge.Platform{forge.NewMemory(workflow.ExclusiveScopes), githubLike{}} {
		for _, tt := range tests {
			t.Run(p.Kind()+" "+tt.name, func(t *testing.T) {
				var content string
				for path, c := range renderWith(t, p, project.Runners{}) {
					if filepath.Base(path) == tt.file {
						content = c
					}
				}
				root := t.TempDir()
				bin, tmp, workspace := filepath.Join(root, "bin"), filepath.Join(root, "tmp"), filepath.Join(root, "work")
				installFakeHarness(t, bin, tmp)
				if err := os.Mkdir(workspace, 0o755); err != nil {
					t.Fatal(err)
				}
				// The runner already has bwrap, as after the first job: the sandbox step installs nothing.
				if err := os.WriteFile(filepath.Join(bin, "bwrap"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
					t.Fatal(err)
				}
				// A file, not a read-only directory: root, which runs CI, would write into the latter.
				if err := os.WriteFile(filepath.Join(workspace, ".ai-harness"), nil, 0o444); err != nil {
					t.Fatal(err)
				}
				calls := filepath.Join(root, "calls")
				for range 2 {
					runSteps(t, parseJob(t, content).Steps[1:], workspace, []string{
						"PATH=" + pathWith(bin), "TMPDIR=" + tmp, "CALLS=" + calls,
					})
				}
				got, err := os.ReadFile(calls)
				if err != nil || string(got) != tt.want+tt.want {
					t.Errorf("the engine ran %q (%v), want %q twice", got, err, tt.want)
				}
				if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
					t.Errorf("the job left %v behind (%v)", left, err)
				}
			})
		}
	}
}

// runSteps runs the steps as a runner does: each in its own shell, in the workspace, with the
// variables earlier steps wrote to GITHUB_ENV. It ignores `if:`.
func runSteps(t *testing.T, steps []step, workspace string, env []string) {
	t.Helper()
	envFile := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(envFile, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, s := range steps {
		written, err := os.ReadFile(envFile)
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("sh", "-e", "-c", expression.ReplaceAllString(s.Run, "1"))
		cmd.Dir = workspace
		cmd.Env = append(append([]string{"GITHUB_ENV=" + envFile}, env...), strings.Fields(string(written))...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("step %q: %v\n%s", s.Name, err, out)
		}
	}
}

// installFakeHarness puts the engine's stand-in in bin, and makes tmp.
func installFakeHarness(t *testing.T, bin, tmp string) {
	t.Helper()
	for _, dir := range []string{bin, tmp} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "harness"), []byte(fakeHarness), 0o755); err != nil {
		t.Fatal(err)
	}
}

func pathWith(bin string) string { return bin + string(os.PathListSeparator) + os.Getenv("PATH") }

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func entries(t *testing.T, dir string) []os.DirEntry {
	t.Helper()
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return left
}
