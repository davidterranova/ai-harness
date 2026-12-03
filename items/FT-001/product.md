# `ART-PRODUCT` FT-001: Validate the harness specifications on real work (M0)

| | |
|---|---|
| **Artifact** | `ART-PRODUCT` (feature-workflow §2.6) |
| **Item** | `FT-001` |
| **Version** | 1 |
| **Status** | `ready` |
| **Author** | Product manager (manual-run session PM-1) |
| **Date** | 2026-12-03 |
| **Based on** | `ART-BRIEF` version 2, [brief.md](brief.md); `ART-JOURNAL` up to `LS-01` at the start of the session; [PROJECT-CONTEXT.md](../../PROJECT-CONTEXT.md) |

**What the product is.** FT-001 builds no software. Its product is a run: the owner and the agent roles carry two real items through Draft v2 of the specifications by hand, and the run leaves behind six things the brief names: the item records, a friction log, a Draft v3 change log, a baseline of measures, two reference items and a verdict on `M2`. In this document "BRIEF:Outcome n" means item n of the *Desired outcome* section of `ART-BRIEF`; every goal, scenario and scope entry cites its source (`AG-PM-001`).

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
| `GL-03` | Turn the friction into the corrections of Draft v3, listed as a change log | BRIEF:Outcome 3; BRIEF:Intent ("the corrections of Draft v3") |
| `GL-04` | Record a baseline of measures for the two items: the first values of `BC-VER-003` | BRIEF:Outcome 4 |
| `GL-05` | Keep the two items as the first reference items of the evaluation set | BRIEF:Outcome 5 |
| `GL-06` | State whether the specifications can drive `M2` | BRIEF:Outcome 6 |

**Non-goals**

| ID | Non-goal | Source |
|---|---|---|
| `NG-01` | Writing or validating any harness code, forge or deployment | BRIEF:Out of scope |
| `NG-02` | Exercising the research workflow or the bug expedited path | BRIEF:Out of scope |
| `NG-03` | Changing the specifications while the items are running | BRIEF:Known constraints (rules frozen), BRIEF:Out of scope |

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
| `SCN-06` | Human owner | The friction log is closed and both items are at the end of their runs | The owner reviews each friction entry | Each adopted change is in the Draft v3 change log with the requirement IDs it touches; each area with no change says "no change" with a reason | no | BRIEF:Outcome 3 |
| `SCN-07` | Human owner | Both items have run | The owner collects the measures | A baseline lists, for the two items: agent sessions per role and phase, human touchpoints, elapsed and owner time per column, cost per session when known, rework rounds, and stop conditions with their cause (`item`, `harness` or `environment`, `PRD-STO-05`) | no | BRIEF:Outcome 4 |
| `SCN-08` | Human owner | Both items are in Done | The owner records them as reference items | Both are identified as the first reference items of the evaluation set, each with its recorded outcome | no | BRIEF:Outcome 5 |
| `SCN-09` | Human owner | The change log, the baseline and the friction log exist | The owner issues the verdict, on a recommendation prepared by an agent (assumption `A-2`) | A verdict is recorded: `go`, `go with changes` (the changes listed) or `no-go` (what must be redone first) | no | BRIEF:Outcome 6 |

### 3.2 Error and alternative scenarios

| ID | Kind | User type | Precondition | Trigger | Expected outcome | `user-facing` | Source |
|---|---|---|---|---|---|---|---|
| `SCN-10` | error | Agent role | A rule the session must apply is missing, ambiguous, or contradicted by another rule, or the session cannot state its next action from the four sources | The session reaches that point | It does not guess: it raises a Question (`FW-QST-001`) or stops under the shared stop conditions with a Handoff. The gap is recorded as a friction entry with the rule ID and a proposed fix | no | BRIEF:Problem; BRIEF:Outcome 2 |
| `SCN-11` | error | Agent role | A tool, permission or environment the phase needs is absent (`AG-COMMON-506`) | The session reaches that step | It stops with a Handoff of reason `interruption` naming the block. The stop is counted in the baseline with its cause | no | BRIEF:Outcome 4 |
| `SCN-12` | alternative | Human owner | A session ended before its phase did (budget, owner stop, tool failure) | The owner launches the next session | The next session resumes from the four sources alone. If it cannot, the gap is a defect of the last Handoff (`FW-RES-005`) and is recorded as friction | no | BRIEF:Problem; BRIEF:Known constraints |
| `SCN-13` | alternative | Human owner | No defect has been found when `FT-001` leaves In Refinement | `FT-001` is about to leave In Refinement | The owner names a known defect, which becomes `BG-001` | no | BRIEF:Known constraints (the bug item) |
| `SCN-14` | alternative | Human owner | A friction point calls for a change to a specification while the items run | The change is proposed | It is logged (`SCN-04`) and not applied. It is applied only at the end, as this item's change set (assumption `A-1`) | no | BRIEF:Known constraints (rules frozen) |
| `SCN-15` | alternative | Human owner | Owner time on the run is above 1.5 times the estimate | The owner compares actual and estimated days at a checkpoint | The run stops and the owner re-plans (cuts scope or changes approach) and records the decision | no | BRIEF:Known constraints (budget); PRD §7.1 |
| `SCN-16` | alternative | Human owner, agent role | A phase needs a Project Context entry that does not exist (core scenarios, check suite, environments, release procedure, parameters) | The phase reaches the entry | The minimum entry the run needs is written in `PROJECT-CONTEXT.md` with the owner's approval, and the missing entry is recorded as friction | no | BRIEF:Known constraints (missing Project Context) |
| `SCN-17` | alternative | Human owner | A phase is repeated through a backward transition or a rework loop | The loop runs | Each round is counted in the baseline as a rework round, and the loop stops at `P-REWORK-LIMIT` for a human Decision (`FW-GEN-009`) | no | BRIEF:Outcome 4 |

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
| `IS-06` | *Provisional (`A-1`, `Q-01`).* Applying the adopted changes to the specifications named in BRIEF:References (board core, feature workflow, bug workflow, agent definitions) as this item's change set, at the end | `GL-03` | `SCN-14` |
| `IS-07` | The baseline of measures for both items | `GL-04` | `SCN-07`, `SCN-15`, `SCN-17` |
| `IS-08` | *Provisional (`A-3`, `Q-03`).* Recording both items as the first reference items of the evaluation set | `GL-05` | `SCN-08` |
| `IS-09` | *Provisional (`A-2`, `Q-02`).* The verdict on `M2` | `GL-06` | `SCN-09` |
| `IS-10` | Writing the minimum Project Context entries the run needs, and recording each missing entry as friction | `GL-01`, `GL-02` | `SCN-16` |

### 4.2 Out of scope

| ID | Excluded capability | Reason |
|---|---|---|
| `OS-01` | Harness code, Gitea, the `ai-harness` namespace | BRIEF:Out of scope (that is `M1` and later) |
| `OS-02` | Automating any step of the run | BRIEF:Out of scope |
| `OS-03` | Changing the specifications while the items run | BRIEF:Out of scope; changes wait for the end (`IS-06`) |
| `OS-04` | Running the research workflow or the bug expedited path | BRIEF:Out of scope: if one arises it is recorded, not run |
| `OS-05` | Running `M1` (forge and runtime foundations) | BRIEF:Dependencies; PRD §7.2: it runs in parallel and is not needed |
| `OS-06` | Edits to `docs/prd.md`, `research-workflow.md` and the research companion files. *Chosen: not part of the change set, because BRIEF:References lists as the specifications only the board core, the feature and bug workflows and the agent definitions; a friction point that concerns the others is logged and listed in the change log as "outside the change set" for the owner to schedule (see `Q-01`, `Q-03`)* | Boundary of the brief's word "specifications" |
| `OS-07` | Revising the model tier and effort table (agents README §4), `P-COST-CEILING` or other parameters from the run's measures | The README revisits them after the first 20 items (§4); the baseline only records the values |

## 5. Dependencies and constraints

All from `ART-BRIEF` version 2 unless stated.

- **Dependencies.** None on another item (BRIEF:Dependencies). `M1` can run in parallel and is not needed (PRD §7.2). `FT-001` has the planned related item `BG-001`, which does not exist yet and is not a dependency (`ART-ITEM` links).
- **Run by hand.** The owner plays the harness: checks transitions and gates, records the journal, launches each session with the role file of the phase. Sessions are interactive and attended. No harness code (BRIEF:Known constraints).
- **Rules are frozen.** Both items run under Draft v2 from start to end. Specification changes found on the way go into the friction log and are applied only as this item's change set, at the end (BRIEF:Known constraints; `BC-VER-002`). Agents propose changes to their own rules, and only the owner approves them (`BC-LRN-004`).
- **Storage.** Markdown files under `items/FT-001/` and `items/BG-001/`, one file per artifact and an append-only `journal.md` (`PRD-STO-06`).
- **The bug item.** `BG-001` is the first real defect found during the run. If none has been found when `FT-001` leaves In Refinement, the owner names a known one (`SCN-13`).
- **Missing Project Context.** Priority scale only so far. The run writes the minimum it needs and records each missing entry as friction (`SCN-16`). Entries still missing today: core scenarios, check suite and standing checks, environments, release procedure, `P-DEFAULT-OWNER` (provisional), parameters (defaults), research findings location (PROJECT-CONTEXT.md, "Not yet provided").
- **Budget.** About 2 to 3 days of owner time (PRD §7.1). Above 1.5 times that, stop and re-plan (`SCN-15`). *Chosen: 1.5 times the upper bound, 4.5 days, because the estimate is given as a range and this is the reading that stops the run latest; the other reading is 3 days. Recorded as friction against the brief, not asked.*
- **Git.** Work happens on `feat/FT-001-m0-paper-prototype`; the owner merges; no agent touches the trunk.

## 6. Risks

| ID | Risk | Consequence | Mitigation |
|---|---|---|---|
| `RK-01` | The documents under test and the documents the agents run under are the same (`PRD-D-14`): a session may "fix" a rule it is running under | The run stops measuring Draft v2; findings are lost | Rules frozen (BRIEF:Known constraints, `AG-COMMON-413`); every proposed change goes to the friction log |
| `RK-02` | A defect of the harness is counted as difficulty of the item, or the reverse | The baseline misleads `M2` to `M5` | Every stop and rework round carries a cause `item`, `harness` or `environment` (`PRD-STO-05`; `SCN-07`) |
| `RK-03` | The class turned out as L (§8.2) and brings the heaviest phases (`G-SCOPE`, two-option RFC, plan review by a second Architect instance, `deep` tier) to a docs-only item with a 2 to 3 day budget | The budget checkpoint (`SCN-15`) is crossed by the process, not by the work | The class rests on two unknown triggers that `Q-01` and the friction log can resolve; the owner can lower the class (`D-CLASS`) at `G-SCOPE` |
| `RK-04` | The workflow wants `ART-PLAN` with its increments and `G-PLAN` before In Progress, but the content of the Draft v3 change set is discovered during the run | A plan written now is a guess, and a plan written later breaks the column order | `Q-01` option 2 removes the open-ended change set from this item; with option 1 the Architect plans the change set as one provisional increment and amends the plan at the end (`FW-GEN-007`) |
| `RK-05` | The owner plays the harness, so human touchpoints and owner time are inflated by manual work an automated harness will not need | The baseline overstates the human cost for `M2` to `M5` | The baseline marks each measure as manual-run (`SCN-07`) so that later comparisons can subtract it |
| `RK-06` | The brief's Outcome 5 and `PRD-LRN-03` disagree on which items are the first reference items | `GL-05` is read two ways | `Q-03`; meanwhile the brief governs (`A-3`) |

## 7. Assumptions

| ID | Provisional assumption | Question | Used in |
|---|---|---|---|
| `A-1` | `FT-001` applies the adopted changes to the specifications named in BRIEF:References as its own change set, at the end (option 1 of `Q-01`) | `Q-01` | `IS-06`, `SCN-14`, class triggers `L1` and `L3` |
| `A-2` | The verdict is a decision of the owner, recorded by the owner on a recommendation prepared by an agent from the friction log, the change log and the baseline; no numeric rule decides it (option 1 of `Q-02`) | `Q-02` | `IS-09`, `SCN-09` |
| `A-3` | The brief governs: `FT-001` and `BG-001` are the first reference items of the evaluation set, and `PRD-LRN-03` ("starts with the two pilot items of M5") is a PRD slip to correct outside this item (option 1 of `Q-03`) | `Q-03` | `IS-08`, `SCN-08` |
| `A-4` | The owner is the human owner of every item of this project (`P-DEFAULT-OWNER`). Carried from `D-01` assumption (b) | none: an assumption of `RQ-01` carries no Question ID. To be confirmed or rejected in the next gate Decision (`FW-QST-005`) | `ART-ITEM` `human owner`; `BG-001` |
| `A-5` | `BG-001` is created during the run as the brief describes. Carried from `D-01` assumption (c) | none: as `A-4` | `IS-02`, `SCN-05`, `SCN-13` |

## 8. Classification

### 8.1 `user-facing`: **no**

Definition (board-core §1): a change is user-facing when it alters what an end user sees, hears or does in an interface (graphical, command-line, conversational, a notification or a generated document).

- The deliverables are Markdown records (journals, friction log, change log, baseline, verdict) and, under `A-1`, edits to specification text. No interface of a running product is created or altered: there is no harness code (`OS-01`, BRIEF:Out of scope).
- The owner reads these records as project documents, not as the output of an interface.
- Borderline point, evaluated and not left unknown: an adopted Draft v3 change may alter an entry format the owner will one day see in a harness interface. That effect arises only when `M2` and later items build the interface, and those items will be classified on their own. It does not make `FT-001` user-facing.
- Effect: `FW-REF-DESIGN` is skipped by Decision `D-03` of the Product manager (`FW-CPX-004`, `AG-PM-104`). The next human gate confirms the skip.

### 8.2 Provisional complexity class: **L** (provisional)

Evaluated under `FW-CPX-001` and `AG-PM-007`. Unknown counts as true for an L trigger and as false for an S or X condition.

| Item | Result | Evidence |
|---|---|---|
| `L1` more than `P-L-INCREMENTS` (5) increments | **unknown, counted true** | No `ART-PLAN` yet. Estimate of the Product manager: under `A-1` the change set spans four specification families (board core, feature workflow, bug workflow, agent definitions: eight role files and the shared README) plus the item's records, and its volume depends on the friction log, which does not exist yet. The estimate runs from 2 to 7 increments, which straddles 5. Under option 2 of `Q-01`: 2 or fewer, false. Low confidence |
| `L2` more than one separately deployable component | false | No deployable component is touched; every file is a document of one repository (`OS-01`) |
| `L3` incompatible change to a contract consumed outside the item's change | **unknown, counted true** | The specifications are consumed by every later item and by `M2` to `M4` (journal entries and artifacts are a file format that `M2` imports, `PRD-STO-06`). Whether an adopted change alters one incompatibly is unknown until the friction log exists. Under option 2 of `Q-01`: false |
| `L4` migrates existing persisted data | false | Items already written stay under Draft v2 (`BC-VER-001`, `BC-VER-002`); nothing is migrated |
| `L5` cannot be undone by reverting its change sets | false | Documents in git. The spend of agent sessions is not a change set |
| `L6` | withdrawn | `FWF-09` |
| `S1` one increment within `P-INCREMENT-SIZE` | unknown, counted false | Same unknown as `L1` |
| `S2` one deployable component | true | No deployable component, one repository (counted as satisfied: zero is not more than one) |
| `S3` no new or changed contract consumed outside the increment | unknown, counted false | Same unknown as `L3` |
| `S4` | withdrawn | `FWF-09` |
| `S5` no new user-facing flow | true | The item is not user-facing (§8.1) |
| `S6` can be undone by reverting its change set | true | As `L5` |
| `X1` estimated change within `P-XS-SIZE` (50 lines) | false | This document alone exceeds 50 lines; the records of `IS-03` to `IS-09` are far larger |
| `X2` not security-sensitive | not satisfied, provisional | See §8.3: surfaces (b) and (k) are unknown and counted true. Settled in `FW-REF-CRITERIA`. No effect on the class, since `X1` is already false |
| `X3` no L trigger true | false | `L1` and `L3` are counted true |

**Result.** `L1` and `L3` counted true, so the provisional class is **L** (`FW-CPX-001`). Neither XS nor S is reachable: `X1` is false and `S1`, `S3` are counted false. `FW-CPX-010` (the XS path: combined document, `G-PLAN` merged into `G-RELEASE`) does not apply, and single-author mode (`FW-CPX-009`) is not allowed for class L (`FW-CPX-004`).

**What would change it.** The class is provisional (`FW-CPX-002`): the Architect re-evaluates it in `FW-REF-PLAN` and the owner confirms it at `G-PLAN`. Any role raises it and only the owner lowers it (`D-CLASS`; `AG-PM-105`).

| If | Then |
|---|---|
| `Q-01` is answered with option 2 (change log only) | `L1` and `L3` are false; `S3` is true; `S1` stays counted false until the Architect sizes the records as one increment; class **M**, or **S** if `S1` is then true |
| `Q-01` stays on option 1 and the friction log shows 5 increments or fewer and no incompatible contract change | The Architect finds `L1` and `L3` false; class **M** |
| `Q-01` stays on option 1 and one adopted change is incompatible or the volume exceeds 5 increments | Class **L** is confirmed |

Under `AG-COMMON-801` the class of this item selects the role settings from the next claim on. Class L reads the `deep` tier, high effort, for the Product manager.

### 8.3 Security-sensitive surfaces: preliminary evaluation

The formal classification belongs to `FW-REF-CRITERIA` (procedure C.3, `ART-CRITERIA`, from which the label derives). It is recorded here only because `X2` needs it. Unknown counts as true for a surface (`AG-PM-007`).

| Surface | Result | Evidence |
|---|---|---|
| (a) authentication | false | No login or identity mechanism is built or changed |
| (b) authorisation or access control | **unknown, counted true** | An adopted change may amend rules that grant or limit what a role may do (autonomy boundaries `AG-COMMON-401` to `AG-COMMON-415`, artifact ownership `FW-ART-004`, gates). No code or configuration changes, but the content of Draft v3 is not known |
| (c) sessions, credentials, secrets | false | No credential or secret is read, stored or logged in the item's records (`AG-COMMON-408`) |
| (d) cryptography | false | None involved |
| (e) personal or regulated data | false | The records hold the owner's own name and self-recorded working time; no other person's data. Re-check if the repository is made public with the baseline in it |
| (f) payments or financial transactions | false | None involved. Session cost is recorded as a number, not handled |
| (g) parsing or storing untrusted input | false | Records hold text written by the owner and by sessions of the run |
| (h) building commands, queries or code from input | false | No code is built |
| (i) network exposure | false | No endpoint, port or outbound call (`OS-01`) |
| (j) third-party dependency | false | None added |
| (k) infrastructure, permission or security-relevant configuration | **unknown, counted true** | Role files carry a `tools` field that restricts what a role may use (agents README §5.1, `AGA-10`); an adopted change may edit it |
| (l) logging or exporting data that may contain (c) or (e) | false | The baseline holds counts, durations and costs, not transcripts |

### 8.4 Overlap with open items (`FW-REF-PRODUCT-006`)

Searched: `items/` at the checked-out revision of `feat/FT-001-m0-paper-prototype` (commit `4f49c13`), on `main` and on `docs/apply-decisions-2026-12-03`. The only item on the board is `FT-001`. **None found.** `ART-ITEM` links are unchanged.
