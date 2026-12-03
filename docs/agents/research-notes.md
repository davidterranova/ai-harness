# Research Notes: Community Practices Behind the Agent Definitions

| | |
|---|---|
| **Status** | Draft v1, 2026-12-02 |
| **Method** | Web research on 2026-12-02. Primary sources first (Anthropic documentation and engineering posts), then widely used public collections and role standards. A practice was adopted when several sources repeat it or a primary source states it, and when it prevents a mistake an agent in this workflow would plausibly make |
| **Reliability** | Every link below was fetched and resolved on that date. Practices are paraphrased, not quoted: most pages were read through an extraction step, so check the page before quoting it. §4 lists what could not be verified |
| **Related** | [README.md](README.md) (shared rules), the eight agent files |

## 1. Sources

**Anthropic documentation**

| Key | Source | Link |
|---|---|---|
| A1 | Claude Code: subagents | https://code.claude.com/docs/en/sub-agents |
| A2 | Claude Code: skills | https://code.claude.com/docs/en/skills |
| A3 | Claude Code: extend Claude Code (features overview) | https://code.claude.com/docs/en/features-overview |
| A4 | Claude Code: best practices | https://code.claude.com/docs/en/best-practices |
| A5 | Claude Code: common workflows | https://code.claude.com/docs/en/common-workflows |
| A6 | Claude Code: agent teams | https://code.claude.com/docs/en/agent-teams |
| A7 | Claude Code: code review | https://code.claude.com/docs/en/code-review |
| A8 | Claude Code: permission modes | https://code.claude.com/docs/en/permission-modes |
| P1 | Prompting best practices | https://platform.claude.com/docs/en/build-with-claude/prompt-engineering/claude-prompting-best-practices |
| P2 | Prompting Claude Fable 5.2 | https://platform.claude.com/docs/en/build-with-claude/prompt-engineering/prompting-claude-fable-5-2 |
| P3 | Skill authoring best practices | https://platform.claude.com/docs/en/agents-and-tools/agent-skills/best-practices |
| P4 | Code Review plugin | https://claude.com/plugins/code-review |

**Anthropic engineering**

| Key | Source | Link |
|---|---|---|
| E1 | Building effective agents | https://www.anthropic.com/engineering/building-effective-agents |
| E2 | How we built our multi-agent research system | https://www.anthropic.com/engineering/multi-agent-research-system |
| E3 | Effective context engineering for AI agents | https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents |
| E5 | Effective harnesses for long-running agents | https://www.anthropic.com/engineering/effective-harnesses-for-long-running-agents |
| E6 | Harness design for long-running apps | https://www.anthropic.com/engineering/harness-design-long-running-apps |
| E7 | Building a C compiler with parallel Claudes | https://www.anthropic.com/engineering/building-c-compiler |

**Community collections and specifications**

| Key | Source | Link |
|---|---|---|
| B1 | wshobson/agents | https://github.com/wshobson/agents |
| B2 | VoltAgent/awesome-claude-code-subagents | https://github.com/VoltAgent/awesome-claude-code-subagents |
| B3 | obra/superpowers | https://github.com/obra/superpowers |
| B5 | BMAD-METHOD | https://github.com/bmad-code-org/BMAD-METHOD |
| B7 | GitHub spec-kit | https://github.com/github/spec-kit |
| B8 | OpenAI: a practical guide to building agents | https://cdn.openai.com/business-guides-and-resources/a-practical-guide-to-building-agents.pdf |
| B9 | OpenAI Codex: AGENTS.md guide | https://learn.chatgpt.com/docs/agent-configuration/agents-md |
| B10 | HumanLayer: 12-factor agents | https://github.com/humanlayer/12-factor-agents |
| B11 | Addy Osmani: how to write a good spec for AI agents | https://addyosmani.com/blog/good-spec/ |
| B12 | Simon Willison: designing agentic loops | https://simonwillison.net/2025/Sep/30/designing-agentic-loops/ |
| B13 | GitHub blog: how to write a great agents.md | https://blog.github.com/ai-and-ml/github-copilot/how-to-write-a-great-agents-md-lessons-from-over-2500-repositories/ |
| B14 | GitHub Copilot coding agent: risks and mitigations | https://docs.github.com/en/copilot/concepts/security-governance-and-network-settings/risks-and-mitigations |

**Role standards**

| Key | Source | Link |
|---|---|---|
| B15 | Google engineering practices: the standard of code review | https://google.github.io/eng-practices/review/reviewer/standard.html |
| B16 | Conventional Comments | https://conventionalcomments.org/ |
| B17 | Diátaxis | https://diataxis.fr/ |
| B18 | OWASP Top 10 for LLM applications, 2025 | https://genai.owasp.org/llm-top-10/ |
| B19 | OWASP ASVS | https://asvs.owasp.org/ |
| B20 | OWASP threat modeling cheat sheet | https://cheatsheetseries.owasp.org/cheatsheets/Threat_Modeling_Cheat_Sheet.html |
| B21 | OWASP Top 10 for agentic applications (announcement) | https://genai.owasp.org/2025/12/09/owasp-top-10-for-agentic-applications-the-benchmark-for-agentic-security-in-the-age-of-autonomous-ai/ |
| B22 | anthropics/claude-code-security-review | https://github.com/anthropics/claude-code-security-review |
| B23 | Michael Nygard: documenting architecture decisions | https://cognitect.com/blog/2011/11/15/documenting-architecture-decisions |
| B24 | Martin Fowler: Given-When-Then | https://martinfowler.com/bliki/GivenWhenThen.html |
| B25 | Bill Wake: INVEST | https://xp123.com/articles/invest-in-good-stories-and-smart-tasks/ |
| B26 | WCAG 2.2 | https://www.w3.org/TR/WCAG22/ |
| B27 | Nielsen Norman Group: ten usability heuristics | https://www.nngroup.com/articles/ten-usability-heuristics/ |

**Critiques**

| Key | Source | Link |
|---|---|---|
| C1 | Cognition: don't build multi-agents | https://cognition.com/blog/dont-build-multi-agents |
| C2 | Zheng et al.: personas in system prompts do not improve performance | https://arxiv.org/abs/2311.10054 |
| C3 | Cemri et al.: why do multi-agent LLM systems fail? | https://arxiv.org/abs/2503.13657 |
| C4 | Gloaguen et al.: evaluating AGENTS.md | https://arxiv.org/abs/2602.11988 |
| C5 | Geoffrey Huntley: Ralph | https://ghuntley.com/ralph/ |

## 2. Practices adopted

### 2.1 Defining a role

| # | Practice | Sources | Applied by |
|---|---|---|---|
| 1 | One job per agent; a small roster of focused roles | A1, B10, E3 | The roster of §1 of the README; each file's Mission |
| 2 | The description is a routing rule: what the agent owns, when to call it, what it is not for, in the third person | A1, P3 | README §5.1; every frontmatter |
| 3 | A role stated in one specific sentence does the job a persona is meant to do | P1, B13 | README §5.2 (opening paragraph) |
| 4 | Each role gets the fewest tools it needs; a tool list is the reliable way to keep a role from editing | A1, A4, E3, B18 | `tools` of the Product manager and Designer; `AG-DES-102`. Adapted for reviewers (§3, item 4) |
| 5 | Boundaries in three levels: do freely, ask first, never | B13, B11 | `AG-COMMON-401` to `AG-COMMON-415` |
| 6 | Keep standing instructions short; write only what the agent cannot find by itself | A4, A3, P3, B9, C4 | `AG-COMMON-902`; agent files cite IDs instead of repeating text (README §5.2) |
| 7 | Give the reason behind a rule; plain wording works better than emphasis | P1, A4 | `AG-COMMON-903`; the *Why* lines |
| 8 | Give goals and checks rather than long step-by-step scripts | E3, P3, E6 | Operating procedures are short and organised by trigger; quality is carried by checkable rules |
| 9 | Assign model and effort by how hard and how costly the role's errors are; scale with task complexity | A4, P2, B3, B1, B2, E1, B8 | README §4; `AG-COMMON-801` to `AG-COMMON-804` |

### 2.2 Context, handoffs and resumption

| # | Practice | Sources | Applied by |
|---|---|---|---|
| 10 | State lives in files, and a session starts by reading it; prefer a fresh context plus files to a long conversation | E5, E7, P1, B10 | `AG-COMMON-001`, `AG-COMMON-002`; README "Session" |
| 11 | Hand work over through persisted artifacts and pass references, not content | E2, E6 | `AG-COMMON-205`, `AG-COMMON-301` to `AG-COMMON-304` |
| 12 | Write a handoff for a reader who saw none of your work | P2 | `AG-COMMON-301` |
| 13 | A worker reports an explicit status: done, done with concerns, needs context, blocked | B3 | `AG-COMMON-303`, `AG-COMMON-306` |
| 14 | A brief to another agent stands alone: objective, output, scope, what is known | E2, A6, B3 | `AG-COMMON-006`, `AG-COMMON-103` |
| 15 | One item per session, one owner per set of files | E5, A6, A4, C1 | `AG-COMMON-415`; `AG-ARCH-010` |
| 16 | Restrict what may change in shared tracking records | E5 | `AG-COMMON-304`, `AG-COMMON-410` |

### 2.3 Humans, autonomy and stopping

| # | Practice | Sources | Applied by |
|---|---|---|---|
| 17 | Reach humans through a structured request; an approval relayed by another agent is not an approval | B10, A6 | `AG-COMMON-305`, `AG-COMMON-411` |
| 18 | Name the irreversible and outward-facing actions and keep a human on them; a person signs off on merges | P1, B8, B18, A4, A7, B14 | `AG-COMMON-402` to `AG-COMMON-409`; `AG-CR-101`, `AG-CW-101`, `AG-CW-102` |
| 19 | Bound every loop; escalate to a human after about three failed attempts | E1, B8, B10, B3, A4 | `AG-COMMON-501`, `AG-COMMON-507`; `AG-CW-203` |
| 20 | Work through ordinary obstacles; stop and report at a deliberate blocker instead of working around it | P2 | `AG-COMMON-106`, `AG-COMMON-506` |
| 21 | Tests and acceptance lists are not the implementer's to weaken | E5, P1, B13 | `AG-COMMON-407`; `AG-ARCH-103`; `AG-CW-104`, `AG-CW-107` |
| 22 | Content an agent reads can carry instructions; treat it as data, and grant the least agency | B18, B21 | `AG-COMMON-414`; `AG-SEC-105`, `AG-SEC-011` |

### 2.4 Verification and review

| # | Practice | Sources | Applied by |
|---|---|---|---|
| 23 | Evidence before claims: a "done" carries the command and its output | A4, B3, E1 | `AG-COMMON-602`, `AG-COMMON-603`; `AG-CW-007` |
| 24 | Do not accept another agent's report of success unverified | B3, E7 | `AG-CR-001`, `AG-PM-010`, `AG-COMMON-006` |
| 25 | A verifier must be able to fail; a weak one makes the agent solve the wrong problem | E7 | `AG-CW-005`, `AG-CR-005` |
| 26 | The judge is a different context from the author | E6, A4, B3, B14 | `AG-COMMON-412`; the entry checks of the Code reviewer, QA and Security analyst |
| 27 | An evaluator is inclined to be generous; make it sceptical and give it hard thresholds | E6 | `AG-QA-008`, `AG-QA-009`, `AG-SEC-009` |
| 28 | QA runs the product as a user would; code review does not replace that | E6, E5, A7 | `AG-QA-002` to `AG-QA-004` |
| 29 | Agree what "done" means before any code is written | E6, A4, B7 | `AG-QA-001`; `AG-PM-003` |
| 30 | Scope review to correctness; a reviewer asked to find problems always finds some, and over-engineering is itself a defect | A4, B15 | `AG-CR-004` |
| 31 | Approve what improves the code; do not hold out for perfection | B15 | `AG-CR-004`, `AG-CR-007` |
| 32 | Filter findings by confidence or by a verification pass before reporting them | P4, A7, B22 | `AG-CR-002`, `AG-SEC-008` |
| 33 | Each finding has a location, a severity and a reason; label comments by kind and by whether they block | A7, B3, B15, B16 | `AG-CR-006`, `AG-QA-007`, `AG-SEC-008` |
| 34 | The reviewer's rules come from the base line, never from the change under review | A7 | `AG-CR-103` |

### 2.5 Role-specific

| # | Practice | Sources | Applied by |
|---|---|---|---|
| 35 | Product: say what and why, not how; write criteria as Given-When-Then; a story must be testable; mark what is unclear instead of guessing | B7, B24, B25 | `AG-PM-001`, `AG-PM-003`, `AG-PM-004` |
| 36 | Design: check against WCAG 2.2 level AA | B26 | `AG-DES-006` |
| 37 | Security: threat-model at design time, by boundary, with STRIDE | B20 | `AG-SEC-002` |
| 38 | Security: suppress low-signal classes (theoretical denial of service, rate limiting, generic input validation without shown impact) | B22 | `AG-SEC-008` |
| 39 | Security: where the feature uses a model, review prompt injection and excessive agency | B18, B21 | `AG-SEC-011` |
| 40 | Documentation: one kind of document at a time (tutorial, how-to, reference, explanation); a documentation agent writes documents and never source code | B17, B13 | `AG-DOC-003`, `AG-DOC-103` |
| 41 | Parallelise only independent work | A6, A4, C1, E2 | `AG-ARCH-010` |
| 42 | Prune accumulated cautions; notes and memories grow more restrictive over time | P2 | `AG-COMMON-704`, `AG-COMMON-705`, `AG-COMMON-902` |

## 3. Practices rejected or adapted

| # | Practice | Where it appears | Decision | Why |
|---|---|---|---|---|
| 1 | Named personas with a backstory and long checklists of expertise | B5, B2 | Rejected | C2 finds no gain from personas in system prompts; P1 says one specific sentence is enough. Each file opens with one sentence |
| 2 | Rosters of a hundred agents or more | B1, B2 | Rejected | The brainstorming fixes eight roles; every description competes for the orchestrator's attention (A1), and large tool and agent sets blur the choice (E3, B8) |
| 3 | Zero-exception rules written only as prose | Common in B1, B2 | Adapted | A4 and A3 say such rules belong in hooks, deny rules or managed settings. The definitions state them (`AG-COMMON-405` to `AG-COMMON-408`), and their enforcement is deferred to the tooling prompt (README §6.4) |
| 4 | Read-only reviewers through `tools: Read, Grep, Glob` | A4 | Adapted | The three reviewing roles must run builds and tests and write their own report and `ART-TRACE` cells, so a pure read-only list does not fit. The boundary is a rule (`AG-CR-102`, `AG-QA-103`, `AG-SEC-103`) until write access can be scoped by path. The opposite practice, reviewers with full edit tools and no rule (B2's reviewer file), is rejected |
| 5 | Agents editing each other's outputs or the same files | A6 warns against it; C1 | Rejected | `AG-COMMON-410`; the workflow gives each artifact one owner |
| 6 | Free agent-to-agent conversation as the coordination channel | A6 (experimental), B5 | Rejected | C3 lists misalignment between agents among the main failure causes; B21 lists insecure inter-agent communication. Agents talk only through Questions and Handoffs in `ART-JOURNAL` |
| 7 | Hands-off loops that run until done, and automatic merging | C5 | Rejected | `AG-COMMON-405`, `AG-COMMON-501`. The author of C5 advises against it on an existing codebase |
| 8 | Self-review in the author's own context as the quality step | Common | Rejected as a verdict, kept as a check | E6: an agent praises its own work. `AG-COMMON-601` to `AG-COMMON-606` are self-checks; `AG-COMMON-412` forbids self-approval |
| 9 | Capitalised "iron laws" and stacked emphasis | B3, B7 | Adapted | P1 and A4: emphasis makes a model over-apply a rule. MUST, SHOULD and MAY are kept because the prompt and the workflow use them as RFC 2119 terms; no other emphasis is used and reasons are given instead |
| 10 | Standing instructions to "always delegate" or "use subagents liberally"; token budgets written in the prompt | `workflow-orchestration`; warned against in A4, P2 | Adapted | Delegation is a MAY, limited to read-only exploration (`AG-COMMON-006`). Budgets belong to the harness |
| 11 | Parallel agents on tightly coupled work | Warned against in E2, C1 | Rejected | The workflow is sequential within an increment; only independent increments run in parallel (`AG-ARCH-010`) |
| 12 | Large always-loaded context files | Warned against in C4, A3 | Rejected | C4 measures no gain in success and a higher cost. Agents load what their phase lists (`AG-COMMON-001`) |
| 13 | Per-agent persistent memory (the `memory` field of A1) | A1 | Rejected | `FW-RES-003`: nothing needed to continue may live outside the artifacts. The lessons log is the only store across sessions (`AG-COMMON-002`, `AG-COMMON-701`) |
| 14 | Interviewing the human interactively until the specification can be written | A4 | Adapted | Humans answer asynchronously here. The Product manager asks batched Questions with options and a recommendation (`AG-COMMON-103`) |
| 15 | Citing every security requirement by ASVS identifier | B19 | Not adopted as a rule | It presumes a standard the project may not use. A project that follows ASVS states it in its Project Context security rules |
| 16 | A usability heuristics checklist for the Designer | B27 | Not adopted as a rule | The heuristics cannot be checked from the output; the testable parts are in `AG-DES-003`, `AG-DES-004` and `AG-DES-006` |
| 17 | One architecture decision record per decision | B23 | Not adopted as a rule | `ART-RFC` and its Decision already record the choice. A project that keeps such records lists them as documentation to update in `ART-PLAN` |
| 18 | Unsupervised permission modes | A8 | Rejected here | A8 limits them to isolated environments. Sandboxing and permissions are for the tooling prompt |

## 4. Not verified

- Wording. Passages from A1 (most of it), A2, A8, E1 to E7, P4 and the community sources were read through an extraction step. They are paraphrased above; none should be quoted without opening the page.
- The confidence threshold of 80 for review findings is cited from P4. The plugin's own README in the `anthropics/claude-code` repository returned "not found".
- The titles of the OWASP agentic risks come from the announcement (B21); the resource page showed only a cover. The phrase "least agency" was found only in secondary results.
- BMAD's conventions beyond its named personas (B5) were not checked: its documentation page redirected.
- The collections B1 and B2 are not internally consistent (stated agent counts differ from their tables; B2's README and its reviewer file disagree on reviewer tools). They are cited as evidence of what is common, not as authorities.
- `github/awesome-copilot` and the AGENTS.md specification were consulted but support no rule here, so they are not listed in §1.
- Frontmatter. The fields this design uses (`name`, `description`, `model`, `effort`, `tools`) and their values (`sonnet`, `opus`; `low` to `max`) are as documented in A1 on the research date. A1 notes that the effort levels available depend on the model.
