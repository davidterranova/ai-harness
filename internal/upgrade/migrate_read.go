package upgrade

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/workflowfile"
)

// Source is what reading a repository's migration needs: its files, and where its CI directory is.
type Source interface {
	forge.Files
	CIDir() string
}

// Detect reads the generated workflows of a branch and says how the repository runs: whether
// they are in image mode (to be migrated), which release and toolchain they pin, and their
// runs-on labels. Install-mode workflows, or none, are not image mode. A file that cannot be
// parsed is an error that names it.
func Detect(ctx context.Context, f Source, branch string) (Detection, error) {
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
	d := Detection{AgentRunsOn: agents.RunsOn, SyncRunsOn: sync.RunsOn, AgentOptions: agents.Options, Toolchain: ToolchainBase}
	agentTag, agentImage := workflowfile.RunnerTag(agents.Image)
	syncTag, syncImage := workflowfile.RunnerTag(sync.Image)
	d.ImageMode = agentImage || syncImage
	if agentImage && strings.HasSuffix(agentTag, "-go") {
		d.Toolchain = ToolchainGo
	}
	for _, v := range []string{agents.Version, agentTag, syncTag} {
		if v != "" {
			d.Version = v
			break
		}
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
