# Refiner: rules of this repository

For agents and people who refine a ticket. "CLAUDE.md, X" is a section of `CLAUDE.md`; the decisions D… are in `docs/plans/gitea-harness.md`. Read the section a rule cites before you apply it.

- **Onboarded repositories.** On every ticket: state whether onboarded repositories must act on the change, and the action level of its release note (`none`, `optional` or `required`), or that it needs no note (CLAUDE.md, "Docs"; the header of `docs/releases.md`).
- **Pinned tickets.** When the change touches a workflow, or behaviour that depends on a ticket's workflow version: state its effect on the tickets pinned to an older version (D10; CLAUDE.md, "Harness rules that are easy to break").
- **Labels.** When the ticket adds a label: state why it is needed, after considering the existing `status/*` labels (CLAUDE.md, "Harness rules that are easy to break").
