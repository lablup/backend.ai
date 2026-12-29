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

Users reach the apps of sessions and deployments through ingresses without App Proxy, and an ingress frontend that connects a target to an ingress group decides public access, the address and the access tokens. After a name, (bai) marks a model of Backend.AI and (k8s) an object of Kubernetes.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Ingress and use permission | Not there yet (`migrations/`) | Ingress frontends of sessions and deployments are created only on ingress groups they are allowed to use | (issue TBD) |
| App access | Not there yet. No implementation writes an HTTPRoute (k8s) (`internal/worker/app/`) | On Kubernetes and bare-metal, an app request reaches the app port through an ingress (bai) | BAI-3186 |
| Access by login | Not there yet. No path receives ext_authz (`internal/api/`) | A logged-in user opens an app address without a token, and logout and permission revocation apply from the next request | BAI-3185 |
| Access token | Not there yet. Only deployments have tokens (`migrations/`) | Ingress frontends of sessions and deployments have tokens, and existing deployment tokens and the JWTs of main keep working | (issue TBD) |
| Access information | Not there yet. The applied state of an address is not recorded (`migrations/`) | A session and a deployment show the address, public access, network, applied state and failure reason | (issue TBD) |
| Chosen port and CLI tunnel | Not there yet. No TCP listener or HTTP CONNECT tunnel (`internal/`) | An app is reached at an address with a chosen port, and SSH, VNC and RDP connect through the CLI tunnel | BAI-1730 |
| Last access record | Not there yet. No code reads access logs (`internal/`) | App access is reflected in the last access time of the session | BAI-1730 |

## Non-goals

- The authentication frame, login sessions and the domain conditions of WebUI and api: BEP-1086, BEP-1093.
- The agent gateway connection and starting the built-in apps: BEP-1089, BEP-1090.
- The network between sessions is in BEP-1099, and egress from a session to the outside is a follow-up.
- Issuing DNS records and TLS certificates: outside this BEP.
- Global values a superadmin updates, and storing the connections of the WebUI chat: separate Epics.
- Browser tunnel, CLI tunnel authentication and domains of users outside the group domain: follow-ups.
- Closing open connections, access log collection interval, request metrics (BEP-1097): follow-ups.

## Design

### ingress, ingress group, frontend, backend

![Ingress model and writes](BEP-1092/ingress-model.svg)

![Data structure of ingress](BEP-1092/schema.svg)

| Name (table) | Role | Main columns and rules |
|---|---|---|
| ingress group (`ingress_groups`) | A set of ingresses of one purpose. Entity | Name, purpose (`public`, `authenticated`, immutable), network (`external`, `internal`), wildcard domain (different per group), pool of ports that can be chosen (HTTPS or TCP per port), IP allow list, default group per purpose |
| ingress (`ingresses`) | The point where outside app requests enter a cluster. Entity | group, cluster, kind (selects the implementation), settings, the namespace and name of the Gateway (k8s) (required for the `kubernetes` kind). (group, cluster) and (cluster, Gateway namespace, name) are unique |
| Use permission (`entity_ingress_group_relations`) | A domain or project can use a group | group, `entity_type` (`domain`, `project`), `entity_id`. The three are the primary key, and the last two are a composite FK to `virtual_entities`. A new domain or project is linked to the default authenticated group only, and an admin links the default public group. Unlinking keeps existing ingress frontends; an admin looks up and removes them |
| ingress backend (`ingress_backends`) | The side that receives requests: one app of a session or one port of a deployment. It does not know its addresses. The worker finds the replicas of a deployment. Field of a session or deployment | `entity_type` (`session`, `deployment`) and `entity_id` (composite FK to `virtual_entities`), the app name in the main kernel for a session, a `port` for a deployment (empty is the first item of the revision). Each port of `preopenPorts` of a session is one HTTP app whose name is the port number, as in main. The app name or port is unique per target |
| ingress frontend (`ingress_frontends`) | One address users reach. Opens one backend on one ingress group. Its permission follows the target of the backend | backend, group, name `subdomain`, port `port`, address `url`, state (waiting to apply, applied, failed, waiting to remove) with a failure reason, `changed_at`. (group, name), (group, port) except 443 and (backend, group) are unique |
| Access token (`ingress_access_tokens`) | The token a program uses to reach a frontend | frontend, hash, expiry, the user or deployment group that issued it |
| Login access (`ingress_access_logins`) | The values a browser uses to reach a frontend by login | frontend, login session, hashes of the code, the state and the app cookie |

| Item | Kubernetes | bare-metal |
|---|---|---|
| What an ingress (bai) is | A Gateway (k8s) the installation prepares. Envoy Gateway serves it, and each ingress has its own | One site Envoy (BEP-1089). A different listener per ingress. Its settings hold the IP of the listener, and an IP that overlaps another ingress of the same site is refused at registration |
| Write | The execution environment of the worker writes HTTPRoute (k8s) to the cluster directly through `clients/kubernetes` (now `internal/runtime/kubernetes`) | The agent gateway replaces the configuration files (LDS, CDS) |
| Write unit | One HTTPRoute (k8s) per ingress frontend (bai), a TCPRoute (k8s) for a TCP app. An HTTPRoute is an object of the Gateway API that sends the requests of an address to a Service (k8s); it has no table. parentRefs is the ingress (bai) of that group in the cluster of the resource group | One route configuration per ingress frontend |
| When it is written again | Ingress frontend, replica, ratio, setting and change of the group domain, registration and removal of an ingress. Deleted on removal and on the end of the target | Same |
| Group with an empty domain | No HTTPRoute (k8s) is written and the address is null | No route configuration is written and the address is null |
| Removal order | The ext_authz configuration is deleted after every HTTPRoute (k8s) is deleted. Deleting an ingress (bai) or group with ingress frontends (bai) is rejected. An ingress frontend stays waiting to remove until the delete | Same |
| Replicas (bai) that receive requests | One Service (k8s) per replica group (bai). It finds the Pods (k8s) of the replicas to receive requests by label, and the backendRefs weight of the HTTPRoute (k8s) holds the ratio. A session has one Service. A Service has one named port per backend. For a backend with `port` left empty it refers to a fixed name given to the first port of the Pod, so revisions with different ports are all reached. A Service has no table and no API and is tracked in `runtime_objects` | One cluster per replica group. The endpoints are the addresses and ports of the replicas, the ratio is the cluster weight |

An admin registers ingresses and ingress groups, creating an ingress frontend needs UPDATE on the target and use permission for both its domain and project, and a request that names a group without permission is rejected. The resource group of the target decides the cluster, and when that cluster has no ingress of the group the ingress frontend is failed and its address is empty. In the architecture guide, this fixes the ingress, the ingress group and its use permission of Resources in this shape and changes the route of Workloads to an ingress frontend and backend, and a deployment differs from a session only in that its requests are distributed over replicas.

Rejected: a backend per replica (bai). Every scaling and rollout would change the backends. When the worker writes Pod (k8s) addresses to an EndpointSlice (k8s) itself, requests fail after a Pod ends until the worker writes again. Linking a frontend directly to a resource group cannot allow public and authenticated access separately on one cluster. Keeping the target on the frontend repeats the target and port when one port opens on several groups.

### Authentication and permission

![How a logged-in user opens an app](BEP-1092/app-login.svg)

![Authorization by group purpose](BEP-1092/auth.svg)

| Request (applied from the top) | Decision |
|---|---|
| Address of a group for public use | Passes without ext_authz. A token on it is not checked |
| Authenticated group, CORS preflight (`OPTIONS` with `Origin` and `Access-Control-Request-Method`) | The ingress responds to a preflight from a WebUI origin, and any other preflight passes without authentication |
| Authenticated group, `/.backendai/callback?code=<code>&state=<state>` | Checks the code and the state cookie, creates the app cookie and redirects to the path first requested. Not forwarded to the app |
| Authenticated group, `Authorization: Bearer <access token>` | Allowed with an unexpired token of that ingress frontend. A personal token also needs USE of the user it was issued to. When not allowed, the cookie below decides |
| Authenticated group, app cookie | Allowed when the bound login session is valid, its user has USE on the target and the request is from the same origin. It counts as use of the login session |
| Authenticated group, `GET` that opens a page (`Sec-Fetch-Mode: navigate`) | Creates the state cookie and redirects to the login check address of the api |
| Authenticated group, anything else | Rejected with 401, including a host with no ingress frontend |

| Item | Rule |
|---|---|
| Login check | The api checks the login cookie and USE on the target, issues a code and redirects to the app address. A user who is not logged in goes through the login page first. 403 without the permission. A code is bound to the ingress frontend, the login session and the state, single use, 1 minute |
| State cookie, app cookie | Name with the `__Host-` prefix, `HttpOnly`, `Secure`, `SameSite=Lax`, on that host only. The app cookie is a random value bound to that ingress frontend and login session, allowed only while the login session is valid and not renewed on its own |
| Storage | Hashes of the code, the state and the app cookie are kept in `ingress_access_logins` (ingress frontend, login session) in separate columns, and the expiry of the code applies to the code only. A code is not accepted as an app cookie. A code is deleted when used |
| Same-origin check | A request with the app cookie is checked by `Origin` and `Sec-Fetch-Site`, WebSocket included. A `GET` that opens a page from another origin is allowed |
| Before forwarding to the app | The allowed access token, the state cookie and the app cookie are removed. Cookies of the app and an `Authorization` that is not an access token stay |
| ext_authz | An HTTPRoute (k8s) is written after it is applied to the whole ingress (bai) of an authenticated group. A failed call (connection failure, timeout, 5xx) rejects. Envoy sends the component token (BEP-1086, BEP-1089, BEP-1099) with `Authorization`, `Cookie`, `Origin`, `Access-Control-Request-Method` and `Sec-Fetch-*` |
| USE permission | Added to RBAC for using the apps of a session or deployment. A model deployment is a form of deployment, so USE on `deployment` decides it. READ is for reading, UPDATE for managing ingress frontends and tokens. A monitor does not have it, and the default roles of project and domain admins do not have USE on sessions |

The Manager api finds the ingress frontend by the host of the request, checks the permission on the target of its backend, and decides with the DB alone. A WebSocket is decided once, at the upgrade request, so logout and permission revocation apply from new requests and new connections. The group domain stays outside the cookie scope of the WebUI and the api, and the WebUI also opens an app by opening its address.

Rejected: the WebUI passing a single-use token to the app address. The browser that started the login cannot be checked, and an app address cannot be opened directly.

### Addresses, access tokens, migration

![Addresses and tokens](BEP-1092/address.svg)

| Item | Rule |
|---|---|
| Address | `https://<name>.<group domain>[:<port>]` for an HTTP app, `<name>.<group domain>:<port>` for a TCP app. A user can choose the name and the port. Without a choice the name is the 32 characters of the ingress frontend id without `-`, the port is 443 for HTTP and a free port of the pool for TCP. Recorded in `url` after the worker writes it |
| Choosing the name and port | The name is one DNS label (lowercase letters, digits, `-`, up to 63 characters), the port is in the pool of the group. A wrong format or a port outside the pool is 400. A name in use in the group is 409. For a port in use, `portEnforcement` of the input decides: `strict` (default) is 409, `preferred` assigns a free port of the same protocol from the pool, or 409 when none is free. `port` and `url` hold the actual port. An update keeps the ingress frontend and its tokens, and the previous address stays open until it is applied. The ingress frontend also keeps the previous name and port until the worker closes the previous address: they count as in use for other ingress frontends, and ext_authz finds the same ingress frontend for both addresses |
| Create input | A list of ingress groups, each with an optional name and port. Given per port of the backend for a deployment and per app for a session. Deployment presets, deployment group components, session templates and recipes are used many times, so they take groups only. When absent the default authenticated group is used (the first port of a deployment), and an empty list gives no address. For an app given a name or a port when a session is created, its ingress frontend is created in the same transaction, and the session is not created when the name or port cannot be taken. For other apps it is created when the app is first started, and for a port of `preopenPorts` when a user asks for it |
| `openToPublic`, `deployments.url` | Read only, deprecated. `openToPublic` is true with any ingress frontend on a group of purpose `public`, including one waiting to remove. `url` is the address of the first port, chosen by authenticated group and then default group, and null with no address |
| Port | A deployment has an ingress frontend per port to open. A port missing in the active revision is 400, and activating a revision without the port of an ingress frontend is 409. A revision without ports is as BEP-1104. For a session, an app that is not in the image, the built-in apps or `preopenPorts` is 400; its ingress frontend waits to apply until the kernel runs, and is deleted when the session ends, which gives back the name and port |
| Replacing the group | A new ingress frontend is created on the same backend. After it is applied, one transaction moves the tokens to it and sets the old one to waiting to remove. Until then the previous address and tokens stay, and the group is not replaced when the new ingress frontend fails. The moved tokens are allowed at both addresses until the previous one is closed. On a public group the tokens are kept and not checked. An ingress frontend for an added group gets its own tokens |
| Access token (`ingress_access_tokens`) | Field of an ingress frontend. `<row id>.<secret part>`, a SHA-256 hash in the DB, expiry, the deployment group that issued it. Issuing needs UPDATE on the target, purge needs HARD_DELETE. The expiry is required, 90 days by default, with a maximum from a global value of the superadmin (365 days until that feature exists). A token a deployment group issued has no expiry. USE on the target issues a personal token that records its user, for the chat of the WebUI |

| Migrated | Rule |
|---|---|
| Default groups and use permission | One public and one authenticated group are created and linked to existing domains and projects. The domain is left empty because the migration cannot know it. An admin sets it in the upgrade procedure; until then the address is null and the failure reason is that the group has no domain |
| Deployments not terminated | A backend and an ingress frontend for `route_port` are created when it has a port or a revision from before the migration, on the default public group when `open_to_public` is true, else on the default authenticated group |
| Deployment tokens of v2 (`deployment_access_tokens`) | Moved with id, hash, expiry and the issuing group. A token without an expiry that no deployment group issued gets the maximum |
| JWTs of main (`endpoint_tokens`) | The file `0051` is changed directly to keep the SHA-256 of the whole token and its `exp` before it drops the table, and a later new migration moves them to access tokens. Of the same hash on the same deployment, only the one with the latest expiry is moved. A DB that applied `0051` before the change has no JWT to move. Found by hash only: the signature and claims are not checked, and a token not found is rejected. A header with `BackendAI` in place of `Bearer` is accepted too. No new JWT is issued |
| Tokens not moved | Expired tokens, tokens of a deployment with no ingress frontend, JWTs signed with the sample value of `jwt_secret` (`0051` checks the signature). The count is reported |
| Columns of `deployments`, `openToPublic` of presets and components | `route_port` moves to the backend and `route_changed_at` to the frontend, `open_to_public` and `url` are dropped. The value of presets and components becomes the default public or authenticated group |
| USE permission | Added to roles and shares that have UPDATE, except the session permission of project and domain admins |

The group domain points to the ingress with a wildcard DNS record, and for a group with ingresses in several clusters the installation creates a DNS record per hostname (external-dns and the like). The `BACKENDAI_COMPONENT_<name>_URL` and `_TOKEN` a deployment group sets (BEP-1104) are the address and an access token of the first port of the dependency, the authenticated group first, and both are of the same ingress frontend. With no address the dependent component is not created and waits, and past the wait time the failure rule of BEP-1104 applies.

Rejected: telling HTTP apps apart by port alone, without a name. Cookies ignore the port, so they reach the other apps of the host. A path (`<domain>/<name>/`) breaks apps that use absolute paths, and a header is hard to match in a browser and on bare-metal.

### Rollout, access information, port mode, CLI tunnel, last access

![Request ratio during a rollout](BEP-1092/rollout.svg)

![Port mode, CLI tunnel and last access](BEP-1092/port-tunnel.svg)

| Requests during a rollout | Rule |
|---|---|
| Common | The backend, the address and the tokens stay; only the ratio of the replica groups (`traffic_weight`) and the replicas change. All ingress frontends of a deployment get the same ratio |
| rolling | Replicas are replaced inside one replica group. The ratio stays and only the endpoints change |
| blue-green | The new replica group (bai) is written with ratio 0, and the switch exchanges 0 and 100 in one change of the HTTPRoute (k8s) |
| canary | Each step changes the ratio of the two replica groups. The time to the next step counts from when the change is applied |
| Waiting for the change | While an ingress frontend is waiting to apply, the ratio does not move on and the old replicas are not stopped. The termination grace period counts after all are applied. A failed one is not waited for |
| Rollback | The ratio of the old replica group is written as 100, and the new replicas stop after the same wait |
| Replica group with no replica to receive requests | Written with ratio 0 when another replica group has one. When no replica group has one, the ratios stay and the answer is 503 |

| Access | Path and rules |
|---|---|
| Values to read | Address and port, app name, name, purpose and network of the ingress group (bai), state, and failure reason (the cluster has no ingress (bai) of the group, the group has no domain, the Gateway (k8s) or the Kubernetes API rejected the write). An address waiting to remove is still open |
| HTTP app with a chosen port | Port of the pool → HTTPS listener of the ingress → kernel app port. The address has a name, so the rules of ext_authz and cookies are the same as on 443 |
| Port mode (TCP app) | Port of the pool → TCP listener of the ingress → kernel app port. Not subject to ext_authz; limited by the IP allow list and the authentication of the app. Creation on a group without an IP allow list is rejected |
| Listeners of the pool | On Kubernetes the installation prepares them on the Gateway (k8s) (up to 64 per Gateway) and the worker attaches HTTPRoute (k8s) and TCPRoute (k8s). On bare-metal they are added to the LDS file |
| CLI tunnel | Local port → HTTP CONNECT → ingress → kernel app port. SSH, VNC, RDP |
| Last access | Made from the Envoy access log. The runner reports no connections |

An ingress frontend is read with READ on the target. ext_authz is absent on public groups and is called only at the start of a WebSocket connection, so the input of the last access is the access log. If the code execution API is kept the call time is an input too, and BEP-1086 decides whether it is kept.

## Impact

- Installation: needs a Gateway (k8s) per group, DNS, certificates and the worker permission `tcproutes` (BEP-1099).
- Upgrade: existing deployments cannot be reached until the domain of the default groups is set.
- Users: the app addresses of App Proxy change. Deployment tokens and JWTs keep working at the new address.
- API, BEP-1104, BEP-1106: the inputs of public access, ports and URLs become ingress groups and the rules of this BEP.
- Permission: roles, shares and screens reflect USE, and `model_deployment` of BEP-1104 is merged into `deployment`.
- Security: a DB backup from before the migration holds JWTs in plain text. Keep it secret until they expire.
- Performance: the Manager api checks a token or permission on each authenticated group request.

## Implementation Order

1. Ingress and use permission (issue TBD): an admin registers them and allows them to domains and projects
2. Ingress frontend, access token, migration (issue TBD): existing tokens and public settings move to them
3. USE permission (issue TBD): the use of an app is shared without changes to its settings
4. ext_authz and login check (BAI-3185): app requests are decided by a token or a login
5. Kubernetes writes (BAI-3186): the worker writes and deletes HTTPRoute (k8s) and records the state
6. bare-metal writes (issue TBD): ingress frontends apply to the site Envoy
7. Port mode, CLI tunnel, last access (issue TBD): SSH connects and the access time is reflected

## References

- v2 overall architecture: BEP-1084
- v2 API, authentication frame and login sessions: BEP-1086, BEP-1093
- Gateway contract and Kernel Entrypoint: BEP-1089, BEP-1090
- Kubernetes runtime and network: BEP-1099
- Deployment layers and v2 code structure: BEP-1104, BEP-1107
- [v2 architecture guide](../docs/architecture/KNOWLEDGE.md)
- Envoy ext_authz, xDS (filesystem), HTTP upgrade and access log documents
