package upgrade

import (
	"context"
	"fmt"
	"strings"

	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/boardsync"
	"git.cbx95.kitesize.fr/davidterranova/ai-harness/internal/forge"
)

// Cause is what an upgrade was refused for: the key of the issue that reports it. It outlives a
// release, so it names no version.
type Cause string

// The causes of a refusal, one open issue each.
const (
	// CauseWorkflowVersion: an open ticket is pinned to a workflow version the target release drops.
	CauseWorkflowVersion Cause = "workflow-version"
	// CauseModelAlias: project.yaml names a model alias the target release does not have.
	CauseModelAlias Cause = "model-alias"
	// CauseProjectConfig: the target release refuses another setting of project.yaml.
	CauseProjectConfig Cause = "project-config"
	// CauseWorkflowsPermission: the bot may not change the repository's workflow files.
	CauseWorkflowsPermission Cause = "workflows-permission"
	// CauseMergeRefused: a setting of the repository or a right the bot lacks refuses the merge.
	CauseMergeRefused Cause = "merge-refused"
)

// causeText is the issue of a cause: its title, and what a person can do about it.
var causeText = map[Cause]struct{ title, fix string }{
	CauseWorkflowVersion: {
		"open tickets use a removed workflow version",
		"Finish or close the tickets below, or move each with `/ai migrate <workflow>@<version>`.",
	},
	CauseModelAlias: {
		"unknown model alias",
		"In `" + ProjectFile + "`, use an alias the new release has or a model id, or define the alias under `claude.models`.",
	},
	CauseProjectConfig: {
		"the new release refuses project.yaml",
		"Correct the setting below in `" + ProjectFile + "`, on the default branch.",
	},
	CauseWorkflowsPermission: {
		"the bot may not change workflow files",
		"Grant the bot the **Workflows** permission (read and write).",
	},
	CauseMergeRefused: {
		"the bot may not merge the pull request",
		"In the protection of the default branch (its branch protection or its ruleset), allow the bot to merge pull requests, and nothing more, or change the rule that the message above names ([how](" + HarnessURL + "/src/branch/main/docs/onboarding.md#let-the-bot-merge)). Or merge the upgrade pull request yourself, or set `upgrades: propose` in `" + ProjectFile + "`.",
	},
}

// Refusal is the error of an upgrade that a person has to unblock, unlike a failure of the network or
// the platform. Run reports it in an issue when the upgrade is the repository's own job.
type Refusal struct {
	Cause Cause
	Err   error
}

func (r *Refusal) Error() string { return r.Err.Error() }
func (r *Refusal) Unwrap() error { return r.Err }

// marker identifies the issue of a cause in its body.
func (c Cause) marker() string {
	return fmt.Sprintf("<!-- ai-harness:upgrade-refused cause=%s -->", c)
}

func (r *Refusal) issueTitle() string {
	return "Harness upgrade blocked: " + causeText[r.Cause].title
}

// issueBody holds nothing that changes from one run to the next while the refusal is the same.
func (r *Refusal) issueBody(version string) string {
	return fmt.Sprintf("%s\nThe upgrade of this repository's harness to `%s` is blocked.\n\n````text\n%s\n````\n\n"+
		"**What to do:** %s Or set `upgrades: off` in `%s` to stop the upgrades.\n\n"+
		"The `harness-upgrade` job tries again at each run, and keeps this issue up to date. It does not close it: close it once the cause is gone. Closed before that, it is opened again.",
		r.Cause.marker(), version, r.Err, causeText[r.Cause].fix, ProjectFile)
}

// reportRefusal leaves one open issue for the cause of the refusal, labelled harness/ignore so that
// no workflow picks it up. An open one is kept, its text updated when it differs; a closed one is not
// reopened. It returns the issue's number and what was done to it.
func reportRefusal(ctx context.Context, f forge.Forge, r *Refusal, version string) (number int64, did string, err error) {
	if err := boardsync.EnsureIgnoreLabel(ctx, f); err != nil {
		return 0, "", fmt.Errorf("create the label %s: %w", boardsync.IgnoreLabel, err)
	}
	open, err := f.ListIssues(ctx, forge.ListFilter{Open: true, Label: boardsync.IgnoreLabel})
	if err != nil {
		return 0, "", fmt.Errorf("list the open issues labelled %s: %w", boardsync.IgnoreLabel, err)
	}
	body := r.issueBody(version)
	for _, is := range open {
		if !strings.Contains(is.Body, r.Cause.marker()) {
			continue
		}
		if strings.TrimSpace(is.Body) == body {
			return is.Number, "already open", nil
		}
		if err := f.EditIssueBody(ctx, is.Number, body); err != nil {
			return 0, "", fmt.Errorf("update issue #%d: %w", is.Number, err)
		}
		return is.Number, "updated", nil
	}
	is, err := f.CreateIssue(ctx, r.issueTitle(), body, []string{boardsync.IgnoreLabel})
	if err != nil {
		return 0, "", fmt.Errorf("open an issue: %w", err)
	}
	return is.Number, "opened", nil
}
