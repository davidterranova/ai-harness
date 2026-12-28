package agent

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// TestShippedChallenger holds FR-9 and NFR-2: the shipped challenger runs on the strong model at high
// effort with the refiner's tool lists, allows nothing that writes, and has no capability (AC-9).
func TestShippedChallenger(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := cfg.Agent("challenger")
	if err != nil {
		t.Fatal(err)
	}
	refiner, err := cfg.Agent("refiner")
	if err != nil {
		t.Fatal(err)
	}
	strong, err := cfg.ResolveModel("strong")
	if err != nil {
		t.Fatal(err)
	}
	if c.Model != strong || c.Effort != "high" {
		t.Errorf("model %q, effort %q; want %q, high", c.Model, c.Effort, strong)
	}
	if c.MaxTurns != refiner.MaxTurns || c.Timeout != refiner.Timeout {
		t.Errorf("limits %d turns, %s; want the refiner's %d, %s", c.MaxTurns, c.Timeout, refiner.MaxTurns, refiner.Timeout)
	}
	if !slices.Equal(c.Allow, refiner.Allow) || !slices.Equal(c.Deny, refiner.Deny) {
		t.Errorf("tools allow %v deny %v; want the refiner's allow %v deny %v", c.Allow, c.Deny, refiner.Allow, refiner.Deny)
	}
	if c.CanComment || c.CanOpenPR || c.CanReview || c.CanReproduce || c.CanRefine || c.CanDesign {
		t.Errorf("the challenger has a capability: %+v", c)
	}
	if c.Delegate {
		t.Error("the challenger delegates; only the implementer does")
	}
	for _, tool := range []string{"Edit", "Write", "MultiEdit", "NotebookEdit", "WebFetch", "WebSearch", "Read(//proc/**)"} {
		if slices.Contains(c.Allow, tool) {
			t.Errorf("the challenger allows %q", tool)
		}
	}
	for _, tool := range []string{"Edit", "Write", "NotebookEdit", "WebFetch", "WebSearch", "Read(//proc/**)"} {
		if !slices.Contains(c.Deny, tool) && !slices.Contains(engineDenied, tool) {
			t.Errorf("the challenger does not deny %q", tool)
		}
	}
	for _, rule := range c.Allow {
		if strings.HasPrefix(rule, "Bash(") && !strings.HasPrefix(rule, "Bash(git log") && !strings.HasPrefix(rule, "Bash(git show") &&
			!strings.HasPrefix(rule, "Bash(git diff") && !strings.HasPrefix(rule, "Bash(git ls-files") && !strings.HasPrefix(rule, "Bash(ls") {
			t.Errorf("the challenger allows the command rule %q, which may write", rule)
		}
	}
}

func readPrompt(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../harness/prompts/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestChallengerPrompt holds FR-13, FR-14, FR-12, NFR-6 and the report format the engine parses
// (AC-14).
func TestChallengerPrompt(t *testing.T) {
	text := readPrompt(t, "challenger.md")
	tests := map[string][]string{
		"the three readers": {"implementer", "reviewer of the pull request", "operator"},
		"the seven lenses (FR-13)": {
			"run twice", "two at once", "difference between the git platforms", "onboarded repositories", "docs/releases.md",
			"contradicts", "cannot be checked", "costs much", "stricter than the goal needs",
		},
		"the finding rules (FR-14)": {
			"names the concrete failure it prevents",
			"removes or relaxes something the author asked for is a `cut`",
			"decided in the discussion",
			"can only be an `escalate`",
			"The rest a person must decide is an escalate",
		},
		"principles and language": {".ai-harness/principles.md", "Cite it", "language of the ticket"},
		"the report format":       {"FINDINGS: none", "F-1 amend", "Part:", "IDs:", "Failure:", "Proposed:", "At most 6 findings", "`NEEDS_INPUT:` as unusable"},
		"read only":               {"You only read"},
		"steps outside the sandbox (#654)": {
			"**An unverifiable criterion**", "a requirement or a criterion that only a step outside the agents' sandbox can meet",
			"to a `- For a person:` line under `## Out of scope` is an `amend`", "keeps its ID in its list",
		},
	}
	for name, wants := range tests {
		t.Run(name, func(t *testing.T) {
			for _, want := range wants {
				if !strings.Contains(text, want) {
					t.Errorf("challenger prompt misses %q", want)
				}
			}
		})
	}
}

// TestRefinerStepsForAPersonRules holds #654: the shared rules, which the refine-ticket skill gets
// too, say what an agent run cannot do, where its steps go and when to ask for a result; the TLDR and
// amend rules come after shared:end.
func TestRefinerStepsForAPersonRules(t *testing.T) {
	shared, own, ok := strings.Cut(readPrompt(t, "refiner.md"), "<!-- shared:end -->")
	if !ok {
		t.Fatal("refiner prompt has no shared:end")
	}
	tests := map[string]struct {
		part  string
		wants []string
	}{
		"the sandbox's limits (FR-1)": {shared, []string{
			"the checkout and the repository's toolchain", "no Claude login", "no access to the git platform",
			"no network host but those the repository's sandbox allows",
		}},
		"no requirement met only outside it, and its line (FR-2, FR-3)": {shared, []string{
			"no requirement and no acceptance criterion that only a step outside that sandbox can meet",
			"under `## Out of scope`, as `- For a person: <the step, its command, and what its result decides>`",
		}},
		"both cases of a missing result (FR-4, FR-5, EC-2)": {shared, []string{
			"When the whole change depends on such a result", "ask for it before you refine",
			"When only part of the change depends on the result, refine the part that can be built now", "follow-up ticket",
			"When the ticket or the discussion holds the result, use it and do not ask",
		}},
		"the implementer's work (FR-6, EC-4)": {shared, []string{
			"Writing an opt-in test suite, even one that only a person can run, stays the implementer's work",
			"So does a change to CI files",
		}},
		"ok is no result (EC-1)":                     {shared, []string{"says how to produce the result, and never states one", "A reply `ok` does not answer it"}},
		"ok is no result, in the reply rules (EC-1)": {own, []string{"`ok` holds no result, so ask that question again"}},
		"the TLDR (FR-7)":                            {own, []string{"`For a person` steps, name them in the `TLDR:`, on lines marked 👉"}},
		"a moved item keeps its ID (FR-11, EC-3)": {own, []string{
			"`For a person` line does not remove what the author asked for",
			"Keep the ID of the moved requirement or criterion defined in its list",
		}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			for _, want := range tc.wants {
				if !strings.Contains(tc.part, want) {
					t.Errorf("refiner prompt misses %q there", want)
				}
			}
		})
	}
}

// TestRefinerAmendRulesAfterSharedEnd holds FR-21 and NFR-7: the amend rules are in the refiner's
// prompt, after shared:end, so the refine-ticket skill does not get them (AC-24).
func TestRefinerAmendRulesAfterSharedEnd(t *testing.T) {
	text := readPrompt(t, "refiner.md")
	end := strings.Index(text, "<!-- shared:end -->")
	if end < 0 {
		t.Fatal("refiner prompt has no shared:end")
	}
	for _, want := range []string{
		"## Findings to apply",
		"Change only what the findings ask, plus what that change makes necessary",
		"Keep every ID",
		"removes or relaxes something the author asked for",
		"overturns a point a person decided in the discussion",
		"F-<n> applied",
		"F-<n> declined: <one-line reason>",
		"FINDINGS:",
	} {
		i := strings.Index(text, want)
		switch {
		case i < 0:
			t.Errorf("refiner prompt misses %q", want)
		case i < end:
			t.Errorf("%q comes before shared:end, so the refine-ticket skill would get it", want)
		}
	}
}
