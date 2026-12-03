# Decision Record (VP Engineering, 2026-12-03)

| | |
|---|---|
| **Status** | **Decided and applied.** Every Decision column in Parts A, B and C is filled, and the decisions are applied in Draft v2 of the specifications (2026-12-03). The new [board core](docs/workflows/board-core.md) holds the shared rules. [Where each decision was applied](#where-each-decision-was-applied) maps every ID to the documents that changed |
| **Scope** | All 92 items of Parts A to C, plus the §3 file changes and the §4 and §11 skill lists |

## Framing: five principles behind the calls

1. **Validate before we specify further.** We have about 60k words of specification and zero real items. Specification growth stops here (`HI-10`). The next learning comes from running real work through the drafts (`HI-11`), not from writing more.
2. **Code enforces, prompts judge.** Anything a program can check (transitions, labels, claims, ownership, routing, scheduling, observation windows) moves out of the prompts and into the harness (`HI-02`). This shaped about fifteen decisions below (`FB-09`, `FB-14`, `FWF-07`, `FWF-13`, `AGF-07`, `AGF-12`, among others).
3. **Ceremony must earn its cost.** Small work must be cheap (`HI-04`, XS lane). Scrutiny is not the same as size (`FWF-09`). Humans see one inbox, not a stream of pings (`HI-05`). Human attention is the scarcest resource in the system.
4. **Humans keep what is irreversible: not negotiable for v1.** Weakening a check (`AGQ-01`), production mitigations (`OQ-34`, `AGF-15`), touching released systems or personal data (`AGF-11`), trunk merges, and rule changes (`AGQ-05`). The one relaxation, reproduction before expedite approval (`OQ-31`), changes nothing.
5. **Measure from item one; every constant is a starting value.** Versioning (`HI-06`), an evaluation set (`HI-07`) and per-item metrics are what let us revisit `AGQ-03`, `AGQ-08`, `OQ-32`, `OQ-36` and `OQ-64` on evidence instead of opinion.

## Tally

| Outcome | Items |
|---|---|
| **Adopted as recommended** | The large majority. The authors' recommendations were sound and mostly consistent with each other |
| **Adopted, amended** | `AGQ-03` (tier abstraction, cost ceiling), `OQ-61` (spend from day one), `OQ-65` (fixed location under `docs/research/`), `AGF-01` (generated, not hand-edited), `AGF-07` (release at a safe point), `AGF-12` (harness owns the window), `FB-07` (immediate alert for leaked secrets), `HI-04` (objective XS eligibility), `HI-09` (README is the overview), `HI-11` (before the reconcile pass, not after) |
| **Rejected or deferred** | `FWF-09` (class L for one-line fixes: rejected; scrutiny separated from size), `FWF-12` (outside addressees: rejected for v1), `AGQ-02` (direct doc writes: deferred), `HI-03` (building a workflow engine: deferred until the tool choice), §3 change 3 (rename `code-writer`: rejected) |

## Execution order (replaces §6, §12 and §15)

1. ~~**Today.** `HI-13`: commit the baseline; §3 changes 1 and 10.~~ Done: `e516894` on `main`; every adopted §3 change applied to `~/Documents/development/ai/` on 2026-12-03.
2. ~~**Reconcile pass.**~~ Done on 2026-12-03 at the user's request, *before* the paper prototype rather than after it as first planned. The board core was extracted (`FWF-02`), the three workflows and `docs/agents/` were revised, and each document ends with a "Changes in Draft v2" log.
3. **Next, in parallel.** `HI-11`, the paper prototype: one real class S feature and one real bug, run by hand against Draft v2. Because the reconcile pass came first, the prototype now checks the revised specifications and does not inform them. `HI-12`, the existing-solutions research (self-hosted, low maintenance).
4. **Re-open only what the prototype contradicts**, with the evidence, as a Draft v3 change log.
5. ~~**PRD.**~~ Done: [docs/prd.md](docs/prd.md), with the paper prototype as its milestone `M0`. Requirements: `HI-01`, `HI-02`, `HI-03` (format only, informed by `HI-12`), `HI-05`, `HI-06`, `HI-07`, `HI-08`, plus the `HI-04` lanes. They are already stated as requirements in [board-core.md](docs/workflows/board-core.md) §7 to §11.
6. **Skills (§4, §11) last.** They are written against the generated role cards, and the mechanical ones become harness tools instead of skills.

## Where each decision was applied

Generated from the "Changes in Draft v2" section of each document on 2026-12-03. A document is listed when its change log cites the decision.

| Decision | Applied in |
|---|---|
| `AGQ-01` | [feature](docs/workflows/feature-workflow.md), [agents](docs/agents/README.md), [architect](docs/agents/architect.md), [qa](docs/agents/qa.md) |
| `AGQ-02` | [feature](docs/workflows/feature-workflow.md), [agents](docs/agents/README.md), [doc-writer](docs/agents/doc-writer.md) |
| `AGQ-03` | [board-core](docs/workflows/board-core.md), [agents](docs/agents/README.md) |
| `AGQ-04` | [agents](docs/agents/README.md), [reuse-audit](docs/agents/reuse-audit.md) |
| `AGQ-05` | [board-core](docs/workflows/board-core.md), [agents](docs/agents/README.md) |
| `AGQ-06` | [feature](docs/workflows/feature-workflow.md), [agents](docs/agents/README.md), [architect](docs/agents/architect.md), [reuse-audit](docs/agents/reuse-audit.md) |
| `AGQ-07` | [agents](docs/agents/README.md) |
| `AGQ-08` | [feature](docs/workflows/feature-workflow.md), [agents](docs/agents/README.md) |
| `AGQ-09` | [feature](docs/workflows/feature-workflow.md), [agents](docs/agents/README.md), [code-reviewer](docs/agents/code-reviewer.md) |
| `FB-01` | [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [agents](docs/agents/README.md), [doc-writer](docs/agents/doc-writer.md) |
| `FB-04` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [agents](docs/agents/README.md), [product-manager](docs/agents/product-manager.md), [qa](docs/agents/qa.md) |
| `FB-11` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md) |
| `FB-02` | [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [agents](docs/agents/README.md) |
| `FB-03` | [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [agents](docs/agents/README.md) |
| `FB-06` | [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md) |
| `FB-09` | [feature](docs/workflows/feature-workflow.md), [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md) |
| `FB-14` | [board-core](docs/workflows/board-core.md), [agents](docs/agents/README.md) |
| `FB-05` | [board-core](docs/workflows/board-core.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md) |
| `FB-07` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [agents](docs/agents/README.md), [security-analyst](docs/agents/security-analyst.md) |
| `FB-08` | [board-core](docs/workflows/board-core.md), [agents](docs/agents/README.md) |
| `FB-12` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md) |
| `FB-10` | [feature](docs/workflows/feature-workflow.md), [agents](docs/agents/README.md), [code-reviewer](docs/agents/code-reviewer.md) |
| `FB-13` | [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md), [architect](docs/agents/architect.md) |
| `OQ-30` | [bug](docs/workflows/bug-workflow.md), [agents](docs/agents/README.md) |
| `OQ-60` | [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md) |
| `OQ-31` | [bug](docs/workflows/bug-workflow.md), [agents](docs/agents/README.md), [qa](docs/agents/qa.md) |
| `AGF-11` | [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md), [security-analyst](docs/agents/security-analyst.md) |
| `OQ-33` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md) |
| `OQ-61` | [board-core](docs/workflows/board-core.md), [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md) |
| `OQ-62` | [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md) |
| `OQ-63` | [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md) |
| `AGF-06` | [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md), [doc-writer](docs/agents/doc-writer.md) |
| `OQ-32` | [bug](docs/workflows/bug-workflow.md) |
| `OQ-34` | [bug](docs/workflows/bug-workflow.md), [agents](docs/agents/README.md) |
| `OQ-65` | [board-core](docs/workflows/board-core.md), [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md), [code-writer](docs/agents/code-writer.md) |
| `OQ-35` | [bug](docs/workflows/bug-workflow.md) |
| `OQ-37` | [bug](docs/workflows/bug-workflow.md) |
| `OQ-64` | [research](docs/workflows/research-workflow.md) |
| `OQ-36` | [bug](docs/workflows/bug-workflow.md) |
| `OQ-66` | [research](docs/workflows/research-workflow.md) |
| `OQ-38` | [bug](docs/workflows/bug-workflow.md) |
| `FWF-04` | [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md) |
| `FWF-07` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md) |
| `FWF-11` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md) |
| `FWF-01` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md) |
| `FWF-02` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md) |
| `FWF-03` | [board-core](docs/workflows/board-core.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md) |
| `FWF-05` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md) |
| `FWF-06` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md) |
| `FWF-08` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md) |
| `FWF-09` | [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [agents](docs/agents/README.md), [code-writer](docs/agents/code-writer.md), [product-manager](docs/agents/product-manager.md), [security-analyst](docs/agents/security-analyst.md) |
| `FWF-10` | [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md) |
| `FWF-12` | [board-core](docs/workflows/board-core.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md) |
| `FWF-13` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md) |
| `FWF-14` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md) |
| `AGF-01` | [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md) |
| `AGF-02` | [agents](docs/agents/README.md), [code-writer](docs/agents/code-writer.md) |
| `AGF-03` | [agents](docs/agents/README.md) |
| `AGF-04` | [agents](docs/agents/README.md) |
| `AGF-05` | [agents](docs/agents/README.md), [qa](docs/agents/qa.md) |
| `AGF-07` | [board-core](docs/workflows/board-core.md), [bug](docs/workflows/bug-workflow.md), [agents](docs/agents/README.md) |
| `AGF-08` | [agents](docs/agents/README.md) |
| `AGF-09` | [agents](docs/agents/README.md), [code-reviewer](docs/agents/code-reviewer.md), [doc-writer](docs/agents/doc-writer.md), [qa](docs/agents/qa.md), [security-analyst](docs/agents/security-analyst.md) |
| `AGF-10` | [agents](docs/agents/README.md), [architect](docs/agents/architect.md) |
| `AGF-12` | [bug](docs/workflows/bug-workflow.md), [agents](docs/agents/README.md), [qa](docs/agents/qa.md) |
| `AGF-13` | [agents](docs/agents/README.md) |
| `AGF-14` | [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md) |
| `AGF-15` | [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md) |
| `HI-01` | [agents](docs/agents/README.md), [README](README.md) |
| `HI-02` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [research](docs/workflows/research-workflow.md), [agents](docs/agents/README.md), [README](README.md), [reuse-audit](docs/agents/reuse-audit.md) |
| `HI-03` | [README](README.md) |
| `HI-04` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [agents](docs/agents/README.md) |
| `HI-05` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md), [bug](docs/workflows/bug-workflow.md), [README](README.md) |
| `HI-06` | [board-core](docs/workflows/board-core.md), [agents](docs/agents/README.md), [README](README.md) |
| `HI-07` | [board-core](docs/workflows/board-core.md), [agents](docs/agents/README.md), [README](README.md) |
| `HI-08` | [board-core](docs/workflows/board-core.md), [bug](docs/workflows/bug-workflow.md), [agents](docs/agents/README.md), [README](README.md) |
| `HI-09` | [board-core](docs/workflows/board-core.md), [feature](docs/workflows/feature-workflow.md) |
| `HI-10` | Process: this decision session and the reconcile pass of Draft v2 |
| `HI-11` | [README](README.md) |
| `HI-12` | Process: answered in [existing-solutions.md](docs/tooling/existing-solutions.md); Stack A decided by the owner on 2026-12-03 and carried into the [PRD](docs/prd.md) |
| `HI-13` | Process: done, baseline commit `e516894` on `main` |

The §3 changes concern your personal files in `~/Documents/development/ai/`, outside this repository. **Applied on 2026-12-03**: changes 1, 2 and 4 to 10 as decided (change 1 includes `CLAUDE.md`, `rules/code-review-artifact.mdc`, the `pr-assessment` skill and its render script, `plan-write-review.js` and the profile); change 3 rejected, so `code-writer` keeps its name. See [reuse-audit.md](docs/agents/reuse-audit.md).

---

# Part A: Feedback and Change Suggestions from the Agent Definitions

| | |
|---|---|
| **Status** | Decided and applied 2026-12-03 (Draft v2; see the Decision Record above) |
| **Written** | 2026-12-02, at the end of prompt 02 (agent definitions) |
| **Written against** | [docs/workflows/feature-workflow.md](docs/workflows/feature-workflow.md) Draft v1 and [docs/agents/](docs/agents/README.md) Draft v1 |
| **Not covered** | The bug and research workflows were written afterwards, and I did not assess them. Their feedback is Part B of this file (§7 to §12), written by the session that produced them |

This file gathers, in one place, what I found while writing the agent definitions and what I suggest changing. It has four lists:

1. Decisions I need from you (§1).
2. Changes I suggest to the feature workflow (§2).
3. Changes I suggest to your existing files in `~/Documents/development/ai/` (§3).
4. Skills the agents need that do not exist yet (§4).

The IDs (`AGQ-nn`, `FB-nn`, `AGA-nn`) are those of [docs/agents/README.md](docs/agents/README.md) §6, where the same items appear in shorter form. The **Decision** column holds the decision of 2026-12-03 with its arguments (see the Decision Record at the top).

## 1. Decisions needed

Ranked by how much depends on each. The first three change how the agents behave; the others are adjustments.

| ID | Question | What I did | My recommendation | Decision |
|---|---|---|---|---|
| `AGQ-01` | How far may the Architect agent decide alone after `G-PLAN`? The workflow lets it approve contract and plan amendments, deviations and skipped or weakened tests | Narrowed the last two (`AG-ARCH-103`): allowed only when no criterion, no other increment and no security surface is affected; anything else is a `D-WAIVER` request to you | Keep the narrowing. These Decisions are the only way a check gets weaker without a human seeing it |  **Adopt the narrowing.** A weakened check that no human sees is how quality erodes without anyone noticing, so it must always go through `D-WAIVER`. The cost is low: the narrowed cases are rare, and the Architect keeps full autonomy over contract and plan amendments, which is where flow matters. Add one thing: every Architect amendment is listed in the `G-RELEASE` request so that nothing goes unseen |
| `AGQ-02` | Does the Doc writer write directly on the change line, or deliver patches that the Code writer applies? | Patches (`AGA-03`, `AG-DOC-101`), because the workflow says only the Code writer changes `ART-CHANGE` | Keep patches until write access can be scoped by path. Then let the Doc writer commit documentation files directly: it saves one exchange per documented increment |  **Patches for v1; direct writes deferred.** One writer per change line means no two agents commit on the same branch at the same time, so there are no conflicts and accountability stays simple. Revisit once path-scoped permissions are enforced by the harness (`HI-02`) and rework metrics show what the extra exchange costs |
| `AGQ-03` | Is the model and effort table right for your budget? | Architect, Code reviewer and Security analyst on `opus` for every class; the others on `sonnet`, moving to `opus` for class L (except the Doc writer). Effort: medium for S, high for M, xhigh for L on the three `opus` roles | Start with the table, then adjust from measured rework rounds per role. Decide separately whether the top tier should be a newer model than `opus` |  **Adopt the table as v1, amended.** Keep only tier names (`standard`, `deep`) in agent files and map them to models in one table, so moving to a newer model is a one-line change. The roles on `deep` are the ones whose mistakes escape to production; the others stay cheap. Add a cost ceiling per class that triggers a stop condition, and revisit the table after the first 20 items with rework rounds and cost per role (`HI-07`) |
| `AGQ-04` | `code-writer` and `code-reviewer` have the same names as your personal agents. In a harness project the harness versions shadow them | Kept the role names | Rename the personal reviewer (§3, change 1). Decide whether the personal writer is still needed (§3, change 3) |  **Adopt.** Rename the personal reviewer now (§3 change 1): shadowing it breaks `pr-assessment` silently, which is the worst kind of failure. Keep the `code-writer` name (§3 change 3): the two definitions are close, so shadowing is harmless as long as the content converges |
| `AGQ-05` | Who approves a rule change that comes from lessons, and is the lessons log per project or shared? | A human, unspecified; one log per project | You, as maintainer of the harness, for the agent definitions; the human owner for project rules. One log per project |  **Adopt.** The harness maintainer approves changes to agent definitions and the project owner approves project rules. This puts each approval with the person who carries the consequence. Keep one lessons log per project, stored on the board rather than in the repository (`HI-08`) |
| `AGQ-06` | Should `ART-RFC` get an independent agent review before `G-PLAN`? | Self-check only (`AG-ARCH-008`) | Yes for class L: a second Architect instance running `rfc-reviewer` as an `EXT-REFINEMENT` step. It lowers your reading load at the gate |  **Adopt: required for class L, optional `EXT-REFINEMENT` step for M.** An RFC mistake is the most expensive one to find late, and the `rfc-reviewer` skill already exists. An independent instance (not the author) cuts the reading load at `G-PLAN`, and that reading load is the real bottleneck |
| `AGQ-07` | Are the Product manager and the Designer right without a shell? | No shell (`AGA-10`) | Keep. A project whose mock-up tooling needs commands grants it explicitly |  **Adopt (no shell).** Least privilege: these roles produce documents, not builds. A project that needs mock-up tooling grants it explicitly in its Project Context, and the grant is visible and reviewable |
| `AGQ-08` | Are the constants right? Three attempts before stopping; 20 lines for a mechanical documentation change; fifteen rules per file; half over the estimate before a split | As stated | Keep as starting values and revisit with data |  **Adopt as defaults, made project parameters.** None of these constants is backed by data yet, so they must be tunable without editing the specification (`FB-12`). Revisit at 20 items using `HI-07` metrics |
| `AGQ-09` | Keep the reviewer's assessment (risk, confidence) as a `note` finding? | Kept, as SHOULD (`AG-CR-008`) | Keep until `FB-10` is settled |  **Superseded by `FB-10` (adopted).** The assessment moves to a dedicated section of `ART-REVIEW`. Leaving it as a `note` finding mixes a verdict with defects and buries the first thing I read at `G-INTEGRATE` |

## 2. Suggested changes to the feature workflow

Each entry gives the problem, the change I suggest, and what it would simplify in the agent definitions. Grouped by effect.

### 2.1 Conflicts: two statements that cannot both hold

| ID | Problem | Suggested change | Affects | If adopted | Decision |
|---|---|---|---|---|---|
| `FB-01` | The Doc writer "edits documentation inside an increment's change line" (§6.1, §3.4.1), but "only the Code writer changes" `ART-CHANGE` (§2.12) | Pick one. Either §2.12 allows the Doc writer to change documentation files under the Code writer's claim, or §3.4.1 and §6.1 say the Doc writer supplies content that the Code writer applies | `FW-ART-004`, §2.12, §3.4.1, §6.1 | Settles `AGQ-02`; `AGA-03` becomes a statement of the workflow |  **Adopt option 2: the Doc writer supplies content and the Code writer applies it.** This matches `AGQ-02` and keeps the rule that one role changes `ART-CHANGE`. Reword §3.4.1 and §6.1, and leave §2.12 as it is |
| `FB-04` | Some exit criteria have a role write into an artifact it does not own: QA "has set Verifiability" in `ART-CRITERIA`; the Product manager "confirms" scope conformance in `ART-ACCEPT` | Reword them as "a confirmation by *role* is recorded, with its Question ID", or declare field-level ownership as `ART-TRACE` already does | `FW-REF-CRITERIA-004`, §2.8, §2.15, `FW-ART-004` | `AGA-06` becomes a statement of the workflow |  **Adopt field-level ownership** (the `ART-TRACE` model) rather than recorded confirmations. One ownership model for every artifact is easier to reason about, and the harness can check it (`HI-02`). It also settles the same question for `FWF-11` |
| `FB-11` | Throwaway evaluation code must stay off the item's lines, and work in progress must be stored where another instance can reach it. No defined location satisfies both | Define a "scratch line": a line that is never integrated, named in the Handoff | `FW-REF-TECH-102`, `FW-RES-004` | `AGA-17` becomes a statement of the workflow |  **Adopt the scratch line.** The bug and research workflows reuse it (`BW-REF-102`, `RW-PRT-002`), so one definition replaces three. It is cheap to enforce with a naming prefix (`scratch/`) that branch protection never lets reach an integration line |

### 2.2 Ownership gaps: work with no accountable role

| ID | Problem | Suggested change | Affects | If adopted | Decision |
|---|---|---|---|---|---|
| `FB-02` | Integrating an increment is an activity of the `FW-REV` column, outside every sub-phase, so it has no accountable role | Name the Code writer as accountable for `FW-REV-002` to `FW-REV-004`, or make integration a sub-phase with its own ID | `FW-REV-002` to `FW-REV-004`, `FW-GEN-012`, `G-INTEGRATE` | The added matrix row and `AGA-04` become statements of the workflow |  **Adopt: the Code writer is accountable for `FW-REV-002` to `FW-REV-004`**, with no new sub-phase. It already holds the change line and every report of the round, so it is the only role with the full picture. A new sub-phase would add ceremony and no information. The harness may still run the merge mechanically |
| `FB-03` | `FW-REF` has two successive owners and `FW-REV` three concurrent ones plus QA, while principle PR-5 asks for one accountable role per phase | Say in `FW-GEN-012` that a column with sub-phases has one accountable role per period, and name them as §3.3 and §3.5 already do | PR-5, `FW-GEN-012`, §3.3, §3.5 | The split matrix rows need no explanation |  **Adopt.** PR-5 is about accountability being clear at any given moment, not about a column having a single owner over its whole life. Saying "one accountable role per period" keeps the principle and matches what §3.3 and §3.5 already describe |
| `FB-06` | At the rework limit "the owner" must request `D-DISPUTE`, but an increment in review has three owners and, in rework, a fourth | Name the requester: the Code writer for an increment (it holds all the reports of the round), the sub-phase owner in refinement | `FW-GEN-009`, `FW-REV-106` | `AGA-07` becomes a statement of the workflow |  **Adopt as suggested:** the Code writer for an increment, the sub-phase owner in refinement. A dispute request needs the full history of the round, and only that role holds it |
| `FB-09` | The activities of `FW-DONE` have no executor: the owner is the human and there is no participant | Name the Harness as the executor of the four mechanical activities | §3.8, `FW-DONE-001` to `FW-DONE-004` | None; the matrix already shows it |  **Adopt: the Harness executes, the human stays owner.** These four activities are mechanical, so they belong in code (`HI-02`). Spending a model session on them adds cost and failure modes for no judgment |
| `FB-14` | A role must answer its open Questions before new work, but with several instances of a role nothing says which one answers | Give a Question a claim, or state that the harness routes each Question to one instance | `FW-QST-006`, `FW-RES-002` | `AG-COMMON-003` can cite the mechanism |  **Adopt: the harness routes each Question to exactly one instance.** Routing is mechanical, and letting instances claim Questions invites races and duplicate answers. Decide it together with `FWF-07`, `OQ-33` and `AGF-07` as one scheduling rule |

### 2.3 Missing pieces

| ID | Problem | Suggested change | Affects | If adopted | Decision |
|---|---|---|---|---|---|
| `FB-05` | The content of a request to a human is specified (`FW-HUM-003`), but `ART-JOURNAL` has no entry type to hold it. Using a Question would subject gates to reminders and to `LB-02`, which they must not be | Add a fourth entry type, Request, with the fields of `FW-HUM-003`, exempt from `FW-QST-009` | `FW-HUM-003`, §2.5, `FW-QST-009` | `AGA-05` and `AG-COMMON-305` point to the entry type instead of the Handoff's *next action* |  **Adopt the Request entry type.** It is the building block of the human inbox (`HI-05`), and eight bug and research gates reuse it (§10). Treating gates as Questions would wrongly subject them to `LB-02` and to reminders meant for something else |
| `FB-07` | Code review and QA have a rule for defects that exist independently of the increment. Security review has none, and there is no urgent path for a serious vulnerability or a leaked secret found on the trunk | Add the equivalent of `FW-REV-CODE-102` to `FW-REV-SEC`, and an urgent path to a human | `FW-REV-CODE-102`, `FW-REV-QA-103`, §3.5.2 | `AG-SEC-203` cites the workflow instead of defining the behaviour |  **Adopt both parts.** Security review needs the same rule for defects found outside the increment as code review and QA. The urgent path is the bug workflow's expedited path (§10). Exception: a leaked secret notifies the human at once, outside the inbox queue, because the cost of exposure grows by the minute |
| `FB-08` | The Project Context has no owner and no way to amend it. The learning loop must write lessons and project rules somewhere, and they must not wait for a release to reach the trunk | Define who owns the Project Context, how a rule in it changes, and where the lessons log lives | §1.6, §6.1 (last item), §6.4 | Settles `AGQ-05`; `AG-COMMON-701` to `AG-COMMON-705` cite the mechanism |  **Adopt, together with `HI-08` and `AGQ-05`.** The project's human owner owns the Project Context. Rules change through a pull request to the project repository, because agents load them from there. Lessons live on the board, so they never wait for the trunk |
| `FB-12` | Loops between roles are bounded by `P-REWORK-LIMIT`. Attempts by one role inside a phase (`LB-11`, a failing check) are not | Add a project parameter for it, default 3 | `FW-GEN-009`, `LB-11`, §4.9 | `AG-COMMON-501` cites the parameter; `AGA-08` goes |  **Adopt `P-ATTEMPT-LIMIT`, default 3.** A limit that is not a parameter cannot be tuned per project, and an attempt loop with no limit is the costliest failure an agent can have. The bug workflow's `P-REPRO-ATTEMPTS` becomes a use of it |
| `FB-10` | `ART-REVIEW` has no place for a reviewer's overall assessment (risk, confidence), which is what you would read first at `G-INTEGRATE` | Add an optional Assessment section to the report | §2.14, `G-INTEGRATE` | Settles `AGQ-09`; `AG-CR-008` uses the section instead of a `note` finding |  **Adopt an optional Assessment section** (risk, confidence, what to look at first). It is the first thing a human reads at `G-INTEGRATE`, so it needs a fixed place. It also settles `AGQ-09` |
| `FB-13` | Agents review `ART-RFC` only in parts (threats, feasibility, test strategy). No agent reviews it as a whole before you do | Offer an RFC review as a declared `EXT-REFINEMENT` step, or require it for class L | §3.3.4, `G-PLAN`, `EXT-REFINEMENT` | Settles `AGQ-06` |  **Adopt; same decision as `AGQ-06`.** Required for class L, optional for M, and the same step covers `G-FIX` and `G-FRAME` (§10) |

## 3. Suggested changes to your existing files

All in `~/Documents/development/ai/`. Each is independent. The full audit, with a verdict per file, is in [docs/agents/reuse-audit.md](docs/agents/reuse-audit.md).

| # | File | Change | Why | Decision |
|---|---|---|---|---|
| 1 | `agents/code-reviewer.md` | Rename it (for example `pr-assessor`) and update the references in `skills/pr-assessment/SKILL.md` and `workflows/plan-write-review.js` | In a harness project the harness's `code-reviewer` shadows it, and `pr-assessment` would receive a Review Report instead of the scorecard and HTML page it expects |  **Adopt; do it first.** It prevents a silent breakage: `pr-assessment` would receive a Review Report instead of a scorecard and HTML page. Also update `~/.claude/CLAUDE.md` ("Code reviews always produce an artifact") and `rules/code-review-artifact.mdc`, which name the agent |
| 2 | `agents/code-writer.md` | Add three rules: no ticket keys in comments; see each new test fail before trusting it; no dependency added without saying so | Your profile records them as corrections made after the agent was written |  **Adopt.** These three rules are corrections you already made by hand. Encoding them stops the same corrections from repeating |
| 3 | `agents/code-writer.md` | Decide whether it keeps its name for work outside the harness, or is replaced by the harness definition | Same shadowing as change 1; here the two definitions are close enough that one may do |  **Keep the name; converge the content.** The harness definition is the source of truth, and the personal one stays for work outside the harness, with change 2 applied. The definitions are close enough that shadowing is harmless |
| 4 | `skills/commit-and-pr/SKILL.md` | Add an unattended mode for an agent holding an increment: no explicit request needed, branch name derived from the item and increment IDs, a missing tool reported as a stop instead of a menu | Its three interactive steps block an autonomous Code writer. `git-workflow.mdc` already authorises committing and pushing without asking |  **Adopt as an opt-in unattended mode**, triggered only when the harness holds the increment. Interactive stays the default for human sessions. A missing tool must be reported as a stop, not a menu, or an autonomous Code writer stalls |
| 5 | `skills/workflow-orchestration/SKILL.md` | Give lessons a structured form (trigger, pattern, rule concerned, proposed change, status), and add "a lesson seen on two tasks becomes a rule proposal" | Free-text lessons only accumulate; structured ones can be counted, promoted or pruned |  **Adopt the structured schema** (trigger, pattern, rule concerned, proposed change, status). Use the same schema for board lessons (`HI-08`), so personal and harness lessons can be counted the same way |
| 6 | `skills/rfc-reviewer/SKILL.md` | Add three checklist items: every `must` criterion assessed per option; a shared contract implementable from both sides; a test strategy per kind of criterion | The checklist predates the workflow's RFC sections, and the Architect self-checks with it |  **Adopt.** The Architect self-checks with this checklist, so a gap in the checklist is a gap in every RFC |
| 7 | `rules/feature-development.mdc` | Point to the feature workflow for harness projects and give the vocabulary mapping (iteration = increment, feature branch = integration line) | Avoids two competing descriptions of the same process |  **Adopt.** Two competing descriptions of the same process guarantee drift. A pointer plus a vocabulary mapping costs ten lines |
| 8 | `rules/git-workflow.mdc` | Add "after a line is merged, new work goes on a new line" | It is in your profile and in one project's lessons file, but not in the rule every project loads |  **Adopt.** A lesson recorded in your profile and one project belongs in the rule that every project loads |
| 9 | `workflows/plan-write-review.js` | Align its severities (`low`, `medium`, `high`) with the workflow's (`blocker`, `major`, `minor`, `note`), or mark it as not for harness projects | One severity vocabulary across reviews |  **Adopt the alignment** (`blocker`, `major`, `minor`, `note`). One severity vocabulary across all reviews makes findings comparable and mergeable |
| 10 | `skills/bump-plugin-version/SKILL.md` | Stop before the merge and hand over to you | It merges its own pull request, which contradicts `git-workflow.mdc` |  **Adopt; do it first.** It contradicts your own `git-workflow.mdc` (Step 7 runs `gh pr merge`). Stop after CI is green and hand over |

## 4. Skills the agents need and that do not exist

Names and purposes only; none is written. Each agent file lists the ones it would use.

| Skill | Purpose | Used by |
|---|---|---|
| `item-pickup` | Load the item's state in the required order, check entry criteria, record the claim | Every agent |
| `journal-entries` | Write a Question, Decision, Handoff or request to a human in the workflow's form | Every agent |
| `product-spec` | Elicit scenarios, including error cases, and fill the Product Spec | Product manager |
| `success-criteria` | Write criteria as Given / When / Then and walk the non-functional categories | Product manager |
| `design-spec` | Build the flow and state matrix with a testable description of each state | Designer |
| `increment-breakdown` | Split an option into increments, with the dependency graph and the traceability matrix | Architect |
| `change-description` | Write the Change Description and Test Report from a diff and its check results | Code writer |
| `review-report` | Write a Review Report of any kind | Code reviewer, QA, Security analyst |
| `qa-evidence` | Run a build, drive its interfaces, capture replayable evidence | QA |
| `acceptance-report` | Compile the Acceptance Report from the traceability matrix and the item's reports | QA |
| `threat-review` | Threat-model an RFC by trust boundary | Security analyst |
| `security-triage` | Triage the twelve security surfaces on a change set; audit dependencies and secrets | Security analyst |
| `doc-inventory` | Find every document a scope affects | Doc writer |
| `change-summary` | Write the user-visible, operational and migration lists | Doc writer |

> **Decision (2026-12-03): deferred until after the PRD, and triaged first.** `item-pickup` and `journal-entries` are mechanical (load state, check entry criteria, record a claim, write a typed entry). Under `HI-02` they become harness tools (CLI or MCP) that agents call, not skills that agents interpret. The rest are judgment skills, written against the generated role cards (`HI-01`) and checked on the reference items of `HI-07`. Writing them now would bind them to prose that the reconcile pass will change.

## 5. Related lists to analyse at the same time

The bug and research workflows carry their own feedback, first written in [docs/workflows/research-workflow.md](docs/workflows/research-workflow.md) and now consolidated as Part B of this file. I did not write it and have not assessed it. Three of its findings on the feature workflow touch the same points as mine and should be decided together; Part B takes them up in §8.1, as `FWF-04`, `FWF-07` and `FWF-11`:

| Their finding (§7 of the research workflow) | Mine | Common point |
|---|---|---|
| 4: an item created "in TODO" has no type, content or owner | `FB-07` | Defects and vulnerabilities found outside an increment |
| 7: nothing orders the work waiting for a role | `FB-14` | Which instance takes what, and in which order |
| 11: `ART-REVIEW` and `ART-ACCEPT` are bound to feature roles and kinds | `FB-04`, `FB-10` | Who writes what in the review and acceptance artifacts |

Part B also lists fifteen findings on the agent definitions themselves, in §9 (`AGF-01` to `AGF-15`): missing bug and research phases, diagnosis and research rules, pre-emption for urgent items, model tier for triage. They call for a revision of `docs/agents/` that is not started. §12 merges a processing order with §6 below.

## 6. Suggested order

1. `AGQ-01` and `AGQ-03`: they set the agents' autonomy and cost, and depend on nothing else.
2. `FB-01`, `FB-02`, `FB-05`: they change who writes what and which records exist, so the tooling prompt needs them settled.
3. The rest of §2 together with §7 of the research workflow, as one revision of the feature workflow.
4. Then one revision of `docs/agents/`: remove the assumptions that the workflow now states, and add what §8 of the research workflow asks for.
5. §3 and §4 at any time; they do not depend on the above. Changes 1 and 10 of §3 are worth doing first: the first avoids a breakage, the second fixes a contradiction with your own rule.

> **Decision (2026-12-03):** replaced by the execution order of the Decision Record at the top. Main change: the paper prototype (`HI-11`) runs *before* the reconcile pass, so the specifications are rewritten once rather than twice.

---

# Part B: Feedback and Change Suggestions from the Bug and Research Workflows

| | |
|---|---|
| **Status** | Decided and applied 2026-12-03 (Draft v2; see the Decision Record at the top) |
| **Written** | 2026-12-02, at the end of prompt 03 (bug and research workflows), by a different session from Part A (§1 to §6) |
| **Written against** | [docs/workflows/feature-workflow.md](docs/workflows/feature-workflow.md) Draft v1, [docs/agents/](docs/agents/README.md) Draft v1, and the two files prompt 03 produced: [bug-workflow.md](docs/workflows/bug-workflow.md) and [research-workflow.md](docs/workflows/research-workflow.md) |
| **Relation to Part A** | Nothing in §1 to §6 was changed. Where an item below touches the same point as one of Part A, its ID is cited so that both are decided together. The three overlaps that §5 lists are taken up in §8.1, and the findings on the agent definitions it points to are §9 |

Part B has six lists:

1. Decisions I need from you (§7).
2. Changes I suggest to the feature workflow (§8).
3. Changes I suggest to the agent definitions (§9).
4. What Part A's suggestions would change in the bug and research workflows (§10).
5. Skills the two workflows need that do not exist yet (§11).
6. Loose ends and a suggested order (§12).

**IDs.** `OQ-nn` and `A-nn` are those of §6 of each workflow file. `FWF-nn` and `AGF-nn` are new, for this file only: `FWF-01` to `FWF-14` are rows 1 to 14 of §7 of the research workflow, and `AGF-01` to `AGF-15` are rows 1 to 15 of its §8.2, in the same order. The **Decision** column holds the decision of 2026-12-03 with its arguments (see the Decision Record at the top).

## 7. Decisions needed

Four were taken before writing and are recorded in §6.1 of each workflow file: `G-FIX` only for class M and L fixes; an expedited path that compresses and never bypasses a verification; `G-FRAME` waived for quick research; all eight columns for research. The ones below are open. Ranked by how much depends on each.

| ID | Question | What I did | My recommendation | Decision |
|---|---|---|---|---|
| `OQ-30` | Who owns root-cause analysis: the Code writer, the Architect, or a dedicated role? | The Code writer, for every class (`A-32`). The Architect plans the fix for classes M and L only | Keep the Code writer and run that phase on the `deep` tier (`AGF-02`). Move it to the Architect if the first real bugs show wrong root causes: only the phase owner and the writer of one section change. Decide with `AGQ-03` |  **Adopt: the Code writer owns root-cause analysis, on the `deep` tier (`AGF-02`).** Diagnosis happens in the code and in reproduction, where the Code writer already works, and a wrong root cause is costly and hard to spot, which is exactly what `deep` is for. Moving the phase to the Architect later is cheap, so let the first real bugs decide |
| `OQ-60` | Is research led by the role that owns the domain, or by a dedicated researcher agent? | By domain: six possible lead roles (`A-60`) | Keep by domain, with one shared block of research rules in the agents README (`AGF-03`). A researcher agent becomes worth it if research items are frequent |  **Adopt: research led by domain, with shared research rules (`AGF-03`).** A dedicated researcher would lack the domain context that makes the answer useful. One shared block of rules gives every lead role the same evidence discipline. Revisit if research items become frequent |
| `OQ-31` | May work on an eligible `sev:1` bug start before a human answers the expedite request, for example outside working hours? | No: nothing enters the pipeline without a human Decision | Allow reproduction only, in a designated environment, while the request is pending. It changes no code and no released system, and saves the first hours. Everything else waits |  **Adopt: reproduction only, while the request is pending.** It must run in a designated non-production environment with read-only access to production telemetry. It changes nothing, saves the first hours of a severe incident, and keeps the rule that no code or released system changes without a human Decision. Everything else waits |
| `AGF-11` | `AG-SEC-102` forbids tests with real personal data or against a released system in every case. `RW-PRT-004` allows them for a class L research item when the framing gate names them. Which holds? | Left the conflict visible in both files | Keep the agent rule. Tighten `RW-PRT-004`: never a released system; personal data only when anonymised |  **Adopt: the agent rule holds; tighten `RW-PRT-004`.** Research never touches a released system, and personal data is allowed only when anonymised. A research item has no business taking production or privacy risk, and keeping one strict rule avoids an exception that agents would apply inconsistently |
| `OQ-33` | How is capacity shared between bugs, features and research? | Each type has its own pick-up role and is ordered within its type (`A-49`) | One priority scale across types, `expedited` items first, no reserved share to begin with. Decide with `FB-14` and `FWF-07` |  **Adopt: one priority scale across types, `expedited` first, no reserved share.** Separate queues per type hide trade-offs that a human should see in one place. Reserved shares are premature with no volume data. Revisit if research starves (watch its time in Input) |
| `OQ-61` | In which unit is a research timebox measured for agents? | Working time, with an optional effort budget (`A-63`). Class boundaries at 1 and 5 working days | Make spend the primary limit once the tooling can meter it; keep working time as the fallback. Keep the boundaries until there is data |  **Adopt, amended: spend is the primary limit from day one, working time is the human-facing deadline.** Working days mean little to agents that run in parallel around the clock, while cost per session is already reported by the runtime. A spend budget is what actually bounds the waste |
| `OQ-62` | May a research answer reach a waiting item once its review passes, before you accept it? | No (`A-69`) | Keep, with one exception: for a waiting item labelled `expedited`, deliver after the review, marked "not yet accepted" |  **Adopt, with the `expedited` exception.** Acceptance is the human's check that the answer is fit to act on. The exception covers only items already judged urgent, and the "not yet accepted" marking keeps the risk visible |
| `OQ-63` | Is QA the right reviewer of research findings in every domain? | QA; the Architect when QA leads (`A-61`) | Keep QA for the evidence checks, on the `deep` tier (`AGF-04`) |  **Adopt: QA for the evidence checks, on `deep`, with its own findings-review rules (`AGF-04`).** Checking evidence is a verification job, which is QA's craft. `deep` because a wrong research answer spreads into every item built on it |
| `AGF-06` | The Doc writer is "accountable for no phase" (`AGA-03`), yet it leads documentation research. The Product manager and the Designer lead research without a shell (`AGA-10`) | Kept both; what must be run goes to the Code writer or the Architect | Keep. Reword `AGA-03` to "no feature phase" |  **Adopt both; reword `AGA-03` to "no feature phase".** Domain leadership does not need a shell: anything that must be run goes to the Code writer or the Architect, which keeps least privilege intact (`AGQ-07`) |
| `OQ-32` | Are the severity criteria right, and where does the list of core scenarios come from? | Four levels with objective criteria (`BW-SEV-001`); the Project Context lists the core scenarios (`A-35`) | Keep. Have the setup script ask for the core scenarios. Review the table after the first twenty bugs |  **Adopt.** Objective severity criteria remove arguments at triage. The setup script must ask for the core scenarios (they belong in the Project Context). Review the table after the first 20 bugs |
| `OQ-34` | Who applies a mitigation (a rollback, a switch-off) in the released environment? | Whoever the project's procedure designates; never an agent without a human Decision | A human only, to begin with |  **Adopt: a human only. Not negotiable for v1.** A rollback or switch-off in production is the most irreversible action in the whole system and acts outside the repository's guardrails. An operating agent role can be considered only after a track record exists (`AGF-15`) |
| `OQ-65` | Where do concluded research findings live so that later items find them? | In the closed item, plus an optional publication step (`EXT-DISPOSITION`) | Decide in the tooling prompt. A searchable location is needed, because the framing phase must look for earlier answers (`RW-REF-006`) |  **Decide now: accepted findings are published as a doc-only change under `docs/research/` in the project repository, and the publication step becomes mandatory.** Agents already search the repository, so this needs no new infrastructure and survives any tool choice. `RW-REF-006` (look for earlier answers) only works if the location is fixed |
| `OQ-35` | Should closing a duplicate need your confirmation? | No: the test is objective and you are informed (`A-36`) | Keep |  **Adopt.** The duplicate test is objective and the closure can be reversed, so a confirmation would only add gate fatigue. Being informed is enough, and an overturned closure feeds the learning loop (`AGF-13`) |
| `OQ-37` | Should a bug converted into a feature stay open until that feature is released? | No: it closes as `converted` (`A-44`) | Keep, provided the board shows the link between the two items |  **Adopt, with the board link mandatory.** Keeping the bug open would duplicate state across two items. The link keeps the reporter's trail |
| `OQ-64` | Are the evidence grades and the confidence rule right? May two secondary sources alone give `medium`? | Yes (`A-66`, `A-67`) | Keep and revisit with data |  **Adopt and revisit with data.** Two independent secondary sources at `medium` is a reasonable bar for v1. The findings review (`OQ-66`) is the safety net |
| `OQ-36` | Is an observation window of 2 working days right after a fix? | Fixed default, lengthened for rare defects (`BW-VER-003`) | Keep as a starting value |  **Adopt as a starting value**, lengthened for rare defects as stated. It becomes a parameter once observation is automated (`AGF-12`) |
| `OQ-66` | Should quick research skip the independent review as well as the framing gate? | No | Keep: the review is what stops an unsupported answer |  **Adopt (the review is kept).** The review is the only thing between an unsupported answer and a decision. Quick research skips the framing gate, not the quality bar |
| `OQ-38` | Should you be told of a class S fix before work starts, without a gate? | No | Keep |  **Adopt (no notice).** A class S fix still meets every review and `G-RELEASE`. A notice before work starts would add noise to the inbox (`HI-05`) with nothing to decide |

## 8. Suggested changes to the feature workflow

Same form as §2. "If adopted" says what it would simplify in the bug and research workflows.

### 8.1 Shared with Part A: decide together

| ID | Problem | Suggested change | Affects | If adopted | Decision |
|---|---|---|---|---|---|
| `FWF-04` (with `FB-07`) | Where the workflow creates "a new item in TODO" it gives no type, content or owner: a defect found in review, a defect kept after a failed post-release check, the follow-ups of a release. Security review has no such rule at all | Cite the hand-offs `HO-01` to `HO-03` and the type selection rule `BW-GEN-004`; add the missing rule to `FW-REV-SEC` | `FW-REV-CODE-102`, `FW-REV-QA-103`, `D-ROLLBACK`, `FW-REL-005`, `FW-TODO-103` | The three hand-offs are defined once, in the workflow that triggers them |  **Adopt, together with `FB-07`.** Cite `HO-01` to `HO-03` and `BW-GEN-004` and add the missing rule to `FW-REV-SEC`. A hand-off defined once is a hand-off the harness can automate |
| `FWF-07` (with `FB-14`) | Nothing says how a role chooses among the items waiting for it; Input is ordered and picked up by the Product manager for every item. With three item types the pick-up role differs, and urgent bugs must pre-empt | Define the ordering across types and a pre-emption rule, or defer both explicitly to the harness | `FW-INPUT`, `FW-INPUT-002`, `FW-QST-006` | Settles `OQ-33`; `BW-SEV-005`, `BW-INPUT-002`, `RW-INPUT-002` cite one rule; `A-49` goes |  **Adopt: the harness owns ordering and pre-emption**, using the single priority scale of `OQ-33`. Scheduling is mechanical and belongs in code (`HI-02`). Agents only follow the rule for releasing a claim (`AGF-07`) |
| `FWF-11` (with `FB-04`, `FB-10`) | `ART-REVIEW` has three fixed kinds bound to an increment and a revision. `ART-ACCEPT` requires the Product manager's confirmation. `ART-PLAN` and `ART-TRACE` belong to the Architect, whom a class S bug fix does not involve | Allow a kind per workflow in `ART-REVIEW`; state ownership per section and per item type | §2.10, §2.11, §2.14, §2.15 | The research review becomes an `ART-REVIEW` of kind `research` instead of a log inside the findings (`A-72` goes) |  **Adopt.** One review kind per workflow, and ownership stated per section and per item type (the same model as `FB-04`). A class S bug must not need an Architect just to own an artifact |

### 8.2 Structure: what lets three workflows share one board

| ID | Problem | Suggested change | Affects | If adopted | Decision |
|---|---|---|---|---|---|
| `FWF-01` | Five lists are declared complete for the whole board although they hold for features only: the labels, the gates ("these five"), the decision points ("these twelve"), the places a human is required, the allowed transitions | Scope each to feature items, or say that a sibling workflow may add to it | `FW-LBL-001`, §4.7.1, §4.7.2, `FW-HUM-001`, `FW-GEN-001` | The new labels, gates and transitions stop being exceptions to a closed list |  **Adopt (scope each list, and let sibling workflows extend it).** Lists declared complete when they hold for features only are a latent contradiction. Subsumed by `FWF-02` and `HI-03` once those land |
| `FWF-02` | The rules all three workflows share (columns, item record, journal, closure, labels, Questions, resumability, human interaction) live inside the feature specification | Extract a "board core" specification that the three workflows cite | §1.6, §2.3, §2.5, §2.16, §4.2, §4.5, §4.6, §4.7.3 | The reading rules `BW-GEN-003` and `RW-GEN-002` shrink to a list of artifact substitutions |  **Adopt: extract a "board core" specification. This is the first edit of the reconcile pass.** Three workflows that restate the shared rules will drift apart. It is also the prerequisite for `HI-03` and the place for the shared glossary (`HI-09`) |
| `FWF-03` | `ART-ITEM` and `ART-CLOSURE` allow feature values only: type `feature`, resolution `released` or `abandoned`. The Decision kinds have no value for an expedite, a mitigation, a conversion or a timebox | Make type and resolution per-type lists; open the list of Decision kinds | §2.3, §2.5, §2.16, `FW-DONE-001` | The "Specialisation" columns of §2.1 of both files go; those Decisions stop using kind `other` |  **Adopt.** Type and resolution become per-type lists, and Decision kinds become an open, registered list. Using `other` for an expedite or a mitigation defeats reporting and automation |

### 8.3 Missing pieces

| ID | Problem | Suggested change | Affects | If adopted | Decision |
|---|---|---|---|---|---|
| `FWF-05` | The human owner of an item created by an agent is undefined, yet one is required before promotion | State the default: the owner of the item it comes from, or a project default | `FW-TODO-002`, `FW-TODO-103` | `A-45` becomes a statement of the workflow |  **Adopt:** the owner of the source item, otherwise the project default (asked by the setup script). Every item needs a human owner, and this default needs no extra decision |
| `FWF-06` | A feature that needs research is parked in TODO (`LB-02` b) and must pass `G-INTAKE` again to resume. A bug in the same situation waits in place with `blocked` | Let a feature wait in In Refinement with `blocked` for a research item it created | `LB-02`, `FW-GEN-010`, `FW-REF-TECH-102` | Features and bugs wait the same way (`HO-09`, `BW-GEN-005`), and resuming costs no extra gate |  **Adopt: features wait in In Refinement with `blocked`, as bugs do.** Passing `G-INTAKE` again buys nothing: the human already accepted the item. One waiting mechanism for every type is simpler to build and to read |
| `FWF-08` | Response windows are in working days only, and `G-INTAKE` never sends a reminder, even for a critical defect | Allow a response window per item and a requested `G-INTAKE` | §4.9, `FW-HUM-005`, `G-INTAKE` | `P-EXPEDITED-WINDOW` and `BW-HUM-002` become uses of a general mechanism |  **Adopt both:** a response window per item, and a requested `G-INTAKE`. A critical defect cannot wait for a 2-working-day default. `P-EXPEDITED-WINDOW` becomes one use of a general mechanism instead of a special case |
| `FWF-09` | Trigger `L6` makes any change on an authentication, authorisation, secret, cryptography, personal-data or payment surface class L, whatever its size | Confirm this for one-line fixes, or separate "needs more scrutiny" from "is large" | `FW-CPX-001`, `FW-CPX-004` | Decides whether such a fix needs the plan gate `G-FIX`; `A-43` can be simplified |  **Reject class L for small changes; separate scrutiny from size.** A sensitive surface sets `security-sensitive` (deep-tier security review, `AG-COMMON-802`) and always requires a human plan review (`G-FIX` or `G-PLAN`), but the class stays based on size. Forcing a one-line auth fix through full L ceremony pushes people to work around the process, which is worse for security |
| `FWF-10` | An extension step is declared for complexity classes, not for item types, and each hook is named after a feature phase | Add the item types to the declaration; say which hooks run in phases other workflows reuse | `FW-EXT-001`, §4.8 | `A-48` goes |  **Adopt.** Extensions must declare the item types they apply to. Otherwise a project's release-notes step fires on a research item |
| `FWF-12` | A Question can be addressed to a role or to the human owner only. A bug reporter, or the person a research answer is for, may be someone else | Allow another named human as addressee, or state that the owner relays | §2.5, `FW-QST-003` | The relay sentence in `BW-TODO` goes |  **Adopt "the owner relays"; reject named outside addressees for v1.** One human interface (`HI-05`) and no identity management for people outside the system. Revisit if relaying becomes a measured bottleneck |
| `FWF-13` | The board state is "column plus labels", yet no label shows the item type | Decide: a card field or a `type:*` label | `FW-LBL-001`, PR-4 | One way to tell the three types apart on the board |  **Decide: a card field, not a `type:*` label.** Type never changes (a hand-off creates a new item), while labels are reserved for transient state that the harness derives (`HI-02`). Most boards have a native field for it |
| `FWF-14` | No verification method is "observation over a period", which an intermittent bug needs | Add it | §1.6 (Verification method) | `BW-VER-002` uses a named method |  **Adopt "observation over a period" as a named verification method.** Intermittent bugs are common, and a method with a name can be tracked by the harness across sessions (`AGF-12`) |

## 9. Suggested changes to the agent definitions

The definitions cover the feature phases only and leave the two new workflows to prompt 03 (their §6.4). These call for one revision of `docs/agents/`. The accountable role of each new phase, as rows for the responsibility matrix, is in §8.1 of the research workflow.

| ID | Problem | Suggested change | Affects | Decision |
|---|---|---|---|---|
| `AGF-01` | Each agent's `description`, phase table and inputs and outputs name feature phases and artifacts only, so an orchestrator would route no bug or research phase to any agent | Add the matrix rows and the five new artifacts to the files of the roles that write or read them | Every agent file; README §1, §2 |  **Adopt, but generated rather than hand-edited.** Routing metadata (phases, inputs, outputs per role) comes from the workflow data (`HI-03`) and lands in the role cards (`HI-01`). Editing eight files by hand for every new workflow does not scale |
| `AGF-02` | The Code writer owns root-cause analysis, but its rules cover implementing, not diagnosing, and it runs on the `standard` tier, which README §4 does not intend for errors that are costly and hard to detect | Add diagnosis rules (reproduce, instrument, bisect, causal chain with evidence, confirming experiment) and run the phase one column higher; or give the phase to the Architect (`OQ-30`) | `code-writer.md`; README §4 |  **Adopt: diagnosis rules + `deep` tier for the root-cause phase** (see `OQ-30`). Implementing and diagnosing are different skills, and the rules must say so |
| `AGF-03` | Six agents can lead research and none has research rules. `AG-COMMON-002`, `AG-ARCH-007` and `AG-ARCH-105` cover part. Missing: logging evidence with its grade, logging contradicting evidence, deriving a confidence, stopping when the timebox runs out | One shared block of research rules in the README (`OQ-60`) | README §3.1, §3.6 |  **Adopt: one shared block of research rules** (evidence grade, contradicting evidence, confidence, stopping at the timebox) in the agents README. Six lead roles must apply the same standard, so it is written once |
| `AGF-04` | The findings reviewer is QA on the `standard` tier, while independent review is on `deep`. QA's rules are about running a build, not about retrieving sources or running an experiment again | Run the findings review on `deep`, with rules of its own (`OQ-63`) | `qa.md`; README §4 |  **Adopt** (see `OQ-63`): findings review on `deep`, with its own rules for retrieving sources and running experiments again |
| `AGF-05` | Triage has no agent rules: QA has no board search and no severity rule, and `G-INTAKE` is "requested by nobody" whereas QA requests it for `sev:1` and `sev:2` | QA rules for the defect test, the duplicate search and the severity; a boundary rule for the `G-INTAKE` and `D-EXPEDITE` requests | `qa.md`; `AG-PM-102` |  **Adopt.** QA gets rules for the defect test, the duplicate search and severity, plus a boundary rule for `G-INTAKE` and `D-EXPEDITE` requests. Triage with no rules is where severity inflation starts |
| `AGF-06` | Lead roles without a shell, and a Doc writer accountable for no phase | See §7 | `AGA-10`, `AGA-03` |  **See §7: adopted, `AGA-03` reworded.** |
| `AGF-07` | No rule lets an agent interrupt a claim for a more urgent item | A shared rule: an `expedited` item comes first; the interrupted claim is released with a Handoff | `AG-COMMON-003`; with `FB-14` |  **Adopt, amended: the harness pre-empts; the agent releases its claim at the next safe point** (after a commit and a Handoff), never in the middle of an edit. Stopping in the middle of an edit leaves a broken working copy, and the next instance would pay for it |
| `AGF-08` | Model and effort follow the complexity class only. A bug's class is provisional until root-cause analysis, so a `sev:1` bug would be triaged and diagnosed on the lowest column | A rule like `AG-COMMON-802`: `sev:1`, `sev:2` or `expedited` gives at least the M column. Decide with `AGQ-03` | README §4 |  **Adopt:** `sev:1`, `sev:2` or `expedited` gives at least the M column. A provisional class must not put the most urgent work on the cheapest models |
| `AGF-09` | The rules that create an item for a defect found outside an increment give it no type and no content | Have them create a bug item with a draft report; the fields `AG-QA-007` requires map onto it one to one | `AG-CR-003`, `AG-QA-007`, `AG-SEC-203`, `AG-CW-202` |  **Adopt:** a defect found outside an increment creates a bug item with a draft report (the `AG-QA-007` fields). This turns `FWF-04` into concrete behaviour |
| `AGF-10` | `AG-ARCH-203` already describes the trigger for opening a research item, for the Architect only, and without the draft research brief | Make it a shared stop condition; the Code writer and QA need it during diagnosis | `AG-ARCH-203` |  **Adopt: opening a research item becomes a shared stop condition**, with a draft research brief. Diagnosis and QA hit unknowns as often as the Architect does |
| `AGF-11` | Conflict between `AG-SEC-102` and `RW-PRT-004` | See §7 | `AG-SEC-102`, `AG-COMMON-005` |  **See §7: the agent rule holds.** |
| `AGF-12` | The observation window after a fix spans several sessions, and a session has no memory | A QA rule: record the start of the window, the source consulted and the count in the diagnosis at each session | `qa.md` |  **Adopt, amended.** The harness owns the observation window (a scheduled job that records the start, the source and the count). QA records only the evidence and the verdict. A rule spread across sessions is fragile; a scheduled job is not |
| `AGF-13` | The corrections that feed the learning loop are those of the feature workflow | Add: a root cause disproved, a duplicate closure you overturned, a findings review that requested changes, a rejected outcome gate | `AG-COMMON-702` |  **Adopt.** A learning loop that ignores bug and research corrections learns from only a third of the work |
| `AGF-14` | `ART-BRIEF` is protected from agents; the bug report and the research brief are not. An agent may create an item, with no requirement on its brief | Extend both rules | `AG-COMMON-401`, `AG-COMMON-410` |  **Adopt:** protect the bug report and the research brief as `ART-BRIEF` is protected, and require a brief on any item an agent creates. Human intent is the only input an agent must never rewrite |
| `AGF-15` | No agent can apply a mitigation, which matches the bug workflow | None, unless an operating role is wanted (`OQ-34`) | `AG-COMMON-403` |  **Adopt: no operating role** (consistent with `OQ-34`) |

## 10. What Part A would change in the bug and research workflows

If you adopt these suggestions of §2, the two new workflows change as follows. None of it is done.

| Part A item | Effect on the bug and research workflows |
|---|---|
| `FB-11` scratch line | `BW-REF-102` (diagnostic code) and `RW-PRT-002` (prototype location) cite the scratch line instead of each describing an isolated location |
| `FB-05` Request entry type | Every gate and decision request of both workflows uses it: `G-FIX`, `G-FRAME`, `G-OUTCOME`, `D-EXPEDITE`, `D-MITIGATE`, `D-NOREPRO`, `D-CONVERT`, `D-TIMEBOX` |
| `FB-12` attempts parameter | `P-REPRO-ATTEMPTS` (3 attempts per environment) can become a use of the same parameter |
| `FB-03` one accountable role per period | `BW-REF` has three successive owners and `BW-REV` applies the feature's three concurrent reviews: both follow whatever wording is chosen |
| `FB-02` integration step | Applies unchanged to a bug fix with several increments (`BW-REV-001`) |
| `FB-01` Doc writer and the change line | Applies unchanged to the documentation of a fix (`BW-PROG`) |
| `FB-08` owner of the Project Context | Both workflows add entries to it (§12); they need the same owner and amendment path |
| `FB-13` whole-document review before the gate | The same gap exists before `G-FIX` (the fix plan of a class M or L bug) and before `G-FRAME` (the research plan). An `EXT-REFINEMENT`-style review could cover all three |
| `FB-07` urgent path for a vulnerability | The expedited path of the bug workflow (§4.3) is that path, once the vulnerability is a bug item with a severity |

## 11. Skills the two workflows need and that do not exist

Names and purposes only, as in §4.

| Skill | Purpose | Used by |
|---|---|---|
| `bug-report` | Write a bug report, including the draft a hand-off requires | Every agent that can find a defect |
| `bug-triage` | Apply the defect test, search for duplicates, assign the severity and the proposed priority band | QA |
| `reproduction` | Reduce a report to a reproduction procedure with captured evidence, and derive the fix criteria | QA |
| `root-cause-analysis` | Locate a fault, build the causal chain with evidence, confirm it by an experiment, assess the blast radius | Code writer (or Architect, `OQ-30`) |
| `fix-verification` | Run the post-release checks and keep the record of an observation window across sessions | QA |
| `research-plan` | Split a question into sub-questions with answer criteria, methods and a timebox allocation | Every lead role |
| `evidence-log` | Record an evidence item with its reference and grade when it is obtained; derive the confidence of a finding | Every lead role |
| `findings-report` | Write the answer, the comparison, the recommendation and the uncertainty lists from the evidence log | Every lead role |
| `findings-review` | Retrieve cited evidence, run an experiment again, recompute confidences, record the verdict | QA, Architect |
| `handoff-brief` | Draft an intake-complete brief of another item type when work moves between workflows | Every agent |

> **Decision (2026-12-03): same treatment as §4.** `fix-verification` loses its cross-session bookkeeping to the harness (`AGF-12`) and keeps only the judgment of the checks. `bug-report` and `handoff-brief` overlap, since a hand-off brief *is* a draft bug report or research brief, so merge them into one skill with a template per item type.

## 12. Loose ends and suggested order

**Loose ends.**

- The two Mermaid state diagrams (§1.4 of each workflow file) were checked by reading only. The command that renders them was refused twice in my session, so their syntax is not confirmed. Opening both files in a Mermaid-aware viewer settles it.
- `docs/agents/` appeared while prompt 03 was running. Both workflow files were aligned with it afterwards (role names, the research hand-off trigger of `AG-ARCH-203`, the feedback in §8 of the research workflow), but they were designed without it.
- Both workflows ask the Project Context for entries it does not have today: the list of core scenarios; the mapping of the four bug priority bands to the priority scale; the environments designated for reproduction and for experiments; how occurrences are observed in the released environment; which operations count as mitigations and who may apply them; the unit of the effort budget; the default human owner of an item created by an agent. These belong to the setup script.
- Nothing is committed. The repository has no commit and no remote.

**Order, merged with §6.**

1. With step 1 of §6: `OQ-30`, `AGF-02`, `AGF-04` and `AGF-08` are all about model tier and autonomy, so they go with `AGQ-03`.
2. `FWF-01`, `FWF-02` and `FWF-03` before the rest of the feature workflow revision: they decide whether the two new workflows keep their reading rules.
3. Then step 3 of §6 as one revision of the feature workflow: the rest of §2 with the rest of §8, the three shared items of §8.1 first.
4. Then step 4 of §6 as one revision of `docs/agents/`: §9 with the matrix rows.
5. Then one revision of the bug and research workflows: remove the assumptions the other two documents now state, apply §10.
6. `OQ-31`, `OQ-62` and `AGF-11` at any time; they depend on nothing above.

> **Decision (2026-12-03):** replaced by the execution order of the Decision Record at the top. §10 is accepted as written: every Part A item it lists was adopted, so all of its effects apply in the reconcile pass.

---

# Part C: Harness and Process Improvements

| | |
|---|---|
| **Status** | Decided and applied 2026-12-03 (Draft v2; see the Decision Record at the top) |
| **Written** | 2026-12-03, in answer to the brainstorming item "Suggest harness description improvements", by a different session from Parts A and B |
| **Written against** | [brainstorming.md](brainstorming.md), the three workflow files in [docs/workflows/](docs/workflows/), [docs/agents/](docs/agents/README.md) and Parts A and B of this file, all Draft v1 |
| **Relation to Parts A and B** | Parts A and B fix the specifications: conflicts, gaps, ownership. Part C is about the harness as a whole and about how it is being built. Where an item touches one of theirs, its ID is cited so that both are decided together |

Part C has two lists:

1. Improvements to the harness design (§13).
2. Improvements to the design process (§14).

§15 gives a suggested order. **IDs.** `HI-nn` are new, for this file only. The **Decision** column holds the decision of 2026-12-03 with its arguments (see the Decision Record at the top).

## 13. Harness design

| ID | Problem | Suggested change | Related | If adopted | Decision |
|---|---|---|---|---|---|
| `HI-01` | An agent must have the feature workflow, the shared rules and its own file readable at run time (agents README §5.2): about 34k words, roughly 45k tokens, before it reads the item, and about 15k words more for a bug or research item. The feature workflow alone cites about 1,500 IDs that point to text elsewhere. `AG-COMMON-902` itself says instructions lose force as they grow | Separate the specification from the runtime prompt. The specification stays the source for maintainers. A build step generates one card per role and phase (entry criteria, steps, exit checklist, stop conditions) with every cited ID replaced by its text. Cards are rebuilt on every change of the specification, never edited by hand | `AG-COMMON-902`, agents README §5.2, §6.4 | The "readable at run time" requirement goes; a rule change is tested on the card the agent actually reads |  **Adopt; top PRD requirement.** About 45k tokens of instructions before any work weakens instruction-following and drives cost on every session. Generated cards per role and phase are what the agent actually reads, so they are what we test. The specification stays the maintainers' source of truth, and the generator should start as a simple script |
| `HI-02` | Many rules are mechanical but stated as prompts: allowed transitions (`FW-GEN-001`), the label table and its invariants (`FW-LBL-001`, `FW-LBL-003`), claims, artifact ownership (`AG-COMMON-410`), trunk, force-push and secret protection (`AG-COMMON-405` to `AG-COMMON-408`), `stale` and reminders. A prompt-only rule fails some of the time; an enforced one does not | Adopt one principle for the PRD: what a program can check, the program enforces, and the prompt drops it. The harness derives labels from state instead of agents setting and clearing them; transitions, claims and ownership are checked by a state machine; protections by permissions and hooks | `FB-01`, `FB-04`, `FWF-13`, `AGA-10`, agents README §6.4 (enforcement) | The "Set by / Cleared by" columns of `FW-LBL-001` and the label rules in every agent file go; agent files shrink to judgment work |  **Adopt as a founding PRD principle: what a program can check, the program enforces.** A rule that lives only in a prompt fails some of the time; a hook or a state machine does not. Agent files shrink to judgment work, which is the only thing we should pay a model for |
| `HI-03` | The three workflows are three prose specifications of 15k to 25k words, and the brainstorming also asks for custom project workflows (release notes and others). Each new workflow would cost another long specification and another set of reading rules | Go one step beyond `FWF-02`: describe a workflow as data (columns, phases, owners, gates, artifacts, transitions, labels) in a declarative file, run by one engine. Feature, bug and research become three configurations of the same board core | `FWF-01`, `FWF-02`, `FWF-03`, `FWF-10` | Those four items are settled together; a custom workflow is a new configuration file, validated by the engine |  **Adopt the direction, phased.** `FWF-02` (board core) now, in the reconcile pass. Design the declarative format in the PRD only after `HI-12`, because a chosen tool may already provide a workflow engine and we should not build one before we know. Custom workflows (release notes and others) are a brainstorming goal, and this is the only approach that scales to them |
| `HI-04` | Class S still pays a lot. A one-line change goes through about ten agent sessions (product, criteria, tech, plan, implementation and test, code review, security triage, QA and acceptance, release, verification) and up to four human touchpoints (`G-PLAN`, `G-RELEASE`, `D-TRUNK`, `D-CLEANUP`). Phases marked "Never skipped" cannot be relaxed without changing the specification (`FW-CPX-006`) | (a) For class S, let one agent instance play every authoring role (spec, plan, code) in one session; independence is required only between author and reviewer (`FW-GEN-008`). (b) Add an XS "chore" lane: a short combined spec, automated reviews, one human approval that covers merge and release | `FW-CPX-004`, `FW-CPX-006`, PR-10, `AGQ-03` | Handoffs and session start-up cost disappear for the most frequent items; ceremony matches PR-10 |  **Adopt (a) and (b), with objective eligibility for XS.** XS means no L trigger, no `security-sensitive`, and under a line threshold set as a parameter. Small items are the most frequent, and ten sessions plus four human touchpoints for a one-liner would kill adoption. Independence between author and reviewer stays non-negotiable (`FW-GEN-008`) |
| `HI-05` | The content of a request to a human is specified (`FW-HUM-003`), but not how requests reach you. Across items, gates, decision points, Questions and reminders arrive unordered, and your attention is the scarcest resource (`AG-COMMON-106`) | Specify a human inbox: one queue of everything waiting on a human, sorted by how much work each request blocks; batching where possible (`D-TRUNK` and `D-CLEANUP` folded into `G-RELEASE` when nothing changed in between); a daily digest; a metric of human minutes per item and class | `FB-05`, `FWF-08`, `FW-HUM-003`, `FW-HUM-005` | Gate fatigue becomes measurable; the "channel to humans" of the tooling prompt has a defined shape |  **Adopt; PRD requirement.** My attention is the scarcest resource in the system. One inbox sorted by how much work each request blocks, with batching and a daily digest, makes gate fatigue measurable instead of anecdotal. Built on `FB-05` |
| `HI-06` | Nothing records which version of the workflow and agent definitions an item runs under. Without it, the effect of a rule change cannot be measured, and nothing says what happens to items in flight when the specification changes | Version the harness (workflows, definitions, cards of `HI-01`). Each item records the version it started under; a migration rule says whether an item in flight moves to a new version, and at which point (for example, only at a gate) | `AG-COMMON-901`, agents README §5.4 | Rule changes can be compared before and after; mid-item changes are controlled |  **Adopt; items in flight migrate only at a gate.** Without versioning, the effect of a rule change cannot be measured. Migrating at a gate means a human sees the change before it applies |
| `HI-07` | The learning loop changes rules on a human approval (`AG-COMMON-704`), but nothing checks that a change does not make agents worse. Metrics appear only in "Deferred" sections | Build an evaluation set: a few reference items per type and class (S, M, L features; bugs; research questions) with known good outcomes. Replay it before approving a rule change. Track rework rounds, stop conditions hit, human touchpoints and cost per item from the first real item on | `AG-COMMON-704`, agents README §6.4 (evaluation), feature workflow §6.4 (metrics), research workflow §9.4 | A rule change is approved on evidence; `AGQ-03` and `AGQ-08` can be revisited with data |  **Adopt; the first reference items come from the paper prototype (`HI-11`).** Approving rule changes without a replay set is guesswork. Track rework rounds, stop conditions, human minutes and cost per item from the first real item; it is cheap to log and impossible to reconstruct later |
| `HI-08` | The lessons log is a file in the project's repository (`AGA-11`). Agents on parallel lines would conflict on it, and lessons would wait for the trunk (`FB-08`). The promotion threshold (two items) needs someone to count | Store lessons as typed entries on the board, not in the repository. A scheduled retro job groups them, applies the threshold of `AG-COMMON-704` and opens a proposed rule change as a pull request on the harness repository, for a human to approve | `FB-08`, `AGQ-05`, `AGA-11`, §3 change 5 | `FB-08` is settled; promotion runs without manual counting |  **Adopt** (settles `FB-08` and the storage part of `AGQ-05`). Typed lessons on the board avoid merge conflicts between parallel lines, and a scheduled retro job does the counting no human will do. Rule changes still land as a pull request for a human to approve |
| `HI-09` | There is no entry point. A reader, or the setup script, has to start from a 25k-word specification. The brainstorming item "Suggest harness description improvements" is still open | Write a harness overview of two to three pages: the three item types and the hand-offs between them (`HO-01` to `HO-10`, `BW-GEN-004`); the board, gates and roles; what a project's setup must provide (the Project Context entries of research workflow §9.2); one shared glossary that the three workflows cite instead of each defining terms | Research workflow §9.2, `FWF-02` | New readers and the PRD have one starting document |  **Adopt in part: the README already is the overview** (the 10-minute tour). The missing piece is the shared glossary, which moves into the board core (`FWF-02`). No new document |

## 14. Design process

| ID | Problem | Suggested change | Related | If adopted | Decision |
|---|---|---|---|---|---|
| `HI-10` | About 70 items await a decision across Parts A and B (`AGQ`, `FB`, `OQ`, `FWF`, `AGF`, §3 changes), and every Decision column is empty. Each prompt adds feedback and its scope rules forbid applying any, so the backlog only grows | Stop adding specification until the backlog is settled. Next prompt: a decision session that walks the ranked items with you. Then a reconcile prompt that applies the answers across every document and closes the IDs. Merge Parts A, B and C into one decision register (ID, status, decision, applied in) | §6, §12 | Later prompts build on settled documents instead of on assumptions |  **Adopt: specification is frozen until reconcile; this file is the decision session.** A growing backlog of unapplied feedback means every new document builds on assumptions. Next: one reconcile prompt that applies these decisions across all documents and turns this file into a decision register (ID, status, decision, applied in) |
| `HI-11` | The specifications have never met a real item. Friction (handoff size, gate fatigue, ambiguous IDs, session cost) is only guessed | Before the PRD, run a paper prototype: take one real class S feature and one real bug from an existing project through the workflow by hand, with you playing the harness and launching each agent session yourself. Record what was unclear, slow or missing | `HI-04`, `HI-05`, `HI-07` | The PRD is written against observed problems; the first reference items of `HI-07` exist |  **Adopt; it comes before the reconcile pass, not after.** Run one real class S feature and one real bug by hand with these decisions applied on top of the drafts. Rewriting about 60k words twice (once for decisions, once for what we observe) is waste, and observed friction will change some of the calls above |
| `HI-12` | The tool choice decides how much of `HI-02`, `HI-03` and `HI-05` is built and how much is configured, yet the research on existing solutions is still open in the brainstorming | Do the existing-solutions research before the PRD: boards with automation, agent orchestration, isolation of one working copy per claim | Brainstorming checklist; feature workflow §6.3; research workflow §9.3 | The PRD separates what is configured from what is built |  **Adopt; run it in parallel with `HI-11`.** The two are independent. The tool choice decides how much of `HI-02`, `HI-03` and `HI-05` we build rather than configure, so it must come before the PRD. Constraint from the brainstorming: self-hosted, low maintenance |
| `HI-13` | The repository has no commit. Revisions of the documents cannot be compared | Commit the current state as a baseline before the next revision | `git-workflow.mdc` | Every later revision has a diff |  **Adopt; do it today.** A baseline commit costs nothing, and every later revision becomes a reviewable diff |

## 15. Suggested order

1. `HI-13`: it costs nothing and protects everything after it.
2. `HI-10`, merged with the orders of §6 and §12: the decision session first, then the reconcile prompt.
3. `HI-11`, then `HI-12`: observe, then choose tools.
4. `HI-01`, `HI-02`, `HI-03`, `HI-06` and `HI-07` go into the PRD as requirements.
5. `HI-04` and `HI-05` go into the next revision of the feature workflow, with step 3 of §6.
6. `HI-08` with `FB-08` and `AGQ-05`; `HI-09` at any time.

> **Decision (2026-12-03):** replaced by the execution order of the Decision Record at the top. One change: `HI-11` comes before the reconcile pass, not after it.
