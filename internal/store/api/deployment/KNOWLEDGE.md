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

## Complete revisions

The creation of a replica takes no value of a session profile (BEP-1110). The creation reads `content_complete` of the revision: when it is false, it reads none of the columns below, and `store/worker/deployment` creates no replica of that revision; the running replicas stay. A path that copies a revision copies these columns too.

- The API that creates a revision merges the profiles that apply to the owner of the deployment with `deployment.CompleteRevision`, in `completeRevision`.
- The mounts of the profiles are used only for a revision with no mount. The model folder is a mount.
- For the mounts of the profiles the gate is asked whether the acting user holds the READ of the folder, and the UPDATE for a rw mount, and the refusal names the folder id. `checkFolders` decides the permission level and the storage policy, as for the mounts of the request.
- The slots of a profile are checked with `resourceopts.RequiredSlotRefusal`, as those of a request: a required slot asked as 0 is rejected. A GPU slot is also checked before the conversion.
- A profile mount with the permission `none` is rejected. A mount with no destination is stored with `/home/work/<vfolder name>`. The shared memory of a profile is stored as text, as a request gives it; only a replica reads `"0"`, and a request rejects it.
- A component of a deployment group is completed when it is stored, in `Revision.content` of its `spec`. A `spec` with no `content` is not complete, and the worker stores `content_complete` false for it.

| Column | Meaning | NULL or empty |
|---|---|---|
| `content_complete` | The content is complete | false: not complete |
| `container_uid` | The uid the kernels run as | NULL: the agent decides |
| `container_main_gid` | The main gid | NULL: the agent decides |
| `supplementary_gids` | The supplementary gids | empty array: none |
| `use_sudo` | Sudo is allowed | false: not allowed |
| `interpolation_delimiters` | The delimiters for filling in environment variables, `[{"start","end"}]` | NULL: the default delimiters |
| `image_command` | The ENTRYPOINT followed by the CMD of the image | NULL: not known, read from the image at the creation. Empty array: the image has neither |
| `image_service_ports` | The value of the label `ai.backend.service-ports` of the image (the one an administrator set first) | empty string: no app |

- A complete revision also stores the values merged from the profiles in its resource slots, mounts, `environ`, `shmem` of `resource_opts` and `bootstrap_script`. An empty one is a value it does not have.
- `image_command` is not used when `startup_command` is set.
- `store/worker/deployment` passes the columns of a complete revision to the session creation as `ReplicaSession.Content`.

### Completion of an incomplete revision

The job `worker/periodic/revisioncontent` (`store/worker/revisioncontent`) builds and stores the content on a period.

- It takes the revisions of the deployments that are not ending; a model revision once it has its ports.
- `deployment.CompleteRevision` builds the values from the session profiles a replica would read now.
- The mounts the revision has stay and are not checked. A revision whose mounts are all of removed vfolders counts as having none.
- With no owner, project, domain or resource group the revision is completed with no profile value, and the history says so.
- A mount of a profile is checked for the owner of the deployment: the READ of the vfolder (UPDATE too for rw) and `vfolder.CheckMount`. A mount that does not pass, one of a deleted vfolder and those of an owner that is not a ready user are left out.
- The left out mounts are recorded with the reasons in a success row of the phase `complete_content:<revision id>` of the history of the deployment.
- A revision with values that cannot be stored (the same destination twice, an `environ`, `resource_opts` or GPU slot that cannot be read, a slot type that cannot be used) stays incomplete, and a failure row of the same phase holds the reason. The same failure raises the attempts of the row.
- The deploying timeout does not count the time the target revision waits for its content and restarts at the completion. A revision with a recorded failure and a model revision with no ports time out as before.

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

- `replicas.ports_declared` tells whether the revision of the replica had ports when `worker/deployment` made it, and `worker/session` puts the revision ports in the request of the main kernel only when it is true. A replica made before the column has false and is replaced when its revision has ports. No replica is replaced while the revision is incomplete.
- The model values of a deployment revision are in `model_revisions`. The revision of a deployment that names no model has no model revision.

## Replica groups an environment runs

- A group of an environment that places its replicas is marked in `runtime_objects` (`replica_group_runtime`). A marked group gets no session, whether or not the environment is known now, except one that ran as sessions and that the environment has not accepted.
- A registered environment whose connection could not be made, or that the worker has not read yet, may or may not place its replicas. A group of it with no replica of a session recorded starts neither as sessions nor in the environment, and the apply phase records the reason (`replica_group_unreached`). It is applied after the retry interval once the connection is made.
- The apply candidates take the environments in turn, so the groups of an environment that does not answer, which stay candidates, leave room for those of the others. With more than one environment each is read apart, from one picked at random, so every one gets a turn with more environments than the limit.
- The worker records the capabilities of an environment once it has built its runtime. A new revision of two or more containers in a resource group of an environment that places replicas of one container is rejected. With nothing recorded it is taken, and the worker rejects its apply. A revision made before is activated as before.
- The mark of an applied group keeps a hash of the ids of the token and address rows of its dependencies and the URLs, never a value, so a new token or address is applied before the recheck.
- An applied group whose content is rejected or waits still gets its number on the applied revision, by `Scale` alone, so that it can always be scaled down. While the target is another revision, it does not pass the applied one either, unless the approval is of the applied revision. A number above the approved one is an increase: it is applied while the content only waits, once the usage limits approve it. Otherwise the number does not pass the approved one. When both judgements reject it, one failure row holds the code of the content and both reasons.
- The number is sent again, even unchanged, while more is approved than it or the last call failed, also while the target is another revision when that approval is of the applied one. A decrease that keeps the approved sum records the rest of the sum as its surge. The approval of the surge of a replacement that ended goes down with no call.
- A revision other than the target that is rejected or waits is left out of the apply: the Kubernetes runtime keeps the Secret of a revision a Pod or a ReplicaSet uses.
- A deployment with a marked group is not purged: the environment may still hold the group.
- When a new apply began while a rejected group was being deleted from its environment, `applying_at` of the mark is renewed and the group is applied again.
- The mark of an ended group goes after a deletion, a second one once twice the call timeout passed, and an absent report, so that an apply that arrived late is deleted too.
- The apply plans, calls and records one group at a time. The wait of the deletion (twice the call timeout) holds only when `applying_at` of the mark is the time right before its call.
  - A recheck of the same content keeps the state of the mark, so it adds no observation to the history.
- A query that matches a mark with its environment casts the text side to uuid, not the `id` column, so that the primary key serves it.
- Once a call to an environment runs out of time, the other groups of that environment in the batch are not called and get no mark and no failure row. The worker wakes the scans of the replica groups after its first read of the execution environments.
- A replica an environment reports has a `runtime_id` and no session. The steps that read sessions leave it, and `worker/deployment` records it as reported.
  - A replica missing from the reports ends once it stayed missing for a wait, and a running one with no allocation yet is not counted for fair share until it has one.
  - The allocation of a replica stays unrecorded while its agent or a device of its GPU revision is not known.
  - A replica of a revision with no resource slot has no allocation to record, and that is not a difference in a report.
  - The replicas of a group an environment runs end when its deletion is confirmed or the environment is deleted.
  - Nothing is recorded for a group with no mark: no one asks about it again.
- An environment replaces the replicas of its group itself, so the group takes no rolling step. Its deploying state ends once the environment accepted the last target, the wanted number of replicas of it serve and none of another revision runs. Without the accepted target, replicas of an earlier apply would end it.
- A first deployment that rolls back leaves the group with no revision. The group is deleted from its environment like an ended one, as a session group stops every replica.
- The address counts a group as receiving by its replica rows only, which the observation job writes and which pend the frontends in a rollout. The record of an apply changes no address.
- The result of an apply is unknown while `applying_at` of the mark is later than the time of what was accepted. The group is applied again and its deploying does not end, in a first deployment too, so a rollback after such an apply does not wait for the recheck.
- A deletion may arrive after the group is in use again. The job reads the mark right before the call, and a deletion recorded after an apply began counts that apply as unrecorded.
- A deployment with an ended replica whose usage is not recorded yet is not purged.
- When the mark is removed because the environment has no group, its remaining replicas are recorded as terminated and their allocations freed.
- Before a group is applied, its replica number is judged against the usage limits and stored in `replica_groups.approved_replica_count`. It includes the surge of a replacement; the environment gets the number without it. A refusal keeps the stored number. It is 0 once the group is terminating or forced to end.
- No apply sends a surge that the approved number does not hold. A group replaces while its current revision, the revision applied or sent last, or an observed replica differs from the revision to apply, a way back to the earlier revision included, and then the surge is approved with the number. After an accepted call changed the revision (`turned_at`), it also replaces until the replicas of a report asked more than `Options.ApplyCallTimeout` later are all recorded (`turn_seen_at`). Calls not accepted with different revisions set `mixed`: the group replaces meanwhile, and the next acceptance records `turned_at`. A group that replaces nothing, and a way back the usage limits reject with its surge, send surge 0 and at least one unavailable replica.
- The usage limits compare what is held before and after. A lower number is judged too when the revision raises a resource.
- A request is not judged again within the backoff of a failure row: after a rejection of the usage limits the applied revision goes on with its approved number, and after a rejected or waiting content only a decrease is applied. A change of `updated_at` of the deployment, or of a token or an address of what it depends on, after a judgement (usage limits or content) is judged at once.
- A group never applied gets no mark when it is rejected.
- While a revision replaces another, what is compared also covers the larger of the approved and observed amounts of the current revision with at least the approved number less its surge in replicas of the current revision, plus the surge of the new one: a scale during a replacement grows both ReplicaSets. It counts while the group keeps that current revision. On a way back, every other revision with a replica that is starting or running is counted the same way, the largest one of each slot when there are several. The approval of a way back keeps the revision it leaves and its device memory in the mark, and the `cuda.mem` of that revision is counted with it. With several such revisions, the others use the device memory of the approved one, so they are counted short when that one asks for no device and their replicas have no allocation records.
- A rejected increase never lowers the number the environment runs: the applied revision keeps being applied with its applied number and surge.
  - When the approved number is above the applied one (the answer of a call is unknown), the larger of the applied number and the largest number that with its surge stays within the approved one is applied.
  - When a decrease of the approved number is not applied yet, the largest number that with its surge stays within the approved one is applied.
  - When the requested revision is the current one of the group (a revert), the kept number is judged and applied with it; the applied revision stays when that is rejected.
  - A revert that was approved and whose call failed is applied again after the recheck with the stored number and no new judgement, during the backoff of the rejection too.
  - When the approved revision is not the applied one, the applied number is judged again first.
  - A kept number below the approved one lowers the approved one. A decrease during a replacement lowers what is counted of the replaced revision too.
- An apply of a part of the request (held) records no completion of the phase. A failed call writes no failure row, so the reason and the attempts of the judgement stay. The mark keeps its code and message, the next judgement row carries them, and the call is made again after the recheck.
- A rejected plan with nothing new to send calls nothing before the recheck.
- The `cuda.mem` of whole devices is `cuda_devices` times the device memory the mark recorded at the approval. A replica with allocation records counts those.
- Removing the mark of a deleted environment sets the approved number to 0.
- A plan reads the backoff of a rejection with `Options.ApplyBackoff`, to which the worker gives the backoff of its Machines.
- While a group has unfinished session replicas, its usage is the approved number less those whose session is in a holding state, and the replicas of the environment are not counted beside them. Those of another revision take places within that number, and these places hold what that revision asks.
- A ready group of sessions is applied with the number the surge leaves free of them. A rejection before the first acceptance takes the mark back, after twice the call timeout when an earlier answer is unknown; an unknown answer keeps it, as the environment may still accept. While sessions remain, the number never goes below what the environment may run already, and with no surge a new revision waits for the sessions to end.
- After the number of an environment is lowered, no session ends on its ready replicas until a report asked more than `Options.ApplyCallTimeout` after it is recorded (`reported_at`). A report asked before the stored `reported_at` is not written, and the first report of another worker process is written even with the same list (`reported_by`). A report of a worker that lost the lease of the observation job is not written. The rolling step of sessions counts the replicas of sessions, not those the environment made while an apply had no answer. Placing a session of a group being replaced, the session takes one place that no replica of the environment fills. No replica counts until a change of revision is seen, nor while a call for another revision than the applied one is not accepted. A replica recorded as ready that the last report does not have ends no session. A new revision with no surge waits only while the environment has a ready replica of the applied one, and while the environment rolls to another revision and a replica of it counts, the sessions do not take the unavailable number. With none the unavailable number of sessions end, so the environment can use their places. The sessions end by the smaller of what the applied surge and unavailable number and what the number and the strategy now end. A number the environment rejected for its capacity stays the lower bound until the deployment asks for fewer.
