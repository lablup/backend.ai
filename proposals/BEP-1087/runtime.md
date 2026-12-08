<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: runtime interface, fake runtime, the observation table and a worker woken by its changes, missed report comparison
depends-on: [execution.md]
-->

# BEP-1087: runtime

## Design

### runtime interface and fake runtime

![runtime calls and reports](runtime.svg)

The `reconcile` package defines the Runtime interface and the implementations live under `runtime` (BEP-1085). The difference between the two implementations and the Kubernetes object mapping are in BEP-1084. Neither implementation connects to the gateway directly (the agent gateway for bare-metal, the cluster gateway for Kubernetes): requests go to the Manager api replica that holds the gateway connection and the replica forwards them through the tunnel (BEP-1089). The acknowledgement and idempotency rules of a job request follow the request contract of BEP-1089, and `runtime/fake` is used in reconciler tests under the same contract.

| Operation | Rule |
|---|---|
| Prepare, create, delete | The request contract of BEP-1089. The result arrives as a report |
| List | Returned in the response, used for missed report comparison and recovery |
| Errors | Distinguishes errors to retry from errors to give up and returns them to the reconciler. An immediate failure that api returns because there is no gateway connection is an error to retry |
| Events | Deliver changes of the observation table to the reconciler. A state transitions by this value, not by the response |

### Observation table

One `runtime_objects` row per external object (Pod, Service, PVC, Job, Deployment, container, storage job, health check) links it to our target (an entity or a field) and holds the latest observed values. When the observed state changes, a row is added to `runtime_observations`.

| `runtime_objects` column | Content |
|---|---|
| `id` | primary key |
| `external_kind`, `external_id` | Kind of the external object and its name inside the execution environment. A health check is `health_check` with the replica id, and its target is the replica. For an object we create, the name is made from the target id and put in the creation request. The id the execution environment assigns (Kubernetes UID, container id) is in the jsonb |
| `target_type`, `target_id` | Our target |
| `observed_state`, `observed_at` | The observed state converted to a common value and the observation time. For a health check, the check result (healthy, unhealthy, etc.). NULL before the first report |
| `observed` | jsonb. All received values. Go reads and writes it only through a struct per execution environment |

| Item | Rule |
|---|---|
| Constraints | unique `(external_kind, external_id)`. unique `(id, target_type, target_id)` for the FK. index `(target_type, target_id)` |
| Registration | The worker inserts the row in the transition transaction that decides to request the external object, and requests with the same name after the commit. The execution environment rejects a duplicate name, so the request is idempotent. For a health check, the row is inserted in the transition transaction in which the replica becomes `running` and starts the check. When the replica becomes `terminating`, the worker asks for the check to stop, and a health observation that arrives later does not drive a transition |
| Objects we do not create | A Pod that a Deployment or a Job creates is registered by the api on the first report after checking its owner by the managed label, with the replica group or the session as the target. The worker decides the replica |
| Report recording | The api finds the row by `(external_kind, external_id)`, overwrites the latest values only when `observed_at` is newer, and adds a row to `runtime_observations` when `observed_state` changes. One transaction |
| Observation history | `runtime_observations`: `id`, `created_at`, `runtime_object_id`, `target_type`, `target_id`, `observed_state`, `observed_at`, `observed`. Composite FK `(runtime_object_id, target_type, target_id)` → `runtime_objects(id, target_type, target_id)`, `ON UPDATE CASCADE`, `ON DELETE CASCADE`. index `(target_id, created_at DESC, id DESC)` |
| Query | Shown in the same history query as the transition history with `category` `observed_state`. `transition_history` has no `observed_state` row; it comes from `runtime_observations`. Sorted by the recording time `created_at` and `id` (BEP-1086) |
| Deletion | The mapping row and the observation history are deleted when the target is purged. Before that, observation history is deleted by the retention setting |

Rejected: a 1:1 report table per target, observation columns on the target row. One target has several external objects (Pod, Service, PVC), and a Pod that a Kubernetes Deployment creates cannot be linked to a replica.

### Observation receipt and missed report comparison

![Worker woken by the observation table](gateway-report.svg)

![Missed report comparison](missed-reports.svg)

BEP-1089 covers receiving reports, and the worker reads the values the api wrote to the observation table with NOTIFY and a periodic check, without connecting to kube-apiserver directly or running an informer. Reports from the gateway can be missed when delivery is cut. The worker periodically, and also when it reconnects a gateway or node, takes the runtime list through the gateway (a list for Kubernetes), compares it with the latest observed values of `runtime_objects` and records the differences with the same conditional upsert.

| Item | Rule |
|---|---|
| Report path | Report receiving of BEP-1089 (the same for bare-metal and Kubernetes). A health check is reported by the agent on bare-metal and by the cluster gateway on Kubernetes, with the same kind and the same record |
| Wake-up | Changes of the observation table arrive by NOTIFY, and the periodic check is the safety net |
| Comparison target | The state of the external objects in the runtime list (a health check with its replica id and last result) and the latest observed values of `runtime_objects` |
| Recording | Applied per external object only when `observed_at` is newer |
| No report | Not taken as gone. Recorded only when confirmed by a termination report or a successful list |

### Leftover object cleanup

Force terminate, a stopped worker or a lost connection to the execution environment can leave objects in the execution environment. The worker finds leftover objects with the same list as the missed report comparison and deletes them.

| Item | Rule |
|---|---|
| Target | `health_check` is excluded because it has no managed label. An object with the managed label whose own `runtime_objects` row is missing or whose target has ended. A Pod that a Deployment or a Job creates only when the row of its owner (replica group, session) label is also missing or ended |
| Wrong deletion | The worker inserts the row and commits before the creation request, so a new object always has a row |
| Period | Periodically, and when a gateway or node reconnects |
| Escalation | On Kubernetes, an object still present the set time after its `deletionTimestamp` is deleted again with `gracePeriodSeconds=0`. Also applies to deletion in a normal termination. On bare-metal the node agent kills after the stop timeout |
| Not connected | Cleaned up after reconnecting |
| Resources | Force terminate releases the resources in the DB first, so a new kernel can be placed before the cleanup. On Kubernetes, kube-scheduler keeps counting the resources of a Pod being deleted |
| Mapping row | Kept until the target is purged, for the observation history |
