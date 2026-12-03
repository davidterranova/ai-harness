# Prompt — Feature workflow specification

> Target: Fable 5.2, high effort. Run from the repository root.

---

You're helping me design an AI harness: a generic, project-agnostic environment where specialized AI agents (product, designer, architect, code writer, reviewer, QA, security, doc writer) and humans move work items across a kanban board. The early brainstorming is in `brainstorming.md`; read it in full before starting. It's the source of intent. Also read `~/Documents/development/ai/rules/feature-development.mdc`, which is how I run complex features today (plan, feature branch, iterations, one final merge). The workflow you specify should be compatible with it. It can generalise that rule, but it shouldn't contradict it without saying so.

## Your task

Turn the "Feature workflow high level description" section of `brainstorming.md` into a rigorous specification of the **feature workflow**: every column, and every sub-phase inside a column, described with its goals, constraints, inputs and outputs.

This document is the foundation the rest of the harness will be built on. Later work (agent definitions, research and bug workflows, tool selection, the PRD) will reference its requirements by ID and build directly against the artifacts and transitions it defines. That's why precision matters more than prose: a requirement that can't be checked, or an artifact whose content isn't defined, will turn into ambiguity in everything built on top.

## Scope (strict)

This prompt covers **only the feature workflow**. Other prompts will cover the rest, so leave these out:

- Agent definitions, personas, prompts, or model/effort settings. Refer to agents by their role name only, as the owner of or a participant in a phase.
- Research and bug ticket workflows.
- Tool or platform choices (Jira, GitHub Projects, Linear, a custom board, and so on). Describe artifacts and states logically and keep storage-agnostic.
- Harness setup, installation, or the overall PRD.

When something out of scope affects the workflow (for example, "this phase needs an agent able to run the app"), state the need as a requirement on the workflow and add it to the **Deferred to other prompts** section at the end. Don't design it.

## What to produce

Write `docs/workflows/feature-workflow.md` with the structure below. Section names can be adapted, but every element must be present.

### 1. Overview
- The purpose of the workflow and the principles it follows: human-in-the-loop, agents unblock each other, questions over guesses, traceability, and so on. Derive these from the brainstorming and don't invent new philosophy.
- A state diagram (Mermaid) of the columns and sub-phases, **including backward transitions**: review rejects back to implementation, refinement uncovers that an item isn't ready, an item is abandoned, and so on.
- Definitions of the terms used: work item, increment, artifact, gate, label, and others as needed.

### 2. Artifact catalogue
Define each artifact the workflow produces or consumes **once**, in this section, and reference it by name everywhere else. Examples: the feature brief, product spec, success criteria, design spec, RFC, increment plan, test report, review report, release notes. For each one, give:
- its purpose;
- its required sections or fields, with what makes each section "complete";
- which phase produces it and which phases consume it;
- whether it's versioned or amended after its producing phase, and by whom.

### 3. Phase specifications
Cover every column (TODO, Input, In Refinement, In Progress, In Review, Ready for Release, In Release, Done) and every sub-phase listed in the brainstorming (product, design, success criteria, technical/RFC, increment breakdown, implementation, testing, code review, security review, QA). Add a sub-phase only if it's clearly missing, and give the reason.

Use the same template for every phase so they can be compared:

| Field | Content |
|---|---|
| **ID** | Stable identifier, e.g. `FW-REF-PRODUCT` |
| **Goal** | The outcome it guarantees, in one or two sentences |
| **Owner / participants** | Accountable role, contributing roles, human involvement |
| **Entry criteria** | What must be true for the item to enter |
| **Inputs** | Artifacts from the catalogue, plus any human input |
| **Activities** | What happens, at the level of "what", not "how the agent is prompted" |
| **Outputs** | Artifacts created or amended |
| **Exit criteria** | A checklist of objectively verifiable conditions |
| **Constraints** | What must not happen, invariants, limits |
| **Human gate** | Whether a human must approve, what exactly they approve, and what happens if they don't respond |
| **Questions & escalation** | Which open questions are routed to another agent and which to a human, and how the phase behaves while waiting |
| **Failure & loop-back** | Where the item goes when the phase can't complete, and what it carries back |
| **Parallelism** | What can run concurrently with this phase, and what depends on it |
| **Labels** | Labels this phase sets or clears |

### 4. Cross-cutting requirements
Number these as requirements, using MUST/SHOULD/MAY in the RFC 2119 sense:
- **Traceability**: each success criterion traces to the increments that deliver it, the tests that verify it, and the review evidence that it's met.
- **Complexity scaling**: how the workflow adapts to a small change versus a large initiative (which phases can be collapsed or skipped, and who decides), so that small features don't pay the full ceremony. This is the input for the model/effort adjustment mentioned in the brainstorming, but don't design that adjustment itself.
- **Resumability**: any agent can pick up an item from its artifacts and state alone, without relying on conversation history.
- **Labels**: the full label set, what each one means, and who may set or clear it.
- **Human interaction**: the complete list of human gates and decision points, and the expected response contract for each.
- **Custom workflow extension points**: where project-specific steps such as release notes can plug in, and what contract they must respect.

### 5. Open questions and assumptions
- **Assumptions**: every decision you made that the brainstorming doesn't settle, each with a one-line rationale, so I can overturn it.
- **Open questions**: decisions that need me, ranked by how much of the spec depends on them.

### 6. Deferred to other prompts
Out-of-scope needs you found, grouped by their future prompt: agents, research/bug workflows, tooling, PRD.

## How to work

- When the brainstorming is ambiguous, choose the most pragmatic default and record it under Assumptions rather than stopping. Ask me before writing only if a question would change the **shape** of the workflow, such as the set of columns or where the human gates sit. In that case, ask at most 5 questions in one go, each with your recommended answer.
- Give every requirement and exit criterion a stable ID (`FW-<AREA>-<NNN>`) so later documents can cite it.
- Write requirements that are testable. Avoid "appropriate", "sufficient", "as needed" and similar words unless you define what they mean.
- Prefer fewer, sharper artifacts and phases over many overlapping ones. If two sub-phases always run together and produce the same artifact, merge them and say so.
- Keep it agnostic of language, framework and tool. It must work for any project the harness is set up on.

## Before you finish

Check the document against these points and fix any gaps you find:
1. Every phase has every template field filled in; "none" is acceptable when it's stated explicitly.
2. Every phase input is produced by an earlier phase or comes from a human; nothing appears from nowhere.
3. Every artifact is consumed by a later phase or is explicitly terminal.
4. Every exit criterion could be checked by an agent or a human without interpretation.
5. Every backward transition in the diagram is described in the relevant phase's "Failure & loop-back" field, and the reverse holds too.
6. Nothing from the out-of-scope list was designed in place.

Finally, in `brainstorming.md`, tick the checklist item "increase description with goals, constraints, expected inputs and outputs for each of the development phases" and link it to the new document. Don't modify any other part of `brainstorming.md`.

Finish by giving me a short summary: the number of phases and artifacts, the top 3 open questions, and any place where you deliberately departed from the brainstorming or from `feature-development.mdc`.
