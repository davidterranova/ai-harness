# Reuse Audit of Existing Agents, Skills, Rules and Workflows

| | |
|---|---|
| **Status** | Draft v2, 2026-12-03. The proposals of §2 were decided on 2026-12-03 (see §2) |
| **Audited** | `~/Documents/development/ai/` as read on 2026-12-02: `agents/`, `skills/`, `rules/`, `workflows/`, `CLAUDE.md`, `profile/` |
| **Changes applied there** | None yet. The decided changes are applied in `~/Documents/development/ai/`, outside this repository |
| **Related** | [README.md](README.md) (shared rules, assumptions), the eight agent files |

Verdicts: **as is** (used unchanged); **with changes** (its content is used, adapted to the workflow); **superseded** (the workflow or an agent definition replaces it inside harness projects; it stays valid elsewhere); **not relevant** (no role in the harness).

## 1. Verdict per file

### Agents

| File | Verdict | Reason |
|---|---|---|
| `agents/code-writer.md` | With changes | Base of [code-writer.md](code-writer.md): pure functions, composition, abstraction beyond two uses, tests, observability, local verification, small revertible commits, "iterate, don't only increment". Its planning and RFC lines move to the Architect |
| `agents/code-reviewer.md` | With changes | Base of [code-reviewer.md](code-reviewer.md): context first, critical hunks first, the changed / affected / pre-existing split, evidence for blocking comments, Conventional Comments labels. The output contract differs (`ART-REVIEW` instead of the scored HTML page), so it also stays as it is for reviews outside the harness |

### Skills

| File | Verdict | Reason |
|---|---|---|
| `skills/workflow-orchestration` | With changes | Verification before done becomes `AG-COMMON-601` to `AG-COMMON-606`; the `tasks/lessons.md` loop becomes `AG-COMMON-701` to `AG-COMMON-705`, with Lessons stored on the board instead of a file (`BC-LRN-002`); "use subagents" becomes the narrower `AG-COMMON-006`. "Plan mode" and "check in before starting" are replaced by `ART-PLAN` and the gates |
| `skills/rfc-reviewer` | As is | The Architect's self-check before `ready` (`AG-ARCH-008`), the checklist of the independent plan review (`AG-ARCH-013`, required for class L, `AGQ-06`), and part of the Security analyst's threat review |
| `skills/pr-assessment` | Not relevant | An interactive command around the personal reviewer and its HTML page. Inside the workflow the review is `FW-REV-CODE`. Kept for reviews you ask for directly |
| `skills/commit-and-pr` | With changes | Commit splitting, verification per commit and waiting for the shared verification environment are in `AG-CW-007` and `AG-CW-008`. Three of its steps cannot run unattended: "only on an explicit request", the branch name confirmation, and the options offered when a tool is missing |
| `skills/release-message` | Not relevant | Tied to one tracker and one chat tool. A candidate `EXT-RELEASE` step for a project that uses them, owned by the Doc writer |
| `skills/slack-markdown-formatter`, `skills/slack-message-formatter` | Not relevant | Formatting for one channel. Possibly useful to the tooling prompt, for requests sent to humans |
| `skills/artifact-hosting-prompt` | Not relevant | Asks an interactive question before publishing; agents in the workflow publish nothing (`AG-COMMON-403`) |
| `skills/bump-plugin-version` | Not relevant | Specific to one package. It merges its own pull request after the checks pass, which no agent here may do (`AG-COMMON-405`): as a project release procedure it would need a human at that step |
| `skills/weekly-summary` | Not relevant | Personal reporting |
| `skills/synced/*` | Not relevant | Third-party skills synced from the Claude apps (documents, spreadsheets, browsers, research). `deep-research` may serve the research workflow, which is another prompt |

### Rules

| File | Verdict | Reason |
|---|---|---|
| `rules/git-workflow.mdc` | As is | A Project Context rule agents load (`AG-COMMON-001`). Its content matches the boundaries: work on a line, verify locally, wait for the shared environment, never integrate into the trunk (`AG-COMMON-405`, `AG-CW-105`). Its standing authorisation to commit and push without asking is what `AG-COMMON-401` grants |
| `rules/feature-development.mdc` | Superseded | The feature workflow generalises it and lists its departures (§5.3 there). It stays the rule for multi-PR features outside the harness |
| `rules/golang-repository-pattern.mdc` | As is | A Project Context rule for Go projects. It is the model of what stays out of the agent definitions: the Architect, Code writer and Code reviewer load it and apply it (`AG-ARCH-004`, `AG-CW-002`, `AG-CR-004`) |
| `rules/relative-file-paths.mdc` | As is | Applies to what agents write to humans: requests and Handoffs refer to project files by relative path |
| `rules/check-mcp-tooling-before-planning.mdc` | With changes | Becomes `AG-COMMON-004` (know your tools before planning) and `AG-COMMON-506` (a tool that needs authorisation is a stop, reported to the human, never worked around) |

### Workflows and other files

| File | Verdict | Reason |
|---|---|---|
| `workflows/plan-write-review.js` | Superseded | Plan, write, review, verify is what `FW-REF-TECH` to `FW-REV` do with gates and artifacts. Its last phase, trying to refute each finding and dropping what cannot be confirmed, is kept as `AG-CR-002` and `AG-SEC-008` |
| `CLAUDE.md` | As is | The index of personal rules; nothing to change |
| `profile/claude-profile.md` | With changes | Not installed, but its recorded corrections are the source of several rules (§1.1) |

### 1.1 Corrections from the profile that became rules

| Correction or lesson | Rule |
|---|---|
| Never push to the trunk; never merge; never force-push | `AG-COMMON-405`, `AG-COMMON-406`, `AG-CW-102` |
| Never `--no-verify`; never commit red; never stage everything | `AG-COMMON-407`, `AG-CW-008` |
| Never cite ticket keys in code comments | `AG-CW-010` |
| Leave the repository clean after a task; ask before deleting remote branches | `AG-COMMON-302`, `AG-CW-013`, `AG-CW-103` |
| Fetch the trunk before concluding that something is broken | `AG-COMMON-605` |
| After a merge, new work goes on a new branch | `AG-CW-105` |
| Never run a command that prints credentials | `AG-COMMON-408`, `AG-SEC-005` |
| Never mark something done without proving it; verify content, not exit codes; inject the fault | `AG-COMMON-602`, `AG-COMMON-603`, `AG-CW-005`, `AG-CR-005` |
| Re-check a stored fact before relying on it | `AG-COMMON-002` |
| Test user interfaces in the real engine and size, not an approximation | `AG-QA-003` |
| Make documentation updates explicit in plans: file, section, change | `AG-ARCH-010`, `AG-DOC-001` |
| Measure before estimating; a spike proves only what it ran on | `AG-ARCH-007` |
| Write down the options you declined, and why | `AG-ARCH-002` |
| In someone else's repository, match the existing patterns | `AG-CW-001`, `AG-ARCH-004` |
| Ask when unclear; present options with trade-offs and a recommendation first; say what was found and what is missing | `AG-COMMON-101`, `AG-COMMON-103` |
| Outward-facing and irreversible actions are the human's call | `AG-COMMON-402` to `AG-COMMON-404` |
| Never invent links; state impact by what changed, without inflating | `AG-DOC-009`, `AG-DOC-007` |
| After any correction, write the pattern down as a lesson (a Lesson entry on the board in the harness) | `AG-COMMON-702`, `AG-COMMON-703` |
| When a tool is missing, do not skip the check silently | `AG-COMMON-506` |

## 2. Proposed changes to existing files

Each is independent of the others. All were decided on 2026-12-03 ([feedback-and-suggestions.md](../../feedback-and-suggestions.md) §3); none is applied yet, because the files live outside this repository. Changes 1 and 10 come first: the first avoids a silent breakage, the second removes a contradiction with `git-workflow.mdc`.

**Decisions.** 1: adopted; also update `~/.claude/CLAUDE.md` and `rules/code-review-artifact.mdc`, which name the agent. 2: adopted. 3: **rejected**: keep the name `code-writer` for work outside the harness and converge its content with the harness definition (change 2), since shadowing a near-identical definition is harmless (`AGQ-04`). 4: adopted as an opt-in unattended mode, triggered only when the harness holds the increment. 5: adopted, with the Lesson schema of `BC-LRN-002` so that personal and harness lessons are counted the same way. 6: adopted. 7: adopted. 8: adopted. 9: adopted (align to `blocker`, `major`, `minor`, `note`). 10: adopted.

**Applied 2026-12-03** in `~/Documents/development/ai/`: 1 (agent renamed `pr-assessor`; `CLAUDE.md`, `rules/code-review-artifact.mdc`, `skills/pr-assessment` and its render script, `workflows/plan-write-review.js` and the profile updated), 2, 4, 5, 6, 7, 8, 9 (severities `blocker`, `major`, `minor`, `note`; the workflow now runs `pr-assessor`) and 10. Change 3 was rejected, so nothing changed for it.

| # | File | Change | Why |
|---|---|---|---|
| 1 | `agents/code-reviewer.md` | Rename the personal agent (for example `pr-assessor`), and update the references in `skills/pr-assessment/SKILL.md` and `workflows/plan-write-review.js` | In a harness project the harness's `code-reviewer` shadows it, and `pr-assessment` would receive an `ART-REVIEW` instead of the scorecard and the HTML page it expects (`AGQ-04`) |
| 2 | `agents/code-writer.md` | Add three rules it lacks and the profile already records: no ticket keys in comments; see each new test fail before trusting it; no dependency added without saying so | They were corrections made after the agent was written; the harness version has them (`AG-CW-010`, `AG-CW-005`, `AG-CW-106`) |
| 3 | `agents/code-writer.md` | Decide whether it keeps the name `code-writer` for work outside the harness or is replaced by the harness definition | Same shadowing as change 1; here the two contracts are close enough that one definition may do |
| 4 | `skills/commit-and-pr/SKILL.md` | Add an unattended mode for an agent holding an increment claim: no explicit request needed, branch name derived from the item and increment IDs, and a missing tool reported as a stop instead of a menu of options | Its interactive steps block an autonomous Code writer; `git-workflow.mdc` already authorises committing and pushing without asking |
| 5 | `skills/workflow-orchestration/SKILL.md` | Give lessons the structured form of `AG-COMMON-703` (trigger, pattern, rule concerned, proposed change, status), and add the step "a lesson seen on two tasks becomes a rule proposal" | Free-text lessons accumulate; structured ones can be counted and promoted or pruned |
| 6 | `skills/rfc-reviewer/SKILL.md` | Add three checklist items for an `ART-RFC`: every `must` criterion assessed per option; a shared contract implementable from both sides; a test strategy per kind of criterion | The checklist predates the workflow's RFC sections; the Architect self-checks with it (`AG-ARCH-008`) |
| 7 | `rules/feature-development.mdc` | Add a line pointing to the feature workflow for projects where the harness is set up, and state the vocabulary mapping (iteration = increment, feature branch = integration line) | Avoids two competing descriptions of the same process in a harness project |
| 8 | `rules/git-workflow.mdc` | Add the lesson "after a line is merged, new work goes on a new line" | It is in the profile and in a project's lessons file, but not in the rule every project loads |
| 9 | `workflows/plan-write-review.js` | Align its severities (`low`, `medium`, `high`) with the workflow's scale (`blocker`, `major`, `minor`, `note`), or mark it as not for harness projects | One severity vocabulary across reviews |
| 10 | `skills/bump-plugin-version/SKILL.md` | Stop before the merge and hand over to the user, as `git-workflow.mdc` requires | It currently merges its own pull request, which contradicts the personal rule as well as `AG-COMMON-405` |

## 3. Gaps: capabilities no existing skill covers

Skills proposed in the agent files, by name and purpose only. None is written.

| Proposed skill | Purpose | Used by |
|---|---|---|
| `item-pickup` | Load the four sources in the order of `AG-COMMON-001`, check entry criteria, record the claim | Every agent |
| `journal-entries` | Write a Question, a Decision, a Handoff, a Request or a Lesson in the workflow's form, and check its completeness condition | Every agent |
| `product-spec` | Elicit scenarios, including error and alternative ones, and fill `ART-PRODUCT` | Product manager |
| `success-criteria` | Write criteria in the form of `AG-PM-003` and walk the ten non-functional categories | Product manager |
| `design-spec` | Build the flow and state matrix and the structured textual representation of each state | Designer |
| `increment-breakdown` | Split an option into increments, with the dependency graph, the critical path and `ART-TRACE` | Architect |
| `change-description` | Write the Change Description and `ART-TEST` from a diff and its check results | Code writer |
| `review-report` | Write an `ART-REVIEW` of any kind: header, findings, kind section, verdict rule | Code reviewer, QA, Security analyst |
| `qa-evidence` | Run a build, drive its interfaces, capture replayable evidence | QA |
| `acceptance-report` | Compile `ART-ACCEPT` from `ART-TRACE` and the item's reports | QA |
| `threat-review` | Threat-model an RFC by trust boundary | Security analyst |
| `security-triage` | Triage the twelve surfaces on a change set; audit its dependencies and secrets | Security analyst |
| `doc-inventory` | Find every document a scope affects | Doc writer |
| `change-summary` | Write the user-visible, operational and migration lists from the integration line | Doc writer |

Capabilities that are not skills and are missing too, all deferred to the tooling prompt: reading and writing the board and the artifacts; an identity per instance; write access scoped by artifact ownership (`BC-ENF-003`); environments designated for QA and for security testing; Lessons stored on the board (`BC-LRN-002`).

**Decision (2026-12-03).** Writing these skills is deferred until after the PRD. `item-pickup` and `journal-entries` are mechanical and become harness tools rather than skills (`HI-02`); the others are written against the generated role cards (`AG-COMMON-904`). The skills the bug and research workflows need (`bug-report`, `bug-triage`, `reproduction`, `root-cause-analysis`, `fix-verification`, `research-plan`, `evidence-log`, `findings-report`, `findings-review`, `handoff-brief`) follow the same treatment; `bug-report` and `handoff-brief` merge into one skill with a template per item type.
