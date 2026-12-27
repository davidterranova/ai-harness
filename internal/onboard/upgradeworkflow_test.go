package onboard

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflow"
)

const upgradeWorkflow = ".gitea/workflows/harness-upgrade.yaml"

func renderAt(t *testing.T, version string) map[string]string {
	t.Helper()
	o := rendering()
	o.Version = version
	o.Runners = project.Runners{Sync: project.Runner{RunsOn: []string{"small"}, Container: "alpine:3"}}
	proj, err := projectConfig(catalog(t), o)
	if err != nil {
		t.Fatal(err)
	}
	files, err := Render(forge.NewMemory(workflow.ExclusiveScopes), catalog(t), proj, o, "main")
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestTheUpgradeWorkflowComesWithAnEngineThatHasTheCommand(t *testing.T) {
	if _, ok := renderAt(t, LastWithoutProposals)[upgradeWorkflow]; ok {
		t.Errorf("%s has no new-release command, so its daily job would fail", LastWithoutProposals)
	}
	raw := renderAt(t, "v0.16.0")[upgradeWorkflow]
	j := parseJob(t, raw)
	if j.RunsOn != "small" || j.Env["HARNESS_VERSION"] != "v0.16.0" || j.Env["FORGE_TOKEN"] != "${{ secrets.AI_BOT_TOKEN }}" {
		t.Errorf("job: %+v", j)
	}
	if strings.Contains(raw, "CLAUDE") || strings.Contains(raw, "ANTHROPIC") {
		t.Error("the job runs no agent: it must not get the Claude credential")
	}
}

// The step runs for real, with a fake harness and a fake curl: the new release's binary opens the
// pull request, and neither the old pin nor the job's path files reach its installer.
func TestTheProposeStep(t *testing.T) {
	j := parseJob(t, renderAt(t, "v0.16.0")[upgradeWorkflow])
	step := j.Steps[len(j.Steps)-1]
	tests := map[string]struct {
		newest, installer string
		want              string // what the harness binaries were called with
		fails             bool
	}{
		"nothing newer":     {"", "exit 9", "old new-release\n", false},
		"a newer release":   {"v0.17.0", "", "old new-release\nnew upgrade --propose --version v0.17.0 o/r\n", false},
		"the install fails": {"v0.17.0", "echo refused >&2; exit 1", "old new-release\n", true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write := func(path, content string) {
				t.Helper()
				p := filepath.Join(dir, path)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			write("old/harness", "#!/bin/sh\necho \"old $*\" >> \"$CALLS\"\necho \"$NEWEST\"\n")
			write("new/harness", "#!/bin/sh\necho \"new $*\" >> \"$CALLS\"\n")
			write("install.sh", "[ -z \"${GITHUB_PATH:-}${GITHUB_ENV:-}${HARNESS_SHA256SUMS:-}\" ] || exit 7\n[ \"$1\" = \"$NEWEST\" ] || exit 8\n"+tc.installer+"\necho \"export PATH=\\\"$NEWBIN:\\$PATH\\\"\"\n")
			// curl ... -o <file> <url>: checks the URL and serves the installer.
			write("old/curl", "#!/bin/sh\nwhile [ $# -gt 1 ]; do [ \"$1\" = -o ] && out=$2; shift; done\ncase $1 in */$NEWEST/install.sh) cp \"$INSTALLER\" \"$out\" ;; *) exit 6 ;; esac\n")
			cmd := exec.Command("bash", "-e", "-c", step.Run)
			cmd.Env = []string{
				"PATH=" + filepath.Join(dir, "old") + ":" + os.Getenv("PATH"), "TMPDIR=" + dir, "NEWEST=" + tc.newest,
				"CALLS=" + filepath.Join(dir, "calls"), "INSTALLER=" + filepath.Join(dir, "install.sh"), "NEWBIN=" + filepath.Join(dir, "new"),
				"GITHUB_PATH=" + filepath.Join(dir, "path"), "GITHUB_ENV=" + filepath.Join(dir, "env"),
				"HARNESS_VERSION=v0.16.0", "HARNESS_SHA256SUMS=" + testSums, "FORGE_REPO=o/r",
			}
			out, err := cmd.CombinedOutput()
			if (err != nil) != tc.fails {
				t.Fatalf("err = %v, want failure %t:\n%s", err, tc.fails, out)
			}
			calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
			if string(calls) != tc.want {
				t.Errorf("calls:\n%swant:\n%s%s", calls, tc.want, out)
			}
		})
	}
}
