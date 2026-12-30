---
weight: 10
params:
  group: Get started
  label: On GitHub
---
# Onboard a GitHub repository

From a repository on GitHub to agents that work its tickets, with one pull request to merge.

## Before you start

- You administer the repository. The commands below call it `owner/repo`.
- You have a Claude subscription, or an Anthropic API key.
- The [GitHub CLI](https://cli.github.com/) is installed and logged in (`gh auth login`).
- The agents run on GitHub-hosted runners by default (`ubuntu-latest`). To use your own, read [Runners](../../../docs/onboarding.md#runners) first.
- Releases are downloaded from the project's Gitea server. If it is down, the install fails; try again later. The [releases page]({{% param releases %}}) shows what is available.

## 1. Create the bot, a GitHub App

In **Settings › Developer settings › GitHub Apps › New GitHub App**:

- Name it, for example `ai-harness`, give any homepage URL, and untick **Active** under **Webhook**.
- Give it these repository permissions: **Contents**, **Issues** and **Pull requests** read and write, and **Actions** read.
- Add **Workflows** read and write if the bot may propose upgrades and apply the CI changes you accept. It is optional, and [has a trade-off](../../../docs/onboarding.md#tokens-and-secrets-on-github).

Then, on the App's page, note the **App ID**, generate a private key, and use **Install App** to install it on your repository.

## 2. Store the secrets

The first command stores the App's private key. The next two create a token of your Claude subscription and store it:

```sh
gh secret set AI_BOT_APP_KEY --repo owner/repo < my-app.private-key.pem
claude setup-token
gh secret set CLAUDE_CODE_OAUTH_TOKEN --repo owner/repo
```

With an API key, store it as `ANTHROPIC_API_KEY` instead of the last two commands, and add `--claude-auth api_key` to the commands of step 5.

## 3. Create your own token

Onboarding acts with a token of yours, which stays in your shell. Create a fine-grained token for this repository, with a short expiry and [the permissions listed for `FORGE_TOKEN`](../../../docs/onboarding.md#tokens-and-secrets-on-github).

## 4. Install the harness

```sh
curl -fsSLO {{< param releases >}}/download/{{< release >}}/install.sh
sh install.sh {{< release >}}
```

It checks the download, then prints two lines that set `PATH` and `HARNESS_HOME`: run them in your shell. If the server asks you to sign in, [set `HARNESS_DOWNLOAD_TOKEN`](../../../docs/onboarding.md#getting-the-binary).

## 5. Onboard the repository

Look at what would change, then do it. `1234567` stands for your App ID:

```sh
export FORGE_KIND=github FORGE_URL=https://github.com FORGE_TOKEN=<your token>
harness onboard --app-id 1234567 --app-key-file my-app.private-key.pem --dry-run owner/repo
harness onboard --app-id 1234567 --app-key-file my-app.private-key.pem owner/repo
```

- The checks that every agent's change must pass are those of a Go project by default. For another one, add `--check "<command>"`, once per command.
- To work on bugs too, add `--workflows feature,bug`.
- A step reported as `[todo]` is yours to do. Then run the command again: it is safe to repeat.

Once it is done, delete the private key file from your machine.

## 6. Merge the onboarding pull request

Check two things in it: the `checks` of `.ai-harness/project.yaml`, which must pass on your default branch today, and the `runners`. Then merge: the harness works from that moment.

GitHub has no board for the harness: the `status/*` labels say where each ticket is.

Next: [Ship a feature](ship-a-feature.md).

## More detail

- [GitHub repositories](../../../docs/onboarding.md#github-repositories): all that is specific to GitHub
- [Tokens and secrets on GitHub](../../../docs/onboarding.md#tokens-and-secrets-on-github)
- [The flags of `harness onboard`](../../../docs/onboarding.md#run-it) and [what it does](../../../docs/onboarding.md#what-it-does)
- [Review and merge the onboarding pull request](../../../docs/onboarding.md#review-and-merge-the-onboarding-pull-request)
- [The sandbox on the agent runner](../../../docs/onboarding.md#the-sandbox-on-the-agent-runner)
