<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: lease (per entity type, per runtime environment), wake-up, reconciler loop, transition functions
depends-on: []
-->

# BEP-1087: Execution structure

## Design

### lease and single execution

![Lease and single execution](lease.svg)

A row of the `leases` table lets only one worker run per lease, where reconcilers that use only the DB (scheduling, quota, deletion lifecycle) have one lease per entity type so that the types are spread over several workers, and reconcilers that call a runtime environment (a site, a registered cluster) have one lease per environment so that a failure in one environment does not affect reconcile in the others. Acquiring is one conditional update that raises `term` on an expired row, and when the lease expires without a renewal, only the reconcilers of that lease stop.

| Item | Rule |
|---|---|
| `leases` row | Name, holder, `term`, expiry time |
| lease scope | Per entity type for reconcilers that use only the DB, per environment for reconcilers that call that environment, one per site and registered cluster |
| Distribution | A worker tries to acquire a free lease after a delay proportional to the number of leases it holds or is acquiring. When workers try at the same time, the worker that holds fewer tends to acquire first. A held lease moves only when it expires or is released |
| Acquire | A conditional update that raises `term` on an expired row |
| Renewal failure | Stops the reconcilers of that lease once it expires without a renewal |
| Recording | The condition of a transition does not include `term` (no fencing). The row lock on `state = from` applies a transition once. `term` is the condition of renewal and release |
| Process | The worker process stays inside the Manager network |

### Wake-up

![Wake-up](wakeup.svg)

The api commits the write transaction and then sends NOTIFY in a separate transaction, and the worker receives it on a direct connection used only for LISTEN and reads the candidates at once. A shutdown between the commit and NOTIFY or a broken connection loses the signal, so the periodic check is the safety net, and after reconnecting the worker checks all candidates. Every query and LISTEN of the worker connects to the primary (BEP-1094).

| Item | Rule |
|---|---|
| NOTIFY content | Entity kind only. Each api server merges the signals of one kind within 50ms into one |
| LISTEN | A direct connection separate from the connection pool |
| Periodic check | A candidate query per entity kind every 5 seconds |

Rejected: NOTIFY inside the write transaction. Commits serialize and the throughput of 64 concurrent writes drops from 20,865 tps to 1,206 tps, while 200 per second after the commit gives 19,303 tps (PostgreSQL 16.3, no LISTEN connection).

### Reconciler loop and transition functions

![reconciler loop](reconcile-loop.svg)

![Flow of a session termination](terminate-flow.svg)

![Roles in the reconcile contract](reconcile-contract.svg)

The worker repeats three steps: transition, trigger and observation. A transition is decided only from values in the DB (observation, request, worker decision, time) and committed first, and an external call after the commit only starts the work without waiting for completion, and its response causes no transition. Each state has one task: `running` → `terminating` is only a transition, and the kernel deletion is requested in `terminating`.

| Step | Rule |
|---|---|
| Candidate | Each transition is looked up and applied on its own, so the states do not wait for each other. The transition condition is decided again from the current values every time: the gap between request and state, the gap between state and observation, time (timeout, termination grace, next attempt time). Each transition declares its condition and index, and at most 100 rows are read per transition. Several transitions with the same start state and requested state can be declared, told apart by `phase`. When several conditions match, one applies in this order: forced termination, user request, kernel termination, failure, timeout, normal progress. A later transition leaves the rows that match an earlier condition out of its lookup, so it does not run while an earlier one waits for its retry. The kernel, replica group and replica declare a transition by the start state and the condition alone |
| Transition | The entity declares the transition table and the store applies one transition in one transaction: a batch update (or delete) that checks `WHERE state = from` and the condition of the transition again, without the rows that match an earlier condition, and the history of the changed rows. Only declared transitions are allowed. A row that did not change is stale and is read again |
| Trigger | The action of a state with no matching transition requests in parallel after the commit and checks only acceptance. Concurrent calls are limited per execution environment |
| Trigger failure | Keeps `state` and requests again at the next attempt time. An error to give up on is stored and read by the next transition |
| Retry record | `attempts` of the failure row of the transition record (BEP-1095). The next attempt time is computed only from the failures of the same `phase` since the row entered its current state, so the retry interval grows separately for each transition. The `reconcile_retries` table of the first design is not used (`internal/reconcile/KNOWLEDGE.md`) |
| Observation | The api records the gateway reports in the observation table (runtime, BEP-1089) |
| Continuation | The worker that committed a transition handles the next step at once without waiting for the periodic check |

| Batch handling | Rule |
|---|---|
| Lock | Taken with `FOR UPDATE SKIP LOCKED` and held only in the transition transaction. The same row is handled in only one place at a time |
| Failure of a batch update | Split and retried so that only the failing rows remain |
| session with several kernels | The observed values of the kernels are aggregated per session before the transition |
| Resource allocation | Released after observing that the kernel is gone |
| Kubernetes deletion | `deletecollection` by label per session. A batch session deletes the Job. Remaining Pods are confirmed by observation |
| Kubernetes creation | One object at a time. Starts with a small batch, grows it on success and defers the rest on failure |
| Size | The batch size and the concurrent call count are `Options` values |

Rejected: one transition per start state that picks the end state in code. It reads every running session each time even when nothing changes.

Rejected: change sequence numbers (`intent_seq`, `reconciled_seq`) and a separate progress table. Finding the gap directly with a partial index costs less (PostgreSQL 16.3, 0.3ms or less on 1 million rows), and the condition is decided again every time, so no sequence number is needed. An update without a transition condition is also rejected: it cannot reject a late report or the write of a second worker taking precedence over the latest state.

### Transitions of run states

![State transitions of a session](state-session.svg)

![State transitions of a deployment](state-deployment.svg)

On a terminate request the api writes only `desired_state = terminated` (the update condition includes `state`), and the worker transitions through `terminating` to `terminated`. A request for the value already set succeeds and a request that is not allowed gets 409, and a failed session or replica is told apart by `terminated` and the result `failure`, with no `error` state. Detailed stages are not stored; the worker computes them from the values below, with the same result when run again.

| Request, event | `desired_state` | `state` |
|---|---|---|
| session creation | `running` | `pending` → … → `running` |
| session stop | `stopped` | `pending` and `reserved` go to `stopped` at once, others `stopping` → `stopped` |
| session start | `running` | `stopped` → `pending`. From `stopping`, `pending` after the cleanup |
| session terminate | `terminated` | `pending` and `reserved` go to `cancelled`, `stopped` to `terminated`, others `terminating` → `terminated` |
| Rerun of a session after preemption | Unchanged | `stopping` → `pending` |
| Preemption termination, idle expiry, kernel termination | Unchanged | `terminating` → `terminated` |
| deployment creation, terminate, revision activation | `ready`, `terminated`. Activation changes only the target revision | `pending` → `deploying` → `ready`, on failure `rolling_back` → `ready`. Terminate is `terminating` → `terminated`. The replica group handles replica count changes |

| Item | Rule |
|---|---|
| `terminating`, `stopping` | Mean that an irreversible cleanup has started. `terminating` runs to the end and rejects start and stop. `stopping` goes to `stopped` or `pending` by `desired_state` after the cleanup, and to `terminating` on a terminate request |
| Rerun | Start after stop, rerun after preemption and retry after failure all end the previous kernels as `terminated` and create new kernel rows and ids. The session id stays. Reports of the previous run do not mix into the new kernels |
| Force terminate | Writes `force_requested_at` as well. The worker ends the session and the kernels as `terminated` without external calls and releases the resources. The leftover object cleanup cleans the execution environment (runtime) |
| session | stop and start apply to an interactive session that has not ended; the implementation is a follow-up. `reserved` reserves resources and waits for preemption to end, and the reservation is released in the same transaction when it ends. Kubernetes skips `preparing` and kubelet pulls the image |
| deployment, replica group, replica | deployment handles rollout, replica group handles scaling. A deployment with a terminate request rejects activation and replica count changes. The health of a replica is the `observed_state` of its `health_check` external object, and the worker decides transitions and `traffic` from it. `traffic` is a target value |
| Detailed stages | session ready: every kernel is `prepared`. replica ready: `state` of the session, the connection target recorded in `runtime_objects`, health. replica termination: traffic target, termination grace from `state_changed_at`. Rollout: `state` of the target replica group, traffic ratio, primary group. Scaling: gap between the target and actual replica count. [BEP-1110](../BEP-1110-v2-runtime-interface.md) replaces the rules that treat a replica as a session |
| Timeout | `state_changed_at` of the entity that started the stage. Not decided by history |

Rejected: change only `desired_state` and compute whether termination is in progress for display. A termination the system starts keeps `desired_state` as `running`, so it cannot be told apart, and a kernel that disappears during cleanup is taken for an abnormal termination.
