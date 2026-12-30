---
weight: 20
params:
  group: Get started
  label: On Gitea
---
# Onboard a Gitea repository

From a repository on Gitea to agents that work its tickets, with one pull request to merge.

## Before you start

- You administer the repository. The commands below call it `owner/repo`, and your instance `https://gitea.example.com`.
- You have a Claude subscription, or an Anthropic API key.
- A bot account named `ai-bot` exists on the instance, with two-factor authentication if the instance enforces it. Onboarding creates no account.
- A Linux runner can run the agents: it has your toolchain and `bubblewrap`, and allows user namespaces. See [Runners](../../../docs/onboarding.md#runners).
- Releases are downloaded from the project's Gitea server. If it is down, the install fails; try again later. The [releases page]({{% param releases %}}) shows what is available.

## 1. Store the secrets

In **Settings › Actions › Secrets** of the repository, or of its organisation to share them, add:

- `AI_BOT_TOKEN`: a token of `ai-bot` with the scopes `write:repository`, `write:issue` and `read:user`.
- `CLAUDE_CODE_OAUTH_TOKEN`: what `claude setup-token` prints, on one line. With an API key, store it as `ANTHROPIC_API_KEY` instead, and add `--claude-auth api_key` to the commands of step 3.

## 2. Install the harness

```sh
curl -fsSLO {{< param releases >}}/download/{{< release >}}/install.sh
sh install.sh {{< release >}}
```

It checks the download, then prints two lines that set `PATH` and `HARNESS_HOME`: run them in your shell. If the server asks you to sign in, [set `HARNESS_DOWNLOAD_TOKEN`](../../../docs/onboarding.md#getting-the-binary).

## 3. Onboard the repository

Onboarding acts with a token of yours that has admin rights on the repository. Look at what would change, then do it:

```sh
export FORGE_URL=https://gitea.example.com FORGE_TOKEN=<your token>
harness onboard --dry-run owner/repo
harness onboard owner/repo
```

- The jobs run on the runner label `ubuntu-latest` by default. For another one, add `--runs-on-agent <label>` and `--runs-on-sync <label>`.
- The checks that every agent's change must pass are those of a Go project by default. For another one, add `--check "<command>"`, once per command.
- To work on bugs too, add `--workflows feature,bug`.
- A step reported as `[todo]` is yours to do. Then run the command again: it is safe to repeat.

## 4. Merge the onboarding pull request

Check two things in it: the `checks` of `.ai-harness/project.yaml`, which must pass on your default branch today, and the `runners`. Then merge: the harness works from that moment.

Onboarding also makes one board per workflow, in the **Projects** tab. Workflows in `.github/workflows` stop running on Gitea once `.gitea/workflows` exists.

Next: [Ship a feature](ship-a-feature.md).

## More detail

- [Before you start](../../../docs/onboarding.md#before-you-start), in the reference
- [Secrets](../../../docs/onboarding.md#secrets)
- [The flags of `harness onboard`](../../../docs/onboarding.md#run-it) and [what it does](../../../docs/onboarding.md#what-it-does)
- [Review and merge the onboarding pull request](../../../docs/onboarding.md#review-and-merge-the-onboarding-pull-request)
- [The sandbox on the agent runner](../../../docs/onboarding.md#the-sandbox-on-the-agent-runner)
