<!-- context-for-ai
type: detail-doc
parent: BEP-1089 (v2 Gateway and Node Agent Contract)
scope: worker requests (including app start and stop) and the api tunnel relay, the gateway tunnel and connection row, the node agent connection, request relay of the cluster gateway
depends-on: []
-->

# BEP-1089: Requests and connections

## Design

### Worker requests

![Requests from the worker to the node agent](requests.svg)

The worker does not request a gateway directly: it sends an internal HTTP request to the Manager api replica that holds the tunnel connection of that gateway, the replica forwards it to the gateway over the tunnel, and the gateway delivers it to the node over the WebSocket the node agent opened. The api relay forwards worker requests and is not a call inside user request handling. A work request returns only an acknowledgement (ack) at once and progress and results arrive as reports (BEP-1061), and only the Manager holds the authority over state transitions.

| Request | Response | Note |
|---|---|---|
| Image pull | ack | Progress and result are reports |
| Kernel create | ack | The object name in the request (made from the target id) is the container name and label. Idempotent by name, success if it already exists |
| Kernel delete | ack | Success for a missing kernel too |
| Kernel list | List | Self-describing by label, used for missed-report comparison and recovery (BEP-1087) |
| Capability query | List | Whether optional features such as commit are supported |
| Route set delivery | ack | The route set and version the worker sends, applied by the gateway as an Envoy configuration file (the reports and Envoy configuration document) |
| App start, app stop | ack | The node agent forwards it to the kernel entrypoint socket of the kernel, the result is a report (BEP-1090) |

### Gateway tunnel and node agent connection

![Gateway tunnel and node agent connection](connection.svg)

The gateway opens a WebSocket tunnel to the Manager api first (a component token over TLS), and the node agent opens a WebSocket to the gateway first and sends its agent id and capabilities. The side that opens the connection first is the inner side, so nodes and sites behind NAT work, and requests and reports travel over the same tunnel. The load balancer is L4 TCP passthrough, and splitting out tunnel-only api replicas is later work.

| Item | Rule |
|---|---|
| Connection direction | node agent → gateway → api. The gateway does not connect to nodes and the api does not connect to gateways |
| Connection row | The gateway connection row in `service_catalog`: gateway id, api replica id, internal address, connection generation, heartbeat time. The worker uses it to find the replica that holds the connection |
| Reconnection | When the same gateway connects again, the generation is raised to replace the previous connection, and responses and reports of a connection whose generation is not current are dropped. A node agent that reconnects with the same agent id also replaces its previous connection |
| No connection | The api returns a failure at once, and the reconcile of the worker retries |
| Duplicate request | Work requests carry an idempotency key, and the gateway ignores a request with a key it has seen |
| api replica down | The connection row is ignored once its heartbeat expires |
| Node agent registration content | Agent id, capabilities. The identity is the row id of the component token (the registration and authentication document) |

### Request relay of the cluster gateway

![Request relay of the cluster gateway](cluster-gateway.svg)

The cluster gateway is one per cluster and holds no state, and it relays the kube API requests of the worker, received over the tunnel it opened to the api first, to the kube-apiserver of the cluster. It sends the watch results of managed-label objects to the api over the same tunnel, and the worker connects to neither the gateway nor the kube-apiserver directly. Cluster credentials exist only as a ServiceAccount inside the cluster.

| Item | Rule |
|---|---|
| kube API request | worker → api replica → tunnel → cluster gateway → kube-apiserver. Object create, delete, list and HTTPRoute writes |
| Watch result | Changes of managed-label objects go to the api over the tunnel (the reports and Envoy configuration document) |
| Missed-report comparison | The worker compares with a list that passes through the tunnel (BEP-1087) |
| App start, app stop | The cluster gateway forwards it using the Pod port and token of the kernel entrypoint, the result is a report on the same tunnel (BEP-1090) |
| State | None. One per cluster |
