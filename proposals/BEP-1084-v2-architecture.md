---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-11-30
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Architecture

## Goals

Rewrite the v2 Manager api, worker, agent gateway, cluster gateway, node agent, Storage Proxy and kernel entrypoint in Go, run sessions on bare-metal and Kubernetes through the same sokovan flow, connect the components only through HTTP, WebSocket and Postgres, and authenticate them with component tokens.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Component layout, gateway connection and service registration | No separate api, worker, gateway, node agent or kernel entrypoint (`cmd/` has only `doc.go`) | Components start without Valkey, etcd or MQ and register over HTTP, and a worker inside the Manager network runs one session end to end through the gateway tunnel of the api on Kubernetes clusters (remote ones included) and bare-metal sites | BAI-1012, BAI-1013 |
| Authentication between components | No component token authentication (Python uses ZeroMQ CURVE between manager and agent and a shared secret header from manager to Storage Proxy: `rpc_auth_manager_public_key` in `src/ai/backend/agent/config/unified.py` and the shared secret in the storage configuration) | A component registers with a join token and its connections authenticate with a component token | BAI-1013 |
| Runtime interface and Kubernetes object mapping | No runtime interface or Kubernetes object mapping (`internal/` has only `doc.go`, `dbtest` and `example`) | Sessions of both runtimes run through the same sokovan calls and the objects are created as specified | BAI-1013 |
| State model and worker execution | No columns that split request, state and report, and no independent worker (`internal/` has only `doc.go`, `dbtest` and `example`) | Request, state and report are split, and a worker wakes with Postgres alone and runs | BAI-1013 |
| API, state change reads, SSO and TOTP | No Go implementation that serves GQL and REST v2 with the same DTO or SSO login (`api/legacy/` has only schema files, `cmd/` has only `doc.go`) | GQL and REST v2 are served with the same DTO, clients poll queries to receive state changes, and SSO login and TOTP work (BEP-1101) | BAI-1012, BAI-1013, BAI-2489 |
| App access | No Envoy configuration or ext_authz path (`cmd/` has only `doc.go`) | Apps are reached through Envoy Gateway per cluster on Kubernetes and the site Envoy on bare-metal | BAI-1013 |
| Upload and download | No Go Storage Proxy (`cmd/` has only `doc.go`) | The Go Storage Proxy handles upload and download with file tokens the api signs | BAI-1014 |

## Non-goals

- Details of API, worker, extension points, gateway contract, entrypoint, accelerators, app access: BEP-1086 to 1092.
- Storage Proxy details: a v2 Storage Proxy BEP to be added later covers them.
- Branch and transition: BEP-1083 covers them.
- Go code structure: BEP-1085 covers it.
- Go CLI: a separate Epic covers it.
- account manager, image commit, automatic rollback and code execution (session execute): excluded from the first release.
- Kueue integration, agent gateway redundancy, some accelerators, mTLS and a private CA: follow-ups.

## Design

### Components and connections

![v2 components](BEP-1084/bep-components.svg)

The worker and Postgres stay inside the Manager network, and one gateway per execution environment first opens a WebSocket tunnel to the Manager api (a component token over TLS), so the worker sends requests to the api replica holding the tunnel and that replica forwards them. Components use only HTTP requests, WebSocket and Postgres wake-ups with no MQ, Valkey or etcd, and the api receives the reports of the gateways and Storage Proxy while the worker takes no external request.

| Component | Role |
|---|---|
| WebUI static container | Serves `index.html`, configuration and static files. Bare-metal uses the same static image |
| Manager api | Operations under `/api` (GQL, REST v2) and file token signing (BEP-1086), report receipt, gateway tunnel termination and worker request relay (BEP-1089), ext_authz (BEP-1092) |
| Manager worker | sokovan, reconcilers, runtime interface (BEP-1087), HTTPRoute records (BEP-1092). It does not connect to the gateway or kube-apiserver directly and runs no informer |
| gateway, node agent | One gateway per execution environment. A bare-metal site has an agent gateway and one node agent per node, a Kubernetes cluster has a cluster gateway (one per cluster, stateless) (BEP-1089, BEP-1079) |
| kernel entrypoint | A static Go binary resident in every kernel. Startup setup, app start and stop, command execution (BEP-1090) |
| Storage Proxy | vfolder directories, quota, file transfer (directly with the client). Details in a v2 Storage Proxy BEP to be added later |
| Envoy | App access. Envoy Gateway per registered Kubernetes cluster, the site Envoy on bare-metal (BEP-1092) |

| Connection | Method |
|---|---|
| Environment → Manager | The WebSocket tunnel a gateway opens to the api first (the connection row is in `service_catalog`). On bare-metal, node agent → agent gateway (WebSocket, the node connects first) → tunnel. On Kubernetes, the cluster gateway reports the watch results of managed label objects through the same tunnel |
| Worker → environment | The worker sends an internal HTTP request to the api replica that holds the gateway connection, and the replica forwards it through the tunnel to the gateway (kernel pull, create, delete, list, app start and stop). The cluster gateway relays the kube API requests of the worker. The worker requests Storage Proxy directly |
| Storage Proxy → Manager | The Manager api receives the completion report |
| Service discovery | One `service_catalog`. A component registers over HTTP and refreshes periodically. A component inside the Manager cluster registers its Kubernetes Service DNS. A gateway is registered by its tunnel connection row (BEP-1089) |
| File access | The client requests Storage Proxy directly with a file token for upload, download and file listing. The worker reads the model definition and the client reads the task log |
| Authentication | Connections between components use a component token over TLS, an external webhook an HMAC of the body (BEP-1088). Registration and identity check: BEP-1089, kernel entrypoint: BEP-1090 |
| Metrics | Prometheus scrape. A site behind NAT uses remote_write from a Prometheus agent inside the site |

Rejected: a separate RPC such as Callosum or gRPC, since one HTTP contract serves both bare-metal and Kubernetes.

### Runtime interface and two implementations

![runtime interface and two implementations](BEP-1084/bep-runtime.svg)

sokovan makes the calls and receives the kernel reports, and only the implementation below is chosen by the runtime kind (`driver`) of the resource group. On bare-metal sokovan picks the node; on Kubernetes it handles only quota, fair share and admission, sends a request only when a node has room by its remaining resources and passes its pick only as a preferred condition, and kube-scheduler picks the node.

| Operation | bare-metal | Kubernetes |
|---|---|---|
| Image preparation | The node agent pulls | kubelet pulls. Images are not pre-pulled to nodes, and Node `status.images` (read with a list through the cluster gateway) is only a placement hint |
| Kernel creation | The node agent creates the container through the agent gateway (BEP-1089) | The objects below are created through the cluster gateway, and several Pods are placed as a gang with the Workload API |
| Kernel deletion, list | The node agent through the agent gateway | Objects are deleted through the cluster gateway and listed by label |
| Image commit | The node agent commits | Not supported in the first release, reported as a capability |
| Report | The agent gateway reports over the tunnel and the api records it (BEP-1089) | The cluster gateway reports the watch results of managed label objects through the same tunnel (BEP-1089) |
| Agent id | The configured id | `<cluster reference>_<node name>` |
| Device | The accelerator plugin of the node agent (Go, CDI, BEP-1091) | DRA and the vendor driver, slot → device class mapping. Partitioned GPUs follow BEP-1091 |

| Backend.AI unit | Kubernetes object |
|---|---|
| interactive session | Pod |
| batch session | Job |
| Replica group | Deployment + Service, drain through a readinessGates condition. [BEP-1110](BEP-1110-v2-runtime-interface.md) replaces this termination with preStop |
| deployment | HTTPRoute, the group ratio as backendRefs weight |
| Revision | The ReplicaSet of the group Deployment, the revision id in a Pod template annotation |

Rejected: a CRD and an operator, since the Manager DB is the only source of truth and the stateless cluster gateway fits that principle.

### State and events

![State and event path](BEP-1084/bep-events.svg)

The Manager DB is the only source of truth, and entities are split into reversible resources (domain, project, user, vfolder, image) and runs (session, deployment). A transition that ends inside the request (soft delete, restore) is changed by the api in `state` directly, and for a request the worker handles (purge, terminate, stop, start) the api writes only `desired_state` and the worker transitions `state`. Both change through allowed transition functions and conditional updates, the report receipt path of the api writes reports of execution environments separately to the observation table, and the api writes only to the DB and reads only the DB when it answers a request.

| Item | Rule |
|---|---|
| `desired_state` | The target state of a request the worker handles. Only on entities, written by the api. The worker writes it only for child entities on an owner purge. NULL on a resource with no request to handle. Fields (kernel, replica group, replica) and role, role preset and artifact have none |
| `state` | The current state. The worker transitions it from the request and the observation, and the api writes the first value on creation and a transition that ends inside the request (soft delete, restore) |
| Targets and attributes | Replica count, target revision and traffic are target value columns. A bool is an attribute, and detailed stages are computed, not stored (BEP-1087) |
| Observation | Values sent by Kubernetes, the agent and Storage Proxy. One `runtime_objects` row per external object (the mapping of the external object to its target and the latest observed values), and `runtime_observations` accumulates when the observed state changes. Written by the report receipt path of the api (BEP-1087). The health of a replica is the observed state of its `health_check` external object |
| Retry | The attempt count and the next attempt time are stored and not exposed by the API. The storage location is left to the implementation |
| Transition history | The common table `transition_history` accumulates a row whenever `desired_state` or `state` changes: target, previous and next state, requester, result and reason. Changes of the observed state are in `runtime_observations`, and the history query merges both tables (BEP-1086). The entity row is the reference for the current state |
| Deletion lifecycle | `state` (`ready`, `deleted`, `purging`, and `purged` only in history) and the purge request `desired_state` (`purged`) of a resource. soft delete and restore change `state` between `ready` and `deleted` in the api. When `desired_state` is `purged` the worker transitions to `purging`, cleans up children and external resources and deletes the row. A failure is retried with a growing interval |

| Item | Rule |
|---|---|
| Wake-up | NOTIFY in a separate transaction after the commit. The worker uses LISTEN and a periodic check |
| Single execution | One worker per lease runs by the `term` of the `leases` table. A reconciler that uses only the DB takes the global lease, and a reconciler that calls an execution environment takes a lease per environment (BEP-1087) |
| Client state changes | A client polls queries and the api reads them from the standby. No server-side subscription and no event row (BEP-1086) |
| Missed report | The worker takes the kernel list through the gateway and compares it with the DB (BEP-1087) |

Rejected: the api transitions `state` directly also for a request the worker handles. The requested value is not kept, so the worker cannot read the gap from the actual state, and the same transition gets two writers.

### App access and authentication

![App access path](BEP-1084/bep-app-access.svg)

On Kubernetes apps are reached through the Envoy Gateway of each registered cluster and the HTTPRoute the worker records through the api tunnel and the cluster gateway, and on bare-metal through the site Envoy and the Envoy configuration file the agent gateway replaces, both authenticated by ext_authz of the Manager api. In the first release SSH, VNC and RDP use the HTTP CONNECT tunnel of the CLI with a port mode, and the Manager api handles login sessions, SSO and TOTP in place of the webserver (BEP-1086, BEP-1092).

| Item | Principle | Details |
|---|---|---|
| API format | GQL and REST v2 with the same DTO | BEP-1086 |
| Credentials | A personal bearer token and a cookie login session. keypair HMAC is not accepted | BEP-1086, BEP-1093 |
| SSO, TOTP | Implemented in the Manager api, method contracts in BEP-1101, authentication plugins in BEP-1088 | BEP-1086, BEP-1088, BEP-1101 |
| App access | Envoy, ext_authz, port mode, CLI tunnel, last access | BEP-1092 |
| Envoy configuration file replacement | The agent gateway replaces the site Envoy configuration file | BEP-1089 |

Rejected: a Go App Proxy for bare-metal, since it adds a new Go proxy service to maintain (HTTP edge cases, WebSocket, TCP).

## Impact

- WebUI: compatibility changes with query polling instead of the GQL subscription, the `/api` path and cookie login.
- Installation: bare-metal needs Docker 28.3 or later, the WebUI static image and one Envoy process per site.
- Kubernetes: 1.37 or later and a dedicated node pool are needed, and remote clusters are supported.
- The cluster needs Envoy Gateway, a DRA driver (a device plugin without it) and storage for vfolders.
- A customer cluster installs with one chart and a join token registration (BEP-1089).
- Postgres operation: needs a direct LISTEN connection, an idle in transaction timeout and a per-server pool cap.

## Implementation Order

1. API (BAI-1012): every entity API records the request in the DB and delivers state changes through query polling
2. Worker and runtime (BAI-1013): session execution through the api tunnel, component tokens, app access
3. Storage Proxy (BAI-1014): the Go Storage Proxy handles upload and download with file tokens the api signs
4. SSO and TOTP (BAI-2489): the login methods of BEP-1101

## References

- BEP-1079 VXLAN Overlay Cluster Network, BEP-1083 v2 Development, BEP-1085 v2 Go Code Structure
- BEP-1086 v2 API (BAI-1015), BEP-1087 v2 Worker (BAI-1016), BEP-1088 Extension Points
- BEP-1089 Gateway and Node Agent Contract, BEP-1090 Kernel Entrypoint
- BEP-1091 Accelerator Plugins, BEP-1092 App Access
- A v2 Storage Proxy BEP to be added later
- Kubernetes Workload API, gang scheduling (1.37 beta)
