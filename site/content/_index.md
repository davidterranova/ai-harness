# AI agents work your tickets. You decide what merges.

{{< start >}}
[Get started on GitHub](how-to/onboard-github.md)

[Using Gitea?](how-to/onboard-gitea.md)
{{< /start >}}

{{< steps >}}
1. **You** open an issue
2. An agent refines it
3. **You** approve, then start
4. An agent opens a pull request
5. An agent reviews it
6. **You** merge
{{< /steps >}}

These steps show the default involvement level, `standard`. Under `autonomy: auto`, the engine makes some of these moves itself. You still merge.

[Who decides what](../../docs/usage/involvement-level.md)

## What it does

Agents refine your issues, write the code and review it, on your repository's own runners. You steer them with comments on the ticket, and each run reports there.

[How a feature ticket moves](../../docs/usage/feature-workflow.md)

## What stays your decision

Agents never approve or merge your ticket's pull request. Only a person merges it into your default branch. Changes to CI workflow files reach you as a patch, and are pushed only when you ask for it.

[More on who decides what](../../docs/usage/involvement-level.md#involvement-level)

## Security

Agents' commands run in a sandbox: no credentials, writes to the checkout only, and a network limited to a short list of hosts, to which you can add your own.

[More on security](../../docs/usage/security.md)

## What it costs

Agents stop at an estimated $5 a ticket, unless you set another budget. They run on your Claude subscription or on your Anthropic API key.

[More on budgets and cost](../../docs/usage/limits-and-cost.md)

## Get started

{{< start >}}
[Get started on GitHub](how-to/onboard-github.md)

[Using Gitea?](how-to/onboard-gitea.md)
{{< /start >}}

Both begin by installing the current release on your machine, Linux or macOS:

```sh
curl -fsSLO {{< param releases >}}/download/{{< release >}}/install.sh
sh install.sh {{< release >}}
```
