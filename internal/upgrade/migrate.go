package upgrade

import (
	"fmt"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/agent"
)

// What the go runner image (target go of image/Dockerfile) carried, which the migration gives back
// to the agent job: the Go toolchain as a public image, and golangci-lint as a setup command.
// image/Dockerfile is their source; a test keeps the two in step.
const (
	// GoAgentContainer is the public image the runner image copied its Go toolchain from. It has
	// git, curl, tar, make and sha256sum, which the install step and the checks need (checked
	// with docker on 2026-12-15).
	GoAgentContainer = "golang:1.27-trixie"
	// GolangCILintVersion is the version of golangci-lint the runner image installed.
	GolangCILintVersion = "v2.15.0"
)

// goLintSetup installs golangci-lint at the version of the image, which golang:* does not carry.
// Both the install and the binary land in /go/bin, which the image has on its PATH.
const goLintSetup = "go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@" + GolangCILintVersion

// Toolchains of the runner image.
const (
	ToolchainGo   = "go"
	ToolchainBase = "base"
)

// Detection is what the generated workflows of a repository say about how it runs.
type Detection struct {
	// ImageMode is set when a generated job runs in the harness runner image, so the repository
	// is to be migrated. It is unset for install-mode workflows, "already migrated", and for a
	// repository with neither workflow file.
	ImageMode bool
	// Tag is the runner image tag the agents job pins, for example v0.13.0-go; empty when the job
	// has none.
	Tag string
	// Toolchain is ToolchainGo for a -go tag, else ToolchainBase.
	Toolchain string
	// AgentRunsOn and SyncRunsOn are the runs-on labels of the dispatch job of agents.yaml and of
	// the board-sync job of harness.yaml; nil when the file or the job is missing.
	AgentRunsOn, SyncRunsOn []string
}

// Migration is what moves from the image-mode workflows into project.yaml so that the repository
// keeps running where and how it did (O6). Part of the upgrade maps it onto project.Runners.
type Migration struct {
	// AgentRunsOn and SyncRunsOn are the labels the repository had, kept exactly.
	AgentRunsOn, SyncRunsOn []string
	// AgentContainer is the image the agent job runs in, empty for the base toolchain.
	AgentContainer string
	// AgentSetup are the commands the agent job runs before the harness installs.
	AgentSetup []string
	// ClaudeAuth is the credential mode for claude.auth.
	ClaudeAuth string
	// Notes tell the reviewer of the upgrade, in plain words, what moved and what to check.
	Notes []string
}

// PlanMigration computes the migration of an image-mode repository. claudeAuth is the repository's
// claude.auth, empty when it has none. It is a pure function of the detection.
func PlanMigration(d Detection, claudeAuth string) Migration {
	m := Migration{
		AgentRunsOn: d.AgentRunsOn,
		SyncRunsOn:  d.SyncRunsOn,
		ClaudeAuth:  claudeAuth,
	}
	m.Notes = append(m.Notes, keptRunner("agent", "agents.yaml", d.AgentRunsOn), keptRunner("board sync", "harness.yaml", d.SyncRunsOn))

	switch d.Toolchain {
	case ToolchainGo:
		m.AgentContainer = GoAgentContainer
		m.AgentSetup = []string{goLintSetup}
		m.Notes = append(m.Notes,
			fmt.Sprintf("agent container: the Go toolchain of the runner image %s becomes the public image %s", d.Tag, GoAgentContainer),
			fmt.Sprintf("agent setup: golangci-lint %s, which the runner image carried, is installed from source before each run", GolangCILintVersion),
		)
	default:
		m.Notes = append(m.Notes, "agent container: none. The agent no longer runs in the runner image, so the agent runner must provide what the repository's checks need")
	}
	m.Notes = append(m.Notes, "board sync: the job no longer runs in the runner image either, so its runner must provide git, curl and tar")

	if m.ClaudeAuth == "" {
		m.ClaudeAuth = agent.AuthOAuthToken
		m.Notes = append(m.Notes, fmt.Sprintf("claude.auth: %s, the credential the generated workflows already read (CLAUDE_CODE_OAUTH_TOKEN)", m.ClaudeAuth))
	}
	return m
}

func keptRunner(job, file string, labels []string) string {
	if len(labels) == 0 {
		return fmt.Sprintf("%s runner: %s has no runs-on to keep, so the default applies", job, file)
	}
	return fmt.Sprintf("%s runner: runs-on %s kept", job, strings.Join(labels, ", "))
}
