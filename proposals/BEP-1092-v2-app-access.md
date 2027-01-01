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

Users reach the apps of sessions and deployments through ingress gateways without App Proxy, an ingress that opens one app has the target and the access tokens, and its ingress frontends decide public access and the address per ingress gateway group. After a name, (bai) marks a model of Backend.AI and (k8s) an object of Kubernetes.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Ingress gateway and use permission | Partly. Registration, links and reads exist under the old names (`migrations/0113_ingress_groups.sql`) | Ingress frontends of sessions and deployments are created only on ingress gateway groups they are allowed to use | (issue TBD) |
| App access | Partly. The worker writes the HTTPRoute (k8s) for deployments and for the HTTP apps of sessions, not on bare-metal (`internal/worker/machines/deployment/address.go`, `internal/worker/machines/session/address.go`) | On Kubernetes and bare-metal, an app request reaches the app port through an ingress gateway (bai) | BAI-3186 |
| Access by login | Partly. ext_authz, the login check, the code exchange and the deletion of ended access logins are there, without the return to the login check after a login that came from an app address (`internal/api/middleware/appcallback.go`) | A logged-in user opens an app address without a token, and logout and permission revocation apply from the next request | BAI-3185 |
| Access token | Partly. A token belongs to an ingress (`migrations/0138_ingress_access_ingress.sql`) | Ingresses of sessions and deployments have tokens, and existing deployment tokens and the JWTs of main keep working | (issue TBD) |
| Access information | Partly. The worker records the address, state and failure reason for deployments and for the HTTP apps of sessions (`internal/store/worker/deployment/address.go`, `internal/store/worker/session/address.go`) | A session and a deployment show the address, public access, network, applied state and failure reason | (issue TBD) |
| Chosen port and CLI tunnel | Not there yet. No TCP listener or HTTP CONNECT tunnel (`internal/`) | An app is reached at an address with a chosen port, and SSH, VNC and RDP connect through the CLI tunnel | BAI-1730 |
| Last access record | Not there yet. No code reads access logs (`internal/`) | App access is reflected in the last access time of the session | BAI-1730 |

## Non-goals

- The authentication frame, login sessions and the domain conditions of WebUI and api: BEP-1086, BEP-1093.
- The agent gateway connection and starting the built-in apps: BEP-1089, BEP-1090.
- The network between sessions is in BEP-1099, and egress from a session to the outside is a follow-up.
- DNS records, TLS certificates, and an ingress gateway that sends requests to several clusters: outside this BEP.
- Global values a superadmin updates, and storing the connections of the WebUI chat: separate Epics.
- Browser tunnel, CLI tunnel authentication and domains of users outside the group domain: follow-ups.
- Closing open connections, access log collection interval, request metrics (BEP-1097): follow-ups.

## Design

### ingress gateway group, ingress gateway, ingress

![Ingress gateway model and writes](BEP-1092/ingress-model.svg)

![Data structure of ingress gateway](BEP-1092/schema.svg)

| Name (table) | Role | Main columns and rules |
|---|---|---|
| ingress gateway group (`ingress_gateway_groups`) | A set of ingress gateways of one purpose. Entity | Name, purpose (`public`, `authenticated`, immutable), network (`external`, `internal`), wildcard domain (different per group), pool of ports that can be chosen (HTTPS or TCP per port, 443 as a TCP port is 400), IP allow list, default group per purpose |
| ingress gateway (`ingress_gateways`) | The point where outside app requests enter a cluster. Entity | group, cluster, kind (selects the implementation), settings, the namespace and name of the Gateway (k8s) (required for the `kubernetes` kind). It has one cluster and sends requests only to targets of that cluster. (group, cluster) and (cluster, Gateway namespace, name) are unique. The component token of ext_authz is kept as a hash per ingress gateway (`ingress_component_tokens`), and the previous value is allowed too while it is replaced. Created only in the ingress gateway group, not in global or a project. A migration changes the permission graph of the existing ingress gateways |
| Use permission (`entity_ingress_gateway_group_relations`) | A domain or project can use a group | group, `entity_type` (`domain`, `project`), `entity_id`. The three are the primary key, and the last two are a composite FK to `virtual_entities`. A new domain or project is linked to the default authenticated group only, and an admin links the default public group. Unlinking keeps existing ingress frontends; an admin looks up and removes them. The default roles of project member, project admin and domain admin read the ingress gateways of an allowed group with READ, and cannot after the unlink. The ingress gateway list of a project has those of the groups allowed to both the project and its domain, and filters by the cluster of a resource group |
| ingress (`ingresses`) | The unit that opens one app of a session or deployment. Entity. The unit of permission and sharing | `entity_type` (`session`, `deployment`) and `entity_id` of the target (composite FK to `virtual_entities`). Created in the same project and user as the target, and in the ingress gateways its frontends use. The user is the user of the target, not the creator, so one who creates it on the target of another user needs a share of the ingress to use it. It refers to an ingress gateway group and is not created in it, because the other projects allowed to use the group would read it. On its delete, every frontend is set to waiting to remove, and after the worker closes the addresses, the ingress is deleted with its fields, shares and node of the permission graph. The end of the target does the same. Purging a target with an ingress left is 409, and so is a user request to delete an ingress with a token a dependency refers to. When the end of the target deletes the ingress, the 409 does not apply: those tokens are deleted by the cascade with the ingress, and the reference of the dependency is cleared |
| ingress backend (`ingress_backends`) | The side that receives requests: one app of a session or one port of a deployment. It does not know its addresses. The worker finds the replicas of a deployment. Field of an ingress, one per ingress | The app name in the main kernel for a session, a `port` for a deployment (empty is the first item of the revision). Each port of `preopenPorts` of a session is one HTTP app whose name is the port number, as in main. It also stores `entity_type` and `entity_id` of the target, matched to the ingress by a composite FK on (ingress, `entity_type`, `entity_id`). (target, app name, port) is unique |
| ingress frontend (`ingress_frontends`) | One address users reach. Opens one ingress on one ingress gateway group. Field of an ingress | ingress, group, name `subdomain`, port `port`, address `url`, the previous address not closed yet (`previous_ingress_gateway_group_id`, `previous_subdomain`, `previous_port`, all three empty or all set), state (waiting to apply, applied, failed, waiting to remove) with a failure reason, `changed_at`. (ingress, group) is unique. Names and ports, current and previous, are held in `ingress_frontend_subdomains` and `ingress_frontend_ports`, where (group, name) and (group, port) except 443 are unique |
| Access token (`ingress_access_tokens`), access login (`ingress_access_logins`) | The values a program and a browser use to reach an app. Fields of an ingress; a token stays when a frontend is deleted or created again | A token has the ingress, hash, expiry, and the user when it is personal. An access login has the ingress, the frontend of the address logged in at (composite FK with the ingress), the login session, hashes of the code, the state and the app cookie, and the path and query to return to |

| Item | Kubernetes | bare-metal |
|---|---|---|
| What an ingress gateway (bai) is | A Gateway (k8s) the installation prepares. Envoy Gateway serves it, and each ingress gateway has its own | One site Envoy (BEP-1089). A different listener per ingress gateway. Its settings hold the IP of the listener, and an IP that overlaps another ingress gateway of the same site is refused at registration |
| Write | The execution environment of the worker writes HTTPRoute (k8s) to the cluster directly through `clients/kubernetes` (now `internal/runtime/kubernetes`) | The agent gateway replaces the configuration files (LDS, CDS) |
| Write unit | One HTTPRoute (k8s) per ingress frontend (bai), a TCPRoute (k8s) for a TCP app. While the address is replaced there are two, one of them of the previous address. An HTTPRoute is an object of the Gateway API that sends the requests of an address to a Service (k8s); it has no table. parentRefs is the ingress gateway (bai) of that group in the cluster of the resource group | One route configuration per ingress frontend |
| When it is written again | Ingress frontend, replica, ratio, setting and change of the group domain, registration and removal of an ingress gateway. Deleted on removal and on the end of the target | Same |
| Group with an empty domain | No HTTPRoute (k8s) is written and the address is null | No route configuration is written and the address is null |
| Removal order | The ext_authz configuration is deleted after every HTTPRoute (k8s) is deleted. Deleting an ingress gateway (bai) or group with ingress frontends (bai) is rejected. An ingress frontend stays waiting to remove until the delete | Same |
| Replicas (bai) that receive requests | One Service (k8s) per replica group (bai). It finds the Pods (k8s) of the replicas to receive requests by label, and the backendRefs weight of the HTTPRoute (k8s) holds the ratio. A session has one Service. A Service has one named port per backend. For a backend with `port` left empty it refers to a fixed name given to the first port of the Pod, so revisions with different ports are all reached. A Service has no table and no API and is tracked in `runtime_objects` | One cluster per replica group. The endpoints are the addresses and ports of the replicas, the ratio is the cluster weight |

An admin registers ingress gateways and ingress gateway groups, creating an ingress needs the ingress CREATE of the project and UPDATE on the target (CREATE when it is created with the target), adding a frontend and replacing its group need UPDATE on the ingress, and both need use permission for both the domain and the project of the target, and a request that names a group without it is rejected. The resource group of the target decides the cluster, and when that cluster has no ingress gateway of the group the ingress frontend is failed and its address is empty. In the architecture guide, this fixes the ingress gateway, the ingress gateway group and its use permission of Resources in this shape and changes the route of Workloads to the ingress entity, with the backend and frontends as its fields, and a deployment differs from a session only in that its requests are distributed over replicas.

Rejected: a backend per replica (bai). Every scaling and rollout would change the backends. When the worker writes Pod (k8s) addresses to an EndpointSlice (k8s) itself, requests fail after a Pod ends until the worker writes again. Linking a frontend directly to a resource group cannot allow public and authenticated access separately on one cluster. Keeping the target on the frontend repeats the target and port when one port opens on several groups. With the ingress as a field of the session or deployment, using an app cannot be allowed apart from changing the target. With an ingress gateway created in a project too, the project would still read ingress gateways it does not use after the unlink, and with no READ cap a role of the project could update an ingress gateway several projects share.

### Authentication and permission

![How a logged-in user opens an app](BEP-1092/app-login.svg)

![Authorization by group purpose](BEP-1092/auth.svg)

| Request (applied from the top) | Decision |
|---|---|
| Address of a group for public use, address of a TCP app (any group) | Passes without ext_authz. A token on it is not checked and reaches the app as it is. The permission and tokens of a TCP app are not checked; the IP allow list and the authentication of the app limit it |
| Authenticated group, `/.backendai/callback?code=<code>&state=<state>` | Checks the code and the state cookie, creates the app cookie and redirects to the path first requested. Not forwarded to the app |
| Authenticated group, CORS preflight (`OPTIONS` with `Origin` and `Access-Control-Request-Method`) | The ingress gateway responds to a preflight from a WebUI origin, and any other preflight passes without authentication |
| Authenticated group, `Authorization: Bearer <access token>` | Allowed with an unexpired token of the ingress that the frontend of the address belongs to, a previous address not closed yet during a replacement included. A personal token also needs the ingress UPDATE of the user it was issued to. When not allowed, the cookie below decides |
| Authenticated group, app cookie | Allowed when the bound login session is valid, its user has UPDATE on the ingress and the request is from the same origin. It counts as use of the login session |
| Authenticated group, `GET` that opens a page (`Sec-Fetch-Mode: navigate`) | Creates the state cookie and redirects to the login check address of the api |
| Authenticated group, anything else | Rejected with 401, including a host ext_authz receives with no ingress frontend |

| Item | Rule |
|---|---|
| Login check | The api checks the login cookie and UPDATE on the ingress, issues a code and redirects to the app address. A user who is not logged in goes through the login page first. 403 without the permission. A code is bound to the ingress frontend, the login session and the state, single use, 1 minute |
| State cookie, app cookie | Name with the `__Host-` prefix, `HttpOnly`, `Secure`, `SameSite=Lax`, on that host only. The app cookie is a random value bound to that ingress frontend and login session, allowed only while the login session is valid and not renewed on its own |
| Storage | Hashes of the code, the state and the app cookie are kept in `ingress_access_logins` (ingress, ingress frontend, login session) in separate columns, and the expiry of the code applies to the code only. A code is not accepted as an app cookie. A code is deleted when used |
| Same-origin check | A request with the app cookie is checked by `Origin` and `Sec-Fetch-Site`, WebSocket included. A `GET` that opens a page from another origin is allowed |
| Before forwarding to the app | The allowed access token, the state cookie and the app cookie are removed. Cookies of the app and an `Authorization` that is not an access token stay |
| ext_authz | An HTTPRoute (k8s) is written after it is applied to the whole ingress gateway (bai) of an authenticated group. For a host with no connected address, the Gateway (k8s) answers 404 without calling ext_authz. A failed call (connection failure, timeout, 5xx) rejects. Envoy sends the component token (BEP-1086, BEP-1089, BEP-1099) with `Authorization`, `Cookie`, `Origin`, `Access-Control-Request-Method` and `Sec-Fetch-*` |
| Permission on an ingress | READ is for reading, UPDATE for opening the app and managing addresses and tokens, HARD_DELETE for deleting. There is no USE. Opening an app creates an access login, a field, so it is UPDATE. The default roles of project admin, domain admin and the user themselves have all of them, a project member has CREATE only and a monitor READ only. Each ingress is shared on its own and limited by a cap, and is not part of a share of its session or deployment. Shared to a project, only the roles with ingress UPDATE in that project open the app, so share it to a member as a user. Starting and stopping an app process need UPDATE on the session, and only a start that makes a new ingress also needs CREATE on ingress in the project (not needed for an app that already has an ingress, or for a TCP app) |

The Manager api finds the ingress frontend by the host of the request, checks the permission on its ingress, and decides with the DB alone. A WebSocket is decided once, at the upgrade request, so logout and permission revocation apply from new requests and new connections. The group domain stays outside the cookie scope of the WebUI and the api, and the WebUI also opens an app by opening its address.

Rejected: the WebUI passing a single-use token to the app address. The browser that started the login cannot be checked, and an app address cannot be opened directly.

### Addresses, access tokens, migration

![Addresses and tokens](BEP-1092/address.svg)

| Item | Rule |
|---|---|
| Address | `https://<name>.<group domain>[:<port>]` for an HTTP app, `<name>.<group domain>:<port>` for a TCP app. A user can choose the name and the port. Without a choice the name is the 32 characters of the ingress frontend id without `-`, the port is 443 for HTTP and a free port of the pool for TCP. Recorded in `url` after the worker writes it |
| Choosing the name and port | The name is one DNS label (lowercase letters, digits, `-`, up to 63 characters), the port is in the pool of the group. A wrong format or a port outside the pool is 400. A name in use in the group is 409. For a port in use, `portEnforcement` of the input decides: `strict` (default) is 409, `preferred` assigns a free port of the same protocol from the pool, or 409 when none is free. `port` and `url` hold the actual port. An update keeps the ingress frontend and its tokens, and the previous address stays open until it is applied. The ingress frontend also keeps the previous name and port until the worker closes the previous address: they count as in use for other ingress frontends, and ext_authz finds the same ingress frontend for both addresses. The same applies to the previous group, name and port when the group is replaced |
| Create input | A list of ingress gateway groups, each with an optional name and port. Given per port for a deployment and per app for a session, and one ingress with its frontends is created for each. Deployment presets, deployment group components, session templates and recipes are used many times, so they take no name and no port of the address. Deployment presets, components and deployment recipes take groups and optional target ports, and session templates and session recipes take app names and groups. When absent the default authenticated group is used (the first port of a deployment), and an empty list gives no address. For an app given a name or a port when a session is created, its ingress and frontends are created in the same transaction, and the session is not created when the name or port cannot be taken. For other HTTP apps it is created when the app is first started, and for a port of `preopenPorts` when a user asks for it |
| `openToPublic`, `deployments.url` | Read only, deprecated. `openToPublic` is true with any address on a group of purpose `public`, including one waiting to remove and a previous address not closed yet. `url` is the address of the first port, chosen by authenticated group and then default group, and null with no address |
| Port | A deployment has an ingress with its frontends per port to open. A port missing in the active revision is 400, and activating a revision without the port of an ingress frontend is 409. A revision without ports is as BEP-1104. For a session, an app that is not in the image, the built-in apps or `preopenPorts` is 400; its ingress frontend waits to apply until the kernel runs, and is deleted when the session ends, which gives back the name and port |
| Replacing the group | The group of the same ingress frontend changes and it waits to apply. The previous address stays until the new one is applied and the worker closes the previous one. A token is allowed at every address of the ingress, so it is not moved or issued again. On a public group tokens are not checked. The app cookie of the new address is made through the login check, without another login while the WebUI login is valid |
| Access token (`ingress_access_tokens`) | Field of an ingress, valid at every address of it, one added later included. `<row id>.<secret part>`, a SHA-256 hash in the DB, expiry, and the user when it is personal. Issuing and purging need UPDATE on the ingress. The expiry is required, 90 days by default, with a maximum from a global value of the superadmin ([BEP-1108](BEP-1108-v2-global-settings.md)). A token a deployment group issued has no expiry: the dependency row of the group refers to the token, and the token does not refer to the group. A token without an expiry is allowed only while a dependency row refers to it. Deleting a component or a group does not rely on the cascade: the same transaction deletes the tokens first. Purging a token a dependency refers to is 409. A personal token that records its user is issued too, for the chat of the WebUI |

| Migrated | Rule |
|---|---|
| Default groups and use permission | One public and one authenticated group are created and linked to existing domains and projects. The domain is left empty because the migration cannot know it. An admin sets it in the upgrade procedure; until then the address is null and the failure reason is that the group has no domain |
| Deployments not terminated | An ingress with its backend and frontend for `route_port` is created when it has a port or a revision from before the migration, on the default public group when `open_to_public` is true, else on the default authenticated group |
| Deployment tokens of v2 (`deployment_access_tokens`), existing `ingress_access_tokens` and `ingress_access_logins` | Moved, with id, hash, expiry and creation time, to the ingress of the ingress frontend chosen in the same order as the `url` of the deployment, and the reference of the dependency row moves too. A token moves when there is an ingress frontend that is not waiting for release, even if its address is not recorded yet. A token without an expiry that no dependency row refers to gets the maximum. Existing ingress tokens and access logins: moved to the ingress of the backend of their frontend. An access login keeps its frontend too |
| JWTs of main (`endpoint_tokens`) | The file `0051` is changed directly to keep the SHA-256 of the whole token and its `exp` before it drops the table, and a later new migration moves them to access tokens. Of the same hash on the same deployment, only the one with the latest expiry is moved. A DB that applied `0051` before the change has no JWT to move. A request finds it by hash only without checking the signature or claims, and a token not found is rejected. A header with `BackendAI` in place of `Bearer` is accepted too. No new JWT is issued |
| Tokens not moved | Expired tokens, tokens of a deployment with no ingress frontend that is not waiting for release (a dependency row that referred to one loses the reference), JWTs signed with the sample value of `jwt_secret` (`0051` checks the signature, at the migration only). The count is reported |
| Columns of `deployments`, `openToPublic` of presets and components | `route_port` moves to the backend and `route_changed_at` to the frontend, `open_to_public` and `url` are dropped. The value of presets and components becomes the default public or authenticated group |
| Names of permission types, permissions on ingress | Before the new `ingress` is added, `ingress` becomes `ingress_gateway` and `ingress_group` becomes `ingress_gateway_group` in permissions, role presets, shares, the permission graph, labels and records. In the other order, permissions given on ingress gateways would apply to the new `ingress`. An ingress is created for each existing backend, in the project and user of its target and the ingress gateways it uses. USE is removed from roles and shares. `ingress` is added to the default roles: every permission for project admin, domain admin and the user itself, CREATE for project member. Every role and role preset, the default ones included, gets, whether it has USE or not, READ and UPDATE on `ingress` with UPDATE on every field of a session or deployment, and CREATE on `ingress` with CREATE. A share of a target with UPDATE in its cap or with no cap makes a share of READ and UPDATE on each ingress that exists then, with the same recipient, expiry and status (pending, accepted), and an accepted one also gets its link and cap in the permission graph. No share is made when the recipient (the user or project, or the email when it has neither) already has a pending or accepted share of that ingress, and the new share leaves the email out when a share of the ingress holds only that email. An ended share and a pending one past its expiry are not moved. A share of a target with no ingress is not moved, and the count is reported. An ingress created after the migration takes no share of its target |

The group domain points to the ingress gateway with a wildcard DNS record, and for a group with ingress gateways in several clusters the installation creates a DNS record per hostname (external-dns and the like). The `BACKENDAI_COMPONENT_<name>_URL` and `_TOKEN` a deployment group sets (BEP-1104) are the address and an access token of one ingress of the dependency: the token is made on the ingress of the first port when it is issued, and the address is chosen from the ingress of the token, the authenticated group first, also after the first port changes. With no token, or no address on that ingress, neither is set, and with no address of the first port the dependent component is not created and waits, and past the wait time the failure rule of BEP-1104 applies.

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
| Waiting for the change | While an ingress frontend is waiting to apply, the ratio does not move on and the old replicas are not stopped. The termination grace period counts after all are applied. A failed one is not waited for, and neither is a pending one that was never applied and that, written again after the recheck time, still has no ext_authz settings or no status of Envoy Gateway |
| Rollback | The ratio of the old replica group is written as 100, and the new replicas stop after the same wait |
| Replica group with no replica to receive requests | Written with ratio 0 when another replica group has one. When no replica group has one, the ratios stay and the answer is 503 |

| Access | Path and rules |
|---|---|
| Values to read | Address and port, app name, name, purpose and network of the ingress gateway group (bai), id, kind and cluster of the ingress gateway (bai) in use, state, and failure reason (the cluster has no ingress gateway (bai) of the group, the group has no domain, the Gateway (k8s) or the Kubernetes API rejected the write). An address waiting to remove is still open. While a group is replaced, the previous address and the name and purpose of its group are read too, and it is open until closed. All of these are read with READ on the ingress, so they stay readable after the unlink. The Gateway and settings of an ingress gateway are read only with READ on the ingress gateway |
| HTTP app with a chosen port | Port of the pool → HTTPS listener of the ingress gateway → kernel app port. The address has a name, so the rules of ext_authz and cookies are the same as on 443 |
| Port mode (TCP app) | Port of the pool → TCP listener of the ingress gateway → kernel app port. Not subject to ext_authz; limited by the IP allow list and the authentication of the app. Creation on a group without an IP allow list is rejected |
| Listeners of the pool | On Kubernetes the installation prepares them on the Gateway (k8s) (up to 64 per Gateway) and the worker attaches HTTPRoute (k8s) and TCPRoute (k8s). On bare-metal they are added to the LDS file |
| CLI tunnel | Local port → HTTP CONNECT → ingress gateway → kernel app port. SSH, VNC, RDP |
| Last access | Made from the Envoy access log. The runner reports no connections |

An ingress and its fields are read with READ on the ingress, and a list in the scope of a session, a deployment, a project, an ingress gateway group or an ingress gateway checks the READ of the scope, then holds only the ingresses the requesting user has READ on; the project-scoped searches of ingress frontends and access tokens do the same. ext_authz is absent on public groups and is called only at the start of a WebSocket connection, so the input of the last access is the access log. If the code execution API is kept the call time is an input too, and BEP-1086 decides whether it is kept.

## Impact

- Installation: needs a Gateway (k8s) per group, DNS, certificates and the worker permission `tcproutes` (BEP-1099).
- Upgrade: existing deployments cannot be reached until the domain of the default groups is set.
- Users: the app addresses of App Proxy change. Deployment tokens and JWTs keep working at the new address.
- API, BEP-1104, BEP-1106: the inputs of public access, ports and URLs become the rules of this BEP.
- Permission: roles and shares with UPDATE on the target use `ingress`. Those with USE alone cannot.
- Security: a DB backup from before the migration holds JWTs in plain text. Keep it secret until they expire.
- Performance: the Manager api checks a token or permission on each authenticated group request.

## Implementation Order

1. Renames, ingress gateway, use permission (issue TBD): an admin registers them, and the allowed scopes read them
2. Ingress frontend, access token, migration (issue TBD): tokens and public settings move; until 3 the target decides
3. Permission on an ingress (issue TBD): USE is removed, and the use of an app is shared through its ingress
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
