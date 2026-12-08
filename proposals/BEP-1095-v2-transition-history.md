---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-04
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Transition History

## Goals

Every entity and field of v2 records changes of its request and state in one common table, and the existing history moves without downtime.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| State columns | No `desired_state` or `state` columns (`migrations/0001_initial_schema.sql`) | The values and allowed transitions of both columns are declared per entity in the domain package | (issue TBD) |
| Common transition history | 5 history tables per entity (`migrations/0001_initial_schema.sql`) | Transitions of every entity and field accumulate in one `transition_history` | (issue TBD) |
| Transition writes | No store function that records a transition (`internal/store`) | The state update and the history insert are recorded in one transaction | (issue TBD) |
| Import of existing history | No copy path (`internal/worker`) | The last 180 days are copied without duplicates after the server starts | (issue TBD) |

## Non-goals

- The split of request, state and observation: covered by BEP-1084.
- The history query API (offset, cursor, merge with observation history): covered by BEP-1086.
- State transitions per entity, the worker loop, the observation table: covered by BEP-1087.
- Records of replica count and revision changes: covered by the audit log.

## Design

### State columns

![State columns and transition history](BEP-1095/transition-history.svg)

A request the worker handles is the `desired_state` column and the current state is the `state` column, and `category` of history tells which state a row is about. Values, allowed transitions and writers (api, worker) are declared in one place, the domain package of the entity, and run entities also have `state_changed_at`. An intermediate value that passes inside one transaction or can be computed from other values is not kept in `state` but in the `phase` of history.

| Entity, field | `desired_state` | `state` |
|---|---|---|
| domain, project, user, image, container registry | `purged`. NULL with no request to handle | `ready`, `deleted`, `purging`, `purged` (recorded only in history, in the transaction that deletes the row; the row never holds it). A container registry has no soft delete, so no `deleted` |
| vfolder | `purged`. NULL with no request to handle | `creating`, `ready`, `failed`, `deleted`, `purging`, `purged` (same as above) |
| session | `running`, `stopped`, `terminated` | `pending`, `reserved`, `preparing`, `creating`, `running`, `stopping`, `stopped`, `terminating`, `terminated`, `cancelled` |
| kernel | None. Follows the session | `pending`, `preparing`, `prepared`, `creating`, `running`, `terminating`, `terminated`, `cancelled` |
| deployment | `ready`, `terminated` | `pending`, `deploying`, `rolling_back`, `ready`, `terminating`, `terminated` |
| replica group | None. The worker decides | `deploying`, `ready`, `terminating`, `terminated` |
| replica | None. The worker decides | `creating`, `running`, `terminating`, `terminated` |

| Criterion for a value of `state` | Example |
|---|---|
| An irreversible task has started | `terminating`, `stopping`, `purging` |
| Stays long and the user needs to know | `preparing`, `creating`, `deploying` |
| Started by the system, not by a request | `stopping` of preemption, `terminating` of a kernel termination |
| A decision or resource occupation differs | `reserved`, `rolling_back` |

Rejected: a jsonb that holds the state and a detailed stage column (`sub_status`). jsonb has no per-key statistics or value validation, and a detailed stage can disagree with the upper state.

### History table

![Example history rows](BEP-1095/history-rows.svg)

The transitions of every entity are recorded in one `transition_history`. The target (`target`) is the entity or field whose state changed. Permission is decided by the entity of the target, and for a field by looking up its owner entity.

| column | Content |
|---|---|
| `id`, `created_at`, `updated_at` | UUIDv7, recording time, time of the last merged consecutive failure |
| `target_type`, `target_id` | The entity or field whose state changed. No FK |
| `category`, `from_state`, `to_state` | One of `desired_state` and `state`, with the previous and next state. Strings in the DB, and only `category` is an enum in the API. A creation has a NULL `from_state`. The history query merges `observed_state` from `runtime_observations`, and this table has no `observed_state` row (BEP-1086) |
| `actor_type`, `actor_id` | `actor_type` is NOT NULL and is `user` or `worker`. `actor_id` is set only for a user. The API is the GraphQL interface `TransitionHistoryActor { type }` with the implementations `TransitionHistoryUserActor { type, userId }` and `TransitionHistoryWorkerActor { type }`, and REST uses `oneOf` with `discriminator: type` |
| `phase`, `result`, `error_code`, `message`, `attempts` | Processing stage, result and reason, attempt count |
| `sub_steps` | jsonb. Detailed records that are not filtered |

| index | Query |
|---|---|
| `(target_id, created_at DESC, id DESC)` | Transitions of a target. An entity with its fields is read with a list of `target_id` |

Rejected: a column that stores the entity for the permission check. On 5 million history rows, a `target_id` list read takes 1ms for a session with 4 kernels and 6ms for a deployment with 2,000 replicas (PostgreSQL 16.3).

### Recording rules

![Order of a transition write](BEP-1095/transition-write.svg)

One store function does the entity update and the history insert in the same transaction, and when the update touches 0 rows it writes no history.

| Item | Rule |
|---|---|
| Condition | The update condition includes the previous state. An update of `desired_state` also includes the current `state` |
| Row count | One per changed column. A creation records the first `state` together with the first `desired_state` when there is one |
| Request | A change of `desired_state` and a `state` the api changed (soft delete, restore) are recorded with the requester. A request that keeps the value is not recorded |
| Purge completion | When the worker deletes a purged row, it records `state` `purging` → `purged` (worker) in the same transaction |
| Merge | `attempts` is raised only when the latest row of the same target and column is a failure with the same phase, previous and next state and error code. A success is not merged |
| Row whose state stays | A failure or the completion of a detailed stage. `from_state` equals `to_state` and the stage is in `phase`. Left out of the query for the time a state was entered |
| Not recorded | Observed values (accumulated separately in `runtime_observations`) and attribute changes. A transition caused by an observation keeps the reason and the observation time in the transition row. Changes of the replica count and the revision go to the audit log. The current state is the entity row and is not decided by history |

### Import and retention

![Import of existing history](BEP-1095/history-import.svg)

The switch creates only an empty `transition_history`, so it ends at once regardless of the existing row count. After the server starts, the worker copies the rows of the 5 existing tables in parts, newest first, and older history is missing from queries until the copy ends.

| Item | Rule |
|---|---|
| partition | Monthly by `created_at`. The primary key is `(created_at, id)`. The worker creates the partition of the next month in advance |
| Automatic deletion | Off by default. When on, a partition whose last `updated_at` is past the retention period is dropped whole |
| Copy | Rows whose `created_at` is in the last 180 days (a setting can shorten or turn it off). Commits every 10,000 rows, records the position and resumes. No duplicates when run again |
| Values | Existing `lifecycle` records and the `health` category records of a replica (formerly route) are copied as `state`, keeping the existing ids. The `health` category names the handler that ran, and its `from_status` and `to_status` are the lifecycle status of the route and hold no health value. Lowercased and converted by the table below. The requester is not guessed. The `sub_status` of a replica (formerly route) is not copied; `phase` moves as is |
| Skipped rows | Sync records, the scaling category, values not in the declaration (`ERROR`, `PREEMPTED`, `SCALING`, etc.), success rows whose converted previous and next state are equal, and `health` category rows of a replica whose previous and next state are equal (`running` → `running` of the health check). The skipped count is logged |
| Order | `created_at`, `id`. Ids before 26.9 are UUIDv4 |
| Later changes | Only nullable columns or columns with a constant default are added. No migration updates existing rows |

| Existing value | New value |
|---|---|
| `SCHEDULED`, `PULLING`, `PREPARED` of session | `preparing` |
| `DEPRIORITIZING` / `RESCHEDULING` of session | `pending` / `stopping` |
| `destroying`, `destroyed` of deployment | `terminating`, `terminated` |
| `rolling`, `stable`, `draining`, `drained` of replica group | `deploying`, `ready`, `terminating`, `terminated` |
| `provisioning` / `failed_to_start` of replica (formerly route) | `creating` / `terminated`, result `failure` with the start failure error code |

Rejected: copy everything at once inside the switch migration. The downtime grows with the row count.

## Impact

- Performance: every state update adds a history insert in the same transaction.
- Index: the default list and states with few rows use partial indexes.
- Operators: after the switch, older history is missing from queries until the copy ends.

## Implementation Order

1. State columns and transition writes: `transition_history` and the transition functions of the store
2. Import of existing history: the worker copies the last 180 days in parts
3. Drop of the existing tables: in the release after the copy is confirmed

## References

- [BEP-1084](BEP-1084-v2-architecture.md): split of request, state and observation
- [BEP-1086 operations](BEP-1086/operations.md): history query
- [BEP-1087 execution structure](BEP-1087/execution.md): state transitions and the reconciler loop
- [BEP-1087 runtime](BEP-1087/runtime.md): observation table and observation history
