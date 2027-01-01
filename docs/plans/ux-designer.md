# Plan: a UX designer in the ticket flow (`feature@12`)

Status: **built and released** (v0.17.0 and v0.17.1). The proof on the two repositories is in progress (WP 10).

## Why

A ticket that changes a user interface is refined and designed without anyone working on the interface. Its screens, states and behaviour are settled by the implementer while it writes the code, and the person sees them in review, when a change is expensive.

The goal is a designer the person can talk to before the code exists, who shows what it proposes as something to look at.

Three steps, each useful on its own:

| Step | What | Plan letter |
|---|---|---|
| 1 | The refiner asks about the interface | A |
| 2 | A one-shot UX critique inside the refinement job | B |
| 3 | A `UX` state with a `designer` agent, rounds of dialogue and mock-ups | C |

## Today

- Agents return text. `forge.Attachments` only finds and reads attachments; nothing uploads.
- Images a person attaches to a ticket already reach the agents.
- Agents have no network and no credential. Anything that leaves a job goes through the engine.
- The `go` runner image has no browser, and onboarded repositories use their own runners.
- `/ai design` and `can.design` belong to the architect. AR1 of [architecture.md](architecture.md) kept the word "design" free for a state, not for this command.

## Decisions (proposed)

| # | Decision | Why |
|---|---|---|
| UX1 | **The refiner gives a UX verdict**, `UX: none \| light \| required — <reason>`, kept as a `**UX:**` line of the design verdict block, where a person may edit it. It is asked on `feature@9` and later. | One judgement routes both B and C, costs no extra run, and reuses the block's handling. |
| UX2 | **B and C do not overlap.** `light` (a label, a field, one more column) gets the one-shot critique. `required` (a new screen, a new flow, a changed navigation) goes to the `UX` state. On a workflow with no `UX` state, `required` gets the critique. | A small change does not pay for a dialogue. |
| UX3 | **The state is `ux`** (label `status/ux`, column `UX`), the agent `designer`, the command `/ai ux`, the capability `can.ux`. The order is Refinement → UX → Architecture → Todo, each optional step skippable. | Screens are settled before the technical design. A new `status/*` label is justified by a state of its own. |
| UX4 | **A UX round waits for a person, unless it follows their answers** (changed by #664). Under `auto`, from `feature@13`, the engine approves a clean round that follows a person's answers to the designer's questions. A round that asked nothing, or that follows `/ai fix`, waits for `/ai approve`; so does every round under `guided` and `standard`, and on `feature@12`. Either approval goes to Architecture or Todo by the design verdict; from `feature@14` (#838), a ticket that `/ai ux` sent from Architecture returns there whatever its verdict. | The point of the step is that someone has a say: the answers are that say. Accepted trade-off: nobody reads the final interface before its `UX-n` bind; it shows on the pull request. |
| UX5 | **The designer's decisions are `UX-n`** in an `ai-harness:ux` block, binding on the implementer and the reviewer as TD-n are. Parts of a split inherit them. | Otherwise the mock-up is advice. |
| UX6 | **Mock-ups go to an S3-compatible store**, uploaded by the engine. They are self-contained HTML, later also PNG. No store configured means text wireframes only. | Gitea does not render an HTML attachment, and GitHub has no API to upload one. One store serves both and can be emptied. |
| UX7 | **Images in comments are PNGs from that store**, not platform attachments. Each phone picture is an HTML thumbnail of at most 200 × 400 px, up to 4 per row of a table; a click opens the full-size picture, and every mock-up link of the comment asks for a new tab (`target="_blank"`), which GitHub is expected to remove. The description keeps Markdown links (#684). | They work on both platforms and are deleted with the mock-ups; the thumbnails keep a proposal short. |
| UX8 | **The store is configured by Actions variables and secrets**, never in this repository: endpoint, bucket, public base URL, two keys. | The repository stays generic. |
| UX9 | **Anyone with the link may open a mock-up**; the key in it cannot be guessed (decided by the owner, 2026-12-27). | It opens on a phone from anywhere. |
| UX10 | **`userstore` and `local-k3s` prove the feature**, both already onboarded (decided by the owner, 2026-12-27). | A web application on Gitea, and Home Assistant cards in a private GitHub repository: two platforms, two kinds of interface. |
| UX11 | **PNG previews are part of this feature, as its last code iteration** (decided by the owner, 2026-12-27). | The links are usable before them. |
| UX12 | **A public route on the store's S3 API, limited to the mock-up bucket's path**, so that GitHub-hosted runners can upload and delete (decided by the owner, 2026-12-27). Writes and listing still need the keys; the rest of the S3 API stays on the local network. | `local-k3s` runs on GitHub-hosted runners. A self-hosted runner would have run a GitHub repository's agents inside the owner's network. |
| UX13 | **The one-shot critique only reports**: nothing applies its points, and under `auto` a critique with points keeps the ticket in Refinement. | The person asked to be involved; `/ai fix` takes the points they want. |

## Contract

**The designer's files.** The run gets a writable directory outside the checkout, named by `HARNESS_MOCKS`. The engine collects from it after the run: `.html` and `.png` only, at most 10 files, 2 MB each. The agent writes file names; the engine chooses every key.

**Keys.** `<owner>/<repo>/<issue>/<32 random hex characters>/<round>/<file>`. All of a ticket's objects share the prefix up to the issue.

**Language.** A mock-up's labels are in the language of the interface it changes, which may not be the ticket's.

**Lifetime.** The engine deletes a ticket's prefix when the ticket closes, and replaces the links in the description with "mock-up removed". The 15-minute reconcile also sweeps: it lists the ticket prefixes of its repository and deletes those whose issue is closed, so a missed event heals itself. A bucket lifecycle rule of 180 days is the backstop. A reopened ticket gets new mock-ups with `/ai ux`.

**Security.** The pages are written by an agent and served publicly.

- A bucket of its own, never one that holds other pages.
- Anonymous read of an object by key, no anonymous listing.
- The web front adds `Content-Security-Policy: sandbox allow-scripts; default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src data:`, so a page cannot call out, load anything or act as the origin.
- The engine's keys can list, put and delete in that bucket only. They are not in the agents' or checks' environment, and a test holds that.
- The prompt requires invented data: no real names, records, places, coordinates or presence history.
- The public S3 route matches the bucket's path exactly (the bucket, or the bucket followed by `/`), and sends the same `Content-Security-Policy`: it serves the same objects as the web front.
- Anyone who has a link can open it. On a public repository, that is anyone who reads the ticket.

## Iterations

Feature branch `feat/ux-designer`; each iteration is `feat/ux-designer-<wp>-<topic>` into it.

| WP | Scope | Main files | Depends on | Size |
|---|---|---|---|---|
| 1 (A) | The refiner covers screens, states (empty, loading, error), narrow screens and accessibility on a UI ticket, and asks layout questions with text wireframes as options | `harness/prompts/refiner.md` | – | S |
| 2 (B) | UX verdict (UX1) and a `ux-critic` pass after the refiner, as the challenger. Key `refinement.ux: off \| on`, default off | `internal/dispatch` (beside `challenge.go`), `internal/project`, `harness/agents`, `harness/prompts` | 1 | M |
| 3 | Mock store: put, list, delete over S3 with a SigV4 signer on the standard library; settings; cleanup on close and the sweep | `feat/ux-designer-wp3-mockstore` | released in v0.17.0; no real-CLI run recorded | #643 |
| 4 (C) | `feature@12`, `designer` agent, `can.ux`, `/ai ux`, the UX block and `UX-n`, verdict routing, next actions | `harness/workflows/feature/v12.yaml`, `internal/workflow`, `internal/agent`, `internal/dispatch`, `internal/nextactions` | 2 | L |
| 5 (C) | The designer writes mock-ups; the engine uploads them and links them in the report and the description | `internal/dispatch`, `internal/sandbox` (the writable directory) | 3, 4 | M |
| 6 (C) | Implementer and reviewer follow `UX-n`; parts inherit | `internal/dispatch`, prompts | 4 | M |
| 7 | Onboarding: workflow templates pass the store's variables and secrets, docs, release note. `.gitea/workflows/harness.yaml` and `agents.yaml` of this repository too | `feat/ux-designer-wp7-onboarding` | released in v0.17.0; no real-CLI run recorded | #645 |
| 8 | Operator's side, in the cluster repository: bucket, scoped user, CSP header, lifecycle rule, the public S3 route of UX12; then the variables and secrets, set by the owner | cluster repository | done: merged; keyless listing refused (403) | local-k3s#366 |
| 9 | PNG previews. The engine renders each HTML mock-up at phone and desktop widths with a command the repository provides (`mocks.render`), in the sandbox, and embeds the images in the report | `internal/dispatch`, `internal/project` | todo: needs a browser and a command in the repository that renders |  |
| 10 | Proof on the two repositories: upgrade them, configure the store, set `refinement.ux`, and take one UI ticket each from issue to merged pull request. `local-k3s` uses the public S3 route (UX12) | `userstore` and `local-k3s` `.ai-harness/project.yaml` and workflows | in progress: both repositories on v0.17.0; store settings, then one real UI ticket each |  |

Workflow version 12 is the next free one today; WP 4 takes the next free one when it starts.

Start order: 1 and 8 at once, then 2 and 3 in parallel, then 4, then 5 and 6, then 7, then 9, then 10. Both repositories enable `feature: latest`, so the upgrade of WP 10 gives their new tickets the `UX` state.

## Acceptance criteria

- [ ] A UI ticket is asked at least one layout question with wireframe options; a ticket with no interface is asked none. Verified with `make test-claude-it` and `harness eval`, under the repository's keep rule for prompt changes (WP 1).
- [x] `light` adds one critique to the refinement report; `none` adds no run and no cost. In-memory forge tests (WP 2).
- [x] `required` reaches `UX` by `/ai approve`, and by the engine under `auto`; the engine approves a UX round itself only under `auto`, on `feature@13` and later, when the round is clean and follows a person's answers (UX4). Tests (WP 4, #664).
- [x] `/ai fix` in `UX` gives a new round; the implementer's and reviewer's tasks hold the `UX-n`. Tests (WP 4, 6).
- [ ] A mock-up link in a report opens on a phone and the page cannot make a network request. Checked by hand in WebKit at iPhone width (WP 5, 8).
- [ ] Closing the ticket removes its objects; with the close event dropped, the next reconcile removes them. A fake S3 server in tests, then once on the real store (WP 3).
- [ ] From outside the local network, the S3 route reaches the mock-up bucket only: another bucket is refused, listing and writing without the keys are refused, and a page read through it carries the `Content-Security-Policy`. Checked by hand (WP 8).
- [x] No store key appears in the environment of an agent's command or a check. Test (WP 3).
- [x] With no store configured, every step works with text wireframes and no error. Test (WP 5).
- [x] A repository that enables neither `feature@12` nor `refinement.ux` behaves as before. Tests.
- [ ] On `userstore` and on `local-k3s`, one real UI ticket goes from issue to merged pull request through the `UX` state (WP 10).

## Status

Real-CLI runs: the `designer` and `ux-critic` tests (`internal/dispatch/ux_it_test.go`) passed once on 2026-12-29 without the job's sandbox or a shell tool. `make test-claude-it` and `harness eval` for the prompt changes of WP 1 have no recorded run.

| WP | Depends on | Branch | Status | PR |
|---|---|---|---|---|
| 1 | – | `feat/ux-designer-wp1-refiner` | released in v0.17.0; no real-CLI run recorded | #642 |
| 2 | 1 | `feat/ux-designer-wp2-critic` | released in v0.17.0; no real-CLI run recorded | #644 |
| 3 | – | `feat/ux-designer-wp3-mockstore` | released in v0.17.0; no real-CLI run recorded | #643 |
| 4 | 2 | `feat/ux-designer-wp4-state` | released in v0.17.0; no real-CLI run recorded | #646 |
| 5 | 3, 4 | `feat/ux-designer-wp5-mockups` | released in v0.17.0; no real-CLI run recorded | #647 |
| 6 | 4 | `feat/ux-designer-wp6-binding` | released in v0.17.0; no real-CLI run recorded | #648 |
| 7 | 3 | `feat/ux-designer-wp7-onboarding` | released in v0.17.0; no real-CLI run recorded | #645 |
| 8 | – | cluster repository | done: merged; keyless listing refused (403) | local-k3s#366 |
| 9 | 5 | `feat/ux-png-previews` | released in v0.17.1; `userstore` renders since its v0.18.0 upgrade; no picture seen on a ticket yet | #652, userstore#86, userstore#87 |
| 10 | 7, 8 |  | in progress: both repositories on v0.18.0 with the store settings and `refinement.ux: on`; `userstore` #85 is through the `UX` state, its pull request open; no `local-k3s` ticket yet | userstore#88 |

**Change made in WP 5 (to confirm).** The designer puts each mock-up in its report, under a `MOCKUP: <name>.html` line, instead of writing files into a `HARNESS_MOCKS` directory. The agent needs no write access and the sandbox does not change. The `.html` and limits of the contract are kept; `.png` files are made by the engine in WP 9.

## Assumptions and open questions

- **A-1** The one who refines the interface with the designer is the person on the ticket (the owner or an allowed user). Users of the product have no access to the forge.
- **A-2** `userstore`'s runners can reach the store's S3 endpoint from inside their job containers. WP 10 checks this first.
- **A-3** The bug workflow is unchanged.

## Left out

- Uploading platform attachments (UX7).
- Before and after screenshots of the built interface in the pull request, and a reviewer that looks at them. It needs a browser and a running application, and deserves its own plan.
- Figma or any external design tool.
