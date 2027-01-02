package makefile

import (
	"os"
	"path/filepath"
	"testing"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/handofftest"
)

// #840 AC-23: the digest job takes the list of the retro's sources from the Actions variable, so that no
// file holds it. Without the line, the test waits for the CI handoff of #840.
func TestTheDigestJobTakesTheSourcesFromTheVariable(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".gitea", "workflows", "digest.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	job, err := jobNamed(b, "digest")
	if err != nil || job == nil {
		t.Fatalf("the digest job = %v, %v", job, err)
	}
	got, ok := job.Env["HARNESS_LEARN_REPOS"]
	if !ok {
		handofftest.Missing(t, 840, "the digest job of digest.yaml passes no HARNESS_LEARN_REPOS")
	}
	if want := "${{ vars.HARNESS_LEARN_REPOS }}"; got != want {
		t.Errorf("HARNESS_LEARN_REPOS is %q, want %q", got, want)
	}
}
