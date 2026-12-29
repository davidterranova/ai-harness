# Onboarded repositories propose their own upgrades

Status: accepted and built 2026-12-27. The live check on the scratch repositories remains (last acceptance line): it needs a published release that holds the job, and a newer one to propose.

## Why

A repository installs the release written in its workflow files, and only a person running `harness upgrade` changes it. So repositories fall behind without anyone noticing. Each repository should look for a newer release by itself and open the upgrade pull request; its owner reads it and decides.

## How it works

1. A third generated workflow, `harness-upgrade.yaml`, runs every half hour (U11) and by hand, on the `runners.sync` runner. No agent and no Claude credential.
2. The installed harness asks the release host for the newest release, or for the newest one old enough (U10). When it is not newer than the installed one, the job ends.
3. The job installs the newest release and runs its `harness upgrade` on the repository, with the bot's token. It has to be the new release's binary: the files are rendered from the templates it holds.
4. The bot opens the usual pull request, `harness/upgrade-<tag>`, with the changes, the workflow versions and the release notes to apply. Nobody but the owner merges it, unless the repository sets `upgrades: auto` (U9).

The diagram shows what a run does with the open proposal. It leaves out the refusals of U7 that end a run before there is one, and the comment that states a reason, once for each head.

```mermaid
flowchart TD
  A[Find or open the proposal] --> B{The bot's own commit?}
  B -- no --> R[Blocked: state the reason]
  B -- yes --> C{What the release renders?}
  C -- no --> M[Make it again: U8]
  C -- yes --> D{Conflict check}
  D -- real conflict --> M
  D -- not finished or unconfirmed --> W[Wait: job log only]
  D -- clean --> P{upgrades: auto?}
  P -- no --> E[Wait for the owner]
  P -- yes --> N{Notes and hand edits allow it?}
  N -- no --> R
  N -- yes --> I{CI}
  I -- not finished --> W
  I -- failed, absent or unreadable --> R
  I -- success --> G[Merge, naming the head]
  G -- head moved --> W
  G -- refused --> S[Blocked: reason and issue]
```

## Decisions

| # | Decision | Why |
|---|---|---|
| U1 | **Each repository checks for itself.** ai-harness gets no list of repositories. | N1 and N2 of [no-registry.md](no-registry.md). It works for any adopter. |
| U2 | **The bot only proposes.** It gets no merge right. Amended 2026-12-29 (#677): that is the default; an owner may let it merge (U9). | The owner decides. |
| U3 | **A closed pull request is a "no" to that release.** It is not opened again; the next release is proposed. | Otherwise the refusal comes back at every run. Today a rerun of `harness upgrade` does open it again; by hand, that stays. |
| U4 | **One open proposal at a time.** A newer release opens its own pull request, then closes the older one with a comment that links the new one. The old branch is kept. | The owner sees one choice, and loses no edit made on the old branch. |
| U5 | **`upgrades: off` in `project.yaml` stops the proposals**; the default is `propose`. The installed release then stays the one in the workflow files, which is the pin. The job stays and ends at once, so the setting works without rendering the files again. | No second place that names a version and can disagree with the first. |
| U6 | **D13 gets a named exception.** The bot may push workflow files rendered by a published release to an upgrade branch. An agent's change under `.gitea/` or `.github/` still needs `/ai apply-ci`. | The content comes from the release, not from an agent or a ticket. |
| U7 | **A refused upgrade opens one issue per cause** (#674), labelled `harness/ignore`, and the job succeeds. An open issue is kept and updated; a closed one is not reopened, but a new one is opened while the cause remains. By hand, a refusal still fails the command. | Nobody reads a failed job. The cause outlives a release, so the issue's key names no version. |
| U8 | **A stale proposal is made again** (#675): when it really conflicts with the default branch, or no longer holds what the release renders. The bot comments, closes it, deletes the branch and opens a new one. Such a closed pull request is no "no" (U3), nor is one that U4 closed. A branch whose head is not the commit the bot recorded in the description is left alone, also once its pull request is closed. When the bot could not close a proposal, it takes its marker back, so that a person's close is a "no" again. | An old proposal cannot be merged, or would bring settings the owner has changed since. A person's work is never lost. |
| U9 | **`upgrades: auto` lets the bot merge its own proposal** (#677), when its content is proven, no release it brings has a `required` note, CI succeeded on its head, and no generated file was edited by hand. The merge names the head it checked. Otherwise a comment says why, once for each reason and head, and a merge that a setting refuses opens an issue (U7). The engine never changes the branch protection: the owner grants the right ([onboarding](../onboarding.md#let-the-bot-merge)). | A release that asks for nothing needs no person. What it gives up: the release reaches the repository, with its secrets, with no person's review there; and a bot allowed to merge can, through its token, merge any pull request. |
| U10 | **`upgrades_min_age` makes `auto` wait** (#678): a duration such as `6h`, 0 by default, with no effect under `propose`. The target is the newest release published at least that long ago, read from the release list of the host's API. With no list or no dates, the job fails. An open proposal to a younger release waits, and none is opened beside it. | A bad release can be withdrawn before it spreads. Taking the newest one old enough keeps the repository moving when releases come out often. |
| U11 | **The job runs every half hour**, at minutes 7 and 37, in every mode (#678). | A release that asks for nothing arrives within 2 hours: 30 minutes to open, 30 for CI, 30 to see its result. One schedule lets the setting work without rendering the files again. It costs about 1,440 short runs a month. |

## Known limits

- **The new release runs before the owner has read the pull request**, at every run, with the bot's token. Its archive is checked against its checksum file, but both come from the release host. The trust is the one given to that host at onboarding. `upgrades: off` avoids it.
- **An upgrade that is refused** (an open ticket on a removed workflow version, a model alias that is gone) opens no pull request: an issue says what to do (U7). The bot does not close it when the cause is gone.
- **GitHub**: the App needs the **Workflows** permission, as `/ai apply-ci` does. Without it the upgrade is refused, and the issue names the permission.
- **Existing repositories** get the workflow with one last `harness upgrade` by hand.
- **ai-harness** gets no such workflow: it runs the `:main` image.

## Work

- [x] `upgrades: propose | off` in `internal/project`
- [x] the newest release, read from the release host (`HARNESS_DOWNLOAD_URL` and `HARNESS_DOWNLOAD_TOKEN` respected)
- [x] the port: find the closed, unmerged pull request of a branch (Gitea, GitHub, memory, conformance suite)
- [x] `harness new-release` and `harness upgrade --propose`: U3 and U4
- [x] the `harness-upgrade.yaml` template, rendered by `harness onboard` and `harness upgrade` for a release after `v0.15.2`
- [x] D13 amended; `docs/usage.md`, `docs/onboarding.md`, a release note

One pull request.

## Acceptance

- [x] An older repository gets one pull request; a second run the same day changes nothing.
- [x] A closed pull request is not opened again; the next release is proposed.
- [x] With an older proposal open, only the newest stays open.
- [x] `upgrades: off` and an up-to-date repository do nothing, and the job succeeds.
- [ ] Checked live on the Gitea and the GitHub scratch repositories before the release is announced.
