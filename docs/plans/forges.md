# Plan: repositories on other git platforms (Inc 9)

Part of [gitea-harness.md](gitea-harness.md), where Inc 9 links here. Asked for on 2026-12-11.

## Why

Today a repository must live on our Gitea to be onboarded (D1). Repositories whose code and pull requests stay on GitHub cannot use the harness, and moving them to Gitea (the `cqrs` route) is not always possible.

Most of the engine does not depend on Gitea. `dispatch`, `boardsync`, `onboard` and `digest` reach the tracker only through `tracker.Tracker`, the jobs already use the GitHub Actions dialect that Gitea copies (`github.server_url`, `github.repository`, `GITHUB_RUN_ID`), and `gitops` authenticates with a header GitHub also accepts. What blocks other platforms is narrower:

- **The port leaks Gitea.** `Issue.ID` is the global id Gitea's board API wants. Labels are addressed by numeric id where GitHub uses names. `SetLabelExclusive` is a Gitea feature. One interface mixes issues, pull requests, labels, boards and repository admin.
- **Platform facts live outside the port.** The clone URL, the run link (`cmd/harness/main.go`), the bot's commit email, `.gitea/` against `.github/`, the `GITEA_*` variables, and four `gitea.New` calls in `cmd/harness`.
- **The domain leans on two Gitea features.**
  - Exclusive labels: Gitea keeps one label per scope on every write. The engine relies on it when it sets a status or an `ai/*` label, and the in-memory tracker copies it.
  - Boards: board sync always places a card, and `resolveState` falls back on the card's column when a ticket carries a status of another workflow.
  - Split tickets: Gitea has no sub-issues (our 28.4 API has only `/issues/{n}/dependencies` and `/issues/{n}/blocks`, checked 2026-12-11), so the domain links a part to its parent with a `split-from` marker it writes into the part's body and parses back (`dispatch/approve.go`, `dispatch/partsdone.go`), and marks the parent blocked by each part. GitHub has native sub-issues, which this workaround would hide.
  - What no longer needs Gitea: since #98, the last status the harness accepted comes from the label timeline, and a person's change to a `status/*` label is reverted from it. A person who adds a second status label in GitHub's UI is therefore handled without a board. `checkTransition` cannot be reached any more (#98).

## Decisions (taken with David on 2026-12-11)

| # | Decision | Why |
|---|---|---|
| G1 | **One port for git platforms, `internal/forge`, replacing `internal/tracker`,** split into role interfaces (issues, comments, labels, pull requests, boards, admin, platform). Consumers depend on the roles they use. Only `cmd/harness` picks an adapter (`openForge`, see G10). | The package already covers more than a tracker (pull requests, reviews, branches, repository admin). Small interfaces make it obvious what a second adapter must provide and what each package needs, like `digest.Source` and `digest.Sink` already do. |
| G2 | **The port speaks in platform-neutral terms:** labels by name, boards keyed by issue number with opaque board and column ids, no `Issue.ID`. | GitHub addresses labels by name and Projects v2 items by node id. The domain already reasons in label names and issue numbers. |
| G3 | **Exclusive label scopes are declared by the domain and kept by each adapter.** The domain names the scopes (`status`, `ai`, `workflow`) once; `cmd/harness` hands them to the adapter in its `forge.Config`. Gitea maps them to its native exclusive labels; the GitHub adapter keeps them on every write it makes. `SetLabelExclusive` leaves the port. | The contract "at most one label per exclusive scope" already belongs to the port (`tracker.go`). Keeping it there means no domain code changes per platform. |
| G4 | **Gitea behaviour does not change.** Every iteration up to the GitHub adapter is a refactor that leaves Gitea repositories exactly as they are, and `GITEA_*` variables keep working for repositories onboarded before the change. | `ai-harness` and `homelab/cqrs` run on every merge (D12); an onboarded repository must not need re-onboarding. |
| G5 | **Code, issues, pull requests and the board stay on one platform per repository.** No split such as tickets on Gitea and code on GitHub. | `forge` treats issues, pull requests, reviews and branches as one repository, and the review loop runs on `pull_request_review` events of that repository (D1). |
| G6 | **One conformance suite for every adapter,** `internal/forge/forgetest`. It runs on the in-memory adapter in CI, and on a scratch repository of a real Gitea or GitHub when asked (`HARNESS_FORGE_IT=1`), like the real-CLI tests. | The domain's tests run on the memory adapter, so they are only as good as its likeness to the real platforms. The suite pins the contract the domain relies on (exclusivity, timeline order, pull requests kept out of issue lists, a blocked issue that cannot close, parts found from either side, not-found errors) and checks each adapter against it. |
| G7 | **Boards only display state.** The label timeline is the record of the last accepted status (#98), so `Boards` is an optional role: a repository without boards works the same, minus the board view. | GitHub's boards (Projects v2) are organisation-level and GraphQL-only; requiring them would put the hardest part of the GitHub adapter on the critical path for a view. |
| G8 | **A split ticket and its parts are linked through a `Parts` role, not through a marker the domain writes.** `dispatch` creates, lists and finds parts through the port. The Gitea adapter keeps today's encoding, the `split-from` marker in the part's body, so tickets split before the change keep working (G4). The GitHub adapter uses native sub-issues. The close guard does not move: `dispatch` still marks the parent blocked by each part with `AddBlockedBy`, which also stays the way to order parts (part 2 blocked by part 1) on both platforms. | The marker is a workaround for a Gitea gap, and today the domain writes it in one place and parses it in two. On GitHub, sub-issues show the breakdown and its progress on the parent and in Projects, with no board needed (G7). Keeping the guard on `AddBlockedBy` leaves the split flow and its "not linked" warning as they are. |
| G9 | **The exclusive scopes live in `workflow.ExclusiveScopes`** (`status`, `workflow`, `ai`), next to the label prefixes, and `cmd/harness` passes them to each adapter it builds; tests pass them to `forge.NewMemory`. `EnsureLabel` sets a label's colour only when it creates it (iteration 2, 2026-12-11). | `workflow` already owns the status and workflow prefixes and is a leaf package every consumer imports. Patching colours would have overwritten colours set by hand on Gitea, against G4. |
| G10 | **The factory lives in `cmd/harness`, not in `forge`** (iteration 3, 2026-12-11). `forge` holds `Config` and `ConfigFromEnv` (`FORGE_*`, falling back to `GITEA_*`), `TokenVars` (every name the token may have, stripped from agents) and the `Platform` role. `cmd/harness/forge.go` turns a `Config` into an adapter (`openForge`, `openAdmin`). `Platform` has no `CloneURL`: the jobs clone with `$FORGE_URL/$FORGE_REPO.git`, which both platforms serve, and no Go code clones. `Access` gains `Login`, which was Gitea's `Whoami`. | A `forge.Open` would import the adapters, which import `forge`: a cycle. The CLI is the composition root anyway, and the imports test already lets only it import an adapter. |
| G11 | **`checkTransition` and the `actor` parameter of `Decide` are removed** (iteration 4, 2026-12-11). `sync-issue` always knows the bot's login when it has a sender, so since #98 a person's status change takes the history path and is reverted; the check ran only in tests that left the login empty. `TestTransitionsAreEnforcedForHumans` went with it (it expected a person's allowed move to stick, which #98 changed), and `TestAHumanCannotMoveATicketIntoOrOutOfSplit` now runs on the history path. Without a card, a status of another workflow falls back on the last status the history shows the harness accepted. | Dead code that reads the card would have been a trap on a platform without boards, and the tests that kept it alive described behaviour production no longer has. |
| G12 | **Only the Gitea adapter knows the `split-from` marker; the memory adapter keeps the link natively** (iteration 5, 2026-12-11). The plan had both adapters write and read it. | The marker is Gitea's workaround, and the memory adapter stands in for GitHub too: a native link keeps the encoding in one place, and a test makes sure it stays there. Tickets split earlier are a Gitea matter, covered by the Gitea adapter's tests and the live conformance run. |
| G13 | **An issue list may trail writes by a few seconds** (iteration 6, 2026-12-11). `ListIssues` says so, and the conformance suite waits up to 30 s for a list to catch up; the adapters do not poll. | GitHub serves lists from replicas: the live run saw a new issue missing from the open list and a closed one still in it, while `GetIssue` was right. The domain lists issues only in periodic scans (reconcile, the stale-run sweep, the split check, the digest, the workflows check), never right after its own write. |
| G14 | **The engine mints the GitHub App's tokens** (2026-12-11). GitHub jobs get the App's id and private key (`FORGE_APP_ID`, `FORGE_APP_KEY`, the key stripped from agents like the token). The GitHub adapter signs a JWT, finds the App's installation on the repository, mints an installation token and mints a new one before it expires. The bot's login is `<app-slug>[bot]`. Git credentials come from the port (`Access.GitCredentials`), and `harness clone` replaces the shell clone in the generated jobs on both platforms. The App gets Contents, Issues and Pull requests (read and write) and Metadata (read), and no Workflows permission, so it cannot change `.github/workflows`. | Installation tokens last an hour and agent runs up to 55 min, so a token minted once in the job could expire mid-run. Minting in Go needs no third-party action or node in the image, and no token ever sits in a shell. |
| G15 | **GitHub jobs run on self-hosted runners in local-k3s and pull the runner image from the Gitea registry** with a read-only registry token stored as a GitHub secret (2026-12-11). Superseded 2026-12-15 for onboarded repositories (Inc 11, [O1, O2](own-runtime.md)): their jobs run on the runners each repository names in `runners`, and install the release instead of pulling the image, so no registry token is needed. | The same machines and image as for Gitea repositories, no per-minute cost; the runners connect out to GitHub. |
| G16 | **`harness onboard` and `harness upgrade` refuse a release before `v0.10.0`** (iteration 7b, 2026-12-11). The workflows they write since Inc 9 set `FORGE_*` and clone with `harness clone`; the `v0.9.0` engine reads only `GITEA_*` and has neither, so every job would fail on its first step. Until `v0.10.0` is tagged, they take `--image-tag main`. | Found after the live GitHub onboarding pinned `v0.9.0`, the engine's version: the templates had moved on in iteration 3 without a guard. No live repository was affected (`homelab/cqrs` still runs its `v0.9.0` workflows); the guard stops it happening. |
| G17 | **GitHub jobs run on the MacBook, in a Colima VM of their own** (iteration 8, 2026-12-11), not in local-k3s. *Superseded 2026-12-21: the MacBook left every repository, and both GitHub repositories run their harness jobs on GitHub-hosted `ubuntu-latest` (local-k3s #295, ai-harness-scratch #57; runbook `tasks/github-mac-runner.md`, now `REMOVED`).* Originally: this replaces G15's runners, while its registry part stands. Two runners per repository (`harness-agent`, `harness-sync`), as systemd services inside the VM, no default labels; `local-k3s` #234, runbook `tasks/github-mac-runner.md`. Since Inc 11 ([O2](own-runtime.md)), these are the GitHub scratch repository's own choice of runners (`runners` in its `project.yaml`), not the harness's: a GitHub repository can equally use GitHub-hosted `ubuntu-latest`. | thinkcentre has 13.0 Gi allocatable and 10.6 Gi requested since the 2026-12-10 freeze: a GitHub agent VM would leave ~0.3 Gi and be preempted by any service, and the Gitea runner's always-on VM rules out taking turns on one slot. The VM is not the Gitea runner's because GitHub's runner mounts the Docker socket into every job container (no switch): a GitHub job must not see Gitea jobs or their tokens. Board sync only runs while the Mac is on; the next reconcile repairs what it missed. |

## Open questions

Each must be settled before the iteration that needs it.

- ~~**Q1 (iteration 6).** How the GitHub adapter keeps a scope exclusive.~~ Settled with David on 2026-12-11: the recommendation below, one `PUT` of the whole label set. Recommended: read the issue's labels, drop the others of the scope, and write the whole set in one `PUT /repos/{repo}/issues/{n}/labels`. Readers never see two labels of a scope. The cost: a label a human changes in the instant between the read and the write is lost. The alternative, add then remove, never loses a label, but for a moment the ticket has two `status/*` labels, and a concurrent run may resolve the old one and remove the new.
- ~~**Q2.** Where the "last accepted state" comes from when a repository has no board.~~ From the label timeline, already on `main` since #98 (2026-12-11); see G7.
- ~~**Q5 (iteration 6).** How the GitHub adapter keeps `CloseIssue`'s contract.~~ Settled with David on 2026-12-11: the recommendation below, the adapter checks the open blockers and returns `ErrBlocked`. GitHub has "blocked by" dependencies, but unlike Gitea it does not refuse to close a blocked issue. Recommended: the adapter lists the open blockers first and returns `ErrBlocked`, as Gitea does.
- ~~**Q6 (iteration 6).** How the GitHub adapter keeps `CreatePart` from leaving an unlinked part.~~ Settled with David on 2026-12-11: the recommendation below, retry the link, then close the new issue as not planned and return the error. On Gitea the marker goes in with the issue, so a part is never created unlinked. On GitHub it takes two calls (create the issue, then `POST /repos/{repo}/issues/{n}/sub_issues` with the child's id, not its number); if the second fails, the part is not found, and running `/ai approve` again creates it twice. Recommended: retry the link, and if it still fails, close the new issue as not planned and return the error, so the next `/ai approve` starts clean. The alternative, writing the marker on GitHub too so `ListParts` finds an unlinked part and repairs it, keeps a Gitea workaround alive on a platform that does not need it.
- ~~**Q3 (iteration 7).** The bot's identity on GitHub.~~ Settled with David on 2026-12-11: a GitHub App, whose tokens the engine mints (G14). Recommended: a GitHub App, with short-lived installation tokens and fine-grained permissions, over a machine user with a personal token. Either way the harness writes with that token, never with `GITHUB_TOKEN`, whose events start no workflows.
- ~~**Q4 (iteration 8).** Where GitHub jobs run, and where they pull the image from.~~ Settled with David on 2026-12-11: self-hosted runners in local-k3s, and the Gitea registry with a read-only token stored as a GitHub secret (G15). Self-hosted runners in local-k3s (actions-runner-controller, outbound connections only) against GitHub-hosted runners, whose agent runs (up to 55 min) cost minutes; the Gitea registry, if reachable from the runners, against ghcr.io.

## How it works (target)

The diagram shows the forge port, the three adapters behind it, and the packages that use it.

```mermaid
flowchart LR
  CMD["cmd/harness"] -->|"openForge(cfg)"| PORT["forge.Forge"]
  CMD --> DOM["dispatch, boardsync, onboard, digest"]
  DOM -->|"each depends on the roles it uses (Issues, Labels, PullRequests, …)"| PORT
  GT["gitea adapter (forge/gitea)"] --> PORT
  GH["github adapter (forge/github)"] --> PORT
  MEM["memory adapter (forge/memory.go, tests)"] --> PORT
```

`forge.ConfigFromEnv` reads the platform kind, URL, token and repository from the environment (`FORGE_*`, falling back to `GITEA_*`); `cmd/harness` adds the exclusive scopes from the domain and picks the adapter (G10). Nothing outside `cmd/harness` and the adapters names a platform.

## Contract

### The port (`internal/forge`)

Signatures without `ctx context.Context` for brevity; every method takes one first.

```go
type Issues interface {
	GetIssue(number int64) (Issue, error)
	ListIssues(ListFilter) ([]Issue, error)            // issues only, never pull requests
	CreateIssue(title, body string, labels []string) (Issue, error)
	EditIssueBody(number int64, body string) error
	CloseIssue(number int64) error                     // no error when closed; ErrBlocked with an open blocker
	AddBlockedBy(number, blocker int64) error          // idempotent
	ListBlockedBy(number int64) (Blockers, error)      // with their repository (#801), by number (Gitea keeps no reliable add order)
}

type Comments interface {
	Comment(number int64, body string) (Comment, error)
	EditComment(id int64, body string) error
	DeleteComment(id int64) error
	ListComments(number int64) ([]Comment, error)      // oldest first
	CommentsSince(since time.Time) ([]Comment, error)  // the repository's, for the digest
}

type Labels interface {
	ListLabels() ([]Label, error)                       // Label.Exclusive reports the scope's rule
	EnsureLabel(LabelSpec) (Label, error)               // create; or update the description and make exclusive (colour at creation only)
	AddIssueLabels(number int64, names []string) error  // drops the other labels of an exclusive scope
	RemoveIssueLabel(number int64, name string) error
	LabelEvents(number int64) ([]LabelEvent, error)    // oldest first
}

type PullRequests interface {
	DefaultBranch() (string, error)
	FindPullRequest(head string) (PullRequest, error)  // ErrNotFound when none is open
	ListPullRequests() ([]PullRequest, error)          // open ones
	ListMergedPullRequests() ([]PullRequest, error)
	CreatePullRequest(PullRequest) (PullRequest, error)
	ListReviews(number int64) ([]Review, error)
	CreateReview(number int64, state, body string) error
}

type Access interface {
	Login() (string, error)                            // the token's owner
	Permission(user string) (string, error)
}

// Boards is optional: Forge.Boards reports whether the platform or repository has them.
type Boards interface {
	ListBoards() ([]Board, error)                      // Board.ID and Column.ID are opaque strings
	CreateBoard(title string) (Board, error)
	CreateColumn(boardID, title string) (Column, error)
	MoveColumns(boardID string, columnIDs []string) error
	ColumnIssues(boardID, columnID string) ([]int64, error) // issue numbers
	AddToColumn(boardID, columnID string, number int64) error
	MoveIssue(boardID string, number int64, columnID string) error
	RemoveFromColumn(boardID, columnID string, number int64) error
}

// Parts links a split ticket to the tickets it was split into (G8). The close guard is not part of
// it: the domain marks the parent blocked by each part with Issues.AddBlockedBy.
type Parts interface {
	CreatePart(parent int64, title, body string, labels []string) (Issue, error) // opens an issue linked as a part of parent
	ListParts(parent int64) ([]Issue, error)            // open and closed, in the order they were created
	PartOf(child int64) (int64, error)                  // the parent; ErrNotFound when the issue is no part
}

// Platform holds what is not an API call.
type Platform interface {
	Kind() string                    // "gitea", "github"
	Repo() string                    // owner/name
	RunURL(runID string) string
	CommitEmail(login string) string
	CIDir() string                   // ".gitea", ".github"
}

type Forge interface {
	Issues
	Comments
	Labels
	PullRequests
	Access
	Parts
	Platform
	Boards() (Boards, bool)
}

// Admin is what onboarding needs on top of Forge (today's onboard.Forge extras).
type Admin interface {
	Forge
	RepoInfo() (RepoInfo, error)
	CollaboratorPermission(user string) (string, error)
	AddCollaborator(user, permission string) error
	SecretNames(org bool) ([]string, error)
	Variables(org bool) (map[string]string, error)
	SetVariable(name, value string, exists bool) error
	BranchProtected(branch string) (bool, error)
	ProtectBranch(branch string, users []string) error
	FileContent(branch, path string) (content, sha string, err error)
	CommitFiles(base, branch, message string, files map[string]string) (bool, error)
}
```

Errors keep today's sentinels: `forge.ErrNotFound`, `forge.ErrForbidden`, `forge.ErrBlocked`, used with `errors.Is`. Adapters never return HTTP details through them.

### Configuration

| Variable | Fallback | Meaning |
|---|---|---|
| `FORGE_KIND` | `gitea` | `gitea` or `github` |
| `FORGE_URL` | `GITEA_URL` | The platform's URL; for GitHub, `https://github.com` or a GitHub Enterprise URL |
| `FORGE_TOKEN` | `GITEA_TOKEN` | The bot's (or, for `onboard`, the operator's) token. Never passed to agents |
| `FORGE_REPO` | `GITEA_REPO` | `owner/name` |

Workflow templates set the `FORGE_*` names. Repositories onboarded earlier keep the `GITEA_*` names until their next onboarding run.

## Acceptance criteria

Each one is ticked with its evidence by the iteration that meets it.

- [x] **C1** No package outside `cmd/harness` and `internal/forge/<adapter>` imports an adapter or names a platform. *A test over the module's imports.*
  - Imports half met in iteration 1: `TestOnlyTheCLIImportsAnAdapter` (`internal/forge/imports_test.go`) fails when a package other than `cmd/harness` imports an adapter, or an adapter imports a domain package; both checked by planting such an import. Platform names left: the onboarding templates (`.gitea/`, `GITEA_*`) and the `GITEA_*` reads in `cmd/harness`, for iteration 3.
  - Met in iteration 3 (2026-12-11): onboarding writes to the forge's `CIDir` and the templates set `FORGE_*`; `cmd/harness` reads `forge.ConfigFromEnv` and builds every client in `cmd/harness/forge.go`. `TestNoPlatformIsNamedInTheDomain` fails when a code string, an onboarding template or an agent prompt outside the port names a platform (checked by planting `https://github.com/…`, `.gitea/…` and a `GITEA_URL` template line). Allowed, with the reason in the test: `gitops.ProtectedPrefixes`, which lists every platform's CI directory, the Actions `github.*` context both platforms speak, and the `refine-ticket` skill, a local helper that works through the Gitea MCP tools (not the engine).
- [ ] **C2** Gitea repositories behave as before: `make check` passes at every iteration, and after the release, a ticket on `ai-harness` and one on `homelab/cqrs` move through a status with their agents running. *CI; live tickets.*
- [x] **C3** The conformance suite passes on the memory adapter in CI, and on scratch repositories of our Gitea and of GitHub with `HARNESS_FORGE_IT=1`. *CI; the opt-in runs' output.*
  - GitHub as a GitHub App met in iteration 7a (2026-12-11): the same run with `FORGE_IT_APP_ID` and `FORGE_IT_APP_KEY_FILE`, the App installed on the scratch repository with Contents, Issues and Pull requests (read and write), passes every check. Its first runs failed before any check: GitHub wants the JWT's issuer as a number (fixed), and the App's name had been passed for its App ID, which the adapter now refuses up front.
  - GitHub met in iteration 6 (2026-12-11): `make test-forge-it` with `FORGE_IT_KIND=github` on the scratch repository `davidterranova/ai-harness-scratch` passes every check (boards skipped, G7). The first run failed `issues`: GitHub's issue list trails writes, see G13.
  - Rerun green in iteration 5 (2026-12-11) with the `parts` and `platform` checks, after the blocker-order fix.
  - Memory and Gitea met in iteration 2 (2026-12-11): `TestMemoryConformance` runs in CI. `make test-forge-it` against the scratch repository `davidterranova/forge-scratch` passes all 11 checks. Its first run failed `blocked issues`: Gitea 28.4 answers a duplicate dependency with a 500, not the 409 the adapter expected, so a rerun of `/ai approve` after a half-failed split would fail on `main` too. Fixed in the same PR (`fix(forge/gitea)`). GitHub pending (iteration 6).
- [x] **C4** On GitHub, the harness's own label writes keep at most one label per exclusive scope, and a reader never sees two. *Conformance test; live ticket.*
  - Met live in iteration 8 (2026-12-12): on `davidterranova/ai-harness-scratch#44` (C7), the 28 label events of the ticket's timeline, replayed in order, never leave two labels of the `status`, `workflow` or `ai` scope on it. Its status went refinement → todo → architecture → todo → in-progress → in-review → done.
  - Met from the suite in iteration 6 (2026-12-11): the live `exclusive labels` and `label events` checks pass on GitHub, the adapter writing the whole set in one `PUT` (Q1); `TestAddIssueLabelsWritesTheWholeSetOnce` pins the request, and fails with exclusivity disabled. A live ticket goes through it in iteration 8.
- [ ] **C5** On a platform without boards, tickets move through their workflow as on Gitea, and a person's change to a `status/*` label, including one that leaves two of them on the ticket, is reverted to the last accepted status (#98). *Unit tests on the memory adapter without boards; live GitHub ticket.*
  - Unit tests met in iteration 4 (2026-12-11): `TestWithoutBoardsTheLabelsCarryTheWorkflow` (a new ticket, the engine's move, a person's change that leaves two status labels, a reconcile, no board created) and `TestWithoutBoardsAStrayStatusFallsBackOnTheHistory` (checked to fail with the history fallback disabled); the conformance suite runs on a memory forge without boards (`TestMemoryConformanceWithoutBoards`), and onboarding reports "no boards on this platform". Live GitHub ticket pending (iteration 8).
- [x] **C6** `harness onboard` prepares a GitHub repository in one command and opens one pull request with `.github/workflows/` and `.ai-harness/project.yaml`; merging it switches the harness on. *Live run.*
  - Met in iteration 7b (2026-12-11), live on `davidterranova/ai-harness-scratch`: `harness onboard` with the operator's token and the App's `--app-id` and `--app-key-file` found the App installed (bot access `ok`), the three secrets, set `HARNESS_BOT_LOGIN` to `ai-harness-cbx95[bot]`, `HARNESS_ALLOWED_USERS` and `AI_BOT_APP_ID`, created the labels (no boards), reported branch protection `unavailable` (a private repository of a free personal account has no rulesets), and opened one pull request, #42, with `.github/workflows/harness.yaml`, `agents.yaml`, `.github/ISSUE_TEMPLATE/feature.md` and `.ai-harness/project.yaml`. Merging it switched the harness on: the first `harness` run was triggered and queued for a `harness-sync` runner. That the jobs run is iteration 8's, with the runners (C7).
  - The first dry runs found that GitHub refuses even to read a branch's rules on such a plan; onboarding now reports it as `unavailable` instead of stopping.
- [x] **C7** A feature ticket on a GitHub repository goes from Todo to Done with its code, branch and pull request on GitHub, implemented and reviewed by the agents and merged by a human. *Live ticket.*
  - Met in iteration 8 (2026-12-12), on the MacBook runners (G17) and the `:main` image: `davidterranova/ai-harness-scratch#44`, a Go network scanner, went through refinement (twelve questions answered), `/ai approve`, `/ai design` (three options, O-2 chosen in a comment), `/ai approve`, `/ai start`. The implementer opened #45 on `ai/44-…` (+1793 lines, 20 files), and the reviewer found no blocking issue. David merged it, and the ticket closed as `status/done`. Every run of the ticket succeeded or was skipped. The cancelled ones were superseded by a newer run of the same concurrency group.
  - Caveat: the repository was empty when it was onboarded (no `go.mod`), so `--toolchain auto` chose `base`, which has no Go, and `checks:` stayed empty. The implementer said so, and the reviewer had no Go either. Built afterwards outside the harness, the merged code passes `go vet`, cross-builds for Linux, macOS and Windows, and passes `go test -race`. This is onboarding's documented behaviour (`docs/onboarding.md`), not a GitHub gap. The repository moves to `--toolchain go` with checks at its `v0.10.0` upgrade.
- [ ] **C8** Repositories onboarded with `GITEA_*` variables keep working without re-onboarding. *Unit test of the configuration fallback; `homelab/cqrs` after the release.*
  - Unit test met in iteration 3: `TestConfigFromEnv` (`GITEA_*` only, `FORGE_*` only, `FORGE_*` winning per variable, an unknown kind) and `TestAgentsNeverGetThePlatformToken` (both token names stripped). Live check pending the release: `ai-harness` and `homelab/cqrs` still set `GITEA_*` in their workflows.
- [ ] **C9** `docs/onboarding.md`, `docs/usage.md` and `README.md` describe GitHub repositories, and how they differ from Gitea ones. *The docs change.*
- [ ] **C10** No domain package writes or parses the `split-from` marker. A ticket split on Gitea before the change still closes when its last part closes. On GitHub, `/ai approve` creates the parts of a split as sub-issues of the ticket. *Conformance tests for `Parts`; a unit test on a part that carries the marker from before; a live GitHub ticket.*
  - Domain half met in iteration 5 (2026-12-11): `TestOnlyTheGiteaAdapterKnowsTheSplitMarker` fails when a Go file outside `forge/gitea`, tests included, names the marker (checked by planting one). `TestCreatePartWritesTheBodyDispatchWrote` pins the body byte for byte against the format `dispatch` wrote, and `TestPartsAreFoundByTheirMarker` finds old-format parts, closed ones too, from either side; `PartsDone` goes through `PartOf`, so an earlier part closes its parent as before. The conformance suite has a `parts` check, green against `davidterranova/forge-scratch` with `make test-forge-it`. That run first failed `blocked issues`: Gitea does not keep the order dependencies were added in (two in the same second came back swapped), so `ListBlockedBy` now returns blockers by number on every platform; nothing relied on the order. GitHub sub-issues pending (iteration 6, live in 8).

## Iterations

Each one is one PR into `main` (D12) that meets the full bar: tests, `make check`, docs. Iterations 1 to 5 change no behaviour on Gitea (G4).

| # | What | Files | Depends on | Done when |
|---|---|---|---|---|
| 1 | The port's shape | `internal/tracker` → `internal/forge` (and `forge/gitea`), role interfaces, consumers on the roles they use, `forge/forgetest` run on the memory adapter, an imports test | — | Nothing but `cmd/harness` imports `forge/gitea`; boardsync, dispatch, onboard and digest name the roles they use; the conformance suite covers today's contract on memory; `make check` passes. The imports half of C1 is checked by a test |
| 2 | Platform-neutral types | `forge` (labels by name, `EnsureLabel`, exclusive scopes from the domain, boards keyed by issue number with string ids, no `Issue.ID`), both adapters, `boardsync`, `dispatch`, `digest`, tests | 1 | The domain names no label, board or column by numeric id; `SetLabelExclusive` and `SetLabelDescription` are gone; the conformance suite passes on memory and, with `HARNESS_FORGE_IT=1`, on a scratch Gitea repository |
| 3 | Platform and factory | `forge.Platform`, `forge.ConfigFromEnv` and the factory in `cmd/harness` (G10), `FORGE_*` with `GITEA_*` fallback, `cmd/harness` (run URL, commit email, clone), onboarding templates by `CIDir` | 2 | `cmd/harness` builds every client through its factory; C8's unit test passes; no platform is named outside `cmd/harness` and the adapters, and C1 is ticked |
| 4 | Boards optional | `Forge.Boards` optional (G7); `boardsync` places no card without boards, and `resolveState` falls back on the history instead of the card; the unreachable `checkTransition` removed; tests on a memory adapter without boards | 2 | C5 passes on the memory adapter without boards, and Gitea repositories keep their boards |
| 5 | Parts role | `forge.Parts` (G8); the Gitea adapter writes and reads the `split-from` marker, the memory adapter keeps the link natively (G12); `dispatch` (`createParts`, `partsOf`, `PartsDone.AfterClose`) on `CreatePart`, `ListParts` and `PartOf`; `forgetest` cases for parts | 1 | The domain half of C10: no domain package names the marker, a part split before the change still closes its parent, and the conformance suite covers `Parts` on memory and, with `HARNESS_FORGE_IT=1`, on a scratch Gitea repository |
| 6 | GitHub adapter | `internal/forge/github` (REST), exclusivity as settled in Q1, blocked issues as settled in Q5, parts as native sub-issues as settled in Q6, no boards, `httptest` tests | 3, 4, 5 | The conformance suite passes on GitHub with `HARNESS_FORGE_IT=1`; C4 is ticked from the suite |
| 7a | GitHub App authentication | `forge.Config` (`AppID`, `AppKey`), the GitHub adapter's App auth (JWT, installation, token renewal, `<slug>[bot]` login and commit e-mail), `Access.GitCredentials`, `gitops` taking credentials from the forge, `harness clone`, `TokenVars` with `FORGE_APP_KEY` (G14) | 6 | Unit tests for the JWT, the token's renewal and the credentials; with an App created and installed on the scratch repository, the conformance suite passes on GitHub authenticated as the App |
| 7b | GitHub onboarding | `Admin` on GitHub (variables, secret check, ruleset protection where the plan allows it, App installation check), `.github/` templates (App settings, `harness clone`, the registry token, G15), `docs/onboarding.md` | 7a | C6 from a live run |
| 8 | Run it on GitHub and release | runners on the MacBook (G17, `local-k3s` #234), the scratch repository upgraded to `:main` and checked live first, the release `v0.10.0` (`internal/version`, the image), `davidterranova/ai-harness-scratch` moved off `v0.9.0` (onboarded before the guard below; `harness upgrade --image-tag v0.10.0`), a GitHub repository dogfooded, docs | 7b | C2, C4, C7, C9 and C10 ticked live; every criterion ticked or waived by David |

Later, if a board on GitHub is missed: Projects v2 boards in the GitHub adapter (GraphQL), behind the same optional `Boards` role.

## Status

| # | What | Branch | Status | PR |
|---|---|---|---|---|
| 0 | This plan | `docs/forges-plan` | in review | |
| 1 | The port's shape | `feat/forges-1-port` | done | #103 |
| 2 | Platform-neutral types | `feat/forges-2-neutral-types` | done | #104 |
| 3 | Platform and factory | `feat/forges-3-platform` | done | #105 |
| 4 | Boards optional | `feat/forges-4-boards-optional` | done | #107 |
| 5 | Parts role | `feat/forges-5-parts` | done | #113 |
| 6 | GitHub adapter | `feat/forges-6-github` | done | #118 |
| 7a | GitHub App authentication | `feat/forges-7a-app-auth` | done | #120 |
| 7b | GitHub onboarding | `feat/forges-7b-github-onboarding` | done | #122 |
| 8 | Run it on GitHub and release | `feat/forges-8-github-runners`, `chore/release-v0.10.0` | in progress: `v0.10.0` released 2026-12-13 | |

## Branch rules

- An iteration branches from `main` as `feat/forges-<n>-<topic>` (or from the previous iteration while that one is in review), and its first commit sets its Status row to `in progress` with the branch name. Check this table and the open pull requests first.
- Its pull request targets `main` (D12) and updates this plan, ticking criteria with evidence, in the same change.
- Iterations are done in a Claude Code session, not as harness tickets: the harness's agents would be refactoring the engine they run on.
- A human merges every pull request.
