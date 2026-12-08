<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: Transitions of the deletion lifecycle, cleanup of children and row deletion on purge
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

The worker transitions `state` to `purging`, and it does not delete children directly; it changes the `desired_state` of each child to `purged` or `terminated`. When no child is left, it deletes the link rows, the permission node and roles, the retry record and its own row in one transaction.

| Entity | Cleanup order |
|---|---|
| User | Deployments, sessions, owned vfolders, personal project, link rows, own row |
| project | Deployments, sessions, project vfolders, model cards and networks, link rows, own row |
| domain | Projects, users, link rows, own row |
| vfolder | Waits until mounts end, then the files in storage, own row |

| Failure and check | Rule |
|---|---|
| Failure of a child | The child retries and the parent waits |
| Reference without FK | The worker checks the domain and project references of `vfolders` and `networks` directly |

Rejected: the api rejects with 409 when children exist. The worker must check again, and a child can appear between the check and the cleanup.
