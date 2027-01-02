---
name: store-resource-group
type: constraints
description: "Purge conflicts of a resource group, default network driver, profile change and order indexes"
scope: internal/store/api/resourcegroup
keywords: [resourcegroup, row.Conflict, network_driver, session_templates, sqlc-vet-disable]
sources:
  - internal/store/api/resourcegroup/specs.go
  - internal/store/api/resourcegroup/ops.go
  - internal/store/api/resourcegroup/queries.sql
  - internal/store/api/resourcegroup/relations.go
  - internal/store/api/resourcegroup/search.go
  - internal/store/api/resourcegroup/store.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: draft
---

# resource group store

The purge, update and search of a resource group. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## An entity with no state purges at once

The purge of an entity with no `state` (the resource group) is the immediate purge of [standard](../standard/KNOWLEDGE.md) (`Immediate`). Below are the conflict checks of the resource group.

- A foreign key that blocks the delete (`agents`, `sessions`, `deployments`) answers a conflict through `db.TranslateError`. A column that is set to null by the foreign key (`deployment_revisions.resource_group_id`, `session_templates.resource_group_id`) is a `row.Conflict`, because the database does not reject it.
- `resource_groups.network_driver` (nullable, 1 to 64 characters, `^[a-z0-9][a-z0-9._-]*$`) is the name of the default network driver. The resource group API sets it on create, changes it on update and clears it with null. A session of a resource group with none makes no network of its own. Only the format of the name is checked, and the current Kubernetes runtime does not look at the driver. A session that joins a network with `network_id` does not check that the driver matches, and the driver of a network is fixed at the create. A multi-kernel volatile session that is created with no network because the driver is missing logs one Warn line (the session is not rejected).
- The update takes the first cluster of a group with ingress frontends and rejects a change or a clear of a set one. It writes the frontends through `ingressclaim` (`PendResourceGroup`), so the gateway scopes of their ingresses follow the cluster.
- A change of `scheduling_profile_id` or `session_profile_id` needs the superadmin. The update write of the resource group store adds a `SuperadminRequirement` to `References()` (it does not use `standard.Update`). A bulk write has no references, so an item that sets one of the fields runs as an update of its own and the other items run as one bulk write. When the foundation gets item references for a `BulkWriter` (a rejected item is a rejection in the bulk record of that item), `PartialBulkUpdate` returns to one `WriteBulk`.
- The response of a purge is the deleted row alone. The API does not read derived values (`resourceInfo`) for it, because the row is gone and the acting user may not read it.
- `session_templates.resource_group_id` has no index. The purge check of that table is its own query with `/* @sqlc-vet-disable */`, so the other conflicts stay under the seq scan check. Remove the mark when the index exists. A template with `state='deleted'` also blocks the purge.
- An index serves the order fields of the resource group search (`created_at`, `name`). `searchtest.CheckOrderIndexes` checks it.
- The relation search specs of the resource group (domain, project, user, storage volume) have no `OrderMap`, so the default order is the key ascending and `CheckOrderIndexes` is not called for them.
- The purge conflict checks are tested against the database for an agent, a deployment revision and a session template. The deployment revision test inserts the revision row alone with the foreign keys off, because the check reads only the `resource_group_id` column.
