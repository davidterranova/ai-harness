# Plan: adopting the harness without the registry (Inc 10)

Part of [gitea-harness.md](gitea-harness.md), where Inc 10 links here. Asked for on 2026-12-14.

## Why

ai-harness keeps a registry of the repositories it has onboarded: one file per repository, `projects/<owner>__<repo>.yaml`, written by `harness onboard` and `harness upgrade` and opened as a second pull request by `/onboard apply`. Every onboarding and every upgrade therefore ends with a commit or a pull request in ai-harness. That makes ai-harness a gate for whoever adopts it: a team that wants to use the harness on its own repositories has to go through this repository, or fork it.

The registry is not the source of truth for anything. A repository's state lives in the repository: `.ai-harness/project.yaml` holds its settings and enabled workflows, and its two workflow files pin the image. The registry only gives four commands a list of repository names:

| Reader or writer | What it does with the registry |
|---|---|
| `harness digest` | posts one weekly issue in ai-harness covering every registered repository |
| `harness upgrade --all` | upgrades every registered repository |
| `harness workflows --base` (ai-harness CI) | blocks removing a workflow version while an open ticket in any registered repository is pinned to it (D10) |
| `harness onboard`, `harness upgrade`, `/onboard apply` | write or update the file, or open the pull request that does |

The goal: ai-harness is a tool other repositories use, as with any versioned dependency. Onboarding and upgrading a repository change that repository only, and nothing in ai-harness records who uses it.

## Decisions (taken with David on 2026-12-14)

| # | Decision | Why |
|---|---|---|
| N1 | **ai-harness keeps no record of the repositories that use it.** (Amended below, #840.) `projects/` is deleted, and no command writes to ai-harness on behalf of a target repository. Onboarding opens one pull request, in the target. | Adopting the harness must not need anything from its maintainers. The repository already holds everything the registry repeated. |
| N2 | **The fleet commands go; every command works on one repository.** (Amended below, #840.) `harness upgrade --all` is removed. `harness digest` and `harness workflows` cover the repository they run in (`FORGE_REPO`). | Without a list, "every repository" has no meaning. Rejected alternatives: discovering repositories through the bot's access (a new port role on two platforms for two convenience commands), and a registry kept by each operator elsewhere (the same list, moved). |
| N3 | **The D10 check moves from removal time to upgrade time.** A published version is still never edited. A version may be removed in a release, which says so in [releases.md](../releases.md). `harness upgrade` refuses to move a repository to a release whose catalog lacks a version an open ticket there is pinned to, lists those tickets, and says how to clear them. ai-harness CI still runs `harness workflows --base`, for ai-harness's own tickets. | The catalog ships inside the pinned image, so removing a version from ai-harness affects a repository only when it upgrades. The check belongs where the repository and its tickets are, and it then protects every adopter, not only the repositories one bot can read. Today a ticket pinned to a missing version gets the note "does not exist in the harness catalog" at the next reconcile and stops moving. |
| N4 | **`/onboard` requests stay in ai-harness, without the registry pull request.** | They are a service of the people who operate this instance and its bot, not a record of adopters. Anyone else uses `harness onboard` by hand. |

**N1 and N2 amended 2027-01-02 (#840).** The operator of ai-harness may list repositories for the weekly retro to learn from, in the Actions variable `HARNESS_LEARN_REPOS`. This departs from N1 (no record of the repositories that use ai-harness) and from N2 (every command works on one repository, and no list kept by each operator elsewhere) within three limits:

- **Opt-in.** Without the variable, nothing changes. No command adds a repository to the list, and adopting the harness still asks nothing of ai-harness.
- **Kept outside git.** The list is never committed: no file of ai-harness names a repository of it.
- **For learning only.** `harness digest` reads the failed and deferred runs, the `PROBLEM:` lines and the `/ai fix` comments of each listed repository for the retro, and writes nothing there. The digest itself still covers the repository it runs in, and no other command reads the list.

D10 changes accordingly (iteration 3): "A version stays in the catalog as long as any open ticket in any onboarded repo is pinned to it" becomes "Removing a version is a release note, and `harness upgrade` refuses a release that drops a version an open ticket in the repository is pinned to."

## Open questions

- **Q1. A digest for onboarded repositories?** After N2, the weekly digest covers only the repository it runs in, so only ai-harness gets one. Onboarding could generate a `digest.yaml` so each repository posts its own. Default: out of scope; a repository that wants one copies ai-harness's `digest.yaml`.
- **Q2. Upgrading with `--image-tag` other than the engine's version.** The guard checks the catalog of the engine running the upgrade, which matches the default tag. Default: when the tags differ, the report says the check used the engine's catalog and recommends running the engine of the target release.
- **Q3. The existing registry files.** `homelab__cqrs.yaml` and `davidterranova__ai-harness-scratch.yaml` hold the onboarding and upgrade pull request links. Default: delete them; git history keeps them, and each pull request is in its repository.

## Contract

### `harness upgrade`

```
harness upgrade [--image-tag vX.Y.Z] [--toolchain go|base] [--latest-workflows] [--bot ai-bot] [--dry-run] <owner>/<repo>
```

- `--all` and `--registry` are removed. Passing either fails with a message that names the removal and links [releases.md](../releases.md).
- New step `pinned versions`, before anything is committed, also in `--dry-run`. It lists the target's open issues, reads their `workflow/<name>@<version>` labels, and compares them with the catalog of the engine running the upgrade.
  - Every pinned version is in the catalog: `done`, with the versions it found.
  - One is missing: the step `failed`, the upgrade stops before committing (no branch, no pull request), and the error lists each ticket as `<owner>/<repo>#<n> (workflow/<name>@<v>)`. It adds what to do: finish or close them, or move each with `/ai migrate <workflow>@<version>` to a version the new release keeps, then run the upgrade again.
  - The open issues cannot be read: the step `failed`, and the upgrade stops.
- The `registry` step is gone. `Report.Opened`, `Report.Image` and `Report.Enabled` stay only if something else reads them.

### `harness onboard`

- `--registry` is removed and handled like the removed `upgrade` flags. The `registry` step and `Report.Registry` are gone. Nothing is written to the local checkout.

### `/onboard apply`

- The reply has no `### Registry` section. No `onboard/<owner>__<repo>` branch and no pull request in ai-harness. `Publisher`, `GitPublisher` and the registry merge code in `internal/onboardreq` are removed, with their wiring in `cmd/harness/onboard_request.go`.
- A request whose `onboard/*` registry pull request is still open when this ships: that pull request is closed by hand (iteration 3 lists them).

### `harness digest` and `harness workflows`

- `--registry` is removed from both, handled like the others.
- `digest` reports `FORGE_REPO` only. Its issue keeps its format; the table has one row.
- `workflows` lists the pinned tickets of `FORGE_REPO` only. With `--base`, it fails when a removed version still has open tickets there, as today.
- `.gitea/workflows/digest.yaml` loses its "Fetch the registry" step.

## Acceptance criteria

- [x] **AC1** `projects/` does not exist, and no Go code, workflow or doc refers to it or to `--registry`. Verified by `git grep -n -e 'projects/<owner>' -e '--registry\b' -e 'registry file'`, whose only hits are in this plan, in the spike record and in `--registry-user` (the image registry's account, which stays).
- [x] **AC2** `harness onboard` and `/onboard apply` write nothing to ai-harness: no file in the checkout, no branch, no pull request. Verified by tests on the in-memory forge (`internal/onboard`, `internal/onboardreq`) and by one live `/onboard apply` on the scratch repository, whose reply has no Registry section. Tests done in iteration 3. Live run 2026-12-14: ai-harness#167, after the request flow was installed (#166); the apply reply ends with "Merge … to switch the harness on" and has no Registry section, and nothing was committed to ai-harness.
- [x] **AC3** `harness upgrade` refuses when an open ticket is pinned to a version missing from the catalog, lists the tickets, and commits nothing; it proceeds when every pinned version is present, and in `--dry-run` reports the same. Verified by table-driven tests in `internal/upgrade` with the in-memory forge.
- [x] **AC4** `harness upgrade --all`, and `--registry` on any command, fail with a message pointing at [releases.md](../releases.md). Verified by tests in `cmd/harness`.
- [x] **AC5** `harness digest --dry-run` and `harness workflows` cover `FORGE_REPO` only. Verified by tests in `cmd/harness` and `internal/digest`, and by one manual `digest.yaml` run after merge. Tests done in iteration 2. Live run 2026-12-14: `digest.yaml` run 4135 posted #165, with homelab/ai-harness only.
- [x] **AC6** D10 is amended in [gitea-harness.md](gitea-harness.md); [onboarding.md](../onboarding.md) and [usage.md](../usage.md) describe one pull request per onboarding and no registry; [releases.md](../releases.md) has an Unreleased entry for the removed flags and the upgrade check, saying no change is needed in onboarded repositories.
- [x] **AC7** `make check` passes on every iteration branch and on the feature branch before it merges.

## Iterations

| # | What | Files | Depends on | Done when |
|---|---|---|---|---|
| 1 | Upgrade checks pinned versions | `internal/upgrade/upgrade.go` (+ test), `docs/onboarding.md#upgrading`, `docs/usage.md` | — | AC3 |
| 2 | Digest and workflows cover one repository | `cmd/harness/digest.go`, `cmd/harness/workflows.go` (+ tests), `.gitea/workflows/digest.yaml`, `docs/usage.md` | — | AC5; AC4 for these two commands |
| 3 | Nothing writes the registry; delete `projects/` | `cmd/harness/onboard.go`, `cmd/harness/upgrade.go`, `cmd/harness/onboard_request.go`, `internal/onboard`, `internal/upgrade/{all,registry}.go`, `internal/onboardreq/{publisher,registry,service}.go` (+ tests), `projects/`, D10 and the layout in `gitea-harness.md`, `docs/onboarding.md`, `docs/usage.md`, `docs/releases.md` | 1, 2 | AC1, AC2, AC4, AC6 |

Iterations 1 and 2 are independent. Iteration 3 deletes the last reader, so it comes last, and lands only after iteration 1: from then on, the upgrade check is what makes removing a version safe.

## Status

| # | What | Branch | Status | PR |
|---|---|---|---|---|
| 0 | This plan | `feat/no-registry` | done | #157 |
| 1 | Upgrade checks pinned versions | `feat/no-registry-1-upgrade-pinned` | done | #158 |
| 2 | Digest and workflows cover one repository | `feat/no-registry-2-one-repo` | done | #162 |
| 3 | Nothing writes the registry; delete `projects/` | `feat/no-registry-3-remove` | done | #164 |

## Branch rules

- `feat/no-registry` is the feature branch; its draft pull request into `main` follows progress. Each iteration branches from it as `feat/no-registry-<n>-<topic>` and targets it.
- An iteration's first commit sets its Status row to `in progress` with its branch.
- Every iteration meets the bar of [CLAUDE.md](../../CLAUDE.md): tests on the in-memory forge, `make check`, docs in the same change.
- The feature branch merges into `main` once every acceptance criterion is ticked or waived by David.
