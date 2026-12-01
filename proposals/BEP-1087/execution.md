<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: lease (global, per runtime environment), wake-up, reconciler loop, transition functions
depends-on: []
-->

# BEP-1087: Execution structure

## Design

### lease and single execution

![Lease and single execution](lease.svg)

The `term` of the `leases` table lets only one worker run per lease, where reconcilers that use only the DB (scheduling, quota, deletion lifecycle) use one global lease and reconcilers that call a runtime environment (a site, a registered cluster) have one lease per environment so that a failure in one environment does not affect reconcile in the others. Acquiring is one conditional update that raises `term` on an expired row, and if renewal fails, only the reconcilers of that lease stop before expiry. A transaction that records state includes in its condition that its own `term` is the current value.

| Item | Rule |
|---|---|
| `leases` row | Name, holder, `term`, expiry time |
| lease scope | Global for reconcilers that use only the DB, per environment for reconcilers that call that environment, one per site and registered cluster |
| Acquire | A conditional update that raises `term` on an expired row |
| Renewal failure | Stops the reconcilers of that lease before expiry |
| Recording | The condition of a transition function includes a matching `term` |
| Process | The worker process stays inside the Manager network |

### Wake-up

![Wake-up](wakeup.svg)

api sends NOTIFY inside the transaction that records the intent, and the worker receives it on a direct connection used only for LISTEN. NOTIFY is lost while the connection is down, so the periodic check is the safety net, and after reconnecting it checks all candidates.

| Item | Rule |
|---|---|
| NOTIFY content | Entity kind and id |
| LISTEN | A direct connection separate from the connection pool |
| Periodic check | A candidate query per entity kind |

### Reconciler loop and transition functions

![reconciler loop](reconcile-loop.svg)

A reconciler per entity kind finds rows whose `reconciled_seq` is lower than `intent_seq` and handles them one at a time, and the same row is handled in only one place at a time. A reconciler returns only the result of the runtime call, and the loop classifies retry, expiry and give-up (BEP-1030). State is recorded only through transition functions of the transitions each entity declares, and a conditional update that touches 0 rows means the other side changed it first, so it is handled as stale, not as a failure.

| Item | Rule |
|---|---|
| Candidate | A row with `reconciled_seq < intent_seq`. The intent, state and report columns are in BEP-1084 |
| Per-row handling | Take a candidate row with `FOR UPDATE SKIP LOCKED` and handle one at a time |
| Result classes | success, retry, expired, give up |
| Transition function | Called only for a declared `(from, to)`, a conditional update with `WHERE status = from` |
| Recording | history and the event row in the same transaction |

Rejected: an update without a transition condition. It cannot reject a late report or the write of a second worker taking precedence over the latest state.
