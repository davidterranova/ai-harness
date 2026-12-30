---
weight: 60
params:
  group: How-tos
---
# Review and rework

From an agent's pull request to one you are happy to merge.

## Before you start

- A ticket is in review, with its pull request open. See [Ship a feature](ship-a-feature.md).

## 1. Read the agent's review

An agent reviews each pull request first. When it finds a blocking problem, the ticket goes back for a fix without you. When it finds none, the ticket waits for you.

After three reviews that ask for changes, it stops and asks you. Its message gives the command to go on, such as `/ai retry --rounds 2`.

## 2. Ask about the change

Comment on the pull request, in the conversation or on a line of the diff:

```text
/ai ask why is this check needed?
```

{{< gitea >}}
the answer to a question on a line comes in the pull request's conversation, and links to your comment.
{{< /gitea >}}

## 3. Ask for changes

Submit a review that requests changes, or comment:

```text
/ai fix <what to change>
```

The agent continues on the same pull request. This is also how you have a failed CI fixed: the agent gets the logs of the failed jobs.

## 4. Apply a CI change

The harness never pushes an agent's change to a workflow file by itself. The pull request shows it as a patch, with its digest, and stays a draft while one waits. Read the patch, then comment the command it gives:

```text
/ai apply-ci <digest>
```

To drop the patch, comment `/ai dismiss-ci <digest>`. On GitHub, applying a change to a workflow needs the App's **Workflows** permission.

{{< gitea >}}
the `AI_BOT_TOKEN` you stored at onboarding is enough.
{{< /gitea >}}

## 5. Resolve a conflict

When the pull request conflicts with its base branch, comment:

```text
/ai resolve-conflicts
```

A clean merge is pushed at no cost. An agent resolves the others, then your checks run.

## 6. Merge

Merge the pull request like any other. The ticket closes.

## More detail

- [The review](../../../docs/usage/review.md#the-review), its rounds and its verdict
- [Ask on a line of a pull request](../../../docs/usage/review.md#ask-on-a-line-of-a-pull-request)
- [Review and merge](../../../docs/usage/review.md#review-and-merge): conflicts and CI changes
- [When CI failed](../../../docs/usage/review.md#when-ci-failed)
- [Comment commands](../../../docs/usage/commands.md#comment-commands)
