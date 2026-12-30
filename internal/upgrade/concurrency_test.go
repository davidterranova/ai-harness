package upgrade

import (
	"context"
	"strings"
	"testing"
)

// AC-8 of #745: a repository that removed the concurrency block by hand gets the shorter one back.
func TestUpgradeWritesTheConcurrencyBlockBack(t *testing.T) {
	f := onboarded(t, "v0.22.0")
	f.files[ProjectFile] = customProject
	before, rest, ok := strings.Cut(f.files[agentsFile], "\nconcurrency:\n")
	_, after, hasJobs := strings.Cut(rest, "\njobs:\n")
	if !ok || !hasJobs {
		t.Fatalf("no block to remove:\n%s", f.files[agentsFile])
	}
	f.files[agentsFile] = before + "\njobs:\n" + after

	if _, err := Run(context.Background(), f, catalog(t), opts("v0.22.1")); err != nil {
		t.Fatal(err)
	}
	got := f.commits["harness/upgrade-v0.22.1"][agentsFile]
	const want = "\nconcurrency:\n  group: ${{ format('agents-{0}-{1}', github.event_name, "
	if !strings.Contains(got, want) || !strings.Contains(got, "\n  cancel-in-progress: false\n") {
		t.Errorf("no concurrency block in the upgraded file:\n%s", got)
	}
}
