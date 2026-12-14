---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-02
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

<!-- context-for-ai
type: master-bep
scope: Lease (per entity type, per runtime environment), wake-up, reconciler, transition functions, runtime interface, the observation table and waking, missed report comparison, deletion lifecycle reconcile of the v2 Manager worker
detail-docs: [execution.md, runtime.md, deletion.md]
key-constraints: [The worker takes no external requests and stays inside the Manager network, it does not request the gateway directly and goes through the tunnel of api, the worker does not connect to kube-apiserver directly and runs no informer, the state model is decided by BEP-1084, reports are received by api]
phases: 3
-->

# v2 Worker

## Goals

The v2 Manager worker wakes with Postgres only and reconciles the gap between the requested state and the actual state.

| Goal | Current | Done when | Issue |
|---|---|---|---|
| Lease and wake-up | No worker (`cmd/` holds `doc.go` only) | One worker runs per lease and wakes by NOTIFY and periodic checks | BAI-1016 |
| Reconciler and transition functions | No reconciler frame (`internal/` holds `doc.go`, `dbtest`, `example` only) | Only allowed transitions are recorded with a conditional update | BAI-1016 |
| Runtime interface and fake | No Runtime interface or `runtime/fake` (`internal/`) | Reconciler tests work with the fake runtime | BAI-1016 |
| Missed report comparison | No report comparison (`internal/`) | Missed reports are recovered with a list through the gateway | BAI-1016 |
| Deletion lifecycle reconcile | No deletion reconciler (`internal/`) | Cleans up the children of a purged entity and deletes the row | BAI-1016 |

## Non-goals

- The state model (the split of request, state and report columns): covered by BEP-1084.
- State columns, the shape and recording rules of transition history, import of existing history: covered by BEP-1095.
- Layers, assembly, test kinds: covered by BEP-1085.
- Request handling and event delivery: covered by BEP-1086, report receiving by BEP-1089.
- Gateway tunnels, node agent requests and reports through the tunnel: covered by BEP-1089.
- Scheduling algorithms and moving the idle checker (BEP-1054, BEP-1055): covered by separate BEPs.

## Document Index

| Document | Content |
|---|---|
| [Execution structure](./BEP-1087/execution.md) | lease (per entity type, per environment), wake-up, reconciler loop and transition functions, transitions of run states |
| [runtime](./BEP-1087/runtime.md) | runtime interface and fake, the observation table and waking, missed report comparison |
| [Deletion lifecycle reconcile](./BEP-1087/deletion.md) | Transitions of the deletion lifecycle, business states and attributes, cleanup on purge |

## Implementation Order

1. Execution structure (issue TBD): a worker that holds a lease wakes and runs reconcilers with the fake runtime
2. runtime (issue TBD): session execution on two runtimes through the tunnel of api, recovery of missed reports
3. Deletion lifecycle (issue TBD): a purged entity progresses to row deletion

## References

- BEP-1084 v2 Architecture, BEP-1085 v2 Go Code Structure
- BEP-1089 v2 Gateway and Node Agent Contract
- BEP-1030 sokovan status transitions, BEP-1054 idle checker
- BEP-1061 agent kernel lifecycle, BEP-1069 deletion lifecycle
- Python sokovan: `src/ai/backend/manager/sokovan/`
