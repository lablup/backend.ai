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
scope: the tunnel that a gateway opens first to the Manager api and its connection row, requests from the worker through the api tunnel and the agent gateway to the node agent, relay of kube API requests by the cluster gateway, reports of the two gateways arriving over the tunnel, node agent connection, component registration and component token authentication, Kubernetes cluster installation, Envoy configuration file replacement
detail-docs: [requests.md, webhook.md, registration.md]
key-constraints: [the worker does not receive external requests and does not request a gateway directly, a worker request is forwarded over the tunnel by the api replica that holds the gateway connection (not an external call inside user request handling), reports are received by the Manager api, the node agent connects to the gateway first, the gateway opens the tunnel to the Manager api first and authenticates with a component token, the cluster gateway is stateless, only the Manager holds state authority]
phases: 5
-->

# v2 Gateway and Node Agent Contract

## Goals

The agent gateway of a bare-metal site and the cluster gateway of a Kubernetes cluster open a tunnel to the Manager api first and deliver worker requests to the execution environment, the reports of the environment reach the Manager api over the same tunnel, and the connections are authenticated with component tokens.

| Goal | Current | Done when | Issue |
|---|---|---|---|
| Delivery of worker requests | No gateway or node agent exists (`cmd/` has only `doc.go`) | The worker's pull, create, delete, list, and app start and stop requests run on the node agent through the api tunnel and the agent gateway, and kube API requests and app start and stop run in the cluster through the api tunnel and the cluster gateway | BAI-1727 |
| Gateway tunnel and node agent connection | No connection contract exists (`api/legacy/` has only schema files) | A node behind NAT connects to the gateway, and the tunnel connection row of the gateway is registered in service_catalog | BAI-1727 |
| Report path | No Go path receives reports of node agents and clusters (`cmd/` has only `doc.go`) | Reports of the node agent and watch results of the cluster gateway pass through the tunnel and the api applies them to the observation table | BAI-1727 |
| Registration and component token | No join token or component token issuance exists (`cmd/` has only `doc.go`) | A component registered with a join token connects with a component token and the api verifies its identity | BAI-1727 |
| Envoy configuration file replacement | No site Envoy configuration path exists (`cmd/` has only `doc.go`) | The agent gateway applies routes by replacing a file | BAI-1727 |

## Non-goals

- The worker reconciler, the runtime interface and the missed-report comparison: covered by BEP-1087.
- The state model and the observation table: covered by BEP-1084 and BEP-1087.
- Route content, ext_authz and port modes: covered by BEP-1092.
- Kernel entrypoint and authentication: BEP-1090, accelerators: BEP-1091, multi-node network: BEP-1079.
- The body HMAC of external webhooks: covered by BEP-1088.
- Agent gateway redundancy, a tunnel-only api replica split, mTLS and a private CA: handled later.
- Reports of the Storage Proxy: covered by a v2 Storage Proxy BEP to be added later.

## Document list

| Document | Content |
|---|---|
| [Requests and connections](./BEP-1089/requests.md) | worker → api → agent gateway → node agent requests, the gateway tunnel and connection row, the node agent connection, request relay of the cluster gateway |
| [Reports and Envoy configuration](./BEP-1089/webhook.md) | Reports of the two gateways arriving over the tunnel, Envoy configuration file replacement |
| [Registration and authentication](./BEP-1089/registration.md) | Authentication paths, join token and component token, identity verification, Kubernetes cluster installation |

## Impact

- Customer clusters: installing one chart and registering a join token are required.
- No L7 load balancer that terminates TLS sits between components (L4 TCP passthrough).
- The api tunnel relay forwards worker requests, not an external call in user request handling (BEP-1086).
- An api replica maintains the gateway tunnel connections and the heartbeat of the connection row.

## Implementation Order

1. Contract (issue TBD): OpenAPI and WebSocket messages for tunnels, connections, registration and file replacement
2. Agent gateway (issue TBD): tunnel, connection row, request and report delivery, Envoy configuration file replacement
3. Node agent (issue TBD): container execution and reports on the node
4. Cluster gateway (issue TBD): kube API relay, watch result reports, chart
5. Registration and authentication (issue TBD): join token, component token issuance, identity verification

## References

- BEP-1084 v2 Architecture, BEP-1087 v2 Worker, BEP-1092 v2 App Access
- BEP-1057 Agent Redesign, BEP-1061 Kernel Lifecycle, BEP-1079 VXLAN Overlay
- BEP-1088 Extension Points, BEP-1090 v2 Kernel Entrypoint
- RPC surface of the Python agent: `src/ai/backend/agent/server.py`
- Join methods of kubeadm, k3s and Teleport
