---
Author: HyeokJin Kim (hyeokjin@lablup.com)
Status: Draft
Created: 2026-12-02
Created-Version: 26.10.0
Target-Version:
Implemented-Version:
---

# v2 App Access

## Goals

Users reach the apps of sessions and deployments through Envoy without App Proxy, and authentication, port mode, the CLI tunnel and the last access record work.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| App access through Envoy | No code uses an Envoy configuration (`cmd/` has only `doc.go`) | On Kubernetes and bare-metal, an app request reaches the kernel app port through Envoy | BAI-1730 |
| ext_authz authentication | No api path receives ext_authz (`cmd/` has only `doc.go`) | An app request without a cookie or a deploy token is rejected | BAI-1730 |
| Port mode | No TCP listener configuration (`cmd/` has only `doc.go`) | An access from inside the IP allow list connects through a port of the port pool | BAI-1730 |
| CLI tunnel | No HTTP CONNECT tunnel (`cmd/` has only `doc.go`) | The CLI relays SSH, VNC and RDP through the CONNECT of Envoy | BAI-1730 |
| Last access record | No code reads the access log (`internal/` has only `doc.go`, `dbtest` and `example`) | An app access is reflected in the last access time of the session | BAI-1730 |

## Non-goals

- The authentication frame of tokens, cookie sessions, permission decisions, SSO and TOTP: BEP-1086 covers it.
- Worker requests to the gateway (through the api tunnel) and configuration file replacement: BEP-1089 covers them.
- Starting the built-in apps (sshd, ttyd): BEP-1090 covers it.
- Browser tunnel (WebSocket to TCP conversion): a follow-up.
- ACK check of an Envoy configuration update: covered after a need for update confirmation arises.
- The collection path and flush interval of the access record: decided at the implementation stage.
- The port mode listener configuration on Kubernetes and the authentication path of the CLI tunnel: follow-ups.

## Design

### Data plane and routes

![Envoy and route records](BEP-1092/route-plane.svg)

The principle follows the app access and authentication of BEP-1084: App Proxy is not built, and in both environments Envoy connects directly to the app port. Kubernetes uses Envoy Gateway of each registered cluster, and the worker records the HTTPRoute through the api tunnel and the cluster gateway. Bare-metal has one plain Envoy inside each site, and the agent gateway replaces the configuration files (LDS, CDS) the bootstrap refers to.

| Route item | Rule |
|---|---|
| Route unit | One route per session, one route per deployment |
| Group ratio of a deployment | backendRefs weight of the HTTPRoute (Kubernetes) |
| bare-metal update | The agent gateway replaces the configuration file (BEP-1089) |
| Update confirmation | Envoy stats (BEP-1089) |
| Envoy Gateway standalone | Not used (BEP-1089) |

### Authentication and the app domain

![ext_authz and the app domain cookie](BEP-1092/auth.svg)

Envoy calls the Manager api with ext_authz, sending a component token in the request header, and receives an allow or deny decision (the agent gateway sets the token for the site Envoy and the cluster gateway for the Envoy Gateway of a cluster, each after registering and receiving it, BEP-1089). Kubernetes and bare-metal use the same api path. The authentication frame follows BEP-1086. For a WebSocket, ext_authz is called only once at the header stage of the upgrade request.

| Item | Rule |
|---|---|
| App domain cookie | A short-lived token is exchanged for an app domain cookie |
| Deploy token | `<row id>.<secret>`, the DB keeps the hash, found by id and compared |
| ext_authz | The Manager api checks the cookie or the deploy token and allows or denies |

### Port mode and CLI tunnel

![Port mode and CLI tunnel](BEP-1092/port-tunnel.svg)

Port mode places the port pool set at installation as TCP listeners of Envoy (on bare-metal, a listener is added to the LDS file) and restricts access by an IP allow list and the app's own authentication. For SSH, VNC and RDP, the CLI opens a local port and relays to Envoy with HTTP CONNECT. The browser tunnel is a follow-up.

| Access | Path |
|---|---|
| Port mode | Port of the pool → TCP listener → kernel app port |
| CLI tunnel | Local port → HTTP CONNECT → Envoy → kernel app port |

### Last access

![Last access record](BEP-1092/last-access.svg)

The last access is built from the Envoy access log, and there is no connection report from the runner. ext_authz is called only once at the start of a WebSocket connection, so the access log is the input. If the code execution API is kept, its call time is also an input, and BEP-1086 decides whether to keep it.

## Impact

- Kubernetes: Envoy Gateway is needed for each registered cluster (BEP-1084).
- bare-metal: one Envoy process per site and the configuration file records of the agent gateway are needed.
- Manager api: checking the cookie or the deploy token on every ext_authz request adds load.

## Implementation Order

1. Kubernetes route (issue TBD): the worker records the HTTPRoute through the api tunnel and the cluster gateway
2. bare-metal route (issue TBD): the agent gateway replaces the site Envoy configuration file
3. Port mode and CLI tunnel (issue TBD): access through the TCP listener pool and HTTP CONNECT
4. Last access (issue TBD): the Envoy access log is reflected in the last access of the session

## References

- BEP-1084 v2 Architecture, BEP-1086 v2 API, BEP-1089 Gateway and Node Agent Contract
- BEP-1090 v2 Kernel Entrypoint
- Envoy ext_authz, xDS (filesystem), HTTP upgrade and access log documents
