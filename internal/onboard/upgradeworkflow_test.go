package onboard

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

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
		t.Errorf("%s has no new-release command, so its upgrade job would fail", LastWithoutProposals)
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

// AC-15, NFR-1: two runs are at most half an hour apart, all day and every day.
func TestTheUpgradeWorkflowRunsEveryHalfHour(t *testing.T) {
	var f struct {
		On struct {
			Schedule []struct {
				Cron string `yaml:"cron"`
			} `yaml:"schedule"`
		} `yaml:"on"`
	}
	if err := yaml.Unmarshal([]byte(renderAt(t, "v0.16.0")[upgradeWorkflow]), &f); err != nil || len(f.On.Schedule) != 1 {
		t.Fatalf("schedule %+v, %v; want one", f.On.Schedule, err)
	}
	cron := f.On.Schedule[0].Cron
	minutes, rest, _ := strings.Cut(cron, " ")
	if rest != "* * * *" {
		t.Fatalf("cron %q does not run in every hour", cron)
	}
	var at []int
	for _, m := range strings.Split(minutes, ",") {
		n, err := strconv.Atoi(m)
		if err != nil || n < 0 || n > 59 {
			t.Fatalf("cron %q: minute %q", cron, m)
		}
		at = append(at, n)
	}
	slices.Sort(at)
	longest := at[0] + 60 - at[len(at)-1] // over the hour
	for i := 1; i < len(at); i++ {
		longest = max(longest, at[i]-at[i-1])
	}
	if longest > 30 {
		t.Errorf("cron %q leaves %d minutes between two runs, want at most 30", cron, longest)
	}
}

// The step runs for real, with a fake harness and a fake curl: the new release's binary opens the
// pull request, and neither the old pin nor the job's path files reach its installer. When the look for
// a release fails, the job fails and proposes nothing (AC-24).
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
		"the look fails":    {"fail", "exit 9", "old new-release\n", true},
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
			write("old/harness", "#!/bin/sh\necho \"old $*\" >> \"$CALLS\"\n[ \"$NEWEST\" != fail ] || exit 1\necho \"$NEWEST\"\n")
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
