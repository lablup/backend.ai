<!-- context-for-ai
type: detail-doc
parent: BEP-1088 (v2 Extension Points)
scope: timeout, failure policy, signature and retry of webhook calls
depends-on: [mechanisms.md]
-->

# BEP-1088: Webhook policy

## Design

### Call policy

![Webhook call policy](ext-webhook.svg)

An authentication (login) webhook is called synchronously per request and always denies on failure, whatever `failure_policy` is. Event and notification webhooks are delivered asynchronously by the worker, which reads `transition_history` (BEP-1095), and a failure does not affect the host.

| Item | Authentication webhook | Event, notification webhook |
|---|---|---|
| Call | Synchronous, one per authentication request | Asynchronous, one per history row whose state changed. A row whose state stays the same is not sent |
| Delivery position | None | Recorded per webhook. Reads overlap the recent interval so a row committed late is not missed |
| `timeout` | Configured value | Configured value |
| `failure_policy` | Always deny. `failure_policy` is not used (BEP-1101) | Give up after retries, only record it |
| Retry | None | The host retries with increasing intervals up to a count limit |
| Signature | HMAC over the request body, verified with the entity extension `secret` (BEP-1096) | Same |
| Order | Only the webhook the instance slug of the request names is called (BEP-1101) | No order guarantee, the service handles duplicate delivery |

Rejected: make the failure policy of the authentication webhook a setting, because authentication opens when the authentication service stops.

## References

- Kubernetes admission webhook: precedent for `failurePolicy` and `admissionReviewVersions`
- Envoy ext_authz: precedent for `failure_mode_allow`
