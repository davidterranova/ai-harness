# Prompt — Agent definitions and rules

> Target: Fable 5.2, high effort. Run from the repository root, after prompt 01 has produced `docs/workflows/feature-workflow.md`.

---

You're helping me design an AI harness: a generic, project-agnostic environment where specialized AI agents and humans move work items across a kanban board. The previous step specified the feature workflow. This step defines **the agents that run it**.

Read these before starting:

1. `brainstorming.md`: the source of intent. Look in particular at the agent roster, the "Agents role and guidelines definition" section, the Architect principles, and the idea that each agent has a default model and effort that can be adjusted to the initiative's complexity.
2. `docs/workflows/feature-workflow.md`: the feature workflow spec. It defines the phases, artifacts, human gates, labels and requirement IDs. Your agents must fit it exactly. If it doesn't exist, stop and tell me.
3. My existing agents, skills and rules in `~/Documents/development/ai/`:
   - `agents/` (`code-writer.md`, `code-reviewer.md`);
   - `skills/*/SKILL.md`, especially `workflow-orchestration`, `rfc-reviewer`, `pr-assessment` and `commit-and-pr`;
   - `rules/*.mdc` (git workflow, feature development, repository pattern, and others);
   - `workflows/plan-write-review.js`.

   They encode how I already work and what I've already corrected. Reuse them where they fit, rather than starting from a blank page.
4. Community best practices for autonomous coding agents. Research them on the web: Anthropic's documentation on Claude Code subagents, skills and agentic workflows, and well-regarded public collections of agent and subagent definitions. Prefer primary sources and practices you see repeated across several sources. Cite every practice you adopt, with its link, in the research notes (see below).

## Your task

For each agent role, write a definition and a set of rules that let it run **autonomously** inside the feature workflow. Autonomously means it can take an item from its phase's entry criteria to its exit criteria without a human driving it. It stops only at the human gates the workflow defines, or when it hits a stop condition you specify.

The roles are those in `brainstorming.md`: product manager (also called product reviewer), designer, architect, code writer, code reviewer, QA, security analyst and doc writer. You can merge, split or add a role only with a stated reason, for example because a workflow phase has no owner. Record it under Assumptions.

These definitions will be used to build the harness and will be improved over time, as the brainstorming asks for "a way to describe agents' roles and improve them". So they must be precise, comparable from one agent to the next, and easy to change one rule at a time.

## Scope (strict)

This prompt covers **only agent definitions and rules**. Other prompts will cover the rest, so leave these out:

- Changes to the feature workflow. If an agent can't work with the workflow as specified, don't change the workflow. Log the gap under "Feedback on the feature workflow", with the requirement ID it affects.
- Research and bug workflows. You may note that an agent will also serve them, but don't design them.
- Tool and platform choices, and harness implementation: how agents are scheduled, how they're triggered from the board, where they run.
- The PRD.
- Editing my existing files in `~/Documents/development/ai/`. Propose changes to them in the reuse audit; don't apply them.

## What to produce

Write everything under `docs/agents/` in this repository.

### 1. `docs/agents/README.md`: shared foundation

- **Roster**: every agent with a one-line mission and the workflow phases it owns or takes part in.
- **Responsibility matrix**: rows are workflow phase IDs, columns are agents. Each cell says R (responsible), A (accountable), C (consulted) or I (informed). Every phase must have exactly one accountable agent or human.
- **Shared rules** that every agent follows, numbered `AG-COMMON-<NNN>` with MUST/SHOULD/MAY in the RFC 2119 sense. Cover at least these:
  - **Context loading**: what an agent reads when it picks up an item (artifacts, state, project rules), so it can resume without conversation history.
  - **Questions**: when to ask instead of assuming, how to decide whether a question goes to another agent or to a human, the format of a question, and what the agent does while it waits.
  - **Answering other agents**: response expectations and how agents ease each other's work.
  - **Handoff**: what an agent must leave behind when it finishes or gives up a phase.
  - **Autonomy boundaries**: what an agent may do without asking, what always needs a human, and what is never allowed. Examples: merging to the trunk, force-pushing, touching secrets, deleting data, changing another agent's artifact.
  - **Stop conditions**: when an agent must stop and escalate rather than keep trying. Examples: repeated failure on the same step, contradictory requirements, a scope change.
  - **Self-verification**: what an agent checks before declaring its output done.
  - **Learning loop**: how corrections from humans or reviewers become rule changes. Align this with the `tasks/lessons.md` practice in `workflow-orchestration`.
- **Model and effort policy**: a default model and effort for each agent, and the rule that adjusts them to the initiative's complexity. Use the complexity scaling the feature workflow defines rather than inventing your own scale.
- **Definition format**: the file format used for each agent. Use the frontmatter and body format of my existing `agents/*.md` (Claude Code subagent format), so the definitions can be installed as they are. Keep the body's content portable to another runtime.

### 2. `docs/agents/<role>.md`: one file per agent

Use the same structure for every agent so they can be compared:

- **Frontmatter**: `name`, `description` (written so an orchestrator can tell when to invoke this agent), `model`, `effort`, and `tools` when restricting them makes sense.
- **Mission**: what the agent is accountable for, in two or three sentences.
- **Workflow phases**: the phase IDs it owns or takes part in, and its role in each.
- **Inputs it relies on** and **outputs it produces**: refer to the artifacts by their names in the workflow's artifact catalogue. Don't redefine them.
- **Operating procedure**: the steps from picking up an item to handing it off, in terms of what it does and checks.
- **Principles and quality bar**: role-specific rules numbered `AG-<ROLE>-<NNN>`. For the architect, include and refine the principles already in `brainstorming.md`. For the code writer and code reviewer, start from my existing agents.
- **Questions it typically asks**, and who it asks them to.
- **Autonomy boundaries and stop conditions** specific to this role, in addition to the shared ones.
- **Skills and rules it uses**: which of my existing skills and rules apply, plus any new skill you propose (name and purpose only; don't write it).
- **Known failure modes**: what agents in this role commonly get wrong, and the rule that guards against each one.

Agents must not repeat the shared rules. Reference them by ID.

### 3. `docs/agents/reuse-audit.md`

- For each existing agent, skill, rule and workflow in `~/Documents/development/ai/`, say whether it's reused as is, reused with changes, superseded, or not relevant to the harness. Give a one-line reason for each.
- List the proposed changes to existing files, each as a short description of the change and why. Don't apply them.
- List the gaps: capabilities the agents need that no existing skill covers.

### 4. `docs/agents/research-notes.md`

For each community practice you adopted: the practice, its source link, and the rule IDs that apply it. Also list the notable practices you rejected, and why.

### 5. Assumptions, open questions and feedback

Put these at the end of `docs/agents/README.md`:

- **Assumptions**: each decision the inputs don't settle, with a one-line rationale.
- **Open questions**: decisions that need me, ranked by how much depends on them.
- **Feedback on the feature workflow**: gaps or conflicts you found, with the requirement ID each one affects.
- **Deferred to other prompts**: out-of-scope needs, grouped by their future prompt.

## How to work

- When the inputs are ambiguous, choose the most pragmatic default and record it as an assumption, rather than stopping. Ask me before writing only if the answer would change the **roster** or the **autonomy boundaries**. In that case, ask at most 5 questions in one go, each with your recommended answer.
- Write rules that can be checked. A reviewer should be able to tell whether an agent followed a rule by looking at its output. Avoid "appropriate", "good", "as needed" and similar words unless you define them.
- Prefer a few sharp rules over long lists. A rule that every competent engineer already follows without being told doesn't earn its place. Keep a rule only if it prevents a mistake an agent would plausibly make.
- Explain the reason behind any rule that isn't self-evident, in one line. Agents follow rules more reliably when they know why.
- Keep the definitions agnostic of language, framework and project. Project-specific rules come from the project the harness is set up on, and the agents must load them (see the context-loading rule).

## Before you finish

Check the result against these points and fix any gaps you find:

1. Every phase in the feature workflow has exactly one accountable agent or human, and the responsibility matrix matches the phases listed in each agent's file.
2. Every artifact an agent consumes is produced by some agent or human, according to the workflow.
3. Every human gate in the workflow appears in the autonomy boundaries of the agent that reaches it.
4. Every agent has stop conditions. No agent can loop forever on a failing step.
5. No agent file repeats a shared rule, and no agent redefines an artifact.
6. Every rule ID is unique and every adopted community practice has a source.
7. Nothing in the out-of-scope list was designed in place, and no file in `~/Documents/development/ai/` was modified.

Finally, in `brainstorming.md`, tick the checklist item "Based on our own skills and community best practices, propose me a set of agent definitions / rules" and link it to `docs/agents/README.md`. Don't modify any other part of `brainstorming.md`.

Finish by giving me a short summary: the final roster and any change to it, the top 3 open questions, the most important feedback on the feature workflow, and the existing skills or agents you suggest changing.
