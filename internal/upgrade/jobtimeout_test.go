package upgrade

import (
	"context"
	"strings"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/onboard"
)

// AC-6 of #719: an upgrade to a release whose engine refuses runners.agent.timeout writes nothing.
func TestUpgradeRefusesTheTimeoutForAReleaseWithoutIt(t *testing.T) {
	f := onboarded(t, "v0.20.0")
	f.files[ProjectFile] = customProject + "\nrunners:\n  agent:\n    timeout: 90m\n"
	_, err := Run(context.Background(), f, catalog(t), opts(onboard.LastWithoutTimeout))
	if err == nil || !strings.Contains(err.Error(), "runners.agent.timeout needs a release after v0.21.0") {
		t.Fatalf("err = %v", err)
	}
	if len(f.branches) != 0 || len(f.commits) != 0 || len(f.Pulls) != 0 {
		t.Errorf("branches %v, commits %v, %d pull requests; want none", f.branches, f.commits, len(f.Pulls))
	}
}

// AC-13 of #719: the upgrade writes the limit project.yaml asks for over one changed by hand.
func TestUpgradeOverwritesAHandWrittenTimeout(t *testing.T) {
	const byHand = "    timeout-minutes: 120\n"
	for name, tc := range map[string]struct{ runners, want string }{
		"no setting": {"", "    timeout-minutes: 55\n"},
		"a setting":  {"\nrunners:\n  agent:\n    timeout: 90m\n", "    timeout-minutes: 90\n"},
	} {
		t.Run(name, func(t *testing.T) {
			f := onboarded(t, "v0.21.0")
			f.files[ProjectFile] = customProject + tc.runners
			edited := strings.Replace(f.files[agentsFile], "    timeout-minutes: 55\n", byHand, 1)
			if edited == f.files[agentsFile] {
				t.Fatalf("no limit to edit:\n%s", edited)
			}
			f.files[agentsFile] = edited
			if _, err := Run(context.Background(), f, catalog(t), opts("v0.22.0")); err != nil {
				t.Fatal(err)
			}
			got := f.commits["harness/upgrade-v0.22.0"][agentsFile]
			if strings.Contains(got, byHand) || !strings.Contains(got, tc.want) {
				t.Errorf("want %q:\n%s", tc.want, got)
			}
		})
	}
}
