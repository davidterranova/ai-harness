package stats

import (
	"context"
	"errors"
	"log/slog"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/project"
)

// ProjectFile is the repository's harness configuration, which may set its per-ticket budget.
const ProjectFile = ".ai-harness/project.yaml"

// ProjectFiles reads the repository's files on its default branch.
type ProjectFiles interface {
	DefaultBranch(ctx context.Context) (string, error)
	FileContent(ctx context.Context, branch, path string) (content, sha string, err error)
}

// ReadProject reads the repository's project.yaml on its default branch, for its budgets. When it is
// missing, invalid or cannot be read, log gets a warning and the zero config is returned: the harness
// default budget applies.
func ReadProject(ctx context.Context, f ProjectFiles, log *slog.Logger) project.Config {
	branch, err := f.DefaultBranch(ctx)
	if err != nil {
		log.Warn("project.yaml not read, the default branch is unknown: the harness default budget applies", "error", err)
		return project.Config{}
	}
	raw, _, err := f.FileContent(ctx, branch, ProjectFile)
	if errors.Is(err, forge.ErrNotFound) {
		log.Warn("no project.yaml on the default branch: the harness default budget applies", "file", ProjectFile, "branch", branch)
		return project.Config{}
	}
	if err != nil {
		log.Warn("project.yaml cannot be read: the harness default budget applies", "file", ProjectFile, "branch", branch, "error", err)
		return project.Config{}
	}
	cfg, err := project.Decode([]byte(raw))
	if err != nil {
		log.Warn("project.yaml is invalid: the harness default budget applies", "file", ProjectFile, "branch", branch, "error", err)
		return project.Config{}
	}
	return cfg
}
