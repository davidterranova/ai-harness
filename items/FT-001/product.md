# `ART-PRODUCT` FT-001: Validate the harness specifications on real work (M0)

| | |
|---|---|
| **Artifact** | `ART-PRODUCT` (feature-workflow §2.6) |
| **Item** | `FT-001` |
| **Version** | 3 (version 2 updated for the answers recorded in `D-07`: see "Changes from version 2" below) |
| **Status** | `approved` at `G-SCOPE` (`D-08`, 2026-12-04; set by the harness), baselined at `97170d0` |
| **Author** | Product manager. Version 1: manual-run session PM-1. Version 2: manual-run session PM-2. Version 3: manual-run session PM-3 |
| **Date** | 2026-12-03 |
| **Based on** | `ART-BRIEF` version 3, [brief.md](brief.md); `ART-JOURNAL` up to `D-07`; [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md). Version 2 was based on the journal up to `D-06`; version 1 on `ART-BRIEF` version 2 and the journal up to `LS-01` |

**What the product is.** FT-001 builds no software and, since `D-04`, edits no specification. Its product is a run: the owner and the agent roles carry two real items through Draft v2 of the specifications by hand, and the run leaves behind six things the brief names: the item records, a friction log, a Draft v3 change log (a list: the changes are applied by the follow-up item `FT-002`), a baseline of measures, two reference items and a verdict on `M2`. In this document "BRIEF:Outcome n" means item n of the *Desired outcome* section of `ART-BRIEF`; every goal, scenario and scope entry cites its source (`AG-PM-001`).

**Changes from version 1** (each by the Decision or answer named; nothing else changed except where a line below cites it): `A-1` rejected, `A-2`, `A-3`, `A-4` confirmed (`D-04`, `D-05`); `IS-06` withdrawn and `IS-11` added, `OS-03` and `OS-06` reworded, `OS-08` and `NG-04` added (`D-04` (1)); `SCN-14` reworded and `SCN-18` added (`D-04` (1)); `SCN-08` and `SCN-09` stated as confirmed (`D-04` (2), (3)); `RK-03` and `RK-06` updated, `RK-04` closed, `RK-07` added; `A-6` and `A-7` added with `Q-05` and `Q-06`; §5 updated; §8 re-evaluated (class, `X2`, surfaces (b) and (k)). Version 1 stays retrievable in git (commit `855b63e`, `FW-ART-003`). `ART-PRODUCT` is not yet baselined (`G-SCOPE` not passed), so no scope amendment is needed (`AG-PM-103`).

**Changes from version 2** (each by the Decision or answer named; nothing else changed): `A-5`, `A-6` and `A-7` confirmed (`D-07` (4), (2), (3); `Q-05`, `Q-06`); the class of record is **M** (`D-07` (1), `RQ-02`), so §8.2 and `RK-03` are updated and `G-SCOPE` is held; §5 (dependencies, budget, the bug item) and §8.4 (`BG-001`, whose item record, report and first Decision were read, read only) updated to say so. No goal, scenario, scope entry or constraint changed in substance: the Product manager recorded the answers in the places that cited the assumptions (`FW-QST-007`). Version 2 stays retrievable in git (commit `a10aa34`). The exit criteria of `FW-REF-PRODUCT` hold for version 3 as they did for version 2, so the status stays `ready`.

---

## 1. Problem statement

| User type | Current situation | Shortfall | Source |
|---|---|---|---|
| **Human owner** (the harness's only user and maintainer) | Holds about 60k words of Draft v2 specifications (board core, three workflows, agent definitions) that have never met a real item. Milestones `M2` to `M4` build code on them | The friction is only guessed: size of Handoffs, number of gates, IDs that are ambiguous to an agent, cost of a session. A rule found wrong after `M2` costs code rework instead of a document edit | BRIEF:Problem (Affected, Problem) |
| **Agent role** (each of the eight roles, as a session that works from its role file and the item's records) | Each role is defined by a file in `docs/agents/` and the shared rules, none of which a session has ever applied to an item | Nobody knows whether a session can do its job from the role file and the records alone (`HI-11`) | BRIEF:Problem (Affected, Problem) |

**Opportunity** (BRIEF:Problem): this repository is the pilot project (`PRD-D-14`), so real work exists now and needs no infrastructure.

## 2. Goals and non-goals

| ID | Goal | Serves |
|---|---|---|
| `GL-01` | Carry `FT-001` and `BG-001` through their workflows to Done, run by hand, with every gate and decision point recorded in their journals | BRIEF:Outcome 1; BRIEF:Intent ("run real work through Draft v2 by hand") |
| `GL-02` | Capture every friction point met during the run, each with where it happened, what happened, what it cost and the proposed change, including each point where a session could not proceed from its role file and the records alone | BRIEF:Outcome 2; BRIEF:Problem ("whether an agent can work from its role file at all") |
| `GL-03` | Turn the friction into the corrections of Draft v3, **listed** as a change log. Applying the list to the specifications is not a goal of this item: it is the follow-up `FT-002` (`D-04` (1)) | BRIEF:Outcome 3; BRIEF:Intent ("the corrections of Draft v3"); `D-04` |
| `GL-04` | Record a baseline of measures for the two items: the first values of `BC-VER-003` | BRIEF:Outcome 4 |
| `GL-05` | Keep the two items as the first reference items of the evaluation set | BRIEF:Outcome 5; `D-04` (3) (the brief holds) |
| `GL-06` | State whether the specifications can drive `M2`: a verdict recorded by the owner, on an agent's recommendation | BRIEF:Outcome 6; `D-04` (2) |

**Non-goals**

| ID | Non-goal | Source |
|---|---|---|
| `NG-01` | Writing or validating any harness code, forge or deployment | BRIEF:Out of scope |
| `NG-02` | Exercising the research workflow or the bug expedited path | BRIEF:Out of scope |
| `NG-03` | Changing the specifications while the items are running | BRIEF:Known constraints (rules frozen), BRIEF:Out of scope |
| `NG-04` | Editing the specifications into Draft v3 within this item, at the end of the run or at any time: the change log is delivered, and `FT-002` applies it | `D-04` (1); BRIEF:Known constraints (version 3) |

## 3. Scenarios

All scenarios have the `user-facing` flag **no**: see §8.1.

### 3.1 Main scenarios

| ID | User type | Precondition | Trigger | Expected outcome | `user-facing` | Source |
|---|---|---|---|---|---|---|
| `SCN-01` | Human owner | An item (`FT-001` or `BG-001`) is in a column whose entry criteria are met, and the role file of the accountable role exists in `docs/agents/` | The owner launches a Claude Code session with that role file for that phase | The session ends with its artifacts written and a Handoff (board-core §3.3) from which the owner can state the transition to apply and the next action. The owner applies the transition and records it in the journal | no | BRIEF:Known constraints (run by hand); BRIEF:Outcome 1 |
| `SCN-02` | Human owner | A Request for a gate or decision point is `open` in a journal | The owner reads the Request and answers it | The answer is recorded verbatim in a Decision with the owner's name and how it was received (`FW-RES-008`), and the owner applies the transition it authorises | no | BRIEF:Outcome 1 |
| `SCN-03` | Agent role | A session starts with its role file, the four sources of `FW-RES-005` and the Project Context | The session does the work of its phase | Either the session completes the phase from those inputs alone, or the point where it could not is observable: a Question, an `interruption` Handoff, or a friction entry naming the rule ID | no | BRIEF:Problem; BRIEF:Outcome 2 |
| `SCN-04` | Human owner, or the agent role that met it | A friction point is met in any phase | It is recorded | The friction log has an entry with: where (phase and requirement or rule ID), what happened, what it cost (owner time, agent sessions, tokens or cost when known), the proposed change | no | BRIEF:Outcome 2 |
| `SCN-05` | Human owner | A defect in the specifications, the role files or the repository has been found during the run | `BG-001` is created for it | `BG-001` exists as a bug item linked to `FT-001`, and runs through the bug workflow by hand, in parallel with `FT-001`, to Done, with its gates in its own journal | no | BRIEF:Known constraints (the bug item); BRIEF:Outcome 1 |
| `SCN-06` | Human owner | The friction log is closed and both items are at the end of their runs | The owner reviews each friction entry | Each adopted change is in the Draft v3 change log with the requirement IDs it touches; each area with no change says "no change" with a reason. No specification file is edited | no | BRIEF:Outcome 3; `D-04` (1) |
| `SCN-07` | Human owner | Both items have run | The owner collects the measures | A baseline lists, for the two items: agent sessions per role and phase, human touchpoints, elapsed and owner time per column, cost per session when known, rework rounds, and stop conditions with their cause (`item`, `harness` or `environment`, `PRD-STO-05`) | no | BRIEF:Outcome 4 |
| `SCN-08` | Human owner | Both items are in Done | The owner records them as reference items | Both are identified as the first reference items of the evaluation set, each with its recorded outcome, in the place `A-7` assumes | no | BRIEF:Outcome 5; `D-04` (3) |
| `SCN-09` | Human owner | The change log, the baseline and the friction log exist | The owner issues the verdict, on a recommendation prepared by an agent (`D-04` (2): no numeric rule) | A verdict is recorded by the owner as a Decision: `go`, `go with changes` (the changes listed) or `no-go` (what must be redone first) | no | BRIEF:Outcome 6; `D-04` (2) |

### 3.2 Error and alternative scenarios

| ID | Kind | User type | Precondition | Trigger | Expected outcome | `user-facing` | Source |
|---|---|---|---|---|---|---|---|
| `SCN-10` | error | Agent role | A rule the session must apply is missing, ambiguous, or contradicted by another rule, or the session cannot state its next action from the four sources | The session reaches that point | It does not guess: it raises a Question (`FW-QST-001`) or stops under the shared stop conditions with a Handoff. The gap is recorded as a friction entry with the rule ID and a proposed fix | no | BRIEF:Problem; BRIEF:Outcome 2 |
| `SCN-11` | error | Agent role | A tool, permission or environment the phase needs is absent (`AG-COMMON-506`) | The session reaches that step | It stops with a Handoff of reason `interruption` naming the block. The stop is counted in the baseline with its cause | no | BRIEF:Outcome 4 |
| `SCN-12` | alternative | Human owner | A session ended before its phase did (budget, owner stop, tool failure) | The owner launches the next session | The next session resumes from the four sources alone. If it cannot, the gap is a defect of the last Handoff (`FW-RES-005`) and is recorded as friction | no | BRIEF:Problem; BRIEF:Known constraints |
| `SCN-13` | alternative | Human owner | No defect has been found when `FT-001` leaves In Refinement | `FT-001` is about to leave In Refinement | The owner names a known defect, which becomes `BG-001` | no | BRIEF:Known constraints (the bug item) |
| `SCN-14` | alternative | Human owner | A friction point calls for a change to a specification while the items run | The change is proposed | It is logged (`SCN-04`) and not applied, now or at the end of this item. If the owner adopts it, it is listed in the change log (`SCN-06`) and applied by the follow-up `FT-002` (`SCN-18`) | no | BRIEF:Known constraints (rules frozen, version 3); `D-04` (1) |
| `SCN-15` | alternative | Human owner | Owner time on the run is above 1.5 times the estimate | The owner compares actual and estimated days at a checkpoint | The run stops and the owner re-plans (cuts scope or changes approach) and records the decision | no | BRIEF:Known constraints (budget); PRD §7.1 |
| `SCN-16` | alternative | Human owner, agent role | A phase needs a Project Context entry that does not exist (core scenarios, check suite, environments, release procedure, parameters) | The phase reaches the entry | The minimum entry the run needs is written in `PROJECT-CONTEXT.md` with the owner's approval, and the missing entry is recorded as friction | no | BRIEF:Known constraints (missing Project Context) |
| `SCN-17` | alternative | Human owner | A phase is repeated through a backward transition or a rework loop | The loop runs | Each round is counted in the baseline as a rework round, and the loop stops at `P-REWORK-LIMIT` for a human Decision (`FW-GEN-009`) | no | BRIEF:Outcome 4 |
| `SCN-18` | alternative | Human owner | `FT-001` reaches closure (`ART-CLOSURE`) with a Draft v3 change log | The closure is written | The follow-up feature item `FT-002` exists, in TODO, with the change log named as its input, and is listed in the Follow-ups section of `ART-CLOSURE`. Its `human owner` is `P-DEFAULT-OWNER`, with the creating role named in `links` (`D-05`, `F-24`) | no | `D-04` (1); BRIEF:Dependencies (version 3); board-core §3.4 (Follow-ups) |

### 3.3 Coverage of the six considerations (`AG-PM-002`)

| Consideration | Scenarios concerned | Where listed, or why not applicable |
|---|---|---|
| Invalid input | `SCN-01` to `SCN-09` | A journal entry, artifact or log entry that fails its "complete when" condition (board-core §3.1, §3.3) is incomplete and its author fixes it; where the rule itself is unclear, `SCN-10`. Not applicable beyond that for `SCN-02` and `SCN-05` to `SCN-09`: the input is the owner's own words, recorded verbatim, or a record the owner assembles |
| Missing permission | `SCN-01`, `SCN-03` | `SCN-11`. Not applicable for the owner's actions (`SCN-02`, `SCN-04` to `SCN-09`): the owner holds every gate and every file of the repository |
| Unavailable dependency | `SCN-01`, `SCN-03` | `SCN-11` (a tool or environment). No infrastructure is a dependency: `M1` is not needed (BRIEF:Dependencies) |
| Empty or first use | all | Every scenario is a first use. The empty Project Context is `SCN-16`; a missing or unclear rule is `SCN-10` |
| Repeated or concurrent action | `SCN-01`, `SCN-05` | `SCN-17` for repetition. `BG-001` runs in parallel with `FT-001` (BRIEF:Known constraints): each has its own journal and claims (`FW-RES-007`), and the specifications are frozen, so the two runs write no common file except `PROJECT-CONTEXT.md` and the friction log, each append-only in practice |
| Interruption midway | `SCN-01`, `SCN-03`, `SCN-07` | `SCN-12` (session) and `SCN-15` (budget) |

## 4. Scope

### 4.1 In scope

| ID | Entry | Goal | Scenarios |
|---|---|---|---|
| `IS-01` | Running `FT-001` through the feature workflow of Draft v2 by hand, to Done | `GL-01` | `SCN-01`, `SCN-02`, `SCN-03`, `SCN-12`, `SCN-13`, `SCN-17` |
| `IS-02` | Running `BG-001` through the bug workflow of Draft v2 by hand, in parallel with `FT-001`, to Done | `GL-01` | `SCN-05`, `SCN-13` |
| `IS-03` | Recording every gate and decision point of both items in their journals under `items/` | `GL-01` | `SCN-02` |
| `IS-04` | The friction log | `GL-02` | `SCN-03`, `SCN-04`, `SCN-10`, `SCN-11`, `SCN-12`, `SCN-16` |
| `IS-05` | The Draft v3 change log: each adopted change with the requirement IDs it touches, each area left unchanged with a reason | `GL-03` | `SCN-06`, `SCN-14` |
| `IS-06` | *Withdrawn by `D-04` (1) (`A-1` rejected): applying the adopted changes to the specifications. Moved to `FT-002`; see `OS-08`. The ID is not reused; the goal and scenario columns keep the entry's former links so that no in-scope entry lacks a goal.* | `GL-03` | `SCN-14` |
| `IS-07` | The baseline of measures for both items | `GL-04` | `SCN-07`, `SCN-15`, `SCN-17` |
| `IS-08` | Recording both items as the first reference items of the evaluation set (`A-3` confirmed, `D-04` (3)), in the place `A-7` assumes | `GL-05` | `SCN-08` |
| `IS-09` | The verdict on `M2`: an agent's recommendation, then the owner's Decision (`A-2` confirmed, `D-04` (2)) | `GL-06` | `SCN-09` |
| `IS-10` | Writing the minimum Project Context entries the run needs, and recording each missing entry as friction | `GL-01`, `GL-02` | `SCN-16` |
| `IS-11` | Creating the follow-up item `FT-002` at closure, with the change log as its input, and listing it in `ART-CLOSURE` | `GL-03` | `SCN-18` |

### 4.2 Out of scope

| ID | Excluded capability | Reason |
|---|---|---|
| `OS-01` | Harness code, Gitea, the `ai-harness` namespace | BRIEF:Out of scope (that is `M1` and later) |
| `OS-02` | Automating any step of the run | BRIEF:Out of scope |
| `OS-03` | Changing the specifications while the items run | BRIEF:Out of scope. Changes are listed (`IS-05`), not applied by this item (`OS-08`) |
| `OS-04` | Running the research workflow or the bug expedited path | BRIEF:Out of scope: if one arises it is recorded, not run |
| `OS-05` | Running `M1` (forge and runtime foundations) | BRIEF:Dependencies; PRD §7.2: it runs in parallel and is not needed |
| `OS-06` | The correction of `PRD-LRN-03` and any other edit to `docs/prd.md`, `research-workflow.md` and the research companion files. *Chosen: listed in the change log as "outside the change set" when it arises, for the owner to schedule, because `D-04` (3) says `PRD-LRN-03` is corrected outside this item and `FT-002` takes the change log as input* | `D-04` (1), (3) |
| `OS-07` | Revising the model tier and effort table (agents README §4), `P-COST-CEILING` or other parameters from the run's measures | The README revisits them after the first 20 items (§4); the baseline only records the values |
| `OS-08` | Applying the Draft v3 change log to the specifications (board core, feature and bug workflows, agent definitions): editing any file of `docs/workflows/` or `docs/agents/`. It is the follow-up feature item `FT-002` | `D-04` (1) |

## 5. Dependencies and constraints

All from `ART-BRIEF` version 3 unless stated.

- **Dependencies.** None on another item (BRIEF:Dependencies). `M1` can run in parallel and is not needed (PRD §7.2). `FT-001` has the related item `BG-001`, created during the run (`A-5`, confirmed by `D-07` (4)), which is not a dependency (`ART-ITEM` links) although `FT-001` cannot reach Done before it (`GL-01`, `BG-001` `D-01`). The follow-up `FT-002` is created at closure and applies the change log; it depends on `FT-001`, not the reverse (BRIEF:Dependencies, version 3; `D-04`).
- **Run by hand.** The owner plays the harness: checks transitions and gates, records the journal, launches each session with the role file of the phase. Sessions are interactive and attended. No harness code (BRIEF:Known constraints).
- **Rules are frozen.** Both items run under Draft v2 from start to end. Specification changes found on the way go into the friction log and are listed in the change log; they are applied by `FT-002`, not by this item (BRIEF:Known constraints, version 3; `D-04`; `BC-VER-002`). Agents propose changes to their own rules, and only the owner approves them (`BC-LRN-004`).
- **Storage.** Markdown files under `items/FT-001/` and `items/BG-001/`, one file per artifact and an append-only `journal.md` (`PRD-STO-06`).
- **The bug item.** `BG-001` is the first real defect found during the run. If none has been found when `FT-001` leaves In Refinement, the owner names a known one (`SCN-13`). `F-23` is resolved: Draft v2 is on the trunk since `D-06`, so a defect in it meets the defect test of `BW-GEN-002`. `BG-001` was created during the run as the brief describes and promoted at its own `G-INTAKE` (`BG-001` `D-01`): assumption `A-5` is confirmed (`D-07` (4)).
- **Missing Project Context.** Priority scale only so far. The run writes the minimum it needs and records each missing entry as friction (`SCN-16`). Written since version 1: the priority scale (`D-01`) and `P-DEFAULT-OWNER` (`D-05`, confirmed). Entries still missing today: core scenarios, check suite and standing checks, environments, release procedure, parameters (defaults), research findings location, and non-functional baselines (PROJECT-CONTEXT.md, "Not yet provided"; `F-22`).
- **Budget.** About 2 to 3 days of owner time (PRD §7.1). Above 1.5 times that, stop and re-plan (`SCN-15`). `D-04` (1) keeps the item within this budget by removing the specification edits. Assumption `A-6`, **confirmed** by the owner (`Q-05`, `D-07` (2)): the threshold is 1.5 times the upper bound, 4.5 days of owner time. Version 1 recorded this as "chosen"; it is a threshold in a criterion that `G-SCOPE` approves, so version 2 made it a Question (`FW-QST-001` (a), `AG-PM-006`). The estimate of 2 to 3 days is that of milestone `M0` in PRD §7.1, which holds both items, and the run of `BG-001` is in scope (`IS-02`): the owner time counted against the threshold is that of the run, both items.
- **Git.** Work happens on `feat/FT-001-m0-paper-prototype`; the owner merges; no agent touches the trunk. Draft v2 is on the trunk (`D-06`).

## 6. Risks

| ID | Risk | Consequence | Mitigation |
|---|---|---|---|
| `RK-01` | The documents under test and the documents the agents run under are the same (`PRD-D-14`): a session may "fix" a rule it is running under | The run stops measuring Draft v2; findings are lost | Rules frozen (BRIEF:Known constraints, `AG-COMMON-413`); every proposed change goes to the friction log |
| `RK-02` | A defect of the harness is counted as difficulty of the item, or the reverse | The baseline misleads `M2` to `M5` | Every stop and rework round carries a cause `item`, `harness` or `environment` (`PRD-STO-05`; `SCN-07`) |
| `RK-03` | *Closed by `D-07` (1).* Version 1: the class turned out as L and brought the heaviest phases to a docs-only item. Version 2: the class evaluated as **M** (§8.2) but only the owner lowers it (`D-CLASS`, `RQ-02`). Version 3: the owner lowered it to M and holds `G-SCOPE` | None remaining from the class of record. The Architect still re-evaluates the class in `FW-REF-PLAN` (`FW-CPX-002`) and the owner confirms it at `G-PLAN` | None needed |
| `RK-04` | *Closed by `D-04` (1).* Version 1: the plan would need an open-ended change-set increment, discovered during the run. With the specification edits out of scope, `ART-PLAN` covers the records of `IS-04` to `IS-11` only, all known now | None remaining | None needed. `F-19` stays in the friction log: the rule gap exists for any future discovery-driven item |
| `RK-05` | The owner plays the harness, so human touchpoints and owner time are inflated by manual work an automated harness will not need | The baseline overstates the human cost for `M2` to `M5` | The baseline marks each measure as manual-run (`SCN-07`) so that later comparisons can subtract it |
| `RK-06` | *Closed by `D-04` (3).* The brief's Outcome 5 and `PRD-LRN-03` disagreed on which items are the first reference items | None remaining: the brief holds | `PRD-LRN-03` is corrected outside this item (`OS-06`) |
| `RK-07` | Draft v3 does not exist when `FT-001` is Done: only the change log does (`D-04` (1)). `M2` could start on Draft v2 plus a list, or wait for `FT-002` | The verdict on `M2` is read two ways, or `FT-002` is left behind and the list goes stale | The verdict `go with changes` lists the changes (BRIEF:Outcome 6); `FT-002` is created at closure (`SCN-18`, `IS-11`); which of the two readings applies to `M2` is the owner's call in the verdict (`D-04` (2)) |

## 7. Assumptions

| ID | Assumption | Question | Status | Used in |
|---|---|---|---|---|
| `A-1` | `FT-001` applies the adopted changes to the specifications as its own change set, at the end (option 1 of `Q-01`) | `Q-01` | **Rejected** by `D-04` (1): log only, `FT-002` applies | formerly `IS-06`, `SCN-14`, `L1`, `L3`, `RK-04` (all reworked) |
| `A-2` | The verdict is a decision of the owner, recorded on a recommendation prepared by an agent; no numeric rule (option 1 of `Q-02`) | `Q-02` | **Confirmed** by `D-04` (2) | `IS-09`, `SCN-09` |
| `A-3` | The brief governs: `FT-001` and `BG-001` are the first reference items; `PRD-LRN-03` is a PRD slip corrected outside this item (option 1 of `Q-03`) | `Q-03` | **Confirmed** by `D-04` (3) | `IS-08`, `SCN-08`, `OS-06` |
| `A-4` | The owner is the human owner of every item of this project (`P-DEFAULT-OWNER`); an item created by an agent keeps the owner in `human owner` and names the creating role in `links` | none (carried from `D-01` (b)) | **Confirmed** by `D-05` | `ART-ITEM` `human owner`; `BG-001`; `FT-002` (`SCN-18`) |
| `A-5` | `BG-001` is created during the run as the brief describes. Carried from `D-01` (c) | none | **Confirmed** by `D-07` (4): `BG-001` exists and was promoted (`BG-001` `D-01`). Version 2: provisional, unanswered | `IS-02`, `SCN-05`, `SCN-13` |
| `A-6` | The budget checkpoint of `SCN-15` fires above 4.5 days of owner time, 1.5 times the upper bound of the 2 to 3 day estimate | `Q-05` | **Confirmed** by `D-07` (2): 4.5 days (option 1). Version 2: provisional | `SCN-15`, §5 Budget, criteria of `ART-CRITERIA` sourced from `SCN-15` |
| `A-7` | The first-reference-item record of `SCN-08` is a statement in the Outcome summary of each item's `ART-CLOSURE`, naming the item as a reference item of the evaluation set and its resolution. No separate evaluation-set file exists yet (the replay tool is `M6`) | `Q-06` | **Confirmed** by `D-07` (3): in each item's `ART-CLOSURE` (option 1). Version 2: provisional | `IS-08`, `SCN-08` |

## 8. Classification

### 8.1 `user-facing`: **no**

Definition (board-core §1): a change is user-facing when it alters what an end user sees, hears or does in an interface (graphical, command-line, conversational, a notification or a generated document).

- The deliverables are Markdown records (journals, friction log, change log, baseline, verdict). Since `D-04` (1) none is specification text. No interface of a running product is created or altered: there is no harness code (`OS-01`, BRIEF:Out of scope).
- The owner reads these records as project documents, not as the output of an interface.
- Borderline point, evaluated and not left unknown: an adopted Draft v3 change may alter an entry format the owner will one day see in a harness interface. This item only lists such a change; `FT-002` applies it and `M2` and later items build the interface, and each is classified on its own. It does not make `FT-001` user-facing. (`F-20`: the definition does not say whether documentation counts; the evaluation above reads "interface" as a running product's interface.)
- Effect: `FW-REF-DESIGN` is skipped by Decision `D-03` of the Product manager (`FW-CPX-004`, `AG-PM-104`). The next human gate confirms the skip. Nothing in version 2 changes this.

### 8.2 Complexity class: **M**, lowered from L by the owner (`D-07` (1), `D-CLASS`, `RQ-02`); `G-SCOPE` held

Re-evaluated in version 2 after `D-04` (1) removed the specification edits from scope. The evaluation below is unchanged in version 3; only the class of record changed, by `D-07`. Evaluated under `FW-CPX-001` and `AG-PM-007`. Unknown counts as true for an L trigger and as false for an S or X condition.

**What the item changes (basis for the estimate).** After refinement, the deliverables that become files are: the friction log (exists, maintained during the run), the Draft v3 change log, the baseline of measures, the first-reference-item statements and the verdict recommendation, the Project Context entries (`IS-10`) and the `FT-002` item records (`IS-11`). The estimate of the Product manager is **about 250 to 450 changed lines in all**, almost all Markdown, hence **one to two increments** of at most `P-INCREMENT-SIZE` (400 lines) each. The item records and journals of the run itself are produced by the phases, not by increments. Confidence: medium (the change log is the unknown: its size depends on the friction log, which holds 25 entries today).

| Item | Result | Evidence |
|---|---|---|
| `L1` more than `P-L-INCREMENTS` (5) increments | **false** (was: unknown, counted true) | Estimate above: one to two increments, since an increment is sized by review pass and lines (`P-INCREMENT-SIZE`), not by record kind. `FW-CPX-001` makes the Product manager's estimate the value before the plan exists. The Architect re-evaluates it (`FW-CPX-002`) |
| `L2` more than one separately deployable component | false | No deployable component; one repository (`OS-01`) |
| `L3` incompatible change to a contract consumed outside the item's change | **false** (was: unknown, counted true) | `D-04` (1): no specification file is edited, so no rule, file format or identifier consumed by `M2` to `M4` or by later items is changed. The new records follow the Draft v2 formats (`PRD-STO-06`) and add no incompatible change to an existing one |
| `L4` migrates existing persisted data | false | Items already written stay under Draft v2 (`BC-VER-001`, `BC-VER-002`); nothing is migrated |
| `L5` cannot be undone by reverting its change sets | false | Documents in git. The spend of agent sessions is not a change set |
| `L6` | withdrawn | `FWF-09` |
| `S1` one increment within `P-INCREMENT-SIZE` | **unknown, counted false** | The estimate is one to two increments: it straddles one (the same unknown as before, narrower) |
| `S2` one deployable component | true | No deployable component, one repository (zero is not more than one) |
| `S3` no new or changed contract consumed outside the increment | **unknown, counted false** | The baseline layout and the change log become inputs consumed outside this item (`M2` compares against the baseline, `BC-VER-003`; `FT-002` takes the change log). Whether a layout counts as a contract is not settled by `FW-CPX-001` (`F-11`) |
| `S4` | withdrawn | `FWF-09` |
| `S5` no new user-facing flow | true | The item is not user-facing (§8.1) |
| `S6` can be undone by reverting its change set | true | As `L5` |
| `X1` estimated change within `P-XS-SIZE` (50 lines) | false | The estimate is 250 to 450 lines |
| `X2` not security-sensitive | **true** (was: provisional) | §8.3: no surface touched, now that no specification is edited |
| `X3` no L trigger true | **true** (was: false) | `L1` to `L5` are false |

**Result.** No L trigger is true, so the class is not L. `X1` is false, so it is not XS. `S1` and `S3` are unknown and count as false, so it is not S. The class is **M** (`FW-CPX-001`, "Otherwise"). It would be S if the Architect finds in `FW-REF-PLAN` that the whole change is one increment (`S1`) and that the layouts are not contracts (`S3`).

**Who lowered it.** Version 1 recorded class L, provisional, resting on two unknowns counted true. `AG-PM-007` and `FW-CPX-002` let the Product manager set and evaluate the provisional class; `AG-PM-105` and `FW-CPX-003` say the Product manager MUST NOT lower a class and only the owner does (`D-CLASS`). Version 2 therefore kept L as the class of record and asked the owner (`RQ-02`). The owner answered option 1: lower to **M** and hold `G-SCOPE` (`D-07` (1)). The class is still *provisional* in the sense of `ART-ITEM`: the Architect re-evaluates it in `FW-REF-PLAN` (`FW-CPX-002`) and the owner confirms it at `G-PLAN`.

| What changes between L and M | Class L (earlier, of record) | Class M (of record since `D-07`) |
|---|---|---|
| `G-SCOPE` | Required | Required, the owner MAY waive it (`FW-CPX-005`, `D-CLASS`); **held** by `D-07` (1) |
| Plan review by a second Architect instance (`FW-REF-PLAN-104`) | Required | Optional |
| RFC options | At least two | At least two |
| Single-author mode | Not allowed | Not allowed |
| Model tier and effort (`AG-COMMON-801`, agents README §4) | The L column, from the next claim | The M column |

Under `AG-COMMON-801` the role settings follow the class of record at the time of the claim, so a claim made from now on reads M (`D-07` (1)).

### 8.3 Security-sensitive: **no** (formal classification, `FW-REF-CRITERIA`)

Evaluated under `AG-PM-007` against surfaces (a) to (l) of board-core §1. Version 1 left (b) and (k) unknown and counted true because an adopted change might have amended rules in this item. With `D-04` (1) no rule, role file or configuration is amended here, so both are evaluated on evidence. The classification is repeated in [criteria.md](criteria.md).

| Surface | Result | Evidence |
|---|---|---|
| (a) authentication | false | No login or identity mechanism is built or changed |
| (b) authorisation or access control | **false** (was: unknown, counted true) | No rule that grants or limits what a role may do (`AG-COMMON-401` to `AG-COMMON-415`, `FW-ART-004`, gates) is edited. The change log may *propose* such a change; a proposal grants nothing, and `FT-002` classifies its own change set |
| (c) sessions, credentials, secrets | false | No credential or secret is read, stored or logged in the item's records (`AG-COMMON-408`); `SC-N-01` checks it |
| (d) cryptography | false | None involved |
| (e) personal or regulated data | false | The records hold the owner's own name and own working time; no other person's data; `SC-N-02` checks it. Re-check if the repository is made public with the baseline in it |
| (f) payments or financial transactions | false | None involved. Session cost is recorded as a number, not handled |
| (g) parsing or storing untrusted input | false | Records hold text written by the owner and by sessions of the run |
| (h) building commands, queries or code from input | false | No code is built |
| (i) network exposure | false | No endpoint, port or outbound call (`OS-01`) |
| (j) third-party dependency | false | None added |
| (k) infrastructure, permission or security-relevant configuration | **false** (was: unknown, counted true) | The `tools` field of the role files (agents README §5.1, `AGA-10`) is not edited (`OS-08`). `IS-10` adds Project Context entries (environments, check suite, release procedure are descriptions, not permission settings) |
| (l) logging or exporting data that may contain (c) or (e) | false | The baseline holds counts, durations and costs, not transcripts |

**Note for `FT-002` (not binding):** if its change set touches the autonomy boundaries or a `tools` field, surfaces (b) and (k) are true for it.

### 8.4 Overlap with open items (`FW-REF-PRODUCT-006`)

Version 1 searched `items/` on the checked-out revision, on `main` and on `docs/apply-decisions-2026-12-03`: only `FT-001`, **none found**. Version 2 re-listed `items/` in the working tree (2026-12-03): `FT-001` and a directory `BG-001`, which is the related bug item of assumption `A-5` created by a parallel session; its content was not read then (instruction of the run). Version 3 read, read only, its item record, the summary of its report (`ART-BUG`) and its `D-01`: `BG-001` is the contradiction between `PRD-LRN-03` and PRD §7.1 that `FT-001` reported as `Q-03`, priority `P3`, column In Refinement. It is a related item, not an overlap: a bug item fixes one defect, and none of the scenarios of §3 is about fixing a defect. `FT-002` does not exist yet. **No overlap found.** `ART-ITEM` links unchanged apart from the follow-up `FT-002` (`D-04`).
