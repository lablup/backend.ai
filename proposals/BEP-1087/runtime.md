<!-- context-for-ai
type: detail-doc
parent: BEP-1087 (v2 Worker)
scope: runtime interface, fake runtime, a worker that wakes by reading the report table, missed report comparison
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
| Events | Deliver changes of the report table to the reconciler |

### Waking by the report table

![Worker woken by the report table](gateway-report.svg)

BEP-1089 covers receiving reports and writing the report table. The worker reads the values that api received through the tunnel and wrote to the report table, with NOTIFY and a periodic check, and puts them in the reconcile queue. It does not connect to kube-apiserver directly and runs no informer.

| Item | Rule |
|---|---|
| Report path | Report receiving of BEP-1089 (the same for bare-metal and Kubernetes) |
| Wake-up | Changes of the report table arrive by NOTIFY, and the periodic check is the safety net |

### Missed report comparison

![Missed report comparison](missed-reports.svg)

Reports from the gateway can be missed when delivery is cut. The worker periodically, and also when it reconnects a gateway or node, takes the runtime list through the gateway (a list for Kubernetes), compares it with the observed values of the report table and records the differences with the same conditional upsert.

| Item | Rule |
|---|---|
| Comparison target | The kernel state of the runtime list and the observed values of the report table |
| Recording | Applied only when `observed_at` is newer |
