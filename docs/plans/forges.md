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
  - What no longer needs Gitea: since #98, the last status the harness accepted comes from the label timeline, and a person's change to a `status/*` label is reverted from it. A person who adds a second status label in GitHub's UI is therefore handled without a board. `checkTransition` cannot be reached any more (#98).

## Decisions (taken with David on 2026-12-11)

| # | Decision | Why |
|---|---|---|
| G1 | **One port for git platforms, `internal/forge`, replacing `internal/tracker`,** split into role interfaces (issues, comments, labels, pull requests, boards, admin, platform). Consumers depend on the roles they use. Only `cmd/harness` picks an adapter, through `forge.Open`. | The package already covers more than a tracker (pull requests, reviews, branches, repository admin). Small interfaces make it obvious what a second adapter must provide and what each package needs, like `digest.Source` and `digest.Sink` already do. |
| G2 | **The port speaks in platform-neutral terms:** labels by name, boards keyed by issue number with opaque board and column ids, no `Issue.ID`. | GitHub addresses labels by name and Projects v2 items by node id. The domain already reasons in label names and issue numbers. |
| G3 | **Exclusive label scopes are declared by the domain and kept by each adapter.** The domain names the scopes (`status`, `ai`, `workflow`) once; `forge.Open` hands them to the adapter. Gitea maps them to its native exclusive labels; the GitHub adapter keeps them on every write it makes. `SetLabelExclusive` leaves the port. | The contract "at most one label per exclusive scope" already belongs to the port (`tracker.go`). Keeping it there means no domain code changes per platform. |
| G4 | **Gitea behaviour does not change.** Every iteration up to the GitHub adapter is a refactor that leaves Gitea repositories exactly as they are, and `GITEA_*` variables keep working for repositories onboarded before the change. | `ai-harness` and `homelab/cqrs` run on every merge (D12); an onboarded repository must not need re-onboarding. |
| G5 | **Code, issues, pull requests and the board stay on one platform per repository.** No split such as tickets on Gitea and code on GitHub. | `forge` treats issues, pull requests, reviews and branches as one repository, and the review loop runs on `pull_request_review` events of that repository (D1). |
| G6 | **One conformance suite for every adapter,** `internal/forge/forgetest`. It runs on the in-memory adapter in CI, and on a scratch repository of a real Gitea or GitHub when asked (`HARNESS_FORGE_IT=1`), like the real-CLI tests. | The domain's tests run on the memory adapter, so they are only as good as its likeness to the real platforms. The suite pins the contract the domain relies on (exclusivity, timeline order, pull requests kept out of issue lists, a blocked issue that cannot close, not-found errors) and checks each adapter against it. |
| G7 | **Boards only display state.** The label timeline is the record of the last accepted status (#98), so `Boards` is an optional role: a repository without boards works the same, minus the board view. | GitHub's boards (Projects v2) are organisation-level and GraphQL-only; requiring them would put the hardest part of the GitHub adapter on the critical path for a view. |

## Open questions

Each must be settled before the iteration that needs it.

- **Q1 (iteration 5).** How the GitHub adapter keeps a scope exclusive. Recommended: read the issue's labels, drop the others of the scope, and write the whole set in one `PUT /repos/{repo}/issues/{n}/labels`. Readers never see two labels of a scope. The cost: a label a human changes in the instant between the read and the write is lost. The alternative, add then remove, never loses a label, but for a moment the ticket has two `status/*` labels, and a concurrent run may resolve the old one and remove the new.
- ~~**Q2.** Where the "last accepted state" comes from when a repository has no board.~~ From the label timeline, already on `main` since #98 (2026-12-11); see G7.
- **Q5 (iteration 5).** How the GitHub adapter keeps `CloseIssue`'s contract. GitHub has "blocked by" dependencies, but unlike Gitea it does not refuse to close a blocked issue. Recommended: the adapter lists the open blockers first and returns `ErrBlocked`, as Gitea does.
- **Q3 (iteration 6).** The bot's identity on GitHub. Recommended: a GitHub App, with short-lived installation tokens and fine-grained permissions, over a machine user with a personal token. Either way the harness writes with that token, never with `GITHUB_TOKEN`, whose events start no workflows.
- **Q4 (iteration 7).** Where GitHub jobs run, and where they pull the image from. Self-hosted runners in local-k3s (actions-runner-controller, outbound connections only) against GitHub-hosted runners, whose agent runs (up to 55 min) cost minutes; the Gitea registry, if reachable from the runners, against ghcr.io.

## How it works (target)

```
 cmd/harness ── forge.Open(cfg) ──▶ forge.Forge ◀── gitea adapter   (forge/gitea)
      │                                  ▲     ◀── github adapter  (forge/github)
      ▼                                  │     ◀── memory adapter  (forge/memory.go, tests)
 dispatch, boardsync, onboard, digest ───┘
   each depends on the roles it uses (Issues, Labels, PullRequests, …)
```

`forge.Open` reads the platform kind, URL, token and repository from the environment (`FORGE_*`, falling back to `GITEA_*`), and the exclusive scopes from the domain. Nothing outside `cmd/harness` and the adapters names a platform.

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
	ListBlockedBy(number int64) ([]int64, error)       // in the order they were added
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
	EnsureLabel(LabelSpec) (Label, error)               // create, or update colour and description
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

// Platform holds what is not an API call.
type Platform interface {
	Kind() string                    // "gitea", "github"
	Repo() string                    // owner/name
	CloneURL() string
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

- [ ] **C1** No package outside `cmd/harness` and `internal/forge/<adapter>` imports an adapter or names a platform. *A test over the module's imports.*
  - Imports half met in iteration 1: `TestOnlyTheCLIImportsAnAdapter` (`internal/forge/imports_test.go`) fails when a package other than `cmd/harness` imports an adapter, or an adapter imports a domain package; both checked by planting such an import. Platform names left: the onboarding templates (`.gitea/`, `GITEA_*`) and the `GITEA_*` reads in `cmd/harness`, for iteration 3.
- [ ] **C2** Gitea repositories behave as before: `make check` passes at every iteration, and after the release, a ticket on `ai-harness` and one on `homelab/cqrs` move through a status with their agents running. *CI; live tickets.*
- [ ] **C3** The conformance suite passes on the memory adapter in CI, and on scratch repositories of our Gitea and of GitHub with `HARNESS_FORGE_IT=1`. *CI; the opt-in runs' output.*
- [ ] **C4** On GitHub, the harness's own label writes keep at most one label per exclusive scope, and a reader never sees two. *Conformance test; live ticket.*
- [ ] **C5** On a platform without boards, tickets move through their workflow as on Gitea, and a person's change to a `status/*` label, including one that leaves two of them on the ticket, is reverted to the last accepted status (#98). *Unit tests on the memory adapter without boards; live GitHub ticket.*
- [ ] **C6** `harness onboard` prepares a GitHub repository in one command and opens one pull request with `.github/workflows/` and `.ai-harness/project.yaml`; merging it switches the harness on. *Live run.*
- [ ] **C7** A feature ticket on a GitHub repository goes from Todo to Done with its code, branch and pull request on GitHub, implemented and reviewed by the agents and merged by a human. *Live ticket.*
- [ ] **C8** Repositories onboarded with `GITEA_*` variables keep working without re-onboarding. *Unit test of the configuration fallback; `homelab/cqrs` after the release.*
- [ ] **C9** `docs/onboarding.md`, `docs/usage.md` and `README.md` describe GitHub repositories, and how they differ from Gitea ones. *The docs change.*

## Iterations

Each one is one PR into `main` (D12) that meets the full bar: tests, `make check`, docs. Iterations 1 to 4 change no behaviour on Gitea (G4).

| # | What | Files | Depends on | Done when |
|---|---|---|---|---|
| 1 | The port's shape | `internal/tracker` → `internal/forge` (and `forge/gitea`), role interfaces, consumers on the roles they use, `forge/forgetest` run on the memory adapter, an imports test | — | Nothing but `cmd/harness` imports `forge/gitea`; boardsync, dispatch, onboard and digest name the roles they use; the conformance suite covers today's contract on memory; `make check` passes. The imports half of C1 is checked by a test |
| 2 | Platform-neutral types | `forge` (labels by name, `EnsureLabel`, exclusive scopes from the domain, boards keyed by issue number with string ids, no `Issue.ID`), both adapters, `boardsync`, `dispatch`, `digest`, tests | 1 | The domain names no label, board or column by numeric id; `SetLabelExclusive` and `SetLabelDescription` are gone; the conformance suite passes on memory and, with `HARNESS_FORGE_IT=1`, on a scratch Gitea repository |
| 3 | Platform and factory | `forge.Platform`, `forge.Open`, `FORGE_*` with `GITEA_*` fallback, `cmd/harness` (run URL, commit email, clone), onboarding templates by `CIDir` | 2 | `cmd/harness` builds every client through `forge.Open`; C8's unit test passes; no platform is named outside `cmd/harness` and the adapters, and C1 is ticked |
| 4 | Boards optional | `Forge.Boards` optional (G7); `boardsync` places no card without boards, and `resolveState` falls back on the history instead of the card; the unreachable `checkTransition` removed; tests on a memory adapter without boards | 2 | C5 passes on the memory adapter without boards, and Gitea repositories keep their boards |
| 5 | GitHub adapter | `internal/forge/github` (REST), exclusivity as settled in Q1, blocked issues as settled in Q5, no boards, `httptest` tests | 3, 4 | The conformance suite passes on GitHub with `HARNESS_FORGE_IT=1`; C4 is ticked from the suite |
| 6 | GitHub onboarding | `Admin` on GitHub, `.github/` templates, bot identity (Q3), `docs/onboarding.md` | 5 | C6 from a live run |
| 7 | Run it on GitHub and release | runners and image (Q4), a GitHub repository onboarded and dogfooded, docs, release | 6 | C2, C4, C7 and C9 ticked live; every criterion ticked or waived by David |

Later, if a board on GitHub is missed: Projects v2 boards in the GitHub adapter (GraphQL), behind the same optional `Boards` role.

## Status

| # | What | Branch | Status | PR |
|---|---|---|---|---|
| 0 | This plan | `docs/forges-plan` | in review | |
| 1 | The port's shape | `feat/forges-1-port` | in progress | |
| 2 | Platform-neutral types | | todo | |
| 3 | Platform and factory | | todo | |
| 4 | Boards optional | | todo | |
| 5 | GitHub adapter | | todo | |
| 6 | GitHub onboarding | | todo | |
| 7 | Run it on GitHub and release | | todo | |

## Branch rules

- An iteration branches from `main` as `feat/forges-<n>-<topic>` (or from the previous iteration while that one is in review), and its first commit sets its Status row to `in progress` with the branch name. Check this table and the open pull requests first.
- Its pull request targets `main` (D12) and updates this plan, ticking criteria with evidence, in the same change.
- Iterations are done in a Claude Code session, not as harness tickets: the harness's agents would be refactoring the engine they run on.
- A human merges every pull request.
