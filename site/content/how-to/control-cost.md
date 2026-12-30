---
weight: 70
params:
  group: How-tos
---
# Control cost

Know what a ticket costs, and decide where agents stop.

## Before you start

- Your repository is onboarded, [on GitHub](onboard-github.md) or [on Gitea](onboard-gitea.md).
- Costs are estimates in US dollars. With a Claude subscription, they are not a bill.

## 1. Read what a ticket cost

Open the ticket's description. Its **Cost so far** section gives the spend, the budget and the cost of each agent. Each report of an agent also ends with the cost of its run.

## 2. Raise a ticket's budget

Agents stop on a ticket once it has cost $5, failed runs included. To let them go on, give the ticket a new budget:

```text
/ai retry --budget 15
```

The amount is the ticket's new total, not an addition. A command can set at most $50, unless the repository changes that ceiling.

## 3. Set the repository's budget

In `.ai-harness/project.yaml`, on the default branch:

```yaml
limits:
  ticket_budget_usd: 10
  max_ticket_budget_usd: 30
```

The first is the budget of every ticket, the second the most a command can give one. You can also set [a budget by size](../../../docs/usage/limits-and-cost.md#a-budget-by-size).

## 4. Choose the model of a run

A stronger model or a higher effort costs more. Choose them for one run in the command that starts it:

```text
/ai retry --model default --effort medium
```

To change them for every run, see [Claude settings per repository](../../../docs/usage/configuration.md#claude-settings-per-repository).

## 5. Stop the agents

To pause one ticket, comment `/ai stop`, then `/ai resume` to go on. To pause the whole repository, set its Actions variable `HARNESS_PAUSED` to `true`, and delete the variable to go on.

## More detail

- [Limits](../../../docs/usage/limits-and-cost.md#limits): every limit and its default
- [Ticket budget](../../../docs/usage/limits-and-cost.md#ticket-budget)
- [The usage limit](../../../docs/usage/limits-and-cost.md#the-usage-limit) of a Claude subscription
- [What it costs](../../../docs/usage/limits-and-cost.md#what-it-costs) and [Statistics](../../../docs/usage/limits-and-cost.md#statistics)
- [Stop or retry](../../../docs/usage/troubleshooting.md#stop-or-retry)
