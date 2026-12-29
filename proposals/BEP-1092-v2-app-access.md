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

Users reach the apps of sessions and deployments through ingresses without App Proxy, and the authorization rules of ingress groups and routes decide how.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Ingress and use permission | Not there yet (`migrations/`) | A domain and project register a route on an ingress group they are allowed to use | (issue TBD) |
| App access | Not there yet. No implementation writes a route (`internal/worker/app/`) | On Kubernetes and bare-metal, an app request reaches the app port through an ingress | BAI-3186 |
| Route authorization | Not there yet. No path receives ext_authz (`internal/api/`) | An app request on an authenticated group is allowed or rejected by the rules of the route | BAI-3185 |
| Route access token | Not there yet. Only deployments have tokens (`migrations/`) | Routes of sessions and deployments have tokens, and existing deployment tokens keep working | (issue TBD) |
| Port mode | Not there yet. No TCP listener configuration (`internal/`) | An access from inside the IP allow list connects through a port of the port pool | BAI-1730 |
| CLI tunnel | Not there yet. No HTTP CONNECT tunnel (`internal/`) | The CLI relays SSH, VNC and RDP over CONNECT | BAI-1730 |
| Last access record | Not there yet. No code reads access logs (`internal/`) | App access is reflected in the last access time of the session | BAI-1730 |

## Non-goals

- The authentication frame of tokens, cookie sessions, permission checks, SSO and TOTP: BEP-1086 covers it.
- The agent gateway connection and the site Envoy configuration file replacement: BEP-1089 covers them.
- Starting the built-in apps (sshd, ttyd): BEP-1090 covers it.
- Egress policy and the network between kernels: covered outside this BEP.
- Issuing DNS records and TLS certificates: the installation provides them.
- Browser tunnel, port mode listener on Kubernetes and CLI tunnel authentication: follow-ups.
- ACK check of the Envoy configuration and the collection interval of access logs: follow-ups.

## Design

### ingress, ingress group, route

![Ingress model and route writes](BEP-1092/route-plane.svg)

| Name (table) | Meaning | Main columns and rules |
|---|---|---|
| ingress group (`ingress_groups`) | A set of ingresses of one purpose. Entity | Name, purpose (`public`, `authenticated`, immutable), wildcard domain (different per group), default group per purpose. External and internal networks differ by the ingresses put in |
| ingress (`ingresses`) | The point where outside app requests enter a cluster. Entity | group, cluster, kind (selects the implementation), settings. (group, cluster) is unique |
| Use permission (`domain_ingress_group_relations`, `project_ingress_group_relations`) | A domain or project can use a group | Link relation. A new domain or project is linked to the default authenticated group only, and an admin links the default public group. Unlinking keeps existing registrations; an admin looks up and removes what is left |
| route (`routes`) | The path from an ingress to one port of one target. Field of a session or deployment | `session_id` and app name, or `deployment_id`. One per app of a session, one per deployment with a port. `port` (empty is the first item of the revision), `changed_at` |
| route registration (`route_registrations`) | Publishes a route on a group. Field of a route | group, address `url`, state (waiting to apply, applied, waiting to remove). (route, group) is unique |

| Item | Kubernetes | bare-metal |
|---|---|---|
| What an ingress is | A Gateway the installation prepares (Envoy Gateway). A different Gateway per ingress | One site Envoy (BEP-1089). A different listener per ingress |
| Write | The execution environment of the worker writes HTTPRoute to the cluster directly through `clients/kubernetes` (now `internal/runtime/kubernetes`) | The agent gateway replaces the configuration files (LDS, CDS) |
| Write unit | One HTTPRoute per route registration. parentRefs is the ingress of that group in the cluster of the resource group | One route configuration per registration |
| When it is written again | Registration, replica, ratio, route port, setting and change of the group domain, registration and removal of an ingress. Deleted on unregistration and on the end of the target | Same |
| Group with an empty domain | No HTTPRoute is written and the address is null | No route configuration is written and the address is null |
| Removal order | The ext_authz configuration is deleted after all routes are deleted. Deleting an ingress or group with registrations is rejected. A registration stays waiting to remove until the delete | Same |
| Ratio of a deployment | backendRefs weight of the HTTPRoute | cluster weight of the configuration file |

An admin registers ingresses and ingress groups, registering a route needs UPDATE on the target and use permission for both its domain and project, and a create request that names a group without permission is rejected. The resource group of the target decides the cluster of a route, so there is a single ingress, and when that cluster has no ingress of the group the address of that registration is empty. This fixes the planned ingress, ingress group and route of the architecture guide in this shape, and `ingresses` records the link between an ingress and a cluster.

Rejected: linking a route directly to a resource group. Public and authenticated access cannot be allowed separately on one cluster.

### Authentication

![Authorization by group purpose](BEP-1092/auth.svg)

| Request | Decision |
|---|---|
| Address of a group for public use | Passes without ext_authz. A token on it is not checked |
| Authenticated group, exchange path `/.backendai/setup?token=<exchange token>` | Checks the exchange token and answers with `Set-Cookie` and a redirect to the address without the token. Not forwarded to the app |
| Authenticated group, `Authorization: Bearer <access token>` | Allowed with an unexpired token of that route |
| Authenticated group, app domain cookie | Allowed when the bound login session is valid and its user has UPDATE on the target. It counts as use of the login session, and like an API request the last access is updated only after half of the idle limit |
| Authenticated group, CORS preflight (`OPTIONS` with `Origin` and `Access-Control-Request-Method`) | A preflight passes without authentication. Any other `OPTIONS` is rejected |
| Authenticated group, anything else | Rejected, including a host with no route and a route not registered on that group |

| Item | Rule |
|---|---|
| Applying ext_authz | The whole ingress of an authenticated group. Routes are written to the ingress after it is confirmed applied |
| Failed ext_authz call | Connection failure, timeout, 5xx and 401 all reject. Same on Kubernetes and bare-metal, and no fail open setting is turned on |
| ext_authz call of Envoy | Sends the component token in a request header (BEP-1086, BEP-1089). On Kubernetes the worker issues it, writes it to Secret and SecurityPolicy and rotates it (BEP-1099) |
| Exchange token | The api issues it on the request of a logged-in user. Bound to a route and a login session, single use, 5 minutes (the setup token of main) |
| App domain cookie | Name with the `__Host-` prefix, `HttpOnly`, `Secure`, `SameSite=Lax`, on that host only. Bound to that route and login session, it expires with the login session and is allowed only while that session is valid (rejected after logout or revocation) |
| Storage | Hashes of exchange tokens and cookie values are kept in `route_login_tokens` (route, login session, expiry). The expiry is that of the exchange token and does not apply to the cookie. An exchange token is deleted when used |
| Access token | `<row id>.<secret part>`, a hash in the DB, found by id and compared |

The Manager api finds the route by the host of the request, decides with the DB alone, and does not separate sessions from deployments. A WebSocket calls ext_authz once, at the header stage of the upgrade request. The group domain stays outside the cookie scope of the WebUI and the api.

Rejected: ext_authz on every route, deciding by a public column of the route. Public access cannot be limited per domain and project, and public requests call the api too.

### Addresses, access tokens, migration

![Addresses and tokens](BEP-1092/address.svg)

| Item | Rule |
|---|---|
| Address | `https://<route name>.<group domain>`. The name is the 32 characters of the route id without `-`. One per registration, recorded in `url` after the worker writes the route |
| `deployments.url` field | Deprecated. The address of the default group, and of the authenticated group when registered on both. null when on neither |
| `openToPublic` | Deprecated. When the value of the create input, the preset default or a deployment group component is true the default public group is registered, and when false or absent the default authenticated group. Creation is rejected without use permission on the public group. An update swaps the registration between the two default groups. A read is true when registered on any group of purpose `public` |
| When a route is made | For a deployment when it is created with a revision that has ports (else at the first activation of such a revision), for a session when an app is first started. With no group given, a deployment takes the default group by `openToPublic` and a session the default authenticated group |
| Revision without ports | As BEP-1104. No route is made, and choosing a port or asking for public access is 400. With a route, activating that revision is 409. A revision from before the migration keeps the existing port |
| Access token (`route_access_tokens`) | Field of a route. hash, expiry, the deployment group that issued it. Issuing needs UPDATE on the target, and purge keeps HARD_DELETE on the target. Issuing for a deployment with no route (no port) is 409. The FK of `deployment_group_dependencies.access_token_id` references it |
| `BACKENDAI_COMPONENT_<name>_URL` | The address of the authenticated group first, else a registered address. With no address the dependent component is not created and waits, and past the wait time the failure rule of BEP-1104 applies |

| Migrated | Rule |
|---|---|
| Default groups | One public and one authenticated group are made. The domain is left empty for an admin to set |
| Use permission | Existing domains and projects are linked to both default groups |
| Deployments not terminated | A route is made when it has a port or a revision from before the migration, registered on the default public group when `open_to_public` is true, else on the default authenticated group |
| Deployment tokens v2 issued (`deployment_access_tokens`) | Moved to `route_access_tokens`, keeping id, hash, expiry and the issuing group. The JWTs of main are to be issued again |
| Tokens of a deployment with no route | Not moved, and the count is reported |
| Columns of `deployments` | `route_port` moves to `routes.port` and `route_changed_at` to `routes.changed_at`. `open_to_public` and `url` are dropped, and the fields are computed from the registrations |

The group domain points to the ingress with a wildcard DNS record, and for a group with ingresses in several clusters the installation makes a DNS record per HTTPRoute hostname (external-dns and the like). The `BACKENDAI_COMPONENT_<name>_TOKEN` a deployment group sets (BEP-1104) becomes an access token of the route of the dependency.

Rejected: telling routes apart by path (`<domain>/<route>/`) or header. Apps that use absolute paths break, and a header is hard to match in a browser and on bare-metal.

### Port mode, CLI tunnel, last access

![Port mode, CLI tunnel and last access](BEP-1092/port-tunnel.svg)

| Access | Path and rules |
|---|---|
| Port mode | Port of the pool → TCP listener of the ingress → kernel app port. Not subject to ext_authz; limited by the IP allow list and the authentication of the app |
| CLI tunnel | Local port → HTTP CONNECT → ingress → kernel app port. SSH, VNC, RDP |
| Last access | Made from the Envoy access log. The runner reports no connections |

ext_authz is absent on public groups and is called only at the start of a WebSocket connection, so the input of the last access is the access log. If the code execution API is kept the call time is an input too, and BEP-1086 decides whether it is kept.

## Impact

- Installation: each cluster needs a Gateway per group, wildcard DNS and TLS certificates.
- Users: the app addresses of App Proxy change. Deployment tokens v2 issued are kept.
- API: `openToPublic` and `url` are deprecated. A deployment with no port gets no access token.
- BEP-1104: "the URLs of existing deployments stay the same" changes; public access and addresses follow registrations.
- Permission: existing projects can use the default public group, so session apps can be public too.
- Security: a public unregistration reads as waiting to remove until it applies, and the address stays open.
- Performance: the Manager api checks a token or permission on each authenticated group request.

## Implementation Order

1. Ingress and use permission (issue TBD): an admin registers them and allows them to domains and projects
2. Route, access token, migration (issue TBD): existing tokens and public settings move to routes
3. ext_authz (BAI-3185): requests on an authenticated group are decided by the route rules
4. Kubernetes route (BAI-3186): the worker writes and deletes HTTPRoute
5. bare-metal route (issue TBD): routes apply to the site Envoy
6. Port mode and CLI tunnel (issue TBD): access through the TCP listener pool and HTTP CONNECT
7. Last access (issue TBD): the Envoy access log is reflected in the last access of the session

## References

- v2 overall architecture: BEP-1084
- v2 API and authentication frame: BEP-1086
- Gateway contract and Kernel Entrypoint: BEP-1089, BEP-1090
- Kubernetes runtime: BEP-1099
- Deployment layers and v2 code structure: BEP-1104, BEP-1107
- [v2 architecture guide](../docs/architecture/KNOWLEDGE.md)
- Envoy ext_authz, xDS (filesystem), HTTP upgrade and access log documents
