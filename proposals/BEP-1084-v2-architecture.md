---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-11-30
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 Architecture

> BEP number 1084 is the next number in `proposals/README.md`, to be reserved.

## Goals

Rewrite every v2 component in Go, run sessions on bare metal and Kubernetes through the same sokovan flow, and connect components with HTTP and Postgres only.

| Goal | Current | Done when | Issue |
|---|---|---|---|
| Component set and boundaries | One manager, Python agent, Callosum RPC (`agent/server.py`) | manager api, worker, agent gateway and node agent run in Go | BAI-1219 |
| HTTP and webhooks between components | 23 paths through Redis and etcd | Components start without Redis or etcd and one session runs end to end | BAI-1219 |
| Runtime interface with two implementations | Kubernetes backend is a PoC (`agent/kubernetes/`) | The same sokovan calls run sessions on bare metal and on Kubernetes | BAI-1219 |
| Kubernetes object mapping | No mapping rule | Interactive, batch and deployment become the objects defined below | BAI-1219 |
| Event delivery and catch-up | Redis streams and SSE (`manager/event_dispatcher/`) | Several api replicas deliver the same events through a GQL subscription | BAI-1219 |
| Service registration | `service_catalog` filled by registration events | Components register with manager api over HTTP and send heartbeats | BAI-1219 |
| App access and webserver removal | app proxy with its own DB, Python webserver | Apps are reached through Envoy Gateway on Kubernetes and the Go App Proxy on bare metal | BAI-1219 |

## Non-goals

- Field-level API changes: covered by the v2 API impact analysis (RP-303) and a follow-up API BEP.
- Branching, freeze and switch-over: covered by BEP-1083.
- storage proxy internals (quota, vendor APIs, file transfer): covered by BEP-1078.
- Interactive execution in images without Jupyter: not supported in the first v2 release.
- Kubernetes 1.36 and earlier, Kueue integration: handled separately once a customer needs it.
- agent gateway redundancy: one per site at first, redundancy handled separately.
- tpu, ipu, warboy and hyperaccel accelerators: handled after customer demand is confirmed.

## Design

### Components and connections

![v2 components](BEP-1084/bep-components.svg)

The manager splits into api and worker, and only the manager uses the database (Postgres). Components talk only through HTTP requests and webhooks, with no MQ, Redis or etcd. Bare-metal nodes connect out to the agent gateway first, so sites behind NAT work.

| Component | Role |
|---|---|
| manager api | HTTP API, GQL subscription, ext_authz, index.html, `/config.toml`, `/version.json` |
| manager worker | sokovan, runtime interface, writes HTTPRoutes and App Proxy routes |
| agent gateway | One per bare-metal site, forwards requests, sends event webhooks |
| node agent | One per bare-metal node, containers, devices (CDI), commit, multi-node network (BEP-1079) |
| kernel runner | Static Go binary in the kernel, apps, terminal (ttyd), activity reports |
| storage proxy | vfolder directories, quota, file transfer directly with users |
| App Proxy | App forwarding on bare metal, replaced by Envoy Gateway on Kubernetes |

| Connection | Method |
|---|---|
| Node → manager | node agent → agent gateway (WebSocket) → manager api (webhook) |
| Service lookup | One `service_catalog`, HTTP registration and heartbeat, Service DNS name on Kubernetes |
| Upload and download tokens | Signed by the manager with an asymmetric key, verified by storage proxy with the public key |
| Metrics | Prometheus scrapes, sites behind NAT use remote_write from a Prometheus agent in the site |

Rejected: a separate RPC such as Callosum or gRPC. One HTTP contract serves bare metal and Kubernetes.

### Runtime interface and two implementations

![Runtime interface and two implementations](BEP-1084/bep-runtime.svg)

sokovan keeps calling and receiving kernel events as today, and the resource group's runtime kind (`driver`) selects the implementation below it. On bare metal sokovan picks the node; on Kubernetes sokovan handles quota, fair share and admission only, and kube-scheduler picks the node. On Kubernetes a request is sent only when some node has room by per-node free resources, and the node sokovan found is passed only as a preference.

| Operation | Bare metal | Kubernetes |
|---|---|---|
| Image preparation | node agent pulls | kubelet pulls, state derived from Pod status |
| Kernel creation | node agent creates the container through the gateway | Creates the objects below, Workload API gang placement for several Pods |
| Kernel deletion, listing | node agent through the gateway | Deletes the objects, lists by label |
| Events | gateway webhook | informer watch, one worker per cluster |
| agent id | Configured id | `<cluster ref>_<node name>` |
| Devices | Accelerator plugin in node agent (Go, CDI) | DRA and vendor drivers, fractional GPU by NVIDIA DRA driver, Backend.AI maps slots to device classes |

| Backend.AI unit | Kubernetes object |
|---|---|
| interactive session | Pod |
| batch session | Job |
| replica group | Deployment + Service, drain by a readinessGates condition |
| deployment | HTTPRoute, group ratio by backendRefs weight |
| revision | ReplicaSet of the group Deployment, revision id in a Pod template annotation |

Rejected: a CRD with an operator, or a cluster agent per cluster. The manager database is the single source of truth, so the worker calls kube-apiserver directly.

### State and events

![State and event paths](BEP-1084/bep-events.svg)

The manager database is the single source of truth, and the worker changes state only through allowed transition functions and conditional updates. Event rows store `pg_current_xact_id()`, and api replicas receive ids through LISTEN/NOTIFY and read the content from the database. A reconnected replica re-reads from its (xact id, event id) cursor up to `pg_snapshot_xmin`.

| Item | Rule |
|---|---|
| LISTEN connection | One per replica, a direct connection that bypasses the pool and PgBouncer |
| Stalled catch-up | Set `idle_in_transaction_session_timeout`, past the limit use a margin with deduplication |
| Missed webhook | The worker fetches the kernel list and compares it with the database |
| Client events | One GQL subscription, SSE `/events/session` and `/events/background-task` are not provided |

Rejected: Redis streams or etcd watch. Postgres alone carries state and events without an MQ.

### App access and authentication

![App access paths](BEP-1084/bep-app-access.svg)

On Kubernetes apps are reached through HTTPRoutes written by the worker, Envoy Gateway and ext_authz in manager api, and on bare metal through the Go App Proxy with the same contract. SSH, VNC and RDP use the runner's WebSocket tunnel by default, and port mode is also provided. The webserver is removed, and login sessions move to the manager database and an HttpOnly cookie.

| Item | Rule |
|---|---|
| HTTPRoute unit | One per session, one per deployment |
| Port mode | A port pool set at install as TCP listeners, IP allow list and the app's own authentication |
| Serving access token | `<row id>.<secret>`, only the hash in the database, found by id and compared in constant time |
| Last access | Runner connection activity reports, ext_authz runs once when a WebSocket opens |
| Static files | Static container on Kubernetes, api binary on bare metal |
| Login session | manager database, HttpOnly cookie only, no `X-BackendAI-SessionID` header |

Rejected: Envoy with xDS on bare metal. It adds components to operate, so the Go App Proxy follows the same contract.

## Impact

- webui: changes together on the v2 branch, using GQL subscriptions and cookies only.
- Installation: Redis and etcd go away. Bare metal needs Docker 28.3 or later.
- Kubernetes: needs 1.37 or later, a dedicated node pool, Envoy Gateway and DRA drivers.
- Postgres operation: needs direct LISTEN connections and an idle-in-transaction time limit.
- Upgrade: data moves at an upgrade point with `migrate schema` and `migrate import`.
- BEP-1083: its non-goals (keeping webserver, app proxy and kernel runner) change to match this BEP.

## Implementation Order

1. manager api and worker: Postgres event rows, LISTEN/NOTIFY, `service_catalog` registration
2. Runtime interface and Kubernetes interactive: Pod creation, informer events, fit check
3. Bare-metal execution: agent gateway, node agent, Go kernel runner, accelerator plugins
4. Kubernetes batch and deployment: Job, replica group Deployment, HTTPRoute
5. App access: Envoy Gateway, ext_authz, Go App Proxy, serving access tokens, tunnel, port mode
6. Webserver removal: login sessions in the database, cookies, static files, webui event switch
7. Upgrade: `migrate schema`, `migrate import`, schema comparison check

## References

- RP-282 v2 architecture recommendation and other services' practice
- RP-283 Existing behaviour of node-side components compared with v2
- RP-303 v2 API impact analysis
- BEP-1078 Storage Proxy Enhancement, BEP-1079 VXLAN Overlay Cluster Network, BEP-1083 v2 Development
- Kubernetes Workload API, gang scheduling (1.37 beta)
