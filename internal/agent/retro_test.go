package agent

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestShippedRetro holds #435 FR-1, NFR-1 and NFR-2: the retro runs on the strong model at high effort,
// 40 turns and 20 minutes, reads only, denies what the challenger denies, and has no capability (AC-28).
func TestShippedRetro(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := cfg.Agent("retro")
	if err != nil {
		t.Fatal(err)
	}
	challenger, err := cfg.Agent("challenger")
	if err != nil {
		t.Fatal(err)
	}
	strong, err := cfg.ResolveModel("strong")
	if err != nil {
		t.Fatal(err)
	}
	if r.Model != strong || r.Effort != "high" || r.MaxTurns != 40 || r.Timeout != 20*time.Minute {
		t.Errorf("model %q, effort %q, %d turns, %s", r.Model, r.Effort, r.MaxTurns, r.Timeout)
	}
	if !slices.Equal(r.Allow, []string{"Read", "Grep", "Glob"}) || !slices.Equal(r.Deny, challenger.Deny) {
		t.Errorf("tools allow %v deny %v; want Read, Grep, Glob and the challenger's deny %v", r.Allow, r.Deny, challenger.Deny)
	}
	if r.CanComment || r.CanOpenPR || r.CanReview || r.CanReproduce || r.CanRefine || r.CanDesign || r.Delegate {
		t.Errorf("the retro has a capability: %+v", r)
	}
	for _, want := range []string{"RETRO: none — <one-line reason>", "ISSUE: <the issue's title", "## Eval plan", "harness eval",
		"Never repeat an issue", ".ai-harness/principles.md", "it is not resumed", "You only read", "`NEEDS_INPUT:` as unusable", problemLine} {
		if !strings.Contains(r.Prompt, want) {
			t.Errorf("retro prompt misses %q", want)
		}
	}
}
