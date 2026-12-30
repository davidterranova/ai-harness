---
weight: 30
params:
  group: How-tos
---
# Ship a feature

From an issue to a merged pull request.

## Before you start

- Your repository is onboarded, [on GitHub](onboard-github.md) or [on Gitea](onboard-gitea.md).
- You may command agents: you own the repository, or the variable `HARNESS_ALLOWED_USERS` names you.

## 1. Open an issue

Use the **feature** template. Say what you want and how you will know it is done. One pull request's worth of work is a good size. See [Create a ticket](../../../docs/usage/tickets.md#create-a-ticket).

## 2. Have it refined

A new ticket waits in Backlog, at no cost, until you comment:

```text
/ai refine
```

An agent then rewrites the description as a precise ticket and keeps your text at the bottom. If it asks questions first, reply in a plain comment: `ok` takes all its suggestions.

The ticket's `status/*` label says where it is, and the label `needs/you` that the next step is yours.

{{< gitea >}}
a board in the **Projects** tab shows the same state as a card.
{{< /gitea >}}

## 3. Approve, then start

Read the refined ticket. To change something, comment `/ai fix <what to change>`. When it is right, comment:

```text
/ai approve
```

If the agent judged that the ticket needs a design first, approving sends it to the architect, or to the designer for an interface: approve again once that work suits you. If it proposed parts, see [Split a big ticket](split-a-big-ticket.md).

The ticket then waits in Todo. Start it:

```text
/ai start
```

`/ai approve --start` does both at once. See [Approve and start](../../../docs/usage/commands.md#approve-and-start).

## 4. Wait for the pull request

An agent writes the change and runs your checks, and the harness opens the pull request. Another agent reviews it, and sends it back for fixes when it finds a blocking problem. If the label `ai/needs-input` appears, an agent asks you something: reply in a plain comment.

## 5. Review and merge

When the review finds nothing blocking, the ticket waits for you. Review the pull request like any other, then merge it: the ticket closes. To ask for changes, see [Review and rework](review-and-rework.md).

## More detail

- [Refine and approve a ticket](../../../docs/usage/tickets.md#refine-and-approve-a-ticket) and [Start the work](../../../docs/usage/tickets.md#start-the-work)
- [How a feature ticket moves](../../../docs/usage/feature-workflow.md), with [Backlog](../../../docs/usage/feature-workflow.md#backlog-feature10), [the design verdict](../../../docs/usage/feature-workflow.md#the-design-verdict-feature9) and [the UX state](../../../docs/usage/feature-workflow.md#the-ux-state-feature12)
- [Next possible actions](../../../docs/usage/tickets.md#next-possible-actions): the block of each ticket that says what you can do now
- [Involvement level](../../../docs/usage/involvement-level.md#involvement-level): let the engine make some of these moves
- [When something goes wrong](../../../docs/usage/troubleshooting.md#when-something-goes-wrong)
