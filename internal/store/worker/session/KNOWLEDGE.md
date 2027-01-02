---
name: worker-store-session
type: design-rationale
description: "Scheduler advisory lock and placement, creation of replica sessions"
scope: internal/store/worker/session
keywords: [wait reason, placement, advisory lock, ReplicaSessions, CheckPolicies, resource_opts]
sources:
  - internal/store/worker/session
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-02
status: draft
---

# session worker store

The placement of sessions and the replica sessions of a deployment. Background across packages is in the [store layout](../../KNOWLEDGE.md).

## The scheduler lock orders placements only

- The advisory lock of the scheduler orders placements only. The order of the waiting sessions of one scan does not come from it: the schedule transition is `Ordered` (`domain/worker.Transition`), so the Reconciler applies them as one batch and scans again after it. A placement locks the picked agent `FOR SHARE`: it conflicts with a move and with a change of `schedulable`, not with other shared locks or a foreign key check. A changed agent leaves the session `pending`.

## A session waits for its dependencies

- A session is placed once every session it depends on has terminated in success. A dependency that ended otherwise, or whose result is never recorded as success (a session that is not a batch), keeps it `pending` until the user cancels it. Apply reads the condition again after the lock, since a candidate list may be stale.
- The retention sweep keeps a finished session that a pending or stopped session depends on: the `session_dependencies` row is deleted with it, and the waiting session would start. A stopped session is included, since one stopped before it started becomes pending again.

## A pending session keeps why it waits

- `session_wait_reasons` holds the last reason the worker found. The sessions that the conditions of `ScheduleCandidates` leave out never reach Apply, so the end of the scan classifies them in one statement (`RecordWaitReasons`). The conditions are written twice, there and in `ScheduleCandidates`: change both.
- The statement writes only a reason that differs, so its message holds no value that changes every cycle (the current usage, the time left). Otherwise every scan writes every row.
- A `no_agent` reason has one of two messages: the classification finds no agent with free capacity, the placement and the GPU scan find no agent that meets the GPU, architecture and designated agent conditions. When the classification finds no reason it deletes the ones with its own message and its other kinds, and keeps a slot limit and a `no_agent` of the placement or the GPU scan. Without the two messages the two writers would write each other's row in turn, or a reason of a session past the limit of the candidates would stay wrong.
- A limit of concurrent sessions is written by that statement from Apply too, so both write the same message.
- The write never waits for a session row: a session or dependency another transaction holds is skipped, and the row is written by a later scan. Apply locks its sessions `FOR UPDATE` under the scheduler lock, and waiting there could deadlock with it. The state is read again under the lock, so a session that started gets no reason.
- The scan writes the sessions of the GPU scan before the classification, so a reason the session reached after the scan read it stays over `no_agent`.
- A failure of the write is logged and the scheduling goes on. Apply writes a reason in a savepoint, so a failure does not undo the sessions it placed.
- A session that leaves `pending` loses its row in the transaction of the move: every move is `MoveSessions`, which `applying.move` and `placing.run` call. A new caller deletes the row too.

## A replica session follows the rules of the API

- The worker store makes the session of a replica of a deployment in the transaction of the deployment store (`workersession.ReplicaSessions`, the implementation of `workerdeployment.Sessions`). The session rules are the same `domain/session` functions as the API server uses: the plan (`CreateInput.Resolve`) and the GPU slot conversion (`cuda.shares` and `cuda.device` into `cuda.mem` and the number of devices), the presence of the required slots (not a required slot asked as 0, which the API create rejects, so that a deployment made before that rule keeps its replicas), the state of the image, the mount destinations and the agents of the resource group. It checks that the project is ready and in the domain of the owner and that the project and the domain may use the resource group and that the owner is a member of the project (the user needs no assignment of its own). A session create and the effective limits read the same condition: the group is active and assigned to the project and its domain, and the owner of the session is a member of the project. `Project.usableResourceGroups` (`SearchUsable`) reads the same condition without the membership of the owner and needs the READ of the project of the caller. The default order is `created_at` descending, not `is_default DESC, name` as the session create picks: the default group is read with the `is_default` filter. A `cuda_devices` of the revision above 0 is passed as the `cuda.device` input. It reads `shmem` from the `resource_opts` of the revision and rejects any other key. It checks no permission (the deployment was made under the permission of its creator) and checks the resource policies against the pending sessions with `session.CheckPolicies`; the limits of the running sessions are kept by the scheduler. A request a rule rejects is returned as `Rejected` and writes no row. The session is `session_type=inference` and is linked to its replica by `sessions.replica_id`. The permission graph node and the first history rows are written as the create of the API server does, and a session of more than one kernel owns a network of the `network_driver` of its resource group too (with no driver it logs a Warn line and makes none). It makes and resets the user directory rows of the project `.local` vfolders it mounts as the API does. When the session create of the API changes, change `ReplicaSessions` too. A scale takes the locks of the owner, the project and the domain of every group that creates a replica in one sorted call (the same key as the API create). The resource options (`resource_opts`) are checked when a revision or a preset is validated and again on the revision made from a preset, which rejects any key other than `shmem` and any value that is not a size with a 400, so a preset made before the rule is rejected when a revision is created from it. The creation of a replica session is not audited; the requests that create and scale the deployment are.
- The candidate query and the wait reason classification share one unscoped read of the replicas without a session per scan. The placement reads them again under its locks, in the scope of each policy.
- A replica is made of a complete revision alone and reads no profile: the values of the revision are passed as one profile. The resource policies of the resource group assignments are read with `sessionprofile.Reader.AssignedPolicies`. The meaning of the columns is in [deployment store](../../api/deployment/KNOWLEDGE.md).
- `shmem` of `resource_opts` is read with `resourceopts.StoredShmem`, which takes the text `"0"` that stores a shared memory of 0 of a session profile.
- This store reads and writes the `resource_allocations` and `kernel_devices` rows by kernel id. The rows of a replica without a session have none.
- The metrics endpoint of the revision goes to the runtime with the main kernel of a replica alone (`KernelRequests`), like its health check. The runtime does not put it in the spec hash, so a Pod made before keeps running without it.

## The release of a self-ended kernel waits for the log collector

- `ReleaseCandidates` decides the release grace (BEP-1103). It applies while any data source of the signal `log` is registered; the data source of a node is not read. A kernel ended on its own when its session still desires `running` or its history row moves it from `creating` or `running` to `terminated`, and no force termination was requested before `terminated_at`: the force transition writes the same row. A kernel ending on its own leaves `sessions.desired_state` at `running`, so a sibling that ended at the same time, moved to `terminating` and observed `terminated` before its request, waits too; only a termination, stop or start request changes the value, and a start request sets it back to `running`: a session stopped and started again within the grace may release its earlier kernels the grace later, and the restart does not wait for it. A sibling that finished but is not observed yet gets the termination request, which deletes it with no grace. The grace is counted from `kernels.terminated_at`, so a restarted worker waits only for the rest. The Machine reads the candidates again after `-poll-interval` or a wake-up of the kernel Machine, so the release may be that much later than the grace.
- The finished Pod of the grace holds no GPU: the Kubernetes resourceclaim controller removes the reservation of a Pod in a terminal phase and clears the allocation of the claim (Kubernetes 1.37, `pkg/controller/resourceclaim/controller.go`, `isPodDone` in `syncClaim`).

## The main kernel carries the release of its run

- A run is the kernels of a session created together: by the create, or by one restart or start. They have one `kernels.created_at`, so no column or migration names the run.
- The main kernel of a run is the first kernel of the role `main` (`cluster_idx` 1). Its `local_rank` follows the order of the kernel groups and is not 0 when another group comes first.
- What a run shares (the PodGroup and the NetworkPolicy of its session) is released by the release of its main kernel. `ReleaseCandidates` leaves the main kernel out while another kernel of the run is not released, and a termination request records no release for it (`MarkTerminationReleased`). Until the release of the run succeeded, the database shows the main kernel unreleased, so a restarted worker asks again.
- A main kernel moved to `terminating` with its session still desiring `running` (a restart, or a sibling that ended first) has no record of its termination request, so the release grace above applies to it too.

## The container content of a group an environment runs

- `ReplicaContents.Container` makes the content by the rules of a session replica and makes no session: it writes the user directories alone. The limits of the pending sessions are not checked: there is no session.
- One reader reads the address and the token of the dependencies for the kernels of a session and for a replica group. `deployment.MissingComponents` tells which components have none.
- The address and the token of every dependency are applied from the first time, so a revision with one unknown waits: the environment rejects a name added to an applied revision.
- A failed user directory is a reason of the wait and not a code of its own: reasons of one code merge in the history, so the backoff grows and the directory is requested again by it.
- The environment variables of the user are all `SecretEnv`.
- A request of whole devices has no node yet, so it takes the memory of the smallest device of the resource group that fits the model.
- A `cuda.mem` of 0 with no whole device is no GPU request, so the content of the replica has no GPU condition, as the scheduler takes a session.

## Usage limits of replicas without a session

- The placement and the wait reasons add what `replicausage` computes to the sessions. One replica is one session.
- A replica group under a replacement is judged with what the replaced revision holds and the surge of the new one.
- `CheckReplicas` judges the number of a replica group by the queries of the placement. It takes the owner locks, then the scheduler lock.
- The placement of a replica session leaves out one place of its own replica group (`Filter.Placing`), a place that no replica of the environment fills. What the other sessions and the replicas of the environment of the group hold still counts.
- `CheckReplicas` compares what is held before and after, not the numbers: a lower number is judged when a resource grows.
