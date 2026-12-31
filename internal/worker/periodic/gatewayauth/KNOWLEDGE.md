---
name: v2-gateway-auth-job-decisions
type: decision-table
description: "Periodic job of the worker that writes, checks and deletes the ext_authz settings of Gateways, with its limits and the order of clearing a previous namespace record"
scope: internal/worker/periodic/gatewayauth
keywords: [ingress_gateway_auth, ext_authz, SecurityPolicy, ClientTrafficPolicy, gateway-auth-file, periodic job]
sources:
  - internal/worker/periodic/gatewayauth
  - internal/store/worker/gatewayauth
  - internal/store/api/ingressgateway/rows.go
generated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
updated:
  by: claude-code/sonnet-5.6
  at: 2027-01-01
status: stable
---

# Gateway ext_authz job

The worker job keeps the authentication settings of the Gateways of authenticated ingress gateways.

## A periodic job of the worker keeps the ext_authz settings of the Gateways

| Decision | Fixed in |
|---|---|
| The job of the lease `ingress_gateway_auth` observes the Gateway of each authenticated ingress gateway every 15 seconds. It saves the hash of a new token in the DB before it writes the cluster, and saves `applied` only when the cluster has the token of the saved hash and the Gateway enforces the settings. It writes none for a public ingress gateway | `internal/worker/periodic/gatewayauth/job.go` |
| Settings with another spec or token are lowered to not applied and written again. With the same spec and token and not applied, it writes and issues nothing. A failed observation does not change the saved state, and an execution environment that cannot be used does not change an `applied` one. After a request times out, the other Gateways of that execution environment wait for the next pass | `internal/worker/periodic/gatewayauth/job.go` |
| The text of a token is only in memory. A restarted worker keeps the token of settings that did not change, and issues a new one when it has to write them again. An applied token is rotated after 7 days, and the previous hash is deleted 1 minute after the new token is applied | `internal/worker/periodic/gatewayauth/job.go` |
| The settings of a Gateway no authenticated ingress gateway has used for 1 minute are deleted, after the lease and the use are checked right before the deletion. They are kept while a route remains, other than a route of a frontend of the public group that uses the Gateway now with the host of that public address alone | `internal/worker/periodic/gatewayauth/unused.go` |
| The Service of the Manager api and the origins of the WebUI are the JSON of `-gateway-auth-file`. Without it an authenticated ingress gateway is saved as `failed` with the reason and the worker goes on | `internal/worker/app/gatewayauth.go`, `deploy/k8s/worker-gateway-auth.example.json` |

The limits are these.

- A policy that someone changes may leave the apps open without authentication until the next pass.
- While the settings are kept, the public apps of the same Gateway answer 401.
- When the domain of a public group is removed, the previous authentication settings are kept until it is set again, and the public apps of that Gateway answer 401.
- An HTTPRoute of another namespace is not seen. The settings are deleted although it is there.
- The job does not close the gap in which a new route appears right after the policies are deleted. The writer of a route has to check `applied` again.
- The settings are not `applied` while a token is rotated or the settings are written again.
- When the namespace of an execution environment is changed, the settings of the previous namespace are not deleted and the record stays.
- While a Gateway that could not be deleted, because it is of a previous namespace or a route remains, is not `applied`, no previous hash of the whole execution environment is deleted and the previous tokens stay valid.
  - Clear a record of a previous namespace in this order. Another order can leave apps open without authentication.
    1. First move the authenticated ingress gateway that uses the Gateway to another Gateway, or delete it.
    2. Check that no HTTPRoute in any namespace names the Gateway or a ListenerSet of it in `parentRefs`. If there is one, do not go on.
    3. Delete the ClientTrafficPolicy `bai-auth-<Gateway>` of that namespace, then the SecurityPolicy `bai-auth-<Gateway>`.
    4. Delete the row from `ingress_gateway_auths`.
  - For a Gateway with a remaining route, delete that HTTPRoute; the job then deletes the settings and the row.

## The settings of a Gateway are keyed by the Gateway

- `ingress_gateway_auths` is keyed by the Gateway, not by the ingress gateway: a row outlives the ingress gateway and a change of its Gateway, so that the worker can delete the settings it wrote. The hashes of the component tokens of an ingress gateway are deleted only once no row of another Gateway names the ingress gateway.
- The ext_authz settings of an ingress gateway are applied only when the `ingress_gateway_auths` row of the Gateway the ingress gateway has now has its `ingress_gateway_id` and the state `applied`. Reading `ingress_gateway_id` and `state` alone takes the row of a left Gateway for applied right after a change of Gateway.
- The API server reads the row of that condition each time it answers an authenticated ingress gateway and serves it as `authState` and `authFailureReason`; with no such row the state is `pending`. The API serves the saved reason, so the worker writes an error of a cluster to its log alone and saves a condition of Envoy Gateway without its message: they may hold a cluster address, an account name or the token.
- A purge of an execution environment deletes its `ingress_gateway_auths` rows, so that an environment whose cluster cannot be reached can be purged. The two policies may stay in the cluster. Their token has no hash once the ingress gateway is deleted, so requests are rejected: when the same cluster is registered again and that Gateway serves a public ingress gateway group, delete the two policies by hand.
