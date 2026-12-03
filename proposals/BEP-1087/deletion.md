<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: Transitions of the deletion lifecycle, cleanup of children and row deletion on purge
depends-on: [execution.md]
-->

# BEP-1087: Deletion lifecycle reconcile

## Design

### Transitions of the deletion lifecycle

![State transitions of the deletion lifecycle](deletion.svg)

The deletion lifecycle of domain, project, user, vfolder and image is `desired_state` (`ready`, `deleted`, `purged`). No deletion starts by the system itself, so there is no `state` that shows cleanup in progress, and a failed purge keeps `purged` and retries with a growing interval. Only the worker deletes the row.

| Change of `desired_state` | Writer |
|---|---|
| `ready` ↔ `deleted` | api. Finishes inside the delete and restore requests |
| `deleted` → `purged` | api. The purge request. Irreversible, and a repeated request returns the same entity |
| `ready`, `deleted` → `purged` | worker. Children on an owner purge |
| Deletion of a row in `purged` | worker |

| Item | Rule |
|---|---|
| `deleted_at` | Written in the same update as `desired_state`. A CHECK keeps it NULL on `ready` and NOT NULL otherwise. The default list holds rows with `deleted_at IS NULL` |
| Force purge | Writes `force_requested_at` as well |
| Long purge | Read with a partial index on `purged`, and the attempt count and the elapsed time are exported as metrics |
| role, role preset, artifact | No external cleanup, so purge deletes the row inside the request. `desired_state` is `ready` or `deleted` |
| keypair, resource group, container registry | No `desired_state`. purge without soft delete |

Rejected: the `purge_status` and `purge_failed` states. The values of one axis split into two columns, and a Kubernetes Namespace also keeps a failure as a condition, not as a phase.

### Business states and attributes

![States and attributes of user and vfolder](state-entity-values.svg)

Values independent of the deletion lifecycle are in other columns, so they stay after a restore.

| Entity | Rule |
|---|---|
| User | Inactive and email verified are attributes. Login only when `desired_state` is `ready`, the user is active and the email is verified |
| vfolder creation | `state`: the api writes `creating`, and the worker creates or clones it in storage and transitions to `ready` or `failed` |
| vfolder delete | Accepted only when `state` is `ready` or `failed`. 409 during a mount or a clone |
| image | Whether it exists in the registry is not a state |

### Cleanup on purge

![Cleanup order on purge](purging.svg)

The worker does not delete children directly; it changes the `desired_state` of each child to `purged` or `terminated`. When no child is left, it deletes the link rows, the permission node and roles, the retry record and its own row in one transaction.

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
