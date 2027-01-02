<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: Transitions of the deletion lifecycle, cleanup of children and row deletion on purge, handling of finished children and records
depends-on: [execution.md]
-->

# BEP-1087: Deletion lifecycle reconcile

## Design

### Transitions of the deletion lifecycle

![Request and state of the deletion lifecycle](deletion.svg)

The deletion lifecycle of domain, project, user, vfolder and image is the current state `state` (`ready`, `deleted`, `purging`, and `purged` only in history) and the purge request `desired_state` (`purged`, NULL with no request to handle). soft delete and restore change `state` in the api inside the request, the worker transitions `state` of a row whose `desired_state` is `purged` to `purging` and cleans up, and a failed purge keeps `purging` and retries with a growing interval. Only the worker deletes the row.

| Change | Writer |
|---|---|
| `state` `ready` ↔ `deleted` | api. The delete and restore requests. A vfolder also goes from `failed` to `deleted` and returns on restore to the value before the deletion (`from_state` of the history row of the transition to `deleted`) |
| `desired_state` NULL → `purged` | api. The purge request, accepted only when `state` is `deleted`. Irreversible, and a repeated request returns the same entity |
| `desired_state` NULL → `purged` | worker. Children on an owner purge |
| `state` `ready`, `deleted` → `purging`, row deletion | worker. `purging` when the cleanup starts, the row deleted and `purged` recorded in history when it ends. A child on an owner purge goes from `ready` (and `failed` for a vfolder) directly |

| Item | Rule |
|---|---|
| `deleted_at` | Written in the same update as `state`. A CHECK keeps it NOT NULL when `state` is `deleted` or `purging` and NULL otherwise |
| Requests to handle | The worker reads them with a partial index on `desired_state IS NOT NULL` |
| Force purge | Writes `force_requested_at` as well |
| Long purge | Read with a partial index on `purging`, and the attempt count and the elapsed time are exported as metrics |
| role, role preset, artifact | No external cleanup, so purge deletes the row inside the request. `state` is `ready` or `deleted`, with no `desired_state` |
| keypair, resource group, container registry | No `desired_state`. purge without soft delete |

Rejected: only `desired_state`. It cannot tell a purge the worker has not started from a cleanup in progress. A Kubernetes Namespace also sets its phase to `Terminating` after a delete request and keeps a failure as a condition, not as a phase.

Rejected: soft delete and restore also requested through `desired_state` with the worker following in `state`. The worker has nothing to do, yet the request and the state differ for a while, and a reader (login, creation of a child) must decide which column to read.

### Business states and attributes

![States and attributes of user and vfolder](state-entity-values.svg)

Values independent of the deletion lifecycle are in other columns, so they stay after a restore.

| Entity | Rule |
|---|---|
| User | Inactive and email verified are attributes. Login only when `state` is `ready`, the user is active and the email is verified |
| vfolder creation | `state`: the api writes `creating`, and the worker creates or clones it in storage and transitions to `ready` or `failed`. `deleted` and `purging` of the deletion lifecycle are the same as for the other entities |
| vfolder delete | Accepted only when `state` is `ready` or `failed`. 409 during a mount or a clone |
| image | Whether it exists in the registry is not a state |

### Cleanup on purge

![Cleanup order on purge](purging.svg)

The worker transitions `state` to `purging`, and it does not delete unfinished children directly; it changes the `desired_state` of each child to `purged` or `terminated`. When no unfinished child is left, it deletes the finished children with their permission nodes in batches, then the link rows, its own permission node and roles, the retry record and its own row in one transaction.

| Entity | Cleanup order |
|---|---|
| User | Deployments, sessions, session groups, owned vfolders, personal project, session templates, keypairs and error logs, link rows, own row |
| project | Deployment groups, deployments, sessions and kernels, session groups, networks, model cards, project vfolders, session templates, link rows, own row |
| domain | Projects, users, the deployments, sessions and kernels, session groups and session templates that reference the domain, link rows, own row |
| vfolder | Waits until mounts end, then the files in storage, own row |

| Failure and check | Rule |
|---|---|
| Failure of a child | The child retries and the parent waits |
| Reference without FK | The worker checks directly the domain and project references of `vfolders` and `networks` and the user references of sessions and kernels, which are `ON DELETE SET NULL` |
| project vfolder named by a model card | It is not purged while the card names it, so the model cards of the project are deleted first |
| Ended deployments of a project | Deleted a fixed number a transaction, before the ended deployment groups, once `terminated`, outside an unfinished deployment group, without an ingress, with the app Service of each replica group recorded as deleted and with no replica the fair share observation still has to record. An ingress with no release asked is released first |
| Ended sessions of a project | Deleted with their kernels and the runtime object records of the kernels, at most a fixed number of rows a transaction (a session with more kernels goes alone), once `terminated` or `cancelled`, with no ingress, no app Service registered, no kernel waiting for its release, no kernel the fair share observation still has to record and no pending or stopped session depending on it. An ingress with no release asked is released first. Then the session groups nothing names and the session templates of the project are deleted |
| project vfolder in `creating` | The purge is requested after the creation succeeds or fails |

Rejected: the api rejects with 409 when children exist. The worker must check again, and a child can appear between the check and the cleanup.

### Finished children and records

An unfinished child is waited for until it ends, and a finished child is deleted by the purge of its parent. Purge does not delete records, except as below.

| Target | Rule |
|---|---|
| Unfinished session | A session whose `state` is not `terminated` or `cancelled` (`pending` and `stopped` included). The parent changes its `desired_state` to `terminated` and waits until it ends |
| Finished session, kernel | Deleted by the purge of the project it references. Every session and kernel references a project. The retention policy (`sessions` of BEP-1063) can delete it earlier |
| User purge and sessions | The user reference of a session is `ON DELETE SET NULL`, so a user purge does not delete finished sessions; they stay until a project purge or the retention policy deletes them. The sessions of a personal project are deleted by the purge of the personal project that the user purge starts |
| Deployment, session group | An unfinished deployment is asked to terminate and waited for, as a session is. The deletion order is deployments (routings by cascade), kernels, sessions, session groups. `routings.session` is RESTRICT and `kernels.session_id` has no cascade |
| Session template | A user purge deletes the templates of the user, a project purge the templates of the project and a domain purge the remaining templates that reference the domain |
| Child moved to another domain | Besides its projects and users, a domain purge cleans up the deployments, sessions, kernels, session groups and templates that reference the domain, by the rules of a project purge. The sessions of a moved project and the templates of a moved user still reference the old domain |
| FK | The domain and project references of sessions, kernels, deployments, session groups and session templates keep their FK. When the cleanup order misses one, deleting the parent row fails with an FK violation |

| Record | Rule |
|---|---|
| Transition history | Purge does not delete it. It stays without FK, by the id of the target, and its deletion follows the retention of BEP-1095 (automatic deletion is off by default). The transition history of a deleted entity is read with the global read permission |
| Usage records, audit records | Purge does not delete them. They stay without FK, by the id or name of the target, and the retention policy (BEP-1063) deletes rows past their period |
| Records deleted with the user | `login_history` and `login_sessions` by FK cascade, `error_logs` by the user purge |
| Records and settings referenced by name (`domain_usage_buckets`, `domain_fair_shares` and others) | Not distinguished from the values of a new entity created with the same name |

Rejected: changing the parent FKs of sessions and kernels to `ON DELETE CASCADE` or `SET NULL`. An unfinished session is deleted with its parent or loses its owner, and the FK no longer catches a missed step of the cleanup order.

Rejected: keeping finished sessions and kernels as records. The FKs of the remaining rows prevent deleting the parent. The transition history and the usage records hold the state changes and the usage of a session. The Python implementation (`ProjectSessionPurger`, `ProjectKernelPurger`) also rejects deleting a project with a kernel that uses resources and deletes the other sessions and kernels with it, and Slurm rejects deleting an account with running jobs and keeps the job accounting records.

Rejected: deleting all finished children with the own row in one transaction (the Python implementation). The number of children has no limit, so the transaction and its locks last long. The retention policy (BEP-1063) also commits in batches.
