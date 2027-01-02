---
name: store-session
type: design-rationale
description: "Session create, apps and their requests, policy limits, reads and GPU slots"
scope: internal/store/api/session
keywords: [session, session_apps, session_app_requests, cuda_devices, StartApp]
sources:
  - internal/store/api/session/create.go
  - internal/store/api/session/context.go
  - internal/store/common/sessionprofile
  - internal/store/api/session/ingress.go
  - internal/store/api/session/appingress.go
  - internal/store/api/session/apprequest.go
  - internal/store/api/session/apprequest_read.go
  - internal/store/api/session/compute.go
  - internal/store/api/session/compute_gpu.go
  - internal/store/api/session/read.go
  - internal/store/api/session/waitreason.go
  - internal/store/api/session/field_read.go
  - internal/store/api/session/search.go
  - internal/store/api/session/kernelgroup_filter.go
  - internal/store/api/session/store.go
  - internal/store/common/vfoldermount
  - internal/store/api/session/queries.sql
  - internal/store/api/session/sessionstoretest/world.go
  - internal/store/api/agent/sessions.go
  - internal/store/api/agent/kernels_filter.go
  - internal/store/api/sessiongroup/sessions_filter.go
  - internal/domain/session/nested.go
  - internal/store/worker/sessionapp
  - internal/worker/periodic/sessionapp
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: draft
---

# session store

The create, reads and app requests of sessions on the API server. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## A session create fills and locks its rows

- `kernels.id` and `kernel_groups.id` of a session are field ids, read as `entity.KernelID` and `entity.KernelGroupID`. A session create fills the values it settles in the order of the request, the session profiles (read in order by `common/sessionprofile`) and the resource group defaults. The worker reads only the assigned resource policies (`AssignedPolicies`) for the replica of a complete deployment revision.
- The apps of a session (`session_apps`) are a field of the session. Both session create paths write them in the create transaction from the image label and the `preopenPorts` of the main kernel, so a later label change or image purge changes none of them.
- A kernel group that runs the command of its image (`runs_image_command`) keeps the ENTRYPOINT and CMD of the image in `image_command`, written when the session is created, so a later scan changes nothing. A replica group with no startup command runs it, and a session group when its create request chose it, which is rejected with a Conflict when the command is not saved. NULL is a command that is not saved; an empty array is an image that has none.
- A kernel of a session create has `cluster_idx` from 1 in its role and the hostname `<role><cluster_idx>`, as in the `expand_kernel_groups_rule` of main. A mount with no destination is mounted at `/home/work/<vfolder name>`.
- A session create locks the requested device models `FOR KEY SHARE` in the order of their ids before it inserts the kernel groups. A merge locks its two in that order, so they do not deadlock.
- The kernel observation locks the device models of the recorded devices the same way before it writes them on the kernels, and so does the fill after a node report, which then skips a locked kernel. The node report itself locks no kernel.

## The apps of a session have their own locks and requests

- The session create of the API server takes a list of ingress gateway groups per app. When an item of an app has a name or a port, every item of that app is made an ingress frontend with the session; for another app the group alone is kept in `session_apps`. A session created with an empty list has `sessions.ingress_on_app_start` false. The session of a replica has no list, so it is true.
- The session create locks the groups of the list `FOR SHARE` in the order of their ids and then checks that they are allowed. An unlink or a purge of one waits for the commit of the create, and after an unlink committed before, the create is rejected. An item that keeps the group alone does not go through `ingressclaim.Create`, so it needs this lock. The resource group is locked after them, so a write that locks a resource group stronger than `FOR SHARE` must not wait for an ingress gateway group, or the two deadlock.
- A start of an app (`StartApp`) calls `CreateAppIngress` in the transaction of the request for an HTTP app that has no ingress, unless the session is a replica, was created with an empty list or the name is over 64 characters. It plans this before the write to ask the CREATE of an ingress and again under the session row lock; a plan that only the second one makes is a conflict, so no ingress is made without that check. An app request is read with the ingress of its app, which the API answers to a caller with the READ of the ingress.
- A purge of a kept group makes the FK set the group of `session_apps` to NULL.
- A request to start or stop an app of a session (`session_app_requests`) is a field of the session. The API server locks the session row, ends the `pending` request of the same main kernel and app as `superseded` and writes a new `pending` one. A partial unique index keeps one `pending` request for each kernel and app. A `running` request is not superseded. The routine of the worker (`worker/periodic/sessionapp`, its store `store/worker/sessionapp`) makes a `pending` one `running` and commits before it calls the kernel, and takes no next request of a kernel and app that has a `running` one. A request of an ended session or kernel, or of a kernel that is not current, ends as `failed` without a call. A write that finishes a request has `status = 'running'` as its condition. After it commits a request, the API server notifies `session_app_request`, which wakes the routine; without the notification the routine reads for a `pending` request every 2 seconds. The routine reads the `running` requests after it takes its lease, after an error of a claim and every minute, through a partial index on them. The values of the arguments and of the environment variables go in no API answer, error or audit record. Requests are searched under their session and read by id with the READ of the session. The `sessions` retention policy deletes finished (`succeeded`, `failed`, `superseded`) requests, counted from `updated_at`, so a write that finishes a request sets `updated_at` too.

## Policies are checked and counted at create

- The session API checks a policy value such as `max_tier` or `max_containers_per_session` against the lowest value of the policies that apply. The domain scope of a search has no form in the common packages and answers `NotImplemented`. The kernel group relation filters (`kernelGroupEnviron`, `kernelGroupResourceSlots`) are two-step relations through the kernel groups of the session. In a scoped search, the agent `sessions` and `kernels` filters and the session group `sessions` filter see only the sessions the acting user may read, so an unreadable related row is seen as absent. A caller that passes `Gate.Unrestricted` and a global (admin) search are not limited. The integer filters and the label filter are handled. The not operators of a column that may be NULL (`tag`, `batch_timeout_sec`, `network_id`, `session_group_id`, `replica_id`, `user_id`, `requested_starts_at`, `started_at`, `terminated_at`) match its NULL rows too.
- A session create counts the pending sessions of each policy place apart: the own `resourcePolicyId` of the user, the project and the domain counts the owner in every resource group, and the policy of the resource group assignment counts it in that group. Between the count and the insert it holds the advisory locks of the three owners. The READ of the image, vfolders, network, session group and dependent sessions the request names is decided by the pipeline before the write through `References()`, and a rejection is recorded as a rejection. The image and vfolders a session profile fills in are known only after the profiles are resolved, so they are asked with `Gate.Single` inside the write.
- A mount needs the READ of the vfolder, and a read write mount its UPDATE too, both asked by the gate. The write then decides the mount cap and the storage policy of the session's user with `vfolder.CheckMount` on the values `store/common/vfoldermount` reads, for every mount of the resolved plan.
  - `vfolder.RequestedMountPermission` reads the asked permission (none asked is `ro`, `wd` is `rw`); the gate, the decision and the stored row use its value. Any other value, `none` included, is Forbidden.
  - The gate decides the READ and the UPDATE of the acting user. For another user of the session the write reads that user's READ and UPDATE from the permission graph, with the system role of its row: a superadmin holds both, and a monitor holds the READ besides what the graph gives it.
  - A read write mount of a vfolder the session's user does not hold the UPDATE of is Forbidden.
  - A mount is never lowered to read only, and no role is exempt.

## Reads of a session go under its READ

- The domain, main kernel group, allocation and dependent sessions of a session response are read by `Details` once for the whole list. The REST `dependencies` is filled by one more `BulkGet` of the readable dependent sessions; `designated_agents` is empty because there is no read of the agent entity. The GraphQL `Session.kernelGroups`, `kernels`, `mainKernelGroup` and `KernelGroup.kernels` gather the parents of a request and read them with `KernelGroupsOf` and `CurrentKernelsOf` in one read.
- The kernel groups and kernels of a session are read at once under the READ of the session, and `SelectKernelGroups` and `SelectKernels` of `domain/session` filter, sort and page them in memory.
- The `domain_id`, `main_kernel_group_id` and `resource_allocation` of a session REST response come from one `Detail` read of the store. `designated_agents` is an empty list: no store reads it.
- Every session order field is served by an index on `sessions` (`TestSearchOrdersAreServedByAnIndex`). The `sessionId` of a kernel list filter applies to the kernels of the parent session.
- The kernel list of a session reads the kernels a rerun ended too, and keeps only the current kernels when the query has no condition on `state` (`SelectKernels`).
- `BulkGetKernels` and `BulkGetKernelGroups` read kernels and kernel groups by id. They find the owner session inside the transaction with `rbac.BulkFieldOwners` and `FieldOwners` and gate on the READ of that session. An id of another user's session and an id that does not exist are the same failure. The `Kernel` and `KernelGroup` node loaders and the REST `GetKernel` use them.
- The session reads of `resource_allocations` and `kernel_devices` go through kernel ids. A row of a replica has no kernel id and is in no session.
- The reason of a wait is part of `Detail`, so every session response holds it. `Details` reads it only for a `pending` session, as a row may stay after the session left `pending`. The stored message names what holds the session, so reading it is gated: a dependency message needs the READ of `depends_on` (a NULL one is hidden), and a limit message the READ of every policy of `limit_scope` that applies to the session, as the policy that set the limit is not stored. No applicable policy hides it too. The store decides both for all sessions of one read, so GraphQL and REST give one answer and a list adds no decision per session.
- The limit message holds the policy value as of when the reason was written, and the decision uses the policies that apply now. Right after a policy is replaced or a resource group connection is removed, until the reason is written again, a caller who reads the current policies may see the value of the former one.

## A GPU slot is counted in device memory

- The GPU slot of a session is `cuda.mem` alone. `kernel_groups.cuda_devices` is the number of whole devices each kernel asks for (its `cuda.mem` allocation has `requested` 0, and `ReserveAllocations` settles `reserved` as `cuda_devices` times the `device_memory` of the kernel). The placement of the worker goes through the agents of `FindAgents` in order with `devicecount` and `gpufit`, and records the device model and memory of each kernel on `kernels` for the first that meets them. It reads the devices again after it locks the agent. The candidates of the placement leave out, by the same rule, a session no agent has a GPU for; one scan reads at most 16 pages (a page is the candidate limit) and the next goes on from there. It reads from the pool with no snapshot: a candidate wrongly chosen waits in the placement, which checks again under the lock. The compute schedule of the API (`session.Placement`) reads the same devices and holds with `devicecount` and decides with `gpufit`, so it answers the agent and the device model the placement would choose. For a request that does not fit, the GPU reductions of the slots and of the device models come from one `gpufit.Measure` of a node, which places the kernels in the order of the placement. `ReserveAllocations` also sets `requested` to the settled quantity, and the limit queries (`UserExceeds`, `ProjectExceeds`, `DomainExceeds`) run after the placement is recorded and count a whole-device kernel as `cuda_devices` times the device memory of the kernel; the pending limit at create does not count whole devices. `scheduling_profiles.cuda_share_unit_memory` is the memory of one `cuda.shares`.
- A `dbtest.New` database has no `cuda.mem` slot. `sessionstoretest` makes it with its own SQL, because non-test code of a store does not import `dbtest/seed`.
