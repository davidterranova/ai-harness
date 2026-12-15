package upgrade

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// The constants stand for what image/Dockerfile builds; when it moves to another Go or another
// golangci-lint, these fail so that the migration of v0.13.0 repositories is chosen again.
func TestConstantsMatchTheRunnerImage(t *testing.T) {
	raw, err := os.ReadFile("../../image/Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	dockerfile := string(raw)

	goImages := regexp.MustCompile(`(?m)^(?:FROM|COPY --from=)\s*(golang:\S+)`).FindAllStringSubmatch(dockerfile, -1)
	if len(goImages) == 0 {
		t.Fatal("no golang image in image/Dockerfile")
	}
	for _, m := range goImages {
		if m[1] != GoAgentContainer {
			t.Errorf("image/Dockerfile uses %s, GoAgentContainer is %s", m[1], GoAgentContainer)
		}
	}

	lint := regexp.MustCompile(`(?m)^ARG GOLANGCI_LINT_VERSION=(\S+)`).FindStringSubmatch(dockerfile)
	if lint == nil {
		t.Fatal("no ARG GOLANGCI_LINT_VERSION in image/Dockerfile")
	}
	if lint[1] != GolangCILintVersion {
		t.Errorf("image/Dockerfile installs golangci-lint %s, GolangCILintVersion is %s", lint[1], GolangCILintVersion)
	}
}

func TestPlanMigration(t *testing.T) {
	tests := []struct {
		name       string
		d          Detection
		claudeAuth string
		runnersSet bool
		want       Migration // without Notes, checked apart
		notes      []string  // each must appear in a note
	}{
		{
			name:       "go keeps its labels and gets the Go image and golangci-lint",
			d:          Detection{ImageMode: true, Version: "v0.13.0-go", Toolchain: ToolchainGo, AgentRunsOn: []string{"agent"}, SyncRunsOn: []string{"ubuntu-latest"}},
			claudeAuth: "",
			want: Migration{
				AgentRunsOn:    []string{"agent"},
				SyncRunsOn:     []string{"ubuntu-latest"},
				AgentContainer: "golang:1.27-trixie",
				AgentSetup:     []string{goLintSetup},
				ClaudeAuth:     "oauth_token",
			},
			notes: []string{"runs-on agent kept", "runs-on ubuntu-latest kept", "public image golang:1.27-trixie", "golangci-lint v2.15.0", "claude.auth: oauth_token"},
		},
		{
			name:       "base has no container and no setup",
			d:          Detection{ImageMode: true, Version: "v0.13.0", Toolchain: ToolchainBase, AgentRunsOn: []string{"harness-agent"}, SyncRunsOn: []string{"harness-sync"}},
			claudeAuth: "",
			want:       Migration{AgentRunsOn: []string{"harness-agent"}, SyncRunsOn: []string{"harness-sync"}, ClaudeAuth: "oauth_token"},
			notes:      []string{"agent container: none", "must provide what the repository's checks need"},
		},
		{
			name:       "labels of a list are kept in order",
			d:          Detection{ImageMode: true, Toolchain: ToolchainBase, AgentRunsOn: []string{"self-hosted", "linux", "arm64"}, SyncRunsOn: []string{"self-hosted"}},
			claudeAuth: "",
			want:       Migration{AgentRunsOn: []string{"self-hosted", "linux", "arm64"}, SyncRunsOn: []string{"self-hosted"}, ClaudeAuth: "oauth_token"},
			notes:      []string{"runs-on self-hosted, linux, arm64 kept"},
		},
		{
			name:       "an existing claude.auth is kept and not announced",
			d:          Detection{ImageMode: true, Toolchain: ToolchainBase, AgentRunsOn: []string{"a"}, SyncRunsOn: []string{"b"}},
			claudeAuth: "api_key",
			want:       Migration{AgentRunsOn: []string{"a"}, SyncRunsOn: []string{"b"}, ClaudeAuth: "api_key"},
		},
		{
			name:       "a missing file leaves its labels empty and says so",
			d:          Detection{ImageMode: true, Toolchain: ToolchainBase, AgentRunsOn: []string{"a"}},
			claudeAuth: "",
			want:       Migration{AgentRunsOn: []string{"a"}, ClaudeAuth: "oauth_token"},
			notes:      []string{"harness.yaml has no runs-on to keep"},
		},
		{
			name:       "runners already in project.yaml win: none is taken from the workflows",
			d:          Detection{ImageMode: true, Version: "v0.13.0-go", Toolchain: ToolchainGo, AgentRunsOn: []string{"agent"}, SyncRunsOn: []string{"ubuntu-latest"}},
			runnersSet: true,
			want:       Migration{ClaudeAuth: "oauth_token"},
			notes:      []string{"project.yaml already has them, so they win", "claude.auth: oauth_token"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := PlanMigration(tc.d, tc.claudeAuth, tc.runnersSet)
			notes := strings.Join(got.Notes, "\n")
			got.Notes = nil
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("migration = %+v, want %+v", got, tc.want)
			}
			for _, n := range tc.notes {
				if !strings.Contains(notes, n) {
					t.Errorf("notes do not contain %q:\n%s", n, notes)
				}
			}
		})
	}
}

// The setup runs in a `run:` block, where a failure of the download must fail the step.
func TestGoLintSetupDownloadsThenRunsTheScriptOfItsTag(t *testing.T) {
	const want = "curl -fsSL -o /tmp/golangci-lint-install.sh https://raw.githubusercontent.com/golangci/golangci-lint/v2.15.0/install.sh" +
		` && sh /tmp/golangci-lint-install.sh -b "$(go env GOPATH)/bin" v2.15.0`
	if goLintSetup != want {
		t.Errorf("goLintSetup = %s\nwant %s", goLintSetup, want)
	}
	if strings.Contains(goLintSetup, "| sh") || strings.Contains(goLintSetup, "HEAD") {
		t.Error("the setup must not pipe curl into sh, nor take the script of HEAD")
	}
}

func TestPlanMigrationDoesNotAnnounceAnExistingClaudeAuth(t *testing.T) {
	m := PlanMigration(Detection{ImageMode: true, Toolchain: ToolchainBase}, "api_key", false)
	if n := strings.Join(m.Notes, "\n"); strings.Contains(n, "claude.auth") {
		t.Errorf("notes announce a claude.auth that was already set:\n%s", n)
	}
}
