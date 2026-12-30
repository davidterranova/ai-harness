---
weight: 40
params:
  group: How-tos
---
# Fix a bug

From a bug report to a merged fix, with a test that proves the bug first.

## Before you start

- Your repository is onboarded, [on GitHub](onboard-github.md) or [on Gitea](onboard-gitea.md), and has tests.
- The bug workflow is enabled: `workflows.enabled` in `.ai-harness/project.yaml` lists `bug`. If it does not, add it, with an issue template `.github/ISSUE_TEMPLATE/bug.md` that sets the label `workflow/bug`.

{{< gitea >}}
the template goes in `.gitea/ISSUE_TEMPLATE/bug.md`.
{{< /gitea >}}

## 1. Open an issue

Use the **Bug** template. Say what happens, what should happen, and how to see it. The ticket waits in Triage, and no agent runs.

{{< gitea >}}
bugs have a board of their own, **Bugs**.
{{< /gitea >}}

## 2. Have it reproduced

```text
/ai reproduce
```

An agent writes a test that fails because of the bug. The engine runs it, requires it to fail, and pushes it on the ticket's branch.

## 3. Confirm the test

The report shows the failure. Check that the test fails for the reason the ticket describes. If it does, comment:

```text
/ai approve
```

If it does not, say why in a comment, then comment `/ai reproduce` again.

## 4. Review and merge the fix

An agent makes the test pass without touching it, and the harness opens the pull request. Another agent reviews it. Review it too, then merge it: the ticket closes. To ask for changes, see [Review and rework](review-and-rework.md).

## More detail

- [The bug workflow](../../../docs/usage/other-workflows.md#the-bug-workflow)
- [Create a ticket](../../../docs/usage/tickets.md#create-a-ticket)
- [The version of new tickets](../../../docs/usage/other-workflows.md#the-version-of-new-tickets): how `workflows.enabled` is written
- [Labels](../../../docs/usage/other-workflows.md#labels)
