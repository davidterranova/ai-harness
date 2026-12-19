package agent

import (
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"
)

// agentsWithoutEffort names the agents of cfg that resolve to an empty effort, which leaves their
// runs at the Claude CLI's default.
func agentsWithoutEffort(t *testing.T, cfg Config) []string {
	t.Helper()
	var names []string
	for _, n := range cfg.Names() {
		a, err := cfg.Agent(n)
		if err != nil {
			t.Fatal(err)
		}
		if a.Effort == "" {
			names = append(names, n)
		}
	}
	return names
}

// checkEveryAgentNamesAnEffort loads the catalog in fsys, as Load and as ForRepo with no repository
// settings, and returns the names of the agents left at the CLI's default effort.
func checkEveryAgentNamesAnEffort(t *testing.T, fsys fs.FS) []string {
	t.Helper()
	cfg, err := Load(fsys)
	if err != nil {
		t.Fatal(err)
	}
	merged, err := cfg.ForRepo(RepoSettings{})
	if err != nil {
		t.Fatal(err)
	}
	missing := agentsWithoutEffort(t, cfg)
	for _, n := range agentsWithoutEffort(t, merged) {
		if !slices.Contains(missing, n) {
			missing = append(missing, n)
		}
	}
	return missing
}

// TestShippedAgentsNameAnEffort (#331, FR-7, AC-8, NFR-4, EC-5): every agent of the shipped catalog
// runs at an effort the harness names, never at the CLI's default.
func TestShippedAgentsNameAnEffort(t *testing.T) {
	if missing := checkEveryAgentNamesAnEffort(t, os.DirFS("../../harness")); len(missing) > 0 {
		t.Errorf("agents %s resolve to an empty effort: set defaults.effort in harness/claude.yaml or effort in their definition", strings.Join(missing, ", "))
	}
}

// AC-9, EC-5: the check fails on a catalog whose claude.yaml has no defaults.effort, and names the
// agent whose definition sets none.
func TestEffortCheckNamesTheAgent(t *testing.T) {
	missing := checkEveryAgentNamesAnEffort(t, harnessFS(nil))
	if !slices.Equal(missing, []string{"assistant"}) {
		t.Errorf("missing = %v, want [assistant]", missing)
	}
	withDefault := harnessFS(map[string]string{"claude.yaml": strings.Replace(claudeYAML, "timeout: 30m", "timeout: 30m, effort: medium", 1)})
	if missing := checkEveryAgentNamesAnEffort(t, withDefault); len(missing) > 0 {
		t.Errorf("with defaults.effort, missing = %v, want none", missing)
	}
}

// AC-6, AC-13, AC-14, AC-18, FR-6, FR-11, NFR-1: on the shipped catalog, the four agents without an
// effort of their own start the CLI with --effort medium, the harness default, on their own model or
// a remapped one; the repository's levels still win, and the refiner, architect and challenger keep
// high.
func TestShippedAgentsEffort(t *testing.T) {
	cfg, err := Load(os.DirFS("../../harness"))
	if err != nil {
		t.Fatal(err)
	}
	four := []string{"implementer", "reviewer", "reproducer", "assistant"}
	tests := map[string]struct {
		r    RepoSettings
		want map[string]string
	}{
		"no settings": {RepoSettings{}, map[string]string{
			"implementer": "medium", "reviewer": "medium", "reproducer": "medium", "assistant": "medium",
			"refiner": "high", "architect": "high", "challenger": "high",
		}},
		"a remapped model": {RepoSettings{
			Models: map[string]string{"strong": "claude-strong-9"},
			Agents: map[string]RepoAgent{"assistant": {Settings: Settings{Model: "xstrong"}}},
		}, map[string]string{"implementer": "medium", "reviewer": "medium", "assistant": "medium"}},
		"claude.defaults.effort": {RepoSettings{Defaults: Settings{Effort: "low"}}, map[string]string{
			"implementer": "low", "reviewer": "low", "reproducer": "low", "assistant": "low",
			"refiner": "high", "architect": "high", "challenger": "high",
		}},
		"agents.<name>.effort": {RepoSettings{Agents: map[string]RepoAgent{"implementer": {Settings: Settings{Effort: "xhigh"}}}}, map[string]string{
			"implementer": "xhigh", "reviewer": "medium",
		}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			merged, err := cfg.ForRepo(tt.r)
			if err != nil {
				t.Fatal(err)
			}
			for n, want := range tt.want {
				a, err := merged.Agent(n)
				if err != nil {
					t.Fatal(err)
				}
				if a.Effort != want {
					t.Errorf("%s effort = %q, want %q", n, a.Effort, want)
				}
				if !slices.Contains(four, n) {
					continue
				}
				args := Args(Request{Agent: a}, InputFiles{})
				if i := slices.Index(args, "--effort"); i < 0 || i+1 >= len(args) || args[i+1] != want {
					t.Errorf("%s args %v: want --effort %s", n, args, want)
				}
			}
		})
	}
}
