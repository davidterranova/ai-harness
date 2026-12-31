package upgrade

import (
	"context"
	"strings"
	"testing"
)

// AC-5, EC-9 and EC-10 of #794: a run at the installed version renders harness.yaml again for a changed
// ci_workflows, both when the key is set and when it is removed.
func TestUpgradeAtTheInstalledVersionFollowsCIWorkflows(t *testing.T) {
	const version, trigger = "v0.25.0", "  workflow_run:\n    types: [completed]\n    workflows:\n      - \"ci\"\n"
	const file = ".gitea/workflows/harness.yaml"
	f := onboarded(t, version)
	if strings.Contains(f.files[file], "workflow_run") {
		t.Fatal("the trigger is there before the key is set")
	}
	upgrade := func(setting string) string {
		t.Helper()
		f.files[ProjectFile] = customProject + setting
		rep, err := Run(context.Background(), f, catalog(t), opts(version))
		if err != nil || !rep.Opened {
			t.Fatalf("report %+v, %v", rep, err)
		}
		return f.commits["harness/upgrade-"+version][file]
	}
	got := upgrade("\nci_workflows: [ci]\n")
	if !strings.Contains(got, trigger) {
		t.Fatalf("harness.yaml lacks the trigger:\n%s", got)
	}

	f = onboarded(t, version)
	f.files[file] = got // merged
	if got := upgrade(""); got == "" || strings.Contains(got, "workflow_run") {
		t.Errorf("harness.yaml keeps the trigger of a removed key:\n%s", got)
	}
}
