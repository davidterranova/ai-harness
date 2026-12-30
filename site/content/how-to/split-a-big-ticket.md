---
weight: 50
params:
  group: How-tos
---
# Split a big ticket

From a ticket too big for one pull request to parts that are built one by one and merged as a whole.

## Before you start

- Your repository is onboarded, [on GitHub](onboard-github.md) or [on Gitea](onboard-gitea.md).
- The ticket is refined, as in [Ship a feature](ship-a-feature.md).

## 1. Read the proposed split

When a ticket is too big, the refined description ends with a **Proposed split**: one block per part. The `After:` line of a part names the parts it waits for. Edit or delete a part in the description, or comment `/ai fix <what to change>`.

## 2. Approve it

```text
/ai approve
```

This makes a parent branch with a draft pull request, and one ticket per part, in Todo. The big ticket stays open, in Split, until its parts are done.

If the agent judged that the ticket needs a design, approving sends it to the architect first, with no part created. Approve again once the design suits you.

{{< gitea >}}
the sidebar of the big ticket lists its parts with their state, and Gitea refuses to close it while one is open.
{{< /gitea >}}

## 3. Start the parts

On the big ticket, comment:

```text
/ai start
```

Every part that nothing blocks starts. The others wait, and each starts by itself once the parts it waits for are merged.

## 4. Merge each part

Each part gets its own pull request, into the parent branch, and its own review. Merge it when it suits you. The harness then brings the other open parts up to date.

## 5. Merge the whole

After the last part, the draft pull request becomes ready and an agent reviews the feature as a whole. When it asks for changes, the harness opens one more part that holds the fixes. Merge this pull request into your default branch: the big ticket closes.

## More detail

- [A split with a parent branch](../../../docs/usage/split-tickets.md#a-split-with-a-parent-branch-feature7)
- [Architecture and Split](../../../docs/usage/split-tickets.md#architecture-and-split-feature6): the design, and how parts wait for each other
- [The merge of parts](../../../docs/usage/involvement-level.md#the-merge-of-parts): under `autonomy: auto`, the engine merges the ready parts into the parent branch
