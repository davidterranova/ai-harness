# Architect: rules of this repository

For agents and people who design a change. "CLAUDE.md, X" is a section of `CLAUDE.md`. Read the section a rule cites before you apply it.

- **Layering.** When the design adds a package or an import: say in its Architecture section where it sits in the layering of CLAUDE.md, "Layout and dependencies". Check that imports stay one way, that the platform is reached only through the `forge` role interfaces, and that every leaf stays a leaf. Tests such as `internal/forge/imports_test.go` check only part of this.
