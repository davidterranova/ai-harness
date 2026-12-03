# Prompt — Bug and research workflow specifications

> Target: Fable 5.2, high effort. Run from the repository root, after prompt 01 has produced `docs/workflows/feature-workflow.md` (and ideally after prompt 02 has produced `docs/agents/`).

---

You're helping me design an AI harness: a generic, project-agnostic environment where specialized AI agents and humans move work items across a kanban board. The harness supports three kinds of tickets: feature, bug and research. The feature workflow is already specified. This step specifies **the bug workflow and the research workflow**.

Read these before starting:

1. `brainstorming.md`: the source of intent. It lists the three ticket types and the general principles: human-in-the-loop, agents asking questions, agents easing each other's work, and custom workflows.
2. `docs/workflows/feature-workflow.md`: the reference specification. Its structure, phase template, artifact catalogue, labels, human gates, requirement IDs and cross-cutting requirements are the model for both new workflows. If it doesn't exist, stop and tell me.
3. `docs/agents/` if it exists: the agent roster and the responsibility matrix. Use the agents' role names as they're defined there. If it doesn't exist, use the role names from `brainstorming.md`.

## Your task

Write two specifications, at the same level of rigour as the feature workflow:

- **Bug workflow**: from a reported defect to a verified fix in production. It should cover at least intake and triage (severity, priority, deduplication), reproduction, root-cause analysis, fixing with a regression test, review, release and verification that the fix holds. It also needs an expedited path for urgent bugs, with the safeguards that path keeps even when it skips steps.
- **Research workflow**: from a question to a decision-ready answer. It should cover at least framing the question and what a useful answer looks like, a timebox, the investigation method (reading, prototyping, benchmarking, comparing options), the findings with their evidence, and a recommendation. Prototype code written during research is a throwaway by default and must never reach production through this workflow.

These lists are starting points, not the final shape. Add, merge or drop phases where the nature of the work calls for it, and say why.

Both workflows must sit next to the feature workflow on the same board. That means three things:

- **Reuse before inventing.** Use the feature workflow's columns, artifacts, labels, gates and requirements wherever they fit, by reference to their names and IDs. Define something new only where bugs or research genuinely differ, and say what the difference is.
- **Same template.** Every phase uses the feature workflow's phase template, with every field filled in, so phases can be compared across all three workflows.
- **Explicit hand-offs between workflows.** Define when and how an item moves from one workflow to another, what it carries with it, and who decides. Examples: a bug whose fix turns out to be a feature-sized change; a research outcome that becomes one or more feature tickets; a bug found during a feature's review; a bug that can't be fixed without research first.

## Scope (strict)

This prompt covers **only the bug and research workflows**. Leave these out:

- Changes to the feature workflow. If you find a gap or a conflict in it, don't edit it. Log it under "Feedback on the feature workflow", with the requirement ID it affects.
- Agent definitions and rules. Refer to agents by role name only. If a phase needs a capability no agent has, log it under "Feedback on the agents".
- Tool and platform choices: issue trackers, monitoring, error reporting, and so on. Describe what information must exist, such as "the error's stack trace and frequency", not where it comes from.
- The PRD and the harness implementation.

## What to produce

Write two files, each structured like `docs/workflows/feature-workflow.md`:

- `docs/workflows/bug-workflow.md`
- `docs/workflows/research-workflow.md`

Each file contains:

1. **Overview**: the purpose, how this workflow differs from the feature workflow and why, and a Mermaid state diagram including backward transitions and the hand-offs to other workflows.
2. **Artifacts**: a list of the feature workflow artifacts reused (by name), then the full definition of each new artifact, in the same format as the feature workflow's catalogue. A bug report and a research brief are likely new artifacts.
3. **Phase specifications**: every phase, using the feature workflow's template, with stable IDs (`BW-…` for bugs, `RW-…` for research).
4. **Cross-cutting requirements**: only those that differ from or add to the feature workflow's, numbered with MUST/SHOULD/MAY in the RFC 2119 sense. Cover at least these:
   - **Bug**: severity and priority definitions, each with an objective criterion; the expedited path and who may trigger it; the regression-test obligation; how duplicates and "cannot reproduce" are closed; verification after release.
   - **Research**: the timebox and what happens when it runs out; the evidence standard for a finding; how uncertainty is stated; how a recommendation is approved; what happens to prototype code.
5. **Hand-offs to other workflows**: the trigger, the decider, the artifacts carried over, and the state the new item starts in.
6. **Assumptions** (each with a one-line rationale) and **open questions** (ranked by how much depends on them).

At the end of `docs/workflows/research-workflow.md`, add these sections covering both files:

- **Feedback on the feature workflow**
- **Feedback on the agents**
- **Deferred to other prompts**, grouped by their future prompt.

## How to work

- When the inputs are ambiguous, choose the most pragmatic default and record it as an assumption, rather than stopping. Ask me before writing only if the answer would change the shape of a workflow: its columns, where its human gates sit, or the expedited bug path. In that case, ask at most 5 questions in one go, each with your recommended answer.
- Write requirements that can be checked. Avoid "appropriate", "sufficient", "as needed" and similar words unless you define them.
- Keep both workflows light. A small bug or a narrow question shouldn't pay more ceremony than the feature workflow's smallest path. State how each workflow scales with the size of the item.
- Keep it agnostic of language, framework and tool.

## Before you finish

Check both files against these points and fix any gaps you find:

1. Every phase has every template field filled in; "none" is acceptable when it's stated explicitly.
2. Every phase input is produced by an earlier phase, by a human, or by another workflow through a defined hand-off.
3. Every artifact is consumed later or is explicitly terminal.
4. Every exit criterion can be checked without interpretation.
5. Every backward transition and hand-off in the diagrams is described in the phase specifications, and the reverse holds too.
6. Nothing defined in the feature workflow is redefined. Reused elements are referenced by name or ID.
7. Every new ID is unique across all three workflows.
8. The feature workflow and agent files are unchanged.

Finally, in `brainstorming.md`, tick the checklist item "Suggest workflows for the research and bug tickets" and link it to both files. Don't modify any other part of `brainstorming.md`.

Finish by giving me a short summary: the phases of each workflow, what each reuses from and adds to the feature workflow, the top 3 open questions, and the most important feedback on the feature workflow and the agents.
