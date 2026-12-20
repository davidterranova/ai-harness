package agent

import (
	"strings"
	"testing"
)

const sizedImplementerYAML = `
name: implementer
description: implements
prompt: prompts/assistant.md
model: claude-opus-5-5
effort: medium
tools: { allow: [Read] }
can: { open_pr: true }
`

// sizedFS is a harness directory with an implementer whose definition ends with mapLines.
func sizedFS(mapLines string) map[string]string {
	return map[string]string{"agents/implementer.yaml": sizedImplementerYAML + mapLines}
}

func TestModelBySizeIsRefused(t *testing.T) {
	tests := map[string]struct {
		files map[string]string
		want  []string
	}{
		"unknown key": {sizedFS("model_by_size:\n  tiny: {model: default}\n"),
			[]string{"agents/implementer.yaml", "model_by_size.tiny", "unknown key"}},
		"cell without a model": {sizedFS("model_by_size:\n  small: {effort: high}\n"),
			[]string{"agents/implementer.yaml", "model_by_size.small.model", "must name a model"}},
		"unknown alias": {sizedFS("model_by_size:\n  small: {model: turbo}\n"),
			[]string{"agents/implementer.yaml", "model_by_size.small.model", `"turbo"`}},
		"invalid effort": {sizedFS("model_by_size:\n  medium_designed: {model: default, effort: huge}\n"),
			[]string{"agents/implementer.yaml", "model_by_size.medium_designed.effort", `"huge"`}},
		"on an agent that neither opens a pull request nor reviews": {map[string]string{"agents/assistant.yaml": assistantYAML + "model_by_size:\n  small: {model: default}\n"},
			[]string{"agents/assistant.yaml", "model_by_size", "can.open_pr or can.review"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Load(harnessFS(tc.files))
			if err == nil {
				t.Fatal("Load accepted it")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q lacks %q", err, w)
				}
			}
		})
	}
}

func TestSized(t *testing.T) {
	cfg, err := Load(harnessFS(sizedFS("model_by_size:\n  small: {model: default, effort: high}\n  medium_designed: {model: claude-x-1}\n")))
	if err != nil {
		t.Fatal(err)
	}
	a, err := cfg.Agent("implementer")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name          string
		size          string
		designed      bool
		model, effort string
		ok            bool
	}{
		{"no size", "", false, "claude-opus-5-5", "medium", false},
		{"invalid size", "huge", false, "claude-opus-5-5", "medium", false},
		{"size in another case", "Small", false, "claude-opus-5-5", "medium", false},
		{"small cell", "small", false, "claude-sonnet-5-5", "high", true},
		{"small designed: no fallback to small", "small", true, "claude-opus-5-5", "medium", false},
		{"medium not listed", "medium", false, "claude-opus-5-5", "medium", false},
		{"medium designed keeps the effort", "medium", true, "claude-x-1", "medium", true},
		{"large not listed", "large", true, "claude-opus-5-5", "medium", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := a.Sized(tc.size, tc.designed)
			if ok != tc.ok || got.Model != tc.model || got.Effort != tc.effort {
				t.Fatalf("Sized = %s at %q, %v; want %s at %q, %v", got.Model, got.Effort, ok, tc.model, tc.effort, tc.ok)
			}
		})
	}
}

func TestModelBySizeInARepository(t *testing.T) {
	files := sizedFS("model_by_size:\n  small: {model: default, effort: high}\n")
	files["agents/reviewer.yaml"] = strings.NewReplacer("name: implementer", "name: reviewer", "open_pr", "review").Replace(sizedImplementerYAML) +
		"model_by_size:\n  small: {model: default}\n"
	cfg, err := Load(harnessFS(files))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name                   string
		repo                   RepoSettings
		implModel, implEffort  string
		reviewModel, implState string
	}{
		{"a repository alias replaces default", RepoSettings{Models: map[string]string{"default": "claude-sonnet-9"}},
			"claude-sonnet-9", "high", "claude-sonnet-9", "cell"},
		{"agents.implementer.model turns the implementer's map off", RepoSettings{Agents: map[string]RepoAgent{"implementer": {Settings: Settings{Model: "claude-x-1"}}}},
			"claude-x-1", "medium", "claude-sonnet-5-5", "off"},
		{"agents.implementer.effort turns the implementer's map off", RepoSettings{Agents: map[string]RepoAgent{"implementer": {Settings: Settings{Effort: "low"}}}},
			"claude-opus-5-5", "low", "claude-sonnet-5-5", "off"},
		{"other settings keep the map", RepoSettings{Agents: map[string]RepoAgent{"implementer": {Settings: Settings{MaxTurns: 3}}}},
			"claude-sonnet-5-5", "high", "claude-sonnet-5-5", "cell"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			merged, err := cfg.ForRepo(tc.repo)
			if err != nil {
				t.Fatal(err)
			}
			impl, _ := merged.Agent("implementer")
			got, ok := impl.Sized("small", false)
			if got.Model != tc.implModel || got.Effort != tc.implEffort || ok != (tc.implState == "cell") {
				t.Errorf("implementer = %s at %q (%v), want %s at %q (%s)", got.Model, got.Effort, ok, tc.implModel, tc.implEffort, tc.implState)
			}
			rev, _ := merged.Agent("reviewer")
			if got, ok := rev.Sized("small", false); !ok || got.Model != tc.reviewModel {
				t.Errorf("reviewer = %s (%v), want %s from its cell", got.Model, ok, tc.reviewModel)
			}
		})
	}
}

func TestCells(t *testing.T) {
	want := []string{"small", "small_designed", "medium", "medium_designed", "large", "large_designed"}
	if strings.Join(Cells, ",") != strings.Join(want, ",") {
		t.Fatalf("Cells = %v, want %v", Cells, want)
	}
	if CellName("medium", true) != "medium_designed" || CellName("large", false) != "large" {
		t.Fatal("CellName")
	}
}
