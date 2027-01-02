---
name: worker-store-agent
type: design-rationale
description: "Group of a reported agent by node label, locks and agents with running kernels"
scope: internal/store/worker/agent
keywords: [ReportFromEnvironment, resource group, node label, FOR SHARE]
sources:
  - internal/store/worker/agent
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# agent worker store

How a report of an execution environment changes agents. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A report places an agent by its node label

- `ReportFromEnvironment` puts an agent of a cluster with a node label key in the group that selects its value. No group: a new agent is not made, a known one stays.
- The group is read with a `FOR SHARE` lock. A change of its cluster waits for the report and then sees the agent, or commits first and leaves the report without a group.
- `ReportFromEnvironment` does not move an agent that runs a kernel of an unfinished session or a replica without a session that has not ended, as the move of the API server does without `force`. The row lock is that of the update of the reported columns. A designation alone does not hold the agent.
- An applied result has the id of the agent and its group after the write, the previous group for an agent that did not move, and whether the agent takes new work (`schedulable`). The worker labels the node with them.
- A `kernel_devices` record of a kernel or of a replica keeps its agent device from deletion. The device model of a kernel is filled from the records of kernels.
