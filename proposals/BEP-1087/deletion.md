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

The deletion lifecycle of domain, project, user, vfolder and image is the request `desired_state` (`ready`, `deleted`, `purged`) and the progress `state` (`ready`, `deleted`, `purging`). The worker transitions `state` by `desired_state`, and a failed purge keeps `purging` and retries with a growing interval. Only the worker deletes the row.

| Change | Writer |
|---|---|
| `desired_state` `ready` ↔ `deleted` | api. The delete and restore requests |
| `desired_state` `deleted` → `purged` | api. The purge request. Irreversible, and a repeated request returns the same entity |
| `desired_state` `ready`, `deleted` → `purged` | worker. Children on an owner purge |
| `state` `ready` ↔ `deleted` | worker. Follows `desired_state`. A vfolder also goes from `failed` to `deleted` and returns to the value before the deletion on restore |
| `state` `ready`, `deleted` → `purging`, row deletion | worker. `purging` when the cleanup starts, the row deleted when it ends. A child on an owner purge, or a purge before `state` followed `deleted`, goes from `ready` (and `failed` for a vfolder) directly |

| Item | Rule |
|---|---|
| `deleted_at` | Written in the same update as `desired_state`. A CHECK keeps it NULL on `ready` and NOT NULL otherwise. The default list holds rows with `deleted_at IS NULL` |
| Force purge | Writes `force_requested_at` as well |
| Long purge | Read with a partial index on `purging`, and the attempt count and the elapsed time are exported as metrics |
| role, role preset, artifact | No external cleanup, so purge deletes the row inside the request. `desired_state` is `ready` or `deleted`, with no `state` |
| keypair, resource group, container registry | No `desired_state`. purge without soft delete |

Rejected: only `desired_state`. It cannot tell a purge the worker has not started from a cleanup in progress. A Kubernetes Namespace also sets its phase to `Terminating` after a delete request and keeps a failure as a condition, not as a phase.

### Business states and attributes

![States and attributes of user and vfolder](state-entity-values.svg)

Values independent of the deletion lifecycle are in other columns, so they stay after a restore.

| Entity | Rule |
|---|---|
| User | Inactive and email verified are attributes. Login only when `desired_state` is `ready`, the user is active and the email is verified |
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
