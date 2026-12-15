package upgrade

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// Source is what reading a repository's migration needs: its files, and where its CI directory is.
type Source interface {
	forge.Files
	CIDir() string
}

// ReadMigration reads the generated workflows and project.yaml of a branch and returns what they
// say about how the repository runs. When the workflows are in image mode, it also returns the
// migration to install mode; otherwise (already migrated, or no workflow files) the Migration is
// the zero value and nothing is to move. A file that cannot be parsed is an error that names it.
func ReadMigration(ctx context.Context, f Source, branch string) (Detection, Migration, error) {
	d, err := detect(ctx, f, branch)
	if err != nil || !d.ImageMode {
		return d, Migration{}, err
	}
	auth, err := readClaudeAuth(ctx, f, branch)
	if err != nil {
		return d, Migration{}, err
	}
	return d, PlanMigration(d, auth), nil
}

func detect(ctx context.Context, f Source, branch string) (Detection, error) {
	agents, err := readJob(ctx, f, branch, "agents.yaml", agentJob)
	if err != nil {
		return Detection{}, err
	}
	sync, err := readJob(ctx, f, branch, "harness.yaml", syncJob)
	if err != nil {
		return Detection{}, err
	}
	return detection(agents, sync), nil
}

// detection is a pure function of what the two jobs say. The toolchain follows the agent job,
// the only one that ever ran in the go image.
func detection(agents, sync jobFacts) Detection {
	d := Detection{AgentRunsOn: agents.RunsOn, SyncRunsOn: sync.RunsOn, Toolchain: ToolchainBase}
	for _, image := range []string{agents.Image, sync.Image} {
		if tag, ok := runnerTag(image); ok {
			d.ImageMode = true
			d.Tag = tag
			break
		}
	}
	if strings.HasSuffix(d.Tag, "-go") {
		d.Toolchain = ToolchainGo
	}
	return d
}

// readJob reads one job of a workflow file of the repository's CI directory. A missing file or a
// missing job gives empty facts.
func readJob(ctx context.Context, f Source, branch, file, job string) (jobFacts, error) {
	path := f.CIDir() + "/workflows/" + file
	raw, _, err := f.FileContent(ctx, branch, path)
	switch {
	case errors.Is(err, forge.ErrNotFound):
		return jobFacts{}, nil
	case err != nil:
		return jobFacts{}, fmt.Errorf("read %s: %w", path, err)
	}
	return parseJob(path, raw, job)
}

func readClaudeAuth(ctx context.Context, f Source, branch string) (string, error) {
	raw, _, err := f.FileContent(ctx, branch, ProjectFile)
	switch {
	case errors.Is(err, forge.ErrNotFound):
		return "", fmt.Errorf("%s is not on %s: this repository is not onboarded, run `harness onboard` first", ProjectFile, branch)
	case err != nil:
		return "", fmt.Errorf("read %s: %w", ProjectFile, err)
	}
	proj, err := project.Decode([]byte(raw))
	if err != nil {
		return "", fmt.Errorf("%s: %w", ProjectFile, err)
	}
	return proj.Claude.Auth, nil
}
