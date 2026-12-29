# Implementer: rules of this repository

For agents and people who implement a change. "CLAUDE.md, X" is a section of `CLAUDE.md`; the decisions D… are in `docs/plans/gitea-harness.md`. Read the section a rule cites before you apply it.

Before your report (a person: before asking for review), check your change against each rule that applies.

- **Plan item.** When the ticket names a plan item, or your part of a split has an acceptance criterion for the plan update: check that the change updates the plan as CLAUDE.md, "Plan items", asks of this pull request. In a split, only one part does.
- **Docs and release note.** When the change alters what a user sees or does, or an onboarding step: check that the matching page of `docs/usage/` or `docs/onboarding.md` says so, and that the table of contents of `docs/usage.md` lists a page or section you add. When onboarded repositories must act: check that the change adds its release note with an action level (CLAUDE.md, "Docs"; the header of `docs/releases.md`).
- **Workflow versions.** When the change touches `harness/workflows/`: check that it edits no published version and brings back no retired number (CLAUDE.md, "Harness rules that are easy to break"; D10). Run `make validate`.
- **Forge port.** When the change alters the contract of the port (`internal/forge`): check that the conformance suite (`internal/forge/forgetest`) covers it (CLAUDE.md, "Tests").
- **Opt-in suites.** When the change calls for one of these suites, by the triggers of CLAUDE.md, "Tests", and you did not run it: name it and its command where your report says how you verified the change.
  - Real-CLI tests: `make test-claude-it`
  - Real sandbox tests: `make test-sandbox-it`
  - Live forge conformance suite: `make test-forge-it`
