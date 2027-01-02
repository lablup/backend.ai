---
name: store-deployment
type: design-rationale
description: "Permission of an owned model deployment, rows of a deployment group, worker rollout and revision ports"
scope: internal/store/api/deployment
keywords: [deployment, deployment group, model deployment, rollout, traffic_applied_at, revisionports]
sources:
  - internal/store/api/deployment/model_deployment.go
  - internal/store/api/deployment/model_change.go
  - internal/store/api/deployment/model_search.go
  - internal/store/api/deployment/model_revision.go
  - internal/store/api/deployment/create.go
  - internal/store/api/deployment/revision.go
  - internal/store/api/deployment/revision_write.go
  - internal/store/api/deployment/deployment_group.go
  - internal/store/api/deployment/deployment_group_terminate.go
  - internal/store/api/deployment/terminate.go
  - internal/store/api/deployment/purge.go
  - internal/store/api/deployment/queries.sql
  - internal/store/common/vfoldermount
  - internal/store/worker/deployment
  - internal/store/worker/deploymentgroup
  - internal/store/worker/revisionports
  - internal/store/common/ingressclaim/change.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: draft
---

# deployment store

The stores of a deployment and of a deployment group, on the API server and the worker. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## An owned deployment is decided by the permission on `deployment`

- A model deployment has no graph node and no permission type of its own (BEP-1092). The node, the permission type and the share cap are those of the `deployment` of the same id, so every path that decides a deployment or a field of it needs no rule for the owner.
- A model operation names the `deployment` type and the id of the deployment. Its audit records, labels and shares are those of the deployment. Its id type is `entity.DeploymentID` and its errors are of the `deployment` type.
- A model revision stores the device count (`cuda_devices`) in its own column too, so the value stays when the history limit removes the deployment revision.
- `0114_model_deployments_as_deployments.sql` moved the nodes, shares, labels, fields, audit records and permission bits of the type `model_deployment` to `deployment`. It takes the graph edges of the `model_deployment` node, which decided, and removes those only the `deployment` node held. The test is `store/common/migrate/model_deployments_as_deployments_test.go`.

## A revision's mounts are decided in `checkFolders`

- A mount needs the READ of the folder, and a read write mount its UPDATE too, both asked by the gate. `checkFolders`, which every path that creates a revision goes through, then decides the mount cap and the storage policy of the acting user with `vfolder.CheckMount` on the values `store/common/vfoldermount` reads. The asked permission is read with `vfolder.RequestedMountPermission`. A mount is never lowered to read only, and no role is exempt.

## Rows of a deployment group

- Deleting a group row removes its components and their dependencies by cascade (`migrations/0089_deployment_groups.sql`). The access tokens of the dependencies are deleted first in the same transaction, as they are when a component is deleted. The purge of a project and of a user waits while a group row is left.
- The foreign key of `depends_on_component_id` is checked at the commit. An immediate check can fail in the middle of the cascade of a group delete. The delete of a component another depends on therefore fails at the commit, not at the statement, so a request is rejected with 409 only if the store reads the dependencies before it deletes.
- `store/common/migrate/deployment_groups_test.go` checks the constraints and the cascade.
- `ready_at` of a component records that it was ready once (`migrations/0092_deployment_group_component_ready_at.sql`). In a `creating` and a `ready` group the dependency timeout applies only to a component that never was (`store/worker/deploymentgroup/doc.go`).

## A deployment has no soft delete

- The termination request of an entity with no soft delete is a temporary exception of `deployment` until `standard` has a function for it. A `pipeline.Writer` type in its store writes `desired_state` and calls the history record and the wakeup directly. When `standard` has the function, switch to it.

## The worker moves a rollout and fills revisions

- A Step of `store/worker/deployment` serves its candidates (`ids` NULL, the backoff of its phase, a limit) and the check in the transaction (the ids of the batch, no backoff) with one query whose state and condition are literals, so the partial indexes of the state serve it.
- A rollout does not move to the next ratio, and does not end a replica group a switch or a rollback dropped, while an ingress frontend is `pending`. The exception is one with no `url` that, written again after `Options.AddressRecheck`, still has no ext_authz settings or no status of Envoy Gateway: it was never open and cannot open now. A ratio that moved past such a frontend has no `traffic_applied_at`: the step interval counts from the later of its write and the last change of the state of a frontend that is not `pending`.
- `replica_groups.session_group_id` is NULL for a group whose replicas do not run as sessions. Such a group is not a scale candidate, so it does not take a place in the batch of the groups that run sessions, and the ends of a group and the purge of a deployment delete no session group for it.
- `ingressclaim.Writer.RecordTrafficApplied` stores in `deployments.traffic_applied_at` when none was pending any more after the write of the ratio: the later of the write and the last change of the state of a frontend. The write of a ratio (`PendRatio`), the record of the addresses (`RecordAddresses`) and the release of a frontend (`ReleaseFrontend`) call it under the same lock of the deployment as the writes of a ratio, which take their time with `clock_timestamp()` after the lock.
- `traffic_applied_at` is on the deployment, not on the group: a lock of a group after the frontends deadlocks with a write that locks a group and then pends the frontends.
- `store/worker/revisionports` fills the ports and the health check of the model revisions with no port. In one transaction it locks the deployment and then the revision, writes only when the revision has no port. Workers that run at the same time write a revision once.

## A deployment records what its revision and replicas declare

- `replicas.ports_declared` tells whether the revision of the replica had ports when `worker/deployment` made it, and `worker/session` puts the revision ports in the request of the main kernel only when it is true. A replica made before the column has false and is replaced when its revision has ports.
- The model values of a deployment revision are in `model_revisions`. The revision of a deployment that names no model has no model revision.
