---
name: v2-ingress-decisions
type: decision-table
description: "Decisions of ingress: seed permissions, port pool of a gateway group, ingress frontend reads and searches, access token, ext_authz callback, relations of gateway groups"
scope: internal/domain/ingressfrontend
keywords: [ingress, ingress frontend, ingress gateway group, ingress access token, ext_authz, ExchangeAppCode]
sources:
  - internal/domain/ingressfrontend
  - internal/store/api/ingressfrontend/read.go
  - internal/store/api/ingressfrontend/ingress.go
  - internal/store/api/ingressfrontend/ingresssearch.go
  - internal/store/api/ingressfrontend/gatewayingresssearch.go
  - internal/store/api/ingressfrontend/queries.sql
  - internal/store/api/ingressgatewaygroup/relations.go
  - internal/store/api/ingressgatewaygroup/search.go
  - internal/store/api/ingressgatewaygroup/relation_search.go
  - internal/store/api/ingressgatewaygroup/queries.sql
  - internal/store/api/ingressaccesstoken/read.go
  - internal/store/api/ingressaccesstoken/write.go
  - internal/store/api/ingressaccesstoken/project.go
  - internal/store/api/ingressaccesstoken/authorize.go
  - internal/store/api/ingressaccesstoken/login.go
  - internal/store/api/ingressaccesstoken/queries.sql
  - seeds/manager/role_preset
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: stable
---

# Ingress decisions

An ingress publishes a session or a deployment through an ingress gateway. These are the decisions of the ingress, its frontends, access tokens, app login and gateway groups.

The writes of the store are described in [store ingressclaim](../../store/common/ingressclaim/KNOWLEDGE.md).

## Ingress permissions, reads and app access

| Decision | Where it is fixed |
|---|---|
| `ingress` (BEP-1092): the seeds give `project_admin`, `domain_admin` and `user_owner` all five bits and `project_member` CREATE. A migration gives every role and preset, the default ones too, READ and UPDATE with an UPDATE of every field of `session` or `deployment` and CREATE with their CREATE, and shares each ingress with the recipients of a live share of its target that allows UPDATE | `migrations/0139_ingress_permissions.sql`, `seeds/manager/role_preset` |
| The API takes the port pool of an ingress gateway group as two lists, `httpsPorts` and `tcpPorts`, not a list of a port and a protocol. An allowed client IP without a prefix length is the network of that one address, as for the allowed client IPs of a user. A REST update body with `purpose` is a bad request: the strict server drops an unknown field, so the handler rejects it | `internal/api/ingressgatewaygroupapi/ingressgatewaygroupapi.go`, `internal/domain/ingressgatewaygroup/rules.go`, `internal/api/rest/ingressgatewaygroups/handler.go` |
| An ingress frontend is a field but not a Node. It is read by `fieldId`, and listed under `Deployment`, `IngressGatewayGroup` and `Project` by calling the scoped search directly, with no DataLoader. The list under `Project` decides the READ of the project, then gives those of the sessions and deployments whose row has that `project_id` and on whose ingress the caller has the READ. The response gives the target as `entityType` and `entityId`, and the name, purpose and network of the group as its own values | `api/graphql/ingress-frontend.graphqls`, `internal/api/graphql/resolver/ingressfrontend.go`, `api/openapi/ingress-frontends.yaml` |
| An ingress is an entity and a `Node`. The single read of `ingress` and `GET /v2/ingresses/{ingress_id}` decides the READ of the ingress and answers, without the READ of the target, the id of the target, the app, the port and every address (releasing ones included, with the name, purpose and network of the group). An ingress whose deletion is wanted and one with no address are read too. The single read and the searches of ingress frontends decide the READ of the ingress too, not of the target: a search decides the READ of its parent (target, group, project), then lists and counts the frontends of the readable ingresses alone. They answer the id, kind and execution environment of the ingress gateway in use (chosen as by the worker) and the previous address still open (that of a frontend with a url), and not the Gateway or the settings. | `internal/store/api/ingressfrontend/ingress.go`, `internal/manager/app/ingress_test.go` |
| Ingresses are searched in a session (`Session.ingresses`), a deployment (`Deployment.ingresses`), a project (`Project.ingresses`) and as a whole (`adminIngresses`, a superadmin or a monitor). A search under a session, a deployment or a project decides the READ of that parent (403 without it), then holds the READ of each ingress as a condition of the statement, so a user who reads the parent alone gets an empty page. The ingresses of a session or a deployment are those whose backends send requests to it. The ingresses of a project are those it owns in the permission graph (an uncapped membership), so one shared with it is not listed. | `internal/store/api/ingressfrontend/ingresssearch.go`, `internal/manager/app/ingresssearch_test.go`, `internal/manager/app/ingresstargetsearch_test.go` |
| The search under an ingress gateway group (`IngressGatewayGroup.ingresses`) and under an ingress gateway (`IngressGateway.ingresses`) decides the READ of the parent and of each ingress in the same way. The ingresses of a group are those with an address in it, a releasing address and the previous address of a frontend with a url included. Those of an ingress gateway are found by the rule by which the worker chooses it, not by the permission graph: an address in its group, and a target whose resource group is of its execution environment. A target of a resource group with no execution environment is of no ingress gateway | `internal/store/api/ingressfrontend/gatewayingresssearch.go`, `internal/store/common/ingressaddress/queries.sql` (`AddressSource`), `internal/manager/app/ingressgatewaysearch_test.go` |
| An ingress access token is a field of the ingress but not a Node. Every address of the ingress takes it, while an access login and its app cookie are of the frontend of the address logged in at. It is created and searched by the id of the ingress (`Ingress.accessTokens`, a direct search with no DataLoader) and read and purged by `fieldId`. The search of a project (`Project.ingressAccessTokens`) decides the READ of the project with `pipeline.ReadNestedReadable` and puts the READ of each ingress in the search statement. The ingress of a token and of a frontend (`ingress`) is read by the by-id loader of `Ingress` and is null without the READ. The UPDATE of the ingress decides the create and the purge and the READ of the ingress decides a read. No token is created on an ingress whose deletion is wanted or whose target is terminated or has a termination request (409). One is created on an ingress with no address. The personal create (`createMyIngressAccessToken`) records the requester as the user of the token, takes no user in its input and rejects a request that runs as another user with `pipeline.OwnActor`. The token text is taken out of `ingressfrontend.TokenText` in `ingressaccesstokenapi.TokenText` only, for the answer of the create. An issue rejects an expiry beyond the global value `max_access_token_lifetime_days` (BEP-1108) it reads in its transaction, and without an expiry takes the shorter of 90 days and that value. Lowering the value does not change the expiry of an issued token, and a token of a deployment group has no expiry. | `api/graphql/ingress-access-token.graphqls`, `internal/api/ingressaccesstokenapi/ingressaccesstokenapi.go` |
| The ext_authz check answers `GET /.backendai/callback` of an app address itself and does not forward it to the app. One statement (`ExchangeAppCode`) checks the code and replaces it with the hash of the app cookie, so a code works once. A callback that is not taken gets one 401 that does not tell which check failed, and the browser is not sent to the login check again, which could repeat without end. Opening one app in two tabs replaces the state cookie of the first tab, which gets this 401; opening the app address again works. A first path that is not a path of the address, or is the callback, becomes `/` | `internal/api/middleware/appcallback.go`, `internal/store/api/ingressaccesstoken/login.go` |
| The `client_ip` of the audit entry of a callback is the address of the ingress gateway, not of the user. `HeadersToExtAuth` of the `SecurityPolicy` has no `x-forwarded-for`. The manager has no setting of trusted proxies and `ClientIP(nil)` trusts the first address of that header, so forwarding the header alone would record an address the user forged. Recording the address of the user needs a trusted proxy setting first | `internal/runtime/kubernetes/gatewayauth.go`, `internal/manager/app/extauthz.go` |
| The link and unlink of a domain or a project with an ingress gateway group decide the global CREATE and SOFT_DELETE of ingress gateway groups, not the permissions on the two ends, which a user with a role holding them on both would pass. A link of a linked pair does not write the graph again, which would move the permission position | `internal/store/api/ingressgatewaygroup/relations.go` |
| `Domain.allowedIngressGatewayGroups` and `Project.allowedIngressGatewayGroups` list the groups linked to that domain or project itself, one the other end does not allow included, so that it can be seen. `usableIngressGatewayGroups` lists the groups linked to both. The read is `pipeline.ReadUnder` with the READ of ingress gateway groups in the parent, and its condition is the relation row, not the reach of the permission graph | `internal/store/api/ingressgatewaygroup/search.go` |
| `IngressGatewayGroup.domains` and `IngressGatewayGroup.projects` read the relation rows. A domain or a project is in no scope of the group, so `pipeline.ReadUnder` decides the READ of domains or projects in the global scope, and without it the page is empty. Deciding in the scope of the group could show ids and counts to a user who cannot get one | `internal/store/api/ingressgatewaygroup/relation_search.go` |
