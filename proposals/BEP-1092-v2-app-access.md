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

Users reach the apps of sessions and deployments through ingresses without App Proxy, and an access setting that connects a target to an ingress group decides public access, the address and the access tokens.

| Goal | Current | Done when | Related issue |
|---|---|---|---|
| Ingress and use permission | Not there yet (`migrations/`) | Access settings of sessions and deployments are created only on ingress groups they are allowed to use | (issue TBD) |
| App access | Not there yet. No implementation writes an HTTPRoute (`internal/worker/app/`) | On Kubernetes and bare-metal, an app request reaches the app port through an ingress | BAI-3186 |
| Access by login | Not there yet. No path receives ext_authz (`internal/api/`) | A logged-in user opens an app address without a token, and logout and permission revocation apply from the next request | BAI-3185 |
| Access token | Not there yet. Only deployments have tokens (`migrations/`) | Access settings of sessions and deployments have tokens, and existing deployment tokens and the JWTs of main keep working | (issue TBD) |
| Access information | Not there yet. The applied state of an address is not recorded (`migrations/`) | A session and a deployment show the address, public access, network, applied state and failure reason | (issue TBD) |
| Port mode and CLI tunnel | Not there yet. No TCP listener or HTTP CONNECT tunnel (`internal/`) | SSH, VNC and RDP connect through a port of the port pool and through the CLI tunnel | BAI-1730 |
| Last access record | Not there yet. No code reads access logs (`internal/`) | App access is reflected in the last access time of the session | BAI-1730 |

## Non-goals

- The authentication frame, login sessions and the domain conditions of WebUI and api: BEP-1086, BEP-1093.
- The agent gateway connection and starting the built-in apps: BEP-1089, BEP-1090.
- Egress policy, the network between kernels, issuing DNS records and TLS certificates: outside this BEP.
- Collecting and showing request count, error rate and latency: a follow-up on the collection path of BEP-1097.
- Global values a superadmin updates, and storing the connections of the WebUI chat: separate Epics.
- Browser tunnel, port mode listener on Kubernetes and CLI tunnel authentication: follow-ups.
- Closing open connections, ACK check of the Envoy configuration, access log collection interval: follow-ups.

## Design

### ingress, ingress group, access setting

![Ingress model and writes](BEP-1092/ingress-model.svg)

| Name (table) | Meaning | Main columns and rules |
|---|---|---|
| ingress group (`ingress_groups`) | A set of ingresses of one purpose. Entity | Name, purpose (`public`, `authenticated`, immutable), network (`external`, `internal`), wildcard domain (different per group), default group per purpose |
| ingress (`ingresses`) | The point where outside app requests enter a cluster. Entity | group, cluster, kind (selects the implementation), settings. (group, cluster) is unique |
| Use permission (`domain_ingress_group_relations`, `project_ingress_group_relations`) | A domain or project can use a group | Link relation. A new domain or project is linked to the default authenticated group only, and an admin links the default public group. Unlinking keeps existing access settings; an admin looks up and removes them |
| access setting (`ingress_accesses`) | Connects one port of a target to one ingress group. Field of a session or deployment | `session_id` and app name, or `deployment_id` and `port` (empty is the first item of the revision). group, address `url`, state (waiting to apply, applied, failed, waiting to remove) with a failure reason, `changed_at`. (target, app or port, group) is unique |

| Item | Kubernetes | bare-metal |
|---|---|---|
| What an ingress is | A Gateway the installation prepares (Envoy Gateway). A different Gateway per ingress | One site Envoy (BEP-1089). A different listener per ingress |
| Write | The execution environment of the worker writes HTTPRoute to the cluster directly through `clients/kubernetes` (now `internal/runtime/kubernetes`) | The agent gateway replaces the configuration files (LDS, CDS) |
| Write unit | One HTTPRoute per access setting. parentRefs is the ingress of that group in the cluster of the resource group | One route configuration per access setting |
| When it is written again | Access setting, replica, ratio, setting and change of the group domain, registration and removal of an ingress. Deleted on removal and on the end of the target | Same |
| Group with an empty domain | No HTTPRoute is written and the address is null | No route configuration is written and the address is null |
| Removal order | The ext_authz configuration is deleted after all HTTPRoutes are deleted. Deleting an ingress or group with access settings is rejected. An access setting stays waiting to remove until the delete | Same |
| Ratio of a deployment | backendRefs weight of the HTTPRoute | cluster weight of the configuration file |

An admin registers ingresses and ingress groups, creating an access setting needs UPDATE on the target and use permission for both its domain and project, and a request that names a group without permission is rejected. The resource group of the target decides the cluster, and when that cluster has no ingress of the group the access setting is failed and its address is empty. In the architecture guide, this fixes the ingress, the ingress group and its use permission of Resources in this shape and changes the route of Workloads to an access setting that references an ingress group, and a deployment differs from a session only in that its requests are distributed over replicas.

Rejected: linking an access setting directly to a resource group. Public and authenticated access cannot be allowed separately on one cluster.

### Authentication and permission

![How a logged-in user opens an app](BEP-1092/app-login.svg)

![Authorization by group purpose](BEP-1092/auth.svg)

| Request (applied from the top) | Decision |
|---|---|
| Address of a group for public use | Passes without ext_authz. A token on it is not checked |
| Authenticated group, CORS preflight (`OPTIONS` with `Origin` and `Access-Control-Request-Method`) | The ingress responds to a preflight from a WebUI origin, and any other preflight passes without authentication |
| Authenticated group, `/.backendai/callback?code=<code>&state=<state>` | Checks the code and the state cookie, creates the app cookie and redirects to the path first requested. Not forwarded to the app |
| Authenticated group, `Authorization: Bearer <access token>` | Allowed with an unexpired token of that access setting. A personal token also needs USE of the user it was issued to. When not allowed, the cookie below decides |
| Authenticated group, app cookie | Allowed when the bound login session is valid, its user has USE on the target and the request is from the same origin. It counts as use of the login session |
| Authenticated group, `GET` that opens a page (`Sec-Fetch-Mode: navigate`) | Creates the state cookie and redirects to the login check address of the api |
| Authenticated group, anything else | Rejected with 401, including a host with no access setting |

| Item | Rule |
|---|---|
| Login check | The api checks the login cookie and USE on the target, issues a code and redirects to the app address. A user who is not logged in goes through the login page first. 403 without the permission. A code is bound to the access setting, the login session and the state, single use, 1 minute |
| State cookie, app cookie | Name with the `__Host-` prefix, `HttpOnly`, `Secure`, `SameSite=Lax`, on that host only. The app cookie is a random value bound to that access setting and login session, allowed only while the login session is valid and not renewed on its own |
| Storage | Hashes of the code, the state and the app cookie are kept in `ingress_access_logins` (access setting, login session) in separate columns, and the expiry of the code applies to the code only. A code is not accepted as an app cookie. A code is deleted when used |
| Same-origin check | A request with the app cookie is checked by `Origin` and `Sec-Fetch-Site`, WebSocket included. A `GET` that opens a page from another origin is allowed |
| Before forwarding to the app | The allowed access token, the state cookie and the app cookie are removed. Cookies of the app and an `Authorization` that is not an access token stay |
| ext_authz | HTTPRoutes are written after it is applied to the whole ingress of an authenticated group. A failed call (connection failure, timeout, 5xx) rejects. Envoy sends the component token (BEP-1086, BEP-1089, BEP-1099) with `Authorization`, `Cookie`, `Origin` and `Sec-Fetch-*` |
| USE permission | Added to RBAC for using the apps of a session or deployment. READ is for reading, UPDATE for managing access settings and tokens. A monitor does not have it, and the default roles of project and domain admins do not have USE on sessions |

The Manager api finds the access setting by the host of the request, decides with the DB alone, and does not separate sessions from deployments. A WebSocket is decided once, at the upgrade request, so logout and permission revocation apply from new requests and new connections. The group domain stays outside the cookie scope of the WebUI and the api, and the WebUI also opens an app by opening its address.

Rejected: the WebUI passing a single-use token to the app address. The browser that started the login cannot be checked, and an app address cannot be opened directly.

### Addresses, access tokens, migration

![Addresses and tokens](BEP-1092/address.svg)

| Item | Rule |
|---|---|
| Address | `https://<name>.<group domain>`. The name is the 32 characters of the access setting id without `-`. Recorded in `url` after the worker writes the HTTPRoute |
| Create input | A list of ingress groups per port for a deployment, a list of ingress groups for a session. Deployment presets and deployment group components take the same. When absent the default authenticated group is used (the first port of a deployment), and an empty list gives no address. The access setting of a session is created when the app is first started |
| `openToPublic`, `deployments.url` | Read only, deprecated. `openToPublic` is true with any access setting on a group of purpose `public`, including one waiting to remove. `url` is the address of the first port, chosen by authenticated group and then default group, and null with no address |
| Port | A deployment has an access setting per port to open. A port missing in the active revision is 400, and activating a revision without the port of an access setting is 409. A revision without ports is as BEP-1104 |
| Replacing the group | A new access setting is created, the tokens move to it and the old one waits to remove. On a public group the tokens are kept and not checked. An access setting for an added group gets its own tokens |
| Access token (`ingress_access_tokens`) | Field of an access setting. `<row id>.<secret part>`, a SHA-256 hash in the DB, expiry, the deployment group that issued it. Issuing needs UPDATE on the target, purge needs HARD_DELETE. The expiry is required, 90 days by default, with a maximum from a global value of the superadmin (365 days until that feature exists). A token a deployment group issued has no expiry |
| Personal token | An access token that records its user. Issued with USE on the target, for the chat of the WebUI |

| Migrated | Rule |
|---|---|
| Default groups and use permission | One public and one authenticated group are created and linked to existing domains and projects. The domain is left empty for an admin to set |
| Deployments not terminated | An access setting for `route_port` is created when it has a port or a revision from before the migration, on the default public group when `open_to_public` is true, else on the default authenticated group |
| Deployment tokens of v2 (`deployment_access_tokens`) | Moved with id, hash, expiry and the issuing group. A token without an expiry that no deployment group issued gets the maximum |
| JWTs of main (`endpoint_tokens`) | The SHA-256 of the whole token and its `exp` are moved before `0051` drops the table. Found by hash only: the signature and claims are not checked, and a token not found is rejected. A header with `BackendAI` in place of `Bearer` is accepted too. No new JWT is issued |
| Tokens not moved | Expired tokens, tokens of a deployment with no access setting, JWTs of an installation whose `jwt_secret` is the sample value. The count is reported |
| Columns of `deployments`, `openToPublic` of presets and components | `route_port` and `route_changed_at` move to the access setting, `open_to_public` and `url` are dropped. The value of presets and components becomes the default public or authenticated group |
| USE permission | Added to roles and shares that have UPDATE, except the session permission of project and domain admins |

The group domain points to the ingress with a wildcard DNS record, and for a group with ingresses in several clusters the installation creates a DNS record per hostname (external-dns and the like). The `BACKENDAI_COMPONENT_<name>_URL` and `_TOKEN` a deployment group sets (BEP-1104) are the address and an access token of the first port of the dependency, the authenticated group first. With no address the dependent component is not created and waits, and past the wait time the failure rule of BEP-1104 applies.

Rejected: distinguishing access settings by path (`<domain>/<name>/`) or header. Apps that use absolute paths break, and a header is hard to match in a browser and on bare-metal.

### Access information, port mode, CLI tunnel, last access

![Port mode, CLI tunnel and last access](BEP-1092/port-tunnel.svg)

| Value read from an access setting | Meaning |
|---|---|
| Address and port, app name | The address to send requests to and the port of the target behind it |
| Name, purpose and network of the ingress group | Whether a token or login is needed, and the network it is reachable from |
| State | Waiting to apply, applied, failed, waiting to remove. An address waiting to remove is still open |
| Failure reason | The cluster has no ingress of the group, the group has no domain, the Gateway rejected the HTTPRoute |

| Access | Path and rules |
|---|---|
| Port mode | Port of the pool → TCP listener of the ingress → kernel app port. Not subject to ext_authz; limited by the IP allow list and the authentication of the app |
| CLI tunnel | Local port → HTTP CONNECT → ingress → kernel app port. SSH, VNC, RDP |
| Last access | Made from the Envoy access log. The runner reports no connections |

An access setting is read with READ on the target. ext_authz is absent on public groups and is called only at the start of a WebSocket connection, so the input of the last access is the access log. If the code execution API is kept the call time is an input too, and BEP-1086 decides whether it is kept.

## Impact

- Installation: needs a Gateway per group, DNS and certificates. Addresses appear once the group domain is set.
- Users: the app addresses of App Proxy change. Deployment tokens and JWTs keep working at the new address.
- API: the input for public access changes from `openToPublic` to ingress groups.
- BEP-1104: choosing one port, keeping the URLs and the `openToPublic` input change to the rules of this BEP.
- Permission: USE is added to RBAC, so roles, shares and screens must reflect it.
- Security: a DB backup from before the migration holds JWTs in plain text. Keep it secret until they expire.
- Performance: the Manager api checks a token or permission on each authenticated group request.

## Implementation Order

1. Ingress and use permission (issue TBD): an admin registers them and allows them to domains and projects
2. Access setting, access token, migration (issue TBD): existing tokens and public settings move to them
3. USE permission (issue TBD): the use of an app is shared without changes to its settings
4. ext_authz and login check (BAI-3185): app requests are decided by a token or a login
5. Kubernetes writes (BAI-3186): the worker writes and deletes HTTPRoute and records the state
6. bare-metal writes (issue TBD): access settings apply to the site Envoy
7. Port mode, CLI tunnel, last access (issue TBD): SSH connects and the access time is reflected

## References

- v2 overall architecture: BEP-1084
- v2 API, authentication frame and login sessions: BEP-1086, BEP-1093
- Gateway contract and Kernel Entrypoint: BEP-1089, BEP-1090
- Kubernetes runtime: BEP-1099
- Deployment layers and v2 code structure: BEP-1104, BEP-1107
- [v2 architecture guide](../docs/architecture/KNOWLEDGE.md)
- Envoy ext_authz, xDS (filesystem), HTTP upgrade and access log documents
