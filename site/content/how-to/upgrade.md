---
weight: 80
params:
  group: How-tos
---
# Upgrade

From the release your repository runs to a newer one, with one pull request.

## Before you start

- Your repository is onboarded, [on GitHub](onboard-github.md) or [on Gitea](onboard-gitea.md).
- Releases are downloaded from the project's Gitea server. If it is down, the install fails; try again later. The [releases page]({{% param releases %}}) shows what is available.
- On GitHub, the bot's App has the **Workflows** permission. Without it, the bot cannot propose an upgrade.

{{< gitea >}}
the `AI_BOT_TOKEN` you stored at onboarding is enough.
{{< /gitea >}}

## 1. Find the bot's pull request

Every half hour, the repository looks for a newer release, and the bot opens a pull request for it. When the upgrade is refused, for example because an open ticket uses a workflow version the release drops, the bot opens an issue that says what to do.

To look now, run the `harness-upgrade` workflow from the **Actions** tab.

## 2. Read the release notes

The pull request links the [release notes](../../../docs/releases.md) of each release it brings. Do what a note marked `required` asks. The upgrade overwrites hand edits of the generated workflow files: restore what you need in the pull request.

## 3. Merge or decline

Merge the pull request to upgrade. Close it to decline that release: the next one is proposed all the same. Tickets already open keep the workflow version they started with.

## 4. Let the bot merge, if you want

In `.ai-harness/project.yaml`:

```yaml
upgrades: auto
```

The bot then merges its own upgrade when CI passed and no release note asks for a person. It needs the right to merge into your default branch: add the App to the bypass list of the branch's ruleset, for pull requests only. Read [what you give up](../../../docs/onboarding.md#let-the-bot-merge) first.

{{< gitea >}}
add `ai-bot` to the merge whitelist of the branch's protection rule, not to its push whitelist.
{{< /gitea >}}

## 5. Or upgrade by hand

Install the release you want to move to, and run the two lines it prints:

```sh
curl -fsSLO {{< param releases >}}/download/{{< release >}}/install.sh
sh install.sh {{< release >}}
```

Then open the pull request with your own token, the one you onboarded with or a new one:

```sh
export FORGE_KIND=github FORGE_URL=https://github.com FORGE_TOKEN=<your token>
harness upgrade --dry-run owner/repo
harness upgrade owner/repo
```

{{< gitea >}}
leave out `FORGE_KIND`, and set `FORGE_URL` to the address of your instance.
{{< /gitea >}}

## More detail

- [Upgrade pull requests](../../../docs/onboarding.md#upgrade-pull-requests), and how to turn them off
- [Let the bot merge](../../../docs/onboarding.md#let-the-bot-merge): its conditions, and a minimum age for releases
- [Upgrading by hand](../../../docs/onboarding.md#by-hand): the flags, and what stops an upgrade
- [Workflow versions](../../../docs/usage/other-workflows.md#workflow-versions)
