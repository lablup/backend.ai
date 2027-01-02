---
name: store-group-cluster
type: design-rationale
description: "Cluster and node label values of a resource group, their locks and the placement of agents"
scope: internal/store/common/groupcluster
keywords: [groupcluster, node_label_value, agent_label_selected, execution environment]
sources:
  - internal/store/common/groupcluster
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: draft
---

# store groupcluster

The cluster of a resource group and the placement it limits. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A resource group and its cluster are one relation

- A resource group belongs to one execution environment (`resource_groups.execution_environment_id`). `resource_group_node_label_values` holds its ordered node label values, unique per environment.
- A kernel request carries the node label key of the cluster of its agent and the values the group of the session selects there, read in one query.
- With a key and no value (the group left the cluster), the runtime makes no Pod and the request is retried. Without a key, the Pod keeps the node label of the cluster.
- The composite foreign key `(resource_group_id, execution_environment_id)` keeps the values in the environment of the group.
- `store/common/groupcluster` writes the two: `Set` replaces the cluster and the values of a group, and `Leave` takes them from it.
- Only the resource group store writes the relation. A purge of an environment a resource group has, and a change of the node label key of one with selected values, are conflicts.
- The worker and the in-use check of a resource group read the relation. A report of an environment without a node label key and without a group makes no agent.
- An update of the resource group sets, changes or clears the cluster of a group only while it has no agent; the node label values may change with agents.
- A set cluster also stays while the group has ingress frontends (`HaveIngressFrontends`). The first cluster of a group moves no route, so it is not checked.
- A change of the cluster of a group locks the previous cluster too, so it waits for an update or delete of it and ends in a conflict when the group left it.
- An update of the resource group reads the group again after its write: after a wait, the `RETURNING` of the write would show the label values before it.

## Placement takes only the agents of the selected label values

- `agents.node_label_value` is the value of that label on the node, NULL for an agent without one (`fake`, no execution environment).
- The SQL function `agent_label_selected` is true for a NULL value or a value the group of the agent selects in its environment.
- Placement and the capacity of a resource group take only such agents, next to `schedulable`. It is a function because the stores that read it do not import each other.
