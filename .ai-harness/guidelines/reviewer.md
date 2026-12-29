# Reviewer: rules of this repository

For agents and people who review a pull request. "CLAUDE.md, X" is a section of `CLAUDE.md`; the decisions D… are in `docs/plans/gitea-harness.md`. Read the section a rule cites before you apply it.

"The change" is the diff and, for CI files, the patch of each current CI handoff.

## Blocking

- **Plan update.** When a pull request of a ticket that names a plan item, or the parent pull request of such a split, leaves the item's row or Status line unchanged (CLAUDE.md, "Plan items"; cite it). Not for the pull request of a part that was not given the plan update (no acceptance criterion of the part asks for it): a missing update is no finding there.
- **Workflow versions.** When the change edits a published `harness/workflows/<name>/v<N>.yaml`, or adds a version with a retired number (D10; CLAUDE.md, "Harness rules that are easy to break"). For an added version file, `git log origin/<base> -- <path>` must show nothing.
- **Agent runs.** When the change touches what pushes or merges: it opens a path by which an agent run could push under `.gitea/` or `.github/` (D13), or could merge (D5, D6). A guard test loosened to let such a path pass counts too (`TestAgentRunsNeverApplyCIChanges`, `TestForgeLeavesOutTheMergeRole`, `TestOnePlaceMerges`).
- **Engine merges.** When the change lets the engine merge a pull request in any case but these two: the bot's own upgrade under `upgrades: auto`, and a ready part into its parent branch under `autonomy: auto` (CLAUDE.md, "Harness rules that are easy to break"; `TestOnlyTheUpgradeMerges`, `TestOnePlaceMerges`).
- **Release note.** When onboarded repositories must act on the change and it adds no release note (CLAUDE.md, "Docs" and "Harness rules that are easy to break").
- **Secrets.** When a token or secret can reach a log (CLAUDE.md, "Logging"), or a CI step of a pull request run gives a secret to a file of the branch (the `.gitea/scripts/` rule of CLAUDE.md, "Harness rules that are easy to break").
- **Container options.** When the change touches `internal/sandbox/container-options` or `.gitea/workflows/agents.yaml`: compare the `privileged:` line of the first with the `options:` of the job container in the second, which is copied by hand and which no test checks (CLAUDE.md, "Layout and dependencies"). A difference is blocking.
